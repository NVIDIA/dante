// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package workshop

import (
	workshoptypes "github.com/nvidia/dante/src/dante/pkg/dsx/workshop/types"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkshopBundleRoutes(t *testing.T) {
	mux := mustHandler(t, Config{DevlabRouterID: "198.51.100.7", Workshop: workshoptypes.Config{
		AgentWorkspace: "/work/dante/src/dsx/workshop", Installation: map[string]string{"target": "spark.example", "password": "must-not-leak"},
	}})
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/dsx-workshop", 307}, {"GET", "/dsx-workshop/", 200}, {"GET", "/dsx-workshop/app.js", 200},
		{"GET", "/dsx-workshop/PROVENANCE.json", 200}, {"GET", "/dsx-workshop/docs/README.md", 404},
		{"GET", "/dsx-workshop/tests/browser.cjs", 404}, {"GET", "/dsx-workshop/scripts/build.cjs", 404},
		{"GET", "/dsx-workshop/assets/preview-desktop.png", 404}, {"POST", "/dsx-workshop/", 405},
		{"POST", "/dsx-workshop/config.js", 405}, {"HEAD", "/dsx-workshop/config.js", 200},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status {
			t.Errorf("%s %s: %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
		if tc.method == "HEAD" && w.Body.Len() != 0 {
			t.Fatal("HEAD returned a body")
		}
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/dsx-workshop/config.js", nil))
	for _, value := range []string{"spark.example", "/work/dante/src/dsx/workshop", `"executionMode":"live"`, "window.location.origin", `"devlabRouterId":"198.51.100.7"`} {
		if !strings.Contains(w.Body.String(), value) {
			t.Errorf("missing config value %s", value)
		}
	}
	if strings.Contains(w.Body.String(), "must-not-leak") {
		t.Fatal("unknown configuration key exposed")
	}
}

func TestWorkshopFixturePublishesIdentitiesWithoutCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "expected.json")
	data := `[{"Kind":"expected-machine","ManagementMAC":"02:00:00:00:00:01","Desired":{"name":"nvl72-r01-host-01","chassisSerialNumber":"DEVLAB-1E09C45C8785508C","isDpfEnabled":false,"password":"hidden-desired-secret","description":"private metadata"},"CreateCredentials":{"DefaultBMCUsername":"private-user","DefaultBMCPassword":"private-password"}}]`
	mux := mustHandler(t, Config{Workshop: workshoptypes.Config{InventoryFile: path}})
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/dsx-workshop/config.js", nil))
	for _, value := range []string{"DEVLAB-1E09C45C8785508C", "02:00:00:00:00:01", `"isDpfEnabled":false`, `"simulatorBMCDefaults":false`} {
		if !strings.Contains(w.Body.String(), value) {
			t.Fatalf("missing public fixture identity: %s", value)
		}
	}
	for _, value := range []string{"hidden-desired-secret", "private-user", "private-password", "private metadata", path} {
		if strings.Contains(w.Body.String(), value) {
			t.Fatal("private fixture data leaked into public workshop config")
		}
	}
}

func TestWorkshopOffersFactoryDefaultsOnlyWhenEveryHostUsesThem(t *testing.T) {
	const fixture = `{"Kind":"expected-machine","CreateCredentials":{"DefaultBMCUsername":"root","DefaultBMCPassword":"0penBmc"}}`
	for _, test := range []struct {
		name, inventory string
		enabled         bool
	}{
		{"factory defaults", "[" + fixture + "]", true},
		{"mixed credentials", "[" + fixture + `,{"Kind":"expected-machine"}]`, false},
		{"inventory without hosts", `[{"Kind":"expected-rack","Desired":{"name":"rack"}}]`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "expected.json")
			if err := os.WriteFile(path, []byte(test.inventory), 0600); err != nil {
				t.Fatal(err)
			}
			_, got, fixtureError := workshopFixtureInventory(path)
			if fixtureError != "" || got != test.enabled {
				t.Fatalf("simulatorBMCDefaults = %v, error = %q; want %v", got, fixtureError, test.enabled)
			}
		})
	}
}

func TestWorkshopLiveConfigUsesConfiguredProxyPaths(t *testing.T) {
	mux := mustHandler(t, Config{
		Workshop:    workshoptypes.Config{ExecutionMode: "live"},
		APIBasePath: "/lab/nico/", Organization: "current-org",
		Services: map[string]Service{"kubernetes": {Enabled: true, Path: "/lab/k8s/"}},
	})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/dsx-workshop/config.js", nil))
	for _, value := range []string{`"executionMode":"live"`, `"apiBasePath":"/lab/nico"`, `"path":"/lab/k8s/"`, `"organization":"current-org"`, `"services":`} {
		if !strings.Contains(w.Body.String(), value) {
			t.Errorf("missing runtime config %s", value)
		}
	}
	if _, err := NewHandler(Config{Workshop: workshoptypes.Config{ExecutionMode: "typo"}}); err == nil {
		t.Fatal("invalid transport accepted")
	}
}

func mustHandler(t *testing.T, conf Config) http.Handler {
	t.Helper()
	h, err := NewHandler(conf)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestLegacyURLsRedirectToDSXWorkshop(t *testing.T) {
	h := mustHandler(t, Config{})
	for _, tc := range []struct{ source, target string }{
		{"/workshop", "/dsx-workshop/"},
		{"/workshop/?theme=dark", "/dsx-workshop/?theme=dark"},
		{"/workshop/config.js", "/dsx-workshop/config.js"},
		{"/workshop/assets/guides/east-west.html?x=a%20b", "/dsx-workshop/assets/guides/east-west.html?x=a%20b"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.source, nil))
		if w.Code != http.StatusPermanentRedirect || w.Header().Get("Location") != tc.target {
			t.Errorf("%s: %d %s", tc.source, w.Code, w.Header().Get("Location"))
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/workshop/config.js", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatal("legacy route accepted a write")
	}
}
