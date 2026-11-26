// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package binding

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nvidia/dante/src/udprouter/pkg/log"
)

// Errors for the memory store.
var (
	ErrSessionNotFound     = errors.New("session not found")
	ErrSessionExists       = errors.New("session already exists")
	ErrInvalidDest         = errors.New("invalid destination address")
	ErrStoreClosed         = errors.New("store is closed")
	ErrCredentialGenFailed = errors.New("failed to generate credentials")
)

// Compile-time interface check
var _ Store = (*MemoryStore)(nil)

// MemoryStore is an in-memory implementation of the binding Store interface.
// It uses sync.Map for lock-free reads on the hot path.
type MemoryStore struct {
	sessions            sync.Map // sessionID -> *Binding
	byUfrag             sync.Map // ufrag -> *Binding
	bySourceAddr        sync.Map // PacketKey -> *Binding (for fast forwarding lookup)
	byAuthenticatedAddr sync.Map // PacketKey -> *Binding (all authenticated STUN sources)

	publicAddr              string        // Public address to return to clients
	stunPort                int           // STUN port
	stunServerAddr          string        // STUN server address
	defaultMaxSessionLength time.Duration // Default maximum session length
	noTrafficTimeout        time.Duration // Idle timeout

	// Binding pool using sync.Pool for automatic scaling
	bindingPool       sync.Pool
	bindingsAllocated atomic.Uint64 // Total bindings ever allocated

	mu     sync.Mutex  // Protects non-concurrent operations
	closed atomic.Bool // Lock-free closed flag
}

// MemoryStoreConfig configures the memory store.
type MemoryStoreConfig struct {
	PublicAddr              string        `json:"publicAddr" helptext:"Public IP address for clients"`
	StunPort                int           `json:"stunPort" helptext:"STUN port number"`
	StunServerAddr          string        `json:"stunServerAddr" helptext:"STUN server address"`
	DefaultMaxSessionLength time.Duration `json:"defaultMaxSessionLength" helptext:"Default maximum session length"`
	PreAllocatedSessions    int           `json:"preAllocatedSessions" helptext:"Number of pre-allocated sessions (for pre-warming)"`
	NoTrafficTimeout        time.Duration `json:"noTrafficTimeout" helptext:"Terminate binding if no traffic for this duration"`
}

// NewMemoryStore creates a new in-memory binding store.
func NewMemoryStore(cfg MemoryStoreConfig) *MemoryStore {
	if cfg.DefaultMaxSessionLength == 0 {
		cfg.DefaultMaxSessionLength = 24 * time.Hour
	}
	if cfg.PreAllocatedSessions == 0 {
		cfg.PreAllocatedSessions = 100
	}
	if cfg.NoTrafficTimeout == 0 {
		cfg.NoTrafficTimeout = 30 * time.Minute
	}

	log.Debug("creating memory store",
		"publicAddr", cfg.PublicAddr,
		"stunPort", cfg.StunPort,
		"stunServerAddr", cfg.StunServerAddr,
		"defaultMaxSessionLength", cfg.DefaultMaxSessionLength,
		"noTrafficTimeout", cfg.NoTrafficTimeout,
		"preAllocatedSessions", cfg.PreAllocatedSessions)

	s := &MemoryStore{
		publicAddr:              cfg.PublicAddr,
		stunPort:                cfg.StunPort,
		stunServerAddr:          cfg.StunServerAddr,
		defaultMaxSessionLength: cfg.DefaultMaxSessionLength,
		noTrafficTimeout:        cfg.NoTrafficTimeout,
	}

	// Set up sync.Pool with New function
	s.bindingPool.New = func() any {
		s.bindingsAllocated.Add(1)
		return &Binding{}
	}

	// Pre-warm the pool
	bindings := make([]*Binding, cfg.PreAllocatedSessions)
	for i := 0; i < cfg.PreAllocatedSessions; i++ {
		bindings[i] = s.bindingPool.Get().(*Binding)
	}
	for i := 0; i < cfg.PreAllocatedSessions; i++ {
		s.bindingPool.Put(bindings[i])
	}

	log.Debug("pre-warmed binding pool", "size", cfg.PreAllocatedSessions)

	return s
}

// getFromPool gets a binding from the pool.
func (s *MemoryStore) getFromPool() *Binding {
	b := s.bindingPool.Get().(*Binding)
	log.Debug("got binding from pool", "totalAllocated", s.bindingsAllocated.Load())
	return b
}

