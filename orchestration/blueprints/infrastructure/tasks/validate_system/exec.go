// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_system

import (
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/validate_system/types"
)

func (t Task) checkExec(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	namespace := t.config.Exec.Namespace
	pod := t.config.Exec.PodName
	if namespace == "" || pod == "" {
		log.Warn("Skipping exec system check - validate-system.exec.namespace and validate-system.exec.pod_name are required")
		return r, nil
	}

	kube, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	containers, err := kube.GetPodContainers(namespace, pod)
	if err != nil {
		return r, fmt.Errorf("failed to get containers within the Kit pod: %w", err)
	}
	var container string
	for _, c := range containers {
		if strings.HasPrefix(c.Name, "kit-app") { // Assumes that the Kit container starts with `kit-app`
			container = c.Name
			break
		}
	}
	if container == "" {
		return r, fmt.Errorf("cannot find the Kit container within the Kit pod")
	}

	gpuInfo, err := t.getGPUInfo(kube, namespace, pod, container)
	if err != nil {
		return r, fmt.Errorf("GPU info check failed: %w", err)
	} else {
		r.ValidateSystem.GPUInfo = gpuInfo
	}
	cpuInfo, err := t.getCPUInfo(kube, namespace, pod, container)
	if err != nil {
		return r, fmt.Errorf("CPU info check failed: %w", err)
	} else {
		r.ValidateSystem.CPUInfo = cpuInfo
	}
	memoryInfo, err := t.getMemoryInfo(kube, namespace, pod, container)
	if err != nil {
		return r, fmt.Errorf("memory info check failed: %w", err)
	} else {
		r.ValidateSystem.MemoryInfo = memoryInfo
	}

	return r, nil
}

func (t Task) getGPUInfo(kube kubectl.Client, namespace string, pod string, container string) (types.GPUInfo, error) {
	cmd := `"nvidia-smi -q -x"`
	stdout, stderr, err := kube.Exec("exec", "-n", namespace, pod, "-c", container, "--", "bash", "-c", cmd)
	// Output of this command is a few hundred lines long, so not logging it for brevity
	// log.Debug(fmt.Sprintf("Output of command '%s': %s", cmd, string(stdout)))
	var gpuInfo types.GPUInfo
	if string(stderr) != "" {
		return gpuInfo, fmt.Errorf("error during execution of the command '%s': %s", cmd, string(stderr))
	}
	if err != nil {
		return gpuInfo, fmt.Errorf("failed to execute the command '%s': %w", cmd, err)
	}
	// Parse the output
	err = xml.Unmarshal(stdout, &gpuInfo)
	if err != nil {
		return gpuInfo, fmt.Errorf("failed to parse the output of '%s': %w", cmd, err)
	}

	log.Info(fmt.Sprintf("NVIDIA GPU driver version: %s", gpuInfo.DriverVersion))
	log.Info(fmt.Sprintf("NVIDIA CUDA version: %s", gpuInfo.CUDAVersion))
	for _, gpu := range gpuInfo.GPUs {
		log.Info(fmt.Sprintf("GPU: %s, Total Mem: %s, Used Mem: %s", gpu.Model, gpu.VRAM.Total, gpu.VRAM.Used))
	}
	t.checkDriverVersion(gpuInfo.DriverVersion)

	return gpuInfo, nil
}

func (t Task) getCPUInfo(kube kubectl.Client, namespace string, pod string, container string) (types.CPUInfo, error) {
	cmd := `"lscpu"`
	stdout, stderr, err := kube.Exec("exec", "-n", namespace, pod, "-c", container, "--", "bash", "-c", cmd)
	log.Debug(fmt.Sprintf("Output of command '%s': %s", cmd, string(stdout)))
	var cpuInfo types.CPUInfo
	if string(stderr) != "" {
		return cpuInfo, fmt.Errorf("error during execution of the command '%s': %s", cmd, string(stderr))
	}
	if err != nil {
		return cpuInfo, fmt.Errorf("failed to execute the command '%s': %w", cmd, err)
	}
	// Parse the output
	lines := strings.Split(string(stdout), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if strings.Contains(line, "Model name") && len(fields) >= 3 {
			cpuInfo.Model = strings.Join(fields[2:], " ")
			log.Info(fmt.Sprintf("CPU Model: %s", cpuInfo.Model))
		}
		if strings.Contains(line, "Architecture") && len(fields) == 2 {
			cpuInfo.Architecture = fields[1]
			log.Info(fmt.Sprintf("CPU Architecture: %s", cpuInfo.Architecture))
		}
		if strings.Contains(line, "Virtualization") && len(fields) == 2 {
			cpuInfo.Virtualization = fields[1]
			log.Info(fmt.Sprintf("CPU Virtualization: %s", cpuInfo.Virtualization))
		}
		if strings.Contains(line, "CPU(s)") && len(fields) == 2 {
			cpuInfo.NumCores = fields[1]
			log.Info(fmt.Sprintf("Number of cores: %s", cpuInfo.NumCores))
		}
		if strings.Contains(line, "CPU max MHz") && len(fields) == 2 {
			cpuInfo.MaxFrequencyMHz = fields[1]
			log.Info(fmt.Sprintf("CPU max MHz: %s", cpuInfo.MaxFrequencyMHz))
		}
		if strings.Contains(line, "CPU min MHz") && len(fields) == 2 {
			cpuInfo.MinFrequencyMHz = fields[1]
			log.Info(fmt.Sprintf("CPU min MHz: %s", cpuInfo.MinFrequencyMHz))
		}
	}
	return cpuInfo, nil
}

func (t Task) getMemoryInfo(kube kubectl.Client, namespace string, pod string, container string) (types.MemoryInfo, error) {
	cmd := `"free -h"`
	stdout, stderr, err := kube.Exec("exec", "-n", namespace, pod, "-c", container, "--", "bash", "-c", cmd)
	log.Debug(fmt.Sprintf("Output of command '%s': %s", cmd, string(stdout)))
	var memoryInfo types.MemoryInfo
	if string(stderr) != "" {
		return memoryInfo, fmt.Errorf("error during execution of the command '%s': %s", cmd, string(stderr))
	}
	if err != nil {
		return memoryInfo, fmt.Errorf("failed to execute the command '%s': %w", cmd, err)
	}
	// Parse the output
	lines := strings.Split(string(stdout), "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "Mem:") {
			fields := strings.Fields(line)
			if len(fields) >= 4 {
				memoryInfo.Total = fields[1]
				memoryInfo.Used = fields[2]
				memoryInfo.Free = fields[3]
				log.Info(fmt.Sprintf("Total Memory: %s", memoryInfo.Total))
				log.Info(fmt.Sprintf("Used Memory: %s", memoryInfo.Used))
				log.Info(fmt.Sprintf("Free Memory: %s", memoryInfo.Free))
				return memoryInfo, nil
			}
			break
		}
	}
	return memoryInfo, fmt.Errorf("failed to parse memory info")
}
