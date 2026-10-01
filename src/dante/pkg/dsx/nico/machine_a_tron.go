// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

const (
	machineATronRelease   = "nico-machine-a-tron"
	machineATronNamespace = "nico-mat"
)

// AddMachineATronInstances runs NICo's authoritative, idempotent
// machine-a-tron setup path. The upstream installer owns cluster preparation,
// deployment, and bounded end-to-end verification.
func (c Client) AddMachineATronInstances(req MachineATronRequest) (MachineATronResult, error) {
	req.SourcePath = strings.TrimSpace(req.SourcePath)
	req.ImageRegistry = strings.TrimSpace(req.ImageRegistry)
	req.ImageTag = strings.TrimSpace(req.ImageTag)
	if req.SourcePath == "" {
		return MachineATronResult{}, fmt.Errorf("NICo source path is required")
	}
	if req.Instances <= 0 {
		return MachineATronResult{}, fmt.Errorf("machine-a-tron instances must be greater than zero")
	}
	if req.ImageRegistry == "" {
		return MachineATronResult{}, fmt.Errorf("machine-a-tron image registry is required")
	}
	if req.ImageTag == "" {
		return MachineATronResult{}, fmt.Errorf("machine-a-tron image tag is required")
	}
	if strings.TrimSpace(req.Namespace) == "" {
		req.Namespace = machineATronNamespace
	}

	env := map[string]string{
		"HOST_COUNT":          strconv.Itoa(req.Instances),
		"MAT_IMAGE_TAG":       req.ImageTag,
		"MAT_NAMESPACE":       req.Namespace,
		"NICO_IMAGE_REGISTRY": req.ImageRegistry,
	}
	if req.RegistryPullUsername != "" {
		env["REGISTRY_PULL_USERNAME"] = req.RegistryPullUsername
	}
	if req.RegistryPullSecret != "" {
		env["REGISTRY_PULL_SECRET"] = req.RegistryPullSecret
	}

	if c.remote {
		installer := filepath.ToSlash(filepath.Join(req.SourcePath, "helm-prereqs", "setup-machine-a-tron.sh"))
		script := fmt.Sprintf("[ -f %s ] || { echo %s >&2; exit 1; }\ncd %s\nbash %s -y\n",
			shellQuote(installer), shellQuote("machine-a-tron installer not found: "+installer),
			shellQuote(filepath.ToSlash(filepath.Dir(installer))), shellQuote(installer))
		if err := c.runBashWithEnv("", script, env); err != nil {
			return MachineATronResult{}, fmt.Errorf("add machine-a-tron instances on remote NICo host: %w", err)
		}
	} else {
		root, err := filepath.Abs(req.SourcePath)
		if err != nil {
			return MachineATronResult{}, fmt.Errorf("resolve NICo source path: %w", err)
		}
		installer := filepath.Join(root, "helm-prereqs", "setup-machine-a-tron.sh")
		script, environment, err := c.wrapChartScript("bash "+shellQuote(installer)+" -y", env)
		if err != nil {
			return MachineATronResult{}, err
		}
		command := dante_exec.Command("bash", "-c", script)
		command.Dir = filepath.Dir(installer)
		command.Env = filteredEnvironment(false)
		if c.kubeconfigPath != "" {
			command.Env = append(command.Env, "KUBECONFIG="+c.kubeconfigPath)
		}
		keys := make([]string, 0, len(environment))
		for key := range environment {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			value := environment[key]
			if dante_exec.DefaultExecMode == "dry-run" && isSensitiveEnvironmentKey(key) {
				value = "DRY_RUN_REDACTED"
			}
			command.Env = append(command.Env, key+"="+value)
		}
		command.Stdout = log.StdoutStream()
		command.Stderr = log.StderrStream()
		if err := command.Run(); err != nil {
			return MachineATronResult{}, fmt.Errorf("add machine-a-tron instances: %w", err)
		}
	}

	return MachineATronResult{
		SourcePath: req.SourcePath, Instances: req.Instances,
		ImageRegistry: req.ImageRegistry, ImageTag: req.ImageTag,
		Release: machineATronRelease, Namespace: req.Namespace,
	}, nil
}
