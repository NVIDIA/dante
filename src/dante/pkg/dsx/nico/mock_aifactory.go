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

var mockScenarioPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,52}$`)

var mockOrganizationPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

var mockAIFactoryDatabases = []string{"nico_rest", "nico_system_nico", "flow", "psm", "nsm"}

type mockSchemaRequirement struct {
	Table   string
	Columns []string
}

var mockAIFactorySchemaRequirements = map[string][]mockSchemaRequirement{
	"nico_rest": {
		{Table: "user", Columns: []string{"id", "starfleet_id", "email", "first_name", "last_name", "org_data"}},
		{Table: "infrastructure_provider", Columns: []string{"id", "name", "display_name", "org", "org_display_name", "created_by", "created", "deleted"}},
		{Table: "site", Columns: []string{"id", "org", "infrastructure_provider_id", "config", "deleted"}},
		{Table: "tenant", Columns: []string{"id", "name", "display_name", "org", "org_display_name", "created_by", "created", "deleted"}},
		{Table: "tenant_account", Columns: []string{"id", "account_number", "tenant_id", "tenant_org", "infrastructure_provider_id", "infrastructure_provider_org", "subscription_tier", "status", "config", "created_by", "deleted"}},
		{Table: "tenant_site", Columns: []string{"id", "tenant_id", "tenant_org", "site_id", "enable_serial_console", "config", "created_by", "deleted"}},
		{Table: "vpc", Columns: []string{"id", "name", "description", "org", "infrastructure_provider_id", "tenant_id", "site_id", "network_virtualization_type", "controller_vpc_id", "active_vni", "labels", "status", "is_missing_on_site", "created_by", "vni", "deleted"}},
		{Table: "subnet", Columns: []string{"id", "name", "description", "org", "site_id", "vpc_id", "tenant_id", "controller_network_segment_id", "routing_type", "ipv4_prefix", "ipv4_gateway", "prefix_length", "mtu", "status", "is_missing_on_site", "created_by", "deleted"}},
		{Table: "allocation", Columns: []string{"id", "name", "description", "infrastructure_provider_id", "tenant_id", "site_id", "status", "created_by", "deleted"}},
		{Table: "allocation_constraint", Columns: []string{"id", "allocation_id", "resource_type", "resource_type_id", "constraint_type", "constraint_value", "derived_resource_id", "created_by", "deleted"}},
		{Table: "instance_type", Columns: []string{"id", "name", "display_name", "description", "controller_machine_type", "infrastructure_provider_id", "infinity_resource_type_id", "site_id", "labels", "status", "created_by", "version", "deleted"}},
		{Table: "machine", Columns: []string{"id", "infrastructure_provider_id", "site_id", "instance_type_id", "controller_machine_id", "controller_machine_type", "hw_sku_device_type", "vendor", "product_name", "serial_number", "metadata", "is_in_maintenance", "is_usable_by_tenant", "maintenance_message", "is_network_degraded", "network_health_message", "health", "default_mac_address", "hostname", "is_assigned", "labels", "status", "is_missing_on_site", "deleted"}},
		{Table: "machine_instance_type", Columns: []string{"id", "machine_id", "instance_type_id", "deleted"}},
		{Table: "machine_capability", Columns: []string{"id", "machine_id", "instance_type_id"}},
		{Table: "machine_interface", Columns: []string{"id", "machine_id"}},
		{Table: "expected_machine", Columns: []string{"id", "machine_id"}},
		{Table: "instance", Columns: []string{"id", "name", "description", "tenant_id", "infrastructure_provider_id", "site_id", "network_security_group_id", "network_security_group_propagation_details", "instance_type_id", "vpc_id", "machine_id", "controller_instance_id", "hostname", "operating_system_id", "ipxe_script", "always_boot_with_custom_ipxe", "phone_home_enabled", "user_data", "auto_network", "labels", "is_update_pending", "infinity_rcr_status", "status", "power_status", "is_missing_on_site", "created_by", "deleted"}},
		{Table: "interface", Columns: []string{"id", "instance_id", "machine_interface_id"}},
		{Table: "infiniband_interface", Columns: []string{"id", "instance_id"}},
		{Table: "nvlink_interface", Columns: []string{"id", "instance_id"}},
		{Table: "ssh_key_group_instance_association", Columns: []string{"id", "instance_id"}},
		{Table: "dpu_extension_service_deployment", Columns: []string{"id", "instance_id"}},
		{Table: "operating_system", Columns: []string{"id", "name", "description", "org", "infrastructure_provider_id", "tenant_id", "controller_operating_system_id", "version", "type", "image_url", "image_sha", "image_disk", "root_fs_id", "root_fs_label", "allow_override", "enable_block_storage", "phone_home_enabled", "is_active", "status", "deactivation_note", "created_by", "deleted"}},
		{Table: "operating_system_site_association", Columns: []string{"id", "operating_system_id", "site_id", "version", "status", "controller_state", "is_missing_on_site", "created_by", "deleted"}},
		{Table: "ssh_key", Columns: []string{"id", "name", "org", "tenant_id", "public_key", "fingerprint", "expires", "created_by", "deleted"}},
		{Table: "sshkey_group", Columns: []string{"id", "name", "description", "org", "tenant_id", "version", "status", "created_by", "deleted"}},
		{Table: "ssh_key_association", Columns: []string{"id", "ssh_key_id", "sshkey_group_id", "created_by", "deleted"}},
		{Table: "ssh_key_group_site_association", Columns: []string{"id", "sshkey_group_id", "site_id", "version", "status", "is_missing_on_site", "created_by", "deleted"}},
		{Table: "audit_entry", Columns: []string{"id", "endpoint", "query_params", "method", "body", "status_code", "status_message", "client_ip", "user_id", "org_name", "extra_data", "timestamp", "duration", "api_version"}},
	},
	"nico_system_nico": {
		{Table: "tenants", Columns: []string{"organization_id", "version", "organization_name", "routing_profile_type"}},
		{Table: "machine_skus", Columns: []string{"id", "description", "components", "schema_version", "device_type"}},
		{Table: "expected_racks", Columns: []string{"rack_id", "rack_profile_id", "metadata_name", "metadata_description", "metadata_labels"}},
		{Table: "expected_machines", Columns: []string{"serial_number", "bmc_mac_address", "bmc_username", "bmc_password", "metadata_name", "metadata_description", "metadata_labels", "sku_id", "id", "rack_id", "dpf_enabled", "bmc_ip_address"}},
		{Table: "expected_switches", Columns: []string{"serial_number", "bmc_mac_address", "bmc_username", "bmc_password", "metadata_name", "metadata_description", "metadata_labels", "rack_id", "expected_switch_id", "bmc_ip_address"}},
		{Table: "expected_power_shelves", Columns: []string{"serial_number", "bmc_mac_address", "bmc_username", "bmc_password", "metadata_name", "metadata_description", "metadata_labels", "rack_id", "bmc_ip_address", "expected_power_shelf_id"}},
		{Table: "instance_types", Columns: []string{"id", "name", "version", "labels", "desired_capabilities", "description", "deleted"}},
		{Table: "racks", Columns: []string{"id", "config", "controller_state", "labels", "name", "description", "rack_profile_id", "deleted"}},
		{Table: "machines", Columns: []string{"id", "controller_state", "instance_type_id", "health_reports", "labels", "name", "description", "hw_sku", "dpf", "rack_id", "slot_number", "tray_index", "update_complete"}},
		{Table: "machine_topologies", Columns: []string{"machine_id", "topology", "created", "updated", "topology_update_needed"}},
		{Table: "power_options", Columns: []string{"host_id"}},
		{Table: "switches", Columns: []string{"id", "name", "config", "status", "controller_state", "bmc_mac_address", "labels", "description", "rack_id", "slot_number", "tray_index", "is_primary", "deleted"}},
		{Table: "power_shelves", Columns: []string{"id", "name", "config", "status", "controller_state", "bmc_mac_address", "labels", "description", "rack_id", "deleted"}},
		{Table: "vpcs", Columns: []string{"id", "name", "organization_id", "version", "vni", "labels", "description", "status", "deleted"}},
		{Table: "instances", Columns: []string{"id", "machine_id", "network_config", "nvlink_config", "tenant_org", "instance_type_id", "labels", "name", "description", "hostname", "deleted"}},
		{Table: "machine_validation", Columns: []string{"id", "machine_id", "name", "end_time", "description", "total", "completed", "state", "duration_to_complete"}},
		{Table: "sitewide_credential_rotation", Columns: []string{"credential_type", "target_version"}},
		{Table: "device_credential_rotation", Columns: []string{"device_mac", "credential_type", "current_version", "rotating_to_version", "rotate_attempts", "rotate_last_attempt_at", "rotate_last_error_redacted", "rotate_quarantined_until", "rotate_job_id"}},
	},
	"flow": {
		{Table: "nvldomain", Columns: []string{"id", "name", "deleted_at"}},
		{Table: "rack", Columns: []string{"id", "name", "manufacturer", "serial_number", "description", "location", "nvldomain_id", "status", "ingested_at", "external_id", "deleted_at"}},
		{Table: "component", Columns: []string{"id", "name", "type", "manufacturer", "model", "serial_number", "description", "firmware_version", "rack_id", "slot_id", "tray_index", "ingested_at", "external_id", "deleted_at"}},
		{Table: "bmc", Columns: []string{"mac_address", "type", "component_id", "ip_address", "user", "password"}},
		{Table: "task", Columns: []string{"id", "type", "executor_type", "information", "description", "rack_id", "attributes", "execution_id", "status", "message", "finished_at"}},
		{Table: "operation_rules", Columns: []string{"id", "name", "description", "operation_type", "operation_code", "rule_definition", "is_default"}},
		{Table: "rack_rule_associations", Columns: []string{"rule_id"}},
		{Table: "operation_run", Columns: []string{"id", "name", "description", "status", "status_reason", "status_message", "selector", "options", "operation_template", "operation_type", "operation_code", "current_phase_index", "started_at", "finished_at"}},
		{Table: "operation_run_target", Columns: []string{"id", "operation_run_id", "rack_id", "sequence_index", "phase_index", "components_by_type", "task_id", "status", "message", "retry_after", "retry_state"}},
		{Table: "task_schedule", Columns: []string{"id", "name", "spec_type", "spec", "timezone", "operation_template", "overlap_policy", "enabled", "next_run_at", "last_run_at"}},
	},
	"psm": {
		{Table: "pmc", Columns: []string{"mac_address", "vendor", "ip_address"}},
		{Table: "firmware_update", Columns: []string{"pmc_mac_address", "component", "version_from", "version_to", "state", "last_transition_time"}},
	},
	"nsm": {
		{Table: "nvswitch", Columns: []string{"uuid", "vendor", "bmc_mac_address", "bmc_ip_address", "nvos_mac_address", "nvos_ip_address"}},
		{Table: "firmware_update", Columns: []string{"id", "switch_uuid", "component", "bundle_version", "strategy", "state", "version_from", "version_to", "version_actual", "created_at", "updated_at"}},
	},
}

func mockSchemaCompatibilitySQL(database string) string {
	return schemaCompatibilitySQL(mockAIFactorySchemaRequirements[database])
}

func mockCleanupSchemaCompatibilitySQL(database string) string {
	requirements := mockAIFactorySchemaRequirements[database]
	if database == "psm" || database == "nsm" {
		requirements = requirements[:1]
	}
	return schemaCompatibilitySQL(requirements)
}

func schemaCompatibilitySQL(requirements []mockSchemaRequirement) string {
	checks := make([]string, 0, len(requirements)*2)
	for _, requirement := range requirements {
		checks = append(checks, fmt.Sprintf("to_regclass('public.%s') IS NOT NULL", requirement.Table))
		for _, column := range requirement.Columns {
			checks = append(checks, fmt.Sprintf("EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='%s' AND column_name='%s')", requirement.Table, column))
		}
	}
	return "SELECT " + strings.Join(checks, " AND ")
}

type MockAIFactoryRequest struct {
	Confirm                   bool
	RequireAllDatabases       bool
	Scenario                  string
	Organization              string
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
	Scenario     string
	Organization string
	Seed         int
	Databases    []MockDatabaseResult
	Sites        int
	Tenants      int
	Racks        int
	Machines     int
	Instances    int
	VPCs         int
	Subnets      int
	Allocations  int
	Tasks        int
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
	organization := req.Organization
	if organization == "" {
		organization = "test-org"
	}
	if !mockOrganizationPattern.MatchString(organization) {
		return MockAIFactoryResult{}, fmt.Errorf("organization must match %s", mockOrganizationPattern.String())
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
		Scenario: req.Scenario, Organization: organization, Seed: req.Seed, Sites: req.Sites, Tenants: req.Tenants,
		Racks: racks, Machines: machines,
		Instances:   machines * req.MachineUtilizationPercent / 100,
		VPCs:        req.Sites * req.Tenants * req.VPCsPerTenantPerSite,
		Subnets:     req.Sites * req.Tenants * req.VPCsPerTenantPerSite * req.SubnetsPerVPC,
		Allocations: req.Sites * req.Tenants,
		Tasks:       req.HistoricalTasks,
	}, nil
}

func expectedMockDatabaseResults(req MockAIFactoryRequest, result MockAIFactoryResult) []MockDatabaseResult {
	components := result.Machines + result.Racks*(req.SwitchesPerRack+req.PowerShelvesPerRack)
	return []MockDatabaseResult{
		{Name: "nico_rest", Status: "dry-run", Rows: 16 + result.Sites + result.Tenants*2 + result.VPCs + result.Subnets + result.Allocations*2 + result.Machines*2 + result.Instances},
		{Name: "nico_system_nico", Status: "dry-run", Rows: 1 + result.Sites + result.Tenants + result.Racks*2 + result.Machines*6 + result.Instances + result.VPCs + result.Racks*(req.SwitchesPerRack+req.PowerShelvesPerRack)*2},
		{Name: "flow", Status: "dry-run", Rows: result.Sites + result.Racks + components*2 + result.Tasks + result.Racks + 3},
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
database_schema_compatible() {
  kubectl exec -n postgres "${primary}" -- su postgres -c "psql -X -d '$1' -tAc \"$2\"" | grep -qx t
}
`)
	identitySQL := fmt.Sprintf(
		"SELECT NOT EXISTS (SELECT 1 FROM site WHERE config->>'dante_mock_scenario'='%s' AND (config->>'dante_mock_organization' IS DISTINCT FROM '%s' OR config->>'dante_mock_seed' IS DISTINCT FROM '%d'))",
		req.Scenario, result.Organization, req.Seed,
	)
	fmt.Fprintf(&script, "if database_exists %s && database_schema_compatible %s %s; then\n", shellQuote("nico_rest"), shellQuote("nico_rest"), shellQuote(mockCleanupSchemaCompatibilitySQL("nico_rest")))
	fmt.Fprintf(&script, "  if ! database_schema_compatible %s %s; then\n", shellQuote("nico_rest"), shellQuote(identitySQL))
	fmt.Fprintf(&script, "    echo %s >&2\n", shellQuote(fmt.Sprintf("mock cleanup identity does not match scenario %s organization %s seed %d", req.Scenario, result.Organization, req.Seed)))
	script.WriteString("    exit 1\n  fi\nfi\n")
	if req.RequireAllDatabases {
		appendRequiredMockSchemaPreflight(&script, "cleanup")
	}
	appendDestroyMockDatabasePhase(&script, "nico_system_nico", req.RequireAllDatabases, destroyMockCoreSQL(req, result))
	appendDestroyMockDatabasePhase(&script, "flow", req.RequireAllDatabases, destroyMockFlowSQL(req, result))
	appendDestroyMockDatabasePhase(&script, "psm", req.RequireAllDatabases, destroyMockPSMSQL(req, result))
	appendDestroyMockDatabasePhase(&script, "nsm", req.RequireAllDatabases, destroyMockNSMSQL(req, result))
	appendDestroyMockDatabasePhase(&script, "nico_rest", req.RequireAllDatabases, destroyMockRESTSQL(req, result))
	if req.RequireAllDatabases {
		script.WriteString(`[ "${missing}" -eq 0 ] || { echo "One or more required NICo domain databases are absent" >&2; exit 1; }
`)
	}
	return script.String()
}

