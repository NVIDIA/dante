// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nvidia/dante/src/dante/tasks"
)

const testTerminalInstance = "bf4a6977-a24c-4c54-96fb-24c2d478d597"

func terminalFixture(t *testing.T) (*instanceTerminalHandler, map[string]any) {
	t.Helper()
	instance := map[string]any{"id": testTerminalInstance, "name": "Rocky", "tenantId": "tenant-a", "siteId": "site-a", "status": "Ready", "interfaces": []any{map[string]any{"ipAddresses": []string{"10.1.0.4"}}}}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tenant/current":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "tenant-a"})
		case "/instance/" + testTerminalInstance:
			_ = json.NewEncoder(w).Encode(instance)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(api.Close)
	h := &instanceTerminalHandler{config: tasks.VisualizerInstanceTerminalConfig{SiteIDs: []string{"site-a"}}, baseURL: api.URL + "/", user: "rocky", csrf: "test-csrf", path: "/terminal/", client: api.Client(), networks: []netip.Prefix{netip.MustParsePrefix("10.1.0.0/24")}, tickets: map[string]terminalTicket{}, idleTimeout: time.Minute, lifetime: time.Minute}
	h.command = func(ctx context.Context, target terminalTarget) *exec.Cmd { return exec.CommandContext(ctx, "/bin/sh") }
	return h, instance
}
func terminalServer(t *testing.T, h *instanceTerminalHandler) *httptest.Server {
	t.Helper()
	m := http.NewServeMux()
	m.HandleFunc("/terminal/config", h.metadata)
	m.HandleFunc("/terminal/sessions", h.create)
	m.HandleFunc("/terminal/connect", h.connect)
	s := httptest.NewServer(m)
	t.Cleanup(s.Close)
	return s
}
func terminalReceipt(t *testing.T, s *httptest.Server) string {
	t.Helper()
	req, _ := http.NewRequest("POST", s.URL+"/terminal/sessions", strings.NewReader(`{"instanceId":"`+testTerminalInstance+`"}`))
	req.Header.Set("Origin", s.URL)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Nico-Terminal-CSRF", "test-csrf")
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	var receipt struct{ Ticket string }
	if err = json.Unmarshal(b, &receipt); err != nil {
		t.Fatal(err)
	}
	return receipt.Ticket
}
func terminalDial(s *httptest.Server, ticket string) (*websocket.Conn, *http.Response, error) {
	d := websocket.Dialer{Subprotocols: []string{"nico-terminal", ticket}}
	return d.Dial(strings.Replace(s.URL, "http:", "ws:", 1)+"/terminal/connect", http.Header{"Origin": []string{s.URL}})
}
func waitTerminalReleased(t *testing.T, h *instanceTerminalHandler) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		n := h.active
		h.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("terminal process/session did not release")
}
func TestTerminalResolveBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, key, value, address string
		ok                        bool
	}{
		{name: "owned Ready instance", ok: true},
		{name: "other tenant", key: "tenantId", value: "tenant-secret"},
		{name: "other site", key: "siteId", value: "site-secret"},
		{name: "not Ready", key: "status", value: "Pending"},
		{name: "arbitrary address", address: "10.1.0.5"},
		{name: "foreign address", address: "127.0.0.1"},
		{name: "identity mismatch", key: "id", value: "another-id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, instance := terminalFixture(t)
			if tc.key != "" {
				instance[tc.key] = tc.value
			}
			target, err := h.resolve(context.Background(), testTerminalInstance, tc.address)
			if (err == nil) != tc.ok {
				t.Fatalf("target=%+v err=%v", target, err)
			}
			if tc.ok && (target.Address != "10.1.0.4" || target.User != "rocky") {
				t.Fatalf("unexpected target %+v", target)
			}
		})
	}
	t.Run("outside allowed prefix", func(t *testing.T) {
		h, _ := terminalFixture(t)
		h.networks = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
		if _, err := h.resolve(context.Background(), testTerminalInstance, ""); err == nil {
			t.Fatal("allowed outside prefix")
		}
	})
}
func TestTerminalRequestAuthorization(t *testing.T) {
	h, _ := terminalFixture(t)
	for _, tc := range []struct {
		name, origin, csrf, body string
		want                     int
	}{
		{"cross origin", "http://evil.invalid", "test-csrf", `{"instanceId":"` + testTerminalInstance + `"}`, 403},
		{"missing csrf", "http://localhost", "", `{}`, 403},
		{"client command", "http://localhost", "test-csrf", `{"command":"whoami"}`, 400},
		{"invalid id", "http://localhost", "test-csrf", `{"instanceId":"../../secret"}`, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "http://localhost/terminal/sessions", strings.NewReader(tc.body))
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Nico-Terminal-CSRF", tc.csrf)
			w := httptest.NewRecorder()
			h.create(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
		})
	}
	req := httptest.NewRequest("GET", "http://localhost/terminal/config", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.metadata(w, req)
	if w.Code != 403 {
		t.Fatal("cross-site metadata exposed")
	}
}
func TestTerminalPTYInputResizeAndDisconnect(t *testing.T) {
	h, _ := terminalFixture(t)
	s := terminalServer(t, h)
	ticket := terminalReceipt(t, s)
	conn, _, err := terminalDial(s, ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err = conn.WriteJSON(map[string]any{"type": "resize", "cols": 101, "rows": 31}); err != nil {
		t.Fatal(err)
	}
	if err = conn.WriteJSON(map[string]string{"type": "input", "data": "stty size; printf 'terminal-%s\\n' proof\n"}); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	for !strings.Contains(output.String(), "31 101") || !strings.Contains(output.String(), "terminal-proof") {
		kind, b, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("%v; output %q", err, output.String())
		}
		if kind == websocket.BinaryMessage {
			output.Write(b)
		}
	}
	// The same ticket must never launch a second process.
	replay, response, err := terminalDial(s, ticket)
	if replay != nil {
		replay.Close()
	}
	if err == nil || response.StatusCode != 403 {
		t.Fatal("ticket replay accepted")
	}
	response.Body.Close()
	conn.Close()
	waitTerminalReleased(t, h)
}
func TestTerminalRechecksAccessBeforeSSH(t *testing.T) {
	h, instance := terminalFixture(t)
	s := terminalServer(t, h)
	ticket := terminalReceipt(t, s)
	instance["tenantId"] = "tenant-secret"
	conn, response, err := terminalDial(s, ticket)
	if conn != nil {
		conn.Close()
	}
	if err == nil || response.StatusCode != 403 {
		t.Fatal("changed ownership accepted")
	}
	response.Body.Close()
	waitTerminalReleased(t, h)
}
func TestTerminalExpiredAndIdleSessions(t *testing.T) {
	h, _ := terminalFixture(t)
	h.idleTimeout = 80 * time.Millisecond
	s := terminalServer(t, h)
	ticket := terminalReceipt(t, s)
	h.mu.Lock()
	entry := h.tickets[ticket]
	entry.expires = time.Now().Add(-time.Second)
	h.tickets[ticket] = entry
	h.mu.Unlock()
	conn, response, err := terminalDial(s, ticket)
	if conn != nil {
		conn.Close()
	}
	if err == nil || response.StatusCode != 403 {
		t.Fatal("expired ticket accepted")
	}
	response.Body.Close()
	conn, _, err = terminalDial(s, terminalReceipt(t, s))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		kind, b, e := conn.ReadMessage()
		if e != nil {
			t.Fatalf("idle status missing: %v", e)
		}
		if kind == websocket.TextMessage && strings.Contains(string(b), "inactivity") {
			break
		}
	}
	waitTerminalReleased(t, h)
}
func TestTerminalDisabledByDefault(t *testing.T) {
	m := http.NewServeMux()
	if err := registerInstanceTerminal(m, Config{}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest("GET", "/api/instance-ssh/config", nil))
	if w.Code != 404 {
		t.Fatalf("disabled terminal registered: %d", w.Code)
	}
}

