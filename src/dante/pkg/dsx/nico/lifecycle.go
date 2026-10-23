// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

const (
	lifecycleResponseLimit = 4 << 20
	lifecycleReadAttempts  = 3
	lifecycleRetryDelay    = time.Second
)

// LifecycleHTTPClient validates authenticated, read-only NICo REST behavior
// through DANTE's private endpoint forwards. It never stores response bodies,
// bearer tokens, or client credentials in its result.
type LifecycleHTTPClient struct {
	httpClient *http.Client
}

// NewLifecycleHTTPClient returns a bounded client suitable for DANTE's private
// NICo REST and Keycloak endpoint forwards.
func NewLifecycleHTTPClient(client *http.Client, insecureSkipVerify bool) *LifecycleHTTPClient {
	return NewLifecycleHTTPClientWithTimeout(client, insecureSkipVerify, 30*time.Second)
}

// NewLifecycleHTTPClientWithTimeout returns a lifecycle client with an explicit
// per-request timeout. A non-positive timeout falls back to the bounded default.
func NewLifecycleHTTPClientWithTimeout(client *http.Client, insecureSkipVerify bool, timeout time.Duration) *LifecycleHTTPClient {
	if client == nil {
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecureSkipVerify} //nolint:gosec // explicit lab-only configuration
		client = &http.Client{Transport: transport, Timeout: timeout}
	}
	return &LifecycleHTTPClient{httpClient: client}
}

type lifecycleAPIResponse struct {
	statusCode int
	duration   time.Duration
	body       any
}

