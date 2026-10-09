// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	valuetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// TenantSDNRequest controls InstallTenantSDN.
type TenantSDNRequest struct {
	Releases map[string]valuetypes.ReleaseValues
	// MirrorNamespace and MirrorSecretName locate the mirrored tenant admin
	// kubeconfig (mirror-vmaas-tenant-kubeconfig). Defaults launchlayer-dh /
	// tenant-admin-kubeconfig.
	MirrorNamespace  string
	MirrorSecretName string
	// PullSecretName is created in every SDN namespace from NGCAPIKey (or
	// verified present when the key is empty).
	PullSecretName string
	NGCAPIKey      string
	// ServiceCIDR, PodNetwork, CoreDNSClusterIP and PodMTU feed
	// ovn-kubernetes; defaults match the TenantControlPlane defaults.
	ServiceCIDR      string
	PodNetwork       string
	CoreDNSClusterIP string
	PodMTU           int
	// ImageRepositoryPrefix is the registry org the SDN images live in.
	ImageRepositoryPrefix string
}

func (r TenantSDNRequest) withDefaults() TenantSDNRequest {
	def := func(v *string, d string) {
		if strings.TrimSpace(*v) == "" {
			*v = d
		}
	}
	def(&r.MirrorNamespace, LaunchLayerDHNamespace)
	def(&r.MirrorSecretName, MirroredKubeconfigSecret)
	def(&r.PullSecretName, PullSecretName)
	def(&r.ServiceCIDR, DefaultServiceCIDR)
	def(&r.PodNetwork, DefaultPodNetwork)
	def(&r.CoreDNSClusterIP, DefaultCoreDNSClusterIP)
	def(&r.ImageRepositoryPrefix, VMaaSImageRepositoryPrefix)
	if r.PodMTU <= 0 {
		r.PodMTU = DefaultPodMTU
	}
	return r
}

// TenantSDNResult reports the tenant API server the SDN was pointed at.
type TenantSDNResult struct {
	APIServer string
}

