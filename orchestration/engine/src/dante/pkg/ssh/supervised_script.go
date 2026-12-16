// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

const (
	scriptHeartbeatInterval = 2 * time.Second
	scriptCancellationWait  = 5 * time.Second
)

// SupervisedSessionOpenError means the remote command was never submitted.
type SupervisedSessionOpenError struct{ Err error }

func (e *SupervisedSessionOpenError) Error() string {
	return "open supervised SSH session: " + e.Err.Error()
}
func (e *SupervisedSessionOpenError) Unwrap() error { return e.Err }

type supervisedSession struct {
	stdin io.WriteCloser
}

// SSH's StdinPipe does not synchronize CloseWrite with concurrent writes or
// another CloseWrite. Serialize them; a stuck write is released by the bounded
// transport invalidation in the cancellation path.
type supervisedStdin struct {
	io.WriteCloser
	mu     sync.Mutex
	closed bool
}

func (s *supervisedStdin) Write(data []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, io.ErrClosedPipe
	}
	return s.WriteCloser.Write(data)
}

func (s *supervisedStdin) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	return s.WriteCloser.Close()
}

// RunSupervisedScriptStreamingWithEnv runs a noninteractive Linux Bash script
// in its own process group. Environment values and script contents travel only
// over stdin. Cancellation closes the control stream; the remote supervisor
// terminates the group, escalating to SIGKILL after two seconds. A ten-second
// heartbeat lease also stops work after a silent transport failure. Commands
// must not deliberately detach from the group (use timeout --foreground).
func RunSupervisedScriptStreamingWithEnv(ctx context.Context, client Client, script string, env map[string]string) ([]byte, error) {
	return RunSupervisedScriptWithLease(ctx, client, script, env, 10*time.Second)
}

// RunSupervisedScriptWithLease allows callers to tolerate longer heartbeat gaps.
// Closing stdin still signals cancellation to the remote process group immediately.
func RunSupervisedScriptWithLease(ctx context.Context, client Client, script string, env map[string]string, lease time.Duration) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if lease <= scriptHeartbeatInterval || lease%time.Second != 0 {
		return nil, fmt.Errorf("SSH heartbeat lease must be a whole number of seconds greater than %s", scriptHeartbeatInterval)
	}
	names, err := sortedShellEnvNames(env)
	if err != nil {
		return nil, err
	}
	if strings.ContainsRune(script, 0) {
		return nil, fmt.Errorf("SSH script contains NUL")
	}
	var payload strings.Builder
	for _, name := range names {
		if strings.ContainsRune(env[name], 0) {
			return nil, fmt.Errorf("SSH environment value contains NUL")
		}
		payload.WriteString(env[name])
		payload.WriteByte(0)
	}
	payload.WriteString(script)
	payload.WriteByte(0)
	if dante_exec.DefaultExecMode == "dry-run" {
		return RunScriptStreamingWithEnv(client, script, env)
	}
	if err := RequireClient(client); err != nil {
		return nil, err
	}
	type result struct {
		output []byte
		err    error
	}
	ready := make(chan supervisedSession, 1)
	done := make(chan result, 1)
	go func() {
		command := supervisedScriptCommand(names, fmt.Sprint(int64(lease/time.Second)), "2")
		output, err := runSupervisedSession(ctx, client, command, payload.String(), ready)
		done <- result{output, err}
	}()
	select {
	case r := <-done:
		if err := ctx.Err(); err != nil {
			return r.output, err
		}
		return r.output, r.err
	case <-ctx.Done():
		select {
		case state := <-ready:
			// Leave the channel open while the remote supervisor kills and reaps
			// its process group. Closing only stdin signals cancellation even on
			// servers that ignore SSH signal requests.
			go func() { _ = state.stdin.Close() }()
			timer := time.NewTimer(scriptCancellationWait)
			defer timer.Stop()
			select {
			case <-done:
				return nil, ctx.Err()
			case <-timer.C:
				invalidateTransport(client)
				return nil, ctx.Err()
			}
		default:
			// A late NewSession must check ctx before issuing its exec request.
			invalidateTransport(client)
			return nil, ctx.Err()
		}
	}
}

