// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func TestValidateLifecycleAuthenticatesConvergesAndCleansUp(t *testing.T) {
	var mu sync.Mutex
	instanceDeleted := false
	allocationDeleted := false
	seenPower := false
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			assert.Equal(t, r.FormValue("client_id"), "dante")
			assert.Equal(t, r.FormValue("client_secret"), "server-secret")
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"access_token": "private-token"})
			return
		}
		assert.Equal(t, r.Header.Get("Authorization"), "Bearer private-token")
		root := "/v2/org/test-org/nico"
		switch r.Method + " " + r.URL.Path {
		case http.MethodGet + " " + root + "/site":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "site-1", "status": "Ready"}})
		case http.MethodGet + " " + root + "/tenant/current":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "tenant-1"})
		case http.MethodGet + " " + root + "/vpc":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "vpc-1", "siteId": "site-1", "status": "Ready"}})
		case http.MethodGet + " " + root + "/instance/type":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "type-1", "siteId": "site-1", "status": "Ready"}})
		case http.MethodGet + " " + root + "/machine":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "machine-1", "siteId": "site-1", "status": "Ready", "isAssigned": false}})
		case http.MethodGet + " " + root + "/operating-system":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "os-1", "isActive": true}})
		case http.MethodPost + " " + root + "/allocation":
			var body map[string]any
			assert.NilError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, body["tenantId"], "tenant-1")
			w.Header().Set("X-Task-ID", "allocation-task")
			writeLifecycleJSON(t, w, http.StatusCreated, map[string]any{"id": "allocation-1", "status": "Pending"})
		case http.MethodGet + " " + root + "/allocation/allocation-1":
			mu.Lock()
			deleted := allocationDeleted
			mu.Unlock()
			if deleted {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "allocation-1", "status": "Registered"})
		case http.MethodGet + " " + root + "/task/allocation-task":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "allocation-task", "status": "Succeeded"})
		case http.MethodPost + " " + root + "/instance":
			var body map[string]any
			assert.NilError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, body["machineId"], "machine-1")
			assert.Equal(t, body["operatingSystemId"], "os-1")
			w.Header().Set("X-Task-Run-ID", "instance-run")
			writeLifecycleJSON(t, w, http.StatusCreated, map[string]any{"id": "instance-1", "status": "Pending"})
		case http.MethodGet + " " + root + "/instance/instance-1":
			mu.Lock()
			deleted := instanceDeleted
			mu.Unlock()
			if deleted {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "instance-1", "status": "Ready"})
		case http.MethodGet + " " + root + "/task/run/instance-run":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "instance-run", "status": "Completed"})
		case http.MethodPatch + " " + root + "/machine/machine-1/power":
			seenPower = true
			writeLifecycleJSON(t, w, http.StatusAccepted, map[string]any{"message": "accepted"})
		case http.MethodDelete + " " + root + "/instance/instance-1":
			mu.Lock()
			instanceDeleted = true
			mu.Unlock()
			writeLifecycleJSON(t, w, http.StatusAccepted, map[string]any{"message": "accepted"})
		case http.MethodDelete + " " + root + "/allocation/allocation-1":
			mu.Lock()
			allocationDeleted = true
			mu.Unlock()
			writeLifecycleJSON(t, w, http.StatusAccepted, map[string]any{"message": "accepted"})
		default:
			http.Error(w, "unexpected route", http.StatusNotFound)
		}
	})
	httpClient := handlerHTTPClient(handler)

	result, err := NewLifecycleHTTPClient(httpClient, false).ValidateLifecycle(context.Background(), LifecycleRequest{
		BaseURL: "http://nico.test", TokenURL: "http://nico.test/token", ClientID: "dante", ClientSecret: "server-secret",
		Organization: "test-org", EnvironmentType: "simulator", ExpectedMachineCount: 1,
		Timeout: time.Second, PollInterval: time.Millisecond,
		Capabilities: LifecycleCapabilities{Discovery: true, Allocation: true, Instance: true, Provisioning: true, Power: true},
		OpenAPISpec:  []byte(dryRunOpenAPIContract), OpenAPISource: "/srv/nico/rest-api/openapi/spec.yaml", OpenAPIRevision: "abc123",
	})
	assert.NilError(t, err)
	assert.Assert(t, result.Passed)
	assert.Assert(t, result.Authenticated)
	assert.Assert(t, operationNamed(result.Operations, "authenticate").Passed)
	assert.Equal(t, operationNamed(result.Operations, "authenticate").Path, "/token")
	assert.Equal(t, result.Certification, "api-orchestration")
	assert.Equal(t, result.MachineCount, 1)
	assert.Assert(t, seenPower)
	assert.Assert(t, instanceDeleted)
	assert.Assert(t, allocationDeleted)
	assert.Assert(t, operationNamed(result.Operations, "create-allocation").TaskID == "allocation-task")
	assert.Assert(t, operationNamed(result.Operations, "create-instance").TaskRunID == "instance-run")
	for _, operation := range result.Operations {
		assert.Assert(t, !strings.Contains(operation.Path, "private-token"))
		assert.Assert(t, operation.Passed, operation.Name+": "+operation.Message)
	}
}

