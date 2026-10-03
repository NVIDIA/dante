// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	valuetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

const (
	// Tenant virtualization stack, pinned to dsx-sbom
	// components/launchlayer-vmaas-compute (4de257f) as deployed on
	// ytl-dev2-dh1: KubeVirt (NVIDIA dsx build, static manifests), CDI
	// (upstream static manifests), longhorn and gpu-operator (Helm).
	KubeVirtNamespace        = "kubevirt"
	CDINamespace             = "cdi"
	LonghornNamespace        = "longhorn-system"
	LonghornChartRepoName    = "longhorn"
	LonghornChartRepoURL     = "https://charts.longhorn.io"
	LonghornChartVersion     = "1.7.2"
	GPUOperatorNamespace     = "gpu-operator"
	GPUOperatorChartRepoName = "nvidia"
	GPUOperatorChartRepoURL  = "https://helm.ngc.nvidia.com/nvidia"
	GPUOperatorChartVersion  = "v26.3.0"
	// tenantManifestDir is where the tenant manifests are staged on the admin
	// host before `kubectl apply -f`.
	tenantManifestDir = "$HOME/.dante/vmaas/manifests"
)

// TenantVirtualizationRequest controls InstallTenantVirtualization.
type TenantVirtualizationRequest struct {
	Releases map[string]valuetypes.ReleaseValues
	// Optional mirror namespaces retain every pinned image name and version.
	KubeVirtImageRepositoryPrefix string
	CDIImageRepositoryPrefix      string
	// PullSecretName is created in the KubeVirt namespace from NGCAPIKey (or
	// verified present); the virt-operator image lives in the vmaas-dev org.
	PullSecretName string
	NGCAPIKey      string
	// CDIPullSecretName optionally selects a separately provisioned CDI secret.
	// Empty inherits PullSecretName and its existing NGC key behavior.
	CDIPullSecretName string
	// UseEmulation sets KubeVirt developerConfiguration.useEmulation. Lab
	// knob for workers without /dev/kvm; false on real hardware.
	UseEmulation bool
	// LabSizing layers values/longhorn-lab.yaml (one replica of each CSI
	// sidecar and of the UI) for small tenants; ytl keeps the chart defaults.
	LabSizing bool
	// SkipGPUOperator leaves gpu-operator out (it is deployed by default,
	// as on ytl, and idles on hosts without a passthrough GPU).
	SkipGPUOperator bool
	// SkipKyverno leaves Kyverno and the vm-launcher-imagepullsecret
	// ClusterPolicy out (deployed by default, as dsx-sbom MR 554 does).
	SkipKyverno bool
	// TimeoutSeconds bounds each operator/CR wait (default 900).
	TimeoutSeconds int
}