// ValidateLifecycle authenticates and exercises the supported read-only NICo
// API surface. The lifecycle name is retained for task-result compatibility;
// this method intentionally performs no NICo resource mutations.
func (c *LifecycleHTTPClient) ValidateLifecycle(ctx context.Context, req LifecycleRequest) (LifecycleResult, error) {
	result := LifecycleResult{
		EnvironmentType: normalizeEnvironmentType(req.EnvironmentType),
		Operations:      make([]LifecycleOperationResult, 0, 24),
		Skipped:         make([]LifecycleSkip, 0),
	}
	result.Certification = readOnlyCertification(result.EnvironmentType)
	if err := normalizeLifecycleRequest(&req); err != nil {
		return result, err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return dryRunLifecycleResult(req), nil
	}

	contractOp, err := validateLifecycleOpenAPIContract(req)
	result.Operations = append(result.Operations, contractOp)
	if err != nil {
		return finishLifecycle(result, err)
	}

	token, authOp, err := c.authenticate(ctx, req)
	result.Operations = append(result.Operations, authOp)
	if err != nil {
		return finishLifecycle(result, err)
	}
	result.Authenticated = true

	apiRoot := "/v2/org/" + url.PathEscape(req.Organization) + "/nico"
	evidenceRoot := "/v2/org/{org}/nico"

	serviceAccount, op, err := c.readObject(ctx, req, token, "initialize-service-account", apiRoot+"/service-account/current", evidenceRoot+"/service-account/current", "service-account")
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	if len(serviceAccount) == 0 {
		return failLastOperation(result, "service-account/current returned an empty JSON object")
	}

	metadata, op, err := c.readObject(ctx, req, token, "verify-api-metadata", apiRoot+"/metadata", evidenceRoot+"/metadata", "metadata")
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	if len(metadata) == 0 {
		return failLastOperation(result, "metadata returned an empty JSON object")
	}

	tenant, op, err := c.readObject(ctx, req, token, "verify-tenant-context", apiRoot+"/tenant/current", evidenceRoot+"/tenant/current", "tenant")
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	if _, err := requiredResourceID(tenant, "tenant/current"); err != nil {
		return failLastOperation(result, err.Error())
	}

	sites, op, err := c.readCollection(ctx, req, token, "verify-registered-sites", apiRoot+"/site", evidenceRoot+"/site", "site", true)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	siteID, err := firstResourceID(sites, "site")
	if err != nil {
		return failLastOperation(result, err.Error())
	}

	rackPath := apiRoot + "/rack?siteId=" + url.QueryEscape(siteID) + "&includeComponents=true"
	// Rack inventory is optional: standalone machines need not belong to racks.
	// Still require a successful, well-formed collection and record its count.
	_, op, err = c.readCollection(ctx, req, token, "verify-site-topology", rackPath, evidenceRoot+"/rack?siteId={siteId}&includeComponents=true", "rack", false)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	_, op, err = c.readCollection(ctx, req, token, "verify-expected-machine-inventory", apiRoot+"/expected-machine", evidenceRoot+"/expected-machine", "expected-machine", true)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	machines, op, err := c.readCollection(ctx, req, token, "verify-discovered-machines", apiRoot+"/machine", evidenceRoot+"/machine", "machine", true)
	result.MachineCount = len(machines)
	if err == nil && req.ExpectedMachineCount > 0 && len(machines) < req.ExpectedMachineCount {
		err = fmt.Errorf("discovered %d NICo machines; expected at least %d", len(machines), req.ExpectedMachineCount)
		op.Passed = false
		op.Message = err.Error()
	}
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	machineID := strings.TrimSpace(req.ExpectedMachineID)
	if machineID == "" {
		machineID, err = firstResourceID(machines, "machine")
		if err != nil {
			return failLastOperation(result, err.Error())
		}
	}
	op, err = c.readDetail(ctx, req, token, "verify-machine-detail", apiRoot+"/machine/"+url.PathEscape(machineID), evidenceRoot+"/machine/{id}", "machine", machineID)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	if req.DeploymentOnly {
		result.Certification = "deployment-read-only-api"
		result.Skipped = deploymentValidationSkips()
		return finishLifecycle(result, nil)
	}

	_, op, err = c.readCollection(ctx, req, token, "verify-instance-types", apiRoot+"/instance/type", evidenceRoot+"/instance/type", "instance-type", true)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	allocations, op, err := c.readCollection(ctx, req, token, "verify-allocations", apiRoot+"/allocation", evidenceRoot+"/allocation", "allocation", true)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	allocationID, err := firstResourceID(allocations, "allocation")
	if err != nil {
		return failLastOperation(result, err.Error())
	}
	op, err = c.readDetail(ctx, req, token, "verify-allocation-detail", apiRoot+"/allocation/"+url.PathEscape(allocationID), evidenceRoot+"/allocation/{id}", "allocation", allocationID)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	instances, op, err := c.readCollection(ctx, req, token, "verify-instances", apiRoot+"/instance", evidenceRoot+"/instance", "instance", true)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	instanceID, err := firstResourceID(instances, "instance")
	if err != nil {
		return failLastOperation(result, err.Error())
	}
	op, err = c.readDetail(ctx, req, token, "verify-instance-detail", apiRoot+"/instance/"+url.PathEscape(instanceID), evidenceRoot+"/instance/{id}", "instance", instanceID)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	_, op, err = c.readCollection(ctx, req, token, "verify-operating-system-inventory", apiRoot+"/operating-system", evidenceRoot+"/operating-system", "operating-system", false)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	vpcs, op, err := c.readCollection(ctx, req, token, "verify-vpcs", apiRoot+"/vpc", evidenceRoot+"/vpc", "vpc", true)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	vpcID, err := firstResourceID(vpcs, "vpc")
	if err != nil {
		return failLastOperation(result, err.Error())
	}
	op, err = c.readDetail(ctx, req, token, "verify-vpc-detail", apiRoot+"/vpc/"+url.PathEscape(vpcID), evidenceRoot+"/vpc/{id}", "vpc", vpcID)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	_, op, err = c.readCollection(ctx, req, token, "verify-subnets", apiRoot+"/subnet", evidenceRoot+"/subnet", "subnet", false)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	taskRunPath := apiRoot + "/task/run?siteId=" + url.QueryEscape(siteID)
	_, op, err = c.readCollection(ctx, req, token, "verify-task-run-visibility", taskRunPath, evidenceRoot+"/task/run?siteId={siteId}", "task-run", false)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	_, op, err = c.readCollection(ctx, req, token, "verify-audit-activity", apiRoot+"/audit", evidenceRoot+"/audit", "audit", false)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}

	return finishLifecycle(result, nil)
}

func normalizeEnvironmentType(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return "simulator"
	}
	return value
}

func readOnlyCertification(environment string) string {
	switch environment {
	case "physical":
		return "physical-api-only"
	case "mock":
		return "mock-read-only"
	default:
		return "read-only-api"
	}
}