// InstallTenantSDN installs the tenant cluster's networking stack into the
// (still worker-less) tenant control plane: multus, frr-k8s, ovn-kubernetes
// and reflector, in dsx-sbom's sync-wave order, without --wait. The tenant
// control plane has no kubelet behind it until compute-api provisions the
// first cluster node, and that node only turns Ready once a CNI runs on it,
// so the SDN has to be registered before the worker joins (the bare-metal
// instance controller's Joining phase waits for node Ready inside its
// 30-minute budget). The DaemonSets tolerate everything and schedule as
// soon as the worker appears; validate-vmaas-tenant checks them afterwards.
//
// Steps: extract the mirrored admin kubeconfig to the admin host, create the
// SDN namespaces and the NGC pull secret in each, stamp the reflector
// annotations on the copy in ReflectorSourceNamespace (dsx-sbom's
// launchlayer namespace) so reflector mirrors it into every VPC namespace,
// then the four releases. Idempotent.
func InstallTenantSDN(client nico.Client, req TenantSDNRequest) (TenantSDNResult, error) {
	req = req.withDefaults()
	if err := validateReleaseOverrides(req.Releases, "multus", "frr-k8s", "ovn-k8s", "reflector"); err != nil {
		return TenantSDNResult{}, err
	}
	namespaces := []string{MultusNamespace, FRRK8sNamespace, OVNKubernetesNamespace, ReflectorSourceNamespace}
	output, err := client.RunScriptCapture(tenantKubeconfigAndNamespacesScript, map[string]string{
		"DANTE_MIRROR_NAMESPACE":        req.MirrorNamespace,
		"DANTE_MIRROR_SECRET":           req.MirrorSecretName,
		"DANTE_SDN_NAMESPACES":          strings.Join(namespaces, " "),
		"DANTE_PULL_SECRET_NAME":        req.PullSecretName,
		"DANTE_NGC_LAUNCHLAYER_API_KEY": req.NGCAPIKey,
		"DANTE_REFLECT_SOURCE_NS":       ReflectorSourceNamespace,
		"DANTE_REFLECT_AUTO_NAMESPACES": ReflectorAutoNamespaces,
	})
	if output != "" {
		fmt.Println(strings.TrimRight(output, "\n"))
	}
	if err != nil {
		return TenantSDNResult{}, fmt.Errorf("vmaas.InstallTenantSDN: %w", err)
	}
	apiServer := markerValue(output, "DANTE_TENANT_API_SERVER")
	if dante_exec.DefaultExecMode == "dry-run" {
		// Render the remaining release plans without inventing a discovered
		// tenant endpoint. This reserved placeholder is never contacted or
		// returned as a live result.
		apiServer = "https://tenant-api.invalid"
	}
	if apiServer == "" {
		return TenantSDNResult{}, fmt.Errorf("vmaas.InstallTenantSDN: tenant API server not reported by the kubeconfig step")
	}

	common := map[string]string{
		"DANTE_IMAGE_REPOSITORY_PREFIX": req.ImageRepositoryPrefix,
		"DANTE_PULL_SECRET_NAME":        req.PullSecretName,
		"DANTE_CLUSTER_DEFAULT_NAD":     ClusterDefaultNAD,
	}
	multus, err := render(multusValuesTemplate, merge(common, map[string]string{
		"DANTE_MULTUS_NAMESPACE": MultusNamespace,
		"DANTE_MULTUS_IMAGE_TAG": MultusImageTag,
	}))
	if err != nil {
		return TenantSDNResult{}, fmt.Errorf("vmaas.InstallTenantSDN: multus values: %w", err)
	}
	frr, err := render(frrK8sValuesTemplate, common)
	if err != nil {
		return TenantSDNResult{}, fmt.Errorf("vmaas.InstallTenantSDN: frr-k8s values: %w", err)
	}
	ovn, err := ovnKubernetesValues(req, apiServer)
	if err != nil {
		return TenantSDNResult{}, fmt.Errorf("vmaas.InstallTenantSDN: %w", err)
	}

	// frr-k8s ships its CRDs as a subchart and, with defaultFrrConfig.create
	// (ytl-dev2-dh1's override), renders an FRRConfiguration in the same
	// release. Helm cannot order a CR after a CRD from the same manifest
	// ("no matches for kind FRRConfiguration", seen live); ArgoCD only gets
	// away with it by retrying. So the first install goes in without the
	// default FRRConfiguration, and the real values are applied on top once
	// the CRD is registered.
	crdPresent, err := client.RunScriptCapture(frrCRDPresentScript, nil)
	if err != nil {
		return TenantSDNResult{}, fmt.Errorf("vmaas.InstallTenantSDN: frr-k8s CRD check: %w", err)
	}
	frrRelease := release{name: "frr-k8s", namespace: FRRK8sNamespace, chartRef: TenantHelmRepo + "/frr-k8s", version: FRRK8sChartVersion,
		chartValuesFiles: []string{ChartImagesValuesFile}, values: []string{frr}, tenant: true, noWait: true}
	var releases []release
	releases = append(releases, release{name: "multus", namespace: MultusNamespace, chartRef: TenantHelmRepo + "/multus", version: MultusChartVersion,
		values: []string{multus}, tenant: true, noWait: true})
	if !strings.Contains(crdPresent, "DANTE_FRR_CRD=present") {
		bootstrap := frrRelease
		bootstrap.finalValues = []string{"defaultFrrConfig:\n  create: false\n"}
		releases = append(releases, bootstrap)
	}
	releases = append(releases, frrRelease)
	releases = append(releases,
		release{name: "ovn-k8s", namespace: OVNKubernetesNamespace, chartRef: TenantHelmRepo + "/ovn-kubernetes", version: OVNKubernetesChartVersion,
			chartValuesFiles: []string{OVNKubernetesValuesFile, ChartImagesValuesFile}, values: []string{ovn}, tenant: true, noWait: true},
		release{name: "reflector", namespace: ReflectorNamespace, chartRef: TenantHelmRepo + "/reflector", version: ReflectorChartVersion,
			tenant: true, noWait: true},
	)
	for _, r := range releases {
		r.valuesFiles = req.Releases[r.name].ValuesFiles
		if err := deployRelease(client, r); err != nil {
			return TenantSDNResult{}, fmt.Errorf("vmaas.InstallTenantSDN: release %s: %w", r.name, err)
		}
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return TenantSDNResult{}, nil
	}
	return TenantSDNResult{APIServer: apiServer}, nil
}

// ovnKubernetesValues renders the ovn-kubernetes overlay for the tenant.
func ovnKubernetesValues(req TenantSDNRequest, apiServer string) (string, error) {
	req = req.withDefaults()
	if !strings.HasPrefix(apiServer, "https://") {
		return "", fmt.Errorf("tenant API server %q is not an https URL", apiServer)
	}
	return render(ovnKubernetesValuesTemplate, map[string]string{
		"DANTE_TENANT_API_SERVER":       apiServer,
		"DANTE_POD_NETWORK":             req.PodNetwork,
		"DANTE_SERVICE_CIDR":            req.ServiceCIDR,
		"DANTE_POD_MTU":                 strconv.Itoa(req.PodMTU),
		"DANTE_IMAGE_REPOSITORY_PREFIX": req.ImageRepositoryPrefix,
		"DANTE_PULL_SECRET_NAME":        req.PullSecretName,
		"DANTE_COREDNS_CLUSTER_IP":      req.CoreDNSClusterIP,
		"DANTE_CLUSTER_DEFAULT_NAD":     ClusterDefaultNAD,
	})
}

