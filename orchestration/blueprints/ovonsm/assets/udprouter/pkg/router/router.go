// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package router implements the high-performance UDP router with zero-allocation
// forwarding, STUN validation, and multi-threaded packet processing.
package router

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
	"golang.org/x/sys/unix"

	"github.com/nvidia/dante/src/udprouter/pkg/binding"
	"github.com/nvidia/dante/src/udprouter/pkg/buffer"
	"github.com/nvidia/dante/src/udprouter/pkg/config"
	"github.com/nvidia/dante/src/udprouter/pkg/log"
	"github.com/nvidia/dante/src/udprouter/pkg/stats"
	"github.com/nvidia/dante/src/udprouter/pkg/stun"
)

// Router is the main UDP router that handles packet forwarding.
type Router struct {
	cfg    config.Config
	store  binding.Store
	logger *slog.Logger
	stats  *stats.RouterStats

	// IPv4 sockets with SO_REUSEPORT - one per listener thread
	conns4  []*net.UDPConn     // IPv4 UDP sockets (one per listener)
	pconn4s []*ipv4.PacketConn // IPv4 packet connection wrappers
	pools4  []*buffer.Pool     // Buffer pools for IPv4 listeners

	// IPv6 sockets with SO_REUSEPORT - one per listener thread
	conns6  []*net.UDPConn     // IPv6 UDP sockets (one per listener)
	pconn6s []*ipv6.PacketConn // IPv6 packet connection wrappers
	pools6  []*buffer.Pool     // Buffer pools for IPv6 listeners

	isDualStack bool // True if listening on both IPv4 and IPv6
	isIPv6Only  bool // True if listening on IPv6 only (single-stack mode with IPv6)

	wg      sync.WaitGroup
	ctx     context.Context
	cancel  context.CancelFunc
	started atomic.Bool
}

// New creates a new UDP router.
func New(cfg config.Config, store binding.Store) (*Router, error) {
	ctx, cancel := context.WithCancel(context.Background())

	r := &Router{
		cfg:    cfg,
		store:  store,
		logger: log.Logger(),
		stats:  stats.Global,
		ctx:    ctx,
		cancel: cancel,
	}

	// Determine addressing mode based on ListenAddr and ListenAddrV6:
	// - Both set → dual-stack
	// - Only ListenAddr set → IPv4 only
	// - Only ListenAddrV6 set → IPv6 only
	// - Neither set → IPv4 only on 0.0.0.0
	hasIPv4 := cfg.UDP.ListenAddr != ""
	hasIPv6 := cfg.UDP.ListenAddrV6 != ""

	if !hasIPv4 && !hasIPv6 {
		// Neither set → default to IPv4 on 0.0.0.0
		hasIPv4 = true
	}

	r.isDualStack = hasIPv4 && hasIPv6
	r.isIPv6Only = !hasIPv4 && hasIPv6

	r.logger.Debug("creating router",
		"listenAddr", cfg.UDP.ListenAddr,
		"listenAddrV6", cfg.UDP.ListenAddrV6,
		"listenPort", cfg.UDP.ListenPort,
		"listeners", cfg.UDP.NumListenerThreads,
		"dualStack", r.isDualStack,
		"ipv6Only", r.isIPv6Only,
		"bufferPoolSize", cfg.Tuning.BufferPoolSize)

	// Create buffer pools for each listener thread (channel-based, blocking Get)
	poolSize := cfg.Tuning.BufferPoolSize
	if poolSize <= 0 {
		poolSize = 1024 // Default to 1024 packets per listener
	}

	numListeners := cfg.UDP.NumListenerThreads

	if r.isDualStack {
		// Dual-stack: create pools for both IPv4 and IPv6
		r.pools4 = make([]*buffer.Pool, numListeners)
		r.pools6 = make([]*buffer.Pool, numListeners)
		for i := 0; i < numListeners; i++ {
			r.pools4[i] = buffer.NewPool(poolSize, i)
			r.pools6[i] = buffer.NewPool(poolSize, numListeners+i)
			r.logger.Debug("created dual-stack buffer pools", "listener", i, "poolID4", i, "poolID6", numListeners+i, "size", poolSize)
		}
	} else if r.isIPv6Only {
		// IPv6-only single-stack
		r.pools6 = make([]*buffer.Pool, numListeners)
		for i := 0; i < numListeners; i++ {
			r.pools6[i] = buffer.NewPool(poolSize, i)
			r.logger.Debug("created IPv6 buffer pool", "listener", i, "poolID", i, "size", poolSize)
		}
	} else {
		// IPv4-only single-stack (default)
		r.pools4 = make([]*buffer.Pool, numListeners)
		for i := 0; i < numListeners; i++ {
			r.pools4[i] = buffer.NewPool(poolSize, i)
			r.logger.Debug("created IPv4 buffer pool", "listener", i, "poolID", i, "size", poolSize)
		}
	}

	return r, nil
}

// Start starts the UDP router.
func (r *Router) Start() error {
	if r.started.Swap(true) {
		return fmt.Errorf("router already started")
	}

	numListeners := r.cfg.UDP.NumListenerThreads
	port := r.cfg.UDP.ListenPort

	if r.isDualStack {
		return r.startDualStack(numListeners, port)
	}
	return r.startSingleStack(numListeners, port)
}