func appendDestroyMockDatabasePhase(script *strings.Builder, database string, required bool, sql string) {
	fmt.Fprintf(script, "if database_exists %s && database_schema_compatible %s %s; then\n", shellQuote(database), shellQuote(database), shellQuote(mockCleanupSchemaCompatibilitySQL(database)))
	fmt.Fprintf(script, "  removed=$(kubectl exec -i -n postgres \"${primary}\" -- su postgres -c %s <<'DANTE_DESTROY_MOCK_SQL_%s'\n", shellQuote("psql -X -d "+database+" -v ON_ERROR_STOP=1 -qAt"), strings.ToUpper(database))
	script.WriteString(sql)
	fmt.Fprintf(script, "\nDANTE_DESTROY_MOCK_SQL_%s\n  )\n", strings.ToUpper(database))
	fmt.Fprintf(script, "  echo \"DANTE_NICO_MOCK_DESTROY_DB_%s=removed,${removed:-0}\"\n", database)
	script.WriteString("else\n")
	fmt.Fprintf(script, "  echo %s\n", shellQuote(fmt.Sprintf("DANTE_NICO_MOCK_DESTROY_DB_%s=skipped,0,database absent or schema incompatible", database)))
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
database_schema_compatible() {
  kubectl exec -n postgres "${primary}" -- su postgres -c "psql -X -d '$1' -tAc \"$2\"" | grep -qx t
}
initialize_component_database() {
  database="$1"
  container="$2"
  binary="$3"
  secret="$4"
  schema_query="$5"
  if database_exists "${database}" && ! database_schema_compatible "${database}" "${schema_query}"; then
    username="$(kubectl get secret -n flow "${secret}" -o jsonpath='{.data.username}' | base64 -d)"
    password="$(kubectl get secret -n flow "${secret}" -o jsonpath='{.data.password}' | base64 -d)"
    kubectl exec -n flow deployment/flow -c "${container}" -- "${binary}" migrate \
      --host %s --port 5432 \
      --dbname "${database}" --user "${username}" --password "${password}" \
      --certificate /var/run/secrets/spiffe.io/ca.crt
  fi
}
`, nicoPostgresServiceDNS)
	fmt.Fprintf(&script, "initialize_component_database psm psm /app/psm psm.nico.nico-pg-cluster.credentials %s\n", shellQuote(mockSchemaCompatibilitySQL("psm")))
	fmt.Fprintf(&script, "initialize_component_database nsm nsm /app/nsm nsm.nico.nico-pg-cluster.credentials %s\n", shellQuote(mockSchemaCompatibilitySQL("nsm")))
	if req.RequireAllDatabases {
		appendRequiredMockSchemaPreflight(&script, "population")
	}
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
	fmt.Fprintf(script, "if database_exists %s && database_schema_compatible %s %s; then\n", shellQuote(database), shellQuote(database), shellQuote(mockSchemaCompatibilitySQL(database)))
	fmt.Fprintf(script, "  kubectl exec -i -n postgres \"${primary}\" -- su postgres -c %s <<'DANTE_MOCK_SQL_%s'\n", shellQuote("psql -X -d "+database+" -v ON_ERROR_STOP=1 -q"), strings.ToUpper(database))
	script.WriteString(sql)
	fmt.Fprintf(script, "\nDANTE_MOCK_SQL_%s\n", strings.ToUpper(database))
	fmt.Fprintf(script, "  echo %s\n", shellQuote(fmt.Sprintf("DANTE_NICO_MOCK_DB_%s=populated,%d", database, rows)))
	script.WriteString("else\n")
	fmt.Fprintf(script, "  echo %s\n", shellQuote(fmt.Sprintf("DANTE_NICO_MOCK_DB_%s=skipped,0,database absent or schema incompatible", database)))
	if required {
		script.WriteString("  missing=1\n")
	}
	script.WriteString("fi\n")
}

func appendRequiredMockSchemaPreflight(script *strings.Builder, operation string) {
	script.WriteString("preflight_failed=0\n")
	for _, database := range mockAIFactoryDatabases {
		compatibilitySQL := mockSchemaCompatibilitySQL(database)
		if operation == "cleanup" {
			compatibilitySQL = mockCleanupSchemaCompatibilitySQL(database)
		}
		fmt.Fprintf(script, "if ! database_exists %s; then\n", shellQuote(database))
		fmt.Fprintf(script, "  echo %s >&2\n", shellQuote(fmt.Sprintf("mock %s preflight: required database %s is absent", operation, database)))
		script.WriteString("  preflight_failed=1\n")
		fmt.Fprintf(script, "elif ! database_schema_compatible %s %s; then\n", shellQuote(database), shellQuote(compatibilitySQL))
		fmt.Fprintf(script, "  echo %s >&2\n", shellQuote(fmt.Sprintf("mock %s preflight: database %s has an incompatible schema", operation, database)))
		script.WriteString("  preflight_failed=1\n")
		script.WriteString("fi\n")
	}
	script.WriteString(`[ "${preflight_failed}" -eq 0 ] || { echo "Mock fixture schema preflight failed before any fixture transaction" >&2; exit 1; }
`)
}

func mockSQLPreamble(req MockAIFactoryRequest) string {
	return fmt.Sprintf(`BEGIN;
CREATE OR REPLACE FUNCTION pg_temp.dante_uuid(value text) RETURNS uuid
LANGUAGE SQL IMMUTABLE AS $fn$
  SELECT (substr(md5(value||':%[1]d'),1,8)||'-'||substr(md5(value||':%[1]d'),9,4)||'-4'||substr(md5(value||':%[1]d'),14,3)||'-a'||substr(md5(value||':%[1]d'),18,3)||'-'||substr(md5(value||':%[1]d'),21,12))::uuid
$fn$;
CREATE OR REPLACE FUNCTION pg_temp.dante_device_id(prefix text, value bigint) RETURNS text
LANGUAGE SQL IMMUTABLE AS $fn$
  SELECT prefix||substr(md5(prefix||':%[2]s:'||value||':%[1]d'),1,32)||substr(md5('%[2]s:'||prefix||':'||value||':%[1]d'),1,8)||lpad(to_hex(value),11,'0')||'0'
$fn$;
CREATE OR REPLACE FUNCTION pg_temp.dante_mac(value text) RETURNS text
LANGUAGE SQL IMMUTABLE AS $fn$
  SELECT '02:'||substr(md5(value||':%[2]s:%[1]d'),1,2)||':'||substr(md5(value||':%[2]s:%[1]d'),3,2)||':'||substr(md5(value||':%[2]s:%[1]d'),5,2)||':'||substr(md5(value||':%[2]s:%[1]d'),7,2)||':'||substr(md5(value||':%[2]s:%[1]d'),9,2)
$fn$;
`, req.Seed, req.Scenario)
}

func mockRESTSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	return mockSQLPreamble(req) + fmt.Sprintf(`
DO $block$
BEGIN
  IF EXISTS (
    SELECT 1 FROM "user"
    WHERE id=pg_temp.dante_uuid('%[1]s-user')
      AND (starfleet_id IS DISTINCT FROM '%[1]s-admin'
        OR (org_data ? '%[9]s' AND (
          org_data->'%[9]s'->>'danteMockScenario' IS DISTINCT FROM '%[1]s'
          OR org_data->'%[9]s'->>'danteMockSeed' IS DISTINCT FROM '%[10]d')))
  ) THEN
    RAISE EXCEPTION 'mock user ID or organization route collides with non-fixture data for scenario %%', '%[1]s';
  END IF;
END
$block$;

INSERT INTO "user" (id, starfleet_id, email, first_name, last_name, org_data)
VALUES (pg_temp.dante_uuid('%[1]s-user'), '%[1]s-admin', 'operator@mock.example', 'Avery', 'Operator',
        jsonb_build_object('%[9]s', jsonb_build_object(
          'id', 1, 'name', '%[9]s', 'displayName', 'Mock AI Factory',
          'orgType', 'ENTERPRISE', 'roles', jsonb_build_array('PROVIDER_ADMIN','TENANT_ADMIN'),
          'danteMockScenario', '%[1]s', 'danteMockSeed', %[10]d,
          'danteMockUserCreated', true)))
ON CONFLICT (id) DO UPDATE SET
  org_data=COALESCE("user".org_data, '{}'::jsonb) || jsonb_build_object(
    '%[9]s', EXCLUDED.org_data->'%[9]s' || jsonb_build_object(
      'danteMockUserCreated',COALESCE("user".org_data->'%[9]s'->>'danteMockUserCreated','false')='true'));

DO $block$
BEGIN
  IF EXISTS (
    SELECT 1 FROM site
    WHERE config->>'dante_mock_scenario'='%[1]s'
      AND config->>'dante_mock_organization' IS DISTINCT FROM '%[9]s'
  ) THEN
    RAISE EXCEPTION 'scenario %% is already attached to a different organization', '%[1]s';
  END IF;
  IF EXISTS (
    SELECT 1 FROM site
    WHERE config->>'dante_mock_scenario'='%[1]s'
      AND config->>'dante_mock_seed' IS DISTINCT FROM '%[10]d'
  ) THEN
    RAISE EXCEPTION 'scenario %% is already attached to a different seed', '%[1]s';
  END IF;
  IF EXISTS (
    SELECT 1 FROM site
    WHERE config->>'dante_mock_scenario'='%[1]s'
      AND config->>'flow' IS DISTINCT FROM 'true'
  ) THEN
    RAISE EXCEPTION 'scenario %% is attached to a site without Flow enabled', '%[1]s';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM site
    WHERE config->>'dante_mock_scenario'='%[1]s'
       OR (deleted IS NULL AND config->>'flow'='true' AND config->>'dante_mock_scenario' IS NULL)
  ) THEN
    RAISE EXCEPTION 'no live NICo site is available for mock scenario %%', '%[1]s';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM site WHERE config->>'dante_mock_scenario'='%[1]s')
    AND NOT EXISTS (
      SELECT 1 FROM site
      WHERE deleted IS NULL AND org='%[9]s' AND config->>'flow'='true'
        AND config->>'dante_mock_scenario' IS NULL
    )
    AND 1 < (
      SELECT count(*) FROM site
      WHERE deleted IS NULL AND config->>'flow'='true'
        AND config->>'dante_mock_scenario' IS NULL
    )
  THEN
    RAISE EXCEPTION 'multiple Flow-enabled NICo sites are available; choose an organization with an unambiguous site';
  END IF;
END
$block$;

WITH candidates AS (
    SELECT id, 0 AS priority FROM site WHERE config->>'dante_mock_scenario'='%[1]s'
    UNION ALL
    SELECT id, 1 FROM site
    WHERE deleted IS NULL AND org='%[9]s' AND config->>'flow'='true'
      AND config->>'dante_mock_scenario' IS NULL
    UNION ALL
    SELECT id, 2 FROM site
    WHERE deleted IS NULL AND config->>'flow'='true'
      AND config->>'dante_mock_scenario' IS NULL
), anchor AS (
    SELECT id FROM candidates ORDER BY priority, id LIMIT 1
)
UPDATE site
SET config=CASE WHEN config->>'dante_mock_scenario'='%[1]s' THEN config ELSE
      COALESCE(config, '{}'::jsonb) || jsonb_build_object(
        'dante_mock_scenario','%[1]s',
        'dante_mock_organization','%[9]s',
        'dante_mock_seed',%[10]d,
        'dante_original_org',org,
        'dante_original_infrastructure_provider_id',infrastructure_provider_id::text)
    END
WHERE id=(SELECT id FROM anchor);

CREATE OR REPLACE FUNCTION pg_temp.dante_site_id() RETURNS uuid
LANGUAGE SQL STABLE AS $fn$
  SELECT id FROM site
  WHERE config->>'dante_mock_scenario'='%[1]s'
    AND config->>'dante_mock_organization'='%[9]s'
    AND config->>'dante_mock_seed'='%[10]d'
    AND config->>'flow'='true'
  ORDER BY id LIMIT 1
$fn$;

CREATE OR REPLACE FUNCTION pg_temp.dante_provider_id() RETURNS uuid
LANGUAGE SQL STABLE AS $fn$
  SELECT COALESCE(
    (SELECT s.infrastructure_provider_id
       FROM site s JOIN infrastructure_provider p ON p.id=s.infrastructure_provider_id
      WHERE s.id=pg_temp.dante_site_id() AND p.org='%[9]s' AND p.deleted IS NULL),
    (SELECT p.id FROM infrastructure_provider p
      WHERE p.org='%[9]s' AND p.deleted IS NULL ORDER BY p.created, p.id LIMIT 1),
    pg_temp.dante_uuid('%[1]s-provider'))
$fn$;

DO $block$
BEGIN
  IF EXISTS (
    SELECT 1 FROM infrastructure_provider
    WHERE id=pg_temp.dante_uuid('%[1]s-provider')
      AND (name IS DISTINCT FROM '%[1]s-provider'
        OR org IS DISTINCT FROM '%[9]s'
        OR created_by IS DISTINCT FROM pg_temp.dante_uuid('%[1]s-user'))
  ) THEN
    RAISE EXCEPTION 'mock provider ID collides with non-fixture data for scenario %%', '%[1]s';
  END IF;
END
$block$;

INSERT INTO infrastructure_provider (id, name, display_name, org, org_display_name, created_by)
SELECT pg_temp.dante_uuid('%[1]s-provider'), '%[1]s-provider', 'Mock AI Factory Provider',
       '%[9]s', 'Mock AI Factory', pg_temp.dante_uuid('%[1]s-user')
WHERE NOT EXISTS (
  SELECT 1 FROM infrastructure_provider WHERE org='%[9]s' AND deleted IS NULL
)
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, display_name=EXCLUDED.display_name, org=EXCLUDED.org,
  org_display_name=EXCLUDED.org_display_name, deleted=NULL;

UPDATE site
SET org='%[9]s', infrastructure_provider_id=pg_temp.dante_provider_id(),
    config=config || jsonb_build_object('dante_mock_infrastructure_provider_id',pg_temp.dante_provider_id()::text)
WHERE id=pg_temp.dante_site_id();

INSERT INTO tenant (id, name, display_name, org, org_display_name, created_by)
SELECT pg_temp.dante_uuid('%[1]s-ui-tenant'), '%[9]s', 'Mock AI Factory Tenant (%[1]s)',
       '%[9]s', 'Mock AI Factory', pg_temp.dante_uuid('%[1]s-user')
WHERE NOT EXISTS (SELECT 1 FROM tenant WHERE org='%[9]s' AND deleted IS NULL)
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, display_name=EXCLUDED.display_name, org=EXCLUDED.org,
  org_display_name=EXCLUDED.org_display_name, deleted=NULL;

