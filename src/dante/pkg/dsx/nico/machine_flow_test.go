// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestDryRunSiteIsRegistered(t *testing.T) {
	site, operation, err := (&MachineFlowSession{dryRun: true}).FindSite(context.Background(), "nico-local-dns-lab")
	assert.NilError(t, err)
	assert.Equal(t, site.Status, "Registered")
	assert.Assert(t, operation.Passed)
}

func TestExpectedMachineDPFMode(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, existingMode := range []string{"new", "new-mismatched", "matching", "different"} {
			t.Run(fmt.Sprintf("enabled=%t/%s", enabled, existingMode), func(t *testing.T) {
				spec := expectedMachineTestSpec("site-1")
				spec.IsDPFEnabled = enabled
				existing := expectedMachineFromSpec("expected-1", "", spec)
				if existingMode == "new-mismatched" || existingMode == "different" {
					existing.DPFEnabled = !enabled
				}
				posts := 0
				patches := 0
				handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch {
					case r.URL.Path == "/token":
						writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"access_token": "test-token"})
					case strings.HasSuffix(r.URL.Path, "/expected-machine") && r.Method == http.MethodGet:
						machines := []ExpectedMachine{}
						if existingMode != "new" && existingMode != "new-mismatched" {
							machines = append(machines, existing)
						}
						writeLifecycleJSON(t, w, http.StatusOK, machines)
					case strings.HasSuffix(r.URL.Path, "/expected-machine") && r.Method == http.MethodPost:
						posts++
						var body map[string]any
						assert.NilError(t, json.NewDecoder(r.Body).Decode(&body))
						value, ok := body["isDpfEnabled"].(bool)
						assert.Assert(t, ok, "isDpfEnabled must be an explicit boolean, including false")
						assert.Equal(t, value, enabled)
						writeLifecycleJSON(t, w, http.StatusCreated, existing)
					case strings.HasSuffix(r.URL.Path, "/expected-machine/expected-1") && r.Method == http.MethodPatch:
						patches++
						var body map[string]any
						assert.NilError(t, json.NewDecoder(r.Body).Decode(&body))
						value, ok := body["isDpfEnabled"].(bool)
						assert.Assert(t, ok, "DPF reconciliation must patch isDpfEnabled")
						existing.DPFEnabled = value
						writeLifecycleJSON(t, w, http.StatusOK, existing)
					case strings.HasSuffix(r.URL.Path, "/expected-machine/expected-1") && r.Method == http.MethodGet:
						writeLifecycleJSON(t, w, http.StatusOK, existing)
					default:
						writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "provider-1", "clientId": "dante"})
					}
				})
				session, _, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).OpenMachineFlow(context.Background(), validMachineFlowRequest([]byte(dryRunOpenAPIContract)))
				assert.NilError(t, err)
				machine, created, _, err := session.EnsureExpectedMachine(context.Background(), spec)
				if existingMode == "new-mismatched" {
					assert.ErrorContains(t, err, "does not match desired fields: isDpfEnabled")
					assert.Equal(t, posts, 1)
					return
				}
				assert.NilError(t, err)
				assert.Equal(t, machine.DPFEnabled, enabled)
				assert.Equal(t, created, existingMode == "new")
				assert.Equal(t, posts, map[bool]int{true: 1, false: 0}[created])
				assert.Equal(t, patches, map[bool]int{true: 1, false: 0}[existingMode == "different"])
			})
		}
		t.Run(fmt.Sprintf("dry-run/enabled=%t", enabled), func(t *testing.T) {
			spec := expectedMachineTestSpec("site-1")
			spec.IsDPFEnabled = enabled
			machine, _, _, err := (&MachineFlowSession{dryRun: true}).EnsureExpectedMachine(context.Background(), spec)
			assert.NilError(t, err)
			assert.Equal(t, machine.DPFEnabled, enabled)
		})
	}
}

