// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	crypto_ssh "golang.org/x/crypto/ssh"
	"gotest.tools/v3/assert"
)

var (
	_ Client = (*crypto_ssh.Client)(nil)
	_ Client = (*reconnectingClient)(nil)
)

type fakeSSHClient struct {
	name       string
	wait       chan struct{}
	endOnce    sync.Once
	closeCalls atomic.Int32
}

func newFakeSSHClient(name string) *fakeSSHClient {
	return &fakeSSHClient{name: name, wait: make(chan struct{})}
}

func (c *fakeSSHClient) NewSession() (*crypto_ssh.Session, error) {
	return nil, fmt.Errorf("new session on %s", c.name)
}

func (c *fakeSSHClient) Dial(_, _ string) (net.Conn, error) {
	return nil, fmt.Errorf("dial on %s", c.name)
}

func (c *fakeSSHClient) SendRequest(_ string, _ bool, _ []byte) (bool, []byte, error) {
	return false, []byte(c.name), fmt.Errorf("request on %s", c.name)
}

func (c *fakeSSHClient) RemoteAddr() net.Addr { return fakeSSHAddr(c.name) }

func (c *fakeSSHClient) Wait() error {
	<-c.wait
	return fmt.Errorf("transport %s ended", c.name)
}

func (c *fakeSSHClient) Close() error {
	c.closeCalls.Add(1)
	c.end()
	return nil
}

func (c *fakeSSHClient) end() {
	c.endOnce.Do(func() { close(c.wait) })
}

type fakeSSHAddr string

func (a fakeSSHAddr) Network() string { return "test" }
func (a fakeSSHAddr) String() string  { return string(a) }

func TestReconnectingClientTransparentlyUsesReplacement(t *testing.T) {
	initial := newFakeSSHClient("initial")
	replacement := newFakeSSHClient("replacement")
	factoryStarted := make(chan struct{})
	releaseFactory := make(chan struct{})
	var factoryCalls atomic.Int32
	client := newReconnectingClient(initial, func() (Client, error) {
		factoryCalls.Add(1)
		close(factoryStarted)
		<-releaseFactory
		return replacement, nil
	}, reconnectingClientConfig{
		reconnectInitialDelay: time.Millisecond,
		reconnectMaxDelay:     time.Millisecond,
		description:           "test",
	})
	t.Cleanup(func() {
		_ = client.Close()
		assert.NilError(t, client.Wait())
	})

	initial.end()
	select {
	case <-factoryStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("reconnect factory did not start")
	}

	result := make(chan error, 1)
	go func() {
		_, err := client.NewSession()
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("new operation returned before reconnect completed: %v", err)
	case <-time.After(20 * time.Millisecond):
	}

	close(releaseFactory)
	select {
	case err := <-result:
		assert.ErrorContains(t, err, "replacement")
	case <-time.After(2 * time.Second):
		t.Fatal("new operation did not resume after reconnect")
	}
	assert.Equal(t, factoryCalls.Load(), int32(1))
	assert.Equal(t, initial.closeCalls.Load(), int32(1))
	assert.Equal(t, client.RemoteAddr().String(), "replacement")
	_, err := client.Dial("tcp", "remote:22")
	assert.ErrorContains(t, err, "replacement")
	_, payload, err := client.SendRequest("test", true, nil)
	assert.ErrorContains(t, err, "replacement")
	assert.Equal(t, string(payload), "replacement")
}

func TestReconnectingClientRetriesWithBoundedBackoff(t *testing.T) {
	initial := newFakeSSHClient("initial")
	replacement := newFakeSSHClient("replacement")
	var factoryCalls atomic.Int32
	client := newReconnectingClient(initial, func() (Client, error) {
		if factoryCalls.Add(1) == 1 {
			return nil, errors.New("temporary failure")
		}
		return replacement, nil
	}, reconnectingClientConfig{
		reconnectInitialDelay: time.Millisecond,
		reconnectMaxDelay:     2 * time.Millisecond,
	})
	t.Cleanup(func() {
		_ = client.Close()
		assert.NilError(t, client.Wait())
	})

	initial.end()
	waitForSSHRemoteAddr(t, client, "replacement")
	assert.Equal(t, factoryCalls.Load(), int32(2))
	assert.Equal(t, reconnectDelay(1, reconnectingClientConfig{reconnectInitialDelay: time.Millisecond, reconnectMaxDelay: 2 * time.Millisecond}), time.Millisecond)
	assert.Equal(t, reconnectDelay(10, reconnectingClientConfig{reconnectInitialDelay: time.Millisecond, reconnectMaxDelay: 2 * time.Millisecond}), 2*time.Millisecond)
}

