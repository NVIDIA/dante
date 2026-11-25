// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_infra

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	create_nvcf_function "github.com/nvidia/dante/src/dante/tasks/create_nvcf_function"
	deploy_gpu_operator "github.com/nvidia/dante/src/dante/tasks/deploy_gpu_operator"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_infra/types"
	deploy_nvcf_byoc "github.com/nvidia/dante/src/dante/tasks/deploy_nvcf_byoc"
)

const (
	TaskName    = "setup-infra"
	Description = "DEPRECATED: Sets up infrastructure for target environment"
	Deprecated  = true
)

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DeployInfra,
		clients:      conf.Clients(),
		workflowConf: conf,
	}
	switch conf.Global.Environment {
	case tasks.EnvironmentNoop, "":
	case tasks.EnvironmentMicrok8s:
	case tasks.EnvironmentGenericK8s:
	case tasks.EnvironmentNVCF:
	case tasks.EnvironmentNVCFBYOC:
	default:
		t.conf.Skip = true
		log.Notice(fmt.Sprintf("DeployInfra not implemented for environment %s", conf.Global.Environment))
		return t, nil
	}

	t.validateOptions()
	return t, nil
}

func (t *Task) validateOptions() {
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: DeployInfra skipped")
		return r, nil
	}

	log.Notice(fmt.Sprintf("using environment: %s", t.workflowConf.Global.Environment))
	switch t.workflowConf.Global.Environment {
	case tasks.EnvironmentNoop, "":
		return r, nil
	case tasks.EnvironmentMicrok8s:
		return t.setupMicroK8s(r)
	case tasks.EnvironmentGenericK8s:
		return t.setupGenericK8s(r)
	case tasks.EnvironmentNVCF:
		return t.delegateToNVCF(r)
	case tasks.EnvironmentNVCFBYOC:
		return t.delegateToNVCFBYOC(r)
	default:
		panic("Dev error - don't allow the state to be created with invalid environment")
	}
}

// deployGPUOperator delegates to the deploy-gpu-operator task using the same workflow config.
// This allows users to configure version/repo/namespace in dante.yaml while ensuring ordering within setup-infra.
func (t Task) deployGPUOperator(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	task, err := deploy_gpu_operator.InitTask(t.workflowConf)
	if err != nil {
		return r, fmt.Errorf("failed to init deploy-gpu-operator task: %w", err)
	}
	return task.Run(r)
}

// delegateToNVCF maps the deploy_infra NVCF config to the new create_nvcf_function task
func (t Task) delegateToNVCF(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	log.Notice("NOTE: The NVCF functionality in setup-infra is deprecated.")
	log.Notice("Please update your workflow to use the 'create-nvcf-function' task instead.")
	log.Notice("Example migration:")
	log.Notice("  tasks:")
	log.Notice("    create-nvcf-function:")
	log.Notice("      streaming_function_name: <your-function-name>")
	log.Notice("      streaming_container_image: <your-image>")
	log.Notice("      # ... other NVCF config fields")

	// Map the config from deploy_infra to create_nvcf_function
	mappedConfig := t.workflowConf
	mappedConfig.Tasks.CreateNvcfFunction.StreamingFunctionName = t.conf.NVCF.StreamingFunctionName
	mappedConfig.Tasks.CreateNvcfFunction.StreamingServerPort = t.conf.NVCF.StreamingServerPort
	mappedConfig.Tasks.CreateNvcfFunction.ControlServerPort = t.conf.NVCF.ControlServerPort
	mappedConfig.Tasks.CreateNvcfFunction.StreamingContainerImage = t.conf.NVCF.StreamingContainerImage
	mappedConfig.Tasks.CreateNvcfFunction.ContainerEnvironment = t.conf.NVCF.ContainerEnvironment
	mappedConfig.Tasks.CreateNvcfFunction.ContainerSecret = t.conf.NVCF.ContainerSecret
	mappedConfig.Tasks.CreateNvcfFunction.FunctionID = t.conf.NVCF.FunctionID
	mappedConfig.Tasks.CreateNvcfFunction.VersionID = t.conf.NVCF.VersionID

	// Initialize and run the create_nvcf_function task
	task, err := create_nvcf_function.InitTask(mappedConfig)
	if err != nil {
		return r, fmt.Errorf("failed to init create_nvcf_function task: %w", err)
	}

	newResults, err := task.Run(r)
	if err != nil {
		return r, fmt.Errorf("failed to run create_nvcf_function task: %w", err)
	}

	// Map the results back to deploy_infra results for backwards compatibility
	if newResults.CreateNvcfFunction != nil {
		r.DeployInfra = &types.Result{
			NVCFFunctionID: newResults.CreateNvcfFunction.NVCFFunctionID,
			NVCFVersionID:  newResults.CreateNvcfFunction.NVCFVersionID,
			ProxyAddress:   newResults.CreateNvcfFunction.ProxyAddress,
			ProxyPort:      newResults.CreateNvcfFunction.ProxyPort,
		}
	}

	return r, nil
}

