// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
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
	assert.Assert(t, strings.Contains(script, "ON CONFLICT (id) DO UPDATE SET labels=EXCLUDED.labels"))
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
