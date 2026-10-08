// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package managed_vm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type PowerRequest struct {
	MachineID string `json:"machineId"`
	Name      string `json:"name"`
	Action    string `json:"action"`
}

func PowerActions(state string) []string {
	switch state {
	case "running":
		return []string{"stop", "restart", "pause"}
	case "frozen", "paused":
		return []string{"resume"}
	case "stopped":
		return []string{"start"}
	default:
		return []string{}
	}
}

// Power uses only an exact identity returned by the configured daemon. A name
// confirmation prevents a stale browser row from selecting a replacement VM.
func Power(ctx context.Context, c Config, request PowerRequest) error {
	if c.PowerEnabled == nil || !*c.PowerEnabled {
		return fmt.Errorf("VM power controls are disabled in this workspace")
	}
	if request.MachineID == "" || request.Name == "" {
		return fmt.Errorf("select a VM from the current inventory")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return fmt.Errorf("VM power changes are unavailable in dry-run mode")
	}
	inventory, err := ReadRuntimeInventory(ctx, c)
	if err != nil {
		return err
	}
	var machine *VirtualMachine
	for i := range inventory.Machines {
		if inventory.Machines[i].ID == request.MachineID && inventory.Machines[i].Name == request.Name {
			machine = &inventory.Machines[i]
			break
		}
	}
	if machine == nil {
		return fmt.Errorf("the selected VM no longer matches the runtime inventory; refresh before retrying")
	}
	allowed := false
	for _, action := range PowerActions(machine.State) {
		allowed = allowed || request.Action == action
	}
	if !allowed {
		return fmt.Errorf("action %q is unavailable while this VM is %s", request.Action, machine.State)
	}
	action := request.Action
	if action == "resume" {
		action = "unpause"
	}
	cmd := dante_exec.CommandContext(ctx, filepath.Join(c.WorkingDirectory, "bin", "vm"), "--state-dir", filepath.Join(c.WorkingDirectory, "state"), action, machine.ID)
	cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+c.RuntimeDirectory)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("VM action exceeded its deadline; refresh the inventory before retrying")
		}
		return fmt.Errorf("VM %s failed; refresh its state and inspect the VM runtime", request.Action)
	}
	return nil
}
