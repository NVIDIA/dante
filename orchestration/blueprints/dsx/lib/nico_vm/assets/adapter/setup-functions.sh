# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Functions used by this DANTE lifecycle phase.
example_dir=$DANTE_DPF_SOURCE/examples/nico-local-dpf
namespace=${NICO_LOCAL_DPF_NAMESPACE:-dpf-operator-system}
cluster=${NICO_LOCAL_DPF_CLUSTER:-carbide-dpf-cluster}
wait_seconds=${NICO_LOCAL_DPF_WAIT_SECONDS:-2700}
[[ $wait_seconds =~ ^[1-9][0-9]*$ ]] || {
  echo 'NICO_LOCAL_DPF_WAIT_SECONDS must be positive decimal seconds' >&2
  exit 1
}
host_kubectl=$example_dir/guest-kubectl.sh
dpu_kubectl=$example_dir/guest-dpu-kubectl.sh
host_kube() {
  VM_BIN="$VM_BIN" "$host_kubectl" "$@"
}
dpu_kube() {
  VM_BIN="$VM_BIN" "$dpu_kubectl" "$@"
}
verify_runtime_cluster_artifacts() {
  expected_vip=192.168.50.232
  stale_vip=192.168.49.232

  cluster_json=$(host_kube get "dpucluster/$cluster" -n "$namespace" -o json)
  [[ $(printf '%s' "$cluster_json" | jq -r \
    '.spec.clusterEndpoint.keepalived.vip') == "$expected_vip" ]] || {
    echo "DPUCluster was not created from the runtime topology" >&2
    return 1
  }

  kubeadm_config=$(host_kube get configmap "$cluster-kubeadmconfig" \
    -n "$namespace" -o json)
  printf '%s' "$kubeadm_config" | jq -er --arg vip "$expected_vip" \
    '.data | tostring | contains($vip)' >/dev/null || {
    echo "tenant kubeadm configuration does not use the runtime DPU cluster VIP" >&2
    return 1
  }
  if printf '%s' "$kubeadm_config" | jq -er --arg vip "$stale_vip" \
      '.data | tostring | contains($vip)' >/dev/null; then
    echo "tenant kubeadm configuration retained the image-time DPU cluster VIP" >&2
    return 1
  fi

  tenant_deployment=$(host_kube get deployment "$cluster" \
    -n "$namespace" -o json)
  printf '%s' "$tenant_deployment" | jq -e --arg expected \
    "--advertise-address=$expected_vip" \
    'any(.spec.template.spec.containers[]?.args[]?; . == $expected)' \
    >/dev/null || {
    echo "tenant API deployment does not advertise the runtime DPU cluster VIP" >&2
    return 1
  }

  keepalived=$(host_kube get daemonset "$cluster-keepalived" \
    -n "$namespace" -o json)
  printf '%s' "$keepalived" | jq -e --arg vip "$expected_vip" \
    'any(.spec.template.spec.initContainers[]?.env[]?;
      .name == "VIRTUAL_IP" and .value == $vip)' >/dev/null || {
    echo "DPF keepalived does not use the runtime DPU cluster VIP" >&2
    return 1
  }

  admin_kubeconfig=$(host_kube get secret "$cluster-admin-kubeconfig" \
    -n "$namespace" -o json)
  if ! printf '%s' "$admin_kubeconfig" | jq -e --arg endpoint \
      "https://$expected_vip:" \
      'any(.data[]; (@base64d | contains($endpoint)))' >/dev/null; then
    echo "tenant admin kubeconfig does not use the runtime DPU cluster VIP" >&2
    return 1
  fi
}

wait_for_application_idle() {
  application=$1
  for _attempt in {1..360}; do
    if application_json=$(host_kube get application "$application" \
        -n "$namespace" -o json 2>/dev/null) &&
      printf '%s' "$application_json" | jq -e '.operation == null' >/dev/null; then
      return 0
    fi
    sleep 1
  done
  echo "timed out waiting for Argo CD application $application to become idle" >&2
  return 1
}

ensure_multus_crd() {
  crd=network-attachment-definitions.k8s.cni.cncf.io
  application=$cluster-multus
  if dpu_kube get "crd/$crd" >/dev/null 2>&1; then
    return 0
  fi

  for _attempt in {1..300}; do
    if host_kube get "application/$application" -n "$namespace" \
        >/dev/null 2>&1; then
      break
    fi
    sleep 1
  done
  host_kube get "application/$application" -n "$namespace" >/dev/null 2>&1 || {
    echo "timed out waiting for DPF Multus application $application" >&2
    return 1
  }

  # Argo CD can exhaust the application's automatic retries while dry-running
  # the NetworkAttachmentDefinition before discovering the CRD rendered by the
  # same upstream chart. Ask Argo CD to sync that chart-owned CRD first, then
  # request the ordinary full sync. No tenant manifest is applied by the host.
  wait_for_application_idle "$application"
  host_kube patch "application/$application" -n "$namespace" --type=merge -p \
    '{"operation":{"sync":{"syncOptions":["ServerSideApply=true"],"resources":[{"group":"apiextensions.k8s.io","kind":"CustomResourceDefinition","name":"network-attachment-definitions.k8s.cni.cncf.io"}]}}}' \
    >/dev/null
  dpu_kube wait --for=condition=Established "crd/$crd" --timeout=5m >/dev/null

  wait_for_application_idle "$application"
  host_kube patch "application/$application" -n "$namespace" --type=merge \
    -p '{"operation":{"sync":{"prune":true}}}' >/dev/null
  host_kube wait --for=jsonpath='{.status.sync.status}'=Synced \
    "application/$application" -n "$namespace" --timeout=5m >/dev/null
  host_kube wait --for=jsonpath='{.status.health.status}'=Healthy \
    "application/$application" -n "$namespace" --timeout=5m >/dev/null
}

configure_flannel_interface() {
  service_json=
  for _attempt in {1..300}; do
    if service_json=$(host_kube get dpuservice/flannel -n "$namespace" -o json 2>/dev/null); then
      break
    fi
    sleep 1
  done
  [[ -n "$service_json" ]] || {
    echo "timed out waiting for DPF Flannel DPUService" >&2
    return 1
  }

  # Configure the chart owner. DPF restores Argo selfHeal, so patching the
  # generated DaemonSet loses this setting and selects QEMU's NAT interface.
  flannel_args=$(printf '%s' "$service_json" | jq -cer '
    (.spec.helmChart.values.flannel.flannel.args // ["--ip-masq","--kube-subnet-mgr"])
    | map(select(. != "--iface=oob_net0")) + ["--iface=oob_net0"]
  ')
  patch=$(jq -cn --argjson args "$flannel_args" \
    '{spec:{helmChart:{values:{flannel:{flannel:{args:$args}}}}}}')
  host_kube patch dpuservice/flannel -n "$namespace" \
    --type=merge -p "$patch" >/dev/null
}
