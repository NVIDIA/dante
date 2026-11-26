// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package proxy

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

// TracyBridgePortStart is the first port used for Tracy bridge listeners; each new session gets the next port.
const TracyBridgePortStart = 30000

// TracyBridge manages per-session TCP listeners that forward traffic
// to the NVCF function via the /tcp route for Tracy profiling captures.
type TracyBridge struct {
	targetURL string
	headers   http.Header

	mu        sync.Mutex
	listeners map[string]*tracySession
	nextPort  int
}

type tracySession struct {
	listener net.Listener
	reqID    string
	port     int
}

// NewTracyBridge creates a new TracyBridge that forwards TCP connections
// to the given NVCF gRPC endpoint via the /tcp route.
func NewTracyBridge(targetURL string, functionID, versionID, apiKey string) *TracyBridge {
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+apiKey)
	headers.Set("Function-ID", functionID)
	if versionID != "" {
		headers.Set("Function-Version-ID", versionID)
	}

	base := strings.TrimSuffix(targetURL, "/")
	if !strings.HasSuffix(base, "/tcp") {
		base = base + "/tcp"
	}
	log.Info("Tracy bridge configured", "targetURL", base)
	return &TracyBridge{
		targetURL: base,
		headers:   headers,
		listeners: make(map[string]*tracySession),
		nextPort:  TracyBridgePortStart,
	}
}

// StartSession creates a new TCP listener for the given session/request ID pair.
func (tb *TracyBridge) StartSession(sessionID, reqID string) (int, error) {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	if existing, ok := tb.listeners[sessionID]; ok {
		log.Debug("Tracy bridge already exists for session", "sessionID", sessionID, "port", existing.port)
		return existing.port, nil
	}

	var listener net.Listener
	var port int
	for {
		port = tb.nextPort
		tb.nextPort++
		var err error
		listener, err = net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", port))
		if err == nil {
			break
		}
		if port > 65535 {
			return 0, fmt.Errorf("tracy bridge: no free port in range [%d, 65535]", TracyBridgePortStart)
		}
	}
	session := &tracySession{
		listener: listener,
		reqID:    reqID,
		port:     port,
	}
	tb.listeners[sessionID] = session

	log.Notice("Tracy bridge started", "sessionID", sessionID, "reqID", reqID, "port", port)

	go tb.acceptLoop(sessionID, session)

	return port, nil
}

// GetPort returns the local Tracy bridge port for a session, if one exists.
func (tb *TracyBridge) GetPort(sessionID string) (int, bool) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	if s, ok := tb.listeners[sessionID]; ok {
		return s.port, true
	}
	return 0, false
}

func (tb *TracyBridge) acceptLoop(sessionID string, session *tracySession) {
	for {
		conn, err := session.listener.Accept()
		if err != nil {
			log.Debug("Tracy bridge accept ended", "sessionID", sessionID, "err", err)
			return
		}
		go tb.handleConn(sessionID, session.reqID, conn)
	}
}

func (tb *TracyBridge) handleConn(sessionID, reqID string, local net.Conn) {
	defer local.Close()
	remoteAddr := local.RemoteAddr().String()
	log.Debug("Tracy bridge [conn] accepted", "sessionID", sessionID, "reqID", reqID, "from", remoteAddr)

	wsURL, err := websocketURL(tb.targetURL)
	if err != nil {
		log.Error("Tracy bridge [parse] invalid target URL", "err", err, "sessionID", sessionID, "targetURL", tb.targetURL)
		return
	}
	tb.handleConnWebSocket(sessionID, reqID, local, remoteAddr, wsURL)
}

func websocketURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	default:
		return nil, fmt.Errorf("unsupported tracy bridge scheme: %s", u.Scheme)
	}
	return u, nil
}

func (tb *TracyBridge) handleConnWebSocket(sessionID, reqID string, local net.Conn, remoteAddr string, wsURL *url.URL) {
	hdr := make(map[string][]string, len(tb.headers)+1)
	for k, vals := range tb.headers {
		hdr[k] = append([]string(nil), vals...)
	}
	hdr["Nvcf-Reqid"] = []string{reqID}

	log.Debug("Tracy bridge [ws] dialing", "sessionID", sessionID, "reqID", reqID, "url", wsURL.String(), "from", remoteAddr)
	dialer := websocket.Dialer{
		HandshakeTimeout: 30 * time.Second,
	}
	wsConn, resp, err := dialer.Dial(wsURL.String(), hdr)
	if err != nil {
		if resp != nil {
			bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 2048))
			if readErr != nil {
				log.Debug("Tracy bridge [ws] dial error response read failed", "sessionID", sessionID, "reqID", reqID, "err", readErr)
			}
			_ = resp.Body.Close()
			log.Error("Tracy bridge [ws] dial failed",
				"err", err,
				"sessionID", sessionID,
				"reqID", reqID,
				"url", wsURL.String(),
				"httpStatus", resp.StatusCode,
				"httpHeaders", resp.Header,
				"httpBody", string(bodyBytes))
		} else {
			log.Error("Tracy bridge [ws] dial failed", "err", err, "sessionID", sessionID, "reqID", reqID, "url", wsURL.String())
		}
		return
	}
	defer wsConn.Close()
	log.Debug("Tracy bridge [ws] dial ok", "sessionID", sessionID, "reqID", reqID, "url", wsURL.String())

	errCh := make(chan error, 2)

	go func() {
		buf := make([]byte, 64*1024)
		for {
			n, readErr := local.Read(buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				if err := wsConn.WriteMessage(websocket.BinaryMessage, chunk); err != nil {
					errCh <- err
					return
				}
			}
			if readErr != nil {
				if readErr == io.EOF {
					_ = wsConn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
				}
				errCh <- readErr
				return
			}
		}
	}()

	go func() {
		for {
			msgType, payload, readErr := wsConn.ReadMessage()
			if readErr != nil {
				errCh <- readErr
				return
			}
			if msgType != websocket.BinaryMessage && msgType != websocket.TextMessage {
				continue
			}
			if _, err := local.Write(payload); err != nil {
				errCh <- err
				return
			}
		}
	}()

	err = <-errCh
	if err != nil && err != io.EOF && !websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		log.Debug("Tracy bridge [ws] stream ended with error", "sessionID", sessionID, "err", err)
	}
}

// StopAll closes all active Tracy bridge listeners.
func (tb *TracyBridge) StopAll() {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	for sid, s := range tb.listeners {
		log.Debug("Stopping Tracy bridge", "sessionID", sid, "port", s.port)
		s.listener.Close()
	}
	tb.listeners = make(map[string]*tracySession)
}
