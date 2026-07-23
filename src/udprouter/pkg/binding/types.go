// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package binding provides the binding storage abstraction for the UDP router.
// It supports multiple backends: in-memory (sync.Map), Redis, and Kubernetes.
package binding

import (
	"context"
	"net"
	"sync/atomic"
	"time"
)

// MaxAuthenticatedAddrs is the maximum number of authenticated addresses per binding.
// This is pre-allocated to avoid allocations in the hot path.
const MaxAuthenticatedAddrs = 2

// State represents the state of a binding.
type State int

const (
	StatePending     State = iota // Waiting for STUN from both sides
	StateClientBound              // Client STUN received
	StateServerBound              // Server STUN received
	StateActive                   // Both sides bound, forwarding active
	StateExpired                  // Binding has expired
	StateClosed                   // Binding was explicitly closed
)

func (s State) String() string {
	switch s {
	case StatePending:
		return "pending"
	case StateClientBound:
		return "client_bound"
	case StateServerBound:
		return "server_bound"
	case StateActive:
		return "active"
	case StateExpired:
		return "expired"
	case StateClosed:
		return "closed"
	default:
		return "unknown"
	}
}

// Binding represents a UDP forwarding binding between a client and a backend.
type Binding struct {
	SessionID       string        `json:"sessionId" helptext:"Unique session identifier"`
	DestinationAddr string        `json:"sessionDestinationAddress" helptext:"Backend destination address (IP:port)"`
	MaxDuration     time.Duration `json:"maxDuration" helptext:"Maximum binding lifetime"`
	CreatedAt       time.Time     `json:"createdAt" helptext:"When the binding was created"`
	ExpiresAt       time.Time     `json:"expiresAt" helptext:"When the binding expires"`

	PublicAddr string `json:"sessionPublicAddress" helptext:"Public address clients connect to"`
	Username   string `json:"username" helptext:"STUN username (ufrag) for this binding"`
	Password   string `json:"password" helptext:"STUN password for MESSAGE-INTEGRITY validation"`
	StunPort   int    `json:"stunPort" helptext:"Port for STUN traffic"`

	State State `json:"state" helptext:"Current binding state"`

	ClientAddr     *net.UDPAddr `json:"-" helptext:"Client source address after STUN binding"`
	ServerAddr     *net.UDPAddr `json:"-" helptext:"Server source address after STUN binding"`
	DestAddr       *net.UDPAddr `json:"-" helptext:"Parsed destination address for forwarding"`
	PrivatePort    int          `json:"privateSharedPort" helptext:"Private shared port for routing"`
	PrivateDNS     string       `json:"privateDns" helptext:"Private DNS name for this binding"`
	StunServerAddr string       `json:"stunServerAddress" helptext:"STUN server address to return to clients"`

	// Connected socket to server for bidirectional forwarding (managed by router)
	ServerConn   *net.UDPConn `json:"-" helptext:"Connected UDP socket to server"`
	ReturnBuf    []byte       `json:"-" helptext:"Pre-allocated buffer for return path"`
	ReturnCancel func()       `json:"-" helptext:"Cancel function for return goroutine"`

	// AuthenticatedAddrs is a fixed-size array of authenticated source addresses.
	// Pre-allocated to avoid allocations in the hot path. Limited to MaxAuthenticatedAddrs.
	AuthenticatedAddrs [MaxAuthenticatedAddrs]PacketKey `json:"-" helptext:"Pre-allocated authenticated addresses"`
	AuthenticatedCount int32                            `json:"-" helptext:"Number of authenticated addresses (atomic)"`

	// LastActivity tracks the last time traffic was seen on this binding (Unix nanoseconds).
	// Updated atomically when packets are forwarded in either direction.
	LastActivity int64 `json:"-" helptext:"Last activity timestamp (Unix nanos, atomic)"`
}

// IsActive returns true if the binding is ready for forwarding.
// With ICE-lite, a binding is active once ANY authenticated address sends data.
func (b *Binding) IsActive() bool {
	return b.State == StateActive
}

// AddAuthenticatedAddr records an address that completed valid STUN authentication.
// Returns true if added, false if already exists or array is full.
func (b *Binding) AddAuthenticatedAddr(addr *net.UDPAddr) bool {
	var key PacketKey
	key.FromUDPAddr(addr)

	count := atomic.LoadInt32(&b.AuthenticatedCount)

	// Check if already authenticated
	for i := int32(0); i < count; i++ {
		if b.AuthenticatedAddrs[i] == key {
			return false // Already exists
		}
	}

	// Check if we have room
	if count >= MaxAuthenticatedAddrs {
		return false // Array full
	}

	// Try to add atomically
	newCount := atomic.AddInt32(&b.AuthenticatedCount, 1)
	if newCount > MaxAuthenticatedAddrs {
		atomic.AddInt32(&b.AuthenticatedCount, -1) // Rollback
		return false
	}

	// Store at the new index (newCount - 1)
	b.AuthenticatedAddrs[newCount-1] = key
	return true
}

// IsAuthenticated returns true if the address has completed STUN authentication.
func (b *Binding) IsAuthenticated(addr *net.UDPAddr) bool {
	var key PacketKey
	key.FromUDPAddr(addr)

	count := atomic.LoadInt32(&b.AuthenticatedCount)
	for i := int32(0); i < count; i++ {
		if b.AuthenticatedAddrs[i] == key {
			return true
		}
	}
	return false
}

// GetAuthenticatedCount returns the number of authenticated addresses.
func (b *Binding) GetAuthenticatedCount() int {
	return int(atomic.LoadInt32(&b.AuthenticatedCount))
}

