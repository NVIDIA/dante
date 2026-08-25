// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/exercise_nico_machine_flow/types"
)

const (
	TaskName    = "exercise-nico-machine-flow"
	Description = "Registers NICo VM Expected Machines and exercises live Machine power and asynchronous validation with task-owned polling"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

type machineFlowSession interface {
	FindSite(context.Context, string) (nico.MachineFlowSite, nico.LifecycleOperationResult, error)
	EnsureExpectedMachine(context.Context, nico.ExpectedMachineSpec) (nico.ExpectedMachine, bool, []nico.LifecycleOperationResult, error)
	GetExpectedMachine(context.Context, string) (nico.ExpectedMachine, nico.LifecycleOperationResult, error)
	GetMachine(context.Context, string) (nico.MachineFlowMachine, nico.LifecycleOperationResult, error)
	PowerMachine(context.Context, string, string, bool) (nico.LifecycleOperationResult, error)
	StartMachineValidation(context.Context, string) (nico.MachineValidationRun, nico.LifecycleOperationResult, error)
	ListMachineValidationRuns(context.Context, string) ([]nico.MachineValidationRun, nico.LifecycleOperationResult, error)
}

type machineFlowVM interface {
	RearmDPUs(nico_vm.RearmDPUsRequest) error
	ObserveDPUAgent(string, int) (nico_vm.DPUAgentObservation, error)
	ObserveHostBoot(string, int, string) (nico_vm.HostBootObservation, error)
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	control := c.GetTaskControlConfig(TaskName)
	if control.MaxRetries != 1 || control.MinSuccesses != 1 || control.NumExecutions < 0 || control.NumExecutions > 1 {
		return nil, fmt.Errorf("%s submits non-idempotent NICo mutations and requires max_retries: 1, min_successes: 1, and num_executions no greater than 1", TaskName)
	}
	return &Task{conf: c.Tasks.ExerciseNicoMachineFlow, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	resolved, err := t.resolveInputs(r)
	if err != nil {
		return t.finish(r, newResult(resolved), err)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return t.finish(r, newResult(resolved), err)
	}
	defer closeSSH()
	remoteNICo := nico.NewRemoteClient(sshClient, "")
	cleanupForwards, err := t.ensureEndpointForwards(sshClient, remoteNICo)
	if err != nil {
		return t.finish(r, newResult(resolved), err)
	}
	defer cleanupForwards()
	contract, err := remoteNICo.LoadOpenAPIContract(resolved.sourcePath)
	if err != nil {
		return t.finish(r, newResult(resolved), fmt.Errorf("load deployed NICo OpenAPI contract: %w", err))
	}
	request, err := t.machineFlowRequest(contract)
	if err != nil {
		return t.finish(r, newResult(resolved), err)
	}
	httpClient := nico.NewLifecycleHTTPClient(nil, t.conf.APIInsecureSkipVerify != nil && *t.conf.APIInsecureSkipVerify)
	session, operations, err := httpClient.OpenMachineFlow(context.Background(), request)
	result := newResult(resolved)
	appendOperations(result, operations...)
	if err != nil {
		return t.finish(r, result, fmt.Errorf("open authenticated NICo machine-flow session: %w", err))
	}
	vmClient := nico_vm.NewClient(sshClient)
	result, err = t.runMachineFlow(context.Background(), result, session, vmClient, resolved.topology)
	return t.finish(r, result, err)
}

type resolvedInputs struct {
	workingDirectory string
	sourcePath       string
	topology         []nico_vm.ManagedHostTopology
}

func (t Task) resolveInputs(r tasks.WorkflowResults) (resolvedInputs, error) {
	resolved := resolvedInputs{workingDirectory: strings.TrimSpace(t.conf.WorkingDirectory), sourcePath: strings.TrimSpace(t.conf.SourcePath)}
	if r.DeployNicoVms != nil {
		if resolved.workingDirectory == "" {
			resolved.workingDirectory = strings.TrimSpace(r.DeployNicoVms.WorkingDirectory)
		}
		for _, host := range r.DeployNicoVms.ManagedHosts {
			resolved.topology = append(resolved.topology, nico_vm.ManagedHostTopology{
				Number: host.Number, HostName: host.HostName, DPUName: host.DPUName,
				HostBMCName: host.HostBMCName, BMCMACAddress: host.BMCMACAddress,
				ChassisSerial: host.ChassisSerial, DPUSerial: host.DPUSerial,
			})
		}
	}
	if len(resolved.topology) == 0 {
		resolved.topology = nico_vm.DefaultManagedHostTopology()
	}
	for _, candidate := range []string{
		valueOrEmpty(r.ConfigureNico, func() string { return r.ConfigureNico.SourcePath }),
		valueOrEmpty(r.CheckoutNicoSource, func() string { return r.CheckoutNicoSource.SourcePath }),
		resolved.sourcePath,
	} {
		if strings.TrimSpace(candidate) != "" {
			resolved.sourcePath = strings.TrimSpace(candidate)
			break
		}
	}
	missing := make([]string, 0, 2)
	if resolved.workingDirectory == "" {
		missing = append(missing, "working directory: run deploy-nico-vms first or set tasks.exercise-nico-machine-flow.working_directory")
	}
	if resolved.sourcePath == "" {
		missing = append(missing, "source path: run configure-nico/checkout-nico-source first or set tasks.exercise-nico-machine-flow.source_path")
	}
	if len(missing) > 0 {
		return resolved, fmt.Errorf("%s cannot resolve required inputs:\n- %s", TaskName, strings.Join(missing, "\n- "))
	}
	if len(resolved.topology) != 3 {
		return resolved, fmt.Errorf("%s requires the exact three-host nico-local topology; got %d hosts", TaskName, len(resolved.topology))
	}
	return resolved, nil
}

func (t Task) runMachineFlow(ctx context.Context, result *types.Result, api machineFlowSession, vm machineFlowVM, topology []nico_vm.ManagedHostTopology) (*types.Result, error) {
	conf := normalizedConfig(t.conf)
	discoveryCtx, cancelDiscovery := context.WithTimeout(ctx, time.Duration(conf.DiscoveryTimeoutSeconds)*time.Second)
	site, err := t.pollSite(discoveryCtx, time.Duration(conf.PollIntervalSeconds)*time.Second, result, api, conf.SiteName)
	cancelDiscovery()
	if err != nil {
		return result, fmt.Errorf("resolve NICo machine-flow site: %w", err)
	}
	result.SiteID, result.SiteName = site.ID, site.Name

	for _, host := range topology {
		spec := expectedMachineSpec(conf, site.ID, host)
		expected, created, operations, ensureErr := api.EnsureExpectedMachine(ctx, spec)
		appendOperations(result, operations...)
		entry := types.ExpectedMachineResult{
			Number: host.Number, Name: host.HostName, ID: expected.ID, MachineID: expected.MachineID,
			BMCMACAddress: host.BMCMACAddress, ChassisSerial: host.ChassisSerial, DPUSerial: host.DPUSerial, Created: created,
		}
		result.ExpectedMachines = append(result.ExpectedMachines, entry)
		if ensureErr != nil {
			return result, fmt.Errorf("ensure Expected Machine %s: %w", host.HostName, ensureErr)
		}
	}

	discoveryCtx, cancelDiscovery = context.WithTimeout(ctx, time.Duration(conf.DiscoveryTimeoutSeconds)*time.Second)
	err = t.pollExpectedMachineAssociations(discoveryCtx, time.Duration(conf.PollIntervalSeconds)*time.Second, result, api)
	cancelDiscovery()
	if err != nil {
		return result, err
	}
	if conf.RegisterOnly != nil && *conf.RegisterOnly {
		result.Passed = true
		return result, nil
	}

	numbers := make([]int, 0, len(topology))
	for _, host := range topology {
		numbers = append(numbers, host.Number)
	}
	if err := vm.RearmDPUs(nico_vm.RearmDPUsRequest{WorkingDirectory: result.WorkingDirectory, DPUNumbers: numbers, BMCImage: conf.BMCImage, DPUAgentImage: conf.DPUAgentImage}); err != nil {
		return result, err
	}
	result.Operations = append(result.Operations, localOperation("rearm-dpus-for-pxe", "VM", "vm://nico-local/dpu", "DPUs re-armed for NICo PXE"))

	enrollmentCtx, cancelEnrollment := context.WithTimeout(ctx, time.Duration(conf.DPUEnrollmentTimeoutSeconds)*time.Second)
	err = t.pollDPUEnrollment(enrollmentCtx, time.Duration(conf.PollIntervalSeconds)*time.Second, result, vm, numbers)
	cancelEnrollment()
	if err != nil {
		return result, err
	}
	for _, expected := range result.ExpectedMachines {
		readyCtx, cancelReady := context.WithTimeout(ctx, time.Duration(conf.DiscoveryTimeoutSeconds)*time.Second)
		err = t.pollMachineReady(readyCtx, time.Duration(conf.PollIntervalSeconds)*time.Second, result, api, expected.MachineID, "post-enrollment-machine-readiness")
		cancelReady()
		if err != nil {
			return result, err
		}
	}

	target, err := expectedMachineByNumber(result.ExpectedMachines, conf.PowerMachineNumber)
	if err != nil {
		return result, err
	}
	before, err := vm.ObserveHostBoot(result.WorkingDirectory, conf.PowerMachineNumber, "")
	if err != nil {
		return result, fmt.Errorf("observe host before NICo power action: %w", err)
	}
	result.Power = &types.PowerResult{MachineNumber: conf.PowerMachineNumber, MachineID: target.MachineID, Action: conf.PowerAction, BeforeBootID: before.BootID}
	acknowledge := conf.AcknowledgeAttachedInstance != nil && *conf.AcknowledgeAttachedInstance
	operation, err := api.PowerMachine(ctx, target.MachineID, conf.PowerAction, acknowledge)
	appendOperations(result, operation)
	if err != nil {
		return result, fmt.Errorf("submit NICo Machine power action exactly once: %w", err)
	}
	powerCtx, cancelPower := context.WithTimeout(ctx, time.Duration(conf.PowerTimeoutSeconds)*time.Second)
	after, err := t.pollHostReboot(powerCtx, time.Duration(conf.PollIntervalSeconds)*time.Second, result, vm, conf.PowerMachineNumber, before.BootID, target.MachineID)
	cancelPower()
	if err != nil {
		return result, err
	}
	result.Power.AfterBootID = after.BootID
	powerReadyCtx, cancelPowerReady := context.WithTimeout(ctx, time.Duration(conf.PowerTimeoutSeconds)*time.Second)
	err = t.pollMachineReady(powerReadyCtx, time.Duration(conf.PollIntervalSeconds)*time.Second, result, api, target.MachineID, "post-power-machine-readiness")
	cancelPowerReady()
	if err != nil {
		return result, err
	}
	result.Power.TerminalState, result.Power.Passed = "Ready", true

	if conf.RunMachineValidation == nil || *conf.RunMachineValidation {
		run, startOp, startErr := api.StartMachineValidation(ctx, target.MachineID)
		appendOperations(result, startOp)
		result.Validation = &types.ValidationResult{ValidationID: run.ValidationID, MachineID: target.MachineID}
		if startErr != nil {
			return result, fmt.Errorf("start asynchronous Machine validation exactly once: %w", startErr)
		}
		validationCtx, cancelValidation := context.WithTimeout(ctx, time.Duration(conf.ValidationTimeoutSeconds)*time.Second)
		terminal, pollErr := t.pollMachineValidation(validationCtx, time.Duration(conf.PollIntervalSeconds)*time.Second, result, api, target.MachineID, run.ValidationID)
		cancelValidation()
		result.Validation.TerminalState = terminal.Status.State
		result.Validation.Passed = pollErr == nil && terminal.Status.State == "Success"
		if pollErr != nil {
			return result, pollErr
		}
	}
	result.Passed = true
	return result, nil
}

func (t Task) finish(r tasks.WorkflowResults, result *types.Result, err error) (tasks.WorkflowResults, error) {
	if result == nil {
		result = &types.Result{}
	}
	result.Passed = err == nil && result.Passed
	r.ExerciseNicoMachineFlow = result
	if err != nil {
		return r, fmt.Errorf("%s: %w", TaskName, err)
	}
	return r, nil
}

func newResult(inputs resolvedInputs) *types.Result {
	return &types.Result{
		WorkingDirectory: inputs.workingDirectory,
		ExpectedMachines: make([]types.ExpectedMachineResult, 0, len(inputs.topology)),
		DPUAgents:        make([]types.DPUAgentObservation, 0, len(inputs.topology)),
		Operations:       make([]types.OperationResult, 0, 24),
		Transitions:      make([]types.Transition, 0, 24),
	}
}

func normalizedConfig(conf types.Config) types.Config {
	if strings.TrimSpace(conf.SiteName) == "" {
		conf.SiteName = "nico-local-dns-lab"
	}
	if strings.TrimSpace(conf.DefaultBMCUsername) == "" {
		conf.DefaultBMCUsername = "root"
	}
	if conf.DefaultBMCPassword == "" {
		conf.DefaultBMCPassword = "factory_password"
	}
	if conf.PollIntervalSeconds <= 0 {
		conf.PollIntervalSeconds = 5
	}
	if conf.DiscoveryTimeoutSeconds <= 0 {
		conf.DiscoveryTimeoutSeconds = 900
	}
	if conf.DPUEnrollmentTimeoutSeconds <= 0 {
		conf.DPUEnrollmentTimeoutSeconds = 1200
	}
	if conf.PowerTimeoutSeconds <= 0 {
		conf.PowerTimeoutSeconds = 300
	}
	if conf.ValidationTimeoutSeconds <= 0 {
		conf.ValidationTimeoutSeconds = 7200
	}
	if conf.PowerMachineNumber == 0 {
		conf.PowerMachineNumber = 1
	}
	if strings.TrimSpace(conf.PowerAction) == "" {
		conf.PowerAction = "ForceRestart"
	}
	return conf
}

func expectedMachineSpec(conf types.Config, siteID string, host nico_vm.ManagedHostTopology) nico.ExpectedMachineSpec {
	return nico.ExpectedMachineSpec{
		Name: host.HostName, SiteID: siteID, BMCMACAddress: host.BMCMACAddress,
		DefaultBMCUsername: conf.DefaultBMCUsername, DefaultBMCPassword: conf.DefaultBMCPassword,
		ChassisSerialNumber: host.ChassisSerial, FallbackDPUSerialNumbers: []string{host.DPUSerial},
		Description: "DANTE VM-backed NICo managed host", IsDPFEnabled: false,
		HostLifecycleProfile: map[string]any{"disableLockdown": true},
		Labels:               map[string]string{"dante.nvidia.com/owner": TaskName, "dante.nvidia.com/topology": "nico-local"},
	}
}

func expectedMachineByNumber(machines []types.ExpectedMachineResult, number int) (types.ExpectedMachineResult, error) {
	for _, machine := range machines {
		if machine.Number == number {
			return machine, nil
		}
	}
	return types.ExpectedMachineResult{}, fmt.Errorf("power_machine_number must identify one of the deployed NICo VM hosts")
}

func localOperation(name, method, pathValue, terminal string) types.OperationResult {
	return types.OperationResult{Name: name, Method: method, Path: pathValue, ExpectedTerminal: []string{terminal}, ActualTerminal: terminal, Passed: true}
}

func appendOperations(result *types.Result, operations ...nico.LifecycleOperationResult) {
	for _, operation := range operations {
		result.Operations = append(result.Operations, types.OperationResult{
			Name: operation.Name, Method: operation.Method, Path: operation.Path,
			StatusCode: operation.StatusCode, DurationMS: operation.DurationMS,
			ResourceType: operation.ResourceType, ResourceID: operation.ResourceID,
			ExpectedTerminal: append([]string(nil), operation.ExpectedTerminal...),
			ActualTerminal:   operation.ActualTerminal, Passed: operation.Passed, Message: operation.Message,
		})
	}
}

func valueOrEmpty[T any](pointer *T, value func() string) string {
	if pointer == nil {
		return ""
	}
	return value()
}

var _ machineFlowVM = nico_vm.Client{}
var _ machineFlowSession = (*nico.MachineFlowSession)(nil)
