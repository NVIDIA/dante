// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// DestroyRelease removes one Helm-managed NICo layer and optionally its namespace.
func (c Client) DestroyRelease(req DestroyReleaseRequest) (DestroyPhaseResult, error) {
	result := DestroyPhaseResult{
		Phase: req.Phase, Release: req.Release, Namespace: req.Namespace,
	}
	if !req.Confirm {
		return result, fmt.Errorf("%s requires confirm: true", req.Phase)
	}
	if !c.remote {
		return result, fmt.Errorf("%s requires a remote NICo client", req.Phase)
	}
	if strings.TrimSpace(req.Release) == "" || strings.TrimSpace(req.Namespace) == "" {
		return result, fmt.Errorf("%s requires a release and namespace", req.Phase)
	}
	timeout := req.WaitTimeoutSeconds
	if timeout <= 0 {
		timeout = 300
	}
	deleteNamespace := ""
	if req.DeleteNamespace {
		deleteNamespace = fmt.Sprintf(`
kubectl delete namespace %s --ignore-not-found --wait=false
kubectl wait --for=delete namespace/%s --timeout=%s 2>/dev/null || {
	if kubectl get namespace %s >/dev/null 2>&1; then
		echo %s >&2
		exit 1
	fi
}
`, shellQuote(req.Namespace), shellQuote(req.Namespace), shellQuote(strconv.Itoa(timeout)+"s"),
			shellQuote(req.Namespace), shellQuote("namespace did not terminate: "+req.Namespace))
	}
	script := fmt.Sprintf(`
if ! command -v kubectl >/dev/null 2>&1 || ! kubectl cluster-info >/dev/null 2>&1; then
	echo %s
	exit 0
fi
if command -v helm >/dev/null 2>&1 && helm status %s --namespace %s >/dev/null 2>&1; then
	helm uninstall %s --namespace %s --wait --timeout %s
fi
%s
`, shellQuote("Kubernetes is unavailable; already clean: "+req.Phase),
		shellQuote(req.Release), shellQuote(req.Namespace), shellQuote(req.Release),
		shellQuote(req.Namespace), shellQuote(strconv.Itoa(timeout)+"s"), deleteNamespace)
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), nil); err != nil {
		return result, fmt.Errorf("destroy NICo phase %s: %w", req.Phase, err)
	}
	result.Removed = true
	result.NamespaceRemoved = req.DeleteNamespace
	if dante_exec.DefaultExecMode == "dry-run" {
		result.Removed = true
	}
	return result, nil
}

const (
	machineATronNicoSystemNamespace = "nico-system"
	machineATronPostgresNamespace   = "postgres"
	machineATronVaultNamespace      = "vault"
	machineATronDPFNamespace        = "dpf-operator-system"
)

// DestroyMachineATron runs the upstream cleanup contract for a simulation-only
// Machine-a-Tron deployment. The upstream script owns the ordering of Helm,
// NICo database, DPF custom-resource, Core configuration, and Vault cleanup.
func (c Client) DestroyMachineATron(req DestroyMachineATronRequest) (DestroyPhaseResult, error) {
	const (
		phase   = "destroy-nico-machine-a-tron"
		release = "nico-machine-a-tron"
	)

	result := DestroyPhaseResult{Phase: phase, Release: release}
	if !req.Confirm {
		return result, fmt.Errorf("%s requires confirm: true; cleanup truncates all NICo machine inventory and is only safe for simulation-only clusters", phase)
	}
	if !c.remote {
		return result, fmt.Errorf("%s requires a remote NICo client", phase)
	}
	root := strings.TrimSpace(req.SourcePath)
	if root == "" {
		return result, fmt.Errorf("%s requires source_path", phase)
	}
	req = withDestroyMachineATronDefaults(req)
	result.Namespace = req.Namespace
	if req.DeleteNamespace && (req.KeepDatabase || req.KeepNicoCoreConfig || req.KeepVaultCredential || req.KeepDPFCustomResources) {
		return result, fmt.Errorf("%s cannot delete the Machine-a-Tron namespace while retaining database, NICo Core, Vault, or DPF state", phase)
	}

	cleaner := filepath.ToSlash(filepath.Join(root, "helm-prereqs", "cleanup-machine-a-tron.sh"))
	script := buildDestroyMachineATronScript(req, cleaner, req.Namespace)
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), map[string]string{
		"MAT_NAMESPACE":  req.Namespace,
		"NICO_SYSTEM_NS": machineATronNicoSystemNamespace,
		"POSTGRES_NS":    machineATronPostgresNamespace,
		"VAULT_NS":       machineATronVaultNamespace,
		"DPF_NAMESPACE":  machineATronDPFNamespace,
	}); err != nil {
		return result, fmt.Errorf("destroy Machine-a-Tron simulation: %w", err)
	}
	result.Removed = true
	result.NamespaceRemoved = req.DeleteNamespace
	return result, nil
}