// returnToPool returns a binding to the pool for reuse.
func (s *MemoryStore) returnToPool(b *Binding) {
	// Reset the binding for reuse
	b.SessionID = ""
	b.DestinationAddr = ""
	b.MaxDuration = 0
	b.CreatedAt = time.Time{}
	b.ExpiresAt = time.Time{}
	b.PublicAddr = ""
	b.Username = ""
	b.Password = ""
	b.StunPort = 0
	b.State = StatePending
	b.ClientAddr = nil
	b.ServerAddr = nil
	b.DestAddr = nil
	b.PrivatePort = 0
	b.PrivateDNS = ""
	b.StunServerAddr = ""
	// Connected socket fields (socket should already be closed by router)
	b.ServerConn = nil
	b.ReturnBuf = nil
	b.ReturnCancel = nil
	// Reset authenticated addresses (zero the array and count)
	b.AuthenticatedAddrs = [MaxAuthenticatedAddrs]PacketKey{}
	b.AuthenticatedCount = 0
	// Reset activity tracking
	b.LastActivity = 0

	s.bindingPool.Put(b)
	log.Debug("returned binding to pool")
}

// GetNoTrafficTimeout returns the configured idle timeout duration.
func (s *MemoryStore) GetNoTrafficTimeout() time.Duration {
	return s.noTrafficTimeout
}

// BindingsAllocated returns the total number of bindings ever allocated.
func (s *MemoryStore) BindingsAllocated() uint64 {
	return s.bindingsAllocated.Load()
}

// Allocate creates a new binding.
func (s *MemoryStore) Allocate(ctx context.Context, req *AllocateRequest) (*AllocateResponse, error) {
	if s.closed.Load() {
		log.Debug("allocate failed: store closed", "sessionId", req.SessionID)
		return nil, ErrStoreClosed
	}

	log.Debug("allocating binding",
		"sessionId", req.SessionID,
		"destinationAddr", req.DestinationAddr,
		"maxDuration", req.MaxDuration)

	// Check if session already exists
	if _, exists := s.sessions.Load(req.SessionID); exists {
		log.Debug("allocate failed: session already exists", "sessionId", req.SessionID)
		return nil, ErrSessionExists
	}

	// Parse destination address - always treat as IP only (port comes from STUN)
	destIP := req.DestinationAddr
	// Strip port if present (we learn the real port from Kit's STUN request)
	if idx := strings.LastIndex(destIP, ":"); idx != -1 {
		// Check if it's not an IPv6 address without brackets
		if !strings.Contains(destIP, "[") || strings.Contains(destIP, "]:") {
			destIP = destIP[:idx]
		}
	}
	destAddr, err := net.ResolveUDPAddr("udp", destIP+":0")
	if err != nil {
		log.Debug("allocate failed: invalid destination",
			"sessionId", req.SessionID,
			"destinationAddr", req.DestinationAddr,
			"error", err)
		return nil, fmt.Errorf("%w: %v", ErrInvalidDest, err)
	}

	log.Debug("resolved destination address",
		"sessionId", req.SessionID,
		"destAddr", destAddr.String(),
		"destIP", destAddr.IP.String(),
		"destPort", destAddr.Port)

	// Generate credentials
	ufrag, err := generateUfrag()
	if err != nil {
		log.Error("failed to generate ufrag",
			"sessionId", req.SessionID,
			"error", err)
		return nil, fmt.Errorf("%w: %v", ErrCredentialGenFailed, err)
	}

	password, err := generatePassword()
	if err != nil {
		log.Error("failed to generate password",
			"sessionId", req.SessionID,
			"error", err)
		return nil, fmt.Errorf("%w: %v", ErrCredentialGenFailed, err)
	}

	log.Debug("generated credentials",
		"sessionId", req.SessionID,
		"ufrag", ufrag,
		"passwordLen", len(password))

	// Calculate duration
	duration := s.defaultMaxSessionLength
	if req.MaxDuration > 0 {
		duration = time.Duration(req.MaxDuration) * time.Second
	}

	now := time.Now()

	// Get binding from pool (zero-allocation if pool not exhausted)
	binding := s.getFromPool()
	binding.SessionID = req.SessionID
	binding.DestinationAddr = req.DestinationAddr
	binding.MaxDuration = duration
	binding.CreatedAt = now
	binding.ExpiresAt = now.Add(duration)
	binding.PublicAddr = s.publicAddr
	binding.Username = ufrag
	binding.Password = password
	binding.StunPort = s.stunPort
	binding.State = StatePending
	binding.DestAddr = destAddr
	binding.PrivatePort = 0
	binding.PrivateDNS = ""
	binding.StunServerAddr = s.stunServerAddr

	// Store the binding
	s.sessions.Store(req.SessionID, binding)
	s.byUfrag.Store(ufrag, binding)

	log.Debug("binding allocated successfully",
		"sessionId", req.SessionID,
		"ufrag", ufrag,
		"state", binding.State,
		"expiresAt", binding.ExpiresAt,
		"destAddr", destAddr.String())

	return &AllocateResponse{
		SessionPublicAddr: s.publicAddr,
		Password:          password,
		Username:          ufrag,
		StunPort:          s.stunPort,
		StunServerAddr:    s.stunServerAddr,
		PrivateSharedPort: binding.PrivatePort,
		PrivateDNS:        binding.PrivateDNS,
	}, nil
}

