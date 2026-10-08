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
)

// Forwarded token requests must use the issuer hostname trusted by REST.
// Keep the network connection on the local tunnel while rewriting HTTP Host.
const (
	nicoRESTServiceHost = "nico-rest-api.nico-rest.svc.cluster.local:8388"
	// Match the reference REST chart's externalBaseURL exactly. The internal
	// JWKS lookup address can differ, but it is not the trusted token issuer.
	nicoKeycloakServiceHost = "keycloak.nico-rest:8082"
)

func (t stage) ensureEndpointForwards(sshClient dante_ssh.Client, client nico.EndpointForwarder) (func(), error) {
	request, endpoints := t.endpointForwardPlan()
	return nico.EnsureLocalEndpointForwards(sshClient, client, request, endpoints)
}

func (t stage) endpointForwardPlan() (nico.RESTEndpointForwardRequest, []nico.LocalEndpoint) {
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

func (t stage) machineFlowRequest(contract nico.OpenAPIContract) (nico.MachineFlowRequest, error) {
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
		return nico.MachineFlowRequest{}, fmt.Errorf("%s requires REST and Keycloak endpoints, provider-admin client credentials, and organization", stageName)
	}
	return nico.MachineFlowRequest{
		BaseURL: baseURL, TokenURL: tokenURL, ClientID: clientID, ClientSecret: clientSecret,
		Organization: organization, OpenAPISpec: contract.Document,
		OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision,
	}, nil
}

// machineFlowHTTPClient returns an *http.Client whose requests still
// physically connect through DANTE's existing local SSH port-forwards
// (restProxy/keycloakProxy's LocalHost:LocalPort), with the token Host matching
// the issuer trusted by REST. Managed development auth trusts the tunnel
// address; other deployments default to the cluster Service DNS name. Only
// rewrites the two forwarded addresses -- an operator-supplied
// t.conf.APIBaseURL/APITokenURL pointing somewhere else passes through
// unmodified, since real endpoints don't have this issuer-mismatch problem
// in the first place.
func (t stage) machineFlowHTTPClient(insecureSkipVerify bool, timeout time.Duration) *http.Client {
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)
	nicoUI := report_visualizer.NormalizeNICoUIConfig(t.workflowConf.Global.Visualizer.NICoUI)
	tokenHost := strings.TrimSpace(t.conf.APITokenHost)
	if tokenHost == "" && nicoUI.DevelopmentAuth.Enabled != nil && *nicoUI.DevelopmentAuth.Enabled {
		// deploy-nico-rest registers this address as externalBaseURL.
		tokenHost = net.JoinHostPort(keycloakProxy.LocalHost, fmt.Sprint(keycloakProxy.LocalPort))
	}
	if tokenHost == "" {
		tokenHost = nicoKeycloakServiceHost
	}
	rewrites := map[string]string{
		net.JoinHostPort(restProxy.LocalHost, fmt.Sprint(restProxy.LocalPort)):         nicoRESTServiceHost,
		net.JoinHostPort(keycloakProxy.LocalHost, fmt.Sprint(keycloakProxy.LocalPort)): tokenHost,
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