// startSingleStack starts the router with either IPv4 or IPv6 only.
func (r *Router) startSingleStack(numListeners int, port int) error {
	var listenAddr string
	if r.isIPv6Only {
		listenAddr = r.cfg.UDP.ListenAddrV6
	} else {
		listenAddr = r.cfg.UDP.ListenAddr
		if listenAddr == "" {
			listenAddr = "0.0.0.0" // Default when neither is set
		}
	}

	addr := net.JoinHostPort(listenAddr, strconv.Itoa(port))
	network := "udp4"
	if r.isIPv6Only {
		network = "udp6"
	}

	udpAddr, err := net.ResolveUDPAddr(network, addr)
	if err != nil {
		return fmt.Errorf("failed to resolve UDP address: %w", err)
	}

	r.logger.Debug("resolved UDP address", "addr", addr, "resolvedIP", udpAddr.IP, "resolvedPort", udpAddr.Port, "ipv6Only", r.isIPv6Only)

	// Create multiple sockets with SO_REUSEPORT - one per listener thread
	if r.isIPv6Only {
		r.conns6 = make([]*net.UDPConn, numListeners)
		r.pconn6s = make([]*ipv6.PacketConn, numListeners)
	} else {
		r.conns4 = make([]*net.UDPConn, numListeners)
		r.pconn4s = make([]*ipv4.PacketConn, numListeners)
	}

	for i := 0; i < numListeners; i++ {
		conn, err := r.createReusePortSocket(udpAddr, r.isIPv6Only)
		if err != nil {
			// Close any sockets we already opened
			r.closeSocketsOnError(i)
			return fmt.Errorf("failed to create socket %d: %w", i, err)
		}

		// Store connection and create packet connection wrapper
		if r.isIPv6Only {
			r.conns6[i] = conn
			r.pconn6s[i] = ipv6.NewPacketConn(conn)
		} else {
			r.conns4[i] = conn
			r.pconn4s[i] = ipv4.NewPacketConn(conn)
		}

		r.configureSocketBuffers(conn, i)
	}

	r.logger.Info("UDP router starting",
		"addr", addr,
		"listeners", numListeners,
		"ipv6Only", r.isIPv6Only,
		"dualStack", false,
		"reusePort", true)

	// Start listener goroutines - each with its own socket
	for i := 0; i < numListeners; i++ {
		r.wg.Add(1)
		if r.isIPv6Only {
			go r.listenerLoop6(i)
		} else {
			go r.listenerLoop4(i)
		}
	}

	// Start expiry goroutine
	r.wg.Add(1)
	go r.expiryLoop()

	r.logger.Debug("all goroutines started", "listeners", numListeners)
	return nil
}

// closeSocketsOnError closes all sockets during startup failure.
func (r *Router) closeSocketsOnError(count int) {
	for i := 0; i < count; i++ {
		if len(r.conns4) > i && r.conns4[i] != nil {
			r.conns4[i].Close()
		}
		if len(r.conns6) > i && r.conns6[i] != nil {
			r.conns6[i].Close()
		}
	}
}

// startDualStack starts the router with both IPv4 and IPv6 listeners.
func (r *Router) startDualStack(numListeners int, port int) error {
	// Use configured addresses
	listenAddr4 := r.cfg.UDP.ListenAddr
	listenAddr6 := r.cfg.UDP.ListenAddrV6

	// Resolve IPv4 address
	addr4 := net.JoinHostPort(listenAddr4, strconv.Itoa(port))
	udpAddr4, err := net.ResolveUDPAddr("udp4", addr4)
	if err != nil {
		return fmt.Errorf("failed to resolve IPv4 address: %w", err)
	}

	// Resolve IPv6 address
	addr6 := net.JoinHostPort(listenAddr6, strconv.Itoa(port))
	udpAddr6, err := net.ResolveUDPAddr("udp6", addr6)
	if err != nil {
		return fmt.Errorf("failed to resolve IPv6 address: %w", err)
	}

	r.logger.Debug("dual-stack addresses resolved",
		"ipv4", addr4, "ipv6", addr6, "port", port)

	// Create IPv4 sockets
	r.conns4 = make([]*net.UDPConn, numListeners)
	r.pconn4s = make([]*ipv4.PacketConn, numListeners)

	for i := 0; i < numListeners; i++ {
		conn, err := r.createReusePortSocket(udpAddr4, false)
		if err != nil {
			r.closeDualStackSockets(i, 0)
			return fmt.Errorf("failed to create IPv4 socket %d: %w", i, err)
		}
		r.conns4[i] = conn
		r.pconn4s[i] = ipv4.NewPacketConn(conn)
		r.configureSocketBuffers(conn, i)

		r.logger.Debug("created IPv4 socket with SO_REUSEPORT",
			"listener", i, "localAddr", conn.LocalAddr().String())
	}

	// Create IPv6 sockets
	r.conns6 = make([]*net.UDPConn, numListeners)
	r.pconn6s = make([]*ipv6.PacketConn, numListeners)

	for i := 0; i < numListeners; i++ {
		conn, err := r.createReusePortSocket(udpAddr6, true)
		if err != nil {
			r.closeDualStackSockets(numListeners, i)
			return fmt.Errorf("failed to create IPv6 socket %d: %w", i, err)
		}
		r.conns6[i] = conn
		r.pconn6s[i] = ipv6.NewPacketConn(conn)
		r.configureSocketBuffers(conn, i)

		r.logger.Debug("created IPv6 socket with SO_REUSEPORT",
			"listener", i, "localAddr", conn.LocalAddr().String())
	}

	r.logger.Info("UDP router starting (dual-stack)",
		"ipv4Addr", addr4,
		"ipv6Addr", addr6,
		"listeners", numListeners,
		"dualStack", true,
		"reusePort", true)

	// Start IPv4 listener goroutines
	for i := 0; i < numListeners; i++ {
		r.wg.Add(1)
		go r.listenerLoop4(i)
	}

	// Start IPv6 listener goroutines
	for i := 0; i < numListeners; i++ {
		r.wg.Add(1)
		go r.listenerLoop6(i)
	}

	// Start expiry goroutine
	r.wg.Add(1)
	go r.expiryLoop()

	r.logger.Debug("all goroutines started",
		"ipv4Listeners", numListeners,
		"ipv6Listeners", numListeners)
	return nil
}

