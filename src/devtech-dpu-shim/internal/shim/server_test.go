// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package shim

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNVUEReportsSimulatedFabricPeersEstablished(t *testing.T) {
	config := Config{NVUEUsername: "carbide", NVUEPassword: "test-password"}
	service := &Service{
		Config: config,
		Logger: log.New(io.Discard, "", 0),
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString(
		[]byte(config.NVUEUsername+":"+config.NVUEPassword),
	)
	for _, target := range []string{
		"/nvue_v1/vrf/default/router/bgp/neighbor",
		"/nvue_v1/vrf/default/router/bgp/neighbor?include=%2F*%2Fstate",
	} {
		t.Run(target, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, target, nil)
			request.Header.Set("Authorization", authorization)
			response := httptest.NewRecorder()
			service.Handler().ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
			}
			var peers map[string]struct {
				State string `json:"state"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &peers); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"p0_if", "p1_if"} {
				if peers[name].State != "established" {
					t.Fatalf("%s state = %q, want established", name, peers[name].State)
				}
			}
		})
	}
}

func TestNVUEReportsPendingRevisionDiff(t *testing.T) {
	config := Config{NVUEUsername: "carbide", NVUEPassword: "test-password"}
	service := &Service{
		Config:  config,
		Logger:  log.New(io.Discard, "", 0),
		pending: map[string]any{"interface": map[string]any{"swp0": map[string]any{}}},
	}
	request := httptest.NewRequest(http.MethodGet, "/nvue_v1/?filled=false&rev=1&diff=applied", nil)
	request.SetBasicAuth(config.NVUEUsername, config.NVUEPassword)
	response := httptest.NewRecorder()
	service.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	var diff map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &diff); err != nil {
		t.Fatal(err)
	}
	if _, ok := diff["interface"]; !ok {
		t.Fatalf("diff = %#v, want pending interface configuration", diff)
	}
}
