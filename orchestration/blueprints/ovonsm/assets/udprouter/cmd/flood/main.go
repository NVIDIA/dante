// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Command flood is a UDP packet flood tool for stress testing the router.
// It creates M concurrent clients, each sending N packets per second.
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

func main() {
	var (
		// iperf3-style flags
		host        = flag.String("c", "", "Target host/IP (iperf3 style)")
		port        = flag.Int("p", 5004, "Target port (iperf3 style)")
		bandwidth   = flag.String("b", "", "Target bandwidth e.g. 100M, 1G (iperf3 style, sets pps automatically)")
		durationSec = flag.Int("t", 0, "Duration in seconds (iperf3 style)")

		// Native flags
		targetAddr = flag.String("target", "", "Target address (host:port)")
		clients    = flag.Int("clients", 10, "Number of concurrent clients")
		pps        = flag.Int("pps", 1000, "Packets per second per client")
		packetSize = flag.Int("size", 100, "Packet size in bytes")
		duration   = flag.Duration("duration", 30*time.Second, "Test duration")
		showStats  = flag.Duration("stats", 1*time.Second, "Stats display interval")
	)
	flag.Parse()

	// Handle iperf3-style arguments
	if *host != "" {
		*targetAddr = fmt.Sprintf("%s:%d", *host, *port)
	}
	if *durationSec > 0 {
		*duration = time.Duration(*durationSec) * time.Second
	}
	if *bandwidth != "" {
		// Parse bandwidth string (e.g., "100M", "1G")
		bw := parseBandwidth(*bandwidth)
		if bw > 0 {
			// Calculate PPS: bandwidth / (packet_size * 8)
			*pps = int(bw / (int64(*packetSize) * 8))
			if *pps < 1 {
				*pps = 1
			}
		}
	}

	if *targetAddr == "" {
		fmt.Fprintln(os.Stderr, "Error: -target or -c is required")
		fmt.Fprintln(os.Stderr, "\nExamples:")
		fmt.Fprintln(os.Stderr, "  ./flood -c 35.84.107.224 -p 5004 -b 100M -t 60")
		fmt.Fprintln(os.Stderr, "  ./flood -target 35.84.107.224:5004 -clients 10 -pps 1000")
		flag.Usage()
		os.Exit(1)
	}

	addr, err := net.ResolveUDPAddr("udp", *targetAddr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error resolving address: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("╔══════════════════════════════════════════╗")
	fmt.Println("║          UDP Flood Tool                  ║")
	fmt.Println("╚══════════════════════════════════════════╝")
	fmt.Printf("Target:       %s\n", addr.String())
	fmt.Printf("Clients:      %d\n", *clients)
	fmt.Printf("PPS/client:   %d\n", *pps)
	fmt.Printf("Total PPS:    %d\n", *clients**pps)
	fmt.Printf("Packet size:  %d bytes\n", *packetSize)
	fmt.Printf("Duration:     %s\n", *duration)
	fmt.Println()

	ctx, cancel := context.WithTimeout(context.Background(), *duration)
	defer cancel()

	// Handle Ctrl+C
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		fmt.Println("\nInterrupted, stopping...")
		cancel()
	}()

	var (
		packetsSent atomic.Uint64
		packetsRecv atomic.Uint64
		bytesSent   atomic.Uint64
		bytesRecv   atomic.Uint64
		sendErrors  atomic.Uint64
		recvErrors  atomic.Uint64
	)

	// Pre-allocate packet data
	packetData := make([]byte, *packetSize)
	for i := range packetData {
		packetData[i] = byte(i % 256)
	}

	var wg sync.WaitGroup

	// Start clients
	for i := 0; i < *clients; i++ {
		wg.Add(1)
		go func(clientID int) {
			defer wg.Done()
			runClient(ctx, addr, clientID, *pps, packetData,
				&packetsSent, &packetsRecv, &bytesSent, &bytesRecv, &sendErrors, &recvErrors)
		}(i)
	}

	// Stats display goroutine
	startTime := time.Now()
	lastPacketsSent := uint64(0)
	lastPacketsRecv := uint64(0)
	lastBytesSent := uint64(0)

	statsTicker := time.NewTicker(*showStats)
	defer statsTicker.Stop()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-statsTicker.C:
				elapsed := time.Since(startTime).Seconds()
				currSent := packetsSent.Load()
				currRecv := packetsRecv.Load()
				currBytes := bytesSent.Load()

				deltaSent := currSent - lastPacketsSent
				deltaRecv := currRecv - lastPacketsRecv
				deltaBytes := currBytes - lastBytesSent

				ppsOut := float64(deltaSent) / showStats.Seconds()
				ppsIn := float64(deltaRecv) / showStats.Seconds()
				mbps := float64(deltaBytes) * 8 / 1_000_000 / showStats.Seconds()

				fmt.Printf("[%.1fs] Sent: %d (%.0f pps) | Recv: %d (%.0f pps) | %.2f Mbps | Errors: %d send, %d recv\n",
					elapsed, currSent, ppsOut, currRecv, ppsIn, mbps,
					sendErrors.Load(), recvErrors.Load())

				lastPacketsSent = currSent
				lastPacketsRecv = currRecv
				lastBytesSent = currBytes
			}
		}
	}()

	// Wait for completion
	wg.Wait()

	// Final stats
	elapsed := time.Since(startTime)
	totalSent := packetsSent.Load()
	totalRecv := packetsRecv.Load()
	totalBytes := bytesSent.Load()

	fmt.Println()
	fmt.Println("═══════════════════════════════════════════")
	fmt.Println("                 RESULTS                   ")
	fmt.Println("═══════════════════════════════════════════")
	fmt.Printf("Duration:        %s\n", elapsed.Round(time.Millisecond))
	fmt.Printf("Packets sent:    %d\n", totalSent)
	fmt.Printf("Packets recv:    %d\n", totalRecv)
	fmt.Printf("Bytes sent:      %d\n", totalBytes)
	fmt.Printf("Avg PPS out:     %.0f\n", float64(totalSent)/elapsed.Seconds())
	fmt.Printf("Avg PPS in:      %.0f\n", float64(totalRecv)/elapsed.Seconds())
	fmt.Printf("Avg throughput:  %.2f Mbps\n", float64(totalBytes)*8/1_000_000/elapsed.Seconds())
	fmt.Printf("Send errors:     %d\n", sendErrors.Load())
	fmt.Printf("Recv errors:     %d\n", recvErrors.Load())
}

