// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/managed_vm"
)

func TestManagedVMCreationGuards(t *testing.T) {
	done := make(chan struct{})
	defer close(done)
	h := &managedVMHandler{config: managed_vm.Config{JobsDirectory: t.TempDir()}, token: "test-token", run: func(context.Context, managed_vm.Config, managed_vm.Job) { <-done }}
	request := func(body, origin, token string) int {
		r := httptest.NewRequest("POST", "http://dante.test/api/managed-vms", strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Dante-VM-Token", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	body := `{"name":"test-vm","cpus":4,"memoryMiB":16384,"registerExpectedMachine":true}`
	if got := request(body, "http://evil.test", "test-token"); got != 403 {
		t.Fatal(got)
	}
	if got := request(body, "https://dante.test", "test-token"); got != 403 {
		t.Fatal(got)
	}
	if got := request(body, "http://dante.test", "bad-token"); got != 403 {
		t.Fatal(got)
	}
	if got := request(`{"name":"../bad","cpus":4,"memoryMiB":16384}`, "http://dante.test", "test-token"); got != 400 {
		t.Fatal(got)
	}
	if got := request(body, "http://dante.test", "test-token"); got != 202 {
		t.Fatal(got)
	}
	if got := request(body, "http://dante.test", "test-token"); got != 409 {
		t.Fatal(got)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://dante.test/api/managed-vms", nil))
	var snapshot struct{ Jobs []managed_vm.Job }
	if err := json.Unmarshal(w.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Jobs) != 1 || !snapshot.Jobs[0].RegisterExpectedMachine {
		t.Fatal(snapshot)
	}
}

func TestManagedVMInventoryOnlyRejectsCreateAndResume(t *testing.T) {
	h := &managedVMHandler{config: managed_vm.Config{JobsDirectory: t.TempDir(), InventoryOnly: func() *bool { v := true; return &v }()}, token: "token", run: func(context.Context, managed_vm.Config, managed_vm.Job) { t.Error("unexpected VM mutation") }}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://dante.test/api/managed-vms", nil))
	var snapshot map[string]any
	if json.Unmarshal(w.Body.Bytes(), &snapshot) != nil || snapshot["creationEnabled"] != false || snapshot["enabled"] != true {
		t.Fatal(w.Body.String())
	}
	for _, query := range []string{"", "?retry=existing"} {
		r := httptest.NewRequest("POST", "http://dante.test/api/managed-vms"+query, strings.NewReader(`{"name":"test-vm","cpus":4,"memoryMiB":16384}`))
		r.Header.Set("Origin", "http://dante.test")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Dante-VM-Token", "token")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 405 || w.Header().Get("Allow") != "GET" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestManagedVMResumeDoesNotCreateAnotherJob(t *testing.T) {
	done := make(chan struct{})
	defer close(done)
	dir := t.TempDir()
	h := &managedVMHandler{config: managed_vm.Config{JobsDirectory: dir}, token: "token", run: func(context.Context, managed_vm.Config, managed_vm.Job) { <-done }}
	job := managed_vm.Job{Request: managed_vm.Request{Name: "resume-host", CPUs: 4, MemoryMiB: 16384, RegisterExpectedMachine: true}, ID: "existing", Status: "failed", HostName: "nico-local-host-4", Number: 4}
	if err := os.Mkdir(filepath.Join(dir, job.ID), 0700); err != nil {
		t.Fatal(err)
	}
	if err := managed_vm.Save(filepath.Join(dir, job.ID), job); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://dante.test/api/managed-vms?retry=existing", strings.NewReader(`{"name":"resume-host","cpus":4,"memoryMiB":16384,"registerExpectedMachine":true}`))
	r.Header.Set("Origin", "http://dante.test")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Dante-VM-Token", "token")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
	jobs := h.jobs()
	if len(jobs) != 1 || jobs[0].ID != "existing" || jobs[0].Number != 4 || jobs[0].Status != "running" {
		t.Fatal(jobs)
	}
}

func TestManagedVMResumeRejectsAmbiguousRegistration(t *testing.T) {
	dir := t.TempDir()
	h := &managedVMHandler{config: managed_vm.Config{JobsDirectory: dir}, token: "token"}
	job := managed_vm.Job{Request: managed_vm.Request{Name: "registered-host", CPUs: 4, MemoryMiB: 16384}, ID: "existing", Status: "failed", RegistrationAttempted: true}
	_ = os.Mkdir(filepath.Join(dir, job.ID), 0700)
	_ = managed_vm.Save(filepath.Join(dir, job.ID), job)
	r := httptest.NewRequest("POST", "http://dante.test/api/managed-vms?retry=existing", strings.NewReader(`{"name":"registered-host","cpus":4,"memoryMiB":16384}`))
	r.Header.Set("Origin", "http://dante.test")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Dante-VM-Token", "token")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
}