func TestMachineFlowSessionExercisesTypedOperations(t *testing.T) {
	seen := map[string]int{}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen[r.Method+" "+r.URL.Path]++
		if r.URL.Path == "/token" {
			assert.Equal(t, r.FormValue("client_secret"), "server-secret")
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"access_token": "private-token"})
			return
		}
		assert.Equal(t, r.Header.Get("Authorization"), "Bearer private-token")
		root := "/v2/org/test-org/nico"
		switch r.Method + " " + r.URL.Path {
		case http.MethodGet + " " + root + "/service-account/current":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"clientId": "ncx-service"})
		case http.MethodGet + " " + root + "/infrastructure-provider/current":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "provider-1"})
		case http.MethodGet + " " + root + "/site":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "site-1", "name": "nico-local-dns-lab", "status": "Pending"}})
		case http.MethodGet + " " + root + "/expected-machine":
			assert.Equal(t, r.URL.Query().Get("siteId"), "site-1")
			if seen[r.Method+" "+r.URL.Path] == 1 {
				writeLifecycleJSON(t, w, http.StatusOK, []any{})
			} else {
				writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "expected-1", "siteId": "site-1"}})
			}
		case http.MethodPost + " " + root + "/expected-machine":
			var request ExpectedMachineSpec
			assert.NilError(t, json.NewDecoder(r.Body).Decode(&request))
			assert.Equal(t, request.BMCIPAddress, "192.168.50.250")
			writeLifecycleJSON(t, w, http.StatusCreated, map[string]any{
				"id": "expected-1", "name": "nico-local-host-1", "siteId": "site-1",
				"bmcMacAddress": "02:00:00:01:00:04", "bmcIpAddress": "192.168.50.250", "chassisSerialNumber": "020000010004",
				"fallbackDPUSerialNumbers": []string{"MT020000010003"},
			})
		case http.MethodGet + " " + root + "/expected-machine/expected-1":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{
				"id":                       "expected-1",
				"name":                     "nico-local-host-1",
				"siteId":                   "site-1",
				"machineId":                "machine-1",
				"bmcMacAddress":            "02:00:00:01:00:04",
				"bmcIpAddress":             "192.168.50.250",
				"chassisSerialNumber":      "020000010004",
				"fallbackDPUSerialNumbers": []string{"MT020000010003"},
				"isDpfEnabled":             false,
			})
		case http.MethodDelete + " " + root + "/expected-machine/expected-1":
			w.WriteHeader(http.StatusNoContent)
		case http.MethodGet + " " + root + "/site-explorer/endpoint":
			assert.Equal(t, r.URL.Query().Get("siteId"), "site-1")
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"address": "192.168.50.250", "report": map[string]any{"machineId": "machine-1"}}})
		case http.MethodPost + " " + root + "/site-explorer/endpoint/action":
			var request map[string]any
			assert.NilError(t, json.NewDecoder(r.Body).Decode(&request))
			assert.Equal(t, request["action"], "ReExplore")
			writeLifecycleJSON(t, w, http.StatusOK, request)
		case http.MethodGet + " " + root + "/machine":
			assert.Equal(t, r.URL.Query().Get("includeMetadata"), "true")
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{
				"id": "machine-1", "siteId": "site-1", "serialNumber": "020000010004", "status": "Ready",
				"metadata": map[string]any{"dmiData": map[string]any{"chassisSerial": "020000010004"}, "bmcInfo": map[string]any{"mac": "02:00:00:01:00:04"}},
			}})
		case http.MethodGet + " " + root + "/machine/machine-1":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "machine-1", "status": "Ready"})
		case http.MethodPatch + " " + root + "/machine/machine-1/power":
			writeLifecycleJSON(t, w, http.StatusAccepted, map[string]any{"message": "accepted"})
		case http.MethodPost + " " + root + "/machine/machine-1/validation/run":
			writeLifecycleJSON(t, w, http.StatusAccepted, map[string]any{"validationID": "validation-1", "machineID": "machine-1", "status": map[string]any{"state": "Started"}})
		case http.MethodGet + " " + root + "/machine/machine-1/validation/run":
			writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"validationID": "validation-1", "machineID": "machine-1", "status": map[string]any{"state": "Success", "total": 1, "completed": 1}}})
		case http.MethodGet + " " + root + "/task/task-1":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "task-1", "status": "Succeeded"})
		case http.MethodGet + " " + root + "/task/run/run-1":
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "run-1", "status": "Completed"})
		default:
			http.NotFound(w, r)
		}
	})

	session, operations, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).OpenMachineFlow(context.Background(), validMachineFlowRequest([]byte(dryRunOpenAPIContract)))
	assert.NilError(t, err)
	assert.Equal(t, len(operations), 4)
	site, _, err := session.FindSite(context.Background(), "nico-local-dns-lab")
	assert.NilError(t, err)
	assert.Equal(t, site.Status, "Pending")
	spec := expectedMachineTestSpec(site.ID)
	expected, created, _, err := session.EnsureExpectedMachine(context.Background(), spec)
	assert.NilError(t, err)
	assert.Assert(t, created)
	assert.Equal(t, expected.ID, "expected-1")
	expected, _, err = session.GetExpectedMachine(context.Background(), expected.ID)
	assert.NilError(t, err)
	assert.Equal(t, expected.MachineID, "machine-1")
	listed, _, err := session.ListExpectedMachines(context.Background(), site.ID)
	assert.NilError(t, err)
	assert.Equal(t, len(listed), 1)
	assert.Equal(t, listed[0].ID, "expected-1")
	endpoints, _, err := session.ListSiteExplorerEndpoints(context.Background(), site.ID)
	assert.NilError(t, err)
	assert.Equal(t, endpoints[0].Address, "192.168.50.250")
	_, err = session.TriggerSiteExplorerEndpointAction(context.Background(), site.ID, endpoints[0].Address, "ReExplore")
	assert.NilError(t, err)
	machine, _, err := session.GetMachine(context.Background(), expected.MachineID)
	assert.NilError(t, err)
	assert.Equal(t, machine.Status, "Ready")
	machines, _, err := session.ListMachines(context.Background())
	assert.NilError(t, err)
	assert.Equal(t, len(machines), 1)
	assert.Equal(t, machines[0].Metadata.BMCInfo.MACAddress, "02:00:00:01:00:04")
	_, err = session.PowerMachine(context.Background(), expected.MachineID, "ForceRestart", false)
	assert.NilError(t, err)
	validation, _, err := session.StartMachineValidation(context.Background(), expected.MachineID)
	assert.NilError(t, err)
	assert.Equal(t, validation.ValidationID, "validation-1")
	runs, _, err := session.ListMachineValidationRuns(context.Background(), expected.MachineID)
	assert.NilError(t, err)
	assert.Equal(t, runs[0].Status.State, "Success")
	task, _, err := session.GetTask(context.Background(), site.ID, "task-1")
	assert.NilError(t, err)
	assert.Equal(t, task.Status, "Succeeded")
	taskRun, _, err := session.GetTaskRun(context.Background(), site.ID, "run-1")
	assert.NilError(t, err)
	assert.Equal(t, taskRun.Status, "Completed")
	_, err = session.DeleteExpectedMachine(context.Background(), expected.ID)
	assert.NilError(t, err)
	assert.Equal(t, seen[http.MethodPatch+" /v2/org/test-org/nico/machine/machine-1/power"], 1)
	assert.Equal(t, seen[http.MethodPost+" /v2/org/test-org/nico/machine/machine-1/validation/run"], 1)
}

