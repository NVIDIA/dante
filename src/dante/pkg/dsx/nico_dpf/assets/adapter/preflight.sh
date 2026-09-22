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
: "${NICO_LOCAL_MFT_ARM64_DEB:?Configure dpf.mft_arm64_package_path}"
test -s "$NICO_LOCAL_MFT_ARM64_DEB"
case "$(uname -m)" in
  x86_64) : "${NICO_LOCAL_MFT_HOST_DEB:?Configure dpf.mft_host_package_path}"; test -s "$NICO_LOCAL_MFT_HOST_DEB" ;;
esac
# The native mlx5 frontend must match the vendored runtime's device ABI.
# Development mode authorizes the workspace executable without replacing PATH vm.
# install-nico-vm-prereqs owns apt dependencies and the HashiCorp repository.
sudo -n "$VM_BIN" host setup --apply --development --native-devices --skip-deps --user-id "$(id -u)"
test -s "$DANTE_DPF_SCOUT"
test -x "$DANTE_DPF_NICO_SOURCE/pxe/mkosi/bin/mkosi"
python3 -c 'import yaml, tomllib'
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
sudo -n python3 "$DANTE_DPF_SOURCE/dante/bootstrap_auth.py" "$DANTE_DPF_RUNTIME" prepare
curl --fail --silent --show-error --noproxy '*' "http://$DANTE_DPF_REGISTRY/v2/" >/dev/null
if ! "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" get crd network-attachment-definitions.k8s.cni.cncf.io >/dev/null 2>&1; then
  sudo -n /snap/bin/microk8s enable multus
fi
"$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" wait --for=condition=Established \
  crd/network-attachment-definitions.k8s.cni.cncf.io --timeout=120s