CREATE OR REPLACE FUNCTION pg_temp.dante_tenant_id() RETURNS uuid
LANGUAGE SQL STABLE AS $fn$
  SELECT id FROM tenant WHERE org='%[9]s' AND deleted IS NULL
  ORDER BY (name='%[9]s') DESC, created, id LIMIT 1
$fn$;

DO $block$
BEGIN
  IF EXISTS (
    SELECT 1 FROM tenant_account existing
    WHERE (existing.id=pg_temp.dante_uuid('%[1]s-ui-account')
        OR existing.account_number='AIF-'||upper(substr(md5('%[1]s:%[10]d:ui-account'),1,8))||'-000000')
      AND NOT (
        existing.id=pg_temp.dante_uuid('%[1]s-ui-account')
        AND existing.account_number='AIF-'||upper(substr(md5('%[1]s:%[10]d:ui-account'),1,8))||'-000000'
        AND existing.created_by=pg_temp.dante_uuid('%[1]s-user')
        AND existing.config->>'danteMockScenario'='%[1]s'
        AND existing.config->>'danteMockOrganization'='%[9]s'
        AND existing.config->>'danteMockSeed'='%[10]d')
  ) THEN
    RAISE EXCEPTION 'mock UI tenant account identity collides with non-fixture data for scenario %%', '%[1]s';
  END IF;
END
$block$;

UPDATE tenant_account AS fixture
SET deleted=current_timestamp
WHERE fixture.id=pg_temp.dante_uuid('%[1]s-ui-account')
  AND fixture.deleted IS NULL
  AND fixture.created_by=pg_temp.dante_uuid('%[1]s-user')
  AND fixture.config->>'danteMockScenario'='%[1]s'
  AND fixture.config->>'danteMockOrganization'='%[9]s'
  AND fixture.config->>'danteMockSeed'='%[10]d'
  AND EXISTS (
    SELECT 1 FROM tenant_account existing
    WHERE existing.infrastructure_provider_id=pg_temp.dante_provider_id()
      AND existing.tenant_org='%[9]s'
      AND existing.deleted IS NULL
      AND existing.id<>pg_temp.dante_uuid('%[1]s-ui-account')
  );

INSERT INTO tenant_account (id, account_number, tenant_id, tenant_org, infrastructure_provider_id,
                            infrastructure_provider_org, subscription_tier, status, config, created_by)
SELECT pg_temp.dante_uuid('%[1]s-ui-account'),
       'AIF-'||upper(substr(md5('%[1]s:%[10]d:ui-account'),1,8))||'-000000',
       pg_temp.dante_tenant_id(), '%[9]s', pg_temp.dante_provider_id(), '%[9]s',
       'enterprise', 'Ready', jsonb_build_object(
         'targetedInstanceCreation',true, 'danteMockScenario','%[1]s',
         'danteMockOrganization','%[9]s', 'danteMockSeed','%[10]d'),
       pg_temp.dante_uuid('%[1]s-user')
WHERE NOT EXISTS (
  SELECT 1 FROM tenant_account existing
  WHERE existing.infrastructure_provider_id=pg_temp.dante_provider_id()
    AND existing.tenant_org='%[9]s'
    AND existing.deleted IS NULL
    AND existing.id<>pg_temp.dante_uuid('%[1]s-ui-account')
)
ON CONFLICT (id) DO UPDATE SET
  account_number=EXCLUDED.account_number, tenant_id=EXCLUDED.tenant_id,
  tenant_org=EXCLUDED.tenant_org, infrastructure_provider_id=EXCLUDED.infrastructure_provider_id,
  infrastructure_provider_org=EXCLUDED.infrastructure_provider_org,
  subscription_tier=EXCLUDED.subscription_tier, status=EXCLUDED.status,
  config=EXCLUDED.config, deleted=NULL;

INSERT INTO tenant (id, name, display_name, org, org_display_name, created_by)
SELECT pg_temp.dante_uuid('%[1]s-tenant-'||t), '%[1]s-tenant-'||lpad(t::text,3,'0'),
       'AI Research Tenant '||t, '%[1]s-tenant-org-'||t, 'AI Research Tenant '||t,
       pg_temp.dante_uuid('%[1]s-user') FROM generate_series(1,%[3]d) t
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, display_name=EXCLUDED.display_name, org=EXCLUDED.org,
  org_display_name=EXCLUDED.org_display_name, deleted=NULL;

INSERT INTO tenant_account (id, account_number, tenant_id, tenant_org, infrastructure_provider_id,
                            infrastructure_provider_org, subscription_tier, status, config, created_by)
SELECT pg_temp.dante_uuid('%[1]s-account-'||t), 'AIF-'||upper(substr(md5('%[1]s:%[10]d'),1,8))||'-'||lpad(t::text,6,'0'),
       pg_temp.dante_uuid('%[1]s-tenant-'||t), '%[1]s-tenant-org-'||t,
       pg_temp.dante_provider_id(), '%[9]s', 'enterprise', 'Ready',
       '{"targetedInstanceCreation":true}'::jsonb, pg_temp.dante_uuid('%[1]s-user')
FROM generate_series(1,%[3]d) t ON CONFLICT (id) DO UPDATE SET
  account_number=EXCLUDED.account_number, tenant_id=EXCLUDED.tenant_id,
  tenant_org=EXCLUDED.tenant_org, infrastructure_provider_id=EXCLUDED.infrastructure_provider_id,
  infrastructure_provider_org=EXCLUDED.infrastructure_provider_org,
  subscription_tier=EXCLUDED.subscription_tier, status=EXCLUDED.status,
  config=EXCLUDED.config, deleted=NULL;

INSERT INTO tenant_site (id, tenant_id, tenant_org, site_id, enable_serial_console, config, created_by)
VALUES (pg_temp.dante_uuid('%[1]s-tenant-site'), pg_temp.dante_tenant_id(), '%[9]s',
        pg_temp.dante_site_id(), false, '{"targetedInstanceCreation":true}'::jsonb,
        pg_temp.dante_uuid('%[1]s-user'))
ON CONFLICT (id) DO UPDATE SET
  tenant_id=EXCLUDED.tenant_id, tenant_org=EXCLUDED.tenant_org, site_id=EXCLUDED.site_id,
  enable_serial_console=EXCLUDED.enable_serial_console, config=EXCLUDED.config, deleted=NULL;

INSERT INTO operating_system (
  id, name, description, org, infrastructure_provider_id, controller_operating_system_id,
  version, type, image_url, image_sha, image_disk, root_fs_id, root_fs_label,
  allow_override, enable_block_storage, phone_home_enabled, is_active, status, created_by)
VALUES (
  pg_temp.dante_uuid('%[1]s-operating-system'), 'Ubuntu 24.04 GB200 (%[1]s)',
  'Mock GB200 training image', '%[9]s', pg_temp.dante_provider_id(),
  pg_temp.dante_uuid('%[1]s-operating-system'), '24.04.1', 'Image',
  'https://mock.example/images/ubuntu-24.04-gb200.raw', repeat('0',64), '/dev/nvme0n1',
  'rootfs', 'cloudimg-rootfs', false, true, true, true, 'Ready',
  pg_temp.dante_uuid('%[1]s-user'))
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, description=EXCLUDED.description, org=EXCLUDED.org,
  infrastructure_provider_id=EXCLUDED.infrastructure_provider_id, tenant_id=NULL,
  controller_operating_system_id=EXCLUDED.controller_operating_system_id,
  version=EXCLUDED.version, type=EXCLUDED.type, image_url=EXCLUDED.image_url,
  image_sha=EXCLUDED.image_sha, image_disk=EXCLUDED.image_disk,
  root_fs_id=EXCLUDED.root_fs_id, root_fs_label=EXCLUDED.root_fs_label,
  allow_override=EXCLUDED.allow_override, enable_block_storage=EXCLUDED.enable_block_storage,
  phone_home_enabled=EXCLUDED.phone_home_enabled, is_active=EXCLUDED.is_active,
  status=EXCLUDED.status, deactivation_note=NULL, deleted=NULL;

INSERT INTO operating_system_site_association (
  id, operating_system_id, site_id, version, status, controller_state, is_missing_on_site, created_by)
VALUES (pg_temp.dante_uuid('%[1]s-operating-system-site'),
        pg_temp.dante_uuid('%[1]s-operating-system'), pg_temp.dante_site_id(),
        'V1-T0', 'Synced', 'READY', false, pg_temp.dante_uuid('%[1]s-user'))
ON CONFLICT (id) DO UPDATE SET
  operating_system_id=EXCLUDED.operating_system_id, site_id=EXCLUDED.site_id,
  version=EXCLUDED.version, status=EXCLUDED.status, controller_state=EXCLUDED.controller_state,
  is_missing_on_site=EXCLUDED.is_missing_on_site, deleted=NULL;

INSERT INTO ssh_key (id, name, org, tenant_id, public_key, fingerprint, created_by)
VALUES (pg_temp.dante_uuid('%[1]s-ssh-key'), '%[1]s-operator-key', '%[9]s',
        pg_temp.dante_tenant_id(),
        'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA dante-mock',
        'kmYcvdi2GkPeWxB6XLjrZB8JHsy2Hm8luHMFp9GMvqk', pg_temp.dante_uuid('%[1]s-user'))
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, org=EXCLUDED.org, tenant_id=EXCLUDED.tenant_id,
  public_key=EXCLUDED.public_key, fingerprint=EXCLUDED.fingerprint, expires=NULL, deleted=NULL;

INSERT INTO sshkey_group (id, name, description, org, tenant_id, version, status, created_by)
VALUES (pg_temp.dante_uuid('%[1]s-ssh-group'), '%[1]s-operators',
        'Scenario-owned operator access', '%[9]s', pg_temp.dante_tenant_id(),
        'V1-T0', 'Synced', pg_temp.dante_uuid('%[1]s-user'))
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, description=EXCLUDED.description, org=EXCLUDED.org,
  tenant_id=EXCLUDED.tenant_id, version=EXCLUDED.version, status=EXCLUDED.status, deleted=NULL;

INSERT INTO ssh_key_association (id, ssh_key_id, sshkey_group_id, created_by)
VALUES (pg_temp.dante_uuid('%[1]s-ssh-key-association'), pg_temp.dante_uuid('%[1]s-ssh-key'),
        pg_temp.dante_uuid('%[1]s-ssh-group'), pg_temp.dante_uuid('%[1]s-user'))
ON CONFLICT (id) DO UPDATE SET
  ssh_key_id=EXCLUDED.ssh_key_id, sshkey_group_id=EXCLUDED.sshkey_group_id, deleted=NULL;

INSERT INTO ssh_key_group_site_association (
  id, sshkey_group_id, site_id, version, status, is_missing_on_site, created_by)
VALUES (pg_temp.dante_uuid('%[1]s-ssh-group-site-association'),
        pg_temp.dante_uuid('%[1]s-ssh-group'), pg_temp.dante_site_id(),
        'V1-T0', 'Synced', false, pg_temp.dante_uuid('%[1]s-user'))
ON CONFLICT (id) DO UPDATE SET
  sshkey_group_id=EXCLUDED.sshkey_group_id, site_id=EXCLUDED.site_id,
  version=EXCLUDED.version, status=EXCLUDED.status,
  is_missing_on_site=EXCLUDED.is_missing_on_site, deleted=NULL;

INSERT INTO vpc (id, name, description, org, infrastructure_provider_id, tenant_id, site_id,
                 network_virtualization_type, controller_vpc_id, active_vni, labels, status,
                 is_missing_on_site, created_by, vni)
SELECT pg_temp.dante_uuid('%[1]s-vpc-'||s||'-'||t||'-'||v),
       '%[1]s-training-vpc-'||s||'-'||t||'-'||v, 'RoCE training fabric VPC', '%[9]s',
       pg_temp.dante_provider_id(), pg_temp.dante_tenant_id(),
       pg_temp.dante_site_id(), 'ETHERNET_VIRTUALIZER',
       pg_temp.dante_uuid('%[1]s-vpc-'||s||'-'||t||'-'||v), 10000+s*1000+t*10+v,
       jsonb_build_object('scenario','%[1]s','seed','%[10]d','fabric','roce'), 'Ready', false,
       pg_temp.dante_uuid('%[1]s-user'), 10000+s*1000+t*10+v
FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t
CROSS JOIN generate_series(1,%[4]d) v ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, description=EXCLUDED.description, org=EXCLUDED.org,
  infrastructure_provider_id=EXCLUDED.infrastructure_provider_id, tenant_id=EXCLUDED.tenant_id,
  site_id=EXCLUDED.site_id, network_virtualization_type=EXCLUDED.network_virtualization_type,
  controller_vpc_id=EXCLUDED.controller_vpc_id, active_vni=EXCLUDED.active_vni,
  labels=EXCLUDED.labels, status=EXCLUDED.status, is_missing_on_site=EXCLUDED.is_missing_on_site,
  vni=EXCLUDED.vni, deleted=NULL;

INSERT INTO subnet (id, name, description, org, site_id, vpc_id, tenant_id,
                    controller_network_segment_id, routing_type, ipv4_prefix, ipv4_gateway,
                    prefix_length, mtu, status, is_missing_on_site, created_by)
SELECT pg_temp.dante_uuid('%[1]s-subnet-'||s||'-'||t||'-'||v||'-'||n),
       '%[1]s-training-subnet-'||s||'-'||t||'-'||v||'-'||n, 'Lossless RoCE workload subnet',
       '%[9]s', pg_temp.dante_site_id(),
       pg_temp.dante_uuid('%[1]s-vpc-'||s||'-'||t||'-'||v), pg_temp.dante_tenant_id(),
       pg_temp.dante_uuid('%[1]s-subnet-'||s||'-'||t||'-'||v||'-'||n), 'DatacenterOnly',
       ('10.'||(s%%250)||'.'||((((t-1)*%[4]d*%[8]d+(v-1)*%[8]d+n)%%250))||'.0'),
       ('10.'||(s%%250)||'.'||((((t-1)*%[4]d*%[8]d+(v-1)*%[8]d+n)%%250))||'.1'), 24, 9000, 'Ready', false,
       pg_temp.dante_uuid('%[1]s-user')
FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t
CROSS JOIN generate_series(1,%[4]d) v CROSS JOIN generate_series(1,%[8]d) n
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, description=EXCLUDED.description, org=EXCLUDED.org,
  site_id=EXCLUDED.site_id, vpc_id=EXCLUDED.vpc_id, tenant_id=EXCLUDED.tenant_id,
  controller_network_segment_id=EXCLUDED.controller_network_segment_id,
  routing_type=EXCLUDED.routing_type, ipv4_prefix=EXCLUDED.ipv4_prefix,
  ipv4_gateway=EXCLUDED.ipv4_gateway, prefix_length=EXCLUDED.prefix_length,
  mtu=EXCLUDED.mtu, status=EXCLUDED.status,
  is_missing_on_site=EXCLUDED.is_missing_on_site, deleted=NULL;

INSERT INTO allocation (id, name, description, infrastructure_provider_id, tenant_id, site_id, status, created_by)
SELECT pg_temp.dante_uuid('%[1]s-allocation-'||s||'-'||t), '%[1]s-training-capacity-'||s||'-'||t,
       'Reserved GB200 training capacity', pg_temp.dante_provider_id(),
       pg_temp.dante_tenant_id(), pg_temp.dante_site_id(),
       'Registered', pg_temp.dante_uuid('%[1]s-user')
FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, description=EXCLUDED.description,
  infrastructure_provider_id=EXCLUDED.infrastructure_provider_id,
  tenant_id=EXCLUDED.tenant_id, site_id=EXCLUDED.site_id,
  status=EXCLUDED.status, deleted=NULL;

INSERT INTO instance_type (id, name, display_name, description, controller_machine_type,
                           infrastructure_provider_id, site_id, labels, status, created_by, version)
SELECT pg_temp.dante_uuid('%[1]s-instance-type-'||s), '%[1]s-gb200-nvl72-'||s, 'GB200 NVL72',
       'Large-scale Grace Blackwell training node', 'GB200-NVL72', pg_temp.dante_provider_id(),
       pg_temp.dante_site_id(), jsonb_build_object('scenario','%[1]s','seed','%[10]d','gpu','GB200','fabric','NVLink'),
       'Ready', pg_temp.dante_uuid('%[1]s-user'), '1.0.0'
FROM generate_series(1,%[2]d) s ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, display_name=EXCLUDED.display_name, description=EXCLUDED.description,
  controller_machine_type=EXCLUDED.controller_machine_type,
  infrastructure_provider_id=EXCLUDED.infrastructure_provider_id,
  infinity_resource_type_id=NULL, site_id=EXCLUDED.site_id, labels=EXCLUDED.labels,
  status=EXCLUDED.status, version=EXCLUDED.version, deleted=NULL;

INSERT INTO allocation_constraint (
  id, allocation_id, resource_type, resource_type_id, constraint_type,
  constraint_value, derived_resource_id, created_by)
SELECT pg_temp.dante_uuid('%[1]s-allocation-constraint-'||s||'-'||t),
       pg_temp.dante_uuid('%[1]s-allocation-'||s||'-'||t), 'InstanceType',
       pg_temp.dante_uuid('%[1]s-instance-type-'||s), 'Reserved',
       ((%[5]d*%[6]d)/%[3]d) + CASE WHEN t <= ((%[5]d*%[6]d)%%%[3]d) THEN 1 ELSE 0 END,
       NULL, pg_temp.dante_uuid('%[1]s-user')
FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t
ON CONFLICT (id) DO UPDATE SET
  allocation_id=EXCLUDED.allocation_id, resource_type=EXCLUDED.resource_type,
  resource_type_id=EXCLUDED.resource_type_id, constraint_type=EXCLUDED.constraint_type,
  constraint_value=EXCLUDED.constraint_value, derived_resource_id=NULL, deleted=NULL;

DO $block$
BEGIN
  IF EXISTS (
    SELECT 1
    FROM machine existing
    JOIN generate_series(1,%[5]d*%[6]d*%[2]d) m
      ON existing.id=pg_temp.dante_device_id('fm100hs',m)
    WHERE existing.labels->>'scenario' IS DISTINCT FROM '%[1]s'
       OR existing.labels->>'seed' IS DISTINCT FROM '%[10]d'
  ) THEN
    RAISE EXCEPTION 'mock machine ID collision with a non-fixture row for scenario %%', '%[1]s';
  END IF;
END
$block$;

INSERT INTO machine (id, infrastructure_provider_id, site_id, instance_type_id, controller_machine_id,
                     controller_machine_type, hw_sku_device_type, vendor, product_name,
                     serial_number, metadata, is_in_maintenance, is_usable_by_tenant, is_network_degraded,
                     health, default_mac_address, hostname, is_assigned, labels, status, is_missing_on_site)
SELECT pg_temp.dante_device_id('fm100hs',m), pg_temp.dante_provider_id(),
       pg_temp.dante_site_id(),
       pg_temp.dante_uuid('%[1]s-instance-type-'||(((m-1)/(%[5]d*%[6]d))+1)), pg_temp.dante_device_id('fm100hs',m),
       'x86_64', 'gpu', 'NVIDIA', 'GB200 Compute Tray',
       'DMC-'||substr(md5('%[1]s:%[10]d:compute:'||m),1,24),
       jsonb_build_object(
         'id',jsonb_build_object('id',pg_temp.dante_device_id('fm100hs',m)),
         'rackId',jsonb_build_object('id','%[1]s-rack-'||lpad((((m-1)/%[6]d)+1)::text,5,'0')),
         'placementInRack',jsonb_build_object('slotNumber',((m-1)%%%[6]d)+1,'trayIndex',((m-1)%%%[6]d)+1)),
       false, true, false,
       jsonb_build_object('source','dante-mock','successes',jsonb_build_array(
         jsonb_build_object('id','inventory','target',pg_temp.dante_device_id('fm100hs',m))),
         'alerts','[]'::jsonb),
       pg_temp.dante_mac('%[1]s-machine-bmc-'||m), '%[1]s-gpu-'||lpad(m::text,6,'0'),
       (m <= %[7]d), jsonb_build_object('scenario','%[1]s','seed','%[10]d','rack',(((m-1)/%[6]d)+1)::text, 'accelerator','GB200'),
       'Ready', false FROM generate_series(1,%[5]d*%[6]d*%[2]d) m
ON CONFLICT (id) DO UPDATE SET
  infrastructure_provider_id=EXCLUDED.infrastructure_provider_id, site_id=EXCLUDED.site_id,
  instance_type_id=EXCLUDED.instance_type_id, controller_machine_id=EXCLUDED.controller_machine_id,
  controller_machine_type=EXCLUDED.controller_machine_type,
  hw_sku_device_type=EXCLUDED.hw_sku_device_type, vendor=EXCLUDED.vendor,
  product_name=EXCLUDED.product_name, serial_number=EXCLUDED.serial_number,
  is_in_maintenance=EXCLUDED.is_in_maintenance,
  is_usable_by_tenant=EXCLUDED.is_usable_by_tenant, maintenance_message=NULL,
  is_network_degraded=EXCLUDED.is_network_degraded, network_health_message=NULL,
  health=EXCLUDED.health, default_mac_address=EXCLUDED.default_mac_address,
  hostname=EXCLUDED.hostname, is_assigned=EXCLUDED.is_assigned,
  labels=EXCLUDED.labels, status=EXCLUDED.status,
  is_missing_on_site=EXCLUDED.is_missing_on_site, deleted=NULL;

DO $block$
BEGIN
  IF EXISTS (
    SELECT 1
    FROM machine_instance_type existing
    JOIN generate_series(1,%[5]d*%[6]d*%[2]d) m
      ON existing.id=pg_temp.dante_uuid('%[1]s-machine-instance-type-'||m)
    WHERE NOT EXISTS (
      SELECT 1 FROM machine fixture
      WHERE fixture.id=existing.machine_id
        AND fixture.id=pg_temp.dante_device_id('fm100hs',m)
        AND fixture.labels->>'scenario'='%[1]s'
        AND fixture.labels->>'seed'='%[10]d')
  ) THEN
    RAISE EXCEPTION 'mock machine-instance-type ID collides with non-fixture data for scenario %%', '%[1]s';
  END IF;
END
$block$;

DELETE FROM machine_instance_type existing
USING machine fixture, generate_series(1,%[5]d*%[6]d*%[2]d) m
WHERE fixture.id=pg_temp.dante_device_id('fm100hs',m)
  AND existing.machine_id=fixture.id
  AND fixture.labels->>'scenario'='%[1]s'
  AND fixture.labels->>'seed'='%[10]d'
  AND existing.id<>pg_temp.dante_uuid('%[1]s-machine-instance-type-'||m);

INSERT INTO machine_instance_type (id, machine_id, instance_type_id)
SELECT pg_temp.dante_uuid('%[1]s-machine-instance-type-'||m),
       pg_temp.dante_device_id('fm100hs',m),
       pg_temp.dante_uuid('%[1]s-instance-type-'||(((m-1)/(%[5]d*%[6]d))+1))
FROM generate_series(1,%[5]d*%[6]d*%[2]d) m
ON CONFLICT (id) DO UPDATE SET
  machine_id=EXCLUDED.machine_id, instance_type_id=EXCLUDED.instance_type_id, deleted=NULL;

INSERT INTO instance (id, name, description, tenant_id, infrastructure_provider_id, site_id,
                      instance_type_id, vpc_id, machine_id, controller_instance_id, hostname, operating_system_id,
                      always_boot_with_custom_ipxe, phone_home_enabled, auto_network, labels,
                      is_update_pending, status, power_status, is_missing_on_site, created_by)
SELECT pg_temp.dante_uuid('%[1]s-instance-'||m), 'training-node-'||lpad(m::text,6,'0'),
       'Distributed training worker', pg_temp.dante_tenant_id(),
       pg_temp.dante_provider_id(), pg_temp.dante_site_id(),
       pg_temp.dante_uuid('%[1]s-instance-type-'||(((m-1)/(%[5]d*%[6]d))+1)),
       pg_temp.dante_uuid('%[1]s-vpc-'||(((m-1)/(%[5]d*%[6]d))+1)||'-'||(((m-1)%%%[3]d)+1)||'-1'),
       pg_temp.dante_device_id('fm100hs',m), pg_temp.dante_uuid('%[1]s-instance-'||m),
       '%[1]s-train-'||lpad(m::text,6,'0'), pg_temp.dante_uuid('%[1]s-operating-system'), false, true, true,
       jsonb_build_object('scenario','%[1]s','seed','%[10]d','workload','distributed-training'), false, 'Ready', 'BootCompleted', false,
       pg_temp.dante_uuid('%[1]s-user') FROM generate_series(1,%[7]d) m
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, description=EXCLUDED.description, tenant_id=EXCLUDED.tenant_id,
  infrastructure_provider_id=EXCLUDED.infrastructure_provider_id, site_id=EXCLUDED.site_id,
  network_security_group_id=NULL, network_security_group_propagation_details=NULL,
  instance_type_id=EXCLUDED.instance_type_id, vpc_id=EXCLUDED.vpc_id,
  machine_id=EXCLUDED.machine_id, controller_instance_id=EXCLUDED.controller_instance_id,
  hostname=EXCLUDED.hostname, operating_system_id=EXCLUDED.operating_system_id,
  ipxe_script=NULL, always_boot_with_custom_ipxe=EXCLUDED.always_boot_with_custom_ipxe,
  phone_home_enabled=EXCLUDED.phone_home_enabled, user_data=NULL,
  auto_network=EXCLUDED.auto_network, labels=EXCLUDED.labels,
  is_update_pending=EXCLUDED.is_update_pending, infinity_rcr_status=NULL,
  status=EXCLUDED.status, power_status=EXCLUDED.power_status,
  is_missing_on_site=EXCLUDED.is_missing_on_site, deleted=NULL;

INSERT INTO audit_entry (
  id, endpoint, query_params, method, body, status_code, status_message,
  client_ip, user_id, org_name, extra_data, timestamp, duration, api_version)
SELECT pg_temp.dante_uuid('%[1]s-audit-'||a),
       (ARRAY['/v2/org/%[9]s/nico/machine','/v2/org/%[9]s/nico/instance',
              '/v2/org/%[9]s/nico/operating-system','/v2/org/%[9]s/nico/sshkeygroup'])[a],
       jsonb_build_object('siteId',jsonb_build_array(pg_temp.dante_site_id()::text)),
       'GET', '{}'::jsonb, 200, 'Mock fixture collection read', '127.0.0.1',
       pg_temp.dante_uuid('%[1]s-user'), '%[9]s',
       jsonb_build_object('scenario','%[1]s','seed','%[10]d'), now()-(a||' hours')::interval,
       (40+a*5)*1000000, 'v2'
FROM generate_series(1,4) a
ON CONFLICT (id) DO UPDATE SET
  endpoint=EXCLUDED.endpoint, query_params=EXCLUDED.query_params, method=EXCLUDED.method,
  body=EXCLUDED.body, status_code=EXCLUDED.status_code,
  status_message=EXCLUDED.status_message, client_ip=EXCLUDED.client_ip,
  user_id=EXCLUDED.user_id, org_name=EXCLUDED.org_name,
  extra_data=EXCLUDED.extra_data, timestamp=EXCLUDED.timestamp,
  duration=EXCLUDED.duration, api_version=EXCLUDED.api_version;
COMMIT;`, req.Scenario, req.Sites, req.Tenants, req.VPCsPerTenantPerSite, req.RacksPerSite, req.ComputeTraysPerRack, result.Instances, req.SubnetsPerVPC, result.Organization, req.Seed)
}

func mockCoreSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	return mockSQLPreamble(req) + fmt.Sprintf(`
DO $block$
BEGIN
  IF EXISTS (
    SELECT 1 FROM tenants existing
    JOIN generate_series(1,%[2]d) t ON existing.organization_id='%[1]s-tenant-org-'||t
    WHERE existing.organization_name IS DISTINCT FROM 'AI Research Tenant '||t||' [%[1]s:%[12]d]'
  ) THEN
    RAISE EXCEPTION 'mock Core tenant ID collision with a non-fixture row for scenario %% and seed %%', '%[1]s', %[12]d;
  END IF;
  IF EXISTS (
    SELECT 1 FROM machine_skus existing
    WHERE existing.id='dante-mock-%[1]s-%[12]d-gb200-nvl72'
      AND existing.description IS DISTINCT FROM 'DANTE mock SKU [%[1]s:%[12]d]'
  ) THEN
    RAISE EXCEPTION 'mock Core machine SKU ID collides with a non-fixture row for scenario %% and seed %%', '%[1]s', %[12]d;
  END IF;
  IF EXISTS (
    SELECT 1 FROM racks existing
    JOIN generate_series(1,%[3]d) r ON existing.id='%[1]s-rack-'||lpad(r::text,5,'0')
    WHERE existing.labels->>'scenario' IS DISTINCT FROM '%[1]s'
       OR existing.labels->>'seed' IS DISTINCT FROM '%[12]d'
  ) THEN
    RAISE EXCEPTION 'mock Core rack ID collision with a non-fixture row for scenario %% and seed %%', '%[1]s', %[12]d;
  END IF;
  IF EXISTS (
    SELECT 1 FROM instance_types existing
    JOIN generate_series(1,%[7]d) s ON existing.id=pg_temp.dante_uuid('%[1]s-instance-type-'||s)::text
    WHERE existing.labels->>'scenario' IS DISTINCT FROM '%[1]s'
       OR existing.labels->>'seed' IS DISTINCT FROM '%[12]d'
  ) THEN
    RAISE EXCEPTION 'mock Core instance type ID collides with a non-fixture row for scenario %% and seed %%', '%[1]s', %[12]d;
  END IF;
  IF EXISTS (
    SELECT 1 FROM expected_racks existing
    JOIN generate_series(1,%[3]d) r ON existing.rack_id='%[1]s-rack-'||lpad(r::text,5,'0')
    WHERE existing.metadata_labels->>'scenario' IS DISTINCT FROM '%[1]s'
       OR existing.metadata_labels->>'seed' IS DISTINCT FROM '%[12]d'
  ) THEN
    RAISE EXCEPTION 'mock expected rack ID collides with a non-fixture row for scenario %% and seed %%', '%[1]s', %[12]d;
  END IF;
  IF EXISTS (
    SELECT 1 FROM expected_machines existing
    JOIN generate_series(1,%[6]d) m
      ON existing.id=pg_temp.dante_uuid('%[1]s-expected-machine-'||m)
      OR existing.bmc_mac_address=pg_temp.dante_mac('%[1]s-machine-bmc-'||m)::macaddr
    WHERE existing.metadata_labels->>'scenario' IS DISTINCT FROM '%[1]s'
       OR existing.metadata_labels->>'seed' IS DISTINCT FROM '%[12]d'
  ) THEN
    RAISE EXCEPTION 'mock expected machine identity collides with a non-fixture row for scenario %% and seed %%', '%[1]s', %[12]d;
  END IF;
  IF EXISTS (
    SELECT 1 FROM expected_switches existing
    JOIN generate_series(1,%[3]d*%[10]d) sw
      ON existing.expected_switch_id=pg_temp.dante_uuid('%[1]s-expected-switch-'||sw)
      OR existing.bmc_mac_address=pg_temp.dante_mac('%[1]s-switch-bmc-'||sw)::macaddr
    WHERE existing.metadata_labels->>'scenario' IS DISTINCT FROM '%[1]s'
       OR existing.metadata_labels->>'seed' IS DISTINCT FROM '%[12]d'
  ) THEN
    RAISE EXCEPTION 'mock expected switch identity collides with a non-fixture row for scenario %% and seed %%', '%[1]s', %[12]d;
  END IF;
  IF EXISTS (
    SELECT 1 FROM switches existing
    JOIN generate_series(1,%[3]d*%[10]d) sw
      ON existing.id=pg_temp.dante_device_id('sw100nt',sw)
      OR existing.bmc_mac_address=pg_temp.dante_mac('%[1]s-switch-bmc-'||sw)::macaddr
    WHERE existing.labels->>'scenario' IS DISTINCT FROM '%[1]s'
       OR existing.labels->>'seed' IS DISTINCT FROM '%[12]d'
  ) THEN
    RAISE EXCEPTION 'mock Core switch identity collides with a non-fixture row for scenario %% and seed %%', '%[1]s', %[12]d;
  END IF;
  IF EXISTS (
    SELECT 1 FROM expected_power_shelves existing
    JOIN generate_series(1,%[3]d*%[11]d) ps
      ON existing.expected_power_shelf_id=pg_temp.dante_uuid('%[1]s-expected-power-shelf-'||ps)
      OR existing.bmc_mac_address=pg_temp.dante_mac('%[1]s-powershelf-bmc-'||ps)::macaddr
    WHERE existing.metadata_labels->>'scenario' IS DISTINCT FROM '%[1]s'
       OR existing.metadata_labels->>'seed' IS DISTINCT FROM '%[12]d'
  ) THEN
    RAISE EXCEPTION 'mock expected power shelf identity collides with a non-fixture row for scenario %% and seed %%', '%[1]s', %[12]d;
  END IF;
  IF EXISTS (
    SELECT 1 FROM power_shelves existing
    JOIN generate_series(1,%[3]d*%[11]d) ps
      ON existing.id=pg_temp.dante_device_id('ps100rt',ps)
      OR existing.bmc_mac_address=pg_temp.dante_mac('%[1]s-powershelf-bmc-'||ps)::macaddr
    WHERE existing.labels->>'scenario' IS DISTINCT FROM '%[1]s'
       OR existing.labels->>'seed' IS DISTINCT FROM '%[12]d'
  ) THEN
    RAISE EXCEPTION 'mock Core power shelf identity collides with a non-fixture row for scenario %% and seed %%', '%[1]s', %[12]d;
  END IF;
