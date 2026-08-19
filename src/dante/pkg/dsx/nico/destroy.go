// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// DestroyClusterState removes every NICo-owned Kubernetes resource and its
// persistent data, then proves the target footprint is absent. It intentionally
// preserves the Kubernetes runtime and any pre-existing cert-manager release.
func (c Client) DestroyClusterState(req DestroyClusterStateRequest) (DestroyClusterStateResult, error) {
	result := DestroyClusterStateResult{}
	if !req.Confirm {
		return result, fmt.Errorf("destroy-nico-cluster-state requires confirm: true; cleanup deletes every NICo resource and its persistent data")
	}
	if !c.remote {
		return result, fmt.Errorf("destroy-nico-cluster-state requires a remote NICo client")
	}
	timeout := req.WaitTimeoutSeconds
	if timeout <= 0 {
		timeout = 600
	}
	sweepImage := strings.TrimSpace(req.SweepImage)
	if sweepImage != req.SweepImage || (sweepImage != "" && !containsOnlyDestroyCharacters(sweepImage, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._/:@-")) {
		return result, fmt.Errorf("destroy-nico-cluster-state sweep_image contains unsafe characters")
	}
	localPath := strings.TrimSpace(req.LocalPathDirectory)
	if localPath != req.LocalPathDirectory || (localPath != "" && (!containsOnlyDestroyCharacters(localPath, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._/-") || !strings.HasPrefix(localPath, "/") || path.Clean(localPath) != localPath || localPath == "/")) {
		return result, fmt.Errorf("destroy-nico-cluster-state local_path_directory must be a clean absolute path other than /")
	}

	script := buildDestroyClusterStateScript()
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), map[string]string{
		"DANTE_NICO_CLEAN_TIMEOUT":  strconv.Itoa(timeout),
		"DANTE_NICO_SWEEP_IMAGE":    sweepImage,
		"DANTE_NICO_LOCAL_PATH_DIR": localPath,
	}); err != nil {
		return result, fmt.Errorf("destroy and verify complete NICo cluster state: %w", err)
	}
	result.Removed = true
	result.Verified = true
	result.CertManagerPreserved = true
	result.PersistentDataRemoved = true
	result.LocalPathProvisionerRemoved = true
	return result, nil
}

func containsOnlyDestroyCharacters(value, allowed string) bool {
	for _, character := range value {
		if !strings.ContainsRune(allowed, character) {
			return false
		}
	}
	return true
}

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
	namespace := strings.TrimSpace(req.Namespace)
	if namespace == "" {
		namespace = "nico-mat"
	}
	result.Namespace = namespace

	cleaner := filepath.ToSlash(filepath.Join(root, "helm-prereqs", "cleanup-machine-a-tron.sh"))
	script := buildDestroyMachineATronScript(req, cleaner, namespace)
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), map[string]string{
		"MAT_NAMESPACE": namespace,
	}); err != nil {
		return result, fmt.Errorf("destroy Machine-a-Tron simulation: %w", err)
	}
	result.Removed = true
	result.NamespaceRemoved = req.DeleteNamespace
	return result, nil
}

func buildDestroyMachineATronScript(req DestroyMachineATronRequest, cleaner, namespace string) string {
	args := []string{cleaner, "--yes"}
	if req.DeleteNamespace {
		args = append(args, "--delete-namespace")
	}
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
	namespaceWait := ""
	if req.DeleteNamespace {
		timeout := req.WaitTimeoutSeconds
		if timeout <= 0 {
			timeout = 300
		}
		namespaceWait = fmt.Sprintf(`
kubectl wait --for=delete namespace/%s --timeout=%s 2>/dev/null || {
	if kubectl get namespace %s >/dev/null 2>&1; then
		echo %s >&2
		exit 1
	fi
}
`, shellQuote(namespace), shellQuote(strconv.Itoa(timeout)+"s"), shellQuote(namespace),
			shellQuote("namespace did not terminate: "+namespace))
	}

	return fmt.Sprintf(`
if command -v kubectl >/dev/null 2>&1 && command -v helm >/dev/null 2>&1 && \
   command -v jq >/dev/null 2>&1 && kubectl cluster-info >/dev/null 2>&1; then
	_mat_release_inventory=''
	_mat_namespace_inventory=''
	if _mat_release_inventory="$(helm list --all --all-namespaces --output json 2>/dev/null)" && \
	   _mat_namespace_inventory="$(kubectl get namespaces --output json 2>/dev/null)" && \
	   printf '%%s' "${_mat_release_inventory}" | jq -e 'type == "array"' >/dev/null && \
	   printf '%%s' "${_mat_namespace_inventory}" | jq -e '.items | type == "array"' >/dev/null; then
		_mat_release_present="$(printf '%%s' "${_mat_release_inventory}" | \
			jq -r 'any(.[]; .name == "nico-machine-a-tron")')"
		_mat_state_namespace_present="$(printf '%%s' "${_mat_namespace_inventory}" | \
			jq -r --arg mat_namespace %s \
			'any(.items[]; .metadata.name == $mat_namespace or .metadata.name == "nico-system" or .metadata.name == "postgres" or .metadata.name == "vault" or .metadata.name == "dpf-operator-system")')"
		if [ "${_mat_release_present}" = false ] && [ "${_mat_state_namespace_present}" = false ]; then
			echo 'Machine-a-Tron and every state-bearing dependency are already absent'
			exit 0
		fi
	fi
fi
[ -f %s ] || { echo %s >&2; exit 1; }
cd %s
bash %s
	%s`, shellQuote(namespace),
		shellQuote(cleaner), shellQuote("Machine-a-Tron cleanup script not found: "+cleaner),
		shellQuote(filepath.ToSlash(filepath.Dir(cleaner))), shellJoin(args), namespaceWait)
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
