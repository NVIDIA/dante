// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

var (
	defaultDeployWorkflow = []string{
		"validate-artifact-repos",
		"quota-check",
		"deploy-k8s",
		"validate-k8s",
		"setup-infra",
		"validate-application",
		"test-streaming-network",
		"get-kube-logs",
		"validate-system",
	}
)

/*
 * Initial versions of dante had a workflow called "deploy" with a predefined set of tasks.
 * For backwards compatibility, if a user runs "dante deploy" and doesn't have a workflow named "deploy"
 * in their dante.yaml, we will inject the original deploy workflow into the config.
 */
func injectDeployForBackwardsCompatibility(c tasks.WorkflowConfig) tasks.WorkflowConfig {
	_, ok := c.Workflows["deploy"]
	if ok {
		return c
	}

	// Warn users about default workflow deprecation
	log.Warn("⚠️  WARNING: Default 'deploy' workflow is DEPRECATED and will be removed in a future version!")
	log.Warn("")
	log.Warn("Please add the following to your dante.yaml to preserve current behavior:")
	log.Warn("")
	log.Warn("workflows:")
	log.Warn("  deploy:")
	for _, t := range defaultDeployWorkflow {
		log.Warn("    - name: " + t)
	}
	log.Warn("")
	log.Warn("Sleeping for 60 seconds before continuing...")
	log.Warn("")
	time.Sleep(60 * time.Second)

	l := make([]tasks.TaskInvocation, 0, len(defaultDeployWorkflow))
	for _, t := range defaultDeployWorkflow {
		l = append(l, tasks.TaskInvocation{
			Name: t,
		})
	}
	c.Workflows["deploy"] = l
	return c
}
