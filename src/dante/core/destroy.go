// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

var (
	defaultDestroyWorkflow = []string{
		"get-kube-config",
		"remove-infra",
		"destroy-k8s",
	}
)

/*
 * Initial versions of dante had a workflow called "destroy" with a predefined set of tasks.
 * For backwards compatibility, if a user runs "dante destroy" and doesn't have a workflow named "destroy"
 * in their dante.yaml, we will inject the original destroy workflow into the config.
 */
func injectDestroyForBackwardsCompatibility(c tasks.WorkflowConfig) tasks.WorkflowConfig {
	_, ok := c.Workflows["destroy"]
	if ok {
		return c
	}

	// Warn users about default workflow deprecation
	log.Warn("⚠️  WARNING: Default 'destroy' workflow is DEPRECATED and will be removed in a future version!")
	log.Warn("")
	log.Warn("Please add the following to your dante.yaml to preserve current behavior:")
	log.Warn("")
	log.Warn("workflows:")
	log.Warn("  destroy:")
	for _, t := range defaultDestroyWorkflow {
		log.Warn("    - name: " + t)
	}
	log.Warn("")
	log.Warn("Sleeping for 60 seconds before continuing...")
	log.Warn("")
	time.Sleep(60 * time.Second)

	l := make([]tasks.TaskInvocation, 0, len(defaultDestroyWorkflow))
	for _, t := range defaultDestroyWorkflow {
		l = append(l, tasks.TaskInvocation{
			Name: t,
		})
	}
	c.Workflows["destroy"] = l
	return c
}
