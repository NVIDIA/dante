// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	"strconv"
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
	// ExpectVirtualization adds the install-vmaas-tenant-virtualization
	// checks: cpu and gpu workers, KubeVirt and CDI Deployed, longhorn
	// default class, gpu-operator (unless SkipGPUOperator), and the DH
	// allocator pool seeing healthy gpu VM capacity.
	ExpectVirtualization bool
	SkipGPUOperator      bool
	// SkipKyverno skips the Kyverno and pull-secret-policy checks (mirror
	// install-vmaas-tenant-virtualization's skip_kyverno).
	SkipKyverno bool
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
		"DANTE_DH_NAMESPACE":        req.DHNamespace,
		"DANTE_MIN_NODES":           fmt.Sprint(req.MinNodes),
		"DANTE_MULTUS_NS":           MultusNamespace,
		"DANTE_FRR_NS":              FRRK8sNamespace,
		"DANTE_OVN_NS":              OVNKubernetesNamespace,
		"DANTE_REFLECTOR_NS":        ReflectorNamespace,
		"DANTE_TENANT_API_PORT":     "6443",
		"DANTE_WAIT_SECONDS":        fmt.Sprint(req.WaitSeconds),
		"DANTE_EXPECT_VIRT":         strconv.FormatBool(req.ExpectVirtualization),
		"DANTE_EXPECT_GPU_OPERATOR": strconv.FormatBool(!req.SkipGPUOperator),
		"DANTE_KUBEVIRT_NS":         KubeVirtNamespace,
		"DANTE_CDI_NS":              CDINamespace,
		"DANTE_LONGHORN_NS":         LonghornNamespace,
		"DANTE_GPU_OPERATOR_NS":     GPUOperatorNamespace,
		"DANTE_KYVERNO_NS":          KyvernoNamespace,
		"DANTE_KYVERNO_POLICY":      VMLauncherPullSecretPolicy,
		"DANTE_PULL_SECRET_NAME":    PullSecretName,
		"DANTE_EXPECT_KYVERNO":      strconv.FormatBool(!req.SkipKyverno),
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