// InstallTenantVirtualization installs the tenant cluster's VM stack in
// dsx-sbom's wave order: KubeVirt operator (manifests) and KubeVirt CR, CDI
// operator (manifests) and CDI CR, longhorn (default StorageClass, one
// replica), gpu-operator (sandbox/passthrough mode, driver disabled, DCGM
// ConfigMap), then Kyverno with the vm-launcher-imagepullsecret
// ClusterPolicy (dsx-sbom MR 554; production installs Kyverno before the VM
// stack, dante after the first worker joined, which the policy's
// create-time backfill covers). Requires install-vmaas-tenant-sdn and at
// least one joined worker labelled nodeType=cpu: the
// KubeVirt/CDI/gpu-operator control components carry that node affinity in
// ytl's manifests and values. Idempotent; manifests are applied server-side
// (the KubeVirt CRD exceeds the last-applied annotation limit).
func InstallTenantVirtualization(client nico.Client, req TenantVirtualizationRequest) error {
	if err := validateReleaseOverrides(req.Releases, "longhorn", "kyverno", "gpu-operator"); err != nil {
		return err
	}
	if strings.TrimSpace(req.PullSecretName) == "" {
		req.PullSecretName = PullSecretName
	}
	if req.CDIPullSecretName != "" && !validKubernetesName(req.CDIPullSecretName) {
		return fmt.Errorf("vmaas.InstallTenantVirtualization: invalid CDI pull secret name")
	}
	if req.TimeoutSeconds <= 0 {
		req.TimeoutSeconds = 900
	}
	kubevirtCR, err := render(kubevirtCRTemplate, map[string]string{
		"DANTE_PULL_SECRET_NAME":       req.PullSecretName,
		"DANTE_KUBEVIRT_USE_EMULATION": strconv.FormatBool(req.UseEmulation),
	})
	if err != nil {
		return fmt.Errorf("vmaas.InstallTenantVirtualization: kubevirt CR: %w", err)
	}
	kubevirtOperator, cdiOperator, cdiCR, err := virtualizationManifests(req)
	if err != nil {
		return fmt.Errorf("vmaas.InstallTenantVirtualization: %w", err)
	}
	// The manifests are staged as files (the KubeVirt CRD alone is ~450 KiB;
	// see nico.Client.StageFile for why they cannot travel as script env).
	for name, content := range map[string]string{
		"kubevirt-resources.yaml":     kubevirtResourcesManifest,
		"kubevirt-crd.yaml":           kubevirtCRDManifest,
		"kubevirt-operator.yaml":      kubevirtOperator,
		"kubevirt-cr.yaml":            kubevirtCR,
		"cdi-operator.yaml":           cdiOperator,
		"cdi-cr.yaml":                 cdiCR,
		"gpu-operator-resources.yaml": gpuOperatorResourcesManifest,
	} {
		if err := client.StageFile(tenantManifestDir+"/"+name, []byte(content)); err != nil {
			return fmt.Errorf("vmaas.InstallTenantVirtualization: %w", err)
		}
	}
	env := map[string]string{
		"DANTE_KUBEVIRT_NAMESPACE":       KubeVirtNamespace,
		"DANTE_CDI_NAMESPACE":            CDINamespace,
		"DANTE_CDI_MIRROR_ENABLED":       strconv.FormatBool(req.CDIImageRepositoryPrefix != "" || req.CDIPullSecretName != ""),
		"DANTE_CDI_PULL_SECRET_NAME":     req.cdiPullSecretName(),
		"DANTE_CDI_EXISTING_SECRET_ONLY": strconv.FormatBool(req.cdiPullSecretName() != req.PullSecretName),
		"DANTE_GOLDEN_NAMESPACE":         VMImageGoldenNamespace,
		"DANTE_PULL_SECRET_NAME":         req.PullSecretName,
		"DANTE_NGC_LAUNCHLAYER_API_KEY":  req.NGCAPIKey,
		"DANTE_TIMEOUT_SECONDS":          strconv.Itoa(req.TimeoutSeconds),
	}
	if err := client.RunScript(kubevirtCDIScript, env); err != nil {
		return fmt.Errorf("vmaas.InstallTenantVirtualization: kubevirt/cdi: %w", err)
	}
	longhorn := []string{longhornValues}
	if req.LabSizing {
		longhorn = append(longhorn, longhornLabValues)
	}
	if err := deployRelease(client, release{
		valuesFiles: req.Releases["longhorn"].ValuesFiles,
		name:        "longhorn", namespace: LonghornNamespace,
		repo:     helmRepo{name: LonghornChartRepoName, url: LonghornChartRepoURL},
		chartRef: LonghornChartRepoName + "/longhorn", version: LonghornChartVersion,
		values: longhorn, tenant: true,
	}); err != nil {
		return fmt.Errorf("vmaas.InstallTenantVirtualization: longhorn: %w", err)
	}
	if req.LabSizing {
		// longhorn-driver-deployer creates the CSI sidecar Deployments and,
		// on later runs, only re-deploys when the CSI image version changed
		// ("has already been deployed", seen live), so a new replica count
		// never reaches existing Deployments. Delete the ones that differ and
		// restart the deployer; it recreates them at the requested size.
		if err := client.RunScript(longhornSizingScript, map[string]string{
			"DANTE_LONGHORN_NAMESPACE": LonghornNamespace,
			"DANTE_TIMEOUT_SECONDS":    strconv.Itoa(req.TimeoutSeconds),
		}); err != nil {
			return fmt.Errorf("vmaas.InstallTenantVirtualization: longhorn sizing: %w", err)
		}
	}
	if !req.SkipKyverno {
		if err := installKyvernoPullSecretPolicy(client, req); err != nil {
			return err
		}
	}
	if req.SkipGPUOperator {
		return nil
	}
	if err := client.RunScript(gpuOperatorResourcesScript, map[string]string{
		"DANTE_GPU_OPERATOR_NAMESPACE": GPUOperatorNamespace,
	}); err != nil {
		return fmt.Errorf("vmaas.InstallTenantVirtualization: gpu-operator resources: %w", err)
	}
	// No --wait: the daemonsets select nodeType=gpu nodes that may not exist
	// yet, and on hosts without a passthrough GPU nothing schedules on them;
	// validate-vmaas-tenant checks the operator itself.
	if err := deployRelease(client, release{
		valuesFiles: req.Releases["gpu-operator"].ValuesFiles,
		name:        "gpu-operator", namespace: GPUOperatorNamespace,
		repo:     helmRepo{name: GPUOperatorChartRepoName, url: GPUOperatorChartRepoURL},
		chartRef: GPUOperatorChartRepoName + "/gpu-operator", version: GPUOperatorChartVersion,
		values: []string{gpuOperatorValues}, tenant: true, noWait: true,
	}); err != nil {
		return fmt.Errorf("vmaas.InstallTenantVirtualization: gpu-operator: %w", err)
	}
	return nil
}

