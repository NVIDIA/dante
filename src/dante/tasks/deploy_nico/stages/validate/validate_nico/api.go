// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"

	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/validate_nico/types"
	"github.com/nvidia/dante/src/dante/tasks/dsx/stratumsim/validation"
)

type apiProbeClient interface {
	ValidateAPI(nico_lab.APIRequest) (nico_lab.APIResult, error)
}

type openAPIContractLoader interface {
	LoadOpenAPIContract(string) (nico.OpenAPIContract, error)
}

type lifecycleEndpointForwarder interface {
	StartRESTEndpointForwards(nico.RESTEndpointForwardRequest) error
	StopRESTEndpointForwardSupervision()
}

type lifecycleLocalEndpoint struct {
	name       string
	host       string
	port       int
	remotePort int
}

func (t stage) ensureLifecycleEndpointForwards(sshClient dante_ssh.Client, client lifecycleEndpointForwarder) (func(), error) {
	request, endpoints := t.lifecycleEndpointForwardPlan()
	missing := make([]lifecycleLocalEndpoint, 0, len(endpoints))
	for _, endpoint := range endpoints {
		if !tcpEndpointReachable(endpoint.host, endpoint.port) {
			missing = append(missing, endpoint)
		}
	}
	if len(missing) == 0 {
		return func() {}, nil
	}
	if client == nil {
		return func() {}, fmt.Errorf("prepare NICo lifecycle endpoints: remote NICo client is unavailable")
	}
	if err := client.StartRESTEndpointForwards(request); err != nil {
		return func() {}, fmt.Errorf("prepare NICo lifecycle endpoints on Spark: %w", err)
	}
	forwards := make([]*dante_ssh.LocalForward, 0, len(missing))
	cleanup := func() {
		for _, forward := range forwards {
			_ = forward.Close()
		}
		client.StopRESTEndpointForwardSupervision()
	}
	for _, endpoint := range missing {
		forward, err := dante_ssh.StartLocalForward(sshClient, dante_ssh.LocalForwardRequest{
			LocalHost: endpoint.host, LocalPort: endpoint.port,
			RemoteHost: "127.0.0.1", RemotePort: endpoint.remotePort,
		})
		if err != nil {
			cleanup()
			return func() {}, fmt.Errorf("start temporary %s SSH forward for NICo lifecycle validation: %w", endpoint.name, err)
		}
		forwards = append(forwards, forward)
	}
	return cleanup, nil
}

// Standalone validation also serves the enabled UI after task completion.
// Non-UI callers retain the original temporary-forward cleanup behavior.
func (t stage) retainUIEndpointForwards(cleanup, closeSSH func()) bool {
	v := t.workflowConf.Global.Visualizer
	if v.Enabled == nil || !*v.Enabled || v.NICoUI.Enabled == nil || !*v.NICoUI.Enabled {
		return false
	}
	nico.RetainEndpointTunnelCleanup("nico-validation-ui", func() { cleanup(); closeSSH() })
	return true
}

func (t stage) lifecycleEndpointForwardPlan() (nico.RESTEndpointForwardRequest, []lifecycleLocalEndpoint) {
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	temporalProxy := report_visualizer.NormalizeTemporalProxyConfig(t.workflowConf.Global.Visualizer.TemporalProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)
	endpoints := make([]lifecycleLocalEndpoint, 0, 2)
	if strings.TrimSpace(t.conf.APIBaseURL) == "" {
		endpoints = append(endpoints, lifecycleLocalEndpoint{name: "NICo REST", host: restProxy.LocalHost, port: restProxy.LocalPort, remotePort: restProxy.RemotePort})
	}
	if strings.TrimSpace(t.conf.APITokenURL) == "" {
		endpoints = append(endpoints, lifecycleLocalEndpoint{name: "NICo Keycloak", host: keycloakProxy.LocalHost, port: keycloakProxy.LocalPort, remotePort: keycloakProxy.RemotePort})
	}
	return nico.RESTEndpointForwardRequest{
		RESTPort: restProxy.RemotePort, TemporalPort: temporalProxy.RemotePort,
		KeycloakPort: keycloakProxy.RemotePort, KeycloakEnabled: true,
	}, endpoints
}

func tcpEndpointReachable(host string, port int) bool {
	connection, err := net.DialTimeout("tcp", net.JoinHostPort(host, fmt.Sprint(port)), 250*time.Millisecond)
	if err != nil {
		return false
	}
	_ = connection.Close()
	return true
}

