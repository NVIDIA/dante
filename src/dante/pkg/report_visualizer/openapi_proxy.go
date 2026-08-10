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
	defaultOpenAPIProxyPath  = "/proxy/nico-openapi/"
	defaultNICoRESTProxyPath = "/proxy/nico-rest/"
	defaultTemporalProxyPath = "/proxy/nico-temporal/"
	defaultKeycloakProxyPath = "/proxy/nico-keycloak/"
)

// NormalizeOpenAPIProxyConfig applies defaults for direct API callers and
// tests that do not pass through DANTE's YAML/default-tag initialization.
func NormalizeOpenAPIProxyConfig(conf tasks.VisualizerHTTPProxyConfig) tasks.VisualizerHTTPProxyConfig {
	return normalizeHTTPProxyConfig(conf, defaultOpenAPIProxyPath, 8091)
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

func TemporalProxyURL(conf tasks.WorkflowConfig) string {
	return httpProxyURL(conf, NormalizeTemporalProxyConfig(conf.Global.Visualizer.TemporalProxy))
}

func KeycloakProxyURL(conf tasks.WorkflowConfig) string {
	return httpProxyURL(conf, NormalizeKeycloakProxyConfig(conf.Global.Visualizer.KeycloakProxy))
}

func httpProxyURL(conf tasks.WorkflowConfig, proxyConf tasks.VisualizerHTTPProxyConfig) string {
	base := visualizerBrowserBaseURL(conf.Global.Visualizer.Host, conf.Global.Visualizer.Port)
	return strings.TrimRight(base, "/") + proxyConf.Path
}

type httpEndpointProxyHandler struct {
	conf        tasks.VisualizerHTTPProxyConfig
	serviceName string
}

func registerHTTPProxyHandler(m *http.ServeMux, conf tasks.VisualizerHTTPProxyConfig, serviceName string) {
	m.Handle(normalizeHandlerPath(conf.Path), &httpEndpointProxyHandler{conf: conf, serviceName: serviceName})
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
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, req *http.Request, err error) {
		log.Warn("DANTE Visualizer endpoint proxy request failed", "service", h.serviceName, "target", target.String(), "path", targetPath, "error", err)
		http.Error(w, h.serviceName+" proxy is not reachable", http.StatusBadGateway)
	}
	proxy.ServeHTTP(w, req)
}
