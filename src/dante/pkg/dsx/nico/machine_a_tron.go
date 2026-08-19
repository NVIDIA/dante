// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

const (
	machineATronRelease      = "nico-machine-a-tron"
	machineATronNamespace    = "nico-mat"
	machineATronModeOverride = "override"
	machineATronModeScale    = "scale"

	machineATronValuesCapability   = `VALUES_FILE="${VALUES_FILE:-`
	machineATronMultipodCapability = `if [[ "${MAT_MULTIPOD:-0}" != "1" ]]; then`
	machineATronScaleCapability    = `--scale) MAT_MODE="scale" ;;`
)

// AddMachineATronInstances delegates the complete machine-a-tron lifecycle to
// the upstream setup script. ValuesPath selects a caller-provided base values
// file without bypassing the script's cluster preparation and verification.
func (c Client) AddMachineATronInstances(req MachineATronRequest) (MachineATronResult, error) {
	req.SourcePath = strings.TrimSpace(req.SourcePath)
	req.ValuesPath = strings.TrimSpace(req.ValuesPath)
	req.ImageRegistry = strings.TrimSpace(req.ImageRegistry)
	req.ImageTag = strings.TrimSpace(req.ImageTag)
	req.Namespace = strings.TrimSpace(req.Namespace)
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	if req.SourcePath == "" {
		return MachineATronResult{}, fmt.Errorf("NICo source path is required")
	}
	if req.Namespace == "" {
		req.Namespace = machineATronNamespace
	}
	if req.Mode == "" {
		req.Mode = machineATronModeOverride
	}
	if req.Mode != machineATronModeOverride && req.Mode != machineATronModeScale {
		return MachineATronResult{}, fmt.Errorf("machine-a-tron mode must be %q or %q", machineATronModeOverride, machineATronModeScale)
	}
	if req.HelmQPS < 0 {
		return MachineATronResult{}, fmt.Errorf("machine-a-tron Helm QPS must not be negative")
	}
	if req.HelmBurstLimit < 0 {
		return MachineATronResult{}, fmt.Errorf("machine-a-tron Helm burst limit must not be negative")
	}
	if (req.LifecycleHostCount == nil) != (req.LifecycleDPUPerHost == nil) {
		return MachineATronResult{}, fmt.Errorf("machine-a-tron lifecycle host count and DPU-per-host must be set together")
	}
	if req.LifecycleHostCount != nil {
		if req.ValuesPath == "" {
			return MachineATronResult{}, fmt.Errorf("machine-a-tron lifecycle counts require a values path")
		}
		if *req.LifecycleHostCount <= 0 {
			return MachineATronResult{}, fmt.Errorf("machine-a-tron lifecycle host count must be greater than zero")
		}
		if *req.LifecycleDPUPerHost < 0 {
			return MachineATronResult{}, fmt.Errorf("machine-a-tron lifecycle DPU-per-host must not be negative")
		}
	}

	valuesPath, err := resolveMachineATronValuesPath(req.ValuesPath, c.remote)
	if err != nil {
		return MachineATronResult{}, err
	}
	req.ValuesPath = valuesPath
	if req.ValuesPath == "" {
		if req.Mode == machineATronModeOverride && req.Instances <= 0 {
			return MachineATronResult{}, fmt.Errorf("machine-a-tron instances must be greater than zero")
		}
		if req.ImageRegistry == "" {
			return MachineATronResult{}, fmt.Errorf("machine-a-tron image registry is required")
		}
		if req.ImageTag == "" {
			return MachineATronResult{}, fmt.Errorf("machine-a-tron image tag is required")
		}
	}

	env := machineATronEnvironment(req)
	args := []string{"-y"}
	if req.Mode == machineATronModeScale {
		args = append(args, "--scale")
	}
	multipod := req.ValuesPath != "" || req.Mode == machineATronModeScale
	if c.remote {
		installer := path.Join(path.Clean(filepath.ToSlash(req.SourcePath)), "helm-prereqs", "setup-machine-a-tron.sh")
		script := machineATronRemoteInstallerScript(installer, req.ValuesPath, args, req.ValuesPath != "", multipod, req.Mode == machineATronModeScale)
		if err := c.runBashWithEnv("", script, env); err != nil {
			return MachineATronResult{}, fmt.Errorf("add machine-a-tron instances on remote NICo host: %w", err)
		}
	} else {
		root, err := filepath.Abs(req.SourcePath)
		if err != nil {
			return MachineATronResult{}, fmt.Errorf("resolve NICo source path: %w", err)
		}
		installer := filepath.Join(root, "helm-prereqs", "setup-machine-a-tron.sh")
		if err := validateLocalMachineATronInstaller(installer, req.ValuesPath, req.Mode); err != nil {
			return MachineATronResult{}, err
		}
		commandArgs := append([]string{installer}, args...)
		command := dante_exec.Command("bash", commandArgs...)
		command.Dir = filepath.Dir(installer)
		command.Env = filteredEnvironment(false)
		if c.kubeconfigPath != "" {
			command.Env = append(command.Env, "KUBECONFIG="+c.kubeconfigPath)
		}
		keys := make([]string, 0, len(env))
		for key := range env {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			value := env[key]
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

	instances := 0
	if req.ValuesPath == "" && req.Mode == machineATronModeOverride {
		instances = req.Instances
	}
	return MachineATronResult{
		SourcePath: req.SourcePath, Instances: instances,
		ValuesPath: req.ValuesPath, Mode: req.Mode,
		ImageRegistry: req.ImageRegistry, ImageTag: req.ImageTag,
		Release: machineATronRelease, Namespace: req.Namespace,
	}, nil
}

func machineATronEnvironment(req MachineATronRequest) map[string]string {
	env := map[string]string{
		// Export every installer variable owned by this request, including empty
		// values. Remote login shells may inherit these names through sshd/PAM;
		// explicit empties preserve the installer's ${VAR:-default} behavior and
		// keep host state from overriding task config or custom values.
		"DPU_PER_HOST":           "",
		"HELM_BURST":             "",
		"HELM_QPS":               "",
		"HOST_COUNT":             "",
		"MAT_IMAGE_REPO":         "",
		"MAT_IMAGE_TAG":          "",
		"MAT_MODE":               req.Mode,
		"MAT_MULTIPOD":           "",
		"MAT_NAMESPACE":          req.Namespace,
		"NICO_IMAGE_REGISTRY":    "",
		"REGISTRY_PULL_SECRET":   "",
		"REGISTRY_PULL_USERNAME": "",
		"VALUES_FILE":            "",
	}
	if req.ValuesPath == "" {
		if req.Mode == machineATronModeOverride {
			env["HOST_COUNT"] = strconv.Itoa(req.Instances)
		} else {
			env["MAT_MULTIPOD"] = "1"
		}
	} else {
		env["VALUES_FILE"] = req.ValuesPath
		env["MAT_MULTIPOD"] = "1"
		if req.LifecycleHostCount != nil {
			env["HOST_COUNT"] = strconv.Itoa(*req.LifecycleHostCount)
			env["DPU_PER_HOST"] = strconv.Itoa(*req.LifecycleDPUPerHost)
		}
	}
	if req.ImageRegistry != "" {
		registry := strings.TrimSuffix(req.ImageRegistry, "/")
		env["NICO_IMAGE_REGISTRY"] = registry
		env["MAT_IMAGE_REPO"] = registry + "/machine-a-tron"
	}
	if req.ImageTag != "" {
		env["MAT_IMAGE_TAG"] = req.ImageTag
	}
	if req.RegistryPullUsername != "" {
		env["REGISTRY_PULL_USERNAME"] = req.RegistryPullUsername
	}
	if req.RegistryPullSecret != "" {
		env["REGISTRY_PULL_SECRET"] = req.RegistryPullSecret
	}
	if req.HelmQPS > 0 {
		env["HELM_QPS"] = strconv.Itoa(req.HelmQPS)
	}
	if req.HelmBurstLimit > 0 {
		env["HELM_BURST"] = strconv.Itoa(req.HelmBurstLimit)
	}
	return env
}

func resolveMachineATronValuesPath(valuesPath string, remote bool) (string, error) {
	if valuesPath == "" {
		return "", nil
	}
	if remote {
		if !path.IsAbs(valuesPath) {
			return "", fmt.Errorf("machine-a-tron values path must be an absolute path on the NICo SSH host")
		}
		return path.Clean(valuesPath), nil
	}
	resolved, err := filepath.Abs(valuesPath)
	if err != nil {
		return "", fmt.Errorf("resolve machine-a-tron values path: %w", err)
	}
	return resolved, nil
}

func machineATronRemoteInstallerScript(installer, valuesPath string, args []string, customValues, multipod, scale bool) string {
	var script strings.Builder
	script.WriteString("set -euo pipefail\n")
	fmt.Fprintf(&script, "[ -f %s ] || { echo %s >&2; exit 1; }\n",
		shellQuote(installer), shellQuote("machine-a-tron installer not found: "+installer))
	if customValues {
		fmt.Fprintf(&script, "[ -f %s ] || { echo %s >&2; exit 1; }\n",
			shellQuote(valuesPath), shellQuote("machine-a-tron values file not found: "+valuesPath))
		writeMachineATronCapabilityCheck(&script, installer, machineATronValuesCapability, "VALUES_FILE")
	}
	if multipod {
		writeMachineATronCapabilityCheck(&script, installer, machineATronMultipodCapability, "MAT_MULTIPOD")
	}
	if scale {
		writeMachineATronCapabilityCheck(&script, installer, machineATronScaleCapability, "--scale")
	}
	fmt.Fprintf(&script, "cd %s\n", shellQuote(path.Dir(installer)))
	fmt.Fprintf(&script, "bash %s\n", shellJoin(append([]string{installer}, args...)))
	return script.String()
}

func writeMachineATronCapabilityCheck(script *strings.Builder, installer, marker, capability string) {
	message := fmt.Sprintf("machine-a-tron installer does not support %s; update the NICo checkout", capability)
	fmt.Fprintf(script, "grep -Fq -- %s %s || { echo %s >&2; exit 1; }\n",
		shellQuote(marker), shellQuote(installer), shellQuote(message))
}

func validateLocalMachineATronInstaller(installer, valuesPath, mode string) error {
	content, err := os.ReadFile(installer)
	if err != nil {
		return fmt.Errorf("read machine-a-tron installer %s: %w", installer, err)
	}
	if valuesPath != "" {
		if _, err := os.Stat(valuesPath); err != nil {
			return fmt.Errorf("read machine-a-tron values file %s: %w", valuesPath, err)
		}
		if err := requireMachineATronCapability(content, machineATronValuesCapability, "VALUES_FILE"); err != nil {
			return err
		}
	}
	if valuesPath != "" || mode == machineATronModeScale {
		if err := requireMachineATronCapability(content, machineATronMultipodCapability, "MAT_MULTIPOD"); err != nil {
			return err
		}
	}
	if mode == machineATronModeScale {
		if err := requireMachineATronCapability(content, machineATronScaleCapability, "--scale"); err != nil {
			return err
		}
	}
	return nil
}

func requireMachineATronCapability(content []byte, marker, capability string) error {
	if !strings.Contains(string(content), marker) {
		return fmt.Errorf("machine-a-tron installer does not support %s; update the NICo checkout", capability)
	}
	return nil
}
