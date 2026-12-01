// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// SimulatorRPC exposes enrollment, observations and exploration error recovery. It deliberately cannot
// acknowledge Scout cleanup, manufacture discovery, or force machine state.
type SimulatorRPC func(context.Context, string, map[string]any) (map[string]any, error)

// WithSimulatorAdmin uses the operator's temporary identity and the explicitly
// selected Core service. The caller owns revocation after the bounded workflow.
func (c Client) WithSimulatorAdmin(ctx context.Context, certificate *ClientCertificate, req ForgeAdminRequest, timeout time.Duration, operation func(SimulatorRPC) error) error {
	if req.Namespace == "" || req.ServiceName == "" || req.ServerName == "" || req.ServicePort < 1 || req.ServicePort > 65535 || timeout <= 0 || timeout > 2*time.Hour {
		return fmt.Errorf("simulator enrollment requires an explicit Core target and a deadline up to two hours")
	}
	if certificate == nil || operation == nil {
		return fmt.Errorf("simulator enrollment requires an admin identity and operation")
	}
	allowed := map[string]bool{}
	for _, name := range []string{"Version", "ListRackProfiles", "GetAllExpectedRacks", "AddExpectedRack", "GetAllExpectedRackGroups", "GetExpectedRackGroup", "AddExpectedRackGroup", "GetMachineValidationTests", "AddMachineValidationTest", "MachineValidationTestVerfied", "MachineValidationTestEnableDisableTest", "GetAllExpectedMachines", "GetAllExpectedSwitches", "GetAllExpectedPowerShelves", "UpdateExpectedMachine", "UpdateExpectedSwitch", "UpdateExpectedPowerShelf", "FindNetworkSegmentIds", "FindNetworkSegmentsByIds", "CreateNetworkSegment", "FindInterfaces", "FindMachineIds", "FindMachinesByIds", "GetSiteExplorationReport", "Explore", "RefreshEndpointReport", "ClearSiteExplorationError"} {
		allowed[name] = true
	}
	target := forgeAdminTarget{namespace: req.Namespace, serviceName: req.ServiceName, servicePort: req.ServicePort, serverName: req.ServerName}
	return c.withForgeAdminDeadline(ctx, certificate, target, timeout, func(sessionCtx context.Context, conn grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		return operation(func(callCtx context.Context, name string, payload map[string]any) (map[string]any, error) {
			if !allowed[name] {
				return nil, fmt.Errorf("unsupported simulator enrollment operation")
			}
			method := service.Methods().ByName(protoreflect.Name(name))
			if method == nil {
				return nil, fmt.Errorf("the Core lacks required simulator operation %s", name)
			}
			if err := sessionCtx.Err(); err != nil {
				return nil, err
			}
			request, response := dynamicpb.NewMessage(method.Input()), dynamicpb.NewMessage(method.Output())
			data, err := json.Marshal(payload)
			if err != nil {
				return nil, fmt.Errorf("encode %s request", name)
			}
			if err = protojson.Unmarshal(data, request); err != nil {
				return nil, fmt.Errorf("the Core contract does not accept %s request", name)
			}
			// A Mirage stock-agent handoff can roll the Core behind the same
			// Service. Only repeat these read-only inventory observations.
			inventoryRead := name == "FindInterfaces" || name == "FindMachinesByIds"
			limit := 45 * time.Second
			if inventoryRead {
				limit = 3 * time.Minute
			}
			bounded, cancel := context.WithTimeout(callCtx, limit)
			defer cancel()
			for {
				err = conn.Invoke(bounded, "/forge.Forge/"+name, request, response, grpc.MaxCallRecvMsgSize(128<<20), grpc.WaitForReady(inventoryRead))
				if err == nil {
					break
				}
				if !inventoryRead || status.Code(err) != codes.Unavailable {
					return nil, fmt.Errorf("the Core %s operation failed (%s); response withheld; inspect state before retrying mutations", name, status.Code(err))
				}
				select {
				case <-bounded.Done():
					return nil, fmt.Errorf("waiting for Core %s: %w", name, bounded.Err())
				case <-time.After(time.Second):
					response.Reset()
				}
			}
			data, err = protojson.Marshal(response)
			if err != nil {
				return nil, fmt.Errorf("encode %s response", name)
			}
			var out map[string]any
			if err = json.Unmarshal(data, &out); err != nil {
				return nil, err
			}
			return out, nil
		})
	})
}
