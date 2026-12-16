// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

// MachineFlowSession holds an authenticated, short-lived NICo API session.
// The bearer token is never exposed in task results or error messages.
type MachineFlowSession struct {
	client       *LifecycleHTTPClient
	req          LifecycleRequest
	token        string
	dryRun       bool
	tokenRefresh time.Time
	tokenMu      sync.Mutex
}

// MachineFlowAPIError classifies read failures so task-owned polling can retry
// only observations, never mutations.
type MachineFlowAPIError struct {
	StatusCode int
	Retryable  bool
	message    string
}

func (e *MachineFlowAPIError) Error() string { return e.message }

// IsRetryableMachineFlowReadError reports whether a failed observation may be
// retried inside the task's bounded polling loop.
func IsRetryableMachineFlowReadError(err error) bool {
	var apiErr *MachineFlowAPIError
	return errors.As(err, &apiErr) && apiErr.Retryable
}

// OpenMachineFlow validates the deployed baseline machine-flow contract and
// authenticates a session used by the task's individual machine-flow operations.
func (c *LifecycleHTTPClient) OpenMachineFlow(ctx context.Context, request MachineFlowRequest) (*MachineFlowSession, []LifecycleOperationResult, error) {
	return c.openMachineFlow(ctx, request, validateMachineFlowOpenAPIContract)
}

// OpenInventoryFlow authenticates inventory-only tasks without requiring power,
// validation, or provisioning endpoints. Each inventory operation validates its
// own contract before writing.
func (c *LifecycleHTTPClient) OpenInventoryFlow(ctx context.Context, request MachineFlowRequest) (*MachineFlowSession, []LifecycleOperationResult, error) {
	return c.openMachineFlow(ctx, request, func(req LifecycleRequest) (LifecycleOperationResult, error) {
		return validateMachineFlowOpenAPIOperations(req, "validate-inventory-session-contract", "Inventory session operations present", "inventory session", []machineFlowOpenAPIOperation{
			{method: http.MethodGet, route: "/v2/org/{org}/nico/service-account/current"},
			{method: http.MethodGet, route: "/v2/org/{org}/nico/infrastructure-provider/current"},
		})
	})
}

func (c *LifecycleHTTPClient) openMachineFlow(ctx context.Context, request MachineFlowRequest, validate func(LifecycleRequest) (LifecycleOperationResult, error)) (*MachineFlowSession, []LifecycleOperationResult, error) {
	req := LifecycleRequest{
		BaseURL: request.BaseURL, TokenURL: request.TokenURL, ClientID: request.ClientID,
		ClientSecret: request.ClientSecret, Organization: request.Organization,
		OpenAPISpec: request.OpenAPISpec, OpenAPISource: request.OpenAPISource,
		OpenAPIRevision: request.OpenAPIRevision,
	}
	if err := normalizeLifecycleRequest(&req); err != nil {
		return nil, nil, fmt.Errorf("normalize NICo machine-flow request: %w", err)
	}
	contractOp, err := validate(req)
	operations := []LifecycleOperationResult{contractOp}
	if err != nil {
		return nil, operations, err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		authOp := LifecycleOperationResult{
			Name: "authenticate-machine-flow", Method: http.MethodPost,
			Path: "/realms/nico/protocol/openid-connect/token", StatusCode: http.StatusOK,
			ExpectedTerminal: []string{"Authenticated"}, ActualTerminal: "dry-run", Passed: true,
		}
		operations = append(operations, authOp,
			dryRunMachineFlowOperation("initialize-machine-flow-service-account", http.MethodGet, "/v2/org/{org}/nico/service-account/current", "service-account", "dry-run-service-account"),
			dryRunMachineFlowOperation("initialize-machine-flow-provider", http.MethodGet, "/v2/org/{org}/nico/infrastructure-provider/current", "infrastructure-provider", "dry-run-infrastructure-provider"),
		)
		return &MachineFlowSession{client: c, req: req, dryRun: true}, operations, nil
	}
	token, authOp, err := c.authenticate(ctx, req)
	authOp.Name = "authenticate-machine-flow"
	operations = append(operations, authOp)
	if err != nil {
		return nil, operations, err
	}
	session := &MachineFlowSession{client: c, req: req, token: token}
	for _, initialization := range []struct {
		name, requestPath, evidencePath, resourceType string
	}{
		{"initialize-machine-flow-service-account", "/service-account/current", "/v2/org/{org}/nico/service-account/current", "service-account"},
		{"initialize-machine-flow-provider", "/infrastructure-provider/current", "/v2/org/{org}/nico/infrastructure-provider/current", "infrastructure-provider"},
	} {
		var resource map[string]any
		op, initializeErr := session.doJSON(ctx, initialization.name, http.MethodGet, initialization.requestPath, initialization.evidencePath, nil, []int{http.StatusOK}, &resource)
		op.ResourceType = initialization.resourceType
		op.ResourceID, _ = resource["id"].(string)
		operations = append(operations, op)
		if initializeErr != nil {
			return nil, operations, fmt.Errorf("%s: %w", initialization.name, initializeErr)
		}
		if len(resource) == 0 {
			err := fmt.Errorf("%s returned an empty JSON object", initialization.requestPath)
			operations[len(operations)-1].Passed = false
			operations[len(operations)-1].Message = err.Error()
			return nil, operations, err
		}
	}
	return session, operations, nil
}