func dryRunLifecycleResult(req LifecycleRequest) LifecycleResult {
	operations := []LifecycleOperationResult{
		{Name: "validate-openapi-contract", Method: "SPEC", Path: "dry-run/rest-api/openapi/spec.yaml", ActualTerminal: "revision=dry-run", Passed: true},
		{Name: "authenticate", Method: http.MethodPost, Path: "/realms/nico/protocol/openid-connect/token", StatusCode: http.StatusOK, ActualTerminal: "dry-run", Passed: true},
	}
	for _, operation := range []struct {
		name, path, resource string
	}{
		{"initialize-service-account", "/v2/org/{org}/nico/service-account/current", "service-account"},
		{"verify-api-metadata", "/v2/org/{org}/nico/metadata", "metadata"},
		{"verify-tenant-context", "/v2/org/{org}/nico/tenant/current", "tenant"},
		{"verify-registered-sites", "/v2/org/{org}/nico/site", "site"},
		{"verify-site-topology", "/v2/org/{org}/nico/rack?siteId={siteId}&includeComponents=true", "rack"},
		{"verify-expected-machine-inventory", "/v2/org/{org}/nico/expected-machine", "expected-machine"},
		{"verify-discovered-machines", "/v2/org/{org}/nico/machine", "machine"},
		{"verify-machine-detail", "/v2/org/{org}/nico/machine/{id}", "machine"},
		{"verify-instance-types", "/v2/org/{org}/nico/instance/type", "instance-type"},
		{"verify-allocations", "/v2/org/{org}/nico/allocation", "allocation"},
		{"verify-allocation-detail", "/v2/org/{org}/nico/allocation/{id}", "allocation"},
		{"verify-instances", "/v2/org/{org}/nico/instance", "instance"},
		{"verify-instance-detail", "/v2/org/{org}/nico/instance/{id}", "instance"},
		{"verify-operating-system-inventory", "/v2/org/{org}/nico/operating-system", "operating-system"},
		{"verify-vpcs", "/v2/org/{org}/nico/vpc", "vpc"},
		{"verify-vpc-detail", "/v2/org/{org}/nico/vpc/{id}", "vpc"},
		{"verify-subnets", "/v2/org/{org}/nico/subnet", "subnet"},
		{"verify-task-run-visibility", "/v2/org/{org}/nico/task/run?siteId={siteId}", "task-run"},
		{"verify-audit-activity", "/v2/org/{org}/nico/audit", "audit"},
	} {
		if req.DeploymentOnly && operation.name == "verify-instance-types" {
			break
		}
		operations = append(operations, LifecycleOperationResult{
			Name: operation.name, Method: http.MethodGet, Path: operation.path, StatusCode: http.StatusOK,
			ResourceType: operation.resource, ActualTerminal: "dry-run", Passed: true,
		})
	}
	skipped := []LifecycleSkip{}
	certification := "read-only-dry-run"
	if req.DeploymentOnly {
		skipped = deploymentValidationSkips()
		certification = "deployment-read-only-dry-run"
	}
	return LifecycleResult{
		EnvironmentType: normalizeEnvironmentType(req.EnvironmentType), Authenticated: false,
		Certification: certification, Passed: true, MachineCount: req.ExpectedMachineCount,
		Operations: operations, Skipped: skipped,
	}
}