END
$block$;

INSERT INTO tenants (organization_id, version, organization_name, routing_profile_type)
SELECT '%[1]s-tenant-org-'||t, 'V1-T0', 'AI Research Tenant '||t||' [%[1]s:%[12]d]', 'default'
FROM generate_series(1,%[2]d) t ON CONFLICT (organization_id) DO UPDATE SET
  version=EXCLUDED.version, organization_name=EXCLUDED.organization_name,
  routing_profile_type=EXCLUDED.routing_profile_type;

INSERT INTO machine_skus (id, description, components, schema_version, device_type)
VALUES (
  'dante-mock-%[1]s-%[12]d-gb200-nvl72', 'DANTE mock SKU [%[1]s:%[12]d]',
  '{"chassis":{"vendor":"NVIDIA","model":"GB200 Compute Tray","architecture":"x86_64"},"cpus":[],"gpus":[],"memory":[],"infiniband_devices":[],"storage":[],"tpm":null}'::jsonb,
  0, 'gpu')
ON CONFLICT (id) DO UPDATE SET
  description=EXCLUDED.description, components=EXCLUDED.components,
  schema_version=EXCLUDED.schema_version, device_type=EXCLUDED.device_type;

INSERT INTO instance_types (id, name, version, labels, desired_capabilities, description)
SELECT pg_temp.dante_uuid('%[1]s-instance-type-'||s)::text,
       '%[1]s-gb200-nvl72-'||s, '1.0.0',
       jsonb_build_object('scenario','%[1]s','seed','%[12]d','gpu','GB200','fabric','NVLink'),
       '[]'::jsonb, 'Large-scale Grace Blackwell training node'
FROM generate_series(1,%[7]d) s ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, version=EXCLUDED.version, labels=EXCLUDED.labels,
  desired_capabilities=EXCLUDED.desired_capabilities,
  description=EXCLUDED.description, deleted=NULL;

INSERT INTO expected_racks (
  rack_id, rack_profile_id, metadata_name, metadata_description, metadata_labels)
SELECT '%[1]s-rack-'||lpad(r::text,5,'0'), 'NVL72',
       '%[1]s GB200 Rack '||r, '72-GPU NVLink training rack',
       jsonb_build_object(
         'scenario','%[1]s','seed','%[12]d',
         'chassis.manufacturer','NVIDIA',
         'chassis.serial-number','%[1]s-MOCK-RACK-'||lpad(r::text,6,'0'),
         'chassis.model','GB200-NVL72',
         'location.region','mock-region',
         'location.datacenter','site-'||(((r-1)/%[4]d)+1)::text,
         'location.position',(((r-1)%%%[4]d)+1)::text)
FROM generate_series(1,%[3]d) r ON CONFLICT (rack_id) DO UPDATE SET
  rack_profile_id=EXCLUDED.rack_profile_id,
  metadata_name=EXCLUDED.metadata_name,
  metadata_description=EXCLUDED.metadata_description,
  metadata_labels=EXCLUDED.metadata_labels;

INSERT INTO racks (id, config, controller_state, labels, name, description, rack_profile_id)
SELECT '%[1]s-rack-'||lpad(r::text,5,'0'), jsonb_build_object('profile','GB200-NVL72','site',((r-1)/%[4]d)+1),
       '{"state":"ready"}'::jsonb, jsonb_build_object('scenario','%[1]s','seed','%[12]d'),
       'GB200 Rack '||r, '72-GPU NVLink training rack', 'NVL72'
FROM generate_series(1,%[3]d) r ON CONFLICT (id) DO UPDATE SET
  config=EXCLUDED.config, controller_state=EXCLUDED.controller_state,
  labels=EXCLUDED.labels, name=EXCLUDED.name, description=EXCLUDED.description,
  rack_profile_id=EXCLUDED.rack_profile_id, deleted=NULL;

DO $block$
BEGIN
  IF EXISTS (
    SELECT 1
    FROM machines existing
    JOIN generate_series(1,%[6]d) m
      ON existing.id=pg_temp.dante_device_id('fm100hs',m)
    WHERE existing.labels->>'scenario' IS DISTINCT FROM '%[1]s'
       OR existing.labels->>'seed' IS DISTINCT FROM '%[12]d'
  ) THEN
    RAISE EXCEPTION 'mock Core machine ID collision with a non-fixture row for scenario %%', '%[1]s';
  END IF;
END
$block$;

INSERT INTO expected_machines (
  serial_number, bmc_mac_address, bmc_username, bmc_password,
  metadata_name, metadata_description, metadata_labels, sku_id, id, rack_id,
  dpf_enabled, bmc_ip_address)
SELECT 'DMC-'||substr(md5('%[1]s:%[12]d:compute:'||m),1,24),
       pg_temp.dante_mac('%[1]s-machine-bmc-'||m)::macaddr,
       'mock-admin', 'mock-password', 'Compute Tray '||m,
       'Dual Grace Blackwell compute tray',
       jsonb_build_object(
         'scenario','%[1]s','seed','%[12]d','manufacturer','NVIDIA',
         'model','GB200 Compute Tray',
         'slot_id',(((m-1)%%%[5]d)+1)::text,
         'tray_idx',(((m-1)%%%[5]d)+1)::text,
         'host_id',m::text),
       'dante-mock-%[1]s-%[12]d-gb200-nvl72',
       pg_temp.dante_uuid('%[1]s-expected-machine-'||m),
       '%[1]s-rack-'||lpad((((m-1)/%[5]d)+1)::text,5,'0'),
       false,
       ('172.28.'||((m-1)/250+1)||'.'||((m-1)%%250+1))::inet
FROM generate_series(1,%[6]d) m ON CONFLICT (bmc_mac_address) DO UPDATE SET
  serial_number=EXCLUDED.serial_number,
  bmc_username=EXCLUDED.bmc_username, bmc_password=EXCLUDED.bmc_password,
  metadata_name=EXCLUDED.metadata_name,
  metadata_description=EXCLUDED.metadata_description,
  metadata_labels=EXCLUDED.metadata_labels, sku_id=EXCLUDED.sku_id,
  id=EXCLUDED.id, rack_id=EXCLUDED.rack_id,
  dpf_enabled=EXCLUDED.dpf_enabled, bmc_ip_address=EXCLUDED.bmc_ip_address;

INSERT INTO machines (
  id, controller_state, instance_type_id, health_reports, labels, name,
  description, hw_sku, dpf, rack_id, slot_number, tray_index, update_complete)
SELECT pg_temp.dante_device_id('fm100hs',m), '{"state":"ready"}'::jsonb,
       pg_temp.dante_uuid('%[1]s-instance-type-'||(((m-1)/(%[4]d*%[5]d))+1))::text,
       jsonb_build_object(
         'replace',jsonb_build_object(
           'source','dante-mock',
           'observed_at',to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),
           'successes',jsonb_build_array(jsonb_build_object(
             'id','factory-acceptance','target',pg_temp.dante_device_id('fm100hs',m))),
           'alerts','[]'::jsonb),
         'merges','{}'::jsonb),
       jsonb_build_object('scenario','%[1]s','seed','%[12]d','accelerator','GB200'), 'GPU Compute Tray '||m,
       'Dual Grace Blackwell compute tray', 'dante-mock-%[1]s-%[12]d-gb200-nvl72', '{"enabled":true,"used_for_ingestion":false}'::jsonb,
       '%[1]s-rack-'||lpad((((m-1)/%[5]d)+1)::text,5,'0'), ((m-1)%%%[5]d)+1, ((m-1)%%%[5]d)+1, true
FROM generate_series(1,%[6]d) m ON CONFLICT (id) DO UPDATE SET
  controller_state=EXCLUDED.controller_state,
  instance_type_id=EXCLUDED.instance_type_id,
  health_reports=EXCLUDED.health_reports, labels=EXCLUDED.labels,
  name=EXCLUDED.name, description=EXCLUDED.description, hw_sku=EXCLUDED.hw_sku,
  dpf=EXCLUDED.dpf, rack_id=EXCLUDED.rack_id, slot_number=EXCLUDED.slot_number,
  tray_index=EXCLUDED.tray_index, update_complete=EXCLUDED.update_complete;

INSERT INTO machine_topologies (machine_id, topology, topology_update_needed)
SELECT pg_temp.dante_device_id('fm100hs',m),
       jsonb_build_object(
         'discovery_data',jsonb_build_object(
           'Info',jsonb_build_object(
             'network_interfaces','[]'::jsonb,
             'infiniband_interfaces','[]'::jsonb,
             'cpu_info','[]'::jsonb,
             'block_devices','[]'::jsonb,
             'machine_type','x86_64',
             'nvme_devices','[]'::jsonb,
             'dmi_data',jsonb_build_object(
               'product_serial','DMC-'||substr(md5('%[1]s:%[12]d:compute:'||m),1,24),
               'board_serial','DMC-'||substr(md5('%[1]s:%[12]d:compute:'||m),1,24),
               'chassis_serial','DMC-'||substr(md5('%[1]s:%[12]d:compute:'||m),1,24),
               'product_name','GB200 Compute Tray',
               'sys_vendor','NVIDIA'),
             'tpm_ek_certificate',NULL,
             'dpu_info',NULL,
             'gpus','[]'::jsonb,
             'memory_devices','[]'::jsonb,
             'tpm_description',NULL)),
         'bmc_info',jsonb_build_object(
           'machine_interface_id',NULL,
           'ip',('172.28.'||((m-1)/250+1)||'.'||((m-1)%%250+1)),
           'port',443,
           'mac',pg_temp.dante_mac('%[1]s-machine-bmc-'||m)::text,
           'version','1.0','firmware_version','1.4.2')),
       false
FROM generate_series(1,%[6]d) m
ON CONFLICT (machine_id) DO UPDATE SET
  topology=EXCLUDED.topology, updated=now(),
  topology_update_needed=EXCLUDED.topology_update_needed;

INSERT INTO power_options (host_id)
SELECT pg_temp.dante_device_id('fm100hs',m)
FROM generate_series(1,%[6]d) m
WHERE NOT EXISTS (
    SELECT 1 FROM power_options existing
    WHERE existing.host_id=pg_temp.dante_device_id('fm100hs',m)
);

INSERT INTO expected_switches (
  serial_number, bmc_mac_address, bmc_username, bmc_password,
  metadata_name, metadata_description, metadata_labels, rack_id,
  expected_switch_id, bmc_ip_address)
SELECT 'DMS-'||substr(md5('%[1]s:%[12]d:switch:'||sw),1,24),
       pg_temp.dante_mac('%[1]s-switch-bmc-'||sw)::macaddr,
       'mock-admin', 'mock-password', 'NVSwitch Tray '||sw,
       'NVLink fabric switch tray',
       jsonb_build_object(
         'scenario','%[1]s','seed','%[12]d','manufacturer','NVIDIA',
         'model','NVLink Switch Tray',
         'slot_id',(((sw-1)%%%[10]d)+1)::text,
         'tray_idx',(((sw-1)%%%[10]d)+1)::text,
         'host_id',sw::text),
       '%[1]s-rack-'||lpad((((sw-1)/%[10]d)+1)::text,5,'0'),
       pg_temp.dante_uuid('%[1]s-expected-switch-'||sw),
       ('172.29.'||((sw-1)/250+1)||'.'||((sw-1)%%250+1))::inet
FROM generate_series(1,%[3]d*%[10]d) sw ON CONFLICT (bmc_mac_address) DO UPDATE SET
  serial_number=EXCLUDED.serial_number,
  bmc_username=EXCLUDED.bmc_username, bmc_password=EXCLUDED.bmc_password,
  metadata_name=EXCLUDED.metadata_name,
  metadata_description=EXCLUDED.metadata_description,
  metadata_labels=EXCLUDED.metadata_labels, rack_id=EXCLUDED.rack_id,
  expected_switch_id=EXCLUDED.expected_switch_id,
  bmc_ip_address=EXCLUDED.bmc_ip_address;

INSERT INTO switches (
  id, name, config, status, controller_state, bmc_mac_address, labels,
  description, rack_id, slot_number, tray_index, is_primary)