// FindSite resolves exactly one site by name.
func (s *MachineFlowSession) FindSite(ctx context.Context, name string) (MachineFlowSite, LifecycleOperationResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return MachineFlowSite{}, LifecycleOperationResult{}, fmt.Errorf("NICo machine flow requires an exact site name")
	}
	if s.dryRun {
		return MachineFlowSite{ID: "dry-run-site", Name: name, Status: "Registered"}, dryRunMachineFlowOperation("resolve-machine-flow-site", http.MethodGet, "/v2/org/{org}/nico/site?pageSize=100", "site", "dry-run-site"), nil
	}
	var sites []MachineFlowSite
	op, err := s.doJSON(ctx, "resolve-machine-flow-site", http.MethodGet, "/site?pageSize=100", "/v2/org/{org}/nico/site?pageSize=100", nil, []int{http.StatusOK}, &sites)
	if err != nil {
		return MachineFlowSite{}, op, err
	}
	matches := make([]MachineFlowSite, 0, 1)
	for _, site := range sites {
		if site.Name == name {
			matches = append(matches, site)
		}
	}
	if len(matches) != 1 || strings.TrimSpace(matches[0].ID) == "" {
		err := fmt.Errorf("NICo site %q resolved to %d records; expected exactly one", name, len(matches))
		op.Passed, op.Message = false, err.Error()
		if len(matches) == 0 {
			return MachineFlowSite{}, op, &MachineFlowAPIError{StatusCode: http.StatusOK, Retryable: true, message: err.Error()}
		}
		return MachineFlowSite{}, op, err
	}
	op.ResourceType, op.ResourceID = "site", matches[0].ID
	op.ActualTerminal, op.Message = "Exact site resolved", "Exact site resolved"
	return matches[0], op, nil
}

// ListExpectedMachines returns the Expected Machines registered to one Site.
func (s *MachineFlowSession) ListExpectedMachines(ctx context.Context, siteID string) ([]ExpectedMachine, LifecycleOperationResult, error) {
	siteID = strings.TrimSpace(siteID)
	if siteID == "" {
		return nil, LifecycleOperationResult{}, fmt.Errorf("list Expected Machines requires a Site id")
	}
	if s.dryRun {
		operation := dryRunMachineFlowOperation("list-expected-machines", http.MethodGet, "/v2/org/{org}/nico/expected-machine?siteId={siteId}&pageSize=100", "expected-machine", "")
		return []ExpectedMachine{{ID: "dry-run-expected-1", SiteID: siteID}}, operation, nil
	}
	requestPath := "/expected-machine?siteId=" + url.QueryEscape(siteID) + "&pageSize=100"
	var result []ExpectedMachine
	operation, err := s.doJSON(ctx, "list-expected-machines", http.MethodGet, requestPath, "/v2/org/{org}/nico/expected-machine?siteId={siteId}&pageSize=100", nil, []int{http.StatusOK}, &result)
	return result, operation, err
}

