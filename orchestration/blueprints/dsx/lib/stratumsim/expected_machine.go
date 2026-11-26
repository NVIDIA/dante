// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	forgeAddExpectedMachineMethod    = protoreflect.Name("AddExpectedMachine")
	forgeUpdateExpectedMachineMethod = protoreflect.Name("UpdateExpectedMachine")
	noDPUMode                        = protoreflect.Name("NO_DPU")
	fixedBMCIPAllocation             = protoreflect.Name("BMC_IP_ALLOCATION_TYPE_FIXED")
)

// EnsureForgeExpectedMachine reconciles an exact Core identity or creates a
// static BMC-backed Expected Machine. It returns only secret-free linkage metadata.
func (c Client) EnsureForgeExpectedMachine(ctx context.Context, certificate *ClientCertificate, req ForgeExpectedMachineRequest) (nico.ExpectedMachineLinkIdentity, bool, error) {
	req.BMCMACAddress = strings.ToLower(strings.TrimSpace(req.BMCMACAddress))
	req.BMCIPAddress = strings.TrimSpace(req.BMCIPAddress)
	req.BMCUsername = strings.TrimSpace(req.BMCUsername)
	req.ChassisSerialNumber = strings.TrimSpace(req.ChassisSerialNumber)
	if certificate == nil {
		return nico.ExpectedMachineLinkIdentity{}, false, errors.New("NICo client certificate is required")
	}
	if !nico.ValidMACAddress(req.BMCMACAddress) || net.ParseIP(req.BMCIPAddress) == nil || req.BMCUsername == "" || req.BMCPassword == "" || req.ChassisSerialNumber == "" {
		return nico.ExpectedMachineLinkIdentity{}, false, errors.New("NICo Expected Machine requires valid BMC MAC, IP, credentials, and chassis serial")
	}
	target, err := normalizeForgeAdminTarget(req.Namespace, req.ServiceName, req.ServicePort, req.ServerName)
	if err != nil {
		return nico.ExpectedMachineLinkIdentity{}, false, err
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("nico forge ensure StratumSIM Expected Machine", map[string]any{
			"bmc_mac_address": req.BMCMACAddress, "bmc_ip_address": req.BMCIPAddress, "chassis_serial_number": req.ChassisSerialNumber,
		}); err != nil {
			return nico.ExpectedMachineLinkIdentity{}, false, err
		}
		return nico.ExpectedMachineLinkIdentity{ExpectedMachineID: "dry-run-stratumsim-expected", BMCMACAddress: req.BMCMACAddress, ChassisSerialNumber: req.ChassisSerialNumber}, true, nil
	}
	find := func() (nico.ExpectedMachineLinkIdentity, bool, error) {
		links, err := c.GetExpectedMachineLinks(ctx, certificate, nico.ExpectedMachineLinksRequest{
			Namespace: target.namespace, ServiceName: target.serviceName, ServicePort: target.servicePort, ServerName: target.serverName,
		})
		if err != nil {
			return nico.ExpectedMachineLinkIdentity{}, false, err
		}
		matches := make([]nico.LinkedExpectedMachine, 0, 1)
		for _, link := range links {
			if strings.EqualFold(link.BMCMACAddress, req.BMCMACAddress) || link.ChassisSerialNumber == req.ChassisSerialNumber {
				matches = append(matches, link)
			}
		}
		if len(matches) > 1 {
			return nico.ExpectedMachineLinkIdentity{}, false, fmt.Errorf("StratumSIM identity matched %d NICo Expected Machines", len(matches))
		}
		if len(matches) == 0 {
			return nico.ExpectedMachineLinkIdentity{}, false, nil
		}
		match := matches[0]
		if !strings.EqualFold(match.BMCMACAddress, req.BMCMACAddress) || match.ChassisSerialNumber != req.ChassisSerialNumber {
			return nico.ExpectedMachineLinkIdentity{}, false, errors.New("existing NICo Expected Machine does not exactly match the StratumSIM identity")
		}
		return nico.ExpectedMachineLinkIdentity{ExpectedMachineID: match.ExpectedMachineID, BMCMACAddress: match.BMCMACAddress, ChassisSerialNumber: match.ChassisSerialNumber}, true, nil
	}
	if existing, found, err := find(); err != nil {
		return nico.ExpectedMachineLinkIdentity{}, false, err
	} else if found {
		err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
			values := forgeExpectedMachineValues(req)
			values["id"] = map[protoreflect.Name]any{"value": existing.ExpectedMachineID}
			if err := nico.InvokeDynamicUnary(callCtx, connection, service, forgeUpdateExpectedMachineMethod, values); err != nil {
				return fmt.Errorf("reconcile NICo StratumSIM Expected Machine: Forge RPC returned %s: %w", status.Code(err), err)
			}
			return nil
		})
		return existing, false, err
	}
	err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		values := forgeExpectedMachineValues(req)
		if err := nico.InvokeDynamicUnary(callCtx, connection, service, forgeAddExpectedMachineMethod, values); err != nil {
			return fmt.Errorf("create NICo StratumSIM Expected Machine: Forge RPC returned %s: %w", status.Code(err), err)
		}
		return nil
	})
	if err != nil {
		return nico.ExpectedMachineLinkIdentity{}, false, err
	}
	created, found, err := find()
	if err != nil {
		return nico.ExpectedMachineLinkIdentity{}, false, err
	}
	if !found || created.ExpectedMachineID == "" {
		return nico.ExpectedMachineLinkIdentity{}, false, errors.New("created NICo StratumSIM Expected Machine was not observable through Forge")
	}
	return created, true, nil
}

func forgeExpectedMachineValues(req ForgeExpectedMachineRequest) map[protoreflect.Name]any {
	return map[protoreflect.Name]any{
		"bmc_mac_address":        req.BMCMACAddress,
		"bmc_username":           req.BMCUsername,
		"bmc_password":           req.BMCPassword,
		"chassis_serial_number":  req.ChassisSerialNumber,
		"dpf_enabled":            false,
		"is_dpf_enabled":         false,
		"bmc_ip_address":         req.BMCIPAddress,
		"bmc_retain_credentials": true,
		"dpu_mode":               noDPUMode,
		"host_nics": []map[protoreflect.Name]any{{
			"mac_address":   StratumSIMHostMACAddress,
			"primary":       true,
			"role":          protoreflect.Name("EXPECTED_INTERFACE_ROLE_HOST"),
			"ip_allocation": protoreflect.Name("EXPECTED_INTERFACE_IP_ALLOCATION_DYNAMIC"),
		}},
		"replace_host_nics":      true,
		"host_lifecycle_profile": map[protoreflect.Name]any{"disable_lockdown": false},
		"bmc_ip_allocation":      fixedBMCIPAllocation,
	}
}
