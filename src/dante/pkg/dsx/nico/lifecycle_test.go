// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func TestNewLifecycleHTTPClientWithTimeoutUsesConfiguredTimeout(t *testing.T) {
	client := NewLifecycleHTTPClientWithTimeout(nil, false, 2*time.Minute)

	assert.Equal(t, client.httpClient.Timeout, 2*time.Minute)
	assert.Equal(t, NewLifecycleHTTPClient(nil, false).httpClient.Timeout, 30*time.Second)
}

func TestDoJSONRetriesTransientGatewayFailure(t *testing.T) {
	requests := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		if requests == 1 {
			http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
			return
		}
		writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "machine-1"})
	})

	response, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).doJSON(
		context.Background(),
		LifecycleRequest{BaseURL: "http://nico.test", Organization: "private-org"},
		"private-token",
		http.MethodGet,
		"/v2/org/private-org/nico/machine/machine-1",
	)

	assert.NilError(t, err)
	assert.Equal(t, requests, 2)
	assert.Equal(t, response.statusCode, http.StatusOK)
}

func TestDoJSONRetriesTransientTransportFailure(t *testing.T) {
	requests := 0
	client := &http.Client{Transport: lifecycleRoundTripper(func(_ *http.Request) (*http.Response, error) {
		requests++
		if requests == 1 {
			return nil, context.DeadlineExceeded
		}
		recorder := httptest.NewRecorder()
		writeLifecycleJSON(t, recorder, http.StatusOK, map[string]any{"id": "machine-1"})
		return recorder.Result(), nil
	})}

	response, err := NewLifecycleHTTPClient(client, false).doJSON(
		context.Background(),
		LifecycleRequest{BaseURL: "http://nico.test", Organization: "private-org"},
		"private-token",
		http.MethodGet,
		"/v2/org/private-org/nico/machine/machine-1",
	)

	assert.NilError(t, err)
	assert.Equal(t, requests, 2)
	assert.Equal(t, response.statusCode, http.StatusOK)
}

func TestDoJSONReportsRedactedPathAfterTransientRetries(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
	})

	_, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).doJSON(
		context.Background(),
		LifecycleRequest{BaseURL: "http://nico.test", Organization: "private-org"},
		"private-token",
		http.MethodGet,
		"/v2/org/private-org/nico/machine",
	)

	assert.ErrorContains(t, err, "/v2/org/<organization>/nico/machine returned HTTP 504 after 3 attempt(s)")
	assert.Assert(t, !strings.Contains(err.Error(), "private-org"))
}

