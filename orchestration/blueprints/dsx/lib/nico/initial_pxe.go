// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"errors"
	"fmt"
	"strings"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// RetryInitialHostPXE requests one NICo-owned host reset, only while Core is
// still waiting for its first Scout discovery. Callers must also verify failed
// firmware boot and reserve a durable retry before calling this mutation.
func (c Client) RetryInitialHostPXE(ctx context.Context, certificate *ClientCertificate, machineID string) (bool, error) {
	if certificate == nil || strings.TrimSpace(machineID) == "" {
		return false, errors.New("initial PXE retry requires a certificate and exact Core Machine id")
	}
	if certificate.dryRun || danteexec.DefaultExecMode == "dry-run" {
		return false, danteexec.RecordActionEvent("nico guarded initial PXE retry", map[string]any{"machine_id": machineID})
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return false, err
	}
	retried := false
	err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		response, err := invokeDynamicUnaryResponse(callCtx, connection, service, forgeFindMachinesByIDsMethod, map[protoreflect.Name]any{
			"machine_ids": []map[protoreflect.Name]any{{"id": machineID}}, "include_history": false,
		})
		if err != nil {
			return err
		}
		state, found, err := forgeMachineStateFromDynamic(response, machineID)
		if err != nil {
			return err
		}
		if !found || state != "HostInitializing/WaitingForDiscovery" {
			return nil
		}
		// This mutation is intentionally never retried on an ambiguous response.
		if err := invokeDynamicUnary(callCtx, connection, service, "AdminPowerControl", map[protoreflect.Name]any{
			"machine_id": machineID, "action": protoreflect.Name("ForceRestart"),
		}); err != nil {
			return fmt.Errorf("request initial host PXE retry through NICo Core: %w", err)
		}
		retried = true
		return nil
	})
	return retried, err
}
