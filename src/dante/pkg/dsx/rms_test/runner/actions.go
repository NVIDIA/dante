// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	pb "github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/runnerpb"
	pbv2 "github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/runnerpbv2"
)

const (
	computeFirmwareName              = "compute-bmc.fwpkg"
	switchFirmwareName               = "switch-bmc.bin"
	switchRegistrationRestoreTimeout = 30 * time.Second
)

func executeExtended(ctx context.Context, clients rmsClients, nodes rackNodes, rackID string, test step) error {
	client, clientV2, firmwareDir := clients.primary, clients.primaryV2, clients.firmwareDir
	if test.RMSInstance == "secure_switch" {
		client, clientV2, firmwareDir = clients.secure, clients.secureV2, clients.secureFirmwareDir
	}

	selected, err := nodes.selectNodes(test.Nodes)
	if err != nil && test.Nodes != "" {
		return err
	}

	switch test.Action {
	case "cross_mode_power_state":
		return crossModePowerState(ctx, client, selected, test.Expected)
	case "expect_inventory_component":
		return expectInventoryComponent(ctx, client, selected, test.Component)
	case "make_firmware_package":
		return makeComputeFirmwarePackage(filepath.Join(firmwareDir, computeFirmwareName), uint32(test.PayloadSizeBytes))
	case "make_switch_firmware_file":
		return makeSwitchFirmwareFiles(
			[]string{clients.firmwareDir, clients.secureFirmwareDir},
			test.SizeBytes,
		)
	case "update_firmware":
		response, callErr := client.UpdateFirmware(ctx, &pb.UpdateFirmwareRequest{RackId: rackID, NodeId: test.NodeID, Filename: computeFirmwareName, Target: test.Target, Activate: test.Activate, ForceUpdate: test.ForceUpdate})
		if callErr != nil {
			return callErr
		}
		if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS {
			return fmt.Errorf("UpdateFirmware failed: %s", response.Message)
		}

		return pollFirmwareJobs(ctx, client, []string{response.JobId}, expectedFirmwareState(test.ExpectedJobState))
	case "batch_update_firmware_by_node_type":
		nodeTypeValue, typeErr := nodeType(test.NodeType)
		if typeErr != nil {
			return typeErr
		}

		expectedNodes := nodesByType(nodes.all, nodeTypeValue)
		if len(expectedNodes) == 0 {
			return fmt.Errorf("BatchUpdateFirmwareByNodeType resolved no nodes for %s", test.NodeType)
		}

		response, callErr := client.BatchUpdateFirmwareByNodeType(ctx, &pb.BatchUpdateFirmwareByNodeTypeRequest{RackId: rackID, NodeType: nodeTypeValue, Filename: computeFirmwareName, Target: test.Target, Activate: test.Activate, ForceUpdate: test.ForceUpdate})
		if callErr != nil {
			return callErr
		}
		if err := requireBatch(response.Response); err != nil {
			return err
		}

		jobIDs, err := requireFirmwareJobs(expectedNodes, response.Jobs, "BatchUpdateFirmwareByNodeType")
		if err != nil {
			return err
		}

		return pollFirmwareJobs(ctx, client, jobIDs, pb.FirmwareJobState_FIRMWARE_JOB_STATE_COMPLETED)
	case "batch_update_firmware":
		targets := map[int32]*pb.FirmwareTargetList{}
		for _, node := range selected {
			targets[int32(node.GetType())] = &pb.FirmwareTargetList{Targets: []*pb.FirmwareTarget{{Target: test.Target, Filename: computeFirmwareName}}}
		}

		response, callErr := client.BatchUpdateFirmware(ctx, &pb.BatchUpdateFirmwareRequest{Nodes: &pb.NodeSet{Nodes: selected}, FirmwareTargets: targets, Activate: test.Activate, ForceUpdate: test.ForceUpdate})
		if callErr != nil {
			return callErr
		}
		if err := requireBatch(response.Response); err != nil {
			return err
		}

		jobIDs, err := requireFirmwareJobs(selected, response.Jobs, "BatchUpdateFirmware")
		if err != nil {
			return err
		}

		return pollFirmwareJobs(ctx, client, jobIDs, pb.FirmwareJobState_FIRMWARE_JOB_STATE_COMPLETED)
	case "list_switch_firmware":
		return listSwitchFirmware(ctx, client, selected, test.ComponentType, expectedReturnCode(test.ExpectedStatus))
	case "push_switch_firmware":
		return pushSwitchFirmware(ctx, client, selected, test.ComponentType, test.Filename, filepath.Join(firmwareDir, test.Filename), expectedReturnCode(test.ExpectedStatus))
	case "list_switch_system_images":
		return listSwitchImages(ctx, client, selected, test)
	case "update_switch_system_image":
		return updateSwitchImage(ctx, client, selected, test.ImageFilename, filepath.Join(firmwareDir, test.ImageFilename), test.ExpectedImageJobOutcome)
	case "batch_set_scale_up_fabric_state":
		before := map[string]any{}
		if test.ExpectStateUnchanged {
			before, err = readFabricStates(ctx, client, selected)
			if err != nil {
				return err
			}
		}
		response, callErr := client.BatchSetScaleUpFabricState(ctx, &pb.BatchSetScaleUpFabricStateRequest{Nodes: &pb.NodeSet{Nodes: selected}, Enabled: test.Enabled})
		if callErr != nil {
			return callErr
		}

		if err := requireBatchStatus(response.Response, expectedReturnCode(test.ExpectedStatus)); err != nil {
			return err
		}

		if test.ExpectStateUnchanged {
			after, readErr := readFabricStates(ctx, client, selected)
			if readErr != nil {
				return readErr
			}
			if !reflect.DeepEqual(before, after) {
				return fmt.Errorf("scale-up fabric state changed after rejected operation")
			}
		}
		return nil
	case "batch_get_scale_up_fabric_service_status":
		response, callErr := client.BatchGetScaleUpFabricServiceStatus(ctx, &pb.BatchGetScaleUpFabricServiceStatusRequest{Nodes: &pb.NodeSet{Nodes: selected}})
		if callErr != nil {
			return callErr
		}
		if err := requireReturnCode(response.Status, pb.ReturnCode_RETURN_CODE_SUCCESS, "BatchGetScaleUpFabricServiceStatus", ""); err != nil {
			return err
		}
		ids := make([]string, 0, len(response.ServiceStatuses))
		for id := range response.ServiceStatuses {
			ids = append(ids, id)
		}
		return requireExactNodeIDs(selected, ids, "BatchGetScaleUpFabricServiceStatus")
	case "get_scale_up_fabric_state":
		for _, node := range selected {
			response, callErr := client.GetScaleUpFabricState(ctx, &pb.GetScaleUpFabricStateRequest{Node: node})
			if callErr != nil {
				return callErr
			}
			if err := requireReturnCode(response.Status, pb.ReturnCode_RETURN_CODE_SUCCESS, "GetScaleUpFabricState", response.ErrorMessage); err != nil {
				return err
			}
			if err := validateFabricState(response.StateJson, test.ExpectedEnabled); err != nil {
				return fmt.Errorf("validate scale-up fabric state for %s: %w", node.GetNodeId(), err)
			}
		}
		return nil
	case "set_scale_up_fabric_telemetry_interface_state":
		for _, node := range selected {
			response, callErr := client.SetScaleUpFabricTelemetryInterfaceState(ctx, &pb.SetScaleUpFabricTelemetryInterfaceStateRequest{Node: node, Enable: test.Enable})
			if callErr != nil {
				return callErr
			}
			if err := requireReturnCode(response.Status, pb.ReturnCode_RETURN_CODE_SUCCESS, "SetScaleUpFabricTelemetryInterfaceState", response.ErrorMessage); err != nil {
				return err
			}
		}
		return nil
	case "configure_switch_certificate":
		return configureSwitchCertificate(ctx, client, selected, test)
	case "configure_scale_up_fabric_manager_v2":
		return configureFabricV2(ctx, client, clientV2, selected, test)
	case "configure_scale_up_fabric_manager":
		return configureFabricV1(ctx, client, selected, test.TopologyType)
	case "batch_reset_switch_sdn_factory_default":
		return resetSwitchSDN(ctx, client, selected, test.ExpectedJobState, test.ExpectedErrorContains)
	case "batch_reset_switch_factory_default":
		return resetSwitchFactory(ctx, client, selected, test.ExpectedJobState, test.ExpectedErrorContains)
	case "get_scale_up_fabric_status":
		return checkFabricStatus(ctx, client, selected, test)
	case "expect_fabric_manager_status":
		return expectFabricManagerStatus(ctx, client, selected, test)
	case "update_switch_system_password":
		return updateSwitchPassword(ctx, client, selected, test)
	case "switch_rms_host_negative":
		return switchHostNegative(ctx, client, selected, firmwareDir)
	case "firmware_object_lifecycle":
		return firmwareObjectLifecycle(ctx, client, selected, rackID, firmwareDir, test)
	default:
		return fmt.Errorf("RMS northbound action %q is not implemented by the DANTE Go runner", test.Action)
	}
}

