// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	types "github.com/nvidia/dante/src/dante/pkg/ssh/types"
	"gotest.tools/v3/assert"
)

func TestResolveDialAddressDefaultsToPort22(t *testing.T) {
	address, err := resolveDialAddress(types.Config{IPAddress: "example.internal"})

	assert.NilError(t, err)
	assert.Equal(t, address, "example.internal:22")
}

func TestResolveDialAddressUsesConfiguredPort(t *testing.T) {
	address, err := resolveDialAddress(types.Config{IPAddress: "127.0.0.1", Port: 2222})

	assert.NilError(t, err)
	assert.Equal(t, address, "127.0.0.1:2222")
}

func TestResolveDialAddressParsesEmbeddedPort(t *testing.T) {
	address, err := resolveDialAddress(types.Config{IPAddress: "127.0.0.1:22022", Port: 22})

	assert.NilError(t, err)
	assert.Equal(t, address, "127.0.0.1:22022")
}

func TestResolveDialAddressRejectsEmptyEmbeddedHost(t *testing.T) {
	_, err := resolveDialAddress(types.Config{IPAddress: ":2222"})

	assert.ErrorContains(t, err, "host is required")
}

func TestConnectWithFallbackDryRunRecordsIntent(t *testing.T) {
	recordPath := withSSHDryRunRecord(t)

	result, err := ConnectWithFallback(ConnectWithFallbackRequest{
		Base: types.Config{
			IPAddress: "10.0.0.10",
			Port:      2222,
			User:      "ubuntu",
		},
	})

	assert.NilError(t, err)
	assert.Equal(t, result.Method, "dry-run")
	assert.Assert(t, result.Client == nil)
	content := readFile(t, recordPath)
	assert.Assert(t, strings.Contains(content, `"action":"ssh connect"`))
	assert.Assert(t, strings.Contains(content, `\"host\":\"10.0.0.10\"`))
	assert.Assert(t, strings.Contains(content, `\"port\":2222`))
	assert.Assert(t, strings.Contains(content, `\"user\":\"ubuntu\"`))
}

func TestRunScriptStreamingWithEnvDryRunRecordsHashOnly(t *testing.T) {
	recordPath := withSSHDryRunRecord(t)

	output, err := RunScriptStreamingWithEnv(nil, "echo secret-value\n", map[string]string{
		"API_TOKEN": "secret-value",
	})

	assert.NilError(t, err)
	assert.Equal(t, string(output), "")
	content := readFile(t, recordPath)
	assert.Assert(t, strings.Contains(content, `"action":"ssh run script"`))
	assert.Assert(t, strings.Contains(content, `\"script_sha256\"`))
	assert.Assert(t, strings.Contains(content, `\"script_bytes\"`))
	assert.Assert(t, strings.Contains(content, "API_TOKEN"))
	assert.Assert(t, !strings.Contains(content, "secret-value"))
}

func TestRunScriptCaptureWithEnvDryRunRecordsHashOnly(t *testing.T) {
	recordPath := withSSHDryRunRecord(t)

	output, err := RunScriptCaptureWithEnv(nil, "echo kubeconfig-secret\n", map[string]string{
		"SUDO_PASSWORD": "sudo-secret",
	})

	assert.NilError(t, err)
	assert.Equal(t, string(output), "")
	content := readFile(t, recordPath)
	assert.Assert(t, strings.Contains(content, `"action":"ssh run script"`))
	assert.Assert(t, strings.Contains(content, "SUDO_PASSWORD"))
	assert.Assert(t, !strings.Contains(content, "kubeconfig-secret"))
	assert.Assert(t, !strings.Contains(content, "sudo-secret"))
}

func TestRunCommandStreamingInputDryRunRecordsHashesOnly(t *testing.T) {
	recordPath := withSSHDryRunRecord(t)

	output, err := RunCommandStreamingInput(nil, "install -m 0755 /dev/stdin /tmp/tool", []byte("opaque-binary-data"))

	assert.NilError(t, err)
	assert.Equal(t, string(output), "")
	content := readFile(t, recordPath)
	assert.Assert(t, strings.Contains(content, `"action":"ssh stream input"`))
	assert.Assert(t, strings.Contains(content, `\"command_sha256\"`))
	assert.Assert(t, strings.Contains(content, `\"input_sha256\"`))
	assert.Assert(t, !strings.Contains(content, "opaque-binary-data"))
	assert.Assert(t, !strings.Contains(content, "install -m 0755"))
}

