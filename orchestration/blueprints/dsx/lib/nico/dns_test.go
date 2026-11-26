// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestNICoServiceDNSNamesAreAbsolute(t *testing.T) {
	for _, value := range []string{
		nicoPostgresServiceDNS,
		nicoCoreServiceDNS,
		flowServiceDNS,
		temporalFrontendServiceDNS,
		temporalHeadlessServiceDNS,
		vaultServiceDNS,
		restSiteManagerServiceDNS,
		keycloakServiceDNS,
	} {
		assert.Assert(t, strings.HasSuffix(value, ".svc.cluster.local."), value)
	}
}

func TestForceRESTServiceDNSOverridesRelativeValues(t *testing.T) {
	values := map[string]any{}
	setNestedValue(values, "nico-rest-api.config.db.host", "postgres.postgres")
	setNestedValue(values, "nico-rest-api.config.keycloak.externalBaseURL", "http://127.0.0.1:18082")

	forceRESTServiceDNS(values)

	assert.Equal(t, nestedString(t, values, "nico-rest-api", "config", "db", "host"), nicoPostgresServiceDNS)
	assert.Equal(t, nestedString(t, values, "nico-rest-api", "config", "temporal", "host"), temporalFrontendServiceDNS)
	assert.Equal(t, nestedString(t, values, "nico-rest-api", "config", "keycloak", "baseURL"), "http://"+keycloakServiceDNS+":8082")
	assert.Equal(t, nestedString(t, values, "nico-rest-api", "config", "keycloak", "externalBaseURL"), "http://127.0.0.1:18082")
	assert.Equal(t, nestedString(t, values, "nico-rest-db", "db", "host"), nicoPostgresServiceDNS)
	assert.Equal(t, nestedString(t, values, "nico-rest-workflow", "config", "db", "host"), nicoPostgresServiceDNS)
}

func TestForceFlowServiceDNSOverridesRelativeValues(t *testing.T) {
	values := map[string]any{"temporal.host": "temporal-frontend.temporal"}
	forceFlowServiceDNS(values)

	assert.Equal(t, nestedString(t, values, "database", "host"), nicoPostgresServiceDNS)
	assert.Equal(t, nestedString(t, values, "nicoCoreApi", "url"), nicoCoreServiceDNS+":1079")
	assert.Equal(t, nestedString(t, values, "temporal", "host"), temporalHeadlessServiceDNS)
	assert.Equal(t, nestedString(t, values, "vault", "address"), "https://"+vaultServiceDNS+":8200")
}

func TestForceSiteAgentServiceDNS(t *testing.T) {
	values := map[string]any{}
	forceSiteAgentServiceDNS(values)

	assert.Equal(t, nestedString(t, values, "bootstrap", "siteManager", "address"), restSiteManagerServiceDNS+":8100")
	assert.Equal(t, nestedString(t, values, "envConfig", "CORE_GRPC_ADDRESS"), nicoCoreServiceDNS+":1079")
	assert.Equal(t, nestedString(t, values, "envConfig", "FLOW_GRPC_ADDRESS"), flowServiceDNS+":50051")
	assert.Equal(t, nestedString(t, values, "envConfig", "DB_ADDR"), nicoPostgresServiceDNS)
	assert.Equal(t, nestedString(t, values, "envConfig", "TEMPORAL_HOST"), temporalHeadlessServiceDNS)
}

func TestExpandDottedValuesPreservesSiteAgentIdentityWithDNSOverrides(t *testing.T) {
	const siteUUID = "418b4051-12b6-42f2-a897-1b95991429da"
	values := map[string]any{
		"envConfig.CLUSTER_ID":                   siteUUID,
		"envConfig.TEMPORAL_SUBSCRIBE_NAMESPACE": siteUUID,
		"envConfig.DB_ADDR":                      "nico-pg-cluster.postgres",
	}
	forceSiteAgentServiceDNS(values)

	expanded := expandDottedValues(values)

	assert.Equal(t, nestedString(t, expanded, "envConfig", "CLUSTER_ID"), siteUUID)
	assert.Equal(t, nestedString(t, expanded, "envConfig", "TEMPORAL_SUBSCRIBE_NAMESPACE"), siteUUID)
	assert.Equal(t, nestedString(t, expanded, "envConfig", "DB_ADDR"), nicoPostgresServiceDNS)
	assert.Equal(t, nestedString(t, expanded, "envConfig", "TEMPORAL_HOST"), temporalHeadlessServiceDNS)
	assert.Equal(t, nestedString(t, expanded, "envConfig", "CORE_GRPC_ADDRESS"), nicoCoreServiceDNS+":1079")
}

func nestedString(t *testing.T, values map[string]any, path ...string) string {
	t.Helper()
	var current any = values
	for _, key := range path {
		object, ok := current.(map[string]any)
		assert.Assert(t, ok, "DNS value path %v reached a non-map at %s", path, key)
		current, ok = object[key]
		assert.Assert(t, ok, "DNS value path %v is missing %s", path, key)
	}
	value, ok := current.(string)
	assert.Assert(t, ok, "DNS value path %v is not a string", path)
	return value
}

func TestExplicitSiteAgentCoreAddressPreservesSiteIsolation(t *testing.T) {
	values := map[string]any{}
	forceSiteAgentServiceDNS(values)
	address := "nico-stratum-api.nico-stratum.svc.cluster.local.:1079"
	assert.NilError(t, setSiteAgentCoreAddress(values, address))
	for _, key := range []string{"CORE_GRPC_ADDRESS", "CARBIDE_ADDRESS", "NICO_ADDRESS"} {
		assert.Equal(t, nestedString(t, values, "envConfig", key), address)
	}
	assert.Equal(t, nestedString(t, values, "envConfig", "TEMPORAL_HOST"), temporalHeadlessServiceDNS)
	assert.Assert(t, setSiteAgentCoreAddress(values, "https://wrong-host") != nil)
}