func TestValidateLifecycleFailsWhenTaskIdentifierIsRequired(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"access_token": "token"})
			return
		}
		root := "/v2/org/test-org/nico"
		switch r.URL.Path {
		case root + "/site":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "site", "status": "Ready"}})
		case root + "/tenant/current":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "tenant"})
		case root + "/vpc":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "vpc", "status": "Ready"}})
		case root + "/instance/type":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "type", "status": "Ready"}})
		case root + "/machine":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "machine", "status": "Ready"}})
		case root + "/operating-system":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "os", "isActive": true}})
		case root + "/allocation":
			writeLifecycleJSON(t, w, http.StatusCreated, map[string]any{"id": "allocation", "status": "Pending"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	httpClient := handlerHTTPClient(handler)

	result, err := NewLifecycleHTTPClient(httpClient, false).ValidateLifecycle(context.Background(), LifecycleRequest{
		BaseURL: "http://nico.test", TokenURL: "http://nico.test/token", ClientID: "dante", ClientSecret: "secret",
		Organization: "test-org", RequireTaskIdentifiers: true,
		Capabilities: LifecycleCapabilities{Discovery: true, Allocation: true},
		OpenAPISpec:  []byte(dryRunOpenAPIContract), OpenAPISource: "/srv/nico/rest-api/openapi/spec.yaml",
	})
	assert.ErrorContains(t, err, "did not return a task or task-run identifier")
	assert.Assert(t, !result.Passed)
	assert.Assert(t, !operationNamed(result.Operations, "create-allocation").Passed)
}

func TestValidateLifecycleFailsWhenDeployedContractLacksRequiredRoute(t *testing.T) {
	result, err := NewLifecycleHTTPClient(handlerHTTPClient(http.NotFoundHandler()), false).ValidateLifecycle(context.Background(), LifecycleRequest{
		BaseURL: "http://nico.test", TokenURL: "http://nico.test/token", ClientID: "dante", ClientSecret: "secret",
		Organization: "test-org", Capabilities: LifecycleCapabilities{Discovery: true, Allocation: true},
		OpenAPISpec: []byte("openapi: 3.1.0\npaths: {}\n"), OpenAPISource: "/srv/nico/rest-api/openapi/spec.yaml",
	})
	assert.ErrorContains(t, err, "missing required operations")
	assert.Assert(t, !result.Passed)
	assert.Assert(t, !operationNamed(result.Operations, "validate-openapi-contract").Passed)
}

func TestFinishLifecycleReturnsRecordedOperationFailure(t *testing.T) {
	result, err := finishLifecycle(LifecycleResult{Operations: []LifecycleOperationResult{
		{Name: "state-convergence", Passed: false, Message: "unexpected terminal state"},
	}}, nil)
	assert.ErrorContains(t, err, "state-convergence")
	assert.Assert(t, !result.Passed)
}

func writeLifecycleJSON(t *testing.T, w http.ResponseWriter, status int, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	assert.NilError(t, json.NewEncoder(w).Encode(value))
}

func operationNamed(operations []LifecycleOperationResult, name string) LifecycleOperationResult {
	for _, operation := range operations {
		if operation.Name == name {
			return operation
		}
	}
	return LifecycleOperationResult{}
}

type lifecycleRoundTripper func(*http.Request) (*http.Response, error)

func (f lifecycleRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func handlerHTTPClient(handler http.Handler) *http.Client {
	return &http.Client{Transport: lifecycleRoundTripper(func(request *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder.Result(), nil
	})}
}
