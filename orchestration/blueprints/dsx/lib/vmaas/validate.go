// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// ValidateBootstrapRequest names what the host-side VMaaS bootstrap must
// have produced.
type ValidateBootstrapRequest struct {
	KamajiNamespace  string
	TenantNamespace  string
	TenantName       string
	TargetNamespaces []string
	TargetSecretName string
}

// ValidateBootstrap runs the post-bootstrap check suite: Kamaji operator
// available, TenantControlPlane Ready with an endpoint, admin kubeconfig
// present in the tenant namespace and mirrored into every target
// namespace, tenant API /readyz answering through the mirrored kubeconfig,
// and the node count reported (zero is fine before the first worker is
// provisioned through compute-api). Fails if any check fails.
func ValidateBootstrap(client nico.Client, req ValidateBootstrapRequest) error {
	def := func(v *string, d string) {
		if strings.TrimSpace(*v) == "" {
			*v = d
		}
	}
	def(&req.KamajiNamespace, KamajiNamespace)
	def(&req.TenantNamespace, DefaultTenantNamespace)
	def(&req.TenantName, DefaultTenantName)
	def(&req.TargetSecretName, MirroredKubeconfigSecret)
	if len(req.TargetNamespaces) == 0 {
		req.TargetNamespaces = []string{LaunchLayerDHNamespace}
	}
	output, err := client.RunScriptCapture(validateBootstrapScript, map[string]string{
		"DANTE_KAMAJI_NAMESPACE":  req.KamajiNamespace,
		"DANTE_TENANT_NAMESPACE":  req.TenantNamespace,
		"DANTE_TENANT_NAME":       req.TenantName,
		"DANTE_SOURCE_SECRET":     KubeconfigSecretName(req.TenantName),
		"DANTE_TARGET_NAMESPACES": strings.Join(req.TargetNamespaces, " "),
		"DANTE_TARGET_SECRET":     req.TargetSecretName,
	})
	if output != "" {
		fmt.Println(strings.TrimRight(output, "\n"))
	}
	if err != nil {
		return fmt.Errorf("vmaas.ValidateBootstrap: %w", err)
	}
	if strings.Contains(output, "FAIL:") {
		return fmt.Errorf("vmaas.ValidateBootstrap: one or more checks failed")
	}
	return nil
}

const validateBootstrapScript = `
set -u
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
fail=0
pass() { echo "PASS: $*"; }
failed() { echo "FAIL: $*"; fail=1; }
k="microk8s kubectl"

if $k -n "${DANTE_KAMAJI_NAMESPACE}" get deployment kamaji -o jsonpath='{.status.availableReplicas}' 2>/dev/null | grep -qE '^[1-9]'; then
  pass "kamaji operator available in ${DANTE_KAMAJI_NAMESPACE}"
else
  failed "kamaji operator not available in ${DANTE_KAMAJI_NAMESPACE}"
fi

status="$($k -n "${DANTE_TENANT_NAMESPACE}" get tenantcontrolplane "${DANTE_TENANT_NAME}" -o jsonpath='{.status.kubernetesResources.version.status}' 2>/dev/null)"
endpoint="$($k -n "${DANTE_TENANT_NAMESPACE}" get tenantcontrolplane "${DANTE_TENANT_NAME}" -o jsonpath='{.status.controlPlaneEndpoint}' 2>/dev/null)"
if [ "$status" = "Ready" ] && [ -n "$endpoint" ]; then
  pass "TenantControlPlane ${DANTE_TENANT_NAMESPACE}/${DANTE_TENANT_NAME} Ready at $endpoint"
else
  failed "TenantControlPlane ${DANTE_TENANT_NAMESPACE}/${DANTE_TENANT_NAME} status=${status:-<none>} endpoint=${endpoint:-<none>}"
fi

if [ -n "$endpoint" ] && [ "$(curl -sk -m 5 "https://${endpoint}/healthz" 2>/dev/null)" = "ok" ]; then
  pass "tenant API https://${endpoint}/healthz answers ok"
else
  failed "tenant API https://${endpoint:-<none>}/healthz does not answer ok"
fi

if $k -n "${DANTE_TENANT_NAMESPACE}" get secret "${DANTE_SOURCE_SECRET}" >/dev/null 2>&1; then
  pass "admin kubeconfig secret ${DANTE_TENANT_NAMESPACE}/${DANTE_SOURCE_SECRET} exists"
else
  failed "admin kubeconfig secret ${DANTE_TENANT_NAMESPACE}/${DANTE_SOURCE_SECRET} missing"
fi

src_conf="$($k -n "${DANTE_TENANT_NAMESPACE}" get secret "${DANTE_SOURCE_SECRET}" -o jsonpath='{.data.admin\.conf}' 2>/dev/null)"
for ns in ${DANTE_TARGET_NAMESPACES}; do
  dst_conf="$($k -n "$ns" get secret "${DANTE_TARGET_SECRET}" -o jsonpath='{.data.admin\.conf}' 2>/dev/null)"
  if [ -n "$dst_conf" ] && [ "$dst_conf" = "$src_conf" ]; then
    pass "kubeconfig mirrored into $ns/${DANTE_TARGET_SECRET} (matches source)"
  elif [ -n "$dst_conf" ]; then
    failed "kubeconfig in $ns/${DANTE_TARGET_SECRET} is stale (differs from source)"
  else
    failed "kubeconfig not mirrored into $ns/${DANTE_TARGET_SECRET}"
  fi
done

if [ -n "$src_conf" ]; then
  tmp="$(mktemp)"; trap 'rm -f "$tmp"' EXIT
  printf '%s' "$src_conf" | base64 -d > "$tmp"
  if [ "$(kubectl --kubeconfig "$tmp" get --raw /readyz 2>/dev/null)" = "ok" ]; then
    pass "tenant API /readyz ok through the admin kubeconfig"
  else
    failed "tenant API /readyz not ok through the admin kubeconfig"
  fi
  nodes="$(kubectl --kubeconfig "$tmp" get nodes --no-headers 2>/dev/null | wc -l | tr -d ' ')"
  echo "INFO: tenant cluster has ${nodes} node(s) (workers join through compute-api cluster-node provisioning)"
fi

exit $fail
`
