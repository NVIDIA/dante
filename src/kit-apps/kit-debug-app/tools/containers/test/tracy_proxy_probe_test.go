// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestTracyProxyTCPRouteProbe sends a Tracy probe through the websocket /tcp route
// and expects the one-byte 0x03 response.
//
// Inputs:
//   - TRACY_PROXY_IP   (required): target IP/host for the running Envoy+Tracy proxy.
//   - TRACY_PROXY_PORT (optional): must be 49200 if set.
func TestTracyProxyTCPRouteProbe(t *testing.T) {
	host := strings.TrimSpace(os.Getenv("TRACY_PROXY_IP"))
	if host == "" {
		t.Skip("TRACY_PROXY_IP not set; skipping live Tracy proxy probe")
	}

	port := strings.TrimSpace(os.Getenv("TRACY_PROXY_PORT"))
	if port == "" {
		port = "49200"
	}
	if port != "49200" {
		t.Fatalf("TRACY_PROXY_PORT must be 49200 for /tcp websocket route test, got %q", port)
	}

	wsURL := fmt.Sprintf("ws://%s:%s/tcp", host, port)
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		if resp != nil {
			t.Logf("handshake response status: %s", resp.Status)
			t.Logf("handshake response headers: %v", resp.Header)
			if resp.Body != nil {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
				_ = resp.Body.Close()
				if len(body) > 0 {
					t.Logf("handshake response body: %s", string(body))
				}
			}
		}
		t.Fatalf("dial %s failed: %v", wsURL, err)
	}
	defer conn.Close()

	probe := append([]byte("TracyPrf"), 0x45, 0x00, 0x00, 0x00)
	if err := conn.WriteMessage(websocket.BinaryMessage, probe); err != nil {
		t.Fatalf("write Tracy probe failed: %v", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	mt, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read Tracy probe response failed: %v", err)
	}
	if mt != websocket.BinaryMessage {
		t.Fatalf("expected binary response, got message type %d", mt)
	}
	if len(payload) != 1 || payload[0] != 0x03 {
		t.Fatalf("unexpected response bytes: % x (want: 03)", payload)
	}
}
