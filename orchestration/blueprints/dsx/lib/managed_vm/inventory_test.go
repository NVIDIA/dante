// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package managed_vm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeInventoryIncludesNonLauncherAndStoppedVMsWithoutSecrets(t *testing.T) {
	items, err := decodeVirtualMachines([]byte(`{"machines":[
 {"id":"old","name":"nico-local-host-2","state":"stopped","stack":"nico-local","smbios_serial":"serial-2","cpus":4,"memory_mib":16384,"env":{"PASSWORD":"private-secret"},"disk_path":"/private/disk"},
 {"id":"new","name":"nico-local-host-4","state":"running","stack":"nico-managed-4"},
 {"id":"helper","name":"nico-local-dpu-bmc-2","state":"running"},
 {"id":"other","name":"custom-guest","state":"running"}]}`))
	if err != nil || len(items) != 4 {
		t.Fatalf("%+v %v", items, err)
	}
	b, _ := json.Marshal(items)
	if strings.Contains(string(b), "private") || strings.Contains(string(b), "PASSWORD") {
		t.Fatal("runtime secrets leaked")
	}
	roles := map[string]string{}
	for _, m := range items {
		roles[m.Name] = m.Role
		if m.ID == "old" && (m.State != "stopped" || m.MemoryMiB != 16384) {
			t.Fatal(m)
		}
	}
	if roles["nico-local-host-2"] != "host" || roles["nico-local-dpu-bmc-2"] != "dpu-bmc" || roles["custom-guest"] != "vm" {
		t.Fatal(roles)
	}
	for _, input := range []string{`{}`, `{"machines":null}`, `{"machines":[{"id":"x","name":"a"},{"id":"x","name":"b"}]}`} {
		if _, err := decodeVirtualMachines([]byte(input)); err == nil {
			t.Fatal("accepted invalid inventory", input)
		}
	}
}

func TestDPFTopologyRoles(t *testing.T) {
	for _, role := range []string{"host", "dpu", "host-bmc", "dpu-bmc"} {
		items, err := decodeVirtualMachines([]byte(`{"machines":[{"id":"native","name":"nico-local-dpf-` + role + `-1","state":"running"}]}`))
		if err != nil || len(items) != 1 || items[0].Role != role {
			t.Fatalf("role %s: %+v %v", role, items, err)
		}
	}
}

func TestNICoInventoryPaginatesAndRejectsWrongScope(t *testing.T) {
	for _, invalid := range []string{"", "site", "duplicate", "failure"} {
		t.Run(invalid, func(t *testing.T) {
			calls := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != "GET" || r.URL.Query().Get("siteId") != "site-a" {
					t.Error("wrong request", r.URL)
				}
				page := r.URL.Query().Get("pageNumber")
				if page == "1" {
					w.Header().Set("X-Pagination", `{"total":2,"pageNumber":1,"pageSize":1}`)
					_, _ = w.Write([]byte(`[{"id":"a","siteId":"site-a","serialNumber":"s1"}]`))
					return
				}
				if invalid == "failure" {
					w.WriteHeader(503)
					return
				}
				id, site := "b", "site-a"
				if invalid == "site" {
					site = "site-b"
				}
				if invalid == "duplicate" {
					id = "a"
				}
				w.Header().Set("X-Pagination", `{"total":2,"pageNumber":2,"pageSize":1}`)
				_ = json.NewEncoder(w).Encode([]nicoInventoryMachine{{ID: id, SiteID: site, SerialNumber: "s2"}})
			}))
			defer s.Close()
			items, err := readNICoInventory(context.Background(), s.URL, "site-a")
			if calls != 2 || (invalid == "" && (err != nil || len(items) != 2)) || (invalid != "" && err == nil) {
				t.Fatalf("calls=%d items=%v err=%v", calls, items, err)
			}
		})
	}
}

func TestNICoFailureDoesNotHideRuntimeInventory(t *testing.T) {
	dir := t.TempDir()
	_ = os.Mkdir(filepath.Join(dir, "bin"), 0700)
	// This stand-in exercises the actual runtime-provider invocation and its scope.
	script := `#!/bin/sh
test "$2" = "` + filepath.Join(dir, "state") + `" || exit 2
test "$3 $4 $5" = "ps --format json" || exit 2
printf '%s' '{"machines":[{"id":"host-id","name":"nico-local-host-2","state":"running","smbios_serial":"serial"}]}'
`
	_ = os.WriteFile(filepath.Join(dir, "bin", "vm"), []byte(script), 0700)
	profile := filepath.Join(dir, "expected.json")
	_ = os.WriteFile(profile, []byte(`{"siteId":"site-a","bmcPassword":"do-not-publish"}`), 0600)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer s.Close()
	result, err := ReadInventory(context.Background(), Config{WorkingDirectory: dir, RuntimeDirectory: dir, ExpectedMachineFile: profile, RESTURL: s.URL})
	if err != nil || len(result.Machines) != 1 || result.NICoError == "" {
		t.Fatalf("%+v %v", result, err)
	}
}
