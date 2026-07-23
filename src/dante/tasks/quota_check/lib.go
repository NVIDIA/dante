// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package quota_check

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	_ "github.com/nvidia/dante/src/dante/tasks/quota_check/types"
)

const (
	IACModule   = "k8s_deployment"
	TaskName    = "quota-check"
	Description = "Checks cloud provider resource quotas"
)

type Task struct {
	w tasks.WorkflowConfig
}

func InitTask(w tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing quota-check task")
	t := Task{
		w: w,
	}
	if t.w.Tasks.QuotaCheck.Skip {
		log.Notice("OK: QuotaCheck skipped")
		return t, nil
	}
	switch w.Global.Environment {
	case tasks.EnvironmentAKS:
	case tasks.EnvironmentEKS:
	case tasks.EnvironmentMicrok8s:
	case tasks.EnvironmentNVCF:
	default:
		t.w.Tasks.QuotaCheck.Skip = true
		log.Notice(fmt.Sprintf("QuotaCheck not implemented for environment %s", w.Global.Environment))
		return t, nil
	}
	t.validateOptions()
	return t, nil
}

func (t Task) validateOptions() error {
	if t.w.Tasks.QuotaCheck.Skip {
		log.Info("quota-check task disabled")
		return nil
	}
	env := t.w.Global.Environment
	switch env {
	case tasks.EnvironmentAKS:
	case tasks.EnvironmentEKS:
		// TODO acwrenn
		// Validate EKS options
	case tasks.EnvironmentMicrok8s:
		// Valid, nothing to do
	case tasks.EnvironmentNVCF:
		// TODO acwrenn
		// Validate the GPU Capacity
	case "":
		env = "<blank>"
		fallthrough
	default:
		log.Suggestion("Environment not understood for quota check task", &t.w, &t.w.Global.Environment, "<eks|microk8s|aks|nvcf>")
		return fmt.Errorf("environment not understood: %s", env)
	}
	return nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.w.Tasks.QuotaCheck.Skip {
		log.Notice("OK: QuotaCheck skipped")
		return r, nil
	}

	log.Notice(fmt.Sprintf("using environment: %s", t.w.Global.Environment))
	switch t.w.Global.Environment {
	case tasks.EnvironmentEKS:
		return t.checkEKSQuotas(r)
	case tasks.EnvironmentAKS:
		return t.checkAKSQuotas(r)
	case tasks.EnvironmentMicrok8s:
		log.Notice("OK: Quota check not required for microk8s environment")
		return r, nil
	case tasks.EnvironmentNVCF:
		log.Notice("OK: Quota check not required for nvcf environment")
		return r, nil
	default:
		return r, fmt.Errorf("unsupported environment for quota check: %s", t.w.Global.Environment)
	}
}

func (t Task) GetName() string {
	return TaskName
}
