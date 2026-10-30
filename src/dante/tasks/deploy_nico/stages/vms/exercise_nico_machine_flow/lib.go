// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

const (
	stageName = "exercise-nico-machine-flow"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

type machineFlowSession interface {
	FindSite(context.Context, string) (nico.MachineFlowSite, nico.LifecycleOperationResult, error)
	EnsureExpectedMachine(context.Context, nico.ExpectedMachineSpec) (nico.ExpectedMachine, bool, []nico.LifecycleOperationResult, error)
	GetExpectedMachine(context.Context, string) (nico.ExpectedMachine, nico.LifecycleOperationResult, error)
	ListMachines(context.Context) ([]nico.MachineFlowMachine, nico.LifecycleOperationResult, error)
	GetMachine(context.Context, string) (nico.MachineFlowMachine, nico.LifecycleOperationResult, error)
	PowerMachine(context.Context, string, string, bool) (nico.LifecycleOperationResult, error)
	StartMachineValidation(context.Context, string) (nico.MachineValidationRun, nico.LifecycleOperationResult, error)
	ListMachineValidationRuns(context.Context, string) ([]nico.MachineValidationRun, nico.LifecycleOperationResult, error)
}

type machineFlowVM interface {
	RearmDPUs(nico_vm.RearmDPUsRequest) error
	RearmHosts(nico_vm.RearmHostsRequest) error
	ObserveDPUAgent(string, int) (nico_vm.DPUAgentObservation, error)
	ObserveHostBoot(string, int, string) (nico_vm.HostBootObservation, error)
}

// Run executes the exercise-nico-machine-flow stage: Onboards managed VMs
// through Expected Machines, observes DPF provisioning when enabled, or
// exercises the NICo PXE and Machine lifecycle. It records its result on
// prior.ExerciseNicoMachineFlow so later stages can consume it, and also
// returns it.
//
// The deploy-nico orchestrator validates the control configuration.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.ExerciseNicoMachineFlow, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	if prior.DeployNicoVms != nil && prior.DeployNicoVms.DPFEnabled && (t.conf.DPF.Enabled == nil || !*t.conf.DPF.Enabled) {
		return fmt.Errorf("DPF-mode VMs require DPF Expected Machine enrollment")
	}
	if prior.DeployNicoVms != nil && !prior.DeployNicoVms.DPFEnabled && t.conf.DPF.Enabled != nil && *t.conf.DPF.Enabled {
		return fmt.Errorf("DPF machine flow requires DPF-mode VMs")
	}
	resolved, err := t.resolveInputs(prior)
	if err != nil {
		return t.finish(prior, newResult(resolved), err)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return t.finish(prior, newResult(resolved), err)
	}
	defer closeSSH()
	remoteNICo := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow))
	if len(resolved.topology) == 0 {
		result := newResult(resolved)
		if err := enableSiteExplorerMachineCreation(context.Background(), remoteNICo); err != nil {
			return t.finish(prior, result, fmt.Errorf("restore NICo Site Explorer machine creation after direct registration: %w", err))
		}
		result.Operations = append(result.Operations, localOperation(
			"enable-site-explorer-machine-creation", "gRPC", "forge.Forge/SetDynamicConfig", "Enabled",
		))
		result.Passed = true
		log.Notice(stageName + " has no managed hosts reserved for full lifecycle onboarding; Site Explorer machine creation restored")
		return t.finish(prior, result, nil)
	}
	conf := normalizedConfig(t.conf)
	if err := remoteNICo.ReconcileSiteExplorerCredentials(nico.SiteExplorerCredentialsRequest{
		SiteRootUsername: "root", SiteRootPassword: conf.SiteRootPassword,
		UEFIUsername: "admin", DPUUEFIPassword: conf.UEFIPassword, HostUEFIPassword: conf.UEFIPassword,
	}); err != nil {
		return t.finish(prior, newResult(resolved), err)
	}
	bmcCtx, cancelBMC := context.WithTimeout(context.Background(), time.Duration(conf.DiscoveryTimeoutSeconds)*time.Second)
	bmcErr := reconcileBMCRootCredentials(bmcCtx, remoteNICo, resolved.topology, conf.DefaultBMCPassword, conf.DPUFactoryBMCPassword)
	cancelBMC()
	if bmcErr != nil {
		return t.finish(prior, newResult(resolved), bmcErr)
	}
	cleanupForwards, err := t.ensureEndpointForwards(sshClient, remoteNICo)
	if err != nil {
		return t.finish(prior, newResult(resolved), err)
	}
	defer cleanupForwards()
	contract, err := remoteNICo.LoadOpenAPIContract(resolved.sourcePath)
	if err != nil {
		return t.finish(prior, newResult(resolved), fmt.Errorf("load deployed NICo OpenAPI contract: %w", err))
	}
	request, err := t.machineFlowRequest(contract)
	if err != nil {
		return t.finish(prior, newResult(resolved), err)
	}
	insecureSkipVerify := t.conf.APIInsecureSkipVerify != nil && *t.conf.APIInsecureSkipVerify
	httpClient := nico.NewLifecycleHTTPClient(
		t.machineFlowHTTPClient(insecureSkipVerify, 30*time.Second),
		insecureSkipVerify,
	)
	result := newResult(resolved)
	sessionCtx, cancelSession := context.WithTimeout(context.Background(), time.Duration(conf.DiscoveryTimeoutSeconds)*time.Second)
	session, err := t.pollMachineFlowSession(sessionCtx, time.Duration(conf.PollIntervalSeconds)*time.Second, result,
		func(ctx context.Context) (machineFlowSession, []nico.LifecycleOperationResult, error) {
			return httpClient.OpenMachineFlow(ctx, request)
		})
	cancelSession()
	if err != nil {
		return t.finish(prior, result, fmt.Errorf("open authenticated NICo machine-flow session: %w", err))
	}
	vmClient := nico_vm.NewClient(sshClient)
	result, err = t.runMachineFlow(
		context.Background(), result, session, vmClient, func(workingDirectory string) error {
			return observeDPF(sshClient, workingDirectory)
		}, resolved.topology,
		func(ctx context.Context) error { return enableSiteExplorerMachineCreation(ctx, remoteNICo) },
		func(ctx context.Context, result *types.Result) error {
			return t.pollExpectedMachineCoreLinksWithClient(ctx, time.Duration(normalizedConfig(t.conf).PollIntervalSeconds)*time.Second, result, remoteNICo)
		},
		func(ctx context.Context, result *types.Result) error {
			return setDPUBootOverrides(ctx, result, remoteNICo)
		},
		func(ctx context.Context, result *types.Result) (map[string]string, error) {
			return observeCoreMachineStates(ctx, result, remoteNICo)
		},
	)
	if err == nil && result.DPF != nil && result.DPF.Verified && result.Passed {
		err = verifyDPFStack(sshClient, result.WorkingDirectory)
		operation := localOperation("verify-final-vm-stack", "VM", result.WorkingDirectory, "Verified")
		if err != nil {
			result.Passed = false
			operation.Passed = false
			operation.Message = err.Error()
		}
		result.Operations = append(result.Operations, operation)
	}
	return t.finish(prior, result, err)
}

