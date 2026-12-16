// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deployscript

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"testing"
	"time"

	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"golang.org/x/crypto/ssh"
)

type remoteExit int

func (e remoteExit) ExitStatus() int { return int(e) }
func (e remoteExit) Error() string   { return fmt.Sprintf("exit status %d", e) }

func TestDeploymentRetry(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		temporary bool
	}{
		{"terminated", fmt.Errorf("remote script: %w", remoteExit(143)), true},
		{"incus busy", remoteExit(75), true},
		{"channel full", &ssh.OpenChannelError{Reason: ssh.ResourceShortage}, true},
		{"dial refused", &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, true},
		{"channel refused", &ssh.OpenChannelError{Reason: ssh.Prohibited}, false},
		{"ownership conflict", remoteExit(1), false},
		{"uncertain remote completion", &ssh.ExitMissingError{}, false},
		{"lost transport during write", io.ErrUnexpectedEOF, false},
		{"lost transport before submission", &dantessh.SupervisedSessionOpenError{Err: io.EOF}, true},
		{"canceled", context.Canceled, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			attempts := 0
			out, err := retry(context.Background(), "chassis", []time.Duration{0}, func() ([]byte, error) {
				attempts++
				if attempts == 1 {
					return []byte("failed"), tc.err
				}
				return []byte("verified"), nil
			})
			if tc.temporary {
				if err != nil || attempts != 2 || string(out) != "verified" {
					t.Fatalf("attempts=%d output=%q err=%v", attempts, out, err)
				}
			} else if !errors.Is(err, tc.err) || attempts != 1 || string(out) != "failed" {
				t.Fatalf("attempts=%d output=%q err=%v", attempts, out, err)
			}
		})
	}
}

func TestDeploymentRetryLimitAndCancellation(t *testing.T) {
	attempts := 0
	_, err := retry(context.Background(), "chassis", []time.Duration{0, 0, 0}, func() ([]byte, error) { attempts++; return nil, remoteExit(143) })
	if attempts != 4 || !errors.Is(err, remoteExit(143)) {
		t.Fatalf("attempts=%d err=%v", attempts, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := retry(ctx, "chassis", []time.Duration{time.Hour}, func() ([]byte, error) { close(started); return nil, remoteExit(75) })
		done <- err
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation did not interrupt backoff")
	}
}
