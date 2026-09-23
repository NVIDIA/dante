// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/tasks"
	"golang.org/x/crypto/ssh"
)

func keyPair(t *testing.T, dir, name string) (string, ssh.Signer) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err = os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return path, signer
}

type sshFixture struct {
	address   string
	host      ssh.Signer
	active    atomic.Int32
	forwarded atomic.Int32
}

func startSSH(t *testing.T, host, identity ssh.Signer, user, forwardTarget string) *sshFixture {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	f := &sshFixture{address: listener.Addr().String(), host: host}
	config := &ssh.ServerConfig{PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if c.User() != user || !bytes.Equal(k.Marshal(), identity.PublicKey().Marshal()) {
			return nil, fmt.Errorf("not this test identity")
		}
		return &ssh.Permissions{}, nil
	}}
	config.AddHostKey(host)
	go func() {
		for {
			conn, e := listener.Accept()
			if e != nil {
				return
			}
			go func() {
				defer conn.Close()
				sc, chans, reqs, e := ssh.NewServerConn(conn, config)
				if e != nil {
					return
				}
				f.active.Add(1)
				defer f.active.Add(-1)
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for newChannel := range chans {
					switch newChannel.ChannelType() {
					case "direct-tcpip":
						var d struct {
							Host       string
							Port       uint32
							Origin     string
							OriginPort uint32
						}
						if ssh.Unmarshal(newChannel.ExtraData(), &d) != nil || net.JoinHostPort(d.Host, strconv.Itoa(int(d.Port))) != forwardTarget {
							newChannel.Reject(ssh.Prohibited, "destination denied")
							continue
						}
						dest, e := net.DialTimeout("tcp", forwardTarget, time.Second)
						if e != nil {
							newChannel.Reject(ssh.ConnectionFailed, "target unavailable")
							continue
						}
						channel, requests, e := newChannel.Accept()
						if e != nil {
							dest.Close()
							continue
						}
						f.forwarded.Add(1)
						go ssh.DiscardRequests(requests)
						go func() {
							defer channel.Close()
							defer dest.Close()
							go func() { _, _ = io.Copy(dest, channel); _ = dest.Close() }()
							_, _ = io.Copy(channel, dest)
						}()
					case "session":
						channel, requests, e := newChannel.Accept()
						if e != nil {
							continue
						}
						go func() {
							defer channel.Close()
							for request := range requests {
								switch request.Type {
								case "pty-req", "window-change":
									request.Reply(true, nil)
								case "shell":
									request.Reply(true, nil)
									_, _ = channel.Write([]byte("portable-target ready\r\n"))
									go func() {
										buffer := make([]byte, 1024)
										for {
											n, e := channel.Read(buffer)
											if n > 0 {
												_, _ = channel.Write(append([]byte("target received: "), buffer[:n]...))
											}
											if e != nil {
												return
											}
										}
									}()
								default:
									request.Reply(false, nil)
								}
							}
						}()
					default:
						newChannel.Reject(ssh.UnknownChannelType, "unsupported")
					}
				}
			}()
		}
	}()
	return f
}

