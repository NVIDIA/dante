// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"net/http"
	"strings"

	simvisualizer "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/visualizer"

	"github.com/nvidia/dante/src/dante/tasks"
)

// NormalizeStratumSIMProxyConfig applies proxy wiring defaults.
// Simulator policy belongs to the optional plugin.
func NormalizeStratumSIMProxyConfig(conf tasks.VisualizerHTTPProxyConfig) tasks.VisualizerHTTPProxyConfig {
	return normalizeHTTPProxyConfig(conf, simvisualizer.DefaultPath, simvisualizer.DefaultPort)
}

func StratumSIMProxyURL(conf tasks.WorkflowConfig) string {
	proxyURL := httpProxyURL(conf, NormalizeStratumSIMProxyConfig(conf.Global.Visualizer.StratumSIMProxy))
	return strings.TrimRight(proxyURL, "/") + simvisualizer.DocumentationPath
}

func registerStratumSIMProxyHandler(m *http.ServeMux, conf tasks.VisualizerHTTPProxyConfig) {
	m.Handle(normalizeHandlerPath(conf.Path), &httpEndpointProxyHandler{
		conf: conf, serviceName: "StratumSIM API", modifyResponse: simvisualizer.RewriteResponse,
	})
}
