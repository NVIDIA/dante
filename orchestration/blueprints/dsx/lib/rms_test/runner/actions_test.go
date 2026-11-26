// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pb "github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/runnerpb"
	"google.golang.org/grpc"
)

type switchHostNegativeClient struct {
	pb.RackManagerClient
	cancel              context.CancelFunc
	createPasswords     []string
	createContextErrors []error
	deleteContextErrors []error
	failFirstCreate     bool
}

func (c *switchHostNegativeClient) DeleteNode(ctx context.Context, _ *pb.DeleteNodeRequest, _ ...grpc.CallOption) (*pb.DeleteNodeResponse, error) {
	c.deleteContextErrors = append(c.deleteContextErrors, ctx.Err())
	return &pb.DeleteNodeResponse{Response: &pb.OperationResponse{Status: pb.ReturnCode_RETURN_CODE_SUCCESS}}, nil
}

func (c *switchHostNegativeClient) CreateNodes(ctx context.Context, request *pb.CreateNodesRequest, _ ...grpc.CallOption) (*pb.CreateNodesResponse, error) {
	c.createContextErrors = append(c.createContextErrors, ctx.Err())
	password := request.GetNodes().GetNodes()[0].GetHostEndpoint().GetCredentials().GetUserPass().GetPassword()
	c.createPasswords = append(c.createPasswords, password)

	if c.failFirstCreate && len(c.createPasswords) == 1 {
		return nil, errors.New("create failed")
	}

	return &pb.CreateNodesResponse{Response: &pb.OperationResponse{Status: pb.ReturnCode_RETURN_CODE_SUCCESS}}, nil
}

func (c *switchHostNegativeClient) ListSwitchFirmware(context.Context, *pb.ListSwitchFirmwareRequest, ...grpc.CallOption) (*pb.ListSwitchFirmwareResponse, error) {
	c.cancel()
	return nil, context.Canceled
}

func (c *switchHostNegativeClient) SetScaleUpFabricTelemetryInterfaceState(context.Context, *pb.SetScaleUpFabricTelemetryInterfaceStateRequest, ...grpc.CallOption) (*pb.SetScaleUpFabricTelemetryInterfaceStateResponse, error) {
	return &pb.SetScaleUpFabricTelemetryInterfaceStateResponse{Status: pb.ReturnCode_RETURN_CODE_FAILURE}, nil
}

func (c *switchHostNegativeClient) PushSwitchFirmware(context.Context, *pb.PushSwitchFirmwareRequest, ...grpc.CallOption) (*pb.PushSwitchFirmwareResponse, error) {
	return &pb.PushSwitchFirmwareResponse{Status: pb.ReturnCode_RETURN_CODE_FAILURE}, nil
}

func TestMakeSwitchFirmwareFilesCreatesArtifactsForBothRMSInstances(t *testing.T) {
	primary := t.TempDir()
	secure := t.TempDir()

	if err := makeSwitchFirmwareFiles([]string{primary, secure}, 1024); err != nil {
		t.Fatal(err)
	}

	for _, directory := range []string{primary, secure} {
		for _, name := range []string{switchFirmwareName, "nvos-9.8.8.bin"} {
			info, err := os.Stat(filepath.Join(directory, name))
			if err != nil {
				t.Fatal(err)
			}

			if info.Size() != 1024 {
				t.Fatalf("%s size is %d, expected 1024", name, info.Size())
			}
		}
	}
}

func TestSetSwitchPasswordsUpdatesFollowingRequests(t *testing.T) {
	nodes := []*pb.NodeInfo{{
		HostEndpoint: &pb.Endpoint{
			Credentials: &pb.Credentials{Auth: &pb.Credentials_UserPass{
				UserPass: &pb.UsernamePassword{Password: "old-password"},
			}},
		},
	}}

	setSwitchPasswords(nodes, "new-password")

	if actual := nodes[0].GetHostEndpoint().GetCredentials().GetUserPass().GetPassword(); actual != "new-password" {
		t.Fatalf("password is %q, expected new-password", actual)
	}
}

func TestValidateFabricResultChecksTopologyAndPrimary(t *testing.T) {
	test := step{
		ExpectedResultTopologyType:        "vr_nvl72r1_c2g4_topology",
		ExpectedResultPrimarySwitchNodeID: "switch-01",
	}

	raw := `{"topology_type":"vr_nvl72r1_c2g4_topology","switches":[{"node_id":"switch-01","enabled":true},{"node_id":"switch-02"}],"sdn_fabric_state":"configured"}`
	if err := validateFabricResult(raw, test); err != nil {
		t.Fatal(err)
	}

	if err := validateFabricResult(`{"topology_type":"wrong","switches":[{"node_id":"switch-01","enabled":true}]}`, test); err == nil {
		t.Fatal("expected incorrect topology to fail")
	}
}