// installKyvernoPullSecretPolicy installs Kyverno (upstream chart, default
// values, as dsx-sbom MR 554) on the tenant and applies the
// vm-launcher-imagepullsecret RBAC and ClusterPolicy once the admission
// controller is up, so Kyverno's own policy validation (including the
// mutate-existing authorization pre-check) runs deterministically. Helm owns
// the oversized policies.kyverno.io CRDs; never `kubectl apply` them.
func installKyvernoPullSecretPolicy(client nico.Client, req TenantVirtualizationRequest) error {
	if err := deployRelease(client, release{
		valuesFiles: req.Releases["kyverno"].ValuesFiles,
		name:        "kyverno", namespace: KyvernoNamespace,
		repo:     helmRepo{name: KyvernoChartRepoName, url: KyvernoChartRepoURL},
		chartRef: KyvernoChartRepoName + "/kyverno", version: KyvernoChartVersion,
		tenant: true,
	}); err != nil {
		return fmt.Errorf("vmaas.InstallTenantVirtualization: kyverno: %w", err)
	}
	manifest := strings.ReplaceAll(kyvernoVMLauncherPullSecretManifest, "DANTE_PULL_SECRET_NAME", req.PullSecretName)
	if err := client.StageFile(tenantManifestDir+"/kyverno-vm-launcher-imagepullsecret.yaml", []byte(manifest)); err != nil {
		return fmt.Errorf("vmaas.InstallTenantVirtualization: %w", err)
	}
	if err := client.RunScript(kyvernoPolicyScript, map[string]string{
		"DANTE_KYVERNO_NAMESPACE": KyvernoNamespace,
		"DANTE_KYVERNO_POLICY":    VMLauncherPullSecretPolicy,
		"DANTE_TIMEOUT_SECONDS":   strconv.Itoa(req.TimeoutSeconds),
	}); err != nil {
		return fmt.Errorf("vmaas.InstallTenantVirtualization: kyverno policy: %w", err)
	}
	return nil
}

