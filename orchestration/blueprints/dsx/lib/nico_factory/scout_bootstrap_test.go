// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func savedScout(label, role, id string, generation float64) map[string]any {
	return map[string]any{"equipment": label, "role": role, "machine_id": id, "deployment_generation": generation, "session_stage": "succeeded", "credential_state": "valid", "action_state": "idle"}
}

func TestScoutBootstrapRefusesUnsafeRecoveryBeforeWrites(t *testing.T) {
	for _, scenario := range []string{"valid", "in-flight", "mixed-generations", "duplicate-machine", "unknown", "foreign-config"} {
		t.Run(scenario, func(t *testing.T) {
			r, _, _ := prepared(t)
			k := newCluster()
			seedScoutRuntime(k, r)
			p := plan{Fingerprint: "owned-fleet"}
			marker := map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(r, r.Name+"-enrollment", r.Namespace), "data": map[string]any{"fingerprint": p.Fingerprint, "phase": "submitting"}}
			k.objects[objectKey(r.Namespace, "configmap", r.Name+"-enrollment")] = marker
			host, dpu := savedScout("host", "scout", "host-id", 1), savedScout("dpu", "dpu", "dpu-id", 1)
			switch scenario {
			case "in-flight":
				host["action_state"] = "in_flight"
			case "mixed-generations":
				dpu["deployment_generation"] = float64(2)
			case "duplicate-machine":
				dpu["machine_id"] = "host-id"
			case "unknown":
				host["action_state"] = "unknown"
			case "foreign-config":
				k.objects[objectKey(r.Namespace, "configmap", r.Name+"-scout-config")] = map[string]any{"metadata": map[string]any{"labels": map[string]any{ownerKey: "another-fleet"}}}
			}
			_, err := (Client{Kube: k}).prepareScoutBootstrap(context.Background(), r, p, []byte(`{"equipment":[]}`), copyObject(marker), []any{host, dpu}, map[string]string{"host": "scout", "dpu": "dpu"})
			if scenario == "valid" {
				if err != nil || k.writes == 0 {
					t.Fatalf("valid legacy recovery failed: error=%v writes=%d", err, k.writes)
				}
				return
			}
			if err == nil || k.writes != 0 {
				t.Fatalf("unsafe recovery was not rejected before writes: error=%v writes=%d", err, k.writes)
			}
		})
	}
}

func TestScoutUnsupportedRecordsNeverAuthorizeFreshAdmission(t *testing.T) {
	r, _, _ := prepared(t)
	k := newCluster()
	requests := 0
	c := Client{Kube: k, HTTP: &http.Client{Transport: scoutTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Method != http.MethodGet || req.URL.Path != "/api/v1/forge-agent/status" {
			t.Fatalf("unsupported records caused an unexpected request: %s %s", req.Method, req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":{"sessions":[],"unsupported_sessions":[{"equipment":"host-1"}]}}`))}, nil
	})}}
	p := plan{Fingerprint: "owned", Devices: []device{{Label: "host-1", Serial: "serial-1", HostMAC: "02:00:00:00:00:01", HostIP: "198.19.0.2"}}}
	if _, err := c.scout(context.Background(), r, p); err == nil || requests != 1 || k.writes != 0 {
		t.Fatalf("unsupported record admitted: error=%v requests=%d writes=%d", err, requests, k.writes)
	}
}

func TestScoutRestoreMustMatchActiveGeneration(t *testing.T) {
	c := Client{HTTP: &http.Client{Transport: scoutTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatal("generation observation attempted a write")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":{"loaded":true,"inventory":{"deployment_generation":2}}}`))}, nil
	})}}
	if err := c.verifyScoutGeneration(context.Background(), "http://scout", []any{savedScout("host", "scout", "host-id", 1)}); err == nil {
		t.Fatal("a new active generation was accepted for older saved sessions")
	}
}

func TestScoutStartupRejectsChangedCAWithoutRuntimeWrites(t *testing.T) {
	r, _, _ := prepared(t)
	k := newCluster()
	seedScoutRuntime(k, r)
	p := plan{Fingerprint: "owned-fleet"}
	c := Client{Kube: k}
	if _, err := c.prepareScoutBootstrap(context.Background(), r, p, []byte(`{"equipment":[]}`), nil, nil, map[string]string{"host": "scout"}); err != nil {
		t.Fatal(err)
	}
	writes := k.writes
	obj(k.objects[objectKey(r.Namespace, "secret", r.CoreCASecret)]["data"])["ca.crt"] = "Y2hhbmdlZC1jYQ=="
	dep, config := runtimeObjects(r)
	if err := c.install(context.Background(), r, p, dep, config); err == nil || k.writes != writes {
		t.Fatalf("changed CA caused a runtime write: error=%v writes=%d", err, k.writes-writes)
	}
}