func validateLifecycleOpenAPIContract(req LifecycleRequest) (LifecycleOperationResult, error) {
	op := LifecycleOperationResult{
		Name: "validate-openapi-contract", Method: "SPEC", Path: req.OpenAPISource,
		ExpectedTerminal: []string{"Required read-only operations present"},
	}
	if len(req.OpenAPISpec) == 0 {
		err := fmt.Errorf("deployed NICo OpenAPI specification is empty")
		op.Message = err.Error()
		return op, err
	}
	var document struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(req.OpenAPISpec, &document); err != nil {
		op.Message = err.Error()
		return op, fmt.Errorf("decode deployed NICo OpenAPI specification: %w", err)
	}
	required := []string{
		"/v2/org/{org}/nico/service-account/current",
		"/v2/org/{org}/nico/metadata",
		"/v2/org/{org}/nico/tenant/current",
		"/v2/org/{org}/nico/site",
		"/v2/org/{org}/nico/rack",
		"/v2/org/{org}/nico/expected-machine",
		"/v2/org/{org}/nico/machine",
		"/v2/org/{org}/nico/machine/{id}",
	}
	if !req.DeploymentOnly {
		required = append(required,
			"/v2/org/{org}/nico/instance/type",
			"/v2/org/{org}/nico/allocation",
			"/v2/org/{org}/nico/allocation/{id}",
			"/v2/org/{org}/nico/instance",
			"/v2/org/{org}/nico/instance/{id}",
			"/v2/org/{org}/nico/operating-system",
			"/v2/org/{org}/nico/vpc",
			"/v2/org/{org}/nico/vpc/{id}",
			"/v2/org/{org}/nico/subnet",
			"/v2/org/{org}/nico/task/run",
			"/v2/org/{org}/nico/audit",
		)
	}
	available := make(map[string]bool)
	for route, methods := range document.Paths {
		if _, exists := methods[strings.ToLower(http.MethodGet)]; exists {
			available[canonicalOpenAPIPath(route)] = true
		}
	}
	missing := make([]string, 0)
	for _, route := range required {
		if !available[canonicalOpenAPIPath(route)] {
			missing = append(missing, http.MethodGet+" "+route)
		}
	}
	if len(missing) > 0 {
		err := fmt.Errorf("deployed NICo OpenAPI specification is missing required operations: %s", strings.Join(missing, ", "))
		op.Message = err.Error()
		return op, err
	}
	op.ActualTerminal = "Required read-only operations present"
	if req.OpenAPIRevision != "" {
		op.Message = "deployed revision " + req.OpenAPIRevision
	}
	op.Passed = true
	return op, nil
}

func canonicalOpenAPIPath(value string) string {
	segments := strings.Split(value, "/")
	for index, segment := range segments {
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			segments[index] = "{}"
		}
	}
	return strings.Join(segments, "/")
}

func normalizeLifecycleRequest(req *LifecycleRequest) error {
	req.BaseURL = strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	req.TokenURL = strings.TrimSpace(req.TokenURL)
	req.Organization = strings.TrimSpace(req.Organization)
	if req.BaseURL == "" || req.TokenURL == "" || req.Organization == "" {
		return fmt.Errorf("NICo lifecycle requires base URL, token URL, and organization")
	}
	if strings.TrimSpace(req.ClientID) == "" || req.ClientSecret == "" {
		return fmt.Errorf("NICo lifecycle authentication requires client ID and client secret")
	}
	return nil
}

func (c *LifecycleHTTPClient) authenticate(ctx context.Context, req LifecycleRequest) (string, LifecycleOperationResult, error) {
	tokenPath := "/token"
	if parsed, err := url.Parse(req.TokenURL); err == nil && parsed.Path != "" {
		tokenPath = parsed.Path
	}
	op := LifecycleOperationResult{Name: "authenticate", Method: http.MethodPost, Path: tokenPath, ExpectedTerminal: []string{"Authenticated"}}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {req.ClientID}, "client_secret": {req.ClientSecret}}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, req.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		op.Message = err.Error()
		return "", op, fmt.Errorf("create NICo lifecycle token request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	started := time.Now()
	res, err := c.httpClient.Do(httpReq)
	op.DurationMS = time.Since(started).Milliseconds()
	if err != nil {
		op.Message = err.Error()
		return "", op, fmt.Errorf("authenticate NICo lifecycle client: %w", err)
	}
	defer res.Body.Close()
	op.StatusCode = res.StatusCode
	if res.StatusCode != http.StatusOK {
		err = fmt.Errorf("authenticate NICo lifecycle client: token endpoint returned HTTP %d", res.StatusCode)
		op.Message = err.Error()
		return "", op, err
	}
	var payload struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, lifecycleResponseLimit)).Decode(&payload); err != nil {
		op.Message = err.Error()
		return "", op, fmt.Errorf("decode NICo lifecycle token response: %w", err)
	}
	if strings.TrimSpace(payload.AccessToken) == "" {
		err = fmt.Errorf("decode NICo lifecycle token response: access_token is empty")
		op.Message = err.Error()
		return "", op, err
	}
	op.ActualTerminal = "Authenticated"
	op.Passed = true
	return payload.AccessToken, op, nil
}

