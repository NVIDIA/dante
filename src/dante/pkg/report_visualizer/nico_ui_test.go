// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	assert.Assert(t, strings.Contains(page.Body.String(), "NVIDIA DSX"))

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
			DevelopmentAuth: tasks.VisualizerNICoDevelopmentAuthConfig{Enabled: boolPointer(true), ClientSecret: "synthetic-explicit-test-secret"},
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

func TestNICoUIExposesSSHAccessProfile(t *testing.T) {
	conf := NormalizeNICoUIConfig(tasks.VisualizerNICoUIConfig{
		SSHAccess: map[string]tasks.VisualizerNICoSSHAccess{
			"site-a": {Host: "operator@bastion.example.com", VMCommand: "/opt/demo/vm"},
		},
	})
	assert.NilError(t, validateNICoUIConfig(conf))
	response := httptest.NewRecorder()
	nicoUIConfigHandler(conf).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/nico-ui/config.js", nil))
	assert.Assert(t, strings.Contains(response.Body.String(), `"sshAccess":{"site-a":{"host":"operator@bastion.example.com","vmCommand":"/opt/demo/vm"}}`))
	for _, invalid := range []tasks.VisualizerNICoSSHAccess{
		{},
		{Host: "-oProxyCommand=bad"},
		{Host: "operator@host with spaces"},
		{Host: "operator@host", VMCommand: "vm\nsecond-command"},
	} {
		conf.SSHAccess["site-a"] = invalid
		assert.ErrorContains(t, validateNICoUIConfig(conf), "SSH access requires")
	}
}
func TestPreparedMachineRequiresDevelopmentAuth(t *testing.T) {
	conf := NormalizeNICoUIConfig(tasks.VisualizerNICoUIConfig{PreparedMachineFile: "/private/machine.json"})
	assert.ErrorContains(t, validateNICoUIConfig(conf), "development auth")
	conf.DevelopmentAuth.Enabled = boolPointer(true)
	assert.NilError(t, validateNICoUIConfig(conf))
	conf.DataMode = "mock"
	assert.ErrorContains(t, validateNICoUIConfig(conf), "live mode")
}

func TestPreparedMachineIsLoadedOnDemandAndExcludedFromConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prepared.json")
	conf := NormalizeNICoUIConfig(tasks.VisualizerNICoUIConfig{
		Path: "/custom-ui/", PreparedMachineFile: path,
		DevelopmentAuth: tasks.VisualizerNICoDevelopmentAuthConfig{Enabled: boolPointer(true)},
	})
	mux := http.NewServeMux()
	registerNICoUIHandlers(mux, conf)
	config := httptest.NewRecorder()
	mux.ServeHTTP(config, httptest.NewRequest(http.MethodGet, "/custom-ui/config.js", nil))
	assert.Assert(t, strings.Contains(config.Body.String(), `"preparedMachineURL":"/custom-ui/prepared-machine.json"`))
	assert.Assert(t, !strings.Contains(config.Body.String(), path))
	for _, serial := range []string{"FIRST", "UPDATED"} {
		body := `{"chassisSerialNumber":"` + serial + `","defaultBmcPassword":"private-draft-secret"}`
		assert.NilError(t, os.WriteFile(path, []byte(body), 0600))
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/custom-ui/prepared-machine.json", nil))
		assert.Equal(t, response.Code, http.StatusOK)
		assert.Equal(t, response.Header().Get("Cache-Control"), "no-store")
		assert.Equal(t, response.Header().Get("Content-Type"), "application/json")
		assert.Equal(t, response.Body.String(), body)
		assert.Assert(t, !strings.Contains(config.Body.String(), "private-draft-secret"))
	}
}

func TestPreparedMachineFailuresDoNotExposeFileContents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.json")
	handler := nicoUIPreparedMachineHandler(path)
	for _, body := range []string{"missing", `{"secret":"private-draft-secret",`, `[]`, `null`, strings.Repeat("x", 65537)} {
		if body != "missing" {
			assert.NilError(t, os.WriteFile(path, []byte(body), 0600))
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/prepared-machine.json", nil))
		assert.Equal(t, response.Code, http.StatusServiceUnavailable)
		assert.Equal(t, response.Header().Get("Cache-Control"), "no-store")
		assert.Assert(t, !strings.Contains(response.Body.String(), "private-draft-secret"))
		assert.Assert(t, !strings.Contains(response.Body.String(), path))
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(method, "/prepared-machine.json", nil))
		assert.Equal(t, response.Code, http.StatusMethodNotAllowed)
	}
	request := httptest.NewRequest(http.MethodGet, "/prepared-machine.json", nil)
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	assert.Equal(t, response.Code, http.StatusForbidden)

	// Without configuration there is no preset route or advertised URL.
	mux := http.NewServeMux()
	conf := NormalizeNICoUIConfig(tasks.VisualizerNICoUIConfig{})
	registerNICoUIHandlers(mux, conf)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/nico-ui/prepared-machine.json", nil))
	assert.Equal(t, response.Code, http.StatusNotFound)
	config := httptest.NewRecorder()
	mux.ServeHTTP(config, httptest.NewRequest(http.MethodGet, "/nico-ui/config.js", nil))
	var decoded map[string]any
	assert.NilError(t, json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(config.Body.String(), "window.NICO_UI_CONFIG = Object.freeze("), ");\n")), &decoded))
	assert.Equal(t, decoded["preparedMachineURL"], "")
}
