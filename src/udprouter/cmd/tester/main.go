// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// tester orchestrates a full integration test of the UDP router.
// It runs the router, server, and client in-process.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/nvidia/dante/src/udprouter/pkg/router"
	"github.com/nvidia/dante/src/udprouter/pkg/stats"
	"github.com/nvidia/dante/src/udprouter/pkg/testclient"
	"github.com/nvidia/dante/src/udprouter/pkg/testserver"
)

// AllocateRequest mirrors the binding allocation request.
type AllocateRequest struct {
	SessionID       string `json:"sessionId"`
	DestinationAddr string `json:"sessionDestinationAddress"`
	MaxDuration     int    `json:"maxDuration"`
}

// AllocateResponse mirrors the binding allocation response.
type AllocateResponse struct {
	SessionPublicAddr string `json:"sessionPublicAddress"`
	Password          string `json:"password"`
	Username          string `json:"username"`
	StunPort          int    `json:"stunPort"`
	StunServerAddr    string `json:"stunServerAddress"`
}

// DebugStatsResponse matches the HTTP server's response.
type DebugStatsResponse struct {
	Router           stats.Snapshot                   `json:"router"`
	Runtime          stats.RuntimeStats               `json:"runtime"`
	ReceivedLengths  stats.PacketLenHistogramSnapshot `json:"receivedLengths,omitempty"`
	ForwardedLengths stats.PacketLenHistogramSnapshot `json:"forwardedLengths,omitempty"`
}

func main() {
	pingCount := flag.Int("pings", 3, "Number of ping-pong exchanges (basic mode)")
	verbose := flag.Bool("verbose", true, "Enable verbose output")
	loadTest := flag.Bool("load", false, "Run sustained load test instead of basic test")
	loadDuration := flag.Duration("duration", 60*time.Second, "Duration for load test")
	checkMetrics := flag.Bool("metrics", false, "Check and display metrics after test")
	numClients := flag.Int("clients", 1, "Number of concurrent client/server pairs for load test")
	cleanupTest := flag.Bool("cleanup", false, "Run session cleanup tests (DELETE and idle timeout)")
	idleTimeout := flag.Duration("idle-timeout", 10*time.Second, "Idle timeout for cleanup test")
	useIPv6 := flag.Bool("ipv6", false, "Use IPv6 addresses instead of IPv4")
	mixedMode := flag.Bool("mixed", false, "Use IPv6 client + IPv4 server (dual-stack test)")
	flag.Parse()

	if *cleanupTest {
		runCleanupTest(*idleTimeout, *verbose, *useIPv6)
	} else if *mixedMode {
		runMixedIPTest(*pingCount, *verbose, *checkMetrics)
	} else if *loadTest {
		runLoadTest(*loadDuration, *verbose, *checkMetrics, *numClients, *useIPv6)
	} else {
		runBasicTest(*pingCount, *verbose, *checkMetrics, *useIPv6)
	}
}