SELECT pg_temp.dante_device_id('sw100nt',sw), 'NVSwitch Tray '||sw,
       jsonb_build_object('name','NVSwitch Tray '||sw,'enable_nmxc',false),
       jsonb_build_object('switch_name','NVSwitch Tray '||sw,'power_state','on','health_status','ok'),
       '{"state":"ready"}'::jsonb, pg_temp.dante_mac('%[1]s-switch-bmc-'||sw)::macaddr,
       jsonb_build_object('scenario','%[1]s','seed','%[12]d'), 'NVLink fabric switch tray',
       '%[1]s-rack-'||lpad((((sw-1)/%[10]d)+1)::text,5,'0'), ((sw-1)%%%[10]d)+1, ((sw-1)%%%[10]d)+1,
       (((sw-1)%%%[10]d)=0) FROM generate_series(1,%[3]d*%[10]d) sw ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, config=EXCLUDED.config, status=EXCLUDED.status,
  controller_state=EXCLUDED.controller_state,
  bmc_mac_address=EXCLUDED.bmc_mac_address, labels=EXCLUDED.labels,
  description=EXCLUDED.description, rack_id=EXCLUDED.rack_id,
  slot_number=EXCLUDED.slot_number, tray_index=EXCLUDED.tray_index,
  is_primary=EXCLUDED.is_primary, deleted=NULL;

INSERT INTO expected_power_shelves (
  serial_number, bmc_mac_address, bmc_username, bmc_password,
  metadata_name, metadata_description, metadata_labels, rack_id,
  bmc_ip_address, expected_power_shelf_id)
SELECT 'DMP-'||substr(md5('%[1]s:%[12]d:power-shelf:'||ps),1,24),
       pg_temp.dante_mac('%[1]s-powershelf-bmc-'||ps)::macaddr,
       'mock-admin', 'mock-password', 'Power Shelf '||ps,
       'Liquid-cooled rack power shelf',
       jsonb_build_object(
         'scenario','%[1]s','seed','%[12]d','manufacturer','NVIDIA',
         'model','GB200 Power Shelf',
         'slot_id',(((ps-1)%%%[11]d)+1)::text,
         'tray_idx',(((ps-1)%%%[11]d)+1)::text,
         'host_id',ps::text),
       '%[1]s-rack-'||lpad((((ps-1)/%[11]d)+1)::text,5,'0'),
       ('172.30.'||((ps-1)/250+1)||'.'||((ps-1)%%250+1))::inet,
       pg_temp.dante_uuid('%[1]s-expected-power-shelf-'||ps)
FROM generate_series(1,%[3]d*%[11]d) ps ON CONFLICT (bmc_mac_address) DO UPDATE SET
  serial_number=EXCLUDED.serial_number,
  bmc_username=EXCLUDED.bmc_username, bmc_password=EXCLUDED.bmc_password,
  metadata_name=EXCLUDED.metadata_name,
  metadata_description=EXCLUDED.metadata_description,
  metadata_labels=EXCLUDED.metadata_labels, rack_id=EXCLUDED.rack_id,
  bmc_ip_address=EXCLUDED.bmc_ip_address,
  expected_power_shelf_id=EXCLUDED.expected_power_shelf_id;

INSERT INTO power_shelves (
  id, name, config, status, controller_state, bmc_mac_address, labels,
  description, rack_id)
SELECT pg_temp.dante_device_id('ps100rt',ps), 'Power Shelf '||ps,
       jsonb_build_object(
         'name','DMP-'||substr(md5('%[1]s:%[12]d:power-shelf:'||ps),1,24),
         'capacity',33000,'voltage',480),
       jsonb_build_object('shelf_name','Power Shelf '||ps,'power_state','on','health_status','ok'),
       '{"state":"ready"}'::jsonb, pg_temp.dante_mac('%[1]s-powershelf-bmc-'||ps)::macaddr,
       jsonb_build_object('scenario','%[1]s','seed','%[12]d'), 'Liquid-cooled rack power shelf',
       '%[1]s-rack-'||lpad((((ps-1)/%[11]d)+1)::text,5,'0')
FROM generate_series(1,%[3]d*%[11]d) ps ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, config=EXCLUDED.config, status=EXCLUDED.status,
  controller_state=EXCLUDED.controller_state,
  bmc_mac_address=EXCLUDED.bmc_mac_address, labels=EXCLUDED.labels,
  description=EXCLUDED.description, rack_id=EXCLUDED.rack_id, deleted=NULL;

INSERT INTO vpcs (id, name, organization_id, version, vni, labels, description, status)
SELECT pg_temp.dante_uuid('%[1]s-vpc-'||s||'-'||t||'-'||v), '%[1]s-training-vpc-'||s||'-'||t||'-'||v,
       '%[1]s-tenant-org-'||t, 'V1-T0', 10000+s*1000+t*10+v,
       jsonb_build_object('scenario','%[1]s','seed','%[12]d'), 'RoCE training fabric VPC', '{"state":"ready"}'::jsonb
FROM generate_series(1,%[7]d) s CROSS JOIN generate_series(1,%[2]d) t
CROSS JOIN generate_series(1,%[8]d) v ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, organization_id=EXCLUDED.organization_id,
  version=EXCLUDED.version, vni=EXCLUDED.vni, labels=EXCLUDED.labels,
  description=EXCLUDED.description, status=EXCLUDED.status, deleted=NULL;

INSERT INTO instances (
  id, machine_id, network_config, nvlink_config, tenant_org,
  instance_type_id, labels, name, description, hostname)
SELECT pg_temp.dante_uuid('%[1]s-instance-'||m), pg_temp.dante_device_id('fm100hs',m),
       '{"interfaces":[],"auto_config":null}'::jsonb, '{"gpu_configs":[]}'::jsonb,
       '%[1]s-tenant-org-'||(((m-1)%%%[2]d)+1),
       pg_temp.dante_uuid('%[1]s-instance-type-'||(((m-1)/(%[4]d*%[5]d))+1))::text,
       jsonb_build_object('scenario','%[1]s','seed','%[12]d','workload','distributed-training'),
       'training-node-'||m, 'Mock large-model training worker', 'train-'||lpad(m::text,6,'0')
FROM generate_series(1,%[9]d) m ON CONFLICT (id) DO UPDATE SET
  machine_id=EXCLUDED.machine_id, network_config=EXCLUDED.network_config,
  nvlink_config=EXCLUDED.nvlink_config, tenant_org=EXCLUDED.tenant_org,
  instance_type_id=EXCLUDED.instance_type_id, labels=EXCLUDED.labels,
  name=EXCLUDED.name, description=EXCLUDED.description,
  hostname=EXCLUDED.hostname, deleted=NULL;

INSERT INTO machine_validation (id, machine_id, name, end_time, description, total, completed, state, duration_to_complete)
SELECT pg_temp.dante_uuid('%[1]s-validation-'||m), pg_temp.dante_device_id('fm100hs',m),
       'factory-acceptance', now() - ((m%%24)||' hours')::interval, 'GPU, DPU, NVLink and fabric validation',
       24, 24, 'Completed', 420 FROM generate_series(1,%[6]d) m ON CONFLICT (id) DO UPDATE SET
  machine_id=EXCLUDED.machine_id, name=EXCLUDED.name, end_time=EXCLUDED.end_time,
  description=EXCLUDED.description, total=EXCLUDED.total,
  completed=EXCLUDED.completed, state=EXCLUDED.state,
  duration_to_complete=EXCLUDED.duration_to_complete;

INSERT INTO device_credential_rotation (
  device_mac, credential_type, current_version, rotating_to_version,
  rotate_attempts, rotate_last_attempt_at, rotate_last_error_redacted,
  rotate_quarantined_until, rotate_job_id)
SELECT pg_temp.dante_mac('%[1]s-machine-bmc-'||m)::macaddr,
       'bmc'::credential_rotation_type,
       COALESCE((SELECT target_version FROM sitewide_credential_rotation
                 WHERE credential_type='bmc'::credential_rotation_type),0), NULL,
       0, NULL, NULL, NULL, NULL
FROM generate_series(1,%[6]d) m
ON CONFLICT (device_mac, credential_type) DO UPDATE SET
  current_version=EXCLUDED.current_version,
  rotating_to_version=NULL, rotate_attempts=0, rotate_last_attempt_at=NULL,
  rotate_last_error_redacted=NULL, rotate_quarantined_until=NULL, rotate_job_id=NULL;
COMMIT;`, req.Scenario, req.Tenants, result.Racks, req.RacksPerSite, req.ComputeTraysPerRack, result.Machines, req.Sites, req.VPCsPerTenantPerSite, result.Instances, req.SwitchesPerRack, req.PowerShelvesPerRack, req.Seed)
}

func mockFlowSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	totalPhases := (result.Racks + 7) / 8
	return mockSQLPreamble(req) + fmt.Sprintf(`
INSERT INTO nvldomain (id, name)
SELECT pg_temp.dante_uuid('%[1]s-nvldomain-'||s), '%[1]s NVLink Domain Site '||s FROM generate_series(1,%[2]d) s
ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name, deleted_at=NULL;

INSERT INTO rack (id, name, manufacturer, serial_number, description, location, nvldomain_id, status, ingested_at, external_id)
SELECT pg_temp.dante_uuid('%[1]s-rack-'||r), '%[1]s GB200 Rack '||r, 'NVIDIA', '%[1]s-DANTE-MOCK-RACK-'||lpad(r::text,6,'0'),
       jsonb_build_object('profile','GB200-NVL72','cooling','liquid'), jsonb_build_object('row',((r-1)/8)+1,'position',((r-1)%%8)+1),
       pg_temp.dante_uuid('%[1]s-nvldomain-'||(((r-1)/%[4]d)+1)), 'ingested', now(),
       '%[1]s-dante-mock-rack-'||lpad(r::text,5,'0')
FROM generate_series(1,%[3]d) r ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, manufacturer=EXCLUDED.manufacturer,
  serial_number=EXCLUDED.serial_number, description=EXCLUDED.description,
  location=EXCLUDED.location, nvldomain_id=EXCLUDED.nvldomain_id,
  status=EXCLUDED.status, ingested_at=EXCLUDED.ingested_at,
  external_id=EXCLUDED.external_id, deleted_at=NULL;

INSERT INTO component (id, name, type, manufacturer, model, serial_number, description,
                       firmware_version, rack_id, slot_id, tray_index, ingested_at, external_id)
SELECT pg_temp.dante_uuid('%[1]s-component-'||m), 'Compute Tray '||m, 'Compute', 'NVIDIA', 'GB200 Compute Tray',
       'DANTE-DMC-'||substr(md5('%[1]s:%[10]d:compute:'||m),1,24), jsonb_build_object('gpus',2,'dpus',2,'scenario','%[1]s'),
       '1.4.2', pg_temp.dante_uuid('%[1]s-rack-'||(((m-1)/%[5]d)+1)), ((m-1)%%%[5]d)+1,
       ((m-1)%%%[5]d)+1, now(), 'dante-mock-'||pg_temp.dante_device_id('fm100hs',m)
FROM generate_series(1,%[6]d) m ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, type=EXCLUDED.type, manufacturer=EXCLUDED.manufacturer,
  model=EXCLUDED.model, serial_number=EXCLUDED.serial_number,
  description=EXCLUDED.description, firmware_version=EXCLUDED.firmware_version,
  rack_id=EXCLUDED.rack_id, slot_id=EXCLUDED.slot_id, tray_index=EXCLUDED.tray_index,
  ingested_at=EXCLUDED.ingested_at, external_id=EXCLUDED.external_id, deleted_at=NULL;

INSERT INTO component (id, name, type, manufacturer, model, serial_number, description,
                       firmware_version, rack_id, slot_id, tray_index, ingested_at, external_id)
SELECT pg_temp.dante_uuid('%[1]s-switch-component-'||sw), 'NVSwitch Tray '||sw, 'NVSwitch', 'NVIDIA', 'NVLink Switch Tray',
       'DANTE-DMS-'||substr(md5('%[1]s:%[10]d:switch:'||sw),1,24), jsonb_build_object('ports',72,'scenario','%[1]s'),
       '25.08', pg_temp.dante_uuid('%[1]s-rack-'||(((sw-1)/%[8]d)+1)), ((sw-1)%%%[8]d)+1,
       ((sw-1)%%%[8]d)+1, now(), 'dante-mock-'||pg_temp.dante_device_id('sw100nt',sw)
FROM generate_series(1,%[3]d*%[8]d) sw ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, type=EXCLUDED.type, manufacturer=EXCLUDED.manufacturer,
  model=EXCLUDED.model, serial_number=EXCLUDED.serial_number,
  description=EXCLUDED.description, firmware_version=EXCLUDED.firmware_version,
  rack_id=EXCLUDED.rack_id, slot_id=EXCLUDED.slot_id, tray_index=EXCLUDED.tray_index,
  ingested_at=EXCLUDED.ingested_at, external_id=EXCLUDED.external_id, deleted_at=NULL;

INSERT INTO component (id, name, type, manufacturer, model, serial_number, description,
                       firmware_version, rack_id, slot_id, tray_index, ingested_at, external_id)
SELECT pg_temp.dante_uuid('%[1]s-powershelf-component-'||ps), 'Power Shelf '||ps,
       'PowerShelf', 'NVIDIA', 'GB200 Power Shelf',
       'DANTE-DMP-'||substr(md5('%[1]s:%[10]d:power-shelf:'||ps),1,24),
       jsonb_build_object('capacity_watts',33000,'scenario','%[1]s'),
       '1.4.2', pg_temp.dante_uuid('%[1]s-rack-'||(((ps-1)/%[11]d)+1)),
       ((ps-1)%%%[11]d)+1, ((ps-1)%%%[11]d)+1, now(),
       'dante-mock-'||pg_temp.dante_device_id('ps100rt',ps)
FROM generate_series(1,%[3]d*%[11]d) ps ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, type=EXCLUDED.type, manufacturer=EXCLUDED.manufacturer,
  model=EXCLUDED.model, serial_number=EXCLUDED.serial_number,
  description=EXCLUDED.description, firmware_version=EXCLUDED.firmware_version,
  rack_id=EXCLUDED.rack_id, slot_id=EXCLUDED.slot_id, tray_index=EXCLUDED.tray_index,
  ingested_at=EXCLUDED.ingested_at, external_id=EXCLUDED.external_id, deleted_at=NULL;

INSERT INTO bmc (mac_address, type, component_id, ip_address, "user", password)
SELECT pg_temp.dante_mac('%[1]s-dante-flow-machine-bmc-'||m),
       'Host', pg_temp.dante_uuid('%[1]s-component-'||m),
       '172.28.'||((m-1)/250+1)||'.'||((m-1)%%250+1), 'mock-admin', 'mock-password'
FROM generate_series(1,%[6]d) m ON CONFLICT (mac_address) DO UPDATE SET
  type=EXCLUDED.type, component_id=EXCLUDED.component_id,
  ip_address=EXCLUDED.ip_address, "user"=EXCLUDED."user", password=EXCLUDED.password;

INSERT INTO bmc (mac_address, type, component_id, ip_address, "user", password)
SELECT pg_temp.dante_mac('%[1]s-dante-flow-switch-bmc-'||sw),
       'Host', pg_temp.dante_uuid('%[1]s-switch-component-'||sw),
       '172.29.'||((sw-1)/250+1)||'.'||((sw-1)%%250+1), 'mock-admin', 'mock-password'
FROM generate_series(1,%[3]d*%[8]d) sw ON CONFLICT (mac_address) DO UPDATE SET
  type=EXCLUDED.type, component_id=EXCLUDED.component_id,
  ip_address=EXCLUDED.ip_address, "user"=EXCLUDED."user", password=EXCLUDED.password;

