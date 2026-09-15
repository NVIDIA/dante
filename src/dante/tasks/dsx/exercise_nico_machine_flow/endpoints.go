// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

// These are the same cluster-internal Service DNS names every other task in
// this codebase uses to reach Keycloak/NICo REST (see e.g. pkg/dsx/eventbus's
// keycloak.go and validate.go) -- this task is the only one that instead
// talks to a local SSH port-forward (127.0.0.1:<port>), for the operator's
// own browser/Swagger access. That's fine for a human's browser, but breaks
// server-side token validation: Keycloak echoes back whatever Host header a
// token request used as the issued token's own `iss` claim, so a request
// through the bare local-forward port produces `iss:
// http://127.0.0.1:<port>/realms/nico`, which nico-rest-api's own fixed
// issuer config (externalBaseURL: http://keycloak.nico-rest.svc.cluster.local:8082)
// never accepts -- every request this task made failed with a generic
// "Invalid authorization token in request", regardless of the token's own
// roles/scopes (confirmed live: a manually-minted token with
// NICO_PROVIDER_ADMIN already baked into realm_access still got rejected
// once requested via a bare IP/port instead of this hostname). The target
// host has no cluster DNS resolver of its own (confirmed live: `getent
// hosts keycloak.nico-rest.svc.cluster.local` fails on the bare host OS,
// only inside pods), so the fix isn't "just use the real hostname to
// connect" -- it's overriding the HTTP Host header on requests that still
// physically go through the existing, already-correctly-routed local
// forward. See hostRewritingHTTPClient below.
// Includes each Service's real in-cluster port -- Go's http.Request.Host is
// used verbatim as the Host header with no automatic port handling, and
// Keycloak's issuer-echo includes whatever port (or lack of one) the Host
// header itself carried. Confirmed live: a Host header without the port
// produced iss: "http://keycloak.nico-rest.svc.cluster.local/realms/nico"
// (no :8082), which nico-rest-api's own fixed externalBaseURL (which does
// include the port) still rejected -- only an exact match works.
const (
	nicoRESTServiceHost     = "nico-rest-api.nico-rest.svc.cluster.local:8388"
	nicoKeycloakServiceHost = "keycloak.nico-rest.svc.cluster.local:8082"
)

func (t Task) ensureEndpointForwards(sshClient dante_ssh.Client, client nico.EndpointForwarder) (func(), error) {
	request, endpoints := t.endpointForwardPlan()
	return nico.EnsureLocalEndpointForwards(sshClient, client, request, endpoints)
}

func (t Task) endpointForwardPlan() (nico.RESTEndpointForwardRequest, []nico.LocalEndpoint) {
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	temporalProxy := report_visualizer.NormalizeTemporalProxyConfig(t.workflowConf.Global.Visualizer.TemporalProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)
	endpoints := make([]nico.LocalEndpoint, 0, 2)
	if strings.TrimSpace(t.conf.APIBaseURL) == "" {
		endpoints = append(endpoints, nico.LocalEndpoint{Name: "NICo REST", Host: restProxy.LocalHost, Port: restProxy.LocalPort})
	}
	if strings.TrimSpace(t.conf.APITokenURL) == "" {
		endpoints = append(endpoints, nico.LocalEndpoint{Name: "NICo Keycloak", Host: keycloakProxy.LocalHost, Port: keycloakProxy.LocalPort})
	}
	return nico.RESTEndpointForwardRequest{RESTPort: restProxy.LocalPort, TemporalPort: temporalProxy.LocalPort, KeycloakPort: keycloakProxy.LocalPort, KeycloakEnabled: true}, endpoints
}

func (t Task) machineFlowRequest(contract nico.OpenAPIContract) (nico.MachineFlowRequest, error) {
	nicoUI := report_visualizer.NormalizeNICoUIConfig(t.workflowConf.Global.Visualizer.NICoUI)
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)
	baseURL := strings.TrimSpace(t.conf.APIBaseURL)
	if baseURL == "" {
		baseURL = "http://" + net.JoinHostPort(restProxy.LocalHost, fmt.Sprint(restProxy.LocalPort))
	}
	tokenURL := strings.TrimSpace(t.conf.APITokenURL)
	if tokenURL == "" {
		tokenURL = "http://" + net.JoinHostPort(keycloakProxy.LocalHost, fmt.Sprint(keycloakProxy.LocalPort)) + nicoUI.DevelopmentAuth.TokenPath
	}
	clientID := firstConfigured(t.conf.APIClientID, nicoUI.DevelopmentAuth.ClientID)
	clientSecret := firstConfigured(t.conf.APIClientSecret, nicoUI.DevelopmentAuth.ClientSecret)
	organization := firstConfigured(t.conf.APIOrganization, nicoUI.Organization)
	if baseURL == "" || tokenURL == "" || clientID == "" || clientSecret == "" || organization == "" {
		return nico.MachineFlowRequest{}, fmt.Errorf("%s requires REST and Keycloak endpoints, provider-admin client credentials, and organization", TaskName)
	}
	return nico.MachineFlowRequest{
		BaseURL: baseURL, TokenURL: tokenURL, ClientID: clientID, ClientSecret: clientSecret,
		Organization: organization, OpenAPISpec: contract.Document,
		OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision,
	}, nil
}

// machineFlowHTTPClient returns an *http.Client whose requests still
// physically connect through DANTE's existing local SSH port-forwards
// (restProxy/keycloakProxy's LocalHost:LocalPort), but with the HTTP Host
// header rewritten to the real cluster-internal Service DNS name for
// whichever of those two forwards the request is going to. See the package
// doc comment above nicoRESTServiceHost for why this is needed. Only
// rewrites the two forwarded addresses -- an operator-supplied
// t.conf.APIBaseURL/APITokenURL pointing somewhere else passes through
// unmodified, since real endpoints don't have this issuer-mismatch problem
// in the first place.
func machineFlowHTTPClient(restProxy, keycloakProxy tasks.VisualizerHTTPProxyConfig, insecureSkipVerify bool, timeout time.Duration) *http.Client {
	rewrites := map[string]string{
		net.JoinHostPort(restProxy.LocalHost, fmt.Sprint(restProxy.LocalPort)):         nicoRESTServiceHost,
		net.JoinHostPort(keycloakProxy.LocalHost, fmt.Sprint(keycloakProxy.LocalPort)): nicoKeycloakServiceHost,
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecureSkipVerify} //nolint:gosec // explicit lab-only configuration
	return &http.Client{
		Timeout: timeout,
		Transport: hostRewritingRoundTripper{
			base:     transport,
			rewrites: rewrites,
		},
	}
}

type hostRewritingRoundTripper struct {
	base     http.RoundTripper
	rewrites map[string]string
}

func (t hostRewritingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if host, ok := t.rewrites[req.URL.Host]; ok {
		req = req.Clone(req.Context())
		req.Host = host
	}
	return t.base.RoundTrip(req)
}

func firstConfigured(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