// EnsureExpectedMachine preserves the machine-flow API while delegating to the
// generic Expected Resource reconciler. Existing callers receive the same
// created flag, while changed returned fields are now patched and verified.
func (s *MachineFlowSession) EnsureExpectedMachine(ctx context.Context, spec ExpectedMachineSpec) (ExpectedMachine, bool, []LifecycleOperationResult, error) {
	if err := normalizeExpectedMachineSpec(&spec); err != nil {
		return ExpectedMachine{}, false, nil, err
	}
	desired := map[string]any{
		"name":                     spec.Name,
		"chassisSerialNumber":      spec.ChassisSerialNumber,
		"fallbackDPUSerialNumbers": spec.FallbackDPUSerialNumbers,
		"isDpfEnabled":             spec.IsDPFEnabled,
	}
	if spec.Description != "" {
		desired["description"] = spec.Description
	}
	if spec.HostLifecycleProfile != nil {
		desired["hostLifecycleProfile"] = spec.HostLifecycleProfile
	}
	if spec.Labels != nil {
		desired["labels"] = spec.Labels
	}
	result, operations, err := s.ReconcileExpectedResource(ctx, ExpectedResourceSpec{
		Kind:          ExpectedMachineResource,
		SiteID:        spec.SiteID,
		ManagementMAC: spec.BMCMACAddress,
		Desired:       desired,
		CreateCredentials: &ExpectedResourceCredentials{
			DefaultBMCUsername: spec.DefaultBMCUsername,
			DefaultBMCPassword: spec.DefaultBMCPassword,
		},
	})
	if err != nil {
		return ExpectedMachine{}, false, operations, err
	}
	encoded, err := json.Marshal(result.Resource)
	if err != nil {
		return ExpectedMachine{}, false, operations, fmt.Errorf("encode reconciled Expected Machine: %w", err)
	}
	var machine ExpectedMachine
	if err := json.Unmarshal(encoded, &machine); err != nil {
		return ExpectedMachine{}, false, operations, fmt.Errorf("decode reconciled Expected Machine: %w", err)
	}
	machine.ReconciliationAction = result.Action
	return machine, result.Action == ExpectedResourceCreated, operations, nil
}

// GetExpectedMachine performs one Expected Machine observation.
func (s *MachineFlowSession) GetExpectedMachine(ctx context.Context, id string) (ExpectedMachine, LifecycleOperationResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return ExpectedMachine{}, LifecycleOperationResult{}, fmt.Errorf("observe Expected Machine requires an id")
	}
	if s.dryRun {
		machineID := strings.Replace(id, "dry-run-expected-", "dry-run-machine-", 1)
		return ExpectedMachine{ID: id, MachineID: machineID}, dryRunMachineFlowOperation("observe-expected-machine", http.MethodGet, "/v2/org/{org}/nico/expected-machine/{id}", "expected-machine", id), nil
	}
	var result ExpectedMachine
	op, err := s.doJSON(ctx, "observe-expected-machine", http.MethodGet, "/expected-machine/"+url.PathEscape(id), "/v2/org/{org}/nico/expected-machine/{id}", nil, []int{http.StatusOK}, &result)
	op.ResourceType, op.ResourceID = "expected-machine", id
	return result, op, err
}

// DeleteExpectedMachine deletes one explicitly identified Expected Machine.
func (s *MachineFlowSession) DeleteExpectedMachine(ctx context.Context, id string) (LifecycleOperationResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return LifecycleOperationResult{}, fmt.Errorf("delete Expected Machine requires an id")
	}
	if s.dryRun {
		return dryRunMachineFlowOperation("delete-expected-machine", http.MethodDelete, "/v2/org/{org}/nico/expected-machine/{id}", "expected-machine", id), nil
	}
	op, err := s.doJSON(ctx, "delete-expected-machine", http.MethodDelete, "/expected-machine/"+url.PathEscape(id), "/v2/org/{org}/nico/expected-machine/{id}", nil, []int{http.StatusNoContent, http.StatusNotFound}, nil)
	op.ResourceType, op.ResourceID = "expected-machine", id
	return op, err
}

