// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

var mockScenarioPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

var mockAIFactoryDatabases = []string{"nico_rest", "nico_system_nico", "flow", "psm", "nsm"}

type MockAIFactoryRequest struct {
	Confirm                   bool
	RequireAllDatabases       bool
	Scenario                  string
	Seed                      int
	Sites                     int
	Tenants                   int
	RacksPerSite              int
	ComputeTraysPerRack       int
	SwitchesPerRack           int
	PowerShelvesPerRack       int
	VPCsPerTenantPerSite      int
	SubnetsPerVPC             int
	MachineUtilizationPercent int
	HistoricalTasks           int
}

type MockDatabaseResult struct {
	Name    string
	Status  string
	Rows    int
	Message string
}

type MockAIFactoryResult struct {
	Scenario    string
	Seed        int
	Databases   []MockDatabaseResult
	Sites       int
	Tenants     int
	Racks       int
	Machines    int
	Instances   int
	VPCs        int
	Subnets     int
	Allocations int
	Tasks       int
}

// PopulateMockAIFactoryData populates all NICo-owned PostgreSQL databases from
// one dry-run-aware client operation. Keycloak and Temporal databases are
// intentionally excluded because they contain platform state, not NICo domain
// fixtures.
func (c Client) PopulateMockAIFactoryData(req MockAIFactoryRequest) (MockAIFactoryResult, error) {
	result, err := normalizeMockAIFactoryRequest(req)
	if err != nil {
		return MockAIFactoryResult{}, err
	}
	if !c.remote {
		return MockAIFactoryResult{}, fmt.Errorf("mock AI factory population requires a remote NICo client")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		result.Databases = expectedMockDatabaseResults(req, result)
		return result, nil
	}

	output, err := c.remoteScript(c.withRemoteKubeconfig(buildMockAIFactoryScript(req, result)), nil)
	if err != nil {
		return MockAIFactoryResult{}, err
	}
	result.Databases = parseMockDatabaseResults(output)
	if len(result.Databases) != len(mockAIFactoryDatabases) {
		return MockAIFactoryResult{}, fmt.Errorf("mock population returned results for %d of %d databases", len(result.Databases), len(mockAIFactoryDatabases))
	}
	return result, nil
}

// DestroyMockAIFactoryData removes only the deterministic dataset owned by a
// matching populate request. It leaves unrelated NICo and platform data intact.
func (c Client) DestroyMockAIFactoryData(req MockAIFactoryRequest) (MockAIFactoryResult, error) {
	result, err := normalizeMockAIFactoryRequest(req)
	if err != nil {
		return MockAIFactoryResult{}, err
	}
	if !c.remote {
		return MockAIFactoryResult{}, fmt.Errorf("mock AI factory cleanup requires a remote NICo client")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		result.Databases = expectedMockDatabaseResults(req, result)
		for index := range result.Databases {
			result.Databases[index].Status = "dry-run"
		}
		return result, nil
	}

	output, err := c.remoteScript(c.withRemoteKubeconfig(buildDestroyMockAIFactoryScript(req, result)), nil)
	if err != nil {
		return MockAIFactoryResult{}, err
	}
	result.Databases = parseDatabaseResults(output, "DANTE_NICO_MOCK_DESTROY_DB_")
	if len(result.Databases) != len(mockAIFactoryDatabases) {
		return MockAIFactoryResult{}, fmt.Errorf("mock cleanup returned results for %d of %d databases", len(result.Databases), len(mockAIFactoryDatabases))
	}
	return result, nil
}

func normalizeMockAIFactoryRequest(req MockAIFactoryRequest) (MockAIFactoryResult, error) {
	if !req.Confirm {
		return MockAIFactoryResult{}, fmt.Errorf("confirm must be true; use only on an isolated NICo demo environment")
	}
	if !mockScenarioPattern.MatchString(req.Scenario) {
		return MockAIFactoryResult{}, fmt.Errorf("scenario must match %s", mockScenarioPattern.String())
	}
	positive := map[string]int{
		"seed": req.Seed, "sites": req.Sites, "tenants": req.Tenants,
		"racks_per_site": req.RacksPerSite, "compute_trays_per_rack": req.ComputeTraysPerRack,
		"switches_per_rack": req.SwitchesPerRack, "power_shelves_per_rack": req.PowerShelvesPerRack,
		"vpcs_per_tenant_per_site": req.VPCsPerTenantPerSite,
		"subnets_per_vpc":          req.SubnetsPerVPC,
	}
	for name, value := range positive {
		if value <= 0 {
			return MockAIFactoryResult{}, fmt.Errorf("%s must be greater than zero", name)
		}
	}
	if req.MachineUtilizationPercent < 0 || req.MachineUtilizationPercent > 100 {
		return MockAIFactoryResult{}, fmt.Errorf("machine_utilization_percent must be between 0 and 100")
	}
	if req.HistoricalTasks < 0 {
		return MockAIFactoryResult{}, fmt.Errorf("historical_tasks must not be negative")
	}
	racks := req.Sites * req.RacksPerSite
	machines := racks * req.ComputeTraysPerRack
	return MockAIFactoryResult{
		Scenario: req.Scenario, Seed: req.Seed, Sites: req.Sites, Tenants: req.Tenants,
		Racks: racks, Machines: machines,
		Instances:   machines * req.MachineUtilizationPercent / 100,
		VPCs:        req.Sites * req.Tenants * req.VPCsPerTenantPerSite,
		Subnets:     req.Sites * req.Tenants * req.VPCsPerTenantPerSite * req.SubnetsPerVPC,
		Allocations: req.Sites * req.Tenants,
		Tasks:       req.HistoricalTasks,
	}, nil
}

