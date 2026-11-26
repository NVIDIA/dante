// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package buffer provides zero-allocation packet buffer pools for UDP forwarding.
package buffer

import (
	"net"
	"sync"
	"sync/atomic"
)

// Packet represents a UDP packet with pre-allocated buffer space.
// This struct is designed to avoid allocations during forwarding.
type Packet struct {
	Data      [65535]byte // Fixed-size buffer for max UDP packet
	Len       int         // Actual length of data
	SrcAddr   [16]byte    // Source IP (supports IPv6)
	SrcPort   uint16      // Source port
	SrcIsIPv6 bool        // True if source is IPv6
	DstAddr   [16]byte    // Destination IP (for forwarding)
	DstPort   uint16      // Destination port
	DstIsIPv6 bool        // True if destination is IPv6
	Timestamp int64       // Receive timestamp (nanoseconds)
	PoolID    int         // ID of the pool this packet belongs to
	PacketID  uint64      // Unique ID for debugging
	IsSTUN    bool        // True if this is a STUN packet
	SessionID uint64      // Session ID after STUN validation
}

// SrcUDPAddr returns the source address as a net.UDPAddr.
// Note: This allocates - use only when necessary.
func (p *Packet) SrcUDPAddr() *net.UDPAddr {
	var ip net.IP
	if p.SrcIsIPv6 {
		ip = make(net.IP, 16)
		copy(ip, p.SrcAddr[:])
	} else {
		ip = make(net.IP, 4)
		copy(ip, p.SrcAddr[:4])
	}
	return &net.UDPAddr{IP: ip, Port: int(p.SrcPort)}
}

// DstUDPAddr returns the destination address as a net.UDPAddr.
// Note: This allocates - use only when necessary.
func (p *Packet) DstUDPAddr() *net.UDPAddr {
	var ip net.IP
	if p.DstIsIPv6 {
		ip = make(net.IP, 16)
		copy(ip, p.DstAddr[:])
	} else {
		ip = make(net.IP, 4)
		copy(ip, p.DstAddr[:4])
	}
	return &net.UDPAddr{IP: ip, Port: int(p.DstPort)}
}

// SetSrcFromUDPAddr sets the source address from a net.UDPAddr without allocation.
func (p *Packet) SetSrcFromUDPAddr(addr *net.UDPAddr) {
	if ipv4 := addr.IP.To4(); ipv4 != nil {
		copy(p.SrcAddr[:4], ipv4)
		p.SrcIsIPv6 = false
	} else {
		copy(p.SrcAddr[:], addr.IP.To16())
		p.SrcIsIPv6 = true
	}
	p.SrcPort = uint16(addr.Port)
}

// SetDstFromUDPAddr sets the destination address from a net.UDPAddr without allocation.
func (p *Packet) SetDstFromUDPAddr(addr *net.UDPAddr) {
	if ipv4 := addr.IP.To4(); ipv4 != nil {
		copy(p.DstAddr[:4], ipv4)
		p.DstIsIPv6 = false
	} else {
		copy(p.DstAddr[:], addr.IP.To16())
		p.DstIsIPv6 = true
	}
	p.DstPort = uint16(addr.Port)
}

// Global packet ID counter for debugging
var globalPacketID atomic.Uint64

// Pool is a sync.Pool-based packet buffer pool with metrics.
// Uses sync.Pool for automatic scaling and GC-aware memory management.
type Pool struct {
	pool   sync.Pool
	poolID int

	// Stats
	gets      atomic.Uint64
	puts      atomic.Uint64
	allocated atomic.Uint64 // Total packets ever allocated
}

// NewPool creates a new sync.Pool-based buffer pool.
// The initialSize parameter pre-warms the pool with packets.
func NewPool(initialSize int, poolID int) *Pool {
	if initialSize <= 0 {
		initialSize = 1024
	}

	p := &Pool{
		poolID: poolID,
	}

	// Set up the pool's New function for creating packets on demand
	p.pool.New = func() any {
		p.allocated.Add(1)
		return &Packet{
			PoolID:   poolID,
			PacketID: globalPacketID.Add(1),
		}
	}

	// Pre-warm the pool
	packets := make([]*Packet, initialSize)
	for i := 0; i < initialSize; i++ {
		packets[i] = p.pool.Get().(*Packet)
	}
	for i := 0; i < initialSize; i++ {
		p.pool.Put(packets[i])
	}

	return p
}

// Get acquires a packet buffer from the pool.
// Never blocks - creates new packets if pool is empty.
func (p *Pool) Get() *Packet {
	p.gets.Add(1)
	pkt := p.pool.Get().(*Packet)
	pkt.Len = 0 // Reset length
	return pkt
}

// Put returns a packet buffer to the pool.
func (p *Pool) Put(pkt *Packet) {
	if pkt == nil {
		return
	}
	p.puts.Add(1)
	p.pool.Put(pkt)
}

// Stats returns pool statistics.
func (p *Pool) Stats() (gets, puts, allocated uint64) {
	return p.gets.Load(), p.puts.Load(), p.allocated.Load()
}

// Allocated returns the total number of packets ever allocated.
func (p *Pool) Allocated() uint64 {
	return p.allocated.Load()
}

// PacketQueue is a channel-based queue for passing packets between goroutines.
type PacketQueue struct {
	ch      chan *Packet
	dropped atomic.Uint64
}

// NewPacketQueue creates a new packet queue with the given buffer size.
func NewPacketQueue(size int) *PacketQueue {
	if size <= 0 {
		size = 100
	}
	return &PacketQueue{
		ch: make(chan *Packet, size),
	}
}

// Push adds a packet to the queue. Returns false and increments dropped if full.
func (q *PacketQueue) Push(pkt *Packet) bool {
	select {
	case q.ch <- pkt:
		return true
	default:
		q.dropped.Add(1)
		return false
	}
}

// Pop removes and returns a packet from the queue.
// Blocks until a packet is available.
func (q *PacketQueue) Pop() *Packet {
	return <-q.ch
}

// TryPop tries to get a packet without blocking.
// Returns nil if queue is empty.
func (q *PacketQueue) TryPop() *Packet {
	select {
	case pkt := <-q.ch:
		return pkt
	default:
		return nil
	}
}

// Len returns the current number of packets in the queue.
func (q *PacketQueue) Len() int {
	return len(q.ch)
}

// Dropped returns the number of dropped packets.
func (q *PacketQueue) Dropped() uint64 {
	return q.dropped.Load()
}

// Chan returns the underlying channel for use in select statements.
func (q *PacketQueue) Chan() <-chan *Packet {
	return q.ch
}

// Close closes the queue channel.
// This will unblock any goroutines waiting on Pop() or Chan().
func (q *PacketQueue) Close() {
	close(q.ch)
}
