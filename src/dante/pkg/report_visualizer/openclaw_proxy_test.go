// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestOpenClawProxyURLUsesDeclarativeVisualizerConfig(t *testing.T) {
	workflowConf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			Visualizer: tasks.VisualizerConfig{
				Host: "0.0.0.0",
				Port: 8888,
				OpenClawProxy: tasks.VisualizerOpenClawProxyConfig{
					Path: "/openclaw/",
				},
			},
		},
	}

	u := OpenClawProxyURL(workflowConf, "token-value")

	assert.Equal(t, u, "http://127.0.0.1:8888/openclaw/#token=token-value")
}

func TestNormalizeOpenClawProxyConfigAppliesDefaults(t *testing.T) {
	conf := NormalizeOpenClawProxyConfig(tasks.VisualizerOpenClawProxyConfig{})

	assert.Assert(t, conf.Enabled != nil)
	assert.Equal(t, *conf.Enabled, true)
	assert.Equal(t, conf.Path, "/proxy/openclaw/")
	assert.Equal(t, conf.LocalHost, "127.0.0.1")
	assert.Equal(t, conf.LocalPort, 18789)
}

func TestHermesProxyURLUsesDeclarativeVisualizerConfig(t *testing.T) {
	workflowConf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			Visualizer: tasks.VisualizerConfig{
				Host: "0.0.0.0",
				Port: 8888,
				HermesProxy: tasks.VisualizerHermesProxyConfig{
					Path: "/nemohermes/",
				},
			},
		},
	}

	u := HermesProxyURL(workflowConf)

	assert.Equal(t, u, "http://127.0.0.1:8888/nemohermes/")
}

func TestNormalizeHermesProxyConfigAppliesDefaults(t *testing.T) {
	conf := NormalizeHermesProxyConfig(tasks.VisualizerHermesProxyConfig{})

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
	handler := newOpenClawProxyHandler(tasks.VisualizerOpenClawProxyConfig{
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
	handler := newHermesProxyHandler(tasks.VisualizerHermesProxyConfig{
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
	handler := newHermesProxyHandler(tasks.VisualizerHermesProxyConfig{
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
	handler := newHermesProxyHandler(tasks.VisualizerHermesProxyConfig{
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
	handler := newHermesProxyHandler(tasks.VisualizerHermesProxyConfig{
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

func TestHermesProxyRegisteredOnVisualizerServer(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/status")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hermes"))
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	s, err := NewServer(Config{
		UseLiveReport: true,
		HermesProxy: tasks.VisualizerHermesProxyConfig{
			Path:      "/proxy/nemohermes/",
			LocalHost: host,
			LocalPort: port,
		},
		AllowedRetryTasks: []string{"deploy-nemohermes", "deploy-nemoclaw"},
		RunTasksCallback:  func([]string) {},
	})
	assert.NilError(t, err)
	testServer := httptest.NewServer(s.server.Handler)
	t.Cleanup(testServer.Close)

	resp, err := http.Get(testServer.URL + "/proxy/nemohermes/status")
	assert.NilError(t, err)
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	assert.NilError(t, err)

	assert.Equal(t, resp.StatusCode, http.StatusOK)
	assert.Equal(t, string(body), "hermes")
}

func TestHermesRelativeAssetRequestFromDashboardRefererRoutesToDashboardTarget(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/assets/dashboard.js")
		assert.Equal(t, req.URL.RawQuery, "v=1")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hermes asset"))
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	s, err := NewServer(Config{
		UseLiveReport: true,
		HermesProxy: tasks.VisualizerHermesProxyConfig{
			Path:      "/proxy/nemohermes/",
			LocalHost: host,
			LocalPort: port,
		},
		AllowedRetryTasks: []string{"deploy-nemohermes", "deploy-nemoclaw"},
		RunTasksCallback:  func([]string) {},
	})
	assert.NilError(t, err)
	testServer := httptest.NewServer(s.server.Handler)
	t.Cleanup(testServer.Close)

	req, err := http.NewRequest(http.MethodGet, testServer.URL+"/assets/dashboard.js?v=1", nil)
	assert.NilError(t, err)
	req.Header.Set("Referer", testServer.URL+"/proxy/nemohermes/")
	resp, err := testServer.Client().Do(req)
	assert.NilError(t, err)
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	assert.NilError(t, err)

	assert.Equal(t, resp.StatusCode, http.StatusOK)
	assert.Equal(t, string(body), "hermes asset")
}

func TestHermesRelativeAPIRequestDoesNotFallThroughToOpenClawAPIProxy(t *testing.T) {
	hermesUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/api/dashboard/state")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hermes api"))
	}))
	t.Cleanup(hermesUpstream.Close)
	openClawRequests := atomic.Int32{}
	openClawUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		openClawRequests.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("openclaw api"))
	}))
	t.Cleanup(openClawUpstream.Close)

	hermesHost, hermesPort := testServerHostPort(t, hermesUpstream.URL)
	openClawHost, openClawPort := testServerHostPort(t, openClawUpstream.URL)
	s, err := NewServer(Config{
		UseLiveReport: true,
		OpenClawProxy: tasks.VisualizerOpenClawProxyConfig{
			Path:      "/proxy/openclaw/",
			LocalHost: openClawHost,
			LocalPort: openClawPort,
		},
		HermesProxy: tasks.VisualizerHermesProxyConfig{
			Path:      "/proxy/nemohermes/",
			LocalHost: hermesHost,
			LocalPort: hermesPort,
		},
		AllowedRetryTasks: []string{"deploy-nemohermes", "deploy-nemoclaw"},
		RunTasksCallback:  func([]string) {},
	})
	assert.NilError(t, err)
	testServer := httptest.NewServer(s.server.Handler)
	t.Cleanup(testServer.Close)

	req, err := http.NewRequest(http.MethodGet, testServer.URL+"/api/dashboard/state", nil)
	assert.NilError(t, err)
	req.Header.Set("Referer", testServer.URL+"/proxy/nemohermes/")
	resp, err := testServer.Client().Do(req)
	assert.NilError(t, err)
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	assert.NilError(t, err)

	assert.Equal(t, resp.StatusCode, http.StatusOK)
	assert.Equal(t, string(body), "hermes api")
	assert.Equal(t, openClawRequests.Load(), int32(0))
}