// Deallocate removes a binding.
func (s *MemoryStore) Deallocate(ctx context.Context, sessionID string) error {
	if s.closed.Load() {
		log.Debug("deallocate failed: store closed", "sessionId", sessionID)
		return ErrStoreClosed
	}

	log.Debug("deallocating binding", "sessionId", sessionID)

	val, exists := s.sessions.Load(sessionID)
	if !exists {
		log.Debug("deallocate failed: session not found", "sessionId", sessionID)
		return ErrSessionNotFound
	}

	binding := val.(*Binding)

	log.Debug("removing binding",
		"sessionId", sessionID,
		"ufrag", binding.Username,
		"clientAddr", addrToString(binding.ClientAddr),
		"serverAddr", addrToString(binding.ServerAddr))

	// Remove from all maps
	s.sessions.Delete(sessionID)
	s.byUfrag.Delete(binding.Username)

	// Remove source address mappings
	if binding.ClientAddr != nil {
		var key PacketKey
		key.FromUDPAddr(binding.ClientAddr)
		s.bySourceAddr.Delete(key)
		log.Debug("removed client source mapping",
			"sessionId", sessionID,
			"clientAddr", binding.ClientAddr.String())
	}
	if binding.ServerAddr != nil {
		var key PacketKey
		key.FromUDPAddr(binding.ServerAddr)
		s.bySourceAddr.Delete(key)
		log.Debug("removed server source mapping",
			"sessionId", sessionID,
			"serverAddr", binding.ServerAddr.String())
	}

	// Remove all authenticated address mappings
	authCount := binding.GetAuthenticatedCount()
	for i := 0; i < authCount; i++ {
		key := binding.AuthenticatedAddrs[i]
		s.byAuthenticatedAddr.Delete(key)
		log.Debug("removed authenticated addr mapping",
			"sessionId", sessionID,
			"addr", key.String())
	}

	// Cleanup connected socket and return goroutine
	if binding.ReturnCancel != nil {
		binding.ReturnCancel()
		log.Debug("canceled return goroutine", "sessionId", sessionID)
	}
	if binding.ServerConn != nil {
		err := binding.ServerConn.Close()
		if err != nil {
			log.Warn("error closing server connection", "sessionId", sessionID, "error", err.Error())
		}
		log.Debug("closed server connection", "sessionId", sessionID)
	}

	// Return binding to pool for reuse
	s.returnToPool(binding)

	log.Debug("binding deallocated successfully", "sessionId", sessionID)
	return nil
}

// Get retrieves a binding by session ID.
func (s *MemoryStore) Get(ctx context.Context, sessionID string) (*Binding, error) {
	log.Debug("getting binding", "sessionId", sessionID)

	val, exists := s.sessions.Load(sessionID)
	if !exists {
		log.Debug("get failed: session not found", "sessionId", sessionID)
		return nil, ErrSessionNotFound
	}

	binding := val.(*Binding)
	log.Debug("binding found",
		"sessionId", sessionID,
		"state", binding.State,
		"ufrag", binding.Username,
		"clientAddr", addrToString(binding.ClientAddr),
		"serverAddr", addrToString(binding.ServerAddr))

	return binding, nil
}

// GetByUfrag retrieves a binding by its ufrag.
func (s *MemoryStore) GetByUfrag(ctx context.Context, ufrag string) (*Binding, error) {
	log.Debug("getting binding by ufrag", "ufrag", ufrag)

	val, exists := s.byUfrag.Load(ufrag)
	if !exists {
		log.Debug("get by ufrag failed: not found", "ufrag", ufrag)
		return nil, ErrSessionNotFound
	}

	binding := val.(*Binding)
	log.Debug("binding found by ufrag",
		"ufrag", ufrag,
		"sessionId", binding.SessionID,
		"state", binding.State)

	return binding, nil
}

