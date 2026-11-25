// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import "fmt"

func (c client) GetNamespaceEvents(namespace string) ([]byte, error) {
	args := []string{"get", "events", "-o", "yaml"}
	args = addNamespaceFilter(args, namespace)

	stdout, stderr, err := c.Exec(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to get namespace events: %w\nstderr: %s", err, stderr)
	}
	return stdout, nil
}

func (c client) GetPodSpec(namespace, podName string) ([]byte, error) {
	args := []string{"get", "pod", podName, "-o", "yaml", "-n", namespace}

	stdout, stderr, err := c.Exec(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to get pod spec: %w\nstderr: %s", err, stderr)
	}
	return stdout, nil
}
