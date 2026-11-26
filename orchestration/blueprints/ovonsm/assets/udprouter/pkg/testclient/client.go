// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package testclient provides a UDP client for testing the router.
package testclient

import (
	"crypto/rand"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nvidia/dante/src/udprouter/pkg/stun"
)

// Config holds the configuration for running the client.
type Config struct {
	RouterAddr       string
	Username         string
	Password         string
	PingCount        int
	Verbose          bool
	ExpectedPublicIP string // If set, validate STUN response contains this IP
	ExpectedPort     uint16 // If set, validate STUN response contains this port
	LocalBindAddr    string // Local bind address (default: 127.0.0.1, use ::1 for IPv6)
}

// Result holds the results of a client run.
type Result struct {
	MappedAddr    string
	PingsSent     int
	PongsReceived int
	Error         error
}

// Run executes the client and returns the result.
func Run(cfg Config) *Result {
	result := &Result{}

	if cfg.Username == "" || cfg.Password == "" {
		result.Error = fmt.Errorf("username and password are required")
		return result
	}

	if cfg.PingCount <= 0 {
		cfg.PingCount = 5
	}

	if cfg.Verbose {
		fmt.Println("=== UDP Client ===")
		fmt.Printf("Router: %s\n", cfg.RouterAddr)
		fmt.Printf("Username: %s\n", cfg.Username)
	}

	// Resolve router address
	routerUDPAddr, err := net.ResolveUDPAddr("udp", cfg.RouterAddr)
	if err != nil {
		result.Error = fmt.Errorf("failed to resolve router address: %w", err)
		return result
	}

	// Determine local bind address (default to 127.0.0.1, use ::1 for IPv6)
	localBindAddr := cfg.LocalBindAddr
	if localBindAddr == "" {
		localBindAddr = "127.0.0.1"
	}

	// Create UDP socket
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(localBindAddr), Port: 0})
	if err != nil {
		result.Error = fmt.Errorf("failed to create socket: %w", err)
		return result
	}
	defer conn.Close()

	if cfg.Verbose {
		fmt.Printf("Local address: %s\n", conn.LocalAddr().String())
		fmt.Println("\n[1] Performing STUN binding...")
	}

	// Perform STUN binding
	mappedAddr, err := performSTUN(conn, routerUDPAddr, cfg.Username, cfg.Password, cfg.ExpectedPublicIP, cfg.ExpectedPort)
	if err != nil {
		result.Error = fmt.Errorf("STUN binding failed: %w", err)
		return result
	}
	result.MappedAddr = mappedAddr

	if cfg.Verbose {
		fmt.Printf("Mapped address: %s\n", mappedAddr)
		fmt.Printf("\n[2] Sending %d ping messages...\n", cfg.PingCount)
	}

	// Exchange ping-pong messages
	buf := make([]byte, 1500)

	for i := 0; i < cfg.PingCount; i++ {
		ping := fmt.Sprintf("PING-%d", i+1)

		_, err := conn.WriteToUDP([]byte(ping), routerUDPAddr)
		if err != nil {
			result.Error = fmt.Errorf("write error on ping %d: %w", i+1, err)
			return result
		}
		result.PingsSent++

		if cfg.Verbose {
			fmt.Printf("  Sent: %q\n", ping)
		}

		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			result.Error = fmt.Errorf("read error waiting for pong %d: %w", i+1, err)
			return result
		}

		pong := string(buf[:n])
		result.PongsReceived++

		if cfg.Verbose {
			fmt.Printf("  Received: %q from %s\n", pong, addr.String())
		}

		time.Sleep(100 * time.Millisecond)
	}

	if cfg.Verbose {
		fmt.Println("\n=== Client completed successfully ===")
	}

	return result
}

// SustainedConfig holds configuration for sustained load testing.
type SustainedConfig struct {
	RouterAddr       string
	Username         string
	Password         string
	Verbose          bool
	ExpectedPublicIP string // If set, validate STUN response contains this IP
	ExpectedPort     uint16 // If set, validate STUN response contains this port
	LocalBindAddr    string // Local bind address (default: 127.0.0.1, use ::1 for IPv6)
}

// SustainedClient is a long-running client for load testing.
type SustainedClient struct {
	conn       *net.UDPConn
	routerAddr *net.UDPAddr
	buf        []byte
	pingBuf    []byte
	seqNum     uint64

	// Stats
	PingsSent     atomic.Uint64
	PongsReceived atomic.Uint64

	// Error counters by type
	WriteErrors      atomic.Uint64 // Failed to send ping
	ReadTimeouts     atomic.Uint64 // Timed out waiting for pong
	ReadErrors       atomic.Uint64 // Other read errors
	MismatchedPongs  atomic.Uint64 // Received pong with wrong sequence
	MalformedPackets atomic.Uint64 // Packet too short or not a pong

	// Debug: capture first few malformed packets
	MalformedSamples    []string
	malformedSamplesMu  sync.Mutex
	maxMalformedSamples int
}