// closeDualStackSockets closes sockets during dual-stack startup failure.
func (r *Router) closeDualStackSockets(ipv4Count, ipv6Count int) {
	for i := 0; i < ipv4Count; i++ {
		if r.conns4[i] != nil {
			r.conns4[i].Close()
		}
	}
	for i := 0; i < ipv6Count; i++ {
		if r.conns6[i] != nil {
			r.conns6[i].Close()
		}
	}
}

// configureSocketBuffers configures the receive and send buffer sizes.
func (r *Router) configureSocketBuffers(conn *net.UDPConn, listenerID int) {
	if r.cfg.Tuning.RecvBufferSize > 0 {
		if err := conn.SetReadBuffer(r.cfg.Tuning.RecvBufferSize); err != nil {
			r.logger.Warn("failed to set receive buffer size", "listener", listenerID, "error", err)
		}
	}
	if r.cfg.Tuning.SendBufferSize > 0 {
		if err := conn.SetWriteBuffer(r.cfg.Tuning.SendBufferSize); err != nil {
			r.logger.Warn("failed to set send buffer size", "listener", listenerID, "error", err)
		}
	}
}

// createReusePortSocket creates a UDP socket with SO_REUSEPORT enabled.
func (r *Router) createReusePortSocket(udpAddr *net.UDPAddr, isIPv6 bool) (*net.UDPConn, error) {
	// Determine socket family
	family := syscall.AF_INET
	if isIPv6 {
		family = syscall.AF_INET6
	}

	// Create raw socket
	fd, err := syscall.Socket(family, syscall.SOCK_DGRAM, syscall.IPPROTO_UDP)
	if err != nil {
		return nil, fmt.Errorf("failed to create socket: %w", err)
	}

	// Set SO_REUSEADDR
	if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1); err != nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("failed to set SO_REUSEADDR: %w", err)
	}

	// Set SO_REUSEPORT
	if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, unix.SO_REUSEPORT, 1); err != nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("failed to set SO_REUSEPORT: %w", err)
	}

	// For IPv6, disable IPV6_V6ONLY to allow IPv4-mapped IPv6 addresses (optional)
	// We explicitly set it to 1 to keep IPv6-only behavior in dual-stack mode
	if isIPv6 {
		if err := syscall.SetsockoptInt(fd, syscall.IPPROTO_IPV6, syscall.IPV6_V6ONLY, 1); err != nil {
			r.logger.Debug("failed to set IPV6_V6ONLY", "error", err)
		}
	}

	// Bind to address
	var sa syscall.Sockaddr
	if isIPv6 {
		sa6 := &syscall.SockaddrInet6{Port: udpAddr.Port}
		copy(sa6.Addr[:], udpAddr.IP.To16())
		sa = sa6
	} else {
		sa4 := &syscall.SockaddrInet4{Port: udpAddr.Port}
		ip4 := udpAddr.IP.To4()
		if ip4 != nil {
			copy(sa4.Addr[:], ip4)
		}
		sa = sa4
	}

	if err := syscall.Bind(fd, sa); err != nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("failed to bind: %w", err)
	}

	// Convert to file and then to net.UDPConn
	file := os.NewFile(uintptr(fd), "udp")
	if file == nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("failed to create file from fd")
	}

	// FilePacketConn takes ownership of the file descriptor
	pc, err := net.FilePacketConn(file)
	file.Close() // Close the file, not the fd (FilePacketConn dups it)
	if err != nil {
		return nil, fmt.Errorf("failed to create packet conn: %w", err)
	}

	udpConn, ok := pc.(*net.UDPConn)
	if !ok {
		pc.Close()
		return nil, fmt.Errorf("unexpected connection type: %T", pc)
	}

	return udpConn, nil
}

// Stop gracefully stops the router.
func (r *Router) Stop() error {
	r.logger.Debug("stopping router")
	r.cancel()

	// Close IPv4 connections
	if len(r.conns4) > 0 {
		r.logger.Debug("closing IPv4 connections", "count", len(r.conns4))
		for i, conn := range r.conns4 {
			if conn != nil {
				r.logger.Debug("closing IPv4 connection", "listener", i)
				_ = conn.Close()
			}
		}
	}

	// Close IPv6 connections
	if len(r.conns6) > 0 {
		r.logger.Debug("closing IPv6 connections", "count", len(r.conns6))
		for i, conn := range r.conns6 {
			if conn != nil {
				r.logger.Debug("closing IPv6 connection", "listener", i)
				_ = conn.Close()
			}
		}
	}

	// Wait for all goroutines to finish
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		r.logger.Debug("router stopped successfully")
		return nil
	case <-time.After(5 * time.Second):
		r.logger.Warn("timeout waiting for router to stop")
		return fmt.Errorf("timeout waiting for router to stop")
	}
}

// Stats returns the current statistics.
func (r *Router) Stats() *stats.RouterStats {
	return r.stats
}

// PoolStats returns pool statistics (gets, puts, blocks) from all pools.
func (r *Router) PoolStats() (gets, puts, blocks uint64) {
	for _, pool := range r.pools4 {
		if pool != nil {
			g, p, b := pool.Stats()
			gets += g
			puts += p
			blocks += b
		}
	}
	for _, pool := range r.pools6 {
		if pool != nil {
			g, p, b := pool.Stats()
			gets += g
			puts += p
			blocks += b
		}
	}
	return
}