func (c *LifecycleHTTPClient) readCollection(ctx context.Context, req LifecycleRequest, token, name, requestPath, evidencePath, resourceType string, requireItems bool) ([]map[string]any, LifecycleOperationResult, error) {
	response, err := c.doJSON(ctx, req, token, http.MethodGet, requestPath)
	op := operationFromResponse(name, http.MethodGet, evidencePath, response, err)
	op.ResourceType = resourceType
	op.ExpectedTerminal = []string{"JSON collection"}
	if requireItems {
		op.ExpectedTerminal = []string{"Non-empty JSON collection"}
	}
	if err != nil {
		return nil, op, err
	}
	items, err := collectionValue(response.body)
	if err != nil {
		op.Passed = false
		op.Message = err.Error()
		return nil, op, fmt.Errorf("%s: %w", name, err)
	}
	op.ActualTerminal = fmt.Sprintf("count=%d", len(items))
	op.Message = op.ActualTerminal
	if requireItems && len(items) == 0 {
		err = fmt.Errorf("%s returned an empty collection", name)
		op.Passed = false
		op.Message = err.Error()
		return nil, op, err
	}
	return items, op, nil
}

func (c *LifecycleHTTPClient) readObject(ctx context.Context, req LifecycleRequest, token, name, requestPath, evidencePath, resourceType string) (map[string]any, LifecycleOperationResult, error) {
	response, err := c.doJSON(ctx, req, token, http.MethodGet, requestPath)
	op := operationFromResponse(name, http.MethodGet, evidencePath, response, err)
	op.ResourceType = resourceType
	op.ExpectedTerminal = []string{"JSON object"}
	if err != nil {
		return nil, op, err
	}
	object, ok := response.body.(map[string]any)
	if !ok {
		err = fmt.Errorf("response was not a JSON object")
		op.Passed = false
		op.Message = err.Error()
		return nil, op, err
	}
	op.ActualTerminal = "JSON object"
	return object, op, nil
}

func (c *LifecycleHTTPClient) readDetail(ctx context.Context, req LifecycleRequest, token, name, requestPath, evidencePath, resourceType, resourceID string) (LifecycleOperationResult, error) {
	object, op, err := c.readObject(ctx, req, token, name, requestPath, evidencePath, resourceType)
	op.ResourceID = resourceID
	op.ExpectedTerminal = []string{"Matching resource ID"}
	if err != nil {
		return op, err
	}
	actualID := stringValue(object, "id")
	if actualID == "" {
		err = fmt.Errorf("%s detail response did not contain id", resourceType)
	} else if actualID != resourceID {
		err = fmt.Errorf("%s detail response id %q did not match requested id %q", resourceType, actualID, resourceID)
	}
	if err != nil {
		op.Passed = false
		op.Message = err.Error()
		return op, err
	}
	op.ActualTerminal = "Resource ID matched"
	op.Message = op.ActualTerminal
	return op, nil
}

func (c *LifecycleHTTPClient) doJSON(ctx context.Context, req LifecycleRequest, token, method, path string) (lifecycleAPIResponse, error) {
	started := time.Now()
	attempts := 1
	if method == http.MethodGet {
		attempts = lifecycleReadAttempts
	}
	for attempt := 1; attempt <= attempts; attempt++ {
		httpReq, err := http.NewRequestWithContext(ctx, method, req.BaseURL+path, nil)
		if err != nil {
			return lifecycleAPIResponse{}, fmt.Errorf("create NICo lifecycle request: %w", err)
		}
		httpReq.Header.Set("Authorization", "Bearer "+token)
		httpReq.Header.Set("Accept", "application/json")
		res, err := c.httpClient.Do(httpReq)
		response := lifecycleAPIResponse{duration: time.Since(started)}
		if err != nil {
			if attempt < attempts && isTransientLifecycleTransportError(ctx, err) {
				timer := time.NewTimer(lifecycleRetryDelay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return response, fmt.Errorf("retry NICo lifecycle API %s: %w", method, ctx.Err())
				case <-timer.C:
				}
				continue
			}
			message := strings.ReplaceAll(err.Error(), req.BaseURL+path, "<nico-endpoint><redacted-route>")
			return response, fmt.Errorf("request NICo lifecycle API %s failed after %d attempt(s): %s", method, attempt, message)
		}
		response.statusCode = res.StatusCode
		if res.StatusCode == http.StatusOK {
			decoder := json.NewDecoder(io.LimitReader(res.Body, lifecycleResponseLimit))
			err = decoder.Decode(&response.body)
			_ = res.Body.Close()
			if err != nil {
				return response, fmt.Errorf("decode NICo lifecycle response for %s: %w", method, err)
			}
			return response, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, lifecycleResponseLimit))
		_ = res.Body.Close()
		if attempt == attempts || !isTransientLifecycleStatus(res.StatusCode) {
			return response, fmt.Errorf("NICo lifecycle API %s %s returned HTTP %d after %d attempt(s)", method, redactedLifecyclePath(req, path), res.StatusCode, attempt)
		}
		timer := time.NewTimer(lifecycleRetryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return response, fmt.Errorf("retry NICo lifecycle API %s: %w", method, ctx.Err())
		case <-timer.C:
		}
	}
	panic("unreachable NICo lifecycle retry state")
}

