// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dashboard

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/proxy/httphelpers"
	"golang.org/x/net/html"
)

const (
	defaultOpenClawProxyPath           = "/proxy/openclaw/"
	defaultHermesProxyPath             = "/proxy/nemohermes/"
	maxHermesProxyRewriteResponseBytes = 10 * 1024 * 1024
)

var openClawAbsoluteProxyPaths = []string{
	"/__openclaw/",
	"/__openclaw__/",
	"/api/",
	"/media/",
}

var openClawAbsoluteRoutePaths = []string{
	"/agents",
	"/agents/",
	"/overview",
	"/overview/",
	"/channels",
	"/channels/",
	"/instances",
	"/instances/",
	"/sessions",
	"/sessions/",
	"/usage",
	"/usage/",
	"/cron",
	"/cron/",
	"/skills",
	"/skills/",
	"/nodes",
	"/nodes/",
	"/chat",
	"/chat/",
	"/config",
	"/config/",
	"/communication",
	"/communication/",
	"/control",
	"/control/",
	"/conversation",
	"/conversation/",
	"/session",
	"/session/",
}

// NormalizeOpenClawProxyConfig applies runtime defaults for direct API callers
// and tests that do not pass through Dante's YAML/default-tag initialization.
func NormalizeOpenClawProxyConfig(conf OpenClawConfig) OpenClawConfig {
	if conf.Enabled == nil {
		enabled := true
		conf.Enabled = &enabled
	}
	if strings.TrimSpace(conf.Path) == "" {
		conf.Path = defaultOpenClawProxyPath
	}
	conf.Path = normalizeProxyPath(conf.Path)
	if strings.TrimSpace(conf.LocalHost) == "" {
		conf.LocalHost = "127.0.0.1"
	}
	if conf.LocalPort == 0 {
		conf.LocalPort = 18789
	}
	return conf
}

// NormalizeHermesProxyConfig applies runtime defaults for direct API callers
// and tests that do not pass through Dante's YAML/default-tag initialization.
func NormalizeHermesProxyConfig(conf HermesConfig) HermesConfig {
	if conf.Enabled == nil {
		enabled := true
		conf.Enabled = &enabled
	}
	if strings.TrimSpace(conf.Path) == "" {
		conf.Path = defaultHermesProxyPath
	}
	conf.Path = normalizeProxyPath(conf.Path)
	if strings.TrimSpace(conf.LocalHost) == "" {
		conf.LocalHost = "127.0.0.1"
	}
	if conf.LocalPort == 0 {
		conf.LocalPort = 19119
	}
	return conf
}

// OpenClawProxyURL returns the browser-facing visualizer URL for the configured
// OpenClaw dashboard proxy. The optional token is encoded as a fragment so the
// browser passes it to OpenClaw without sending it to the proxy handler.
func OpenClawProxyURL(host string, port int, conf OpenClawConfig, token string) string {
	proxyConf := NormalizeOpenClawProxyConfig(conf)
	base := httphelpers.BrowserBaseURL(host, port)
	u := strings.TrimRight(base, "/") + proxyConf.Path
	if strings.TrimSpace(token) != "" {
		u += "#token=" + url.QueryEscape(strings.TrimSpace(token))
	}
	return u
}

// HermesProxyURL returns the browser-facing visualizer URL for the configured
// NemoHermes dashboard proxy.
func HermesProxyURL(host string, port int, conf HermesConfig) string {
	proxyConf := NormalizeHermesProxyConfig(conf)
	base := httphelpers.BrowserBaseURL(host, port)
	return strings.TrimRight(base, "/") + proxyConf.Path
}

type openClawProxyHandler struct {
	conf OpenClawConfig
}

type openClawRouteRedirectHandler struct {
	conf OpenClawConfig
}

type hermesProxyHandler struct {
	conf HermesConfig
}

type hermesRelativePathFallbackHandler struct {
	next      http.Handler
	proxy     *hermesProxyHandler
	proxyPath string
}

type openClawRelativePathFallbackHandler struct {
	next      http.Handler
	proxy     *openClawProxyHandler
	proxyPath string
}

func newOpenClawProxyHandler(conf OpenClawConfig) *openClawProxyHandler {
	return &openClawProxyHandler{
		conf: NormalizeOpenClawProxyConfig(conf),
	}
}