func TestTerminalConfiguredHelperConnects(t *testing.T) {
	helper := filepath.Join(t.TempDir(), "ssh-helper")
	helperConfig := filepath.Join(t.TempDir(), "route.json")
	if err := os.WriteFile(helperConfig, []byte("route-config-marker"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helper, []byte("#!/bin/sh\n[ \"$1\" = --config ] || exit 12\ngrep -q route-config-marker \"$2\" || exit 12\nprintf 'simulator-adapter-ready\\n'\nexec /bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server := httptest.NewUnstartedServer(mux)
	defer server.Close()
	enabled := true
	conf := Config{Port: server.Listener.Addr().(*net.TCPAddr).Port, NICoUI: tasks.VisualizerNICoUIConfig{DataMode: "live", Organization: "test-org", DevelopmentAuth: tasks.VisualizerNICoDevelopmentAuthConfig{Enabled: &enabled}, InstanceTerminal: tasks.VisualizerInstanceTerminalConfig{Enabled: &enabled, HelperPath: helper, HelperConfigFile: helperConfig, SiteIDs: []string{"site"}, CIDRs: []string{"192.0.2.0/24"}}}}
	if err := registerInstanceTerminal(mux, conf); err != nil {
		t.Fatal(err)
	}
	id := "4cd70587-0868-4692-a2cb-b36ec5ebde50"
	mux.HandleFunc("/proxy/nico-rest/v2/org/test-org/nico/tenant/current", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"id":"tenant"}`) })
	mux.HandleFunc("/proxy/nico-rest/v2/org/test-org/nico/instance/"+id, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":%q,"name":"simulator","status":"Ready","tenantId":"tenant","siteId":"site","interfaces":[{"ipAddresses":["192.0.2.8"]}]}`, id)
	})
	server.Start()
	response, err := http.Get(server.URL + "/api/instance-ssh/config")
	if err != nil {
		t.Fatal(err)
	}
	var meta struct{ CSRFToken string }
	json.NewDecoder(response.Body).Decode(&meta)
	response.Body.Close()
	req, _ := http.NewRequest("POST", server.URL+"/api/instance-ssh/sessions", strings.NewReader(`{"instanceId":"`+id+`"}`))
	req.Header.Set("Origin", server.URL)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Nico-Terminal-CSRF", meta.CSRFToken)
	response, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 201 {
		t.Fatalf("create returned %d", response.StatusCode)
	}
	var ticket struct{ Ticket string }
	json.NewDecoder(response.Body).Decode(&ticket)
	dialer := websocket.Dialer{Subprotocols: []string{"nico-terminal", ticket.Ticket}}
	conn, _, err := dialer.Dial(strings.Replace(server.URL, "http:", "ws:", 1)+"/api/instance-ssh/connect", http.Header{"Origin": []string{server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var output strings.Builder
	for !strings.Contains(output.String(), "simulator-adapter-ready") {
		_, b, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("adapter failed: %v %s", err, output.String())
		}
		output.Write(b)
	}
}

func TestDANTESSHWithoutNICoUIRequiresRESTProxy(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	trust := filepath.Join(t.TempDir(), "known_hosts")
	for _, path := range []string{key, trust} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	conf := Config{NICoUI: tasks.VisualizerNICoUIConfig{
		Enabled: boolPointer(false), DataMode: "live", Organization: "test-org",
		InstanceTerminal: tasks.VisualizerInstanceTerminalConfig{
			Enabled: boolPointer(true),
			Profiles: []tasks.VisualizerSSHConnectionProfile{{
				ID: "direct", GuestUser: "rocky", SiteIDs: []string{"site"}, TenantIDs: []string{"tenant"},
				UserIDs: []string{"user"}, CIDRs: []string{"192.0.2.0/24"}, PrivateKeyFile: key, KnownHostsFile: trust,
			}},
		},
	}}
	if _, err := NewServer(conf); err == nil || !strings.Contains(err.Error(), "requires the NICo REST proxy") {
		t.Fatalf("missing proxy accepted: %v", err)
	}
	conf.NICoRESTProxy.Enabled = boolPointer(true)
	server, err := NewServer(conf)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	server.server.Handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/instance-ssh/config", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"connectionProfiles":true`) {
		t.Fatalf("DANTE SSH unavailable with NICo UI disabled: %d %s", w.Code, w.Body.String())
	}
}