func (t stage) runAPIValidation(prior *stages.Results, loader openAPIContractLoader, probeClient apiProbeClient) error {
	mode := strings.ToLower(strings.TrimSpace(t.conf.APIValidationMode))
	if mode == "" || mode == "disabled" {
		return nil
	}
	if mode == "probe" {
		return t.runAPIProbe(prior, probeClient)
	}
	if mode != "lifecycle" && mode != "deployment" {
		return fmt.Errorf("%s api_validation_mode must be disabled, probe, deployment, or lifecycle", stageName)
	}
	return t.runLifecycle(prior, loader)
}

func (t stage) runAPIProbe(prior *stages.Results, client apiProbeClient) error {
	if prior.ValidateNico == nil {
		prior.ValidateNico = &types.Result{Namespaces: []types.NamespaceResult{}, Resources: []types.ResourceResult{}}
	}
	readinessOp, readinessErr := workloadReadinessOperation(prior.ValidateNico)
	if readinessErr != nil {
		result := stoppedLifecycleResult(t.conf.EnvironmentType, readinessOp, "NICo API probe", readinessErr.Error())
		prior.ValidateNico.Lifecycle = taskLifecycleResult(result)
		return fmt.Errorf("%s API validation requires successful workload readiness evidence: %w", stageName, readinessErr)
	}
	result, err := client.ValidateAPI(nico_lab.APIRequest{
		URL: t.conf.APIURL, ExpectedStatus: t.conf.APIExpectedStatus, TimeoutSeconds: t.conf.APITimeoutSeconds,
		InsecureSkipVerify: t.conf.APIInsecureSkipVerify != nil && *t.conf.APIInsecureSkipVerify,
	})
	if err != nil {
		return err
	}
	prior.ValidateNico.APIURL = result.URL
	prior.ValidateNico.APIStatusCode = result.StatusCode
	prior.ValidateNico.APIDurationMS = result.DurationMS
	return nil
}

func (t stage) runLifecycle(prior *stages.Results, loader openAPIContractLoader) error {
	taskResult := prior.ValidateNico
	if taskResult == nil {
		taskResult = &types.Result{Namespaces: []types.NamespaceResult{}, Resources: []types.ResourceResult{}}
		prior.ValidateNico = taskResult
	}
	taskResult.Deployment = deploymentIdentity(prior)
	readinessOp, readinessErr := workloadReadinessOperation(taskResult)
	if readinessErr != nil {
		result := stoppedLifecycleResult(t.conf.EnvironmentType, readinessOp, "authenticated read-only NICo API operations", readinessErr.Error())
		taskResult.Lifecycle = taskLifecycleResult(result)
		return fmt.Errorf("%s lifecycle API validation requires successful workload readiness evidence: %w", stageName, readinessErr)
	}
	request, err := t.lifecycleRequest()
	if err != nil {
		result := stoppedLifecycleResult(t.conf.EnvironmentType, readinessOp, "authenticated read-only NICo API operations", err.Error())
		taskResult.Lifecycle = taskLifecycleResult(result)
		return err
	}
	request = validation.ScopeLifecycleRequest(request, prior.Workflow)
	taskResult.APIURL = request.BaseURL
	contract, err := t.loadOpenAPIContract(prior, loader)
	if err != nil {
		contractOp := nico.LifecycleOperationResult{Name: "load-openapi-contract", Method: "SPEC", Path: nico.OpenAPISpecPath, Passed: false, Message: err.Error()}
		result := stoppedLifecycleResult(t.conf.EnvironmentType, readinessOp, "authenticated read-only NICo API operations", err.Error(), contractOp)
		taskResult.Lifecycle = taskLifecycleResult(result)
		return err
	}
	request.OpenAPISpec = contract.Document
	request.OpenAPISource = contract.Path
	request.OpenAPIRevision = contract.Revision
	taskResult.Deployment.OpenAPIRevision = contract.Revision
	identityOp, identityErr := deploymentIdentityOperation(taskResult.Deployment)
	if identityErr != nil {
		result := stoppedLifecycleResult(t.conf.EnvironmentType, readinessOp, "authenticated read-only NICo API operations", identityErr.Error(), identityOp)
		taskResult.Lifecycle = taskLifecycleResult(result)
		return fmt.Errorf("correlate NICo workload readiness with deployment identity: %w", identityErr)
	}
	client := nico.NewLifecycleHTTPClientWithTimeout(
		nil,
		t.conf.APIInsecureSkipVerify != nil && *t.conf.APIInsecureSkipVerify,
		time.Duration(t.conf.APITimeoutSeconds)*time.Second,
	)
	result, lifecycleErr := client.ValidateLifecycle(context.Background(), request)
	result.Operations = append([]nico.LifecycleOperationResult{readinessOp, identityOp}, result.Operations...)
	taskResult.APIStatusCode = lifecycleStatusCode(result)
	taskResult.Lifecycle = taskLifecycleResult(result)
	if lifecycleErr != nil {
		return fmt.Errorf("validate authenticated read-only NICo APIs: %w", lifecycleErr)
	}
	return nil
}

