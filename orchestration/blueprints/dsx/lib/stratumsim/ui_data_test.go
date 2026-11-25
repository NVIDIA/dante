// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"gotest.tools/v3/assert"
)

func TestNICoUIResourcePaginationReusesLaterPageAndRejectsRepeatedPages(t *testing.T) {
	repeat := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, r.Method, http.MethodGet)
		page, err := strconv.Atoi(r.URL.Query().Get("pageNumber"))
		assert.NilError(t, err)
		assert.Equal(t, r.URL.Query().Get("siteId"), "site-a")
		var items []nicoNamedResource
		if page == 1 || repeat {
			for i := 0; i < 100; i++ {
				items = append(items, nicoNamedResource{ID: fmt.Sprint(i), Name: fmt.Sprint(i)})
			}
		} else {
			items = append(items, nicoNamedResource{ID: "target-id", Name: "target", Status: "Ready"})
		}
		writeLifecycleJSON(t, w, http.StatusOK, items)
	}))
	defer server.Close()
	s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "token", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
	resource, created, operations, err := s.ensureNamedResource(context.Background(), "instance", "/instance?siteId=site-a", "/instance", "/v2/org/{org}/nico/instance", "target", nil, nil)
	assert.NilError(t, err)
	assert.Equal(t, resource.ID, "target-id")
	assert.Assert(t, !created)
	assert.Equal(t, len(operations), 2)
	repeat = true
	_, _, _, err = s.ensureNamedResource(context.Background(), "instance", "/instance?siteId=site-a", "/instance", "/v2/org/{org}/nico/instance", "target", nil, nil)
	assert.ErrorContains(t, err, "repeated identity")
}

