// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/base32"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func validMockRequest() MockAIFactoryRequest {
	return MockAIFactoryRequest{
		Confirm: true, RequireAllDatabases: true, Scenario: "large-ai-factory", Seed: 42,
		Sites: 2, Tenants: 10, RacksPerSite: 8, ComputeTraysPerRack: 18,
		SwitchesPerRack: 2, PowerShelvesPerRack: 4, VPCsPerTenantPerSite: 2,
		SubnetsPerVPC:             4,
		MachineUtilizationPercent: 75, HistoricalTasks: 250,
	}
}

func TestNormalizeMockAIFactoryRequest(t *testing.T) {
	result, err := normalizeMockAIFactoryRequest(validMockRequest())
	assert.NilError(t, err)
	assert.Equal(t, result.Racks, 16)
	assert.Equal(t, result.Machines, 288)
	assert.Equal(t, result.Instances, 216)
	assert.Equal(t, result.VPCs, 40)
	assert.Equal(t, result.Subnets, 160)
}

func TestNormalizeMockAIFactoryRequestRequiresConfirmation(t *testing.T) {
	req := validMockRequest()
	req.Confirm = false
	_, err := normalizeMockAIFactoryRequest(req)
	assert.ErrorContains(t, err, "confirm must be true")
}

func TestNormalizeMockAIFactoryRequestRejectsUnsafeScenario(t *testing.T) {
	req := validMockRequest()
	req.Scenario = "../../factory"
	_, err := normalizeMockAIFactoryRequest(req)
	assert.ErrorContains(t, err, "scenario must match")
}

func TestBuildMockAIFactoryScriptCoversDomainDatabasesOnly(t *testing.T) {
	req := validMockRequest()
	result, err := normalizeMockAIFactoryRequest(req)
	assert.NilError(t, err)
	script := buildMockAIFactoryScript(req, result)
	for _, database := range mockAIFactoryDatabases {
		assert.Assert(t, strings.Contains(script, "DANTE_NICO_MOCK_DB_"+database))
	}
	assert.Assert(t, !strings.Contains(script, "%!"), "all SQL format placeholders must resolve")
	assert.Assert(t, !strings.Contains(strings.ToLower(script), "keycloak"))
	assert.Assert(t, !strings.Contains(strings.ToLower(script), "temporal_visibility"))
	assert.Assert(t, strings.Contains(script, "ON CONFLICT"))
	assert.Assert(t, strings.Contains(script, "/app/psm psm.nico.nico-pg-cluster.credentials"))
	assert.Assert(t, strings.Contains(script, "/app/nsm nsm.nico.nico-pg-cluster.credentials"))
	assert.Assert(t, strings.Contains(script, "--host "+nicoPostgresServiceDNS+" --port 5432"))
	assert.Assert(t, strings.Contains(script, "'rack',(((m-1)/18)+1)::text"))
	assert.Assert(t, strings.Contains(script, "status, ingested_at)"))
	assert.Assert(t, !strings.Contains(script, "status, ingested_at, external_id)"))
	assert.Assert(t, strings.Contains(script, "firmware_version, rack_id, slot_id, tray_index, ingested_at)"))
	assert.Assert(t, strings.Contains(script, "ON CONFLICT (id) DO UPDATE SET labels=EXCLUDED.labels"))
	assert.Assert(t, !strings.Contains(script, "INSERT INTO site"))
	assert.Assert(t, strings.Contains(script, "config->>'dante_mock_scenario'='large-ai-factory'"))
	assert.Assert(t, strings.Contains(script, "CREATE OR REPLACE FUNCTION pg_temp.dante_site_id()"))
	assert.Assert(t, strings.Contains(script, "CREATE OR REPLACE FUNCTION pg_temp.dante_tenant_id()"))
	assert.Assert(t, strings.Contains(script, "'test-org', 'Mock AI Factory Tenant'"))
	assert.Assert(t, strings.Contains(script, "dante_uuid('large-ai-factory-ui-tenant')"))
	assert.Assert(t, strings.Contains(script, "'RoCE training fabric VPC', 'test-org'"))
	assert.Assert(t, strings.Contains(script, "'Distributed training worker', pg_temp.dante_tenant_id()"))
	assert.Assert(t, strings.Contains(script, "operation_type, operation_code, total_phases, started_at"))
	assert.Assert(t, strings.Contains(script, "'health_check', 'rack_health', 2, now()"))
	assert.Assert(t, strings.Contains(script, "'fm100hs'||lpad(to_hex(m),51,'0')||'0'"))
	assert.Assert(t, !strings.Contains(script, "large-ai-factory-host-"))
	assert.Assert(t, strings.Contains(script, "'sw100nt'||lpad(to_hex(sw),51,'0')||'0'"))
	assert.Assert(t, !strings.Contains(script, "'large-ai-factory-switch-'||sw"))
	assert.Assert(t, strings.Contains(script, "jsonb_build_object('name','NVSwitch Tray '||sw,'enable_nmxc',false)"))
	assert.Assert(t, strings.Contains(script, "'ps100rt'||lpad(to_hex(ps),51,'0')||'0'"))
	assert.Assert(t, !strings.Contains(script, "large-ai-factory-power-shelf-"))
	assert.Assert(t, strings.Contains(script, "jsonb_build_object('name','Power Shelf '||ps,'capacity',33000,'voltage',480)"))
	assert.Assert(t, strings.Contains(script, `'{"enabled":true,"used_for_ingestion":false}'::jsonb`))
	assert.Assert(t, !strings.Contains(script, `"mode":"dpu"`))
	assert.Assert(t, strings.Contains(script, "INSERT INTO power_options (host_id)"))
	assert.Assert(t, strings.Contains(script, `'{"interfaces":[],"auto_config":null}'::jsonb`))
	assert.Assert(t, strings.Contains(script, `'{"gpu_configs":[]}'::jsonb`))
	assert.Assert(t, strings.Contains(script, "'V1-T0'"))
	assert.Assert(t, !strings.Contains(script, "V1-MOCK"))
}