// kyvernoPolicyScript applies the vm-launcher-imagepullsecret RBAC and
// ClusterPolicy after Kyverno's CRDs and admission controller are ready,
// then waits for the policy to report Ready.
const kyvernoPolicyScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
tenant_kubeconfig=` + tenantKubeconfigExpr + `
[ -s "$tenant_kubeconfig" ] || { echo "PRECONDITION FAILED: tenant kubeconfig $tenant_kubeconfig missing (install-vmaas-tenant-sdn extracts it)" >&2; exit 1; }
tk() { kubectl --kubeconfig "$tenant_kubeconfig" "$@"; }
manifests="${HOME}/.dante/vmaas/manifests"
tk wait --for=condition=Established crd/clusterpolicies.kyverno.io --timeout=120s >/dev/null
tk -n "${DANTE_KYVERNO_NAMESPACE}" rollout status deployment/kyverno-admission-controller --timeout="${DANTE_TIMEOUT_SECONDS}s" >/dev/null || {
  echo "POSTCONDITION FAILED: ${DANTE_KYVERNO_NAMESPACE}/deployment/kyverno-admission-controller not available" >&2
  tk -n "${DANTE_KYVERNO_NAMESPACE}" get pods -o wide >&2; exit 1; }
tk -n "${DANTE_KYVERNO_NAMESPACE}" rollout status deployment/kyverno-background-controller --timeout="${DANTE_TIMEOUT_SECONDS}s" >/dev/null || {
  echo "POSTCONDITION FAILED: ${DANTE_KYVERNO_NAMESPACE}/deployment/kyverno-background-controller not available" >&2
  tk -n "${DANTE_KYVERNO_NAMESPACE}" get pods -o wide >&2; exit 1; }
tk apply --server-side --force-conflicts -f "$manifests/kyverno-vm-launcher-imagepullsecret.yaml" >/dev/null
echo "applied kyverno RBAC and ClusterPolicy ${DANTE_KYVERNO_POLICY}"
if ! tk wait --for=condition=Ready "clusterpolicy/${DANTE_KYVERNO_POLICY}" --timeout=120s >/dev/null 2>&1; then
  echo "POSTCONDITION FAILED: clusterpolicy ${DANTE_KYVERNO_POLICY} not Ready" >&2
  tk get clusterpolicy "${DANTE_KYVERNO_POLICY}" -o jsonpath='{.status.conditions}' >&2; echo >&2; exit 1
