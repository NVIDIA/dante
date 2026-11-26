// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"context"
	"github.com/nvidia/dante/src/dante/tasks"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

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