type resolvedInputs struct {
	workingDirectory string
	sourcePath       string
	topology         []nico_vm.ManagedHostTopology
}

func (t stage) resolveInputs(prior *stages.Results) (resolvedInputs, error) {
	resolved := resolvedInputs{workingDirectory: strings.TrimSpace(t.conf.WorkingDirectory), sourcePath: strings.TrimSpace(t.conf.SourcePath)}
	hasDeployTopology := prior.DeployNicoVms != nil
	if hasDeployTopology {
		if resolved.workingDirectory == "" {
			resolved.workingDirectory = strings.TrimSpace(prior.DeployNicoVms.WorkingDirectory)
		}
		for _, host := range prior.DeployNicoVms.ManagedHosts {
			if host.ForceInjected {
				continue
			}
			resolved.topology = append(resolved.topology, nico_vm.ManagedHostTopology{
				Number: host.Number, HostName: host.HostName, DPUName: host.DPUName,
				HostBMCName: host.HostBMCName, BMCMACAddress: host.BMCMACAddress,
				DPUBMCMACAddress: host.DPUBMCMACAddress, DPUFactoryMACAddress: host.DPUFactoryMACAddress,
				ChassisSerial: host.ChassisSerial, DPUSerial: host.DPUSerial,
			})
		}
	}
	if len(resolved.topology) == 0 && !hasDeployTopology {
		// Not chained after deploy-nico-vms in this workflow run (e.g. a
		// standalone -t rerun), so there's no ManagedHosts report to read
		// ForceInjected from. Derive the same topology deploy-nico-vms
		// itself would have produced from this task's own machines/
		// force_inject config and exclude the force-injected leading
		// hosts here too: they boot directly rather than through PXE/BMC
		// discovery, so Core links them through Site Explorer instead of
		// this flow's Expected Machine registration, and their
		// CoreMachineLinked polling would otherwise never observe a
		// candidate and time out (confirmed live: a standalone rerun
		// hung the whole task waiting on a force-injected host stuck at
		// "Core link has no Machine candidate" while its two real
		// PXE-discovered siblings had already linked).
		machines := t.conf.Machines
		if machines <= 0 {
			machines = 3
		}
		for _, host := range nico_vm.ManagedHostTopologyForCount(machines, t.conf.ForceInject) {
			if host.ForceInjected {
				continue
			}
			resolved.topology = append(resolved.topology, host)
		}
	}
	for _, candidate := range []string{
		valueOrEmpty(prior.ConfigureNico, func() string { return prior.ConfigureNico.SourcePath }),
		valueOrEmpty(prior.CheckoutNicoSource, func() string { return prior.CheckoutNicoSource.SourcePath }),
		resolved.sourcePath,
	} {
		if strings.TrimSpace(candidate) != "" {
			resolved.sourcePath = strings.TrimSpace(candidate)
			break
		}
	}
	if hasDeployTopology && len(resolved.topology) == 0 {
		return resolved, nil
	}
	missing := make([]string, 0, 2)
	if resolved.workingDirectory == "" {
		missing = append(missing, "working directory: run deploy-nico-vms first or set tasks.exercise-nico-machine-flow.working_directory")
	}
	if resolved.sourcePath == "" {
		missing = append(missing, "source path: run configure-nico/checkout-nico-source first or set tasks.exercise-nico-machine-flow.source_path")
	}
	if len(missing) > 0 {
		return resolved, fmt.Errorf("%s cannot resolve required inputs:\n- %s", stageName, strings.Join(missing, "\n- "))
	}
	return resolved, nil
}

