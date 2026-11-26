// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

func setSiteAgentCoreAddress(values map[string]any, address string) error {
	if address == "" {
		return nil
	}
	host, port, err := net.SplitHostPort(address)
	n, parseErr := strconv.Atoi(port)
	if err != nil || parseErr != nil || n < 1 || n > 65535 || host == "" || strings.ContainsAny(host, " /\t\r\n") {
		return fmt.Errorf("site-agent core_address must be a valid host:port")
	}
	for _, field := range []string{"CORE_GRPC_ADDRESS", "CARBIDE_ADDRESS", "NICO_ADDRESS"} {
		setNestedValue(values, "envConfig."+field, address)
	}
	return nil
}

// FlowChartPath is the NICo Flow chart's location in the NICo source tree.
// LegacyFlowChartPath is where it lived before NICo moved it.
const (
	FlowChartPath       = "helm/nico-flow"
	LegacyFlowChartPath = "helm/charts/nico-flow"
)

const (
	nicoPostgresServiceDNS     = "nico-pg-cluster.postgres.svc.cluster.local."
	nicoCoreServiceDNS         = "nico-api.nico-system.svc.cluster.local."
	flowServiceDNS             = "flow.flow.svc.cluster.local."
	temporalFrontendServiceDNS = "temporal-frontend.temporal.svc.cluster.local."
	temporalHeadlessServiceDNS = "temporal-frontend-headless.temporal.svc.cluster.local."
	vaultServiceDNS            = "vault.vault.svc.cluster.local."
	restSiteManagerServiceDNS  = "nico-rest-site-manager.nico-rest.svc.cluster.local."
	keycloakServiceDNS         = "keycloak.nico-rest.svc.cluster.local."
)

func forceRESTServiceDNS(values map[string]any) {
	setNestedValue(values, "nico-rest-api.config.db.host", nicoPostgresServiceDNS)
	setNestedValue(values, "nico-rest-api.config.temporal.host", temporalFrontendServiceDNS)
	setNestedValue(values, "nico-rest-api.config.siteManager.svcEndpoint", "https://"+restSiteManagerServiceDNS+":8100/v1/site")
	setNestedValue(values, "nico-rest-api.config.keycloak.baseURL", "http://"+keycloakServiceDNS+":8082")
	setNestedValue(values, "nico-rest-db.db.host", nicoPostgresServiceDNS)
	setNestedValue(values, "nico-rest-workflow.config.db.host", nicoPostgresServiceDNS)
	setNestedValue(values, "nico-rest-workflow.config.temporal.host", temporalFrontendServiceDNS)
}

func forceFlowServiceDNS(values map[string]any) {
	setNestedValue(values, "database.host", nicoPostgresServiceDNS)
	setNestedValue(values, "nicoCoreApi.url", nicoCoreServiceDNS+":1079")
	setNestedValue(values, "temporal.host", temporalHeadlessServiceDNS)
	setNestedValue(values, "vault.address", "https://"+vaultServiceDNS+":8200")
}

func forceSiteAgentServiceDNS(values map[string]any) {
	setNestedValue(values, "bootstrap.siteManager.address", restSiteManagerServiceDNS+":8100")
	setNestedValue(values, "envConfig.CORE_GRPC_ADDRESS", nicoCoreServiceDNS+":1079")
	setNestedValue(values, "envConfig.CARBIDE_ADDRESS", nicoCoreServiceDNS+":1079")
	setNestedValue(values, "envConfig.FLOW_GRPC_ADDRESS", flowServiceDNS+":50051")
	setNestedValue(values, "envConfig.DB_ADDR", nicoPostgresServiceDNS)
	setNestedValue(values, "envConfig.TEMPORAL_HOST", temporalHeadlessServiceDNS)
}
