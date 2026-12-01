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
	helm uninstall %s --namespace %s --cascade foreground --wait --timeout %s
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

// DestroyREST removes the NICo REST application layer and its Temporal dependency.
func (c Client) DestroyREST(req DestroyRESTRequest) (DestroyPhaseResult, error) {
	result := DestroyPhaseResult{Phase: "rest", Release: "nico-rest", Namespace: "nico-rest"}
	if !req.Confirm {
		return result, fmt.Errorf("destroy-nico.destroy-nico-rest requires confirm: true")
	}
	if !c.remote {
		return result, fmt.Errorf("destroy-nico.destroy-nico-rest requires a remote NICo client")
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
		return result, fmt.Errorf("destroy-nico.destroy-nico-prerequisites requires confirm: true")
	}
	if !c.remote {
		return result, fmt.Errorf("destroy-nico.destroy-nico-prerequisites requires a remote NICo client")
	}
	root := strings.TrimSpace(req.SourcePath)
	if root == "" {
		return result, fmt.Errorf("destroy-nico.destroy-nico-prerequisites requires source_path")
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
