// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

const (
	defaultLocalForwardRemoteDialAttempts    = 5
	defaultLocalForwardRemoteDialDelay       = 250 * time.Millisecond
	defaultLocalForwardReconnectInitialDelay = 2 * time.Second
	defaultLocalForwardReconnectMaxDelay     = 30 * time.Second
	defaultLocalForwardTCPKeepAlive          = 30 * time.Second
)

// LocalForwardRequest describes a Dante-owned SSH TCP tunnel. The listener is
// intentionally local-only by default so tasks can reach private remote
// services without exposing them directly outside the Dante process.
type LocalForwardRequest struct {
	LocalHost  string
	LocalPort  int
	RemoteHost string
	RemotePort int
	DryRun     bool

	RemoteDialAttempts    int
	RemoteDialDelay       time.Duration
	ReconnectInitialDelay time.Duration
	ReconnectMaxDelay     time.Duration
	ClientFactory         func() (Client, error)
}

// LocalForward owns a local listener and the SSH client used to reach the
// remote endpoint. Callers that keep the forward beyond the current task should
// keep this handle, or intentionally let it live until process exit.
type LocalForward struct {
	listener   net.Listener
	clientMu   sync.Mutex
	client     Client
	done       chan struct{}
	dryRun     bool
	closeOnce  sync.Once
	closed     bool
	localAddr  string
	localPort  int
	remoteAddr string
}

// StartLocalForward starts a local TCP listener and forwards accepted
// connections through the provided SSH client to a remote host:port. In dry-run
// mode it records the intent without opening sockets or using the SSH client.
func StartLocalForward(client Client, req LocalForwardRequest) (*LocalForward, error) {
	req = normalizeLocalForwardRequest(req)
	if err := validateLocalForwardRequest(req); err != nil {
		return nil, err
	}
	if req.DryRun || dante_exec.DefaultExecMode == "dry-run" {
		local := net.JoinHostPort(req.LocalHost, strconv.Itoa(req.LocalPort))
		remote := net.JoinHostPort(req.RemoteHost, strconv.Itoa(req.RemotePort))
		if err := dante_exec.RecordActionEvent("ssh local forward", map[string]interface{}{
			"local":  local,
			"remote": remote,
		}); err != nil {
			return nil, err
		}
		log.Info("dry-run: would start SSH local forward", "local", local, "remote", remote)
		return &LocalForward{
			dryRun:     true,
			client:     client,
			done:       make(chan struct{}),
			localAddr:  local,
			localPort:  req.LocalPort,
			remoteAddr: remote,
		}, nil
	}
	if client == nil {
		return nil, errors.New("ssh client is required for local forward")
	}

	listener, err := net.Listen("tcp", net.JoinHostPort(req.LocalHost, strconv.Itoa(req.LocalPort)))
	if err != nil {
		return nil, fmt.Errorf("failed to listen for SSH local forward: %w", err)
	}

	forward := &LocalForward{
		listener:   listener,
		client:     client,
		done:       make(chan struct{}),
		localAddr:  listener.Addr().String(),
		remoteAddr: net.JoinHostPort(req.RemoteHost, strconv.Itoa(req.RemotePort)),
	}
	if tcpAddr, ok := listener.Addr().(*net.TCPAddr); ok {
		forward.localPort = tcpAddr.Port
	}

	go forward.serve(req)
	if req.ClientFactory != nil {
		go forward.monitorClient(req)
	}
	log.Info("SSH local forward started", "local", forward.localAddr, "remote", net.JoinHostPort(req.RemoteHost, strconv.Itoa(req.RemotePort)))
	return forward, nil
}

func normalizeLocalForwardRequest(req LocalForwardRequest) LocalForwardRequest {
	if req.LocalHost == "" {
		req.LocalHost = "127.0.0.1"
	}
	if req.RemoteHost == "" {
		req.RemoteHost = "127.0.0.1"
	}
	if req.RemoteDialAttempts <= 0 {
		req.RemoteDialAttempts = defaultLocalForwardRemoteDialAttempts
	}
	if req.RemoteDialDelay <= 0 {
		req.RemoteDialDelay = defaultLocalForwardRemoteDialDelay
	}
	if req.ReconnectInitialDelay <= 0 {
		req.ReconnectInitialDelay = defaultLocalForwardReconnectInitialDelay
	}
	if req.ReconnectMaxDelay <= 0 {
		req.ReconnectMaxDelay = defaultLocalForwardReconnectMaxDelay
	}
	return req
}

func validateLocalForwardRequest(req LocalForwardRequest) error {
	if req.LocalPort < 0 || req.LocalPort > 65535 {
		return fmt.Errorf("local port must be between 0 and 65535")
	}
	if req.RemotePort <= 0 || req.RemotePort > 65535 {
		return fmt.Errorf("remote port must be between 1 and 65535")
	}
	return nil
}

func (f *LocalForward) serve(req LocalForwardRequest) {
	for {
		conn, err := f.listener.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Warn("SSH local forward listener stopped", "local", f.localAddr, "error", err)
			}
			return
		}
		go f.forwardConnection(conn, req)
	}
}