// listenerLoop4 is the IPv4 listener loop.
func (r *Router) listenerLoop4(id int) {
	defer r.wg.Done()

	pool := r.pools4[id]
	conn := r.conns4[id]

	r.logger.Debug("IPv4 listener starting", "id", id, "localAddr", conn.LocalAddr().String())

	msgs := make([]ipv4.Message, 1)
	bufferSlice := make([][]byte, 1)
	msgs[0].Buffers = bufferSlice

	for {
		pkt := pool.Get()
		bufferSlice[0] = pkt.Data[:]
		msgs[0].N = 0

		n, err := r.pconn4s[id].ReadBatch(msgs, 0)

		if err != nil || n == 0 {
			pool.Put(pkt)
			if r.ctx.Err() != nil {
				return
			}
			if err != nil {
				r.logger.Debug("IPv4 read error", "listener", id, "error", err)
			}
			continue
		}

		pktLen := msgs[0].N
		pkt.Len = pktLen

		srcAddr, ok := msgs[0].Addr.(*net.UDPAddr)
		if !ok {
			r.logger.Debug("unexpected address type in IPv4 listener", "type", fmt.Sprintf("%T", msgs[0].Addr))
			pool.Put(pkt)
			continue
		}
		pkt.SetSrcFromUDPAddr(srcAddr)

		pkt.Timestamp = time.Now().UnixNano()
		r.stats.PacketsReceived.Inc()
		r.stats.ReceivedLengths.Record(pktLen)

		if stun.IsSTUN(pkt.Data[:pktLen]) {
			r.handleSTUN4(pkt, pool, srcAddr, id)
			continue
		}

		r.processDataPacket(pkt, pool, srcAddr)
	}
}

// listenerLoop6 is the IPv6 listener loop for dual-stack mode.
func (r *Router) listenerLoop6(id int) {
	defer r.wg.Done()

	pool := r.pools6[id]
	conn := r.conns6[id]

	r.logger.Debug("IPv6 listener starting", "id", id, "localAddr", conn.LocalAddr().String())

	msgs := make([]ipv6.Message, 1)
	bufferSlice := make([][]byte, 1)
	msgs[0].Buffers = bufferSlice

	for {
		pkt := pool.Get()
		bufferSlice[0] = pkt.Data[:]
		msgs[0].N = 0

		n, err := r.pconn6s[id].ReadBatch(msgs, 0)

		if err != nil || n == 0 {
			pool.Put(pkt)
			if r.ctx.Err() != nil {
				return
			}
			if err != nil {
				r.logger.Debug("IPv6 read error", "listener", id, "error", err)
			}
			continue
		}

		pktLen := msgs[0].N
		pkt.Len = pktLen

		srcAddr, ok := msgs[0].Addr.(*net.UDPAddr)
		if !ok {
			r.logger.Debug("unexpected address type in IPv6 listener", "type", fmt.Sprintf("%T", msgs[0].Addr))
			pool.Put(pkt)
			continue
		}
		pkt.SetSrcFromUDPAddr(srcAddr)

		pkt.Timestamp = time.Now().UnixNano()
		r.stats.PacketsReceived.Inc()
		r.stats.ReceivedLengths.Record(pktLen)

		if stun.IsSTUN(pkt.Data[:pktLen]) {
			r.handleSTUN6(pkt, pool, srcAddr, id)
			continue
		}

		r.processDataPacket(pkt, pool, srcAddr)
	}
}

// processDataPacket handles a non-STUN data packet (shared between IPv4/IPv6).
func (r *Router) processDataPacket(pkt *buffer.Packet, pool *buffer.Pool, srcAddr *net.UDPAddr) {
	b, found := r.store.LookupByAuthenticatedAddr(srcAddr)
	if !found {
		r.logger.Debug("data packet from unauthenticated source",
			"srcAddr", srcAddr.String(),
			"pktLen", pkt.Len)
		pool.Put(pkt)
		r.stats.PacketsDropped.Inc()
		return
	}

	if b.ServerConn == nil {
		r.logger.Debug("data packet dropped - server hasn't done STUN yet",
			"sessionId", b.SessionID,
			"srcAddr", srcAddr.String())
		pool.Put(pkt)
		r.stats.PacketsDropped.Inc()
		return
	}

	r.logger.Debug("forwarding data packet to server",
		"sessionId", b.SessionID,
		"from", srcAddr.String(),
		"len", pkt.Len,
		"destAddr", addrString(b.DestAddr))
	_, writeErr := b.ServerConn.Write(pkt.Data[:pkt.Len])
	pool.Put(pkt)

	if writeErr != nil {
		r.stats.ForwardErrors.Inc()
		r.stats.ConnectionsCanceled.Inc()
		return
	}

	b.TouchActivity()
	r.stats.PacketsForwarded.Inc()
	r.stats.ForwardedLengths.Record(pkt.Len)
}

// handleSTUN4 processes a STUN packet received on an IPv4 listener.
func (r *Router) handleSTUN4(pkt *buffer.Packet, pool *buffer.Pool, srcAddr *net.UDPAddr, listenerID int) {
	r.handleSTUNWithIPVersion(pkt, pool, srcAddr, listenerID, false)
}

// handleSTUN6 processes a STUN packet received on an IPv6 listener.
func (r *Router) handleSTUN6(pkt *buffer.Packet, pool *buffer.Pool, srcAddr *net.UDPAddr, listenerID int) {
	r.handleSTUNWithIPVersion(pkt, pool, srcAddr, listenerID, true)
}