// NewSustainedClient creates a new sustained client.
func NewSustainedClient(cfg SustainedConfig) (*SustainedClient, error) {
	if cfg.Username == "" || cfg.Password == "" {
		return nil, fmt.Errorf("username and password are required")
	}

	routerUDPAddr, err := net.ResolveUDPAddr("udp", cfg.RouterAddr)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve router address: %w", err)
	}

	// Determine local bind address (default to 127.0.0.1, use ::1 for IPv6)
	localBindAddr := cfg.LocalBindAddr
	if localBindAddr == "" {
		localBindAddr = "127.0.0.1"
	}

	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(localBindAddr), Port: 0})
	if err != nil {
		return nil, fmt.Errorf("failed to create socket: %w", err)
	}

	client := &SustainedClient{
		conn:                conn,
		routerAddr:          routerUDPAddr,
		buf:                 make([]byte, 1500),
		pingBuf:             make([]byte, 32),
		seqNum:              0,
		maxMalformedSamples: 10, // Capture first 10 malformed packets for debugging
	}

	// Perform initial STUN binding
	if cfg.Verbose {
		fmt.Printf("Sustained client binding on %s\n", conn.LocalAddr().String())
	}

	_, err = performSTUN(conn, routerUDPAddr, cfg.Username, cfg.Password, cfg.ExpectedPublicIP, cfg.ExpectedPort)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("STUN binding failed: %w", err)
	}

	if cfg.Verbose {
		fmt.Printf("Sustained client ready\n")
	}

	return client, nil
}

// PingPong sends a ping and waits for the matching pong. Returns true on success.
// Uses sequence numbers to match pings with pongs, discarding out-of-order responses.
func (c *SustainedClient) PingPong() bool {
	// Increment sequence number
	c.seqNum++
	seq := c.seqNum

	// Format ping with sequence number into pre-allocated buffer
	// Format: "PING-XXXXXXXX" where X is hex sequence
	copy(c.pingBuf[:5], "PING-")
	c.pingBuf[5] = hexChar(byte(seq >> 28))
	c.pingBuf[6] = hexChar(byte(seq >> 24))
	c.pingBuf[7] = hexChar(byte(seq >> 20))
	c.pingBuf[8] = hexChar(byte(seq >> 16))
	c.pingBuf[9] = hexChar(byte(seq >> 12))
	c.pingBuf[10] = hexChar(byte(seq >> 8))
	c.pingBuf[11] = hexChar(byte(seq >> 4))
	c.pingBuf[12] = hexChar(byte(seq))

	// Send ping (no allocation - reuses buffer)
	_, err := c.conn.WriteToUDP(c.pingBuf[:13], c.routerAddr)
	if err != nil {
		c.WriteErrors.Add(1)
		return false
	}
	c.PingsSent.Add(1)

	// Set deadline and wait for matching pong
	deadline := time.Now().Add(100 * time.Millisecond)
	c.conn.SetReadDeadline(deadline)

	// Keep reading until we get the matching pong or timeout
	for {
		n, addr, err := c.conn.ReadFromUDP(c.buf)
		if err != nil {
			// Check if it's a timeout
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				c.ReadTimeouts.Add(1)
			} else {
				c.ReadErrors.Add(1)
			}
			return false
		}

		if n < 5 {
			c.MalformedPackets.Add(1)
			// Include source address in sample
			srcAddr := "<nil>"
			if addr != nil {
				srcAddr = addr.String()
			}
			c.captureMalformedSample(c.buf[:n], n, fmt.Sprintf("too_short from=%s", srcAddr))
			continue // Too short, keep waiting
		}

		// Check if this is a PONG response
		if c.buf[0] == 'P' && c.buf[1] == 'O' && c.buf[2] == 'N' && c.buf[3] == 'G' && c.buf[4] == '-' {
			// Parse sequence number from pong
			if n >= 13 {
				pongSeq := parseHexSeq(c.buf[5:13])
				if pongSeq == seq {
					// Matching pong received
					c.PongsReceived.Add(1)
					return true
				}
				// Old pong, discard and keep waiting
				c.MismatchedPongs.Add(1)
				continue
			}
		}

		// Not a pong or malformed
		c.MalformedPackets.Add(1)
		c.captureMalformedSample(c.buf[:n], n, "not_pong")

		// Check if we've exceeded deadline
		if time.Now().After(deadline) {
			c.ReadTimeouts.Add(1)
			return false
		}
	}
}