func TestHermesRefererDoesNotProxyVisualizerOwnedAPI(t *testing.T) {
	var upstreamRequests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		upstreamRequests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	retried := make(chan []string, 1)
	host, port := testServerHostPort(t, upstream.URL)
	s, err := NewServer(Config{
		UseLiveReport: true,
		HermesProxy: tasks.VisualizerHermesProxyConfig{
			Path:      "/proxy/nemohermes/",
			LocalHost: host,
			LocalPort: port,
		},
		AllowedRetryTasks: []string{"deploy-nemohermes", "deploy-nemoclaw"},
		RunTasksCallback: func(tasks []string) {
			retried <- tasks
		},
	})
	assert.NilError(t, err)
	testServer := httptest.NewServer(s.server.Handler)
	t.Cleanup(testServer.Close)

	req, err := http.NewRequest(http.MethodPost, testServer.URL+"/api/tasks/retry", bytes.NewBufferString(`{"tasks":["deploy-nemohermes"]}`))
	assert.NilError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", testServer.URL+"/proxy/nemohermes/")
	resp, err := testServer.Client().Do(req)
	assert.NilError(t, err)
	resp.Body.Close()

	assert.Equal(t, resp.StatusCode, http.StatusOK)
	assert.DeepEqual(t, <-retried, []string{"deploy-nemohermes"})
	assert.Equal(t, upstreamRequests.Load(), int32(0))
}

