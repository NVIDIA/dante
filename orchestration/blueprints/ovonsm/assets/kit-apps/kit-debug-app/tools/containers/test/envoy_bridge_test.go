// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const (
	envoyHTTPPort   = "49200"
	tcpBridgePort   = "49201"
	envoyAdminPort  = "9901"
	tcpBackendPort  = "8086"
	signInPort      = "49100"
	controlPort     = "8011"
	envoyReadyWait  = 5 * time.Second
	echoReadTimeout = 2 * time.Second
)

// TestEnvoyTCPBridgeEcho runs Envoy with the repo's yaml and WASM, a TCP echo server on 8086,
// and a WebSocket client to /tcp, then verifies bidirectional echo through the bridge.
func TestEnvoyTCPBridgeEcho(t *testing.T) {
	containersDir := findContainersDir(t)
	envoyBin := findEnvoy(t, containersDir)
	configPath := prepareEnvoyConfig(t, containersDir)

	// 1. Start TCP echo server on 8086
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	listener, err := net.Listen("tcp", "127.0.0.1:"+tcpBackendPort)
	if err != nil {
		t.Fatalf("listen on %s: %v", tcpBackendPort, err)
	}
	defer listener.Close()

	go runRawEchoServer(ctx, listener)
	go runWebSocketTCPBridgeServer(ctx, "127.0.0.1:"+tcpBridgePort, "127.0.0.1:"+tcpBackendPort)

	// 2. Start Envoy (from containers dir so WASM path is correct)
	envoyCmd := exec.CommandContext(ctx, envoyBin, "-c", configPath, "--log-level", "info", "--component-log-level", "wasm:trace")
	envoyCmd.Dir = containersDir
	envoyCmd.Stdout = os.Stdout
	envoyCmd.Stderr = os.Stderr
	if err := envoyCmd.Start(); err != nil {
		t.Fatalf("start envoy: %v", err)
	}
	defer func() {
		if envoyCmd.Process != nil {
			_ = envoyCmd.Process.Kill()
		}
	}()

	if !waitForEnvoy(t, envoyReadyWait) {
		t.Fatalf("envoy did not become ready in %v", envoyReadyWait)
	}

	// 3. WebSocket client to ws://localhost:49200/tcp
	wsURL := "ws://127.0.0.1:" + envoyHTTPPort + "/tcp"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial %s: %v", wsURL, err)
	}
	defer conn.Close()
	// Give the internal /tcp->49201 upgrade tunnel a brief moment to settle
	// before sending the first framed message.
	time.Sleep(150 * time.Millisecond)

	// 4. Echo round-trips: client -> Envoy -> websockify-style bridge -> TCP server -> echo -> bridge -> Envoy -> client
	roundTrips := []string{"hello", "world", "ping", "pong"}
	for _, msg := range roundTrips {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(msg)); err != nil {
			t.Fatalf("write %q: %v", msg, err)
		}
		conn.SetReadDeadline(time.Now().Add(echoReadTimeout))
		_, got, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read after %q: %v", msg, err)
		}
		if string(got) != msg {
			t.Errorf("echo: sent %q, got %q", msg, string(got))
		}
	}

	t.Log("envoy TCP bridge echo test passed")
}

func TestEnvoySignInWebSocketEcho(t *testing.T) {
	testWebSocketRouteEcho(t, "/sign_in", signInPort)
}

func TestEnvoyDefaultWebSocketEcho(t *testing.T) {
	testWebSocketRouteEcho(t, "/else", controlPort)
}

