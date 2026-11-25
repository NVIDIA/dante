// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pb "github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/runnerpb"
	pbv2 "github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/runnerpbv2"
)

type rmsClients struct {
	primary           pb.RackManagerClient
	secure            pb.RackManagerClient
	primaryV2         pbv2.RackManagerV2Client
	secureV2          pbv2.RackManagerV2Client
	firmwareDir       string
	secureFirmwareDir string
}

// Run executes the complete procedure or one selected group and writes parseable step results.
func Run(ctx context.Context, config Config) error {
	steps, err := loadSteps(config.ProcedurePath, config.Group)
	if err != nil {
		return err
	}
	nodes, err := loadRackNodes(config.TopologyPath, config.RackLabel, config.RackID)
	if err != nil {
		return err
	}
	primaryConnection, err := grpc.NewClient(config.PrimaryTarget, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("connect to primary RMS: %w", err)
	}
	defer primaryConnection.Close()
	secureConnection, err := grpc.NewClient(config.SecureTarget, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("connect to switch mTLS RMS: %w", err)
	}
	defer secureConnection.Close()
	clients := rmsClients{
		primary:           pb.NewRackManagerClient(primaryConnection),
		secure:            pb.NewRackManagerClient(secureConnection),
		primaryV2:         pbv2.NewRackManagerV2Client(primaryConnection),
		secureV2:          pbv2.NewRackManagerV2Client(secureConnection),
		firmwareDir:       config.FirmwareDir,
		secureFirmwareDir: config.SecureFirmwareDir,
	}

	var failures []error

	for index := 0; index < len(steps); {
		end := index + 1
		if steps[index].parallelGroup != 0 {
			for end < len(steps) && steps[end].parallelGroup == steps[index].parallelGroup {
				end++
			}
		}

		results := runStepBatch(ctx, config, clients, nodes, steps[index:end], index, len(steps))
		for offset, result := range results {
			testNumber := index + offset + 1
			test := steps[index+offset]
			if result.err != nil {
				fmt.Fprintf(os.Stdout, "[%d/%d] %s: failed in %s: %s\n", testNumber, len(steps), test.Label, result.duration, result.err)
				failures = append(failures, fmt.Errorf("test %d %s: %w", testNumber, test.Label, result.err))

				continue
			}

			fmt.Fprintf(os.Stdout, "[%d/%d] %s: ok in %s\n", testNumber, len(steps), test.Label, result.duration)
		}

		index = end
	}

	return errors.Join(failures...)
}

type stepResult struct {
	duration time.Duration
	err      error
}

func runStepBatch(ctx context.Context, config Config, clients rmsClients, nodes rackNodes, steps []step, base, total int) []stepResult {
	results := make([]stepResult, len(steps))
	var group sync.WaitGroup

	for index, test := range steps {
		fmt.Fprintf(os.Stdout, "[%d/%d] %s\n", base+index+1, total, test.Label)

		group.Add(1)
		go func() {
			defer group.Done()

			started := time.Now()

			testCtx := ctx
			cancel := func() {}
			if timeout := testTimeout(test, config.RequestTimeout); timeout > 0 {
				testCtx, cancel = context.WithTimeout(ctx, timeout)
			}

			results[index].err = execute(testCtx, clients, nodes, config.RackID, test)

			cancel()

			results[index].duration = time.Since(started).Round(time.Millisecond)
		}()
	}

	group.Wait()

	return results
}

func testTimeout(test step, fallback time.Duration) time.Duration {
	if test.Action == "firmware_object_lifecycle" {
		phaseTimeout := time.Duration(test.ObjectAvailabilityTimeoutSeconds) * time.Second
		phaseTimeout += 2 * time.Duration(test.FirmwareJobTimeoutSeconds) * time.Second
		phaseTimeout += 2 * time.Duration(test.SwitchImageJobTimeoutSeconds) * time.Second
		if phaseTimeout > 0 {
			return phaseTimeout + fallback
		}
	}

	if test.PollTimeoutSeconds > 0 {
		return time.Duration(test.PollTimeoutSeconds) * time.Second
	}

	if test.TimeoutSeconds > 0 {
		return time.Duration(test.TimeoutSeconds) * time.Second
	}
	return fallback
}