# Worker roles: KubeVirt/CDI/gpu-operator control components pin to
# nodeType=cpu, VM capacity is nodeType=gpu (shard-allocation's live vm source).
if [ "${DANTE_EXPECT_VIRT}" = "true" ]; then
  types="$(tk get nodes -o jsonpath='{range .items[*]}{.metadata.labels.nodeType}{" "}{end}' 2>/dev/null)"
  case " $types" in *" cpu "*) pass "a nodeType=cpu tenant worker exists" ;; *) failed "no nodeType=cpu tenant worker (labels: ${types:-<none>})" ;; esac
  case " $types" in *" gpu "*) pass "a nodeType=gpu tenant worker exists" ;; *) failed "no nodeType=gpu tenant worker (labels: ${types:-<none>})" ;; esac
  for kind_ns_name in "kubevirt ${DANTE_KUBEVIRT_NS} kubevirt" "cdi ${DANTE_CDI_NS} cdi"; do
    set -- $kind_ns_name
    phase="$(tk -n "$2" get "$1" "$3" -o jsonpath='{.status.phase}' 2>/dev/null)"
    if [ "$phase" = "Deployed" ]; then pass "$1 $2/$3 phase Deployed"; else failed "$1 $2/$3 phase ${phase:-<missing>}"; fi
  done
  sched="$(tk get nodes -l nodeType=gpu -o jsonpath='{range .items[*]}{.metadata.name}={.metadata.labels.kubevirt\.io/schedulable}{" "}{end}' 2>/dev/null)"
  case "$sched" in *"=true"*) pass "virt-handler marks the gpu worker kubevirt.io/schedulable ($sched)" ;; *) failed "gpu worker not kubevirt.io/schedulable=true ($sched)" ;; esac
  check_named "${DANTE_LONGHORN_NS}" daemonset '^longhorn-manager' longhorn
  check_named "${DANTE_LONGHORN_NS}" deployment '^longhorn-driver-deployer' longhorn
  sc="$(tk get storageclass -o jsonpath='{range .items[?(@.metadata.annotations.storageclass\.kubernetes\.io/is-default-class=="true")]}{.metadata.name}{end}' 2>/dev/null)"
  if [ "$sc" = "longhorn" ]; then pass "longhorn is the default StorageClass"; else failed "default StorageClass is ${sc:-<none>}, expected longhorn"; fi
  if [ "${DANTE_EXPECT_GPU_OPERATOR}" = "true" ]; then
    check_named "${DANTE_GPU_OPERATOR_NS}" deployment '^gpu-operator' gpu-operator
  fi
  # Image-pull chain for VPC namespaces (dsx-sbom MR 554): reflector mirrors
  # the pull secret into every VPC namespace and Kyverno's policy attaches it
  # to the namespace's default ServiceAccount.
  if [ "${DANTE_EXPECT_KYVERNO}" = "true" ]; then
    check_named "${DANTE_KYVERNO_NS}" deployment '^kyverno-admission-controller' kyverno
    check_named "${DANTE_KYVERNO_NS}" deployment '^kyverno-background-controller' kyverno
    ready="$(tk get clusterpolicy "${DANTE_KYVERNO_POLICY}" -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}' 2>/dev/null)"
    if [ "$ready" = "True" ]; then pass "clusterpolicy ${DANTE_KYVERNO_POLICY} Ready"; else failed "clusterpolicy ${DANTE_KYVERNO_POLICY} Ready=${ready:-<missing>}"; fi
  fi
  vpc_namespaces="$(tk get namespaces -l k8s.ovn.org/primary-user-defined-network -o jsonpath='{range .items[*]}{.metadata.name}{" "}{end}' 2>/dev/null)"
  if [ -z "$vpc_namespaces" ]; then
    pass "no VPC namespaces yet (nothing to check for the pull-secret chain)"
  else
    for vpc_ns in $vpc_namespaces; do
      if tk -n "$vpc_ns" get secret "${DANTE_PULL_SECRET_NAME}" >/dev/null 2>&1; then pass "VPC namespace $vpc_ns has pull secret ${DANTE_PULL_SECRET_NAME}"; else failed "VPC namespace $vpc_ns lacks pull secret ${DANTE_PULL_SECRET_NAME} (reflector source in the launchlayer namespace?)"; fi
      if [ "${DANTE_EXPECT_KYVERNO}" = "true" ]; then
        sa_secrets="$(tk -n "$vpc_ns" get serviceaccount default -o jsonpath='{.imagePullSecrets[*].name}' 2>/dev/null)"
        case " $sa_secrets " in *" ${DANTE_PULL_SECRET_NAME} "*) pass "VPC namespace $vpc_ns default ServiceAccount lists ${DANTE_PULL_SECRET_NAME}" ;; *) failed "VPC namespace $vpc_ns default ServiceAccount imagePullSecrets=[${sa_secrets:-}] lacks ${DANTE_PULL_SECRET_NAME} (kyverno policy)" ;; esac
      fi
    done
  fi
  # shard-allocation lists VM candidates live on every hold (tenant Nodes with
  # the nodeType label: Ready, not cordoned, no NoExecute taint,
  # kubevirt.io/schedulable=true); the gpu worker must pass that rule.
  live="$(tk get nodes -l nodeType=gpu -o json 2>/dev/null | python3 -c '
import json, sys
nodes = json.load(sys.stdin)["items"]
ok = [n["metadata"]["name"] for n in nodes
      if n["metadata"]["labels"].get("kubevirt.io/schedulable") == "true"
      and not n["spec"].get("unschedulable")
      and not any(t.get("effect") == "NoExecute" for t in n["spec"].get("taints") or [])
      and any(c["type"] == "Ready" and c["status"] == "True" for c in n["status"].get("conditions") or [])]
print(len(ok), " ".join(ok))' 2>/dev/null || echo 0)"
  if [ "${live%% *}" -ge 1 ] 2>/dev/null; then
    pass "gpu worker is a live VM placement candidate (Ready, uncordoned, kubevirt.io/schedulable=true): ${live#* }"
  else
    failed "no tenant gpu node passes shard-allocation's live VM candidate rule (Ready, uncordoned, no NoExecute taint, kubevirt.io/schedulable=true)"
  fi
fi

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