func sshProfileFixture(t *testing.T) (*instanceTerminalHandler, *sshFixture, *atomic.Bool) {
	t.Helper()
	dir := t.TempDir()
	key, identity := keyPair(t, dir, "identity")
	_, host := keyPair(t, dir, "host")
	target := startSSH(t, host, identity, "guest-alice", "")
	ip, portText, _ := net.SplitHostPort(target.address)
	port, _ := strconv.Atoi(portText)
	trust := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(trust, []byte("["+ip+"]:"+portText+" "+string(ssh.MarshalAuthorizedKey(host.PublicKey()))), 0600); err != nil {
		t.Fatal(err)
	}
	revoked := &atomic.Bool{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := ""
		tenant := "tenant-a"
		switch r.Header.Get("Authorization") {
		case "Bearer alice-token":
			if !revoked.Load() {
				user = "alice"
			}
		case "Bearer bob-token":
			user = "bob"
		case "Bearer foreign-token":
			user = "alice"
			tenant = "tenant-other"
		}
		if user == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/user/current":
			terminalJSON(w, 200, map[string]string{"id": user})
		case "/tenant/current":
			terminalJSON(w, 200, map[string]string{"id": tenant})
		case "/instance/" + testTerminalInstance:
			terminalJSON(w, 200, map[string]any{"id": testTerminalInstance, "name": "profile-target", "tenantId": "tenant-a", "siteId": "site-a", "status": "Ready", "interfaces": []any{map[string]any{"ipAddresses": []string{"127.0.0.2", ip}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(api.Close)
	conf := tasks.VisualizerInstanceTerminalConfig{Profiles: []tasks.VisualizerSSHConnectionProfile{{ID: "alice-direct", Name: "Alice direct", GuestUser: "guest-alice", Route: "ssh", UserIDs: []string{"alice"}, TenantIDs: []string{"tenant-a"}, SiteIDs: []string{"site-a"}, CIDRs: []string{"127.0.0.1/32"}, Port: port, PrivateKeyFile: key, KnownHostsFile: trust}}}
	profiles, err := compileTerminalProfiles(conf, "", false)
	if err != nil {
		t.Fatal(err)
	}
	h := &instanceTerminalHandler{config: conf, profiles: profiles, requireUser: true, baseURL: api.URL + "/", path: "/terminal/", client: api.Client(), csrf: "test-csrf", tickets: map[string]terminalTicket{}, idleTimeout: time.Minute, lifetime: time.Minute}
	return h, target, revoked
}
func profileServer(t *testing.T, h *instanceTerminalHandler) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/terminal/config", h.metadata)
	mux.HandleFunc("/terminal/profiles", h.listProfiles)
	mux.HandleFunc("/terminal/sessions", h.create)
	mux.HandleFunc("/terminal/connect", h.connect)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}
func profileReceipt(t *testing.T, s *httptest.Server, token, profile string) (string, int) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"instanceId": testTerminalInstance, "profileId": profile})
	req, _ := http.NewRequest("POST", s.URL+"/terminal/sessions", bytes.NewReader(body))
	req.Header.Set("Origin", s.URL)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Nico-Terminal-CSRF", "test-csrf")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var receipt struct{ Ticket string }
	json.NewDecoder(response.Body).Decode(&receipt)
	return receipt.Ticket, response.StatusCode
}
func profileList(t *testing.T, s *httptest.Server, token string) (string, int) {
	t.Helper()
	req, _ := http.NewRequest("GET", s.URL+"/terminal/profiles?instanceId="+testTerminalInstance, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	response, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return string(body), response.StatusCode
}
func exerciseProfileSSH(t *testing.T, h *instanceTerminalHandler, s *httptest.Server, target *sshFixture, profile string) {
	t.Helper()
	ticket, status := profileReceipt(t, s, "alice-token", profile)
	if status != 201 {
		t.Fatalf("session creation failed: %d", status)
	}
	conn, _, err := terminalDial(s, ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	var output strings.Builder
	for !strings.Contains(output.String(), "portable-target ready") {
		_, b, e := conn.ReadMessage()
		if e != nil {
			t.Fatalf("SSH failed: %v output=%q", e, output.String())
		}
		output.Write(b)
	}
	if !strings.Contains(output.String(), "dante-ssh-connected") {
		t.Fatal("SSH did not authenticate")
	}
	conn.WriteJSON(map[string]any{"type": "resize", "cols": 91, "rows": 32})
	conn.WriteJSON(map[string]string{"type": "input", "data": "profile-session\r"})
	for !strings.Contains(output.String(), "target received: profile-session") {
		_, b, e := conn.ReadMessage()
		if e != nil {
			t.Fatalf("interactive SSH: %v %s", e, output.String())
		}
		output.Write(b)
	}
	conn.Close()
	waitTerminalReleased(t, h)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && target.active.Load() != 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if target.active.Load() != 0 {
		t.Fatal("SSH remained after browser close")
	}
}
func TestSSHProfileIdentityAndMetadata(t *testing.T) {
	h, target, _ := sshProfileFixture(t)
	s := profileServer(t, h)
	for _, tc := range []struct {
		token, profile string
		status         int
	}{{"", "", 401}, {"invalid-token", "", 403}, {"bob-token", "alice-direct", 403}, {"foreign-token", "alice-direct", 403}, {"alice-token", "unassigned-profile", 403}} {
		if _, status := profileReceipt(t, s, tc.token, tc.profile); status != tc.status {
			t.Fatalf("unexpected authorization status %d for %s/%s", status, tc.token, tc.profile)
		}
	}
	body, status := profileList(t, s, "alice-token")
	if status != 200 || !strings.Contains(body, "Alice direct") {
		t.Fatalf("profiles: %d %s", status, body)
	}
	if strings.Contains(body, "private") || strings.Contains(body, "known_hosts") || strings.Contains(body, h.profiles[0].config.PrivateKeyFile) {
		t.Fatalf("credential details leaked: %s", body)
	}
	if _, status := profileList(t, s, "bob-token"); status != 403 {
		t.Fatal("second user could list private profile")
	}
	// The first Instance interface is deliberately outside this profile's CIDR.
	exerciseProfileSSH(t, h, s, target, "")
}
func TestSSHProfileRequiresChoiceAndUsesBastion(t *testing.T) {
	h, target, _ := sshProfileFixture(t)
	dir := t.TempDir()
	key, identity := keyPair(t, dir, "jump_identity")
	_, host := keyPair(t, dir, "jump_host")
	jump := startSSH(t, host, identity, "jump-user", target.address)
	ip, portText, _ := net.SplitHostPort(jump.address)
	port, _ := strconv.Atoi(portText)
	trust := filepath.Join(dir, "jump_known_hosts")
	os.WriteFile(trust, []byte("["+ip+"]:"+portText+" "+string(ssh.MarshalAuthorizedKey(host.PublicKey()))), 0600)
	second := h.config.Profiles[0]
	second.ID = "alice-bastion"
	second.Name = "Alice via bastion"
	second.Bastion = &tasks.VisualizerSSHBastionConfig{Host: ip, Port: port, User: "jump-user", PrivateKeyFile: key, KnownHostsFile: trust}
	h.config.Profiles = append(h.config.Profiles, second)
	var err error
	h.profiles, err = compileTerminalProfiles(h.config, "", false)
	if err != nil {
		t.Fatal(err)
	}
	s := profileServer(t, h)
	if _, status := profileReceipt(t, s, "alice-token", ""); status == 201 {
		t.Fatal("ambiguous profile silently selected")
	}
	exerciseProfileSSH(t, h, s, target, "alice-bastion")
	if jump.forwarded.Load() != 1 {
		t.Fatal("bastion was bypassed")
	}
}
func TestSSHProfileAccessRecheckedBeforeConnect(t *testing.T) {
	h, _, revoked := sshProfileFixture(t)
	s := profileServer(t, h)
	ticket, status := profileReceipt(t, s, "alice-token", "alice-direct")
	if status != 201 {
		t.Fatal(status)
	}
	revoked.Store(true)
	conn, response, err := terminalDial(s, ticket)
	if conn != nil {
		conn.Close()
	}
	if err == nil || response.StatusCode != 403 {
		t.Fatal("revoked API identity connected")
	}
	response.Body.Close()
	waitTerminalReleased(t, h)
}
func TestSSHProfileTrustAndMissingCredentials(t *testing.T) {
	t.Run("unknown host", func(t *testing.T) {
		h, target, _ := sshProfileFixture(t)
		os.WriteFile(h.profiles[0].config.KnownHostsFile, []byte{}, 0600)
		s := profileServer(t, h)
		ticket, status := profileReceipt(t, s, "alice-token", "alice-direct")
		if status != 201 {
			t.Fatal(status)
		}
		conn, _, err := terminalDial(s, ticket)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		var output strings.Builder
		for {
			_, b, e := conn.ReadMessage()
			if e != nil {
				break
			}
			output.Write(b)
		}
		if !strings.Contains(output.String(), "Host key verification failed") || strings.Contains(output.String(), "dante-ssh-connected") {
			t.Fatalf("trust was not enforced: %s", output.String())
		}
		waitTerminalReleased(t, h)
		if target.active.Load() != 0 {
			t.Fatal("unknown host logged in")
		}
	})
	t.Run("missing credential at startup", func(t *testing.T) {
		h, _, _ := sshProfileFixture(t)
		h.config.Profiles[0].PrivateKeyFile = filepath.Join(t.TempDir(), "missing")
		if _, err := compileTerminalProfiles(h.config, "", false); err == nil {
			t.Fatal("missing credential accepted")
		}
	})
	t.Run("removed credential", func(t *testing.T) {
		h, _, _ := sshProfileFixture(t)
		os.Remove(h.profiles[0].config.PrivateKeyFile)
		_, _, err := h.profiles[0].prepare(context.Background(), terminalTarget{Address: "127.0.0.1"})
		if err == nil || !strings.Contains(err.Error(), "unavailable") {
			t.Fatal("removed key was not actionable")
		}
	})
	t.Run("lab does not impersonate users", func(t *testing.T) {
		h, _, _ := sshProfileFixture(t)
		yes := true
		h.config.Profiles[0].AllowDevelopmentIdentity = &yes
		if _, err := compileTerminalProfiles(h.config, "", true); err == nil {
			t.Fatal("shared development token accepted user-scoped profile")
		}
	})
	t.Run("no shared fallback", func(t *testing.T) {
		h, _, _ := sshProfileFixture(t)
		h.config.Profiles[0].UserIDs = nil
		if _, err := compileTerminalProfiles(h.config, "", false); err == nil {
			t.Fatal("bearer deployment accepted unscoped profile")
		}
	})
}