// hexChar converts a nibble to a hex character
func hexChar(b byte) byte {
	b = b & 0x0F
	if b < 10 {
		return '0' + b
	}
	return 'A' + (b - 10)
}

// parseHexSeq parses an 8-character hex sequence to uint64
func parseHexSeq(b []byte) uint64 {
	var result uint64
	for i := 0; i < 8 && i < len(b); i++ {
		result <<= 4
		c := b[i]
		if c >= '0' && c <= '9' {
			result |= uint64(c - '0')
		} else if c >= 'A' && c <= 'F' {
			result |= uint64(c - 'A' + 10)
		} else if c >= 'a' && c <= 'f' {
			result |= uint64(c - 'a' + 10)
		}
	}
	return result
}

// Close closes the client connection.
func (c *SustainedClient) Close() {
	c.conn.Close()
}

// ErrorStats holds detailed error statistics.
type ErrorStats struct {
	WriteErrors      uint64
	ReadTimeouts     uint64
	ReadErrors       uint64
	MismatchedPongs  uint64
	MalformedPackets uint64
}

// Total returns the total number of errors.
func (e ErrorStats) Total() uint64 {
	return e.WriteErrors + e.ReadTimeouts + e.ReadErrors
}

// GetStats returns current stats.
func (c *SustainedClient) GetStats() (pings, pongs, errors uint64) {
	errs := c.GetErrorStats()
	return c.PingsSent.Load(), c.PongsReceived.Load(), errs.Total()
}

// GetErrorStats returns detailed error statistics.
func (c *SustainedClient) GetErrorStats() ErrorStats {
	return ErrorStats{
		WriteErrors:      c.WriteErrors.Load(),
		ReadTimeouts:     c.ReadTimeouts.Load(),
		ReadErrors:       c.ReadErrors.Load(),
		MismatchedPongs:  c.MismatchedPongs.Load(),
		MalformedPackets: c.MalformedPackets.Load(),
	}
}

// captureMalformedSample saves a sample of a malformed packet for debugging.
func (c *SustainedClient) captureMalformedSample(data []byte, n int, reason string) {
	c.malformedSamplesMu.Lock()
	defer c.malformedSamplesMu.Unlock()

	if len(c.MalformedSamples) >= c.maxMalformedSamples {
		return
	}

	// Format the sample as hex + printable
	sample := fmt.Sprintf("reason=%s len=%d hex=%x", reason, n, data)
	if n > 0 && n <= 64 {
		// Add printable representation
		printable := make([]byte, n)
		for i := 0; i < n; i++ {
			if data[i] >= 32 && data[i] < 127 {
				printable[i] = data[i]
			} else {
				printable[i] = '.'
			}
		}
		sample += fmt.Sprintf(" ascii=%q", string(printable))
	}
	c.MalformedSamples = append(c.MalformedSamples, sample)
}

// GetMalformedSamples returns captured malformed packet samples.
func (c *SustainedClient) GetMalformedSamples() []string {
	c.malformedSamplesMu.Lock()
	defer c.malformedSamplesMu.Unlock()
	result := make([]string, len(c.MalformedSamples))
	copy(result, c.MalformedSamples)
	return result
}

// performSTUN sends a STUN binding request and returns the mapped address.
func performSTUN(conn *net.UDPConn, routerAddr *net.UDPAddr, username, password string, expectedIP string, expectedPort uint16) (string, error) {
	var txID [12]byte
	if _, err := rand.Read(txID[:]); err != nil {
		return "", fmt.Errorf("failed to generate transaction ID: %w", err)
	}

	iceUsername := username + ":" + username
	req := stun.BuildBindingRequest(txID, iceUsername, password)

	if _, err := conn.WriteToUDP(req, routerAddr); err != nil {
		return "", fmt.Errorf("failed to send STUN request: %w", err)
	}

	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 1500)
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		return "", fmt.Errorf("failed to read STUN response: %w", err)
	}

	if !stun.IsSTUN(buf[:n]) {
		return "", fmt.Errorf("response is not STUN")
	}

	ip, port, err := stun.ParseXorMappedAddress(buf[:n])
	if err != nil {
		return "", fmt.Errorf("failed to parse XOR-MAPPED-ADDRESS: %w", err)
	}

	mappedIP := net.IP(ip).String()
	mappedAddr := fmt.Sprintf("%s:%d", mappedIP, port)

	// Validate expected public IP if set
	if expectedIP != "" {
		if mappedIP != expectedIP {
			return "", fmt.Errorf("STUN response IP mismatch: got %s, expected %s", mappedIP, expectedIP)
		}
	}

	// Validate expected port if set
	if expectedPort != 0 {
		if port != expectedPort {
			return "", fmt.Errorf("STUN response port mismatch: got %d, expected %d", port, expectedPort)
		}
	}

	return mappedAddr, nil
}
