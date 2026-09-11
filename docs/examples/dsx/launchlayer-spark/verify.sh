#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

# Read-only verification of the existing SP15 instance, not a provisioning script.
dir=$(cd "$(dirname "$0")" && pwd)
vm=/home/sp15/nico/vm/bin/vm
state=/home/sp15/nico/vm/state
key=${TENANT_SSH_KEY:-/home/sp15/ll-source-20260910/secrets/baremetalnode-ssh-key}
ll_instance=3672f927-b437-4536-a798-c7275e964f48
nico_instance=72ad5c15-2673-41db-8160-501ce7d91d6e
request=01a08eae-5d84-7303-8273-0eefab747931

compute_ip=$(microk8s kubectl -n launchlayer-csc get service compute-api -o jsonpath='{.spec.clusterIP}')
curl -fsS "http://$compute_ip:8080/v1/instances/$ll_instance" |
  jq -e --arg request "$request" '.status == "RUNNING" and .request_id == $request and .ip_addresses == ["7.243.100.1"]' >/dev/null
curl -fsS "http://$compute_ip:8080/v1/requests?org_id=ncx" |
  jq -e --arg request "$request" 'any(.requests[]; .request_id == $request and .status == "COMPLETED")' >/dev/null
microk8s kubectl -n launchlayer-dh get baremetalinstance "$ll_instance" -o json |
  jq -e --arg nico "$nico_instance" '.status.phase == "RUNNING" and .status.host_id == $nico and any(.status.conditions[]; .type == "SSHReachable" and .status == "True")' >/dev/null
"$vm" --state-dir "$state" inspect nico-local-host-3 |
  jq -e '.arch == "aarch64" and .image == "nico-local/blank-host" and .config_drive_path == null and .state == "running"' >/dev/null
echo 'PASS: LL request completed; instance running; Nico host mapping and detached config drive verified'

ssh -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes \
  -o ConnectTimeout=10 -o "UserKnownHostsFile=$dir/tenant-known-hosts" -i "$key" \
  -o "ProxyCommand=$vm --state-dir $state shell nico-local-dpu-3 -- sudo ip vrf exec vpc_61226 nc %h %p" \
  rocky@7.243.100.1 bash -s -- "$nico_instance" <<'GUEST'
set -euo pipefail
. /etc/os-release
[[ "$ID" == rocky && "$VERSION_ID" == 10.2 ]]
[[ $(uname -m) == aarch64 ]]
[[ $(findmnt -n -o SOURCE /) == /dev/vda3 ]]
[[ $(curl -fsS --max-time 10 http://169.254.169.254/latest/meta-data/instance-id) == "$1" ]]
sudo test -f /var/lib/cloud/instance/boot-finished
sudo grep -F 'Read from http://169.254.169.254/latest/meta-data/phone_home (200,' /var/log/cloud-init.log
sudo grep -F 'SUCCESS: config-phone_home ran successfully' /var/log/cloud-init.log
printf 'PASS: SSH, Rocky %s, ARM64, disk root, metadata identity, and real phone-home\n' "$VERSION_ID"
GUEST
