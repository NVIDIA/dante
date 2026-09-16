// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// ValidateTenantRequest names what the tenant side must look like after
// the SDN install and the first worker join.
type ValidateTenantRequest struct {
	DHNamespace string
	// MinNodes is the number of Ready tenant nodes required (default 1).
	MinNodes int
	// WaitSeconds bounds how long the checks are retried before the result
	// is final (default 600: the SDN images are pulled after the join).
	WaitSeconds int
}

// ValidateTenant runs the tenant-cluster check suite through the extracted
// admin kubeconfig: every node Ready (at least MinNodes), every cluster-node
// BareMetalInstance RUNNING, the SDN workloads (multus, frr-k8s,
// ovn-kubernetes control plane and node, reflector) fully available, and
// the control plane's own addons (CoreDNS, konnectivity agent) running on
// the workers. Fails if any check fails.
func ValidateTenant(client nico.Client, req ValidateTenantRequest) error {
	if strings.TrimSpace(req.DHNamespace) == "" {
		req.DHNamespace = LaunchLayerDHNamespace
	}
	if req.MinNodes <= 0 {
		req.MinNodes = 1
	}
	if req.WaitSeconds <= 0 {
		req.WaitSeconds = 600
	}
	output, err := client.RunScriptCapture(validateTenantScript, map[string]string{
		"DANTE_DH_NAMESPACE":    req.DHNamespace,
		"DANTE_MIN_NODES":       fmt.Sprint(req.MinNodes),
		"DANTE_MULTUS_NS":       MultusNamespace,
		"DANTE_FRR_NS":          FRRK8sNamespace,
		"DANTE_OVN_NS":          OVNKubernetesNamespace,
		"DANTE_REFLECTOR_NS":    ReflectorNamespace,
		"DANTE_TENANT_API_PORT": "6443",
		"DANTE_WAIT_SECONDS":    fmt.Sprint(req.WaitSeconds),
	})
	if output != "" {
		fmt.Println(strings.TrimRight(output, "\n"))
	}
	if err != nil {
		return fmt.Errorf("vmaas.ValidateTenant: %w", err)
	}
	if strings.Contains(output, "FAIL:") {
		return fmt.Errorf("vmaas.ValidateTenant: one or more checks failed")
	}
	return nil
}

