// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"context"
	"net"
	"testing"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestStartSSMPortForwardDryRunChoosesDefaultPort(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
	})

	forward, err := StartSSMPortForward(context.Background(), SSMPortForwardRequest{
		Target: "i-0123456789abcdef0",
	})

	assert.NilError(t, err)
	assert.Equal(t, forward.LocalHost, "127.0.0.1")
	assert.Equal(t, forward.LocalPort, 2222)
	assert.Equal(t, forward.RemotePort, 22)
}

func TestStartSSMPortForwardDryRunNormalizesLocalhost(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
	})

	forward, err := StartSSMPortForward(context.Background(), SSMPortForwardRequest{
		Target:    "i-0123456789abcdef0",
		LocalHost: "localhost",
	})

	assert.NilError(t, err)
	assert.Equal(t, forward.LocalHost, "127.0.0.1")
}

func TestStartSSMPortForwardRejectsMissingTarget(t *testing.T) {
	_, err := StartSSMPortForward(context.Background(), SSMPortForwardRequest{
		LocalPort: 2222,
	})

	assert.ErrorContains(t, err, "ssm target is required")
}

func TestStartSSMPortForwardRejectsUnsupportedLocalHost(t *testing.T) {
	_, err := StartSSMPortForward(context.Background(), SSMPortForwardRequest{
		Target:    "i-0123456789abcdef0",
		LocalHost: "0.0.0.0",
		LocalPort: 2222,
	})

	assert.ErrorContains(t, err, "local host must be 127.0.0.1")
}

func TestEnsureLocalPortAvailableRejectsOccupiedPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)
	defer listener.Close()

	port := listener.Addr().(*net.TCPAddr).Port
	err = ensureLocalPortAvailable("127.0.0.1", port)

	assert.ErrorContains(t, err, "is not available")
}

func TestWaitForSSMForwardReadyRequiresReadinessMarker(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)
	defer listener.Close()

	waitCh := make(chan error)
	port := listener.Addr().(*net.TCPAddr).Port
	err = waitForSSMForwardReady("127.0.0.1", port, 8080, waitCh, &ssmCommandOutput{}, 20*time.Millisecond)

	assert.ErrorContains(t, err, "report readiness")
}

func TestWaitForSSMForwardReadyAcceptsMarkerAndReachableService(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)
	defer listener.Close()

	output := &ssmCommandOutput{}
	_, err = output.Write([]byte("Waiting for connections...\n"))
	assert.NilError(t, err)
	waitCh := make(chan error)
	port := listener.Addr().(*net.TCPAddr).Port
	err = waitForSSMForwardReady("127.0.0.1", port, 8080, waitCh, output, time.Second)

	assert.NilError(t, err)
}

func TestSSMRestartDelayBacksOffAndCaps(t *testing.T) {
	assert.Equal(t, ssmRestartDelay(0), 2*time.Second)
	assert.Equal(t, ssmRestartDelay(1), 2*time.Second)
	assert.Equal(t, ssmRestartDelay(2), 4*time.Second)
	assert.Equal(t, ssmRestartDelay(5), 30*time.Second)
	assert.Equal(t, ssmRestartDelay(20), 30*time.Second)
}
