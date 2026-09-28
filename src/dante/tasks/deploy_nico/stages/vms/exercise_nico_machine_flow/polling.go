// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

// Session initialization can race an endpoint forward restarting after a
// rollout. OpenMachineFlow only authenticates and reads current identities;
// machine mutations begin after this bounded polling has succeeded.
func (t stage) pollMachineFlowSession(ctx context.Context, interval time.Duration, result *types.Result, open func(context.Context) (machineFlowSession, []nico.LifecycleOperationResult, error)) (machineFlowSession, error) {
	for {
		session, operations, err := open(ctx)
		if err == nil {
			appendOperations(result, operations...)
			recordTransition(result, "session", "nico-rest", "Initialized", "Authenticated machine-flow session ready")
			return session, nil
		}
		if !nico.IsRetryableMachineFlowReadError(err) {
			appendOperations(result, operations...)
			return nil, err
		}
		if recordTransition(result, "session", "nico-rest", "WaitingForEndpoint", err.Error()) {
			appendOperations(result, operations...)
		}
		if waitErr := waitForPoll(ctx, interval); waitErr != nil {
			return nil, pollingTimeout("NICo machine-flow session initialization", result.Transitions, waitErr)
		}
	}
}

func (t stage) pollSite(ctx context.Context, interval time.Duration, result *types.Result, api machineFlowSession, name string) (nico.MachineFlowSite, error) {
	for {
		site, operation, err := api.FindSite(ctx, name)
		if err == nil && site.Status == "Registered" {
			appendOperations(result, operation)
			recordTransition(result, "site", site.ID, "Registered", site.Name)
			return site, nil
		}
		if err != nil && !nico.IsRetryableMachineFlowReadError(err) {
			appendOperations(result, operation)
			return nico.MachineFlowSite{}, err
		}
		if err == nil {
			if recordTransition(result, "site", site.ID, "WaitingForRegistration", fmt.Sprintf("Site status is %q; waiting for Registered before Expected Machine enrollment", site.Status)) {
				appendOperations(result, operation)
			}
		} else {
			if recordTransition(result, "site", name, "WaitingForVisibility", err.Error()) {
				appendOperations(result, operation)
			}
		}
		if waitErr := waitForPoll(ctx, interval); waitErr != nil {
			return nico.MachineFlowSite{}, pollingTimeout("NICo Site "+name+" registration", result.Transitions, waitErr)
		}
	}
}

