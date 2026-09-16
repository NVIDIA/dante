#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
MACHINE_COUNT=${NICO_LOCAL_MACHINE_COUNT:-$(cat "$STATE_DIR/dante-phases/machine-count" 2>/dev/null || printf '3')}
FORCE_INJECT=${NICO_LOCAL_FORCE_INJECT:-$(cat "$STATE_DIR/dante-phases/force-inject-count" 2>/dev/null || printf '0')}
VM_MANIFEST=${NICO_LOCAL_VM_MANIFEST:-$STATE_DIR/dante-phases/vm.yaml}
[ -s "$VM_MANIFEST" ] || VM_MANIFEST=$example_dir/vm.yaml
KUBECTL_BIN=${KUBECTL_BIN:-/snap/microk8s/current/kubectl}
KUBECONFIG=${KUBECONFIG:-$HOME/.kube/config}
export NICO_LOCAL_BMC_IMAGE=${NICO_LOCAL_BMC_IMAGE:-10.0.2.2:5000/nico/bmc-mock:nico-local}

kube() {
  # MicroK8s 1.35 can accept watch-list requests without returning initial events.
  KUBE_FEATURE_WatchListClient=false "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" "$@"
}

systemctl --user is-active --quiet vm-daemon.service || {
  echo "vm user runtime daemon is not active" >&2
  exit 1
}

for network in bmc-admin fabric; do
  "$VM_BIN" --state-dir "$STATE_DIR" network inspect --format json "$network" |
    jq -e '.desired_state == "visible" and .runtime == "present"' >/dev/null
done
number=1
while [ "$number" -le "$MACHINE_COUNT" ]; do
  "$VM_BIN" --state-dir "$STATE_DIR" network inspect --format json "host-link-$number" |
    jq -e '.desired_state == "visible" and .runtime == "present"' >/dev/null
  number=$((number + 1))
done

stack_ps=$("$VM_BIN" --state-dir "$STATE_DIR" stack -f "$VM_MANIFEST" ps)
running_count=$(printf '%s\n' "$stack_ps" | awk 'NR > 1 && $1 ~ /^nico-local-/ && $2 == "running" && $3 != "nico-local/blank-host" { count++ } END { print count + 0 }')
# blank-host machines (arm64 hosts beyond FORCE_INJECT) are one-shot PXE
# guests that intentionally stay stopped until their own first-boot install
# runs later -- derive how many exist from the stack itself so this stays
# correct regardless of host architecture, rather than not counting them.
blank_host_count=$(printf '%s\n' "$stack_ps" | awk 'NR > 1 && $1 ~ /^nico-local-/ && $3 == "nico-local/blank-host" { count++ } END { print count + 0 }')
expected_vm_count=$((4 * MACHINE_COUNT - blank_host_count))
[ "$running_count" -eq "$expected_vm_count" ] || {
  echo "NICo local stack has $running_count running VMs, expected $expected_vm_count" >&2
  printf '%s\n' "$stack_ps" >&2
  exit 1
}

for deployment in nico-pxe nico-dhcp nico-bmc-proxy nico-api; do
  kube rollout status deployment/"$deployment" -n nico-system --timeout=2m >/dev/null
done
kube rollout status deployment/nico-local-dhcp-relay -n nico-system --timeout=2m >/dev/null

kube get deployment nico-api -n nico-system -o json |
  jq -e '
    any(.spec.template.spec.containers[];
      .name == "nico-api" and
      .readinessProbe.tcpSocket.port == "grpc")
  ' >/dev/null || {
  echo "nico-api is missing the DANTE gRPC readiness probe" >&2
  exit 1
}

[ "$(kube get configmap nico-pxe-env-config -n nico-system -o jsonpath='{.data.CARBIDE_STATIC_PXE_URL}')" = \
  "http://192.168.49.202:8080" ] || {
  echo "nico-pxe CARBIDE_STATIC_PXE_URL is not the direct .202 address" >&2
  exit 1
}

site_config=$(kube get configmap nico-api-site-config-files -n nico-system \
  -o jsonpath='{.data.nico-api-site-config\.toml}')