fi
echo "clusterpolicy ${DANTE_KYVERNO_POLICY} Ready"
`

// kubevirtCDIScript applies the KubeVirt and CDI operators and CRs into the
// tenant and waits for each to report Deployed.
const kubevirtCDIScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
tenant_kubeconfig=` + tenantKubeconfigExpr + `
[ -s "$tenant_kubeconfig" ] || { echo "PRECONDITION FAILED: tenant kubeconfig $tenant_kubeconfig missing (install-vmaas-tenant-sdn extracts it)" >&2; exit 1; }
tk() { kubectl --kubeconfig "$tenant_kubeconfig" "$@"; }
manifests="${HOME}/.dante/vmaas/manifests"
apply() { # <label> <file>
  tk apply --server-side --force-conflicts -f "$manifests/$2" >/dev/null
  echo "applied $1 ($2)"
}
wait_deploy() { # <ns> <deployment>
  tk -n "$1" rollout status "deployment/$2" --timeout="${DANTE_TIMEOUT_SECONDS}s" >/dev/null || {
    echo "POSTCONDITION FAILED: $1/deployment/$2 not available" >&2
    tk -n "$1" get pods -o wide >&2; tk -n "$1" describe deployment "$2" | tail -15 >&2; exit 1; }
  echo "$1/$2 available"
}
wait_phase() { # <kind> <ns> <name>
  for _ in $(seq 1 $(( DANTE_TIMEOUT_SECONDS / 10 ))); do
    phase="$(tk -n "$2" get "$1" "$3" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
    [ "$phase" = "Deployed" ] && { echo "$1 $2/$3 phase Deployed"; return 0; }
    sleep 10
  done
  echo "POSTCONDITION FAILED: $1 $2/$3 phase ${phase:-<none>} after ${DANTE_TIMEOUT_SECONDS}s" >&2
  tk -n "$2" get "$1" "$3" -o yaml | sed -n '/^status:/,$p' | tail -30 >&2
  tk -n "$2" get pods -o wide >&2
  exit 1
}

# Check a separately provisioned CDI credential before modifying either
# operator. Secret bytes remain in the pipe and are never printed or copied.
cdi_secret_ready() {
  tk -n "$1" get secret "${DANTE_CDI_PULL_SECRET_NAME}" -o json | python3 -c '
import json,sys
secret=json.load(sys.stdin)
if secret.get("type")!="kubernetes.io/dockerconfigjson" or not secret.get("data",{}).get(".dockerconfigjson"):
    sys.exit("CDI pull secret must contain a Docker registry credential")
' || { echo "PRECONDITION FAILED: CDI requires Docker registry secret $1/${DANTE_CDI_PULL_SECRET_NAME}" >&2; return 1; }
}
if [ "${DANTE_CDI_MIRROR_ENABLED}" = true ] && [ "${DANTE_CDI_EXISTING_SECRET_ONLY}" = true ]; then
  for cdi_ns in "${DANTE_CDI_NAMESPACE}" "${DANTE_GOLDEN_NAMESPACE}"; do
    cdi_secret_ready "$cdi_ns" || exit 1
  done
fi

# KubeVirt: namespace + pull secret first (virt-operator pulls from the
# vmaas-dev org), then resources (namespace, RBAC, priority class), CRD,
# operator, CR.
tk create namespace "${DANTE_KUBEVIRT_NAMESPACE}" --dry-run=client -o yaml | tk apply -f - >/dev/null
if [ -n "${DANTE_NGC_LAUNCHLAYER_API_KEY}" ]; then
  tk -n "${DANTE_KUBEVIRT_NAMESPACE}" create secret docker-registry "${DANTE_PULL_SECRET_NAME}" \
    --docker-server=nvcr.io --docker-username='$oauthtoken' \
    --docker-password="${DANTE_NGC_LAUNCHLAYER_API_KEY}" --dry-run=client -o yaml | tk apply -f - >/dev/null
elif ! tk -n "${DANTE_KUBEVIRT_NAMESPACE}" get secret "${DANTE_PULL_SECRET_NAME}" >/dev/null 2>&1; then
  echo "PRECONDITION FAILED: no NGC API key given and ${DANTE_KUBEVIRT_NAMESPACE}/${DANTE_PULL_SECRET_NAME} does not exist" >&2; exit 1
fi
apply "kubevirt operator resources" kubevirt-resources.yaml
apply "kubevirt CRD" kubevirt-crd.yaml
tk wait --for=condition=Established crd/kubevirts.kubevirt.io --timeout=120s >/dev/null
apply "kubevirt operator" kubevirt-operator.yaml
wait_deploy "${DANTE_KUBEVIRT_NAMESPACE}" virt-operator
apply "kubevirt CR" kubevirt-cr.yaml
wait_phase kubevirt "${DANTE_KUBEVIRT_NAMESPACE}" kubevirt

# CDI control-plane and importer pods require the selected namespace-local
# secret. A distinct CDI credential is only read, never replaced with the
# private KubeVirt key. Provision it in future VPC namespaces as well.
if [ "${DANTE_CDI_MIRROR_ENABLED}" = true ]; then
  for cdi_ns in "${DANTE_CDI_NAMESPACE}" "${DANTE_GOLDEN_NAMESPACE}"; do
    tk create namespace "$cdi_ns" --dry-run=client -o yaml | tk apply -f - >/dev/null
    if [ "${DANTE_CDI_EXISTING_SECRET_ONLY}" != true ] && [ -n "${DANTE_NGC_LAUNCHLAYER_API_KEY}" ]; then
      tk -n "$cdi_ns" create secret docker-registry "${DANTE_CDI_PULL_SECRET_NAME}" \
        --docker-server=nvcr.io --docker-username='$oauthtoken' \
        --docker-password="${DANTE_NGC_LAUNCHLAYER_API_KEY}" --dry-run=client -o yaml | tk apply -f - >/dev/null
    fi
    cdi_secret_ready "$cdi_ns" || exit 1
  done
fi
# CDI: the operator manifest carries its namespace and CRDs.
apply "cdi operator" cdi-operator.yaml
tk wait --for=condition=Established crd/cdis.cdi.kubevirt.io --timeout=120s >/dev/null
wait_deploy "${DANTE_CDI_NAMESPACE}" cdi-operator
apply "cdi CR" cdi-cr.yaml
wait_phase cdi "${DANTE_CDI_NAMESPACE}" cdi
`

