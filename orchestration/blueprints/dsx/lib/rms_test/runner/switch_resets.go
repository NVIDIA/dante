// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"context"
	"fmt"
	"strings"

	pb "github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/runnerpb"
)

func configureFabricV1(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, topology string) error {
	if len(nodes) != 1 {
		return fmt.Errorf("ConfigureScaleUpFabricManager requires one switch, got %d", len(nodes))
	}
	if topology == "" {
		return fmt.Errorf("ConfigureScaleUpFabricManager requires topology_type")
	}

	response, err := client.ConfigureScaleUpFabricManager(ctx, &pb.ConfigureScaleUpFabricManagerRequest{
		Node:         nodes[0],
		TopologyType: topology,
	})
	if err != nil {
		return err
	}
	if response.GetStatus() != pb.ReturnCode_RETURN_CODE_SUCCESS {
		return fmt.Errorf("ConfigureScaleUpFabricManager failed: %s", response.GetMessage())
	}
	if response.GetTopologyUsed() != topology || !response.GetScaleUpFabricStateEnabled() || !response.GetGrpcEnabled() {
		return fmt.Errorf("ConfigureScaleUpFabricManager returned topology=%q fabric_enabled=%t grpc_enabled=%t", response.GetTopologyUsed(), response.GetScaleUpFabricStateEnabled(), response.GetGrpcEnabled())
	}
	return nil
}

func resetSwitchSDN(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, expectedState, expectedError string) error {
	response, err := client.BatchResetSwitchSdnFactoryDefault(ctx, &pb.BatchResetSwitchSdnFactoryDefaultRequest{
		Nodes: &pb.NodeSet{Nodes: nodes},
	})
	if err != nil {
		return err
	}
	return requireSwitchResetOutcome(ctx, client, nodes, response.GetResponse(), "BatchResetSwitchSdnFactoryDefault", expectedState, expectedError)
}

func resetSwitchFactory(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, expectedState, expectedError string) error {
	response, err := client.BatchResetSwitchFactoryDefault(ctx, &pb.BatchResetSwitchFactoryDefaultRequest{
		Nodes: &pb.NodeSet{Nodes: nodes},
	})
	if err != nil {
		return err
	}
	return requireSwitchResetOutcome(ctx, client, nodes, response.GetResponse(), "BatchResetSwitchFactoryDefault", expectedState, expectedError)
}

func requireSwitchResetOutcome(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, batch *pb.NodeBatchResponse, operation, expectedState, expectedError string) error {
	if err := requireBatch(batch); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	if expectedState == "" {
		expectedState = "completed"
	}

	states, err := pollGeneralJob(ctx, client, batch.GetJobId(), expectedState, "")
	if err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return requireSwitchResetChildren(nodes, states, operation, expectedState, expectedError)
}

func requireSwitchResetChildren(nodes []*pb.NodeInfo, states []*pb.JobStatus, operation, expectedState, expectedError string) error {
	ids := make([]string, 0, len(states))
	for _, state := range states {
		if state.GetNodeId() == "" {
			continue
		}
		actualState := strings.TrimPrefix(strings.ToLower(state.GetExecutionState().String()), "job_execution_state_")
		if actualState != expectedState {
			return fmt.Errorf("%s child %s ended in %s, expected %s: %s", operation, state.GetNodeId(), actualState, expectedState, state.GetErrorMessage())
		}
		if expectedError != "" && !strings.Contains(state.GetErrorMessage(), expectedError) {
			return fmt.Errorf("%s child %s error %q does not contain %q", operation, state.GetNodeId(), state.GetErrorMessage(), expectedError)
		}
		ids = append(ids, state.GetNodeId())
	}
	return requireExactNodeIDs(nodes, ids, operation+" child jobs")
}