func isTransientLifecycleTransportError(ctx context.Context, err error) bool {
	// A caller cancellation is terminal. A client-side deadline, connection
	// reset, EOF, or similar transport failure on these read-only GETs is safe
	// to retry. Keep the classification deliberately broad: attempts are
	// bounded, while net/http wraps several transient failures differently.
	return ctx.Err() == nil && !errors.Is(err, context.Canceled)
}

func isTransientLifecycleStatus(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

func redactedLifecyclePath(req LifecycleRequest, path string) string {
	if req.Organization == "" {
		return path
	}
	return strings.ReplaceAll(path, url.PathEscape(req.Organization), "<organization>")
}

func operationFromResponse(name, method, path string, response lifecycleAPIResponse, err error) LifecycleOperationResult {
	op := LifecycleOperationResult{
		Name: name, Method: method, Path: path, StatusCode: response.statusCode,
		DurationMS: response.duration.Milliseconds(), Passed: err == nil && response.statusCode == http.StatusOK,
	}
	if err != nil {
		op.Message = err.Error()
	} else if !op.Passed {
		op.Message = fmt.Sprintf("HTTP %d; expected %d", response.statusCode, http.StatusOK)
	}
	return op
}

func failLastOperation(result LifecycleResult, message string) (LifecycleResult, error) {
	err := fmt.Errorf("%s", message)
	if len(result.Operations) > 0 {
		last := &result.Operations[len(result.Operations)-1]
		last.Passed = false
		last.Message = message
	}
	return finishLifecycle(result, err)
}

func finishLifecycle(result LifecycleResult, err error) (LifecycleResult, error) {
	if err == nil {
		err = firstFailedOperation(result.Operations)
	}
	result.Passed = err == nil
	return result, err
}

func firstFailedOperation(operations []LifecycleOperationResult) error {
	for _, op := range operations {
		if !op.Passed {
			return fmt.Errorf("NICo API validation operation %s failed: %s", op.Name, op.Message)
		}
	}
	return nil
}

func collectionValue(value any) ([]map[string]any, error) {
	if object, ok := value.(map[string]any); ok {
		for _, key := range []string{"items", "data", "results"} {
			if nested, exists := object[key]; exists {
				value = nested
				break
			}
		}
	}
	raw, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("response was not a JSON collection")
	}
	items := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		item, ok := entry.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("response collection contained a non-object entry")
		}
		items = append(items, item)
	}
	return items, nil
}

func firstResourceID(items []map[string]any, resourceType string) (string, error) {
	for _, item := range items {
		if id := stringValue(item, "id"); id != "" {
			return id, nil
		}
	}
	return "", fmt.Errorf("%s collection did not contain a resource with an id", resourceType)
}

func requiredResourceID(item map[string]any, resourceType string) (string, error) {
	id := stringValue(item, "id")
	if id == "" {
		return "", fmt.Errorf("%s response did not contain id", resourceType)
	}
	return id, nil
}

func stringValue(item map[string]any, key string) string {
	value, _ := item[key].(string)
	return strings.TrimSpace(value)
}

// Fresh deployment validates discovered infrastructure, not tenant provisioning.
// Keep omitted operations explicit in archived evidence and retain strict
// lifecycle validation for workspaces that provision those resources.
func deploymentValidationSkips() []LifecycleSkip {
	var skipped []LifecycleSkip
	for _, name := range []string{"verify-instance-types", "verify-allocations", "verify-allocation-detail", "verify-instances", "verify-instance-detail", "verify-operating-system-inventory", "verify-vpcs", "verify-vpc-detail", "verify-subnets", "verify-task-run-visibility", "verify-audit-activity"} {
		skipped = append(skipped, LifecycleSkip{Operation: name, Reason: "deployment profile validates infrastructure enrollment; tenant lifecycle resources are outside this profile"})
	}
	return skipped
}