func crossModePowerState(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, expected string) error {
	batch, err := client.BatchGetPowerState(ctx, &pb.BatchGetPowerStateRequest{Nodes: &pb.NodeSet{Nodes: nodes}})
	if err != nil {
		return err
	}
	if err := requireBatch(batch.Response); err != nil {
		return err
	}
	if err := requireExactNodeIDs(nodes, powerStateNodeIDs(batch.NodePowerStates), "BatchGetPowerState"); err != nil {
		return err
	}
	byNode := map[string]string{}
	for _, state := range batch.NodePowerStates {
		byNode[state.NodeId] = state.Pstate
	}

	for _, node := range nodes {
		inventory, callErr := client.GetPowerState(ctx, &pb.GetPowerStateRequest{RackId: node.RackId, NodeId: node.NodeId})
		if callErr != nil {
			return callErr
		}
		if inventory.Status != pb.ReturnCode_RETURN_CODE_SUCCESS || inventory.Pstate != byNode[node.NodeId] || (expected != "" && inventory.Pstate != expected) {
			return fmt.Errorf("inventory and stateless power state differ for %s", node.NodeId)
		}
	}
	return nil
}

func expectInventoryComponent(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, component string) error {
	for _, node := range nodes {
		response, err := client.GetNodeFirmwareInventory(ctx, &pb.GetNodeFirmwareInventoryRequest{RackId: node.RackId, NodeId: node.NodeId})
		if err != nil {
			return err
		}
		if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS {
			return fmt.Errorf("GetNodeFirmwareInventory failed for %s", node.NodeId)
		}

		found := false
		for _, item := range response.FirmwareList {
			if item.Name == component {
				found = true
				break
			}
		}

		if !found {
			return fmt.Errorf("node %s firmware inventory is missing %s", node.NodeId, component)
		}
	}

	return nil
}

func expectedFirmwareState(value string) pb.FirmwareJobState {
	if state, ok := pb.FirmwareJobState_value[value]; ok {
		return pb.FirmwareJobState(state)
	}
	return pb.FirmwareJobState_FIRMWARE_JOB_STATE_COMPLETED
}

func nodesByType(nodes []*pb.NodeInfo, expected pb.NodeType) []*pb.NodeInfo {
	selected := make([]*pb.NodeInfo, 0, len(nodes))
	for _, node := range nodes {
		if node.GetType() == expected {
			selected = append(selected, node)
		}
	}

	return selected
}