// GetMachine performs one live Machine observation.
func (s *MachineFlowSession) GetMachine(ctx context.Context, id string) (MachineFlowMachine, LifecycleOperationResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return MachineFlowMachine{}, LifecycleOperationResult{}, fmt.Errorf("observe Machine requires an id")
	}
	if s.dryRun {
		return MachineFlowMachine{ID: id, SiteID: "dry-run-site", Status: "Ready", Updated: time.Now().UTC().Format(time.RFC3339)}, dryRunMachineFlowOperation("observe-machine", http.MethodGet, "/v2/org/{org}/nico/machine/{id}", "machine", id), nil
	}
	var result MachineFlowMachine
	op, err := s.doJSON(ctx, "observe-machine", http.MethodGet, "/machine/"+url.PathEscape(id)+"?includeMetadata=true", "/v2/org/{org}/nico/machine/{id}?includeMetadata=true", nil, []int{http.StatusOK}, &result)
	op.ResourceType, op.ResourceID = "machine", id
	return result, op, err
}

// DeleteMachine requests deletion of one explicitly identified Machine through
// NICo REST. The asynchronous deletion remains owned by NICo Core.
func (s *MachineFlowSession) DeleteMachine(ctx context.Context, id string) (LifecycleOperationResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return LifecycleOperationResult{}, fmt.Errorf("delete Machine requires an id")
	}
	if s.dryRun {
		return dryRunMachineFlowOperation("delete-machine", http.MethodDelete, "/v2/org/{org}/nico/machine/{id}", "machine", id), nil
	}
	op, err := s.doJSON(ctx, "delete-machine", http.MethodDelete, "/machine/"+url.PathEscape(id), "/v2/org/{org}/nico/machine/{id}", nil, []int{http.StatusAccepted, http.StatusNotFound}, nil)
	op.ResourceType, op.ResourceID = "machine", id
	return op, err
}

// ListMachines performs one live Machine collection observation with hardware
// metadata. Callers own identity matching and bounded polling.
func (s *MachineFlowSession) ListMachines(ctx context.Context) ([]MachineFlowMachine, LifecycleOperationResult, error) {
	if s.dryRun {
		machine := MachineFlowMachine{
			ID: "dry-run-machine-1", SiteID: "dry-run-site", SerialNumber: "dry-run-chassis-1", Status: "Ready",
			Updated: time.Now().UTC().Format(time.RFC3339),
		}
		return []MachineFlowMachine{machine}, dryRunMachineFlowOperation("list-machines", http.MethodGet, "/v2/org/{org}/nico/machine?includeMetadata=true&pageSize=100", "machine", ""), nil
	}
	var result []MachineFlowMachine
	op, err := s.doJSON(ctx, "list-machines", http.MethodGet, "/machine?includeMetadata=true&pageSize=100", "/v2/org/{org}/nico/machine?includeMetadata=true&pageSize=100", nil, []int{http.StatusOK}, &result)
	op.ResourceType = "machine"
	return result, op, err
}

// PowerMachine submits exactly one live power mutation.
func (s *MachineFlowSession) PowerMachine(ctx context.Context, id, action string, acknowledgeAttachedInstance bool) (LifecycleOperationResult, error) {
	id, action = strings.TrimSpace(id), strings.TrimSpace(action)
	allowed := []string{"On", "GracefulShutdown", "ForceOff", "GracefulRestart", "ForceRestart", "ACPowercycle"}
	if id == "" || !slices.Contains(allowed, action) {
		return LifecycleOperationResult{}, fmt.Errorf("machine power requires an id and one of %s", strings.Join(allowed, ", "))
	}
	if s.dryRun {
		return dryRunMachineFlowOperation("power-machine", http.MethodPatch, "/v2/org/{org}/nico/machine/{id}/power", "machine", id), nil
	}
	payload := map[string]any{"action": action, "acknowledgeAttachedInstance": acknowledgeAttachedInstance}
	op, err := s.doJSON(ctx, "power-machine", http.MethodPatch, "/machine/"+url.PathEscape(id)+"/power", "/v2/org/{org}/nico/machine/{id}/power", payload, []int{http.StatusAccepted}, nil)
	op.ResourceType, op.ResourceID = "machine", id
	return op, err
}

