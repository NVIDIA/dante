// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	types "github.com/nvidia/dante/src/dante/pkg/ssh/types"
	"gotest.tools/v3/assert"
)

func TestFallbackKeyAuthCandidatesPreferConfiguredKeyThenWorkspaceKeys(t *testing.T) {
	tmpDir := t.TempDir()
	configuredKey := filepath.Join(tmpDir, "configured_id_ed25519")
	err := os.WriteFile(configuredKey, []byte("configured"), 0o600)
	assert.NilError(t, err)

	keyDir := filepath.Join(tmpDir, ".dante", "ssh")
	err = os.MkdirAll(keyDir, 0o755)
	assert.NilError(t, err)
	err = os.WriteFile(filepath.Join(keyDir, "nemoclaw-spark_id_ed25519"), []byte("private"), 0o600)
	assert.NilError(t, err)
	err = os.WriteFile(filepath.Join(keyDir, "nemoclaw-spark_id_ed25519.pub"), []byte("public"), 0o644)
	assert.NilError(t, err)

	candidates := fallbackKeyAuthCandidates(types.Config{
		IPAddress:  "host",
		User:       "ubuntu",
		Password:   "password",
		SSHKeyPath: configuredKey,
	}, tmpDir)

	assert.Equal(t, len(candidates), 2)
	assert.Equal(t, candidates[0].keyPath, configuredKey)
	assert.Equal(t, candidates[0].config.Password, "")
	assert.Equal(t, candidates[1].keyPath, filepath.Join(keyDir, "nemoclaw-spark_id_ed25519"))
	assert.Equal(t, candidates[1].config.Password, "")
}

func TestWorkspacePrivateKeyPathsExpandsEnvironmentVariables(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("DANTE_TEST_WORKSPACE", tmpDir)

	keyDir := filepath.Join(tmpDir, ".dante", "ssh")
	err := os.MkdirAll(keyDir, 0o755)
	assert.NilError(t, err)
	workspaceKey := filepath.Join(keyDir, "nemoclaw-spark_id_ed25519")
	err = os.WriteFile(workspaceKey, []byte("private"), 0o600)
	assert.NilError(t, err)

	paths := workspacePrivateKeyPaths("$DANTE_TEST_WORKSPACE")

	assert.DeepEqual(t, paths, []string{workspaceKey})
}

func TestWorkspacePrivateKeyPathsExpandsTilde(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)

	workspaceDir := filepath.Join(homeDir, "nemoclaw_workspace")
	keyDir := filepath.Join(workspaceDir, ".dante", "ssh")
	err := os.MkdirAll(keyDir, 0o755)
	assert.NilError(t, err)
	workspaceKey := filepath.Join(keyDir, "nemoclaw-spark_id_ed25519")
	err = os.WriteFile(workspaceKey, []byte("private"), 0o600)
	assert.NilError(t, err)

	paths := workspacePrivateKeyPaths("~/nemoclaw_workspace")

	assert.DeepEqual(t, paths, []string{workspaceKey})
}

func TestConnectWithFallbackFallsBackToPasswordAfterWorkspaceKeyFailure(t *testing.T) {
	originalConnect := connectWithFallback
	defer func() {
		connectWithFallback = originalConnect
	}()

	tmpDir := t.TempDir()
	keyDir := filepath.Join(tmpDir, ".dante", "ssh")
	err := os.MkdirAll(keyDir, 0o755)
	assert.NilError(t, err)
	workspaceKey := filepath.Join(keyDir, "nemoclaw-spark_id_ed25519")
	err = os.WriteFile(workspaceKey, []byte("private"), 0o600)
	assert.NilError(t, err)

	var calls []types.Config
	connectWithFallback = func(conf types.Config) (Client, error) {
		calls = append(calls, conf)
		if conf.SSHKeyPath != "" {
			return nil, errors.New("key rejected")
		}
		return nil, nil
	}

	result, err := ConnectWithFallback(ConnectWithFallbackRequest{
		Base: types.Config{
			Password: "password",
		},
		IPAddress:    "host",
		User:         "ubuntu",
		WorkspaceDir: tmpDir,
	})

	assert.NilError(t, err)
	assert.Equal(t, result.Method, "password")
	assert.Equal(t, len(calls), 2)
	assert.Equal(t, calls[0].SSHKeyPath, workspaceKey)
	assert.Equal(t, calls[0].Password, "")
	assert.Equal(t, calls[1].SSHKeyPath, "")
	assert.Equal(t, calls[1].Password, "password")
}

func TestConnectWithFallbackUsesWorkspaceKeyWithoutPasswordFallback(t *testing.T) {
	originalConnect := connectWithFallback
	defer func() {
		connectWithFallback = originalConnect
	}()

	tmpDir := t.TempDir()
	keyDir := filepath.Join(tmpDir, ".dante", "ssh")
	err := os.MkdirAll(keyDir, 0o755)
	assert.NilError(t, err)
	workspaceKey := filepath.Join(keyDir, "nemoclaw-spark_id_ed25519")
	err = os.WriteFile(workspaceKey, []byte("private"), 0o600)
	assert.NilError(t, err)

	var calls []types.Config
	connectWithFallback = func(conf types.Config) (Client, error) {
		calls = append(calls, conf)
		return nil, nil
	}

	result, err := ConnectWithFallback(ConnectWithFallbackRequest{
		Base:         types.Config{},
		IPAddress:    "host",
		User:         "ubuntu",
		WorkspaceDir: tmpDir,
	})

	assert.NilError(t, err)
	assert.Equal(t, result.Method, "workspace-key")
	assert.Equal(t, result.KeyPath, workspaceKey)
	assert.Equal(t, len(calls), 1)
	assert.Equal(t, calls[0].SSHKeyPath, workspaceKey)
	assert.Equal(t, calls[0].Password, "")
}

func TestConnectWithFallbackWithoutKeyOrPasswordReturnsAuthError(t *testing.T) {
	_, err := ConnectWithFallback(ConnectWithFallbackRequest{
		Base:      types.Config{},
		IPAddress: "host",
		User:      "ubuntu",
	})

	assert.ErrorContains(t, err, "password: not configured")
}
