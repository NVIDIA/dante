#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# busybox udhcpc hook for rack-sim device interfaces: address the interface and give it its own
# routing table, so replies leave through the device's own MAC (all devices share one subnet).
[ -n "$interface" ] || exit 0
t=$((1000 + $(cat /sys/class/net/$interface/ifindex)))
case "$1" in
  deconfig) ip -4 addr flush dev "$interface"; ip rule del table $t 2>/dev/null; ip route flush table $t 2>/dev/null ;;
  bound|renew)
    p=${mask:-24}
    ip -4 addr flush dev "$interface"; ip addr add "$ip/$p" dev "$interface"
    ip rule del table $t 2>/dev/null; ip rule add from "$ip" table $t
    ip route replace "$(python3 -c "import ipaddress,sys;print(ipaddress.ip_interface(sys.argv[1]).network)" "$ip/$p")" dev "$interface" src "$ip" table $t
    [ -n "$router" ] && ip route replace default via "${router%% *}" dev "$interface" table $t
    echo "$ip" > "/run/rack-sim/$interface.ip" ;;
esac
exit 0
