// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_api

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico_api/types"
)

const (
	TaskName    = "validate-nico-api"
	Description = "Validates a NICo REST probe or an authenticated resource lifecycle with state convergence"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ValidateNicoApi, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	mode := strings.ToLower(strings.TrimSpace(t.conf.ValidationMode))
	if mode == "" {
		mode = "probe"
	}
	if mode == "lifecycle" {
		return t.runLifecycle(r)
	}
	if mode != "probe" {
		return r, fmt.Errorf("%s validation_mode must be probe or lifecycle", TaskName)
	}
	return t.runProbe(r)
}

func (t Task) runProbe(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(sshClient).ValidateAPI(nico_lab.APIRequest{
		URL: t.conf.URL, ExpectedStatus: t.conf.ExpectedStatus, TimeoutSeconds: t.conf.TimeoutSeconds,
		InsecureSkipVerify: t.conf.InsecureSkipVerify != nil && *t.conf.InsecureSkipVerify,
	})
	if err != nil {
		return r, err
	}
	r.ValidateNicoApi = &types.Result{URL: result.URL, StatusCode: result.StatusCode, DurationMS: result.DurationMS}
	return r, nil
}

func (t Task) runLifecycle(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if r.ValidateNico == nil || !r.ValidateNico.Passed {
		return r, fmt.Errorf("%s lifecycle mode requires successful validate-nico workload readiness evidence", TaskName)
	}
	request, err := t.lifecycleRequest()
	if err != nil {
		return r, err
	}
	contract, err := t.loadOpenAPIContract(r)
	if err != nil {
		return r, err
	}
	request.OpenAPISpec = contract.Document
	request.OpenAPISource = contract.Path
	request.OpenAPIRevision = contract.Revision
	client := nico.NewLifecycleHTTPClient(nil, t.conf.InsecureSkipVerify != nil && *t.conf.InsecureSkipVerify)
	result, lifecycleErr := client.ValidateLifecycle(context.Background(), request)
	r.ValidateNicoApi = &types.Result{URL: request.BaseURL, StatusCode: lifecycleStatusCode(result), Lifecycle: taskLifecycleResult(result)}
	if lifecycleErr != nil {
		return r, fmt.Errorf("validate authenticated NICo lifecycle: %w", lifecycleErr)
	}
	return r, nil
}

func (t Task) loadOpenAPIContract(r tasks.WorkflowResults) (nico.OpenAPIContract, error) {
	sourcePath := strings.TrimSpace(t.conf.SourcePath)
	if sourcePath == "" && r.ConfigureNico != nil {
		sourcePath = r.ConfigureNico.SourcePath
	}
	if sourcePath == "" && r.CheckoutNicoSource != nil {
		sourcePath = r.CheckoutNicoSource.SourcePath
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return nico.OpenAPIContract{}, err
	}
	defer closeSSH()
	contract, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).LoadOpenAPIContract(sourcePath, t.conf.OpenAPISpecPath)
	if err != nil {
		return nico.OpenAPIContract{}, fmt.Errorf("load OpenAPI contract from deployed NICo revision: %w", err)
	}
	return contract, nil
}

func lifecycleStatusCode(result nico.LifecycleResult) int {
	for _, operation := range result.Operations {
		if operation.StatusCode != 0 {
			return operation.StatusCode
		}
	}
	return 0
}

func (t Task) lifecycleRequest() (nico.LifecycleRequest, error) {
	nicoUI := report_visualizer.NormalizeNICoUIConfig(t.workflowConf.Global.Visualizer.NICoUI)
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)

	baseURL := strings.TrimSpace(t.conf.BaseURL)
	if baseURL == "" {
		baseURL = "http://" + net.JoinHostPort(restProxy.LocalHost, fmt.Sprint(restProxy.LocalPort))
	}
	tokenURL := strings.TrimSpace(t.conf.TokenURL)
	if tokenURL == "" {
		tokenURL = "http://" + net.JoinHostPort(keycloakProxy.LocalHost, fmt.Sprint(keycloakProxy.LocalPort)) + nicoUI.DevelopmentAuth.TokenPath
	}
	clientID := firstConfigured(t.conf.ClientID, nicoUI.DevelopmentAuth.ClientID)
	clientSecret := firstConfigured(t.conf.ClientSecret, nicoUI.DevelopmentAuth.ClientSecret)
	organization := firstConfigured(t.conf.Organization, nicoUI.Organization)
	if baseURL == "" || tokenURL == "" || clientID == "" || clientSecret == "" || organization == "" {
		return nico.LifecycleRequest{}, fmt.Errorf("%s lifecycle mode requires REST and Keycloak endpoints, client credentials, and organization", TaskName)
	}
	return nico.LifecycleRequest{
		BaseURL: baseURL, TokenURL: tokenURL, ClientID: clientID, ClientSecret: clientSecret,
		Organization: organization, EnvironmentType: t.conf.EnvironmentType,
		ExpectedMachineCount:   t.conf.ExpectedMachineCount,
		Timeout:                time.Duration(t.conf.LifecycleTimeoutSeconds) * time.Second,
		PollInterval:           time.Duration(t.conf.PollIntervalSeconds) * time.Second,
		PowerAction:            t.conf.PowerAction,
		RequireTaskIdentifiers: t.conf.RequireTaskIdentifiers != nil && *t.conf.RequireTaskIdentifiers,
		AllocationRequest:      t.conf.AllocationRequest, InstanceRequest: t.conf.InstanceRequest,
		Capabilities: nico.LifecycleCapabilities{
			Discovery:    boolDefault(t.conf.Capabilities.Discovery, true),
			Allocation:   boolDefault(t.conf.Capabilities.Allocation, true),
			Instance:     boolDefault(t.conf.Capabilities.Instance, true),
			Provisioning: boolDefault(t.conf.Capabilities.Provisioning, true),
			Power:        boolDefault(t.conf.Capabilities.Power, false),
		},
	}, nil
}

func firstConfigured(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func boolDefault(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func taskLifecycleResult(result nico.LifecycleResult) *types.LifecycleResult {
	converted := &types.LifecycleResult{
		EnvironmentType: result.EnvironmentType, Authenticated: result.Authenticated,
		Certification: result.Certification, Passed: result.Passed, MachineCount: result.MachineCount,
		Operations: make([]types.LifecycleOperationResult, 0, len(result.Operations)),
		Skipped:    make([]types.LifecycleSkip, 0, len(result.Skipped)),
	}
	for _, operation := range result.Operations {
		entry := types.LifecycleOperationResult{
			Name: operation.Name, Method: operation.Method, Path: operation.Path,
			StatusCode: operation.StatusCode, DurationMS: operation.DurationMS,
			ResourceType: operation.ResourceType, ResourceID: operation.ResourceID,
			TaskID: operation.TaskID, TaskRunID: operation.TaskRunID,
			ExpectedTerminal: operation.ExpectedTerminal, ActualTerminal: operation.ActualTerminal,
			Passed: operation.Passed, Message: operation.Message,
			Transitions: make([]types.LifecycleTransition, 0, len(operation.Transitions)),
		}
		for _, transition := range operation.Transitions {
			entry.Transitions = append(entry.Transitions, types.LifecycleTransition{State: transition.State, ObservedAt: transition.ObservedAt})
		}
		converted.Operations = append(converted.Operations, entry)
	}
	for _, skipped := range result.Skipped {
		converted.Skipped = append(converted.Skipped, types.LifecycleSkip{Operation: skipped.Operation, Reason: skipped.Reason})
	}
	return converted
}