// UpdateState updates the state of a binding.
func (s *MemoryStore) UpdateState(ctx context.Context, sessionID string, state State) error {
	log.Debug("updating binding state", "sessionId", sessionID, "newState", state)

	val, exists := s.sessions.Load(sessionID)
	if !exists {
		log.Debug("update state failed: session not found", "sessionId", sessionID)
		return ErrSessionNotFound
	}

	binding := val.(*Binding)
	oldState := binding.State
	binding.State = state

	log.Debug("binding state updated",
		"sessionId", sessionID,
		"oldState", oldState,
		"newState", state)

	return nil
}

// SetClientAddr sets the client address after STUN binding.
func (s *MemoryStore) SetClientAddr(ctx context.Context, sessionID string, addr *net.UDPAddr) error {
	log.Debug("setting client address",
		"sessionId", sessionID,
		"clientAddr", addr.String())

	val, exists := s.sessions.Load(sessionID)
	if !exists {
		log.Debug("set client addr failed: session not found", "sessionId", sessionID)
		return ErrSessionNotFound
	}

	binding := val.(*Binding)

	s.mu.Lock()
	defer s.mu.Unlock()

	// Remove old mapping if exists
	if binding.ClientAddr != nil {
		var oldKey PacketKey
		oldKey.FromUDPAddr(binding.ClientAddr)
		s.bySourceAddr.Delete(oldKey)
		log.Debug("removed old client source mapping",
			"sessionId", sessionID,
			"oldAddr", binding.ClientAddr.String())
	}

	// Set new address
	binding.ClientAddr = addr

	// Add new mapping for fast lookup
	var key PacketKey
	key.FromUDPAddr(addr)
	s.bySourceAddr.Store(key, binding)

	// Update state
	oldState := binding.State
	switch binding.State {
	case StatePending:
		binding.State = StateClientBound
	case StateServerBound:
		binding.State = StateActive
	}

	log.Debug("client address set",
		"sessionId", sessionID,
		"clientAddr", addr.String(),
		"oldState", oldState,
		"newState", binding.State)

	return nil
}

// SetServerAddr sets the server address after STUN binding.
func (s *MemoryStore) SetServerAddr(ctx context.Context, sessionID string, addr *net.UDPAddr) error {
	log.Debug("setting server address",
		"sessionId", sessionID,
		"serverAddr", addr.String())

	val, exists := s.sessions.Load(sessionID)
	if !exists {
		log.Debug("set server addr failed: session not found", "sessionId", sessionID)
		return ErrSessionNotFound
	}

	binding := val.(*Binding)

	s.mu.Lock()
	defer s.mu.Unlock()

	// Remove old mapping if exists
	if binding.ServerAddr != nil {
		var oldKey PacketKey
		oldKey.FromUDPAddr(binding.ServerAddr)
		s.bySourceAddr.Delete(oldKey)
		log.Debug("removed old server source mapping",
			"sessionId", sessionID,
			"oldAddr", binding.ServerAddr.String())
	}

	// Set new address
	binding.ServerAddr = addr

	// Add new mapping for fast lookup
	var key PacketKey
	key.FromUDPAddr(addr)
	s.bySourceAddr.Store(key, binding)

	// Update state
	oldState := binding.State
	if binding.State == StatePending {
		binding.State = StateServerBound
	} else if binding.State == StateClientBound {
		binding.State = StateActive
	}

	log.Debug("server address set",
		"sessionId", sessionID,
		"serverAddr", addr.String(),
		"oldState", oldState,
		"newState", binding.State)

	return nil
}

// LookupBySourceAddr finds a binding by source IP:port.
// This is the hot path - must be fast and allocation-free.
func (s *MemoryStore) LookupBySourceAddr(addr *net.UDPAddr) (*Binding, bool) {
	var key PacketKey
	key.FromUDPAddr(addr)

	val, exists := s.bySourceAddr.Load(key)
	if !exists {
		return nil, false
	}

	binding := val.(*Binding)
	if binding.IsExpired() {
		log.Debug("lookup found expired binding",
			"addr", addr.String(),
			"sessionId", binding.SessionID,
			"expiredAt", binding.ExpiresAt)
		return nil, false
	}

	return binding, true
}