func TestEnsureNICoUIDataReusesExistingAPIResources(t *testing.T) {
	for _, mode := range []string{"reuse", "create-instance"} {
		t.Run(mode, func(t *testing.T) {
			posts := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					posts++
					if mode == "create-instance" && r.Method == http.MethodPost && r.URL.Path == "/v2/org/test-org/nico/instance" {
						var payload map[string]any
						assert.NilError(t, json.NewDecoder(r.Body).Decode(&payload))
						assert.Equal(t, payload["machineId"], "machine-1")
						_, hasType := payload["instanceTypeId"]
						assert.Assert(t, !hasType, "NICo forbids sending machineId and instanceTypeId together")
						assert.Equal(t, payload["vpcId"], "flat-vpc-1")
						assert.Equal(t, payload["autoNetwork"], true)
						writeLifecycleJSON(t, w, http.StatusCreated, map[string]any{"id": "instance-1", "name": "nvidia-ai-dc-001-instance", "tenantId": "tenant-1", "machineId": "machine-1"})
						return
					}
					http.Error(w, "unexpected mutation", http.StatusInternalServerError)
					return
				}
				root := "/v2/org/test-org/nico"
				switch r.URL.Path {
				case root + "/tenant/current":
					writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": "tenant-1", "org": "test-org"})
				case root + "/tenant/account":
					writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{
						"id": "account-1", "tenantId": "tenant-1", "tenantOrg": "test-org", "infrastructureProviderOrg": "test-org",
						"siteCapabilities": []any{map[string]any{"targetedInstanceCreation": true}},
					}})
				case root + "/instance/type":
					writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "type-1", "name": "nvidia-ai-dc-001-dgx-h100", "siteId": "site-1"}})
				case root + "/instance/type/type-1/machine":
					writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "association-1", "machineId": "machine-1", "instanceTypeId": "type-1"}})
				case root + "/allocation":
					writeLifecycleJSON(t, w, http.StatusOK, []any{
						map[string]any{"id": "compute-1", "name": "nvidia-ai-dc-001-compute", "tenantId": "tenant-1", "siteId": "site-1"},
						map[string]any{"id": "network-1", "name": "nvidia-ai-dc-001-network", "tenantId": "tenant-1", "siteId": "site-1", "allocationConstraints": []any{map[string]any{"resourceType": "IPBlock", "derivedResourceId": "tenant-block-1"}}},
					})
				case root + "/ipblock":
					writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "site-block-1", "name": "nvidia-ai-dc-001-site-ipv4", "siteId": "site-1"}})
				case root + "/vpc":
					writeLifecycleJSON(t, w, http.StatusOK, []any{
						map[string]any{"id": "vpc-1", "name": "nvidia-ai-dc-001-vpc", "siteId": "site-1", "status": "Ready"},
						map[string]any{"id": "flat-vpc-1", "name": "nvidia-ai-dc-001-flat-vpc", "siteId": "site-1", "status": "Ready"},
					})
				case root + "/subnet":
					writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "subnet-1", "name": "nvidia-ai-dc-001-subnet", "siteId": "site-1"}})
				case root + "/operating-system":
					writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "os-1", "name": "nvidia-ai-dc-001-diagnostic-os", "tenantId": "tenant-1"}})
				case root + "/sshkeygroup":
					writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "ssh-group-1", "name": "nvidia-ai-dc-001-operators", "tenantId": "tenant-1"}})
				case root + "/instance":
					if mode == "create-instance" {
						writeLifecycleJSON(t, w, http.StatusOK, []any{})
						return
					}
					writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "instance-1", "name": "nvidia-ai-dc-001-instance", "tenantId": "tenant-1", "machineId": "machine-1"}})
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			client := newTestLifecycleHTTPClient(server.Client(), false)
			session := newTestMachineFlowSession(t, testMachineFlowSession{client: client, token: "token", req: nico.LifecycleRequest{
				BaseURL: server.URL, Organization: "test-org", OpenAPISpec: []byte(nicoUIDataOpenAPIContract), OpenAPISource: "spec.yaml",
			}})
			result, err := session.EnsureNICoUIData(context.Background(), NICoUIDataSpec{
				SiteID: "site-1", MachineID: "machine-1", ResourcePrefix: "nvidia-ai-dc-001",
				IPBlockPrefix: "10.250.0.0", IPBlockPrefixLength: 24, SubnetPrefixLength: 28, CreateInstance: true,
			})
			assert.NilError(t, err)
			if mode == "create-instance" {
				assert.Equal(t, posts, 1)
			} else {
				assert.Equal(t, posts, 0)
			}
			assert.Equal(t, result.InstanceID, "instance-1")
			assert.Equal(t, result.TenantIPBlockID, "tenant-block-1")
			for resource, created := range result.Created {
				if resource == "instance" && mode == "create-instance" {
					assert.Assert(t, created)
					continue
				}
				assert.Assert(t, !created, "%s unexpectedly reported created", resource)
			}
		})
	}
}

func TestNICoUIDataContractCanonicalizesParameterNames(t *testing.T) {
	spec := strings.Replace(nicoUIDataOpenAPIContract, "{instanceTypeId}", "{id}", 1)
	spec = strings.Replace(spec, "{accountId}", "{tenantAccountId}", 1)
	op, err := validateNICoUIDataOpenAPIContract(nico.LifecycleRequest{OpenAPISpec: []byte(spec), OpenAPISource: "spec.yaml"})
	assert.NilError(t, err)
	assert.Assert(t, op.Passed)
}

func TestNICoUIResourceWaitRequiresExactReadyIdentity(t *testing.T) {
	reads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, r.Method, http.MethodGet)
		reads++
		status := "Provisioning"
		if reads > 1 {
			status = "Ready"
		}
		writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "other", "status": "Ready"}, map[string]any{"id": "target", "status": status}})
	}))
	t.Cleanup(server.Close)
	session := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "test", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	op, err := session.waitNICoUIResourceStatus(ctx, "/vpc", "vpc", "target", "Ready", time.Millisecond)
	assert.NilError(t, err)
	assert.Equal(t, reads, 2)
	assert.Equal(t, op.ActualTerminal, "Ready")
}

