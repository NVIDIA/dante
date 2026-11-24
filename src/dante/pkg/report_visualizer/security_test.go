// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
)

func TestRetryRejectsUnsafeRequestsBeforeCallback(t *testing.T) {
	called := 0
	s, err := NewServer(Config{AllowedRetryTasks: []string{"sleep"}, RunTasksCallback: func([]string) { called++ }})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, body, origin string
		status               int
	}{
		{"GET", `{"tasks":["sleep"]}`, "", 405},
		{"POST", `{"tasks":["sleep"]}`, "https://attacker.example", 403},
		{"POST", `{"tasks":["unconfigured-task"]}`, "", 400},
		{"POST", `{"tasks":[]}`, "", 400},
		{"POST", `{"tasks":["sleep","sleep"]}`, "", 400},
		{"POST", `{"tasks":["sleep"]} {}`, "", 400},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:8888/api/tasks/retry", strings.NewReader(tc.body))
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s origin %q: got %d want %d", tc.method, tc.origin, w.Code, tc.status)
		}
	}
	if called != 0 {
		t.Fatal("unsafe request reached callback")
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:8888/api/tasks/retry", strings.NewReader(`{"tasks":["sleep"]}`))
	r.Header.Set("Origin", "http://127.0.0.1:8888")
	w := httptest.NewRecorder()
	s.server.Handler.ServeHTTP(w, r)
	if w.Code != 200 || called != 1 {
		t.Fatal("legitimate retry rejected")
	}
}

func TestDevelopmentAuthRequiresExplicitSecretsAndLoopback(t *testing.T) {
	a := tasks.VisualizerNICoDevelopmentAuthConfig{Enabled: boolPointer(true), ClientID: "synthetic-client"}
	k := tasks.VisualizerHTTPProxyConfig{Enabled: boolPointer(true), LocalHost: "127.0.0.1"}
	n := NormalizeNICoUIConfig(tasks.VisualizerNICoUIConfig{})
	if n.DevelopmentAuth.ClientSecret != "" || n.DevelopmentAuth.AdminPassword != "" {
		t.Fatal("implicit secret defaults remain")
	}
	if _, err := newKeycloakDevelopmentTokenProvider(a, k); err == nil {
		t.Fatal("missing secret accepted")
	}
	a.ClientSecret = "synthetic-explicit-secret"
	k.LocalHost = "192.0.2.10"
	if _, err := newKeycloakDevelopmentTokenProvider(a, k); err == nil {
		t.Fatal("non-loopback endpoint accepted")
	}
	k.LocalHost = "127.0.0.1"
	for _, path := range []string{"//external.example/token", "/token?query", "/../token"} {
		a.TokenPath = path
		if _, err := newKeycloakDevelopmentTokenProvider(a, k); err == nil {
			t.Fatalf("unsafe path accepted: %s", path)
		}
	}
}

func TestDevelopmentAuthDoesNotFollowRedirects(t *testing.T) {
	forwarded := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { forwarded = true }))
	defer target.Close()
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer issuer.Close()
	u, _ := url.Parse(issuer.URL)
	port, _ := strconv.Atoi(u.Port())
	p, err := newKeycloakDevelopmentTokenProvider(tasks.VisualizerNICoDevelopmentAuthConfig{Enabled: boolPointer(true), ClientID: "synthetic-client", ClientSecret: "synthetic-redirect-secret"}, tasks.VisualizerHTTPProxyConfig{Enabled: boolPointer(true), LocalHost: "127.0.0.1", LocalPort: port})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Token(context.Background()); err == nil {
		t.Fatal("redirect accepted")
	}
	if forwarded {
		t.Fatal("credentials forwarded to redirect destination")
	}
}