func (t stage) runMachineFlow(
	ctx context.Context,
	result *types.Result,
	api machineFlowSession,
	vm machineFlowVM,
	observeDPF func(string) error,
	topology []nico_vm.ManagedHostTopology,
	enableMachineCreation func(context.Context) error,
	waitForCoreLinks func(context.Context, *types.Result) error,
	setBootOverrides func(context.Context, *types.Result) error,
	coreMachineStates func(context.Context, *types.Result) (map[string]string, error),
) (*types.Result, error) {
	conf := normalizedConfig(t.conf)
	if conf.PowerMachineNumber == 0 {
		conf.PowerMachineNumber = topology[0].Number
	}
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
			Number:               host.Number,
			Name:                 host.HostName,
			ID:                   expected.ID,
			MachineID:            expected.MachineID,
			BMCMACAddress:        host.BMCMACAddress,
			ChassisSerial:        host.ChassisSerial,
			DPUSerial:            host.DPUSerial,
			Created:              created,
			ReconciliationAction: string(expected.ReconciliationAction),
		}
		result.ExpectedMachines = append(result.ExpectedMachines, entry)
		if ensureErr != nil {
			return result, fmt.Errorf("ensure Expected Machine %s: %w", host.HostName, ensureErr)
		}
	}
	if enableMachineCreation == nil {
		return result, errors.New("enable NICo Site Explorer machine creation: callback is required")
	}
	if waitForCoreLinks == nil {
		return result, errors.New("observe NICo Core Expected Machine links: callback is required")
	}
	if err := enableMachineCreation(ctx); err != nil {
		return result, fmt.Errorf("enable NICo Site Explorer machine creation: %w", err)
	}
	result.Operations = append(result.Operations, localOperation(
		"enable-site-explorer-machine-creation", "gRPC", "forge.Forge/SetDynamicConfig", "Enabled",
	))

	discoveryCtx, cancelDiscovery = context.WithTimeout(ctx, time.Duration(conf.DiscoveryTimeoutSeconds)*time.Second)
	err = waitForCoreLinks(discoveryCtx, result)
	cancelDiscovery()
	if err != nil {
		return result, err
	}
	result.Operations = append(result.Operations, localOperation(
		"observe-core-expected-machine-links", "gRPC", "forge.Forge/GetAllExpectedMachinesLinked", "All Expected Machines linked in Core",
	))
	if conf.RegisterOnly != nil && *conf.RegisterOnly {
		result.Passed = true
		return result, nil
	}
	if conf.DPF.Enabled != nil && *conf.DPF.Enabled {
		return t.runDPFObservation(ctx, result, api, len(topology), observeDPF)
	}
	if setBootOverrides == nil {
		return result, errors.New("set NICo DPU boot overrides: callback is required")
	}
	if err := setBootOverrides(ctx, result); err != nil {
		return result, fmt.Errorf("set NICo DPU boot overrides: %w", err)
	}
	result.Operations = append(result.Operations, localOperation(
		"set-dpu-boot-overrides", "gRPC", "forge.Forge/SetMachineBootOverride", "Configured",
	))

	numbers := make([]int, 0, len(topology))
	for _, host := range topology {
		numbers = append(numbers, host.Number)
	}
	if err := vm.RearmDPUs(nico_vm.RearmDPUsRequest{
		WorkingDirectory: result.WorkingDirectory, DPUNumbers: numbers,
		BMCImage: conf.BMCImage, DPUAgentImage: conf.DPUAgentImage, DHCPServerImage: conf.DHCPServerImage,
	}); err != nil {
		return result, err
	}
	result.Operations = append(result.Operations, localOperation("rearm-dpus-for-pxe", "VM", "vm://nico-local/dpu", "DPUs re-armed for NICo PXE"))

	enrollmentCtx, cancelEnrollment := context.WithTimeout(ctx, time.Duration(conf.DPUEnrollmentTimeoutSeconds)*time.Second)
	err = t.pollDPUEnrollment(enrollmentCtx, time.Duration(conf.PollIntervalSeconds)*time.Second, result, vm, numbers)
	cancelEnrollment()
	if err != nil {
		return result, err
	}
	sudoPassword := conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	if coreMachineStates == nil {
		return result, errors.New("observe NICo Core Machine states before host rearm: callback is required")
	}
	states, err := coreMachineStates(ctx, result)
	if err != nil {
		return result, fmt.Errorf("observe NICo Core Machine states before host rearm: %w", err)
	}
	preservePowerHostNumbers := make([]int, 0, len(numbers))
	for _, expected := range result.ExpectedMachines {
		machineID := coreMachineID(expected)
		state := states[machineID]
		// NICo owns the host-wide power cycle during DPU discovery and
		// initialization. Powering it on here can strand Core waiting for Off.
		if strings.HasPrefix(state, "DPUDiscovering/") || strings.HasPrefix(state, "DPUInitializing/") {
			recordTransition(result, "host-vm", expected.Name, "NICoOwnsPowerCycle", machineID+": "+state)
			preservePowerHostNumbers = append(preservePowerHostNumbers, expected.Number)
		}
	}
	if err := vm.RearmHosts(nico_vm.RearmHostsRequest{
		WorkingDirectory: result.WorkingDirectory, HostNumbers: numbers,
		BMCImage: conf.BMCImage, DPUAgentImage: conf.DPUAgentImage, DHCPServerImage: conf.DHCPServerImage,
		SudoPassword: sudoPassword, PreservePowerHostNumbers: preservePowerHostNumbers,
	}); err != nil {
		return result, err
	}
	result.Operations = append(result.Operations, localOperation("rearm-hosts-for-pxe", "VM", "vm://nico-local/host", "Host PXE prepared; NICo-owned power cycles preserved"))

	discoveryCtx, cancelDiscovery = context.WithTimeout(ctx, time.Duration(conf.DiscoveryTimeoutSeconds)*time.Second)
	err = t.pollExpectedMachineAssociations(discoveryCtx, time.Duration(conf.PollIntervalSeconds)*time.Second, result, api)
	cancelDiscovery()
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