func execute(ctx context.Context, clients rmsClients, nodes rackNodes, rackID string, test step) error {
	client := clients.primary
	if test.RMSInstance == "secure_switch" {
		client = clients.secure
	}
	selected, err := nodes.selectNodes(test.Nodes)
	if test.Nodes == "" {
		selected = nil
		err = nil
	}
	if err != nil {
		return err
	}

	switch test.Action {
	case "get_version":
		_, err := client.GetVersion(ctx, &pb.GetVersionRequest{})
		return err
	case "cleanup_registered_nodes":
		return cleanupInventory(ctx, client)
	case "create_nodes":
		response, err := client.CreateNodes(ctx, &pb.CreateNodesRequest{Nodes: &pb.NodeSet{Nodes: selected}})
		if err != nil {
			return err
		}
		if err := requireOperation(response.Response); err != nil {
			return err
		}
		if test.ExpectedSuccessful != nil {
			if response.Stats == nil {
				return fmt.Errorf("CreateNodes omitted operation statistics")
			}
			if actual := int(response.Stats.SuccessfulNodes); actual != *test.ExpectedSuccessful {
				return fmt.Errorf("CreateNodes reported %d successful nodes, expected %d", actual, *test.ExpectedSuccessful)
			}
		}
		return nil
	case "batch_get_power_state":
		response, err := client.BatchGetPowerState(ctx, &pb.BatchGetPowerStateRequest{Nodes: &pb.NodeSet{Nodes: selected}})
		if err != nil {
			return err
		}
		if err := requireBatch(response.Response); err != nil {
			return err
		}
		if err := requireExactNodeIDs(selected, powerStateNodeIDs(response.NodePowerStates), "BatchGetPowerState"); err != nil {
			return err
		}

		for _, state := range response.NodePowerStates {
			if test.Expected != "" && state.Pstate != test.Expected {
				return fmt.Errorf("node %s power state is %s, expected %s", state.NodeId, state.Pstate, test.Expected)
			}
		}
		return nil
	case "batch_set_power_state":
		operation, err := powerOperation(test.Operation)
		if err != nil {
			return err
		}
		response, err := client.BatchSetPowerState(ctx, &pb.BatchSetPowerStateRequest{Nodes: &pb.NodeSet{Nodes: selected}, Operation: operation})
		if err != nil {
			return err
		}
		return requireBatch(response.Response)
	case "get_power_state":
		for _, node := range selected {
			response, err := client.GetPowerState(ctx, &pb.GetPowerStateRequest{RackId: rackID, NodeId: node.NodeId})
			if err != nil {
				return err
			}
			if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS {
				return fmt.Errorf("GetPowerState failed for %s", node.NodeId)
			}
			if test.Expected != "" && response.Pstate != test.Expected {
				return fmt.Errorf("node %s power state is %s, expected %s", node.NodeId, response.Pstate, test.Expected)
			}
		}
		return nil
	case "set_power_state":
		operation, err := powerOperation(test.Operation)
		if err != nil {
			return err
		}
		for _, node := range selected {
			response, err := client.SetPowerState(ctx, &pb.SetPowerStateRequest{RackId: rackID, NodeId: node.NodeId, Operation: operation})
			if err != nil {
				return err
			}
			if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS {
				return fmt.Errorf("SetPowerState failed for %s", node.NodeId)
			}
		}
		return nil
	case "get_node_device_info":
		for _, node := range selected {
			response, err := client.GetNodeDeviceInfo(ctx, &pb.GetNodeDeviceInfoRequest{RackId: rackID, NodeId: node.NodeId})
			if err != nil {
				return err
			}
			if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS {
				return fmt.Errorf("GetNodeDeviceInfo failed for %s: %s", node.NodeId, response.Message)
			}
		}
		return nil
	case "list_node_device_info_by_node_type":
		nodeType, err := nodeType(test.NodeType)
		if err != nil {
			return err
		}
		response, err := client.ListNodeDeviceInfoByNodeType(ctx, &pb.ListNodeDeviceInfoByNodeTypeRequest{RackId: rackID, NodeType: nodeType})
		if err != nil {
			return err
		}
		if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS {
			return fmt.Errorf("ListNodeDeviceInfoByNodeType failed: %s", response.Message)
		}
		expectedNodes := nodes.computes
		if nodeType == pb.NodeType_SWITCH_VRNVL72_NVIDIA {
			expectedNodes = nodes.switches
		}
		return requireExactNodeIDs(expectedNodes, deviceInfoNodeIDs(response.NodeDeviceDetails), "ListNodeDeviceInfoByNodeType")
	case "batch_get_node_device_info":
		response, err := client.BatchGetNodeDeviceInfo(ctx, &pb.BatchGetNodeDeviceInfoRequest{Nodes: &pb.NodeSet{Nodes: selected}})
		if err != nil {
			return err
		}
		if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS {
			return fmt.Errorf("BatchGetNodeDeviceInfo failed: %s", response.Message)
		}
		return requireExactNodeIDs(selected, deviceInfoNodeIDs(response.NodeDeviceDetails), "BatchGetNodeDeviceInfo")
	case "batch_get_firmware_inventory":
		response, err := client.BatchGetFirmwareInventory(ctx, &pb.BatchGetFirmwareInventoryRequest{Nodes: &pb.NodeSet{Nodes: selected}})
		if err != nil {
			return err
		}
		if err := requireBatch(response.Response); err != nil {
			return err
		}
		return requireExactNodeIDs(selected, firmwareInventoryNodeIDs(response.Nodes), "BatchGetFirmwareInventory")
	case "get_rack_firmware_inventory":
		response, err := client.GetRackFirmwareInventory(ctx, &pb.GetRackFirmwareInventoryRequest{RackId: rackID})
		if err != nil {
			return err
		}
		if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS {
			return fmt.Errorf("GetRackFirmwareInventory failed")
		}
		return requireExactNodeIDs(selected, firmwareInventoryNodeIDs(response.Nodes), "GetRackFirmwareInventory")
	default:
		return executeExtended(ctx, clients, nodes, rackID, test)
	}
}

