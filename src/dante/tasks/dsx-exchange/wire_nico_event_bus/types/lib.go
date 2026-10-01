// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package wire_nico_event_bus

import charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"

// Config controls wiring nico-api into the DSX Exchange event bus.
type Config struct {
	ChartRegistry charttypes.Config `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	Skip          *bool             `yaml:"skip" default:"false" helptext:"If true, leave nico-api's [dsx_exchange_event_bus] publisher as it is"`
	// SourcePath is the NICo checkout deploy-nico-core installed from; the
	// chart is <source_path>/helm. Left empty, it is resolved from
	// deploy-nico-core's or configure-nico's result in the same run.
	SourcePath string `yaml:"source_path" path:"true" helptext:"Path to the NICo infra-controller checkout; defaults to deploy-nico-core's / configure-nico's result"`
	ChartPath  string `yaml:"chart_path" path:"true" helptext:"Optional NICo chart path override (default <source_path>/helm)"`
	// Release and Namespace identify the NICo Helm release; defaults match
	// deploy-nico-core (nico / nico-system).
	ReleaseName string `yaml:"release_name" helptext:"NICo Helm release name (default nico)"`
	Namespace   string `yaml:"namespace" helptext:"NICo Helm release namespace (default nico-system)"`
	// ClientID is the Keycloak event-bus realm client nico-api authenticates
	// as; configure-event-bus-keycloak-realm creates it and the auth-callout
	// permission entry of the same name allows NICO.v1.> and BMS.v1.NICO.>.
	ClientID string `yaml:"client_id" helptext:"Keycloak event-bus client nico-api uses (default carbide-event-bus)"`
	// MQTTEndpoint and MQTTPort locate the NATS MQTT listener nico-api
	// publishes through.
	MQTTEndpoint   string `yaml:"mqtt_endpoint" helptext:"NATS MQTT listener host (default nats.event-bus-csc.svc.cluster.local)"`
	MQTTPort       int    `yaml:"mqtt_port" default:"1883" helptext:"NATS MQTT listener port"`
	TimeoutSeconds int    `yaml:"timeout_seconds" default:"300" helptext:"Maximum wait for the nico-api rollout and for the auth-callout to authorize the client"`
}

// Result records the wiring.
type Result struct {
	Wired        bool   `yaml:"wired"`
	Changed      bool   `yaml:"changed"`
	ClientID     string `yaml:"client_id"`
	MQTTEndpoint string `yaml:"mqtt_endpoint"`
	MQTTPort     int    `yaml:"mqtt_port"`
	Release      string `yaml:"release"`
	Namespace    string `yaml:"namespace"`
}
