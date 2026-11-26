// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

const (
	defaultLocalForwardRemoteDialAttempts = 5
	defaultLocalForwardRemoteDialDelay    = 250 * time.Millisecond
	defaultLocalForwardTCPKeepAlive       = 30 * time.Second
)

// LocalForwardRequest describes a Dante-owned SSH TCP tunnel. The listener is
// intentionally local-only by default so tasks can reach private remote
// services without exposing them directly outside the Dante process.
type LocalForwardRequest struct {
	LocalHost  string
	LocalPort  int
	RemoteHost string
	RemotePort int
	DryRun     bool

	RemoteDialAttempts int
	RemoteDialDelay    time.Duration
}

// LocalForward owns a local listener and borrows the SSH client used to reach
// the remote endpoint. Callers remain responsible for the SSH client lifetime.
type LocalForward struct {
	listener   net.Listener
	clientMu   sync.Mutex
	client     Client
	done       chan struct{}
	dryRun     bool
	closeOnce  sync.Once
	closed     bool
	localAddr  string
	localPort  int
	remoteAddr string
}

// StartLocalForward starts a local TCP listener and forwards accepted
// connections through the provided SSH client to a remote host:port. In dry-run
// mode it records the intent without opening sockets or using the SSH client.
func StartLocalForward(client Client, req LocalForwardRequest) (*LocalForward, error) {
	req = normalizeLocalForwardRequest(req)
	if err := validateLocalForwardRequest(req); err != nil {
		return nil, err
	}
	if req.DryRun || dante_exec.DefaultExecMode == "dry-run" {
		local := net.JoinHostPort(req.LocalHost, strconv.Itoa(req.LocalPort))
		remote := net.JoinHostPort(req.RemoteHost, strconv.Itoa(req.RemotePort))
		if err := dante_exec.RecordActionEvent("ssh local forward", map[string]interface{}{
			"local":  local,
			"remote": remote,
		}); err != nil {
			return nil, err
		}
		log.Info("dry-run: would start SSH local forward", "local", local, "remote", remote)
		return &LocalForward{
			dryRun:     true,
			client:     client,
			done:       make(chan struct{}),
			localAddr:  local,
			localPort:  req.LocalPort,
			remoteAddr: remote,
		}, nil
	}
	if client == nil {
		return nil, errors.New("ssh client is required for local forward")
	}

	listener, err := net.Listen("tcp", net.JoinHostPort(req.LocalHost, strconv.Itoa(req.LocalPort)))
	if err != nil {
		return nil, fmt.Errorf("failed to listen for SSH local forward: %w", err)
	}

	forward := &LocalForward{
		listener:   listener,
		client:     client,
		done:       make(chan struct{}),
		localAddr:  listener.Addr().String(),
		remoteAddr: net.JoinHostPort(req.RemoteHost, strconv.Itoa(req.RemotePort)),
	}
	if tcpAddr, ok := listener.Addr().(*net.TCPAddr); ok {
		forward.localPort = tcpAddr.Port
	}

	go forward.serve(req)
	log.Info("SSH local forward started", "local", forward.localAddr, "remote", net.JoinHostPort(req.RemoteHost, strconv.Itoa(req.RemotePort)))
	return forward, nil
}

// StartLocalForwardUnlessSelfLoop starts a local forward unless the tunnel it
// describes would loop back to its own listener, in which case it returns a nil
// forward. That happens when targetHost names the machine Dante runs on and the
// request names one socket on both ends: the remote helper publishing that port
// has already bound this machine's loopback, so the listener would fail with
// "address already in use" and the tunnel would carry traffic to itself.
// Skipping is gated on the target rather than on whether the port answers,
// because against a remote target an occupied local port is a genuine conflict
// that must keep failing loudly instead of silently proxying to whatever else
// is listening. Dry-run keeps the unconditional recording path so action logs
// stay independent of the target.
func StartLocalForwardUnlessSelfLoop(client Client, req LocalForwardRequest, targetHost string) (*LocalForward, error) {
	normalized := normalizeLocalForwardRequest(req)
	if err := validateLocalForwardRequest(normalized); err != nil {
		return nil, err
	}
	dryRun := normalized.DryRun || dante_exec.DefaultExecMode == "dry-run"
	if !dryRun && TargetsThisHost(targetHost) && namesOneSocket(normalized) {
		log.Notice("Reusing the listener already serving this endpoint instead of starting an SSH local forward",
			"local", net.JoinHostPort(normalized.LocalHost, strconv.Itoa(normalized.LocalPort)),
			"remote", net.JoinHostPort(normalized.RemoteHost, strconv.Itoa(normalized.RemotePort)),
			"target", targetHost)
		return nil, nil
	}
	return StartLocalForward(client, req)
}