func TestValidateLifecycleExercisesOnlyAuthenticatedReadAPIs(t *testing.T) {
	seen := map[string]bool{}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			assert.Equal(t, r.Method, http.MethodPost)
			assert.Equal(t, r.FormValue("grant_type"), "client_credentials")
			assert.Equal(t, r.FormValue("client_id"), "dante")
			assert.Equal(t, r.FormValue("client_secret"), "server-secret")
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"access_token": "private-token"})
			return
		}
		assert.Equal(t, r.Method, http.MethodGet)
		assert.Equal(t, r.Header.Get("Authorization"), "Bearer private-token")
		seen[r.URL.Path+"?"+r.URL.RawQuery] = true
		root := "/v2/org/test-org/nico"
		switch r.URL.Path {
		case root + "/service-account/current":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"clientId": "ncx-service"})
		case root + "/metadata":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"version": "test"})
		case root + "/tenant/current":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "tenant-1"})
		case root + "/site":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "site-1", "status": "Registered"}})
		case root + "/rack":
			assert.Equal(t, r.URL.Query().Get("siteId"), "site-1")
			assert.Equal(t, r.URL.Query().Get("includeComponents"), "true")
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "rack-1"}})
		case root + "/expected-machine":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "expected-1"}})
		case root + "/machine":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "machine-1", "status": "InUse"}})
		case root + "/machine/machine-1":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "machine-1", "status": "InUse"})
		case root + "/instance/type":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "type-1", "status": "Ready"}})
		case root + "/allocation":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "allocation-1", "status": "Registered"}})
		case root + "/allocation/allocation-1":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "allocation-1", "status": "Registered"})
		case root + "/instance":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "instance-1", "status": "Ready"}})
		case root + "/instance/instance-1":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "instance-1", "status": "Ready"})
		case root + "/operating-system":
			writeLifecycleJSON(t, w, http.StatusOK, []any{})
		case root + "/vpc":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "vpc-1", "status": "Ready"}})
		case root + "/vpc/vpc-1":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "vpc-1", "status": "Ready"})
		case root + "/subnet":
			writeLifecycleJSON(t, w, http.StatusOK, []any{})
		case root + "/task/run":
			assert.Equal(t, r.URL.Query().Get("siteId"), "site-1")
			writeLifecycleJSON(t, w, http.StatusOK, []any{})
		case root + "/audit":
			writeLifecycleJSON(t, w, http.StatusOK, []any{})
		default:
			http.Error(w, "unexpected route", http.StatusNotFound)
		}
	})

	result, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).ValidateLifecycle(context.Background(), LifecycleRequest{
		BaseURL: "http://nico.test", TokenURL: "http://nico.test/token", ClientID: "dante", ClientSecret: "server-secret",
		Organization: "test-org", EnvironmentType: "simulator", ExpectedMachineCount: 1,
		ExpectedMachineID: "machine-1",
		OpenAPISpec:       []byte(dryRunOpenAPIContract), OpenAPISource: "/srv/nico/rest-api/openapi/spec.yaml", OpenAPIRevision: "abc123",
	})
	assert.NilError(t, err)
	assert.Assert(t, result.Passed)
	assert.Assert(t, result.Authenticated)
	assert.Equal(t, result.Certification, "read-only-api")
	assert.Equal(t, result.MachineCount, 1)
	assert.Equal(t, len(result.Operations), 21)
	assert.Assert(t, seen["/v2/org/test-org/nico/rack?siteId=site-1&includeComponents=true"])
	assert.Assert(t, seen["/v2/org/test-org/nico/task/run?siteId=site-1"])
	assert.Equal(t, operationNamed(result.Operations, "verify-operating-system-inventory").ActualTerminal, "count=0")
	assert.Equal(t, operationNamed(result.Operations, "verify-machine-detail").ResourceID, "machine-1")
	for _, operation := range result.Operations {
		assert.Assert(t, !strings.Contains(operation.Path, "private-token"))
		assert.Assert(t, !strings.Contains(operation.Path, "test-org"))
		assert.Assert(t, operation.Passed, operation.Name+": "+operation.Message)
	}
}

func TestValidateLifecycleRequiresIntegratedMachineDetail(t *testing.T) {
	req := validLifecycleRequest()
	req.ExpectedMachineID = "stratumsim-machine"
	result, err := NewLifecycleHTTPClient(handlerHTTPClient(successfulLifecycleHandler(t, nil)), false).ValidateLifecycle(context.Background(), req)

	assert.ErrorContains(t, err, "/machine/stratumsim-machine returned HTTP 404")
	assert.Assert(t, !result.Passed)
	assert.Assert(t, !operationNamed(result.Operations, "verify-machine-detail").Passed)
}

func TestValidateLifecycleFailsOnEmptyRequiredCollection(t *testing.T) {
	handler := successfulLifecycleHandler(t, map[string]any{
		"/v2/org/test-org/nico/expected-machine": []any{},
	})
	result, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).ValidateLifecycle(context.Background(), validLifecycleRequest())
	assert.ErrorContains(t, err, "verify-expected-machine-inventory returned an empty collection")
	assert.Assert(t, !result.Passed)
	assert.Assert(t, !operationNamed(result.Operations, "verify-expected-machine-inventory").Passed)
}

