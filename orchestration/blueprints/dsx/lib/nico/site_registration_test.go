// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestSimulatorSiteRegistrationUsesAPIAndPreservesExistingSite(t *testing.T) {
	for _, mode := range []string{"new", "resume", "unowned", "protected"} {
		t.Run(mode, func(t *testing.T) {
			posts := 0
			site := map[string]any{"id": "stratum-site", "name": "stratum-demo", "description": "DANTE simulator deployment: demo", "status": "Pending", "registrationToken": "never-report-this"}
			if mode == "unowned" {
				site["description"] = "unrelated site"
			}
			protected := []string{"vmctl-site"}
			if mode == "protected" {
				protected = append(protected, "stratum-site")
			}
			session := &MachineFlowSession{req: LifecycleRequest{BaseURL: "http://nico.test", Organization: "test-org", OpenAPISpec: []byte("paths:\n  /v2/org/{org}/nico/site: {get: {}, post: {}}\n  /v2/org/{org}/nico/site/{siteId}: {get: {}}\n")}}
			session.client = NewLifecycleHTTPClient(handlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					posts++
					var payload map[string]string
					assert.NilError(t, json.NewDecoder(r.Body).Decode(&payload))
					assert.Equal(t, payload["name"], "stratum-demo")
					writeLifecycleJSON(t, w, http.StatusCreated, site)
					return
				}
				assert.Equal(t, r.Method, http.MethodGet)
				if strings.HasSuffix(r.URL.Path, "/site") {
					records := []map[string]any{{"id": "vmctl-site", "name": "vmctl", "description": "existing", "status": "Registered"}}
					if mode != "new" {
						records = append(records, site)
					}
					writeLifecycleJSON(t, w, http.StatusOK, records)
					return
				}
				assert.Assert(t, strings.HasSuffix(r.URL.Path, "/site/stratum-site"))
				writeLifecycleJSON(t, w, http.StatusOK, site)
			})), false)
			result, ops, err := session.EnsureSimulatorSite(context.Background(), "stratum-demo", "demo", protected)
			if mode == "protected" || mode == "unowned" {
				assert.Assert(t, err != nil)
				assert.Equal(t, posts, 0)
				return
			}
			assert.NilError(t, err)
			assert.Equal(t, result.Status, "Pending")
			assert.Equal(t, result.ID, "stratum-site")
			assert.Equal(t, posts, map[bool]int{true: 1, false: 0}[mode == "new"])
			data, _ := json.Marshal(struct {
				Site MachineFlowSite
				Ops  []LifecycleOperationResult
			}{result, ops})
			assert.Assert(t, !strings.Contains(string(data), "never-report-this"))
		})
	}
}
