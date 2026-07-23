// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_k8s

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

func (t Task) destroyMicrok8s(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	log.Info("Destroying microk8s cluster...")

	// Connect to the remote instance
	log.Notice("Connecting to remote instance...")
	client, err := ssh.Connect(t.clients.SSH)
	if err != nil {
		log.Notice("Failed: Connect to remote instance")
		return r, fmt.Errorf("failed to connect to remote instance: %w", err)
	}
	defer client.Close()
	log.Notice("OK: Connected to remote instance")

	// Reset microk8s cluster
	log.Notice("Resetting microk8s cluster...")
	session, err := client.NewSession()
	if err != nil {
		log.Notice("Failed: Create SSH session for microk8s reset")
		return r, fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	err = session.Run("sudo microk8s reset --destroy-storage")
	if err != nil {
		log.Warn(fmt.Sprintf("Failed to reset microk8s cluster (continuing anyway): %v", err))
	} else {
		log.Notice("OK: Reset microk8s cluster")
	}

	// Uninstall microk8s snap
	log.Notice("Uninstalling microk8s snap...")
	session, err = client.NewSession()
	if err != nil {
		log.Notice("Failed: Create SSH session for snap removal")
		return r, fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	err = session.Run("sudo snap remove microk8s --purge")
	if err != nil {
		log.Notice("Failed: Uninstall microk8s snap")
		return r, fmt.Errorf("failed to uninstall microk8s snap: %w", err)
	}
	log.Notice("OK: Uninstalled microk8s snap")

	log.Info("Successfully destroyed microk8s cluster")
	return r, nil
}
