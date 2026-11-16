// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	build_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_simulator_images/types"
	configure_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/configure_nico/types"
	prerequisites_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/deploy_nico_prerequisites/types"
	site_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/register_nico_simulator_site/types"
	vm_prerequisites_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/install_nico_vm_prereqs/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	"gotest.tools/v3/assert"
)

func boolPtr(value bool) *bool { return &value }

func workflowConfig(conf types.Config, control map[string]tasks.TaskControlConfig) tasks.WorkflowConfig {
	c := tasks.WorkflowConfig{TasksControlConfig: control}
	c.Tasks.DeployNico = conf
	return c
}

func TestInitTaskCachedBuildDefaultsIncludeRegistryAuthPrerequisites(t *testing.T) {
	c := workflowConfig(types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(false)}, nil)
	c.Global.ImageRegistry.Repository = "nvcr.io/example/team"
	c.NGC.APIKey = "nico-configured-test-key"
	initialized, err := InitTask(c)
	assert.NilError(t, err)
	task := initialized.(*Task)
	assert.DeepEqual(t, task.conf.ValidateNicoBuildHost.Commands, []string{"git", "make", "docker", "helm", "helmfile", "python3", "skopeo"})
	assert.Equal(t, task.conf.BuildNicoImages.ImageRegistry.Repository, "nvcr.io/example/team")
	assert.Equal(t, task.conf.BuildNicoImages.ImageRegistry.NGCAPIKey, c.NGC.APIKey)
	assert.Equal(t, task.conf.BuildNicoSimulatorImages.ImageRegistry.NGCAPIKey, c.NGC.APIKey)
	assert.Equal(t, task.conf.DeployNicoVms.ImageRegistry.NGCAPIKey, c.NGC.APIKey)
	assert.Equal(t, task.conf.PrepareNicoDpf.ImageRegistry.NGCAPIKey, c.NGC.APIKey)
	assert.Equal(t, len(c.Tasks.DeployNico.ValidateNicoBuildHost.Commands), 0)
}

func TestInitTaskRejectsWorkflowControlsThatCanReplayMachineFlowMutations(t *testing.T) {
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(true)}
	for name, control := range map[string]tasks.TaskControlConfig{
		"outer retries":       {MaxRetries: 2, MinSuccesses: 1},
		"multiple executions": {MaxRetries: 1, MinSuccesses: 1, NumExecutions: 2},
		"multiple successes":  {MaxRetries: 1, MinSuccesses: 2},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := InitTask(workflowConfig(conf, map[string]tasks.TaskControlConfig{TaskName: control}))
			assert.ErrorContains(t, err, "non-idempotent")
		})
	}
}

func TestInitTaskAcceptsSingleAttemptControls(t *testing.T) {
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(true)}
	conf.DeployNicoVms.DPF.Enabled = boolPtr(true)
	_, err := InitTask(workflowConfig(conf, map[string]tasks.TaskControlConfig{
		TaskName: {MaxRetries: 1, MinSuccesses: 1},
	}))
	assert.NilError(t, err)
}

func TestInitTaskAllowsRetriesWithoutMachineFlow(t *testing.T) {
	control := map[string]tasks.TaskControlConfig{TaskName: {MaxRetries: 3, MinSuccesses: 1}}
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(false)}
	_, err := InitTask(workflowConfig(conf, control))
	assert.NilError(t, err)

	conf.VMLifecycle = boolPtr(true)
	conf.DeployNicoVms.DPF.Enabled = boolPtr(true)
	conf.ExerciseNicoMachineFlow.Skip = boolPtr(true)
	_, err = InitTask(workflowConfig(conf, control))
	assert.NilError(t, err)
}

func TestInitTaskRejectsUnknownClusterBackend(t *testing.T) {
	_, err := InitTask(workflowConfig(types.Config{ClusterBackend: "kind"}, nil))
	assert.ErrorContains(t, err, "cluster_backend")
}

func TestInitTaskRequiresVMLifecycleForRecreateHosts(t *testing.T) {
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(false), RecreateHosts: boolPtr(true)}
	_, err := InitTask(workflowConfig(conf, nil))
	assert.ErrorContains(t, err, "recreate_hosts")
}

