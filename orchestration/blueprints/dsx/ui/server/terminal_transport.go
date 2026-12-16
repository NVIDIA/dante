// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type pendingTerminalTicket[T any] struct {
	value   T
	expires time.Time
}

// terminalSlots keeps each terminal endpoint's tickets and capacity independent.
type terminalSlots[T any] struct {
	mu      sync.Mutex
	tickets map[string]pendingTerminalTicket[T]
	active  int
}

func (s *terminalSlots[T]) issue(w http.ResponseWriter, value T, limit int) (string, bool) {
	token, err := randomTerminalToken()
	if err != nil {
		terminalError(w, 500, "Could not create terminal session")
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tickets == nil {
		s.tickets = make(map[string]pendingTerminalTicket[T])
	}
	for key, ticket := range s.tickets {
		if time.Now().After(ticket.expires) {
			delete(s.tickets, key)
		}
	}
	if s.active >= limit || len(s.tickets) >= 4*limit {
		terminalError(w, 429, "All terminal slots are busy. Close an existing terminal and try again.")
		return "", false
	}
	const ttl = 30 * time.Second
	s.tickets[token] = pendingTerminalTicket[T]{value: value, expires: time.Now().Add(ttl)}
	time.AfterFunc(ttl, func() { s.mu.Lock(); delete(s.tickets, token); s.mu.Unlock() })
	return token, true
}

func (s *terminalSlots[T]) consume(w http.ResponseWriter, token string, limit int) (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ticket, ok := s.tickets[token]
	delete(s.tickets, token)
	if !ok || time.Now().After(ticket.expires) || s.active >= limit {
		terminalError(w, 403, "Terminal ticket expired or already used")
		var zero T
		return zero, false
	}
	s.active++
	return ticket.value, true
}

func (s *terminalSlots[T]) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active--
}

func streamTerminal(ctx context.Context, conn *websocket.Conn, input io.Writer, output io.Reader, resize func(cols, rows uint16), idleTimeout time.Duration, state, notice string) {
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
	status(state, notice)
	outputDone := make(chan struct{})
	go func() {
		defer close(outputDone)
		buf := make([]byte, 16*1024)
		for {
			n, e := output.Read(buf)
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
				if _, err := input.Write([]byte(msg.Data)); err != nil {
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
				resize(msg.Cols, msg.Rows)
			default:
				return
			}
		}
	}()
	idle := time.NewTimer(idleTimeout)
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
			idle.Reset(idleTimeout)
		}
	}
}