func requireFirmwareJobs(expected []*pb.NodeInfo, jobs []*pb.NodeFirmwareJobInfo, operation string) ([]string, error) {
	nodeIDs := make([]string, 0, len(jobs))
	jobIDs := make([]string, 0, len(jobs))
	seenJobs := make(map[string]bool, len(jobs))

	for _, job := range jobs {
		nodeIDs = append(nodeIDs, job.GetNodeId())

		jobID := job.GetJobId()
		if jobID == "" {
			return nil, fmt.Errorf("%s omitted job ID for node %s", operation, job.GetNodeId())
		}

		if seenJobs[jobID] {
			return nil, fmt.Errorf("%s returned duplicate job ID %s", operation, jobID)
		}

		seenJobs[jobID] = true
		jobIDs = append(jobIDs, jobID)
	}

	if err := requireExactNodeIDs(expected, nodeIDs, operation); err != nil {
		return nil, err
	}

	return jobIDs, nil
}

func pollFirmwareJobs(ctx context.Context, client pb.RackManagerClient, jobIDs []string, expected pb.FirmwareJobState) error {
	for _, id := range jobIDs {
		if id == "" {
			return fmt.Errorf("RMS firmware response omitted job ID")
		}

		if err := poll(ctx, func() (bool, error) {
			response, err := client.GetFirmwareJobStatus(ctx, &pb.GetFirmwareJobStatusRequest{JobId: id})
			if err != nil {
				return false, err
			}

			switch response.JobState {
			case expected:
				return true, nil
			case pb.FirmwareJobState_FIRMWARE_JOB_STATE_FAILED:
				return false, fmt.Errorf("firmware job %s failed: %s", id, response.ErrorMessage)
			default:
				return false, nil
			}
		}); err != nil {
			return err
		}
	}

	return nil
}

func poll(ctx context.Context, check func() (bool, error)) error {
	return pollWithInterval(ctx, 250*time.Millisecond, check)
}