// StartMachineValidation submits one asynchronous Machine validation run.
func (s *MachineFlowSession) StartMachineValidation(ctx context.Context, machineID string) (MachineValidationRun, LifecycleOperationResult, error) {
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return MachineValidationRun{}, LifecycleOperationResult{}, fmt.Errorf("start Machine validation requires a Machine id")
	}
	if s.dryRun {
		run := MachineValidationRun{ValidationID: "dry-run-validation", MachineID: machineID, Status: MachineValidationStatus{State: "Started", Total: 1}}
		return run, dryRunMachineFlowOperation("start-machine-validation", http.MethodPost, "/v2/org/{org}/nico/machine/{id}/validation/run", "machine-validation-run", run.ValidationID), nil
	}
	var run MachineValidationRun
	op, err := s.doJSON(ctx, "start-machine-validation", http.MethodPost, "/machine/"+url.PathEscape(machineID)+"/validation/run", "/v2/org/{org}/nico/machine/{id}/validation/run", map[string]any{"contexts": []string{"OnDemand"}}, []int{http.StatusAccepted}, &run)
	if err == nil && strings.TrimSpace(run.ValidationID) == "" {
		err = fmt.Errorf("start Machine validation returned an empty validationID")
		op.Passed, op.Message = false, err.Error()
	}
	op.ResourceType, op.ResourceID = "machine-validation-run", run.ValidationID
	return run, op, err
}

// ListMachineValidationRuns performs one asynchronous-run observation.
func (s *MachineFlowSession) ListMachineValidationRuns(ctx context.Context, machineID string) ([]MachineValidationRun, LifecycleOperationResult, error) {
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return nil, LifecycleOperationResult{}, fmt.Errorf("observe Machine validation requires a Machine id")
	}
	if s.dryRun {
		runs := []MachineValidationRun{{ValidationID: "dry-run-validation", MachineID: machineID, Status: MachineValidationStatus{State: "Success", Total: 1, Completed: 1}}}
		return runs, dryRunMachineFlowOperation("observe-machine-validation", http.MethodGet, "/v2/org/{org}/nico/machine/{id}/validation/run", "machine-validation-run", "dry-run-validation"), nil
	}
	var runs []MachineValidationRun
	op, err := s.doJSON(ctx, "observe-machine-validation", http.MethodGet, "/machine/"+url.PathEscape(machineID)+"/validation/run", "/v2/org/{org}/nico/machine/{id}/validation/run", nil, []int{http.StatusOK}, &runs)
	return runs, op, err
}

// GetTask performs one observation of NICo's asynchronous Task API.
func (s *MachineFlowSession) GetTask(ctx context.Context, siteID, taskID string) (MachineFlowTask, LifecycleOperationResult, error) {
	siteID, taskID = strings.TrimSpace(siteID), strings.TrimSpace(taskID)
	if siteID == "" || taskID == "" {
		return MachineFlowTask{}, LifecycleOperationResult{}, fmt.Errorf("observe Task requires Site and Task ids")
	}
	if s.dryRun {
		result := MachineFlowTask{ID: taskID, Status: "Succeeded", Message: "dry-run"}
		return result, dryRunMachineFlowOperation("observe-task", http.MethodGet, "/v2/org/{org}/nico/task/{id}?siteId={siteId}", "task", taskID), nil
	}
	var result MachineFlowTask
	requestPath := "/task/" + url.PathEscape(taskID) + "?siteId=" + url.QueryEscape(siteID)
	op, err := s.doJSON(ctx, "observe-task", http.MethodGet, requestPath, "/v2/org/{org}/nico/task/{id}?siteId={siteId}", nil, []int{http.StatusOK}, &result)
	op.ResourceType, op.ResourceID = "task", taskID
	return result, op, err
}