// TouchActivity updates the last activity timestamp to now.
// This should be called whenever traffic is forwarded on this binding.
func (b *Binding) TouchActivity() {
	atomic.StoreInt64(&b.LastActivity, time.Now().UnixNano())
}

// GetLastActivity returns the last activity time.
func (b *Binding) GetLastActivity() time.Time {
	nanos := atomic.LoadInt64(&b.LastActivity)
	if nanos == 0 {
		return time.Time{}
	}
	return time.Unix(0, nanos)
}

// IsIdle returns true if no traffic has been seen for the given duration.
// Returns false if there's no last activity recorded yet.
func (b *Binding) IsIdle(timeout time.Duration) bool {
	nanos := atomic.LoadInt64(&b.LastActivity)
	if nanos == 0 {
		return false // No activity recorded yet
	}
	return time.Since(time.Unix(0, nanos)) > timeout
}

// IsExpired returns true if the binding has expired.
func (b *Binding) IsExpired() bool {
	return time.Now().After(b.ExpiresAt) || b.State == StateExpired || b.State == StateClosed
}

// AllocateRequest is the request to allocate a new binding.
type AllocateRequest struct {
	SessionID       string `json:"sessionId" helptext:"Unique session identifier"`
	DestinationAddr string `json:"sessionDestinationAddress" helptext:"Backend destination address (IP or IP:port)"`
	MaxDuration     int    `json:"maxDuration" helptext:"Maximum binding duration in seconds"`
}

// AllocateResponse is the response after allocating a binding.
type AllocateResponse struct {
	SessionPublicAddr string `json:"sessionPublicAddress" helptext:"Public address for client connection"`
	Password          string `json:"password" helptext:"STUN password for authentication"`
	Username          string `json:"username" helptext:"STUN username (ufrag)"`
	StunPort          int    `json:"stunPort" helptext:"STUN port number"`
	StunServerAddr    string `json:"stunServerAddress" helptext:"STUN server address"`
	PrivateSharedPort int    `json:"privateSharedPort" helptext:"Private shared port if enabled"`
	PrivateDNS        string `json:"privateDns" helptext:"Private DNS name"`
}

// DeallocateRequest is the request to deallocate a binding.
type DeallocateRequest struct {
	SessionID string `json:"sessionId" helptext:"Session ID to deallocate"`
}

// ExpireResult contains statistics from ExpireOld.
type ExpireResult struct {
	// TotalExpired is the total number of bindings removed.
	TotalExpired int
	// ClientsExpired is the number of bindings that had a client connected.
	// This should be used to decrement ActiveClients metric.
	ClientsExpired int
}

// Store is the interface for binding storage backends.
type Store interface {
	// Allocate creates a new binding and returns the allocation response.
	Allocate(ctx context.Context, req *AllocateRequest) (*AllocateResponse, error)

	// Deallocate removes a binding by session ID.
	Deallocate(ctx context.Context, sessionID string) error

	// Get retrieves a binding by session ID.
	Get(ctx context.Context, sessionID string) (*Binding, error)

	// GetByUfrag retrieves a binding by its ufrag (username).
	GetByUfrag(ctx context.Context, ufrag string) (*Binding, error)

	// UpdateState updates the state of a binding.
	UpdateState(ctx context.Context, sessionID string, state State) error

	// SetClientAddr sets the client address after STUN binding.
	SetClientAddr(ctx context.Context, sessionID string, addr *net.UDPAddr) error

	// SetServerAddr sets the server address after STUN binding.
	SetServerAddr(ctx context.Context, sessionID string, addr *net.UDPAddr) error

	// LookupBySourceAddr finds a binding by source IP:port (client or server addr).
	// This is the hot path for packet forwarding and should be O(1).
	LookupBySourceAddr(addr *net.UDPAddr) (*Binding, bool)

	// LookupByAuthenticatedAddr finds a binding where the address is authenticated.
	// Used in ICE-lite mode where multiple addresses can send data.
	LookupByAuthenticatedAddr(addr *net.UDPAddr) (*Binding, bool)

	// AddAuthenticatedAddr records that an address completed STUN authentication.
	AddAuthenticatedAddr(ctx context.Context, sessionID string, addr *net.UDPAddr) error

	// ExpireOld removes expired and idle bindings and returns expiry statistics.
	ExpireOld(ctx context.Context) (ExpireResult, error)

	// GetNoTrafficTimeout returns the configured idle timeout duration (0 if disabled).
	GetNoTrafficTimeout() time.Duration

	// Close shuts down the store.
	Close() error
}

// PacketKey represents a unique source address for binding lookups.
// This is optimized for use as a map key without allocations.
type PacketKey struct {
	Addr [16]byte // IP address bytes (IPv4 uses first 4)
	Port uint16   // Port number
	IPv6 bool     // True if IPv6 address
}

// FromUDPAddr populates the key from a net.UDPAddr.
func (k *PacketKey) FromUDPAddr(addr *net.UDPAddr) {
	if ipv4 := addr.IP.To4(); ipv4 != nil {
		copy(k.Addr[:4], ipv4)
		k.IPv6 = false
	} else {
		copy(k.Addr[:], addr.IP.To16())
		k.IPv6 = true
	}
	k.Port = uint16(addr.Port)
}

// String returns a string representation of the key.
func (k *PacketKey) String() string {
	var ip net.IP
	if k.IPv6 {
		ip = make(net.IP, 16)
		copy(ip, k.Addr[:])
	} else {
		ip = make(net.IP, 4)
		copy(ip, k.Addr[:4])
	}
	return (&net.UDPAddr{IP: ip, Port: int(k.Port)}).String()
}
