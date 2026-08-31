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

func TestNormalizeLocalForwardRequestAddsRetryDefaults(t *testing.T) {
	req := normalizeLocalForwardRequest(LocalForwardRequest{
		LocalPort:  49123,
		RemotePort: 18789,
	})

	assert.Equal(t, req.RemoteDialAttempts, 5)
	assert.Equal(t, req.RemoteDialDelay, 250*time.Millisecond)
}
