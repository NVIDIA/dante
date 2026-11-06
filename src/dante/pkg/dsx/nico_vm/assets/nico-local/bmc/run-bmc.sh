#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

. /etc/vm/nico-local-defaults
. /etc/vm/environment
: "${BMC_MAC:?BMC_MAC is required}"
: "${BMC_MACHINE_ROLE:?BMC_MACHINE_ROLE is required}"
: "${BMC_INSTANCE_INDEX:?BMC_INSTANCE_INDEX is required}"
: "${NICO_BMC_IMAGE:?NICO_BMC_IMAGE is required}"
: "${BMC_HARDWARE_PROFILE:?BMC_HARDWARE_PROFILE is required}"
: "${BMC_DPU_BMC_FIRMWARE:?BMC_DPU_BMC_FIRMWARE is required}"
: "${BMC_DPU_UEFI_FIRMWARE:?BMC_DPU_UEFI_FIRMWARE is required}"
: "${BMC_DPU_CEC_FIRMWARE:?BMC_DPU_CEC_FIRMWARE is required}"
: "${BMC_DPU_NIC_FIRMWARE:?BMC_DPU_NIC_FIRMWARE is required}"

BMC_PORT=${BMC_PORT:-8443}
BMC_DPU_COUNT=${BMC_DPU_COUNT:-1}
BMC_DPU_INDEX=${BMC_DPU_INDEX:-0}

case "$NICO_BMC_IMAGE" in *[!A-Za-z0-9._:/@-]*|'') echo "invalid NICO_BMC_IMAGE" >&2; exit 2 ;; esac
case "$BMC_HARDWARE_PROFILE" in *[!A-Za-z0-9_-]*|'') echo "invalid BMC_HARDWARE_PROFILE" >&2; exit 2 ;; esac
case "$BMC_MACHINE_ROLE" in host|dpu) ;; *) echo "invalid BMC_MACHINE_ROLE" >&2; exit 2 ;; esac
for numeric in "$BMC_INSTANCE_INDEX" "$BMC_DPU_COUNT" "$BMC_DPU_INDEX" "$BMC_PORT"; do
  case "$numeric" in *[!0-9]*|'') echo "invalid numeric BMC configuration" >&2; exit 2 ;; esac
done
for firmware in \
  "$BMC_DPU_BMC_FIRMWARE" \
  "$BMC_DPU_UEFI_FIRMWARE" \
  "$BMC_DPU_CEC_FIRMWARE" \
  "$BMC_DPU_NIC_FIRMWARE"; do
  case "$firmware" in
    *[!A-Za-z0-9_./,:=@-]*|'') echo "invalid DPU firmware configuration" >&2; exit 2 ;;
  esac
done

container_name=nico-bmc
ready_file=/run/vm-nico-bmc-ready
logs_pid=

cleanup() {
  rm -f "$ready_file"
  if [ -n "$logs_pid" ]; then
    kill "$logs_pid" 2>/dev/null || true
    wait "$logs_pid" 2>/dev/null || true
  fi
}
trap cleanup EXIT