// handleSTUNWithIPVersion wraps handleSTUN with IP version awareness for socket selection.
func (r *Router) handleSTUNWithIPVersion(pkt *buffer.Packet, pool *buffer.Pool, srcAddr *net.UDPAddr, listenerID int, isIPv6 bool) {
	// Use the main handleSTUN logic but with isIPv6 awareness for response socket
	// Note: handleSTUN uses r.isIPv6Only for socket selection, so we need to handle dual-stack here
	defer pool.Put(pkt)
	r.stats.STUNRequests.Inc()

	r.logger.Debug("processing STUN packet",
		"from", srcAddr.String(),
		"size", pkt.Len,
		"isIPv6", isIPv6)

	// Parse STUN message
	msg, err := stun.Parse(pkt.Data[:pkt.Len])
	if err != nil {
		r.logger.Debug("failed to parse STUN",
			"from", srcAddr.String(),
			"error", err,
			"firstBytes", hex.EncodeToString(pkt.Data[:min(pkt.Len, 20)]))
		r.stats.STUNRejected.Inc()
		return
	}

	r.logger.Debug("parsed STUN message",
		"from", srcAddr.String(),
		"type", stun.MessageTypeString(msg.Type),
		"transactionId", hex.EncodeToString(msg.TransactionID[:]),
		"hasIntegrity", msg.HasIntegrity)

	// Only handle Binding Requests
	if !msg.IsBindingRequest() {
		r.logger.Debug("ignoring non-binding STUN message",
			"from", srcAddr.String(),
			"type", stun.MessageTypeString(msg.Type))
		return
	}

	// Extract local ufrag to find binding
	localUfrag := msg.GetLocalUfrag()
	r.logger.Debug("extracted ufrag from STUN",
		"from", srcAddr.String(),
		"ufrag", localUfrag,
		"fullUsername", msg.GetUsername())

	if localUfrag == "" {
		r.logger.Debug("STUN binding request missing username",
			"from", srcAddr.String())
		r.stats.STUNRejected.Inc()
		return
	}

	// Look up binding by ufrag
	b, err := r.store.GetByUfrag(r.ctx, localUfrag)
	if err != nil {
		r.logger.Debug("binding not found for ufrag",
			"from", srcAddr.String(),
			"ufrag", localUfrag,
			"error", err)
		r.stats.STUNRejected.Inc()
		return
	}

	r.logger.Debug("found binding for ufrag",
		"ufrag", localUfrag,
		"sessionId", b.SessionID,
		"state", b.State,
		"destAddr", addrString(b.DestAddr),
		"clientAddr", addrString(b.ClientAddr),
		"serverAddr", addrString(b.ServerAddr))

	// Validate MESSAGE-INTEGRITY
	if err := stun.ValidateIntegrity(msg, []byte(b.Password)); err != nil {
		r.logger.Debug("STUN integrity check failed",
			"from", srcAddr.String(),
			"ufrag", localUfrag,
			"sessionId", b.SessionID,
			"error", err)
		r.stats.STUNRejected.Inc()
		return
	}

	r.logger.Debug("STUN integrity validated",
		"from", srcAddr.String(),
		"ufrag", localUfrag,
		"sessionId", b.SessionID)

	r.stats.STUNValidated.Inc()

	// Determine if this is a new authenticated source
	isNewAuth := !b.IsAuthenticated(srcAddr)

	if isNewAuth {
		// Add to authenticated addresses
		if err := r.store.AddAuthenticatedAddr(r.ctx, b.SessionID, srcAddr); err != nil {
			r.logger.Error("failed to add authenticated addr",
				"sessionId", b.SessionID,
				"addr", srcAddr.String(),
				"error", err)
			return
		}

		authCount := b.GetAuthenticatedCount()

		// First STUN = Server (Backend) - setup connected socket
		// Second STUN = Client (Browser) - record client address
		if authCount == 1 {
			// First authenticated = Server
			serverAddr := &net.UDPAddr{
				IP:   make(net.IP, len(srcAddr.IP)),
				Port: srcAddr.Port,
			}
			copy(serverAddr.IP, srcAddr.IP)

			if err := r.store.SetServerAddr(r.ctx, b.SessionID, serverAddr); err != nil {
				r.logger.Error("failed to set server addr",
					"sessionId", b.SessionID,
					"addr", serverAddr.String(),
					"error", err)
				return
			}

			b.DestAddr = serverAddr

			// Setup connected socket to backend's actual address
			if err := r.setupConnectedSocketWithIPVersion(b, listenerID, isIPv6); err != nil {
				r.logger.Error("failed to setup connected socket",
					"sessionId", b.SessionID,
					"destAddr", addrString(b.DestAddr),
					"error", err)
			}

			r.logger.Info("server bound (first STUN)",
				"sessionId", b.SessionID,
				"serverAddr", serverAddr.String(),
				"destAddr", addrString(b.DestAddr))

		} else if authCount == 2 {
			// Second authenticated = Client (Browser)
			clientAddr := &net.UDPAddr{
				IP:   make(net.IP, len(srcAddr.IP)),
				Port: srcAddr.Port,
			}
			copy(clientAddr.IP, srcAddr.IP)

			if err := r.store.SetClientAddr(r.ctx, b.SessionID, clientAddr); err != nil {
				r.logger.Error("failed to set client addr",
					"sessionId", b.SessionID,
					"addr", clientAddr.String(),
					"error", err)
				return
			}

			r.stats.ActiveClients.Inc()
			r.logger.Info("client bound (second STUN)",
				"sessionId", b.SessionID,
				"clientAddr", clientAddr.String())
		} else {
			r.logger.Info("additional STUN authenticated",
				"sessionId", b.SessionID,
				"addr", srcAddr.String(),
				"totalAuthenticated", authCount)
		}
	} else {
		r.logger.Debug("STUN re-authenticated (already known)",
			"sessionId", b.SessionID,
			"addr", srcAddr.String())
	}

	// Check if this STUN is from backend
	isFromServer := b.ServerAddr != nil &&
		b.ServerAddr.IP.Equal(srcAddr.IP) &&
		b.ServerAddr.Port == srcAddr.Port

	if isFromServer {
		// Backend - respond with router's public address for ICE candidates
		// Use appropriate public address based on IP version
		publicAddrStr := r.cfg.UDP.PublicAddr
		if isIPv6 && r.cfg.UDP.PublicAddrV6 != "" {
			publicAddrStr = r.cfg.UDP.PublicAddrV6
		}

		publicIP := net.ParseIP(publicAddrStr)
		if publicIP == nil {
			r.logger.Error("invalid public address configured",
				"publicAddr", publicAddrStr)
			return
		}
		var ip []byte
		if ipv4 := publicIP.To4(); ipv4 != nil {
			ip = ipv4
		} else {
			ip = publicIP.To16()
		}
		responseAddr := stun.Candidate{
			IP:   ip,
			Port: uint16(r.cfg.UDP.ListenPort),
		}

		r.logger.Debug("building STUN response for server",
			"to", srcAddr.String(),
			"responseAddr", fmt.Sprintf("%s:%d", net.IP(ip).String(), r.cfg.UDP.ListenPort))

		resp, err := stun.BuildBindingResponse(msg, []stun.Candidate{responseAddr}, b.Password)
		if err != nil {
			r.logger.Error("failed to build STUN response",
				"to", srcAddr.String(),
				"error", err)
			return
		}

		// Send response back to Backend via appropriate socket
		var writeErr error
		if isIPv6 {
			_, writeErr = r.pconn6s[listenerID].WriteTo(resp, nil, srcAddr)
		} else {
			_, writeErr = r.pconn4s[listenerID].WriteTo(resp, nil, srcAddr)
		}
		if writeErr != nil {
			r.logger.Error("failed to send STUN response to server",
				"to", srcAddr.String(),
				"error", writeErr)
			return
		}

		r.logger.Debug("STUN response sent to server",
			"to", srcAddr.String(),
			"size", len(resp))
	} else {
		// Browser (client) - forward the STUN packet to backend for it to respond
		if b.ServerConn == nil {
			r.logger.Warn("cannot forward client STUN - no server connection",
				"sessionId", b.SessionID,
				"from", srcAddr.String())
			return
		}

		r.logger.Debug("forwarding client STUN to server",
			"sessionId", b.SessionID,
			"from", srcAddr.String(),
			"destAddr", addrString(b.DestAddr),
			"size", pkt.Len)

		// Forward the original STUN packet to backend
		_, writeErr := b.ServerConn.Write(pkt.Data[:pkt.Len])
		if writeErr != nil {
			r.logger.Error("failed to forward STUN to server",
				"sessionId", b.SessionID,
				"from", srcAddr.String(),
				"error", writeErr)
			r.stats.ForwardErrors.Inc()
			return
		}

		r.stats.PacketsForwarded.Inc()
		r.logger.Debug("client STUN forwarded to server",
			"sessionId", b.SessionID,
			"from", srcAddr.String())
	}
}

