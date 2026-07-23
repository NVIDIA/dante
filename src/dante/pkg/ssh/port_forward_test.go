// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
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

func TestNormalizeLocalForwardRequestAddsRetryDefaults(t *testing.T) {
	req := normalizeLocalForwardRequest(LocalForwardRequest{
		LocalPort:  49123,
		RemotePort: 18789,
	})

	assert.Equal(t, req.RemoteDialAttempts, 5)
	assert.Equal(t, req.RemoteDialDelay, 250*time.Millisecond)
	assert.Equal(t, req.ReconnectInitialDelay, 2*time.Second)
	assert.Equal(t, req.ReconnectMaxDelay, 30*time.Second)
}

func TestLocalForwardReconnectDelayBacksOffAndCaps(t *testing.T) {
	req := normalizeLocalForwardRequest(LocalForwardRequest{
		LocalPort:  49123,
		RemotePort: 18789,
	})

	assert.Equal(t, localForwardReconnectDelay(0, req), 2*time.Second)
	assert.Equal(t, localForwardReconnectDelay(2, req), 4*time.Second)
	assert.Equal(t, localForwardReconnectDelay(5, req), 30*time.Second)
	assert.Equal(t, localForwardReconnectDelay(20, req), 30*time.Second)
}
