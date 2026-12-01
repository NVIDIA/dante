#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
runtime=$DANTE_DPF_RUNTIME
example=$DANTE_DPF_SOURCE/examples/nico-local-dpf
adapter=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
kube() { "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" "$@"; }
# The keepalived pod owns the OOB VIP until prerequisites have been removed.
# Do not withdraw its interface while the DPU control plane is still active.
if kube get namespace dpf-operator-system --ignore-not-found -o name | rg -q .; then
  echo 'remove the DANTE-managed DPF prerequisites before destroying the modeled DPU networks' >&2
  exit 1
fi
if [[ -f $runtime/units ]]; then
  while IFS= read -r unit; do
    [[ $unit == "$DANTE_DPF_UNIT_PREFIX-"*.service ]] || { echo 'invalid owned DPF unit' >&2; exit 1; }
    if sudo -n systemctl is-active --quiet "$unit"; then sudo -n systemctl stop "$unit"; fi
  done < <(sort -u "$runtime/units")
fi
python3 "$adapter/k8s_state.py" "$runtime" restore
# Wait for replacement pods before removing the old Multus host interfaces.
for entry in nico-system:nico-api nico-system:nico-pxe nico-system:nico-dhcp nico-system:nico-bmc-proxy nico-rest:nico-rest-api; do
  namespace=${entry%%:*}
  deployment=${entry#*:}
  if kube get namespace "$namespace" --ignore-not-found -o name | rg -q . && \
     kube get deployment "$deployment" -n "$namespace" --ignore-not-found -o name | rg -q .; then
    kube rollout status "deployment/$deployment" -n "$namespace" --timeout=5m
  fi
done
for attempt in {1..120}; do
  attached=$(kube get pods -A -o json | jq '[.items[] | select(.metadata.annotations["k8s.v1.cni.cncf.io/networks"] // "" | test("vm-(bmc-admin|admin|oob|fabric)"))] | length')
  [[ $attached == 0 ]] && break
  sleep 1
done
[[ $attached == 0 ]] || { echo 'pods still reference the DPF VM network attachments; retaining bridges' >&2; exit 1; }
if sudo -n iptables -w -t nat -S "$DANTE_DPF_REDFISH_CHAIN" >/dev/null 2>&1; then
  if sudo -n iptables -w -t nat -C PREROUTING -s "$DANTE_DPF_POD_CIDR" -p tcp --dport 443 -j "$DANTE_DPF_REDFISH_CHAIN" 2>/dev/null; then
    sudo -n iptables -w -t nat -D PREROUTING -s "$DANTE_DPF_POD_CIDR" -p tcp --dport 443 -j "$DANTE_DPF_REDFISH_CHAIN"
  fi
  sudo -n iptables -w -t nat -F "$DANTE_DPF_REDFISH_CHAIN"
  sudo -n iptables -w -t nat -X "$DANTE_DPF_REDFISH_CHAIN"
fi
# The VM runtime rejects per-machine removal of stack-owned guests. Remove
# the prepared stack before withdrawing its externally owned network exports.
# VM operations use the SSH user's daemon and XDG runtime, never a root daemon.
if [[ -f $runtime/stack-owned ]]; then
  # Guests belong to the invoking user's daemon and XDG runtime. Elevating
  # this client loses that runtime and prevents discovery of running guests.
  "$VM_BIN" --state-dir "$VM_STATE_DIR" stack down --force -f "$example/vm.yaml"
fi
bash "$adapter/networks.sh" destroy
sudo -n python3 "$adapter/bootstrap_auth.py" "$runtime" destroy
sudo -n python3 "$adapter/certificate_lock.py" "$runtime" destroy
touch "$runtime/destroyed"