// handleSTUN processes a STUN packet and validates credentials.
func (r *Router) handleSTUN(pkt *buffer.Packet, pool *buffer.Pool, srcAddr *net.UDPAddr, listenerID int) {
	defer pool.Put(pkt)
	r.stats.STUNRequests.Inc()

	r.logger.Debug("processing STUN packet",
		"from", srcAddr.String(),
		"size", pkt.Len)

	// Parse STUN message
	msg, err := stun.Parse(pkt.Data[:pkt.Len])
	if err != nil {
		r.logger.Debug("failed to parse STUN",
			"from", srcAddr.String(),
			"error", err,
			"firstBytes", hex.EncodeToString(pkt.Data[:min(pkt.Len, 20)]))
		r.stats.STUNRejected.Inc()
		return
	}

	r.logger.Debug("parsed STUN message",
		"from", srcAddr.String(),
		"type", stun.MessageTypeString(msg.Type),
		"transactionId", hex.EncodeToString(msg.TransactionID[:]),
		"hasIntegrity", msg.HasIntegrity)

	// Only handle Binding Requests
	if !msg.IsBindingRequest() {
		r.logger.Debug("ignoring non-binding STUN message",
			"from", srcAddr.String(),
			"type", stun.MessageTypeString(msg.Type))
		return
	}

	// Extract local ufrag to find binding
	localUfrag := msg.GetLocalUfrag()
	r.logger.Debug("extracted ufrag from STUN",
		"from", srcAddr.String(),
		"ufrag", localUfrag,
		"fullUsername", msg.GetUsername())

	if localUfrag == "" {
		r.logger.Debug("STUN binding request missing username",
			"from", srcAddr.String())
		r.stats.STUNRejected.Inc()
		return
	}

	// Look up binding by ufrag
	b, err := r.store.GetByUfrag(r.ctx, localUfrag)
	if err != nil {
		r.logger.Debug("binding not found for ufrag",
			"from", srcAddr.String(),
			"ufrag", localUfrag,
			"error", err)
		r.stats.STUNRejected.Inc()
		return
	}

	r.logger.Debug("found binding for ufrag",
		"ufrag", localUfrag,
		"sessionId", b.SessionID,
		"state", b.State,
		"destAddr", addrString(b.DestAddr),
		"clientAddr", addrString(b.ClientAddr),
		"serverAddr", addrString(b.ServerAddr))

	// Validate MESSAGE-INTEGRITY
	if err := stun.ValidateIntegrity(msg, []byte(b.Password)); err != nil {
		r.logger.Debug("STUN integrity check failed",
			"from", srcAddr.String(),
			"ufrag", localUfrag,
			"sessionId", b.SessionID,
			"error", err)
		r.stats.STUNRejected.Inc()
		return
	}

	r.logger.Debug("STUN integrity validated",
		"from", srcAddr.String(),
		"ufrag", localUfrag,
		"sessionId", b.SessionID)

	r.stats.STUNValidated.Inc()

	// Determine if this is a new authenticated source
	isNewAuth := !b.IsAuthenticated(srcAddr)

	if isNewAuth {
		// Add to authenticated addresses
		if err := r.store.AddAuthenticatedAddr(r.ctx, b.SessionID, srcAddr); err != nil {
			r.logger.Error("failed to add authenticated addr",
				"sessionId", b.SessionID,
				"addr", srcAddr.String(),
				"error", err)
			return
		}

		authCount := b.GetAuthenticatedCount()

		// First STUN = Server (Backend) - setup connected socket
		// Second STUN = Client (Browser) - record client address
		if authCount == 1 {
			// First authenticated = Server
			// Copy address for storage - this is the ACTUAL address the backend sent STUN from
			serverAddr := &net.UDPAddr{
				IP:   make(net.IP, len(srcAddr.IP)),
				Port: srcAddr.Port,
			}
			copy(serverAddr.IP, srcAddr.IP)

			if err := r.store.SetServerAddr(r.ctx, b.SessionID, serverAddr); err != nil {
				r.logger.Error("failed to set server addr",
					"sessionId", b.SessionID,
					"addr", serverAddr.String(),
					"error", err)
				return
			}

			// Use the STUN source address (backend's actual pod IP:port) as the destination
			// for the connected socket. The HTTP binding's destAddr might be a node IP
			// which doesn't route correctly.
			b.DestAddr = serverAddr

			// Setup connected socket to backend's actual address (from STUN source)
			if err := r.setupConnectedSocket(b, listenerID); err != nil {
				r.logger.Error("failed to setup connected socket",
					"sessionId", b.SessionID,
					"destAddr", addrString(b.DestAddr),
					"error", err)
				// Continue anyway - STUN response still works
			}

			r.logger.Info("server bound (first STUN)",
				"sessionId", b.SessionID,
				"serverAddr", serverAddr.String(),
				"destAddr", addrString(b.DestAddr))

		} else if authCount == 2 {
			// Second authenticated = Client (Browser)
			// Copy address for storage
			clientAddr := &net.UDPAddr{
				IP:   make(net.IP, len(srcAddr.IP)),
				Port: srcAddr.Port,
			}
			copy(clientAddr.IP, srcAddr.IP)

			if err := r.store.SetClientAddr(r.ctx, b.SessionID, clientAddr); err != nil {
				r.logger.Error("failed to set client addr",
					"sessionId", b.SessionID,
					"addr", clientAddr.String(),
					"error", err)
				return
			}

			r.stats.ActiveClients.Inc()
			r.logger.Info("client bound (second STUN)",
				"sessionId", b.SessionID,
				"clientAddr", clientAddr.String())
		} else {
			r.logger.Info("additional STUN authenticated",
				"sessionId", b.SessionID,
				"addr", srcAddr.String(),
				"totalAuthenticated", authCount)
		}
	} else {
		r.logger.Debug("STUN re-authenticated (already known)",
			"sessionId", b.SessionID,
			"addr", srcAddr.String())
	}

	// Check if this STUN is from backend by comparing with stored serverAddr
	isFromServer := b.ServerAddr != nil &&
		b.ServerAddr.IP.Equal(srcAddr.IP) &&
		b.ServerAddr.Port == srcAddr.Port

	if isFromServer {
		// Backend - respond with router's public address for ICE candidates
		publicIP := net.ParseIP(r.cfg.UDP.PublicAddr)
		if publicIP == nil {
			r.logger.Error("invalid public address configured",
				"publicAddr", r.cfg.UDP.PublicAddr)
			return
		}
		var ip []byte
		if ipv4 := publicIP.To4(); ipv4 != nil {
			ip = ipv4
		} else {
			ip = publicIP.To16()
		}
		responseAddr := stun.Candidate{
			IP:   ip,
			Port: uint16(r.cfg.UDP.ListenPort),
		}

		r.logger.Debug("building STUN response for server",
			"to", srcAddr.String(),
			"responseAddr", fmt.Sprintf("%s:%d", net.IP(ip).String(), r.cfg.UDP.ListenPort))

		resp, err := stun.BuildBindingResponse(msg, []stun.Candidate{responseAddr}, b.Password)
		if err != nil {
			r.logger.Error("failed to build STUN response",
				"to", srcAddr.String(),
				"error", err)
			return
		}

		// Send response back to Backend
		var writeErr error
		if r.isIPv6Only {
			_, writeErr = r.pconn6s[listenerID].WriteTo(resp, nil, srcAddr)
		} else {
			_, writeErr = r.pconn4s[listenerID].WriteTo(resp, nil, srcAddr)
		}
		if writeErr != nil {
			r.logger.Error("failed to send STUN response to server",
				"to", srcAddr.String(),
				"error", writeErr)
			return
		}

		r.logger.Debug("STUN response sent to server",
			"to", srcAddr.String(),
			"size", len(resp))
	} else {
		// Browser (client) - forward the STUN packet to backend for it to respond
		if b.ServerConn == nil {
			r.logger.Warn("cannot forward client STUN - no server connection",
				"sessionId", b.SessionID,
				"from", srcAddr.String())
			return
		}

		r.logger.Debug("forwarding client STUN to server",
			"sessionId", b.SessionID,
			"from", srcAddr.String(),
			"destAddr", addrString(b.DestAddr),
			"size", pkt.Len)

		// Forward the original STUN packet to backend
		_, writeErr := b.ServerConn.Write(pkt.Data[:pkt.Len])
		if writeErr != nil {
			r.logger.Error("failed to forward STUN to server",
				"sessionId", b.SessionID,
				"from", srcAddr.String(),
				"error", writeErr)
			r.stats.ForwardErrors.Inc()
			return
		}

		r.stats.PacketsForwarded.Inc()
		r.logger.Debug("client STUN forwarded to server",
			"sessionId", b.SessionID,
			"from", srcAddr.String())
	}
}

