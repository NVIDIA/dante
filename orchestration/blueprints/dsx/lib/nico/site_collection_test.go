// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"context"
	"net/http"
	"testing"
)

func TestSiteCollectionChecksAllPagesWithoutDeletedSiteQuery(t *testing.T) {
	const site = "972950b5-7706-4a78-9884-600f77c3f942"
	for _, mode := range []string{"empty", "second-page-owned", "ambiguous"} {
		t.Run(mode, func(t *testing.T) {
			pages := 0
			s := &MachineFlowSession{req: LifecycleRequest{BaseURL: "http://nico.test", Organization: "test-org"}}
			s.client = NewLifecycleHTTPClient(handlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Query().Has("siteId") {
					t.Fatal("must be a read without deleted-site filtering")
				}
				pages++
				rows := []map[string]any{}
				if pages == 1 {
					for i := 0; i < 100; i++ {
						rows = append(rows, map[string]any{"siteId": "8911ba4f-ec0b-4226-8451-7da120594757"})
					}
				}
				if pages == 2 && mode == "second-page-owned" {
					rows = append(rows, map[string]any{"siteId": site})
				}
				if pages == 2 && mode == "ambiguous" {
					rows = append(rows, map[string]any{})
				}
				writeLifecycleJSON(t, w, http.StatusOK, rows)
			})), false)
			empty, err := s.SiteCollectionEmpty(context.Background(), "machine", site)
			if pages != 2 {
				t.Fatal("did not inspect later pages")
			}
			if mode == "ambiguous" && err == nil {
				t.Fatal("ambiguous ownership counted as empty")
			}
			if mode != "ambiguous" && (err != nil || empty != (mode == "empty")) {
				t.Fatalf("unexpected result %v %v", empty, err)
			}
		})
	}
}
