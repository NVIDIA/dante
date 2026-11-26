// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"net"
	"testing"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestStartLocalForwardDryRunDoesNotRequireSSHClient(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
	})

	forward, err := StartLocalForward(nil, LocalForwardRequest{
		LocalPort:  49123,
		RemotePort: 18789,
	})

	assert.NilError(t, err)
	assert.Equal(t, forward.LocalPort(), 49123)
	assert.Equal(t, forward.LocalAddr(), "127.0.0.1:49123")
}

func TestStartLocalForwardRejectsInvalidRemotePort(t *testing.T) {
	_, err := StartLocalForward(nil, LocalForwardRequest{
		LocalPort:  49123,
		RemotePort: 0,
		DryRun:     true,
	})

	assert.ErrorContains(t, err, "remote port must be between 1 and 65535")
}

func TestLocalForwardCloseDoesNotCloseBorrowedSSHClient(t *testing.T) {
	client := newFakeSSHClient("borrowed")
	forward, err := StartLocalForward(client, LocalForwardRequest{
		LocalPort:  49123,
		RemotePort: 18789,
		DryRun:     true,
	})
	assert.NilError(t, err)

	assert.NilError(t, forward.Close())
	assert.Equal(t, client.closeCalls.Load(), int32(0))
}

func TestStartLocalForwardUnlessSelfLoopSkipsWhenTargetingThisHost(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	port := listener.Addr().(*net.TCPAddr).Port

	forward, err := StartLocalForwardUnlessSelfLoop(nil, LocalForwardRequest{
		LocalHost: "127.0.0.1", LocalPort: port,
		RemoteHost: "127.0.0.1", RemotePort: port,
	}, "localhost")

	assert.NilError(t, err)
	assert.Assert(t, forward == nil)
}

// An occupied local port against a remote target is a real conflict, so the
// forward must still be attempted and still fail on the bind.
func TestStartLocalForwardUnlessSelfLoopStartsWhenTargetIsRemote(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	port := listener.Addr().(*net.TCPAddr).Port

	_, err = StartLocalForwardUnlessSelfLoop(nil, LocalForwardRequest{
		LocalHost: "127.0.0.1", LocalPort: port,
		RemoteHost: "127.0.0.1", RemotePort: port,
	}, "nico-host.invalid")

	assert.ErrorContains(t, err, "ssh client is required")
}

func TestStartLocalForwardUnlessSelfLoopStartsWhenPortsDiffer(t *testing.T) {
	_, err := StartLocalForwardUnlessSelfLoop(nil, LocalForwardRequest{
		LocalHost: "127.0.0.1", LocalPort: 8091,
		RemoteHost: "127.0.0.1", RemotePort: 9000,
	}, "localhost")

	assert.ErrorContains(t, err, "ssh client is required")
}

func TestStartLocalForwardUnlessSelfLoopComparesEndpointAddresses(t *testing.T) {
	for _, testCase := range []struct {
		name, local, remote string
		skip                bool
	}{
		{"same IPv4", "127.0.0.1", "127.0.0.1", true},
		{"localhost to IPv4", "localhost", "127.0.0.1", true},
		{"IPv4 to localhost", "127.0.0.1", "LocalHost", true},
		{"same alternate IPv4", "127.0.0.2", "127.0.0.2", true},
		{"different IPv4", "127.0.0.2", "127.0.0.1", false},
		{"localhost to alternate IPv4", "localhost", "127.0.0.2", false},
		{"same IPv6", "::1", "0:0:0:0:0:0:0:1", true},
		{"IPv4 to IPv6", "127.0.0.1", "::1", false},
		{"IPv6 to IPv4", "::1", "127.0.0.1", false},
		{"localhost to IPv6", "localhost", "::1", false},
		{"unresolved local host", "nico-host.invalid", "127.0.0.1", false},
		{"unresolved remote host", "127.0.0.1", "nico-host.invalid", false},
		{"same non-loopback", "192.0.2.1", "192.0.2.1", false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			forward, err := StartLocalForwardUnlessSelfLoop(nil, LocalForwardRequest{
				LocalHost: testCase.local, LocalPort: 18388,
				RemoteHost: testCase.remote, RemotePort: 18388,
			}, "127.0.0.1")
			if testCase.skip {
				assert.NilError(t, err)
			} else {
				assert.ErrorContains(t, err, "ssh client is required")
			}
			assert.Assert(t, forward == nil)
		})
	}
}

func TestStartLocalForwardUnlessSelfLoopRecordsIntentInDryRun(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	port := listener.Addr().(*net.TCPAddr).Port

	previousMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previousMode })

	forward, err := StartLocalForwardUnlessSelfLoop(nil, LocalForwardRequest{
		LocalHost: "127.0.0.1", LocalPort: port,
		RemoteHost: "127.0.0.1", RemotePort: port,
	}, "localhost")

	assert.NilError(t, err)
	assert.Assert(t, forward != nil)
}

func TestTargetsThisHost(t *testing.T) {
	for _, testCase := range []struct {
		host string
		want bool
	}{
		{"localhost", true},
		{"LocalHost", true},
		{"localhost:22", true},
		{"127.0.0.1", true},
		{"127.0.1.1", true},
		{"::1", true},
		{"[::1]:22", true},
		{"", false},
		{"   ", false},
		{"nico-host.invalid", false},
		{"10.0.115.205", false},
		{"spark.example.com:22", false},
	} {
		t.Run(testCase.host, func(t *testing.T) {
			assert.Equal(t, TargetsThisHost(testCase.host), testCase.want)
		})
	}
}

func TestNormalizeLocalForwardRequestAddsRetryDefaults(t *testing.T) {
	req := normalizeLocalForwardRequest(LocalForwardRequest{
		LocalPort:  49123,
		RemotePort: 18789,
	})

	assert.Equal(t, req.RemoteDialAttempts, 5)
	assert.Equal(t, req.RemoteDialDelay, 250*time.Millisecond)
}
