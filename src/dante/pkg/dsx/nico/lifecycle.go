// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

const lifecycleResponseLimit = 4 << 20

// LifecycleHTTPClient exercises the real NICo REST API through DANTE's private
// endpoint forwards. It intentionally stores no response bodies or bearer
// tokens in its result.
type LifecycleHTTPClient struct {
	httpClient *http.Client
}

// NewLifecycleHTTPClient returns a lifecycle client. A nil HTTP client uses a
// bounded default client suitable for the private DANTE endpoint forwards.
func NewLifecycleHTTPClient(client *http.Client, insecureSkipVerify bool) *LifecycleHTTPClient {
	if client == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecureSkipVerify} //nolint:gosec // explicit lab-only configuration
		client = &http.Client{Transport: transport, Timeout: 30 * time.Second}
	}
	return &LifecycleHTTPClient{httpClient: client}
}

type lifecycleAPIResponse struct {
	statusCode int
	duration   time.Duration
	headers    http.Header
	body       any
}

// ValidateLifecycle authenticates and runs a complete, cleanup-safe NICo
// lifecycle against resources selected from the live API.
func (c *LifecycleHTTPClient) ValidateLifecycle(ctx context.Context, req LifecycleRequest) (LifecycleResult, error) {
	result := LifecycleResult{
		EnvironmentType: strings.ToLower(strings.TrimSpace(req.EnvironmentType)),
		Operations:      make([]LifecycleOperationResult, 0),
		Skipped:         make([]LifecycleSkip, 0),
	}
	if result.EnvironmentType == "" {
		result.EnvironmentType = "simulator"
	}
	if result.EnvironmentType == "physical" {
		result.Certification = "physical-partial"
	} else if result.EnvironmentType == "mock" {
		result.Certification = "mock-only"
	} else {
		result.Certification = "api-orchestration"
	}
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

	orgPath := url.PathEscape(req.Organization)
	apiRoot := "/v2/org/" + orgPath + "/nico"
	vars := map[string]string{}

	if !req.Capabilities.Discovery {
		result.Skipped = append(result.Skipped, LifecycleSkip{Operation: "discovery-ingestion", Reason: "selected environment declares discovery unsupported"})
		return finishLifecycle(result, nil)
	}

	sites, op, err := c.getCollection(ctx, req, token, "discover-sites", apiRoot+"/site")
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	site, err := selectResource(sites, func(item map[string]any) bool { return statusAllowed(item, "Ready", "Registered") })
	if err != nil {
		return finishLifecycle(result, fmt.Errorf("select discovered NICo site: %w", err))
	}
	vars["siteId"] = stringValue(site, "id")

	tenant, op, err := c.getObject(ctx, req, token, "discover-current-tenant", apiRoot+"/tenant/current")
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	vars["tenantId"] = stringValue(tenant, "id")

	vpcs, op, err := c.getCollection(ctx, req, token, "discover-vpcs", apiRoot+"/vpc")
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	vpc, err := selectResource(vpcs, func(item map[string]any) bool {
		return belongsToSite(item, vars["siteId"]) && statusAllowed(item, "Ready", "Registered")
	})
	if err != nil {
		return finishLifecycle(result, fmt.Errorf("select discovered NICo VPC: %w", err))
	}
	vars["vpcId"] = stringValue(vpc, "id")

	instanceTypes, op, err := c.getCollection(ctx, req, token, "discover-instance-types", apiRoot+"/instance/type")
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	instanceType, err := selectResource(instanceTypes, func(item map[string]any) bool {
		return belongsToSite(item, vars["siteId"]) && statusAllowed(item, "Ready", "Registered")
	})
	if err != nil {
		return finishLifecycle(result, fmt.Errorf("select discovered NICo instance type: %w", err))
	}
	vars["instanceTypeId"] = stringValue(instanceType, "id")

	machines, op, err := c.getCollection(ctx, req, token, "verify-machine-ingestion", apiRoot+"/machine")
	op.ResourceType = "machine"
	op.ActualTerminal = fmt.Sprintf("count=%d", len(machines))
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
	machine, err := selectResource(machines, func(item map[string]any) bool {
		return belongsToSite(item, vars["siteId"]) && !boolValue(item, "isAssigned") &&
			!hasStringLabel(item, "scenario") && statusAllowed(item, "Ready", "Registered")
	})
	if err != nil {
		return finishLifecycle(result, fmt.Errorf("select unassigned discovered NICo machine: %w", err))
	}
	vars["machineId"] = stringValue(machine, "id")

	operatingSystems, op, osErr := c.getCollection(ctx, req, token, "discover-operating-systems", apiRoot+"/operating-system")
	result.Operations = append(result.Operations, op)
	if osErr == nil {
		if operatingSystem, selectErr := selectResource(operatingSystems, func(item map[string]any) bool { return boolDefault(item, "isActive", true) }); selectErr == nil {
			vars["operatingSystemId"] = stringValue(operatingSystem, "id")
		}
	}

	if !req.Capabilities.Allocation {
		result.Skipped = append(result.Skipped, LifecycleSkip{Operation: "allocation", Reason: "selected environment declares allocation unsupported"})
		return finishLifecycle(result, nil)
	}

	allocationBody := map[string]any{
		"name":        "dante-lifecycle-" + time.Now().UTC().Format("20060102-150405"),
		"description": "DANTE authenticated lifecycle validation",
		"tenantId":    vars["tenantId"],
		"siteId":      vars["siteId"],
		"allocationConstraints": []any{map[string]any{
			"resourceType": "InstanceType", "resourceTypeId": vars["instanceTypeId"],
			"constraintType": "Reserved", "constraintValue": 1,
		}},
	}
	mergeLifecycleOverrides(allocationBody, req.AllocationRequest, vars)
	allocation, op, err := c.mutate(ctx, req, token, "create-allocation", http.MethodPost, apiRoot+"/allocation", allocationBody, http.StatusCreated)
	op.ResourceType = "allocation"
	result.Operations = append(result.Operations, op)
	if err != nil {
		return finishLifecycle(result, err)
	}
	vars["allocationId"] = stringValue(allocation, "id")
	result.Operations[len(result.Operations)-1].ResourceID = vars["allocationId"]
	if vars["allocationId"] == "" {
		return finishLifecycle(result, fmt.Errorf("create allocation response did not contain id"))
	}
	if err := c.pollAssociatedTasks(ctx, req, token, apiRoot, result.Operations[len(result.Operations)-1], &result); err != nil {
		c.cleanupLifecycle(context.Background(), req, token, apiRoot, vars, false, true, &result)
		return finishLifecycle(result, err)
	}
	allocationCreated := true

	pollOp, err := c.pollResource(ctx, req, token, "allocation-readiness", apiRoot+"/allocation/"+url.PathEscape(vars["allocationId"]), "allocation", vars["allocationId"], []string{"Ready", "Registered", "Active"})
	result.Operations = append(result.Operations, pollOp)
	if err != nil {
		c.cleanupLifecycle(context.Background(), req, token, apiRoot, vars, false, allocationCreated, &result)
		return finishLifecycle(result, err)
	}

	if !req.Capabilities.Instance {
		result.Skipped = append(result.Skipped, LifecycleSkip{Operation: "instance-creation-deletion", Reason: "selected environment declares instance operations unsupported"})
		c.cleanupLifecycle(context.Background(), req, token, apiRoot, vars, false, allocationCreated, &result)
		return finishLifecycle(result, nil)
	}

	instanceBody := map[string]any{
		"name":        "dante-instance-" + time.Now().UTC().Format("20060102-150405"),
		"description": "DANTE authenticated lifecycle validation",
		"tenantId":    vars["tenantId"],
		"vpcId":       vars["vpcId"],
		"machineId":   vars["machineId"],
		"autoNetwork": true,
		"interfaces":  []any{},
		"labels":      map[string]any{"dante.lifecycle": "true"},
	}
	if vars["operatingSystemId"] != "" {
		instanceBody["operatingSystemId"] = vars["operatingSystemId"]
	} else {
		instanceBody["ipxeScript"] = "#!ipxe\nexit"
	}
	mergeLifecycleOverrides(instanceBody, req.InstanceRequest, vars)
	instance, op, err := c.mutate(ctx, req, token, "create-instance", http.MethodPost, apiRoot+"/instance", instanceBody, http.StatusCreated)
	op.ResourceType = "instance"
	result.Operations = append(result.Operations, op)
	if err != nil {
		c.cleanupLifecycle(context.Background(), req, token, apiRoot, vars, false, allocationCreated, &result)
		return finishLifecycle(result, err)
	}
	vars["instanceId"] = stringValue(instance, "id")
	result.Operations[len(result.Operations)-1].ResourceID = vars["instanceId"]
	if vars["instanceId"] == "" {
		c.cleanupLifecycle(context.Background(), req, token, apiRoot, vars, false, allocationCreated, &result)
		return finishLifecycle(result, fmt.Errorf("create instance response did not contain id"))
	}
	instanceCreated := true
	if err := c.pollAssociatedTasks(ctx, req, token, apiRoot, result.Operations[len(result.Operations)-1], &result); err != nil {
		c.cleanupLifecycle(context.Background(), req, token, apiRoot, vars, instanceCreated, allocationCreated, &result)
		return finishLifecycle(result, err)
	}

	if req.Capabilities.Provisioning {
		pollOp, err = c.pollResource(ctx, req, token, "instance-provisioning", apiRoot+"/instance/"+url.PathEscape(vars["instanceId"]), "instance", vars["instanceId"], []string{"Ready", "Running", "Provisioned"})
		result.Operations = append(result.Operations, pollOp)
		if err != nil {
			c.cleanupLifecycle(context.Background(), req, token, apiRoot, vars, instanceCreated, allocationCreated, &result)
			return finishLifecycle(result, err)
		}
	} else {
		result.Skipped = append(result.Skipped, LifecycleSkip{Operation: "provisioning", Reason: "selected environment declares provisioning unsupported"})
	}

	if req.Capabilities.Power {
		powerBody := map[string]any{"action": req.PowerAction, "acknowledgeAttachedInstance": true}
		_, op, err = c.mutate(ctx, req, token, "machine-power", http.MethodPatch, apiRoot+"/machine/"+url.PathEscape(vars["machineId"])+"/power", powerBody, http.StatusOK, http.StatusAccepted)
		op.ResourceType = "machine"
		op.ResourceID = vars["machineId"]
		result.Operations = append(result.Operations, op)
		if err != nil {
			c.cleanupLifecycle(context.Background(), req, token, apiRoot, vars, instanceCreated, allocationCreated, &result)
			return finishLifecycle(result, err)
		}
		if err := c.pollAssociatedTasks(ctx, req, token, apiRoot, op, &result); err != nil {
			c.cleanupLifecycle(context.Background(), req, token, apiRoot, vars, instanceCreated, allocationCreated, &result)
			return finishLifecycle(result, err)
		}
	} else {
		result.Skipped = append(result.Skipped, LifecycleSkip{Operation: "power", Reason: "selected environment declares power operations unsupported"})
	}

	c.cleanupLifecycle(ctx, req, token, apiRoot, vars, instanceCreated, allocationCreated, &result)
	return finishLifecycle(result, firstFailedOperation(result.Operations))
}