// setupConnectedSocket creates a connected UDP socket to the server and starts
// the return path goroutine. This is called when the backend does STUN.
// We connect to backend's internal destAddr (the router is in the same private network).
// The return goroutine reads from the connected socket and forwards to the client.
func (r *Router) setupConnectedSocket(b *binding.Binding, listenerID int) error {
	return r.setupConnectedSocketWithIPVersion(b, listenerID, r.isIPv6Only)
}

// setupConnectedSocketWithIPVersion creates a connected UDP socket with explicit IP version.
func (r *Router) setupConnectedSocketWithIPVersion(b *binding.Binding, listenerID int, isIPv6 bool) error {
	// Connect to Kit's internal address (router is in same private network)
	conn, err := net.DialUDP("udp", nil, b.DestAddr)
	if err != nil {
		return fmt.Errorf("failed to dial server at %s: %w", b.DestAddr.String(), err)
	}

	// Pre-allocate return buffer (one allocation per binding, not per packet)
	returnBuf := make([]byte, config.MaxPacketSize)

	// Create context for this binding's return goroutine
	ctx, cancel := context.WithCancel(r.ctx)

	// Store in binding
	b.ServerConn = conn
	b.ReturnBuf = returnBuf
	b.ReturnCancel = cancel

	// Start return path goroutine
	// Note: clientAddr is nil until client does STUN (second authenticated STUN request)
	r.wg.Add(1)
	go r.returnLoopWithIPVersion(ctx, b, listenerID, isIPv6)

	r.logger.Info("connected socket established",
		"sessionId", b.SessionID,
		"destAddr", b.DestAddr.String(),
		"connLocalAddr", conn.LocalAddr().String())

	return nil
}