func pollWithInterval(ctx context.Context, interval time.Duration, check func() (bool, error)) error {
	if interval <= 0 {
		interval = 250 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		done, err := check()
		if err != nil || done {
			return err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func expectedReturnCode(value string) pb.ReturnCode {
	if code, ok := pb.ReturnCode_value[value]; ok {
		return pb.ReturnCode(code)
	}
	return pb.ReturnCode_RETURN_CODE_SUCCESS
}

func requireReturnCode(actual, expected pb.ReturnCode, operation, detail string) error {
	if actual != expected {
		return fmt.Errorf("%s returned %s, expected %s: %s", operation, actual, expected, detail)
	}
	return nil
}
func requireBatchStatus(response *pb.NodeBatchResponse, expected pb.ReturnCode) error {
	if response == nil {
		return fmt.Errorf("RMS response omitted batch status")
	}
	return requireReturnCode(response.Status, expected, "RMS batch operation", response.Message)
}

func switchComponent(value string) (pb.SwitchFirmwareComponentType, error) {
	raw, ok := pb.SwitchFirmwareComponentType_value[value]
	if !ok {
		return 0, fmt.Errorf("unknown switch firmware component %q", value)
	}
	return pb.SwitchFirmwareComponentType(raw), nil
}
func listSwitchFirmware(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, component string, expected pb.ReturnCode) error {
	kind, err := switchComponent(component)
	if err != nil {
		return err
	}

	for _, node := range nodes {
		response, callErr := client.ListSwitchFirmware(ctx, &pb.ListSwitchFirmwareRequest{RackId: node.RackId, NodeId: node.NodeId, ComponentType: kind})
		if callErr != nil {
			return callErr
		}
		if err := requireReturnCode(response.Status, expected, "ListSwitchFirmware", response.ErrorMessage); err != nil {
			return err
		}
	}

	return nil
}

func pushSwitchFirmware(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, component, filename, localPath string, expected pb.ReturnCode) error {
	kind, err := switchComponent(component)
	if err != nil {
		return err
	}

	for _, node := range nodes {
		response, callErr := client.PushSwitchFirmware(ctx, &pb.PushSwitchFirmwareRequest{RackId: node.RackId, NodeId: node.NodeId, ComponentType: kind, Filename: filename, LocalFilePath: localPath})
		if callErr != nil {
			return callErr
		}
		if err := requireReturnCode(response.Status, expected, "PushSwitchFirmware", response.ErrorMessage); err != nil {
			return err
		}
	}

	return nil
}

func listSwitchImages(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, test step) error {
	for _, node := range nodes {
		response, err := client.ListSwitchSystemImages(ctx, &pb.ListSwitchSystemImagesRequest{RackId: node.RackId, NodeId: node.NodeId})
		if err != nil {
			return err
		}
		if err := requireReturnCode(response.Status, pb.ReturnCode_RETURN_CODE_SUCCESS, "ListSwitchSystemImages", response.ErrorMessage); err != nil {
			return err
		}
		if test.ExpectedImagePresent != nil {
			if err := validateSwitchImageListing(response.ImagesJson, test.ExpectedImageFilename, *test.ExpectedImagePresent); err != nil {
				return fmt.Errorf("ListSwitchSystemImages for %s: %w", node.NodeId, err)
			}
		}
	}

	return nil
}

func updateSwitchImage(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, imageName, localPath, expectedOutcome string) error {
	response, err := client.UpdateSwitchSystemImage(ctx, &pb.UpdateSwitchSystemImageRequest{Nodes: &pb.NodeSet{Nodes: nodes}, ImageFilename: imageName, LocalFilePath: localPath})
	if err != nil {
		return err
	}

	if err := requireBatch(response.Response); err != nil {
		return err
	}

	jobs, err := requireSwitchImageJobs(nodes, response.Jobs)
	if err != nil {
		return err
	}

	return pollSwitchImageJobs(ctx, client, jobs, expectedOutcome)
}

func requireSwitchImageJobs(expected []*pb.NodeInfo, jobs []*pb.SwitchSystemImageUpdateJobInfo) ([]*pb.SwitchSystemImageUpdateJobInfo, error) {
	return requireSwitchImageJobsFor(expected, jobs, "UpdateSwitchSystemImage")
}

func requireSwitchImageJobsFor(expected []*pb.NodeInfo, jobs []*pb.SwitchSystemImageUpdateJobInfo, operation string) ([]*pb.SwitchSystemImageUpdateJobInfo, error) {
	nodeIDs := make([]string, 0, len(jobs))
	seenJobs := make(map[string]bool, len(jobs))

	for _, job := range jobs {
		nodeIDs = append(nodeIDs, job.GetNodeId())

		jobID := job.GetJobId()
		if jobID == "" {
			return nil, fmt.Errorf("%s omitted job ID for node %s", operation, job.GetNodeId())
		}

		if seenJobs[jobID] {
			return nil, fmt.Errorf("%s returned duplicate job ID %s", operation, jobID)
		}

		seenJobs[jobID] = true
	}

	if err := requireExactNodeIDs(expected, nodeIDs, operation); err != nil {
		return nil, err
	}

	return jobs, nil
}

func requireSwitchCertificateJobs(expected []*pb.NodeInfo, jobs []*pb.ConfigureSwitchCertificateJobInfo) error {
	nodeIDs := make([]string, 0, len(jobs))
	seenJobs := make(map[string]bool, len(jobs))

	for _, job := range jobs {
		nodeIDs = append(nodeIDs, job.GetNodeId())

		jobID := job.GetJobId()
		if jobID == "" {
			return fmt.Errorf("ConfigureSwitchCertificate omitted job ID for node %s", job.GetNodeId())
		}

		if seenJobs[jobID] {
			return fmt.Errorf("ConfigureSwitchCertificate returned duplicate job ID %s", jobID)
		}

		seenJobs[jobID] = true
	}

	return requireExactNodeIDs(expected, nodeIDs, "ConfigureSwitchCertificate")
}

func pollSwitchImageJobs(ctx context.Context, client pb.RackManagerClient, jobs []*pb.SwitchSystemImageUpdateJobInfo, expectedOutcome string) error {
	for _, job := range jobs {
		id := job.JobId
		var terminal *pb.GetSwitchSystemImageJobStatusResponse

		if err := poll(ctx, func() (bool, error) {
			state, callErr := client.GetSwitchSystemImageJobStatus(ctx, &pb.GetSwitchSystemImageJobStatusRequest{JobId: id})
			if callErr != nil {
				return false, callErr
			}
			if err := requireReturnCode(state.Status, pb.ReturnCode_RETURN_CODE_SUCCESS, "GetSwitchSystemImageJobStatus", state.ErrorMessage); err != nil {
				return false, err
			}
			if state.State == "failed" {
				return false, fmt.Errorf("switch image job %s failed: %s", id, state.ErrorMessage)
			}
			if state.State == "completed" {
				terminal = state
				return true, nil
			}
			return false, nil
		}); err != nil {
			return err
		}
		if expectedOutcome != "" {
			if err := validateSwitchImageJob(terminal.ResultJson, expectedOutcome); err != nil {
				return fmt.Errorf("switch image job %s for %s: %w", id, job.NodeId, err)
			}
		}
	}

	return nil
}

func switchServices(values []string) ([]pb.SwitchService, error) {
	result := make([]pb.SwitchService, 0, len(values))

	for _, value := range values {
		raw, ok := pb.SwitchService_value[value]
		if !ok {
			return nil, fmt.Errorf("unknown switch service %q", value)
		}
		result = append(result, pb.SwitchService(raw))
	}

	return result, nil
}

func configureSwitchCertificate(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, test step) error {
	services, err := switchServices(test.Services)
	if err != nil {
		return err
	}

	if test.ExpectedOperation == "unset_mtls" {
		response, callErr := client.BatchDisableSwitchMtls(ctx, &pb.BatchDisableSwitchMtlsRequest{Nodes: &pb.NodeSet{Nodes: nodes}, Services: services})
		if callErr != nil {
			return callErr
		}

		if err := requireBatch(response.Response); err != nil {
			return err
		}
		_, err := pollGeneralJob(ctx, client, response.Response.JobId, "completed", "")
		return err
	}

	response, callErr := client.ConfigureSwitchCertificate(ctx, &pb.ConfigureSwitchCertificateRequest{Nodes: &pb.NodeSet{Nodes: nodes}, Services: services, TestHello: test.TestHello, Domain: optionalString(test.Domain)})
	if callErr != nil {
		return callErr
	}

	if err := requireBatch(response.Response); err != nil {
		return err
	}

	if err := requireSwitchCertificateJobs(nodes, response.Jobs); err != nil {
		return err
	}

	_, err = pollGeneralJob(ctx, client, response.Response.JobId, "completed", "")
	return err
}

func pollGeneralJob(ctx context.Context, client pb.RackManagerClient, id, expected, expectedError string) ([]*pb.JobStatus, error) {
	if id == "" {
		return nil, fmt.Errorf("RMS response omitted job ID")
	}

	var completed []*pb.JobStatus

	err := poll(ctx, func() (bool, error) {
		response, err := client.GetJobStatus(ctx, &pb.GetJobStatusRequest{JobId: id, IncludeChildJobStates: true})
		if err != nil {
			return false, err
		}
		if len(response.JobStates) == 0 {
			return false, nil
		}

		parent := response.JobStates[0]
		state := strings.TrimPrefix(strings.ToLower(parent.ExecutionState.String()), "job_execution_state_")

		if state == expected {
			if expectedError != "" && !strings.Contains(parent.ErrorMessage, expectedError) {
				return false, fmt.Errorf("job %s error %q does not contain %q", id, parent.ErrorMessage, expectedError)
			}
			completed = response.JobStates
			return true, nil
		}

		if state == "failed" {
			if expected == "failed" && (expectedError == "" || strings.Contains(parent.ErrorMessage, expectedError)) {
				completed = response.JobStates
				return true, nil
			}

			return false, fmt.Errorf("job %s failed: %s", id, parent.ErrorMessage)
		}
		return false, nil
	})

	return completed, err
}

func updateSwitchPassword(ctx context.Context, client pb.RackManagerClient, selected []*pb.NodeInfo, test step) error {
	nodes := cloneProtoNodes(selected)
	applyEndpointOverrides(nodes, nil, test.EndpointPasswordOverrides, nil)

	response, err := client.UpdateSwitchSystemPassword(ctx, &pb.UpdateSwitchSystemPasswordRequest{Nodes: &pb.NodeSet{Nodes: nodes}, Username: test.Username, Password: test.Password})
	if err != nil {
		return err
	}
	if response.Response == nil || response.Response.JobId == "" {
		return fmt.Errorf("UpdateSwitchSystemPassword omitted job ID")
	}

	expected := test.ExpectedJobState
	if expected == "" {
		expected = "completed"
	}

	states, err := pollGeneralJob(ctx, client, response.Response.JobId, expected, "")
	if err != nil {
		return err
	}
	if err := validatePasswordJobNodes(states, test.ExpectedCompletedNodes, test.ExpectedFailedNodes); err != nil {
		return err
	}

	if expected == "completed" {
		setSwitchPasswords(selected, test.Password)
	}

	return nil
}

func makeSwitchFirmwareFiles(directories []string, size int64) error {
	created := map[string]bool{}
	for _, directory := range directories {
		if directory == "" || created[directory] {
			continue
		}
		created[directory] = true

		if err := makeSparseFile(filepath.Join(directory, switchFirmwareName), size); err != nil {
			return fmt.Errorf("create switch firmware payload: %w", err)
		}

		if err := makeSparseFile(filepath.Join(directory, "nvos-9.8.8.bin"), size); err != nil {
			return fmt.Errorf("create switch image payload: %w", err)
		}
	}
	return nil
}

func setSwitchPasswords(nodes []*pb.NodeInfo, password string) {
	for _, node := range nodes {
		if auth := node.GetHostEndpoint().GetCredentials().GetUserPass(); auth != nil {
			auth.Password = password
		}
	}
}

func cloneProtoNodes(nodes []*pb.NodeInfo) []*pb.NodeInfo {
	result := make([]*pb.NodeInfo, 0, len(nodes))
	for _, node := range nodes {
		result = append(result, proto.Clone(node).(*pb.NodeInfo))
	}

	return result
}

func applyEndpointOverrides(nodes []*pb.NodeInfo, ips, passwords map[string]string, omit []string) {
	omitted := map[string]bool{}
	for _, id := range omit {
		omitted[id] = true
	}

	for _, node := range nodes {
		if omitted[node.NodeId] {
			node.HostEndpoint.Credentials = nil
		}
		if value, ok := ips[node.NodeId]; ok {
			node.HostEndpoint.Interface.IpAddress = value
		}
		if value, ok := passwords[node.NodeId]; ok {
			if auth := node.HostEndpoint.GetCredentials().GetUserPass(); auth != nil {
				auth.Password = value
			}
		}
	}
}

func configureFabricV2(ctx context.Context, client pb.RackManagerClient, clientV2 pbv2.RackManagerV2Client, selected []*pb.NodeInfo, test step) error {
	nodes := cloneProtoNodes(selected)
	applyEndpointOverrides(nodes, test.EndpointIPOverrides, test.EndpointPasswordOverrides, test.OmitHostCredentials)
	if test.DuplicateFirstNode && len(nodes) > 0 {
		nodes = append(nodes, proto.Clone(nodes[0]).(*pb.NodeInfo))
	}
	request := &pbv2.ConfigureScaleUpFabricManagerRequest{Nodes: &pb.NodeSet{Nodes: nodes}}
	if test.PrimarySwitchNodeID != "" {
		request.PrimarySwitchNodeId = optionalString(test.PrimarySwitchNodeID)
	}
	if !test.OmitConfig {
		request.Config = &pbv2.ScaleUpFabricConfig{TopologyType: test.TopologyType}
	}

	response, err := clientV2.ConfigureScaleUpFabricManager(ctx, request)

	if test.ExpectedGRPCCode != "" {
		expected, ok := codesByName[test.ExpectedGRPCCode]
		if !ok {
			return fmt.Errorf("unknown expected gRPC code %q", test.ExpectedGRPCCode)
		}

		if status.Code(err) != expected || (test.ExpectedErrorContains != "" && !strings.Contains(status.Convert(err).Message(), test.ExpectedErrorContains)) {
			return fmt.Errorf("ConfigureScaleUpFabricManager returned %s %q, expected %s containing %q", status.Code(err), status.Convert(err).Message(), expected, test.ExpectedErrorContains)
		}

		return nil
	}

	if err != nil {
		return err
	}

	expected := test.ExpectedJobState
	if expected == "" {
		expected = "completed"
	}

	states, err := pollGeneralJob(ctx, client, response.JobId, expected, test.ExpectedErrorContains)
	if err != nil {
		return err
	}

	if len(states) == 0 || (test.ExpectedResultTopologyType == "" && test.ExpectedResultPrimarySwitchNodeID == "") {
		return nil
	}

	return validateFabricResult(states[0].ResultJson, test)
}

var codesByName = map[string]codes.Code{"INVALID_ARGUMENT": codes.InvalidArgument, "FAILED_PRECONDITION": codes.FailedPrecondition}

func checkFabricStatus(ctx context.Context, client pb.RackManagerClient, selected []*pb.NodeInfo, test step) error {
	response, err := client.GetScaleUpFabricStatus(ctx, &pb.GetScaleUpFabricStatusRequest{Nodes: &pb.NodeSet{Nodes: selected}})
	if err != nil {
		return err
	}
	if err := requireReturnCode(response.Status, expectedReturnCode(test.ExpectedStatus), "GetScaleUpFabricStatus", response.ErrorMessage); err != nil {
		return err
	}
	if test.ExpectedErrorContains != "" && !strings.Contains(response.ErrorMessage, test.ExpectedErrorContains) {
		return fmt.Errorf("fabric error %q does not contain %q", response.ErrorMessage, test.ExpectedErrorContains)
	}
	if response.FabricStatus == nil {
		if len(test.ExpectedEnabledNodes)+len(test.ExpectedDisabledNodes)+len(test.ExpectedSwitchErrorContains) > 0 {
			return fmt.Errorf("GetScaleUpFabricStatus omitted fabric status")
		}
		return nil
	}
	if test.ExpectedTopologyType != "" && response.FabricStatus.TopologyType != test.ExpectedTopologyType {
		return fmt.Errorf("fabric topology is %q, expected %q", response.FabricStatus.TopologyType, test.ExpectedTopologyType)
	}

	actual := map[string]*pb.ScaleUpFabricSwitchStatus{}
	actualIDs := make([]string, 0, len(response.FabricStatus.Switches))

	for _, item := range response.FabricStatus.Switches {
		actual[item.NodeId] = item
		actualIDs = append(actualIDs, item.NodeId)
	}

	if err := requireExactNodeIDs(selected, actualIDs, "GetScaleUpFabricStatus"); err != nil {
		return err
	}

	for _, id := range test.ExpectedEnabledNodes {
		if actual[id] == nil || !actual[id].Enabled {
			return fmt.Errorf("switch %s is not enabled", id)
		}
	}

	for _, id := range test.ExpectedDisabledNodes {
		if actual[id] == nil || actual[id].Enabled {
			return fmt.Errorf("switch %s is not disabled", id)
		}
	}

	for id, text := range test.ExpectedSwitchErrorContains {
		if actual[id] == nil || !strings.Contains(actual[id].ErrorMessage, text) {
			return fmt.Errorf("switch %s error does not contain %q", id, text)
		}
	}

	return nil
}

func expectFabricManagerStatus(ctx context.Context, client pb.RackManagerClient, selected []*pb.NodeInfo, test step) error {
	interval := time.Duration(test.RetryIntervalMillis) * time.Millisecond
	return pollWithInterval(ctx, interval, func() (bool, error) {
		response, err := client.GetScaleUpFabricStatus(ctx, &pb.GetScaleUpFabricStatusRequest{Nodes: &pb.NodeSet{Nodes: selected}})
		if err != nil {
			return false, err
		}
		if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS || response.FabricStatus == nil {
			return false, nil
		}
		if test.ExpectedTopologyType != "" && response.FabricStatus.TopologyType != test.ExpectedTopologyType {
			return false, nil
		}

		byNode := map[string]*pb.ScaleUpFabricSwitchStatus{}
		actualIDs := make([]string, 0, len(response.FabricStatus.Switches))
		for _, item := range response.FabricStatus.Switches {
			byNode[item.NodeId] = item
			actualIDs = append(actualIDs, item.NodeId)
		}
		if err := requireExactNodeIDs(selected, actualIDs, "GetScaleUpFabricStatus"); err != nil {
			return false, err
		}

		for _, node := range selected {
			item := byNode[node.NodeId]
			if item == nil || !containsJSONValue(item.FabricManagerStatus, test.ExpectedFabricManagerStatus) {
				return false, nil
			}
		}

		return true, nil
	})
}

func containsJSONValue(raw, expected string) bool {
	if expected == "" {
		return true
	}
	if raw == expected {
		return true
	}

	var value any
	if json.Unmarshal([]byte(raw), &value) != nil {
		return false
	}

	var contains func(any) bool
	contains = func(candidate any) bool {
		switch typed := candidate.(type) {
		case string:
			return typed == expected
		case []any:
			for _, item := range typed {
				if contains(item) {
					return true
				}
			}
		case map[string]any:
			for _, item := range typed {
				if contains(item) {
					return true
				}
			}
		}
		return false
	}

	return contains(value)
}

func validateFabricState(raw string, expectedEnabled *bool) error {
	if expectedEnabled == nil {
		return fmt.Errorf("expected enabled state is required")
	}
	state := struct {
		State string `json:"state"`
	}{}
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return fmt.Errorf("decode state JSON: %w", err)
	}

	expected := "disabled"
	if *expectedEnabled {
		expected = "enabled"
	}
	if state.State != expected {
		return fmt.Errorf("state is %q, expected %q", state.State, expected)
	}

	return nil
}

func readFabricStates(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo) (map[string]any, error) {
	states := make(map[string]any, len(nodes))

	for _, node := range nodes {
		response, err := client.GetScaleUpFabricState(ctx, &pb.GetScaleUpFabricStateRequest{Node: node})
		if err != nil {
			return nil, err
		}
		if err := requireReturnCode(response.Status, pb.ReturnCode_RETURN_CODE_SUCCESS, "GetScaleUpFabricState", response.ErrorMessage); err != nil {
			return nil, err
		}

		var state any
		if err := json.Unmarshal([]byte(response.StateJson), &state); err != nil {
			return nil, fmt.Errorf("decode scale-up fabric state for %s: %w", node.NodeId, err)
		}
		states[node.NodeId] = state
	}

	return states, nil
}

func validateFabricResult(raw string, test step) error {
	if raw == "" {
		return fmt.Errorf("fabric configuration job omitted result_json")
	}
	result := &pb.ScaleUpFabricStatus{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(raw), result); err != nil {
		return fmt.Errorf("decode fabric configuration result: %w", err)
	}

	if test.ExpectedResultTopologyType != "" && result.TopologyType != test.ExpectedResultTopologyType {
		return fmt.Errorf("fabric job topology is %q, expected %q", result.TopologyType, test.ExpectedResultTopologyType)
	}

	if test.ExpectedResultPrimarySwitchNodeID != "" {
		primary := ""

		for _, item := range result.Switches {
			if item.Enabled {
				if primary != "" {
					return fmt.Errorf("fabric job result contains multiple enabled primary switches")
				}
				primary = item.NodeId
			}
		}

		if primary != test.ExpectedResultPrimarySwitchNodeID {
			return fmt.Errorf("fabric job primary switch is %q, expected %q", primary, test.ExpectedResultPrimarySwitchNodeID)
		}
	}

	return nil
}

func validatePasswordJobNodes(states []*pb.JobStatus, expectedCompleted, expectedFailed []string) error {
	if expectedCompleted == nil && expectedFailed == nil {
		return nil
	}
	completed := []string{}
	failed := []string{}

	for _, state := range states {
		if state.GetNodeId() == "" {
			continue
		}

		switch state.ExecutionState {
		case pb.JobExecutionState_JOB_EXECUTION_STATE_COMPLETED:
			completed = append(completed, state.GetNodeId())
		case pb.JobExecutionState_JOB_EXECUTION_STATE_FAILED:
			failed = append(failed, state.GetNodeId())
		}
	}

	sort.Strings(completed)
	sort.Strings(failed)

	wantCompleted := append([]string(nil), expectedCompleted...)
	wantFailed := append([]string(nil), expectedFailed...)

	sort.Strings(wantCompleted)
	sort.Strings(wantFailed)

	if !slices.Equal(completed, wantCompleted) || !slices.Equal(failed, wantFailed) {
		return fmt.Errorf("password job child outcomes completed=%v failed=%v, expected completed=%v failed=%v", completed, failed, wantCompleted, wantFailed)
	}

	return nil
}

func switchHostNegative(ctx context.Context, client pb.RackManagerClient, selected []*pb.NodeInfo, firmwareDir string) (resultErr error) {
	if len(selected) == 0 {
		return fmt.Errorf("switch credential negative test requires at least one switch")
	}

	good := proto.Clone(selected[0]).(*pb.NodeInfo)
	bad := proto.Clone(good).(*pb.NodeInfo)
	bad.HostEndpoint.Credentials.GetUserPass().Password = "invalid-rms-test-password"

	registrationDeleted := false

	defer func() {
		if !registrationDeleted {
			return
		}

		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), switchRegistrationRestoreTimeout)
		defer cancel()

		if err := restoreSwitchRegistration(cleanupCtx, client, good); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("restore switch registration after credential test: %w", err))
		}
	}()

	deleted, err := client.DeleteNode(ctx, &pb.DeleteNodeRequest{RackId: good.RackId, NodeId: good.NodeId})
	if err != nil {
		return fmt.Errorf("delete switch registration for credential test: %w", err)
	}
	if err := requireOperation(deleted.Response); err != nil {
		return fmt.Errorf("delete switch registration for credential test: %w", err)
	}

	registrationDeleted = true

	created, err := client.CreateNodes(ctx, &pb.CreateNodesRequest{Nodes: &pb.NodeSet{Nodes: []*pb.NodeInfo{bad}}})
	if err != nil {
		return fmt.Errorf("register switch with invalid credentials: %w", err)
	}
	if err := requireOperation(created.Response); err != nil {
		return fmt.Errorf("register switch with invalid credentials: %w", err)
	}

	failed := map[string]bool{}

	if response, err := client.ListSwitchFirmware(ctx, &pb.ListSwitchFirmwareRequest{RackId: bad.RackId, NodeId: bad.NodeId, ComponentType: pb.SwitchFirmwareComponentType_SWITCH_FIRMWARE_COMPONENT_TYPE_BMC}); err != nil || response.Status == pb.ReturnCode_RETURN_CODE_FAILURE {
		failed["NVUE firmware read"] = true
	}

	if response, err := client.SetScaleUpFabricTelemetryInterfaceState(ctx, &pb.SetScaleUpFabricTelemetryInterfaceStateRequest{Node: bad, Enable: true}); err != nil || response.Status == pb.ReturnCode_RETURN_CODE_FAILURE {
		failed["SSH telemetry update"] = true
	}

	if response, err := client.PushSwitchFirmware(ctx, &pb.PushSwitchFirmwareRequest{RackId: bad.RackId, NodeId: bad.NodeId, ComponentType: pb.SwitchFirmwareComponentType_SWITCH_FIRMWARE_COMPONENT_TYPE_BMC, Filename: switchFirmwareName, LocalFilePath: filepath.Join(firmwareDir, switchFirmwareName)}); err != nil || response.Status == pb.ReturnCode_RETURN_CODE_FAILURE {
		failed["SFTP firmware push"] = true
	}

	var testErr error

	for _, operation := range []string{"NVUE firmware read", "SSH telemetry update", "SFTP firmware push"} {
		if !failed[operation] {
			testErr = errors.Join(testErr, fmt.Errorf("bad switch credentials did not fail %s", operation))
		}
	}

	if err := ctx.Err(); err != nil {
		testErr = errors.Join(testErr, fmt.Errorf("run switch credential negative test: %w", err))
	}

	return testErr
}

