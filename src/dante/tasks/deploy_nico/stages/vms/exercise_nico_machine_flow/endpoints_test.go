// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/tasks"
)

func TestForwardedTokenIssuerHost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Host)
	}))
	defer server.Close()
	host, portText, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ configured, want string }{
		{"", nicoKeycloakServiceHost},
		{"keycloak.nico-rest:8082", "keycloak.nico-rest:8082"},
	} {
		client := machineFlowHTTPClient(tasks.VisualizerHTTPProxyConfig{}, tasks.VisualizerHTTPProxyConfig{LocalHost: host, LocalPort: port}, test.configured, false, time.Second)
		response, err := client.Get(server.URL + "/realms/nico/protocol/openid-connect/token")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != test.want {
			t.Fatalf("Host = %q, want %q", body, test.want)
		}
		client.CloseIdleConnections()
	}
}