func dryRunLifecycleResult(req LifecycleRequest) LifecycleResult {
	certification := "api-orchestration"
	if strings.EqualFold(req.EnvironmentType, "physical") {
		certification = "physical-dry-run"
	} else if strings.EqualFold(req.EnvironmentType, "mock") {
		certification = "mock-only"
	}
	result := LifecycleResult{
		EnvironmentType: req.EnvironmentType, Authenticated: true, Certification: certification,
		Passed: true, MachineCount: req.ExpectedMachineCount, Operations: []LifecycleOperationResult{
			{Name: "validate-openapi-contract", Method: "SPEC", Path: "dry-run/rest-api/openapi/spec.yaml", ActualTerminal: "revision=dry-run", Passed: true},
			{Name: "authenticate", Method: http.MethodPost, Path: "/realms/nico/protocol/openid-connect/token", StatusCode: http.StatusOK, Passed: true},
			{Name: "verify-machine-ingestion", Method: http.MethodGet, Path: "/v2/org/{org}/nico/machine", StatusCode: http.StatusOK, ResourceType: "machine", ActualTerminal: "count=dry-run", Passed: true},
		},
	}
	for _, capability := range []struct {
		name    string
		enabled bool
	}{
		{"allocation", req.Capabilities.Allocation}, {"instance", req.Capabilities.Instance},
		{"provisioning", req.Capabilities.Provisioning}, {"power", req.Capabilities.Power},
	} {
		if capability.enabled {
			result.Operations = append(result.Operations, LifecycleOperationResult{
				Name: capability.name + "-dry-run", Method: http.MethodPost, Path: "/v2/org/{org}/nico/" + capability.name,
				StatusCode: http.StatusOK, ActualTerminal: "dry-run", Passed: true,
			})
		} else {
			result.Skipped = append(result.Skipped, LifecycleSkip{Operation: capability.name, Reason: "selected environment declares operation unsupported"})
		}
	}
	return result
}

