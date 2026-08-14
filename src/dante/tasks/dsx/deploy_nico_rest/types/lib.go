// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_rest

import shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"

// Config installs the REST platform dependencies and REST umbrella release.
type Config struct {
	shared.Config            `yaml:",inline"`
	BootstrapDependencies    *bool  `yaml:"bootstrap_dependencies" default:"true" helptext:"Install the REST CA, issuer, reference PostgreSQL, optional Keycloak, and Temporal before the REST chart"`
	KeycloakEnabled          *bool  `yaml:"keycloak_enabled" default:"true" helptext:"Deploy the bundled reference Keycloak identity provider during REST bootstrap"`
	DirectPodEndpoints       *bool  `yaml:"direct_pod_endpoints" default:"false" helptext:"Resolve PostgreSQL and Temporal pod IPs for single-node labs whose Kubernetes Service dataplane cannot carry application traffic"`
	RESTServiceNamespace     string `yaml:"rest_service_namespace" default:"nico-rest" helptext:"Kubernetes namespace containing the NICo REST API service exposed through the Visualizer"`
	RESTServiceName          string `yaml:"rest_service_name" default:"nico-rest-api" helptext:"Kubernetes Service name for the NICo REST API Visualizer forward"`
	RESTServicePort          int    `yaml:"rest_service_port" default:"8388" helptext:"Kubernetes Service port for the NICo REST API Visualizer forward"`
	TemporalServiceNamespace string `yaml:"temporal_service_namespace" default:"temporal" helptext:"Kubernetes namespace containing the Temporal UI service"`
	TemporalServiceName      string `yaml:"temporal_service_name" default:"temporal-web" helptext:"Kubernetes Service name for the Temporal UI Visualizer forward"`
	TemporalServicePort      int    `yaml:"temporal_service_port" default:"8080" helptext:"Kubernetes Service port for the Temporal UI Visualizer forward"`
	KeycloakServiceNamespace string `yaml:"keycloak_service_namespace" default:"nico-rest" helptext:"Kubernetes namespace containing the reference Keycloak service"`
	KeycloakServiceName      string `yaml:"keycloak_service_name" default:"keycloak" helptext:"Kubernetes Service name for the Keycloak Visualizer forward"`
	KeycloakServicePort      int    `yaml:"keycloak_service_port" default:"8082" helptext:"Kubernetes Service port for the Keycloak Visualizer forward"`
}

// Result includes the browser-facing Visualizer proxy URLs for the REST platform.
type Result struct {
	shared.Result `yaml:",inline"`
	RESTURL       string `yaml:"rest_url"`
	TemporalURL   string `yaml:"temporal_url"`
	KeycloakURL   string `yaml:"keycloak_url,omitempty"`
}
