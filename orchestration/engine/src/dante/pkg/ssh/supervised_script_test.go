// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	ssh_types "github.com/nvidia/dante/src/dante/pkg/ssh/types"
	crypto_ssh "golang.org/x/crypto/ssh"
)

func TestSupervisedScriptDryRunPreservesPrivateInputs(t *testing.T) {
	record := withSSHDryRunRecord(t)
	_, err := RunSupervisedScriptStreamingWithEnv(context.Background(), nil, "echo hidden-script-value", map[string]string{"API_TOKEN": "hidden-token-value"})
	if err != nil {
		t.Fatal(err)
	}
	data := readFile(t, record)
	if strings.Contains(data, "hidden-script-value") || strings.Contains(data, "hidden-token-value") {
		t.Fatal("private input leaked")
	}
}

// The production target is Linux. Python's setsid supplies the same process-group
// semantics for this shell integration test on macOS developer hosts.
func supervisorTestPath(t *testing.T, startupDelay time.Duration) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python is required for the portable setsid test shim")
	}
	bin := t.TempDir()
	shim := "#!" + python + "\nimport os,sys,time\ntime.sleep(" + strconv.FormatFloat(startupDelay.Seconds(), 'f', 3, 64) + ")\nos.setsid()\nos.execvp(sys.argv[1],sys.argv[1:])\n"
	if err := os.WriteFile(filepath.Join(bin, "setsid"), []byte(shim), 0700); err != nil {
		t.Fatal(err)
	}
	return bin + string(os.PathListSeparator) + os.Getenv("PATH")
}

func waitSupervisorFile(t *testing.T, path string, done <-chan error, output *syncBuffer) {
	t.Helper()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			return
		}
		select {
		case err := <-done:
			t.Fatalf("supervisor exited before its child started: %v: %s", err, output.Bytes())
		case <-deadline.C:
			t.Fatalf("supervised child did not start: %s", output.Bytes())
		case <-poll.C:
		}
	}
}

func keepSupervisorAlive(t *testing.T, stdin io.Writer) func() {
	t.Helper()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(40 * time.Millisecond)
		defer ticker.Stop()
		for {
			if _, err := io.WriteString(stdin, ".\n"); err != nil {
				return
			}
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
		}
	}()
	var once sync.Once
	finish := func() { once.Do(func() { close(stop) }); <-done }
	t.Cleanup(finish)
	return finish
}

func TestSupervisorStopsProcessGroupOnEOFAndLostHeartbeat(t *testing.T) {
	for _, eof := range []bool{true, false} {
		name := "heartbeat-expired"
		if eof {
			name = "stdin-closed"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			outputFile := filepath.Join(root, "mutations")
			command := exec.Command("bash", "-c", supervisedScriptCommand([]string{"MUTATIONS"}, "1", "0.1"))
			// Delay the shim beyond the lease to reproduce startup under a busy
			// full-suite run. A healthy client must keep the lease alive before
			// the child starts, then deliberately interrupt it for this test.
			command.Env = append(os.Environ(), "PATH="+supervisorTestPath(t, 1500*time.Millisecond), "TMPDIR="+root)
			var output syncBuffer
			command.Stdout, command.Stderr = &output, &output
			stdin, err := command.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = command.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = stdin.Close(); _ = command.Process.Kill() })
			script := "printf '%s' \"$$\" > \"$MUTATIONS.pid\"\ntrap '' TERM\n(trap '' TERM; while :; do printf x >> \"$MUTATIONS\"; sleep 0.02; done) &\nwait\n"
			if _, err = io.WriteString(stdin, outputFile+"\x00"+script+"\x00"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				data, _ := os.ReadFile(outputFile + ".pid")
				pid, _ := strconv.Atoi(string(data))
				if pid > 1 {
					_ = syscall.Kill(-pid, syscall.SIGKILL)
				}
			})
			done := make(chan error, 1)
			go func() { done <- command.Wait() }()
			stopHeartbeat := keepSupervisorAlive(t, stdin)
			waitSupervisorFile(t, outputFile, done, &output)
			stopHeartbeat()
			if eof {
				_ = stdin.Close()
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("canceled child reported success")
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("supervisor left script running: %s", output.Bytes())
			}
			if !strings.Contains(string(output.Bytes()), "SSH supervisor heartbeat read exited ") ||
				!strings.Contains(string(output.Bytes()), "(lease 1s)") {
				t.Fatalf("missing supervisor read status and lease: %s", output.Bytes())
			}
			before, err := os.ReadFile(outputFile)
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(150 * time.Millisecond)
			after, err := os.ReadFile(outputFile)
			if err != nil {
				t.Fatal(err)
			}
			if len(before) != len(after) {
				t.Fatalf("descendant kept mutating after cancellation: before=%d after=%d", len(before), len(after))
			}
			entries, err := os.ReadDir(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 2 {
				t.Fatalf("supervisor leaked its temporary script: %v", entries)
			}
		})
	}
}

