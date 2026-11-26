// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package testserver provides a UDP backend server for testing the router.
package testserver

import (
	"crypto/rand"
	"fmt"
	"net"
	"time"

	"github.com/nvidia/dante/src/udprouter/pkg/stun"
)

// Config holds the configuration for running the server.
type Config struct {
	RouterAddr       string
	ListenPort       int
	Username         string
	Password         string
	MessageCount     int
	Verbose          bool
	ExpectedPublicIP string // Expected router public IP in STUN response
	ExpectedPort     uint16 // Expected router port in STUN response
	LocalBindAddr    string // Local bind address (default: 127.0.0.1, use ::1 for IPv6)
}

// Result holds the results of a server run.
type Result struct {
	ListenAddr       string
	MappedAddr       string
	MessagesReceived int
	MessagesSent     int
	Error            error
}

// Run executes the server and returns the result.
// This function blocks until MessageCount messages are processed or an error occurs.
func Run(cfg Config) *Result {
	result := &Result{}

	if cfg.Username == "" || cfg.Password == "" {
		result.Error = fmt.Errorf("username and password are required")
		return result
	}

	if cfg.MessageCount <= 0 {
		cfg.MessageCount = 5
	}

	if cfg.Verbose {
		fmt.Println("=== UDP Server (Backend) ===")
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
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(localBindAddr), Port: cfg.ListenPort})
	if err != nil {
		result.Error = fmt.Errorf("failed to create socket: %w", err)
		return result
	}
	defer conn.Close()

	localAddr := conn.LocalAddr().(*net.UDPAddr)
	result.ListenAddr = localAddr.String()

	if cfg.Verbose {
		fmt.Printf("Local address: %s\n", localAddr.String())
		fmt.Println("\n[1] Performing STUN binding...")
	}

	// Perform STUN binding - validate router returns its public address
	mappedAddr, err := performSTUN(conn, routerUDPAddr, cfg.Username, cfg.Password, cfg.ExpectedPublicIP, cfg.ExpectedPort)
	if err != nil {
		result.Error = fmt.Errorf("STUN binding failed: %w", err)
		return result
	}
	result.MappedAddr = mappedAddr

	if cfg.Verbose {
		fmt.Printf("Mapped address: %s\n", mappedAddr)
		fmt.Printf("\n[2] Waiting for %d messages...\n", cfg.MessageCount)
	}

	// Handle incoming messages
	buf := make([]byte, 1500)
	pongBuf := make([]byte, 32)
	copy(pongBuf[:4], "PONG")

	for i := 0; i < cfg.MessageCount; i++ {
		conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			result.Error = fmt.Errorf("read error on message %d: %w", i+1, err)
			return result
		}

		result.MessagesReceived++

		if cfg.Verbose {
			fmt.Printf("  Received: %q from %s\n", string(buf[:n]), addr.String())
		}

		// Echo back with PONG prefix, preserving the sequence part
		// If message is "PING-XXXXXXXX", send "PONG-XXXXXXXX"
		pongLen := 4 // Just "PONG" for short messages
		if n >= 5 && buf[0] == 'P' && buf[1] == 'I' && buf[2] == 'N' && buf[3] == 'G' {
			// Copy everything after "PING" including the dash and sequence
			copy(pongBuf[4:], buf[4:n])
			pongLen = n
		}

		// Reply to the source address (router's connected socket for bidirectional forwarding)
		_, err = conn.WriteToUDP(pongBuf[:pongLen], addr)
		if err != nil {
			result.Error = fmt.Errorf("write error on pong %d: %w", i+1, err)
			return result
		}
		result.MessagesSent++

		if cfg.Verbose {
			fmt.Printf("  Sent: %q to %s\n", string(pongBuf[:pongLen]), addr.String())
		}
	}

	if cfg.Verbose {
		fmt.Println("\n=== Server completed successfully ===")
	}

	return result
}

// RunAsync starts the server in a goroutine and returns the listen address.
// Results are sent to the returned channel when complete.
func RunAsync(cfg Config) (listenAddr string, resultChan chan *Result, err error) {
	if cfg.Username == "" || cfg.Password == "" {
		return "", nil, fmt.Errorf("username and password are required")
	}

	// Determine local bind address (default to 127.0.0.1, use ::1 for IPv6)
	localBindAddr := cfg.LocalBindAddr
	if localBindAddr == "" {
		localBindAddr = "127.0.0.1"
	}

	// Create UDP socket first to get the listen address
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(localBindAddr), Port: cfg.ListenPort})
	if err != nil {
		return "", nil, fmt.Errorf("failed to create socket: %w", err)
	}

	localAddr := conn.LocalAddr().(*net.UDPAddr)
	resultChan = make(chan *Result, 1)

	go func() {
		defer conn.Close()
		result := runWithConn(conn, cfg)
		resultChan <- result
	}()

	return localAddr.String(), resultChan, nil
}

// RunAsyncWithConn starts the server with an existing connection.
// This allows the caller to create the socket first, get the address for binding setup,
// then start the server without port conflicts.
func RunAsyncWithConn(conn *net.UDPConn, cfg Config) (resultChan chan *Result, err error) {
	if cfg.Username == "" || cfg.Password == "" {
		return nil, fmt.Errorf("username and password are required")
	}

	resultChan = make(chan *Result, 1)

	go func() {
		defer conn.Close()
		result := runWithConn(conn, cfg)
		resultChan <- result
	}()

	return resultChan, nil
}

