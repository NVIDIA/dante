// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management"
	"strings"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/chartcache"
	charttypes "github.com/nvidia/dante/src/dante/pkg/chartcache/types"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	golangssh "golang.org/x/crypto/ssh"
)

const maxCommandOutput = 32 << 20

type remoteRunner struct {
	client        dantessh.Client
	microk8s      bool
	config        string
	chartRegistry charttypes.Config
}

// Keep machine-readable exit status without exposing remote output or messages.
type commandExitError struct {
	tool, operation string
	status          int
	cause           error
}

func (e *commandExitError) Error() string {
	return fmt.Sprintf("%s %s failed (exit %d; output withheld because it may contain credentials)", e.tool, e.operation, e.status)
}
func (e *commandExitError) Unwrap() error   { return e.cause }
func (e *commandExitError) ExitStatus() int { return e.status }

// limitedBuffer drains the stream while retaining a fixed amount of output.
// SSH stdout and stderr are separate, so JSON cannot be corrupted by warnings.
type limitedBuffer struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	overflow bool
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(data)
	remaining := maxCommandOutput - b.buf.Len()
	if len(data) > remaining {
		b.overflow = true
		data = data[:remaining]
	}
	_, _ = b.buf.Write(data)
	return n, nil
}

func (b *limitedBuffer) result() ([]byte, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...), b.overflow
}

// quoteArg is POSIX shell quoting, needed because SSH accepts a command string.
// User input is never interpreted as a command, flag expansion or substitution.
func quoteArg(value string) (string, error) {
	if strings.IndexByte(value, 0) >= 0 {
		return "", fmt.Errorf("command argument contains NUL")
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'", nil
}

func commandLine(args []string) (string, error) {
	return clusterCommandLine(args, false)
}

func clusterCommandLine(args []string, microk8s bool) (string, error) {
	if len(args) < 2 || (args[0] != "kubectl" && args[0] != "helm" && args[0] != "test") {
		return "", fmt.Errorf("cluster command requires a supported executable and operation")
	}
	if microk8s && args[0] != "test" {
		tool := args[0]
		if tool == "helm" {
			tool = "helm3"
		}
		args = append([]string{"microk8s", tool}, args[1:]...)
	}
	quoted := make([]string, len(args))
	for i, arg := range args {
		var err error
		quoted[i], err = quoteArg(arg)
		if err != nil {
			return "", err
		}
	}
	// This is only PATH setup and exec; all branching, parsing and loops are Go.
	return "exec " + strings.Join(quoted, " "), nil
}

func (r remoteRunner) Run(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	command, err := clusterCommandLine(args, r.microk8s)
	if err != nil {
		return nil, err
	}
	if args[0] == "helm" {
		command, input, err = r.wrapChartCommand(command, input, r.chartRegistry)
		if err != nil {
			return nil, err
		}
	}
	return r.runCommand(ctx, input, command, args[0], args[1])
}

func (r remoteRunner) runCommand(ctx context.Context, input []byte, command, tool, operation string) ([]byte, error) {
	command = `export PATH="$HOME/.local/bin:$HOME/bin:/usr/local/bin:/snap/bin:$PATH"` + "\n" + management.Environment(r.config) + command
	if r.client == nil {
		return nil, fmt.Errorf("SSH client is required")
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type result struct {
		output []byte
		err    error
	}
	ready := make(chan result, 1)
	go func() {
		session, err := r.client.NewSession()
		if err != nil {
			ready <- result{nil, fmt.Errorf("open SSH cluster session: %w", err)}
			return
		}
		defer session.Close()
		// NewSession can wait for a reconnect. A late connection must not start
		// a mutation after the caller's operation deadline has already expired.
		if err := ctx.Err(); err != nil {
			ready <- result{nil, err}
			return
		}
		var stdout, stderr limitedBuffer
		session.Stdout, session.Stderr = &stdout, &stderr
		session.Stdin = bytes.NewReader(input)
		err = session.Run(command)
		output, overflow := stdout.result()
		if tool == "helm" {
			diagnostics, _ := stderr.result()
			chartcache.RecordEvents(diagnostics)
		}
		if err != nil {
			// Command output can include rendered Secrets and values. Never attach
			// it to an error or task report. Callers add safe resource diagnostics.
			var exit *golangssh.ExitError
			if errors.As(err, &exit) {
				err = &commandExitError{tool: tool, operation: operation, status: exit.ExitStatus(), cause: err}
			} else {
				err = fmt.Errorf("%s transport failed: %w", tool, err)
			}
			ready <- result{nil, err}
			return
		}
		if overflow {
			ready <- result{nil, fmt.Errorf("%s output exceeds %d MiB", tool, maxCommandOutput>>20)}
			return
		}
		ready <- result{output, nil}
	}()
	select {
	case value := <-ready:
		return value.output, value.err
	case <-ctx.Done():
		dantessh.InvalidateTransport(r.client)
		return nil, fmt.Errorf("%s %s: %w", tool, operation, ctx.Err())
	}
}