func (f *LocalForward) forwardConnection(local net.Conn, req LocalForwardRequest) {
	defer local.Close()
	configureTCPKeepAlive(local)

	remote, err := f.dialRemoteWithRetry(req)
	if err != nil {
		log.Warn("SSH local forward remote dial failed", "remote", f.remoteAddr, "attempts", req.RemoteDialAttempts, "error", err)
		return
	}
	defer remote.Close()
	configureTCPKeepAlive(remote)

	var wg sync.WaitGroup
	wg.Add(2)
	go copyAndCloseWrite(&wg, remote, local)
	go copyAndCloseWrite(&wg, local, remote)
	wg.Wait()
}

func (f *LocalForward) dialRemoteWithRetry(req LocalForwardRequest) (net.Conn, error) {
	var lastErr error
	for attempt := 1; attempt <= req.RemoteDialAttempts; attempt++ {
		if f.isClosed() {
			return nil, errors.New("local forward is closed")
		}
		client := f.currentClient()
		if client == nil {
			lastErr = errors.New("ssh client is not connected")
		} else if remote, err := client.Dial("tcp", f.remoteAddr); err == nil {
			return remote, nil
		} else {
			lastErr = err
		}
		if attempt < req.RemoteDialAttempts {
			log.Debug("Retrying SSH local forward remote dial", "remote", f.remoteAddr, "attempt", attempt, "error", lastErr)
			select {
			case <-f.done:
				return nil, errors.New("local forward is closed")
			case <-time.After(req.RemoteDialDelay):
			}
		}
	}
	return nil, lastErr
}

func (f *LocalForward) monitorClient(req LocalForwardRequest) {
	for {
		client := f.currentClient()
		if client == nil || req.ClientFactory == nil {
			return
		}
		err := client.Wait()
		if f.isClosed() {
			return
		}
		log.Warn("SSH local forward backing connection ended; reconnecting", "local", f.localAddr, "remote", f.remoteAddr, "error", err)

		attempt := 1
		for !f.isClosed() {
			delay := localForwardReconnectDelay(attempt, req)
			select {
			case <-f.done:
				return
			case <-time.After(delay):
			}
			if f.isClosed() {
				return
			}
			nextClient, reconnectErr := req.ClientFactory()
			if reconnectErr != nil {
				log.Warn("SSH local forward reconnect failed", "local", f.localAddr, "remote", f.remoteAddr, "attempt", attempt, "error", reconnectErr)
				attempt++
				continue
			}
			if nextClient == nil {
				log.Warn("SSH local forward reconnect returned no client", "local", f.localAddr, "remote", f.remoteAddr, "attempt", attempt)
				attempt++
				continue
			}
			if f.isClosed() {
				_ = nextClient.Close()
				return
			}
			f.replaceClient(nextClient)
			log.Notice("SSH local forward backing connection reconnected", "local", f.localAddr, "remote", f.remoteAddr)
			break
		}
	}
}

func localForwardReconnectDelay(attempt int, req LocalForwardRequest) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := req.ReconnectInitialDelay
	if delay <= 0 {
		delay = defaultLocalForwardReconnectInitialDelay
	}
	maxDelay := req.ReconnectMaxDelay
	if maxDelay <= 0 {
		maxDelay = defaultLocalForwardReconnectMaxDelay
	}
	for i := 1; i < attempt && delay < maxDelay; i++ {
		delay *= 2
	}
	if delay > maxDelay {
		return maxDelay
	}
	return delay
}

func configureTCPKeepAlive(conn net.Conn) {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return
	}
	_ = tcp.SetKeepAlive(true)
	_ = tcp.SetKeepAlivePeriod(defaultLocalForwardTCPKeepAlive)
}

func copyAndCloseWrite(wg *sync.WaitGroup, dst net.Conn, src net.Conn) {
	defer wg.Done()
	_, _ = io.Copy(dst, src)
	if c, ok := dst.(interface{ CloseWrite() error }); ok {
		_ = c.CloseWrite()
		return
	}
	_ = dst.SetDeadline(time.Now())
}

// LocalPort returns the bound local port, including the OS-selected value when
// the request used local port 0.
func (f *LocalForward) LocalPort() int {
	return f.localPort
}

// LocalAddr returns the listener address used by this forward.
func (f *LocalForward) LocalAddr() string {
	return f.localAddr
}

func (f *LocalForward) currentClient() Client {
	f.clientMu.Lock()
	defer f.clientMu.Unlock()
	return f.client
}

func (f *LocalForward) replaceClient(client Client) {
	f.clientMu.Lock()
	oldClient := f.client
	f.client = client
	f.clientMu.Unlock()
	if oldClient != nil && oldClient != client {
		_ = oldClient.Close()
	}
}

func (f *LocalForward) isClosed() bool {
	f.clientMu.Lock()
	defer f.clientMu.Unlock()
	return f.closed
}

// Close stops the local listener and closes the SSH client that backs it.
func (f *LocalForward) Close() error {
	var err error
	f.closeOnce.Do(func() {
		f.clientMu.Lock()
		f.closed = true
		client := f.client
		f.clientMu.Unlock()
		if f.done != nil {
			close(f.done)
		}
		if f.listener != nil {
			err = f.listener.Close()
		}
		if client != nil {
			_ = client.Close()
		}
	})
	return err
}
