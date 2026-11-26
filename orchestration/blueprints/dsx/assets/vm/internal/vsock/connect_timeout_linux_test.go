// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vsock

import (
	"context"
	"errors"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func timeoutTestSocket(t *testing.T) int {
	t.Helper()
	fd, err := unix.Socket(unix.AF_VSOCK, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if errors.Is(err, unix.EAFNOSUPPORT) || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
		t.Skipf("AF_VSOCK is unavailable: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Close(fd); err != nil {
			t.Errorf("close test socket: %v", err)
		}
	})
	return fd
}

func TestConnectTimeoutUsesCallerDeadline(t *testing.T) {
	fd := timeoutTestSocket(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := configureConnectTimeout(ctx, fd); err != nil {
		t.Fatal(err)
	}
	value, err := unix.GetsockoptTimeval(fd, unix.AF_VSOCK, soVMConnectTimeout)
	if err != nil {
		t.Fatal(err)
	}
	observed := time.Duration(value.Sec)*time.Second + time.Duration(value.Usec)*time.Microsecond
	if observed <= 9*time.Second || observed > 10*time.Second {
		t.Fatalf("kernel connect timeout = %s, want caller's ten-second budget rather than the two-second default", observed)
	}
}

func TestConnectTimeoutWithoutDeadlinePreservesKernelDefault(t *testing.T) {
	fd := timeoutTestSocket(t)
	before, err := unix.GetsockoptTimeval(fd, unix.AF_VSOCK, soVMConnectTimeout)
	if err != nil {
		t.Fatal(err)
	}
	if err := configureConnectTimeout(context.Background(), fd); err != nil {
		t.Fatal(err)
	}
	after, err := unix.GetsockoptTimeval(fd, unix.AF_VSOCK, soVMConnectTimeout)
	if err != nil {
		t.Fatal(err)
	}
	if *after != *before {
		t.Fatalf("kernel default changed from %v to %v", *before, *after)
	}
}

func TestConnectTimeoutPreservesCancellationAndSocketErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := configureConnectTimeout(ctx, -1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context error = %v", err)
	}
	expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	if err := configureConnectTimeout(expired, -1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired context error = %v", err)
	}
	live, finish := context.WithTimeout(context.Background(), time.Minute)
	defer finish()
	if err := configureConnectTimeout(live, -1); !errors.Is(err, syscall.EBADF) {
		t.Fatalf("invalid descriptor error = %v", err)
	}
}
