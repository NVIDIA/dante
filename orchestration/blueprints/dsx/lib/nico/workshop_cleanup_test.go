// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorkshopCleanupScopeAndTerminalDeletion(t *testing.T) {
	const site = "972950b5-7706-4a78-9884-600f77c3f942"
	const resource = "19715ead-8826-434b-b0a2-18d53978ccd0"
	for _, mode := range []string{"owned", "foreign-site", "foreign-association", "association-changed", "unowned", "protected", "dry-run", "deleting"} {
		t.Run(mode, func(t *testing.T) {
			deletes, reads, observations := 0, 0, 0
			s := &MachineFlowSession{req: LifecycleRequest{BaseURL: "http://nico.test", Organization: "test-org"}, dryRun: mode == "dry-run"}
			row := func(foreign bool) map[string]any {
				id := site
				if foreign {
					id = "8911ba4f-ec0b-4226-8451-7da120594757"
				}
				return map[string]any{"id": resource, "name": "workshop-" + site + "-course-key", "siteId": site, "siteAssociations": []any{map[string]any{"site": map[string]any{"id": id}}}}
			}
			s.client = NewLifecycleHTTPClient(handlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reads++
				if r.Method == http.MethodDelete {
					deletes++
					writeLifecycleJSON(t, w, http.StatusAccepted, map[string]any{})
					return
				}
				if strings.HasSuffix(r.URL.Path, "/site/"+site) {
					marker := "DANTE simulator deployment: course"
					if mode == "unowned" {
						marker = "foreign"
					}
					writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": site, "name": "course-site", "description": marker})
					return
				}
				if strings.HasSuffix(r.URL.Path, "/"+resource) {
					observations++
					if observations > 1 {
						writeLifecycleJSON(t, w, http.StatusNotFound, map[string]any{})
						return
					}
					current := row(mode == "association-changed")
					if mode == "deleting" {
						current["status"] = "Deleting"
					}
					writeLifecycleJSON(t, w, http.StatusOK, current)
					return
				}
				rows := []map[string]any{}
				if strings.HasSuffix(r.URL.Path, "/sshkey") {
					rows = append(rows, row(mode == "foreign-association"))
				}
				if mode == "foreign-site" && strings.HasSuffix(r.URL.Path, "/allocation") {
					current := row(false)
					current["siteId"] = "foreign"
					rows = append(rows, current)
				}
				writeLifecycleJSON(t, w, http.StatusOK, rows)
			})), false)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			protected := []string{}
			if mode == "protected" {
				protected = append(protected, site)
			}
			_, err := s.CleanupSimulatorWorkshop(ctx, site, "course-site", "course", protected)
			success := mode == "owned" || mode == "dry-run" || mode == "deleting"
			if (err == nil) != success {
				t.Fatalf("unexpected cleanup outcome: %v", err)
			}
			wantDeletes := 0
			if mode == "owned" {
				wantDeletes = 1
			}
			if deletes != wantDeletes {
				t.Fatalf("got %d destructive requests, want %d", deletes, wantDeletes)
			}
			if (mode == "dry-run" || mode == "protected") && reads != 0 {
				t.Fatal("preflight contacted API")
			}
			if mode == "owned" && observations != 2 {
				t.Fatal("accepted deletion was not terminally verified")
			}
		})
	}
}

func TestWorkshopCleanupSSHKeyReferences(t *testing.T) {
	const site = "972950b5-7706-4a78-9884-600f77c3f942"
	const keyID = "19715ead-8826-434b-b0a2-18d53978ccd0"
	const groupID = "d86aa234-4f76-44fe-b06c-de0fd86e3722"
	const otherKeyID = "e1f63e4c-9f17-4f49-9c94-9b9f80352da7"
	for _, mode := range []string{"foreign-reference", "sharing-changed", "unrelated-group", "missing-references", "owned-group"} {
		t.Run(mode, func(t *testing.T) {
			groupReads, deletes := 0, 0
			groupDeleted, keyDeleted := false, false
			// The canonical SSHKey DTO has no siteAssociations or group IDs.
			key := map[string]any{"id": keyID, "name": "workshop-" + site + "-course-key", "tenantId": "test-tenant"}
			group := func() map[string]any {
				id := otherKeyID
				if mode == "foreign-reference" || mode == "owned-group" || (mode == "sharing-changed" && groupReads > 1) {
					id = keyID
				}
				name, groupSite := "another-workshop-group", "8911ba4f-ec0b-4226-8451-7da120594757"
				if mode == "owned-group" {
					name, groupSite = "workshop-"+site+"-course-group", site
				}
				row := map[string]any{"id": groupID, "name": name, "sshKeys": []any{map[string]any{"id": id}}, "siteAssociations": []any{map[string]any{"site": map[string]any{"id": groupSite}}}}
				if mode == "missing-references" {
					delete(row, "sshKeys")
				}
				return row
			}
			s := &MachineFlowSession{req: LifecycleRequest{BaseURL: "http://nico.test", Organization: "test-org"}}
			s.client = NewLifecycleHTTPClient(handlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/site/"+site) {
					writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": site, "name": "course-site", "description": "DANTE simulator deployment: course"})
					return
				}
				if r.Method == http.MethodDelete {
					deletes++
					if strings.HasSuffix(r.URL.Path, "/sshkeygroup/"+groupID) {
						groupDeleted = true
					} else if strings.HasSuffix(r.URL.Path, "/sshkey/"+keyID) {
						if mode == "owned-group" && !groupDeleted {
							t.Error("key deleted before its owned group disappeared")
						}
						keyDeleted = true
					} else {
						t.Errorf("unexpected deletion %s", r.URL.Path)
					}
					writeLifecycleJSON(t, w, http.StatusAccepted, map[string]any{})
					return
				}
				if strings.HasSuffix(r.URL.Path, "/sshkey/"+keyID) {
					if keyDeleted {
						writeLifecycleJSON(t, w, http.StatusNotFound, map[string]any{})
					} else {
						writeLifecycleJSON(t, w, http.StatusOK, key)
					}
					return
				}
				if strings.HasSuffix(r.URL.Path, "/sshkeygroup/"+groupID) {
					if groupDeleted {
						writeLifecycleJSON(t, w, http.StatusNotFound, map[string]any{})
					} else {
						writeLifecycleJSON(t, w, http.StatusOK, group())
					}
					return
				}
				rows := []map[string]any{}
				if strings.HasSuffix(r.URL.Path, "/sshkeygroup") {
					groupReads++
					if !groupDeleted {
						rows = append(rows, group())
					}
				} else if strings.HasSuffix(r.URL.Path, "/sshkey") {
					rows = append(rows, key)
				}
				writeLifecycleJSON(t, w, http.StatusOK, rows)
			})), false)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, err := s.CleanupSimulatorWorkshop(ctx, site, "course-site", "course", nil)
			wantDeletes := 0
			if mode == "owned-group" {
				wantDeletes = 2
			} else if mode == "unrelated-group" {
				wantDeletes = 1
			}
			if (err == nil) != (wantDeletes > 0) || deletes != wantDeletes {
				t.Fatalf("cleanup error=%v, deletes=%d; want successful=%v, deletes=%d", err, deletes, wantDeletes > 0, wantDeletes)
			}
			if mode == "sharing-changed" && groupReads != 2 {
				t.Fatal("key sharing was not re-read immediately before deletion")
			}
		})
	}
}