func runSupervisedSession(ctx context.Context, client Client, command, payload string, ready chan<- supervisedSession) ([]byte, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, &SupervisedSessionOpenError{Err: err}
	}
	defer session.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pipe, err := session.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdin := &supervisedStdin{WriteCloser: pipe}
	ready <- supervisedSession{stdin}
	var output bytes.Buffer
	var mu sync.Mutex
	stdout := newRemoteOutputRecorder(&mu, &output, os.Stdout, "Remote stdout")
	stderr := newRemoteOutputRecorder(&mu, &output, os.Stderr, "Remote stderr")
	defer stdout.Flush()
	defer stderr.Flush()
	session.Stdout, session.Stderr = stdout, stderr
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := session.Start(command); err != nil {
		return nil, fmt.Errorf("start supervised SSH script: %w", err)
	}
	stopped := make(chan struct{})
	defer close(stopped)
	go func() {
		defer stdin.Close()
		if _, err := io.WriteString(stdin, payload); err != nil {
			return
		}
		ticker := time.NewTicker(scriptHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopped:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := io.WriteString(stdin, ".\n"); err != nil {
					return
				}
			}
		}
	}()
	err = session.Wait()
	if err != nil {
		return output.Bytes(), fmt.Errorf("supervised SSH script failed: %w", err)
	}
	return output.Bytes(), nil
}

func supervisedScriptCommand(names []string, leaseSeconds, graceSeconds string) string {
	var command strings.Builder
	command.WriteString("set -euo pipefail\numask 077\ncommand -v setsid >/dev/null\n")
	for _, name := range names {
		command.WriteString("IFS= read -r -d '' " + name + "\nexport " + name + "\n")
	}
	command.WriteString(`IFS= read -r -d '' dante_supervised_body
dante_supervised_file="$(mktemp)"
dante_supervised_pid=''
dante_supervised_watchdog=''
dante_supervised_cleanup() {
  dante_supervised_status=$?
  trap - EXIT
  trap '' HUP INT TERM
  if [ -n "$dante_supervised_watchdog" ]; then
    kill "$dante_supervised_watchdog" 2>/dev/null || true
    wait "$dante_supervised_watchdog" 2>/dev/null || true
  fi
  if [ -n "$dante_supervised_pid" ] && { kill -0 -- "-$dante_supervised_pid" 2>/dev/null || kill -0 "$dante_supervised_pid" 2>/dev/null; }; then
    kill -TERM -- "-$dante_supervised_pid" 2>/dev/null || kill -TERM "$dante_supervised_pid" 2>/dev/null || true
    sleep ` + graceSeconds + `
    kill -KILL -- "-$dante_supervised_pid" 2>/dev/null || kill -KILL "$dante_supervised_pid" 2>/dev/null || true
  fi
  rm -f -- "$dante_supervised_file"
  exit "$dante_supervised_status"
}
trap dante_supervised_cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
printf '%s' "$dante_supervised_body" > "$dante_supervised_file"
unset dante_supervised_body
exec 3<&0
setsid bash "$dante_supervised_file" </dev/null 3<&- &
dante_supervised_pid=$!
(
  trap - EXIT HUP INT TERM
  while :; do
    dante_supervised_read_start=$SECONDS
    if IFS= read -r -t ` + leaseSeconds + ` dante_supervised_heartbeat <&3; then
      if [ "$dante_supervised_heartbeat" = '.' ]; then continue; fi
      echo 'SSH supervisor received an invalid heartbeat' >&2
    else
      printf 'SSH supervisor heartbeat read exited %d after %ds (lease %ss)\n' \
        "$?" "$((SECONDS - dante_supervised_read_start))" ` + leaseSeconds + ` >&2
    fi
    break
  done
  kill -TERM -- "-$dante_supervised_pid" 2>/dev/null || kill -TERM "$dante_supervised_pid" 2>/dev/null || true
  sleep ` + graceSeconds + `
  kill -KILL -- "-$dante_supervised_pid" 2>/dev/null || kill -KILL "$dante_supervised_pid" 2>/dev/null || true
) &
dante_supervised_watchdog=$!
wait "$dante_supervised_pid"
`)
	return "bash -c " + shellSingleQuote(command.String())
}
