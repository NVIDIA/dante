#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
for command in docker go jq python3 packer helm curl ip iptables openssl rg flock sudo skopeo; do
  command -v "$command" >/dev/null || { echo "required DPF build command missing: $command; run install-nico-vm-prereqs" >&2; exit 1; }
done
[[ $(uname -s) == Linux && $(id -u) != 0 && -r /dev/kvm && -w /dev/kvm ]] || {
  echo 'DPF modeled hardware requires a non-root Linux runtime user with KVM access' >&2; exit 1;
}
sudo -n true || { echo 'DPF network and proxy setup requires passwordless sudo for this lab host' >&2; exit 1; }
docker info >/dev/null
test -x "$VM_BIN"
test -s "$DANTE_DPF_SCOUT"
test -x "$DANTE_DPF_NICO_SOURCE/pxe/mkosi/bin/mkosi"
python3 -c 'import yaml, tomllib'
systemctl --user is-active --quiet vm-daemon.service
"$VM_BIN" --state-dir "$VM_STATE_DIR" ps -q >/dev/null
# Check the selected client against the running daemon, including sg wrappers.
daemon_pid=$(systemctl --user show vm-daemon.service -p MainPID --value)
python3 - "$VM_BIN" "$daemon_pid" <<'PY'
import pathlib, sys
target = pathlib.Path(sys.argv[1]).resolve()
pending, seen = [sys.argv[2]], set()
while pending:
    pid = pending.pop()
    if pid in seen or not pid.isdecimal() or int(pid) <= 0:
        continue
    seen.add(pid)
    proc = pathlib.Path('/proc') / pid
    try:
        # setgid launchers may hide their executable link while exposing their
        # children. Keep traversing those children to find the actual daemon.
        pending.extend((proc / 'task' / pid / 'children').read_text().split())
        if (proc / 'exe').resolve() == target:
            break
    except (FileNotFoundError, PermissionError):
        continue
else:
    raise SystemExit('vm-daemon.service is not running the selected VM executable; rerun install-nico-vm-prereqs')
PY
"$VM_BIN" --state-dir "$VM_STATE_DIR" doctor
nodes=$("$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" get nodes -o json)
jq -e '.items | length == 1 and all(.[]; any(.status.conditions[]; .type == "Ready" and .status == "True"))' <<<"$nodes" >/dev/null || {
  echo 'the DPF reference adapter requires one Ready MicroK8s node on the VM host' >&2; exit 1;
}
node_ip=$(jq -er '.items[0].status.addresses[] | select(.type == "InternalIP") | .address' <<<"$nodes")
ip -j address show | jq -e --arg address "$node_ip" 'any(.[].addr_info[]; .local == $address)' >/dev/null || {
  echo 'MicroK8s and the modeled DPUs must run on the same host' >&2; exit 1;
}
# DPF charts use the Kubernetes role label in their required node affinity.
# MicroK8s identifies control-plane nodes with its own distribution label.
if ! jq -e '.items[0].metadata.labels | has("node-role.kubernetes.io/control-plane")' <<<"$nodes" >/dev/null; then
  jq -e '.items[0].metadata.labels | has("node.kubernetes.io/microk8s-controlplane")' <<<"$nodes" >/dev/null || {
    echo 'the selected node is not identified as a MicroK8s control plane' >&2; exit 1;
  }
  node_name=$(jq -er '.items[0].metadata.name' <<<"$nodes")
  "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" label node "$node_name" node-role.kubernetes.io/control-plane=
fi
printf '%s\n' "$node_ip" >"$DANTE_DPF_RUNTIME/kubernetes-api-address"
sudo -n python3 "$DANTE_DPF_SOURCE/dante/certificate_lock.py" "$DANTE_DPF_RUNTIME" prepare "$node_ip"
sudo -n python3 "$DANTE_DPF_SOURCE/dante/bootstrap_auth.py" "$DANTE_DPF_RUNTIME" prepare
curl --fail --silent --show-error --noproxy '*' "http://$DANTE_DPF_REGISTRY/v2/" >/dev/null
if ! "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" get crd network-attachment-definitions.k8s.cni.cncf.io >/dev/null 2>&1; then
  sudo -n /snap/bin/microk8s enable multus
fi
"$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" wait --for=condition=Established \
  crd/network-attachment-definitions.k8s.cni.cncf.io --timeout=120s
