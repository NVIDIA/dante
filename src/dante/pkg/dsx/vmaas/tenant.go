// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	imagetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// TenantResourcesRequest configures the tenant bootstrap namespace and its
// NGC pull secret (dsx-sbom bootstrap chart: namespace.yaml plus the
// VaultStaticSecret that materializes the vmaas-dev dockerconfigjson).
type TenantResourcesRequest struct {
	Namespace      string
	PullSecretName string
	// NGCAPIKey is the fcypcg1knhby/vmaas-dev org key. When empty the
	// secret must already exist in the namespace (a real site materializes
	// it from Vault); the task then only verifies it.
	NGCAPIKey string
}

// ApplyTenantResources creates the tenant namespace and the NGC pull
// secret idempotently.
func ApplyTenantResources(client nico.Client, req TenantResourcesRequest) error {
	if strings.TrimSpace(req.Namespace) == "" {
		req.Namespace = DefaultTenantNamespace
	}
	if strings.TrimSpace(req.PullSecretName) == "" {
		req.PullSecretName = PullSecretName
	}
	return client.RunScript(tenantResourcesScript, map[string]string{
		"DANTE_TENANT_NAMESPACE":        req.Namespace,
		"DANTE_PULL_SECRET_NAME":        req.PullSecretName,
		"DANTE_NGC_LAUNCHLAYER_API_KEY": req.NGCAPIKey,
	})
}

const tenantResourcesScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
ns="${DANTE_TENANT_NAMESPACE}"
secret="${DANTE_PULL_SECRET_NAME}"
microk8s kubectl create namespace "$ns" --dry-run=client -o yaml | microk8s kubectl apply -f - >/dev/null
microk8s kubectl label namespace "$ns" app.kubernetes.io/managed-by=dante --overwrite >/dev/null
if [ -n "${DANTE_NGC_LAUNCHLAYER_API_KEY}" ]; then
  # Same shape as the bootstrap chart's VaultStaticSecret transformation:
  # nvcr.io, username $oauthtoken, password = NGC API key.
  microk8s kubectl -n "$ns" create secret docker-registry "$secret" \
    --docker-server=nvcr.io --docker-username='$oauthtoken' \
    --docker-password="${DANTE_NGC_LAUNCHLAYER_API_KEY}" \
    --dry-run=client -o yaml | microk8s kubectl apply -f - >/dev/null
fi
if ! microk8s kubectl -n "$ns" get secret "$secret" >/dev/null 2>&1; then
  echo "POSTCONDITION FAILED: pull secret $ns/$secret does not exist and no NGC API key was provided" >&2
  exit 1
