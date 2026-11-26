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
	conf := NormalizeNICoUIConfig(tasks.VisualizerNICoUIConfig{PreparedMachineFile: "/private/machine.json", PreparedFilesRoot: "/private"})
	assert.ErrorContains(t, validateNICoUIConfig(conf), "development auth")
	conf.DevelopmentAuth.Enabled = boolPointer(true)
	assert.NilError(t, validateNICoUIConfig(conf))
	conf.DataMode = "mock"
	assert.ErrorContains(t, validateNICoUIConfig(conf), "live mode")
}

func TestPreparedMachineIsLoadedOnDemandAndExcludedFromConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prepared.json")
	conf := NormalizeNICoUIConfig(tasks.VisualizerNICoUIConfig{
		Path: "/custom-ui/", PreparedMachineFile: path, PreparedFilesRoot: filepath.Dir(path),
		DevelopmentAuth: tasks.VisualizerNICoDevelopmentAuthConfig{Enabled: boolPointer(true)},
	})
	mux := http.NewServeMux()
	registerNICoUIHandlers(mux, conf, "127.0.0.1")
	config := httptest.NewRecorder()
	mux.ServeHTTP(config, httptest.NewRequest(http.MethodGet, "/custom-ui/config.js", nil))
	assert.Assert(t, strings.Contains(config.Body.String(), `"preparedMachineURL":"/custom-ui/prepared-machine.json"`))
	assert.Assert(t, !strings.Contains(config.Body.String(), path))
	for _, serial := range []string{"FIRST", "UPDATED"} {
		body := `{"chassisSerialNumber":"` + serial + `","defaultBmcPassword":"private-draft-secret"}`
		assert.NilError(t, os.WriteFile(path, []byte(body), 0600))
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost/custom-ui/prepared-machine.json", nil))
		assert.Equal(t, response.Code, http.StatusOK)
		assert.Equal(t, response.Header().Get("Cache-Control"), "no-store")
		assert.Equal(t, response.Header().Get("Content-Type"), "application/json")
		assert.Equal(t, response.Body.String(), body)
		assert.Assert(t, !strings.Contains(config.Body.String(), "private-draft-secret"))
	}
}

func TestPreparedMachineFailuresDoNotExposeFileContents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.json")
	handler := nicoUIPreparedMachineHandler(path, filepath.Dir(path), "127.0.0.1")
	for _, body := range []string{"missing", `{"secret":"private-draft-secret",`, `[]`, `null`, strings.Repeat("x", 65537)} {
		if body != "missing" {
			assert.NilError(t, os.WriteFile(path, []byte(body), 0600))
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost/prepared-machine.json", nil))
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
	request := httptest.NewRequest(http.MethodGet, "http://localhost/prepared-machine.json", nil)
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	assert.Equal(t, response.Code, http.StatusForbidden)

	// Without configuration there is no preset route or advertised URL.
	mux := http.NewServeMux()
	conf := NormalizeNICoUIConfig(tasks.VisualizerNICoUIConfig{})
	registerNICoUIHandlers(mux, conf, "127.0.0.1")
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/nico-ui/prepared-machine.json", nil))
	assert.Equal(t, response.Code, http.StatusNotFound)
	config := httptest.NewRecorder()
	mux.ServeHTTP(config, httptest.NewRequest(http.MethodGet, "/nico-ui/config.js", nil))
	var decoded map[string]any
	assert.NilError(t, json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(config.Body.String(), "window.NICO_UI_CONFIG = Object.freeze("), ");\n")), &decoded))
	assert.Equal(t, decoded["preparedMachineURL"], "")
}