func setDPUBootOverrides(ctx context.Context, result *types.Result, client nico.Client) (err error) {
	certificate, err := client.CreateClientCertificate(nico.ClientCertificateRequest{})
	if err != nil {
		return fmt.Errorf("create NICo Forge-admin client certificate for DPU boot overrides: %w", err)
	}
	defer func() {
		if revokeErr := client.RevokeClientCertificate(certificate); revokeErr != nil {
			err = errors.Join(err, revokeErr)
		}
	}()
	macAddresses := make([]string, 0, len(result.ExpectedMachines))
	for _, machine := range result.ExpectedMachines {
		macAddresses = append(macAddresses, fmt.Sprintf("02:00:00:%02x:00:03", machine.Number))
	}
	return client.SetMachineBootOverrides(ctx, certificate, nico.MachineBootOverrideRequest{
		MACAddresses: macAddresses,
		CustomPXE:    "chain ${base-url}/internal/aarch64/nico-local-dpu-imager.efi loglevel=7 console=tty0 console=ttyAMA0",
	})
}

func (t stage) finish(prior *stages.Results, result *types.Result, err error) error {
	if result == nil {
		result = &types.Result{}
	}
	result.Passed = err == nil && result.Passed
	prior.ExerciseNicoMachineFlow = result
	if err != nil {
		return fmt.Errorf("%s: %w", stageName, err)
	}
	return nil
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
	if conf.SiteRootPassword == "" {
		conf.SiteRootPassword = "nico-local-rotated"
	}
	if conf.UEFIPassword == "" {
		conf.UEFIPassword = "nico-local-uefi"
	}
	if strings.TrimSpace(conf.SiteName) == "" {
		conf.SiteName = "nico-local-dns-lab"
	}
	if strings.TrimSpace(conf.DefaultBMCUsername) == "" {
		conf.DefaultBMCUsername = "root"
	}
	if conf.DefaultBMCPassword == "" {
		conf.DefaultBMCPassword = "factory_password"
	}
	if conf.DPUFactoryBMCPassword == "" {
		conf.DPUFactoryBMCPassword = "0penBmc"
	}
	if conf.PollIntervalSeconds <= 0 {
		conf.PollIntervalSeconds = 5
	}
	if conf.DiscoveryTimeoutSeconds <= 0 {
		conf.DiscoveryTimeoutSeconds = 3600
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
	if strings.TrimSpace(conf.PowerAction) == "" {
		conf.PowerAction = "ForceRestart"
	}
	return conf
}

func reconcileBMCRootCredentials(ctx context.Context, client nico.Client, hosts []nico_vm.ManagedHostTopology, hostPassword, dpuPassword string) (err error) {
	certificate, err := client.CreateClientCertificate(nico.ClientCertificateRequest{})
	if err != nil {
		return fmt.Errorf("create NICo Forge-admin client certificate: %w", err)
	}
	defer func() {
		if revokeErr := client.RevokeClientCertificate(certificate); revokeErr != nil {
			err = errors.Join(err, revokeErr)
		}
	}()

	credentials := make([]nico.BMCRootCredential, 0, 2*len(hosts))
	for _, host := range hosts {
		credentials = append(credentials, nico.BMCRootCredential{
			MACAddress: host.BMCMACAddress,
			Username:   "root",
			Password:   hostPassword,
		})
		credentials = append(credentials, nico.BMCRootCredential{
			MACAddress: host.DPUBMCMACAddress,
			Username:   "root",
			Password:   dpuPassword,
		})
	}
	if err := client.EnsureBMCRootCredentials(ctx, certificate, nico.ForgeAdminRequest{Credentials: credentials}); err != nil {
		return fmt.Errorf("reconcile NICo BMC credentials through Forge: %w", err)
	}
	return nil
}

func enableSiteExplorerMachineCreation(ctx context.Context, client nico.Client) (err error) {
	certificate, err := client.CreateClientCertificate(nico.ClientCertificateRequest{})
	if err != nil {
		return fmt.Errorf("create NICo Forge-admin client certificate: %w", err)
	}
	defer func() {
		if revokeErr := client.RevokeClientCertificate(certificate); revokeErr != nil {
			err = errors.Join(err, revokeErr)
		}
	}()
	if err := client.SetSiteExplorerMachineCreation(ctx, certificate, true); err != nil {
		return err
	}
	return nil
}

func (t stage) pollExpectedMachineCoreLinksWithClient(ctx context.Context, interval time.Duration, result *types.Result, client nico.Client) (err error) {
	certificate, err := client.CreateClientCertificate(nico.ClientCertificateRequest{})
	if err != nil {
		return fmt.Errorf("create NICo Forge-admin client certificate for Expected Machine link observation: %w", err)
	}
	defer func() {
		if revokeErr := client.RevokeClientCertificate(certificate); revokeErr != nil {
			err = errors.Join(err, revokeErr)
		}
	}()

	expected := make([]nico.ExpectedMachineLinkIdentity, 0, len(result.ExpectedMachines))
	for _, machine := range result.ExpectedMachines {
		expected = append(expected, nico.ExpectedMachineLinkIdentity{
			ExpectedMachineID: machine.ID, BMCMACAddress: machine.BMCMACAddress, ChassisSerialNumber: machine.ChassisSerial,
		})
	}
	request := nico.ExpectedMachineLinksRequest{ExpectedMachines: expected}
	return t.pollExpectedMachineCoreLinks(ctx, interval, result, func(observationCtx context.Context) ([]nico.LinkedExpectedMachine, error) {
		return client.GetExpectedMachineLinks(observationCtx, certificate, request)
	})
}

func coreMachineID(expected types.ExpectedMachineResult) string {
	if id := strings.TrimSpace(expected.MachineID); id != "" {
		return id
	}
	return strings.TrimSpace(expected.CoreMachineCandidateID)
}

func observeCoreMachineStates(ctx context.Context, result *types.Result, client nico.Client) (states map[string]string, err error) {
	ids := make([]string, 0, len(result.ExpectedMachines))
	for _, expected := range result.ExpectedMachines {
		ids = append(ids, coreMachineID(expected))
	}
	certificate, err := client.CreateClientCertificate(nico.ClientCertificateRequest{})
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, client.RevokeClientCertificate(certificate))
	}()
	return client.GetCoreMachineStates(ctx, certificate, ids)
}

func expectedMachineSpec(conf types.Config, siteID string, host nico_vm.ManagedHostTopology) nico.ExpectedMachineSpec {
	return nico.ExpectedMachineSpec{
		IsDPFEnabled: conf.DPF.Enabled != nil && *conf.DPF.Enabled,
		Name:         host.HostName, SiteID: siteID, BMCMACAddress: host.BMCMACAddress,
		DefaultBMCUsername: conf.DefaultBMCUsername, DefaultBMCPassword: conf.DefaultBMCPassword,
		ChassisSerialNumber: host.ChassisSerial, FallbackDPUSerialNumbers: []string{host.DPUSerial},
		// Match both vendored VM examples' policy of not exercising physical-host lockdown.
		HostLifecycleProfile: map[string]any{"disableLockdown": true},
		Description:          "DANTE VM-backed NICo managed host",
		Labels:               map[string]string{"dante.nvidia.com/owner": stageName, "dante.nvidia.com/topology": "nico-local"},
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
