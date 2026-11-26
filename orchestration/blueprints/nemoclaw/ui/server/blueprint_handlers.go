// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import "net/http"

func registerNemoclawHandlers(m *http.ServeMux, conf Config) error {
	openClawProxy := NormalizeOpenClawProxyConfig(conf.OpenClawProxy)
	if openClawProxy.Enabled == nil || *openClawProxy.Enabled {
		registerOpenClawProxyHandlers(m, openClawProxy)
	}
	hermesProxy := NormalizeHermesProxyConfig(conf.HermesProxy)
	hermesProxyEnabled := hermesProxy.Enabled == nil || *hermesProxy.Enabled
	if hermesProxyEnabled {
		registerHermesProxyHandlers(m, hermesProxy)
	}
	return nil
}

func wrapNemoclawHandler(handler http.Handler, conf Config) http.Handler {
	openClawProxy := NormalizeOpenClawProxyConfig(conf.OpenClawProxy)
	hermesProxy := NormalizeHermesProxyConfig(conf.HermesProxy)
	hermesProxyEnabled := hermesProxy.Enabled == nil || *hermesProxy.Enabled
	if openClawProxy.Enabled == nil || *openClawProxy.Enabled {
		handler = newOpenClawRelativePathFallbackHandler(handler, openClawProxy)
	}
	if hermesProxyEnabled {
		handler = newHermesRelativePathFallbackHandler(handler, hermesProxy)
	}
	return handler
}
