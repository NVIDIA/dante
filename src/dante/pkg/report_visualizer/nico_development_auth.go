// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/secrets"
	"github.com/nvidia/dante/src/dante/tasks"
)

type bearerTokenProvider interface {
	Token(context.Context) (string, error)
}

type keycloakDevelopmentTokenProvider struct {
	client       *http.Client
	tokenURL     string
	clientID     string
	clientSecret string

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

func newKeycloakDevelopmentTokenProvider(
	auth tasks.VisualizerNICoDevelopmentAuthConfig,
	keycloak tasks.VisualizerHTTPProxyConfig,
) (bearerTokenProvider, error) {
	if auth.Enabled == nil || !*auth.Enabled {
		return nil, nil
	}
	if strings.TrimSpace(auth.ClientID) == "" || strings.TrimSpace(auth.ClientSecret) == "" {
		return nil, fmt.Errorf("NICo UI development auth requires a client ID and client secret")
	}
	tokenPath := strings.TrimSpace(auth.TokenPath)
	if tokenPath == "" {
		tokenPath = "/realms/nico/protocol/openid-connect/token"
	}
	if !strings.HasPrefix(tokenPath, "/") || strings.ContainsAny(tokenPath, "?#\\\r\n") || strings.HasPrefix(tokenPath, "//") || strings.Contains(tokenPath, "..") {
		return nil, fmt.Errorf("NICo UI development auth token path must be an absolute path without a query")
	}
	keycloak = NormalizeKeycloakProxyConfig(keycloak)
	if keycloak.Enabled == nil || !*keycloak.Enabled {
		return nil, fmt.Errorf("NICo UI development auth requires the NICo Keycloak proxy")
	}
	host := strings.TrimSpace(keycloak.LocalHost)
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("NICo development auth requires a numeric loopback Keycloak host")
	}
	secrets.Add(auth.ClientSecret, auth.AdminPassword)
	return &keycloakDevelopmentTokenProvider{
		client:       &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
		tokenURL:     fmt.Sprintf("http://%s%s", netHostPort(keycloak.LocalHost, keycloak.LocalPort), tokenPath),
		clientID:     auth.ClientID,
		clientSecret: auth.ClientSecret,
	}, nil
}

func (p *keycloakDevelopmentTokenProvider) Token(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Until(p.expiresAt) > 30*time.Second {
		return p.token, nil
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {p.clientID},
		"client_secret": {p.clientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("create NICo development token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request NICo development token: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("request NICo development token: Keycloak returned HTTP %d", res.StatusCode)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		return "", fmt.Errorf("decode NICo development token response: %w", err)
	}
	if strings.TrimSpace(payload.AccessToken) == "" {
		return "", fmt.Errorf("decode NICo development token response: access_token is empty")
	}
	if payload.ExpiresIn <= 0 {
		payload.ExpiresIn = 300
	}
	secrets.Add(payload.AccessToken)
	p.token = payload.AccessToken
	p.expiresAt = time.Now().Add(time.Duration(payload.ExpiresIn) * time.Second)
	return p.token, nil
}
