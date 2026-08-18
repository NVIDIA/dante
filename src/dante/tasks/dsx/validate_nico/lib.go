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
	var healthCheckErr error
	if (t.conf.RunUpstreamHealthCheck == nil || *t.conf.RunUpstreamHealthCheck) && sourcePath != "" {
		healthCheckRan = true
		healthCheckErr = client.RunHealthCheck(sourcePath)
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
		Resources:        make([]nico.ResourceCheck, 0),
		StabilitySeconds: t.conf.StabilitySeconds,
	}
	for _, check := range checks {
		required := check.Required == nil || *check.Required
		req.Namespaces = append(req.Namespaces, nico.NamespaceCheck{Name: check.Name, Required: required})
	}
	resources := t.conf.Resources
	if len(resources) == 0 {
		resources = defaultResourceChecks()
	}
	for _, check := range resources {
		required := check.Required == nil || *check.Required
		requireEndpoints := check.RequireEndpoints == nil || *check.RequireEndpoints
		req.Resources = append(req.Resources, nico.ResourceCheck{
			Component: check.Component, Kind: check.Kind, Namespace: check.Namespace, Name: check.Name,
			Required: required, RequireEndpoints: requireEndpoints,
		})
	}
	validated, err := client.Validate(req)
	if err != nil {
		return r, err
	}
	result := &types.Result{
		Passed: validated.Passed && healthCheckErr == nil, UpstreamHealthCheckRan: healthCheckRan,
		Namespaces: make([]types.NamespaceResult, 0, len(validated.Namespaces)),
		Resources:  make([]types.ResourceResult, 0, len(validated.Resources)),
	}
	for _, namespace := range validated.Namespaces {
		result.Namespaces = append(result.Namespaces, types.NamespaceResult{Name: namespace.Name, PodCount: namespace.PodCount, ReadyPodCount: namespace.ReadyPodCount, Passed: namespace.Passed, Message: namespace.Message})
	}
	for _, resource := range validated.Resources {
		result.Resources = append(result.Resources, types.ResourceResult{
			Component: resource.Component, Kind: resource.Kind, Namespace: resource.Namespace, Name: resource.Name,
			Desired: resource.Desired, Ready: resource.Ready, Passed: resource.Passed, Message: resource.Message,
		})
		if !resource.Passed {
			log.Warn("NICo component readiness gate failed", "component", resource.Component, "kind", resource.Kind,
				"namespace", resource.Namespace, "name", resource.Name, "message", resource.Message)
		}
	}
	r.ValidateNico = result
	if healthCheckErr != nil {
		return r, fmt.Errorf("upstream NICo health check failed: %w", healthCheckErr)
	}
	if !validated.Passed && (t.conf.FailOnError == nil || *t.conf.FailOnError) {
		return r, fmt.Errorf("one or more required NICo validation gates failed")
	}
	return r, nil
}

func defaultResourceChecks() []types.ResourceCheck {
	return []types.ResourceCheck{
		{Component: "Core", Kind: "Deployment", Namespace: "nico-system", Name: "nico-api"},
		{Component: "Core", Kind: "Deployment", Namespace: "nico-system", Name: "nico-dhcp"},
		{Component: "Core", Kind: "StatefulSet", Namespace: "nico-system", Name: "nico-dns"},
		{Component: "Core", Kind: "Deployment", Namespace: "nico-system", Name: "nico-pxe"},
		{Component: "REST", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-api"},
		{Component: "REST", Kind: "Service", Namespace: "nico-rest", Name: "nico-rest-api"},
		{Component: "REST workflow", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-cloud-worker"},
		{Component: "REST workflow", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-site-worker"},
		{Component: "REST site manager", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-site-manager"},
		{Component: "REST certificate manager", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-cert-manager"},
		{Component: "Temporal", Kind: "Deployment", Namespace: "temporal", Name: "temporal-frontend"},
		{Component: "Temporal", Kind: "Service", Namespace: "temporal", Name: "temporal-frontend"},
		{Component: "Temporal UI", Kind: "Deployment", Namespace: "temporal", Name: "temporal-web"},
		{Component: "Temporal UI", Kind: "Service", Namespace: "temporal", Name: "temporal-web"},
		{Component: "Keycloak", Kind: "Deployment", Namespace: "nico-rest", Name: "keycloak"},
		{Component: "Keycloak", Kind: "Service", Namespace: "nico-rest", Name: "keycloak"},
		{Component: "Flow", Kind: "Deployment", Namespace: "flow", Name: "flow"},
		{Component: "Flow", Kind: "Service", Namespace: "flow", Name: "flow"},
		{Component: "Site agent", Kind: "StatefulSet", Namespace: "nico-rest", Name: "nico-rest-site-agent"},
		{Component: "Site agent", Kind: "Service", Namespace: "nico-rest", Name: "nico-rest-site-agent"},
	}
}
