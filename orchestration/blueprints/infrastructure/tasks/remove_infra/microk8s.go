// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package remove_infra

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

func (t Task) removeMicroK8s(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {

	client, err := ssh.Connect(t.clients.SSH)
	if err != nil {
		return r, fmt.Errorf("failed to connect to remote instance: %w", err)
	}
	defer client.Close()

	// Disable MicroK8s addons

	if err := disableAddons(client); err != nil {
		log.Notice("Failed: Disable MicroK8s addons")
		return r, fmt.Errorf("failed to disable MicroK8s addons: %w", err)
	}
	log.Notice("OK: Disable MicroK8s addons")

	return r, nil
}

func disableAddons(client ssh.Client) error {
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	// Command to disable addons
	disableAddonsCmd := `
		sudo microk8s disable nvidia
		sudo microk8s disable metallb
		sudo microk8s disable ingress
		sudo microk8s status --wait-ready
	`

	err = session.Run(disableAddonsCmd)
	if err != nil {
		return fmt.Errorf("failed to disable MicroK8s addons: %w", err)
	}

	return nil
}