const validateTenantScript = `
set -u
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
fail=0
pass() { echo "PASS: $*"; }
failed() { echo "FAIL: $*"; fail=1; }
tenant_kubeconfig=` + tenantKubeconfigExpr + `
if [ ! -s "$tenant_kubeconfig" ]; then
  failed "tenant kubeconfig $tenant_kubeconfig missing (install-vmaas-tenant-sdn)"
  exit 1
fi
tk() { kubectl --kubeconfig "$tenant_kubeconfig" "$@"; }

run_checks() {
fail=0
ready="$(tk get nodes -o jsonpath='{range .items[*]}{.metadata.name}{" "}{range .status.conditions[?(@.type=="Ready")]}{.status}{end}{"\n"}{end}' 2>/dev/null)"
n_ready="$(printf '%s\n' "$ready" | awk '$2=="True"' | grep -c . || true)"
n_total="$(printf '%s\n' "$ready" | grep -c . || true)"
if [ "$n_ready" -ge "${DANTE_MIN_NODES}" ] && [ "$n_ready" -eq "$n_total" ]; then
  pass "tenant nodes Ready: $n_ready/$n_total ($(printf '%s\n' "$ready" | awk '{print $1}' | tr '\n' ' '))"
else
  failed "tenant nodes Ready: $n_ready/$n_total (need >= ${DANTE_MIN_NODES}, all Ready):"; printf '%s\n' "$ready"
fi

bmis="$(microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get baremetalinstances.launchlayer.nvidia.com -o jsonpath='{range .items[?(@.spec.is_cluster_node==true)]}{.metadata.name}{" "}{.status.phase}{" "}{.status.statusMessage}{"\n"}{end}' 2>/dev/null)"
if [ -z "$bmis" ]; then
  failed "no cluster-node BareMetalInstance in ${DANTE_DH_NAMESPACE}"
elif printf '%s\n' "$bmis" | grep . | awk '$2!="RUNNING"' | grep -q .; then
  failed "cluster-node BareMetalInstance not RUNNING:"; printf '%s\n' "$bmis"
else
  pass "cluster-node BareMetalInstances RUNNING: $(printf '%s\n' "$bmis" | awk '{print $1}' | tr '\n' ' ')"
fi

# workload <ns> <kind> <name>: fully available Deployment / DaemonSet.
workload() {
  ns="$1"; kind="$2"; name="$3"
  case "$kind" in
    deployment) want="$(tk -n "$ns" get deployment "$name" -o jsonpath='{.spec.replicas}' 2>/dev/null)"; have="$(tk -n "$ns" get deployment "$name" -o jsonpath='{.status.availableReplicas}' 2>/dev/null)" ;;
    daemonset)  want="$(tk -n "$ns" get daemonset "$name" -o jsonpath='{.status.desiredNumberScheduled}' 2>/dev/null)"; have="$(tk -n "$ns" get daemonset "$name" -o jsonpath='{.status.numberReady}' 2>/dev/null)" ;;
  esac
  if [ -n "$want" ] && [ "$want" != "0" ] && [ "${have:-0}" = "$want" ]; then
    pass "$ns/$kind/$name available $have/$want"
  else
    failed "$ns/$kind/$name available ${have:-0}/${want:-<missing>}"
    tk -n "$ns" get pods -o wide 2>/dev/null | grep -i "$name" || true
  fi
}
# Names as rendered by the pinned charts (multus 1.0.9, frr-k8s 0.0.25-1,
# ovn-kubernetes 1.5.14 no-DPU profile, reflector 10.0.22).
ds_named() { tk -n "$1" get daemonsets -o name 2>/dev/null | sed 's|^daemonset.apps/||' | grep -m1 -E "$2" || true; }
dep_named() { tk -n "$1" get deployments -o name 2>/dev/null | sed 's|^deployment.apps/||' | grep -m1 -E "$2" || true; }
check_named() { # <ns> <kind> <regex> <label>
  name="$(if [ "$2" = daemonset ]; then ds_named "$1" "$3"; else dep_named "$1" "$3"; fi)"
  if [ -n "$name" ]; then workload "$1" "$2" "$name"; else failed "$1: no $2 matching $3 ($4 not installed?)"; fi
}
check_named "${DANTE_MULTUS_NS}" daemonset '^(kube-)?multus' multus
check_named "${DANTE_FRR_NS}" daemonset '^frr-k8s' frr-k8s
check_named "${DANTE_OVN_NS}" deployment '^ovnkube-control-plane' ovn-kubernetes
check_named "${DANTE_OVN_NS}" daemonset '^ovnkube-(single-)?node' ovn-kubernetes
check_named "${DANTE_REFLECTOR_NS}" deployment 'reflector' reflector
check_named kube-system deployment '^coredns' "tenant control plane CoreDNS addon"
check_named kube-system daemonset '^konnectivity-agent' "tenant control plane konnectivity addon"

not_running="$(tk get pods -A --no-headers 2>/dev/null | awk '$4 !~ /Running|Completed|Succeeded/' || true)"
if [ -z "$not_running" ]; then
  pass "all tenant pods Running/Completed"
else
  failed "tenant pods not Running:"; printf '%s\n' "$not_running"
fi
}
# Workloads schedule only once the first worker joined and then pull their
# images, so give them WAIT_SECONDS to become available before judging;
# each round's results replace the previous one.
deadline=$(( $(date +%s) + DANTE_WAIT_SECONDS ))
while :; do
  out="$(run_checks 2>&1)"
  if ! printf '%s\n' "$out" | grep -q '^FAIL:' || [ "$(date +%s)" -ge "$deadline" ]; then
    printf '%s\n' "$out"
    break
  fi
  echo "$(date -u +%H:%M:%S) not yet: $(printf '%s\n' "$out" | grep -c '^FAIL:') check(s) failing, retrying in 20 s"
  sleep 20
done
printf '%s\n' "$out" | grep -q '^FAIL:' && exit 1
exit 0
`
