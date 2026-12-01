// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMirageReadinessTracksEachProcess(t *testing.T) {
	children, err := (mirageConfig{Proxy: []string{"proxy", "--config", "routes.json"}, HostScout: []string{"--workers", "2"}, DPUAgent: []string{"--listen", ":8093"}}).components()
	if err != nil {
		t.Fatal(err)
	}
	for i := range children {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" {
				http.NotFound(w, r)
				return
			}
			if i == 2 {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
		}))
		defer server.Close()
		_, port, err := net.SplitHostPort(server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		children[i].port = port
	}
	out := httptest.NewRecorder()
	componentReadiness(children).ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	var states map[string]bool
	if err := json.Unmarshal(out.Body.Bytes(), &states); err != nil {
		t.Fatal(err)
	}
	if out.Code != http.StatusServiceUnavailable || len(states) != 3 || !states["proxy"] || !states["host-scout"] || states["dpu-agent"] {
		t.Fatalf("unexpected aggregate status %d %v", out.Code, states)
	}
}
