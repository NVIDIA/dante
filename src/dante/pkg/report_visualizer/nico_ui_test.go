// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func boolPointer(value bool) *bool { return &value }

func TestNICoUIIsServedDirectlyByVisualizer(t *testing.T) {
	server, err := NewServer(Config{
		NICoUI: tasks.VisualizerNICoUIConfig{
			Enabled: boolPointer(true), DataMode: "live", Organization: "demo-org",
			KubernetesStatus: boolPointer(false),
		},
		NICoRESTProxy: tasks.VisualizerHTTPProxyConfig{Enabled: boolPointer(true)},
	})
	assert.NilError(t, err)

	page := httptest.NewRecorder()
	server.server.Handler.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/nico-ui/", nil))
	assert.Equal(t, page.Code, http.StatusOK)
	assert.Equal(t, page.Header().Get("Cache-Control"), "no-store")
	assert.Assert(t, strings.Contains(page.Body.String(), "NICo Control Plane"))

	config := httptest.NewRecorder()
	server.server.Handler.ServeHTTP(config, httptest.NewRequest(http.MethodGet, "/nico-ui/config.js", nil))
	assert.Equal(t, config.Code, http.StatusOK)
	assert.Equal(t, config.Header().Get("Cache-Control"), "no-store")
	assert.Assert(t, strings.Contains(config.Body.String(), `"dataMode":"live"`))
	assert.Assert(t, strings.Contains(config.Body.String(), `"organization":"demo-org"`))
	assert.Assert(t, strings.Contains(config.Body.String(), `"developmentAuthEnabled":false`))
}

func TestNICoUIDevelopmentAuthRequiresKeycloakProxy(t *testing.T) {
	_, err := NewServer(Config{
		NICoUI: tasks.VisualizerNICoUIConfig{
			Enabled: boolPointer(true), DataMode: "live", KubernetesStatus: boolPointer(false),
			DevelopmentAuth: tasks.VisualizerNICoDevelopmentAuthConfig{Enabled: boolPointer(true)},
		},
		NICoRESTProxy: tasks.VisualizerHTTPProxyConfig{Enabled: boolPointer(true)},
	})
	assert.ErrorContains(t, err, "Keycloak proxy")
}

func TestNICoUIRequiresConfiguredLiveBackends(t *testing.T) {
	_, err := NewServer(Config{NICoUI: tasks.VisualizerNICoUIConfig{
		Enabled: boolPointer(true), DataMode: "live", KubernetesStatus: boolPointer(false),
	}})
	assert.ErrorContains(t, err, "NICo REST proxy")

	_, err = NewServer(Config{
		NICoUI: tasks.VisualizerNICoUIConfig{
			Enabled: boolPointer(true), DataMode: "live", KubernetesStatus: boolPointer(true),
		},
		NICoRESTProxy: tasks.VisualizerHTTPProxyConfig{Enabled: boolPointer(true)},
	})
	assert.ErrorContains(t, err, "Kubernetes proxy")
}

func TestNICoUIRejectsInvalidStaticConfiguration(t *testing.T) {
	_, err := NewServer(Config{NICoUI: tasks.VisualizerNICoUIConfig{
		Enabled: boolPointer(true), DataMode: "database", KubernetesStatus: boolPointer(false),
	}})
	assert.ErrorContains(t, err, "data mode")

	_, err = NewServer(Config{NICoUI: tasks.VisualizerNICoUIConfig{
		Enabled: boolPointer(true), Path: "/proxy/nico-ui/", DataMode: "mock", KubernetesStatus: boolPointer(false),
	}})
	assert.ErrorContains(t, err, "non-proxy path")
}

func TestNICoUIURLUsesVisualizerEndpoint(t *testing.T) {
	conf := tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
		Host: "0.0.0.0", Port: 8888,
		NICoUI: tasks.VisualizerNICoUIConfig{Path: "/nico-ui/"},
	}}}
	assert.Equal(t, NICoUIURL(conf), "http://127.0.0.1:8888/nico-ui/")
}
