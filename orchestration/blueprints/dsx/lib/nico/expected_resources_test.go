// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestReconcileExpectedResourceCreatesAndVerifiesEverySupportedKind(t *testing.T) {
	for _, kind := range []ExpectedResourceKind{
		ExpectedMachineResource,
		ExpectedRackResource,
		ExpectedSwitchResource,
		ExpectedPowerShelfResource,
	} {
		t.Run(string(kind), func(t *testing.T) {
			spec := expectedResourceTestSpec(kind)
			server := &expectedResourceTestServer{resource: nil}
			result, operations, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)
			assert.NilError(t, err)
			assert.Equal(t, result.Action, ExpectedResourceCreated)
			assert.Equal(t, result.ID, "resource-1")

			for _, field := range []string{
				"defaultBmcUsername",
				"defaultBmcPassword",
				"nvOsUsername",
				"nvOsPassword",
			} {
				assert.Assert(t, result.Resource[field] == nil)
			}

			assert.Equal(t, server.postCount, 1)
			assert.Equal(t, server.patchCount, 0)
			assert.Equal(t, server.getCount, 1)
			assert.Equal(t, server.listCount, 1)
			assert.Assert(t, !strings.Contains(operationText(operations), "create-password"))
			assert.Assert(t, !strings.Contains(operationText(operations), "rotate-password"))
			assert.Assert(t, !strings.Contains(operationText(operations), "nv-password"))
			assert.DeepEqual(t, server.requestPaths, []string{
				http.MethodGet + " /v2/org/test-org/nico/" + string(kind),
				http.MethodPost + " /v2/org/test-org/nico/" + string(kind),
				http.MethodGet + " /v2/org/test-org/nico/" + string(kind) + "/resource-1",
			})
			expectedPayload := expectedResourceTestPayload(t, spec)
			assert.DeepEqual(t, server.createdPayload, expectedPayload)
			if kind == ExpectedRackResource {
				assert.Equal(t, expectedPayload["rackId"], "rack-1")
			} else {
				assert.Equal(t, expectedPayload["bmcMacAddress"], spec.ManagementMAC)
			}
		})
	}
}

func TestReconcileExpectedResourceSkipsMatchingWrite(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedMachineResource)
	server := &expectedResourceTestServer{resource: expectedResourceResponse("resource-1", spec)}
	server.resource["defaultBmcPassword"] = "server-secret"

	result, operations, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)

	assert.NilError(t, err)
	assert.Equal(t, result.Action, ExpectedResourceUnchanged)
	assert.Equal(t, server.postCount, 0)
	assert.Equal(t, server.patchCount, 0)
	assert.Equal(t, server.getCount, 0)
	assert.Equal(t, server.listCount, 1)
	assert.Assert(t, strings.Contains(operationText(operations), "No write required"))
	assert.Assert(t, result.Resource["defaultBmcPassword"] == nil)
	assert.Assert(t, !strings.Contains(operationText(operations), "server-secret"))
}

func TestExpectedSwitchReconciliationPreservesCanonicalMACIdentity(t *testing.T) {
	for _, changed := range []bool{false, true} {
		spec := expectedResourceTestSpec(ExpectedSwitchResource)
		spec.Desired["nvosMacAddresses"] = []string{"02:1e:46:19:11:01"}
		server := &expectedResourceTestServer{resource: expectedResourceResponse("resource-1", spec)}
		server.resource["nvosMacAddresses"] = []any{"02:1E:46:19:11:01"}
		if changed {
			server.resource["nvosMacAddresses"] = []any{"02:1E:46:19:11:02"}
		}
		result, _, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)
		assert.NilError(t, err)
		if changed {
			assert.Equal(t, result.Action, ExpectedResourcePatched)
			assert.Equal(t, server.patchCount, 1)
		} else {
			assert.Equal(t, result.Action, ExpectedResourceUnchanged)
			assert.Equal(t, server.patchCount, 0)
		}
	}
}