func (t stage) pollExpectedMachineAssociations(ctx context.Context, interval time.Duration, result *types.Result, api machineFlowSession) error {
	pending := make(map[int]bool, len(result.ExpectedMachines))
	for index := range result.ExpectedMachines {
		pending[index] = result.ExpectedMachines[index].MachineID == ""
		if !pending[index] {
			recordTransition(result, "expected-machine", result.ExpectedMachines[index].ID, "Associated", result.ExpectedMachines[index].MachineID)
		}
	}
	for {
		remaining := 0
		for index := range result.ExpectedMachines {
			if !pending[index] {
				continue
			}
			remaining++
			expected, operation, err := api.GetExpectedMachine(ctx, result.ExpectedMachines[index].ID)
			if err != nil {
				if nico.IsRetryableMachineFlowReadError(err) {
					if recordTransition(result, "expected-machine", result.ExpectedMachines[index].ID, "ObservationRetry", err.Error()) {
						appendOperations(result, operation)
					}
					continue
				}
				appendOperations(result, operation)
				return fmt.Errorf("observe Expected Machine %s: %w", result.ExpectedMachines[index].Name, err)
			}
			machineID := strings.TrimSpace(expected.MachineID)
			candidateID := strings.TrimSpace(result.ExpectedMachines[index].CoreMachineCandidateID)
			if machineID == "" {
				if candidateID == "" {
					recordTransition(result, "expected-machine", expected.ID, "WaitingForMachineID", "NICo discovery has not associated a Machine")
					continue
				}
				machines, listOperation, listErr := api.ListMachines(ctx)
				listOperation.Name = "resolve-machine-association-by-identity"
				if listErr != nil {
					if nico.IsRetryableMachineFlowReadError(listErr) {
						if recordTransition(result, "expected-machine", expected.ID, "ObservationRetry", listErr.Error()) {
							appendOperations(result, listOperation)
						}
						continue
					}
					appendOperations(result, listOperation)
					return fmt.Errorf("list REST Machines for Expected Machine %s identity resolution: %w", result.ExpectedMachines[index].Name, listErr)
				}
				matches := matchingRESTMachines(result, index, machines)
				if len(matches) == 0 {
					message := "no REST Machine has the matching Site and chassis/BMC identity; validated Core candidate " + candidateID
					if recordTransition(result, "expected-machine", expected.ID, "WaitingForMachineVisibility", message) {
						listOperation.ActualTerminal = "No matching REST Machine"
						appendOperations(result, listOperation)
					}
					continue
				}
				if len(matches) != 1 {
					identityErr := fmt.Errorf("NICo Expected Machine %s identity matched %d REST Machines; expected exactly one", expected.ID, len(matches))
					listOperation.Passed = false
					listOperation.Message = identityErr.Error()
					appendOperations(result, listOperation)
					return identityErr
				}
				machineID = strings.TrimSpace(matches[0].ID)
				listOperation.ResourceType, listOperation.ResourceID = "machine", machineID
				listOperation.ExpectedTerminal = []string{"One Machine matching Site and chassis/BMC identity"}
				listOperation.ActualTerminal = "Unique Machine identity confirmed"
				appendOperations(result, listOperation)
				recordTransition(result, "expected-machine", expected.ID, "AssociatedByIdentity", machineID)
			} else {
				operation.ResourceType, operation.ResourceID = "expected-machine", expected.ID
				operation.ActualTerminal = "Associated with Machine " + machineID
				appendOperations(result, operation)
				recordTransition(result, "expected-machine", expected.ID, "Associated", machineID)
			}
			result.ExpectedMachines[index].MachineID = machineID
			pending[index] = false
			remaining--
		}
		if remaining == 0 {
			return nil
		}
		if err := waitForPoll(ctx, interval); err != nil {
			return pollingTimeout("Expected Machine association", result.Transitions, err)
		}
	}
}

func matchingRESTMachines(result *types.Result, index int, machines []nico.MachineFlowMachine) []nico.MachineFlowMachine {
	expected := result.ExpectedMachines[index]
	expectedSerial := strings.TrimSpace(expected.ChassisSerial)
	expectedBMCMAC := strings.TrimSpace(expected.BMCMACAddress)
	matches := make([]nico.MachineFlowMachine, 0, 1)
	for _, machine := range machines {
		if strings.TrimSpace(machine.ID) == "" || strings.TrimSpace(machine.SiteID) != strings.TrimSpace(result.SiteID) {
			continue
		}
		serialMatches := false
		for _, serial := range []string{machine.SerialNumber, machine.Metadata.DMIData.ProductSerial, machine.Metadata.DMIData.ChassisSerial} {
			if expectedSerial != "" && strings.TrimSpace(serial) == expectedSerial {
				serialMatches = true
				break
			}
		}
		bmcMatches := expectedBMCMAC != "" && strings.EqualFold(strings.TrimSpace(machine.Metadata.BMCInfo.MACAddress), expectedBMCMAC)
		if serialMatches || bmcMatches {
			matches = append(matches, machine)
		}
	}
	return matches
}

type expectedMachineLinkObserver func(context.Context) ([]nico.LinkedExpectedMachine, error)