// TargetsThisHost reports whether an SSH target host names the machine Dante is
// running on. Only literal loopback forms count. Names are deliberately not
// resolved: an SSM tunnel or a jump host makes a remote target reachable
// through this machine's loopback, so anything beyond a literal would read a
// genuinely remote target as local. An empty host reads as remote for the same
// reason, leaving callers on the side that keeps failures visible.
func TargetsThisHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	if bare, _, err := net.SplitHostPort(host); err == nil {
		host = bare
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// namesOneSocket compares loopback addresses without resolving hostnames.
// localhost follows the IPv4 loopback convention used by endpoint helpers;
// other loopback IPs and address families still identify different sockets.
func namesOneSocket(req LocalForwardRequest) bool {
	if req.LocalPort != req.RemotePort {
		return false
	}
	local := loopbackSocketIP(req.LocalHost)
	remote := loopbackSocketIP(req.RemoteHost)
	return local != nil && remote != nil && local.Equal(remote)
}

func loopbackSocketIP(host string) net.IP {
	host = strings.TrimSpace(host)
	if strings.EqualFold(host, "localhost") {
		return net.IPv4(127, 0, 0, 1)
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil || !ip.IsLoopback() {
		return nil
	}
	return ip
}

func normalizeLocalForwardRequest(req LocalForwardRequest) LocalForwardRequest {
	if req.LocalHost == "" {
		req.LocalHost = "127.0.0.1"
	}
	if req.RemoteHost == "" {
		req.RemoteHost = "127.0.0.1"
	}
	if req.RemoteDialAttempts <= 0 {
		req.RemoteDialAttempts = defaultLocalForwardRemoteDialAttempts
	}
	if req.RemoteDialDelay <= 0 {
		req.RemoteDialDelay = defaultLocalForwardRemoteDialDelay
	}
	return req
}

func validateLocalForwardRequest(req LocalForwardRequest) error {
	if req.LocalPort < 0 || req.LocalPort > 65535 {
		return fmt.Errorf("local port must be between 0 and 65535")
	}
	if req.RemotePort <= 0 || req.RemotePort > 65535 {
		return fmt.Errorf("remote port must be between 1 and 65535")
	}
	return nil
}

func (f *LocalForward) serve(req LocalForwardRequest) {
	for {
		conn, err := f.listener.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Warn("SSH local forward listener stopped", "local", f.localAddr, "error", err)
			}
			return
		}
		go f.forwardConnection(conn, req)
	}
}

func (f *LocalForward) forwardConnection(local net.Conn, req LocalForwardRequest) {
	defer local.Close()
	configureTCPKeepAlive(local)

	remote, err := f.dialRemoteWithRetry(req)
	if err != nil {
		log.Warn("SSH local forward remote dial failed", "remote", f.remoteAddr, "attempts", req.RemoteDialAttempts, "error", err)
		return
	}
	defer remote.Close()
	configureTCPKeepAlive(remote)

	var wg sync.WaitGroup
	wg.Add(2)
	go copyAndCloseWrite(&wg, remote, local)
	go copyAndCloseWrite(&wg, local, remote)
	wg.Wait()
}

func (f *LocalForward) dialRemoteWithRetry(req LocalForwardRequest) (net.Conn, error) {
	var lastErr error
	for attempt := 1; attempt <= req.RemoteDialAttempts; attempt++ {
		if f.isClosed() {
			return nil, errors.New("local forward is closed")
		}
		client := f.currentClient()
		if client == nil {
			lastErr = errors.New("ssh client is not connected")
		} else if remote, err := client.Dial("tcp", f.remoteAddr); err == nil {
			return remote, nil
		} else {
			lastErr = err
		}
		if attempt < req.RemoteDialAttempts {
			log.Debug("Retrying SSH local forward remote dial", "remote", f.remoteAddr, "attempt", attempt, "error", lastErr)
			select {
			case <-f.done:
				return nil, errors.New("local forward is closed")
			case <-time.After(req.RemoteDialDelay):
			}
		}
	}
	return nil, lastErr
}

func configureTCPKeepAlive(conn net.Conn) {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return
	}
	_ = tcp.SetKeepAlive(true)
	_ = tcp.SetKeepAlivePeriod(defaultLocalForwardTCPKeepAlive)
}

func copyAndCloseWrite(wg *sync.WaitGroup, dst net.Conn, src net.Conn) {
	defer wg.Done()
	_, _ = io.Copy(dst, src)
	if c, ok := dst.(interface{ CloseWrite() error }); ok {
		_ = c.CloseWrite()
		return
	}
	_ = dst.SetDeadline(time.Now())
}

// LocalPort returns the bound local port, including the OS-selected value when
// the request used local port 0.
func (f *LocalForward) LocalPort() int {
	return f.localPort
}

// LocalAddr returns the listener address used by this forward.
func (f *LocalForward) LocalAddr() string {
	return f.localAddr
}

func (f *LocalForward) currentClient() Client {
	f.clientMu.Lock()
	defer f.clientMu.Unlock()
	return f.client
}

func (f *LocalForward) isClosed() bool {
	f.clientMu.Lock()
	defer f.clientMu.Unlock()
	return f.closed
}

// Close stops the local listener. It does not close the caller-owned SSH client.
func (f *LocalForward) Close() error {
	var err error
	f.closeOnce.Do(func() {
		f.clientMu.Lock()
		f.closed = true
		f.clientMu.Unlock()
		if f.done != nil {
			close(f.done)
		}
		if f.listener != nil {
			err = f.listener.Close()
		}
	})
	return err
}