func restoreSwitchRegistration(ctx context.Context, client pb.RackManagerClient, node *pb.NodeInfo) error {
	var restoreErr error

	deleted, err := client.DeleteNode(ctx, &pb.DeleteNodeRequest{RackId: node.RackId, NodeId: node.NodeId})
	if err != nil {
		restoreErr = errors.Join(restoreErr, fmt.Errorf("delete temporary switch registration: %w", err))
	} else if err := requireOperation(deleted.Response); err != nil {
		restoreErr = errors.Join(restoreErr, fmt.Errorf("delete temporary switch registration: %w", err))
	}

	created, err := client.CreateNodes(ctx, &pb.CreateNodesRequest{Nodes: &pb.NodeSet{Nodes: []*pb.NodeInfo{node}}})
	if err != nil {
		restoreErr = errors.Join(restoreErr, fmt.Errorf("restore original switch registration: %w", err))
	} else if err := requireOperation(created.Response); err != nil {
		restoreErr = errors.Join(restoreErr, fmt.Errorf("restore original switch registration: %w", err))
	}

	return restoreErr
}

func firmwareObjectLifecycle(ctx context.Context, client pb.RackManagerClient, nodes []*pb.NodeInfo, rackID, firmwareDir string, test step) error {
	imagePath := filepath.Join(firmwareDir, "nvos-9.8.8.bin")

	config, err := json.Marshal(map[string]any{
		"ProductName": "VRNVL72",
		"Milestones": []any{
			map[string]any{
				"Name": "ci",
				"BoardSKUs": []any{
					map[string]any{
						"Name": "VR NVL72 switch",
						"Type": "Switch Tray",
						"Components": map[string]any{
							"Software": []any{
								map[string]any{
									"Component": "NVOS",
									"Version":   "9.8.8",
									"Type":      "prod",
									"Locations": []any{
										map[string]any{
											"Location":     imagePath,
											"LocationType": "file",
											"PackageName":  "VRNVL72_NVOS",
										},
									},
								},
							},
						},
					},
				},
			},
		},
	})
	if err != nil {
		return err
	}

	add, err := client.AddFirmwareObject(ctx, &pb.AddFirmwareObjectRequest{ConfigJson: string(config), HardwareType: test.HardwareType, SetDefault: true})
	if err != nil {
		return err
	}

	objectID := add.Object.GetId()
	if objectID == "" {
		objectID = test.ObjectID
	}

	got, err := client.GetFirmwareObject(ctx, &pb.GetFirmwareObjectRequest{Id: objectID})
	if err != nil {
		return err
	}
	if got.Object == nil {
		return fmt.Errorf("GetFirmwareObject omitted object")
	}

	availabilityCtx, cancelAvailability := phaseContext(ctx, test.ObjectAvailabilityTimeoutSeconds)
	if err := poll(availabilityCtx, func() (bool, error) {
		response, callErr := client.GetFirmwareObject(availabilityCtx, &pb.GetFirmwareObjectRequest{Id: objectID})
		if callErr != nil {
			return false, callErr
		}
		return response.Object != nil && response.Object.Available, nil
	}); err != nil {
		cancelAvailability()
		return fmt.Errorf("wait for firmware object %s: %w", objectID, err)
	}

	cancelAvailability()

	listed, err := client.ListFirmwareObjects(ctx, &pb.ListFirmwareObjectsRequest{})
	if err != nil {
		return err
	}
	if len(listed.Objects) == 0 {
		return fmt.Errorf("ListFirmwareObjects returned no objects")
	}

	defaultObject, err := client.SetDefaultFirmwareObject(ctx, &pb.SetDefaultFirmwareObjectRequest{ObjectId: objectID})
	if err != nil {
		return err
	}
	if defaultObject.Object == nil || !defaultObject.Object.IsDefault {
		return fmt.Errorf("SetDefaultFirmwareObject did not mark %s as default", objectID)
	}

	stored, err := client.ApplyStoredSwitchSystemImage(ctx, &pb.ApplyStoredSwitchSystemImageRequest{
		RackId:       rackID,
		ObjectId:     objectID,
		SoftwareType: "prod",
		HardwareType: test.HardwareType,
		Nodes:        &pb.NodeSet{Nodes: nodes},
	})
	if err != nil {
		return err
	}
	if err := requireBatch(stored.Response); err != nil {
		return err
	}

	storedJobs, err := requireSwitchImageJobsFor(nodes, stored.Jobs, "ApplyStoredSwitchSystemImage")
	if err != nil {
		return err
	}

	storedParentCtx, cancelStoredParent := phaseContext(ctx, test.FirmwareJobTimeoutSeconds)
	if _, err := pollGeneralJob(storedParentCtx, client, stored.Response.JobId, "completed", ""); err != nil {
		cancelStoredParent()
		return err
	}
	cancelStoredParent()

	storedImagesCtx, cancelStoredImages := phaseContext(ctx, test.SwitchImageJobTimeoutSeconds)
	if err := pollSwitchImageJobs(storedImagesCtx, client, storedJobs, ""); err != nil {
		cancelStoredImages()
		return err
	}

	cancelStoredImages()

	ephemeral, err := client.ApplySwitchSystemImage(ctx, &pb.ApplySwitchSystemImageRequest{
		RackId:       rackID,
		ConfigJson:   string(config),
		SoftwareType: "prod",
		HardwareType: test.HardwareType,
		Nodes:        &pb.NodeSet{Nodes: nodes},
	})
	if err != nil {
		return err
	}
	if err := requireBatch(ephemeral.Response); err != nil {
		return err
	}

	ephemeralJobs, err := requireSwitchImageJobsFor(nodes, ephemeral.Jobs, "ApplySwitchSystemImage")
	if err != nil {
		return err
	}

	ephemeralParentCtx, cancelEphemeralParent := phaseContext(ctx, test.FirmwareJobTimeoutSeconds)
	if _, err := pollGeneralJob(ephemeralParentCtx, client, ephemeral.Response.JobId, "completed", ""); err != nil {
		cancelEphemeralParent()
		return err
	}

	cancelEphemeralParent()

	ephemeralImagesCtx, cancelEphemeralImages := phaseContext(ctx, test.SwitchImageJobTimeoutSeconds)
	if err := pollSwitchImageJobs(ephemeralImagesCtx, client, ephemeralJobs, ""); err != nil {
		cancelEphemeralImages()
		return err
	}
	cancelEphemeralImages()

	history, err := client.GetFirmwareObjectHistory(ctx, &pb.GetFirmwareObjectHistoryRequest{ObjectId: objectID, RackIds: []string{rackID}})
	if err != nil {
		return err
	}
	if len(history.Records) == 0 {
		return fmt.Errorf("GetFirmwareObjectHistory returned no records for %s", objectID)
	}

	deleted, err := client.DeleteFirmwareObject(ctx, &pb.DeleteFirmwareObjectRequest{Id: objectID})
	if err != nil {
		return err
	}

	return requireOperation(deleted.Response)
}

func phaseContext(parent context.Context, timeoutSeconds int) (context.Context, context.CancelFunc) {
	if timeoutSeconds <= 0 {
		return parent, func() {}
	}

	return context.WithTimeout(parent, time.Duration(timeoutSeconds)*time.Second)
}
