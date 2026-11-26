#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

find_function() {
    local vendor=$1 product=$2 found='' path
    for path in /sys/bus/pci/devices/*; do
        if [[ $(cat "$path/vendor") == "$vendor" && $(cat "$path/device") == "$product" ]]; then
            [[ -z $found ]] || { echo 'Multiple matching PCI functions.' >&2; return 1; }
            found=$path
        fi
    done
    [[ -n $found ]] || { echo 'Expected PCI function is missing.' >&2; return 1; }
    printf '%s\n' "$found"
}

enable_function() {
    if [[ $(cat "$1/enable") == 0 ]]; then
        printf '1\n' > "$1/enable"
    fi
}

native_port() {
    local function=${1:?expected host function number} port path deadline=$((SECONDS+60))
    [[ $function =~ ^[0-9]+$ && $function -le 32 ]]
    port=c1pf0
    if [[ $function != 0 ]]; then port=c1pf0vf$((function-1)); fi
    local -a matches
    while :; do
        # A new representor first appears under a temporary kernel name such
        # as eth0; wait for udev to apply its persistent name before reading it.
        udevadm settle --timeout=30
        matches=()
        for path in /sys/class/net/*; do
            if [[ -r $path/phys_port_name ]] && [[ $(cat "$path/phys_port_name" 2>/dev/null) == "$port" ]]; then
                matches+=("${path##*/}")
            fi
        done
        if [[ ${#matches[@]} == 1 ]]; then
            printf '%s\n' "${matches[0]}"
            return
        fi
        [[ ${#matches[@]} == 0 && $SECONDS -lt $deadline ]] || {
            printf 'Expected one native %s representor; found %s.\n' "$port" "${#matches[@]}" >&2
            if ! devlink port show >&2; then echo 'Could not inspect devlink ports.' >&2; fi
            if ! ip -details link show >&2; then echo 'Could not inspect interfaces.' >&2; fi
            if ! dmesg | tail -n 120 >&2; then echo 'Could not inspect kernel log.' >&2; fi
            return 1
        }
        sleep 1
    done
}

command=${1:?expected standalone guest command}
shift
case "$command" in
    native-prepare)
        printf 'blacklist mlx5_ib\n' > /etc/modprobe.d/mlx5-ethernet-only.conf
        if [[ -d /sys/module/mlx5_ib ]]; then rmmod mlx5_ib; fi
        client=$(find_function 0x15b3 0xa2dc)
        # This workflow exercises software OVS with firmware-managed steering.
        # New kernels may default to HMFS, which requires additional HWS actions.
        devlink dev param set "pci/${client##*/}" name flow_steering_mode value dmfs cmode runtime
        devlink dev eswitch set "pci/${client##*/}" mode switchdev
        ;;
    native-port)
        native_port "$@"
        ;;
    native-attach)
        interface=$(native_port "${1:?expected function number}")
        ovs-vsctl --timeout=5 --may-exist add-port "${2:?expected OVS bridge}" "$interface"
        ip link set "$interface" up
        ;;
    native-detach)
        interface=$(native_port "${1:?expected function number}")
        ovs-vsctl --timeout=5 del-port "$interface"
        ;;
    find-client)
        find_function 0x15b3 0xa2dc
        ;;
    client)
        client=$(find_function 0x15b3 0xa2dc)
        enable_function "$client"
        exec /usr/local/bin/mlx5-control "$@" --bar "$client/resource1"
        ;;
    install)
        role=${1:?expected host or dpu}
        [[ $role == host || $role == dpu ]]
        client=$(find_function 0x15b3 0xa2dc)
        [[ $(stat -c %s "$client/resource0") == 1048576 ]]
        [[ $(stat -c %s "$client/resource1") == 4096 ]]
        install -d /usr/local/libexec
        install -m 0755 /tmp/mlx5-standalone /usr/local/libexec/mlx5-standalone
        install -m 0755 /tmp/mlx5-control /usr/local/bin/mlx5-control
        printf '%s client: %s (15b3:a2dc, firmware BAR0, control BAR1)\n' "$role" "$client"
        for path in /sys/bus/pci/devices/*; do
            if [[ $(cat "$path/vendor") == 0x1234 && $(cat "$path/device") == 0x11f2 ]]; then
                echo 'Unexpected retired server attachment.' >&2
                exit 1
            fi
        done
        ;;
    *) echo 'Expected install, client, find-client, or native-*.' >&2; exit 2 ;;
esac
