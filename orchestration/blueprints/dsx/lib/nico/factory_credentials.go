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
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// ReconcileBMCFactoryCredentials supplies factory defaults for Core-owned
// ingestion. It never marks a BMC as already rotated or changes a BMC account.
func (c Client) ReconcileBMCFactoryCredentials(ctx context.Context, certificate *ClientCertificate, req BMCFactoryCredentialsRequest) error {
	req.HostVendor = strings.TrimSpace(req.HostVendor)
	req.HostUsername = strings.TrimSpace(req.HostUsername)
	req.DPUModel = strings.TrimSpace(req.DPUModel)
	req.DPUUsername = strings.TrimSpace(req.DPUUsername)
	if req.HostVendor == "" || req.HostUsername == "" || req.HostPassword == "" || req.DPUUsername == "" || req.DPUPassword == "" {
		return errors.New("host vendor and both factory BMC usernames/passwords are required")
	}
	if certificate == nil {
		return errors.New("NICo client certificate is required")
	}
	if certificate.dryRun || danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent("nico reconcile factory BMC defaults for Core-owned password rotation", map[string]any{
			"host_vendor": req.HostVendor, "dpu_model": req.DPUModel,
		})
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return err
	}
	return c.withForgeAdmin(ctx, certificate, target, func(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		return reconcileBMCFactoryCredentials(ctx, connection, service, req)
	})
}

func reconcileBMCFactoryCredentials(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, req BMCFactoryCredentialsRequest) error {
	factories := []struct {
		kind                       protoreflect.Name
		vendor, username, password string
	}{
		{"HostBMCFactoryDefault", req.HostVendor, req.HostUsername, req.HostPassword},
		{"DpuBMCFactoryDefault", req.DPUModel, req.DPUUsername, req.DPUPassword},
	}
	for _, factory := range factories {
		values := map[protoreflect.Name]any{
			"credential_type": factory.kind, "username": factory.username, "password": factory.password,
		}
		if factory.vendor != "" {
			values["vendor"] = factory.vendor
		}
		if err := invokeDynamicUnary(ctx, connection, service, forgeCreateCredentialMethod, values); err != nil {
			return fmt.Errorf("reconcile %s: Forge RPC returned %s", factory.kind, status.Code(err))
		}
	}
	return nil
}