INSERT INTO bmc (mac_address, type, component_id, ip_address, "user", password)
SELECT pg_temp.dante_mac('%[1]s-dante-flow-powershelf-bmc-'||ps),
       'Host', pg_temp.dante_uuid('%[1]s-powershelf-component-'||ps),
       '172.30.'||((ps-1)/250+1)||'.'||((ps-1)%%250+1), 'mock-admin', 'mock-password'
FROM generate_series(1,%[3]d*%[11]d) ps ON CONFLICT (mac_address) DO UPDATE SET
  type=EXCLUDED.type, component_id=EXCLUDED.component_id,
  ip_address=EXCLUDED.ip_address, "user"=EXCLUDED."user", password=EXCLUDED.password;

INSERT INTO task (id, type, executor_type, information, description, rack_id, attributes, execution_id, status, message, finished_at)
SELECT pg_temp.dante_uuid('%[1]s-task-'||t),
       'firmware_control', 'temporal',
       jsonb_build_object('operation',1,'target_version','25.08'), 'Historical AI factory firmware operation',
       pg_temp.dante_uuid('%[1]s-rack-'||(((t-1)%%%[3]d)+1)),
       jsonb_build_object('components_by_type',jsonb_build_object(
         'Compute',jsonb_build_array(pg_temp.dante_uuid('%[1]s-component-'||((((t-1)%%%[6]d)+1)))))),
       '%[1]s-execution-'||t,
       (CASE WHEN t%%20=0 THEN 'failed' ELSE 'completed' END),
       (CASE WHEN t%%20=0 THEN 'Synthetic recoverable failure' ELSE 'Completed successfully' END), now() - ((t%%720)||' hours')::interval
FROM generate_series(1,%[7]d) t ON CONFLICT (id) DO UPDATE SET
  type=EXCLUDED.type, executor_type=EXCLUDED.executor_type,
  information=EXCLUDED.information, description=EXCLUDED.description,
  rack_id=EXCLUDED.rack_id, attributes=EXCLUDED.attributes,
  execution_id=EXCLUDED.execution_id, status=EXCLUDED.status,
  message=EXCLUDED.message, finished_at=EXCLUDED.finished_at;

INSERT INTO operation_rules (id, name, description, operation_type, operation_code, rule_definition, is_default)
VALUES (pg_temp.dante_uuid('%[1]s-operation-rule'), '%[1]s AI Factory Firmware Upgrade',
        'Deterministic rolling firmware upgrade rule', 'firmware_control', 'upgrade',
        '{"version":"v1","steps":[]}'::jsonb, false)
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, description=EXCLUDED.description,
  operation_type=EXCLUDED.operation_type, operation_code=EXCLUDED.operation_code,
  rule_definition=EXCLUDED.rule_definition, is_default=EXCLUDED.is_default;

INSERT INTO operation_run (id, name, description, status, status_reason, status_message, selector, options,
                           operation_template, operation_type, operation_code, current_phase_index, total_phases,
                           started_at, finished_at)
VALUES (pg_temp.dante_uuid('%[1]s-operation-run'), '%[1]s Weekly AI Factory Firmware Upgrade',
        'Completed rolling firmware upgrade across every mock rack', 'completed', 'none', 'All rack waves completed',
        jsonb_build_object('kind','percentage','payload',jsonb_build_object(
          'percentage',100,'seed','%[1]s-%[10]d')),
        jsonb_build_object(
          'max_concurrent_targets',8,
          'safety_policy',jsonb_build_object('gates',jsonb_build_array(
            jsonb_build_object('kind','failure_count','payload',jsonb_build_object(
              'scope','current_phase','failure_threshold_count',2)))),
          'conflict_policy',jsonb_build_object('kind','retry','payload',jsonb_build_object(
            'retry_timeout',600000000000,'initial_retry_delay',5000000000,'max_retry_delay',60000000000)),
          'ordering_policy',jsonb_build_object('kind','random','payload',jsonb_build_object('seed','%[1]s-%[10]d')),
          'phase_policy',jsonb_build_object('kind','equal','plan',jsonb_build_object('phase_count',%[9]d),
            'advance_policy',jsonb_build_object('auto_advance',true))),
        '{"type":"firmware_control","code":"upgrade","target_scope":{},"payload":{"operation":1}}'::jsonb,
        'firmware_control', 'upgrade', %[9]d-1, %[9]d, now() - interval '3 hours', now() - interval '1 hour')
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, description=EXCLUDED.description, status=EXCLUDED.status,
  status_reason=EXCLUDED.status_reason, status_message=EXCLUDED.status_message,
  selector=EXCLUDED.selector, options=EXCLUDED.options,
  operation_template=EXCLUDED.operation_template,
  operation_type=EXCLUDED.operation_type, operation_code=EXCLUDED.operation_code,
  current_phase_index=EXCLUDED.current_phase_index, total_phases=EXCLUDED.total_phases,
  started_at=EXCLUDED.started_at, finished_at=EXCLUDED.finished_at;

INSERT INTO operation_run_target (id, operation_run_id, rack_id, sequence_index, phase_index, components_by_type, status, message)
SELECT pg_temp.dante_uuid('%[1]s-operation-target-'||r), pg_temp.dante_uuid('%[1]s-operation-run'),
       pg_temp.dante_uuid('%[1]s-rack-'||r), r-1, (r-1)/8,
       jsonb_build_object('Compute',jsonb_build_array(
         pg_temp.dante_uuid('%[1]s-component-'||((r-1)*%[5]d+1)))),
       'completed', 'Rack firmware upgrade completed'
FROM generate_series(1,%[3]d) r ON CONFLICT (id) DO UPDATE SET
  operation_run_id=EXCLUDED.operation_run_id, rack_id=EXCLUDED.rack_id,
  sequence_index=EXCLUDED.sequence_index, phase_index=EXCLUDED.phase_index,
  components_by_type=EXCLUDED.components_by_type, task_id=NULL,
  status=EXCLUDED.status, message=EXCLUDED.message, retry_after=NULL, retry_state=NULL;

INSERT INTO task_schedule (id, name, spec_type, spec, timezone, operation_template, overlap_policy, enabled, last_run_at)
VALUES (pg_temp.dante_uuid('%[1]s-task-schedule'), '%[1]s-weekly-firmware-upgrade', 'cron', '0 2 * * 0', 'UTC',
        '{"type":"firmware_control","code":"upgrade","information":{"operation":1,"target_version":"25.08"}}'::jsonb,
        'skip', false, now() - interval '7 days')
ON CONFLICT (id) DO UPDATE SET
  name=EXCLUDED.name, spec_type=EXCLUDED.spec_type, spec=EXCLUDED.spec,
  timezone=EXCLUDED.timezone, operation_template=EXCLUDED.operation_template,
  overlap_policy=EXCLUDED.overlap_policy, enabled=EXCLUDED.enabled,
  next_run_at=NULL, last_run_at=EXCLUDED.last_run_at;
COMMIT;`, req.Scenario, req.Sites, result.Racks, req.RacksPerSite, req.ComputeTraysPerRack, result.Machines, result.Tasks, req.SwitchesPerRack, totalPhases, req.Seed, req.PowerShelvesPerRack)
}

func mockPSMSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	count := result.Racks * req.PowerShelvesPerRack
	return mockSQLPreamble(req) + fmt.Sprintf(`
INSERT INTO pmc (mac_address, vendor, ip_address)
SELECT pg_temp.dante_mac('%[1]s-pmc-'||p)::macaddr,
       1, ('172.30.'||((p-1)/250+1)||'.'||((p-1)%%250+1))::inet
FROM generate_series(1,%[2]d) p ON CONFLICT (mac_address) DO UPDATE SET
  vendor=EXCLUDED.vendor, ip_address=EXCLUDED.ip_address;

INSERT INTO firmware_update (pmc_mac_address, component, version_from, version_to, state, last_transition_time)
SELECT pg_temp.dante_mac('%[1]s-pmc-'||p)::macaddr,
       'PMC', '1.2.0', '1.4.2', 'Completed', now() - ((p%%168)||' hours')::interval
FROM generate_series(1,%[2]d) p ON CONFLICT (pmc_mac_address, component) DO UPDATE SET
  version_from=EXCLUDED.version_from, version_to=EXCLUDED.version_to,
  state=EXCLUDED.state, last_transition_time=EXCLUDED.last_transition_time;
COMMIT;`, req.Scenario, count)
}

func mockNSMSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	count := result.Racks * req.SwitchesPerRack
	return mockSQLPreamble(req) + fmt.Sprintf(`
INSERT INTO nvswitch (uuid, vendor, bmc_mac_address, bmc_ip_address, nvos_mac_address, nvos_ip_address)
SELECT pg_temp.dante_uuid('%[1]s-nvswitch-'||s), 1,
       pg_temp.dante_mac('%[1]s-nvswitch-bmc-'||s)::macaddr,
       ('172.31.'||((s-1)/250+1)||'.'||((s-1)%%250+1))::inet,
       pg_temp.dante_mac('%[1]s-nvswitch-nvos-'||s)::macaddr,
       ('172.32.'||((s-1)/250+1)||'.'||((s-1)%%250+1))::inet
FROM generate_series(1,%[2]d) s ON CONFLICT (uuid) DO UPDATE SET
  vendor=EXCLUDED.vendor, bmc_mac_address=EXCLUDED.bmc_mac_address,
  bmc_ip_address=EXCLUDED.bmc_ip_address, nvos_mac_address=EXCLUDED.nvos_mac_address,
  nvos_ip_address=EXCLUDED.nvos_ip_address;

INSERT INTO firmware_update (id, switch_uuid, component, bundle_version, strategy, state, version_from, version_to, version_actual, created_at, updated_at)
SELECT pg_temp.dante_uuid('%[1]s-nvswitch-fw-'||s), pg_temp.dante_uuid('%[1]s-nvswitch-'||s),
       'NVOS', '25.08-demo', 'ssh', 'COMPLETED', '25.04', '25.08', '25.08',
       now() - ((s%%168)||' hours')::interval, now() - ((s%%168)||' hours')::interval
FROM generate_series(1,%[2]d) s ON CONFLICT (id) DO UPDATE SET
  switch_uuid=EXCLUDED.switch_uuid, component=EXCLUDED.component,
  bundle_version=EXCLUDED.bundle_version, strategy=EXCLUDED.strategy,
  state=EXCLUDED.state, version_from=EXCLUDED.version_from,
  version_to=EXCLUDED.version_to, version_actual=EXCLUDED.version_actual,
  created_at=EXCLUDED.created_at, updated_at=EXCLUDED.updated_at;
COMMIT;`, req.Scenario, count)
}

func destroySQLPreamble(req MockAIFactoryRequest) string {
	return mockSQLPreamble(req) + `CREATE TEMP TABLE dante_removed(count bigint) ON COMMIT DROP;
`
}

func destroyMockRESTSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	return destroySQLPreamble(req) + fmt.Sprintf(`
DO $block$
BEGIN
  IF EXISTS (
    SELECT 1 FROM site
    WHERE config->>'dante_mock_scenario'='%[1]s'
      AND (config->>'dante_mock_organization' IS DISTINCT FROM '%[6]s'
        OR config->>'dante_mock_seed' IS DISTINCT FROM '%[9]d')
  ) THEN
    RAISE EXCEPTION 'mock cleanup identity does not match scenario %% organization %% seed %%', '%[1]s', '%[6]s', %[9]d;
  END IF;
END
$block$;

CREATE OR REPLACE FUNCTION pg_temp.dante_rest_machine_owned(candidate text) RETURNS boolean
LANGUAGE SQL STABLE AS $fn$
  SELECT EXISTS (
    SELECT 1 FROM machine fixture
    WHERE fixture.id=candidate
      AND fixture.id IN (SELECT pg_temp.dante_device_id('fm100hs',m) FROM generate_series(1,%[8]d) m)
      AND fixture.labels->>'scenario'='%[1]s'
      AND fixture.labels->>'seed'='%[9]d')
$fn$;

CREATE OR REPLACE FUNCTION pg_temp.dante_rest_instance_type_owned(candidate uuid) RETURNS boolean
LANGUAGE SQL STABLE AS $fn$
  SELECT EXISTS (
    SELECT 1 FROM instance_type fixture
    WHERE fixture.id=candidate
      AND fixture.id IN (SELECT pg_temp.dante_uuid('%[1]s-instance-type-'||s) FROM generate_series(1,%[2]d) s)
      AND fixture.labels->>'scenario'='%[1]s'
      AND fixture.labels->>'seed'='%[9]d')
$fn$;

CREATE OR REPLACE FUNCTION pg_temp.dante_rest_instance_owned(candidate uuid) RETURNS boolean
LANGUAGE SQL STABLE AS $fn$
  SELECT EXISTS (
    SELECT 1 FROM instance fixture
    WHERE fixture.id=candidate
      AND fixture.id IN (SELECT pg_temp.dante_uuid('%[1]s-instance-'||m) FROM generate_series(1,%[7]d) m)
      AND fixture.labels->>'scenario'='%[1]s'
      AND fixture.labels->>'seed'='%[9]d')
$fn$;

DO $block$
BEGIN
  IF EXISTS (
    SELECT 1 FROM instance child
    WHERE (pg_temp.dante_rest_machine_owned(child.machine_id)
        OR pg_temp.dante_rest_instance_type_owned(child.instance_type_id))
      AND NOT pg_temp.dante_rest_instance_owned(child.id)
  ) THEN
    RAISE EXCEPTION 'unrelated instance references mock machine or instance type for scenario %%', '%[1]s';
  END IF;
  IF EXISTS (
    SELECT 1 FROM machine child
    WHERE pg_temp.dante_rest_instance_type_owned(child.instance_type_id)
      AND NOT pg_temp.dante_rest_machine_owned(child.id)
  ) THEN
    RAISE EXCEPTION 'unrelated machine references mock instance type for scenario %%', '%[1]s';
  END IF;
END
$block$;