// hardware_only starts hardware without a NICo control plane. Settings that
// need NICo after deploy-nico-vms must fail at initialization, before the
// expensive stages run, instead of after the hardware is deployed.
func TestInitTaskRejectsHardwareOnlyWithStagesThatNeedNICo(t *testing.T) {
	hardwareOnly := func() types.Config {
		conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(true)}
		conf.DeployNicoVms.HardwareOnly = boolPtr(true)
		conf.DeployNicoVms.DPF.Enabled = boolPtr(false)
		conf.ExerciseNicoMachineFlow.Skip = boolPtr(true)
		return conf
	}
	_, err := InitTask(workflowConfig(hardwareOnly(), nil))
	assert.NilError(t, err)

	for name, test := range map[string]struct {
		configure func(*types.Config)
		want      string
	}{
		"dpf":             {func(c *types.Config) { c.DeployNicoVms.DPF.Enabled = boolPtr(true) }, "dpf.enabled: false"},
		"force injection": {func(c *types.Config) { c.DeployNicoVms.ForceInject = 1 }, "force_inject: 0"},
		"recreate hosts":  {func(c *types.Config) { c.RecreateHosts = boolPtr(true) }, "recreate_hosts"},
		"machine flow":    {func(c *types.Config) { c.ExerciseNicoMachineFlow.Skip = boolPtr(false) }, "exercise-nico-machine-flow.skip: true"},
		"dpf lifecycle":   {func(c *types.Config) { c.DPFLifecycle.Enabled = boolPtr(true) }, "dpf_lifecycle.enabled: false"},
		"bundle":          {func(c *types.Config) { c.DeployNicoVms.Bundle.Reference = "registry.example.com/nico/vm-bundle:1" }, "bundle.reference"},
	} {
		t.Run(name, func(t *testing.T) {
			conf := hardwareOnly()
			test.configure(&conf)
			_, err := InitTask(workflowConfig(conf, nil))
			assert.ErrorContains(t, err, test.want)
		})
	}

	// The stage does not run without vm_lifecycle or when it is skipped.
	conf := hardwareOnly()
	conf.RecreateHosts = boolPtr(false)
	conf.ExerciseNicoMachineFlow.Skip = boolPtr(false)
	conf.DeployNicoVms.Skip = boolPtr(true)
	_, err = InitTask(workflowConfig(conf, nil))
	assert.NilError(t, err)
}

// recreate_hosts has no supported deployment path: deploy-nico-vms requires
// DPF and recreate-nico-hosts rejects it. Initialization must fail before any
// stage runs rather than after deploy-nico-vms has completed.
func TestInitTaskRejectsRecreateHostsWithDPFTopology(t *testing.T) {
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(true), RecreateHosts: boolPtr(true)}
	conf.DeployNicoVms.DPF.Enabled = boolPtr(true)
	conf.ExerciseNicoMachineFlow.Skip = boolPtr(true)
	task, err := InitTask(workflowConfig(conf, nil))
	assert.ErrorContains(t, err, "recreate_hosts is not supported")
	assert.Assert(t, task == nil)

	conf.RecreateHosts = boolPtr(false)
	_, err = InitTask(workflowConfig(conf, nil))
	assert.NilError(t, err)
}

func skippedDeployConfig() types.Config {
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(false)}
	conf.SimulatorSiteLifecycle.Enabled = boolPtr(true)
	for _, skip := range []**bool{
		&conf.CheckoutNicoSource.Skip, &conf.ValidateNicoBuildHost.Skip,
		&conf.DeployNicoRegistry.Skip, &conf.BuildNicoImages.Skip,
		&conf.BuildNicoSimulatorImages.Skip, &conf.ValidateNicoRegistry.Skip,
		&conf.DeployNicoMicrok8s.Skip, &conf.ExportNicoKubeconfig.Skip,
		&conf.PrepareNicoLabConfig.Skip, &conf.ConfigureNico.Skip,
		&conf.DeployNicoPrerequisites.Skip, &conf.DeployNicoCore.Skip,
		&conf.DeployNicoRest.Skip, &conf.DeployNicoOpenapi.Skip,
		&conf.DeployNicoFlow.Skip, &conf.DeployNicoSiteAgent.Skip,
		&conf.RegisterNicoSimulatorSite.Skip, &conf.ImportNicoExpectedInventory.Skip,
		&conf.InstallNicoVmPrereqs.Skip, &conf.DeployNicoVms.Skip,
		&conf.ExerciseNicoMachineFlow.Skip, &conf.DiagnoseNico.Skip,
		&conf.ValidateNico.Skip, &conf.AnalyzeNicoRun.Skip,
	} {
		*skip = boolPtr(true)
	}
	return conf
}