func TestReconcileExpectedResourcePatchesChangedReturnedFields(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedSwitchResource)
	server := &expectedResourceTestServer{resource: expectedResourceResponse("resource-1", spec)}
	server.resource["name"] = "stale-switch"

	result, operations, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)

	assert.NilError(t, err)
	assert.Equal(t, result.Action, ExpectedResourcePatched)
	assert.Equal(t, server.postCount, 0)
	assert.Equal(t, server.patchCount, 1)
	assert.Equal(t, server.getCount, 1)
	assert.DeepEqual(t, server.patchPayload, map[string]any{"name": "desired-expected-switch"})
	assert.Assert(t, server.patchPayload["bmcMacAddress"] == nil)
	assert.Assert(t, strings.Contains(operationText(operations), "patched and verified"))
}

func TestReconcileExpectedResourceRotatesCredentialsOnlyWhenRequested(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedSwitchResource)
	server := &expectedResourceTestServer{resource: expectedResourceResponse("resource-1", spec)}

	_, _, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)
	assert.NilError(t, err)
	assert.Equal(t, server.patchCount, 0)

	spec.RotateCredentials = &ExpectedResourceCredentials{
		DefaultBMCPassword: "rotate-password",
		NvOSPassword:       "nv-password",
	}
	result, operations, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)
	assert.NilError(t, err)
	assert.Equal(t, result.Action, ExpectedResourcePatched)
	assert.Equal(t, server.patchCount, 1)
	assert.DeepEqual(t, server.patchPayload, map[string]any{
		"defaultBmcPassword": "rotate-password",
		"nvOsPassword":       "nv-password",
	})
	assert.Assert(t, !strings.Contains(operationText(operations), "rotate-password"))
	assert.Assert(t, !strings.Contains(operationText(operations), "nv-password"))
}

func TestReconcileExpectedResourceRecoversCreateConflictByReadingAndVerifying(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedPowerShelfResource)
	server := &expectedResourceTestServer{
		conflictOnCreate:      true,
		resourceAfterConflict: expectedResourceResponse("resource-1", spec),
	}

	result, operations, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)

	assert.NilError(t, err)
	assert.Equal(t, result.Action, ExpectedResourceRecovered)
	assert.Equal(t, server.postCount, 1)
	assert.Equal(t, server.patchCount, 0)
	assert.Equal(t, server.getCount, 1)
	assert.Equal(t, server.listCount, 2)
	assert.Assert(t, strings.Contains(operationText(operations), "HTTP 409; re-reading stable identity"))
	assert.Assert(t, strings.Contains(operationText(operations), "conflict-recovered and verified"))
}

func TestReconcileExpectedResourcePatchesStaleRecordAfterCreateConflict(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedSwitchResource)
	winningResource := expectedResourceResponse("resource-1", spec)
	winningResource["name"] = "stale-switch"
	server := &expectedResourceTestServer{
		conflictOnCreate:      true,
		resourceAfterConflict: winningResource,
	}

	result, operations, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)

	assert.NilError(t, err)
	assert.Equal(t, result.Action, ExpectedResourcePatched)
	assert.Equal(t, server.postCount, 1)
	assert.Equal(t, server.patchCount, 1)
	assert.Equal(t, server.getCount, 1)
	assert.DeepEqual(t, server.patchPayload, map[string]any{"name": "desired-expected-switch"})
	assert.Assert(t, strings.Contains(operationText(operations), "HTTP 409; re-reading stable identity"))
}

func TestReconcileExpectedResourceReadsBeyondFirstPage(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedRackResource)
	firstPage := make([]map[string]any, expectedResourcePageSize)
	for index := range firstPage {
		firstPage[index] = map[string]any{
			"id":            fmt.Sprintf("resource-%d", index),
			"siteId":        "site-1",
			"rackId":        fmt.Sprintf("other-rack-%d", index),
			"rackProfileId": "profile-1",
			"name":          "other",
		}
	}
	server := &expectedResourceTestServer{
		pages: map[int][]map[string]any{
			1: firstPage,
			2: {expectedResourceResponse("resource-101", spec)},
		},
	}

	result, _, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)

	assert.NilError(t, err)
	assert.Equal(t, result.Action, ExpectedResourceUnchanged)
	assert.Equal(t, server.listCount, 2)
	assert.Equal(t, server.postCount, 0)
	assert.Equal(t, server.patchCount, 0)
}

func TestReconcileExpectedResourceRejectsAmbiguousStableIdentity(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedMachineResource)
	server := &expectedResourceTestServer{
		pages: map[int][]map[string]any{
			1: {
				expectedResourceResponse("resource-1", spec),
				expectedResourceResponse("resource-2", spec),
			},
		},
	}

	_, _, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)

	assert.ErrorContains(t, err, "resolved to 2 records; expected exactly one")
}