func TestMockMachineIDEncoding(t *testing.T) {
	hardwareID := strings.Repeat("0", 50) + "10"
	machineID := "fm100hs" + hardwareID
	decoded, err := base32.HexEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(hardwareID))
	assert.NilError(t, err)
	assert.Equal(t, len(machineID), 59)
	assert.Equal(t, len(decoded), 32)
}

func TestMockSwitchIDEncoding(t *testing.T) {
	hardwareID := strings.Repeat("0", 50) + "10"
	switchID := "sw100nt" + hardwareID
	decoded, err := base32.HexEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(hardwareID))
	assert.NilError(t, err)
	assert.Equal(t, len(switchID), 59)
	assert.Equal(t, len(decoded), 32)
}

func TestMockPowerShelfIDEncoding(t *testing.T) {
	hardwareID := strings.Repeat("0", 50) + "10"
	powerShelfID := "ps100rt" + hardwareID
	decoded, err := base32.HexEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(hardwareID))
	assert.NilError(t, err)
	assert.Equal(t, len(powerShelfID), 59)
	assert.Equal(t, len(decoded), 32)
}

func TestParseMockDatabaseResults(t *testing.T) {
	output := "noise\nDANTE_NICO_MOCK_DB_nico_rest=populated,100\n" +
		"DANTE_NICO_MOCK_DB_nico_system_nico=populated,90\n" +
		"DANTE_NICO_MOCK_DB_flow=populated,80\n" +
		"DANTE_NICO_MOCK_DB_psm=skipped,0,database absent\n" +
		"DANTE_NICO_MOCK_DB_nsm=populated,20\n"
	results := parseMockDatabaseResults(output)
	assert.Equal(t, len(results), 5)
	assert.Equal(t, results[0].Name, "nico_rest")
	assert.Equal(t, results[0].Rows, 100)
	assert.Equal(t, results[3].Status, "skipped")
	assert.Equal(t, results[3].Message, "database absent")
}

func TestBuildDestroyMockAIFactoryScriptCoversDomainDatabasesOnly(t *testing.T) {
	req := validMockRequest()
	req.RequireAllDatabases = false
	result, err := normalizeMockAIFactoryRequest(req)
	assert.NilError(t, err)
	script := buildDestroyMockAIFactoryScript(req, result)
	for _, database := range mockAIFactoryDatabases {
		assert.Assert(t, strings.Contains(script, "DANTE_NICO_MOCK_DESTROY_DB_"+database))
	}
	assert.Assert(t, !strings.Contains(script, "%!"), "all SQL format placeholders must resolve")
	assert.Assert(t, !strings.Contains(strings.ToLower(script), "keycloak"))
	assert.Assert(t, !strings.Contains(strings.ToLower(script), "temporal_visibility"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM instance"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM nvswitch"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM site WHERE id IN"))
	assert.Assert(t, strings.Contains(script, "UPDATE machine AS m"))
	assert.Assert(t, strings.Contains(script, "m.infrastructure_provider_id=pg_temp.dante_uuid('"+req.Scenario+"-provider')"))
	assert.Assert(t, strings.Contains(script, "infrastructure_provider_id=(config->>'dante_original_infrastructure_provider_id')::uuid"))
	assert.Assert(t, strings.Contains(script, "config=config-'dante_mock_scenario'-'dante_original_org'-'dante_original_infrastructure_provider_id'"))
	assert.Assert(t, strings.Contains(script, "! command -v kubectl"))
	assert.Assert(t, strings.Contains(script, "DANTE_NICO_MOCK_DESTROY_DB_nico_rest=skipped,0,${cleanup_unavailable}"))
	assert.Assert(t, strings.Index(script, "! command -v kubectl") < strings.Index(script, `primary="$(kubectl get pods`))
	assert.Assert(t, strings.Contains(script, "exit 0"))
}

func TestBuildDestroyMockAIFactoryScriptRequiresClusterWhenAllDatabasesRequired(t *testing.T) {
	req := validMockRequest()
	req.RequireAllDatabases = true
	result, err := normalizeMockAIFactoryRequest(req)
	assert.NilError(t, err)
	script := buildDestroyMockAIFactoryScript(req, result)
	assert.Assert(t, strings.Contains(script, "Mock cleanup requires all NICo databases"))
	assert.Assert(t, strings.Contains(script, "exit 1"))
}

func TestParseDestroyMockDatabaseResults(t *testing.T) {
	output := "DANTE_NICO_MOCK_DESTROY_DB_nico_rest=removed,100\n" +
		"DANTE_NICO_MOCK_DESTROY_DB_nico_system_nico=removed,90\n" +
		"DANTE_NICO_MOCK_DESTROY_DB_flow=removed,80\n" +
		"DANTE_NICO_MOCK_DESTROY_DB_psm=skipped,0,database absent\n" +
		"DANTE_NICO_MOCK_DESTROY_DB_nsm=removed,20\n"
	results := parseDatabaseResults(output, "DANTE_NICO_MOCK_DESTROY_DB_")
	assert.Equal(t, len(results), 5)
	assert.Equal(t, results[0].Status, "removed")
	assert.Equal(t, results[3].Status, "skipped")
}
