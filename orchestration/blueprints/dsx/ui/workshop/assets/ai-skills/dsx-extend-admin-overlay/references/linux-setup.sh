#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Run on Linux. Creates only these four new network namespaces.
# Documentation ranges below stay inside this isolated exercise. Stop on a
# failed command, an unset variable or a failed pipeline.
set -euo pipefail

# Repeat the following commands for each listed network namespace (an
# isolated network stack).
for ns in dsx-net-rtr dsx-net-oob dsx-net-svc dsx-net-edge; do

  # List namespace names, extract the first column and check for an exact
  # name match before creating anything.
  if sudo ip netns list | awk '{print $1}' | grep -Fxq "$ns"; then

    # Print the conflicting namespace name to standard error.
    printf 'Namespace already exists; inspect it before proceeding: %s\n' "$ns" >&2

    # End setup with a failure status so an existing namespace is not
    # reused.
    exit 1
  fi
done

# Repeat the following commands for each listed network namespace (an
# isolated network stack).
for ns in dsx-net-rtr dsx-net-oob dsx-net-svc dsx-net-edge; do

  # Create the named network namespace with its own interfaces, addresses
  # and routing tables.
  sudo ip netns add "$ns"

  # Enable the loopback interface inside this namespace.
  sudo ip -n "$ns" link set lo up
done

# Each veth pair is a cable from the router to a synthetic test endpoint.
# Repeat the cable setup for the management, service and external-probe
# segments.
for segment in oob svc edge; do

  # Create a connected pair of virtual Ethernet interfaces, like two ends
  # of a cable.
  sudo ip link add "dsx-r-$segment" type veth peer name "dsx-p-$segment"

  # Move this end of the virtual cable into its assigned network
  # namespace.
  sudo ip link set "dsx-r-$segment" netns dsx-net-rtr

  # Move this end of the virtual cable into its assigned network
  # namespace.
  sudo ip link set "dsx-p-$segment" netns "dsx-net-$segment"

  # Rename the virtual interface to the local name used by the following
  # commands.
  sudo ip -n "dsx-net-$segment" link set "dsx-p-$segment" name eth0

  # Enable the named interface inside its namespace so it can carry
  # traffic.
  sudo ip -n dsx-net-rtr link set "dsx-r-$segment" up

  # Enable the named interface inside its namespace so it can carry
  # traffic.
  sudo ip -n "dsx-net-$segment" link set eth0 up
done

# Assign 192.0.2.1/24 to the named interface in this namespace; the prefix
# length defines its connected subnet.
sudo ip -n dsx-net-rtr address add 192.0.2.1/24 dev dsx-r-oob

# Assign 198.51.100.1/24 to the named interface in this namespace; the
# prefix length defines its connected subnet.
sudo ip -n dsx-net-rtr address add 198.51.100.1/24 dev dsx-r-svc

# Assign 203.0.113.1/24 to the named interface in this namespace; the
# prefix length defines its connected subnet.
sudo ip -n dsx-net-rtr address add 203.0.113.1/24 dev dsx-r-edge

# Assign 192.0.2.10/24 to the named interface in this namespace; the
# prefix length defines its connected subnet.
sudo ip -n dsx-net-oob address add 192.0.2.10/24 dev eth0

# Assign 198.51.100.10/24 to the named interface in this namespace; the
# prefix length defines its connected subnet.
sudo ip -n dsx-net-svc address add 198.51.100.10/24 dev eth0

# Assign 203.0.113.10/24 to the named interface in this namespace; the
# prefix length defines its connected subnet.
sudo ip -n dsx-net-edge address add 203.0.113.10/24 dev eth0

# Enable IPv4 packet forwarding only inside the router namespace.
sudo ip netns exec dsx-net-rtr sysctl -w net.ipv4.ip_forward=1

# Service request and reply routes; no host/node default route is changed.
# Route 198.51.100.0/24 through the specified gateway and interface; this
# supplies one direction of the request/reply path.
sudo ip -n dsx-net-oob route add 198.51.100.0/24 via 192.0.2.1 dev eth0

# Route 192.0.2.0/24 through the specified gateway and interface; this
# supplies one direction of the request/reply path.
sudo ip -n dsx-net-svc route add 192.0.2.0/24 via 198.51.100.1 dev eth0

# Route 192.0.2.0/24 through the specified gateway and interface; this
# supplies one direction of the request/reply path.
sudo ip -n dsx-net-edge route add 192.0.2.0/24 via 203.0.113.1 dev eth0

# External access stays absent at the client until its dedicated activity.
# Show existing IPv4 routes in this network context; this is a read, not a
# route change.
sudo ip -n dsx-net-rtr route show

# Send three pings from the management client to check service-probe IP
# reachability.
sudo ip netns exec dsx-net-oob ping -c 3 198.51.100.10