func newOpenClawRouteRedirectHandler(conf OpenClawConfig) *openClawRouteRedirectHandler {
	return &openClawRouteRedirectHandler{
		conf: NormalizeOpenClawProxyConfig(conf),
	}
}

func newHermesProxyHandler(conf HermesConfig) *hermesProxyHandler {
	return &hermesProxyHandler{
		conf: NormalizeHermesProxyConfig(conf),
	}
}

func NewHermesRelativePathFallbackHandler(next http.Handler, conf HermesConfig) http.Handler {
	proxyConf := NormalizeHermesProxyConfig(conf)
	return &hermesRelativePathFallbackHandler{
		next:      next,
		proxy:     newHermesProxyHandler(proxyConf),
		proxyPath: proxyConf.Path,
	}
}

func NewOpenClawRelativePathFallbackHandler(next http.Handler, conf OpenClawConfig) http.Handler {
	proxyConf := NormalizeOpenClawProxyConfig(conf)
	return &openClawRelativePathFallbackHandler{
		next:      next,
		proxy:     newOpenClawProxyHandler(proxyConf),
		proxyPath: proxyConf.Path,
	}
}

func RegisterOpenClawProxyHandlers(m *http.ServeMux, conf OpenClawConfig) {
	proxyConf := NormalizeOpenClawProxyConfig(conf)
	handler := newOpenClawProxyHandler(proxyConf)
	redirectHandler := newOpenClawRouteRedirectHandler(proxyConf)
	registered := map[string]bool{}

	register := func(path string, handler http.Handler) {
		path = httphelpers.HandlerPath(path)
		if registered[path] {
			return
		}
		registered[path] = true
		m.Handle(path, handler)
	}

	register(proxyConf.Path, handler)
	register(strings.TrimRight(proxyConf.Path, "/"), handler)
	for _, path := range openClawAbsoluteProxyPaths {
		register(path, handler)
	}
	for _, path := range openClawAbsoluteRoutePaths {
		register(path, redirectHandler)
	}
}

func RegisterHermesProxyHandlers(m *http.ServeMux, conf HermesConfig) {
	proxyConf := NormalizeHermesProxyConfig(conf)
	m.Handle(httphelpers.HandlerPath(proxyConf.Path), newHermesProxyHandler(proxyConf))
}

func (h *hermesRelativePathFallbackHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if shouldProxyHermesRelativeRequest(req, h.proxyPath) {
		h.proxy.ServeHTTP(w, req)
		return
	}
	h.next.ServeHTTP(w, req)
}

func (h *openClawRelativePathFallbackHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if shouldProxyOpenClawRelativeRequest(req, h.proxyPath) {
		h.proxy.ServeHTTP(w, req)
		return
	}
	h.next.ServeHTTP(w, req)
}

func (h *openClawProxyHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	target, err := url.Parse(fmt.Sprintf("http://%s/", httphelpers.HostPort(h.conf.LocalHost, h.conf.LocalPort)))
	if err != nil {
		http.Error(w, "invalid OpenClaw proxy target", http.StatusInternalServerError)
		return
	}

	proxyPath := NormalizeOpenClawProxyConfig(h.conf).Path
	targetPath := strings.TrimPrefix(req.URL.Path, proxyPath)
	if targetPath == "" || req.URL.Path == strings.TrimRight(proxyPath, "/") {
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
		out.Header.Del("Accept-Encoding")
		out.Header.Set("X-Forwarded-Prefix", strings.TrimRight(proxyPath, "/"))
		out.Header.Set("X-Forwarded-Host", req.Host)
		out.Header.Set("X-Forwarded-Proto", httphelpers.ForwardedProto(req))
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		return rewriteDashboardProxyResponse(resp, proxyPath, rewriteOpenClawHTML, false)
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, req *http.Request, err error) {
		log.Warn("OpenClaw visualizer proxy request failed", "target", target.String(), "path", targetPath, "error", err)
		http.Error(w, "OpenClaw dashboard proxy is not reachable", http.StatusBadGateway)
	}
	proxy.ServeHTTP(w, req)
}

