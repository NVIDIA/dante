// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	golangssh "golang.org/x/crypto/ssh"
)

// Embed the unused operations so unexpected calls fail rather than silently
// succeeding. These tests use only in-memory channels, without SSH servers.
type cancellationSSHClient struct {
	dantessh.Client
	dial       func() (net.Conn, error)
	session    func() (*golangssh.Session, error)
	closeCalls atomic.Int32
}

func (c *cancellationSSHClient) Dial(string, string) (net.Conn, error) { return c.dial() }
func (c *cancellationSSHClient) NewSession() (*golangssh.Session, error) {
	return c.session()
}
func (c *cancellationSSHClient) Close() error {
	c.closeCalls.Add(1)
	return nil
}

type closeObservedConn struct {
	net.Conn
	closed chan struct{}
	once   sync.Once
}

func (c *closeObservedConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func awaitSignal(t *testing.T, signal <-chan struct{}, message string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(2 * time.Second):
		t.Fatal(message)
	}
}

func awaitCanceled(t *testing.T, result <-chan error) {
	t.Helper()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context cancellation, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("operation did not observe cancellation")
	}
}

func TestCanceledDialClosesLateConnection(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	connection := &closeObservedConn{closed: make(chan struct{})}
	ssh := &cancellationSSHClient{dial: func() (net.Conn, error) {
		close(entered)
		<-release
		return connection, nil
	}}
	client := NewRemote(ssh, "", false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := client.DialContext(ctx, "tcp", "10.0.0.1:8088")
		result <- err
	}()
	awaitSignal(t, entered, "dial never started")
	cancel()
	awaitCanceled(t, result)
	if ssh.closeCalls.Load() != 1 {
		t.Fatal("cancellation did not interrupt the active SSH transport")
	}
	releaseOnce.Do(func() { close(release) })
	awaitSignal(t, connection.closed, "a connection completing after cancellation was leaked")
}

type cancellationChannel struct {
	golangssh.Channel
	closed   chan struct{}
	once     sync.Once
	requests atomic.Int32
}

func (c *cancellationChannel) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}
func (c *cancellationChannel) SendRequest(string, bool, []byte) (bool, error) {
	c.requests.Add(1)
	return false, errors.New("unexpected command on canceled session")
}

type cancellationSessionConn struct {
	golangssh.Conn
	channel golangssh.Channel
}

func (c cancellationSessionConn) OpenChannel(string, []byte) (golangssh.Channel, <-chan *golangssh.Request, error) {
	requests := make(chan *golangssh.Request)
	close(requests)
	return c.channel, requests, nil
}

func TestCanceledCommandClosesLateSessionWithoutExecuting(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	channel := &cancellationChannel{closed: make(chan struct{})}
	// Construct a real Session around a fake SSH channel. This observes both
	// command requests and resource cleanup without relying on private fields.
	memorySSH := &golangssh.Client{Conn: cancellationSessionConn{channel: channel}}
	ssh := &cancellationSSHClient{session: func() (*golangssh.Session, error) {
		close(entered)
		<-release
		return memorySSH.NewSession()
	}}
	runner := remoteRunner{client: ssh}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := runner.Run(ctx, []byte("secret stdin"), "kubectl", "apply", "-f", "-")
		result <- err
	}()
	awaitSignal(t, entered, "session open never started")
	cancel()
	awaitCanceled(t, result)
	if ssh.closeCalls.Load() != 1 {
		t.Fatal("cancellation did not interrupt the active SSH transport")
	}
	releaseOnce.Do(func() { close(release) })
	awaitSignal(t, channel.closed, "a session completing after cancellation was leaked")
	if channel.requests.Load() != 0 {
		t.Fatal("a command was executed after its operation was canceled")
	}
}
