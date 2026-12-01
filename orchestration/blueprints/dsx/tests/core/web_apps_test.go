// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
)

func TestWebHostSeparatesApplicationsAndPreservesSharedProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/org/test-org/nico/site" {
			t.Errorf("wrong upstream path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"name":"test-site"}]`))
	}))
	defer upstream.Close()
	host, port, err := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.LoadWorkflowConfigFromLiteral("global:\n  dsx_workshop:\n    enabled: true\n    site_name: dedicated-site\n")
	if err != nil {
		t.Fatal(err)
	}
	enabled := true
	c.Global.Visualizer.NICoRESTProxy = tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, Path: "/lab/nico/", LocalHost: host, LocalPort: p}
	v, err := report_visualizer.NewServer(report_visualizer.Config{UseLiveReport: true, NICoRESTProxy: c.Global.Visualizer.NICoRESTProxy})
	if err != nil {
		t.Fatal(err)
	}
	// The dashboard alone never serves or needs the course.
	w := httptest.NewRecorder()
	v.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/dsx-workshop/", nil))
	if w.Code != 404 {
		t.Fatalf("dashboard unexpectedly serves course: %d", w.Code)
	}
	app, err := newWebHost(c, v)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, contains string
		status         int
	}{
		{"/", "Dante Report Visualizer", 200},
		{"/dsx-workshop", "", 307},
		{"/workshop/", "", 308},
		{"/dsx-workshop/", "DSX Simulation Lab", 200},
		{"/dsx-workshop/config.js", `"siteName":"dedicated-site"`, 200},
		{"/lab/nico/v2/org/test-org/nico/site", `"name":"test-site"`, 200},
		{"/dsx-workshop/scripts/build.cjs", "", 404},
	} {
		w = httptest.NewRecorder()
		app.Handler().ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
			t.Errorf("%s: status %d, expected %d containing %q", tc.path, w.Code, tc.status, tc.contains)
		}
	}
	*c.Global.DSXWorkshop.Enabled = false
	app, err = newWebHost(c, v)
	if err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	app.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/dsx-workshop/", nil))
	if w.Code != 404 {
		t.Fatalf("disabled course remains accessible: %d", w.Code)
	}
}

func TestWebHostRejectsWorkshopProxyOverlap(t *testing.T) {
	enabled := true
	v, err := report_visualizer.NewServer(report_visualizer.Config{UseLiveReport: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/dsx-workshop/", "/dsx-workshop", "/dsx-workshop/nico/", "/workshop/", "/workshop/nico/"} {
		c := tasks.WorkflowConfig{}
		c.Global.DSXWorkshop.Enabled = &enabled
		c.Global.Visualizer.NICoRESTProxy = tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, Path: path}
		if _, err := newWebHost(c, v); err == nil {
			t.Errorf("accepted overlapping path %s", path)
		}
	}
}