func TestValidateLifecycleAllowsEmptyTenantCollections(t *testing.T) {
	overrides := map[string]any{}
	for _, route := range []string{"instance/type", "allocation", "instance", "vpc"} {
		overrides["/v2/org/test-org/nico/"+route] = []any{}
	}
	result, err := NewLifecycleHTTPClient(handlerHTTPClient(successfulLifecycleHandler(t, overrides)), false).ValidateLifecycle(context.Background(), validLifecycleRequest())
	assert.NilError(t, err)
	assert.Assert(t, result.Passed)
	assert.Equal(t, len(result.Operations), 18)
	assert.Equal(t, len(result.Skipped), 3)
	for i, kind := range []string{"allocation", "instance", "vpc"} {
		assert.Equal(t, result.Skipped[i].Operation, "verify-"+kind+"-detail")
		assert.Assert(t, strings.Contains(result.Skipped[i].Reason, "empty"))
	}
}

func TestValidateLifecycleStillRejectsBrokenTenantCollectionsAndDetails(t *testing.T) {
	for _, kind := range []string{"instance/type", "allocation", "instance", "vpc"} {
		for _, code := range []int{http.StatusForbidden, http.StatusOK} {
			t.Run(fmt.Sprintf("%s/%d", kind, code), func(t *testing.T) {
				fallback := successfulLifecycleHandler(t, nil)
				handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/v2/org/test-org/nico/"+kind {
						writeLifecycleJSON(t, w, code, map[string]any{"error": "not a collection"})
						return
					}
					fallback.ServeHTTP(w, r)
				})
				result, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).ValidateLifecycle(context.Background(), validLifecycleRequest())
				assert.Assert(t, err != nil)
				assert.Assert(t, !result.Passed)
			})
		}
	}
	for _, kind := range []string{"allocation", "instance", "vpc"} {
		for _, override := range []map[string]any{
			{"/v2/org/test-org/nico/" + kind: []any{map[string]any{"name": "missing-id"}}},
			{"/v2/org/test-org/nico/" + kind + "/" + kind + "-1": map[string]any{"id": "wrong-id"}},
		} {
			result, err := NewLifecycleHTTPClient(handlerHTTPClient(successfulLifecycleHandler(t, override)), false).ValidateLifecycle(context.Background(), validLifecycleRequest())
			assert.Assert(t, err != nil)
			assert.Assert(t, !result.Passed)
		}
	}
	req := validLifecycleRequest()
	req.ExpectedMachineCount = 3
	result, err := NewLifecycleHTTPClient(handlerHTTPClient(successfulLifecycleHandler(t, nil)), false).ValidateLifecycle(context.Background(), req)
	assert.Assert(t, err != nil)
	assert.Assert(t, !result.Passed)
}

func TestValidateLifecycleAllowsEmptyRackInventoryWithoutConfiguration(t *testing.T) {
	handler := successfulLifecycleHandler(t, map[string]any{"/v2/org/test-org/nico/rack": []any{}})
	result, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).ValidateLifecycle(context.Background(), validLifecycleRequest())
	assert.NilError(t, err)
	assert.Assert(t, result.Passed)
	op := operationNamed(result.Operations, "verify-site-topology")
	assert.Assert(t, op.Passed)
	assert.Equal(t, op.StatusCode, http.StatusOK)
	assert.Equal(t, op.ActualTerminal, "count=0")
}

func TestValidateLifecycleRacklessFixtureStillFailsBrokenRackAPI(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusOK} {
		req := validLifecycleRequest()
		fallback := successfulLifecycleHandler(t, nil)
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v2/org/test-org/nico/rack" {
				writeLifecycleJSON(t, w, code, map[string]any{"message": "not a collection"})
				return
			}
			fallback.ServeHTTP(w, r)
		})
		result, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).ValidateLifecycle(context.Background(), req)
		assert.Assert(t, err != nil)
		assert.Assert(t, !result.Passed)
		assert.Assert(t, !operationNamed(result.Operations, "verify-site-topology").Passed)
	}
}

