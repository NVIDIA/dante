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
	enabled, disabled := true, false
	for _, test := range []struct {
		name            string
		developmentAuth *bool
		configured      string
		want            string
	}{
		{"managed development issuer", &enabled, "", net.JoinHostPort(host, portText)},
		{"development override", &enabled, "keycloak.nico-rest:8082", "keycloak.nico-rest:8082"},
		{"disabled development auth matches REST external issuer", &disabled, "", "keycloak.nico-rest:8082"},
		{"unset development auth matches REST external issuer", nil, "", "keycloak.nico-rest:8082"},
		{"service issuer override", &disabled, "auth.example:8082", "auth.example:8082"},
	} {
		t.Run(test.name, func(t *testing.T) {
			stage := stage{}
			stage.conf.APITokenHost = test.configured
			stage.workflowConf.Global.Visualizer.NICoUI.DevelopmentAuth.Enabled = test.developmentAuth
			// Leave LocalHost unset to exercise normalization of the tunnel.
			stage.workflowConf.Global.Visualizer.KeycloakProxy = tasks.VisualizerHTTPProxyConfig{LocalPort: port}
			client := stage.machineFlowHTTPClient(false, time.Second)
			defer client.CloseIdleConnections()
			response, err := client.Post(server.URL+"/realms/nico/protocol/openid-connect/token", "application/x-www-form-urlencoded", strings.NewReader("grant_type=client_credentials"))
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if string(body) != test.want {
				t.Fatalf("Host = %q, want %q", body, test.want)
			}
		})
	}
}

func TestExplicitTokenEndpointHostIsPreserved(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Host)
	}))
	defer server.Close()
	enabled := true
	stage := stage{}
	stage.workflowConf.Global.Visualizer.NICoUI.DevelopmentAuth.Enabled = &enabled
	stage.conf.APITokenHost = "different-issuer.example:8082"
	client := stage.machineFlowHTTPClient(false, time.Second)
	defer client.CloseIdleConnections()
	response, err := client.Post(server.URL+"/realms/nico/protocol/openid-connect/token", "application/x-www-form-urlencoded", strings.NewReader("grant_type=client_credentials"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != strings.TrimPrefix(server.URL, "http://") {
		t.Fatalf("explicit endpoint Host was rewritten: %q", body)
	}
}