func merge(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// tenantKubeconfigAndNamespacesScript extracts admin.conf from the mirrored
// Secret (the same bytes the DH services mount), checks the tenant API
// answers through it, creates the SDN namespaces and seeds the pull secret.
const tenantKubeconfigAndNamespacesScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
ns="${DANTE_MIRROR_NAMESPACE}"
secret="${DANTE_MIRROR_SECRET}"
conf="$(microk8s kubectl -n "$ns" get secret "$secret" -o jsonpath='{.data.admin\.conf}' 2>/dev/null || true)"
if [ -z "$conf" ]; then
  echo "PRECONDITION FAILED: $ns/$secret has no admin.conf (run mirror-vmaas-tenant-kubeconfig first)" >&2
  exit 1
fi
target=` + tenantKubeconfigExpr + `
mkdir -p "$(dirname "$target")"
umask 077
printf '%s' "$conf" | base64 -d > "$target.tmp"
mv -f "$target.tmp" "$target"
# Always --kubeconfig, never the KUBECONFIG variable: on a MicroK8s host
# kubectl is usually a wrapper for 'microk8s kubectl', which ignores the
# variable and would silently act on the host cluster (seen live).
tk() { kubectl --kubeconfig "$target" "$@"; }
server="$(tk config view -o jsonpath='{.clusters[0].cluster.server}')"
[ -n "$server" ] || { echo "PRECONDITION FAILED: kubeconfig has no cluster server" >&2; exit 1; }
host_server="$(microk8s kubectl config view -o jsonpath='{.clusters[0].cluster.server}' 2>/dev/null || true)"
if [ -n "$host_server" ] && [ "$server" = "$host_server" ]; then
  echo "PRECONDITION FAILED: tenant kubeconfig points at the host cluster ($server); refusing to install tenant components there" >&2
  exit 1
fi
for attempt in $(seq 1 30); do
  [ "$(tk get --raw /readyz 2>/dev/null)" = "ok" ] && break
  [ "$attempt" -ne 30 ] || { echo "PRECONDITION FAILED: tenant API $server/readyz not ok through the mirrored kubeconfig" >&2; exit 1; }
  sleep 5
done
echo "tenant API $server ready; kubeconfig at $target"

# This installer owns the software-node profile, not paired DPU controllers.
# A failed node query must also stop before namespace/secret/chart mutations.
dpu_hosts="$(tk get nodes -l k8s.ovn.org/dpu-host -o name)"
if [ -n "$dpu_hosts" ]; then
  echo "PRECONDITION FAILED: tenant has OVN DPU-host nodes; the software SDN profile cannot reconcile this tenant. Preserve its paired host/DPU manifests." >&2
  exit 1
fi

for sdn_ns in ${DANTE_SDN_NAMESPACES}; do
  tk create namespace "$sdn_ns" --dry-run=client -o yaml | tk apply -f - >/dev/null
  if [ -n "${DANTE_NGC_LAUNCHLAYER_API_KEY}" ]; then
    tk -n "$sdn_ns" create secret docker-registry "${DANTE_PULL_SECRET_NAME}" \
      --docker-server=nvcr.io --docker-username='$oauthtoken' \
      --docker-password="${DANTE_NGC_LAUNCHLAYER_API_KEY}" \
      --dry-run=client -o yaml | tk apply -f - >/dev/null
    echo "pull secret $sdn_ns/${DANTE_PULL_SECRET_NAME} applied"
  elif tk -n "$sdn_ns" get secret "${DANTE_PULL_SECRET_NAME}" >/dev/null 2>&1; then
    echo "pull secret $sdn_ns/${DANTE_PULL_SECRET_NAME} already present"
  else
    echo "PRECONDITION FAILED: no NGC API key given and $sdn_ns/${DANTE_PULL_SECRET_NAME} does not exist" >&2
    exit 1
  fi
  # The copy in the reflector source namespace carries the reflection
  # annotations (dsx-sbom cronjob-sync-image-pull-secret.yaml stamps the
  # same three). 'create --dry-run | apply' drops annotations, so they are
  # added afterwards; --overwrite also repairs a copy seeded before this
  # existed. Reflector mirrors the secret into every namespace matching the
  # regex (VPC namespaces are the only UUID-named ones on the tenant).
  if [ "$sdn_ns" = "${DANTE_REFLECT_SOURCE_NS}" ]; then
    tk -n "$sdn_ns" annotate secret "${DANTE_PULL_SECRET_NAME}" --overwrite \
      reflector.v1.k8s.emberstack.com/reflection-allowed=true \
      reflector.v1.k8s.emberstack.com/reflection-auto-enabled=true \
      "reflector.v1.k8s.emberstack.com/reflection-auto-namespaces=${DANTE_REFLECT_AUTO_NAMESPACES}" >/dev/null
    echo "reflector source $sdn_ns/${DANTE_PULL_SECRET_NAME}: mirrored into namespaces matching ${DANTE_REFLECT_AUTO_NAMESPACES}"
  fi
done
echo "DANTE_TENANT_API_SERVER=${server}"
`

// frrCRDPresentScript reports whether the tenant already has the
// FRRConfiguration CRD (i.e. frr-k8s was installed before).
const frrCRDPresentScript = `
set -u
` + kubectlFallback + `
tenant_kubeconfig=` + tenantKubeconfigExpr + `
if kubectl --kubeconfig "$tenant_kubeconfig" get crd frrconfigurations.frrk8s.metallb.io >/dev/null 2>&1; then
  echo "DANTE_FRR_CRD=present"
else
  echo "DANTE_FRR_CRD=absent"
fi
`
