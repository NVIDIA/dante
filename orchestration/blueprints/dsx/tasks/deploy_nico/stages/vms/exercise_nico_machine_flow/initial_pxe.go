// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"errors"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

func recoverInitialPXEHosts(ctx context.Context, core nico.Client, vm nico_vm.Client, result *types.Result) (err error) {
	certificate, err := core.CreateClientCertificate(nico.ClientCertificateRequest{})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, core.RevokeClientCertificate(certificate)) }()
	for _, expected := range result.ExpectedMachines {
		if expected.MachineID != "" {
			continue
		}
		id := expected.CoreMachineCandidateID
		state, found, err := core.GetForgeMachineState(ctx, certificate, id)
		if err != nil {
			return err
		}
		if !found || state != "HostInitializing/WaitingForDiscovery" {
			continue
		}
		reserved, err := vm.ReserveInitialPXERetry(result.WorkingDirectory, expected.Name, id)
		if err != nil {
			return fmt.Errorf("inspect initial PXE boot for %s: %w", expected.Name, err)
		}
		if !reserved {
			continue
		}
		retried, err := core.RetryInitialHostPXE(ctx, certificate, id)
		operation := localOperation("retry-initial-host-pxe", "gRPC", "forge.Forge/AdminPowerControl", "Submitted")
		operation.ResourceType, operation.ResourceID = "core-machine", id
		if err != nil {
			operation.Passed, operation.Message = false, err.Error()
			result.Operations = append(result.Operations, operation)
			return err
		}
		if retried {
			result.Operations = append(result.Operations, operation)
			recordTransition(result, "core-machine", id, "InitialPXERetried", "Failed firmware boot retried through NICo after provisioning routes became ready")
		}
	}
	return nil
}