func (h *hermesProxyHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	target, err := url.Parse(fmt.Sprintf("http://%s/", httphelpers.HostPort(h.conf.LocalHost, h.conf.LocalPort)))
	if err != nil {
		http.Error(w, "invalid NemoHermes proxy target", http.StatusInternalServerError)
		return
	}

	proxyPath := NormalizeHermesProxyConfig(h.conf).Path
	targetPath := strings.TrimPrefix(req.URL.Path, proxyPath)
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
		out.Header.Del("Accept-Encoding")
		out.Header.Set("X-Forwarded-Host", req.Host)
		out.Header.Set("X-Forwarded-Prefix", strings.TrimRight(proxyPath, "/"))
		out.Header.Set("X-Forwarded-Proto", httphelpers.ForwardedProto(req))
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		return rewriteHermesProxyResponse(resp, proxyPath)
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, req *http.Request, err error) {
		log.Warn("NemoHermes visualizer proxy request failed", "target", target.String(), "path", targetPath, "error", err)
		http.Error(w, "NemoHermes dashboard proxy is not reachable", http.StatusBadGateway)
	}
	proxy.ServeHTTP(w, req)
}

func rewriteHermesProxyResponse(resp *http.Response, proxyPath string) error {
	return rewriteDashboardProxyResponse(resp, proxyPath, rewriteHermesHTML, true)
}

func rewriteDashboardProxyResponse(resp *http.Response, proxyPath string, rewriteHTML func([]byte, string) []byte, dedupePaths bool) error {
	httphelpers.RewriteHeaders(resp, proxyPath)
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if !strings.Contains(contentType, "text/html") && !strings.Contains(contentType, "text/css") {
		return nil
	}
	originalBody := resp.Body
	body, err := io.ReadAll(io.LimitReader(originalBody, maxHermesProxyRewriteResponseBytes+1))
	if err != nil {
		_ = originalBody.Close()
		return err
	}
	if int64(len(body)) > maxHermesProxyRewriteResponseBytes {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{
			Reader: io.MultiReader(bytes.NewReader(body), originalBody),
			Closer: originalBody,
		}
		return nil
	}
	_ = originalBody.Close()
	if strings.Contains(contentType, "text/html") {
		body = rewriteHTML(body, proxyPath)
	}
	if strings.Contains(contentType, "text/css") {
		body = rewriteHermesCSS(body, proxyPath)
	}
	if dedupePaths {
		body = dedupeHermesProxyPath(body, proxyPath)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	resp.Header.Del("ETag")
	resp.Header.Del("Content-MD5")
	return nil
}

// Rewrite tag attributes only. Inline script bytes remain unchanged because
// OpenClaw's CSP authenticates its bootstrap scripts with SHA-256 hashes.
func rewriteOpenClawHTML(body []byte, proxyPath string) []byte {
	proxyPath = normalizeProxyPath(proxyPath)
	var out bytes.Buffer
	tokenizer := html.NewTokenizer(bytes.NewReader(body))
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			if tokenizer.Err() != io.EOF {
				return body
			}
			return out.Bytes()
		}
		raw := append([]byte(nil), tokenizer.Raw()...)
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			out.Write(raw)
			continue
		}
		token := tokenizer.Token()
		changed := false
		for i := range token.Attr {
			attr := &token.Attr[i]
			if attr.Key == "data-openclaw-control-ui-base-path" {
				attr.Val = strings.TrimRight(proxyPath, "/")
				changed = true
			}
			if attr.Key != "src" && attr.Key != "href" && attr.Key != "action" {
				continue
			}
			if strings.HasPrefix(attr.Val, "/") && !strings.HasPrefix(attr.Val, "//") && !httphelpers.PathHasPrefix(attr.Val, proxyPath) {
				attr.Val = strings.TrimRight(proxyPath, "/") + attr.Val
				changed = true
			}
		}
		if changed {
			out.WriteString(token.String())
		} else {
			out.Write(raw)
		}
	}
}

