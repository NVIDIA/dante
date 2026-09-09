// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/tasks"
)

const maxStratumSIMProxyRewriteBytes = 2 << 20

func registerStratumSIMProxyHandler(m *http.ServeMux, conf tasks.VisualizerHTTPProxyConfig) {
	m.Handle(normalizeHandlerPath(conf.Path), &httpEndpointProxyHandler{
		conf: conf, serviceName: "StratumSIM API", modifyResponse: rewriteStratumSIMResponse,
	})
}

func rewriteStratumSIMResponse(resp *http.Response, proxyPath string) error {
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if !strings.Contains(contentType, "text/html") &&
		!strings.Contains(contentType, "javascript") {
		return nil
	}
	originalBody := resp.Body
	body, err := io.ReadAll(io.LimitReader(originalBody, maxStratumSIMProxyRewriteBytes+1))
	if err != nil {
		_ = originalBody.Close()
		return err
	}
	if len(body) > maxStratumSIMProxyRewriteBytes {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{Reader: io.MultiReader(bytes.NewReader(body), originalBody), Closer: originalBody}
		return nil
	}
	_ = originalBody.Close()
	prefix := strings.TrimRight(normalizeProxyPath(proxyPath), "/")
	replacements := [][2]string{
		{`href="/`, `href="` + prefix + `/`},
		{`src="/`, `src="` + prefix + `/`},
		{`action="/`, `action="` + prefix + `/`},
		{`href='/`, `href='` + prefix + `/`},
		{`src='/`, `src='` + prefix + `/`},
		{`action='/`, `action='` + prefix + `/`},
		{`url: "/`, `url: "` + prefix + `/`},
		{`url: '/`, `url: '` + prefix + `/`},
		{`url:"/`, `url:"` + prefix + `/`},
		{`url:'/`, `url:'` + prefix + `/`},
		{`"url": "/`, `"url": "` + prefix + `/`},
		{`'url': '/`, `'url': '` + prefix + `/`},
		{`window.location.origin + "/`, `window.location.origin + "` + prefix + `/`},
		{`window.location.origin + '/`, `window.location.origin + '` + prefix + `/`},
	}
	for _, replacement := range replacements {
		body = bytes.ReplaceAll(body, []byte(replacement[0]), []byte(replacement[1]))
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return nil
}