fi
echo "tenant resources: namespace $ns and pull secret $secret present"
`

// TenantControlPlaneRequest describes the Kamaji TenantControlPlane.
type TenantControlPlaneRequest struct {
	Images    imagetypes.TenantImages
	Namespace string
	Name      string
	DataStore string
	// TenantAPIIP pins the LoadBalancer address (MetalLB
	// loadBalancerIPs annotation + networkProfile.address + cert SAN), like
	// ytl-dev2-dh1's dedicated /32 pool. Empty lets MetalLB assign one.
	TenantAPIIP         string
	KubernetesVersion   string
	Replicas            int
	ServiceCIDR         string
	PodCIDR             string
	KonnectivityVersion string
	TimeoutSeconds      int
}

func (r TenantControlPlaneRequest) withDefaults() TenantControlPlaneRequest {
	def := func(v *string, d string) {
		if strings.TrimSpace(*v) == "" {
			*v = d
		}
	}
	def(&r.Namespace, DefaultTenantNamespace)
	def(&r.Name, DefaultTenantName)
	def(&r.DataStore, KamajiDataStore)
	def(&r.KubernetesVersion, DefaultKubernetesVersion)
	def(&r.ServiceCIDR, DefaultServiceCIDR)
	def(&r.PodCIDR, DefaultPodCIDR)
	def(&r.KonnectivityVersion, DefaultKonnectivityVersion)
	if r.Replicas <= 0 {
		r.Replicas = 1
	}
	if r.TimeoutSeconds <= 0 {
		r.TimeoutSeconds = 900
	}
	return r
}

// TenantControlPlaneResult reports where the tenant API ended up.
type TenantControlPlaneResult struct {
	Endpoint         string
	KubeconfigSecret string
}

// tenantControlPlaneManifest renders assets/manifests/tenant-control-plane.yaml.
func tenantControlPlaneManifest(r TenantControlPlaneRequest) (string, error) {
	r = r.withDefaults()
	// certSANs is a YAML list: an inline empty list when the address is
	// dynamic, or a block item at the template's indentation when pinned.
	annotation, address, certSANs := "{}", "", "[]"
	if ip := strings.TrimSpace(r.TenantAPIIP); ip != "" {
		if net.ParseIP(ip) == nil {
			return "", fmt.Errorf("vmaas: tenant API IP %q is not an IP address", ip)
		}
		annotation = `metallb.universe.tf/loadBalancerIPs: "` + ip + `"`
		address = "address: " + ip
		certSANs = "- " + ip
	}
	out, err := render(tenantControlPlaneTemplate, map[string]string{
		"DANTE_TENANT_NAME":             r.Name,
		"DANTE_TENANT_NAMESPACE":        r.Namespace,
		"DANTE_KAMAJI_DATASTORE":        r.DataStore,
		"DANTE_TENANT_REPLICAS":         strconv.Itoa(r.Replicas),
		"DANTE_LOADBALANCER_ANNOTATION": annotation,
		"DANTE_KUBERNETES_VERSION":      r.KubernetesVersion,
		"DANTE_NETWORK_ADDRESS":         address,
		"DANTE_SERVICE_CIDR":            r.ServiceCIDR,
		"DANTE_POD_CIDR":                r.PodCIDR,
		"DANTE_KONNECTIVITY_VERSION":    r.KonnectivityVersion,
		"DANTE_CERT_SANS":               certSANs,
	})
	if err != nil {
		return "", err
	}
	return tenantImageManifest(out, r)
}

// CreateTenantControlPlane applies the TenantControlPlane and waits until
// Kamaji reports it Ready, the admin kubeconfig Secret exists, and the
// tenant API answers /healthz at its LoadBalancer endpoint. Idempotent --
// `kubectl apply`.
func CreateTenantControlPlane(client nico.Client, req TenantControlPlaneRequest) (TenantControlPlaneResult, error) {
	req = req.withDefaults()
	if supported := kamajiKubernetesVersion(client); supported != "" && semverLess(supported, req.KubernetesVersion) {
		return TenantControlPlaneResult{}, fmt.Errorf("PRECONDITION: the installed Kamaji controller supports tenants up to Kubernetes %s (its admission webhook rejects anything newer), but the tenant is configured for %s; upgrade Kamaji to a %s build (deploy-kamaji installs %s:%s) before creating the tenant control plane",
			supported, req.KubernetesVersion, req.KubernetesVersion, KamajiImageRepo, KamajiImageTag)
	}
	manifest, err := tenantControlPlaneManifest(req)
	if err != nil {
		return TenantControlPlaneResult{}, err
	}
	if err := prepareTenantImageCredentials(client, req, manifest); err != nil {
		return TenantControlPlaneResult{}, err
	}
	output, err := client.RunScriptCapture(tenantControlPlaneScript, map[string]string{
		"DANTE_TCP_MANIFEST":      manifest,
		"DANTE_TENANT_NAMESPACE":  req.Namespace,
		"DANTE_TENANT_NAME":       req.Name,
		"DANTE_TCP_TIMEOUT":       strconv.Itoa(req.TimeoutSeconds),
		"DANTE_KUBECONFIG_SECRET": KubeconfigSecretName(req.Name),
	})
	if err != nil {
		return TenantControlPlaneResult{}, fmt.Errorf("vmaas.CreateTenantControlPlane: %w\n%s", err, strings.TrimSpace(output))
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		// The secret name is planned; the dynamically assigned endpoint is
		// unknown until the recorded readiness probe actually runs.
		return TenantControlPlaneResult{KubeconfigSecret: KubeconfigSecretName(req.Name)}, nil
	}
	result := TenantControlPlaneResult{
		Endpoint:         markerValue(output, "DANTE_TCP_ENDPOINT"),
		KubeconfigSecret: markerValue(output, "DANTE_TCP_KUBECONFIG_SECRET"),
	}
	if result.Endpoint == "" || result.KubeconfigSecret == "" {
		return result, fmt.Errorf("vmaas.CreateTenantControlPlane: readiness markers missing from output:\n%s", output)
	}
	return result, nil
}

const tenantControlPlaneScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
ns="${DANTE_TENANT_NAMESPACE}"
name="${DANTE_TENANT_NAME}"
secret="${DANTE_KUBECONFIG_SECRET}"
deadline=$(( $(date +%s) + DANTE_TCP_TIMEOUT ))
printf '%s' "${DANTE_TCP_MANIFEST}" | microk8s kubectl apply -f -
echo "tenant control plane: waiting for $ns/$name to become Ready (timeout ${DANTE_TCP_TIMEOUT}s)"
endpoint=""
while :; do
  status="$(microk8s kubectl -n "$ns" get tenantcontrolplane "$name" -o jsonpath='{.status.kubernetesResources.version.status}' 2>/dev/null || true)"
  endpoint="$(microk8s kubectl -n "$ns" get tenantcontrolplane "$name" -o jsonpath='{.status.controlPlaneEndpoint}' 2>/dev/null || true)"
  if [ "$status" = "Ready" ] && [ -n "$endpoint" ] && microk8s kubectl -n "$ns" get secret "$secret" >/dev/null 2>&1; then
    break
  fi
  if [ "$(date +%s)" -ge "$deadline" ]; then
    echo "POSTCONDITION FAILED: TenantControlPlane $ns/$name status=${status:-<none>} endpoint=${endpoint:-<none>}" >&2
    microk8s kubectl -n "$ns" get tenantcontrolplane "$name" -o yaml 2>&1 | sed -n '/^status:/,$p' | head -60 >&2 || true
    microk8s kubectl -n "$ns" get pods,svc,pvc 2>&1 >&2 || true
    exit 1
  fi
  sleep 10
done
echo "tenant control plane: Ready at $endpoint; probing /healthz"
for attempt in $(seq 1 30); do
  if [ "$(curl -sk -m 5 "https://${endpoint}/healthz" 2>/dev/null)" = "ok" ]; then
    break
  fi
  [ "$attempt" -ne 30 ] || { echo "POSTCONDITION FAILED: https://${endpoint}/healthz never answered ok" >&2; exit 1; }
  sleep 5
done
microk8s kubectl -n "$ns" get tenantcontrolplane "$name"
echo "DANTE_TCP_ENDPOINT=${endpoint}"
echo "DANTE_TCP_KUBECONFIG_SECRET=${secret}"
`

