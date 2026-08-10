// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestOpenAPIProxyURLUsesVisualizerEndpoint(t *testing.T) {
	conf := tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
		Host: "0.0.0.0", Port: 8888,
		OpenAPIProxy: tasks.VisualizerHTTPProxyConfig{Path: "/proxy/nico-openapi/"},
	}}}

	assert.Equal(t, OpenAPIProxyURL(conf), "http://127.0.0.1:8888/proxy/nico-openapi/")
}

func TestNormalizeOpenAPIProxyConfigAppliesPrivateDefaults(t *testing.T) {
	conf := NormalizeOpenAPIProxyConfig(tasks.VisualizerHTTPProxyConfig{})

	assert.Assert(t, conf.Enabled != nil)
	assert.Equal(t, *conf.Enabled, false)
	assert.Equal(t, conf.Path, "/proxy/nico-openapi/")
	assert.Equal(t, conf.LocalHost, "127.0.0.1")
	assert.Equal(t, conf.LocalPort, 8091)
}

func TestOpenAPIProxyRewritesToDANTEPrivateForward(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/spec.yaml")
		assert.Equal(t, req.URL.RawQuery, "download=1")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("openapi: 3.1.0"))
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	handler := &httpEndpointProxyHandler{
		conf: tasks.VisualizerHTTPProxyConfig{
			Path: "/proxy/nico-openapi/", LocalHost: host, LocalPort: port,
		},
		serviceName: "NICo OpenAPI",
	}
	req := httptest.NewRequest(http.MethodGet, "/proxy/nico-openapi/spec.yaml?download=1", nil)
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusOK)
	assert.Equal(t, resp.Body.String(), "openapi: 3.1.0")
}

func TestNICoEndpointProxyURLsUseDedicatedVisualizerPaths(t *testing.T) {
	conf := tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
		Host: "0.0.0.0", Port: 8888,
	}}}

	assert.Equal(t, NICoRESTProxyURL(conf), "http://127.0.0.1:8888/proxy/nico-rest/")
	assert.Equal(t, TemporalProxyURL(conf), "http://127.0.0.1:8888/proxy/nico-temporal/")
	assert.Equal(t, KeycloakProxyURL(conf), "http://127.0.0.1:8888/proxy/nico-keycloak/")
}