func TestReconcileExpectedResourceRejectsMissingStableLookup(t *testing.T) {
	for _, test := range []struct {
		name    string
		spec    ExpectedResourceSpec
		message string
	}{
		{
			name:    "machine management MAC",
			spec:    expectedResourceTestSpec(ExpectedMachineResource),
			message: "requires a management MAC",
		},
		{
			name:    "rack ID",
			spec:    expectedResourceTestSpec(ExpectedRackResource),
			message: "requires an operator rack id",
		},
		{
			name:    "switch management MAC",
			spec:    expectedResourceTestSpec(ExpectedSwitchResource),
			message: "requires a management MAC",
		},
		{
			name:    "power shelf management MAC",
			spec:    expectedResourceTestSpec(ExpectedPowerShelfResource),
			message: "requires a management MAC",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec := test.spec
			if spec.Kind == ExpectedRackResource {
				spec.RackID = ""
			} else {
				spec.ManagementMAC = ""
			}

			_, operations, err := (&expectedResourceTestServer{}).session(t).
				ReconcileExpectedResource(context.Background(), spec)

			assert.ErrorContains(t, err, test.message)
			assert.Equal(t, len(operations), 0)
		})
	}
}

func TestReconcileExpectedResourceRejectsForbiddenDesiredFields(t *testing.T) {
	for _, test := range []struct {
		name    string
		field   string
		value   any
		message string
	}{
		{
			name:    "site ID",
			field:   "siteId",
			value:   "another-site",
			message: "immutable or write-only field \"siteId\"",
		},
		{
			name:    "management MAC",
			field:   "bmcMacAddress",
			value:   "02:00:00:00:00:09",
			message: "immutable or write-only field \"bmcMacAddress\"",
		},
		{
			name:    "BMC password",
			field:   "defaultBmcPassword",
			value:   "secret",
			message: "immutable or write-only field \"defaultBmcPassword\"",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec := expectedResourceTestSpec(ExpectedMachineResource)
			spec.Desired[test.field] = test.value

			_, operations, err := (&expectedResourceTestServer{}).session(t).
				ReconcileExpectedResource(context.Background(), spec)

			assert.ErrorContains(t, err, test.message)
			assert.Equal(t, len(operations), 0)
		})
	}
}

func TestReconcileExpectedResourceRejectsUnsupportedCredentials(t *testing.T) {
	for _, test := range []struct {
		name        string
		kind        ExpectedResourceKind
		credentials ExpectedResourceCredentials
		message     string
	}{
		{
			name:        "NvOS credentials on a machine",
			kind:        ExpectedMachineResource,
			credentials: ExpectedResourceCredentials{NvOSPassword: "secret"},
			message:     "accepts NvOS credentials only for Expected Switches",
		},
		{
			name:        "BMC credentials on a rack",
			kind:        ExpectedRackResource,
			credentials: ExpectedResourceCredentials{DefaultBMCPassword: "secret"},
			message:     "expected Rack reconciliation does not accept credentials",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec := expectedResourceTestSpec(test.kind)
			spec.CreateCredentials = &test.credentials

			_, operations, err := (&expectedResourceTestServer{}).session(t).
				ReconcileExpectedResource(context.Background(), spec)

			assert.ErrorContains(t, err, test.message)
			assert.Equal(t, len(operations), 0)
		})
	}
}

func TestReconcileExpectedResourceRejectsInvalidSpecs(t *testing.T) {
	for _, test := range []struct {
		name    string
		change  func(*ExpectedResourceSpec)
		message string
	}{
		{
			name: "unsupported kind",
			change: func(spec *ExpectedResourceSpec) {
				spec.Kind = "unexpected"
			},
			message: "unsupported Expected Resource kind",
		},
		{
			name: "empty site ID",
			change: func(spec *ExpectedResourceSpec) {
				spec.SiteID = ""
			},
			message: "requires a Site id",
		},
		{
			name: "missing desired fields",
			change: func(spec *ExpectedResourceSpec) {
				spec.Desired = nil
			},
			message: "requires desired returned fields",
		},
		{
			name: "missing required desired field",
			change: func(spec *ExpectedResourceSpec) {
				delete(spec.Desired, "chassisSerialNumber")
			},
			message: "requires desired field \"chassisSerialNumber\"",
		},
		{
			name: "empty credential rotation",
			change: func(spec *ExpectedResourceSpec) {
				spec.RotateCredentials = &ExpectedResourceCredentials{}
			},
			message: "credential rotation requires at least one credential value",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec := expectedResourceTestSpec(ExpectedMachineResource)
			test.change(&spec)

			_, operations, err := (&expectedResourceTestServer{}).session(t).
				ReconcileExpectedResource(context.Background(), spec)

			assert.ErrorContains(t, err, test.message)
			assert.Equal(t, len(operations), 0)
		})
	}
}

