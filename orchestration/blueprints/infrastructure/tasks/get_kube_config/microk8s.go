// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_kube_config

import (
	"bytes"
	"fmt"
	"os"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

func (t Task) validateMicrok8sOptions(conf tasks.WorkflowConfig) {
	if conf.SSH.IPAddress == "" {
		log.Suggestion("IP Address required when using microk8s deploy mode", &conf, &conf.SSH.IPAddress, "<127.0.0.1>")
	}
	if conf.SSH.Password == "" && conf.SSH.SSHKeyPath == "" {
		log.Suggestion("Either SSH Password or SSH PrivateKey is required", &conf, &conf.SSH.Password, "<horde>")
		log.Suggestion("Either SSH Password or SSH PrivateKey is required", &conf, &conf.SSH.SSHKeyPath, "<~/.ssh/id_rsa>")
	}
}

func (t Task) makeMicrok8sKubeConfig() error {
	client, err := ssh.Connect(t.clients.SSH)
	if err != nil {
		return fmt.Errorf("failed to establish ssh connection: %w", err)
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		log.Notice("Failed: Get MicroK8s kubeconfig")
		return fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	b := bytes.NewBuffer(make([]byte, 0))
	session.Stdout = b
	err = session.Run("sudo microk8s config")
	if err != nil {
		log.Notice("Failed: Get MicroK8s kubeconfig")
		return fmt.Errorf("failed to get microk8s config: %w", err)
	}

	err = os.WriteFile(t.conf.OutputKubeConfigPath, b.Bytes(), 0600)
	if err != nil {
		log.Notice("Failed: Write MicroK8s kubeconfig")
		return fmt.Errorf("failed to write microk8s config file: %w", err)
	}
	log.Notice("OK: Saved MicroK8s kubeconfig")
	return nil
}
