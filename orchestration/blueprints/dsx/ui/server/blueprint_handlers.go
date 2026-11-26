// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"fmt"
	simvisualizer "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
	"net/http"
)

func registerDsxHandlers(m *http.ServeMux, conf Config) error {
	openAPIProxy := NormalizeOpenAPIProxyConfig(conf.OpenAPIProxy)
	if openAPIProxy.Enabled != nil && *openAPIProxy.Enabled {
		registerHTTPProxyHandler(m, openAPIProxy, "NICo OpenAPI")
	}
	if err := registerManagedVMs(m, conf); err != nil {
		return err
	}
	nicoUI := NormalizeNICoUIConfig(conf.NICoUI)
	if nicoUI.PreparedFilesRoot == "" {
		nicoUI.PreparedFilesRoot = conf.WorkspaceDir
	}
	nicoK8sProxy := NormalizeNICoKubernetesProxyConfig(conf.NICoK8sProxy)
	nicoRESTProxy := NormalizeNICoRESTProxyConfig(conf.NICoRESTProxy)
	keycloakProxy := NormalizeKeycloakProxyConfig(conf.KeycloakProxy)
	developmentTokens, err := newKeycloakDevelopmentTokenProvider(nicoUI.DevelopmentAuth, keycloakProxy)
	if err != nil {
		return err
	}
	if nicoUI.Enabled != nil && *nicoUI.Enabled {
		if err := validateNICoUIConfig(nicoUI); err != nil {
			return err
		}
		if nicoUI.DataMode != "mock" && (nicoRESTProxy.Enabled == nil || !*nicoRESTProxy.Enabled) {
			return fmt.Errorf("embedded NICo UI live mode requires the NICo REST proxy")
		}
		if nicoUI.KubernetesStatus != nil && *nicoUI.KubernetesStatus && (nicoK8sProxy.Enabled == nil || !*nicoK8sProxy.Enabled) {
			return fmt.Errorf("embedded NICo UI Kubernetes status requires the NICo Kubernetes proxy")
		}
		registerNICoUIHandlers(m, nicoUI, conf.Host)
	}
	if nicoUI.InstanceTerminal.Enabled != nil && *nicoUI.InstanceTerminal.Enabled && (nicoRESTProxy.Enabled == nil || !*nicoRESTProxy.Enabled) {
		return fmt.Errorf("DANTE instance SSH requires the NICo REST proxy")
	}
	if err := registerInstanceTerminal(m, conf); err != nil {
		return err
	}
	if nicoK8sProxy.Enabled != nil && *nicoK8sProxy.Enabled {
		registerNICoKubernetesProxyHandler(m, nicoK8sProxy)
	}
	if nicoRESTProxy.Enabled != nil && *nicoRESTProxy.Enabled {
		registerNICoRESTProxyHandler(m, nicoRESTProxy, developmentTokens)
	}
	temporalProxy := NormalizeTemporalProxyConfig(conf.TemporalProxy)
	if temporalProxy.Enabled != nil && *temporalProxy.Enabled {
		registerHTTPProxyHandler(m, temporalProxy, "NICo Temporal UI")
	}
	if keycloakProxy.Enabled != nil && *keycloakProxy.Enabled {
		registerHTTPProxyHandler(m, keycloakProxy, "NICo Keycloak")
	}
	stratumSIMProxy := NormalizeStratumSIMProxyConfig(conf.StratumSIMProxy)
	if stratumSIMProxy.Enabled != nil && *stratumSIMProxy.Enabled {
		registerStratumSIMProxyHandler(m, stratumSIMProxy)
	}
	return nil
}

func validateDsxEndpoints(conf Config) error {
	sim := NormalizeStratumSIMProxyConfig(conf.StratumSIMProxy)
	if sim.Enabled == nil || !*sim.Enabled {
		return nil
	}
	type endpoint struct {
		name    string
		enabled bool
		path    string
		port    int
	}
	proxies := []endpoint{}
	for _, proxy := range []struct {
		name string
		conf tasks.VisualizerHTTPProxyConfig
	}{
		{"NICo OpenAPI", NormalizeOpenAPIProxyConfig(conf.OpenAPIProxy)},
		{"NICo Kubernetes", NormalizeNICoKubernetesProxyConfig(conf.NICoK8sProxy)},
		{"NICo REST", NormalizeNICoRESTProxyConfig(conf.NICoRESTProxy)},
		{"NICo Temporal", NormalizeTemporalProxyConfig(conf.TemporalProxy)},
		{"NICo Keycloak", NormalizeKeycloakProxyConfig(conf.KeycloakProxy)},
		{"StratumSIM", NormalizeStratumSIMProxyConfig(conf.StratumSIMProxy)},
	} {
		if proxy.name == "StratumSIM" {
			if err := simvisualizer.ValidateHost(proxy.conf.Enabled != nil && *proxy.conf.Enabled, proxy.conf.LocalHost); err != nil {
				return err
			}
		}
		proxies = append(proxies, endpoint{proxy.name, proxy.conf.Enabled != nil && *proxy.conf.Enabled, proxy.conf.Path, proxy.conf.LocalPort})
	}
	owners := make(map[int]string, len(proxies))
	paths := make(map[string]string, len(proxies))
	if conf.Port > 0 {
		owners[conf.Port] = "Visualizer"
	}
	for _, proxy := range proxies {
		if !proxy.enabled {
			continue
		}
		if proxy.port < 1 || proxy.port > 65535 {
			return fmt.Errorf("%s proxy local port must be between 1 and 65535", proxy.name)
		}
		if owner, found := owners[proxy.port]; found {
			return fmt.Errorf("visualizer proxy local port %d is shared by %s and %s; enabled proxy ports must be distinct", proxy.port, owner, proxy.name)
		}
		owners[proxy.port] = proxy.name
		path := NormalizeHandlerPath(proxy.path)
		if owner, found := paths[path]; found {
			return fmt.Errorf("visualizer proxy path %s is shared by %s and %s; enabled proxy paths must be distinct", path, owner, proxy.name)
		}
		paths[path] = proxy.name
	}
	return nil
}
