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
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"gotest.tools/v3/assert"
)

func TestDatasetTokenRefreshPrecedesRequestWithoutReplayingMutation(t *testing.T) {
	auth, posts := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			auth++
			writeLifecycleJSON(t, w, http.StatusOK, map[string]string{"access_token": "fresh-test-token"})
			return
		}
		assert.Equal(t, r.Header.Get("Authorization"), "Bearer fresh-test-token")
		posts++
		writeLifecycleJSON(t, w, http.StatusCreated, map[string]string{"id": "instance-a"})
	}))
	defer server.Close()
	s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "old-test-token", req: nico.LifecycleRequest{BaseURL: server.URL, TokenURL: server.URL + "/token", Organization: "test"}, datasetTokenRefresh: time.Now().Add(-time.Minute)})
	_, err := s.doJSON(context.Background(), "create-instance", http.MethodPost, "/instance", "/instance", map[string]string{"name": "a"}, []int{http.StatusCreated}, nil)
	assert.NilError(t, err)
	assert.Equal(t, auth, 1)
	assert.Equal(t, posts, 1)
}

func TestDatasetInstanceTypeBatchesAndRetry(t *testing.T) {
	rows := []nicoNamedResource{}
	posts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var payload struct {
				IDs []string `json:"machineIds"`
			}
			assert.NilError(t, json.NewDecoder(r.Body).Decode(&payload))
			assert.Assert(t, len(payload.IDs) > 0 && len(payload.IDs) <= 64)
			for _, id := range payload.IDs {
				rows = append(rows, nicoNamedResource{MachineID: id, InstanceTypeID: "type-a"})
			}
			posts++
			writeLifecycleJSON(t, w, http.StatusCreated, []nicoNamedResource{})
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("pageNumber"))
		start := (page - 1) * 100
		writeLifecycleJSON(t, w, http.StatusOK, rows[start:min(start+100, len(rows))])
	}))
	defer server.Close()
	s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "test", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
	var ids []string
	for i := 0; i < 130; i++ {
		ids = append(ids, fmt.Sprint(i))
	}
	_, err := s.ensureDatasetInstanceTypeAssociations(context.Background(), "type-a", ids)
	assert.NilError(t, err)
	assert.Equal(t, posts, 3)
	_, err = s.ensureDatasetInstanceTypeAssociations(context.Background(), "type-a", ids)
	assert.NilError(t, err)
	assert.Equal(t, posts, 3)
}

func TestDatasetSessionFailsClosedAndDryRun(t *testing.T) {
	_, _, err := NewClient("").OpenStratumSIMDatasetSession(context.Background(), nil)
	assert.Assert(t, err != nil)
	c, closeSession, err := NewClient("").OpenStratumSIMDatasetSession(context.Background(), &ClientCertificate{dryRun: true})
	assert.NilError(t, err)
	assert.Assert(t, c.datasetSession == nil)
	closeSession()
}

func TestDatasetScoutBatchDryRunAndDuplicateGuard(t *testing.T) {
	c := NewClient("")
	certificate := &ClientCertificate{dryRun: true}
	requests := []StratumSIMHostRequest{}
	for i := 1; i <= 2; i++ {
		requests = append(requests, StratumSIMHostRequest{Enabled: true, ExpectedMachineID: fmt.Sprintf("expected-%d", i), SimulatorLabel: fmt.Sprintf("host-%d", i), BMCIPAddress: fmt.Sprintf("198.19.0.%d", i), DHCPRelayAddress: "198.18.0.1", Identity: StratumSIMNICoIdentity{ChassisSerialNumber: fmt.Sprintf("STRATUMSIM-host-%d", i), BMCMACAddress: fmt.Sprintf("02:00:00:00:00:%02x", i)}})
	}
	results, err := c.ReconcileStratumSIMDatasetHosts(context.Background(), certificate, requests)
	assert.NilError(t, err)
	assert.Equal(t, len(results), 2)
	assert.Assert(t, c.datasetLinks == nil)
	requests[1].ExpectedMachineID = requests[0].ExpectedMachineID
	_, err = c.ReconcileStratumSIMDatasetHosts(context.Background(), certificate, requests)
	assert.ErrorContains(t, err, "distinct enabled")
}