func TestReconnectingClientPublishesOneGenerationToConcurrentCallers(t *testing.T) {
	initial := newFakeSSHClient("initial")
	replacement := newFakeSSHClient("replacement")
	var factoryCalls atomic.Int32
	client := newReconnectingClient(initial, func() (Client, error) {
		factoryCalls.Add(1)
		return replacement, nil
	}, reconnectingClientConfig{reconnectInitialDelay: time.Millisecond, reconnectMaxDelay: time.Millisecond})
	t.Cleanup(func() {
		_ = client.Close()
		assert.NilError(t, client.Wait())
	})

	initial.end()
	waitForSSHRemoteAddr(t, client, "replacement")
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := client.NewSession()
			assert.ErrorContains(t, err, "replacement")
		}()
	}
	wg.Wait()
	assert.Equal(t, factoryCalls.Load(), int32(1))
}

func TestReconnectingClientRejectsStaleGeneration(t *testing.T) {
	initial := newFakeSSHClient("initial")
	replacement := newFakeSSHClient("replacement")
	stale := newFakeSSHClient("stale")
	logical := newReconnectingClient(initial, func() (Client, error) {
		return replacement, nil
	}, reconnectingClientConfig{reconnectInitialDelay: time.Hour, reconnectMaxDelay: time.Hour})
	client := logical.(*reconnectingClient)
	t.Cleanup(func() {
		_ = client.Close()
		assert.NilError(t, client.Wait())
	})

	assert.Assert(t, client.disconnectIfCurrent(initial, 1))
	assert.Assert(t, client.adoptIfCurrentGeneration(replacement, 1))
	assert.Assert(t, !client.adoptIfCurrentGeneration(stale, 1))
	assert.Equal(t, client.RemoteAddr().String(), "replacement")
	initial.end()
}

func TestReconnectingClientCloseIsIdempotent(t *testing.T) {
	initial := newFakeSSHClient("initial")
	client := newReconnectingClient(initial, func() (Client, error) {
		return nil, errors.New("unexpected reconnect")
	}, reconnectingClientConfig{})

	assert.NilError(t, client.Close())
	assert.NilError(t, client.Close())
	assert.NilError(t, client.Wait())
	assert.Equal(t, initial.closeCalls.Load(), int32(1))
	_, err := client.NewSession()
	assert.ErrorContains(t, err, "closed")
}

func TestReconnectingClientWaitTracksLogicalLifetime(t *testing.T) {
	initial := newFakeSSHClient("initial")
	replacement := newFakeSSHClient("replacement")
	client := newReconnectingClient(initial, func() (Client, error) {
		return replacement, nil
	}, reconnectingClientConfig{reconnectInitialDelay: time.Millisecond, reconnectMaxDelay: time.Millisecond})
	waitResult := make(chan error, 1)
	go func() { waitResult <- client.Wait() }()

	initial.end()
	waitForSSHRemoteAddr(t, client, "replacement")
	select {
	case err := <-waitResult:
		t.Fatalf("logical client Wait returned after a transport replacement: %v", err)
	case <-time.After(20 * time.Millisecond):
	}

	assert.NilError(t, client.Close())
	select {
	case err := <-waitResult:
		assert.NilError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("logical client Wait did not return after Close")
	}
}

func TestInvalidateTransportTriggersReplacement(t *testing.T) {
	initial := newFakeSSHClient("initial")
	replacement := newFakeSSHClient("replacement")
	client := newReconnectingClient(initial, func() (Client, error) {
		return replacement, nil
	}, reconnectingClientConfig{reconnectInitialDelay: time.Millisecond, reconnectMaxDelay: time.Millisecond})
	t.Cleanup(func() {
		_ = client.Close()
		assert.NilError(t, client.Wait())
	})

	InvalidateTransport(client)
	waitForSSHRemoteAddr(t, client, "replacement")
	_, payload, _ := client.SendRequest("after-cancellation", true, nil)
	assert.Equal(t, string(payload), "replacement")
}

func waitForSSHRemoteAddr(t *testing.T, client Client, expected string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if remote := client.RemoteAddr(); remote != nil && remote.String() == expected {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for SSH transport %q", expected)
}