func TestRunRetainsSkippedResultsAcrossInvocations(t *testing.T) {
	conf := skippedDeployConfig()
	previous := &types.Result{
		BuildNicoSimulatorImages:  &build_types.Result{StratumImage: "registry.example/stratum:pinned"},
		RegisterNicoSimulatorSite: &site_types.Result{SiteID: "site-from-earlier-invocation"},
		ConfigureNico:             &configure_types.Result{SourcePath: "/srv/nico/current-source"},
		DeployNicoPrerequisites:   &prerequisites_types.Result{SourcePath: "/srv/nico/old-source", Managed: true},
	}
	task := Task{conf: conf, workflowConf: workflowConfig(conf, nil)}
	first, err := task.Run(tasks.WorkflowResults{DeployNico: previous})
	assert.NilError(t, err)
	assert.DeepEqual(t, first.DeployNico, previous)
	assert.Assert(t, first.DeployNico != previous)

	// Enable one stage that consumes a retained result without issuing commands.
	conf.DeployNicoPrerequisites.Skip = boolPtr(false)
	conf.DeployNicoPrerequisites.Manage = boolPtr(false)
	task = Task{conf: conf, workflowConf: workflowConfig(conf, nil)}
	second, err := task.Run(first)
	assert.NilError(t, err)
	assert.Assert(t, second.DeployNico != first.DeployNico)
	assert.Equal(t, second.DeployNico.DeployNicoPrerequisites.SourcePath, "/srv/nico/current-source")
	assert.Assert(t, !second.DeployNico.DeployNicoPrerequisites.Managed)
	assert.Equal(t, second.DeployNico.BuildNicoSimulatorImages.StratumImage, "registry.example/stratum:pinned")
	assert.Equal(t, second.DeployNico.RegisterNicoSimulatorSite.SiteID, "site-from-earlier-invocation")
	assert.Equal(t, first.DeployNico.DeployNicoPrerequisites.SourcePath, "/srv/nico/old-source")
	assert.Assert(t, previous.DeployNicoPrerequisites.Managed)

	conf.DeployNicoPrerequisites.Skip = boolPtr(true)
	task = Task{conf: conf, workflowConf: workflowConfig(conf, nil)}
	third, err := task.Run(second)
	assert.NilError(t, err)
	assert.DeepEqual(t, third.DeployNico, second.DeployNico)
}

func TestRunFailurePreservesEarlierResults(t *testing.T) {
	conf := skippedDeployConfig()
	conf.DeployNicoPrerequisites.Skip = boolPtr(false)
	conf.DeployNicoPrerequisites.Manage = boolPtr(false)
	previous := &types.Result{
		RegisterNicoSimulatorSite: &site_types.Result{SiteID: "retained-site"},
	}
	task := Task{conf: conf, workflowConf: workflowConfig(conf, nil)}
	result, err := task.Run(tasks.WorkflowResults{DeployNico: previous})
	assert.ErrorContains(t, err, "requires source_path")
	assert.DeepEqual(t, result.DeployNico, previous)
	assert.Assert(t, result.DeployNico != previous)
}

func TestVMPrerequisitesRunAgainWhenSelected(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	conf := skippedDeployConfig()
	conf.InstallNicoVmPrereqs.Skip = boolPtr(false)
	conf.InstallNicoVmPrereqs.WorkingDirectory = "/srv/nico/new-vms"
	conf.InstallNicoVmPrereqs.RemoteVMBinaryPath = "/usr/local/bin/vm"
	previous := &vm_prerequisites_types.Result{WorkingDirectory: "/srv/nico/old-vms"}
	result := &stages.Results{Result: types.Result{InstallNicoVmPrereqs: previous}}
	task := Task{conf: conf, workflowConf: workflowConfig(conf, nil)}
	assert.NilError(t, task.deployVMs(result))
	assert.Equal(t, result.InstallNicoVmPrereqs.WorkingDirectory, "/srv/nico/new-vms")
	assert.Equal(t, previous.WorkingDirectory, "/srv/nico/old-vms")
}

func dpfVMConfig() types.Config {
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(true)}
	conf.DeployNicoVms.DPF.Enabled = boolPtr(true)
	conf.DeployNicoVms.Machines = 3
	conf.ExerciseNicoMachineFlow.Skip = boolPtr(true)
	return conf
}

