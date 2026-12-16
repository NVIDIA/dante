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
wait_for_dpu_daemonset() {
  selector=$1
  description=$2
  for _attempt in {1..300}; do
    daemonset_json=$(dpu_kube get daemonsets -n "$namespace" -l "$selector" \
      -o json 2>/dev/null) || {
      sleep 1
      continue
    }
    daemonset=$(printf '%s' "$daemonset_json" | jq -r '
      [.items[] | select(.metadata.deletionTimestamp == null)] as $eligible |
      ([$eligible[] | select((.status.desiredNumberScheduled // 0) > 0)][0]
        // $eligible[0]).metadata.name // empty
    ')
    if [[ -n "$daemonset" ]]; then
      printf '%s\n' "$daemonset"
      return 0
    fi
    sleep 1
  done
  echo "timed out waiting for $description" >&2
  return 1
}

configure_virtual_network_attachments() {
  # The example-owned CNI adapts modeled SFs at the hardware boundary. Keep
  # DPF's rendered network definitions unchanged, including their dpdk type.
  for attachment in mybrhbn mybrsfc mybrsfc-dhcp mybrsfc-fmds; do
    for _attempt in {1..300}; do
      if attachment_json=$(dpu_kube get \
          "network-attachment-definition/$attachment" -n "$namespace" \
          -o json 2>/dev/null); then
        break
      fi
      sleep 1
    done
    [[ -n "${attachment_json:-}" ]] || {
      echo "timed out waiting for DPF network attachment $attachment" >&2
      return 1
    }
    printf '%s' "$attachment_json" | jq -e '
      .spec.config | fromjson | .type == "ovs" or any(.plugins[]?; .type == "ovs")
    ' >/dev/null || {
      echo "network attachment $attachment has no OVS plugin" >&2
      return 1
    }
    unset attachment_json
  done
}

configure_virtual_host_interface() {
  for _attempt in {1..300}; do
    host_interfaces=$(host_kube get dpuserviceinterfaces -n "$namespace" -o json) || return
    target_interfaces=$(dpu_kube get serviceinterfacesets -n "$namespace" -o json) || return
    if jq -e -f "$example_dir/dpu/native-host-interfaces.jq" <<<"$host_interfaces" >/dev/null &&
      jq -e -f "$example_dir/dpu/native-host-interfaces.jq" <<<"$target_interfaces" >/dev/null; then
      return 0
    fi
    sleep 1
  done
  echo "timed out waiting for NICo's typed PF/VF intercept interfaces" >&2
  echo '  hint: configure vmaas_config.bridging in the site TOML; do not patch generated interfaces' >&2
  return 1
}

wait_for_hbn_hardware() {
  # NICo/DPF/Argo own the entire render, including the source-owned lab chart.
  # Never repair a Pod or DaemonSet after creation (including in upstream tests).
  local daemonsets daemonset_json daemonset
  daemonset_json=
  for _attempt in {1..300}; do
    daemonsets=$(dpu_kube get daemonsets -l app.kubernetes.io/name=hbn \
      -n "$namespace" -o json) || {
      sleep 1
      continue
    }
    daemonset_json=$(jq -c -f "$example_dir/dpu/native-hbn-daemonset.jq" <<<"$daemonsets")
    [[ -z "$daemonset_json" ]] || break
    sleep 1
  done
  [[ -n "$daemonset_json" ]] || {
    echo "timed out waiting for the dual-uplink HBN chart render" >&2
    return 1
  }
  daemonset=$(jq -er '.metadata.name' <<<"$daemonset_json")
  dpu_kube rollout status "daemonset/$daemonset" -n "$namespace" \
    --timeout="${wait_seconds}s" >/dev/null
}

wait_for_virtual_hardware_consumers() {
  local component daemonset document
  # The charts put name=... on Pods, not on the DaemonSets themselves.
  for component in sriov-device-plugin sfc-controller; do
    daemonset=$(wait_for_dpu_daemonset "app.kubernetes.io/name=$component" "$component")
    document=$(dpu_kube get "daemonset/$daemonset" -n "$namespace" -o json)
    if ! jq -e '.spec.template.spec |
        any(.volumes[]; .name == "nico-host-sys" and .hostPath.path == "/sys") and
        any(.containers[].volumeMounts[]; .name == "nico-host-sys" and
          .mountPath == "/sys" and .readOnly == true and .mountPropagation == "HostToContainer")
      ' <<<"$document" >/dev/null; then
      echo "$component is missing its chart-owned modeled sysfs mount" >&2
      echo "  hint: select src/dpu-hardware-chart through DPFOperatorConfig; do not patch the DaemonSet" >&2
      return 1
    fi
    dpu_kube rollout status "daemonset/$daemonset" -n "$namespace" --timeout="${wait_seconds}s" >/dev/null
  done
}

wait_for_object_name() {
  resource=$1
  jq_filter=$2
  description=$3
  for _attempt in {1..900}; do
    if ! objects=$(host_kube get "$resource" -n "$namespace" -o json 2>/dev/null); then
      echo "warning: could not list $resource while waiting for $description" >&2
      sleep 1
      continue
    fi
    object_name=$(printf '%s' "$objects" | jq -r "[$jq_filter][0] // empty")
    if [[ -n "$object_name" ]]; then
      printf '%s\n' "$object_name"
      return 0
    fi
    sleep 1
  done
  echo "timed out waiting for $description" >&2
  return 1
}

dpf_enrollment_query() {
  local deadline=$1 kubectl=$2 now budget
  shift 2
  now=$(date +%s) || return 1
  budget=$((deadline - now))
  (( budget > 0 )) || return 124
  (( budget <= 30 )) || budget=30
  # Bound the complete vm/SSH call as well as the Kubernetes request. Allow
  # at most one additional second to terminate an unresponsive client.
  VM_BIN="$VM_BIN" timeout --kill-after=1s "${budget}s" "$kubectl" \
    --request-timeout="${budget}s" "$@"
}

wait_for_dpu_node() {
  local dpu=$1 wait_seconds=${NICO_LOCAL_DPF_ENROLL_WAIT_SECONDS:-3600}
  local started deadline now next_report remaining delay dpu_json node_name
  local phase previous_phase= message
  [[ $wait_seconds =~ ^[1-9][0-9]*$ ]] || {
    echo 'NICO_LOCAL_DPF_ENROLL_WAIT_SECONDS must be positive decimal seconds' >&2
    return 1
  }
  started=$(date +%s) || return 1
  deadline=$((started + wait_seconds))
  next_report=$started
  printf 'Waiting for DPF tenant node %s (deadline %ss)\n' "$dpu" "$wait_seconds"
  while :; do
    now=$(date +%s) || return 1
    (( now < deadline )) || break
    phase=unavailable
    if dpu_json=$(dpf_enrollment_query "$deadline" "$host_kubectl" \
        get "dpu/$dpu" -n "$namespace" -o json); then
      phase=$(jq -r '.status.phase // "Unknown"' <<<"$dpu_json") || return 1
      if [[ $phase == Error ]]; then
        message=$(jq -r '
          [.status.conditions[]? | select(.status == "False") | .message]
          | map(select(length > 0)) | first // "DPF entered the Error phase"
        ' <<<"$dpu_json") || return 1
        echo "DPF failed while waiting for tenant node $dpu: $message" >&2
        return 1
      fi
    else
      printf 'warning: could not read DPF phase for %s; retrying within deadline\n' "$dpu" >&2
    fi
    now=$(date +%s) || return 1
    (( now < deadline )) || break
    if [[ $phase != "$previous_phase" ]] || (( now >= next_report )); then
      printf 'Waiting for %s: phase=%s elapsed=%ss remaining=%ss\n' \
        "$dpu" "$phase" "$((now - started))" "$((deadline - now))"
      previous_phase=$phase
      next_report=$((now + 30))
    fi
    if [[ $phase != unavailable ]]; then
      if node_name=$(dpf_enrollment_query "$deadline" "$dpu_kubectl" \
          get "node/$dpu" --ignore-not-found -o name); then
        now=$(date +%s) || return 1
        if [[ $node_name == "node/$dpu" ]] && (( now < deadline )); then
          return 0
        fi
      else
        printf 'warning: could not query tenant node %s; retrying within deadline\n' "$dpu" >&2
      fi
    fi
    now=$(date +%s) || return 1
    remaining=$((deadline - now))
    (( remaining > 0 )) || break
    delay=5
    (( delay <= remaining )) || delay=$remaining
    sleep "$delay" || return 1
  done
  echo "timed out after ${wait_seconds}s waiting for DPF to create tenant node $dpu" >&2
  return 1
}
verify_dpu_agent_networking() {
  daemonset=$(wait_for_dpu_daemonset \
    app.kubernetes.io/name=nico-dpu-agent 'NICo DPU agent DaemonSet')
  daemonset_json=$(dpu_kube get "daemonset/$daemonset" -n "$namespace" -o json)
  native_nvue_env=$(printf '%s' "$daemonset_json" |
    jq -ce -f "$example_dir/dpu/native-agent-env.jq")
  native_hbn_service=$(printf '%s' "$native_nvue_env" | jq -er \
    '.[] | select(.name == "NVUE_HTTPS_ADDRESS") | .value | split(".")[0]')
  native_service_json=
  for _attempt in {1..300}; do
    native_service_json=$(dpu_kube get "service/$native_hbn_service" \
      -n "$namespace" --ignore-not-found -o json) || return
    [[ -z "$native_service_json" ]] || break
    sleep 1
  done
  [[ -n "$native_service_json" ]] || {
    echo "timed out waiting for native HBN Service $namespace/$native_hbn_service" >&2
    return 1
  }
  printf '%s' "$native_service_json" | jq -e -f "$example_dir/dpu/native-hbn-service.jq" >/dev/null || {
    echo 'Native NVUE Service must route each DPU agent to its node-local HBN pod.' >&2
    echo "  service: $namespace/$native_hbn_service" >&2
    echo '  hint: Restore the generated HBN Service with internalTrafficPolicy: Local before redirecting the agent.' >&2
    return 1
  }
  jq -e --argjson expected "$native_nvue_env" '
    [.spec.template.spec.containers[] | select(.name == "nico-dpu-agent") |
      .env[] | select(.name | startswith("NVUE_")) | {value:null,valueFrom:null} + .] |
    sort_by(.name) == ($expected | sort_by(.name))
  ' <<<"$daemonset_json" >/dev/null || {
    echo 'NICo DPU agent must retain its chart-owned native NVUE environment' >&2
    return 1
  }
}
