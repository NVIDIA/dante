// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const stratumSIMDatasetReadBatch = 64

// GetStratumSIMDatasetSnapshots reads exact bounded batches once per Scout pass.
// Nothing is cached across passes; identity checks still precede Scout actions.
func (c Client) GetStratumSIMDatasetSnapshots(ctx context.Context, certificate *ClientCertificate, ids []string) (map[string]json.RawMessage, error) {
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			return nil, fmt.Errorf("dataset snapshots require distinct nonempty machine IDs")
		}
		seen[id] = true
	}
	if certificate == nil {
		return nil, fmt.Errorf("dataset snapshots require a certificate")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return map[string]json.RawMessage{}, dante_exec.RecordActionEvent("nico plan batched dataset machine snapshots", map[string]any{"machines": len(ids), "batch_size": stratumSIMDatasetReadBatch})
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return nil, err
	}
	result := map[string]json.RawMessage{}
	for start := 0; start < len(ids); start += stratumSIMDatasetReadBatch {
		batch := ids[start:min(start+stratumSIMDatasetReadBatch, len(ids))]
		err := c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, conn grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
			values := make([]map[protoreflect.Name]any, len(batch))
			for i, id := range batch {
				values[i] = map[protoreflect.Name]any{"id": id}
			}
			response, err := nico.InvokeDynamicUnaryResponse(callCtx, conn, service, nico.ForgeFindMachinesByIDsMethod, map[protoreflect.Name]any{"machine_ids": values, "include_history": false})
			if err != nil {
				return err
			}
			raw, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(response)
			if err != nil {
				return err
			}
			observed, err := exactStratumSIMDatasetSnapshots(raw, batch)
			if err == nil {
				for id, snapshot := range observed {
					result[id] = snapshot
				}
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func exactStratumSIMDatasetSnapshots(raw json.RawMessage, ids []string) (map[string]json.RawMessage, error) {
	var response struct {
		Machines []json.RawMessage `json:"machines"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	result := map[string]json.RawMessage{}
	for _, raw := range response.Machines {
		var machine struct {
			ID struct {
				ID string `json:"id"`
			} `json:"id"`
		}
		if err := json.Unmarshal(raw, &machine); err != nil {
			return nil, err
		}
		id := machine.ID.ID
		if !wanted[id] || result[id] != nil {
			return nil, fmt.Errorf("unexpected or duplicate dataset machine %s", id)
		}
		result[id] = raw
	}
	if len(result) != len(ids) {
		return nil, fmt.Errorf("dataset snapshot response omitted requested machines")
	}
	return result, nil
}