func runBasicTest(pingCount int, verbose bool, checkMetrics bool, useIPv6 bool) {
	fmt.Println("╔══════════════════════════════════════════╗")
	fmt.Println("║     UDP Router Integration Tester        ║")
	fmt.Println("╚══════════════════════════════════════════╝")
	fmt.Println()

	// Determine addresses based on IP version
	// Note: For testing, we use localhost as the "public IP" so the /v1/ready probe works.
	// In real deployments, this would be an actual public IP (EIP).
	var testPublicIP, httpListenAddr, localBindAddr string
	var listenAddr, listenAddrV6 string
	if useIPv6 {
		fmt.Println("Using IPv6 mode")
		testPublicIP = "::1" // Use localhost for readiness probe
		listenAddrV6 = "::"  // IPv6 only
		httpListenAddr = "::1"
		localBindAddr = "::1"
	} else {
		testPublicIP = "127.0.0.1" // Use localhost for readiness probe
		listenAddr = "0.0.0.0"     // IPv4 only
		httpListenAddr = "127.0.0.1"
		localBindAddr = "127.0.0.1"
	}
	fmt.Printf("Test public IP: %s\n", testPublicIP)
	fmt.Println()

	// Step 1: Start the router
	fmt.Println("[1/5] Starting router...")
	service, err := router.StartService(router.ServiceConfig{
		DisableAuth:    true,           // Disable auth for testing
		PublicAddr:     testPublicIP,   // Set test public IP
		ListenAddr:     listenAddr,     // UDP IPv4 listen address (empty for IPv6-only)
		ListenAddrV6:   listenAddrV6,   // UDP IPv6 listen address (empty for IPv4-only)
		HTTPListenAddr: httpListenAddr, // HTTP listen address
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start router: %v\n", err)
		os.Exit(1)
	}
	defer service.Stop()

	routerAddr := service.GetUDPAddr()
	routerPort := service.Config.UDP.ListenPort
	apiAddr := service.GetHTTPAddr()
	fmt.Printf("  Router UDP: %s\n", routerAddr)
	fmt.Printf("  Router HTTP: %s\n", apiAddr)
	fmt.Printf("  Router Public IP: %s (port %d)\n", testPublicIP, routerPort)

	// Wait for HTTP to be ready
	fmt.Println("  Waiting for router to be ready...")
	if err := waitForHTTP(apiAddr+"/v1/ready", 10*time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "Router failed to become ready: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("  Router is ready!")

	// Capture initial stats
	var initialStats *DebugStatsResponse
	if checkMetrics {
		initialStats, _ = getDebugStats(apiAddr)
	}

	// Step 2: Get an available port for the server
	fmt.Println("\n[2/5] Reserving port for server (backend)...")

	// Create a temporary socket to get an available port
	tempConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(localBindAddr), Port: 0})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to get available port: %v\n", err)
		os.Exit(1)
	}
	serverPort := tempConn.LocalAddr().(*net.UDPAddr).Port
	serverListenAddr := tempConn.LocalAddr().String()
	tempConn.Close() // Release the port so the real server can use it
	fmt.Printf("  Reserved server address: %s\n", serverListenAddr)

	// Step 3: Create binding via HTTP API
	fmt.Println("\n[3/5] Creating binding via HTTP API...")
	sessionID := fmt.Sprintf("test-session-%d", time.Now().UnixNano())
	allocResp, err := createBinding(apiAddr, AllocateRequest{
		SessionID:       sessionID,
		DestinationAddr: serverListenAddr,
		MaxDuration:     300,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create binding: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  Session ID: %s\n", sessionID)
	fmt.Printf("  Username: %s\n", allocResp.Username)
	fmt.Printf("  Password: %s\n", allocResp.Password)

	// Step 4: Start the server on the reserved port with credentials
	fmt.Println("\n[4/5] Starting server with credentials...")
	realServerListenAddr, realServerResultChan, err := testserver.RunAsync(testserver.Config{
		RouterAddr:       routerAddr,
		ListenPort:       serverPort, // Use the reserved port
		Username:         allocResp.Username,
		Password:         allocResp.Password,
		MessageCount:     pingCount,
		Verbose:          verbose,
		ExpectedPublicIP: testPublicIP,       // Validate STUN returns router's public IP
		ExpectedPort:     uint16(routerPort), // Validate STUN returns router's port
		LocalBindAddr:    localBindAddr,      // IPv4/IPv6 bind address
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start server: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  Server listening on: %s\n", realServerListenAddr)

	// Give server time to perform STUN binding
	time.Sleep(500 * time.Millisecond)

	// Step 5: Run client
	fmt.Println("\n[5/5] Running client...")
	var wg sync.WaitGroup
	var clientResult *testclient.Result
	var serverResult *testserver.Result

	wg.Add(1)
	go func() {
		defer wg.Done()
		// Note: STUN response returns client's reflexive address (what router sees)
		// not the router's public IP, so we don't validate ExpectedPublicIP/Port here
		clientResult = testclient.Run(testclient.Config{
			RouterAddr:    routerAddr,
			Username:      allocResp.Username,
			Password:      allocResp.Password,
			PingCount:     pingCount,
			Verbose:       verbose,
			LocalBindAddr: localBindAddr, // IPv4/IPv6 bind address
		})
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		serverResult = <-realServerResultChan
	}()

	wg.Wait()

	// Report results
	fmt.Println()
	fmt.Println("═══════════════════════════════════════════")
	fmt.Println("                  RESULTS                  ")
	fmt.Println("═══════════════════════════════════════════")

	success := true

	if clientResult.Error != nil {
		fmt.Printf("❌ Client error: %v\n", clientResult.Error)
		success = false
	} else {
		fmt.Printf("✓ Client: sent %d pings, received %d pongs\n",
			clientResult.PingsSent, clientResult.PongsReceived)
	}

	if serverResult.Error != nil {
		fmt.Printf("❌ Server error: %v\n", serverResult.Error)
		success = false
	} else {
		fmt.Printf("✓ Server: received %d messages, sent %d responses\n",
			serverResult.MessagesReceived, serverResult.MessagesSent)
	}

	// Check and display metrics if requested
	if checkMetrics {
		fmt.Println()
		fmt.Println("═══════════════════════════════════════════")
		fmt.Println("                  METRICS                  ")
		fmt.Println("═══════════════════════════════════════════")

		finalStats, err := getDebugStats(apiAddr)
		if err != nil {
			fmt.Printf("Failed to get metrics: %v\n", err)
		} else {
			printMetricsDelta(initialStats, finalStats)
		}
	}

	fmt.Println()
	if success {
		fmt.Println("╔══════════════════════════════════════════╗")
		fmt.Println("║     ✓ Integration test PASSED!           ║")
		fmt.Println("╚══════════════════════════════════════════╝")
	} else {
		fmt.Println("╔══════════════════════════════════════════╗")
		fmt.Println("║     ✗ Integration test FAILED!           ║")
		fmt.Println("╚══════════════════════════════════════════╝")
		os.Exit(1)
	}
}

// runMixedIPTest tests dual-stack mode: IPv6 client + IPv4 server
func runMixedIPTest(pingCount int, verbose bool, checkMetrics bool) {
	fmt.Println("╔══════════════════════════════════════════╗")
	fmt.Println("║  Dual-Stack Test: IPv6 Client + IPv4 Srv ║")
	fmt.Println("╚══════════════════════════════════════════╝")
	fmt.Println()

	// Set up dual-stack addresses
	// Note: Use localhost for readiness probe to work in local testing
	testPublicIPv4 := "127.0.0.1" // Use localhost for readiness probe
	testPublicIPv6 := "::1"       // Use localhost IPv6 for readiness probe
	listenAddr := "0.0.0.0"       // IPv4
	listenAddrV6 := "::"          // IPv6
	httpListenAddr := "127.0.0.1" // HTTP on IPv4
	serverBindAddr := "127.0.0.1" // Server binds IPv4
	clientBindAddr := "::1"       // Client binds IPv6

	fmt.Printf("IPv4 public: %s, IPv6 public: %s\n", testPublicIPv4, testPublicIPv6)
	fmt.Printf("Server: IPv4 (%s), Client: IPv6 (%s)\n", serverBindAddr, clientBindAddr)
	fmt.Println()

	// Step 1: Start the router in dual-stack mode
	fmt.Println("[1/5] Starting router in dual-stack mode...")
	service, err := router.StartService(router.ServiceConfig{
		DisableAuth:    true,
		PublicAddr:     testPublicIPv4, // IPv4 public address
		PublicAddrV6:   testPublicIPv6, // IPv6 public address
		ListenAddr:     listenAddr,     // Listen on IPv4
		ListenAddrV6:   listenAddrV6,   // Listen on IPv6 (enables dual-stack)
		HTTPListenAddr: httpListenAddr,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start router: %v\n", err)
		os.Exit(1)
	}
	defer service.Stop()

	routerPort := service.Config.UDP.ListenPort
	apiAddr := service.GetHTTPAddr()
	fmt.Printf("  Router UDP IPv4: %s:%d\n", listenAddr, routerPort)
	fmt.Printf("  Router UDP IPv6: [%s]:%d\n", listenAddrV6, routerPort)
	fmt.Printf("  Router HTTP: %s\n", apiAddr)

	// Wait for HTTP to be ready
	fmt.Println("  Waiting for router to be ready...")
	if err := waitForHTTP(apiAddr+"/v1/ready", 10*time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "Router failed to become ready: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("  Router is ready!")

	// Step 2: Reserve port for server (IPv4)
	fmt.Println("\n[2/5] Reserving port for server (IPv4 backend)...")
	tempConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(serverBindAddr), Port: 0})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to get available port: %v\n", err)
		os.Exit(1)
	}
	serverPort := tempConn.LocalAddr().(*net.UDPAddr).Port
	serverListenAddr := tempConn.LocalAddr().String()
	tempConn.Close()
	fmt.Printf("  Reserved server address: %s\n", serverListenAddr)

	// Step 3: Create binding via HTTP API
	fmt.Println("\n[3/5] Creating binding via HTTP API...")
	sessionID := fmt.Sprintf("mixed-test-%d", time.Now().UnixNano())
	allocResp, err := createBinding(apiAddr, AllocateRequest{
		SessionID:       sessionID,
		DestinationAddr: serverListenAddr,
		MaxDuration:     300,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create binding: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  Session ID: %s\n", sessionID)
	fmt.Printf("  Username (ufrag): %s\n", allocResp.Username)
	fmt.Printf("  Password: %s\n", allocResp.Password)
	fmt.Printf("  STUN Server: %s:%d\n", allocResp.StunServerAddr, allocResp.StunPort)

	// Step 4: Start server (IPv4) and client (IPv6)
	fmt.Println("\n[4/5] Starting IPv4 server and IPv6 client...")

	// Server uses IPv4 to connect to router
	routerAddrForServer := fmt.Sprintf("%s:%d", serverBindAddr, routerPort)
	realServerListenAddr, realServerResultChan, err := testserver.RunAsync(testserver.Config{
		RouterAddr:       routerAddrForServer,
		ListenPort:       serverPort,
		Username:         allocResp.Username,
		Password:         allocResp.Password,
		MessageCount:     pingCount,
		Verbose:          verbose,
		ExpectedPublicIP: testPublicIPv4,
		ExpectedPort:     uint16(routerPort),
		LocalBindAddr:    serverBindAddr, // IPv4
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start server: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  Server listening on: %s (IPv4)\n", realServerListenAddr)

	// Wait for server STUN to complete
	time.Sleep(500 * time.Millisecond)

	// Client uses IPv6 to connect to router
	routerAddrForClient := fmt.Sprintf("[::1]:%d", routerPort)
	fmt.Printf("  Client connecting to router at: %s (IPv6)\n", routerAddrForClient)

	// Step 5: Run client (IPv6) and wait for results
	fmt.Printf("\n[5/5] Running %d ping-pong exchanges (IPv6 client → IPv4 server)...\n", pingCount)

	var wg sync.WaitGroup
	var clientResult *testclient.Result
	var serverResult *testserver.Result

	wg.Add(1)
	go func() {
		defer wg.Done()
		clientResult = testclient.Run(testclient.Config{
			RouterAddr:    routerAddrForClient,
			Username:      allocResp.Username,
			Password:      allocResp.Password,
			PingCount:     pingCount,
			Verbose:       verbose,
			LocalBindAddr: clientBindAddr, // IPv6
		})
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		serverResult = <-realServerResultChan
	}()

	wg.Wait()

	// Report results
	success := true

	if clientResult.Error != nil {
		fmt.Printf("  ❌ Client error: %v\n", clientResult.Error)
		success = false
	} else {
		fmt.Printf("  ✓ Client (IPv6): sent %d pings, received %d pongs\n",
			clientResult.PingsSent, clientResult.PongsReceived)
	}

	if serverResult.Error != nil {
		fmt.Printf("  ❌ Server error: %v\n", serverResult.Error)
		success = false
	} else {
		fmt.Printf("  ✓ Server (IPv4): received %d messages, sent %d responses\n",
			serverResult.MessagesReceived, serverResult.MessagesSent)
	}

	// Print metrics if requested
	if checkMetrics {
		fmt.Println("\n[Metrics]")
		if stats, err := getDebugStats(apiAddr); err == nil {
			fmt.Printf("  Packets Received:  %d\n", stats.Router.PacketsReceived)
			fmt.Printf("  Packets Forwarded: %d\n", stats.Router.PacketsForwarded)
			fmt.Printf("  STUN Requests:     %d\n", stats.Router.STUNRequests)
			fmt.Printf("  STUN Validated:    %d\n", stats.Router.STUNValidated)
		}
	}

	fmt.Println()
	if success {
		fmt.Println("╔══════════════════════════════════════════╗")
		fmt.Println("║     ✓ Dual-stack test PASSED!            ║")
		fmt.Println("╚══════════════════════════════════════════╝")
	} else {
		fmt.Println("╔══════════════════════════════════════════╗")
		fmt.Println("║     ✗ Dual-stack test FAILED!            ║")
		fmt.Println("╚══════════════════════════════════════════╝")
		os.Exit(1)
	}
}

func runLoadTest(duration time.Duration, verbose bool, checkMetrics bool, numClients int, useIPv6 bool) {
	fmt.Println("╔══════════════════════════════════════════╗")
	fmt.Println("║   UDP Router Load Test + Allocation Test ║")
	fmt.Println("╚══════════════════════════════════════════╝")
	fmt.Println()
	fmt.Printf("Duration: %v\n", duration)
	fmt.Printf("Clients:  %d\n", numClients)
	fmt.Println()

	// Determine addresses based on IP version
	// Note: Use localhost for readiness probe to work in local testing
	var testPublicIP, httpListenAddr, localBindAddr string
	var listenAddr, listenAddrV6 string
	if useIPv6 {
		fmt.Println("Using IPv6 mode")
		testPublicIP = "::1" // Use localhost for readiness probe
		listenAddrV6 = "::"
		httpListenAddr = "::1"
		localBindAddr = "::1"
	} else {
		testPublicIP = "127.0.0.1" // Use localhost for readiness probe
		listenAddr = "0.0.0.0"
		httpListenAddr = "127.0.0.1"
		localBindAddr = "127.0.0.1"
	}
	fmt.Printf("Test public IP: %s\n", testPublicIP)
	fmt.Println()

	// Step 1: Start the router
	fmt.Println("[1/4] Starting router...")
	service, err := router.StartService(router.ServiceConfig{
		DisableAuth:    true,
		PublicAddr:     testPublicIP,
		ListenAddr:     listenAddr,
		ListenAddrV6:   listenAddrV6,
		HTTPListenAddr: httpListenAddr,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start router: %v\n", err)
		os.Exit(1)
	}
	defer service.Stop()

	routerAddr := service.GetUDPAddr()
	routerPort := service.Config.UDP.ListenPort
	apiAddr := service.GetHTTPAddr()
	fmt.Printf("  Router UDP: %s\n", routerAddr)
	fmt.Printf("  Router HTTP: %s\n", apiAddr)
	fmt.Printf("  Router Public IP: %s (port %d)\n", testPublicIP, routerPort)

	if err := waitForHTTP(apiAddr+"/v1/ready", 10*time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "Router failed to become ready: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("  Router is ready!")

	// Step 2: Create sockets, bindings, then start servers (avoids port conflicts)
	fmt.Printf("\n[2/4] Setting up %d server(s) and binding(s)...\n", numClients)

	type clientSetup struct {
		sessionID  string
		serverAddr string
		serverConn *net.UDPConn
		allocResp  *AllocateResponse
		serverChan chan *testserver.Result
	}
	setups := make([]clientSetup, numClients)

	// First, create all sockets and bindings (keep sockets open to avoid port conflicts)
	for i := 0; i < numClients; i++ {
		// Create socket on port 0 and keep it open
		conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(localBindAddr), Port: 0})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to create socket for server %d: %v\n", i, err)
			os.Exit(1)
		}
		serverListenAddr := conn.LocalAddr().String()

		sessionID := fmt.Sprintf("load-test-%d-%d", time.Now().UnixNano(), i)

		// Create binding with the server address (while socket is still open)
		allocResp, err := createBinding(apiAddr, AllocateRequest{
			SessionID:       sessionID,
			DestinationAddr: serverListenAddr,
			MaxDuration:     int(duration.Seconds()) + 60,
		})
		if err != nil {
			conn.Close()
			fmt.Fprintf(os.Stderr, "Failed to create binding for client %d: %v\n", i, err)
			os.Exit(1)
		}

		setups[i] = clientSetup{
			sessionID:  sessionID,
			serverAddr: serverListenAddr,
			serverConn: conn,
			allocResp:  allocResp,
		}

		if verbose || numClients <= 5 {
			fmt.Printf("  [%d] Session: %s, Server: %s\n", i, sessionID, serverListenAddr)
		}
	}
	if numClients > 5 {
		fmt.Printf("  ... created %d bindings\n", numClients)
	}

	// Now start all servers using their pre-created sockets
	for i := 0; i < numClients; i++ {
		serverResultChan, err := testserver.RunAsyncWithConn(setups[i].serverConn, testserver.Config{
			RouterAddr:       routerAddr,
			Username:         setups[i].allocResp.Username,
			Password:         setups[i].allocResp.Password,
			MessageCount:     10000000, // High count - we'll stop with context
			Verbose:          false,
			ExpectedPublicIP: testPublicIP,       // Validate STUN returns router's public IP
			ExpectedPort:     uint16(routerPort), // Validate STUN returns router's port
			LocalBindAddr:    localBindAddr,      // IPv4/IPv6 bind address
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to start server %d: %v\n", i, err)
			os.Exit(1)
		}
		setups[i].serverChan = serverResultChan
	}

	// Give servers time to complete STUN binding
	time.Sleep(500 * time.Millisecond)

	// Step 3: Capture initial stats
	fmt.Println("\n[3/4] Capturing initial stats...")
	initialRuntimeStats := stats.GetRuntimeStats()
	initialDebugStats, _ := getDebugStats(apiAddr)

	// Force a GC before starting to get clean baseline
	runtime.GC()
	initialRuntimeStats = stats.GetRuntimeStats()

	fmt.Printf("  Initial GC runs: %d\n", initialRuntimeStats.NumGC)
	fmt.Printf("  Initial allocations: %d\n", initialRuntimeStats.Mallocs)
	fmt.Printf("  Initial heap objects: %d\n", initialRuntimeStats.HeapObjects)

	// Step 4: Run sustained load test
	fmt.Println("\n[4/4] Running sustained load test...")
	fmt.Printf("  Sending ping-pongs for %v with %d client(s)...\n", duration, numClients)

	// Create sustained clients for all setups
	clients := make([]*testclient.SustainedClient, numClients)
	for i := 0; i < numClients; i++ {
		// Note: STUN response returns client's reflexive address (what router sees)
		// not the router's public IP, so we don't validate ExpectedPublicIP/Port
		client, err := testclient.NewSustainedClient(testclient.SustainedConfig{
			RouterAddr:    routerAddr,
			Username:      setups[i].allocResp.Username,
			Password:      setups[i].allocResp.Password,
			Verbose:       verbose && numClients == 1,
			LocalBindAddr: localBindAddr, // IPv4/IPv6 bind address
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to create sustained client %d: %v\n", i, err)
			os.Exit(1)
		}
		clients[i] = client
		defer client.Close()
	}

	fmt.Printf("  %d sustained client(s) ready, starting load...\n", numClients)

	stopChan := make(chan struct{})
	var loadWg sync.WaitGroup

	// Run sustained ping-pong loop for each client
	for i := 0; i < numClients; i++ {
		loadWg.Add(1)
		client := clients[i]
		go func() {
			defer loadWg.Done()
			for {
				select {
				case <-stopChan:
					return
				default:
				}
				client.PingPong()
			}
		}()
	}

	// Progress reporter
	startTime := time.Now()
	ticker := time.NewTicker(5 * time.Second)
	go func() {
		for {
			select {
			case <-ticker.C:
				elapsed := time.Since(startTime)
				var totalPings, totalPongs, totalErrs uint64
				for _, c := range clients {
					p, po, e := c.GetStats()
					totalPings += p
					totalPongs += po
					totalErrs += e
				}
				fmt.Printf("  [%v] Pings: %d, Pongs: %d, Errors: %d, Rate: %.0f/sec\n",
					elapsed.Round(time.Second),
					totalPings, totalPongs, totalErrs,
					float64(totalPings)/elapsed.Seconds())
			case <-stopChan:
				ticker.Stop()
				return
			}
		}
	}()

	// Wait for duration
	time.Sleep(duration)
	close(stopChan)
	loadWg.Wait()

	// Get final client stats
	var totalPings, totalPongs, clientErrors uint64
	var totalErrStats testclient.ErrorStats
	for _, c := range clients {
		p, po, e := c.GetStats()
		totalPings += p
		totalPongs += po
		clientErrors += e

		errStats := c.GetErrorStats()
		totalErrStats.WriteErrors += errStats.WriteErrors
		totalErrStats.ReadTimeouts += errStats.ReadTimeouts
		totalErrStats.ReadErrors += errStats.ReadErrors
		totalErrStats.MismatchedPongs += errStats.MismatchedPongs
		totalErrStats.MalformedPackets += errStats.MalformedPackets
	}

	// Stop servers
	for i := 0; i < numClients; i++ {
		select {
		case <-setups[i].serverChan:
		case <-time.After(100 * time.Millisecond):
		}
	}

	// Capture final stats
	finalRuntimeStats := stats.GetRuntimeStats()
	finalDebugStats, _ := getDebugStats(apiAddr)

	// Calculate deltas
	delta := stats.ComputeDelta(initialRuntimeStats, finalRuntimeStats)
	totalMessages := totalPings + totalPongs

	// Report results
	fmt.Println()
	fmt.Println("═══════════════════════════════════════════")
	fmt.Println("              LOAD TEST RESULTS            ")
	fmt.Println("═══════════════════════════════════════════")

	fmt.Printf("\n📊 Throughput:\n")
	fmt.Printf("  Total pings sent:     %d\n", totalPings)
	fmt.Printf("  Total pongs received: %d\n", totalPongs)
	fmt.Printf("  Total messages:       %d\n", totalMessages)
	fmt.Printf("  Messages/second:      %.0f\n", float64(totalMessages)/duration.Seconds())
	fmt.Printf("  Success rate:         %.1f%%\n", float64(totalPongs)/float64(totalPings)*100)

	fmt.Printf("\n❌ Error Breakdown:\n")
	fmt.Printf("  Write errors:         %d\n", totalErrStats.WriteErrors)
	fmt.Printf("  Read timeouts:        %d\n", totalErrStats.ReadTimeouts)
	fmt.Printf("  Read errors:          %d\n", totalErrStats.ReadErrors)
	fmt.Printf("  ├─ Mismatched pongs:  %d (out-of-order, discarded while waiting)\n", totalErrStats.MismatchedPongs)
	fmt.Printf("  └─ Malformed packets: %d (received while waiting)\n", totalErrStats.MalformedPackets)

	// Collect and display malformed packet samples
	var allMalformedSamples []string
	for _, c := range clients {
		allMalformedSamples = append(allMalformedSamples, c.GetMalformedSamples()...)
	}
	if len(allMalformedSamples) > 0 {
		fmt.Printf("\n🔍 Malformed Packet Samples (first %d):\n", len(allMalformedSamples))
		for i, sample := range allMalformedSamples {
			if i >= 10 {
				fmt.Printf("  ... and %d more\n", len(allMalformedSamples)-10)
				break
			}
			fmt.Printf("  [%d] %s\n", i+1, sample)
		}
	}

	fmt.Printf("\n🧮 Allocation Stats:\n")
	fmt.Printf("  GC runs during test:  %d\n", delta.GCRuns)
	fmt.Printf("  Total allocations:    %d\n", delta.Allocations)
	fmt.Printf("  Total bytes allocated: %d (%.2f MB)\n", delta.BytesAlloc, float64(delta.BytesAlloc)/(1024*1024))
	fmt.Printf("  Allocations/message:  %.2f\n", float64(delta.Allocations)/float64(totalMessages))
	fmt.Printf("  Bytes/message:        %.2f\n", float64(delta.BytesAlloc)/float64(totalMessages))

	fmt.Printf("\n📈 Memory Stats:\n")
	fmt.Printf("  Initial heap objects: %d\n", initialRuntimeStats.HeapObjects)
	fmt.Printf("  Final heap objects:   %d\n", finalRuntimeStats.HeapObjects)
	fmt.Printf("  Heap growth:          %d objects\n", int64(finalRuntimeStats.HeapObjects)-int64(initialRuntimeStats.HeapObjects))
	fmt.Printf("  Final heap size:      %.2f MB\n", float64(finalRuntimeStats.HeapAlloc)/(1024*1024))
	fmt.Printf("  Total GC pause time:  %.2f ms\n", float64(finalRuntimeStats.PauseTotalNs-initialRuntimeStats.PauseTotalNs)/1e6)

	if checkMetrics || true { // Always show router metrics for load test
		fmt.Printf("\n📡 Router Metrics:\n")
		if initialDebugStats != nil && finalDebugStats != nil {
			fmt.Printf("  Packets received:  %d\n", finalDebugStats.Router.PacketsReceived-initialDebugStats.Router.PacketsReceived)
			fmt.Printf("  Packets forwarded: %d\n", finalDebugStats.Router.PacketsForwarded-initialDebugStats.Router.PacketsForwarded)
			fmt.Printf("  Packets dropped:   %d\n", finalDebugStats.Router.PacketsDropped-initialDebugStats.Router.PacketsDropped)
			fmt.Printf("  STUN requests:     %d\n", finalDebugStats.Router.STUNRequests-initialDebugStats.Router.STUNRequests)
			fmt.Printf("  Forward errors:    %d\n", finalDebugStats.Router.ForwardErrors-initialDebugStats.Router.ForwardErrors)
			fmt.Printf("  Buffer exhausted:  %d\n", finalDebugStats.Router.BufferExhausted-initialDebugStats.Router.BufferExhausted)
			fmt.Printf("  Zero-byte forwards:%d\n", finalDebugStats.Router.ZeroByteForwards-initialDebugStats.Router.ZeroByteForwards)

			// Pool stats
			poolGets, poolPuts, poolBlocks := service.PoolStats()
			fmt.Printf("  Pool gets:        %d\n", poolGets)
			fmt.Printf("  Pool puts:        %d\n", poolPuts)
			fmt.Printf("  Pool blocks:      %d (times pool was empty)\n", poolBlocks)

			// Packet length histograms
			fmt.Printf("\n📊 Received Packet Length Histogram:\n")
			fmt.Printf("  0 bytes:       %d\n", finalDebugStats.ReceivedLengths.Len0-initialDebugStats.ReceivedLengths.Len0)
			fmt.Printf("  1-10 bytes:    %d\n", finalDebugStats.ReceivedLengths.Len1to10-initialDebugStats.ReceivedLengths.Len1to10)
			fmt.Printf("  11-50 bytes:   %d\n", finalDebugStats.ReceivedLengths.Len11to50-initialDebugStats.ReceivedLengths.Len11to50)
			fmt.Printf("  51-100 bytes:  %d\n", finalDebugStats.ReceivedLengths.Len51to100-initialDebugStats.ReceivedLengths.Len51to100)
			fmt.Printf("  101-500 bytes: %d\n", finalDebugStats.ReceivedLengths.Len101to500-initialDebugStats.ReceivedLengths.Len101to500)
			fmt.Printf("  501-1000 bytes:%d\n", finalDebugStats.ReceivedLengths.Len501to1k-initialDebugStats.ReceivedLengths.Len501to1k)
			fmt.Printf("  1001-1500 bytes:%d\n", finalDebugStats.ReceivedLengths.Len1kto1500-initialDebugStats.ReceivedLengths.Len1kto1500)

			fmt.Printf("\n📊 Forwarded Packet Length Histogram:\n")
			fmt.Printf("  0 bytes:       %d\n", finalDebugStats.ForwardedLengths.Len0-initialDebugStats.ForwardedLengths.Len0)
			fmt.Printf("  1-10 bytes:    %d\n", finalDebugStats.ForwardedLengths.Len1to10-initialDebugStats.ForwardedLengths.Len1to10)
			fmt.Printf("  11-50 bytes:   %d\n", finalDebugStats.ForwardedLengths.Len11to50-initialDebugStats.ForwardedLengths.Len11to50)
			fmt.Printf("  51-100 bytes:  %d\n", finalDebugStats.ForwardedLengths.Len51to100-initialDebugStats.ForwardedLengths.Len51to100)
			fmt.Printf("  101-500 bytes: %d\n", finalDebugStats.ForwardedLengths.Len101to500-initialDebugStats.ForwardedLengths.Len101to500)
			fmt.Printf("  501-1000 bytes:%d\n", finalDebugStats.ForwardedLengths.Len501to1k-initialDebugStats.ForwardedLengths.Len501to1k)
			fmt.Printf("  1001-1500 bytes:%d\n", finalDebugStats.ForwardedLengths.Len1kto1500-initialDebugStats.ForwardedLengths.Len1kto1500)
		}
	}

	// Verify zero-allocation goal
	fmt.Println()
	allocsPerMsg := float64(delta.Allocations) / float64(totalMessages)
	if allocsPerMsg < 1 {
		fmt.Println("✅ Near zero-allocation forwarding achieved!")
	} else if allocsPerMsg < 5 {
		fmt.Println("⚠️  Low allocation overhead")
	} else {
		fmt.Println("❌ High allocation count - optimization needed")
	}

	fmt.Println()
	fmt.Println("╔══════════════════════════════════════════╗")
	fmt.Println("║     ✓ Load test completed!               ║")
	fmt.Println("╚══════════════════════════════════════════╝")
}

// getDebugStats fetches stats from the debug endpoint
func getDebugStats(apiAddr string) (*DebugStatsResponse, error) {
	resp, err := http.Get(apiAddr + "/debug/stats")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var stats DebugStatsResponse
	if err := json.NewDecoder(resp.Body).Decode(&stats); err != nil {
		return nil, err
	}
	return &stats, nil
}

// printMetricsDelta prints the difference between two stats snapshots
func printMetricsDelta(before, after *DebugStatsResponse) {
	if before == nil || after == nil {
		fmt.Println("Unable to compute metrics delta")
		return
	}

	fmt.Printf("Router Metrics:\n")
	fmt.Printf("  Packets received:  %d\n", after.Router.PacketsReceived-before.Router.PacketsReceived)
	fmt.Printf("  Packets forwarded: %d\n", after.Router.PacketsForwarded-before.Router.PacketsForwarded)
	fmt.Printf("  Packets dropped:   %d\n", after.Router.PacketsDropped-before.Router.PacketsDropped)
	fmt.Printf("  STUN requests:     %d\n", after.Router.STUNRequests-before.Router.STUNRequests)
	fmt.Printf("  STUN validated:    %d\n", after.Router.STUNValidated-before.Router.STUNValidated)
	fmt.Printf("  STUN rejected:     %d\n", after.Router.STUNRejected-before.Router.STUNRejected)
	fmt.Printf("  Forward errors:    %d\n", after.Router.ForwardErrors-before.Router.ForwardErrors)

	fmt.Printf("\nRuntime Metrics:\n")
	fmt.Printf("  GC runs:           %d\n", after.Runtime.NumGC-before.Runtime.NumGC)
	fmt.Printf("  Allocations:       %d\n", after.Runtime.Mallocs-before.Runtime.Mallocs)
	fmt.Printf("  Bytes allocated:   %d (%.2f KB)\n",
		after.Runtime.TotalAlloc-before.Runtime.TotalAlloc,
		float64(after.Runtime.TotalAlloc-before.Runtime.TotalAlloc)/1024)
	fmt.Printf("  Heap objects:      %d → %d\n", before.Runtime.HeapObjects, after.Runtime.HeapObjects)
	fmt.Printf("  Goroutines:        %d → %d\n", before.Runtime.NumGoroutine, after.Runtime.NumGoroutine)
}

// createBinding sends an allocation request to the HTTP API.
func createBinding(apiAddr string, req AllocateRequest) (*AllocateResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	u, err := url.Parse(apiAddr + "/v1/binding")
	if err != nil {
		return nil, fmt.Errorf("failed to parse URL: %w", err)
	}

	httpReq := &http.Request{
		Method: http.MethodPut,
		URL:    u,
		Header: http.Header{
			"Content-Type": []string{"application/json"},
		},
		Body: io.NopCloser(bytes.NewReader(body)),
	}

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var allocResp AllocateResponse
	if err := json.NewDecoder(resp.Body).Decode(&allocResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &allocResp, nil
}

// waitForHTTP polls a URL until it returns 200 or timeout
func waitForHTTP(rawURL string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get(rawURL)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timeout waiting for %s", rawURL)
}

// DeallocateRequest mirrors the binding deallocation request.
type DeallocateRequest struct {
	SessionID string `json:"sessionId"`
}

// deleteBinding sends a deallocation request to the HTTP API.
func deleteBinding(apiAddr string, sessionID string) error {
	req := DeallocateRequest{SessionID: sessionID}
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}

	u, err := url.Parse(apiAddr + "/v1/binding")
	if err != nil {
		return fmt.Errorf("failed to parse URL: %w", err)
	}

	httpReq := &http.Request{
		Method: http.MethodDelete,
		URL:    u,
		Header: http.Header{
			"Content-Type": []string{"application/json"},
		},
		Body: io.NopCloser(bytes.NewReader(body)),
	}

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	return nil
}

// getBinding retrieves a binding by session ID.
func getBinding(apiAddr string, sessionID string) (map[string]interface{}, error) {
	u, err := url.Parse(apiAddr + "/v1/binding/" + sessionID)
	if err != nil {
		return nil, fmt.Errorf("failed to parse URL: %w", err)
	}

	resp, err := http.Get(u.String())
	if err != nil {
		return nil, fmt.Errorf("HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // Binding not found (expected after delete/timeout)
	}

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return result, nil
}

// runCleanupTest runs session cleanup tests (DELETE and idle timeout).
func runCleanupTest(idleTimeout time.Duration, verbose bool, useIPv6 bool) {
	fmt.Println("╔══════════════════════════════════════════╗")
	fmt.Println("║   UDP Router Session Cleanup Test        ║")
	fmt.Println("╚══════════════════════════════════════════╝")
	fmt.Println()
	fmt.Printf("Idle timeout: %v\n", idleTimeout)
	fmt.Println()

	// Determine addresses based on IP version
	// Note: Use localhost for readiness probe to work in local testing
	var testPublicIP, httpListenAddr, localBindAddr string
	var listenAddr, listenAddrV6 string
	if useIPv6 {
		fmt.Println("Using IPv6 mode")
		testPublicIP = "::1" // Use localhost for readiness probe
		listenAddrV6 = "::"
		httpListenAddr = "::1"
		localBindAddr = "::1"
	} else {
		testPublicIP = "127.0.0.1" // Use localhost for readiness probe
		listenAddr = "0.0.0.0"
		httpListenAddr = "127.0.0.1"
		localBindAddr = "127.0.0.1"
	}
	fmt.Printf("Test public IP: %s\n", testPublicIP)
	fmt.Println()

	// Start the router with short idle timeout
	fmt.Println("[1/6] Starting router with short idle timeout...")
	service, err := router.StartService(router.ServiceConfig{
		DisableAuth:      true,
		PublicAddr:       testPublicIP,
		ListenAddr:       listenAddr,
		ListenAddrV6:     listenAddrV6,
		HTTPListenAddr:   httpListenAddr,
		NoTrafficTimeout: idleTimeout,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start router: %v\n", err)
		os.Exit(1)
	}
	defer service.Stop()

	routerAddr := service.GetUDPAddr()
	routerPort := service.Config.UDP.ListenPort
	apiAddr := service.GetHTTPAddr()
	fmt.Printf("  Router UDP: %s\n", routerAddr)
	fmt.Printf("  Router HTTP: %s\n", apiAddr)
	fmt.Printf("  Idle timeout: %v\n", service.Config.Binding.NoTrafficTimeout)

	if err := waitForHTTP(apiAddr+"/v1/ready", 10*time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "Router failed to become ready: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("  Router is ready!")

	success := true

	// ====== Test 1: DELETE /v1/binding cleanup ======
	fmt.Println("\n[2/6] Testing DELETE /v1/binding cleanup...")

	// Create a binding for delete test
	deleteTestSession := fmt.Sprintf("delete-test-%d", time.Now().UnixNano())
	tempConn1, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(localBindAddr), Port: 0})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to get available port: %v\n", err)
		os.Exit(1)
	}
	serverAddr1 := tempConn1.LocalAddr().String()
	tempConn1.Close()

	allocResp1, err := createBinding(apiAddr, AllocateRequest{
		SessionID:       deleteTestSession,
		DestinationAddr: serverAddr1,
		MaxDuration:     300,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create binding for delete test: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  Created binding: %s (ufrag: %s)\n", deleteTestSession, allocResp1.Username)

	// Verify the binding exists
	binding, err := getBinding(apiAddr, deleteTestSession)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to get binding: %v\n", err)
		os.Exit(1)
	}
	if binding == nil {
		fmt.Fprintf(os.Stderr, "Binding should exist but wasn't found\n")
		os.Exit(1)
	}
	fmt.Printf("  Verified binding exists\n")

	// Delete the binding
	if err := deleteBinding(apiAddr, deleteTestSession); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to delete binding: %v\n", err)
		success = false
	} else {
		fmt.Printf("  Deleted binding: %s\n", deleteTestSession)
	}

	// Verify the binding is gone
	binding, err = getBinding(apiAddr, deleteTestSession)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error checking binding: %v\n", err)
		success = false
	} else if binding != nil {
		fmt.Fprintf(os.Stderr, "Binding should be deleted but still exists\n")
		success = false
	} else {
		fmt.Printf("  ✓ Verified binding was deleted\n")
	}

	// ====== Test 2: Idle timeout cleanup ======
	fmt.Println("\n[3/6] Setting up server and client for idle timeout test...")

	idleTestSession := fmt.Sprintf("idle-test-%d", time.Now().UnixNano())

	// Create socket for server
	tempConn2, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(localBindAddr), Port: 0})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to get available port: %v\n", err)
		os.Exit(1)
	}
	serverPort2 := tempConn2.LocalAddr().(*net.UDPAddr).Port
	serverAddr2 := tempConn2.LocalAddr().String()
	tempConn2.Close()

	allocResp2, err := createBinding(apiAddr, AllocateRequest{
		SessionID:       idleTestSession,
		DestinationAddr: serverAddr2,
		MaxDuration:     300,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create binding for idle test: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  Created binding: %s (ufrag: %s)\n", idleTestSession, allocResp2.Username)

	// Start server to complete STUN binding
	fmt.Println("\n[4/6] Starting server and client to activate binding...")
	realServerListenAddr, realServerResultChan, err := testserver.RunAsync(testserver.Config{
		RouterAddr:       routerAddr,
		ListenPort:       serverPort2,
		Username:         allocResp2.Username,
		Password:         allocResp2.Password,
		MessageCount:     3, // Just a few messages
		Verbose:          verbose,
		ExpectedPublicIP: testPublicIP,
		ExpectedPort:     uint16(routerPort),
		LocalBindAddr:    localBindAddr, // IPv4/IPv6 bind address
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start server: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  Server listening on: %s\n", realServerListenAddr)

	// Give server time to perform STUN binding
	time.Sleep(500 * time.Millisecond)

	// Run client to send a few messages (this activates the binding and sets LastActivity)
	var wg sync.WaitGroup
	var clientResult *testclient.Result
	var serverResult *testserver.Result

	wg.Add(1)
	go func() {
		defer wg.Done()
		clientResult = testclient.Run(testclient.Config{
			RouterAddr:    routerAddr,
			Username:      allocResp2.Username,
			Password:      allocResp2.Password,
			PingCount:     3,
			Verbose:       verbose,
			LocalBindAddr: localBindAddr, // IPv4/IPv6 bind address
		})
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		serverResult = <-realServerResultChan
	}()

	wg.Wait()

	if clientResult.Error != nil {
		fmt.Printf("  ⚠ Client error (non-fatal): %v\n", clientResult.Error)
	} else {
		fmt.Printf("  ✓ Client: sent %d pings, received %d pongs\n",
			clientResult.PingsSent, clientResult.PongsReceived)
	}

	if serverResult.Error != nil {
		fmt.Printf("  ⚠ Server error (non-fatal): %v\n", serverResult.Error)
	} else {
		fmt.Printf("  ✓ Server: received %d messages, sent %d responses\n",
			serverResult.MessagesReceived, serverResult.MessagesSent)
	}

	// Verify binding is active
	binding, err = getBinding(apiAddr, idleTestSession)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error checking binding: %v\n", err)
		success = false
	} else if binding == nil {
		fmt.Fprintf(os.Stderr, "Binding should exist but wasn't found\n")
		success = false
	} else {
		state := binding["state"]
		fmt.Printf("  Binding state: %v\n", state)
	}

	// Wait for idle timeout to expire (plus some buffer for expiry check interval)
	fmt.Printf("\n[5/6] Waiting for idle timeout to expire (%v + 35s buffer)...\n", idleTimeout)
	// The expiry loop runs every 30 seconds, so we need to wait for at least one cycle
	waitDuration := idleTimeout + 35*time.Second
	fmt.Printf("  Waiting %v total...\n", waitDuration)

	// Poll periodically to check status
	deadline := time.Now().Add(waitDuration)
	checkInterval := 5 * time.Second
	expired := false

	for time.Now().Before(deadline) {
		time.Sleep(checkInterval)
		elapsed := time.Since(deadline.Add(-waitDuration))
		binding, err = getBinding(apiAddr, idleTestSession)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  Error checking binding at %v: %v\n", elapsed.Round(time.Second), err)
		} else if binding == nil {
			fmt.Printf("  ✓ Binding expired at %v\n", elapsed.Round(time.Second))
			expired = true
			break
		} else {
			fmt.Printf("  Binding still exists at %v\n", elapsed.Round(time.Second))
		}
	}

	if !expired {
		// One final check
		binding, _ = getBinding(apiAddr, idleTestSession)
		if binding != nil {
			fmt.Fprintf(os.Stderr, "  ❌ Binding should have expired but still exists\n")
			success = false
		} else {
			fmt.Printf("  ✓ Binding expired\n")
			expired = true
		}
	}

	// ====== Results ======
	fmt.Println()
	fmt.Println("═══════════════════════════════════════════")
	fmt.Println("              TEST RESULTS                 ")
	fmt.Println("═══════════════════════════════════════════")

	fmt.Println()
	if success && expired {
		fmt.Println("╔══════════════════════════════════════════╗")
		fmt.Println("║     ✓ Session cleanup tests PASSED!      ║")
		fmt.Println("╚══════════════════════════════════════════╝")
	} else {
		fmt.Println("╔══════════════════════════════════════════╗")
		fmt.Println("║     ✗ Session cleanup tests FAILED!      ║")
		fmt.Println("╚══════════════════════════════════════════╝")
		os.Exit(1)
	}
}
