// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"golang.org/x/crypto/ssh"
)

const workshopExecPath = "/api/workshop/exec/"
const workshopExecProtocol = "dsx-workshop-terminal"
const workshopExecLimit = 24

type workshopTargetSelection struct {
	Deployment string `json:"deployment"`
	Component  string `json:"component"`
}

type workshopTerminalTicket struct {
	selection               workshopTargetSelection
	project, instance, uuid string
}

type workshopExecHandler struct {
	terminalSlots[workshopTerminalTicket]
	resolve func(context.Context, string, string) (WorkshopContainer, error)
	dial    func() (dantessh.Client, func(), error)
	csrf    string
}

// RegisterWorkshopExec is mounted by the runner only for an opted-in Mirage
// deployment with a private, loopback-published Visualizer.
func RegisterWorkshopExec(mux *http.ServeMux, rack *WorkshopRack) error {
	csrf, err := randomTerminalToken()
	if err != nil {
		return err
	}
	h := workshopExecHandler{resolve: rack.ResolveRunning, dial: rack.connect, csrf: csrf}
	return h.register(mux)
}

func (h *workshopExecHandler) register(mux *http.ServeMux) error {
	assets, err := fs.Sub(nicoUIAssets, "nico_ui_dist")
	if err != nil {
		return err
	}
	m := http.NewServeMux()
	m.HandleFunc("GET "+workshopExecPath+"terminal", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		http.ServeFileFS(w, r, assets, "workshop-terminal.html")
	})
	// Share the Infra UI's terminal assets even when its own page is disabled.
	for _, file := range []string{"terminal.js", "terminal.css", "workshop-terminal.js", "vendor/xterm.js", "vendor/xterm.css", "vendor/addon-fit.js"} {
		m.HandleFunc("GET "+workshopExecPath+"assets/"+file, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, assets, file)
		})
	}
	m.HandleFunc("GET "+workshopExecPath+"config", func(w http.ResponseWriter, r *http.Request) {
		terminalJSON(w, 200, map[string]string{"csrfToken": h.csrf})
	})
	m.HandleFunc("POST "+workshopExecPath+"sessions", h.create)
	m.HandleFunc("GET "+workshopExecPath+"connect", h.connect)
	mux.Handle(workshopExecPath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		// Keep the Origin on same-origin session POSTs in WebKit and Firefox.
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		if !preparedRequestAllowed(r, "") {
			terminalError(w, http.StatusForbidden, "Use the local workshop Visualizer to open a shell.")
			return
		}
		m.ServeHTTP(w, r)
	}))
	return nil
}

func (h *workshopExecHandler) create(w http.ResponseWriter, r *http.Request) {
	if !terminalOrigin(r) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Workshop-Terminal-CSRF")), []byte(h.csrf)) != 1 {
		terminalError(w, http.StatusForbidden, "Same-origin terminal authorization required")
		return
	}
	var req workshopTargetSelection
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	decoder.DisallowUnknownFields()
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF || req.Deployment == "" || req.Component == "" {
		terminalError(w, http.StatusBadRequest, "Select a deployment and a rack component.")
		return
	}
	target, err := h.resolve(r.Context(), req.Deployment, req.Component)
	if err != nil {
		terminalError(w, http.StatusConflict, "Cannot open shell: "+err.Error()+". Refresh the rack and try again.")
		return
	}
	if _, err := workshopExecCommand(target); err != nil {
		terminalError(w, http.StatusConflict, "Container identity could not be verified.")
		return
	}
	token, ok := h.issue(w, workshopTerminalTicket{req, target.Project, target.Instance, target.UUID}, workshopExecLimit)
	if ok {
		terminalJSON(w, http.StatusCreated, map[string]any{"ticket": token, "websocketPath": workshopExecPath + "connect", "host": target.Host, "chassis": target.Chassis, "role": target.Role, "project": target.Project, "instance": target.Instance})
	}
}

func (h *workshopExecHandler) connect(w http.ResponseWriter, r *http.Request) {
	protocols := websocket.Subprotocols(r)
	if !terminalOrigin(r) || len(protocols) != 2 || protocols[0] != workshopExecProtocol {
		terminalError(w, http.StatusForbidden, "Same-origin terminal ticket required")
		return
	}
	ticket, ok := h.consume(w, protocols[1], workshopExecLimit)
	if !ok {
		return
	}
	defer h.release()
	current, err := h.resolve(r.Context(), ticket.selection.Deployment, ticket.selection.Component)
	if err != nil || current.UUID != ticket.uuid || current.Project != ticket.project || current.Instance != ticket.instance {
		terminalError(w, http.StatusConflict, "Container identity or state changed. Refresh the rack to reconnect.")
		return
	}
	command, err := workshopExecCommand(current)
	if err != nil {
		terminalError(w, http.StatusConflict, "Container identity could not be verified.")
		return
	}
	upgrader := websocket.Upgrader{CheckOrigin: terminalOrigin, Subprotocols: []string{workshopExecProtocol}, HandshakeTimeout: 10 * time.Second}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	if err := h.shell(r.Context(), conn, command); err != nil {
		_ = conn.WriteJSON(map[string]string{"type": "error", "message": "Could not open the container shell. Check that the container is running and reconnect."})
	}
}

var incusShellName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

func workshopExecCommand(t WorkshopContainer) (string, error) {
	if !incusShellName.MatchString(t.Project) || !incusShellName.MatchString(t.Instance) {
		return "", fmt.Errorf("invalid Incus target")
	}
	id, err := uuid.Parse(t.UUID)
	if err != nil || id.String() != t.UUID {
		return "", fmt.Errorf("invalid Incus container UUID")
	}
	incus := "sudo -n incus --project " + t.Project
	// Recheck the selected incarnation on the SSH host immediately before exec.
	return fmt.Sprintf(`[ "$(%s config get %s volatile.uuid)" = '%s' ] && exec %s exec %s --user 0 --group 0 --env TERM=xterm-256color -- /bin/sh -i`,
		incus, t.Instance, t.UUID, incus, t.Instance), nil
}

func (h *workshopExecHandler) shell(parent context.Context, conn *websocket.Conn, command string) error {
	client, closeClient, err := h.dial()
	if err != nil {
		return err
	}
	defer closeClient()
	if client == nil {
		return fmt.Errorf("no live SSH transport")
	}
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	if err := session.RequestPty("xterm-256color", 24, 80, ssh.TerminalModes{}); err != nil {
		return err
	}
	input, err := session.StdinPipe()
	if err != nil {
		return err
	}
	defer input.Close()
	output, writer := io.Pipe()
	defer output.Close()
	defer writer.Close()
	session.Stdout, session.Stderr = writer, writer
	if err := session.Start(command); err != nil {
		return err
	}
	go func() { _ = writer.CloseWithError(session.Wait()) }()
	ctx, cancel := context.WithTimeout(parent, time.Hour)
	defer cancel()
	streamTerminal(ctx, conn, input, output, func(cols, rows uint16) {
		_ = session.WindowChange(int(rows), int(cols))
	}, 15*time.Minute, "ready", "Connected")
	return nil
}