// GetTaskRun performs one observation of NICo's phased Task Run API.
func (s *MachineFlowSession) GetTaskRun(ctx context.Context, siteID, runID string) (MachineFlowTaskRun, LifecycleOperationResult, error) {
	siteID, runID = strings.TrimSpace(siteID), strings.TrimSpace(runID)
	if siteID == "" || runID == "" {
		return MachineFlowTaskRun{}, LifecycleOperationResult{}, fmt.Errorf("observe Task Run requires Site and Task Run ids")
	}
	if s.dryRun {
		result := MachineFlowTaskRun{ID: runID, Status: "Completed", StatusReason: "None"}
		return result, dryRunMachineFlowOperation("observe-task-run", http.MethodGet, "/v2/org/{org}/nico/task/run/{id}?siteId={siteId}&includeStats=true", "task-run", runID), nil
	}
	var result MachineFlowTaskRun
	requestPath := "/task/run/" + url.PathEscape(runID) + "?siteId=" + url.QueryEscape(siteID) + "&includeStats=true"
	op, err := s.doJSON(ctx, "observe-task-run", http.MethodGet, requestPath, "/v2/org/{org}/nico/task/run/{id}?siteId={siteId}&includeStats=true", nil, []int{http.StatusOK}, &result)
	op.ResourceType, op.ResourceID = "task-run", runID
	return result, op, err
}

func (s *MachineFlowSession) doJSON(ctx context.Context, name, method, requestPath, evidencePath string, payload any, expectedStatuses []int, output any) (LifecycleOperationResult, error) {
	token, authOp, err := s.machineFlowToken(ctx)
	if err != nil {
		return authOp, err
	}
	return s.doJSONWithToken(ctx, token, name, method, requestPath, evidencePath, payload, expectedStatuses, output)
}

// Only token refresh is serialized; independent API requests remain parallel.
func (s *MachineFlowSession) machineFlowToken(ctx context.Context) (string, LifecycleOperationResult, error) {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", LifecycleOperationResult{}, err
	}
	if !s.dryRun && !s.tokenRefresh.IsZero() && !time.Now().Before(s.tokenRefresh) {
		token, op, err := s.client.authenticate(ctx, s.req)
		if err != nil {
			return "", op, err
		}
		s.token = token
		s.tokenRefresh = time.Now().Add(time.Minute)
	}
	return s.token, LifecycleOperationResult{}, nil
}

func (s *MachineFlowSession) renewMachineFlowToken(ctx context.Context, rejectedToken string) (string, error) {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Another request may have renewed the rejected token while this one waited.
	if s.token != rejectedToken {
		return s.token, nil
	}
	token, _, err := s.client.authenticate(ctx, s.req)
	if err != nil {
		return "", err
	}
	s.token = token
	if !s.tokenRefresh.IsZero() {
		s.tokenRefresh = time.Now().Add(time.Minute)
	}
	return token, nil
}