func (t stage) pollExpectedMachineCoreLinks(ctx context.Context, interval time.Duration, result *types.Result, observe expectedMachineLinkObserver) error {
	pending := make(map[string]bool, len(result.ExpectedMachines))
	for _, expected := range result.ExpectedMachines {
		pending[expected.ID] = true
	}
	for {
		if err := ctx.Err(); err != nil {
			return pollingTimeout("NICo Core Expected Machine linkage", result.Transitions, err)
		}
		links, err := observe(ctx)
		if err != nil {
			if !nico.IsRetryableForgeReadError(err) {
				return fmt.Errorf("observe NICo Core Expected Machine links: %w", err)
			}
			recordTransition(result, "core", "nico-api", "ObservationRetry", err.Error())
			if waitErr := waitForPoll(ctx, interval); waitErr != nil {
				return pollingTimeout("NICo Core Expected Machine linkage", result.Transitions, waitErr)
			}
			continue
		}
		byExpectedID := make(map[string]nico.LinkedExpectedMachine, len(links))
		for _, link := range links {
			byExpectedID[strings.TrimSpace(link.ExpectedMachineID)] = link
		}
		remaining := 0
		for index := range result.ExpectedMachines {
			expected := result.ExpectedMachines[index]
			if !pending[expected.ID] {
				continue
			}
			link, exists := byExpectedID[expected.ID]
			if !exists {
				remaining++
				recordTransition(result, "expected-machine", expected.ID, "WaitingForCoreMachineLink", "Site Explorer has not linked a Core Machine candidate")
				continue
			}
			if link.BMCMACAddress != "" && !strings.EqualFold(strings.TrimSpace(link.BMCMACAddress), strings.TrimSpace(expected.BMCMACAddress)) {
				return fmt.Errorf("NICo Core linked Expected Machine %s to BMC MAC %s, want %s", expected.ID, link.BMCMACAddress, expected.BMCMACAddress)
			}
			if link.ChassisSerialNumber != "" && strings.TrimSpace(link.ChassisSerialNumber) != strings.TrimSpace(expected.ChassisSerial) {
				return fmt.Errorf("NICo Core linked Expected Machine %s to chassis serial %s, want %s", expected.ID, link.ChassisSerialNumber, expected.ChassisSerial)
			}
			if strings.TrimSpace(link.MachineID) == "" {
				remaining++
				recordTransition(result, "expected-machine", expected.ID, "WaitingForCoreMachineLink", "Core link has no Machine candidate")
				continue
			}
			pending[expected.ID] = false
			result.ExpectedMachines[index].CoreMachineCandidateID = strings.TrimSpace(link.MachineID)
			recordTransition(result, "expected-machine", expected.ID, "CoreMachineLinked", link.MachineID)
		}
		if remaining == 0 {
			return nil
		}
		if err := waitForPoll(ctx, interval); err != nil {
			return pollingTimeout("NICo Core Expected Machine linkage", result.Transitions, err)
		}
	}
}

func (t stage) pollMachineReady(ctx context.Context, interval time.Duration, result *types.Result, api machineFlowSession, machineID, operationName string) error {
	for {
		machine, operation, err := api.GetMachine(ctx, machineID)
		operation.Name = operationName
		if err != nil {
			if nico.IsRetryableMachineFlowReadError(err) {
				if recordTransition(result, "machine", machineID, "ObservationRetry", err.Error()) {
					appendOperations(result, operation)
				}
			} else {
				appendOperations(result, operation)
				return fmt.Errorf("observe NICo Machine %s readiness: %w", machineID, err)
			}
		} else {
			state := strings.TrimSpace(machine.Status)
			if state == "" {
				state = "Unknown"
			}
			recordTransition(result, "machine", machineID, state, machineStatusMessage(machine))
			switch state {
			case "Ready":
				operation.ExpectedTerminal, operation.ActualTerminal = []string{"Ready"}, "Ready"
				appendOperations(result, operation)
				return nil
			case "Error", "Decommissioned":
				// REST reports PreventAllocations health alerts as Error even
				// during normal host initialization and power transitions. Keep
				// observing the real status until Ready or the existing deadline;
				// other Error causes (for example failed attestation) stay terminal.
				if state == "Error" && machineHasAllocationHealthAlert(machine) {
					break
				}
				operation.Passed, operation.Message = false, machineStatusMessage(machine)
				appendOperations(result, operation)
				return fmt.Errorf("NICo Machine %s entered terminal state %s: %s", machineID, state, operation.Message)
			}
		}
		if err := waitForPoll(ctx, interval); err != nil {
			return pollingTimeout("NICo Machine "+machineID+" readiness", result.Transitions, err)
		}
	}
}

