// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nico_remote centralizes SSH connection handling for NICo tasks.
package nico_remote

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

// Connect opens the workspace-configured SSH connection used by one NICo task.
// In dry-run mode the returned client is nil and remains valid for calls
// through dry-run-aware pkg clients.
func Connect(conf tasks.WorkflowConfig, taskName string) (dante_ssh.Client, func(), error) {
	result, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base:         conf.SSH,
		WorkspaceDir: conf.Global.WorkspaceDir,
	})
	if err != nil {
		return nil, func() {}, fmt.Errorf("%s failed to connect to the NICo host over SSH: %w", taskName, err)
	}
	if err := dante_ssh.RequireClient(result.Client); err != nil {
		return nil, func() {}, fmt.Errorf("%s failed to connect to the NICo host over SSH: %w", taskName, err)
	}
	if result.KeyPath != "" {
		log.Debug("NICo SSH auth selected", "task", taskName, "method", result.Method, "key_path", result.KeyPath, "host", conf.SSH.IPAddress, "user", conf.SSH.User)
	} else {
		log.Debug("NICo SSH auth selected", "task", taskName, "method", result.Method, "host", conf.SSH.IPAddress, "user", conf.SSH.User)
	}
	return result.Client, func() { dante_ssh.CloseClient(result.Client) }, nil
}
