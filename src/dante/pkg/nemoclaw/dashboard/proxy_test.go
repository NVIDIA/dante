// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dashboard

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestNormalizeOpenClawProxyConfigAppliesDefaults(t *testing.T) {
	conf := NormalizeOpenClawProxyConfig(OpenClawConfig{})

	assert.Assert(t, conf.Enabled != nil)
	assert.Equal(t, *conf.Enabled, true)
	assert.Equal(t, conf.Path, "/proxy/openclaw/")
	assert.Equal(t, conf.LocalHost, "127.0.0.1")
	assert.Equal(t, conf.LocalPort, 18789)
}

func TestNormalizeHermesProxyConfigAppliesDefaults(t *testing.T) {
	conf := NormalizeHermesProxyConfig(HermesConfig{})

	assert.Assert(t, conf.Enabled != nil)
	assert.Equal(t, *conf.Enabled, true)
	assert.Equal(t, conf.Path, "/proxy/nemohermes/")
	assert.Equal(t, conf.LocalHost, "127.0.0.1")
	assert.Equal(t, conf.LocalPort, 19119)
}

func TestOpenClawProxyRewritesToConfiguredLocalTarget(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/assets/index.js")
		assert.Equal(t, req.URL.RawQuery, "v=1")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	handler := newOpenClawProxyHandler(OpenClawConfig{
		Path:      "/proxy/openclaw/",
		LocalHost: host,
		LocalPort: port,
	})
	req := httptest.NewRequest(http.MethodGet, "/proxy/openclaw/assets/index.js?v=1", nil)
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusOK)
	assert.Equal(t, resp.Body.String(), "ok")
}

func TestHermesProxySubpathRewritesToConfiguredDashboardTarget(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/assets/dashboard.js")
		assert.Equal(t, req.URL.RawQuery, "v=1")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	handler := newHermesProxyHandler(HermesConfig{
		Path:      "/proxy/nemohermes/",
		LocalHost: host,
		LocalPort: port,
	})
	req := httptest.NewRequest(http.MethodGet, "/proxy/nemohermes/assets/dashboard.js?v=1", nil)
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusOK)
	assert.Equal(t, resp.Body.String(), "ok")
}

func TestHermesProxyRootRewritesToConfiguredLocalTarget(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/")
		assert.Equal(t, req.URL.RawQuery, "view=dashboard")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("dashboard"))
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	handler := newHermesProxyHandler(HermesConfig{
		Path:      "/proxy/nemohermes/",
		LocalHost: host,
		LocalPort: port,
	})
	req := httptest.NewRequest(http.MethodGet, "/proxy/nemohermes/?view=dashboard", nil)
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusOK)
	assert.Equal(t, resp.Body.String(), "dashboard")
}

