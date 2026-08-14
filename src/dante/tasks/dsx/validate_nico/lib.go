// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico/types"
)

const (
	TaskName    = "validate-nico"
	Description = "Validates NICo Core, REST, Flow, and site-agent Kubernetes deployment health"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ValidateNico, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("validate-nico skipped")
		return r, nil
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	sourcePath := t.conf.SourcePath
	if sourcePath == "" && r.ConfigureNico != nil {
		sourcePath = r.ConfigureNico.SourcePath
	}
	healthCheckRan := false
	if (t.conf.RunUpstreamHealthCheck == nil || *t.conf.RunUpstreamHealthCheck) && sourcePath != "" {
		if err := client.RunHealthCheck(sourcePath); err != nil {
			return r, err
		}
		healthCheckRan = true
	}
	checks := t.conf.Namespaces
	if len(checks) == 0 {
		required := true
		checks = []types.NamespaceCheck{
			{Name: "postgres", Required: &required},
			{Name: "temporal", Required: &required},
			{Name: "nico-system", Required: &required},
			{Name: "nico-rest", Required: &required},
			{Name: "flow", Required: &required},
		}
	}
	req := nico.ValidationRequest{
		Namespaces:       make([]nico.NamespaceCheck, 0, len(checks)),
		StabilitySeconds: t.conf.StabilitySeconds,
	}
	for _, check := range checks {
		required := check.Required == nil || *check.Required
		req.Namespaces = append(req.Namespaces, nico.NamespaceCheck{Name: check.Name, Required: required})
	}
	validated, err := client.Validate(req)
	if err != nil {
		return r, err
	}
	result := &types.Result{Passed: validated.Passed, UpstreamHealthCheckRan: healthCheckRan, Namespaces: make([]types.NamespaceResult, 0, len(validated.Namespaces))}
	for _, namespace := range validated.Namespaces {
		result.Namespaces = append(result.Namespaces, types.NamespaceResult{Name: namespace.Name, PodCount: namespace.PodCount, ReadyPodCount: namespace.ReadyPodCount, Passed: namespace.Passed, Message: namespace.Message})
	}
	r.ValidateNico = result
	if !validated.Passed && (t.conf.FailOnError == nil || *t.conf.FailOnError) {
		return r, fmt.Errorf("one or more required NICo validation gates failed")
	}
	return r, nil
}
