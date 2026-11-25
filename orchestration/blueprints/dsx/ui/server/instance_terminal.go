// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/nvidia/dante/src/dante/tasks"
	"golang.org/x/sys/unix"
)

type terminalTarget struct {
	InstanceID  string `json:"instanceId"`
	Name        string `json:"name"`
	Address     string `json:"address"`
	User        string `json:"user"`
	TenantID    string `json:"-"`
	SiteID      string `json:"-"`
	UserID      string `json:"-"`
	ProfileID   string `json:"profileId"`
	ProfileName string `json:"profileName"`
	Route       string `json:"route"`
}
type terminalTicket struct {
	target  terminalTarget
	expires time.Time
	bearer  string
}
type instanceTerminalHandler struct {
	profiles                  []terminalProfile
	requireUser               bool
	config                    tasks.VisualizerInstanceTerminalConfig
	baseURL, user, csrf, path string
	networks                  []netip.Prefix
	client                    *http.Client
	mu                        sync.Mutex
	setupMu                   sync.Mutex
	tickets                   map[string]terminalTicket
	active                    int
	command                   func(context.Context, terminalTarget) *exec.Cmd
	idleTimeout, lifetime     time.Duration
}

func randomTerminalToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
func registerInstanceTerminal(m *http.ServeMux, conf Config) error {
	ui := NormalizeNICoUIConfig(conf.NICoUI)
	c := ui.InstanceTerminal
	if c.Enabled == nil || !*c.Enabled {
		return nil
	}
	if ui.DataMode != "live" {
		return fmt.Errorf("instance terminal requires live NICo data")
	}
	development := ui.DevelopmentAuth.Enabled != nil && *ui.DevelopmentAuth.Enabled
	profiles, err := compileTerminalProfiles(c, ui.InstanceSSHUser, development)
	if err != nil {
		return err
	}
	if c.PublicOrigin != "" {
		origin, err := url.Parse(c.PublicOrigin)
		if err != nil || origin.Host == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" || (origin.Scheme != "https" && !(development && origin.Scheme == "http")) {
			return fmt.Errorf("terminal public_origin must be an HTTPS origin (HTTP is allowed only for the lab identity)")
		}
	}
	h := &instanceTerminalHandler{config: c, profiles: profiles, requireUser: !development, baseURL: fmt.Sprintf("http://127.0.0.1:%d%sv2/org/%s/nico/", conf.Port, ui.NICoAPIBasePath, url.PathEscape(ui.Organization)), path: "/api/instance-ssh/", client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, tickets: map[string]terminalTicket{}, idleTimeout: 15 * time.Minute, lifetime: time.Hour}
	h.csrf, err = randomTerminalToken()
	if err != nil {
		return err
	}
	m.HandleFunc(h.path+"config", h.metadata)
	m.HandleFunc(h.path+"sessions", h.create)
	m.HandleFunc(h.path+"profiles", h.listProfiles)
	m.HandleFunc(h.path+"connect", h.connect)
	m.HandleFunc(h.path+"setup", h.setup)
	m.HandleFunc(h.path+"instances", h.instances)
	return nil
}
func terminalJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func terminalError(w http.ResponseWriter, status int, message string) {
	terminalJSON(w, status, map[string]string{"error": message})
}
func terminalOrigin(r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin.Host != r.Host || origin.User != nil {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return origin.Scheme == scheme
}
func (h *instanceTerminalHandler) metadata(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		terminalError(w, 405, "GET required")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		terminalError(w, 403, "Same-origin request required")
		return
	}
	terminalJSON(w, 200, map[string]any{"csrfToken": h.csrf, "idleMinutes": int(h.idleTimeout.Minutes()), "maxSessionMinutes": int(h.lifetime.Minutes()), "connectionProfiles": true, "developmentAuth": !h.requireUser})
}
func (h *instanceTerminalHandler) read(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.baseURL+path, nil)
	if err != nil {
		return err
	}
	if token, _ := ctx.Value(terminalTokenKey{}).(string); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("NICo could not be reached")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("NICo could not authorize this Instance")
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("NICo returned invalid Instance data")
	}
	return nil
}