func machineHasAllocationHealthAlert(machine nico.MachineFlowMachine) bool {
	if len(machine.StatusHistory) == 0 {
		return false
	}
	current := machine.StatusHistory[0]
	// Match the REST API's MachinePreventAllocationStatusMessage exactly.
	// An old health entry must not hide a different current Error reason.
	return strings.TrimSpace(current.Status) == "Error" &&
		strings.TrimSpace(current.Message) == "Machine has one or more health probe alerts that prevents allocation"
}

func (t stage) pollDPUEnrollment(ctx context.Context, interval time.Duration, result *types.Result, vm machineFlowVM, numbers []int) error {
	pending := make(map[int]bool, len(numbers))
	for _, number := range numbers {
		pending[number] = true
	}
	for {
		remaining := 0
		for _, number := range numbers {
			if !pending[number] {
				continue
			}
			remaining++
			observation, err := vm.ObserveDPUAgent(result.WorkingDirectory, number)
			resourceID := fmt.Sprintf("nico-local-dpu-%d", number)
			if err != nil || !observation.Ready || strings.TrimSpace(observation.MachineID) == "" {
				message := "DPU agent has not enrolled"
				if err != nil {
					message = err.Error()
				}
				recordTransition(result, "dpu-vm", resourceID, "WaitingForEnrollment", message)
				continue
			}
			pending[number] = false
			remaining--
			result.DPUAgents = append(result.DPUAgents, types.DPUAgentObservation{
				Number: observation.Number, Name: observation.Name,
				MachineID: observation.MachineID, Ready: observation.Ready,
			})
			recordTransition(result, "dpu-vm", resourceID, "Enrolled", observation.MachineID)
			operation := localOperation("verify-dpu-agent-enrollment", "VM", "vm://"+resourceID, "Enrolled")
			operation.ResourceType, operation.ResourceID = "dpu-machine", observation.MachineID
			result.Operations = append(result.Operations, operation)
		}
		if remaining == 0 {
			return nil
		}
		if err := waitForPoll(ctx, interval); err != nil {
			return pollingTimeout("DPU agent enrollment", result.Transitions, err)
		}
	}
}

func (t stage) pollHostReboot(ctx context.Context, interval time.Duration, result *types.Result, vm machineFlowVM, number int, previousBootID, machineID string) (nico_vm.HostBootObservation, error) {
	resourceID := fmt.Sprintf("nico-local-host-%d", number)
	for {
		observation, err := vm.ObserveHostBoot(result.WorkingDirectory, number, previousBootID)
		if err != nil {
			recordTransition(result, "host-vm", resourceID, "Rebooting", err.Error())
		} else if observation.BootID == previousBootID {
			recordTransition(result, "host-vm", resourceID, "WaitingForNewBoot", previousBootID)
		} else if !observation.Ready {
			recordTransition(result, "host-vm", resourceID, "Recovering", observation.BootID)
		} else {
			recordTransition(result, "host-vm", resourceID, "Ready", observation.BootID)
			operation := localOperation("verify-machine-power-effect", "VM", "vm://"+resourceID+"/boot-id", "Boot ID changed and host boundary recovered")
			operation.ResourceType, operation.ResourceID = "machine", machineID
			result.Operations = append(result.Operations, operation)
			return observation, nil
		}
		if err := waitForPoll(ctx, interval); err != nil {
			return nico_vm.HostBootObservation{}, pollingTimeout("host reboot", result.Transitions, err)
		}
	}
}