func expectedMockDatabaseResults(req MockAIFactoryRequest, result MockAIFactoryResult) []MockDatabaseResult {
	return []MockDatabaseResult{
		{Name: "nico_rest", Status: "dry-run", Rows: 4 + result.Sites + result.Tenants*2 + result.VPCs + result.Subnets + result.Allocations + result.Machines + result.Instances},
		{Name: "nico_system_nico", Status: "dry-run", Rows: result.Tenants + result.Racks + result.Machines*2 + result.Instances + result.VPCs + result.Racks*(req.SwitchesPerRack+req.PowerShelvesPerRack)},
		{Name: "flow", Status: "dry-run", Rows: result.Sites + result.Racks + (result.Machines+result.Racks*req.SwitchesPerRack)*2 + result.Tasks + result.Racks + 3},
		{Name: "psm", Status: "dry-run", Rows: result.Racks * req.PowerShelvesPerRack * 2},
		{Name: "nsm", Status: "dry-run", Rows: result.Racks * req.SwitchesPerRack * 2},
	}
}

func parseMockDatabaseResults(output string) []MockDatabaseResult {
	return parseDatabaseResults(output, "DANTE_NICO_MOCK_DB_")
}

func parseDatabaseResults(output, prefix string) []MockDatabaseResult {
	results := make([]MockDatabaseResult, 0, len(mockAIFactoryDatabases))
	for _, name := range mockAIFactoryDatabases {
		value := remoteMarker(output, prefix+name)
		if value == "" {
			continue
		}
		parts := strings.SplitN(value, ",", 3)
		entry := MockDatabaseResult{Name: name, Status: parts[0]}
		if len(parts) > 1 {
			entry.Rows, _ = strconv.Atoi(parts[1])
		}
		if len(parts) > 2 {
			entry.Message = parts[2]
		}
		results = append(results, entry)
	}
	return results
}

func buildDestroyMockAIFactoryScript(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	var script strings.Builder
	script.WriteString(`
cleanup_unavailable=""
if ! command -v kubectl >/dev/null 2>&1 || ! kubectl cluster-info >/dev/null 2>&1; then
  cleanup_unavailable="kubernetes unavailable"
else
  primary="$(kubectl get pods -n postgres -l application=spilo -o jsonpath='{range .items[*]}{.metadata.name} {.metadata.labels.spilo-role}{"\n"}{end}' 2>/dev/null | awk '$2=="master"{print $1}' | head -1 || true)"
  [ -n "${primary}" ] || cleanup_unavailable="PostgreSQL primary pod absent"
fi
if [ -n "${cleanup_unavailable}" ]; then
`)
	for _, database := range mockAIFactoryDatabases {
		fmt.Fprintf(&script, "  echo \"DANTE_NICO_MOCK_DESTROY_DB_%s=skipped,0,${cleanup_unavailable}\"\n", database)
	}
	if req.RequireAllDatabases {
		script.WriteString(`  echo "Mock cleanup requires all NICo databases, but ${cleanup_unavailable}" >&2
  exit 1
`)
	} else {
		script.WriteString("  exit 0\n")
	}
	script.WriteString(`fi
missing=0
database_exists() {
  kubectl exec -n postgres "${primary}" -- su postgres -c "psql -X -d postgres -tAc \"SELECT 1 FROM pg_database WHERE datname='$1'\"" | grep -qx 1
}
`)
	appendDestroyMockDatabasePhase(&script, "nico_rest", req.RequireAllDatabases, destroyMockRESTSQL(req, result))
	appendDestroyMockDatabasePhase(&script, "nico_system_nico", req.RequireAllDatabases, destroyMockCoreSQL(req, result))
	appendDestroyMockDatabasePhase(&script, "flow", req.RequireAllDatabases, destroyMockFlowSQL(req, result))
	appendDestroyMockDatabasePhase(&script, "psm", req.RequireAllDatabases, destroyMockPSMSQL(req, result))
	appendDestroyMockDatabasePhase(&script, "nsm", req.RequireAllDatabases, destroyMockNSMSQL(req, result))
	if req.RequireAllDatabases {
		script.WriteString(`[ "${missing}" -eq 0 ] || { echo "One or more required NICo domain databases are absent" >&2; exit 1; }
`)
	}
	return script.String()
}

func appendDestroyMockDatabasePhase(script *strings.Builder, database string, required bool, sql string) {
	fmt.Fprintf(script, "if database_exists %s; then\n", shellQuote(database))
	fmt.Fprintf(script, "  removed=$(kubectl exec -i -n postgres \"${primary}\" -- su postgres -c %s <<'DANTE_DESTROY_MOCK_SQL_%s'\n", shellQuote("psql -X -d "+database+" -v ON_ERROR_STOP=1 -qAt"), strings.ToUpper(database))
	script.WriteString(sql)
	fmt.Fprintf(script, "\nDANTE_DESTROY_MOCK_SQL_%s\n  )\n", strings.ToUpper(database))
	fmt.Fprintf(script, "  echo \"DANTE_NICO_MOCK_DESTROY_DB_%s=removed,${removed:-0}\"\n", database)
	script.WriteString("else\n")
	fmt.Fprintf(script, "  echo %s\n", shellQuote(fmt.Sprintf("DANTE_NICO_MOCK_DESTROY_DB_%s=skipped,0,database absent", database)))
	if required {
		script.WriteString("  missing=1\n")
	}
	script.WriteString("fi\n")
}

