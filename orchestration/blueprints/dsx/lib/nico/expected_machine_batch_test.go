// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"context"
	"encoding/json"
	"fmt"
	"gotest.tools/v3/assert"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestExpectedInventoryBatchesAndVerifiesNormalizedIdentities(t *testing.T) {
	for _, failRead := range []bool{false, true} {
		t.Run(fmt.Sprint(failRead), func(t *testing.T) {
			specs := make([]ExpectedResourceSpec, 3)
			for i := range specs {
				specs[i] = expectedResourceTestSpec(ExpectedMachineResource)
				specs[i].ManagementMAC = fmt.Sprintf("02:ab:cd:00:00:%02x", i)
			}
			records := map[string]map[string]any{}
			var mu sync.Mutex
			posts := 0
			session := (&expectedResourceTestServer{}).session(t)
			session.client = NewLifecycleHTTPClient(handlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/batch"):
					posts++
					var payload []map[string]any
					assert.NilError(t, json.NewDecoder(r.Body).Decode(&payload))
					assert.Assert(t, len(payload) <= 2)
					out := []map[string]any{}
					for _, body := range payload {
						id := fmt.Sprintf("machine-%d", len(records))
						record := expectedResourceResponseFromPayload(body)
						record["id"] = id
						record["bmcMacAddress"] = strings.ToUpper(body["bmcMacAddress"].(string))
						records[id] = record
						out = append(out, record)
					}
					// API response order is not an identity contract.
					for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
						out[i], out[j] = out[j], out[i]
					}
					writeLifecycleJSON(t, w, http.StatusCreated, out)
				case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/expected-machine"):
					writeLifecycleJSON(t, w, http.StatusOK, []map[string]any{})
				case r.Method == http.MethodGet:
					id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
					if failRead && id == "machine-1" {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					writeLifecycleJSON(t, w, http.StatusOK, records[id])
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(400)
				}
			})), false)
			// The fixture contract predates the batch endpoint.
			session.req.OpenAPISpec = append(session.req.OpenAPISpec, []byte("\n  /v2/org/{org}/nico/expected-machine/batch:\n    post:\n      responses:\n        '201':\n          description: Created\n")...)
			results, _, err := session.ReconcileExpectedInventory(context.Background(), "site-1", nil, specs, ExpectedInventoryOptions{Concurrency: 2, MachineBatchSize: 2})
			if failRead {
				assert.Assert(t, err != nil)
				assert.Equal(t, len(results), 1)
				assert.Equal(t, posts, 1)
			} else {
				assert.NilError(t, err)
				assert.Equal(t, len(results), 3)
				assert.Equal(t, posts, 2)
			}
			for i, result := range results {
				assert.Equal(t, result.ID, fmt.Sprintf("machine-%d", i))
			}
		})
	}
}