func TestValidatePasswordJobNodesChecksExactOutcomes(t *testing.T) {
	node1 := "switch-01"
	node2 := "switch-02"

	states := []*pb.JobStatus{
		{JobId: "parent", ExecutionState: pb.JobExecutionState_JOB_EXECUTION_STATE_FAILED},
		{JobId: "child-1", NodeId: &node1, ExecutionState: pb.JobExecutionState_JOB_EXECUTION_STATE_FAILED},
		{JobId: "child-2", NodeId: &node2, ExecutionState: pb.JobExecutionState_JOB_EXECUTION_STATE_COMPLETED},
	}
	if err := validatePasswordJobNodes(states, []string{"switch-02"}, []string{"switch-01"}); err != nil {
		t.Fatal(err)
	}

	if err := validatePasswordJobNodes(states, nil, []string{"switch-02"}); err == nil {
		t.Fatal("expected mismatched child outcomes to fail")
	}
}

func TestValidatePasswordJobNodesAcceptsExplicitlyEmptyCompletedSet(t *testing.T) {
	node1 := "switch-01"
	node2 := "switch-02"
	states := []*pb.JobStatus{
		{JobId: "parent", ExecutionState: pb.JobExecutionState_JOB_EXECUTION_STATE_FAILED},
		{JobId: "child-1", NodeId: &node1, ExecutionState: pb.JobExecutionState_JOB_EXECUTION_STATE_FAILED},
		{JobId: "child-2", NodeId: &node2, ExecutionState: pb.JobExecutionState_JOB_EXECUTION_STATE_FAILED},
	}

	if err := validatePasswordJobNodes(states, []string{}, []string{"switch-01", "switch-02"}); err != nil {
		t.Fatal(err)
	}
}

func TestContainsJSONValueFindsNestedControllerState(t *testing.T) {
	raw := `{"controller":{"state":"StaticConfigApplied"}}`
	if !containsJSONValue(raw, "StaticConfigApplied") {
		t.Fatal("expected nested controller state to match")
	}

	if containsJSONValue(raw, "Pending") {
		t.Fatal("unexpected controller state match")
	}
}

func TestValidateFabricStateChecksExpectedState(t *testing.T) {
	disabled := false
	if err := validateFabricState(`{"state":"disabled"}`, &disabled); err != nil {
		t.Fatal(err)
	}

	if err := validateFabricState(`{"state":"enabled"}`, &disabled); err == nil {
		t.Fatal("expected mismatched fabric state to fail")
	}

	if err := validateFabricState(`not-json`, &disabled); err == nil {
		t.Fatal("expected invalid fabric state JSON to fail")
	}

	if err := validateFabricState(`{"state":"disabled"}`, nil); err == nil {
		t.Fatal("expected omitted fabric state assertion to fail")
	}
}

func TestRequireFirmwareJobsChecksExactNodeMapping(t *testing.T) {
	nodes := []*pb.NodeInfo{{NodeId: "compute-01"}, {NodeId: "compute-02"}}
	jobs := []*pb.NodeFirmwareJobInfo{
		{NodeId: "compute-01", JobId: "job-01"},
		{NodeId: "compute-02", JobId: "job-02"},
	}

	ids, err := requireFirmwareJobs(nodes, jobs, "BatchUpdateFirmware")
	if err != nil {
		t.Fatal(err)
	}

	if len(ids) != 2 {
		t.Fatalf("received %d job IDs, expected 2", len(ids))
	}

	if _, err := requireFirmwareJobs(nodes, jobs[:1], "BatchUpdateFirmware"); err == nil {
		t.Fatal("expected missing node job to fail")
	}
}

func TestRequireSwitchImageJobsChecksExactNodeMapping(t *testing.T) {
	nodes := []*pb.NodeInfo{{NodeId: "switch-01"}, {NodeId: "switch-02"}}

	jobs := []*pb.SwitchSystemImageUpdateJobInfo{
		{NodeId: "switch-01", JobId: "job-01"},
		{NodeId: "switch-02", JobId: "job-02"},
	}
	if _, err := requireSwitchImageJobs(nodes, jobs); err != nil {
		t.Fatal(err)
	}

	if _, err := requireSwitchImageJobs(nodes, nil); err == nil {
		t.Fatal("expected empty job response to fail")
	}

	if _, err := requireSwitchImageJobsFor(nodes, nil, "ApplyStoredSwitchSystemImage"); err == nil ||
		!strings.Contains(err.Error(), "ApplyStoredSwitchSystemImage") {
		t.Fatalf("expected named firmware-object job mapping failure, got %v", err)
	}
}