// The non-DPF modeled DPUs ran the NVUE DPU shim, which DANTE no longer
// ships. The VM lifecycle without DPF or hardware_only must fail before the
// control plane is deployed, not in deploy-nico-vms hours later.
func TestInitTaskRejectsVMLifecycleWithoutDPF(t *testing.T) {
	_, err := InitTask(workflowConfig(dpfVMConfig(), nil))
	assert.NilError(t, err)
	for name, value := range map[string]*bool{"unset": nil, "disabled": boolPtr(false)} {
		t.Run(name, func(t *testing.T) {
			conf := dpfVMConfig()
			conf.DeployNicoVms.DPF.Enabled = value
			_, err := InitTask(workflowConfig(conf, nil))
			assert.ErrorContains(t, err, "dpf.enabled must be true unless hardware_only: true")
		})
	}
	conf := dpfVMConfig()
	conf.DeployNicoVms.Machines = 4
	_, err = InitTask(workflowConfig(conf, nil))
	assert.ErrorContains(t, err, "machines: 3")

	// Without the VM lifecycle, or with deploy-nico-vms skipped, the stage
	// never runs and its settings are not checked.
	for _, mutate := range []func(*types.Config){
		func(c *types.Config) { c.VMLifecycle = boolPtr(false) },
		func(c *types.Config) { c.DeployNicoVms.Skip = boolPtr(true) },
	} {
		conf := dpfVMConfig()
		conf.DeployNicoVms.DPF.Enabled = boolPtr(false)
		mutate(&conf)
		_, err := InitTask(workflowConfig(conf, nil))
		assert.NilError(t, err)
	}
}

// deploy-nico-vms settings that configured the removed non-DPF lab, or that
// only hardware_only reads, must be rejected instead of silently ignored.
func TestInitTaskRejectsDeployNicoVmsSettingsTheModeIgnores(t *testing.T) {
	for name, test := range map[string]struct {
		mutate       func(*types.Config)
		hardwareOnly bool
	}{
		"dpu_agent_image":          {mutate: func(c *types.Config) { c.DeployNicoVms.DPUAgentImage = "agent:1" }, hardwareOnly: true},
		"dhcp_server_image":        {mutate: func(c *types.Config) { c.DeployNicoVms.DHCPServerImage = "dhcp:1" }, hardwareOnly: true},
		"pxe_artifact_image":       {mutate: func(c *types.Config) { c.DeployNicoVms.PXEArtifactImage = "pxe:1" }, hardwareOnly: true},
		"pxe_builder_base_image":   {mutate: func(c *types.Config) { c.DeployNicoVms.PXEBuilderBaseImage = "base:1" }, hardwareOnly: true},
		"core_image":               {mutate: func(c *types.Config) { c.DeployNicoVms.CoreImage = "core:1" }, hardwareOnly: true},
		"runtime_image":            {mutate: func(c *types.Config) { c.DeployNicoVms.RuntimeImage = "runtime:1" }, hardwareOnly: true},
		"dpu_factory_bmc_password": {mutate: func(c *types.Config) { c.DeployNicoVms.DPUFactoryBMCPassword = "x" }, hardwareOnly: true},
		"sudo_password":            {mutate: func(c *types.Config) { c.DeployNicoVms.SudoPassword = "x" }},
		"bmc":                      {mutate: func(c *types.Config) { c.DeployNicoVms.BMC.SourcePath = "/src/bmc" }},
		"bmc_image":                {mutate: func(c *types.Config) { c.DeployNicoVms.BMCImage = "bmc:1" }},
		"force_inject":             {mutate: func(c *types.Config) { c.DeployNicoVms.ForceInject = 1 }},
		"nested_virtualization":    {mutate: func(c *types.Config) { c.DeployNicoVms.NestedVirtualization = boolPtr(true) }},
	} {
		t.Run(name, func(t *testing.T) {
			conf := dpfVMConfig()
			test.mutate(&conf)
			_, err := InitTask(workflowConfig(conf, nil))
			assert.ErrorContains(t, err, name)

			conf = types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(true)}
			conf.DeployNicoVms.HardwareOnly = boolPtr(true)
			conf.DeployNicoVms.DPF.Enabled = boolPtr(false)
			conf.ExerciseNicoMachineFlow.Skip = boolPtr(true)
			test.mutate(&conf)
			_, err = InitTask(workflowConfig(conf, nil))
			if test.hardwareOnly {
				assert.ErrorContains(t, err, name)
			} else if name != "force_inject" {
				assert.NilError(t, err, "hardware_only reads %s", name)
			}
		})
	}

	// The DPF template and older generated workspaces still set these; the
	// stage ignores them, so they are accepted with a warning.
	conf := dpfVMConfig()
	conf.DeployNicoVms.InfraControllerPath = "/home/user/nico/infra-controller"
	conf.DeployNicoVms.KubeconfigPath = "/home/user/.kube/config"
	conf.DeployNicoVms.KubectlPath = "/snap/microk8s/current/kubectl"
	conf.DeployNicoVms.BMCSourceRepository = "https://example.invalid/infra-controller.git"
	conf.DeployNicoVms.BMCSourceRevision = strings.Repeat("a", 40)
	conf.DeployNicoVms.PXEArtifactBaseImage = "127.0.0.1:5000/nico/nico:tag"
	_, err := InitTask(workflowConfig(conf, nil))
	assert.NilError(t, err)
}