// returnLoop reads from the connected socket and forwards packets to the client.
// This runs one goroutine per active binding.
// clientAddr is set when the client (browser) does STUN (the second authenticated STUN request).
func (r *Router) returnLoop(ctx context.Context, b *binding.Binding, listenerID int) {
	r.returnLoopWithIPVersion(ctx, b, listenerID, r.isIPv6Only)
}

// returnLoopWithIPVersion reads from the connected socket and forwards packets to the client.
// Uses explicit IP version for socket selection (needed for dual-stack mode).
func (r *Router) returnLoopWithIPVersion(ctx context.Context, b *binding.Binding, listenerID int, isIPv6 bool) {
	defer r.wg.Done()

	conn := b.ServerConn
	buf := b.ReturnBuf

	r.logger.Debug("return loop started",
		"sessionId", b.SessionID,
		"serverAddr", b.DestAddr.String(),
		"connLocalAddr", conn.LocalAddr().String(),
		"isIPv6", isIPv6)

	for {
		// Check context first
		select {
		case <-ctx.Done():
			r.logger.Debug("return loop stopping", "sessionId", b.SessionID)
			return
		default:
		}

		// Set read deadline to allow context checking
		_ = conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))

		n, err := conn.Read(buf)
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				continue // Normal timeout, check context
			}
			if ctx.Err() != nil {
				return
			}
			// Connection closed or other error
			r.logger.Warn("return loop read error",
				"sessionId", b.SessionID,
				"error", err)
			r.stats.ForwardErrors.Inc()
			continue
		}

		if n == 0 {
			continue
		}

		// Get client address (set by second STUN = client/browser)
		clientAddr := b.ClientAddr
		if clientAddr == nil {
			// Client hasn't done STUN yet, drop return packet
			r.logger.Debug("return loop dropping packet - client hasn't done STUN yet",
				"sessionId", b.SessionID,
				"len", n)
			r.stats.PacketsDropped.Inc()
			continue
		}

		r.stats.PacketsReceived.Inc()
		r.stats.ReceivedLengths.Record(n)

		// Forward to client using the appropriate listener socket
		// In dual-stack mode, we need to match the socket to the client's address family
		var writeErr error
		clientIsIPv6 := clientAddr.IP.To4() == nil
		if r.isDualStack {
			// Dual-stack: choose socket based on client address family
			if clientIsIPv6 {
				_, writeErr = r.pconn6s[listenerID].WriteTo(buf[:n], nil, clientAddr)
			} else {
				_, writeErr = r.pconn4s[listenerID].WriteTo(buf[:n], nil, clientAddr)
			}
		} else if isIPv6 {
			_, writeErr = r.pconn6s[listenerID].WriteTo(buf[:n], nil, clientAddr)
		} else {
			_, writeErr = r.pconn4s[listenerID].WriteTo(buf[:n], nil, clientAddr)
		}

		if writeErr != nil {
			r.logger.Warn("return loop write error",
				"sessionId", b.SessionID,
				"clientAddr", clientAddr.String(),
				"error", writeErr)
			r.stats.ForwardErrors.Inc()
			continue
		}

		// Update activity timestamp for idle timeout tracking
		b.TouchActivity()

		r.stats.PacketsForwarded.Inc()
		r.stats.ForwardedLengths.Record(n)
	}
}

// expiryLoop periodically cleans up expired bindings.
func (r *Router) expiryLoop() {
	defer r.wg.Done()

	r.logger.Debug("expiry loop started", "interval", "30s")

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.ctx.Done():
			r.logger.Debug("expiry loop stopping", "reason", "context cancelled")
			return
		case <-ticker.C:
			r.logger.Debug("checking for expired bindings")
			result, err := r.store.ExpireOld(r.ctx)
			if err != nil {
				r.logger.Error("failed to expire bindings", "error", err)
				continue
			}
			if result.TotalExpired > 0 {
				r.logger.Info("expired bindings",
					"total", result.TotalExpired,
					"withClients", result.ClientsExpired)
				// Only decrease active clients for bindings that had clients connected
				if result.ClientsExpired > 0 {
					r.stats.ActiveClients.Add(int64(-result.ClientsExpired))
				}
			} else {
				r.logger.Debug("no expired bindings found")
			}
		}
	}
}

// addrString safely converts a UDP address to string, handling nil.
func addrString(addr *net.UDPAddr) string {
	if addr == nil {
		return "<nil>"
	}
	return addr.String()
}

// min returns the minimum of two integers.
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
