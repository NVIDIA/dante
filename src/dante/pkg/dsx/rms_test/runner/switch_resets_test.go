// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"context"
	"strings"
	"testing"

	pb "github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/runnerpb"
	"google.golang.org/grpc"
)

type switchResetClient struct {
	pb.RackManagerClient
	fabricV1Request *pb.ConfigureScaleUpFabricManagerRequest
	fabricV1Result  *pb.ConfigureScaleUpFabricManagerResponse
	sdnRequest      *pb.BatchResetSwitchSdnFactoryDefaultRequest
	factoryRequest  *pb.BatchResetSwitchFactoryDefaultRequest
	jobStates       []*pb.JobStatus
}

func (c *switchResetClient) ConfigureScaleUpFabricManager(_ context.Context, request *pb.ConfigureScaleUpFabricManagerRequest, _ ...grpc.CallOption) (*pb.ConfigureScaleUpFabricManagerResponse, error) {
	c.fabricV1Request = request
	return c.fabricV1Result, nil
}

func (c *switchResetClient) BatchResetSwitchSdnFactoryDefault(_ context.Context, request *pb.BatchResetSwitchSdnFactoryDefaultRequest, _ ...grpc.CallOption) (*pb.BatchResetSwitchSdnFactoryDefaultResponse, error) {
	c.sdnRequest = request
	return &pb.BatchResetSwitchSdnFactoryDefaultResponse{Response: successfulResetBatch()}, nil
}

func (c *switchResetClient) BatchResetSwitchFactoryDefault(_ context.Context, request *pb.BatchResetSwitchFactoryDefaultRequest, _ ...grpc.CallOption) (*pb.BatchResetSwitchFactoryDefaultResponse, error) {
	c.factoryRequest = request
	return &pb.BatchResetSwitchFactoryDefaultResponse{Response: successfulResetBatch()}, nil
}

func (c *switchResetClient) GetJobStatus(context.Context, *pb.GetJobStatusRequest, ...grpc.CallOption) (*pb.GetJobStatusResponse, error) {
	return &pb.GetJobStatusResponse{JobStates: c.jobStates}, nil
}

func successfulResetBatch() *pb.NodeBatchResponse {
	return &pb.NodeBatchResponse{
		Status:      pb.ReturnCode_RETURN_CODE_SUCCESS,
		JobId:       "parent",
		NodeResults: []*pb.NodeOperationResult{{NodeId: "switch-01", Status: pb.ReturnCode_RETURN_CODE_SUCCESS}},
	}
}

func completedResetStates() []*pb.JobStatus {
	id := "switch-01"
	return []*pb.JobStatus{
		{JobId: "parent", ExecutionState: pb.JobExecutionState_JOB_EXECUTION_STATE_COMPLETED},
		{JobId: "child", NodeId: &id, ExecutionState: pb.JobExecutionState_JOB_EXECUTION_STATE_COMPLETED},
	}
}

func TestConfigureFabricV1ChecksAppliedState(t *testing.T) {
	nodes := []*pb.NodeInfo{{NodeId: "switch-01"}}
	client := &switchResetClient{fabricV1Result: &pb.ConfigureScaleUpFabricManagerResponse{
		Status:                    pb.ReturnCode_RETURN_CODE_SUCCESS,
		TopologyUsed:              "vr_nvl72r1_c2g4_topology",
		ScaleUpFabricStateEnabled: true,
		GrpcEnabled:               true,
	}}

	if err := configureFabricV1(context.Background(), client, nodes, "vr_nvl72r1_c2g4_topology"); err != nil {
		t.Fatal(err)
	}
	if client.fabricV1Request.GetNode().GetNodeId() != "switch-01" {
		t.Fatal("V1 request omitted switch-01")
	}

	client.fabricV1Result.GrpcEnabled = false
	if err := configureFabricV1(context.Background(), client, nodes, "vr_nvl72r1_c2g4_topology"); err == nil {
		t.Fatal("expected disabled gRPC to fail")
	}
}

func TestSwitchResetRequiresCompletedChild(t *testing.T) {
	nodes := []*pb.NodeInfo{{NodeId: "switch-01"}}
	client := &switchResetClient{jobStates: completedResetStates()}

	if err := resetSwitchSDN(context.Background(), client, nodes, "completed", ""); err != nil {
		t.Fatal(err)
	}
	if client.sdnRequest.GetNodes().GetNodes()[0].GetNodeId() != "switch-01" {
		t.Fatal("SDN reset did not target switch-01")
	}
	if err := resetSwitchFactory(context.Background(), client, nodes, "completed", ""); err != nil {
		t.Fatal(err)
	}
	if client.factoryRequest.GetNodes().GetNodes()[0].GetNodeId() != "switch-01" {
		t.Fatal("factory reset did not target switch-01")
	}

	client.jobStates = client.jobStates[:1]
	if err := resetSwitchSDN(context.Background(), client, nodes, "completed", ""); err == nil || !strings.Contains(err.Error(), "omitted node") {
		t.Fatalf("missing child status returned %v", err)
	}
}

func TestSwitchResetMatchesExpectedSouthboundError(t *testing.T) {
	nodes := []*pb.NodeInfo{{NodeId: "switch-01"}}
	id := "switch-01"
	client := &switchResetClient{jobStates: []*pb.JobStatus{
		{JobId: "parent", ExecutionState: pb.JobExecutionState_JOB_EXECUTION_STATE_FAILED},
		{JobId: "child", NodeId: &id, ExecutionState: pb.JobExecutionState_JOB_EXECUTION_STATE_FAILED, ErrorMessage: "HTTP POST /nvue_v1/sdn/factory-default returned 404"},
	}}

	if err := resetSwitchSDN(context.Background(), client, nodes, "failed", "/nvue_v1/sdn/factory-default returned 404"); err != nil {
		t.Fatal(err)
	}
	if err := resetSwitchSDN(context.Background(), client, nodes, "failed", "/nvue_v1/system/factory-default returned 404"); err == nil {
		t.Fatal("expected unrelated southbound error to fail")
	}
}
