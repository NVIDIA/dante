// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestSiteRetirementRequiresOwnershipAndNoTenantResources(t *testing.T) {
	id := "972950b5-7706-4a78-9884-600f77c3f942"
	for _, mode := range []string{"owned", "unowned", "instances", "allocations", "protected", "dry-run"} {
		t.Run(mode, func(t *testing.T) {
			deletes, reads := 0, 0
			s := &MachineFlowSession{req: LifecycleRequest{BaseURL: "http://nico.test", Organization: "test-org"}, dryRun: mode == "dry-run"}
			s.client = NewLifecycleHTTPClient(handlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					deletes++
					if r.URL.Query().Get("purgeMachines") != "true" || !strings.HasSuffix(r.URL.Path, "/site/"+id) {
						t.Fatal("unscoped site deletion")
					}
					writeLifecycleJSON(t, w, http.StatusAccepted, map[string]any{})
					return
				}
				reads++
				if strings.Contains(r.URL.Path, "/site/") {
					marker := "DANTE simulator deployment: course"
					if mode == "unowned" {
						marker = "other"
					}
					writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": id, "name": "course-site", "description": marker})
					return
				}
				if r.URL.Query().Get("siteId") != "" {
					t.Fatal("retirement must inspect records without querying a removed tenant association")
				}
				rows := []map[string]any{}
				if mode == "instances" && strings.HasSuffix(r.URL.Path, "/instance") || mode == "allocations" && strings.HasSuffix(r.URL.Path, "/allocation") {
					rows = append(rows, map[string]any{"id": "occupied", "siteId": id})
				}
				writeLifecycleJSON(t, w, http.StatusOK, rows)
			})), false)
			protected := []string{}
			if mode == "protected" {
				protected = append(protected, id)
			}
			_, err := s.RetireSimulatorSite(context.Background(), id, "course-site", "course", protected)
			if (err == nil) != (mode == "owned" || mode == "dry-run") {
				t.Fatalf("unexpected retirement: %s, %v", mode, err)
			}
			if mode == "owned" && deletes != 1 || mode != "owned" && deletes != 0 {
				t.Fatalf("unexpected destructive requests: %d", deletes)
			}
			if (mode == "protected" || mode == "dry-run") && reads != 0 {
				t.Fatal("preflight contacted live API")
			}
		})
	}
}