func withDestroyMachineATronDefaults(req DestroyMachineATronRequest) DestroyMachineATronRequest {
	req.Namespace = stringDefault(req.Namespace, "nico-mat")
	return req
}

func stringDefault(value, fallback string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return fallback
}

func buildDestroyMachineATronScript(req DestroyMachineATronRequest, cleaner, namespace string) string {
	req.Namespace = namespace
	req = withDestroyMachineATronDefaults(req)
	args := []string{cleaner, "--yes"}
	if req.KeepDatabase {
		args = append(args, "--keep-db")
	}
	if req.KeepNicoCoreConfig {
		args = append(args, "--keep-nico-core-config")
	}
	if req.KeepVaultCredential {
		args = append(args, "--keep-vault-cred")
	}
	if req.KeepDPFCustomResources {
		args = append(args, "--keep-dpf-crs")
	}
	timeout := req.WaitTimeoutSeconds
	if timeout <= 0 {
		timeout = 300
	}
	timeoutArgument := shellQuote(strconv.Itoa(timeout) + "s")
	forceCleanupWithoutRelease := "false"
	if req.ForceCleanupWithoutRelease {
		forceCleanupWithoutRelease = "true"
	}
	deleteNamespace := strconv.FormatBool(req.DeleteNamespace)
	keepSharedState := strconv.FormatBool(req.KeepDatabase || req.KeepNicoCoreConfig || req.KeepVaultCredential || req.KeepDPFCustomResources)

	databaseVerification := ""
	if !req.KeepDatabase {
		databaseVerification = `
if ! _mat_postgres_namespace_name="$(_mat_namespace_name "${_mat_postgres_namespace}")"; then
	_mat_die "could not inspect PostgreSQL namespace ${_mat_postgres_namespace}"
fi
[ -n "${_mat_postgres_namespace_name}" ] || _mat_die "PostgreSQL namespace is absent; machine database cleanup cannot be verified: ${_mat_postgres_namespace}"
if ! _mat_pg_pods="$(kubectl get pods -n "${_mat_postgres_namespace}" -l application=spilo \
	-o jsonpath='{range .items[*]}{.metadata.name}{" "}{.metadata.labels.spilo-role}{"\n"}{end}')"; then
	_mat_die "could not inspect PostgreSQL pods in ${_mat_postgres_namespace}"
fi
_mat_pg_primary="$(printf '%s\n' "${_mat_pg_pods}" | awk '$2 == "master" { print $1; exit }')"
[ -n "${_mat_pg_primary}" ] || _mat_die "no Patroni primary in ${_mat_postgres_namespace}"

# The upstream reset hands rows to NICo's asynchronous interface deletion rather
# than clearing them inline, and machine_interfaces_deletion below is the flag
# that worker drives, so sampling once immediately after the reset can catch the
# database mid-flight. Poll to the task's wait timeout instead.
#
# On expiry, report whether the counts moved while waiting. That distinguishes
# the two causes, which need opposite fixes: a state that changed and then ran
# out of time means the wait is too short, while one that never budged means
# nothing is deleting the rows and the reset itself left them behind.
_mat_db_expected='0/0/0/0/0/1'
_mat_db_wait=` + strconv.Itoa(timeout) + `
_mat_db_deadline=$(( $(date +%s) + _mat_db_wait ))
_mat_db_state=''
_mat_db_first=''
while :; do
	if ! _mat_db_raw="$(kubectl exec -n "${_mat_postgres_namespace}" "${_mat_pg_primary}" -- \
		su postgres -c 'psql -d nico_system_nico -v ON_ERROR_STOP=1 -tAc "SELECT (SELECT count(*) FROM machines) || '\''/'\'' || (SELECT count(*) FROM machine_interfaces) || '\''/'\'' || (SELECT count(*) FROM expected_machines) || '\''/'\'' || (SELECT count(*) FROM explored_endpoints) || '\''/'\'' || (SELECT count(*) FROM explored_managed_hosts) || '\''/'\'' || (SELECT count(*) FROM machine_interfaces_deletion WHERE id = 1);"')"; then
		_mat_die 'could not verify the NICo machine database state'
	fi
	_mat_db_state="$(printf '%s' "${_mat_db_raw}" | tr -d '[:space:]')"
	[ -n "${_mat_db_first}" ] || _mat_db_first="${_mat_db_state}"
	if [ "${_mat_db_state}" = "${_mat_db_expected}" ]; then
		break
	fi
	if [ "$(date +%s)" -ge "${_mat_db_deadline}" ]; then
		if [ "${_mat_db_state}" = "${_mat_db_first}" ]; then
			_mat_die "NICo machine database is not clean; got ${_mat_db_state}, expected ${_mat_db_expected}. Unchanged over ${_mat_db_wait}s, so nothing is draining these rows and the Machine-a-Tron reset left them behind."
		fi
		_mat_die "NICo machine database is not clean; got ${_mat_db_state}, expected ${_mat_db_expected}. Still draining after ${_mat_db_wait}s, having started at ${_mat_db_first}, so deletion is progressing but needs longer than the task wait timeout."
	fi
	sleep 5
done
if [ "${_mat_db_state}" != "${_mat_db_first}" ]; then
	printf 'NICo machine database drained asynchronously: %s -> %s\n' "${_mat_db_first}" "${_mat_db_state}"
fi
`
	}

	corePreparation := ""
	coreVerification := ""
	if !req.KeepNicoCoreConfig {
		corePreparation = `
_mat_core_deployment_before=''
_mat_core_generation_before=''
_mat_core_had_mat_config=false
_mat_core_requires_rollout=false
if ! _mat_nico_namespace_name_before="$(_mat_namespace_name "${_mat_nico_namespace}")"; then
	_mat_die "could not inspect NICo Core namespace ${_mat_nico_namespace} before cleanup"
fi
[ -n "${_mat_nico_namespace_name_before}" ] || _mat_die "NICo Core namespace is absent; BMC proxy cleanup cannot be verified: ${_mat_nico_namespace}"
if ! _mat_core_config_before_name="$(kubectl get configmap nico-api-site-config-files -n "${_mat_nico_namespace}" --ignore-not-found -o name)"; then
	_mat_die 'could not inspect nico-api-site-config-files before cleanup'
fi
if [ -n "${_mat_core_config_before_name}" ]; then
	if ! _mat_core_config_before_values="$(kubectl get configmap nico-api-site-config-files -n "${_mat_nico_namespace}" \
		-o go-template='{{range .data}}{{.}}{{"\n"}}{{end}}')"; then
		_mat_die 'could not read nico-api-site-config-files data before cleanup'
	fi
	if printf '%s\n' "${_mat_core_config_before_values}" | grep -Eq 'bmc_proxy|override_target_(host|ip|port)'; then
		_mat_core_had_mat_config=true
		_mat_core_requires_rollout=true
	fi
fi
if [ -n "${_mat_target_release_namespace}" ] || [ "${_mat_cleanup_marker}" = true ] || \
	[ "${_mat_force_cleanup_without_release}" = true ]; then
	_mat_core_requires_rollout=true
fi
if ! _mat_core_deployment_before="$(kubectl get deployment nico-api -n "${_mat_nico_namespace}" --ignore-not-found -o name)"; then
	_mat_die 'could not inspect the nico-api deployment before cleanup'
fi
if [ -n "${_mat_core_deployment_before}" ]; then
	if ! _mat_core_generation_before="$(kubectl get deployment nico-api -n "${_mat_nico_namespace}" -o jsonpath='{.metadata.generation}')"; then
		_mat_die 'could not read the nico-api deployment generation before cleanup'
	fi
	case "${_mat_core_generation_before}" in
		''|*[!0-9]*) _mat_die "invalid nico-api deployment generation before cleanup: ${_mat_core_generation_before}" ;;
	esac
fi
`
		coreVerification = fmt.Sprintf(`
if ! _mat_nico_namespace_name="$(_mat_namespace_name "${_mat_nico_namespace}")"; then
	_mat_die "could not inspect NICo Core namespace ${_mat_nico_namespace}"
fi
[ -n "${_mat_nico_namespace_name}" ] || _mat_die "NICo Core namespace is absent; BMC proxy cleanup cannot be verified: ${_mat_nico_namespace}"
if ! _mat_core_config_name="$(kubectl get configmap nico-api-site-config-files -n "${_mat_nico_namespace}" --ignore-not-found -o name)"; then
	_mat_die 'could not inspect nico-api-site-config-files'
fi
if [ -n "${_mat_core_config_name}" ]; then
	if ! _mat_core_config_values="$(kubectl get configmap nico-api-site-config-files -n "${_mat_nico_namespace}" \
		-o go-template='{{range .data}}{{.}}{{"\n"}}{{end}}')"; then
		_mat_die 'could not read nico-api-site-config-files data'
	fi
	if printf '%%s\n' "${_mat_core_config_values}" | grep -Eq 'bmc_proxy|override_target_(host|ip|port)'; then
		_mat_die 'Machine-a-Tron BMC proxy configuration remains in NICo Core'
	fi
fi
if ! _mat_nico_api_deployment="$(kubectl get deployment nico-api -n "${_mat_nico_namespace}" --ignore-not-found -o name)"; then
	_mat_die 'could not inspect the nico-api deployment'
fi
if [ -n "${_mat_nico_api_deployment}" ]; then
	if [ "${_mat_run_cleanup}" = true ] && [ "${_mat_core_requires_rollout}" = true ] && \
		[ -n "${_mat_core_deployment_before}" ] && [ "${_mat_core_had_mat_config}" != true ]; then
		kubectl rollout restart deployment/nico-api -n "${_mat_nico_namespace}" >/dev/null || \
			_mat_die 'could not restart nico-api to apply the verified clean BMC proxy configuration'
	fi
	kubectl rollout status deployment/nico-api -n "${_mat_nico_namespace}" --timeout=%s >/dev/null || \
		_mat_die 'nico-api did not become ready after BMC proxy cleanup'
fi
if [ "${_mat_run_cleanup}" = true ] && [ "${_mat_core_requires_rollout}" = true ] && \
	[ -n "${_mat_core_deployment_before}" ]; then
	[ -n "${_mat_nico_api_deployment}" ] || _mat_die 'nico-api disappeared before applying the cleaned BMC proxy configuration'
	if ! _mat_core_generation_state="$(kubectl get deployment nico-api -n "${_mat_nico_namespace}" \
		-o jsonpath='{.metadata.generation}{"/"}{.status.observedGeneration}')"; then
		_mat_die 'could not read the nico-api deployment generation after cleanup'
	fi
	case "${_mat_core_generation_state}" in
		*/*) ;;
		*) _mat_die "invalid nico-api deployment generation state after cleanup: ${_mat_core_generation_state}" ;;
	esac
	_mat_core_generation_after="${_mat_core_generation_state%%/*}"
	_mat_core_observed_generation_after="${_mat_core_generation_state#*/}"
	case "${_mat_core_generation_after}" in
		''|*[!0-9]*) _mat_die "invalid nico-api deployment generation after cleanup: ${_mat_core_generation_after}" ;;
	esac
	case "${_mat_core_observed_generation_after}" in
		''|*[!0-9]*) _mat_die "invalid nico-api observed generation after cleanup: ${_mat_core_observed_generation_after}" ;;
	esac
	[ "${_mat_core_generation_after}" -gt "${_mat_core_generation_before}" ] || \
		_mat_die "nico-api did not create a new deployment generation after BMC proxy cleanup: ${_mat_core_generation_before} -> ${_mat_core_generation_after}"
	[ "${_mat_core_observed_generation_after}" -ge "${_mat_core_generation_after}" ] || \
		_mat_die "nico-api has not observed the cleaned deployment generation: ${_mat_core_observed_generation_after} < ${_mat_core_generation_after}"
fi
`, timeoutArgument)
	}

	dpfPreparation := ""
	dpfVerification := ""
	if !req.KeepDPFCustomResources {
		dpfPreparation = `
if ! _mat_dpf_namespace_name_before="$(_mat_namespace_name "${_mat_dpf_namespace}")"; then
	_mat_die "could not inspect DPF namespace ${_mat_dpf_namespace} before cleanup"
fi
if [ -n "${_mat_dpf_namespace_name_before}" ]; then
	if ! _mat_dpf_deployments_before="$(kubectl get deployments -n "${_mat_dpf_namespace}" -o name)"; then
		_mat_die "could not inspect DPF deployments in ${_mat_dpf_namespace} before cleanup"
	fi
	if printf '%s\n' "${_mat_dpf_deployments_before}" | \
		grep -vE '^deployment.apps/dpf-sim-controller$' | grep -Eq 'dpf.*operator|operator.*dpf'; then
		_mat_die "a real DPF operator is present in ${_mat_dpf_namespace}; Machine-a-Tron cleanup is only safe for simulation-only clusters"
	fi
fi
`
		dpfVerification = `
if ! _mat_dpf_namespace_name="$(_mat_namespace_name "${_mat_dpf_namespace}")"; then
	_mat_die "could not inspect DPF namespace ${_mat_dpf_namespace}"
fi
if [ -n "${_mat_dpf_namespace_name}" ]; then
	for _mat_dpf_crd in \
		dpudevices.provisioning.dpu.nvidia.com \
		dpunodes.provisioning.dpu.nvidia.com \
		dpus.provisioning.dpu.nvidia.com \
		dpunodemaintenances.provisioning.dpu.nvidia.com; do
		if ! _mat_dpf_crd_name="$(kubectl get crd "${_mat_dpf_crd}" --ignore-not-found -o name)"; then
			_mat_die "could not inspect DPF CRD ${_mat_dpf_crd}"
		fi
		if [ -n "${_mat_dpf_crd_name}" ]; then
			if ! _mat_dpf_objects="$(kubectl get "${_mat_dpf_crd}" -n "${_mat_dpf_namespace}" -o name)"; then
				_mat_die "could not inspect ${_mat_dpf_crd} resources in ${_mat_dpf_namespace}"
			fi
			[ -z "${_mat_dpf_objects}" ] || _mat_die "DPF resources remain after cleanup: ${_mat_dpf_objects}"
		fi
	done
fi
`
	}

	vaultVerification := ""
	if !req.KeepVaultCredential {
		vaultVerification = `
if ! _mat_vault_namespace_name="$(_mat_namespace_name "${_mat_vault_namespace}")"; then
	_mat_die "could not inspect Vault namespace ${_mat_vault_namespace}"
fi
[ -n "${_mat_vault_namespace_name}" ] || _mat_die "Vault namespace is absent; Machine-a-Tron credential cleanup cannot be verified: ${_mat_vault_namespace}"
if ! _mat_vault_token_data="$(kubectl get secret nico-vault-token -n "${_mat_nico_namespace}" --ignore-not-found -o jsonpath='{.data.token}')"; then
	_mat_die 'could not read the NICo Vault token secret'
fi
[ -n "${_mat_vault_token_data}" ] || _mat_die 'nico-vault-token is absent; Vault cleanup cannot be verified'
if ! _mat_vault_token="$(printf '%s' "${_mat_vault_token_data}" | base64 -d)"; then
	_mat_die 'could not decode the NICo Vault token'
fi
[ -n "${_mat_vault_token}" ] || _mat_die 'the decoded NICo Vault token is empty'
_mat_vault_exec() {
	kubectl exec -n "${_mat_vault_namespace}" vault-0 -c vault -- \
		env "VAULT_TOKEN=${_mat_vault_token}" VAULT_ADDR=https://127.0.0.1:8200 VAULT_SKIP_VERIFY=true "$@"
}
_mat_vault_list_or_empty() {
	local _mat_vault_path="$1" _mat_vault_output _mat_vault_status _mat_vault_normalized_output
	set +e
	_mat_vault_output="$(_mat_vault_exec vault kv list -format=yaml "${_mat_vault_path}" 2>&1)"
	_mat_vault_status=$?
	set -e
	if [ "${_mat_vault_status}" -eq 0 ]; then
		printf '%s' "${_mat_vault_output}"
		return 0
	fi
	# Some Vault CLI versions render an absent KV path as an empty object and
	# exit 2; kubectl then appends its own exit-status diagnostic.
	_mat_vault_normalized_output="$(printf '%s\n' "${_mat_vault_output}" | \
		sed '/^command terminated with exit code [0-9][0-9]*$/d' | tr -d '[:space:]')"
	if [ "${_mat_vault_normalized_output}" = '{}' ]; then
		return 0
	fi
	case "${_mat_vault_output}" in
		*'No value found'*|*'no value found'*|*'No entries found'*) return 0 ;;
		*) printf 'could not list Vault path %s: %s\n' "${_mat_vault_path}" "${_mat_vault_output}" >&2; return 1 ;;
	esac
}
_mat_vault_exec vault token lookup >/dev/null || _mat_die 'Vault connectivity or authentication check failed'
if ! _mat_vault_site_keys="$(_mat_vault_list_or_empty secrets/machines/bmc/site)"; then
	_mat_die 'could not verify the Machine-a-Tron site credential'
fi
if printf '%s\n' "${_mat_vault_site_keys}" | sed -n 's/^- //p' | grep -Eq '^root/?$'; then
	_mat_die 'Machine-a-Tron site BMC credential remains in Vault'
fi
if ! _mat_vault_factory_keys="$(_mat_vault_list_or_empty secrets/machines/all_hosts/factory_default/bmc-metadata-items)"; then
	_mat_die 'could not verify the Machine-a-Tron factory credential'
fi
if printf '%s\n' "${_mat_vault_factory_keys}" | sed -n 's/^- //p' | grep -Eq '^dell/?$'; then
	_mat_die 'Machine-a-Tron factory BMC credential remains in Vault'
fi
if ! _mat_vault_bmc_keys="$(_mat_vault_list_or_empty secrets/machines/bmc)"; then
	_mat_die 'could not verify per-MAC Machine-a-Tron credentials'
fi
_mat_vault_per_mac_keys="$(printf '%s\n' "${_mat_vault_bmc_keys}" | sed -n 's/^- //p' | awk '$0 != "site" && $0 != "site/" { print }')"
[ -z "${_mat_vault_per_mac_keys}" ] || _mat_die "per-MAC Machine-a-Tron credentials remain in Vault: ${_mat_vault_per_mac_keys}"
`
	}

	namespaceFinalization := `
if [ "${_mat_run_cleanup}" = true ] && [ -n "${_mat_namespace_before}" ]; then
	if ! _mat_namespace_for_marker_retention="$(_mat_namespace_name "${_mat_namespace}")"; then
		_mat_die "could not inspect Machine-a-Tron namespace before verifying the DANTE retry marker: ${_mat_namespace}"
	fi
	[ -n "${_mat_namespace_for_marker_retention}" ] || \
		_mat_die "Machine-a-Tron namespace disappeared during cleanup: ${_mat_namespace}"
	if ! _mat_namespace_uid_after="$(_mat_namespace_uid "${_mat_namespace}")"; then
		_mat_die "could not inspect the Machine-a-Tron namespace UID after cleanup: ${_mat_namespace}"
	fi
	[ "${_mat_namespace_uid_after}" = "${_mat_namespace_uid_before}" ] || \
		_mat_die "Machine-a-Tron namespace was replaced during cleanup: ${_mat_namespace}"
	if ! _mat_cleanup_marker_after="$(kubectl get namespace "${_mat_namespace}" -o jsonpath='{.metadata.labels.dante\.nvidia\.com/machine-a-tron-cleanup}')"; then
		_mat_die 'could not verify the DANTE Machine-a-Tron cleanup retry marker'
	fi
	[ "${_mat_cleanup_marker_after}" = true ] || _mat_die 'DANTE Machine-a-Tron cleanup retry marker is not retained'
fi
`
	if req.DeleteNamespace {
		namespaceFinalization = fmt.Sprintf(`
if [ -n "${_mat_namespace_before}" ]; then
	if ! _mat_namespace_uid_before_delete="$(_mat_namespace_uid "${_mat_namespace}")"; then
		_mat_die "could not inspect the Machine-a-Tron namespace UID before deletion: ${_mat_namespace}"
	fi
	if [ -n "${_mat_namespace_uid_before_delete}" ]; then
		[ "${_mat_namespace_uid_before_delete}" = "${_mat_namespace_uid_before}" ] || \
			_mat_die "refusing to delete a replaced Machine-a-Tron namespace: ${_mat_namespace}"
		kubectl delete namespace \
			--selector='dante.nvidia.com/machine-a-tron-cleanup=true' \
			--field-selector="metadata.name=${_mat_namespace}" --ignore-not-found --wait=false >/dev/null || \
			_mat_die "could not request deletion of namespace ${_mat_namespace}"
		kubectl wait --for=delete "namespace/${_mat_namespace}" --timeout=%s >/dev/null 2>&1 || true
	fi
fi
if ! _mat_namespace_after_delete="$(_mat_namespace_name "${_mat_namespace}")"; then
	_mat_die "could not verify deletion of namespace ${_mat_namespace}"
fi
[ -z "${_mat_namespace_after_delete}" ] || _mat_die "namespace did not terminate: ${_mat_namespace}"
`, timeoutArgument)
	}

	preparation := corePreparation + dpfPreparation
	return fmt.Sprintf(`
_mat_namespace=%s
_mat_nico_namespace=%s
_mat_postgres_namespace=%s
_mat_vault_namespace=%s
_mat_dpf_namespace=%s
_mat_cleaner=%s
_mat_force_cleanup_without_release=%s
_mat_delete_namespace=%s
_mat_keep_shared_state=%s
_mat_die() { printf '%%s\n' "$*" >&2; exit 1; }
_mat_namespace_name() { kubectl get namespace "$1" --ignore-not-found -o name; }
_mat_namespace_uid() { kubectl get namespace "$1" --ignore-not-found -o jsonpath='{.metadata.uid}'; }
_mat_release_rows() { helm list --all --all-namespaces --filter '^nico-machine-a-tron$' --no-headers; }

if ! command -v kubectl >/dev/null 2>&1; then
	echo 'Kubernetes tooling is unavailable; Machine-a-Tron is already clean'
	exit 0
fi
if ! kubectl cluster-info >/dev/null 2>&1; then
	echo 'Kubernetes is unavailable; Machine-a-Tron is already clean'
	exit 0
fi
command -v helm >/dev/null 2>&1 || _mat_die 'helm is required to inspect Machine-a-Tron releases'
if ! _mat_releases="$(_mat_release_rows)"; then
	_mat_die 'could not inventory Machine-a-Tron Helm releases'
fi
_mat_wrong_release_namespaces="$(printf '%%s\n' "${_mat_releases}" | \
	awk -v expected="${_mat_namespace}" '$1 == "nico-machine-a-tron" && $2 != expected { print $2 }')"
[ -z "${_mat_wrong_release_namespaces}" ] || \
	_mat_die "nico-machine-a-tron exists outside configured namespace ${_mat_namespace}: ${_mat_wrong_release_namespaces}"
_mat_target_release_namespace="$(printf '%%s\n' "${_mat_releases}" | \
	awk -v expected="${_mat_namespace}" '$1 == "nico-machine-a-tron" && $2 == expected { print $2; exit }')"
if ! _mat_namespace_before="$(_mat_namespace_name "${_mat_namespace}")"; then
	_mat_die "could not inspect Machine-a-Tron namespace ${_mat_namespace}"
fi
_mat_namespace_uid_before=''
_mat_cleanup_marker=''
if [ -n "${_mat_namespace_before}" ]; then
	if ! _mat_namespace_uid_before="$(_mat_namespace_uid "${_mat_namespace}")"; then
		_mat_die "could not inspect the Machine-a-Tron namespace UID: ${_mat_namespace}"
	fi
	[ -n "${_mat_namespace_uid_before}" ] || _mat_die "Machine-a-Tron namespace has no UID: ${_mat_namespace}"
	if ! _mat_cleanup_marker="$(kubectl get namespace "${_mat_namespace}" -o jsonpath='{.metadata.labels.dante\.nvidia\.com/machine-a-tron-cleanup}')"; then
		_mat_die "could not inspect the DANTE Machine-a-Tron cleanup retry marker: ${_mat_namespace}"
	fi
fi
if [ "${_mat_delete_namespace}" = true ] && [ "${_mat_keep_shared_state}" = true ]; then
	_mat_die 'cannot delete the Machine-a-Tron namespace while retaining database, NICo Core, Vault, or DPF state'
fi
if [ -n "${_mat_namespace_before}" ] && [ -z "${_mat_target_release_namespace}" ] && \
	[ "${_mat_cleanup_marker}" != true ] && [ "${_mat_force_cleanup_without_release}" != true ]; then
	_mat_die "refusing to use unowned namespace ${_mat_namespace} without a Machine-a-Tron release or DANTE cleanup retry marker; set force_cleanup_without_release: true only for an interrupted Machine-a-Tron setup"
fi
if [ -n "${_mat_target_release_namespace}" ] && [ -z "${_mat_namespace_before}" ]; then
	_mat_die "nico-machine-a-tron is recorded in missing namespace ${_mat_namespace}"
fi
%s
if [ "${_mat_keep_shared_state}" = true ] && [ -z "${_mat_namespace_before}" ]; then
	_mat_die 'cannot retain Machine-a-Tron shared state without its namespace retry marker'
fi
_mat_run_cleanup=false
if [ -n "${_mat_target_release_namespace}" ] || [ "${_mat_cleanup_marker}" = true ] || \
	[ "${_mat_force_cleanup_without_release}" = true ]; then
	_mat_run_cleanup=true
fi
if [ "${_mat_run_cleanup}" = true ]; then
	if [ -n "${_mat_namespace_before}" ] && [ "${_mat_cleanup_marker}" != true ]; then
		kubectl label namespace "${_mat_namespace}" dante.nvidia.com/machine-a-tron-cleanup=true --overwrite >/dev/null || \
			_mat_die 'could not set the DANTE Machine-a-Tron cleanup retry marker'
		_mat_cleanup_marker=true
	fi
	[ -f "${_mat_cleaner}" ] || _mat_die "Machine-a-Tron cleanup script not found: ${_mat_cleaner}"
	cd %s
	bash %s
else
	echo 'Machine-a-Tron release and DANTE cleanup retry marker are absent; verifying requested postconditions only'
fi

if ! _mat_releases_after="$(_mat_release_rows)"; then
	_mat_die 'could not verify Machine-a-Tron Helm release removal'
fi
_mat_remaining_releases="$(printf '%%s\n' "${_mat_releases_after}" | awk '$1 == "nico-machine-a-tron" { print $2 }')"
[ -z "${_mat_remaining_releases}" ] || _mat_die "nico-machine-a-tron release remains in namespace: ${_mat_remaining_releases}"
if ! _mat_namespace_after_cleanup="$(_mat_namespace_name "${_mat_namespace}")"; then
	_mat_die "could not inspect Machine-a-Tron namespace after cleanup: ${_mat_namespace}"
fi
if [ -n "${_mat_namespace_after_cleanup}" ]; then
	if ! _mat_certificate_secret="$(kubectl get secret nico-machine-a-tron-certificate -n "${_mat_namespace}" --ignore-not-found -o name)"; then
		_mat_die 'could not verify Machine-a-Tron certificate cleanup'
	fi
	[ -z "${_mat_certificate_secret}" ] || _mat_die 'Machine-a-Tron certificate secret remains after cleanup'
fi
%s%s%s%s%s
echo 'Machine-a-Tron cleanup postconditions verified'
	`, shellQuote(req.Namespace), shellQuote(machineATronNicoSystemNamespace), shellQuote(machineATronPostgresNamespace),
		shellQuote(machineATronVaultNamespace), shellQuote(machineATronDPFNamespace), shellQuote(cleaner), forceCleanupWithoutRelease,
		deleteNamespace, keepSharedState, preparation, shellQuote(filepath.ToSlash(filepath.Dir(cleaner))), shellJoin(args), databaseVerification,
		coreVerification, dpfVerification, vaultVerification, namespaceFinalization)
}