func TestHermesProxyRewritesRedirectAndCookieRootPaths(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Location", "/login")
		w.Header().Add("Set-Cookie", "session=abc; Path=/; HttpOnly")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	handler := newHermesProxyHandler(tasks.VisualizerHermesProxyConfig{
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
	handler := newOpenClawProxyHandler(tasks.VisualizerOpenClawProxyConfig{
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

func TestOpenClawAbsoluteAliasesRouteToProxyTarget(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(req.URL.RequestURI()))
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	s, err := NewServer(Config{
		UseLiveReport: true,
		OpenClawProxy: tasks.VisualizerOpenClawProxyConfig{
			Path:      "/proxy/openclaw/",
			LocalHost: host,
			LocalPort: port,
		},
		AllowedRetryTasks: []string{"deploy-nemohermes", "deploy-nemoclaw"},
		RunTasksCallback:  func([]string) {},
	})
	assert.NilError(t, err)
	testServer := httptest.NewServer(s.server.Handler)
	t.Cleanup(testServer.Close)

	for _, path := range []string{
		"/__openclaw/control-ui-config.json?token=redacted",
		"/__openclaw__/assistant-media?id=1",
		"/api/chat/media/outgoing/file.png",
		"/chat",
		"/chat/session-1",
	} {
		resp, err := http.Get(testServer.URL + path)
		assert.NilError(t, err)
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		assert.NilError(t, err)
		assert.Equal(t, resp.StatusCode, http.StatusOK)
		assert.Equal(t, string(body), path)
	}
}

func TestOpenClawAbsoluteRoutesRedirectUnderProxyPath(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	host, port := testServerHostPort(t, upstream.URL)
	s, err := NewServer(Config{
		UseLiveReport: true,
		OpenClawProxy: tasks.VisualizerOpenClawProxyConfig{
			Path:      "/proxy/openclaw/",
			LocalHost: host,
			LocalPort: port,
		},
		AllowedRetryTasks: []string{"deploy-nemohermes", "deploy-nemoclaw"},
		RunTasksCallback:  func([]string) {},
	})
	assert.NilError(t, err)
	testServer := httptest.NewServer(s.server.Handler)
	t.Cleanup(testServer.Close)

	client := testServer.Client()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Get(testServer.URL + "/chat/session-1?view=compact")
	assert.NilError(t, err)
	resp.Body.Close()

	assert.Equal(t, resp.StatusCode, http.StatusTemporaryRedirect)
	assert.Equal(t, resp.Header.Get("Location"), "/proxy/openclaw/chat/session-1?view=compact")
}

func TestOpenClawRouteWebSocketUpgradeProxiesWithoutRedirect(t *testing.T) {
	upstream := newEchoWebSocketServer(t, "/communication/ws")
	host, port := testServerHostPort(t, upstream.URL)
	s, err := NewServer(Config{
		UseLiveReport: true,
		OpenClawProxy: tasks.VisualizerOpenClawProxyConfig{
			Path:      "/proxy/openclaw/",
			LocalHost: host,
			LocalPort: port,
		},
		AllowedRetryTasks: []string{"deploy-nemohermes", "deploy-nemoclaw"},
		RunTasksCallback:  func([]string) {},
	})
	assert.NilError(t, err)
	testServer := httptest.NewServer(s.server.Handler)
	t.Cleanup(testServer.Close)

	conn := dialTestWebSocket(t, testServer.URL+"/communication/ws", nil)
	defer conn.Close()

	assert.NilError(t, conn.WriteMessage(websocket.TextMessage, []byte("ping")))
	_, payload, err := conn.ReadMessage()
	assert.NilError(t, err)
	assert.Equal(t, string(payload), "echo:ping")
}

func TestOpenClawRefererWebSocketFallbackProxiesUnknownPath(t *testing.T) {
	upstream := newEchoWebSocketServer(t, "/ws")
	host, port := testServerHostPort(t, upstream.URL)
	s, err := NewServer(Config{
		UseLiveReport: true,
		OpenClawProxy: tasks.VisualizerOpenClawProxyConfig{
			Path:      "/proxy/openclaw/",
			LocalHost: host,
			LocalPort: port,
		},
		AllowedRetryTasks: []string{"deploy-nemohermes", "deploy-nemoclaw"},
		RunTasksCallback:  func([]string) {},
	})
	assert.NilError(t, err)
	testServer := httptest.NewServer(s.server.Handler)
	t.Cleanup(testServer.Close)

	header := http.Header{}
	header.Set("Referer", testServer.URL+"/proxy/openclaw/")
	conn := dialTestWebSocket(t, testServer.URL+"/ws", header)
	defer conn.Close()

	assert.NilError(t, conn.WriteMessage(websocket.TextMessage, []byte("fallback")))
	_, payload, err := conn.ReadMessage()
	assert.NilError(t, err)
	assert.Equal(t, string(payload), "echo:fallback")
}

func TestOpenClawAPIAliasDoesNotOverrideVisualizerRetryAPI(t *testing.T) {
	var upstreamRequests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		upstreamRequests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	retried := make(chan []string, 1)
	host, port := testServerHostPort(t, upstream.URL)
	s, err := NewServer(Config{
		UseLiveReport: true,
		OpenClawProxy: tasks.VisualizerOpenClawProxyConfig{
			Path:      "/proxy/openclaw/",
			LocalHost: host,
			LocalPort: port,
		},
		AllowedRetryTasks: []string{"deploy-nemohermes", "deploy-nemoclaw"},
		RunTasksCallback: func(tasks []string) {
			retried <- tasks
		},
	})
	assert.NilError(t, err)
	testServer := httptest.NewServer(s.server.Handler)
	t.Cleanup(testServer.Close)

	resp, err := http.Post(testServer.URL+"/api/tasks/retry", "application/json", bytes.NewBufferString(`{"tasks":["deploy-nemoclaw"]}`))
	assert.NilError(t, err)
	resp.Body.Close()
	assert.Equal(t, resp.StatusCode, http.StatusOK)
	assert.DeepEqual(t, <-retried, []string{"deploy-nemoclaw"})
	assert.Equal(t, upstreamRequests.Load(), int32(0))
}

func TestForwardedProtoPrefersIncomingForwardedHeader(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://example.test/", nil)
	req.Header.Set("X-Forwarded-Proto", "HTTPS, http")

	assert.Equal(t, forwardedProto(req), "https")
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

func newEchoWebSocketServer(t *testing.T, expectedPath string) *httptest.Server {
	t.Helper()
	upgrader := websocket.Upgrader{
		CheckOrigin: func(*http.Request) bool {
			return true
		},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, expectedPath)
		conn, err := upgrader.Upgrade(w, req, nil)
		assert.NilError(t, err)
		defer conn.Close()
		messageType, payload, err := conn.ReadMessage()
		assert.NilError(t, err)
		assert.NilError(t, conn.WriteMessage(messageType, []byte("echo:"+string(payload))))
	}))
	t.Cleanup(server.Close)
	return server
}

func dialTestWebSocket(t *testing.T, rawHTTPURL string, header http.Header) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(rawHTTPURL, "http")
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, resp, err := dialer.Dial(wsURL, header)
	if resp != nil {
		t.Cleanup(func() {
			_ = resp.Body.Close()
		})
	}
	assert.NilError(t, err)
	return conn
}