// parseBandwidth parses bandwidth strings like "100M", "1G", "500K"
// Returns bandwidth in bits per second
func parseBandwidth(s string) int64 {
	if len(s) == 0 {
		return 0
	}

	multiplier := int64(1)
	numStr := s

	// Check for suffix
	lastChar := s[len(s)-1]
	switch lastChar {
	case 'k', 'K':
		multiplier = 1000
		numStr = s[:len(s)-1]
	case 'm', 'M':
		multiplier = 1000 * 1000
		numStr = s[:len(s)-1]
	case 'g', 'G':
		multiplier = 1000 * 1000 * 1000
		numStr = s[:len(s)-1]
	}

	var num int64
	fmt.Sscanf(numStr, "%d", &num)
	return num * multiplier
}

func runClient(ctx context.Context, addr *net.UDPAddr, clientID int, pps int, data []byte,
	packetsSent, packetsRecv, bytesSent, bytesRecv, sendErrors, recvErrors *atomic.Uint64) {

	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Client %d: failed to dial: %v\n", clientID, err)
		return
	}
	defer conn.Close()

	// Calculate interval between packets
	interval := time.Second / time.Duration(pps)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// Start receiver goroutine
	recvCtx, recvCancel := context.WithCancel(ctx)
	defer recvCancel()

	go func() {
		buf := make([]byte, 65535)
		for {
			select {
			case <-recvCtx.Done():
				return
			default:
				conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
				n, err := conn.Read(buf)
				if err != nil {
					if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
						continue
					}
					if recvCtx.Err() != nil {
						return
					}
					recvErrors.Add(1)
					continue
				}
				packetsRecv.Add(1)
				bytesRecv.Add(uint64(n))
			}
		}
	}()

	// Send loop
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, err := conn.Write(data)
			if err != nil {
				sendErrors.Add(1)
				continue
			}
			packetsSent.Add(1)
			bytesSent.Add(uint64(len(data)))
		}
	}
}