func rewriteHermesHTML(body []byte, proxyPath string) []byte {
	proxyPath = normalizeProxyPath(proxyPath)
	replacements := [][2]string{
		{`src="/`, `src="` + proxyPath},
		{`href="/`, `href="` + proxyPath},
		{`action="/`, `action="` + proxyPath},
		{`src='/`, `src='` + proxyPath},
		{`href='/`, `href='` + proxyPath},
		{`action='/`, `action='` + proxyPath},
		{`<base href="/">`, `<base href="` + proxyPath + `">`},
		{`<base href='/'>`, `<base href='` + proxyPath + `'>`},
	}
	for _, replacement := range replacements {
		body = bytes.ReplaceAll(body, []byte(replacement[0]), []byte(replacement[1]))
	}
	return body
}

func rewriteHermesCSS(body []byte, proxyPath string) []byte {
	proxyPath = normalizeProxyPath(proxyPath)
	replacements := [][2]string{
		{`url(/`, `url(` + proxyPath},
		{`url("/`, `url("` + proxyPath},
		{`url('/`, `url('` + proxyPath},
	}
	for _, replacement := range replacements {
		body = bytes.ReplaceAll(body, []byte(replacement[0]), []byte(replacement[1]))
	}
	return body
}

func (h *openClawRouteRedirectHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if isWebSocketUpgrade(req) {
		newOpenClawProxyHandler(h.conf).ServeHTTP(w, req)
		return
	}

	proxyPath := NormalizeOpenClawProxyConfig(h.conf).Path
	targetPath := strings.TrimRight(proxyPath, "/") + req.URL.Path
	if req.URL.RawQuery != "" {
		targetPath += "?" + req.URL.RawQuery
	}
	http.Redirect(w, req, targetPath, http.StatusTemporaryRedirect)
}

func shouldProxyOpenClawRelativeRequest(req *http.Request, proxyPath string) bool {
	if req == nil || req.URL == nil {
		return false
	}
	path := req.URL.Path
	if path == "" {
		path = "/"
	}
	proxyPath = normalizeProxyPath(proxyPath)
	if httphelpers.PathHasPrefix(path, proxyPath) || isVisualizerOwnedPath(path) {
		return false
	}
	return isWebSocketUpgrade(req) && requestRefererPathHasPrefix(req, proxyPath)
}

// Hermes loads regular assets and client-side routes from absolute paths, so it
// intentionally does not require OpenClaw's WebSocket upgrade check. A same-host
// Referer under the proxy path can route these requests; visualizer-owned and
// explicit proxy paths are still excluded before that Referer match.
func shouldProxyHermesRelativeRequest(req *http.Request, proxyPath string) bool {
	if req == nil || req.URL == nil {
		return false
	}
	path := req.URL.Path
	if path == "" {
		path = "/"
	}
	proxyPath = normalizeProxyPath(proxyPath)
	if httphelpers.PathHasPrefix(path, proxyPath) || isVisualizerOwnedPath(path) {
		return false
	}
	return requestRefererPathHasPrefix(req, proxyPath)
}

func requestRefererPathHasPrefix(req *http.Request, prefix string) bool {
	referer := strings.TrimSpace(req.Header.Get("Referer"))
	if referer == "" {
		return false
	}
	u, err := url.Parse(referer)
	if err != nil || u.Host == "" {
		return false
	}
	if !sameRequestHost(req, u.Host) {
		return false
	}
	return httphelpers.PathHasPrefix(u.Path, prefix)
}

func sameRequestHost(req *http.Request, host string) bool {
	return strings.EqualFold(strings.TrimSpace(req.Host), strings.TrimSpace(host))
}

func isVisualizerOwnedPath(path string) bool {
	switch path {
	case "/", "/task-report.json", "/stats.json", "/visualizer-config.json", "/api/tasks/retry", "/api/engine/status", "/api/workspace-reports":
		return true
	}
	return strings.HasPrefix(path, "/api/workspace-reports/") || strings.HasPrefix(path, "/docs/") || strings.HasPrefix(path, "/proxy/")
}

func isWebSocketUpgrade(req *http.Request) bool {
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

func dedupeHermesProxyPath(body []byte, proxyPath string) []byte {
	proxyPath = normalizeProxyPath(proxyPath)
	doubleProxyPath := proxyPath + strings.TrimPrefix(proxyPath, "/")
	return bytes.ReplaceAll(body, []byte(doubleProxyPath), []byte(proxyPath))
}

func normalizeProxyPath(path string) string {
	return httphelpers.NormalizePath(path, defaultOpenClawProxyPath)
}