// LookupByAuthenticatedAddr finds a binding where the address completed STUN authentication.
// Used in ICE-lite mode where multiple addresses can send data.
// This is the hot path - must be fast and allocation-free.
func (s *MemoryStore) LookupByAuthenticatedAddr(addr *net.UDPAddr) (*Binding, bool) {
	var key PacketKey
	key.FromUDPAddr(addr)

	val, exists := s.byAuthenticatedAddr.Load(key)
	if !exists {
		return nil, false
	}

	binding := val.(*Binding)
	if binding.IsExpired() {
		return nil, false
	}

	return binding, true
}

// AddAuthenticatedAddr records that an address completed STUN authentication.
func (s *MemoryStore) AddAuthenticatedAddr(ctx context.Context, sessionID string, addr *net.UDPAddr) error {
	val, exists := s.sessions.Load(sessionID)
	if !exists {
		return ErrSessionNotFound
	}

	binding := val.(*Binding)

	// Add to binding's authenticated set (returns false if already exists or full)
	added := binding.AddAuthenticatedAddr(addr)
	if !added {
		// Already authenticated or array full - not an error
		log.Debug("authenticated address not added (exists or full)",
			"sessionId", sessionID,
			"addr", addr.String(),
			"currentCount", binding.GetAuthenticatedCount())
		return nil
	}

	// Add to global lookup map for fast forwarding
	var key PacketKey
	key.FromUDPAddr(addr)
	s.byAuthenticatedAddr.Store(key, binding)

	log.Debug("added authenticated address",
		"sessionId", sessionID,
		"addr", addr.String(),
		"totalAuthenticated", binding.GetAuthenticatedCount())

	return nil
}

// ExpireOld removes expired and idle bindings.
func (s *MemoryStore) ExpireOld(ctx context.Context) (ExpireResult, error) {
	if s.closed.Load() {
		return ExpireResult{}, ErrStoreClosed
	}

	type expireEntry struct {
		sessionID string
		hadClient bool // True if binding had a connected client
	}
	var toExpire []expireEntry
	noTrafficTimeout := s.noTrafficTimeout

	// Find sessions to expire (TTL expired or idle timeout)
	s.sessions.Range(func(key, value any) bool {
		sessionID := key.(string)
		binding := value.(*Binding)

		var shouldExpire bool
		var reason string

		// Check for TTL expiration
		if binding.IsExpired() {
			shouldExpire = true
			reason = "TTL expired"
			log.Debug("binding TTL expired",
				"sessionId", sessionID,
				"expiredAt", binding.ExpiresAt,
				"state", binding.State)
		}

		// Check for idle timeout (binding must be active to have traffic)
		if !shouldExpire && binding.State == StateActive && binding.IsIdle(noTrafficTimeout) {
			shouldExpire = true
			reason = "idle timeout"
			log.Info("binding idle timeout",
				"sessionId", sessionID,
				"lastActivity", binding.GetLastActivity(),
				"idleFor", time.Since(binding.GetLastActivity()),
				"timeout", noTrafficTimeout)
		}

		if shouldExpire {
			// A binding has a client if ClientAddr is set (second STUN completed)
			hadClient := binding.ClientAddr != nil
			toExpire = append(toExpire, expireEntry{
				sessionID: sessionID,
				hadClient: hadClient,
			})
			log.Debug("marking binding for expiry",
				"sessionId", sessionID,
				"reason", reason,
				"hadClient", hadClient)
		}

		return true
	})

	// Remove sessions and count clients
	result := ExpireResult{}
	for _, entry := range toExpire {
		_ = s.Deallocate(ctx, entry.sessionID)
		result.TotalExpired++
		if entry.hadClient {
			result.ClientsExpired++
		}
	}

	if result.TotalExpired > 0 {
		log.Debug("expired bindings",
			"total", result.TotalExpired,
			"withClients", result.ClientsExpired)
	}

	return result, nil
}

// Close shuts down the store.
func (s *MemoryStore) Close() error {
	log.Debug("closing memory store")
	s.closed.Store(true)
	log.Debug("memory store closed")
	return nil
}

// generateUfrag generates a random ufrag (username fragment).
func generateUfrag() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate ufrag: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// generatePassword generates a random STUN password.
func generatePassword() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate password: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// addrToString safely converts a UDP address to string.
func addrToString(addr *net.UDPAddr) string {
	if addr == nil {
		return "<nil>"
	}
	return addr.String()
}
