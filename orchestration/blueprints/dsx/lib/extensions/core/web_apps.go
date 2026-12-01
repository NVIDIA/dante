// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"net/http"

	dsxworkshop "github.com/nvidia/dante/src/dante/pkg/dsx/workshop"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/pkg/web_host"
	"github.com/nvidia/dante/src/dante/tasks"
)

// Application composition belongs to the runner; applications do not import one another.
func newDsxWebHost(c tasks.WorkflowConfig, visualizer report_visualizer.Server) (web_host.Server, error) {
	v := c.Global.Visualizer
	conf := web_host.Config{Host: v.Host, Port: v.Port, Fallback: visualizer.Handler()}
	if c.Global.DSXWorkshop.Enabled == nil || !*c.Global.DSXWorkshop.Enabled {
		return web_host.NewServer(conf)
	}
	ui := report_visualizer.NormalizeNICoUIConfig(v.NICoUI)
	api := report_visualizer.NormalizeNICoRESTProxyConfig(v.NICoRESTProxy)
	services := map[string]dsxworkshop.Service{}
	conf.ReservedPaths = []string{"/docs/", "/api/", "/instance-ssh/", "/task-report.json", "/stats.json", "/visualizer-config.json"}
	for name, proxy := range map[string]tasks.VisualizerHTTPProxyConfig{
		"nico":       api,
		"stratumsim": report_visualizer.NormalizeStratumSIMProxyConfig(v.StratumSIMProxy),
		"kubernetes": report_visualizer.NormalizeNICoKubernetesProxyConfig(v.NICoK8sProxy),
		"keycloak":   report_visualizer.NormalizeKeycloakProxyConfig(v.KeycloakProxy),
		"temporal":   report_visualizer.NormalizeTemporalProxyConfig(v.TemporalProxy),
		"openapi":    report_visualizer.NormalizeOpenAPIProxyConfig(v.OpenAPIProxy),
	} {
		enabled := proxy.Enabled != nil && *proxy.Enabled
		services[name] = dsxworkshop.Service{Path: proxy.Path, Enabled: enabled}
		if enabled {
			conf.ReservedPaths = append(conf.ReservedPaths, proxy.Path)
		}
	}
	if ui.Enabled != nil && *ui.Enabled {
		conf.ReservedPaths = append(conf.ReservedPaths, ui.Path)
	}
	workshopConfig := dsxworkshop.Config{
		Workshop: c.Global.DSXWorkshop, Organization: ui.Organization, InfrastructurePath: ui.Path,
		APIBasePath: api.Path, Services: services, MirageRouterID: c.Tasks.DeployMirage.Router.RouterID,
	}
	if rack := report_visualizer.NewWorkshopRack(c); rack != nil {
		workshopConfig.RackTopology = rack.Topology
		mux := http.NewServeMux()
		mux.Handle("/api/workshop/containers", rack)
		if rack.ExecEnabled() {
			if err := report_visualizer.RegisterWorkshopExec(mux, rack); err != nil {
				return web_host.Server{}, err
			}
		}
		mux.Handle("/", conf.Fallback)
		conf.Fallback = mux
	}
	app, err := dsxworkshop.NewHandler(workshopConfig)
	if err != nil {
		return web_host.Server{}, err
	}
	conf.Mounts = []web_host.Mount{{Path: dsxworkshop.Path, Handler: app}, {Path: dsxworkshop.LegacyPath, Handler: app}}
	return web_host.NewServer(conf)
}
