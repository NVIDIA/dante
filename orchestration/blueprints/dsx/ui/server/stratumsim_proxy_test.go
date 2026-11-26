// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	simvisualizer "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/visualizer"

	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestNormalizeStratumSIMProxyConfigAppliesPrivateDefaults(t *testing.T) {
	conf := NormalizeStratumSIMProxyConfig(tasks.VisualizerHTTPProxyConfig{})

	assert.Assert(t, conf.Enabled != nil)
	assert.Equal(t, *conf.Enabled, false)
	assert.Equal(t, conf.Path, "/proxy/stratumsim/")
	assert.Equal(t, conf.LocalHost, "127.0.0.1")
	assert.Equal(t, conf.LocalPort, 18089)
}

func TestStratumSIMProxyURLPointsToSwagger(t *testing.T) {
	conf := tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
		Host: "0.0.0.0", Port: 8888,
	}}}

	assert.Equal(t, StratumSIMProxyURL(conf), "http://127.0.0.1:8888/proxy/stratumsim/docs/")
}

func TestStratumSIMProxyPreservesAPIPathsAndRewritesSwaggerAssets(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/v1/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
		case "/docs/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<link href="/docs/style.css"><script src="/docs/app.js"></script><script>url: '/api-docs/openapi.json'; oauth2RedirectUrl: window.location.origin + '/docs/oauth2-redirect'</script>`))
		case "/docs/swagger-initializer.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = w.Write([]byte(`SwaggerUIBundle({"url": "/api-docs/openapi.json"})`))
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(upstream.Close)
	host, port := testServerHostPort(t, upstream.URL)
	handler := &httpEndpointProxyHandler{
		conf: tasks.VisualizerHTTPProxyConfig{
			Path: "/proxy/stratumsim/", LocalHost: host, LocalPort: port,
		},
		serviceName: "StratumSIM API", modifyResponse: simvisualizer.RewriteResponse,
	}

	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/proxy/stratumsim/api/v1/health", nil))
	assert.Equal(t, health.Code, http.StatusOK)
	assert.Equal(t, health.Body.String(), `{"status":"healthy"}`)

	docs := httptest.NewRecorder()
	handler.ServeHTTP(docs, httptest.NewRequest(http.MethodGet, "/proxy/stratumsim/docs/", nil))
	assert.Equal(t, docs.Code, http.StatusOK)
	assert.Assert(t, strings.Contains(docs.Body.String(), `href="/proxy/stratumsim/docs/style.css"`))
	assert.Assert(t, strings.Contains(docs.Body.String(), `src="/proxy/stratumsim/docs/app.js"`))
	assert.Assert(t, strings.Contains(docs.Body.String(), `url: '/proxy/stratumsim/api-docs/openapi.json'`))
	assert.Assert(t, strings.Contains(docs.Body.String(), `window.location.origin + '/proxy/stratumsim/docs/oauth2-redirect'`))

	initializer := httptest.NewRecorder()
	handler.ServeHTTP(initializer, httptest.NewRequest(http.MethodGet, "/proxy/stratumsim/docs/swagger-initializer.js", nil))
	assert.Equal(t, initializer.Code, http.StatusOK)
	assert.Assert(t, strings.Contains(initializer.Body.String(), `"url": "/proxy/stratumsim/api-docs/openapi.json"`))
}

func TestVisualizerRejectsDuplicateEnabledHTTPProxyPorts(t *testing.T) {
	enabled := true
	_, err := NewServer(Config{
		OpenAPIProxy:    tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalPort: 18089},
		StratumSIMProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalPort: 18089},
	})

	assert.ErrorContains(t, err, "enabled proxy ports must be distinct")
}

func TestStratumSIMValidationLeavesOtherWorkflowsUnchanged(t *testing.T) {
	enabled := true
	assert.NilError(t, validateDsxEndpoints(Config{
		OpenAPIProxy:  tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalPort: 18089},
		NICoRESTProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalPort: 18089},
	}))
}

func TestVisualizerRejectsNonLoopbackStratumSIMUpstream(t *testing.T) {
	enabled := true
	_, err := NewServer(Config{
		StratumSIMProxy: tasks.VisualizerHTTPProxyConfig{
			Enabled: &enabled, LocalHost: "stratumsim.example", LocalPort: 18089,
		},
	})

	assert.ErrorContains(t, err, "local host must be 127.0.0.1")
}

func testServerHostPort(t *testing.T, rawURL string) (string, int) {
	t.Helper()
	u, err := http.NewRequest(http.MethodGet, rawURL, nil)
	assert.NilError(t, err)
	host := u.URL.Hostname()
	port, err := strconv.Atoi(u.URL.Port())
	assert.NilError(t, err)
	return host, port
}
