// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package deployscript runs Devlab setup steps that reconcile existing resources on entry.
package deployscript

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"golang.org/x/crypto/ssh"
)

// Run retries only before a remote session starts or after a confirmed temporary
// exit. The caller must recheck the identity and ownership of partial resources.
func Run(ctx context.Context, client dantessh.Client, action, script string, env map[string]string) ([]byte, error) {
	return retry(ctx, action, []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second}, func() ([]byte, error) {
		// Full-rack bootstrap can delay SSH heartbeats under load.
		return dantessh.RunSupervisedScriptWithLease(ctx, client, script, env, 30*time.Second)
	})
}

func retry(ctx context.Context, action string, delays []time.Duration, run func() ([]byte, error)) ([]byte, error) {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		output, err := run()
		if err == nil {
			return output, nil
		}
		if ctx.Err() != nil {
			return output, ctx.Err()
		}
		if !temporary(err) {
			return output, err
		}
		if attempt == len(delays) {
			return output, fmt.Errorf("Devlab %s failed after %d attempts: %w", action, attempt+1, err)
		}
		log.Warn("Retrying Devlab deployment step", "step", action, "next_attempt", attempt+2, "delay", delays[attempt], "cause", err)
		select {
		case <-ctx.Done():
			return output, ctx.Err()
		case <-time.After(delays[attempt]):
		}
	}
}

func temporary(err error) bool {
	var exit interface{ ExitStatus() int }
	if errors.As(err, &exit) {
		// EX_TEMPFAIL comes from a recognized Incus transition. The remote
		// supervisor reports 143 when its process group terminates on SIGTERM.
		return exit.ExitStatus() == 75 || exit.ExitStatus() == 143
	}
	var opening *dantessh.SupervisedSessionOpenError
	if errors.As(err, &opening) && (errors.Is(opening, io.EOF) || errors.Is(opening, io.ErrUnexpectedEOF) ||
		errors.Is(opening, net.ErrClosed) || errors.Is(opening, syscall.ECONNRESET) || errors.Is(opening, syscall.EPIPE)) {
		return true
	}
	var channel *ssh.OpenChannelError
	if errors.As(err, &channel) {
		return channel.Reason == ssh.ResourceShortage || channel.Reason == ssh.ConnectionFailed
	}
	var dial *net.OpError
	return errors.As(err, &dial) && dial.Op == "dial" &&
		(dial.Timeout() || errors.Is(dial, syscall.ECONNREFUSED) || errors.Is(dial, syscall.EHOSTUNREACH) || errors.Is(dial, syscall.ENETUNREACH))
}
