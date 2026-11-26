// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

type readinessKubernetes struct {
	Kubernetes
	dial func(context.Context, string, string) (net.Conn, error)
}

func (k readinessKubernetes) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return k.dial(ctx, network, address)
}

type readinessConnection struct {
	net.Conn
	closed bool
}

func (c *readinessConnection) Close() error { c.closed = true; return c.Conn.Close() }

func TestWaitTCPRetriesAfterStalledFirstConnection(t *testing.T) {
	calls := 0
	one, two := net.Pipe()
	defer two.Close()
	connection := &readinessConnection{Conn: one}
	defer connection.Close()
	client := EquipmentClient{kube: readinessKubernetes{dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		calls++
		if network != "tcp" || address != "10.1.2.3:443" {
			t.Fatalf("unexpected target %s %s", network, address)
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 5100*time.Millisecond {
			t.Fatal("one attempt consumed the entire readiness deadline")
		}
		if calls == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return connection, nil
	}}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.waitTCP(ctx, "10.1.2.3", 443); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || !connection.closed {
		t.Fatalf("calls=%d connection closed=%v", calls, connection.closed)
	}
}

func TestWaitTCPHonorsCancellationBeforeDial(t *testing.T) {
	calls := 0
	client := EquipmentClient{kube: readinessKubernetes{dial: func(context.Context, string, string) (net.Conn, error) {
		calls++
		return nil, errors.New("unexpected dial")
	}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.waitTCP(ctx, "10.1.2.3", 443); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
	if calls != 0 {
		t.Fatalf("canceled probe dialed %d times", calls)
	}
}

func TestWaitTCPAttemptCannotOutliveParentDeadline(t *testing.T) {
	calls := 0
	client := EquipmentClient{kube: readinessKubernetes{dial: func(ctx context.Context, _ string, _ string) (net.Conn, error) {
		calls++
		<-ctx.Done()
		return nil, ctx.Err()
	}}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	if err := client.waitTCP(ctx, "10.1.2.3", 443); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error=%v", err)
	}
	if calls != 1 || time.Since(started) > time.Second {
		t.Fatalf("parent deadline ignored: calls=%d elapsed=%s", calls, time.Since(started))
	}
}