// runWithConn runs the server logic with an existing connection.
func runWithConn(conn *net.UDPConn, cfg Config) *Result {
	result := &Result{
		ListenAddr: conn.LocalAddr().String(),
	}

	if cfg.MessageCount <= 0 {
		cfg.MessageCount = 5
	}

	routerUDPAddr, err := net.ResolveUDPAddr("udp", cfg.RouterAddr)
	if err != nil {
		result.Error = fmt.Errorf("failed to resolve router address: %w", err)
		return result
	}

	if cfg.Verbose {
		fmt.Println("=== UDP Server (Backend) ===")
		fmt.Printf("Router: %s\n", cfg.RouterAddr)
		fmt.Printf("Local address: %s\n", result.ListenAddr)
		fmt.Println("\n[1] Performing STUN binding...")
	}

	// Perform STUN binding - validate router returns its public address
	mappedAddr, err := performSTUN(conn, routerUDPAddr, cfg.Username, cfg.Password, cfg.ExpectedPublicIP, cfg.ExpectedPort)
	if err != nil {
		result.Error = fmt.Errorf("STUN binding failed: %w", err)
		return result
	}
	result.MappedAddr = mappedAddr

	if cfg.Verbose {
		fmt.Printf("Mapped address: %s\n", mappedAddr)
		fmt.Printf("\n[2] Waiting for %d messages...\n", cfg.MessageCount)
	}

	buf := make([]byte, 1500)
	pongBuf := make([]byte, 32)
	copy(pongBuf[:4], "PONG")

	dataMessagesReceived := 0
	for dataMessagesReceived < cfg.MessageCount {
		conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			result.Error = fmt.Errorf("read error on message %d: %w", dataMessagesReceived+1, err)
			return result
		}

		// Check if this is a STUN binding request (forwarded from client by router)
		if stun.IsSTUN(buf[:n]) {
			if cfg.Verbose {
				fmt.Printf("  Received STUN request from %s (client via router), responding...\n", addr.String())
			}
			// Build and send STUN response back to the router (which forwards to client)
			stunResp, err := handleIncomingSTUN(buf[:n], addr, cfg.Password)
			if err != nil {
				if cfg.Verbose {
					fmt.Printf("  Failed to handle STUN: %v\n", err)
				}
				continue
			}
			_, err = conn.WriteToUDP(stunResp, addr)
			if err != nil {
				if cfg.Verbose {
					fmt.Printf("  Failed to send STUN response: %v\n", err)
				}
			}
			continue // Don't count STUN as a data message
		}

		result.MessagesReceived++
		dataMessagesReceived++

		if cfg.Verbose {
			fmt.Printf("  Received: %q from %s\n", string(buf[:n]), addr.String())
		}

		// Echo back with PONG prefix, preserving the sequence part
		// If message is "PING-XXXXXXXX", send "PONG-XXXXXXXX"
		pongLen := 4 // Just "PONG" for short messages
		if n >= 5 && buf[0] == 'P' && buf[1] == 'I' && buf[2] == 'N' && buf[3] == 'G' {
			// Copy everything after "PING" including the dash and sequence
			copy(pongBuf[4:], buf[4:n])
			pongLen = n
		}

		// Reply to the source address (router's connected socket for bidirectional forwarding)
		_, err = conn.WriteToUDP(pongBuf[:pongLen], addr)
		if err != nil {
			result.Error = fmt.Errorf("write error on pong %d: %w", dataMessagesReceived, err)
			return result
		}
		result.MessagesSent++

		if cfg.Verbose {
			fmt.Printf("  Sent: %q to %s\n", string(pongBuf[:pongLen]), addr.String())
		}
	}

	if cfg.Verbose {
		fmt.Println("\n=== Server completed successfully ===")
	}

	return result
}

// handleIncomingSTUN handles a STUN binding request forwarded from the router.
// It builds a STUN binding response with the source address as the mapped address.
func handleIncomingSTUN(data []byte, srcAddr *net.UDPAddr, password string) ([]byte, error) {
	// Parse the incoming STUN message
	msg, err := stun.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse STUN: %w", err)
	}

	// Build response with the source address as the mapped address
	// The source address here is the router's connected socket, but the client
	// will receive this via the router which knows to forward it back
	ip := srcAddr.IP.To4()
	if ip == nil {
		ip = srcAddr.IP.To16()
	}

	candidates := []stun.Candidate{{
		IP:   ip,
		Port: uint16(srcAddr.Port),
	}}

	return stun.BuildBindingResponse(msg, candidates, password)
}

// performSTUN sends a STUN binding request and returns the mapped address.
// If expectedIP and expectedPort are set, validates that the response contains the router's public address.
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

	// Validate that STUN response contains the router's public address
	if expectedIP != "" {
		if mappedIP != expectedIP {
			return "", fmt.Errorf("STUN response IP mismatch: got %s, expected router public IP %s", mappedIP, expectedIP)
		}
	}
	if expectedPort != 0 {
		if port != expectedPort {
			return "", fmt.Errorf("STUN response port mismatch: got %d, expected router port %d", port, expectedPort)
		}
	}

	return mappedAddr, nil
}