// gpuOperatorResourcesScript applies dsx-sbom's gpu-operator side
// resources (DCGM metrics ConfigMap) into the gpu-operator namespace.
const gpuOperatorResourcesScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
tenant_kubeconfig=` + tenantKubeconfigExpr + `
tk() { kubectl --kubeconfig "$tenant_kubeconfig" "$@"; }
tk create namespace "${DANTE_GPU_OPERATOR_NAMESPACE}" --dry-run=client -o yaml | tk apply -f - >/dev/null
tk -n "${DANTE_GPU_OPERATOR_NAMESPACE}" apply -f "${HOME}/.dante/vmaas/manifests/gpu-operator-resources.yaml" >/dev/null
echo "applied gpu-operator resources"
`

// longhornSizingScript makes longhorn-driver-deployer recreate the CSI
// sidecar Deployments whose replica count differs from the chart values it
// was given (env CSI_*_REPLICA_COUNT).
const longhornSizingScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
tenant_kubeconfig=` + tenantKubeconfigExpr + `
tk() { kubectl --kubeconfig "$tenant_kubeconfig" "$@"; }
ns="${DANTE_LONGHORN_NAMESPACE}"
want() { tk -n "$ns" get deploy longhorn-driver-deployer -o jsonpath="{.spec.template.spec.containers[0].env[?(@.name==\"$1\")].value}"; }
stale=""
for pair in csi-attacher:CSI_ATTACHER_REPLICA_COUNT csi-provisioner:CSI_PROVISIONER_REPLICA_COUNT csi-resizer:CSI_RESIZER_REPLICA_COUNT csi-snapshotter:CSI_SNAPSHOTTER_REPLICA_COUNT; do
  dep="${pair%%:*}"; var="${pair##*:}"
  desired="$(want "$var")"; [ -n "$desired" ] || continue
  have="$(tk -n "$ns" get deploy "$dep" -o jsonpath='{.spec.replicas}' 2>/dev/null || true)"
  [ -n "$have" ] && [ "$have" != "$desired" ] && stale="$stale $dep"
done
if [ -z "$stale" ]; then
  echo "longhorn CSI sidecar deployments already at the requested replica counts"
  exit 0
fi
echo "longhorn CSI sidecar deployments with a stale replica count:$stale -- recreating through longhorn-driver-deployer"
for dep in $stale; do tk -n "$ns" delete deploy "$dep" --wait=true >/dev/null; done
tk -n "$ns" rollout restart deploy/longhorn-driver-deployer >/dev/null
tk -n "$ns" rollout status deploy/longhorn-driver-deployer --timeout="${DANTE_TIMEOUT_SECONDS}s" >/dev/null
for dep in $stale; do
  for _ in $(seq 1 $(( DANTE_TIMEOUT_SECONDS / 5 ))); do
    tk -n "$ns" get deploy "$dep" >/dev/null 2>&1 && break
    sleep 5
  done
  tk -n "$ns" rollout status "deploy/$dep" --timeout="${DANTE_TIMEOUT_SECONDS}s" >/dev/null || { echo "POSTCONDITION FAILED: $ns/$dep not recreated by longhorn-driver-deployer" >&2; exit 1; }
  echo "$ns/$dep recreated with $(tk -n "$ns" get deploy "$dep" -o jsonpath='{.spec.replicas}') replica(s)"
done
`