func testWebSocketRouteEcho(t *testing.T, routePath, backendPort string) {
	t.Helper()
	containersDir := findContainersDir(t)
	envoyBin := findEnvoy(t, containersDir)
	configPath := prepareEnvoyConfig(t, containersDir)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	listener, err := net.Listen("tcp", "127.0.0.1:"+backendPort)
	if err != nil {
		t.Fatalf("listen on %s: %v", backendPort, err)
	}
	defer listener.Close()
	go runWebSocketEchoServer(ctx, listener)

	envoyCmd := exec.CommandContext(ctx, envoyBin, "-c", configPath, "--log-level", "info", "--component-log-level", "wasm:trace")
	envoyCmd.Dir = containersDir
	envoyCmd.Stdout = os.Stdout
	envoyCmd.Stderr = os.Stderr
	if err := envoyCmd.Start(); err != nil {
		t.Fatalf("start envoy: %v", err)
	}
	defer func() {
		if envoyCmd.Process != nil {
			_ = envoyCmd.Process.Kill()
		}
	}()

	if !waitForEnvoy(t, envoyReadyWait) {
		t.Fatalf("envoy did not become ready in %v", envoyReadyWait)
	}

	wsURL := "ws://127.0.0.1:" + envoyHTTPPort + routePath
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial %s: %v", wsURL, err)
	}
	defer conn.Close()

	roundTrips := []string{"hello", "world"}
	for _, msg := range roundTrips {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(msg)); err != nil {
			t.Fatalf("write %q: %v", msg, err)
		}
		conn.SetReadDeadline(time.Now().Add(echoReadTimeout))
		_, got, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read after %q: %v", msg, err)
		}
		if string(got) != msg {
			t.Errorf("echo: sent %q, got %q", msg, string(got))
		}
	}
}

func prepareEnvoyConfig(t *testing.T, containersDir string) string {
	t.Helper()
	srcPath := filepath.Join(containersDir, "envoy.yaml")
	b, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("read envoy.yaml: %v", err)
	}
	cfg := string(b)
	tmpPath := filepath.Join(t.TempDir(), "envoy.test.yaml")
	if err := os.WriteFile(tmpPath, []byte(cfg), 0o644); err != nil {
		t.Fatalf("write temp envoy config: %v", err)
	}
	return tmpPath
}

func findContainersDir(t *testing.T) string {
	t.Helper()
	// Derive from this test file's location: .../containers/test/envoy_bridge_test.go -> .../containers
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	containersDir := filepath.Dir(filepath.Dir(file))
	if st, err := os.Stat(filepath.Join(containersDir, "envoy.yaml")); err == nil && st.Mode().IsRegular() {
		return containersDir
	}
	t.Fatalf("containers dir %s has no envoy.yaml", containersDir)
	return ""
}

func findEnvoy(t *testing.T, containersDir string) string {
	t.Helper()
	_ = containersDir
	// Use envoy from PATH only.
	if p, err := exec.LookPath("envoy"); err == nil {
		return p
	}
	t.Skip("envoy not found in PATH")
	return ""
}

func runRawEchoServer(ctx context.Context, listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		go func(c net.Conn) {
			defer c.Close()
			_, _ = c.Write([]byte{})
			buf := make([]byte, 64*1024)
			for {
				n, rerr := c.Read(buf)
				if n > 0 {
					if _, werr := c.Write(buf[:n]); werr != nil {
						return
					}
				}
				if rerr != nil {
					return
				}
			}
		}(conn)
	}
}

func runWebSocketEchoServer(ctx context.Context, listener net.Listener) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			mt, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if err := conn.WriteMessage(mt, data); err != nil {
				return
			}
		}
	})

	srv := &http.Server{Handler: mux}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	_ = srv.Serve(listener)
}

func runWebSocketTCPBridgeServer(ctx context.Context, listenAddr, targetAddr string) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		wsConn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer wsConn.Close()

		tcpConn, err := net.Dial("tcp", targetAddr)
		if err != nil {
			return
		}
		defer tcpConn.Close()

		done := make(chan struct{}, 2)
		go func() {
			defer func() { done <- struct{}{} }()
			for {
				mt, payload, rerr := wsConn.ReadMessage()
				if rerr != nil {
					return
				}
				if mt != websocket.TextMessage && mt != websocket.BinaryMessage {
					continue
				}
				if _, werr := tcpConn.Write(payload); werr != nil {
					return
				}
			}
		}()
		go func() {
			defer func() { done <- struct{}{} }()
			buf := make([]byte, 64*1024)
			for {
				n, rerr := tcpConn.Read(buf)
				if n > 0 {
					if werr := wsConn.WriteMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
						return
					}
				}
				if rerr != nil {
					return
				}
			}
		}()
		<-done
	})

	srv := &http.Server{Addr: listenAddr, Handler: mux}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	_ = srv.ListenAndServe()
}

func waitForEnvoy(t *testing.T, timeout time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		// Prefer checking HTTP port (where we will connect) over admin
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+envoyHTTPPort, 200*time.Millisecond)
		if err == nil {
			conn.Close()
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}
