// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/tasks/dsx/stratumsim/validation"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/validate_nico/types"
)

const (
	stageName = "validate-nico"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

type validationClient interface {
	RunHealthCheck(string) error
	Validate(nico.ValidationRequest) (nico.ValidationResult, error)
}

// Run executes the validate-nico stage: Validates NICo workload readiness and
// optional authenticated read-only API behavior. It records its result on
// prior.ValidateNico so later stages can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.ValidateNico, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("validate-nico skipped")
		return nil
	}
	if err := validation.CheckReport(prior.Workflow); err != nil {
		prior.ValidateNico = &types.Result{Passed: false, ValidationMessage: err.Error()}
		return err
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		prior.ValidateNico = &types.Result{
			Passed:            false,
			ValidationMessage: fmt.Sprintf("connect to collect exact NICo readiness evidence: %v", err),
			Namespaces:        []types.NamespaceResult{},
			Resources:         []types.ResourceResult{},
		}
		if apiValidationEnabled(t.conf.APIValidationMode) {
			readinessOp, readinessErr := workloadReadinessOperation(prior.ValidateNico)
			prior.ValidateNico.Lifecycle = taskLifecycleResult(stoppedLifecycleResult(
				t.conf.EnvironmentType, readinessOp, "NICo API validation", readinessErr.Error(),
			))
		}
		return err
	}
	retainSSH := false
	defer func() {
		if !retainSSH {
			closeSSH()
		}
	}()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow))
	retainSSH, err = validation.Restore(t.workflowConf, prior.Workflow, sshClient, closeSSH)
	if err != nil {
		return err
	}
	readinessErr := t.runValidation(prior, client)
	cleanupAPIForwards := func() {}
	if readinessErr == nil && (strings.EqualFold(strings.TrimSpace(t.conf.APIValidationMode), "lifecycle") || strings.EqualFold(strings.TrimSpace(t.conf.APIValidationMode), "deployment")) && dante_exec.DefaultExecMode != "dry-run" {
		cleanupAPIForwards, err = t.ensureLifecycleEndpointForwards(sshClient, client)
		if err != nil {
			if prior.ValidateNico != nil {
				prior.ValidateNico.Passed = false
				if prior.ValidateNico.ValidationMessage == "" {
					prior.ValidateNico.ValidationMessage = err.Error()
				}
				readinessOp, readinessOpErr := workloadReadinessOperation(prior.ValidateNico)
				if readinessOpErr == nil {
					prior.ValidateNico.Lifecycle = taskLifecycleResult(stoppedLifecycleResult(
						t.conf.EnvironmentType, readinessOp, "authenticated read-only NICo API operations", err.Error(),
					))
				}
			}
			return err
		}
		if t.retainUIEndpointForwards(cleanupAPIForwards, closeSSH) {
			retainSSH = true
			cleanupAPIForwards = func() {}
		}
	}
	defer cleanupAPIForwards()
	apiErr := t.runAPIValidation(prior, client, nico_lab.NewClient(sshClient))
	if apiErr != nil && prior.ValidateNico != nil {
		prior.ValidateNico.Passed = false
		if prior.ValidateNico.ValidationMessage == "" {
			prior.ValidateNico.ValidationMessage = apiErr.Error()
		}
	}
	if readinessErr != nil {
		return readinessErr
	}
	return apiErr
}

func apiValidationEnabled(mode string) bool {
	mode = strings.ToLower(strings.TrimSpace(mode))
	return mode != "" && mode != "disabled"
}

