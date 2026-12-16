// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestInventoryWaitsForRealSiteRegistration(t *testing.T) {
	for _, mode := range []string{"converges", "pending-timeout", "foreign", "protected", "error"} {
		t.Run(mode, func(t *testing.T) {
			reads := 0
			session := &MachineFlowSession{req: LifecycleRequest{BaseURL: "http://nico.test", Organization: "test-org"}}
			session.client = NewLifecycleHTTPClient(handlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Fatal("registration wait mutated site")
				}
				reads++
				id, status := "workshop-site", "Pending"
				if mode == "foreign" {
					id = "another-site"
				}
				if mode == "error" {
					status = "Error"
				}
				if mode == "converges" && reads == 2 {
					status = "Registered"
				}
				writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": id, "status": status})
			})), false)
			timeout := 3 * time.Second
			if mode == "pending-timeout" {
				timeout = 10 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			protected := []string{}
			if mode == "protected" {
				protected = []string{"workshop-site"}
			}
			err := session.WaitSiteRegistered(ctx, "workshop-site", protected)
			if (err == nil) != (mode == "converges") {
				t.Fatalf("unexpected registration result: %v", err)
			}
			if mode == "converges" && reads != 2 {
				t.Fatal("did not await agent registration")
			}
			if mode == "protected" && reads != 0 {
				t.Fatal("contacted protected site")
			}
			if mode == "pending-timeout" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
		})
	}
}
