// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"testing"

	"gotest.tools/v3/assert"
)

const currentExpectedSwitchSchema = `
components:
  schemas:
    ExpectedSwitchCreateRequest:
      properties:
        nvosInterfaces:
          type: array
`

func TestExpectedSwitchUsesDeployedInterfaceContract(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "create", true: "reuse"}[existing], func(t *testing.T) {
			spec := expectedResourceTestSpec(ExpectedSwitchResource)
			spec.Desired["nvosMacAddresses"] = []string{"02:1e:46:19:11:01"}
			server := &expectedResourceTestServer{}
			if existing {
				server.resource = expectedResourceResponse("resource-1", spec)
				delete(server.resource, "nvosMacAddresses")
				server.resource["nvosInterfaces"] = []any{map[string]any{"macAddress": "02:1E:46:19:11:01", "isPrimary": true}}
			}
			session := server.session(t)
			session.req.OpenAPISpec = append(session.req.OpenAPISpec, []byte(currentExpectedSwitchSchema)...)
			result, _, err := session.ReconcileExpectedResource(context.Background(), spec)
			assert.NilError(t, err)
			assert.Assert(t, result.Resource["nvosInterfaces"] != nil)
			assert.Assert(t, spec.Desired["nvosMacAddresses"] != nil, "caller-owned input must remain unchanged")
			if existing {
				assert.Equal(t, result.Action, ExpectedResourceUnchanged)
				assert.Equal(t, server.patchCount, 0)
			} else {
				assert.Equal(t, result.Action, ExpectedResourceCreated)
				assert.Assert(t, server.createdPayload["nvosMacAddresses"] == nil)
				assert.Assert(t, equivalentExpectedNVOSInterfaces(server.createdPayload["nvosInterfaces"], []any{map[string]any{"macAddress": "02:1e:46:19:11:01", "isPrimary": true}}))
			}
		})
	}
}

func TestExpectedNVOSPrimaryIdentity(t *testing.T) {
	a := []any{map[string]any{"macAddress": "02:1E:46:19:11:01", "isPrimary": true}, map[string]any{"macAddress": "02:1e:46:19:11:02", "isPrimary": false}}
	assert.Assert(t, equivalentExpectedNVOSInterfaces(a, []any{map[string]any{"macAddress": "02:1e:46:19:11:01"}, map[string]any{"macAddress": "02:1e:46:19:11:02"}}))
	assert.Assert(t, !equivalentExpectedNVOSInterfaces(a, []any{map[string]any{"macAddress": "02:1e:46:19:11:01"}, map[string]any{"macAddress": "02:1e:46:19:11:02", "isPrimary": true}}))
}

func TestExpectedInventoryUsesDeployedSwitchInterfaceContract(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "create", true: "reuse"}[existing], func(t *testing.T) {
			spec := expectedResourceTestSpec(ExpectedSwitchResource)
			spec.Desired["nvosMacAddresses"] = []string{"02:1e:46:19:11:01"}
			server := &expectedResourceTestServer{}
			if existing {
				server.resource = expectedResourceResponse("resource-1", spec)
				delete(server.resource, "nvosMacAddresses")
				server.resource["nvosInterfaces"] = []any{map[string]any{"macAddress": "02:1E:46:19:11:01", "isPrimary": true}}
			}
			session := server.session(t)
			session.req.OpenAPISpec = append(session.req.OpenAPISpec, []byte(currentExpectedSwitchSchema)...)
			results, _, err := session.ReconcileExpectedInventory(context.Background(), spec.SiteID, nil, []ExpectedResourceSpec{spec})
			assert.NilError(t, err)
			assert.Equal(t, len(results), 1)
			assert.Assert(t, results[0].Resource["nvosInterfaces"] != nil)
			assert.Assert(t, spec.Desired["nvosMacAddresses"] != nil, "caller-owned source must remain unchanged")
			assert.Equal(t, server.patchCount, 0)
			if !existing {
				assert.Assert(t, server.createdPayload["nvosMacAddresses"] == nil)
				assert.Assert(t, equivalentExpectedNVOSInterfaces(server.createdPayload["nvosInterfaces"], []any{map[string]any{"macAddress": "02:1e:46:19:11:01", "isPrimary": true}}))
			}
		})
	}
}

func TestExpectedSwitchRejectsUnsupportedInterfacesBeforeRequests(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedSwitchResource)
	delete(spec.Desired, "nvosMacAddresses")
	spec.Desired["nvosInterfaces"] = []any{map[string]any{"macAddress": "02:1e:46:19:11:01", "isPrimary": true}}
	server := &expectedResourceTestServer{}
	_, _, err := server.session(t).ReconcileExpectedResource(context.Background(), spec)
	assert.ErrorContains(t, err, "does not support nvosInterfaces")
	assert.Equal(t, server.listCount+server.postCount+server.patchCount, 0)
}
