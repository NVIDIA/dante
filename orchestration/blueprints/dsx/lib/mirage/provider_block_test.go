// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

func TestWorkshopProviderBlockCreateReuseAndConflict(t *testing.T) {
	const site = "00000000-0000-4000-8000-000000000001"
	const id = "00000000-0000-4000-8000-000000000002"
	const prefix = "/v2/org/lab/nico/"
	rows := []providerBlock{}
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			json.NewEncoder(w).Encode(map[string]string{"access_token": "fixture"})
		case prefix + "service-account/current", prefix + "infrastructure-provider/current":
			json.NewEncoder(w).Encode(map[string]string{"id": "fixture"})
		case prefix + "ipblock":
			if r.Method == http.MethodGet {
				if r.URL.Query().Get("siteId") != site {
					t.Error("list did not select site")
				}
				json.NewEncoder(w).Encode(rows)
				return
			}
			var row providerBlock
			if err := json.NewDecoder(r.Body).Decode(&row); err != nil || row.SiteID != site || row.Prefix != "10.60.0.0" || row.PrefixLength != 24 {
				t.Errorf("invalid create: %+v (%v)", row, err)
			}
			row.ID = id
			row.Status = "Ready"
			rows = append(rows, row)
			creates++
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(row)
		case prefix + "ipblock/" + id:
			json.NewEncoder(w).Encode(rows[0])
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, _, err := nico.NewLifecycleHTTPClient(server.Client(), false).OpenInventoryFlow(ctx, nico.MachineFlowRequest{BaseURL: server.URL, TokenURL: server.URL + "/token", ClientID: "fixture", ClientSecret: "fixture", Organization: "lab", OpenAPISpec: []byte("openapi: 3.0.0\npaths:\n  /v2/org/{org}/nico/service-account/current: {get: {}}\n  /v2/org/{org}/nico/infrastructure-provider/current: {get: {}}\n")})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := EnsureProviderIPv4Block(ctx, session, site, "10.60.0.0/24")
		if err != nil || got != id {
			t.Fatalf("block=%q, error=%v", got, err)
		}
	}
	if _, err := EnsureProviderIPv4Block(ctx, session, site, "10.60.0.0/25"); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("expected overlap error, got %v", err)
	}
	if creates != 1 {
		t.Fatalf("created %d IP blocks", creates)
	}
}