func TestRunCommandStreamingReaderDryRunDoesNotConsumePayload(t *testing.T) {
	recordPath := withSSHDryRunRecord(t)
	input := strings.NewReader("opaque-image-archive")

	output, err := RunCommandStreamingReader(nil, "docker load", input)

	assert.NilError(t, err)
	assert.Equal(t, string(output), "")
	assert.Equal(t, input.Len(), len("opaque-image-archive"))
	content := readFile(t, recordPath)
	assert.Assert(t, strings.Contains(content, `"action":"ssh stream reader"`))
	assert.Assert(t, strings.Contains(content, `\"command_sha256\"`))
	assert.Assert(t, !strings.Contains(content, "opaque-image-archive"))
}

func TestCombinedOutputDryRunRecordsCommand(t *testing.T) {
	recordPath := withSSHDryRunRecord(t)

	output, err := CombinedOutput(nil, "cat ~/.dante/nemoclaw/metrics.json")

	assert.NilError(t, err)
	assert.Equal(t, string(output), "")
	content := readFile(t, recordPath)
	assert.Assert(t, strings.Contains(content, `"action":"ssh command"`))
	assert.Assert(t, strings.Contains(content, `\"command_sha256\"`))
	assert.Assert(t, strings.Contains(content, `\"command_bytes\"`))
	assert.Assert(t, !strings.Contains(content, `cat ~/.dante/nemoclaw/metrics.json`))
}

// TestCombinedOutputTimeoutAbortsUnresponsiveCommand reproduces the failure that
// wedged the NemoClaw aiperf poll loop: a remote command whose transport is
// half-open (the server accepts the exec request but never returns an exit
// status). Without a deadline, session.Wait blocks forever. CombinedOutputTimeout
// must give up after the timeout and invalidate the transport so it is replaced.
func TestCombinedOutputTimeoutAbortsUnresponsiveCommand(t *testing.T) {
	addr, stop := startBlackHoleSSHServer(t)
	defer stop()

	client, err := Connect(types.Config{IPAddress: addr, User: "tester"})
	assert.NilError(t, err)
	defer CloseClient(client)

	start := time.Now()
	_, err = CombinedOutputTimeout(client, "sleep 999", 300*time.Millisecond)
	elapsed := time.Since(start)

	assert.ErrorContains(t, err, "timed out")
	assert.Assert(t, elapsed < 5*time.Second, "expected prompt timeout, took %s", elapsed)
}

// startBlackHoleSSHServer accepts SSH sessions and replies to exec/shell
// requests but never sends an exit status, mimicking a transport that has
// silently stopped delivering remote process completion.
func startBlackHoleSSHServer(t *testing.T) (string, func()) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	assert.NilError(t, err)
	signer, err := ssh.NewSignerFromKey(priv)
	assert.NilError(t, err)

	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveBlackHoleConn(conn, config)
		}
	}()

	stop := func() { _ = listener.Close() }
	return listener.Addr().String(), stop
}

func serveBlackHoleConn(conn net.Conn, config *ssh.ServerConfig) {
	serverConn, chans, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		_ = conn.Close()
		return
	}
	defer serverConn.Close()
	go ssh.DiscardRequests(reqs)
	for newChannel := range chans {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(ssh.UnknownChannelType, "only session channels are supported")
			continue
		}
		channel, requests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		// Acknowledge exec/shell/pty requests so the client proceeds to wait for
		// output and an exit status that this server intentionally never sends.
		go func(in <-chan *ssh.Request) {
			for req := range in {
				if req.WantReply {
					_ = req.Reply(true, nil)
				}
			}
		}(requests)
		_ = channel
	}
}

func TestRequireClientAllowsNilInDryRun(t *testing.T) {
	withSSHDryRunRecord(t)

	err := RequireClient(nil)

	assert.NilError(t, err)
}

func TestRequireClientRejectsNilOutsideDryRun(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "standard"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	err := RequireClient(nil)

	assert.ErrorContains(t, err, "nil SSH client")
}

func withSSHDryRunRecord(t *testing.T) string {
	t.Helper()
	prevMode := dante_exec.DefaultExecMode
	prevRecordFile := dante_exec.DefaultRecordFile
	recordPath := filepath.Join(t.TempDir(), "dante-actions.jsonl")
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = recordPath
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
		dante_exec.DefaultRecordFile = prevRecordFile
	})
	return recordPath
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	assert.NilError(t, err)
	return string(content)
}