func TestObserveNICoUIDataDoesNotEquateCreatedWithReady(t *testing.T) {
	result := NICoUIDataResult{TenantAccountID: "account", InstanceTypeID: "type", ComputeAllocationID: "compute", IPAllocationID: "network", IPBlockID: "provider-block", TenantIPBlockID: "tenant-block", VPCID: "vpc", FlatVPCID: "flat", SubnetID: "subnet", OperatingSystemID: "os", SSHKeyGroupID: "ssh", InstanceID: "instance"}
	instanceStatus := "Provisioning"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, r.Method, http.MethodGet)
		path := strings.TrimPrefix(r.URL.Path, "/v2/org/test/nico")
		ids := map[string][]string{"/tenant/account": {"account"}, "/instance/type": {"type"}, "/allocation": {"compute", "network"}, "/ipblock": {"provider-block", "tenant-block"}, "/vpc": {"vpc", "flat"}, "/subnet": {"subnet"}, "/operating-system": {"os"}, "/sshkeygroup": {"ssh"}, "/instance": {"instance"}}
		status := "Ready"
		switch path {
		case "/allocation":
			status = "Registered"
		case "/sshkeygroup":
			status = "Synced"
		case "/instance":
			status = instanceStatus
		}
		var rows []any
		for _, id := range ids[path] {
			rows = append(rows, map[string]string{"id": id, "status": status})
		}
		writeLifecycleJSON(t, w, http.StatusOK, rows)
	}))
	t.Cleanup(server.Close)
	session := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "test", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
	statuses, ready, err := session.ObserveNICoUIData(context.Background(), result)
	assert.NilError(t, err)
	assert.Assert(t, !ready)
	assert.Equal(t, statuses["instance"], "Provisioning")
	instanceStatus = "Ready"
	statuses, ready, err = session.ObserveNICoUIData(context.Background(), result)
	assert.NilError(t, err)
	assert.Assert(t, ready)
	assert.Equal(t, len(statuses), 12)
	result.InstanceID = "foreign-instance"
	statuses, ready, err = session.ObserveNICoUIData(context.Background(), result)
	assert.NilError(t, err)
	assert.Assert(t, !ready)
	assert.Equal(t, statuses["instance"], "NotObserved")
}

func TestNormalizeNICoUIDataSpecRejectsMisalignedNetwork(t *testing.T) {
	err := normalizeNICoUIDataSpec(&NICoUIDataSpec{
		SiteID: "site-1", MachineID: "machine-1", ResourcePrefix: "test",
		IPBlockPrefix: "10.250.0.1", IPBlockPrefixLength: 24, SubnetPrefixLength: 28,
	})
	assert.ErrorContains(t, err, "network-aligned")
}

const nicoUIDataOpenAPIContract = `openapi: 3.0.0
paths:
  /v2/org/{org}/nico/tenant/current: {get: {}}
  /v2/org/{org}/nico/tenant/account: {get: {}, post: {}}
  /v2/org/{org}/nico/tenant/account/{accountId}: {patch: {}}
  /v2/org/{org}/nico/allocation: {get: {}, post: {}}
  /v2/org/{org}/nico/ipblock: {get: {}, post: {}}
  /v2/org/{org}/nico/vpc: {get: {}, post: {}}
  /v2/org/{org}/nico/subnet: {get: {}, post: {}}
  /v2/org/{org}/nico/instance/type: {get: {}, post: {}}
  /v2/org/{org}/nico/instance/type/{instanceTypeId}/machine: {get: {}, post: {}}
  /v2/org/{org}/nico/operating-system: {get: {}, post: {}}
  /v2/org/{org}/nico/sshkeygroup: {get: {}, post: {}}
  /v2/org/{org}/nico/instance: {get: {}, post: {}}
`
