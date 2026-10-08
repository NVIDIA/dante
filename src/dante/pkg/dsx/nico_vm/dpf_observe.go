// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_vm

import (
	_ "embed"
	"fmt"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"path"
)

//go:embed assets/adapter/observe-dpf.sh
var observeDPFScript string

//go:embed assets/adapter/verify-dpf-stack.sh
var verifyDPFStackScript string

// ObserveDPF waits for provisioning and verifies the DPU services and routing.
func (c Client) ObserveDPF(workingDirectory string) error {
	return c.runDPFObservation(workingDirectory, "observe DPF provisioning", observeDPFScript)
}

// VerifyDPFStack checks the running VM stack after host onboarding has completed.
func (c Client) VerifyDPFStack(workingDirectory string) error {
	return c.runDPFObservation(workingDirectory, "verify final DPF VM stack", verifyDPFStackScript)
}

func (c Client) runDPFObservation(workingDirectory, action, script string) error {
	if err := ValidateWorkingDirectory(workingDirectory); err != nil {
		return err
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent(action, map[string]any{"working_directory": workingDirectory})
	}
	if c.local {
		return fmt.Errorf("DPF observation requires an SSH-connected runtime")
	}
	if err := dantessh.RequireClient(c.sshClient); err != nil {
		return err
	}
	archive, digest, err := DPFArchive()
	if err != nil {
		return err
	}
	assets := path.Join(workingDirectory, "dpf/snapshots", digest)
	if _, err := dantessh.RunCommandStreamingInput(c.sshClient, StageArchiveCommand(assets), archive); err != nil {
		return err
	}
	_, err = c.runWithEnv(script, map[string]string{
		"DANTE_DPF_ASSET_DIRECTORY":   assets,
		"DANTE_DPF_WORKING_DIRECTORY": workingDirectory,
	})
	return err
}
