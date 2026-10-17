// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"github.com/nvidia/dante/src/dante/pkg/proxy/httphelpers"
	"net/http"
)

func visualizerBrowserBaseURL(host string, port int) string {
	return httphelpers.BrowserBaseURL(host, port)
}
func normalizeHandlerPath(path string) string { return httphelpers.HandlerPath(path) }
func normalizeProxyPath(path string) string {
	return httphelpers.NormalizePath(path, "/proxy/openclaw/")
}
func netHostPort(host string, port int) string { return httphelpers.HostPort(host, port) }
func forwardedProto(req *http.Request) string  { return httphelpers.ForwardedProto(req) }