func workloadReadinessOperation(readiness *types.Result) (nico.LifecycleOperationResult, error) {
	op := nico.LifecycleOperationResult{
		Name: "workload-readiness", Method: "ASSERT", Path: "kubernetes://nico-workloads",
		ExpectedTerminal: []string{"Passed"},
	}
	if readiness == nil {
		err := fmt.Errorf("validate-nico did not produce structured readiness evidence")
		op.ActualTerminal, op.Message = "Missing", err.Error()
		return op, err
	}
	if len(readiness.Resources) == 0 || len(readiness.Namespaces) == 0 {
		err := fmt.Errorf("validate-nico readiness evidence is incomplete: %d exact resources and %d namespaces", len(readiness.Resources), len(readiness.Namespaces))
		op.ActualTerminal, op.Message = "Incomplete", err.Error()
		return op, err
	}
	passedResources, passedNamespaces := 0, 0
	for _, resource := range readiness.Resources {
		if resource.Passed {
			passedResources++
		}
	}
	for _, namespace := range readiness.Namespaces {
		if namespace.Passed {
			passedNamespaces++
		}
	}
	op.Message = fmt.Sprintf("exact resources %d/%d; namespaces %d/%d", passedResources, len(readiness.Resources), passedNamespaces, len(readiness.Namespaces))
	if readiness.ValidationMessage != "" {
		op.Message += "; " + readiness.ValidationMessage
	}
	if !readiness.Passed || passedResources != len(readiness.Resources) || passedNamespaces != len(readiness.Namespaces) {
		err := fmt.Errorf("validate-nico readiness result did not pass or contradicts its detailed evidence")
		op.ActualTerminal = "Failed"
		return op, err
	}
	op.ActualTerminal, op.Passed = "Passed", true
	return op, nil
}

func deploymentIdentity(prior *stages.Results) *types.DeploymentIdentity {
	identity := &types.DeploymentIdentity{RuntimeImages: make([]types.RuntimeImageIdentity, 0)}
	if prior.DiagnoseNico == nil {
		return identity
	}
	identity.SourceRevision = strings.TrimSpace(prior.DiagnoseNico.SourceRevision)
	for _, image := range prior.DiagnoseNico.ContainerImages {
		identity.RuntimeImages = append(identity.RuntimeImages, types.RuntimeImageIdentity{
			Namespace: image.Namespace, Pod: image.Pod, Container: image.Container, Image: image.Image, ImageID: image.ImageID,
		})
	}
	return identity
}

func deploymentIdentityOperation(identity *types.DeploymentIdentity) (nico.LifecycleOperationResult, error) {
	op := nico.LifecycleOperationResult{
		Name: "deployment-identity-correlation", Method: "ASSERT", Path: "kubernetes://nico-runtime-images",
		ExpectedTerminal: []string{"Source and runtime images correlated"},
	}
	if identity == nil || identity.SourceRevision == "" {
		err := fmt.Errorf("diagnose-nico did not record the deployed NICo source revision")
		op.Message = err.Error()
		return op, err
	}
	if len(identity.RuntimeImages) == 0 {
		err := fmt.Errorf("diagnose-nico did not record any NICo runtime image identities")
		op.Message = err.Error()
		return op, err
	}
	matches := identity.OpenAPIRevision != "" && identity.SourceRevision == identity.OpenAPIRevision
	identity.SourceRevisionMatches = &matches
	if !matches {
		err := fmt.Errorf("readiness source revision %q does not match lifecycle OpenAPI revision %q", identity.SourceRevision, identity.OpenAPIRevision)
		op.Message = err.Error()
		return op, err
	}
	op.ActualTerminal = "Source and runtime images correlated"
	op.Message = fmt.Sprintf("source revision %s; %d runtime image identities", identity.SourceRevision, len(identity.RuntimeImages))
	op.Passed = true
	return op, nil
}

