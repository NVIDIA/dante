// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"errors"
	"fmt"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// GetCoreMachineStates distinguishes actual Core Machines from the candidate
// IDs in Expected Machine links, without waiting for REST inventory to catch up.
func (c Client) GetCoreMachineStates(ctx context.Context, certificate *ClientCertificate, machineIDs []string) (map[string]string, error) {
	if certificate == nil {
		return nil, errors.New("NICo client certificate is required")
	}
	requested := make(map[string]struct{}, len(machineIDs))
	values := make([]map[protoreflect.Name]any, 0, len(machineIDs))
	for _, id := range machineIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, errors.New("NICo Core Machine observation requires a Machine id")
		}
		if _, exists := requested[id]; exists {
			continue
		}
		requested[id] = struct{}{}
		values = append(values, map[protoreflect.Name]any{"id": id})
	}
	if len(values) == 0 {
		return map[string]string{}, nil
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		err := dante_exec.RecordActionEvent("nico forge observe Core Machine states", map[string]any{"machine_ids": machineIDs})
		return map[string]string{}, err
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return nil, err
	}
	var states map[string]string
	err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		response, err := invokeDynamicUnaryResponse(callCtx, connection, service, "FindMachinesByIds", map[protoreflect.Name]any{"machine_ids": values})
		if err != nil {
			return fmt.Errorf("observe NICo Core Machine states: %w", err)
		}
		states, err = coreMachineStatesFromDynamic(response, requested)
		return err
	})
	return states, err
}

func coreMachineStatesFromDynamic(message *dynamicpb.Message, requested map[string]struct{}) (map[string]string, error) {
	field := message.Descriptor().Fields().ByName("machines")
	if field == nil || !field.IsList() || field.Kind() != protoreflect.MessageKind {
		return nil, errors.New("invalid Forge Machine response: omitted machines")
	}
	states := make(map[string]string)
	list := message.Get(field).List()
	for index := 0; index < list.Len(); index++ {
		item := list.Get(index).Message()
		id, err := dynamicOptionalNestedString(item, "id", "id")
		if err != nil {
			return nil, err
		}
		state := dynamicOptionalString(item, "state")
		if id == "" || state == "" {
			return nil, errors.New("invalid Forge Machine response: omitted id or state")
		}
		if _, exists := requested[id]; !exists {
			return nil, fmt.Errorf("unrequested Machine %s returned by Forge", id)
		}
		states[id] = state
	}
	return states, nil
}