func TestMachineFlowReadErrorsAreRetryableButMutationsAreNot(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"access_token": "token"})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/service-account/current") {
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"clientId": "ncx-service"})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/infrastructure-provider/current") {
			writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "provider-1"})
			return
		}
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
	})
	session, _, err := NewLifecycleHTTPClient(handlerHTTPClient(handler), false).OpenMachineFlow(context.Background(), validMachineFlowRequest([]byte(dryRunOpenAPIContract)))
	assert.NilError(t, err)
	_, _, readErr := session.GetMachine(context.Background(), "machine-1")
	assert.Assert(t, IsRetryableMachineFlowReadError(readErr))
	_, mutationErr := session.PowerMachine(context.Background(), "machine-1", "ForceRestart", false)
	assert.Assert(t, !IsRetryableMachineFlowReadError(mutationErr))
}

func TestMachineFlowRenewsExpiredReadAuthenticationOnce(t *testing.T) {
	for _, scenario := range []struct {
		name, method                                    string
		authStatus, retryStatus, wantRequests, wantAuth int
		wantPass                                        bool
	}{
		{"renewed read", http.MethodGet, http.StatusOK, http.StatusOK, 2, 1, true},
		{"still unauthorized", http.MethodGet, http.StatusOK, http.StatusUnauthorized, 2, 1, false},
		{"renewal rejected", http.MethodGet, http.StatusUnauthorized, http.StatusOK, 1, 1, false},
		{"mutation not replayed", http.MethodPost, http.StatusOK, http.StatusOK, 1, 0, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			requests, authentications := 0, 0
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					authentications++
					writeLifecycleJSON(t, w, scenario.authStatus, map[string]any{"access_token": "renewed-secret"})
					return
				}
				requests++
				if requests == 1 {
					assert.Equal(t, r.Header.Get("Authorization"), "Bearer expired-secret")
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				assert.Equal(t, r.Header.Get("Authorization"), "Bearer renewed-secret")
				writeLifecycleJSON(t, w, scenario.retryStatus, map[string]any{"id": "machine-1"})
			})
			session := &MachineFlowSession{
				client: NewLifecycleHTTPClient(handlerHTTPClient(handler), false),
				req:    LifecycleRequest{BaseURL: "http://nico.test", TokenURL: "http://nico.test/token", Organization: "test-org", ClientID: "dante", ClientSecret: "server-secret"},
				token:  "expired-secret",
			}
			op, err := session.doJSON(context.Background(), "observe", scenario.method, "/machine/machine-1", "/machine/{id}", nil, []int{http.StatusOK}, nil)
			assert.Equal(t, requests, scenario.wantRequests)
			assert.Equal(t, authentications, scenario.wantAuth)
			assert.Equal(t, op.Passed, scenario.wantPass)
			assert.Equal(t, err == nil, scenario.wantPass)
			assert.Assert(t, !strings.Contains(op.Message, "secret"))
		})
	}
}