func (s *MachineFlowSession) doJSONWithToken(ctx context.Context, token, name, method, requestPath, evidencePath string, payload any, expectedStatuses []int, output any) (LifecycleOperationResult, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return LifecycleOperationResult{Name: name, Method: method, Path: evidencePath}, fmt.Errorf("encode NICo machine-flow request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, s.req.BaseURL+"/v2/org/"+url.PathEscape(s.req.Organization)+"/nico"+requestPath, body)
	op := LifecycleOperationResult{Name: name, Method: method, Path: evidencePath, ExpectedTerminal: []string{"HTTP success"}}
	if err != nil {
		op.Message = err.Error()
		return op, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	started := time.Now()
	response, err := s.client.httpClient.Do(request)
	// Discovery can outlive the provider token. Renew once for an explicitly
	// unauthorized observation; never replay a mutation or an uncertain result.
	if err == nil && method == http.MethodGet && response.StatusCode == http.StatusUnauthorized {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, lifecycleResponseLimit))
		response.Body.Close()
		renewedToken, authErr := s.renewMachineFlowToken(ctx, token)
		if authErr != nil {
			op.StatusCode = http.StatusUnauthorized
			op.DurationMS = time.Since(started).Milliseconds()
			op.Message = "renew NICo machine-flow authentication failed"
			return op, errors.New(op.Message)
		}
		request = request.Clone(ctx)
		request.Header.Set("Authorization", "Bearer "+renewedToken)
		response, err = s.client.httpClient.Do(request)
	}
	op.DurationMS = time.Since(started).Milliseconds()
	if err != nil {
		apiErr := &MachineFlowAPIError{Retryable: method == http.MethodGet, message: fmt.Sprintf("NICo machine-flow %s request failed", method)}
		op.Message = apiErr.Error()
		return op, apiErr
	}
	defer response.Body.Close()
	op.StatusCode = response.StatusCode
	if !slices.Contains(expectedStatuses, response.StatusCode) {
		responseBody, _ := io.ReadAll(io.LimitReader(response.Body, lifecycleResponseLimit))
		retryable := method == http.MethodGet && (response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500)
		message := fmt.Sprintf("NICo machine-flow API %s returned HTTP %d", method, response.StatusCode)
		var apiResponse struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(responseBody, &apiResponse) == nil {
			detail := strings.TrimSpace(apiResponse.Message)
			if len(detail) > 512 {
				detail = detail[:512]
			}
			if detail != "" {
				message += ": " + detail
			}
		}
		apiErr := &MachineFlowAPIError{StatusCode: response.StatusCode, Retryable: retryable, message: message}
		op.Message = apiErr.Error()
		return op, apiErr
	}
	if output != nil && response.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(io.LimitReader(response.Body, lifecycleResponseLimit)).Decode(output); err != nil {
			op.Message = "decode NICo machine-flow response: " + err.Error()
			return op, fmt.Errorf("decode NICo machine-flow response: %w", err)
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, lifecycleResponseLimit))
	}
	op.Passed = true
	op.ActualTerminal = fmt.Sprintf("HTTP %d", response.StatusCode)
	return op, nil
}

func validateMachineFlowOpenAPIContract(req LifecycleRequest) (LifecycleOperationResult, error) {
	return validateMachineFlowOpenAPIOperations(
		req,
		"validate-machine-flow-openapi-contract",
		"Required machine-flow operations present",
		"machine-flow",
		[]machineFlowOpenAPIOperation{
			{http.MethodGet, "/v2/org/{org}/nico/service-account/current"},
			{http.MethodGet, "/v2/org/{org}/nico/infrastructure-provider/current"},
			{http.MethodGet, "/v2/org/{org}/nico/site"},
			{http.MethodGet, "/v2/org/{org}/nico/expected-machine"},
			{http.MethodPost, "/v2/org/{org}/nico/expected-machine"},
			{http.MethodGet, "/v2/org/{org}/nico/expected-machine/{expectedMachineId}"},
			{http.MethodDelete, "/v2/org/{org}/nico/expected-machine/{expectedMachineId}"},
			{http.MethodGet, "/v2/org/{org}/nico/machine"},
			{http.MethodGet, "/v2/org/{org}/nico/machine/{machineId}"},
			{http.MethodPatch, "/v2/org/{org}/nico/machine/{machineId}/power"},
			{http.MethodGet, "/v2/org/{org}/nico/machine/{machineId}/validation/run"},
			{http.MethodPost, "/v2/org/{org}/nico/machine/{machineId}/validation/run"},
			{http.MethodGet, "/v2/org/{org}/nico/task/{id}"},
			{http.MethodGet, "/v2/org/{org}/nico/task/run/{id}"},
		},
	)
}

// validateExpectedResourceOpenAPIContract checks only the routes needed by one
// Expected Resource reconciliation.
func validateExpectedResourceOpenAPIContract(
	req LifecycleRequest,
	definition expectedResourceDefinition,
) (LifecycleOperationResult, error) {
	displayName := expectedResourceDisplayName(definition.kind)
	return validateMachineFlowOpenAPIOperations(
		req,
		"validate-"+string(definition.kind)+"-openapi-contract",
		"Required "+displayName+" reconciliation operations present",
		strings.ToLower(displayName)+" reconciliation",
		[]machineFlowOpenAPIOperation{
			{method: http.MethodGet, route: definition.collectionRoute},
			{method: http.MethodPost, route: definition.collectionRoute},
			{method: http.MethodGet, route: definition.detailRoute},
			{method: http.MethodPatch, route: definition.detailRoute},
		},
	)
}