type terminalTokenKey struct{}

func (h *instanceTerminalHandler) origin(r *http.Request) bool {
	if h.config.PublicOrigin != "" {
		return r.Header.Get("Origin") == h.config.PublicOrigin
	}
	return terminalOrigin(r)
}
func (h *instanceTerminalHandler) requestContext(r *http.Request) (context.Context, error) {
	if !h.requireUser {
		return r.Context(), nil
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || len(auth) <= 7 {
		return nil, fmt.Errorf("your NICo bearer token is required to authorize an SSH profile")
	}
	return context.WithValue(r.Context(), terminalTokenKey{}, strings.TrimPrefix(auth, "Bearer ")), nil
}
func (h *instanceTerminalHandler) targets(ctx context.Context, id, address string) ([]terminalTarget, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("select a valid Instance")
	}
	var user struct {
		ID string `json:"id"`
	}
	if h.requireUser {
		if err := h.read(ctx, "user/current", &user); err != nil || user.ID == "" {
			return nil, fmt.Errorf("NICo could not verify your user identity")
		}
	}
	var tenant struct {
		ID string `json:"id"`
	}
	if err := h.read(ctx, "tenant/current", &tenant); err != nil {
		return nil, err
	}
	var instance struct {
		ID, Name, Status, TenantID, SiteID string
		Interfaces                         []struct {
			IPAddresses []string `json:"ipAddresses"`
		} `json:"interfaces"`
	}
	if err := h.read(ctx, "instance/"+url.PathEscape(id), &instance); err != nil {
		return nil, err
	}
	if tenant.ID == "" || instance.TenantID != tenant.ID || instance.ID != id {
		return nil, fmt.Errorf("this Instance is not owned by the current tenant")
	}
	if !strings.EqualFold(instance.Status, "Ready") {
		return nil, fmt.Errorf("wait for the Instance to become Ready")
	}
	profiles := h.profiles
	if len(profiles) == 0 { // Direct handler fixtures and legacy callers retain their existing scope.
		yes := true
		profiles = []terminalProfile{{config: tasks.VisualizerSSHConnectionProfile{ID: "onboarding", Name: "Onboarding SSH", SiteIDs: h.config.SiteIDs, GuestUser: h.user, Route: "simulator", AllowDevelopmentIdentity: &yes}, networks: h.networks, legacy: true}}
	}
	targets := []terminalTarget{}
	for _, profile := range profiles {
		found := false
		for _, nic := range instance.Interfaces {
			for _, value := range nic.IPAddresses {
				if address != "" && value != address {
					continue
				}
				ip, err := netip.ParseAddr(value)
				if err != nil {
					continue
				}
				t := terminalTarget{InstanceID: id, Name: instance.Name, Address: ip.String(), TenantID: tenant.ID, UserID: user.ID, SiteID: instance.SiteID, ProfileID: profile.config.ID, ProfileName: profile.config.Name, User: profile.config.GuestUser, Route: profile.routeLabel()}
				if profile.allows(t, h.requireUser) {
					targets = append(targets, t)
					found = true
					break
				}
			}
			if found {
				break
			}
		}
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("no SSH profile is authorized and reachable for your account and this Instance. Ask the operator to check user, tenant, Site and route settings")
	}
	return targets, nil
}
func (h *instanceTerminalHandler) resolve(ctx context.Context, id, address string) (terminalTarget, error) {
	return h.resolveProfile(ctx, id, address, "")
}
func (h *instanceTerminalHandler) resolveProfile(ctx context.Context, id, address, profileID string) (terminalTarget, error) {
	candidates, err := h.targets(ctx, id, address)
	if err != nil {
		return terminalTarget{}, err
	}
	if profileID == "" {
		if len(candidates) == 1 {
			return candidates[0], nil
		}
		return terminalTarget{}, fmt.Errorf("choose an SSH connection profile before connecting")
	}
	for _, t := range candidates {
		if t.ProfileID == profileID {
			return t, nil
		}
	}
	return terminalTarget{}, fmt.Errorf("the selected SSH profile is not available for your account and this Instance")
}
func (h *instanceTerminalHandler) listProfiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		terminalError(w, 405, "GET required")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		terminalError(w, 403, "Same-origin request required")
		return
	}
	ctx, err := h.requestContext(r)
	if err != nil {
		terminalError(w, 401, err.Error())
		return
	}
	candidates, err := h.targets(ctx, r.URL.Query().Get("instanceId"), "")
	if err != nil {
		terminalError(w, 403, err.Error())
		return
	}
	profiles := make([]map[string]string, 0, len(candidates))
	for _, t := range candidates {
		profiles = append(profiles, map[string]string{"id": t.ProfileID, "name": t.ProfileName, "user": t.User, "route": t.Route})
	}
	terminalJSON(w, 200, map[string]any{"profiles": profiles})
}
func (h *instanceTerminalHandler) create(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		terminalError(w, 405, "POST required")
		return
	}
	if !h.origin(r) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Nico-Terminal-CSRF")), []byte(h.csrf)) != 1 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		terminalError(w, 403, "Same-origin terminal authorization required")
		return
	}
	var req struct {
		InstanceID string `json:"instanceId"`
		Address    string `json:"address,omitempty"`
		ProfileID  string `json:"profileId,omitempty"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil {
		terminalError(w, 400, "Invalid terminal request")
		return
	}
	ctx, err := h.requestContext(r)
	if err != nil {
		terminalError(w, 401, err.Error())
		return
	}
	target, err := h.resolveProfile(ctx, req.InstanceID, req.Address, req.ProfileID)
	if err != nil {
		terminalError(w, 403, err.Error())
		return
	}
	token, err := randomTerminalToken()
	if err != nil {
		terminalError(w, 500, "Could not create terminal session")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for key, ticket := range h.tickets {
		if time.Now().After(ticket.expires) {
			delete(h.tickets, key)
		}
	}
	if h.active >= 4 || len(h.tickets) >= 16 {
		terminalError(w, 429, "All terminal slots are busy. Close an existing terminal and try again.")
		return
	}
	bearer, _ := ctx.Value(terminalTokenKey{}).(string)
	h.tickets[token] = terminalTicket{target: target, expires: time.Now().Add(30 * time.Second), bearer: bearer}
	time.AfterFunc(30*time.Second, func() { h.mu.Lock(); delete(h.tickets, token); h.mu.Unlock() })
	terminalJSON(w, 201, map[string]any{"ticket": token, "websocketPath": h.path + "connect", "target": target})
}
func (h *instanceTerminalHandler) connect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !h.origin(r) {
		terminalError(w, 403, "Same-origin terminal authorization required")
		return
	}
	protocols := websocket.Subprotocols(r)
	if len(protocols) != 2 || protocols[0] != "nico-terminal" {
		terminalError(w, 403, "Terminal ticket required")
		return
	}
	h.mu.Lock()
	ticket, ok := h.tickets[protocols[1]]
	delete(h.tickets, protocols[1])
	if !ok || time.Now().After(ticket.expires) || h.active >= 4 {
		h.mu.Unlock()
		terminalError(w, 403, "Terminal ticket expired or already used")
		return
	}
	h.active++
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.active--; h.mu.Unlock() }()
	target, err := h.resolveProfile(context.WithValue(r.Context(), terminalTokenKey{}, ticket.bearer), ticket.target.InstanceID, ticket.target.Address, ticket.target.ProfileID)
	if err != nil || target.TenantID != ticket.target.TenantID || target.UserID != ticket.target.UserID {
		terminalError(w, 403, "Instance access changed. Reopen the terminal.")
		return
	}
	upgrader := websocket.Upgrader{CheckOrigin: h.origin, Subprotocols: []string{"nico-terminal"}, HandshakeTimeout: 10 * time.Second}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(r.Context(), h.lifetime)
	defer cancel()
	var cmd *exec.Cmd
	if h.command != nil {
		cmd = h.command(ctx, target)
	} else {
		for _, profile := range h.profiles {
			if profile.config.ID == target.ProfileID {
				var cleanup func()
				cmd, cleanup, err = profile.prepare(ctx, target)
				if err != nil {
					_ = conn.WriteJSON(map[string]string{"type": "error", "message": err.Error()})
					return
				}
				defer cleanup()
				break
			}
		}
	}
	if cmd == nil {
		_ = conn.WriteJSON(map[string]string{"type": "error", "message": "Selected SSH profile is unavailable"})
		return
	}
	// PTY sessions own a process group; terminate jump-host children as well.
	cmd.Cancel = func() error {
		err := unix.Kill(-cmd.Process.Pid, unix.SIGKILL)
		if err == unix.ESRCH {
			return os.ErrProcessDone
		}
		return err
	}
	file, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		_ = conn.WriteJSON(map[string]string{"type": "error", "message": "The SSH route could not start. Check the selected connection profile."})
		return
	}
	file, err = pollableTerminal(file)
	if err != nil {
		cancel()
		_ = cmd.Wait()
		_ = conn.WriteJSON(map[string]string{"type": "error", "message": "The terminal could not initialize."})
		return
	}
	// Closing the PTY hangs up the SSH session, including when the browser goes
	// away. Reap the process on every exit path; never retain terminal output.
	defer func() { _ = file.Close(); cancel(); _ = cmd.Wait() }()
	var writeMu sync.Mutex
	write := func(kind int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(kind, data)
	}
	status := func(kind, message string) {
		payload, _ := json.Marshal(map[string]string{"type": kind, "message": message})
		_ = write(websocket.TextMessage, payload)
	}
	status("starting", "Opening SSH connection")
	outputDone := make(chan struct{})
	go func() {
		defer close(outputDone)
		buf := make([]byte, 16*1024)
		for {
			n, e := file.Read(buf)
			if n > 0 {
				if write(websocket.BinaryMessage, buf[:n]) != nil {
					return
				}
			}
			if e != nil {
				return
			}
		}
	}()
	inputDone := make(chan struct{})
	activity := make(chan struct{}, 1)
	conn.SetReadLimit(64 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(75 * time.Second)) })
	go func() {
		defer close(inputDone)
		for {
			var msg struct {
				Type       string `json:"type"`
				Data       string `json:"data"`
				Cols, Rows uint16
			}
			if conn.ReadJSON(&msg) != nil {
				return
			}
			switch msg.Type {
			case "input":
				if len(msg.Data) > 32*1024 {
					return
				}
				if _, err := file.Write([]byte(msg.Data)); err != nil {
					return
				}
				select {
				case activity <- struct{}{}:
				default:
				}
			case "resize":
				if msg.Cols < 2 || msg.Cols > 400 || msg.Rows < 1 || msg.Rows > 200 {
					return
				}
				_ = pty.Setsize(file, &pty.Winsize{Cols: msg.Cols, Rows: msg.Rows})
			default:
				return
			}
		}
	}()
	idle := time.NewTimer(h.idleTimeout)
	defer idle.Stop()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ping.C:
			if write(websocket.PingMessage, nil) != nil {
				return
			}
		case <-outputDone:
			status("closed", "SSH session ended")
			return
		case <-inputDone:
			return
		case <-ctx.Done():
			status("closed", "Session time limit reached. Reconnect to start a new session.")
			return
		case <-idle.C:
			status("closed", "Session disconnected after inactivity. Reconnect when ready.")
			return
		case <-activity:
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(h.idleTimeout)
		}
	}
}

// Register an already nonblocking descriptor with Go's poller. Setting O_NONBLOCK
// on the original pty file alone leaves Darwin reads returning EAGAIN and makes
// closing a Linux PTY unable to interrupt a blocked read reliably.
func pollableTerminal(original *os.File) (*os.File, error) {
	defer original.Close()
	fd, err := unix.FcntlInt(original.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err = unix.SetNonblock(fd, true); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), original.Name()), nil
}