// DestroyREST removes the NICo REST application layer and its Temporal dependency.
func (c Client) DestroyREST(req DestroyRESTRequest) (DestroyPhaseResult, error) {
	result := DestroyPhaseResult{Phase: "rest", Release: "nico-rest", Namespace: "nico-rest"}
	if !req.Confirm {
		return result, fmt.Errorf("destroy-nico-rest requires confirm: true")
	}
	if !c.remote {
		return result, fmt.Errorf("destroy-nico-rest requires a remote NICo client")
	}
	timeout := req.WaitTimeoutSeconds
	if timeout <= 0 {
		timeout = 300
	}
	keycloakCleanup := ""
	if root := strings.TrimSpace(req.SourcePath); root != "" {
		cleaner := filepath.ToSlash(filepath.Join(root, "helm-prereqs", "keycloak", "clean.sh"))
		keycloakCleanup = fmt.Sprintf(`
if [ -f %s ] && kubectl get deployment keycloak -n nico-rest >/dev/null 2>&1; then
	(cd %s && bash %s)
fi
`, shellQuote(cleaner), shellQuote(filepath.ToSlash(filepath.Dir(cleaner))), shellQuote(cleaner))
	}
	script := fmt.Sprintf(`
if ! command -v kubectl >/dev/null 2>&1 || ! kubectl cluster-info >/dev/null 2>&1; then
	echo 'Kubernetes is unavailable; NICo REST stack is already clean'
	exit 0
fi
for release_namespace in "nico-rest:nico-rest" "temporal:temporal"; do
	release="${release_namespace%%:*}"
	namespace="${release_namespace#*:}"
	if command -v helm >/dev/null 2>&1 && helm status "${release}" --namespace "${namespace}" >/dev/null 2>&1; then
		helm uninstall "${release}" --namespace "${namespace}" --wait --timeout %s
	fi
done
%s
if kubectl api-resources --api-group=cert-manager.io --no-headers -o name 2>/dev/null \
	| grep -qx 'clusterissuers.cert-manager.io'; then
	kubectl delete clusterissuer nico-rest-ca-issuer --ignore-not-found
fi
kubectl delete namespace nico-rest temporal --ignore-not-found --wait=false
for namespace in nico-rest temporal; do
	kubectl wait --for=delete "namespace/${namespace}" --timeout=%s 2>/dev/null || {
		if kubectl get namespace "${namespace}" >/dev/null 2>&1; then
			echo "namespace did not terminate: ${namespace}" >&2
			exit 1
		fi
	}
done
`, shellQuote(strconv.Itoa(timeout)+"s"), keycloakCleanup, shellQuote(strconv.Itoa(timeout)+"s"))
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), nil); err != nil {
		return result, fmt.Errorf("destroy NICo REST stack: %w", err)
	}
	result.Removed = true
	result.NamespaceRemoved = true
	return result, nil
}