func TestReconcileExpectedResourceRejectsCreateWithoutID(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedMachineResource)
	server := &expectedResourceTestServer{emptyIDOnCreate: true}

	_, operations, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)

	assert.ErrorContains(t, err, "write returned an empty id")
	assert.Equal(t, server.postCount, 1)
	assert.Equal(t, server.getCount, 0)
	assert.Assert(t, !operations[len(operations)-1].Passed)
}

func TestReconcileExpectedResourceFailsWhenReadbackDoesNotMatchDesiredState(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedSwitchResource)
	server := &expectedResourceTestServer{resource: expectedResourceResponse("resource-1", spec), ignorePatch: true}
	server.resource["name"] = "stale-switch"

	_, operations, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)

	assert.ErrorContains(t, err, "does not match desired fields: name")
	assert.Equal(t, server.patchCount, 1)
	assert.Equal(t, server.getCount, 1)
	assert.Assert(t, !operations[len(operations)-1].Passed)
}

func TestEnsureExpectedMachinePatchesChangedFieldsAndReportsItsAction(t *testing.T) {
	resourceSpec := expectedResourceTestSpec(ExpectedMachineResource)
	resourceSpec.Desired["isDpfEnabled"] = false
	server := &expectedResourceTestServer{resource: expectedResourceResponse("expected-1", resourceSpec)}
	server.resource["name"] = "stale-machine"
	machineSpec := ExpectedMachineSpec{
		Name:                     "desired-expected-machine",
		SiteID:                   "site-1",
		BMCMACAddress:            "02:00:00:00:00:01",
		DefaultBMCUsername:       "admin",
		DefaultBMCPassword:       "create-password",
		ChassisSerialNumber:      "machine-serial",
		FallbackDPUSerialNumbers: []string{"dpu-serial"},
	}

	machine, created, _, err := server.session(t).EnsureExpectedMachine(context.Background(), machineSpec)

	assert.NilError(t, err)
	assert.Assert(t, !created)
	assert.Equal(t, machine.Name, machineSpec.Name)
	assert.Equal(t, machine.ReconciliationAction, ExpectedResourcePatched)
	assert.DeepEqual(t, server.patchPayload, map[string]any{"name": machineSpec.Name})
	assert.Equal(t, server.getCount, 1)
}

func TestReconcileExpectedResourceDryRunRedactsCredentials(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedSwitchResource)
	session := &MachineFlowSession{dryRun: true}

	result, operations, err := session.ReconcileExpectedResource(context.Background(), spec)

	assert.NilError(t, err)
	assert.Equal(t, result.Action, ExpectedResourceCreated)
	assert.Assert(t, result.Resource["defaultBmcPassword"] == nil)
	assert.Assert(t, result.Resource["nvOsPassword"] == nil)
	assert.Assert(t, !strings.Contains(operationText(operations), "create-password"))
}

func TestReconcileExpectedResourceDryRunUsesStableUniqueIDs(t *testing.T) {
	first := expectedResourceTestSpec(ExpectedMachineResource)
	second := expectedResourceTestSpec(ExpectedMachineResource)
	second.ManagementMAC = "02:00:00:00:00:09"
	session := &MachineFlowSession{dryRun: true}

	firstResult, _, firstErr := session.ReconcileExpectedResource(context.Background(), first)
	secondResult, _, secondErr := session.ReconcileExpectedResource(context.Background(), second)

	assert.NilError(t, firstErr)
	assert.NilError(t, secondErr)
	assert.Assert(t, firstResult.ID != secondResult.ID)
}