func TestHermesProxyRewritesHTMLAssetReferences(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<html><head><script src="/assets/app.js"></script><script src="/proxy/nemohermes/already.js"></script><link href="/assets/app.css" rel="stylesheet"></head><body><form action="/tasks"></form></body></html>`))
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	handler := newHermesProxyHandler(HermesConfig{
		Path:      "/proxy/nemohermes/",
		LocalHost: host,
		LocalPort: port,
	})
	req := httptest.NewRequest(http.MethodGet, "/proxy/nemohermes/", nil)
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusOK)
	assert.Assert(t, strings.Contains(resp.Body.String(), `src="/proxy/nemohermes/assets/app.js"`))
	assert.Assert(t, strings.Contains(resp.Body.String(), `src="/proxy/nemohermes/already.js"`))
	assert.Assert(t, !strings.Contains(resp.Body.String(), `/proxy/nemohermes/proxy/nemohermes/`))
	assert.Assert(t, strings.Contains(resp.Body.String(), `href="/proxy/nemohermes/assets/app.css"`))
	assert.Assert(t, strings.Contains(resp.Body.String(), `action="/proxy/nemohermes/tasks"`))
}

func TestHermesProxyRewritesCSSAbsoluteURLs(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/assets/app.css")
		w.Header().Set("Content-Type", "text/css")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`.icon{background:url(/assets/icon.svg)}.font{src:url('/fonts/app.woff2')}`))
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	handler := newHermesProxyHandler(HermesConfig{
		Path:      "/proxy/nemohermes/",
		LocalHost: host,
		LocalPort: port,
	})
	req := httptest.NewRequest(http.MethodGet, "/proxy/nemohermes/assets/app.css", nil)
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusOK)
	assert.Assert(t, strings.Contains(resp.Body.String(), `url(/proxy/nemohermes/assets/icon.svg)`))
	assert.Assert(t, strings.Contains(resp.Body.String(), `url('/proxy/nemohermes/fonts/app.woff2')`))
}

func TestHermesProxyRewritePassesThroughOversizedTextResponse(t *testing.T) {
	body := bytes.Repeat([]byte("a"), maxHermesProxyRewriteResponseBytes+1)
	resp := &http.Response{
		Header:        http.Header{"Content-Type": []string{"text/html"}, "Content-Length": []string{strconv.Itoa(len(body))}},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
	}

	err := rewriteHermesProxyResponse(resp, "/proxy/nemohermes/")

	assert.NilError(t, err)
	assert.Equal(t, resp.ContentLength, int64(len(body)))
	assert.Equal(t, resp.Header.Get("Content-Length"), strconv.Itoa(len(body)))
	rewritten, err := io.ReadAll(resp.Body)
	assert.NilError(t, err)
	assert.Assert(t, bytes.Equal(rewritten, body))
}

func TestHermesProxyRewritesRedirectAndCookieRootPaths(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Location", "/login")
		w.Header().Add("Set-Cookie", "session=abc; Path=/; HttpOnly")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	handler := newHermesProxyHandler(HermesConfig{
		Path:      "/proxy/nemohermes/",
		LocalHost: host,
		LocalPort: port,
	})
	req := httptest.NewRequest(http.MethodGet, "/proxy/nemohermes/session", nil)
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusTemporaryRedirect)
	assert.Equal(t, resp.Header().Get("Location"), "/proxy/nemohermes/login")
	assert.Equal(t, resp.Header().Get("Set-Cookie"), "session=abc; Path=/proxy/nemohermes; HttpOnly")
}

func TestOpenClawProxyPreservesAbsoluteOpenClawPaths(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/__openclaw/control-ui-config.json")
		assert.Equal(t, req.URL.RawQuery, "v=1")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	handler := newOpenClawProxyHandler(OpenClawConfig{
		Path:      "/proxy/openclaw/",
		LocalHost: host,
		LocalPort: port,
	})
	req := httptest.NewRequest(http.MethodGet, "/__openclaw/control-ui-config.json?v=1", nil)
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusOK)
	assert.Equal(t, resp.Body.String(), "ok")
}

func testServerHostPort(t *testing.T, rawURL string) (string, int) {
	t.Helper()
	u, err := http.NewRequest(http.MethodGet, rawURL, nil)
	assert.NilError(t, err)
	host := u.URL.Hostname()
	port, err := strconv.Atoi(u.URL.Port())
	assert.NilError(t, err)
	return host, port
}

func TestOpenClawHTMLScopesAssetsWithoutChangingBootstrapScripts(t *testing.T) {
	const inline = `const example = '<img src="/leave-script-text-alone">';`
	const document = `<!doctype html><html data-openclaw-control-ui-base-path=""><head><script>` + inline + `</script><script type="module" src="/assets/index.js"></script><link rel="modulepreload" href="/assets/chunk.js"><link rel="icon" href='/favicon.svg'><link rel="stylesheet" href="//cdn.example/style.css"><link href="https://example.com/docs"><link href="/proxy/openclaw/assets/already.css"></head></html>`
	rewritten := string(rewriteOpenClawHTML([]byte(document), "/proxy/openclaw/"))
	for _, expected := range []string{
		`data-openclaw-control-ui-base-path="/proxy/openclaw"`,
		`src="/proxy/openclaw/assets/index.js"`,
		`href="/proxy/openclaw/assets/chunk.js"`,
		`href="/proxy/openclaw/favicon.svg"`,
		`href="//cdn.example/style.css"`,
		`href="https://example.com/docs"`,
		`href="/proxy/openclaw/assets/already.css"`,
		`<script>` + inline + `</script>`,
	} {
		assert.Assert(t, strings.Contains(rewritten, expected), expected)
	}
	assert.Equal(t, string(rewriteOpenClawHTML([]byte(rewritten), "/proxy/openclaw/")), rewritten)
}

func TestOpenClawProxyServesRewrittenAssetsAndPreservesCSP(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, r.Header.Get("X-Forwarded-Prefix"), "/proxy/openclaw")
		assert.Assert(t, !strings.Contains(r.Header.Get("Accept-Encoding"), "br"))
		if r.URL.Path == "/assets/index.js" {
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, "customElements.define('openclaw-app', class extends HTMLElement {});")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Security-Policy", "script-src 'self' 'sha256-preserved'")
		w.Header().Set("ETag", `"upstream-etag"`)
		io.WriteString(w, `<html data-openclaw-control-ui-base-path=""><script>const exact="/proxy/openclaw/proxy/openclaw/";</script><script type="module" src="/assets/index.js"></script></html>`)
	}))
	defer upstream.Close()
	host, port := testServerHostPort(t, upstream.URL)
	handler := newOpenClawProxyHandler(OpenClawConfig{LocalHost: host, LocalPort: port})
	req := httptest.NewRequest(http.MethodGet, "/proxy/openclaw/", nil)
	req.Header.Set("Accept-Encoding", "gzip, br")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	assert.Equal(t, response.Code, 200)
	assert.Assert(t, strings.Contains(response.Body.String(), `src="/proxy/openclaw/assets/index.js"`))
	assert.Equal(t, response.Header().Get("Content-Security-Policy"), "script-src 'self' 'sha256-preserved'")
	assert.Equal(t, response.Header().Get("ETag"), "")
	assert.Assert(t, strings.Contains(response.Body.String(), `<script>const exact="/proxy/openclaw/proxy/openclaw/";</script>`))
	assert.Equal(t, response.Header().Get("Content-Length"), strconv.Itoa(response.Body.Len()))
	asset := httptest.NewRecorder()
	handler.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/proxy/openclaw/assets/index.js", nil))
	assert.Equal(t, asset.Code, 200)
	assert.Equal(t, asset.Header().Get("Content-Type"), "text/javascript")
}

func TestOpenClawWebSocketBasePathDoesNotRedirect(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, r.URL.Path, "/")
		assert.Equal(t, r.Header.Get("Upgrade"), "websocket")
		// Distinct response proves the upgrade reached upstream rather than ServeMux's
		// trailing-slash redirect, which browsers cannot follow for WebSockets.
		w.WriteHeader(http.StatusUpgradeRequired)
	}))
	defer upstream.Close()
	host, port := testServerHostPort(t, upstream.URL)
	mux := http.NewServeMux()
	RegisterOpenClawProxyHandlers(mux, OpenClawConfig{LocalHost: host, LocalPort: port})
	for _, path := range []string{"/proxy/openclaw", "/proxy/openclaw/"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, req)
		assert.Equal(t, response.Code, http.StatusUpgradeRequired)
		assert.Equal(t, response.Header().Get("Location"), "")
	}
}