// machineFlowOpenAPIOperation names one HTTP method and path required by NICo.
type machineFlowOpenAPIOperation struct {
	// method is the required HTTP method.
	method string
	// route is the required OpenAPI path.
	route string
}

// validateMachineFlowOpenAPIOperations checks required methods against the
// deployed OpenAPI document and records any missing route.
func validateMachineFlowOpenAPIOperations(
	req LifecycleRequest,
	name string,
	expectedTerminal string,
	requiredOperationName string,
	required []machineFlowOpenAPIOperation,
) (LifecycleOperationResult, error) {
	op := LifecycleOperationResult{
		Name:             name,
		Method:           "SPEC",
		Path:             req.OpenAPISource,
		ExpectedTerminal: []string{expectedTerminal},
	}
	var document struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if len(req.OpenAPISpec) == 0 {
		err := fmt.Errorf("deployed NICo OpenAPI specification is empty")
		op.Message = err.Error()
		return op, err
	}
	if err := yaml.Unmarshal(req.OpenAPISpec, &document); err != nil {
		op.Message = err.Error()
		return op, fmt.Errorf("decode deployed NICo OpenAPI specification: %w", err)
	}

	available := make(map[string]map[string]bool)
	// Different OpenAPI versions name path parameters differently. Compare only
	// their canonical paths.
	for route, methods := range document.Paths {
		canonical := canonicalOpenAPIPath(route)
		if available[canonical] == nil {
			available[canonical] = make(map[string]bool)
		}
		for method := range methods {
			available[canonical][strings.ToLower(method)] = true
		}
	}
	missing := make([]string, 0)
	for _, operation := range required {
		if !available[canonicalOpenAPIPath(operation.route)][strings.ToLower(operation.method)] {
			missing = append(missing, operation.method+" "+operation.route)
		}
	}
	if len(missing) > 0 {
		err := fmt.Errorf(
			"deployed NICo OpenAPI specification is missing required %s operations: %s",
			requiredOperationName,
			strings.Join(missing, ", "),
		)
		op.Message = err.Error()
		return op, err
	}
	op.Passed, op.ActualTerminal = true, expectedTerminal
	if req.OpenAPIRevision != "" {
		op.Message = "deployed revision " + req.OpenAPIRevision
	}
	return op, nil
}

// normalizeExpectedMachineSpec trims and checks the legacy machine wrapper input.
func normalizeExpectedMachineSpec(spec *ExpectedMachineSpec) error {
	spec.Name, spec.SiteID = strings.TrimSpace(spec.Name), strings.TrimSpace(spec.SiteID)
	spec.BMCMACAddress = strings.ToLower(strings.TrimSpace(spec.BMCMACAddress))
	spec.ChassisSerialNumber = strings.TrimSpace(spec.ChassisSerialNumber)
	if spec.Name == "" || spec.SiteID == "" || spec.BMCMACAddress == "" || spec.ChassisSerialNumber == "" || len(spec.FallbackDPUSerialNumbers) == 0 {
		return fmt.Errorf("expected Machine requires name, site ID, BMC MAC, chassis serial, and at least one fallback DPU serial")
	}
	return nil
}

func expectedMachineFromSpec(id, machineID string, spec ExpectedMachineSpec) ExpectedMachine {
	return ExpectedMachine{ID: id, Name: spec.Name, SiteID: spec.SiteID, BMCMACAddress: spec.BMCMACAddress, ChassisSerialNumber: spec.ChassisSerialNumber, FallbackDPUSerialNumbers: append([]string(nil), spec.FallbackDPUSerialNumbers...), MachineID: machineID, Labels: spec.Labels, DPFEnabled: spec.IsDPFEnabled}
}

// dryRunMachineFlowOperation records a successful simulated HTTP operation.
func dryRunMachineFlowOperation(name, method, path, resourceType, resourceID string) LifecycleOperationResult {
	return LifecycleOperationResult{
		Name:             name,
		Method:           method,
		Path:             path,
		StatusCode:       http.StatusOK,
		ResourceType:     resourceType,
		ResourceID:       resourceID,
		ExpectedTerminal: []string{"HTTP success"},
		ActualTerminal:   "dry-run",
		Passed:           true,
	}
}
