// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simproxy

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type bootTransport func(*http.Request) (*http.Response, error)

func (f bootTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBootProjectionRequiresPowerAndDeviceReceipt(t *testing.T) {
	calls := 0
	ack := `{"task":"task-1","serial":"foreign","machine_id":"machine","started":"2026-11-28T12:00:00Z"}`
	b := &provisioningBMC{state: bmcEnrollment{Serial: "device", ImageTask: &modeledImageTask{ID: "task-1"}}, client: &http.Client{Transport: bootTransport(func(q *http.Request) (*http.Response, error) {
		if q.URL.String() != "http://127.0.0.1:8093/simulated-boot" {
			t.Fatal("unexpected boot endpoint")
		}
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(ack)), Header: http.Header{}}, nil
	})}}
	doc := map[string]any{"Id": "Bluefield", "PowerState": "Off"}
	if b.projectBoot(t.Context(), doc) || calls != 0 {
		t.Fatal("powered-off DPU booted")
	}
	doc["PowerState"] = "On"
	if b.projectBoot(t.Context(), doc) || doc["BootProgress"] != nil {
		t.Fatal("accepted foreign receipt")
	}
	ack = strings.Replace(ack, "foreign", "device", 1)
	if !b.projectBoot(t.Context(), doc) || doc["BootProgress"].(map[string]any)["OemLastState"] != "OsIsRunning" {
		t.Fatal("lost valid boot evidence")
	}
	if b.projectBoot(t.Context(), doc) || calls != 2 {
		t.Fatal("overwrote existing boot evidence")
	}
}