// MirrorRequest copies the tenant admin kubeconfig where the DH
// launch-layer services (and other host-side consumers) mount it.
type MirrorRequest struct {
	SourceNamespace  string
	TenantName       string
	TargetNamespaces []string
	TargetSecretName string
}

// MirrorTenantKubeconfig copies Secret <tenant>-admin-kubeconfig from the
// tenant namespace into each target namespace as TargetSecretName,
// preserving every key (admin.conf carries the LoadBalancer endpoint,
// admin.svc the in-cluster Service endpoint). Replaces the Kyverno clone
// policies dsx-sbom uses for other consumers; nothing there copies it into
// the launch-layer namespace at all. Idempotent -- re-applies on change.
func MirrorTenantKubeconfig(client nico.Client, req MirrorRequest) error {
	if strings.TrimSpace(req.SourceNamespace) == "" {
		req.SourceNamespace = DefaultTenantNamespace
	}
	if strings.TrimSpace(req.TenantName) == "" {
		req.TenantName = DefaultTenantName
	}
	if strings.TrimSpace(req.TargetSecretName) == "" {
		req.TargetSecretName = MirroredKubeconfigSecret
	}
	if len(req.TargetNamespaces) == 0 {
		req.TargetNamespaces = []string{LaunchLayerDHNamespace}
	}
	return client.RunScript(mirrorKubeconfigScript, map[string]string{
		"DANTE_SOURCE_NAMESPACE":  req.SourceNamespace,
		"DANTE_SOURCE_SECRET":     KubeconfigSecretName(req.TenantName),
		"DANTE_TARGET_NAMESPACES": strings.Join(req.TargetNamespaces, " "),
		"DANTE_TARGET_SECRET":     req.TargetSecretName,
	})
}

const mirrorKubeconfigScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
src_ns="${DANTE_SOURCE_NAMESPACE}"
src="${DANTE_SOURCE_SECRET}"
target="${DANTE_TARGET_SECRET}"
if ! microk8s kubectl -n "$src_ns" get secret "$src" >/dev/null 2>&1; then
  echo "PRECONDITION FAILED: source secret $src_ns/$src does not exist (is the TenantControlPlane Ready?)" >&2
  exit 1
fi
data="$(microk8s kubectl -n "$src_ns" get secret "$src" -o json | python3 -c 'import json,sys; print(json.dumps(json.load(sys.stdin)["data"]))')"
for ns in ${DANTE_TARGET_NAMESPACES}; do
  microk8s kubectl create namespace "$ns" --dry-run=client -o yaml | microk8s kubectl apply -f - >/dev/null
  printf '%s' "$data" | python3 -c '
import json, sys
data = json.load(sys.stdin)
secret = {
  "apiVersion": "v1", "kind": "Secret", "type": "Opaque",
  "metadata": {
    "name": sys.argv[1], "namespace": sys.argv[2],
    "labels": {"app.kubernetes.io/managed-by": "dante"},
    "annotations": {"dante.nvidia.com/mirrored-from": sys.argv[3]},
  },
  "data": data,
}
print(json.dumps(secret))
' "$target" "$ns" "$src_ns/$src" | microk8s kubectl apply -f - >/dev/null
  echo "mirrored $src_ns/$src -> $ns/$target ($(printf '%s' "$data" | python3 -c 'import json,sys; print(",".join(sorted(json.load(sys.stdin))))'))"
done
`

// markerValue returns the value of a KEY=value line in script output.
func markerValue(output, key string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, key+"=") {
			return strings.TrimSpace(strings.TrimPrefix(line, key+"="))
		}
	}
	return ""
}

// kamajiKubernetesVersion reads the Kubernetes version the installed Kamaji
// controller supports from its image tag (ghcr.io/nvidia/kamaji:v1.34.0-25.9.3
// -> v1.34.0). Kamaji's admission webhook refuses a TenantControlPlane whose
// version is newer than the controller's. The tenant version itself is not
// lowered to match: the tenant KubeVirt/OVN stack and the NKE worker distro
// (kubeadm 1.36) need the configured version, so a too-old Kamaji is a
// precondition failure. Returns "" when the controller cannot be inspected.
func kamajiKubernetesVersion(client nico.Client) string {
	if dante_exec.DefaultExecMode == "dry-run" {
		// Nothing to inspect on a planned deployment; keep the dry-run action
		// log to the applied manifest only.
		return ""
	}
	output, err := client.RunScriptCapture(`
microk8s kubectl -n "${DANTE_KAMAJI_NAMESPACE}" get deployment kamaji -o jsonpath='{.spec.template.spec.containers[0].image}' 2>/dev/null || true
`, map[string]string{"DANTE_KAMAJI_NAMESPACE": KamajiNamespace})
	if err != nil {
		return ""
	}
	return kubernetesVersionFromKamajiImage(output)
}

var kamajiImageVersion = regexp.MustCompile(`:(v[0-9]+\.[0-9]+\.[0-9]+)`)

func kubernetesVersionFromKamajiImage(image string) string {
	if m := kamajiImageVersion.FindStringSubmatch(strings.TrimSpace(image)); m != nil {
		return m[1]
	}
	return ""
}

// semverLess reports whether a < b for "vMAJOR.MINOR.PATCH" strings; false
// when either does not parse, so an unparsable version never blocks.
func semverLess(a, b string) bool {
	pa, pb := semverParts(a), semverParts(b)
	if pa == nil || pb == nil {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return false
}

func semverParts(v string) []int {
	fields := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	if len(fields) != 3 {
		return nil
	}
	parts := make([]int, 3)
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			return nil
		}
		parts[i] = n
	}
	return parts
}
