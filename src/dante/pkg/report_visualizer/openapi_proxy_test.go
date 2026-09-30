// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

type staticBearerTokenProvider string

func (p staticBearerTokenProvider) Token(context.Context) (string, error) { return string(p), nil }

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
	assert.Equal(t, conf.RemotePort, 8091)
}

func TestNormalizeKeycloakProxyConfigPreservesDistinctRemotePort(t *testing.T) {
	conf := NormalizeKeycloakProxyConfig(tasks.VisualizerHTTPProxyConfig{LocalPort: 18082, RemotePort: 18083})

	assert.Equal(t, conf.LocalPort, 18082)
	assert.Equal(t, conf.RemotePort, 18083)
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
	assert.Equal(t, NICoRESTMetadataURL(conf), "http://127.0.0.1:8888/proxy/nico-rest/v2/org/test-org/nico/metadata")
	assert.Equal(t, TemporalProxyURL(conf), "http://127.0.0.1:8888/proxy/nico-temporal/")
	assert.Equal(t, KeycloakProxyURL(conf), "http://127.0.0.1:8888/proxy/nico-keycloak/")
}

func TestNICoKubernetesProxyIsReadOnlyAndPathRestricted(t *testing.T) {
	handler := &httpEndpointProxyHandler{
		conf:        tasks.VisualizerHTTPProxyConfig{Path: "/proxy/nico-k8s/", LocalHost: "127.0.0.1", LocalPort: 1},
		serviceName: "NICo Kubernetes status", readOnly: true,
		allowedPaths: map[string]struct{}{"/api/v1/pods": {}},
	}

	mutation := httptest.NewRequest(http.MethodDelete, "/proxy/nico-k8s/api/v1/pods/example", nil)
	mutationResponse := httptest.NewRecorder()
	handler.ServeHTTP(mutationResponse, mutation)
	assert.Equal(t, mutationResponse.Code, http.StatusMethodNotAllowed)

	secret := httptest.NewRequest(http.MethodGet, "/proxy/nico-k8s/api/v1/secrets", nil)
	secretResponse := httptest.NewRecorder()
	handler.ServeHTTP(secretResponse, secret)
	assert.Equal(t, secretResponse.Code, http.StatusForbidden)
}

func TestNICoRESTProxyOverridesBrowserAuthorizationWithDevelopmentToken(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.Header.Get("Authorization"), "Bearer dante-development-token")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	host, port := testServerHostPort(t, upstream.URL)
	handler := &httpEndpointProxyHandler{
		conf: tasks.VisualizerHTTPProxyConfig{
			Path: "/proxy/nico-rest/", LocalHost: host, LocalPort: port,
		},
		serviceName: "NICo REST API", bearerTokens: staticBearerTokenProvider("dante-development-token"),
	}
	req := httptest.NewRequest(http.MethodGet, "/proxy/nico-rest/v2/org/test-org/nico/subnet", nil)
	req.Header.Set("Authorization", "Bearer browser-supplied-token")
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusOK)
}

func TestNICoEndpointProxyKeepsUpstreamRedirectUnderVisualizerPath(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Location", upstreamURL(req)+"/admin/")
		w.Header().Set("Set-Cookie", "session=abc; Path=/; HttpOnly")
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(upstream.Close)
	host, port := testServerHostPort(t, upstream.URL)
	handler := &httpEndpointProxyHandler{
		conf: tasks.VisualizerHTTPProxyConfig{
			Path: "/proxy/nico-keycloak/", LocalHost: host, LocalPort: port,
		},
		serviceName: "NICo Keycloak",
	}
	req := httptest.NewRequest(http.MethodGet, "/proxy/nico-keycloak/", nil)
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusFound)
	assert.Equal(t, resp.Header().Get("Location"), "/proxy/nico-keycloak/admin/")
	assert.Equal(t, resp.Header().Get("Set-Cookie"), "session=abc; Path=/proxy/nico-keycloak; HttpOnly")
}

func upstreamURL(req *http.Request) string {
	return "http://" + req.Host
}
