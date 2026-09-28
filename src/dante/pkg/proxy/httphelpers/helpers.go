// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package httphelpers contains shared dashboard and endpoint proxy utilities.
package httphelpers

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func BrowserBaseURL(host string, port int) string {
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

func HandlerPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return path
}

func NormalizePath(path, fallback string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return fallback
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return path
}

func HostPort(host string, port int) string {
	host = strings.TrimSpace(host)
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return host + ":" + strconv.Itoa(port)
}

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

func RewriteHeaders(resp *http.Response, proxyPath string) {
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
		if PathHasPrefix(location, proxyPath) {
			return
		}
		resp.Header.Set(headerName, strings.TrimRight(NormalizePath(proxyPath, "/proxy/openclaw/"), "/")+location)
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
	parsed.Path = strings.TrimRight(NormalizePath(proxyPath, "/proxy/openclaw/"), "/") + parsed.Path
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
		parts[i] = part[:prefixLen] + "Path=" + strings.TrimRight(NormalizePath(proxyPath, "/proxy/openclaw/"), "/")
	}
	return strings.Join(parts, ";")
}

func PathHasPrefix(path string, proxyPath string) bool {
	trimmedProxyPath := strings.TrimRight(NormalizePath(proxyPath, "/proxy/openclaw/"), "/")
	return path == trimmedProxyPath || strings.HasPrefix(path, trimmedProxyPath+"/")
}