// delegateToNVCFBYOC maps the deploy_infra BYOC config to the new deploy_nvcf_byoc task
func (t Task) delegateToNVCFBYOC(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	log.Notice("NOTE: The BYOC functionality in setup-infra is deprecated.")
	log.Notice("Please update your workflow to use the 'deploy-nvcf-byoc' task instead.")
	log.Notice("Example migration:")
	log.Notice("  tasks:")
	log.Notice("    deploy-nvcf-byoc:")
	log.Notice("      cluster_id: <your-cluster-id>")
	log.Notice("      cluster_service_key: <your-service-key>")
	log.Notice("      region: <your-region>")

	// Copy config values from setup-infra (deploy_infra) to deploy_nvcf_byoc
	// Only copy if not already set to respect user's explicit configuration
	mappedConfig := t.workflowConf
	if mappedConfig.Tasks.DeployNvcfByoc.ClusterID == "" {
		mappedConfig.Tasks.DeployNvcfByoc.ClusterID = t.conf.BYOC.ClusterID
		log.Debug("Copying ClusterID from setup-infra to deploy-nvcf-byoc", "value", t.conf.BYOC.ClusterID)
	} else {
		log.Debug("Preserving user's explicit ClusterID in deploy-nvcf-byoc", "value", mappedConfig.Tasks.DeployNvcfByoc.ClusterID)
	}
	if mappedConfig.Tasks.DeployNvcfByoc.ClusterServiceKey == "" {
		mappedConfig.Tasks.DeployNvcfByoc.ClusterServiceKey = t.conf.BYOC.ClusterServiceKey
		log.Debug("Copying ClusterServiceKey from setup-infra to deploy-nvcf-byoc")
	} else {
		log.Debug("Preserving user's explicit ClusterServiceKey in deploy-nvcf-byoc")
	}
	if mappedConfig.Tasks.DeployNvcfByoc.Region == "" {
		mappedConfig.Tasks.DeployNvcfByoc.Region = t.conf.BYOC.Region
		log.Debug("Copying Region from setup-infra to deploy-nvcf-byoc", "value", t.conf.BYOC.Region)
	} else {
		log.Debug("Preserving user's explicit Region in deploy-nvcf-byoc", "value", mappedConfig.Tasks.DeployNvcfByoc.Region)
	}

	// Initialize and run the deploy_nvcf_byoc task
	task, err := deploy_nvcf_byoc.InitTask(mappedConfig)
	if err != nil {
		return r, fmt.Errorf("failed to init deploy_nvcf_byoc task: %w", err)
	}

	newResults, err := task.Run(r)
	if err != nil {
		return r, fmt.Errorf("failed to run deploy_nvcf_byoc task: %w", err)
	}

	// Map the results back to deploy_infra results for backwards compatibility
	r.DeployInfra = &types.Result{}

	return newResults, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) GetAttributes(r tasks.WorkflowResults) map[string]string {
	attrs := make(map[string]string)

	if r.DeployInfra == nil {
		return attrs
	}

	attrs["nvcf.function_id"] = r.DeployInfra.NVCFFunctionID
	attrs["nvcf.version_id"] = r.DeployInfra.NVCFVersionID

	return attrs
}
