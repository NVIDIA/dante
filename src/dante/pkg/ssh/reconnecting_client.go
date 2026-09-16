// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	crypto_ssh "golang.org/x/crypto/ssh"
)

const (
	defaultReconnectInitialDelay = 2 * time.Second
	defaultReconnectMaxDelay     = 30 * time.Second
)

var errSSHClientClosed = errors.New("SSH client is closed")

type reconnectingClientConfig struct {
	reconnectInitialDelay time.Duration
	reconnectMaxDelay     time.Duration
	description           string
}

type reconnectingClient struct {
	mu         sync.RWMutex
	client     Client
	generation uint64
	remoteAddr net.Addr
	changed    chan struct{}
	closed     bool
	closeErr   error

	factory func() (Client, error)
	conf    reconnectingClientConfig
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	close   sync.Once
}

func newReconnectingClient(initial Client, factory func() (Client, error), conf reconnectingClientConfig) Client {
	conf = normalizeReconnectingClientConfig(conf)
	ctx, cancel := context.WithCancel(context.Background())
	client := &reconnectingClient{
		client:     initial,
		generation: 1,
		remoteAddr: initial.RemoteAddr(),
		changed:    make(chan struct{}),
		factory:    factory,
		conf:       conf,
		ctx:        ctx,
		cancel:     cancel,
		done:       make(chan struct{}),
	}
	go client.monitor()
	return client
}

func normalizeReconnectingClientConfig(conf reconnectingClientConfig) reconnectingClientConfig {
	if conf.reconnectInitialDelay <= 0 {
		conf.reconnectInitialDelay = defaultReconnectInitialDelay
	}
	if conf.reconnectMaxDelay <= 0 {
		conf.reconnectMaxDelay = defaultReconnectMaxDelay
	}
	if conf.reconnectMaxDelay < conf.reconnectInitialDelay {
		conf.reconnectMaxDelay = conf.reconnectInitialDelay
	}
	if conf.description == "" {
		conf.description = "shared SSH client"
	}
	return conf
}

func (c *reconnectingClient) currentClient() (Client, error) {
	for {
		c.mu.RLock()
		current := c.client
		closed := c.closed
		changed := c.changed
		c.mu.RUnlock()
		if current != nil {
			return current, nil
		}
		if closed {
			return nil, errSSHClientClosed
		}
		select {
		case <-changed:
		case <-c.ctx.Done():
			return nil, errSSHClientClosed
		}
	}
}

func (c *reconnectingClient) NewSession() (*crypto_ssh.Session, error) {
	client, err := c.currentClient()
	if err != nil {
		return nil, err
	}
	return client.NewSession()
}

func (c *reconnectingClient) Dial(network, address string) (net.Conn, error) {
	client, err := c.currentClient()
	if err != nil {
		return nil, err
	}
	return client.Dial(network, address)
}

func (c *reconnectingClient) SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error) {
	client, err := c.currentClient()
	if err != nil {
		return false, nil, err
	}
	return client.SendRequest(name, wantReply, payload)
}

func (c *reconnectingClient) RemoteAddr() net.Addr {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.remoteAddr
}

// Wait observes the lifetime of the logical client, not an individual SSH
// transport generation. Transport loss is handled internally.
func (c *reconnectingClient) Wait() error {
	<-c.done
	return nil
}

func (c *reconnectingClient) Close() error {
	c.close.Do(func() {
		c.cancel()
		c.mu.Lock()
		c.closed = true
		client := c.client
		c.client = nil
		close(c.changed)
		c.mu.Unlock()
		if client != nil {
			c.closeErr = client.Close()
		}
	})
	return c.closeErr
}

func (c *reconnectingClient) monitor() {
	defer close(c.done)
	for {
		client, generation, closed := c.snapshot()
		if closed {
			return
		}
		if client == nil {
			return
		}
		err := client.Wait()
		if c.ctx.Err() != nil {
			return
		}
		if !c.disconnectIfCurrent(client, generation) {
			continue
		}
		_ = client.Close()
		log.Warn("SSH transport ended; reconnecting", "address", c.conf.description, "generation", generation, "error", err)
		if !c.reconnect(generation) {
			return
		}
	}
}

func (c *reconnectingClient) snapshot() (Client, uint64, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.client, c.generation, c.closed
}

func (c *reconnectingClient) disconnectIfCurrent(client Client, generation uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.generation != generation || c.client != client {
		return false
	}
	c.client = nil
	close(c.changed)
	c.changed = make(chan struct{})
	return true
}

func (c *reconnectingClient) reconnect(generation uint64) bool {
	for attempt := 1; ; attempt++ {
		timer := time.NewTimer(reconnectDelay(attempt, c.conf))
		select {
		case <-c.ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}

		next, err := c.factory()
		if err != nil {
			log.Warn("SSH transport reconnect failed", "address", c.conf.description, "attempt", attempt, "error", err)
			continue
		}
		if next == nil {
			log.Warn("SSH transport reconnect returned no client", "address", c.conf.description, "attempt", attempt)
			continue
		}
		if !c.adoptIfCurrentGeneration(next, generation) {
			_ = next.Close()
			return false
		}
		log.Notice("SSH transport reconnected", "address", c.conf.description, "generation", generation+1)
		return true
	}
}

func (c *reconnectingClient) adoptIfCurrentGeneration(next Client, generation uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.generation != generation || c.client != nil {
		return false
	}
	c.client = next
	c.generation++
	if remote := next.RemoteAddr(); remote != nil {
		c.remoteAddr = remote
	}
	close(c.changed)
	c.changed = make(chan struct{})
	return true
}

func reconnectDelay(attempt int, conf reconnectingClientConfig) time.Duration {
	conf = normalizeReconnectingClientConfig(conf)
	if attempt < 1 {
		attempt = 1
	}
	delay := conf.reconnectInitialDelay
	for i := 1; i < attempt && delay < conf.reconnectMaxDelay; i++ {
		delay *= 2
	}
	if delay > conf.reconnectMaxDelay {
		return conf.reconnectMaxDelay
	}
	return delay
}

// InvalidateTransport interrupts operations on the current SSH connection while
// allowing a reconnecting client to open a replacement. Unlike Close, it does
// not end the logical client's lifetime. It may interrupt other active channels
// on this transport, so use a task-owned client for cancellable operations.
func InvalidateTransport(client Client) {
	if client == nil {
		return
	}
	invalidateTransport(client)
}

func invalidateTransport(client Client) {
	if reconnecting, ok := client.(*reconnectingClient); ok {
		reconnecting.invalidate()
		return
	}
	_ = client.Close()
}

func (c *reconnectingClient) invalidate() {
	c.mu.RLock()
	client := c.client
	closed := c.closed
	c.mu.RUnlock()
	if !closed && client != nil {
		_ = client.Close()
	}
}
