// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

const (
	defaultOpenAPIProxyPath    = "/proxy/nico-openapi/"
	defaultNICoK8sProxyPath    = "/proxy/nico-k8s/"
	defaultNICoRESTProxyPath   = "/proxy/nico-rest/"
	defaultTemporalProxyPath   = "/proxy/nico-temporal/"
	defaultKeycloakProxyPath   = "/proxy/nico-keycloak/"
	defaultStratumSIMProxyPath = "/proxy/stratumsim/"
)

// NormalizeOpenAPIProxyConfig applies defaults for direct API callers and
// tests that do not pass through DANTE's YAML/default-tag initialization.
func NormalizeOpenAPIProxyConfig(conf tasks.VisualizerHTTPProxyConfig) tasks.VisualizerHTTPProxyConfig {
	return normalizeHTTPProxyConfig(conf, defaultOpenAPIProxyPath, 8091)
}

func NormalizeNICoKubernetesProxyConfig(conf tasks.VisualizerHTTPProxyConfig) tasks.VisualizerHTTPProxyConfig {
	return normalizeHTTPProxyConfig(conf, defaultNICoK8sProxyPath, 18001)
}

func NormalizeNICoRESTProxyConfig(conf tasks.VisualizerHTTPProxyConfig) tasks.VisualizerHTTPProxyConfig {
	return normalizeHTTPProxyConfig(conf, defaultNICoRESTProxyPath, 18388)
}

func NormalizeTemporalProxyConfig(conf tasks.VisualizerHTTPProxyConfig) tasks.VisualizerHTTPProxyConfig {
	return normalizeHTTPProxyConfig(conf, defaultTemporalProxyPath, 18088)
}

func NormalizeKeycloakProxyConfig(conf tasks.VisualizerHTTPProxyConfig) tasks.VisualizerHTTPProxyConfig {
	return normalizeHTTPProxyConfig(conf, defaultKeycloakProxyPath, 18082)
}

// NormalizeStratumSIMProxyConfig applies private defaults for the simulator API.
func NormalizeStratumSIMProxyConfig(conf tasks.VisualizerHTTPProxyConfig) tasks.VisualizerHTTPProxyConfig {
	return normalizeHTTPProxyConfig(conf, defaultStratumSIMProxyPath, 18089)
}

func normalizeHTTPProxyConfig(conf tasks.VisualizerHTTPProxyConfig, defaultPath string, defaultPort int) tasks.VisualizerHTTPProxyConfig {
	if conf.Enabled == nil {
		enabled := false
		conf.Enabled = &enabled
	}
	if strings.TrimSpace(conf.Path) == "" {
		conf.Path = defaultPath
	}
	conf.Path = normalizeProxyPath(conf.Path)
	if strings.TrimSpace(conf.LocalHost) == "" {
		conf.LocalHost = "127.0.0.1"
	}
	if conf.LocalPort == 0 {
		conf.LocalPort = defaultPort
	}
	if conf.RemotePort == 0 {
		conf.RemotePort = conf.LocalPort
	}
	return conf
}

// OpenAPIProxyURL returns the browser-facing Visualizer URL for the NICo
// Swagger UI. The upstream remains private behind DANTE's SSH forward.
func OpenAPIProxyURL(conf tasks.WorkflowConfig) string {
	return httpProxyURL(conf, NormalizeOpenAPIProxyConfig(conf.Global.Visualizer.OpenAPIProxy))
}

func NICoRESTProxyURL(conf tasks.WorkflowConfig) string {
	return httpProxyURL(conf, NormalizeNICoRESTProxyConfig(conf.Global.Visualizer.NICoRESTProxy))
}

// NICoRESTMetadataURL returns a browser-useful, read-only REST endpoint. The
// proxy root is not an API route and intentionally returns 404.
func NICoRESTMetadataURL(conf tasks.WorkflowConfig) string {
	base := strings.TrimRight(NICoRESTProxyURL(conf), "/")
	organization := NormalizeNICoUIConfig(conf.Global.Visualizer.NICoUI).Organization
	return base + "/v2/org/" + url.PathEscape(organization) + "/nico/metadata"
}

func TemporalProxyURL(conf tasks.WorkflowConfig) string {
	return httpProxyURL(conf, NormalizeTemporalProxyConfig(conf.Global.Visualizer.TemporalProxy))
}

func KeycloakProxyURL(conf tasks.WorkflowConfig) string {
	return httpProxyURL(conf, NormalizeKeycloakProxyConfig(conf.Global.Visualizer.KeycloakProxy))
}

