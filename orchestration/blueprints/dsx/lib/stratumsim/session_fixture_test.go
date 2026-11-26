// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

type testMachineFlowSession struct {
	client              *http.Client
	req                 nico.LifecycleRequest
	token               string
	dryRun              bool
	datasetTokenRefresh time.Time
}
type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func newTestLifecycleHTTPClient(c *http.Client, _ bool) *http.Client {
	if c == nil {
		return http.DefaultClient
	}
	return c
}

// Use the public NICo session API; simulator tests no longer reach into shared
// client authentication fields. Initialization responses are fixture-only.
func newTestMachineFlowSession(t *testing.T, fixture testMachineFlowSession) *MachineFlowSession {
	t.Helper()
	if fixture.dryRun {
		return &MachineFlowSession{dryRun: true, req: fixture.req}
	}
	original := fixture.client
	if original == nil {
		original = http.DefaultClient
	}
	transport := original.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	initializing := true
	req := fixture.req
	if req.TokenURL == "" {
		req.TokenURL = req.BaseURL + "/fixture-token"
	}
	req.ClientID = "fixture-client"
	req.ClientSecret = "fixture-secret"
	client := *original
	client.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		body := ""
		if initializing {
			switch {
			case r.URL.String() == req.TokenURL && fixture.datasetTokenRefresh.IsZero():
				token := fixture.token
				if token == "" {
					token = "fixture-token"
				}
				data, _ := json.Marshal(map[string]string{"access_token": token})
				body = string(data)
			case strings.HasSuffix(r.URL.Path, "/service-account/current"), strings.HasSuffix(r.URL.Path, "/infrastructure-provider/current"):
				body = `{"id":"fixture"}`
			}
		}
		if body != "" {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
		return transport.RoundTrip(r)
	})
	session, _, err := nico.NewLifecycleHTTPClient(&client, false).OpenMachineFlow(context.Background(), nico.MachineFlowRequest{
		BaseURL: req.BaseURL, TokenURL: req.TokenURL, ClientID: req.ClientID, ClientSecret: req.ClientSecret, Organization: req.Organization,
		OpenAPISpec: []byte(nico.DryRunOpenAPIContract), OpenAPISource: "fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	initializing = false
	if !fixture.datasetTokenRefresh.IsZero() {
		session.EnableTokenRefresh()
	}
	wrapped := WrapMachineFlow(session)
	wrapped.req = fixture.req
	return wrapped
}