// expectedResourceTestServer is an in-memory NICo endpoint used to count and
// inspect reconciliation requests.
type expectedResourceTestServer struct {
	resource              map[string]any
	resourceAfterConflict map[string]any
	pages                 map[int][]map[string]any
	createdPayload        map[string]any
	patchPayload          map[string]any
	requestPaths          []string
	conflictOnCreate      bool
	emptyIDOnCreate       bool
	ignorePatch           bool
	postCount             int
	patchCount            int
	getCount              int
	listCount             int
}

// session returns a MachineFlowSession wired to the test server.
func (s *expectedResourceTestServer) session(t *testing.T) *MachineFlowSession {
	t.Helper()
	return &MachineFlowSession{
		client: NewLifecycleHTTPClient(handlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// This test server accepts only the four REST calls reconciliation may make.
			assert.Equal(t, r.Header.Get("Authorization"), "Bearer test-token")
			if !strings.HasPrefix(r.URL.Path, "/v2/org/test-org/nico/expected-") {
				http.NotFound(w, r)
				return
			}
			s.requestPaths = append(s.requestPaths, r.Method+" "+r.URL.Path)
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/org/test-org/nico/"), "/")
			switch {
			case len(parts) == 1 && r.Method == http.MethodGet:
				s.listCount++
				pageNumber, err := strconv.Atoi(r.URL.Query().Get("pageNumber"))
				assert.NilError(t, err)
				assert.Equal(t, r.URL.Query().Get("siteId"), "site-1")
				assert.Equal(t, r.URL.Query().Get("pageSize"), "100")
				if s.pages != nil {
					writeLifecycleJSON(t, w, http.StatusOK, s.pages[pageNumber])
					return
				}
				if s.resource != nil {
					writeLifecycleJSON(t, w, http.StatusOK, []map[string]any{s.resource})
					return
				}
				writeLifecycleJSON(t, w, http.StatusOK, []map[string]any{})
				return
			case len(parts) == 1 && r.Method == http.MethodPost:
				s.postCount++
				decodeExpectedResourceJSON(t, r, &s.createdPayload)
				if s.conflictOnCreate {
					s.resource = s.resourceAfterConflict
					http.Error(w, "already exists", http.StatusConflict)
					return
				}
				if s.emptyIDOnCreate {
					writeLifecycleJSON(t, w, http.StatusCreated, map[string]any{})
					return
				}

				s.resource = expectedResourceResponseFromPayload(s.createdPayload)
				writeLifecycleJSON(t, w, http.StatusCreated, s.resource)
				return
			case len(parts) == 2 && r.Method == http.MethodPatch:
				s.patchCount++
				decodeExpectedResourceJSON(t, r, &s.patchPayload)
				if !s.ignorePatch {
					for field, value := range s.patchPayload {
						s.resource[field] = value
					}
				}
				writeLifecycleJSON(t, w, http.StatusOK, s.resource)
				return
			case len(parts) == 2 && r.Method == http.MethodGet:
				s.getCount++
				writeLifecycleJSON(t, w, http.StatusOK, s.resource)
				return
			default:
				http.NotFound(w, r)
			}
		})), false),
		req: LifecycleRequest{
			BaseURL:       "http://nico.test",
			Organization:  "test-org",
			OpenAPISpec:   []byte(dryRunOpenAPIContract),
			OpenAPISource: "test-openapi.yaml",
		},
		token: "test-token",
	}
}

// expectedResourceTestSpec returns valid desired data for one resource kind.
func expectedResourceTestSpec(kind ExpectedResourceKind) ExpectedResourceSpec {
	spec := ExpectedResourceSpec{
		Kind:    kind,
		SiteID:  "site-1",
		Desired: map[string]any{"name": "desired-" + string(kind)},
		CreateCredentials: &ExpectedResourceCredentials{
			DefaultBMCUsername: "admin",
			DefaultBMCPassword: "create-password",
		},
	}
	switch kind {
	case ExpectedMachineResource:
		spec.ManagementMAC = "02:00:00:00:00:01"
		spec.Desired["chassisSerialNumber"] = "machine-serial"
		spec.Desired["fallbackDPUSerialNumbers"] = []string{"dpu-serial"}
	case ExpectedRackResource:
		spec.RackID = "rack-1"
		spec.Desired["rackProfileId"] = "profile-1"
		spec.CreateCredentials = nil
	case ExpectedSwitchResource:
		spec.ManagementMAC = "02:00:00:00:00:02"
		spec.Desired["switchSerialNumber"] = "switch-serial"
		spec.Desired["nvosMacAddresses"] = []string{"02:00:00:00:00:12"}
		spec.CreateCredentials.NvOSUsername = "nvadmin"
		spec.CreateCredentials.NvOSPassword = "nv-password"
	case ExpectedPowerShelfResource:
		spec.ManagementMAC = "02:00:00:00:00:03"
		spec.Desired["shelfSerialNumber"] = "shelf-serial"
	}
	return spec
}

