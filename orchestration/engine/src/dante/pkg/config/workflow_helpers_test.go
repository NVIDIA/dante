// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import "github.com/nvidia/dante/src/dante/tasks"

func workflowTaskNames(invocations []tasks.TaskInvocation) []string {
	names := make([]string, 0, len(invocations))
	for _, invocation := range invocations {
		names = append(names, invocation.Name)
	}
	return names
}