func stoppedLifecycleResult(environment string, readinessOp nico.LifecycleOperationResult, skippedOperation, reason string, additional ...nico.LifecycleOperationResult) nico.LifecycleResult {
	environment = strings.ToLower(strings.TrimSpace(environment))
	if environment == "" {
		environment = "simulator"
	}
	certification := "read-only-api"
	if environment == "physical" {
		certification = "physical-api-only"
	} else if environment == "mock" {
		certification = "mock-read-only"
	}
	operations := append([]nico.LifecycleOperationResult{readinessOp}, additional...)
	return nico.LifecycleResult{
		EnvironmentType: environment, Certification: certification, Passed: false, Operations: operations,
		Skipped: []nico.LifecycleSkip{{Operation: skippedOperation, Reason: reason}},
	}
}

func (t stage) loadOpenAPIContract(prior *stages.Results, loader openAPIContractLoader) (nico.OpenAPIContract, error) {
	sourcePath := strings.TrimSpace(t.conf.SourcePath)
	if sourcePath == "" && prior.ConfigureNico != nil {
		sourcePath = prior.ConfigureNico.SourcePath
	}
	if sourcePath == "" && prior.CheckoutNicoSource != nil {
		sourcePath = prior.CheckoutNicoSource.SourcePath
	}
	contract, err := loader.LoadOpenAPIContract(sourcePath)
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

func (t stage) lifecycleRequest() (nico.LifecycleRequest, error) {
	nicoUI := report_visualizer.NormalizeNICoUIConfig(t.workflowConf.Global.Visualizer.NICoUI)
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)

	baseURL := strings.TrimSpace(t.conf.APIBaseURL)
	if baseURL == "" {
		baseURL = "http://" + net.JoinHostPort(restProxy.LocalHost, fmt.Sprint(restProxy.LocalPort))
	}
	tokenURL := strings.TrimSpace(t.conf.APITokenURL)
	if tokenURL == "" {
		tokenURL = "http://" + net.JoinHostPort(keycloakProxy.LocalHost, fmt.Sprint(keycloakProxy.LocalPort)) + nicoUI.DevelopmentAuth.TokenPath
	}
	clientID := firstConfigured(t.conf.APIClientID, nicoUI.DevelopmentAuth.ClientID)
	clientSecret := firstConfigured(t.conf.APIClientSecret, nicoUI.DevelopmentAuth.ClientSecret)
	organization := firstConfigured(t.conf.APIOrganization, nicoUI.Organization)
	if baseURL == "" || tokenURL == "" || clientID == "" || clientSecret == "" || organization == "" {
		return nico.LifecycleRequest{}, fmt.Errorf("%s lifecycle API validation requires REST and Keycloak endpoints, client credentials, and organization", stageName)
	}
	return nico.LifecycleRequest{
		BaseURL: baseURL, TokenURL: tokenURL, ClientID: clientID, ClientSecret: clientSecret,
		Organization: organization, EnvironmentType: t.conf.EnvironmentType,
		ExpectedMachineCount: t.conf.ExpectedMachineCount,
		DeploymentOnly:       strings.EqualFold(strings.TrimSpace(t.conf.APIValidationMode), "deployment"),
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

func taskLifecycleResult(result nico.LifecycleResult) *types.LifecycleResult {
	converted := &types.LifecycleResult{
		EnvironmentType: result.EnvironmentType, Authenticated: result.Authenticated,
		Certification: result.Certification, Passed: result.Passed, MachineCount: result.MachineCount,
		Operations: make([]types.LifecycleOperationResult, 0, len(result.Operations)),
		Skipped:    make([]types.LifecycleSkip, 0, len(result.Skipped)),
	}
	for _, operation := range result.Operations {
		converted.Operations = append(converted.Operations, types.LifecycleOperationResult{
			Name: operation.Name, Method: operation.Method, Path: operation.Path,
			StatusCode: operation.StatusCode, DurationMS: operation.DurationMS,
			ResourceType: operation.ResourceType, ResourceID: operation.ResourceID,
			ExpectedTerminal: operation.ExpectedTerminal, ActualTerminal: operation.ActualTerminal,
			Passed: operation.Passed, Message: operation.Message,
		})
	}
	for _, skipped := range result.Skipped {
		converted.Skipped = append(converted.Skipped, types.LifecycleSkip{Operation: skipped.Operation, Reason: skipped.Reason})
	}
	return converted
}