interface_for_mac() {
  wanted=$(printf '%s' "$1" | tr 'A-F' 'a-f')
  for address_file in /sys/class/net/*/address; do
    [ "$(cat "$address_file")" = "$wanted" ] || continue
    basename "$(dirname "$address_file")"
    return 0
  done
  return 1
}

interface=$(interface_for_mac "$BMC_MAC") || {
  echo "BMC interface with MAC $BMC_MAC was not found" >&2
  exit 1
}
for attempt in $(seq 1 300); do
  if ip -4 -o address show dev "$interface" scope global | grep -q .; then
    break
  fi
  [ "$attempt" -ne 300 ] || { echo "timed out waiting for NICo DHCP lease on $interface" >&2; exit 1; }
  sleep 2
done

registry=${NICO_BMC_IMAGE%%/*}
case "$registry" in
  *.*|*:*|localhost)
    printf '%s\n' '[[registry]]' "location = \"$registry\"" 'insecure = true' \
      >/etc/containers/registries.conf.d/nico-local.conf
    ;;
esac
if ! podman image exists "$NICO_BMC_IMAGE"; then
  podman pull "$NICO_BMC_IMAGE"
fi
# Account state survives container replacement and guest reboots. The virsh
# adapter's virtual media record lives in the named Podman volume
# vm-bmc-virsh-media, because inserted media outlive the container.
install -d -m 0700 /var/lib/vm-bmc-mock
set -- \
  --account-state-file /var/lib/vm-bmc-mock/accounts.json \
  --port "$BMC_PORT" \
  --machine-role "$BMC_MACHINE_ROLE" \
  --state-backend libvirt \
  --hardware-profile "$BMC_HARDWARE_PROFILE" \
  --dpu-count "$BMC_DPU_COUNT" \
  --instance-index "$BMC_INSTANCE_INDEX" \
  --dpu-bmc-firmware "$BMC_DPU_BMC_FIRMWARE" \
  --dpu-uefi-firmware "$BMC_DPU_UEFI_FIRMWARE" \
  --dpu-cec-firmware "$BMC_DPU_CEC_FIRMWARE" \
  --dpu-nic-firmware "$BMC_DPU_NIC_FIRMWARE" \
  --libvirt-domain power-target \
  --libvirt-uri vm:///system \
  --virsh-path /usr/local/libexec/vm-bmc-virsh
if [ -n "${BMC_DPU_BSP_FIRMWARE:-}" ]; then
  case "$BMC_DPU_BSP_FIRMWARE" in
    *[!A-Za-z0-9_./,:=@-]*) echo "invalid DPU BSP firmware" >&2; exit 2 ;;
  esac
  set -- "$@" --dpu-bsp-firmware "$BMC_DPU_BSP_FIRMWARE"
fi
if [ "$BMC_MACHINE_ROLE" = dpu ]; then
  set -- "$@" --dpu-index "$BMC_DPU_INDEX"
fi

# virtual_media runs the virsh adapter as bmc-mock does, with its media record.
virtual_media() {
  podman run --rm --network host \
    --security-opt seccomp=unconfined \
    --volume vm-bmc-virsh-media:/var/lib/vm-bmc-virsh:rw \
    --volume /usr/local/libexec/vm-bmc-virsh:/usr/local/libexec/vm-bmc-virsh:ro \
    --entrypoint /usr/local/libexec/vm-bmc-virsh \
    "$NICO_BMC_IMAGE" --connect vm:///system "$@"
}

# bmc-mock starts with no virtual media inserted, but inserted media outlive
# the container. Eject what a previous BMC run left on the host, as a real BMC
# reset does, so the host and Redfish agree. Failures leave the media in place.
if media=$(virtual_media domblklist --details power-target); then
  for target in $(printf '%s\n' "$media" | awk 'NR > 1 && ($3 == "sdb" || $3 == "sdc") { print $3 }' | sort -u); do
    virtual_media detach-disk power-target "$target" --persistent >/dev/null ||
      echo "could not eject virtual media $target left by the previous BMC run" >&2
  done
else
  echo "could not list virtual media left by the previous BMC run" >&2
fi

podman run --detach --replace --name "$container_name" --network host \
  --security-opt seccomp=unconfined \
  --volume /var/lib/vm-bmc-mock:/var/lib/vm-bmc-mock:rw \
  --volume vm-bmc-virsh-media:/var/lib/vm-bmc-virsh:rw \
  --volume /usr/local/libexec/vm-bmc-virsh:/usr/local/libexec/vm-bmc-virsh:ro \
  "$NICO_BMC_IMAGE" "$@" >/dev/null
podman logs --follow "$container_name" &
logs_pid=$!

for attempt in $(seq 1 60); do
  running=$(podman inspect --format '{{.State.Running}}' "$container_name" 2>/dev/null || true)
  if [ "$running" != true ]; then
    echo "NICo BMC container exited before its Redfish listener became ready" >&2
    exit 1
  fi
  if timeout 2 bash -c '</dev/tcp/127.0.0.1/"$1"' -- "$BMC_PORT" 2>/dev/null; then
    touch "$ready_file"
    break
  fi
  [ "$attempt" -ne 60 ] || {
    echo "timed out waiting for NICo BMC Redfish listener on port $BMC_PORT" >&2
    podman stop -t 5 "$container_name" >/dev/null 2>&1 || true
    exit 1
  }
  sleep 1
done

container_status=$(podman wait "$container_name")
case "$container_status" in
  ''|*[!0-9]*)
    echo "NICo BMC container returned invalid exit status: $container_status" >&2
    exit 1
    ;;
  *) exit "$container_status" ;;
esac
