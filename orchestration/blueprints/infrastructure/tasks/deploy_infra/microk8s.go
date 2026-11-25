// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_infra

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

func (t Task) setupMicroK8s(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {

	client, err := ssh.Connect(t.clients.SSH)
	if err != nil {
		return r, fmt.Errorf("failed to connect to remote instance: %w", err)
	}
	defer client.Close()

	// Enable required MicroK8s addons
	if err := t.enableRequiredAddons(client); err != nil {
		log.Notice("Failed: Enable MicroK8s addons")
		return r, fmt.Errorf("failed to enable MicroK8s addons: %w", err)
	}
	log.Notice("OK: MicroK8s addons enabled")

	// Delegate to deploy-gpu-operator task to ensure GPU Operator is installed as part of setup-infra
	r, err = t.deployGPUOperator(r)
	if err != nil {
		return r, err
	}
	return r, nil
}

func (t Task) enableRequiredAddons(client ssh.Client) error {
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	// Command to enable required addons
	enableAddonsCmd := fmt.Sprintf(`
		sudo microk8s enable nvidia
		sudo microk8s enable metallb:%s/32
		sudo microk8s enable ingress
		sudo microk8s status --wait-ready
	`, t.clients.SSH.IPAddress)

	err = session.Run(enableAddonsCmd)
	if err != nil {
		return fmt.Errorf("failed to enable MicroK8s addons: %w", err)
	}

	return nil
}