printf '%s\n' "$site_config" | grep -Eq '^tpm_required[[:space:]]*=[[:space:]]*false$' || {
  echo "NICo site config must set tpm_required = false for the TPM-less local host VMs" >&2
  exit 1
}
printf '%s\n' "$site_config" | awk '
  /^\[networks\.admin\][[:space:]]*$/ { in_admin=1; next }
  /^\[/ { in_admin=0 }
  in_admin && /^type[[:space:]]*=[[:space:]]*"admin"[[:space:]]*(#.*)?$/ { type_ok=1 }
  in_admin && /^prefix[[:space:]]*=[[:space:]]*"192\.168\.49\.0\/24"[[:space:]]*(#.*)?$/ { prefix_ok=1 }
  in_admin && /^gateway[[:space:]]*=[[:space:]]*"192\.168\.49\.1"[[:space:]]*(#.*)?$/ { gateway_ok=1 }
  END { exit !(type_ok && prefix_ok && gateway_ok) }
' || {
  echo "NICo networks.admin must be the 192.168.49.0/24 VM discovery network" >&2
  exit 1
}
printf '%s\n' "$site_config" | grep -Eq '^prefix[[:space:]]*=[[:space:]]*"192\.168\.50\.0/24"([[:space:]]*#.*)?$' || {
  echo "NICo site config is missing the 192.168.50.0/24 VM BMC discovery network" >&2
  exit 1
}
printf '%s\n' "$site_config" | grep -Eq '^override_target_port[[:space:]]*=[[:space:]]*8443([[:space:]]*#.*)?$' || {
  echo "NICo Site Explorer must target the nico-local Redfish port 8443" >&2
  exit 1
}
printf '%s\n' "$site_config" | awk '
  /^\[site_explorer\][[:space:]]*$/ { in_site_explorer=1; next }
  /^\[/ { in_site_explorer=0 }
  in_site_explorer && /^create_machines[[:space:]]*=[[:space:]]*false([[:space:]]*#.*)?$/ { create_machines_disabled=1 }
  END { exit !create_machines_disabled }
' || {
  echo "NICo Site Explorer machine creation must remain disabled until direct DPU-agent registration finishes" >&2
  exit 1
}

check_attachment() {
  deployment=$1
  interface=$2
  address=$3
  pod=$(kube get pods -n nico-system -l "app.kubernetes.io/name=$deployment" -o jsonpath='{.items[0].metadata.name}')
  kube get pod "$pod" -n nico-system -o jsonpath='{.metadata.annotations.k8s\.v1\.cni\.cncf\.io/network-status}' |
    jq -e --arg interface "$interface" --arg address "$address" \
      'any(.[]; .interface == $interface and any(.ips[]?; . == $address))' >/dev/null
  printf '%s\n' "$pod"
}

dhcp_pod=$(check_attachment nico-dhcp bmcadmin 192.168.49.200)
check_attachment nico-dhcp bmcadmin 192.168.50.200 >/dev/null
proxy_pod=$(check_attachment nico-bmc-proxy bmcadmin 192.168.49.210)
check_attachment nico-bmc-proxy bmcadmin 192.168.50.210 >/dev/null
pxe_pod=$(check_attachment nico-pxe bmcadmin 192.168.49.202)
api_pod=$(check_attachment nico-api fabric 10.120.0.176)
check_attachment nico-api bmcadmin 192.168.50.176 >/dev/null
check_attachment nico-api bmcadmin 192.168.49.176 >/dev/null
relay_pod=$(check_attachment nico-local-dhcp-relay bmcadmin 192.168.50.1)
check_attachment nico-local-dhcp-relay bmcadmin 192.168.49.1 >/dev/null

# Only directly injected DPUs have a booted guest at this phase. The remaining
# DPUs stay blank until exercise-nico-machine-flow re-arms them for NICo PXE.
network_ready_count=$FORCE_INJECT
network_deadline=$(( $(date +%s) + 300 ))
while :; do
  pending=
  number=1
  while [ "$number" -le "$network_ready_count" ]; do
    dpu="nico-local-dpu-$number"
    if ! timeout --signal=TERM --kill-after=2s 20s \
      "$VM_BIN" --state-dir "$STATE_DIR" shell "$dpu" -- sh -ec '
        ip -4 -o address show dev admin0 | grep -F "inet 192.168.49." >/dev/null
        curl -fsS --connect-timeout 5 http://192.168.49.1:5000/v2/ >/dev/null
      ' >/dev/null 2>&1; then
      pending="$pending $dpu"
    fi
    number=$((number + 1))
  done
  [ -n "$pending" ] || break
  [ "$(date +%s)" -lt "$network_deadline" ] || {
    echo "timed out waiting for NICo admin DHCP and registry relay readiness:$pending" >&2
    exit 1
  }
  sleep 5
done

deadline=$(( $(date +%s) + 3600 ))
while :; do
  pending=
  number=1
  while [ "$number" -le "$MACHINE_COUNT" ]; do
    for role in host dpu; do
      bmc="nico-local-$role-bmc-$number"
      if ! timeout --signal=TERM --kill-after=2s 20s \
        "$VM_BIN" --state-dir "$STATE_DIR" shell "$bmc" -- sh -ec '
          test -f /run/vm-nico-bmc-ready
          systemctl is-active --quiet vm-nico-bmc.service
          timeout 2 bash -c "</dev/tcp/127.0.0.1/8443"
        ' >/dev/null 2>&1; then
        pending="$pending $bmc"
      fi
    done
    number=$((number + 1))
  done
  [ -n "$pending" ] || break
  [ "$(date +%s)" -lt "$deadline" ] || {
    echo "timed out waiting for NICo BMC Redfish readiness:$pending" >&2
    exit 1
  }
  sleep 5
done

if [ "$FORCE_INJECT" -gt 0 ]; then
  agent_deadline=$(( $(date +%s) + 1200 ))
  while :; do
    pending=
    number=1
    while [ "$number" -le "$FORCE_INJECT" ]; do
      dpu="nico-local-dpu-$number"
      if ! timeout --signal=TERM --kill-after=2s 20s \
        "$VM_BIN" --state-dir "$STATE_DIR" shell "$dpu" -- sh -ec '
          test -f /run/nico-hardware-shim-ready
          systemctl is-active --quiet nico-hardware-shim.service
          systemctl is-active --quiet vm-nico-dpu-scout.service
          systemctl is-active --quiet vm-nico-dhcp-server.service
          systemctl is-active --quiet vm-nico-dpu-agent.service
          test -f /var/lib/vm-nico-scout/completed
          test -s /var/lib/hbn/var/support/forge-dhcp/conf/dhcp.yaml
          test -s /var/lib/hbn/var/support/forge-dhcp/conf/host.yaml
          sudo -n openssl verify -CAfile /opt/forge/forge_root.pem /opt/forge/machine_cert.pem >/dev/null
          machine_id=$(sudo -n openssl x509 \
            -in /opt/forge/machine_cert.pem \
            -noout -ext subjectAltName |
            sed -n "s|.*URI:spiffe://[^/]*/[^/]*/machine/\([a-z0-9]*\).*|\1|p")
          test -n "$machine_id"
        ' >/dev/null 2>&1; then
        pending="$pending $dpu"
      fi
      number=$((number + 1))
    done
    [ -n "$pending" ] || break
    [ "$(date +%s)" -lt "$agent_deadline" ] || {
      echo "timed out waiting for directly injected DPU-agent registration:$pending" >&2
      exit 1
    }
    sleep 10
  done
fi

for artifact in ipxe.efi qcow-imager.efi nico-local-dpu-imager.efi scout.efi scout.squashfs nico-local-dpu.qcow2; do
  kube exec -n nico-system "$pxe_pod" -- test -s "/forge-boot-artifacts/blobs/internal/aarch64/$artifact"
done

# Host discovery, the DPU image install, and agent enrollment for groups
# N+1..M are intentionally checked after Expected Machines are registered.
: "$dhcp_pod"
: "$proxy_pod"
: "$api_pod"
: "$relay_pod"
echo "$expected_vm_count VMs, $((2 * MACHINE_COUNT)) BMCs, $((MACHINE_COUNT + 2)) exports, exact Multus addresses, and fake-DPU PXE artifacts are healthy; $FORCE_INJECT machine groups use direct injection"
