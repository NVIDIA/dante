// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package managed_vm adds isolated VM groups to an existing NICo development lab.
package managed_vm

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/managed_vm/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

//go:embed runner.py
var runner string

type Config = types.Config

type Request struct {
	Name                    string `json:"name"`
	CPUs                    int    `json:"cpus"`
	MemoryMiB               int    `json:"memoryMiB"`
	RegisterExpectedMachine bool   `json:"registerExpectedMachine"`
}

type Job struct {
	RegistrationAttempted bool `json:"registrationAttempted,omitempty"`
	Request
	ID                string `json:"id"`
	Status            string `json:"status"`
	Stage             string `json:"stage"`
	Message           string `json:"message"`
	CreatedAt         string `json:"createdAt"`
	UpdatedAt         string `json:"updatedAt"`
	HostName          string `json:"hostName,omitempty"`
	Stack             string `json:"stack,omitempty"`
	ExpectedMachineID string `json:"expectedMachineId,omitempty"`
	MachineID         string `json:"machineId,omitempty"`
	MachineStatus     string `json:"machineStatus,omitempty"`
	BMCIPAddress      string `json:"bmcIpAddress,omitempty"`
	Number            int    `json:"number,omitempty"`
	Attempts          int    `json:"attempts,omitempty"`
}

func ValidateRequest(r Request) error {
	if len(r.Name) < 2 || len(r.Name) > 63 || strings.TrimSpace(r.Name) != r.Name {
		return fmt.Errorf("name must contain 2 to 63 characters without surrounding whitespace")
	}
	for _, c := range r.Name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return fmt.Errorf("name may contain only letters, numbers, hyphens and underscores")
		}
	}
	if r.CPUs < 1 || r.CPUs > 16 {
		return fmt.Errorf("select 1 to 16 host CPUs")
	}
	if r.MemoryMiB < 4096 || r.MemoryMiB > 65536 || r.MemoryMiB%1024 != 0 {
		return fmt.Errorf("select 4 to 64 GiB of host memory")
	}
	return nil
}

func ValidateConfig(c Config) error {
	if c.InventoryOnly != nil && *c.InventoryOnly {
		for _, p := range []string{c.RuntimeDirectory, c.WorkingDirectory, c.ExpectedMachineFile, c.JobsDirectory} {
			if !filepath.IsAbs(p) {
				return fmt.Errorf("managed VM paths must be absolute")
			}
		}
		for _, p := range []string{c.ExpectedMachineFile, filepath.Join(c.WorkingDirectory, "bin", "vm")} {
			if _, err := os.Stat(p); err != nil {
				return fmt.Errorf("managed VM dependency is unavailable: %s", p)
			}
		}
		return nil
	}
	for _, p := range []string{c.RuntimeDirectory, c.WorkingDirectory, c.ManifestFile, c.ExpectedMachineFile, c.JobsDirectory, c.KubectlPath} {
		if !filepath.IsAbs(p) {
			return fmt.Errorf("managed VM paths must be absolute")
		}
	}
	for _, p := range []string{c.ManifestFile, c.ExpectedMachineFile, filepath.Join(c.WorkingDirectory, "bin", "vm"), c.KubectlPath} {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("managed VM dependency is unavailable: %s", p)
		}
	}
	if c.CLIImage == "" || c.CLINamespace == "" || c.CLISecret == "" || c.CoreAPIURL == "" {
		return fmt.Errorf("managed VMs require NICo Core helper configuration")
	}
	return validateCreationTemplate(c.ManifestFile)
}

// validateCreationTemplate rejects, when the Visualizer starts, a lab whose
// VM groups the creation flow cannot copy. The flow clones a non-DPF
// managed-host group and waits for the DPU's NVUE DPU shim to project the
// admin network. DPF DPUs run without the shim, so a DPF lab would wait ten
// minutes per request and then fail.
func validateCreationTemplate(manifestFile string) error {
	b, err := os.ReadFile(manifestFile)
	if err != nil {
		return fmt.Errorf("managed VM dependency is unavailable: %s", manifestFile)
	}
	var manifest struct {
		VMs map[string]any `yaml:"vms"`
	}
	if err := yaml.Unmarshal(b, &manifest); err != nil {
		return fmt.Errorf("managed VM manifest_file is not a VM stack manifest: %w", err)
	}
	for name := range manifest.VMs {
		if strings.HasPrefix(name, "nico-local-dpf-") {
			return fmt.Errorf("managed VM creation does not support the DPF lab: it copies non-DPF managed-host groups, whose DPUs ran the NVUE DPU shim that DPF DPUs do not run; set inventory_only: true for a DPF lab")
		}
	}
	return nil
}

func Save(directory string, j Job) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(directory, "status.tmp"), b, 0600); err != nil {
		return err
	}
	return os.Rename(filepath.Join(directory, "status.tmp"), filepath.Join(directory, "status.json"))
}

func Run(ctx context.Context, c Config, j Job) {
	directory := filepath.Join(c.JobsDirectory, j.ID)
	fail := func(message string) {
		b, err := os.ReadFile(filepath.Join(directory, "status.json"))
		if err == nil {
			_ = json.Unmarshal(b, &j)
		}
		j.Status = "failed"
		j.Stage = "Needs attention"
		j.Message = message
		j.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		_ = Save(directory, j)
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		j.Status = "complete"
		j.Stage = "Dry run"
		j.Message = "Dry run only. No VMs or Expected Machines were created."
		_ = Save(directory, j)
		return
	}
	fabric, err := nico_vm.AdminFabricScript()
	if err != nil {
		fail("Could not prepare VM admin network setup")
		return
	}
	if err := os.WriteFile(filepath.Join(directory, "configure-admin-fabric.sh"), fabric, 0600); err != nil {
		fail("Could not stage VM admin network setup")
		return
	}
	payload := struct {
		Config
		Job       Job    `json:"job"`
		Directory string `json:"jobDirectory"`
	}{c, j, directory}
	b, err := json.Marshal(payload)
	if err != nil {
		fail("Could not prepare VM request")
		return
	}
	log, err := os.OpenFile(filepath.Join(directory, "runner.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		fail("Could not create private job log")
		return
	}
	defer log.Close()
	script := filepath.Join(directory, "runner.py")
	if err = os.WriteFile(script, []byte(runner), 0600); err != nil {
		fail("Could not prepare VM runner")
		return
	}
	cmd := dante_exec.CommandContext(ctx, "python3", script)
	cmd.Stdin = strings.NewReader(string(b))
	cmd.Stdout = log
	cmd.Stderr = log
	if err = cmd.Run(); err != nil {
		b, _ := os.ReadFile(filepath.Join(directory, "status.json"))
		_ = json.Unmarshal(b, &j)
		if j.Status != "failed" {
			fail("VM job interrupted or exceeded its deadline. Existing VMs were preserved.")
		}
	}
}
