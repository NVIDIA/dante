// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package connection centralizes SSH connection handling for NICo tasks.
package connection

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	ssh_types "github.com/nvidia/dante/src/dante/pkg/ssh/types"
)

// Connect opens the workspace-configured SSH connection used by one NICo task.
// In dry-run mode the returned client is nil and remains valid for calls
// through dry-run-aware pkg clients.
func Connect(conf ssh_types.Config, workspaceDir, taskName string) (dante_ssh.Client, func(), error) {
	result, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base:         conf,
		WorkspaceDir: workspaceDir,
	})
	if err != nil {
		return nil, func() {}, fmt.Errorf("%s failed to connect to the NICo host over SSH: %w", taskName, err)
	}
	if err := dante_ssh.RequireClient(result.Client); err != nil {
		return nil, func() {}, fmt.Errorf("%s failed to connect to the NICo host over SSH: %w", taskName, err)
	}
	if result.KeyPath != "" {
		log.Debug("NICo SSH auth selected", "task", taskName, "method", result.Method, "key_path", result.KeyPath, "host", conf.IPAddress, "user", conf.User)
	} else {
		log.Debug("NICo SSH auth selected", "task", taskName, "method", result.Method, "host", conf.IPAddress, "user", conf.User)
	}
	return result.Client, func() { dante_ssh.CloseClient(result.Client) }, nil
}
