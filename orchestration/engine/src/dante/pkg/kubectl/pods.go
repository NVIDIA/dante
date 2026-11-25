// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

type PodMetadata struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Labels    map[string]string `json:"labels"`
}

type PodSpec struct {
	Containers []Container `json:"containers"`
	NodeName   string      `json:"nodeName"`
}

type Pod struct {
	Metadata PodMetadata `json:"metadata"`
	Spec     PodSpec     `json:"spec"`
}

type Container struct {
	Name string `json:"name"`
}

func (c client) ListPods(namespace string) ([]Pod, error) {
	args := []string{"get", "pods", "-o", "json"}
	args = addNamespaceFilter(args, namespace)

	stdout, stderr, err := c.Exec(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list pods: %w\nstderr: %s", err, stderr)
	}
	return parsePodsList(stdout)
}

func (c client) ListPodsByLabel(namespace, labelSelector string) ([]Pod, error) {
	args := []string{"get", "pods", "-l", labelSelector, "-o", "json"}
	args = addNamespaceFilter(args, namespace)

	stdout, stderr, err := c.Exec(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list pods by label: %w\nstderr: %s", err, stderr)
	}

	return parsePodsList(stdout)
}

func (c client) ListPodsByPattern(namespace, pattern string) ([]Pod, error) {
	args := []string{"get", "pods", "-o", "json"}
	args = addNamespaceFilter(args, namespace)
	stdout, stderr, err := c.Exec(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list pods: %w\nstderr: %s", err, stderr)
	}

	pods, err := parsePodsList(stdout)
	if err != nil {
		return nil, err
	}
	return filterPodsByPattern(pods, pattern)
}

func filterPodsByPattern(pods []Pod, pattern string) ([]Pod, error) {
	matchedPods := make([]Pod, 0, len(pods))
	for _, pod := range pods {
		matched, err := filepath.Match(pattern, pod.Metadata.Name)
		if err != nil {
			return nil, fmt.Errorf("invalid pod name pattern: %w", err)
		}
		if matched {
			matchedPods = append(matchedPods, pod)
		}
	}
	return matchedPods, nil
}

type podList struct {
	Items []Pod `json:"items"`
}

func parsePodsList(r []byte) ([]Pod, error) {
	r = bytes.TrimSpace(r)
	if len(r) == 0 {
		return nil, fmt.Errorf("empty data passed")
	}
	pods := podList{}
	if err := json.Unmarshal(r, &pods); err != nil {
		return nil, fmt.Errorf("failed to parse pod info: %w", err)
	}
	return pods.Items, nil
}

func parsePod(r []byte) (Pod, error) {
	r = bytes.TrimSpace(r)
	if len(r) == 0 {
		return Pod{}, fmt.Errorf("empty data passed")
	}
	pod := Pod{}
	if err := json.Unmarshal(r, &pod); err != nil {
		return Pod{}, fmt.Errorf("failed to parse pod info: %w", err)
	}
	return pod, nil
}

func (c client) GetPodContainers(namespace, podName string) ([]Container, error) {
	// For container names we still need JSON output to get the container details
	args := []string{"get", "pod", podName, "-o", "json", "-n", namespace}

	stdout, stderr, err := c.Exec(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to get pod info: %w\nstderr: %s", err, stderr)
	}

	pod, err := parsePod(stdout)
	if err != nil {
		return nil, err
	}

	return pod.Spec.Containers, nil
}

func (c client) GetPodStatus(namespace, podName string) (string, error) {
	stdout, stderr, err := c.Exec("describe", "pod", podName, "-n", namespace)
	if err != nil {
		return "", fmt.Errorf("failed to describe pod: %w\nstderr: %s", err, stderr)
	}

	lines := strings.Split(string(stdout), "\n")
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "Status:") {
			parts := strings.Split(line, ":")
			if len(parts) >= 2 {
				return strings.TrimSpace(parts[1]), nil
			}
		}
	}

	return "", fmt.Errorf("could not find status in pod description")
}

func addNamespaceFilter(args []string, namespace string) []string {
	if namespace != "" {
		args = append(args, "-n", namespace)
	} else {
		args = append(args, "-A")
	}
	return args
}