func TestPreparedFilesRejectUntrustedRequests(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "draft.json")
	assert.NilError(t, os.WriteFile(path, []byte(`{"secret":"private-draft"}`), 0600))
	handler := nicoUIPreparedMachineHandler(path, root, "0.0.0.0")
	for _, tc := range []struct {
		name, host, origin, site string
		code                     int
	}{
		{"local CLI", "localhost:8888", "", "", 200},
		{"IPv4", "127.0.0.1:8888", "", "", 200},
		{"IPv6", "[::1]:8888", "", "", 200},
		{"browser", "localhost:8888", "http://localhost:8888", "same-origin", 200},
		{"rebinding", "attacker.example:8888", "http://attacker.example:8888", "same-origin", 403},
		{"cross-origin", "localhost:8888", "https://attacker.example", "", 403},
		{"cross-site", "localhost:8888", "", "cross-site", 403},
		{"same-site", "localhost:8888", "", "same-site", 403},
		{"null origin", "localhost:8888", "null", "", 403},
		{"wrong scheme", "localhost:8888", "https://localhost:8888", "", 403},
		{"wrong port", "localhost:8888", "http://localhost:9999", "", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://localhost/prepared-machine.json", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.site != "" {
				req.Header.Set("Sec-Fetch-Site", tc.site)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			assert.Equal(t, response.Code, tc.code)
			if tc.code != 200 {
				assert.Assert(t, !strings.Contains(response.Body.String(), "private-draft"))
			}
		})
	}
}

func TestPreparedFilesCannotEscapeRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret.json")
	assert.NilError(t, os.WriteFile(secret, []byte(`{"secret":"must-not-leak"}`), 0600))
	link := filepath.Join(root, "draft.json")
	assert.NilError(t, os.Symlink(secret, link))
	nested := filepath.Join(root, "nested")
	assert.NilError(t, os.Symlink(outside, nested))
	for _, path := range []string{secret, link, filepath.Join(nested, "secret.json"), root} {
		handler := nicoUIPreparedMachineHandler(path, root, "127.0.0.1")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost/prepared-machine.json", nil))
		assert.Equal(t, response.Code, http.StatusServiceUnavailable)
		assert.Assert(t, !strings.Contains(response.Body.String(), "must-not-leak"))
	}
	// Replacing a previously valid file with an escaping symlink is also denied.
	assert.NilError(t, os.Remove(link))
	assert.NilError(t, os.WriteFile(link, []byte(`{}`), 0600))
	handler := nicoUIPreparedMachineHandler(link, root, "127.0.0.1")
	assert.NilError(t, os.Remove(link))
	assert.NilError(t, os.Symlink(secret, link))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost/prepared-machine.json", nil))
	assert.Equal(t, response.Code, http.StatusServiceUnavailable)
}

func TestPreparedOSConfiguration(t *testing.T) {
	root := t.TempDir()
	conf := NormalizeNICoUIConfig(tasks.VisualizerNICoUIConfig{PreparedFilesRoot: root, PreparedOSFile: filepath.Join(root, "os.json")})
	assert.ErrorContains(t, validateNICoUIConfig(conf), "development auth")
	conf.DevelopmentAuth.Enabled = boolPointer(true)
	assert.NilError(t, validateNICoUIConfig(conf))
	conf.PreparedOSFile = filepath.Join(root, "..", "escape.json")
	assert.ErrorContains(t, validateNICoUIConfig(conf), "approved root")
	conf.PreparedOSFile = "relative.json"
	assert.ErrorContains(t, validateNICoUIConfig(conf), "absolute")
	for _, enabled := range []bool{false, true} {
		conf.PreparedOSFile = filepath.Join(root, "os.json")
		conf.DevelopmentAuth.Enabled = boolPointer(enabled)
		response := httptest.NewRecorder()
		nicoUIConfigHandler(conf).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/config.js", nil))
		expected := `"preparedOSURL":""`
		if enabled {
			expected = `"preparedOSURL":"/nico-ui/prepared-os.json"`
		}
		assert.Assert(t, strings.Contains(response.Body.String(), expected))
	}
}

func TestVisualizerMCPRequiresOptIn(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		server, err := NewServer(Config{DantAI: DantAIConfig{Enabled: enabled}})
		assert.NilError(t, err)
		response := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "http://localhost/api/mcp", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		server.server.Handler.ServeHTTP(response, req)
		if enabled {
			assert.Assert(t, response.Code != http.StatusNotFound)
		} else {
			assert.Equal(t, response.Code, http.StatusNotFound)
		}
	}
}
