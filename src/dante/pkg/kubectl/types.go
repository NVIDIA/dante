// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"fmt"
	"strconv"
	"strings"
)

// Node represents a Kubernetes node.
// TODO acwrenn: This is actually insane - but I can't find a better way in the short term.
// It will be easy to fix later - but if this method continues, the effort will be outsized :)
type Node struct {
	Metadata Metadata `json:"metadata"`
	Status   Status   `json:"status"`
}

type GenericResource struct {
	Metadata Metadata `json:"metadata"`
}

type Metadata struct {
	Labels map[string]string `json:"labels"`
	Name   string            `json:"name"`
}

type Status struct {
	Capacity    Capacity          `json:"capacity"`
	Allocatable map[string]string `json:"allocatable"`
}

type Capacity struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}

// ParseCPU converts Kubernetes CPU resource string to integer cores
// Examples: "2" -> 2, "2000m" -> 2, "500m" -> 0 (rounded down)
func (c Capacity) ParseCPU() (int, error) {
	cpuStr := strings.TrimSpace(c.CPU)
	if cpuStr == "" {
		return 0, fmt.Errorf("cpu string is empty")
	}
	if strings.HasSuffix(cpuStr, "m") {
		// Handle millicores (e.g., "2000m" = 2 cores)
		milliStr := strings.TrimSuffix(cpuStr, "m")
		milli, err := strconv.Atoi(milliStr)
		if err != nil {
			return 0, fmt.Errorf("invalid millicores format %q: %w", cpuStr, err)
		}
		return milli / 1000, nil
	}
	// Handle whole cores (e.g., "2" = 2 cores)
	cores, err := strconv.Atoi(cpuStr)
	if err != nil {
		return 0, fmt.Errorf("invalid CPU format %q: %w", cpuStr, err)
	}
	return cores, nil
}

// ParseMemoryGiB converts Kubernetes memory resource string to integer GiB
// Examples: "16Gi" -> 16, "16384Mi" -> 16, raw bytes are converted to GiB
func (c Capacity) ParseMemoryGiB() (int, error) {
	memStr := strings.TrimSpace(c.Memory)
	if memStr == "" {
		return 0, fmt.Errorf("memory string is empty")
	}

	if strings.HasSuffix(memStr, "Gi") {
		// Handle gigabytes (e.g., "16Gi" = 16 GB)
		giStr := strings.TrimSuffix(memStr, "Gi")
		gi, err := strconv.Atoi(giStr)
		if err != nil {
			return 0, fmt.Errorf("invalid GiB format %q: %w", memStr, err)
		}
		return gi, nil
	}

	if strings.HasSuffix(memStr, "Mi") {
		// Handle megabytes (e.g., "16384Mi" = 16 GB)
		miStr := strings.TrimSuffix(memStr, "Mi")
		mi, err := strconv.Atoi(miStr)
		if err != nil {
			return 0, fmt.Errorf("invalid Mi format %q: %w", memStr, err)
		}
		return mi / 1024, nil
	}

	if strings.HasSuffix(memStr, "Ki") {
		// Handle kilobytes (e.g., "16777216Ki" = 16 GB)
		kiStr := strings.TrimSuffix(memStr, "Ki")
		ki, err := strconv.Atoi(kiStr)
		if err != nil {
			return 0, fmt.Errorf("invalid Ki format %q: %w", memStr, err)
		}
		return ki / (1024 * 1024), nil
	}

	// Handle raw bytes (e.g., "17179869184" = 16 GB)
	bytes, err := strconv.ParseInt(memStr, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid memory format %q: %w", memStr, err)
	}
	return int(bytes / (1024 * 1024 * 1024)), nil
}