func TestValidateLifecycleFailsWhenDetailIDDoesNotMatch(t *testing.T) {
	handler := successfulLifecycleHandler(t, map[string]any{
		"/v2/org/test-org/nico/machine/machine-1": map[string]any{"id": "different-machine"},
	})
	result, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).ValidateLifecycle(context.Background(), validLifecycleRequest())
	assert.ErrorContains(t, err, "did not match requested id")
	assert.Assert(t, !result.Passed)
	assert.Assert(t, !operationNamed(result.Operations, "verify-machine-detail").Passed)
}

func TestValidateLifecycleFailsWhenDeployedContractLacksRequiredRoute(t *testing.T) {
	result, err := NewLifecycleHTTPClient(handlerHTTPClient(http.NotFoundHandler()), false).ValidateLifecycle(context.Background(), LifecycleRequest{
		BaseURL: "http://nico.test", TokenURL: "http://nico.test/token", ClientID: "dante", ClientSecret: "secret",
		Organization: "test-org", OpenAPISpec: []byte("openapi: 3.1.0\npaths: {}\n"), OpenAPISource: "/srv/nico/rest-api/openapi/spec.yaml",
	})
	assert.ErrorContains(t, err, "missing required operations")
	assert.Assert(t, !result.Passed)
	assert.Assert(t, !operationNamed(result.Operations, "validate-openapi-contract").Passed)
}

func TestFinishLifecycleReturnsRecordedOperationFailure(t *testing.T) {
	result, err := finishLifecycle(LifecycleResult{Operations: []LifecycleOperationResult{
		{Name: "read-response", Passed: false, Message: "unexpected response shape"},
	}}, nil)
	assert.ErrorContains(t, err, "read-response")
	assert.Assert(t, !result.Passed)
}

func successfulLifecycleHandler(t *testing.T, overrides map[string]any) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"access_token": "token"})
			return
		}
		root := "/v2/org/test-org/nico"
		if override, exists := overrides[r.URL.Path]; exists {
			writeLifecycleJSON(t, w, http.StatusOK, override)
			return
		}
		collections := map[string][]any{
			root + "/site":             {map[string]any{"id": "site-1"}},
			root + "/rack":             {map[string]any{"id": "rack-1"}},
			root + "/expected-machine": {map[string]any{"id": "expected-1"}},
			root + "/machine":          {map[string]any{"id": "machine-1"}},
			root + "/instance/type":    {map[string]any{"id": "type-1"}},
			root + "/allocation":       {map[string]any{"id": "allocation-1"}},
			root + "/instance":         {map[string]any{"id": "instance-1"}},
			root + "/operating-system": {},
			root + "/vpc":              {map[string]any{"id": "vpc-1"}},
			root + "/subnet":           {},
			root + "/task/run":         {},
			root + "/audit":            {},
		}
		if value, exists := collections[r.URL.Path]; exists {
			writeLifecycleJSON(t, w, http.StatusOK, value)
			return
		}
		objects := map[string]map[string]any{
			root + "/service-account/current": {"clientId": "ncx-service"},
			root + "/metadata":                {"version": "test"},
			root + "/tenant/current":          {"id": "tenant-1"},
			root + "/machine/machine-1":       {"id": "machine-1"},
			root + "/allocation/allocation-1": {"id": "allocation-1"},
			root + "/instance/instance-1":     {"id": "instance-1"},
			root + "/vpc/vpc-1":               {"id": "vpc-1"},
		}
		if value, exists := objects[r.URL.Path]; exists {
			writeLifecycleJSON(t, w, http.StatusOK, value)
			return
		}
		http.NotFound(w, r)
	})
}

func validLifecycleRequest() LifecycleRequest {
	return LifecycleRequest{
		BaseURL: "http://nico.test", TokenURL: "http://nico.test/token", ClientID: "dante", ClientSecret: "secret",
		Organization: "test-org", ExpectedMachineCount: 1, OpenAPISpec: []byte(dryRunOpenAPIContract), OpenAPISource: "spec.yaml",
	}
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
