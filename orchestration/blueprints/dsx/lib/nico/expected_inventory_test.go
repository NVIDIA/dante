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
	"time"

	"gotest.tools/v3/assert"
)

func TestExpectedInventoryValidatesEntireBatchBeforeNetwork(t *testing.T) {
	for _, problem := range []string{"protected", "different-site", "duplicate", "invalid-later", "long-serial"} {
		t.Run(problem, func(t *testing.T) {
			a := expectedResourceTestSpec(ExpectedMachineResource)
			b := expectedResourceTestSpec(ExpectedSwitchResource)
			b.ManagementMAC = "02:00:00:00:00:02"
			protected := []string{"vmctl-site"}
			switch problem {
			case "long-serial":
				a.Desired["chassisSerialNumber"] = strings.Repeat("x", 33)
			case "protected":
				protected = []string{a.SiteID}
			case "different-site":
				b.SiteID = "vmctl-site"
			case "duplicate":
				b.ManagementMAC = a.ManagementMAC
			case "invalid-later":
				b.Desired = nil
			}
			// No client is supplied: any premature HTTP call would panic.
			_, _, err := (&MachineFlowSession{}).ReconcileExpectedInventory(context.Background(), a.SiteID, protected, []ExpectedResourceSpec{a, b})
			assert.Assert(t, err != nil)
		})
	}
}

func TestExpectedInventoryListsOnceAndPreservesOtherSite(t *testing.T) {
	specs := make([]ExpectedResourceSpec, 150)
	pages := map[int][]map[string]any{1: {}, 2: {}}
	for i := range specs {
		spec := expectedResourceTestSpec(ExpectedMachineResource)
		spec.ManagementMAC = fmt.Sprintf("02:00:00:00:%02x:%02x", i/256, i%256)
		specs[i] = spec
		page := i/100 + 1
		pages[page] = append(pages[page], expectedResourceResponse(fmt.Sprintf("machine-%d", i), spec))
	}
	// Even if a backend returns another site's record, it must not be adopted.
	other := expectedResourceResponse("vmctl-machine", specs[0])
	other["siteId"] = "vmctl-site"
	pages[2] = append(pages[2], other)
	server := &expectedResourceTestServer{pages: pages}
	result, _, err := server.session(t).ReconcileExpectedInventory(context.Background(), specs[0].SiteID, []string{"vmctl-site"}, specs)
	assert.NilError(t, err)
	assert.Equal(t, len(result), 150)
	assert.Equal(t, server.listCount, 2)
	assert.Equal(t, server.postCount, 0)
	assert.Equal(t, server.patchCount, 0)
	for _, item := range result {
		assert.Equal(t, item.Action, ExpectedResourceUnchanged)
		assert.Assert(t, item.ID != "vmctl-machine")
	}
}

func TestExpectedInventoryBindsPreparedRecordsToImportSite(t *testing.T) {
	registered := expectedResourceTestSpec(ExpectedMachineResource)
	prepared := registered
	prepared.SiteID = ""
	server := &expectedResourceTestServer{pages: map[int][]map[string]any{
		1: {expectedResourceResponse("existing-machine", registered)},
	}}
	result, _, err := server.session(t).ReconcileExpectedInventory(context.Background(), registered.SiteID, []string{"protected-site"}, []ExpectedResourceSpec{prepared})
	assert.NilError(t, err)
	assert.Equal(t, len(result), 1)
	assert.Equal(t, result[0].ID, "existing-machine")
	assert.Equal(t, result[0].Action, ExpectedResourceUnchanged)
	assert.Equal(t, server.postCount, 0)
	assert.Equal(t, prepared.SiteID, "")
}

func TestExpectedInventoryDryRunAndCancellation(t *testing.T) {
	spec := expectedResourceTestSpec(ExpectedMachineResource)
	session := &MachineFlowSession{dryRun: true}
	result, _, err := session.ReconcileExpectedInventory(context.Background(), spec.SiteID, nil, []ExpectedResourceSpec{spec})
	assert.NilError(t, err)
	assert.Equal(t, len(result), 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, _, err = session.ReconcileExpectedInventory(ctx, spec.SiteID, nil, []ExpectedResourceSpec{spec})
	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, len(result), 0)
}

// A failed independent write must not cancel a sibling whose Core-side workflow
// may already have committed. Let in-flight requests finish and stop new work.
func TestExpectedInventoryFailureDrainsInflightWrites(t *testing.T) {
	a := expectedResourceTestSpec(ExpectedMachineResource)
	a.ManagementMAC = "02:00:00:00:00:01"
	b := a
	b.ManagementMAC = "02:00:00:00:00:02"
	ready, failed := make(chan struct{}), make(chan struct{})
	session := (&expectedResourceTestServer{}).session(t)
	record := expectedResourceResponse("second", b)
	session.client = NewLifecycleHTTPClient(handlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body map[string]any
			assert.NilError(t, json.NewDecoder(r.Body).Decode(&body))
			if body["bmcMacAddress"] == a.ManagementMAC {
				<-ready
				close(failed)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			close(ready)
			<-failed
			select {
			case <-r.Context().Done():
				t.Error("sibling mutation canceled after another item failed")
				return
			case <-time.After(20 * time.Millisecond):
			}
			writeLifecycleJSON(t, w, http.StatusCreated, record)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/second") {
			writeLifecycleJSON(t, w, http.StatusOK, record)
		} else {
			writeLifecycleJSON(t, w, http.StatusOK, []any{})
		}
	})), false)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	results, _, err := session.ReconcileExpectedInventory(ctx, a.SiteID, nil, []ExpectedResourceSpec{a, b}, ExpectedInventoryOptions{Concurrency: 2})
	assert.Assert(t, err != nil)
	assert.Equal(t, len(results), 1)
	assert.Equal(t, results[0].ID, "second")
}