func buildMockAIFactoryScript(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	expected := expectedMockDatabaseResults(req, result)
	rowCounts := map[string]int{}
	for _, database := range expected {
		rowCounts[database.Name] = database.Rows
	}
	var script strings.Builder
	fmt.Fprintf(&script, `
primary="$(kubectl get pods -n postgres -l application=spilo -o jsonpath='{range .items[*]}{.metadata.name} {.metadata.labels.spilo-role}{"\n"}{end}' | awk '$2=="master"{print $1}' | head -1)"
[ -n "${primary}" ] || { echo "PostgreSQL primary pod not found" >&2; exit 1; }
missing=0
database_exists() {
  kubectl exec -n postgres "${primary}" -- su postgres -c "psql -X -d postgres -tAc \"SELECT 1 FROM pg_database WHERE datname='$1'\"" | grep -qx 1
}
database_table_exists() {
  kubectl exec -n postgres "${primary}" -- su postgres -c "psql -X -d '$1' -tAc \"SELECT to_regclass('public.$2') IS NOT NULL\"" | grep -qx t
}
initialize_component_database() {
  database="$1"
  table="$2"
  container="$3"
  binary="$4"
  secret="$5"
  if database_exists "${database}" && ! database_table_exists "${database}" "${table}"; then
    username="$(kubectl get secret -n flow "${secret}" -o jsonpath='{.data.username}' | base64 -d)"
    password="$(kubectl get secret -n flow "${secret}" -o jsonpath='{.data.password}' | base64 -d)"
    kubectl exec -n flow deployment/flow -c "${container}" -- "${binary}" migrate \
      --host %s --port 5432 \
      --dbname "${database}" --user "${username}" --password "${password}" \
      --certificate /var/run/secrets/spiffe.io/ca.crt
  fi
}
initialize_component_database psm pmc psm /app/psm psm.nico.nico-pg-cluster.credentials
initialize_component_database nsm nvswitch nsm /app/nsm nsm.nico.nico-pg-cluster.credentials
`, nicoPostgresServiceDNS)
	appendMockDatabasePhase(&script, "nico_rest", rowCounts["nico_rest"], req.RequireAllDatabases, mockRESTSQL(req, result))
	appendMockDatabasePhase(&script, "nico_system_nico", rowCounts["nico_system_nico"], req.RequireAllDatabases, mockCoreSQL(req, result))
	appendMockDatabasePhase(&script, "flow", rowCounts["flow"], req.RequireAllDatabases, mockFlowSQL(req, result))
	appendMockDatabasePhase(&script, "psm", rowCounts["psm"], req.RequireAllDatabases, mockPSMSQL(req, result))
	appendMockDatabasePhase(&script, "nsm", rowCounts["nsm"], req.RequireAllDatabases, mockNSMSQL(req, result))
	if req.RequireAllDatabases {
		script.WriteString(`[ "${missing}" -eq 0 ] || { echo "One or more required NICo domain databases are absent" >&2; exit 1; }
`)
	}
	return script.String()
}

func appendMockDatabasePhase(script *strings.Builder, database string, rows int, required bool, sql string) {
	fmt.Fprintf(script, "if database_exists %s; then\n", shellQuote(database))
	fmt.Fprintf(script, "  kubectl exec -i -n postgres \"${primary}\" -- su postgres -c %s <<'DANTE_MOCK_SQL_%s'\n", shellQuote("psql -X -d "+database+" -v ON_ERROR_STOP=1 -q"), strings.ToUpper(database))
	script.WriteString(sql)
	fmt.Fprintf(script, "\nDANTE_MOCK_SQL_%s\n", strings.ToUpper(database))
	fmt.Fprintf(script, "  echo %s\n", shellQuote(fmt.Sprintf("DANTE_NICO_MOCK_DB_%s=populated,%d", database, rows)))
	script.WriteString("else\n")
	fmt.Fprintf(script, "  echo %s\n", shellQuote(fmt.Sprintf("DANTE_NICO_MOCK_DB_%s=skipped,0,database absent", database)))
	if required {
		script.WriteString("  missing=1\n")
	}
	script.WriteString("fi\n")
}

func mockSQLPreamble(req MockAIFactoryRequest) string {
	return fmt.Sprintf(`BEGIN;
CREATE OR REPLACE FUNCTION pg_temp.dante_uuid(value text) RETURNS uuid
LANGUAGE SQL IMMUTABLE AS $fn$
  SELECT (substr(md5(value||':%[1]d'),1,8)||'-'||substr(md5(value||':%[1]d'),9,4)||'-4'||substr(md5(value||':%[1]d'),14,3)||'-a'||substr(md5(value||':%[1]d'),18,3)||'-'||substr(md5(value||':%[1]d'),21,12))::uuid
$fn$;
`, req.Seed)
}

func mockRESTSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	return mockSQLPreamble(req) + fmt.Sprintf(`
INSERT INTO "user" (id, starfleet_id, email, first_name, last_name, org_data)
VALUES (pg_temp.dante_uuid('%[1]s-user'), '%[1]s-admin', 'operator@mock.example', 'Avery', 'Operator',
        '{"test-org":{"id":1,"name":"test-org","displayName":"Mock AI Factory","orgType":"ENTERPRISE","roles":["PROVIDER_ADMIN"]}}'::jsonb)
ON CONFLICT (id) DO NOTHING;

INSERT INTO infrastructure_provider (id, name, display_name, org, org_display_name, created_by)
VALUES (pg_temp.dante_uuid('%[1]s-provider'), '%[1]s-provider', 'Mock AI Factory Provider', 'test-org', 'Mock AI Factory', pg_temp.dante_uuid('%[1]s-user'))
ON CONFLICT (id) DO NOTHING;

WITH anchor AS (
    SELECT id FROM site WHERE config->>'dante_mock_scenario'='%[1]s'
    UNION ALL
    SELECT id FROM site WHERE org <> 'test-org'
    LIMIT 1
)
UPDATE site
SET org='test-org',
    infrastructure_provider_id=pg_temp.dante_uuid('%[1]s-provider'),
    config=CASE WHEN config->>'dante_mock_scenario'='%[1]s' THEN config ELSE
      COALESCE(config, '{}'::jsonb) || jsonb_build_object(
        'dante_mock_scenario','%[1]s',
        'dante_original_org',org,
        'dante_original_infrastructure_provider_id',infrastructure_provider_id::text)
    END
WHERE id=(SELECT id FROM anchor);

CREATE OR REPLACE FUNCTION pg_temp.dante_site_id() RETURNS uuid
LANGUAGE SQL STABLE AS $fn$
  SELECT id FROM site WHERE config->>'dante_mock_scenario'='%[1]s' LIMIT 1
$fn$;

CREATE OR REPLACE FUNCTION pg_temp.dante_tenant_id() RETURNS uuid
LANGUAGE SQL STABLE AS $fn$
  SELECT id FROM tenant WHERE org='test-org' ORDER BY (name='test-org') DESC, name LIMIT 1
$fn$;

INSERT INTO tenant (id, name, display_name, org, org_display_name, created_by)
VALUES (pg_temp.dante_uuid('%[1]s-ui-tenant'), 'test-org', 'Mock AI Factory Tenant',
        'test-org', 'Mock AI Factory', pg_temp.dante_uuid('%[1]s-user'))
ON CONFLICT (id) DO NOTHING;

INSERT INTO tenant (id, name, display_name, org, org_display_name, created_by)
SELECT pg_temp.dante_uuid('%[1]s-tenant-'||t), '%[1]s-tenant-'||lpad(t::text,3,'0'),
       'AI Research Tenant '||t, '%[1]s-tenant-org-'||t, 'AI Research Tenant '||t,
       pg_temp.dante_uuid('%[1]s-user') FROM generate_series(1,%[3]d) t
ON CONFLICT (id) DO NOTHING;

INSERT INTO tenant_account (id, account_number, tenant_id, tenant_org, infrastructure_provider_id,
                            infrastructure_provider_org, subscription_tier, status, config, created_by)
SELECT pg_temp.dante_uuid('%[1]s-account-'||t), 'AIF-'||lpad(t::text,6,'0'),
       pg_temp.dante_uuid('%[1]s-tenant-'||t), '%[1]s-tenant-org-'||t,
       pg_temp.dante_uuid('%[1]s-provider'), 'test-org', 'enterprise', 'Ready',
       '{"targetedInstanceCreation":true}'::jsonb, pg_temp.dante_uuid('%[1]s-user')
FROM generate_series(1,%[3]d) t ON CONFLICT (id) DO NOTHING;

INSERT INTO vpc (id, name, description, org, infrastructure_provider_id, tenant_id, site_id,
                 network_virtualization_type, controller_vpc_id, active_vni, labels, status,
                 is_missing_on_site, created_by, vni)
SELECT pg_temp.dante_uuid('%[1]s-vpc-'||s||'-'||t||'-'||v),
       'training-vpc-'||s||'-'||t||'-'||v, 'RoCE training fabric VPC', 'test-org',
       pg_temp.dante_uuid('%[1]s-provider'), pg_temp.dante_tenant_id(),
       pg_temp.dante_site_id(), 'ETHERNET_VIRTUALIZER',
       pg_temp.dante_uuid('%[1]s-vpc-'||s||'-'||t||'-'||v), 10000+s*1000+t*10+v,
       jsonb_build_object('scenario','%[1]s','fabric','roce'), 'Ready', false,
       pg_temp.dante_uuid('%[1]s-user'), 10000+s*1000+t*10+v
FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t
CROSS JOIN generate_series(1,%[4]d) v ON CONFLICT (id) DO NOTHING;

INSERT INTO subnet (id, name, description, org, site_id, vpc_id, tenant_id,
                    controller_network_segment_id, routing_type, ipv4_prefix, ipv4_gateway,
                    prefix_length, mtu, status, is_missing_on_site, created_by)
SELECT pg_temp.dante_uuid('%[1]s-subnet-'||s||'-'||t||'-'||v||'-'||n),
       'training-subnet-'||s||'-'||t||'-'||v||'-'||n, 'Lossless RoCE workload subnet',
       'test-org', pg_temp.dante_site_id(),
       pg_temp.dante_uuid('%[1]s-vpc-'||s||'-'||t||'-'||v), pg_temp.dante_tenant_id(),
       pg_temp.dante_uuid('%[1]s-subnet-'||s||'-'||t||'-'||v||'-'||n), 'DIRECT',
       ('10.'||(s%%250)||'.'||(((t*%[4]d+v+n)%%250))||'.0/24'),
       ('10.'||(s%%250)||'.'||(((t*%[4]d+v+n)%%250))||'.1'), 24, 9000, 'Ready', false,
       pg_temp.dante_uuid('%[1]s-user')
FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t
CROSS JOIN generate_series(1,%[4]d) v CROSS JOIN generate_series(1,%[8]d) n
ON CONFLICT (id) DO NOTHING;

INSERT INTO allocation (id, name, description, infrastructure_provider_id, tenant_id, site_id, status, created_by)
SELECT pg_temp.dante_uuid('%[1]s-allocation-'||s||'-'||t), 'training-capacity-'||s||'-'||t,
       'Reserved GB200 training capacity', pg_temp.dante_uuid('%[1]s-provider'),
       pg_temp.dante_tenant_id(), pg_temp.dante_site_id(),
       'Registered', pg_temp.dante_uuid('%[1]s-user')
FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t
ON CONFLICT (id) DO NOTHING;

INSERT INTO instance_type (id, name, display_name, description, controller_machine_type,
                           infrastructure_provider_id, site_id, labels, status, created_by, version)
SELECT pg_temp.dante_uuid('%[1]s-instance-type-'||s), 'gb200-nvl72-'||s, 'GB200 NVL72',
       'Large-scale Grace Blackwell training node', 'GB200-NVL72', pg_temp.dante_uuid('%[1]s-provider'),
       pg_temp.dante_site_id(), jsonb_build_object('gpu','GB200','fabric','NVLink'),
       'Ready', pg_temp.dante_uuid('%[1]s-user'), '1.0.0'
FROM generate_series(1,%[2]d) s ON CONFLICT (id) DO NOTHING;

INSERT INTO machine (id, infrastructure_provider_id, site_id, instance_type_id, controller_machine_id,
                     controller_machine_type, hw_sku_device_type, vendor, product_name,
                     serial_number, is_in_maintenance, is_usable_by_tenant, is_network_degraded,
                     health, hostname, is_assigned, labels, status, is_missing_on_site)
SELECT 'fm100hs'||lpad(to_hex(m),51,'0')||'0', pg_temp.dante_uuid('%[1]s-provider'),
       pg_temp.dante_site_id(),
       pg_temp.dante_uuid('%[1]s-instance-type-'||(((m-1)/(%[5]d*%[6]d))+1)), 'fm100hs'||lpad(to_hex(m),51,'0')||'0',
       'COMPUTE', 'GB200-NVL72', 'NVIDIA', 'DGX GB200', 'MOCKGB200-'||lpad(m::text,8,'0'),
       false, true, false, '{"overall":"healthy"}'::jsonb, 'gpu-'||lpad(m::text,6,'0'),
       (m <= %[7]d), jsonb_build_object('scenario','%[1]s','rack',(((m-1)/%[6]d)+1)::text, 'accelerator','GB200'),
       'Ready', false FROM generate_series(1,%[5]d*%[6]d*%[2]d) m
ON CONFLICT (id) DO UPDATE SET labels=EXCLUDED.labels;

INSERT INTO instance (id, name, description, tenant_id, infrastructure_provider_id, site_id,
                      instance_type_id, vpc_id, machine_id, controller_instance_id, hostname,
                      always_boot_with_custom_ipxe, phone_home_enabled, auto_network, labels,
                      is_update_pending, status, power_status, is_missing_on_site, created_by)
SELECT pg_temp.dante_uuid('%[1]s-instance-'||m), 'training-node-'||lpad(m::text,6,'0'),
       'Distributed training worker', pg_temp.dante_tenant_id(),
       pg_temp.dante_uuid('%[1]s-provider'), pg_temp.dante_site_id(),
       pg_temp.dante_uuid('%[1]s-instance-type-'||(((m-1)/(%[5]d*%[6]d))+1)),
       pg_temp.dante_uuid('%[1]s-vpc-'||(((m-1)/(%[5]d*%[6]d))+1)||'-'||(((m-1)%%%[3]d)+1)||'-1'),
       'fm100hs'||lpad(to_hex(m),51,'0')||'0', pg_temp.dante_uuid('%[1]s-instance-'||m),
       'train-'||lpad(m::text,6,'0'), false, true, true,
       jsonb_build_object('scenario','%[1]s','workload','distributed-training'), false, 'Ready', 'BootCompleted', false,
       pg_temp.dante_uuid('%[1]s-user') FROM generate_series(1,%[7]d) m
ON CONFLICT (id) DO NOTHING;
COMMIT;`, req.Scenario, req.Sites, req.Tenants, req.VPCsPerTenantPerSite, req.RacksPerSite, req.ComputeTraysPerRack, result.Instances, req.SubnetsPerVPC)
}

func mockCoreSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	return mockSQLPreamble(req) + fmt.Sprintf(`
INSERT INTO tenants (organization_id, version, organization_name, routing_profile_type)
SELECT '%[1]s-tenant-org-'||t, 'V1-T0', 'AI Research Tenant '||t, 'default'
FROM generate_series(1,%[2]d) t ON CONFLICT (organization_id) DO NOTHING;

INSERT INTO racks (id, config, controller_state, labels, name, description, rack_profile_id)
SELECT '%[1]s-rack-'||lpad(r::text,5,'0'), jsonb_build_object('profile','GB200-NVL72','site',((r-1)/%[4]d)+1),
       '{"state":"ready"}'::jsonb, jsonb_build_object('scenario','%[1]s'),
       'GB200 Rack '||r, '72-GPU NVLink training rack', 'gb200-nvl72'
FROM generate_series(1,%[3]d) r ON CONFLICT (id) DO NOTHING;

INSERT INTO machines (id, controller_state, labels, name, description, hw_sku, dpf, rack_id, slot_number, tray_index, update_complete)
SELECT 'fm100hs'||lpad(to_hex(m),51,'0')||'0', '{"state":"ready"}'::jsonb,
       jsonb_build_object('scenario','%[1]s','accelerator','GB200'), 'GPU Compute Tray '||m,
       'Dual Grace Blackwell compute tray', 'GB200-NVL72', '{"enabled":true,"used_for_ingestion":false}'::jsonb,
       '%[1]s-rack-'||lpad((((m-1)/%[5]d)+1)::text,5,'0'), ((m-1)%%%[5]d)+1, ((m-1)%%%[5]d)+1, true
FROM generate_series(1,%[6]d) m ON CONFLICT (id) DO NOTHING;

INSERT INTO power_options (host_id)
SELECT 'fm100hs'||lpad(to_hex(m),51,'0')||'0'
FROM generate_series(1,%[6]d) m
WHERE NOT EXISTS (
    SELECT 1 FROM power_options existing
    WHERE existing.host_id='fm100hs'||lpad(to_hex(m),51,'0')||'0'
);

INSERT INTO switches (id, name, config, status, controller_state, labels, description, rack_id, slot_number, tray_index, is_primary)
SELECT 'sw100nt'||lpad(to_hex(sw),51,'0')||'0', 'NVSwitch Tray '||sw,
       jsonb_build_object('name','NVSwitch Tray '||sw,'enable_nmxc',false),
       jsonb_build_object('switch_name','NVSwitch Tray '||sw,'power_state','on','health_status','ok'),
       '{"state":"ready"}'::jsonb, jsonb_build_object('scenario','%[1]s'), 'NVLink fabric switch tray',
       '%[1]s-rack-'||lpad((((sw-1)/%[10]d)+1)::text,5,'0'), ((sw-1)%%%[10]d)+1, ((sw-1)%%%[10]d)+1,
       (((sw-1)%%%[10]d)=0) FROM generate_series(1,%[3]d*%[10]d) sw ON CONFLICT (id) DO NOTHING;

INSERT INTO power_shelves (id, name, config, status, controller_state, labels, description, rack_id)
SELECT 'ps100rt'||lpad(to_hex(ps),51,'0')||'0', 'Power Shelf '||ps,
       jsonb_build_object('name','Power Shelf '||ps,'capacity',33000,'voltage',480),
       jsonb_build_object('shelf_name','Power Shelf '||ps,'power_state','on','health_status','ok'),
       '{"state":"ready"}'::jsonb, jsonb_build_object('scenario','%[1]s'), 'Liquid-cooled rack power shelf',
       '%[1]s-rack-'||lpad((((ps-1)/%[11]d)+1)::text,5,'0')
FROM generate_series(1,%[3]d*%[11]d) ps ON CONFLICT (id) DO NOTHING;

INSERT INTO vpcs (id, name, organization_id, version, vni, labels, description, status)
SELECT pg_temp.dante_uuid('%[1]s-vpc-'||s||'-'||t||'-'||v), 'training-vpc-'||s||'-'||t||'-'||v,
       '%[1]s-tenant-org-'||t, 'V1-T0', 10000+s*1000+t*10+v,
       jsonb_build_object('scenario','%[1]s'), 'RoCE training fabric VPC', '{"state":"ready"}'::jsonb
FROM generate_series(1,%[7]d) s CROSS JOIN generate_series(1,%[2]d) t
CROSS JOIN generate_series(1,%[8]d) v ON CONFLICT (id) DO NOTHING;

INSERT INTO instances (id, machine_id, network_config, nvlink_config, tenant_org, labels, name, description, hostname)
SELECT pg_temp.dante_uuid('%[1]s-instance-'||m), 'fm100hs'||lpad(to_hex(m),51,'0')||'0',
       '{"interfaces":[],"auto_config":null}'::jsonb, '{"gpu_configs":[]}'::jsonb,
       '%[1]s-tenant-org-'||(((m-1)%%%[2]d)+1), jsonb_build_object('scenario','%[1]s','workload','distributed-training'),
       'training-node-'||m, 'Mock large-model training worker', 'train-'||lpad(m::text,6,'0')
FROM generate_series(1,%[9]d) m ON CONFLICT (id) DO NOTHING;

INSERT INTO machine_validation (id, machine_id, name, end_time, description, total, completed, state, duration_to_complete)
SELECT pg_temp.dante_uuid('%[1]s-validation-'||m), 'fm100hs'||lpad(to_hex(m),51,'0')||'0',
       'factory-acceptance', now() - ((m%%24)||' hours')::interval, 'GPU, DPU, NVLink and fabric validation',
       24, 24, 'Completed', 420 FROM generate_series(1,%[6]d) m ON CONFLICT (id) DO NOTHING;
COMMIT;`, req.Scenario, req.Tenants, result.Racks, req.RacksPerSite, req.ComputeTraysPerRack, result.Machines, req.Sites, req.VPCsPerTenantPerSite, result.Instances, req.SwitchesPerRack, req.PowerShelvesPerRack)
}

func mockFlowSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	totalPhases := (result.Racks + 7) / 8
	return mockSQLPreamble(req) + fmt.Sprintf(`
INSERT INTO nvldomain (id, name)
SELECT pg_temp.dante_uuid('%[1]s-nvldomain-'||s), 'NVLink Domain Site '||s FROM generate_series(1,%[2]d) s
ON CONFLICT (id) DO NOTHING;

INSERT INTO rack (id, name, manufacturer, serial_number, description, location, nvldomain_id, status, ingested_at)
SELECT pg_temp.dante_uuid('%[1]s-rack-'||r), 'GB200 Rack '||r, 'NVIDIA', 'MOCK-RACK-'||lpad(r::text,6,'0'),
       jsonb_build_object('profile','GB200-NVL72','cooling','liquid'), jsonb_build_object('row',((r-1)/8)+1,'position',((r-1)%%8)+1),
       pg_temp.dante_uuid('%[1]s-nvldomain-'||(((r-1)/%[4]d)+1)), 'ingested', now()
FROM generate_series(1,%[3]d) r ON CONFLICT (id) DO NOTHING;

INSERT INTO component (id, name, type, manufacturer, model, serial_number, description,
                       firmware_version, rack_id, slot_id, tray_index, ingested_at)
SELECT pg_temp.dante_uuid('%[1]s-component-'||m), 'Compute Tray '||m, 'Compute', 'NVIDIA', 'GB200 Compute Tray',
       'MOCK-COMPUTE-'||lpad(m::text,7,'0'), jsonb_build_object('gpus',2,'dpus',2,'scenario','%[1]s'),
       '1.4.2', pg_temp.dante_uuid('%[1]s-rack-'||(((m-1)/%[5]d)+1)), ((m-1)%%%[5]d)+1,
       ((m-1)%%%[5]d)+1, now()
FROM generate_series(1,%[6]d) m ON CONFLICT (id) DO NOTHING;

INSERT INTO component (id, name, type, manufacturer, model, serial_number, description,
                       firmware_version, rack_id, slot_id, tray_index, ingested_at)
SELECT pg_temp.dante_uuid('%[1]s-switch-component-'||sw), 'NVSwitch Tray '||sw, 'NVSwitch', 'NVIDIA', 'NVLink Switch Tray',
       'MOCK-SWITCH-'||lpad(sw::text,7,'0'), jsonb_build_object('ports',72,'scenario','%[1]s'),
       '25.08', pg_temp.dante_uuid('%[1]s-rack-'||(((sw-1)/%[8]d)+1)), ((sw-1)%%%[8]d)+1,
       ((sw-1)%%%[8]d)+1, now()
FROM generate_series(1,%[3]d*%[8]d) sw ON CONFLICT (id) DO NOTHING;

INSERT INTO bmc (mac_address, type, component_id, ip_address, "user", password)
SELECT '02:70:'||lpad(to_hex((m/65536)%%256),2,'0')||':'||lpad(to_hex((m/256)%%256),2,'0')||':'||lpad(to_hex(m%%256),2,'0')||':01',
       'Redfish', pg_temp.dante_uuid('%[1]s-component-'||m),
       '172.28.'||((m-1)/250+1)||'.'||((m-1)%%250+1), 'mock-admin', 'mock-password'
FROM generate_series(1,%[6]d) m ON CONFLICT (mac_address) DO NOTHING;

INSERT INTO bmc (mac_address, type, component_id, ip_address, "user", password)
SELECT '02:71:'||lpad(to_hex((sw/65536)%%256),2,'0')||':'||lpad(to_hex((sw/256)%%256),2,'0')||':'||lpad(to_hex(sw%%256),2,'0')||':01',
       'Redfish', pg_temp.dante_uuid('%[1]s-switch-component-'||sw),
       '172.29.'||((sw-1)/250+1)||'.'||((sw-1)%%250+1), 'mock-admin', 'mock-password'
FROM generate_series(1,%[3]d*%[8]d) sw ON CONFLICT (mac_address) DO NOTHING;

INSERT INTO task (id, type, executor_type, information, description, rack_id, attributes, execution_id, status, message, finished_at)
SELECT pg_temp.dante_uuid('%[1]s-task-'||t),
       (ARRAY['firmware_update','health_check','inventory_refresh'])[((t-1)%%3)+1], 'temporal',
       jsonb_build_object('scenario','%[1]s','durationSeconds',120+(t%%900)), 'Historical AI factory operation',
       pg_temp.dante_uuid('%[1]s-rack-'||(((t-1)%%%[3]d)+1)), '[]'::jsonb, '%[1]s-execution-'||t,
       (CASE WHEN t%%20=0 THEN 'failed' ELSE 'completed' END),
       (CASE WHEN t%%20=0 THEN 'Synthetic recoverable failure' ELSE 'Completed successfully' END), now() - ((t%%720)||' hours')::interval
FROM generate_series(1,%[7]d) t ON CONFLICT (id) DO NOTHING;

INSERT INTO operation_rules (id, name, description, operation_type, operation_code, rule_definition, is_default)
VALUES (pg_temp.dante_uuid('%[1]s-operation-rule'), 'AI Factory Rolling Health Check',
        'Eight-rack waves with a health gate between phases', 'health_check', 'rack_health',
        '{"phases":[{"name":"canary","percentage":5},{"name":"waves","batchSize":8}],"failureThreshold":2}'::jsonb, true)
ON CONFLICT (id) DO NOTHING;

INSERT INTO operation_run (id, name, description, status, status_reason, status_message, selector, options,
                           operation_template, operation_type, operation_code, total_phases, started_at, finished_at)
VALUES (pg_temp.dante_uuid('%[1]s-operation-run'), 'Weekly AI Factory Health Sweep',
        'Completed rolling validation across every mock rack', 'completed', 'none', 'All rack waves completed',
        '{"kind":"all_racks"}'::jsonb, '{"maxConcurrency":8}'::jsonb,
        '{"operationType":"health_check","operationCode":"rack_health"}'::jsonb,
        'health_check', 'rack_health', %[9]d, now() - interval '3 hours', now() - interval '1 hour')
ON CONFLICT (id) DO NOTHING;

INSERT INTO operation_run_target (id, operation_run_id, rack_id, sequence_index, phase_index, status, message)
SELECT pg_temp.dante_uuid('%[1]s-operation-target-'||r), pg_temp.dante_uuid('%[1]s-operation-run'),
       pg_temp.dante_uuid('%[1]s-rack-'||r), r-1, (r-1)/8, 'completed', 'Rack health checks passed'
FROM generate_series(1,%[3]d) r ON CONFLICT (id) DO NOTHING;

INSERT INTO task_schedule (id, name, spec_type, spec, timezone, operation_template, overlap_policy, enabled, last_run_at)
VALUES (pg_temp.dante_uuid('%[1]s-task-schedule'), '%[1]s-weekly-health-sweep', 'cron', '0 2 * * 0', 'UTC',
        '{"operationType":"health_check","operationCode":"rack_health"}'::jsonb, 'skip', false, now() - interval '7 days')
ON CONFLICT (id) DO NOTHING;
COMMIT;`, req.Scenario, req.Sites, result.Racks, req.RacksPerSite, req.ComputeTraysPerRack, result.Machines, result.Tasks, req.SwitchesPerRack, totalPhases)
}

func mockPSMSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	count := result.Racks * req.PowerShelvesPerRack
	return mockSQLPreamble(req) + fmt.Sprintf(`
INSERT INTO pmc (mac_address, vendor, ip_address)
SELECT ('02:50:'||lpad(to_hex((p/65536)%%256),2,'0')||':'||lpad(to_hex((p/256)%%256),2,'0')||':'||lpad(to_hex(p%%256),2,'0')||':01')::macaddr,
       1, ('172.30.'||((p-1)/250+1)||'.'||((p-1)%%250+1))::inet
FROM generate_series(1,%[2]d) p ON CONFLICT DO NOTHING;

INSERT INTO firmware_update (pmc_mac_address, component, version_from, version_to, state, last_transition_time)
SELECT ('02:50:'||lpad(to_hex((p/65536)%%256),2,'0')||':'||lpad(to_hex((p/256)%%256),2,'0')||':'||lpad(to_hex(p%%256),2,'0')||':01')::macaddr,
       'PMC', '1.2.0', '1.4.2', 'Completed', now() - ((p%%168)||' hours')::interval
FROM generate_series(1,%[2]d) p ON CONFLICT DO NOTHING;
COMMIT;`, req.Scenario, count)
}

func mockNSMSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	count := result.Racks * req.SwitchesPerRack
	return mockSQLPreamble(req) + fmt.Sprintf(`
INSERT INTO nvswitch (uuid, vendor, bmc_mac_address, bmc_ip_address, nvos_mac_address, nvos_ip_address)
SELECT pg_temp.dante_uuid('%[1]s-nvswitch-'||s), 1,
       ('02:60:'||lpad(to_hex((s/65536)%%256),2,'0')||':'||lpad(to_hex((s/256)%%256),2,'0')||':'||lpad(to_hex(s%%256),2,'0')||':01')::macaddr,
       ('172.31.'||((s-1)/250+1)||'.'||((s-1)%%250+1))::inet,
       ('02:61:'||lpad(to_hex((s/65536)%%256),2,'0')||':'||lpad(to_hex((s/256)%%256),2,'0')||':'||lpad(to_hex(s%%256),2,'0')||':01')::macaddr,
       ('172.32.'||((s-1)/250+1)||'.'||((s-1)%%250+1))::inet
FROM generate_series(1,%[2]d) s ON CONFLICT (uuid) DO NOTHING;

INSERT INTO firmware_update (id, switch_uuid, component, bundle_version, strategy, state, version_from, version_to, version_actual, created_at, updated_at)
SELECT pg_temp.dante_uuid('%[1]s-nvswitch-fw-'||s), pg_temp.dante_uuid('%[1]s-nvswitch-'||s),
       'NVOS', '25.08-demo', 'rolling', 'COMPLETED', '25.04', '25.08', '25.08',
       now() - ((s%%168)||' hours')::interval, now() - ((s%%168)||' hours')::interval
FROM generate_series(1,%[2]d) s ON CONFLICT (id) DO NOTHING;
COMMIT;`, req.Scenario, count)
}