// DestroyPrerequisites runs the upstream cleanup contract after application releases are gone.
func (c Client) DestroyPrerequisites(req DestroyPrerequisitesRequest) (DestroyPhaseResult, error) {
	result := DestroyPhaseResult{Phase: "prerequisites"}
	if !req.Confirm {
		return result, fmt.Errorf("destroy-nico-prerequisites requires confirm: true")
	}
	if !c.remote {
		return result, fmt.Errorf("destroy-nico-prerequisites requires a remote NICo client")
	}
	root := strings.TrimSpace(req.SourcePath)
	if root == "" {
		return result, fmt.Errorf("destroy-nico-prerequisites requires source_path")
	}
	cleaner := filepath.ToSlash(filepath.Join(root, "helm-prereqs", "clean.sh"))
	script := fmt.Sprintf(`
[ -f %s ] || { echo %s; exit 0; }
if ! command -v kubectl >/dev/null 2>&1 || ! kubectl cluster-info >/dev/null 2>&1; then
	echo 'Kubernetes is unavailable; NICo prerequisites are already clean'
	exit 0
fi
cd %s
bash %s
`, shellQuote(cleaner), shellQuote("NICo prerequisite cleaner already absent; prerequisites are clean: "+cleaner),
		shellQuote(filepath.ToSlash(filepath.Dir(cleaner))), shellQuote(cleaner))
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), nil); err != nil {
		return result, fmt.Errorf("destroy NICo prerequisites: %w", err)
	}
	result.Removed = true
	result.NamespaceRemoved = true
	return result, nil
}