// expectedResourceResponse returns the read-back shape for one test resource.
func expectedResourceResponse(id string, spec ExpectedResourceSpec) map[string]any {
	resource := make(map[string]any, len(spec.Desired)+3)
	for field, value := range spec.Desired {
		resource[field] = value
	}

	resource["id"] = id
	resource["siteId"] = spec.SiteID
	if spec.Kind == ExpectedRackResource {
		resource["rackId"] = spec.RackID
	} else {
		resource["bmcMacAddress"] = spec.ManagementMAC
	}
	return resource
}

// expectedResourceTestPayload builds the POST body independently from
// production code.
func expectedResourceTestPayload(t *testing.T, spec ExpectedResourceSpec) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(spec.Desired)
	assert.NilError(t, err)
	var payload map[string]any
	assert.NilError(t, json.Unmarshal(encoded, &payload))
	payload["siteId"] = spec.SiteID
	if spec.Kind == ExpectedRackResource {
		payload["rackId"] = spec.RackID
	} else {
		payload["bmcMacAddress"] = spec.ManagementMAC
	}
	if spec.CreateCredentials != nil {
		if spec.CreateCredentials.DefaultBMCUsername != "" {
			payload["defaultBmcUsername"] = spec.CreateCredentials.DefaultBMCUsername
		}
		if spec.CreateCredentials.DefaultBMCPassword != "" {
			payload["defaultBmcPassword"] = spec.CreateCredentials.DefaultBMCPassword
		}
		if spec.CreateCredentials.NvOSUsername != "" {
			payload["nvOsUsername"] = spec.CreateCredentials.NvOSUsername
		}
		if spec.CreateCredentials.NvOSPassword != "" {
			payload["nvOsPassword"] = spec.CreateCredentials.NvOSPassword
		}
	}
	return payload
}

// expectedResourceResponseFromPayload returns a server read-back that excludes
// write-only credentials.
func expectedResourceResponseFromPayload(payload map[string]any) map[string]any {
	resource := make(map[string]any, len(payload)+1)
	for field, value := range payload {
		switch field {
		case "defaultBmcUsername", "defaultBmcPassword", "nvOsUsername", "nvOsPassword":
			continue
		}
		resource[field] = value
	}

	resource["id"] = "resource-1"
	return resource
}

// decodeExpectedResourceJSON reads one JSON request body in a test handler.
func decodeExpectedResourceJSON(t *testing.T, request *http.Request, output *map[string]any) {
	t.Helper()
	assert.NilError(t, json.NewDecoder(request.Body).Decode(output))
}

// operationText serializes operation evidence for credential-redaction checks.
func operationText(operations []LifecycleOperationResult) string {
	encoded, err := json.Marshal(operations)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

func TestExpectedResourceChangesIgnoresKeysAddedToDesiredObjects(t *testing.T) {
	desired := map[string]any{
		"name":                 "host-1",
		"hostLifecycleProfile": map[string]any{"disableLockdown": true},
	}
	// NICo returns every profile setting, including ones the caller did not set.
	resource := map[string]any{
		"name":                 "host-1",
		"hostLifecycleProfile": map[string]any{"disableLockdown": true, "retainHbnConfigOnBoot": nil},
	}
	assert.Equal(t, len(expectedResourceChanges(resource, desired)), 0)

	resource["hostLifecycleProfile"] = map[string]any{"disableLockdown": false, "retainHbnConfigOnBoot": nil}
	assert.DeepEqual(t, expectedResourceChanges(resource, desired), map[string]any{
		"hostLifecycleProfile": map[string]any{"disableLockdown": true},
	})

	resource["hostLifecycleProfile"] = nil
	assert.Equal(t, len(expectedResourceChanges(resource, desired)), 1)
}
