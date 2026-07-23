// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_kube_config

import (
	"bytes"
	"fmt"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

func (t Task) validateEKSOptions(conf tasks.WorkflowConfig) {
	if !*conf.AWS.AllowEnvCredentials {
		if conf.AWS.Region == "" {
			log.Suggestion("A region is required when deploying to EKS", &conf, &conf.AWS.Region, "<us-west-2, us-east-1>")
		}
		if conf.AWS.AccessKeyID == "" {
			log.Suggestion("AWS Access Key is required for this workflow", &conf, &conf.AWS.AccessKeyID, "<AAAAAAA>")
		}
		if conf.AWS.SecretAccessKey == "" {
			log.Suggestion("AWS Secret Key is required for this workflow", &conf, &conf.AWS.SecretAccessKey, "<BBBBBBB>")
		}
	}
}

func (t Task) clusterExistsEKS() (bool, error) {
	log.Notice(fmt.Sprintf("Checking if EKS cluster exists: %s", t.conf.ClusterName))

	cmd := dante_exec.Command("aws", "--region", t.clients.AWS.Region, "eks", "describe-cluster", "--name", t.conf.ClusterName)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		stderrStr := stderr.String()
		// Check if the error is because the cluster doesn't exist
		if strings.Contains(stderrStr, "ResourceNotFoundException") || strings.Contains(stderrStr, "No cluster found") {
			log.Notice(fmt.Sprintf("EKS cluster does not exist: %s", t.conf.ClusterName))
			return false, nil
		}
		// Other errors should be returned
		return false, fmt.Errorf("failed to check if EKS cluster exists: %w, stderr: %s", err, stderrStr)
	}

	log.Notice(fmt.Sprintf("EKS cluster exists: %s", t.conf.ClusterName))
	return true, nil
}

func (t Task) makeEKSKubeConfig() error {
	log.Notice(fmt.Sprintf("Ensuring kube config is present at: %s", t.conf.OutputKubeConfigPath))
	kcCmd := dante_exec.Command("aws", "--region", t.clients.AWS.Region, "eks", "update-kubeconfig", "--name", t.conf.ClusterName, "--kubeconfig", t.conf.OutputKubeConfigPath)

	kcCmd.Stdout = log.StdoutStream()
	kcCmd.Stderr = log.StderrStream()

	err := kcCmd.Run()
	if err != nil {
		return fmt.Errorf("failed to get kube config from aws: %w", err)
	}
	return nil
}