func TestMachineFlowContractMergesCanonicalParameterRoutes(t *testing.T) {
	spec := strings.ReplaceAll(dryRunOpenAPIContract,
		"/v2/org/{org}/nico/expected-machine/{expectedMachineId}: {get: {}, patch: {}, delete: {}}",
		"/v2/org/{org}/nico/expected-machine/{id}: {get: {}}\n"+
			"  /v2/org/{organization}/nico/expected-machine/{expectedMachineId}: {patch: {}, delete: {}}")
	operation, err := validateExpectedResourceOpenAPIContract(
		LifecycleRequest{OpenAPISpec: []byte(spec), OpenAPISource: "spec.yaml"},
		expectedResourceDefinitions[ExpectedMachineResource],
	)
	assert.NilError(t, err)
	assert.Assert(t, operation.Passed)
	assert.Equal(t, operation.ActualTerminal, "Required Expected Machine reconciliation operations present")
}

func TestMachineFlowContractRejectsMissingMutation(t *testing.T) {
	spec := strings.Replace(
		dryRunOpenAPIContract,
		"  /v2/org/{org}/nico/expected-rack/{id}: {get: {}, patch: {}}\n",
		"  /v2/org/{org}/nico/expected-rack/{id}: {get: {}}\n",
		1,
	)
	operation, err := validateExpectedResourceOpenAPIContract(
		LifecycleRequest{OpenAPISpec: []byte(spec), OpenAPISource: "spec.yaml"},
		expectedResourceDefinitions[ExpectedRackResource],
	)
	assert.ErrorContains(t, err, "PATCH /v2/org/{org}/nico/expected-rack/{id}")
	assert.Assert(t, !operation.Passed)
}

func TestMachineFlowContractDoesNotRequireUnselectedExpectedResources(t *testing.T) {
	spec := strings.ReplaceAll(dryRunOpenAPIContract,
		"  /v2/org/{org}/nico/expected-rack: {get: {}, post: {}}\n"+
			"  /v2/org/{org}/nico/expected-rack/{id}: {get: {}, patch: {}}\n",
		"",
	)

	operation, err := validateMachineFlowOpenAPIContract(LifecycleRequest{
		OpenAPISpec:   []byte(spec),
		OpenAPISource: "spec.yaml",
	})

	assert.NilError(t, err)
	assert.Assert(t, operation.Passed)
}

func TestMachineFlowOperationsRejectEmptyResourceIDs(t *testing.T) {
	session := &MachineFlowSession{dryRun: true}
	if _, err := session.DeleteExpectedMachine(context.Background(), ""); err == nil {
		t.Fatal("DeleteExpectedMachine accepted an empty id")
	}
	if _, _, err := session.GetMachine(context.Background(), ""); err == nil {
		t.Fatal("GetMachine accepted an empty id")
	}
	if _, _, err := session.StartMachineValidation(context.Background(), ""); err == nil {
		t.Fatal("StartMachineValidation accepted an empty id")
	}
}

func TestExpectedMachineReconciliationPreservesStratumSIMFields(t *testing.T) {
	spec := expectedMachineTestSpec("site-1")
	spec.FallbackDPUSerialNumbers = nil
	spec.HostLifecycleProfile = map[string]any{"skipMachineValidation": true}
	machine, _, _, err := (&MachineFlowSession{dryRun: true}).EnsureExpectedMachine(context.Background(), spec)
	assert.NilError(t, err)
	assert.Equal(t, machine.BMCIPAddress, spec.BMCIPAddress)
	assert.DeepEqual(t, machine.HostLifecycleProfile, spec.HostLifecycleProfile)
	assert.Equal(t, len(machine.FallbackDPUSerialNumbers), 0)
	spec.BMCIPAddress = "invalid"
	assert.ErrorContains(t, normalizeExpectedMachineSpec(&spec), "BMC IP address must be valid")
}

func validMachineFlowRequest(spec []byte) MachineFlowRequest {
	return MachineFlowRequest{
		BaseURL: "http://nico.test", TokenURL: "http://nico.test/token",
		ClientID: "dante", ClientSecret: "server-secret", Organization: "test-org",
		OpenAPISpec: spec, OpenAPISource: "spec.yaml",
	}
}

func expectedMachineTestSpec(siteID string) ExpectedMachineSpec {
	return ExpectedMachineSpec{
		Name: "nico-local-host-1", SiteID: siteID, BMCMACAddress: "02:00:00:01:00:04",
		BMCIPAddress:       "192.168.50.250",
		DefaultBMCUsername: "root", DefaultBMCPassword: "factory_password",
		ChassisSerialNumber: "020000010004", FallbackDPUSerialNumbers: []string{"MT020000010003"},
	}
}