WITH d AS (DELETE FROM audit_entry WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-audit-'||a) FROM generate_series(1,4) a) AND org_name='%[6]s' AND extra_data->>'scenario'='%[1]s' AND extra_data->>'seed'='%[9]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM interface AS child WHERE pg_temp.dante_rest_instance_owned(child.instance_id) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM infiniband_interface AS child WHERE pg_temp.dante_rest_instance_owned(child.instance_id) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM nvlink_interface AS child WHERE pg_temp.dante_rest_instance_owned(child.instance_id) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM ssh_key_group_instance_association AS child WHERE pg_temp.dante_rest_instance_owned(child.instance_id) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM dpu_extension_service_deployment AS child WHERE pg_temp.dante_rest_instance_owned(child.instance_id) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (UPDATE interface AS child SET machine_interface_id=NULL WHERE EXISTS (SELECT 1 FROM machine_interface link WHERE link.id=child.machine_interface_id AND pg_temp.dante_rest_machine_owned(link.machine_id)) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM machine_interface AS child WHERE pg_temp.dante_rest_machine_owned(child.machine_id) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (UPDATE expected_machine AS child SET machine_id=NULL WHERE pg_temp.dante_rest_machine_owned(child.machine_id) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (UPDATE machine_capability AS child SET instance_type_id=NULL WHERE child.machine_id IS NOT NULL AND NOT pg_temp.dante_rest_machine_owned(child.machine_id) AND pg_temp.dante_rest_instance_type_owned(child.instance_type_id) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM machine_capability AS child WHERE pg_temp.dante_rest_machine_owned(child.machine_id) OR (child.machine_id IS NULL AND pg_temp.dante_rest_instance_type_owned(child.instance_type_id)) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM machine_instance_type AS child WHERE pg_temp.dante_rest_machine_owned(child.machine_id) OR pg_temp.dante_rest_instance_type_owned(child.instance_type_id) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM instance WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-instance-'||m) FROM generate_series(1,%[7]d) m) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[9]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM allocation_constraint WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-allocation-constraint-'||s||'-'||t) FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t) AND resource_type='InstanceType' AND allocation_id IN (SELECT id FROM allocation WHERE name LIKE '%[1]s-training-capacity-%%') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM ssh_key_association WHERE id=pg_temp.dante_uuid('%[1]s-ssh-key-association') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM ssh_key_group_site_association WHERE id=pg_temp.dante_uuid('%[1]s-ssh-group-site-association') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM operating_system_site_association WHERE id=pg_temp.dante_uuid('%[1]s-operating-system-site') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM machine WHERE id IN (SELECT pg_temp.dante_device_id('fm100hs',m) FROM generate_series(1,%[8]d) m) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[9]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM instance_type WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-instance-type-'||s) FROM generate_series(1,%[2]d) s) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[9]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM subnet WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-subnet-'||s||'-'||t||'-'||v||'-'||n) FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t CROSS JOIN generate_series(1,%[4]d) v CROSS JOIN generate_series(1,%[5]d) n) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM vpc WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-vpc-'||s||'-'||t||'-'||v) FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t CROSS JOIN generate_series(1,%[4]d) v) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[9]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM allocation WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-allocation-'||s||'-'||t) FROM generate_series(1,%[2]d) s CROSS JOIN generate_series(1,%[3]d) t) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM operating_system WHERE id=pg_temp.dante_uuid('%[1]s-operating-system') AND org='%[6]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM sshkey_group WHERE id=pg_temp.dante_uuid('%[1]s-ssh-group') AND org='%[6]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM ssh_key WHERE id=pg_temp.dante_uuid('%[1]s-ssh-key') AND org='%[6]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM tenant_site WHERE id=pg_temp.dante_uuid('%[1]s-tenant-site') AND tenant_org='%[6]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM tenant_account WHERE id=pg_temp.dante_uuid('%[1]s-ui-account') AND account_number='AIF-'||upper(substr(md5('%[1]s:%[9]d:ui-account'),1,8))||'-000000' AND tenant_org='%[6]s' AND infrastructure_provider_org='%[6]s' AND created_by=pg_temp.dante_uuid('%[1]s-user') AND config->>'danteMockScenario'='%[1]s' AND config->>'danteMockOrganization'='%[6]s' AND config->>'danteMockSeed'='%[9]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM tenant_account WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-account-'||t) FROM generate_series(1,%[3]d) t) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM tenant WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-tenant-'||t) FROM generate_series(1,%[3]d) t) AND created_by=pg_temp.dante_uuid('%[1]s-user') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM tenant WHERE id=pg_temp.dante_uuid('%[1]s-ui-tenant') AND created_by=pg_temp.dante_uuid('%[1]s-user') AND display_name='Mock AI Factory Tenant (%[1]s)' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (
  UPDATE machine AS m
  SET infrastructure_provider_id=(s.config->>'dante_original_infrastructure_provider_id')::uuid
  FROM site AS s
  WHERE s.config->>'dante_mock_scenario'='%[1]s'
    AND s.config->>'dante_mock_organization'='%[6]s'
    AND s.config->>'dante_mock_seed'='%[9]d'
    AND m.site_id=s.id
    AND m.infrastructure_provider_id=(s.config->>'dante_mock_infrastructure_provider_id')::uuid
    AND NULLIF(s.config->>'dante_original_infrastructure_provider_id','') IS NOT NULL
  RETURNING 1
) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (
  UPDATE site
  SET org=config->>'dante_original_org',
      infrastructure_provider_id=(config->>'dante_original_infrastructure_provider_id')::uuid,
      config=config-'dante_mock_scenario'-'dante_mock_organization'-'dante_mock_seed'-'dante_mock_infrastructure_provider_id'-'dante_original_org'-'dante_original_infrastructure_provider_id'
  WHERE config->>'dante_mock_scenario'='%[1]s'
    AND config->>'dante_mock_organization'='%[6]s'
    AND config->>'dante_mock_seed'='%[9]d'
  RETURNING 1
) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (
  DELETE FROM infrastructure_provider AS provider
  WHERE provider.id=pg_temp.dante_uuid('%[1]s-provider')
    AND provider.name='%[1]s-provider' AND provider.org='%[6]s'
    AND NOT EXISTS (SELECT 1 FROM site WHERE infrastructure_provider_id=provider.id)
    AND NOT EXISTS (SELECT 1 FROM tenant_account WHERE infrastructure_provider_id=provider.id)
    AND NOT EXISTS (SELECT 1 FROM allocation WHERE infrastructure_provider_id=provider.id)
    AND NOT EXISTS (SELECT 1 FROM operating_system WHERE infrastructure_provider_id=provider.id)
    AND NOT EXISTS (SELECT 1 FROM vpc WHERE infrastructure_provider_id=provider.id)
    AND NOT EXISTS (SELECT 1 FROM instance_type WHERE infrastructure_provider_id=provider.id)
    AND NOT EXISTS (SELECT 1 FROM machine WHERE infrastructure_provider_id=provider.id)
    AND NOT EXISTS (SELECT 1 FROM instance WHERE infrastructure_provider_id=provider.id)
  RETURNING 1
) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (
  DELETE FROM "user"
  WHERE id=pg_temp.dante_uuid('%[1]s-user')
    AND starfleet_id='%[1]s-admin'
    AND org_data->'%[6]s'->>'danteMockScenario'='%[1]s'
    AND org_data->'%[6]s'->>'danteMockSeed'='%[9]d'
    AND org_data->'%[6]s'->>'danteMockUserCreated'='true'
    AND org_data-'%[6]s'='{}'::jsonb
  RETURNING 1
) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (
  UPDATE "user"
  SET org_data=org_data-'%[6]s'
  WHERE id=pg_temp.dante_uuid('%[1]s-user')
    AND org_data->'%[6]s'->>'danteMockScenario'='%[1]s'
    AND org_data->'%[6]s'->>'danteMockSeed'='%[9]d'
  RETURNING 1
) INSERT INTO dante_removed SELECT count(*) FROM d;
SELECT COALESCE(sum(count),0) FROM dante_removed;
COMMIT;`, req.Scenario, req.Sites, req.Tenants, req.VPCsPerTenantPerSite, req.SubnetsPerVPC, result.Organization, result.Instances, result.Machines, req.Seed)
}

func destroyMockCoreSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	return destroySQLPreamble(req) + fmt.Sprintf(`
WITH d AS (DELETE FROM device_credential_rotation AS rotation WHERE rotation.credential_type='bmc'::credential_rotation_type AND EXISTS (SELECT 1 FROM expected_machines fixture WHERE fixture.bmc_mac_address=rotation.device_mac AND fixture.id IN (SELECT pg_temp.dante_uuid('%[1]s-expected-machine-'||m) FROM generate_series(1,%[2]d) m) AND fixture.metadata_labels->>'scenario'='%[1]s' AND fixture.metadata_labels->>'seed'='%[10]d') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM machine_validation AS validation WHERE validation.id IN (SELECT pg_temp.dante_uuid('%[1]s-validation-'||m) FROM generate_series(1,%[2]d) m) AND EXISTS (SELECT 1 FROM machines fixture WHERE fixture.id=validation.machine_id AND fixture.labels->>'scenario'='%[1]s' AND fixture.labels->>'seed'='%[10]d') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM instances WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-instance-'||m) FROM generate_series(1,%[3]d) m) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM vpcs WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-vpc-'||s||'-'||t||'-'||v) FROM generate_series(1,%[4]d) s CROSS JOIN generate_series(1,%[5]d) t CROSS JOIN generate_series(1,%[6]d) v) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM expected_machines WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-expected-machine-'||m) FROM generate_series(1,%[2]d) m) AND metadata_labels->>'scenario'='%[1]s' AND metadata_labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM machine_topologies AS topology WHERE topology.machine_id IN (SELECT pg_temp.dante_device_id('fm100hs',m) FROM generate_series(1,%[2]d) m) AND EXISTS (SELECT 1 FROM machines fixture WHERE fixture.id=topology.machine_id AND fixture.labels->>'scenario'='%[1]s' AND fixture.labels->>'seed'='%[10]d') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM power_options WHERE host_id IN (SELECT id FROM machines WHERE labels->>'scenario'='%[1]s' AND labels->>'seed'='%[10]d') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM switches WHERE id IN (SELECT pg_temp.dante_device_id('sw100nt',sw) FROM generate_series(1,%[7]d*%[8]d) sw) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM power_shelves WHERE id IN (SELECT pg_temp.dante_device_id('ps100rt',ps) FROM generate_series(1,%[7]d*%[9]d) ps) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM expected_switches WHERE expected_switch_id IN (SELECT pg_temp.dante_uuid('%[1]s-expected-switch-'||sw) FROM generate_series(1,%[7]d*%[8]d) sw) AND metadata_labels->>'scenario'='%[1]s' AND metadata_labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM expected_power_shelves WHERE expected_power_shelf_id IN (SELECT pg_temp.dante_uuid('%[1]s-expected-power-shelf-'||ps) FROM generate_series(1,%[7]d*%[9]d) ps) AND metadata_labels->>'scenario'='%[1]s' AND metadata_labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM machines WHERE id IN (SELECT pg_temp.dante_device_id('fm100hs',m) FROM generate_series(1,%[2]d) m) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM machine_skus AS sku WHERE sku.id='dante-mock-%[1]s-%[10]d-gb200-nvl72' AND sku.description='DANTE mock SKU [%[1]s:%[10]d]' AND NOT EXISTS (SELECT 1 FROM machines WHERE hw_sku=sku.id) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM instance_types WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-instance-type-'||s)::text FROM generate_series(1,%[4]d) s) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM racks WHERE id IN (SELECT '%[1]s-rack-'||lpad(r::text,5,'0') FROM generate_series(1,%[7]d) r) AND labels->>'scenario'='%[1]s' AND labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM expected_racks WHERE rack_id IN (SELECT '%[1]s-rack-'||lpad(r::text,5,'0') FROM generate_series(1,%[7]d) r) AND metadata_labels->>'scenario'='%[1]s' AND metadata_labels->>'seed'='%[10]d' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM tenants existing USING generate_series(1,%[5]d) t WHERE existing.organization_id='%[1]s-tenant-org-'||t AND existing.organization_name='AI Research Tenant '||t||' [%[1]s:%[10]d]' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
SELECT COALESCE(sum(count),0) FROM dante_removed;
COMMIT;`, req.Scenario, result.Machines, result.Instances, req.Sites, req.Tenants, req.VPCsPerTenantPerSite, result.Racks, req.SwitchesPerRack, req.PowerShelvesPerRack, req.Seed)
}

func destroyMockFlowSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	return destroySQLPreamble(req) + fmt.Sprintf(`
WITH d AS (DELETE FROM task_schedule WHERE id=pg_temp.dante_uuid('%[1]s-task-schedule') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM operation_run_target WHERE operation_run_id=pg_temp.dante_uuid('%[1]s-operation-run') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM operation_run WHERE id=pg_temp.dante_uuid('%[1]s-operation-run') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM rack_rule_associations WHERE rule_id=pg_temp.dante_uuid('%[1]s-operation-rule') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM operation_rules WHERE id=pg_temp.dante_uuid('%[1]s-operation-rule') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM task WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-task-'||t) FROM generate_series(1,%[4]d) t) AND execution_id='%[1]s-execution-'||substring(execution_id from '[0-9]+$') RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM bmc WHERE mac_address IN (SELECT pg_temp.dante_mac('%[1]s-machine-bmc-'||m) FROM generate_series(1,%[5]d) m UNION ALL SELECT pg_temp.dante_mac('%[1]s-switch-bmc-'||sw) FROM generate_series(1,%[2]d*%[6]d) sw UNION ALL SELECT pg_temp.dante_mac('%[1]s-powershelf-bmc-'||ps) FROM generate_series(1,%[2]d*%[7]d) ps) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM component WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-component-'||m) FROM generate_series(1,%[5]d) m UNION ALL SELECT pg_temp.dante_uuid('%[1]s-switch-component-'||sw) FROM generate_series(1,%[2]d*%[6]d) sw UNION ALL SELECT pg_temp.dante_uuid('%[1]s-powershelf-component-'||ps) FROM generate_series(1,%[2]d*%[7]d) ps) AND description->>'scenario'='%[1]s' RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM rack WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-rack-'||r) FROM generate_series(1,%[2]d) r) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
WITH d AS (DELETE FROM nvldomain WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-nvldomain-'||s) FROM generate_series(1,%[3]d) s) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
SELECT COALESCE(sum(count),0) FROM dante_removed;
COMMIT;`, req.Scenario, result.Racks, req.Sites, result.Tasks, result.Machines, req.SwitchesPerRack, req.PowerShelvesPerRack)
}

func destroyMockPSMSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	count := result.Racks * req.PowerShelvesPerRack
	return destroySQLPreamble(req) + fmt.Sprintf(`
DO $block$
DECLARE removed_count bigint;
BEGIN
  IF to_regclass('public.firmware_update') IS NOT NULL AND EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='firmware_update' AND column_name='pmc_mac_address'
  ) THEN
    EXECUTE $sql$DELETE FROM firmware_update WHERE pmc_mac_address IN (SELECT pg_temp.dante_mac('%[1]s-pmc-'||p)::macaddr FROM generate_series(1,%[2]d) p)$sql$;
    GET DIAGNOSTICS removed_count = ROW_COUNT;
    INSERT INTO dante_removed VALUES (removed_count);
  END IF;
END
$block$;
WITH d AS (DELETE FROM pmc WHERE mac_address IN (SELECT pg_temp.dante_mac('%[1]s-pmc-'||p)::macaddr FROM generate_series(1,%[2]d) p) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
SELECT COALESCE(sum(count),0) FROM dante_removed;
COMMIT;`, req.Scenario, count)
}

func destroyMockNSMSQL(req MockAIFactoryRequest, result MockAIFactoryResult) string {
	count := result.Racks * req.SwitchesPerRack
	return destroySQLPreamble(req) + fmt.Sprintf(`
DO $block$
DECLARE removed_count bigint;
BEGIN
  IF to_regclass('public.firmware_update') IS NOT NULL AND EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='firmware_update' AND column_name='id'
  ) THEN
    EXECUTE $sql$DELETE FROM firmware_update WHERE id IN (SELECT pg_temp.dante_uuid('%[1]s-nvswitch-fw-'||s) FROM generate_series(1,%[2]d) s)$sql$;
    GET DIAGNOSTICS removed_count = ROW_COUNT;
    INSERT INTO dante_removed VALUES (removed_count);
  END IF;
END
$block$;
WITH d AS (DELETE FROM nvswitch WHERE uuid IN (SELECT pg_temp.dante_uuid('%[1]s-nvswitch-'||s) FROM generate_series(1,%[2]d) s) RETURNING 1) INSERT INTO dante_removed SELECT count(*) FROM d;
SELECT COALESCE(sum(count),0) FROM dante_removed;
COMMIT;`, req.Scenario, count)
}
