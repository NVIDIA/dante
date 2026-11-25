// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func TestKeycloakDevelopmentTokenProviderCachesShortLivedToken(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests++
		assert.Equal(t, req.Method, http.MethodPost)
		assert.NilError(t, req.ParseForm())
		assert.Equal(t, req.Form.Get("grant_type"), "client_credentials")
		assert.Equal(t, req.Form.Get("client_id"), "dante-dev")
		assert.Equal(t, req.Form.Get("client_secret"), "server-only-secret")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"development-token","expires_in":300}`))
	}))
	t.Cleanup(server.Close)

	provider := &keycloakDevelopmentTokenProvider{
		client: &http.Client{Timeout: time.Second}, tokenURL: server.URL,
		clientID: "dante-dev", clientSecret: "server-only-secret",
	}
	first, err := provider.Token(context.Background())
	assert.NilError(t, err)
	second, err := provider.Token(context.Background())
	assert.NilError(t, err)
	assert.Equal(t, first, "development-token")
	assert.Equal(t, second, "development-token")
	assert.Equal(t, requests, 1)
}
