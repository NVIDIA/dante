// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package vsock

import (
	"errors"
	"io"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestListenerCloseInterruptsAccept(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "listener.sock")
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Bind(fd, &unix.SockaddrUnix{Name: socketPath}); err != nil {
		_ = unix.Close(fd)
		t.Fatal(err)
	}
	if err := unix.Listen(fd, 1); err != nil {
		_ = unix.Close(fd)
		t.Fatal(err)
	}

	listener := &Listener{fd: fd}
	result := make(chan error, 1)
	go func() {
		_, acceptErr := listener.Accept()
		result <- acceptErr
	}()

	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("Accept() error = %v, want %v", err, io.ErrClosedPipe)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Accept() remained blocked after Close()")
	}
}