func (t stage) runValidation(prior *stages.Results, client validationClient) error {
	sourcePath := t.conf.SourcePath
	if sourcePath == "" && prior.ConfigureNico != nil {
		sourcePath = prior.ConfigureNico.SourcePath
	}
	healthCheckRan := false
	var healthCheckErr error
	if (t.conf.RunUpstreamHealthCheck == nil || *t.conf.RunUpstreamHealthCheck) && sourcePath != "" {
		healthCheckRan = true
		healthCheckErr = client.RunHealthCheck(sourcePath)
	}
	checks := t.conf.Namespaces
	if len(checks) == 0 {
		checks = defaultNamespaceChecks()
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
	validated, validationErr := client.Validate(req)
	result := &types.Result{
		Passed: validationErr == nil && validated.Passed && healthCheckErr == nil, UpstreamHealthCheckRan: healthCheckRan,
		UpstreamHealthCheckPassed: healthCheckRan && healthCheckErr == nil,
		Namespaces:                make([]types.NamespaceResult, 0, len(validated.Namespaces)),
		Resources:                 make([]types.ResourceResult, 0, len(validated.Resources)),
	}
	if healthCheckErr != nil {
		result.UpstreamHealthCheckMessage = healthCheckErr.Error()
	}
	if validationErr != nil {
		result.ValidationMessage = validationErr.Error()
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
	prior.ValidateNico = result
	if validationErr != nil {
		return fmt.Errorf("collect exact NICo readiness evidence: %w", validationErr)
	}
	if healthCheckErr != nil {
		return fmt.Errorf("upstream NICo health check failed: %w", healthCheckErr)
	}
	if !validated.Passed && (t.conf.FailOnError == nil || *t.conf.FailOnError) {
		return fmt.Errorf("one or more required NICo validation gates failed")
	}
	return nil
}

func defaultNamespaceChecks() []types.NamespaceCheck {
	required := true
	return []types.NamespaceCheck{
		{Name: "postgres", Required: &required},
		{Name: "temporal", Required: &required},
		{Name: "nico-system", Required: &required},
		{Name: "nico-rest", Required: &required},
		{Name: "flow", Required: &required},
		{Name: "vault", Required: &required},
		{Name: "cert-manager", Required: &required},
		{Name: "external-secrets", Required: &required},
		{Name: "metallb-system", Required: &required},
		{Name: "local-path-storage", Required: &required},
	}
}

func defaultResourceChecks() []types.ResourceCheck {
	return []types.ResourceCheck{
		{Component: "Core", Kind: "Deployment", Namespace: "nico-system", Name: "nico-api"},
		{Component: "Core", Kind: "Service", Namespace: "nico-system", Name: "nico-api"},
		{Component: "Core", Kind: "Deployment", Namespace: "nico-system", Name: "nico-bmc-proxy"},
		{Component: "Core", Kind: "Service", Namespace: "nico-system", Name: "nico-bmc-proxy"},
		{Component: "Core", Kind: "Deployment", Namespace: "nico-system", Name: "nico-dhcp"},
		{Component: "Core", Kind: "Service", Namespace: "nico-system", Name: "nico-dhcp"},
		{Component: "Core", Kind: "StatefulSet", Namespace: "nico-system", Name: "nico-dns"},
		{Component: "Core", Kind: "Service", Namespace: "nico-system", Name: "nico-dns"},
		{Component: "Core", Kind: "Deployment", Namespace: "nico-system", Name: "nico-hardware-health"},
		{Component: "Core", Kind: "Service", Namespace: "nico-system", Name: "nico-hardware-health"},
		{Component: "Core", Kind: "StatefulSet", Namespace: "nico-system", Name: "nico-ntp"},
		{Component: "Core", Kind: "Service", Namespace: "nico-system", Name: "nico-ntp"},
		{Component: "Core", Kind: "Deployment", Namespace: "nico-system", Name: "nico-pxe"},
		{Component: "Core", Kind: "Service", Namespace: "nico-system", Name: "nico-pxe"},
		{Component: "Core", Kind: "Deployment", Namespace: "nico-system", Name: "nico-ssh-console-rs"},
		{Component: "Core", Kind: "Service", Namespace: "nico-system", Name: "nico-ssh-console-rs"},
		{Component: "REST", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-api"},
		{Component: "REST", Kind: "Service", Namespace: "nico-rest", Name: "nico-rest-api"},
		{Component: "REST workflow", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-cloud-worker"},
		{Component: "REST workflow", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-site-worker"},
		{Component: "REST site manager", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-site-manager"},
		{Component: "REST site manager", Kind: "Service", Namespace: "nico-rest", Name: "nico-rest-site-manager"},
		{Component: "REST certificate manager", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-cert-manager"},
		{Component: "REST certificate manager", Kind: "Service", Namespace: "nico-rest", Name: "nico-rest-cert-manager"},
		{Component: "Temporal", Kind: "Deployment", Namespace: "temporal", Name: "temporal-frontend"},
		{Component: "Temporal", Kind: "Service", Namespace: "temporal", Name: "temporal-frontend"},
		{Component: "Temporal history", Kind: "Deployment", Namespace: "temporal", Name: "temporal-history"},
		{Component: "Temporal history", Kind: "Service", Namespace: "temporal", Name: "temporal-history-headless"},
		{Component: "Temporal matching", Kind: "Deployment", Namespace: "temporal", Name: "temporal-matching"},
		{Component: "Temporal matching", Kind: "Service", Namespace: "temporal", Name: "temporal-matching-headless"},
		{Component: "Temporal worker", Kind: "Deployment", Namespace: "temporal", Name: "temporal-worker"},
		{Component: "Temporal worker", Kind: "Service", Namespace: "temporal", Name: "temporal-worker-headless"},
		{Component: "Temporal UI", Kind: "Deployment", Namespace: "temporal", Name: "temporal-web"},
		{Component: "Temporal UI", Kind: "Service", Namespace: "temporal", Name: "temporal-web"},
		{Component: "Temporal admin tools", Kind: "Deployment", Namespace: "temporal", Name: "temporal-admintools"},
		{Component: "Keycloak", Kind: "Deployment", Namespace: "nico-rest", Name: "keycloak"},
		{Component: "Keycloak", Kind: "Service", Namespace: "nico-rest", Name: "keycloak"},
		{Component: "Flow", Kind: "Deployment", Namespace: "flow", Name: "flow"},
		{Component: "Flow", Kind: "Service", Namespace: "flow", Name: "flow"},
		{Component: "Site agent", Kind: "StatefulSet", Namespace: "nico-rest", Name: "nico-rest-site-agent"},
		{Component: "Site agent", Kind: "Service", Namespace: "nico-rest", Name: "nico-rest-site-agent"},
		{Component: "PostgreSQL operator", Kind: "Deployment", Namespace: "postgres", Name: "postgres-operator"},
		{Component: "PostgreSQL operator", Kind: "Service", Namespace: "postgres", Name: "postgres-operator"},
		{Component: "NICo PostgreSQL", Kind: "StatefulSet", Namespace: "postgres", Name: "nico-pg-cluster"},
		{Component: "NICo PostgreSQL", Kind: "Service", Namespace: "postgres", Name: "nico-pg-cluster"},
		{Component: "Platform PostgreSQL", Kind: "StatefulSet", Namespace: "postgres", Name: "postgres"},
		{Component: "Platform PostgreSQL", Kind: "Service", Namespace: "postgres", Name: "postgres"},
		{Component: "Vault", Kind: "StatefulSet", Namespace: "vault", Name: "vault"},
		{Component: "Vault", Kind: "Service", Namespace: "vault", Name: "vault"},
		{Component: "cert-manager", Kind: "Deployment", Namespace: "cert-manager", Name: "cert-manager"},
		{Component: "cert-manager CA injector", Kind: "Deployment", Namespace: "cert-manager", Name: "cert-manager-cainjector"},
		{Component: "cert-manager webhook", Kind: "Deployment", Namespace: "cert-manager", Name: "cert-manager-webhook"},
		{Component: "cert-manager webhook", Kind: "Service", Namespace: "cert-manager", Name: "cert-manager-webhook"},
		{Component: "External Secrets", Kind: "Deployment", Namespace: "external-secrets", Name: "external-secrets"},
		{Component: "External Secrets certificate controller", Kind: "Deployment", Namespace: "external-secrets", Name: "external-secrets-cert-controller"},
		{Component: "External Secrets webhook", Kind: "Deployment", Namespace: "external-secrets", Name: "external-secrets-webhook"},
		{Component: "External Secrets webhook", Kind: "Service", Namespace: "external-secrets", Name: "external-secrets-webhook"},
		{Component: "MetalLB controller", Kind: "Deployment", Namespace: "metallb-system", Name: "metallb-controller"},
		{Component: "MetalLB speaker", Kind: "DaemonSet", Namespace: "metallb-system", Name: "metallb-speaker"},
		{Component: "MetalLB webhook", Kind: "Service", Namespace: "metallb-system", Name: "metallb-webhook-service"},
		{Component: "Local path storage", Kind: "Deployment", Namespace: "local-path-storage", Name: "local-path-provisioner"},
	}
}
