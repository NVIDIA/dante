// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

func TestInstanceTypeAssociationIdentityContract(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rows      []map[string]string
		wantError bool
	}{
		{"current schema", []map[string]string{{"machineId": "machine-a", "instanceTypeId": "type-a"}}, false},
		{"legacy id also present", []map[string]string{{"id": "association-a", "machineId": "machine-a", "instanceTypeId": "type-a"}}, false},
		{"missing machineId", []map[string]string{{"id": "association-a"}}, true},
		{"duplicate machineId despite distinct legacy ids", []map[string]string{{"id": "a", "machineId": "machine-a"}, {"id": "b", "machineId": "machine-a"}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posts := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					posts++
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				writeLifecycleJSON(t, w, http.StatusOK, tc.rows)
			}))
			defer server.Close()
			s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "test", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
			// Both the single-host and dataset paths must reuse the exact existing
			// association without writes, or fail closed before any mutation.
			_, err := s.ensureMachineInstanceTypeAssociation(context.Background(), "type-a", "machine-a")
			if (err != nil) != tc.wantError {
				t.Fatalf("single host error=%v", err)
			}
			_, err = s.ensureDatasetInstanceTypeAssociations(context.Background(), "type-a", []string{"machine-a"})
			if (err != nil) != tc.wantError {
				t.Fatalf("dataset error=%v", err)
			}
			if posts != 0 {
				t.Fatalf("unexpected writes: %d", posts)
			}
		})
	}
}

func TestInstanceTypeAssociationDuplicateAcrossPages(t *testing.T) {
	pages := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		page, _ := strconv.Atoi(r.URL.Query().Get("pageNumber"))
		rows := []map[string]string{{"machineId": "machine-0"}}
		if page == 1 {
			rows = nil
			for i := 0; i < 100; i++ {
				rows = append(rows, map[string]string{"machineId": fmt.Sprintf("machine-%d", i)})
			}
		}
		writeLifecycleJSON(t, w, http.StatusOK, rows)
	}))
	defer server.Close()
	s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "test", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
	_, _, err := s.listNICoInstanceTypeAssociations(context.Background(), "test", "type-a")
	if err == nil || !strings.Contains(err.Error(), "page 2") || pages != 2 {
		t.Fatalf("pages=%d error=%v", pages, err)
	}
}

func TestOrdinaryNICoResourceStillRequiresID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeLifecycleJSON(t, w, http.StatusOK, []map[string]string{{"machineId": "machine-a", "name": "instance-a"}})
	}))
	defer server.Close()
	s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "test", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
	_, _, err := s.listNICoUIResources(context.Background(), "test", "/instance", "/instance")
	if err == nil {
		t.Fatal("ordinary resource without id accepted")
	}
}