func (t stage) pollMachineValidation(ctx context.Context, interval time.Duration, result *types.Result, api machineFlowSession, machineID, validationID string) (nico.MachineValidationRun, error) {
	for {
		runs, operation, err := api.ListMachineValidationRuns(ctx, machineID)
		if err != nil {
			if nico.IsRetryableMachineFlowReadError(err) {
				if recordTransition(result, "machine-validation-run", validationID, "ObservationRetry", err.Error()) {
					appendOperations(result, operation)
				}
			} else {
				appendOperations(result, operation)
				return nico.MachineValidationRun{}, fmt.Errorf("observe Machine validation %s: %w", validationID, err)
			}
		} else {
			run, found := validationRunByID(runs, validationID)
			if !found {
				recordTransition(result, "machine-validation-run", validationID, "WaitingForVisibility", "accepted run is not visible yet")
			} else {
				state := strings.TrimSpace(run.Status.State)
				if state == "" {
					state = "Unknown"
				}
				message := fmt.Sprintf("completed %d/%d", run.Status.Completed, run.Status.Total)
				recordTransition(result, "machine-validation-run", validationID, state, message)
				switch state {
				case "Success":
					operation.ResourceType, operation.ResourceID = "machine-validation-run", validationID
					operation.ExpectedTerminal, operation.ActualTerminal = []string{"Success"}, "Success"
					appendOperations(result, operation)
					return run, nil
				case "Failed", "Skipped":
					operation.ResourceType, operation.ResourceID = "machine-validation-run", validationID
					operation.Passed, operation.Message = false, message
					appendOperations(result, operation)
					return run, fmt.Errorf("machine validation %s reached %s: %s", validationID, state, message)
				}
			}
		}
		if err := waitForPoll(ctx, interval); err != nil {
			return nico.MachineValidationRun{}, pollingTimeout("Machine validation "+validationID, result.Transitions, err)
		}
	}
}

func validationRunByID(runs []nico.MachineValidationRun, id string) (nico.MachineValidationRun, bool) {
	for _, run := range runs {
		if run.ValidationID == id {
			return run, true
		}
	}
	return nico.MachineValidationRun{}, false
}

func recordTransition(result *types.Result, resourceType, resourceID, state, message string) bool {
	for index := len(result.Transitions) - 1; index >= 0; index-- {
		previous := result.Transitions[index]
		if previous.ResourceType == resourceType && previous.ResourceID == resourceID {
			if previous.State == state && previous.Message == message {
				return false
			}
			break
		}
	}
	transition := types.Transition{ResourceType: resourceType, ResourceID: resourceID, State: state, Message: message, ObservedAt: time.Now().UTC()}
	result.Transitions = append(result.Transitions, transition)
	log.Info("Observed NICo machine-flow transition", "resource_type", resourceType, "resource_id", resourceID, "state", state, "message", message)
	return true
}

func machineStatusMessage(machine nico.MachineFlowMachine) string {
	if len(machine.StatusHistory) > 0 && strings.TrimSpace(machine.StatusHistory[0].Message) != "" {
		return strings.TrimSpace(machine.StatusHistory[0].Message)
	}
	if strings.TrimSpace(machine.Updated) != "" {
		return "updated " + strings.TrimSpace(machine.Updated)
	}
	return "NICo supplied no Machine status detail"
}

func waitForPoll(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func pollingTimeout(operation string, transitions []types.Transition, cause error) error {
	last := "no state observed"
	if len(transitions) > 0 {
		transition := transitions[len(transitions)-1]
		last = fmt.Sprintf("%s %s=%s", transition.ResourceType, transition.ResourceID, transition.State)
	}
	return fmt.Errorf("%s polling stopped: %w; last transition: %s", operation, cause, last)
}
