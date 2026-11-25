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
		Confirm: true, RequireAllDatabases: true, Scenario: "large-ai-factory", Organization: "test-org", Seed: 42,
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
	assert.Equal(t, result.Organization, "test-org")
	expected := expectedMockDatabaseResults(validMockRequest(), result)
	assert.Equal(t, expected[0].Rows, 1070)
	assert.Equal(t, expected[1].Rows, 2221)
	assert.Equal(t, expected[2].Rows, 1055)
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

	req = validMockRequest()
	req.Scenario = strings.Repeat("a", 54)
	_, err = normalizeMockAIFactoryRequest(req)
	assert.ErrorContains(t, err, "scenario must match")
}

func TestNormalizeMockAIFactoryRequestDefaultsAndValidatesOrganization(t *testing.T) {
	req := validMockRequest()
	req.Organization = ""
	result, err := normalizeMockAIFactoryRequest(req)
	assert.NilError(t, err)
	assert.Equal(t, result.Organization, "test-org")

	req.Organization = "../../other-org"
	_, err = normalizeMockAIFactoryRequest(req)
	assert.ErrorContains(t, err, "organization must match")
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
	assert.Assert(t, strings.Contains(script, "status, ingested_at, external_id)"))
	assert.Assert(t, strings.Contains(script, "firmware_version, rack_id, slot_id, tray_index, ingested_at, external_id)"))
	assert.Assert(t, strings.Contains(script, "external_id=EXCLUDED.external_id"))
	assert.Assert(t, !strings.Contains(script, "INSERT INTO site"))
	assert.Assert(t, strings.Contains(script, "config->>'dante_mock_scenario'='large-ai-factory'"))
	assert.Assert(t, strings.Contains(script, "config->>'dante_mock_organization'='test-org'"))
	assert.Assert(t, strings.Contains(script, "config->>'dante_mock_seed'='42'"))
	assert.Assert(t, strings.Contains(script, "config->>'flow'='true'"))
	assert.Assert(t, strings.Contains(script, "multiple Flow-enabled NICo sites are available"))
	assert.Assert(t, strings.Contains(script, "'danteMockUserCreated', true"))
	assert.Assert(t, strings.Contains(script, "CREATE OR REPLACE FUNCTION pg_temp.dante_site_id()"))
	assert.Assert(t, strings.Contains(script, "CREATE OR REPLACE FUNCTION pg_temp.dante_provider_id()"))
	assert.Assert(t, strings.Contains(script, "CREATE OR REPLACE FUNCTION pg_temp.dante_tenant_id()"))
	assert.Assert(t, strings.Contains(script, "'test-org', 'Mock AI Factory Tenant (large-ai-factory)'"))
	assert.Assert(t, strings.Contains(script, "dante_uuid('large-ai-factory-ui-tenant')"))
	assert.Assert(t, strings.Contains(script, "dante_uuid('large-ai-factory-ui-account')"))
	assert.Assert(t, strings.Contains(script, "md5('large-ai-factory:42:ui-account')"))
	assert.Assert(t, strings.Contains(script, "mock UI tenant account identity collides with non-fixture data"))
	assert.Assert(t, strings.Contains(script, "'danteMockOrganization','test-org', 'danteMockSeed','42'"))
	assert.Assert(t, strings.Contains(script, "existing.tenant_org='test-org'"))
	assert.Assert(t, strings.Contains(script, "existing.id<>pg_temp.dante_uuid('large-ai-factory-ui-account')"))
	assert.Assert(t, strings.Contains(script, "'RoCE training fabric VPC', 'test-org'"))
	assert.Assert(t, strings.Contains(script, "'Distributed training worker', pg_temp.dante_tenant_id()"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO operating_system ("))
	assert.Assert(t, strings.Contains(script, "INSERT INTO operating_system_site_association"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO tenant_site"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO allocation_constraint"))
	assert.Assert(t, strings.Contains(script, "'InstanceType'"))
	assert.Assert(t, strings.Contains(script, "'Reserved'"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO ssh_key ("))
	assert.Assert(t, strings.Contains(script, "kmYcvdi2GkPeWxB6XLjrZB8JHsy2Hm8luHMFp9GMvqk"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO sshkey_group"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO ssh_key_association"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO ssh_key_group_site_association"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO audit_entry"))
	assert.Assert(t, strings.Contains(script, "operation_type, operation_code, current_phase_index, total_phases"))
	assert.Assert(t, strings.Contains(script, "'firmware_control', 'upgrade', 2-1, 2"))
	assert.Assert(t, strings.Contains(script, `{"version":"v1","steps":[]}`))
	assert.Assert(t, !strings.Contains(script, "health_check"))
	assert.Assert(t, !strings.Contains(script, "rack_health"))
	assert.Assert(t, strings.Contains(script, "'max_concurrent_targets',8"))
	assert.Assert(t, strings.Contains(script, "'kind','percentage','payload'"))
	assert.Assert(t, strings.Contains(script, `{"type":"firmware_control","code":"upgrade","target_scope":{},"payload":{"operation":1}}`))
	assert.Assert(t, strings.Contains(script, `{"type":"firmware_control","code":"upgrade","information":{"operation":1,"target_version":"25.08"}}`))
	assert.Assert(t, !strings.Contains(script, `"payload":{"operation":"upgrade"}`))
	assert.Assert(t, strings.Contains(script, "'firmware_control', 'temporal'"))
	assert.Assert(t, strings.Contains(script, "'large-ai-factory-DANTE-MOCK-RACK-'"))
	assert.Assert(t, strings.Contains(script, "'large-ai-factory-dante-mock-rack-'"))
	assert.Assert(t, strings.Contains(script, "'dante-mock-'||pg_temp.dante_device_id('fm100hs',m)"))
	assert.Assert(t, strings.Contains(script, "'DANTE-DMC-'"))
	assert.Assert(t, strings.Contains(script, "dante-flow-machine-bmc"))
	assert.Assert(t, !strings.Contains(script, "firmware_update','health_check','inventory_refresh"))
	assert.Assert(t, strings.Contains(script, "pg_temp.dante_device_id('fm100hs',m)"))
	assert.Assert(t, strings.Contains(script, "pg_temp.dante_device_id('sw100nt',sw)"))
	assert.Assert(t, strings.Contains(script, "pg_temp.dante_device_id('ps100rt',ps)"))
	assert.Assert(t, strings.Contains(script, "jsonb_build_object('name','NVSwitch Tray '||sw,'enable_nmxc',false)"))
	assert.Assert(t, strings.Contains(script, "'name','DMP-'||substr(md5('large-ai-factory:42:power-shelf:'||ps),1,24)"))
	assert.Assert(t, strings.Contains(script, `'{"enabled":true,"used_for_ingestion":false}'::jsonb`))
	assert.Assert(t, !strings.Contains(script, `"mode":"dpu"`))
	assert.Assert(t, strings.Contains(script, "INSERT INTO power_options (host_id)"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO machine_skus"))
	assert.Assert(t, strings.Contains(script, "'dante-mock-large-ai-factory-42-gb200-nvl72'"))
	assert.Assert(t, strings.Contains(script, "'DANTE mock SKU [large-ai-factory:42]'"))
	assert.Assert(t, strings.Contains(script, `"chassis":{"vendor":"NVIDIA","model":"GB200 Compute Tray","architecture":"x86_64"}`))
	assert.Assert(t, strings.Contains(script, "0, 'gpu'"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO machine_topologies"))
	assert.Assert(t, strings.Contains(script, "'machine_type','x86_64'"))
	assert.Assert(t, strings.Contains(script, "'product_name','GB200 Compute Tray'"))
	assert.Assert(t, strings.Contains(script, "'ip',('172.28.'"))
	assert.Assert(t, strings.Contains(script, "'mac',pg_temp.dante_mac('large-ai-factory-machine-bmc-'||m)::text"))
	assert.Assert(t, strings.Contains(script, "'port',443"))
	assert.Assert(t, strings.Contains(script, "topology_update_needed=EXCLUDED.topology_update_needed"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO instance_types"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO expected_racks"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO expected_machines"))
	assert.Assert(t, strings.Contains(script, "metadata_labels, sku_id, id, rack_id"))
	assert.Assert(t, strings.Contains(script, "dpf_enabled=EXCLUDED.dpf_enabled"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO expected_switches"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO expected_power_shelves"))
	assert.Assert(t, strings.Contains(script, "instance_type_id=EXCLUDED.instance_type_id"))
	assert.Assert(t, strings.Contains(script, "health_reports=EXCLUDED.health_reports"))
	assert.Assert(t, strings.Contains(script, "'source','dante-mock'"))
	assert.Assert(t, strings.Contains(script, "'replace',jsonb_build_object"))
	assert.Assert(t, strings.Contains(script, "'NVL72'"))
	assert.Assert(t, !strings.Contains(script, "'gb200-nvl72'"))
	assert.Assert(t, strings.Contains(script, "'PowerShelf', 'NVIDIA', 'GB200 Power Shelf'"))
	assert.Assert(t, strings.Contains(script, `'{"interfaces":[],"auto_config":null}'::jsonb`))
	assert.Assert(t, strings.Contains(script, `'{"gpu_configs":[]}'::jsonb`))
	assert.Assert(t, strings.Contains(script, "'V1-T0'"))
	assert.Assert(t, !strings.Contains(script, "V1-MOCK"))
	assert.Assert(t, strings.Contains(script, "mock machine ID collision with a non-fixture row"))
	assert.Assert(t, strings.Contains(script, "mock machine-instance-type ID collides with non-fixture data"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO machine_instance_type"))
	assert.Assert(t, strings.Contains(script, "dante_uuid('large-ai-factory-machine-instance-type-'||m)"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM machine_instance_type existing"))
	assert.Assert(t, strings.Index(script, "INSERT INTO machine (id") < strings.Index(script, "INSERT INTO machine_instance_type"))
	assert.Assert(t, strings.Index(script, "INSERT INTO machine_instance_type") < strings.Index(script, "INSERT INTO instance (id"))
	assert.Assert(t, strings.Contains(script, "mock Core machine ID collision with a non-fixture row"))
	assert.Assert(t, strings.Contains(script, "mock Core switch identity collides with a non-fixture row"))
	assert.Assert(t, strings.Contains(script, "mock Core power shelf identity collides with a non-fixture row"))
	assert.Assert(t, !strings.Contains(script, "metadata=NULL"))
	assert.Assert(t, strings.Contains(script, "'placementInRack',jsonb_build_object('slotNumber'"))
	assert.Assert(t, strings.Contains(script, "'DatacenterOnly'"))
	assert.Assert(t, !strings.Contains(script, "'.0/24'"))
	assert.Assert(t, strings.Contains(script, "'Host', pg_temp.dante_uuid('large-ai-factory-component-"))
	assert.Assert(t, !strings.Contains(script, "'Redfish'"))
	assert.Assert(t, strings.Contains(script, "'NVOS', '25.08-demo', 'ssh'"))
	assert.Assert(t, strings.Contains(script, "INSERT INTO device_credential_rotation"))
	assert.Assert(t, strings.Contains(script, "COALESCE((SELECT target_version FROM sitewide_credential_rotation"))
	assert.Assert(t, !strings.Contains(script, "CROSS JOIN sitewide_credential_rotation"))
	assert.Assert(t, !strings.Contains(script, "INSERT INTO sitewide_credential_rotation"))
	preflight := strings.Index(script, "Mock fixture schema preflight failed before any fixture transaction")
	firstFixtureTransaction := strings.Index(script, "DANTE_MOCK_SQL_NICO_REST")
	assert.Assert(t, preflight >= 0 && preflight < firstFixtureTransaction)
	flowCompatibility := mockSchemaCompatibilitySQL("flow")
	assert.Assert(t, strings.Contains(flowCompatibility, "column_name='current_phase_index'"))
	assert.Assert(t, strings.Contains(flowCompatibility, "column_name='components_by_type'"))
	assert.Assert(t, strings.Contains(mockSchemaCompatibilitySQL("psm"), "table_name='firmware_update'"))
	assert.Assert(t, !strings.Contains(mockCleanupSchemaCompatibilitySQL("psm"), "table_name='firmware_update'"))
	restCompatibility := mockSchemaCompatibilitySQL("nico_rest")
	assert.Assert(t, strings.Contains(restCompatibility, "table_name='machine_instance_type'"))
	assert.Assert(t, strings.Contains(restCompatibility, "table_name='machine_capability'"))
	assert.Assert(t, strings.Contains(restCompatibility, "table_name='machine_interface'"))
	assert.Assert(t, strings.Contains(restCompatibility, "table_name='expected_machine'"))
	assert.Assert(t, strings.Contains(restCompatibility, "table_name='interface'"))
	assert.Assert(t, strings.Contains(restCompatibility, "table_name='infiniband_interface'"))
	assert.Assert(t, strings.Contains(restCompatibility, "table_name='nvlink_interface'"))
	assert.Assert(t, strings.Contains(restCompatibility, "table_name='ssh_key_group_instance_association'"))
	assert.Assert(t, strings.Contains(restCompatibility, "table_name='dpu_extension_service_deployment'"))
}

func TestMockExpectedComponentSerialsFitPinnedCoreSchema(t *testing.T) {
	for _, prefix := range []string{"DMC-", "DMS-", "DMP-"} {
		serial := prefix + strings.Repeat("f", 24)
		assert.Assert(t, len(serial) <= 32)
	}

	script := buildMockAIFactoryScript(validMockRequest(), mustNormalizeMockRequest(t, validMockRequest()))
	assert.Assert(t, strings.Contains(script, "'DMC-'||substr(md5("))
	assert.Assert(t, strings.Contains(script, "'DMS-'||substr(md5("))
	assert.Assert(t, strings.Contains(script, "'DMP-'||substr(md5("))
	assert.Assert(t, !strings.Contains(script, "MOCK-COMPUTE-"))
	assert.Assert(t, !strings.Contains(script, "MOCK-SWITCH-"))
	assert.Assert(t, !strings.Contains(script, "MOCK-POWER-SHELF-"))
}

func mustNormalizeMockRequest(t *testing.T, req MockAIFactoryRequest) MockAIFactoryResult {
	t.Helper()
	result, err := normalizeMockAIFactoryRequest(req)
	assert.NilError(t, err)
	return result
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
	corePhase := strings.Index(script, "DANTE_DESTROY_MOCK_SQL_NICO_SYSTEM_NICO")
	flowPhase := strings.Index(script, "DANTE_DESTROY_MOCK_SQL_FLOW")
	restPhase := strings.Index(script, "DANTE_DESTROY_MOCK_SQL_NICO_REST")
	assert.Assert(t, corePhase >= 0 && corePhase < flowPhase && flowPhase < restPhase)
	identityPreflight := strings.Index(script, "mock cleanup identity does not match scenario large-ai-factory organization test-org seed 42")
	assert.Assert(t, identityPreflight >= 0 && identityPreflight < corePhase)
	assert.Assert(t, !strings.Contains(script, "%!"), "all SQL format placeholders must resolve")
	assert.Assert(t, !strings.Contains(strings.ToLower(script), "keycloak"))
	assert.Assert(t, !strings.Contains(strings.ToLower(script), "temporal_visibility"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM instance"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM nvswitch"))
	assert.Assert(t, !strings.Contains(script, "DELETE FROM site"))
	assert.Assert(t, strings.Contains(script, "UPDATE machine AS m"))
	assert.Assert(t, strings.Contains(script, "m.infrastructure_provider_id=(s.config->>'dante_mock_infrastructure_provider_id')::uuid"))
	assert.Assert(t, strings.Contains(script, "infrastructure_provider_id=(config->>'dante_original_infrastructure_provider_id')::uuid"))
	assert.Assert(t, strings.Contains(script, "config=config-'dante_mock_scenario'-'dante_mock_organization'-'dante_mock_seed'-'dante_mock_infrastructure_provider_id'-'dante_original_org'-'dante_original_infrastructure_provider_id'"))
	assert.Assert(t, strings.Contains(script, "mock cleanup identity does not match scenario"))
	assert.Assert(t, strings.Contains(script, "labels->>'seed'='42'"))
	assert.Assert(t, strings.Contains(script, "org_data->'test-org'->>'danteMockUserCreated'='true'"))
	assert.Assert(t, strings.Contains(script, "NOT EXISTS (SELECT 1 FROM tenant_account WHERE infrastructure_provider_id=provider.id)"))
	uiAccountDelete := strings.Index(script, "DELETE FROM tenant_account WHERE id=pg_temp.dante_uuid('large-ai-factory-ui-account')")
	uiTenantDelete := strings.Index(script, "DELETE FROM tenant WHERE id=pg_temp.dante_uuid('large-ai-factory-ui-tenant')")
	assert.Assert(t, uiAccountDelete >= 0 && uiAccountDelete < uiTenantDelete)
	assert.Assert(t, strings.Contains(script, "config->>'danteMockOrganization'='test-org'"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM machine WHERE id IN"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM machine_instance_type AS child"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM machine_capability AS child"))
	assert.Assert(t, strings.Contains(script, "UPDATE machine_capability AS child SET instance_type_id=NULL"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM machine_interface AS child"))
	assert.Assert(t, strings.Contains(script, "UPDATE expected_machine AS child SET machine_id=NULL"))
	assert.Assert(t, strings.Contains(script, "UPDATE interface AS child SET machine_interface_id=NULL"))
	assert.Assert(t, strings.Contains(script, "CREATE OR REPLACE FUNCTION pg_temp.dante_rest_machine_owned"))
	assert.Assert(t, strings.Contains(script, "CREATE OR REPLACE FUNCTION pg_temp.dante_rest_instance_type_owned"))
	assert.Assert(t, strings.Contains(script, "CREATE OR REPLACE FUNCTION pg_temp.dante_rest_instance_owned"))
	assert.Assert(t, strings.Contains(script, "unrelated instance references mock machine or instance type"))
	assert.Assert(t, strings.Contains(script, "unrelated machine references mock instance type"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM infiniband_interface AS child"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM nvlink_interface AS child"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM ssh_key_group_instance_association AS child"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM dpu_extension_service_deployment AS child"))
	assert.Assert(t, strings.Index(script, "DELETE FROM interface AS child") < strings.Index(script, "DELETE FROM instance WHERE id IN"))
	assert.Assert(t, strings.Index(script, "DELETE FROM machine_interface AS child") < strings.Index(script, "DELETE FROM machine WHERE id IN"))
	assert.Assert(t, strings.Index(script, "UPDATE expected_machine AS child SET machine_id=NULL") < strings.Index(script, "DELETE FROM machine WHERE id IN"))
	assert.Assert(t, strings.Index(script, "DELETE FROM machine_instance_type AS child") < strings.Index(script, "DELETE FROM machine WHERE id IN"))
	assert.Assert(t, strings.Index(script, "DELETE FROM machine_capability AS child") < strings.Index(script, "DELETE FROM instance_type WHERE id IN"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM machines WHERE id IN"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM task WHERE id IN"))
	assert.Assert(t, !strings.Contains(script, "DELETE FROM task WHERE execution_id LIKE"))
	assert.Assert(t, !strings.Contains(script, "DELETE FROM component WHERE description->>'scenario'"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM device_credential_rotation"))
	assert.Assert(t, strings.Contains(script, "fixture.bmc_mac_address=rotation.device_mac"))
	assert.Assert(t, strings.Contains(script, "fixture.id=validation.machine_id"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM allocation_constraint"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM expected_machines"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM expected_switches"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM expected_power_shelves"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM expected_racks"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM machine_topologies"))
	assert.Assert(t, strings.Contains(script, "fixture.labels->>'scenario'='large-ai-factory'"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM machine_skus"))
	assert.Assert(t, strings.Contains(script, "NOT EXISTS (SELECT 1 FROM machines WHERE hw_sku=sku.id)"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM instance_types"))
	assert.Assert(t, strings.Contains(script, "DELETE FROM power_options"))
	assert.Assert(t, strings.Index(script, "DELETE FROM switches") < strings.Index(script, "DELETE FROM expected_switches"))
	assert.Assert(t, strings.Index(script, "DELETE FROM power_shelves") < strings.Index(script, "DELETE FROM expected_power_shelves"))
	assert.Assert(t, strings.Index(script, "DELETE FROM machine_topologies") < strings.Index(script, "DELETE FROM machines"))
	assert.Assert(t, !strings.Contains(script, "DELETE FROM sitewide_credential_rotation"))
	assert.Assert(t, strings.Contains(script, "IF to_regclass('public.firmware_update') IS NOT NULL"))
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