func TestWorkshopCleanupExpectedInventoryBeforeRetirement(t *testing.T) {
	const site = "972950b5-7706-4a78-9884-600f77c3f942"
	const resource = "19715ead-8826-434b-b0a2-18d53978ccd0"
	for _, foreignKind := range []string{"", "expected-machine", "expected-switch", "expected-power-shelf"} {
		t.Run(fmt.Sprintf("foreign=%s", foreignKind), func(t *testing.T) {
			inspectedKinds := []string{"allocation", "expected-machine", "expected-switch", "expected-power-shelf", "expected-rack"}
			order := []string{"allocation", "expected-machine", "expected-rack"}
			deletes := []string{}
			gone := map[string]bool{}
			s := &MachineFlowSession{req: LifecycleRequest{BaseURL: "http://nico.test", Organization: "test-org"}}
			s.client = NewLifecycleHTTPClient(handlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/site/"+site) {
					if r.Method != http.MethodGet {
						t.Fatal("cleanup retired Site before verifying Expected declarations")
					}
					writeLifecycleJSON(t, w, http.StatusOK, map[string]any{"id": site, "name": "course-site", "description": "DANTE simulator deployment: course"})
					return
				}
				for _, kind := range inspectedKinds {
					if !strings.Contains(r.URL.Path, "/"+kind) {
						continue
					}
					owner := site
					if kind == foreignKind {
						owner = "8911ba4f-ec0b-4226-8451-7da120594757"
					}
					row := map[string]any{"id": resource, "siteId": owner}
					if strings.HasSuffix(r.URL.Path, "/"+resource) {
						if r.Method == http.MethodDelete {
							// Native Core refuses these declarations while discovered
							// components reference them. Site cascade removes the REST
							// rows without issuing the conflicting Core RPC.
							if kind == "expected-switch" || kind == "expected-power-shelf" {
								writeLifecycleJSON(t, w, http.StatusInternalServerError, map[string]any{"message": "discovered component still references expected BMC MAC"})
								return
							}
							if len(deletes) > 0 && !gone[deletes[len(deletes)-1]] {
								t.Fatal("cleanup advanced before observing the previous deletion")
							}
							deletes = append(deletes, kind)
							w.WriteHeader(http.StatusNoContent)
							return
						}
						if slices.Contains(deletes, kind) {
							gone[kind] = true
							writeLifecycleJSON(t, w, http.StatusNotFound, map[string]any{})
						} else {
							writeLifecycleJSON(t, w, http.StatusOK, row)
						}
						return
					}
					if r.URL.Query().Get("siteId") != site {
						t.Error("Expected inventory listing did not scope to owned Site")
					}
					writeLifecycleJSON(t, w, http.StatusOK, []map[string]any{row})
					return
				}
				writeLifecycleJSON(t, w, http.StatusOK, []map[string]any{})
			})), false)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, err := s.CleanupSimulatorWorkshop(ctx, site, "course-site", "course", nil)
			if foreignKind != "" {
				if err == nil || len(deletes) != 0 {
					t.Fatalf("foreign Expected declaration did not prevent all writes: err=%v deletes=%v", err, deletes)
				}
				return
			}
			if err != nil || !slices.Equal(deletes, order) || len(gone) != len(order) {
				t.Fatalf("cleanup did not observe all ordered deletions: err=%v deletes=%v gone=%v", err, deletes, gone)
			}
		})
	}
}