func TestSupervisorHeartbeatKeepsLongScriptAliveAndPreservesExitStatus(t *testing.T) {
	command := exec.Command("bash", "-c", supervisedScriptCommand([]string{"PRIVATE_VALUE"}, "1", "0.1"))
	command.Env = append(os.Environ(), "PATH="+supervisorTestPath(t, 0), "TMPDIR="+t.TempDir())
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	defer command.Process.Kill()
	secret := "value with ' quote\nand $(literal) text"
	if _, err = io.WriteString(stdin, secret+"\x00sleep 1.3\nprintf '%s' \"$PRIVATE_VALUE\"\nexit 7\n\x00"); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		ticker := time.NewTicker(40 * time.Millisecond)
		defer ticker.Stop()
		defer stdin.Close()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if _, err := io.WriteString(stdin, ".\n"); err != nil {
					return
				}
			}
		}
	}()
	err = command.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("status=%v output=%s", err, output.String())
	}
	if output.String() != secret {
		t.Fatalf("private environment was not preserved: %q", output.String())
	}
}

type delayedScriptSSH struct {
	Client
	entered, release chan struct{}
	session          *crypto_ssh.Session
	closed           atomic.Int32
}

func (c *delayedScriptSSH) NewSession() (*crypto_ssh.Session, error) {
	close(c.entered)
	<-c.release
	return c.session, nil
}
func (c *delayedScriptSSH) Close() error { c.closed.Add(1); return nil }

type supervisedTestChannel struct {
	crypto_ssh.Channel
	closed   chan struct{}
	once     sync.Once
	requests atomic.Int32
}

func (c *supervisedTestChannel) Close() error { c.once.Do(func() { close(c.closed) }); return nil }
func (c *supervisedTestChannel) SendRequest(string, bool, []byte) (bool, error) {
	c.requests.Add(1)
	return false, errors.New("unexpected exec after cancellation")
}

type supervisedTestConn struct {
	crypto_ssh.Conn
	channel crypto_ssh.Channel
}

func (c supervisedTestConn) OpenChannel(string, []byte) (crypto_ssh.Channel, <-chan *crypto_ssh.Request, error) {
	requests := make(chan *crypto_ssh.Request)
	close(requests)
	return c.channel, requests, nil
}

func TestSupervisedCancellationClosesLateSessionWithoutExecuting(t *testing.T) {
	channel := &supervisedTestChannel{closed: make(chan struct{})}
	memory := &crypto_ssh.Client{Conn: supervisedTestConn{channel: channel}}
	session, err := memory.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	client := &delayedScriptSSH{entered: make(chan struct{}), release: make(chan struct{}), session: session}
	var release sync.Once
	defer release.Do(func() { close(client.release) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := RunSupervisedScriptStreamingWithEnv(ctx, client, "echo must-not-run", nil)
		done <- err
	}()
	select {
	case <-client.entered:
	case <-time.After(time.Second):
		t.Fatal("session did not open")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("session opening ignored cancellation")
	}
	release.Do(func() { close(client.release) })
	select {
	case <-channel.closed:
	case <-time.After(time.Second):
		t.Fatal("late session leaked")
	}
	if channel.requests.Load() != 0 || client.closed.Load() != 1 {
		t.Fatal("late session executed or transport not invalidated")
	}
}

func TestSupervisedCancellationAbortsUnresponsiveTransport(t *testing.T) {
	address, stop := startBlackHoleSSHServer(t)
	defer stop()
	client, err := Connect(ssh_types.Config{IPAddress: address, User: "tester"})
	if err != nil {
		t.Fatal(err)
	}
	defer CloseClient(client)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = RunSupervisedScriptStreamingWithEnv(ctx, client, "sleep 999", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error=%v", err)
	}
	if elapsed := time.Since(start); elapsed > 7*time.Second {
		t.Fatalf("unresponsive transport ignored cancellation for %s", elapsed)
	}
}
