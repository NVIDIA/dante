#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Check csc-host on the NVKE node image (csc_host_os: nvke): its image, node name, static management address with one
# netplan stanza, its root size, the Kubernetes data volume, kubelet's pod limit, its TPM and the NVKE agent. Fails on
# the first check that does not hold. Runs as the operator on the outer host; the health stage runs it.
#   check-dsx-nvke-csc-host.sh NODE_NAME
set -Eeuo pipefail
readonly guest=csc-host
readonly vm=${VM_BIN:-${DSX_SITE_OPERATOR_HOME:-$HOME}/vm}
readonly node_name=${1:?usage: check-dsx-nvke-csc-host.sh NODE_NAME}
readonly image=nvke/node-arm64

[[ $node_name =~ ^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$ ]] || { echo "invalid node name: $node_name" >&2; exit 1; }
# cscHostAutoImage replaced the image with the CSC OS (reimage-dsx-csc-host.sh). The checks of the image itself (its
# name, host name, netplan, TPM and NVKE agent) are the bring-up's; check what reimage-dsx-csc-host.sh adopt set up:
# vm shell, the management address, the grown root, the data volume and kubelet's pod limit.
reimaged=false
if "$vm" shell "$guest" -- test -e /var/lib/dsxos/.cidata-consumed </dev/null >/dev/null 2>&1; then
  reimaged=true
else
  actual=$("$vm" inspect "$guest" </dev/null | python3 -c 'import json,sys; print(json.load(sys.stdin).get("image", ""))')
  [[ $actual == "$image" || $actual == */"$image" ]] || { echo "$guest runs image '$actual', not $image" >&2; exit 1; }
fi

"$vm" shell "$guest" -- sudo bash -s "$node_name" "$reimaged" <<'GUEST'
set -Eeuo pipefail
node_name=$1 reimaged=$2
fail() { echo "csc-host: $*" >&2; exit 1; }
[[ $reimaged == true || $(hostname) == "$node_name" ]] || fail "host name is $(hostname), not $node_name"
# Once the CSC bootstrap has run, NKE has moved admin0 and its address onto an OVS bridge: check the address and the
# default route on any interface.
ip -4 -o address show | grep -q ' 10\.44\.0\.13/24 ' || fail "the management address 10.44.0.13/24 is missing"
if [[ $reimaged != true ]]; then
  [[ $(ip -4 route show default | grep -c 'via 10\.44\.0\.1 ') == 1 ]] ||
    fail "there is not exactly one default route through 10.44.0.1"
  # NKE moves admin0 onto its OVS bridge only when at most one netplan stanza describes it.
  stanzas=$(cat /etc/netplan/*.yaml 2>/dev/null | grep -c -E '^[[:space:]]+admin0:' || true)
  ((stanzas <= 1)) || fail "admin0 has $stanzas netplan stanzas"
fi
root_gib=$(($(df -B1 --output=size / | tail -1 | tr -d ' ') / 1024 / 1024 / 1024))
((root_gib >= 200)) || fail "the root file system is ${root_gib} GiB; the deploy grows it to about 250 GiB"
findmnt -n /var/lib/nvke-data >/dev/null || fail "the data volume is not mounted on /var/lib/nvke-data"
for dir in containerd kubelet etcd; do
  [[ $(findmnt -no SOURCE "/var/lib/$dir") == *"[/$dir]" ]] || fail "/var/lib/$dir is not on the data volume"
done
grep -q -- '--max-pods=220' /etc/systemd/system/kubelet.service.d/90-dsx-sim-max-pods.conf ||
  fail "kubelet's pod limit drop-in is missing"
[[ $reimaged == true ]] && exit 0
[[ -c /dev/tpmrm0 ]] || fail "no TPM resource manager (/dev/tpmrm0)"
dpkg-query -W -f '${db:Status-Status}' nvke-agent 2>/dev/null | grep -qx installed || fail "nvke-agent is not installed"
GUEST
if [[ $reimaged == true ]]; then
  echo "PASS $guest runs a reimaged CSC OS: vm shell, management address, root, data volume and pod limit" \
    "(image, host name, netplan, TPM and NVKE agent are the bring-up's checks)"
  exit 0
fi
echo "PASS $guest on $image as $node_name"