func powerStateNodeIDs(states []*pb.NodePowerState) []string {
	ids := make([]string, 0, len(states))
	for _, state := range states {
		ids = append(ids, state.GetNodeId())
	}
	return ids
}

func deviceInfoNodeIDs(details []*pb.NodeDeviceInfo) []string {
	ids := make([]string, 0, len(details))
	for _, detail := range details {
		ids = append(ids, detail.GetNodeId())
	}
	return ids
}

func firmwareInventoryNodeIDs(inventories []*pb.NodeFirmwareInventory) []string {
	ids := make([]string, 0, len(inventories))
	for _, inventory := range inventories {
		ids = append(ids, inventory.GetNodeId())
	}
	return ids
}

func requireExactNodeIDs(expected []*pb.NodeInfo, actual []string, operation string) error {
	want := make(map[string]bool, len(expected))
	for _, node := range expected {
		want[node.GetNodeId()] = true
	}
	seen := make(map[string]bool, len(actual))
	for _, id := range actual {
		if id == "" {
			return fmt.Errorf("%s returned an empty node ID", operation)
		}
		if seen[id] {
			return fmt.Errorf("%s returned duplicate node %s", operation, id)
		}
		if !want[id] {
			return fmt.Errorf("%s returned unexpected node %s", operation, id)
		}
		seen[id] = true
	}
	for id := range want {
		if !seen[id] {
			return fmt.Errorf("%s omitted node %s", operation, id)
		}
	}
	return nil
}

func cleanupInventory(ctx context.Context, client pb.RackManagerClient) error {
	inventory, err := client.ListNodeInventory(ctx, &pb.ListNodeInventoryRequest{})
	if err != nil {
		return err
	}

	for _, node := range inventory.Nodes {
		response, err := client.DeleteNode(ctx, &pb.DeleteNodeRequest{RackId: node.RackId, NodeId: node.NodeId})
		if err != nil {
			return err
		}
		if err := requireOperation(response.Response); err != nil {
			return err
		}
	}
	return nil
}

func requireOperation(response *pb.OperationResponse) error {
	if response == nil {
		return fmt.Errorf("RMS response omitted operation status")
	}
	if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS {
		return fmt.Errorf("RMS operation failed: %s", response.Message)
	}
	return nil
}

func requireBatch(response *pb.NodeBatchResponse) error {
	if response == nil {
		return fmt.Errorf("RMS response omitted batch status")
	}
	if response.Status != pb.ReturnCode_RETURN_CODE_SUCCESS {
		return fmt.Errorf("RMS batch operation failed: %s", response.Message)
	}
	return nil
}

func powerOperation(value string) (pb.PowerOperation, error) {
	operation, ok := pb.PowerOperation_value[value]
	if !ok {
		return pb.PowerOperation_POWER_OPERATION_UNSPECIFIED, fmt.Errorf("unknown RMS power operation %q", value)
	}
	return pb.PowerOperation(operation), nil
}

func nodeType(value string) (pb.NodeType, error) {
	typeValue, ok := pb.NodeType_value[value]
	if !ok {
		return pb.NodeType_NODE_TYPE_UNSPECIFIED, fmt.Errorf("unknown RMS node type %q", value)
	}
	return pb.NodeType(typeValue), nil
}