func destroySQLPreamble(req MockAIFactoryRequest) string {
	return mockSQLPreamble(req) + `CREATE TEMP TABLE dante_removed(count bigint) ON COMMIT DROP;
`
}

func destroyMockRESTSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	return destroySQLPreamble(req) + fmt.Sprintf(`
WITH d AS (DELETE FROM instance WHERE labels->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM machine WHERE labels->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM instance_type WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-instance-type-'||s) FROM generate_series(1,%[2]d) s) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM subnet WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-subnet-'||s||'-'||t||'-'||v||'-'||n) FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t CROSS JOIN generate_series(1,%[4]d) v CROSS JOIN generate_series(1,%[5]d) n) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM vpc WHERE labels->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM allocation WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-allocation-'||s||'-'||t) FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM tenant_account WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-account-'||t) FROM generate_series(1,%[3]d) t) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM tenant WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-tenant-'||t) FROM generate_series(1,%[3]d) t) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM tenant WHERE id=pg_temp.dante_uuid('%[1]s-ui-tenant') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM site WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-site-'||s) FROM generate_series(1,%[2]d) s) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (
  UPDATE machine AS m
  SET infrastructure_provider_id=(s.config->>'dante_original_infrastructure_provider_id')::uuid
  FROM site AS s
  WHERE s.config->>'dante_mock_scenario'='%[1]s'
    AND m.site_id=s.id
    AND m.infrastructure_provider_id=pg_temp.dante_uuid('%[1]s-provider')
    AND NULLIF(s.config->>'dante_original_infrastructure_provider_id','') IS NOT NULL
  RETURNING 1
) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (
  UPDATE site
  SET org=config->>'dante_original_org',
      infrastructure_provider_id=(config->>'dante_original_infrastructure_provider_id')::uuid,
      config=config-'dante_mock_scenario'-'dante_original_org'-'dante_original_infrastructure_provider_id'
  WHERE config->>'dante_mock_scenario'='%[1]s'
  RETURNING 1
) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM infrastructure_provider WHERE id=pg_temp.dante_uuid('%[1]s-provider') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM "user" WHERE id=pg_temp.dante_uuid('%[1]s-user') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
SELECT COALESCE(sum(count),0) FROM dante_removed;
COMMIT;`, req.Scenario, req.Sites, req.Tenants, req.VPCsPerTenantPerSite, req.SubnetsPerVPC)
}

func destroyMockCoreSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	return destroySQLPreamble(req) + fmt.Sprintf(`
WITH d AS (DELETE FROM machine_validation WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-validation-'||m) FROM generate_series(1,%[2]d) m) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM instances WHERE labels->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM vpcs WHERE labels->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM switches WHERE labels->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM power_shelves WHERE labels->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM machines WHERE labels->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM racks WHERE labels->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM tenants WHERE organization_id LIKE '%[1]s-tenant-org-%%' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
SELECT COALESCE(sum(count),0) FROM dante_removed;
COMMIT;`, req.Scenario, result.Machines)
}

func destroyMockFlowSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	return destroySQLPreamble(req) + fmt.Sprintf(`
WITH d AS (DELETE FROM task_schedule WHERE id=pg_temp.dante_uuid('%[1]s-task-schedule') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM operation_run_target WHERE operation_run_id=pg_temp.dante_uuid('%[1]s-operation-run') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM operation_run WHERE id=pg_temp.dante_uuid('%[1]s-operation-run') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM rack_rule_associations WHERE rule_id=pg_temp.dante_uuid('%[1]s-operation-rule') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM operation_rules WHERE id=pg_temp.dante_uuid('%[1]s-operation-rule') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM task WHERE execution_id LIKE '%[1]s-execution-%%' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM bmc WHERE component_id IN (SELECT id FROM component WHERE description->>'scenario'='%[1]s') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM component WHERE description->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM rack WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-rack-'||r) FROM generate_series(1,%[2]d) r) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM nvldomain WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-nvldomain-'||s) FROM generate_series(1,%[3]d) s) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
SELECT COALESCE(sum(count),0) FROM dante_removed;
COMMIT;`, req.Scenario, result.Racks, req.Sites)
}

func destroyMockPSMSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	count := result.Racks * req.PowerShelvesPerRack
	return destroySQLPreamble(req) + fmt.Sprintf(`
WITH addresses AS (SELECT ('02:50:'||lpad(to_hex((p/65536)%%256),2,'0')||':'||lpad(to_hex((p/256)%%256),2,'0')||':'||lpad(to_hex(p%%256),2,'0')||':01')::macaddr AS mac FROM generate_series(1,%[1]d) p), d AS (DELETE FROM firmware_update WHERE pmc_mac_address IN (SELECT mac FROM addresses) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH addresses AS (SELECT ('02:50:'||lpad(to_hex((p/65536)%%256),2,'0')||':'||lpad(to_hex((p/256)%%256),2,'0')||':'||lpad(to_hex(p%%256),2,'0')||':01')::macaddr AS mac FROM generate_series(1,%[1]d) p), d AS (DELETE FROM pmc WHERE mac_address IN (SELECT mac FROM addresses) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
SELECT COALESCE(sum(count),0) FROM dante_removed;
COMMIT;`, count)
}

func destroyMockNSMSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	count := result.Racks * req.SwitchesPerRack
	return destroySQLPreamble(req) + fmt.Sprintf(`
WITH d AS (DELETE FROM firmware_update WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-nvswitch-fw-'||s) FROM generate_series(1,%[2]d) s) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM nvswitch WHERE uuid IN (SELECT pg_temp.dante_uuid('%[1]s-nvswitch-'||s) FROM generate_series(1,%[2]d) s) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
SELECT COALESCE(sum(count),0) FROM dante_removed;
COMMIT;`, req.Scenario, count)
}