func TestRequireSwitchCertificateJobsChecksExactNodeMapping(t *testing.T) {
	nodes := []*pb.NodeInfo{{NodeId: "switch-01"}, {NodeId: "switch-02"}}
	tests := []struct {
		name    string
		jobs    []*pb.ConfigureSwitchCertificateJobInfo
		wantErr bool
	}{
		{
			name: "exact mapping",
			jobs: []*pb.ConfigureSwitchCertificateJobInfo{
				{NodeId: "switch-01", JobId: "job-01"},
				{NodeId: "switch-02", JobId: "job-02"},
			},
		},
		{
			name:    "missing node",
			jobs:    []*pb.ConfigureSwitchCertificateJobInfo{{NodeId: "switch-01", JobId: "job-01"}},
			wantErr: true,
		},
		{
			name: "duplicate node",
			jobs: []*pb.ConfigureSwitchCertificateJobInfo{
				{NodeId: "switch-01", JobId: "job-01"},
				{NodeId: "switch-01", JobId: "job-02"},
			},
			wantErr: true,
		},
		{
			name: "empty job ID",
			jobs: []*pb.ConfigureSwitchCertificateJobInfo{
				{NodeId: "switch-01"},
				{NodeId: "switch-02", JobId: "job-02"},
			},
			wantErr: true,
		},
		{
			name: "duplicate job ID",
			jobs: []*pb.ConfigureSwitchCertificateJobInfo{
				{NodeId: "switch-01", JobId: "job-01"},
				{NodeId: "switch-02", JobId: "job-01"},
			},
			wantErr: true,
		},
		{
			name: "unexpected node",
			jobs: []*pb.ConfigureSwitchCertificateJobInfo{
				{NodeId: "switch-01", JobId: "job-01"},
				{NodeId: "switch-03", JobId: "job-03"},
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := requireSwitchCertificateJobs(nodes, test.jobs)
			if (err != nil) != test.wantErr {
				t.Fatalf("requireSwitchCertificateJobs() error = %v, wantErr %t", err, test.wantErr)
			}
		})
	}
}

func TestSwitchHostNegativeRestoresRegistrationAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &switchHostNegativeClient{cancel: cancel}
	node := switchHostNegativeTestNode()

	err := switchHostNegative(ctx, client, []*pb.NodeInfo{node}, t.TempDir())

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("switchHostNegative() error = %v, expected context cancellation", err)
	}

	assertSwitchRegistrationRestored(t, client)
}

func TestSwitchHostNegativeRestoresRegistrationAfterInvalidRegistrationFails(t *testing.T) {
	client := &switchHostNegativeClient{
		cancel:          func() {},
		failFirstCreate: true,
	}
	node := switchHostNegativeTestNode()

	err := switchHostNegative(context.Background(), client, []*pb.NodeInfo{node}, t.TempDir())

	if err == nil || !strings.Contains(err.Error(), "register switch with invalid credentials") {
		t.Fatalf("switchHostNegative() error = %v, expected invalid registration failure", err)
	}

	assertSwitchRegistrationRestored(t, client)
}

func switchHostNegativeTestNode() *pb.NodeInfo {
	return &pb.NodeInfo{
		RackId: "rack-01",
		NodeId: "switch-01",
		HostEndpoint: &pb.Endpoint{
			Credentials: &pb.Credentials{Auth: &pb.Credentials_UserPass{
				UserPass: &pb.UsernamePassword{Password: "good-password"},
			}},
		},
	}
}

func assertSwitchRegistrationRestored(t *testing.T, client *switchHostNegativeClient) {
	t.Helper()

	if len(client.createPasswords) != 2 {
		t.Fatalf("CreateNodes called %d times, expected 2", len(client.createPasswords))
	}

	if client.createPasswords[0] != "invalid-rms-test-password" || client.createPasswords[1] != "good-password" {
		t.Fatalf("CreateNodes passwords = %v, expected invalid then original", client.createPasswords)
	}

	if err := client.createContextErrors[1]; err != nil {
		t.Fatalf("restore CreateNodes context error = %v, expected active cleanup context", err)
	}

	if err := client.deleteContextErrors[1]; err != nil {
		t.Fatalf("restore DeleteNode context error = %v, expected active cleanup context", err)
	}
}