// StratumSIMProxyURL returns the browser-facing Swagger UI URL.
func StratumSIMProxyURL(conf tasks.WorkflowConfig) string {
	proxyURL := httpProxyURL(conf, NormalizeStratumSIMProxyConfig(conf.Global.Visualizer.StratumSIMProxy))
	return strings.TrimRight(proxyURL, "/") + "/docs/"
}

func httpProxyURL(conf tasks.WorkflowConfig, proxyConf tasks.VisualizerHTTPProxyConfig) string {
	base := visualizerBrowserBaseURL(conf.Global.Visualizer.Host, conf.Global.Visualizer.Port)
	return strings.TrimRight(base, "/") + proxyConf.Path
}

type httpEndpointProxyHandler struct {
	conf           tasks.VisualizerHTTPProxyConfig
	serviceName    string
	readOnly       bool
	allowedPaths   map[string]struct{}
	bearerTokens   bearerTokenProvider
	modifyResponse func(*http.Response, string) error
}

func registerHTTPProxyHandler(m *http.ServeMux, conf tasks.VisualizerHTTPProxyConfig, serviceName string) {
	m.Handle(normalizeHandlerPath(conf.Path), &httpEndpointProxyHandler{conf: conf, serviceName: serviceName})
}

func registerNICoRESTProxyHandler(m *http.ServeMux, conf tasks.VisualizerHTTPProxyConfig, bearerTokens bearerTokenProvider) {
	m.Handle(normalizeHandlerPath(conf.Path), &httpEndpointProxyHandler{
		conf: conf, serviceName: "NICo REST API", bearerTokens: bearerTokens,
	})
}

func registerNICoKubernetesProxyHandler(m *http.ServeMux, conf tasks.VisualizerHTTPProxyConfig) {
	paths := map[string]struct{}{
		"/version":                   {},
		"/apis/apps/v1/deployments":  {},
		"/apis/apps/v1/statefulsets": {},
		"/apis/apps/v1/daemonsets":   {},
		"/apis/batch/v1/jobs":        {},
		"/api/v1/pods":               {},
	}
	m.Handle(normalizeHandlerPath(conf.Path), &httpEndpointProxyHandler{
		conf: conf, serviceName: "NICo Kubernetes status", readOnly: true, allowedPaths: paths,
	})
}

func (h *httpEndpointProxyHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	conf := h.conf
	target, err := url.Parse(fmt.Sprintf("http://%s/", netHostPort(conf.LocalHost, conf.LocalPort)))
	if err != nil {
		http.Error(w, "invalid DANTE endpoint proxy target", http.StatusInternalServerError)
		return
	}

	targetPath := strings.TrimPrefix(req.URL.Path, conf.Path)
	if targetPath == "" {
		targetPath = "/"
	} else if !strings.HasPrefix(targetPath, "/") {
		targetPath = "/" + targetPath
	}
	if h.readOnly && req.Method != http.MethodGet && req.Method != http.MethodHead {
		http.Error(w, h.serviceName+" proxy is read-only", http.StatusMethodNotAllowed)
		return
	}
	if len(h.allowedPaths) > 0 {
		if _, allowed := h.allowedPaths[targetPath]; !allowed {
			http.Error(w, h.serviceName+" path is not allowed", http.StatusForbidden)
			return
		}
	}
	var bearerToken string
	if h.bearerTokens != nil {
		bearerToken, err = h.bearerTokens.Token(req.Context())
		if err != nil {
			log.Warn("DANTE Visualizer could not acquire NICo development token", "error", err)
			http.Error(w, "NICo development authentication is not available", http.StatusBadGateway)
			return
		}
	}

	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Director = func(out *http.Request) {
		out.URL.Scheme = target.Scheme
		out.URL.Host = target.Host
		out.URL.Path = targetPath
		out.URL.RawPath = ""
		out.URL.RawQuery = req.URL.RawQuery
		out.Host = target.Host
		out.Header = req.Header.Clone()
		out.Header.Set("X-Forwarded-Host", req.Host)
		out.Header.Set("X-Forwarded-Prefix", strings.TrimRight(conf.Path, "/"))
		out.Header.Set("X-Forwarded-Proto", forwardedProto(req))
		if bearerToken != "" {
			out.Header.Set("Authorization", "Bearer "+bearerToken)
		}
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, req *http.Request, err error) {
		log.Warn("DANTE Visualizer endpoint proxy request failed", "service", h.serviceName, "target", target.String(), "path", targetPath, "error", err)
		http.Error(w, h.serviceName+" proxy is not reachable", http.StatusBadGateway)
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		rewriteProxyHeaders(resp, conf.Path)
		if h.modifyResponse != nil {
			return h.modifyResponse(resp, conf.Path)
		}
		return nil
	}
	proxy.ServeHTTP(w, req)
}
