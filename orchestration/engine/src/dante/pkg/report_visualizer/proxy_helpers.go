// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// NormalizeHandlerPath normalizes a handler mount path.
func NormalizeHandlerPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return path
}

// NetHostPort formats a host and port, including IPv6 addresses.
func NetHostPort(host string, port int) string {
	host = strings.TrimSpace(host)
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return host + ":" + strconv.Itoa(port)
}

// ForwardedProto returns the incoming browser protocol.
func ForwardedProto(req *http.Request) string {
	if forwarded := strings.TrimSpace(req.Header.Get("X-Forwarded-Proto")); forwarded != "" {
		if proto := strings.ToLower(strings.TrimSpace(strings.Split(forwarded, ",")[0])); proto != "" {
			return proto
		}
	}
	if req.TLS != nil {
		return "https"
	}
	return "http"
}

// SameRequestHost compares a request host with an expected host.
func SameRequestHost(req *http.Request, host string) bool {
	return strings.EqualFold(strings.TrimSpace(req.Host), strings.TrimSpace(host))
}

// IsVisualizerOwnedPath identifies routes reserved by the engine Visualizer.
func IsVisualizerOwnedPath(path string) bool {
	switch path {
	case "/", "/task-report.json", "/stats.json", "/visualizer-config.json", "/api/tasks/retry", "/api/engine/status", "/api/workspace-reports", "/api/mcp":
		return true
	}
	return strings.HasPrefix(path, "/api/mcp/") || strings.HasPrefix(path, "/api/workspace-reports/") || strings.HasPrefix(path, "/docs/") || strings.HasPrefix(path, "/proxy/")
}

// IsWebSocketUpgrade recognizes a WebSocket upgrade request.
func IsWebSocketUpgrade(req *http.Request) bool {
	if req == nil {
		return false
	}
	return headerHasToken(req.Header, "Connection", "upgrade") &&
		strings.EqualFold(strings.TrimSpace(req.Header.Get("Upgrade")), "websocket")
}

func headerHasToken(header http.Header, name string, token string) bool {
	for _, value := range header.Values(name) {
		for _, part := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// NormalizeProxyPath normalizes a proxy prefix with a trailing slash.
func NormalizeProxyPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return path
}

// VisualizerBrowserBaseURL returns a loopback browser URL for wildcard listeners.
func VisualizerBrowserBaseURL(host string, port int) string {
	host = strings.TrimSpace(host)
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return fmt.Sprintf("http://%s:%d", host, port)
}

// RewriteProxyHeaders keeps same-origin redirects and cookies within a proxy prefix.
func RewriteProxyHeaders(resp *http.Response, proxyPath string) {
	rewriteProxyLocationHeader(resp, proxyPath, "Location")
	rewriteProxyLocationHeader(resp, proxyPath, "Content-Location")
	rewriteProxyCookiePaths(resp, proxyPath)
}

func rewriteProxyLocationHeader(resp *http.Response, proxyPath, headerName string) {
	location := strings.TrimSpace(resp.Header.Get(headerName))
	if location == "" {
		return
	}
	if strings.HasPrefix(location, "/") && !strings.HasPrefix(location, "//") {
		if pathHasProxyPrefix(location, proxyPath) {
			return
		}
		resp.Header.Set(headerName, strings.TrimRight(NormalizeProxyPath(proxyPath), "/")+location)
		return
	}
	parsed, err := url.Parse(location)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || resp.Request == nil || resp.Request.URL == nil {
		return
	}
	if parsed.Host != resp.Request.URL.Host {
		return
	}
	parsed.Scheme = ""
	parsed.Host = ""
	parsed.Path = strings.TrimRight(NormalizeProxyPath(proxyPath), "/") + parsed.Path
	resp.Header.Set(headerName, parsed.String())
}

func rewriteProxyCookiePaths(resp *http.Response, proxyPath string) {
	values := resp.Header.Values("Set-Cookie")
	if len(values) == 0 {
		return
	}
	resp.Header.Del("Set-Cookie")
	for _, value := range values {
		resp.Header.Add("Set-Cookie", rewriteProxyCookiePath(value, proxyPath))
	}
}

func rewriteProxyCookiePath(cookie string, proxyPath string) string {
	parts := strings.Split(cookie, ";")
	for i, part := range parts {
		trimmed := strings.TrimSpace(part)
		if !strings.EqualFold(trimmed, "Path=/") {
			continue
		}
		prefixLen := len(part) - len(strings.TrimLeft(part, " \t"))
		parts[i] = part[:prefixLen] + "Path=" + strings.TrimRight(NormalizeProxyPath(proxyPath), "/")
	}
	return strings.Join(parts, ";")
}

func pathHasProxyPrefix(path string, proxyPath string) bool {
	trimmedProxyPath := strings.TrimRight(NormalizeProxyPath(proxyPath), "/")
	return path == trimmedProxyPath || strings.HasPrefix(path, trimmedProxyPath+"/")
}