func validateLifecycleOpenAPIContract(req LifecycleRequest) (LifecycleOperationResult, error) {
	op := LifecycleOperationResult{
		Name: "validate-openapi-contract", Method: "SPEC", Path: req.OpenAPISource,
		ExpectedTerminal: []string{"Required operations present"},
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
	required := [][2]string{
		{http.MethodGet, "/v2/org/{org}/nico/site"},
		{http.MethodGet, "/v2/org/{org}/nico/tenant/current"},
		{http.MethodGet, "/v2/org/{org}/nico/vpc"},
		{http.MethodGet, "/v2/org/{org}/nico/instance/type"},
		{http.MethodGet, "/v2/org/{org}/nico/machine"},
		{http.MethodGet, "/v2/org/{org}/nico/operating-system"},
		{http.MethodGet, "/v2/org/{org}/nico/task/{id}"},
		{http.MethodGet, "/v2/org/{org}/nico/task/run/{id}"},
	}
	if req.Capabilities.Allocation {
		required = append(required,
			[2]string{http.MethodPost, "/v2/org/{org}/nico/allocation"},
			[2]string{http.MethodGet, "/v2/org/{org}/nico/allocation/{id}"},
			[2]string{http.MethodDelete, "/v2/org/{org}/nico/allocation/{id}"})
	}
	if req.Capabilities.Instance {
		required = append(required,
			[2]string{http.MethodPost, "/v2/org/{org}/nico/instance"},
			[2]string{http.MethodGet, "/v2/org/{org}/nico/instance/{id}"},
			[2]string{http.MethodDelete, "/v2/org/{org}/nico/instance/{id}"})
	}
	if req.Capabilities.Power {
		required = append(required, [2]string{http.MethodPatch, "/v2/org/{org}/nico/machine/{id}/power"})
	}
	available := make(map[string]bool)
	for route, methods := range document.Paths {
		for method := range methods {
			available[strings.ToUpper(method)+" "+canonicalOpenAPIPath(route)] = true
		}
	}
	missing := make([]string, 0)
	for _, operation := range required {
		key := operation[0] + " " + canonicalOpenAPIPath(operation[1])
		if !available[key] {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		err := fmt.Errorf("deployed NICo OpenAPI specification is missing required operations: %s", strings.Join(missing, ", "))
		op.Message = err.Error()
		return op, err
	}
	op.ActualTerminal = "Required operations present"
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
	if req.Timeout <= 0 {
		req.Timeout = 10 * time.Minute
	}
	if req.PollInterval <= 0 {
		req.PollInterval = 5 * time.Second
	}
	if strings.TrimSpace(req.PowerAction) == "" {
		req.PowerAction = "On"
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

func (c *LifecycleHTTPClient) getCollection(ctx context.Context, req LifecycleRequest, token, name, path string) ([]map[string]any, LifecycleOperationResult, error) {
	response, err := c.doJSON(ctx, req, token, http.MethodGet, path, nil)
	op := operationFromResponse(name, http.MethodGet, path, response, err, http.StatusOK)
	if err != nil {
		return nil, op, err
	}
	items, err := collectionValue(response.body)
	if err != nil {
		op.Passed = false
		op.Message = err.Error()
		return nil, op, fmt.Errorf("%s: %w", name, err)
	}
	return items, op, nil
}

func (c *LifecycleHTTPClient) getObject(ctx context.Context, req LifecycleRequest, token, name, path string) (map[string]any, LifecycleOperationResult, error) {
	response, err := c.doJSON(ctx, req, token, http.MethodGet, path, nil)
	op := operationFromResponse(name, http.MethodGet, path, response, err, http.StatusOK)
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
	return object, op, nil
}

func (c *LifecycleHTTPClient) mutate(ctx context.Context, req LifecycleRequest, token, name, method, path string, body map[string]any, expected ...int) (map[string]any, LifecycleOperationResult, error) {
	response, err := c.doJSON(ctx, req, token, method, path, body)
	op := operationFromResponse(name, method, path, response, err, expected...)
	if err != nil {
		return nil, op, err
	}
	if !slices.Contains(expected, response.statusCode) {
		err = fmt.Errorf("%s returned HTTP %d; expected %v", name, response.statusCode, expected)
		op.Passed = false
		op.Message = err.Error()
		return nil, op, err
	}
	if req.RequireTaskIdentifiers && method != http.MethodGet && op.TaskID == "" && op.TaskRunID == "" {
		err = fmt.Errorf("%s did not return a task or task-run identifier", name)
		op.Passed = false
		op.Message = err.Error()
		return nil, op, err
	}
	object, _ := response.body.(map[string]any)
	return object, op, nil
}

func (c *LifecycleHTTPClient) doJSON(ctx context.Context, req LifecycleRequest, token, method, path string, body map[string]any) (lifecycleAPIResponse, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return lifecycleAPIResponse{}, fmt.Errorf("encode NICo lifecycle request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, req.BaseURL+path, reader)
	if err != nil {
		return lifecycleAPIResponse{}, fmt.Errorf("create NICo lifecycle request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	started := time.Now()
	res, err := c.httpClient.Do(httpReq)
	response := lifecycleAPIResponse{duration: time.Since(started)}
	if err != nil {
		return response, fmt.Errorf("request NICo lifecycle API %s %s: %w", method, path, err)
	}
	defer res.Body.Close()
	response.statusCode = res.StatusCode
	response.headers = res.Header.Clone()
	if res.StatusCode == http.StatusNoContent || res.ContentLength == 0 {
		return response, nil
	}
	decoder := json.NewDecoder(io.LimitReader(res.Body, lifecycleResponseLimit))
	if err := decoder.Decode(&response.body); err != nil && err != io.EOF {
		return response, fmt.Errorf("decode NICo lifecycle response for %s %s: %w", method, path, err)
	}
	return response, nil
}

func operationFromResponse(name, method, path string, response lifecycleAPIResponse, err error, expected ...int) LifecycleOperationResult {
	op := LifecycleOperationResult{Name: name, Method: method, Path: path, StatusCode: response.statusCode, DurationMS: response.duration.Milliseconds()}
	op.TaskID = firstNonEmpty(response.headers.Get("X-Task-ID"), recursiveString(response.body, "taskId"))
	op.TaskRunID = firstNonEmpty(response.headers.Get("X-Task-Run-ID"), recursiveString(response.body, "taskRunId"))
	op.ResourceID = recursiveString(response.body, "id")
	op.Passed = err == nil && slices.Contains(expected, response.statusCode)
	if err != nil {
		op.Message = err.Error()
	} else if !op.Passed {
		op.Message = fmt.Sprintf("HTTP %d; expected %v", response.statusCode, expected)
	}
	return op
}

func (c *LifecycleHTTPClient) pollResource(ctx context.Context, req LifecycleRequest, token, name, path, resourceType, resourceID string, success []string) (LifecycleOperationResult, error) {
	op := LifecycleOperationResult{Name: name, Method: http.MethodGet, Path: path, ResourceType: resourceType, ResourceID: resourceID, ExpectedTerminal: success}
	deadline := time.Now().Add(req.Timeout)
	seen := ""
	for {
		response, err := c.doJSON(ctx, req, token, http.MethodGet, path, nil)
		op.StatusCode = response.statusCode
		op.DurationMS += response.duration.Milliseconds()
		if err != nil {
			op.Message = err.Error()
			return op, err
		}
		if response.statusCode != http.StatusOK {
			err = fmt.Errorf("poll %s %s returned HTTP %d", resourceType, resourceID, response.statusCode)
			op.Message = err.Error()
			return op, err
		}
		state := recursiveString(response.body, "status")
		if state == "" {
			err = fmt.Errorf("poll %s %s response did not contain status", resourceType, resourceID)
			op.Message = err.Error()
			return op, err
		}
		if state != seen {
			op.Transitions = append(op.Transitions, LifecycleTransition{State: state, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)})
			seen = state
		}
		op.ActualTerminal = state
		if containsFold(success, state) {
			op.Passed = true
			return op, nil
		}
		if containsFold([]string{"Failed", "Error", "Cancelled", "Terminated", "CompletedWithFailures"}, state) {
			err = fmt.Errorf("%s %s reached failure state %s", resourceType, resourceID, state)
			op.Message = err.Error()
			return op, err
		}
		if time.Now().After(deadline) {
			err = fmt.Errorf("timed out waiting for %s %s; last state %s", resourceType, resourceID, state)
			op.Message = err.Error()
			return op, err
		}
		select {
		case <-ctx.Done():
			return op, ctx.Err()
		case <-time.After(req.PollInterval):
		}
	}
}

func (c *LifecycleHTTPClient) pollAssociatedTasks(ctx context.Context, req LifecycleRequest, token, apiRoot string, source LifecycleOperationResult, result *LifecycleResult) error {
	if source.TaskRunID != "" {
		op, err := c.pollResource(ctx, req, token, source.Name+"-task-run", apiRoot+"/task/run/"+url.PathEscape(source.TaskRunID), "task-run", source.TaskRunID, []string{"Completed"})
		result.Operations = append(result.Operations, op)
		if err != nil {
			return err
		}
	}
	if source.TaskID != "" {
		op, err := c.pollResource(ctx, req, token, source.Name+"-task", apiRoot+"/task/"+url.PathEscape(source.TaskID), "task", source.TaskID, []string{"Succeeded", "Completed"})
		result.Operations = append(result.Operations, op)
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *LifecycleHTTPClient) cleanupLifecycle(ctx context.Context, req LifecycleRequest, token, apiRoot string, vars map[string]string, instance, allocation bool, result *LifecycleResult) {
	if instance && vars["instanceId"] != "" {
		path := apiRoot + "/instance/" + url.PathEscape(vars["instanceId"])
		response, err := c.doJSON(ctx, req, token, http.MethodDelete, path, nil)
		op := operationFromResponse("delete-instance", http.MethodDelete, path, response, err, http.StatusOK, http.StatusAccepted, http.StatusNoContent, http.StatusNotFound)
		op.ResourceType, op.ResourceID = "instance", vars["instanceId"]
		requireCleanupTaskIdentifier(req, response.statusCode, &op)
		_ = c.pollAssociatedTasks(ctx, req, token, apiRoot, op, result)
		if err == nil && op.Passed {
			converged, convergenceErr := c.waitDeleted(ctx, req, token, "instance-deletion-convergence", path, "instance", vars["instanceId"])
			result.Operations = append(result.Operations, op, converged)
			_ = convergenceErr
		} else {
			result.Operations = append(result.Operations, op)
		}
	}
	if allocation && vars["allocationId"] != "" {
		path := apiRoot + "/allocation/" + url.PathEscape(vars["allocationId"])
		response, err := c.doJSON(ctx, req, token, http.MethodDelete, path, nil)
		op := operationFromResponse("delete-allocation", http.MethodDelete, path, response, err, http.StatusOK, http.StatusAccepted, http.StatusNoContent, http.StatusNotFound)
		op.ResourceType, op.ResourceID = "allocation", vars["allocationId"]
		requireCleanupTaskIdentifier(req, response.statusCode, &op)
		_ = c.pollAssociatedTasks(ctx, req, token, apiRoot, op, result)
		result.Operations = append(result.Operations, op)
		if err == nil && op.Passed {
			converged, _ := c.waitDeleted(ctx, req, token, "allocation-deletion-convergence", path, "allocation", vars["allocationId"])
			result.Operations = append(result.Operations, converged)
		}
	}
}

func (c *LifecycleHTTPClient) waitDeleted(ctx context.Context, req LifecycleRequest, token, name, path, resourceType, resourceID string) (LifecycleOperationResult, error) {
	op := LifecycleOperationResult{Name: name, Method: http.MethodGet, Path: path, ResourceType: resourceType, ResourceID: resourceID, ExpectedTerminal: []string{"Deleted"}}
	deadline := time.Now().Add(req.Timeout)
	for {
		response, err := c.doJSON(ctx, req, token, http.MethodGet, path, nil)
		op.StatusCode = response.statusCode
		op.DurationMS += response.duration.Milliseconds()
		if err != nil {
			op.Message = err.Error()
			return op, err
		}
		if response.statusCode == http.StatusNotFound {
			op.ActualTerminal = "Deleted"
			op.Transitions = append(op.Transitions, LifecycleTransition{State: "Deleted", ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)})
			op.Passed = true
			return op, nil
		}
		if response.statusCode != http.StatusOK {
			err = fmt.Errorf("verify deletion of %s %s returned HTTP %d", resourceType, resourceID, response.statusCode)
			op.Message = err.Error()
			return op, err
		}
		if time.Now().After(deadline) {
			err = fmt.Errorf("timed out waiting for deletion of %s %s", resourceType, resourceID)
			op.Message = err.Error()
			return op, err
		}
		select {
		case <-ctx.Done():
			return op, ctx.Err()
		case <-time.After(req.PollInterval):
		}
	}
}

func finishLifecycle(result LifecycleResult, err error) (LifecycleResult, error) {
	if err == nil {
		err = firstFailedOperation(result.Operations)
	}
	result.Passed = err == nil
	if result.EnvironmentType == "physical" && result.Passed && len(result.Skipped) == 0 {
		result.Certification = "physical-lifecycle"
	}
	return result, err
}

func requireCleanupTaskIdentifier(req LifecycleRequest, statusCode int, op *LifecycleOperationResult) {
	if req.RequireTaskIdentifiers && statusCode != http.StatusNotFound && op.TaskID == "" && op.TaskRunID == "" {
		op.Passed = false
		op.Message = op.Name + " did not return a task or task-run identifier"
	}
}

func firstFailedOperation(operations []LifecycleOperationResult) error {
	for _, op := range operations {
		if !op.Passed {
			return fmt.Errorf("NICo lifecycle operation %s failed: %s", op.Name, op.Message)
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

func selectResource(items []map[string]any, preferred func(map[string]any) bool) (map[string]any, error) {
	for _, item := range items {
		if stringValue(item, "id") != "" && preferred(item) {
			return item, nil
		}
	}
	return nil, fmt.Errorf("no suitable resource found in %d candidates", len(items))
}

func belongsToSite(item map[string]any, siteID string) bool {
	value := stringValue(item, "siteId")
	return value == "" || siteID == "" || value == siteID
}

func statusAllowed(item map[string]any, states ...string) bool {
	state := stringValue(item, "status")
	return state == "" || containsFold(states, state)
}

func boolValue(item map[string]any, key string) bool {
	value, _ := item[key].(bool)
	return value
}

func boolDefault(item map[string]any, key string, fallback bool) bool {
	value, ok := item[key].(bool)
	if !ok {
		return fallback
	}
	return value
}

func hasStringLabel(item map[string]any, key string) bool {
	labels, ok := item["labels"].(map[string]any)
	if !ok {
		return false
	}
	value, _ := labels[key].(string)
	return strings.TrimSpace(value) != ""
}

func stringValue(item map[string]any, key string) string {
	value, _ := item[key].(string)
	return strings.TrimSpace(value)
}

func recursiveString(value any, key string) string {
	switch typed := value.(type) {
	case map[string]any:
		if direct, ok := typed[key].(string); ok && strings.TrimSpace(direct) != "" {
			return strings.TrimSpace(direct)
		}
		for _, nested := range typed {
			if found := recursiveString(nested, key); found != "" {
				return found
			}
		}
	case []any:
		for _, nested := range typed {
			if found := recursiveString(nested, key); found != "" {
				return found
			}
		}
	}
	return ""
}

func mergeLifecycleOverrides(target, overrides map[string]any, vars map[string]string) {
	for key, value := range overrides {
		target[key] = expandLifecycleValue(value, vars)
	}
}

func expandLifecycleValue(value any, vars map[string]string) any {
	switch typed := value.(type) {
	case string:
		for key, replacement := range vars {
			typed = strings.ReplaceAll(typed, "${"+key+"}", replacement)
		}
		return typed
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, nested := range typed {
			out[key] = expandLifecycleValue(nested, vars)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, nested := range typed {
			out[index] = expandLifecycleValue(nested, vars)
		}
		return out
	default:
		return value
	}
}

func containsFold(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(value, target) {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
