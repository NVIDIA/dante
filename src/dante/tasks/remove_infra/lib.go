// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package remove_infra

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/destroy_nvcf_function"
	destroynvcftypes "github.com/nvidia/dante/src/dante/tasks/destroy_nvcf_function/types"
	types "github.com/nvidia/dante/src/dante/tasks/remove_infra/types"
)

const (
	TaskName    = "remove-infra"
	Description = "Removes infrastructure resources from cluster"
)

type Task struct {
	// conf is the config for the remove-infra task.
	conf    types.Config
	clients tasks.ClientConfig
	w       tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:    conf.Tasks.RemoveInfra,
		clients: conf.Clients(),
		w:       conf,
	}
	switch conf.Global.Environment {
	case tasks.EnvironmentNoop, "":
	case tasks.EnvironmentMicrok8s:
	case tasks.EnvironmentEKS:
	case tasks.EnvironmentAKS:
	case tasks.EnvironmentGenericK8s:
	case tasks.EnvironmentNVCF:
	default:
		t.conf.Skip = true
		log.Notice(fmt.Sprintf("RemoveInfra not implemented for environment %s", conf.Global.Environment))
		return t, nil
	}
	return t, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: RemoveInfra skipped")
		return r, nil
	}

	log.Notice(fmt.Sprintf("using environment: %s", t.w.Global.Environment))
	switch t.w.Global.Environment {
	case tasks.EnvironmentNoop, "":
		return r, nil
	case tasks.EnvironmentMicrok8s:
		return t.removeMicroK8s(r)
	case tasks.EnvironmentEKS:
		return t.removeEKS(r)
	case tasks.EnvironmentAKS:
		return t.removeAKS(r)
	case tasks.EnvironmentGenericK8s:
		return t.removeGenericK8s(r)
	case tasks.EnvironmentNVCF:
		return t.delegateToDestroyNvcfFunction(r)
	default:
		panic("Dev error - don't allow the state to be created with invalid environment")
	}
}

func (t Task) GetName() string {
	return TaskName
}

// delegateToDestroyNvcfFunction maps the remove-infra NVCF config to the new destroy-nvcf-function task
func (t Task) delegateToDestroyNvcfFunction(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	log.Notice("NOTE: Using remove-infra for NVCF function deletion is deprecated.")
	log.Notice("Please update your workflow to use the 'destroy-nvcf-function' task instead.")
	log.Notice("Example migration:")
	log.Notice("  tasks:")
	log.Notice("    destroy-nvcf-function:")
	log.Notice("      function_name: \"<function-name>\"")
	log.Notice("  # OR:")
	log.Notice("    destroy-nvcf-function:")
	log.Notice("      function_id: \"<function-id>\"")
	log.Notice("      version_id: \"<version-id>\"")

	// Map the config from remove-infra to destroy-nvcf-function
	mappedConfig := t.w
	mappedConfig.Tasks.DestroyNvcfFunction = destroynvcftypes.Config{
		FunctionName: t.w.Tasks.DeployInfra.NVCF.StreamingFunctionName,
		Skip:         t.conf.Skip,
	}

	// Initialize and run the destroy-nvcf-function task
	task, err := destroy_nvcf_function.InitTask(mappedConfig)
	if err != nil {
		return r, fmt.Errorf("failed to init destroy-nvcf-function task: %w", err)
	}

	return task.Run(r)
}
