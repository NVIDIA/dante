#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
for command in jq python3 curl ip iptables openssl rg flock sudo; do
  command -v "$command" >/dev/null || { echo "required DPF runtime command missing: $command; run install-nico-vm-prereqs" >&2; exit 1; }
done
[[ $(uname -s) == Linux && $(id -u) != 0 && -r /dev/kvm && -w /dev/kvm ]] || {
  echo 'DPF modeled hardware requires a non-root Linux runtime user with KVM access' >&2; exit 1;
}
sudo -n true || { echo 'DPF network and proxy setup requires passwordless sudo for this lab host' >&2; exit 1; }
test -x "$VM_BIN"
test -s "$DANTE_DPF_SCOUT"
# Ubuntu 22.04 ships Python 3.10, which has no tomllib; python3-tomli provides
# the same parser. install-nico-vm-prereqs installs both modules.
python3 - <<'PY' || { echo 'DPF preparation requires PyYAML and tomllib (Python 3.11+) or tomli (python3-tomli); run install-nico-vm-prereqs' >&2; exit 1; }
import yaml
try:
    import tomllib
except ModuleNotFoundError:  # Python 3.10 (Ubuntu 22.04): python3-tomli
    import tomli as tomllib
PY
# Native ARM hosts retain the upstream EL2-capable firmware selection. Check
# absolute firmware inputs before image builds or any cluster changes.
python3 - "$DANTE_DPF_SOURCE/examples/nico-local-dpf/vm.yaml" <<'PY'
import pathlib
import sys
import yaml

stack = yaml.safe_load(pathlib.Path(sys.argv[1]).read_text())
for name, vm in stack["vms"].items():
    firmware = pathlib.Path(vm["firmware"])
    # The adapter builds this shared firmware link later.
    if firmware.name == "host-firmware.fd":
        continue
    if not firmware.is_file():
        raise SystemExit(f"missing firmware for {name}: {firmware}; install the upstream native ARM firmware prerequisites before retrying")
PY
# install-nico-vm-prereqs owns runtime installation, host policy and daemon setup;
# preparation validates that runtime without changing its executable or policy.
systemctl --user is-active --quiet vm-daemon.service
"$VM_BIN" --state-dir "$VM_STATE_DIR" ps -q >/dev/null
"$VM_BIN" --state-dir "$VM_STATE_DIR" doctor
nodes=$("$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" get nodes -o json)
jq -e '.items | length == 1 and all(.[]; any(.status.conditions[]; .type == "Ready" and .status == "True"))' <<<"$nodes" >/dev/null || {
  echo 'DPF deployment requires one Ready MicroK8s node on the VM host' >&2; exit 1;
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
# Enabling the authenticator restarts the API server. deploy-nico defers that
# restart while the cluster prerequisites install beside this preparation.
bootstrap_auth=prepare
[[ ${DANTE_DPF_DEFER_API_RESTART:-} != 1 ]] || bootstrap_auth=prepare-deferred
sudo -n python3 "$DANTE_DPF_SOURCE/dante/bootstrap_auth.py" "$DANTE_DPF_RUNTIME" "$bootstrap_auth"
curl --fail --silent --show-error --noproxy '*' "http://$DANTE_DPF_REGISTRY/v2/" >/dev/null
if ! "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" get crd network-attachment-definitions.k8s.cni.cncf.io >/dev/null 2>&1; then
  sudo -n /snap/bin/microk8s enable multus
fi
"$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" wait --for=condition=Established \
  crd/network-attachment-definitions.k8s.cni.cncf.io --timeout=120s
