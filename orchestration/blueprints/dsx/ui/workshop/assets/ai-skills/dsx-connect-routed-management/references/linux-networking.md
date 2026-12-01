# Set up the shared Linux network

Use a Bash terminal on a Linux lab host with iproute2 and sudo; run the selected commands yourself. The isolated namespace exercise uses documentation addresses and synthetic packet probes; it does not add rack hosts, connect the existing site, or configure DSX-managed DPUs. Map actual endpoint interfaces, allocated prefixes and service VIPs before extending a real site.

Linux bridges, namespaces, routes and FRR are the network layer. Real equipment attachment and DSX-controlled DPU behavior are separate. Initial configuration of a real site belongs to its bring-up prerequisites; these activities extend an existing site.

## 1. Create an isolated gateway and three packet-probe endpoints

Run once in a fresh Linux environment. Namespace names must be unused. These are test network stacks, not additional rack compute hosts. All forwarding changes stay inside dsx-net-rtr; no host default route, CNI configuration or shared firewall is changed. If setup stops partway, inspect the named resources before resuming.

```sh
#!/usr/bin/env bash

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
```

## 2. Start the optional HTTP probe servers

Use separate terminals. Complete the first server setup and leave it running; start the edge server in the second terminal. Use HTTP only for these isolated synthetic probes. Actual DSX HTTPS endpoints require the correct CA, authentication and routes.

```sh
# Run each server in a separate terminal; stop with Ctrl-C. Create a
# temporary directory and save its path for the synthetic HTTP page.
PROBE_DIR=$(mktemp -d /tmp/dsx-network-probe.XXXXXX)

# Write the small test page that the HTTP probe server will serve.
printf 'Linux network probe\n' > "$PROBE_DIR/index.html"

# Serve only the temporary probe directory on TCP 8080 at this namespace
# address; keep it running until Ctrl-C.
sudo ip netns exec dsx-net-svc python3 -m http.server 8080 \
  --bind 198.51.100.10 --directory "$PROBE_DIR"

# In another terminal, repeat the PROBE_DIR setup above, then: Serve only
# the temporary probe directory on TCP 8080 at this namespace address;
# keep it running until Ctrl-C.
# sudo ip netns exec dsx-net-edge python3 -m http.server 8080 \
#   --bind 203.0.113.10 --directory "$PROBE_DIR"

# These HTTP probes are not DSX Services or application-ready evidence.
```

## 3. Map actual equipment to the Linux network

For an actual rack, supply the existing management interface or Linux bridge, the service-facing interface, allocated prefixes, service VIPs and next hops. Attach endpoint interfaces through the supported network integration, then install request and return routes. A configuration-only equipment IP is not a reachable Linux interface. The commands below only inspect possible attachments.

```sh
# List interfaces and link state briefly without changing them.
ip -brief link

# List interface addresses briefly; -n selects a namespace and -4 limits
# output to IPv4 where supplied.
ip -brief address

# List Linux bridge ports and their bridge membership to identify possible
# lab attachments.
bridge link show

# Show existing IPv4 routes in this network context; this is a read, not a
# route change.
ip -4 route show

# Select only an owned lab interface/bridge; record both route directions.
# Preserve the current node management route and source addresses.
```

## 4. Optional dynamic service routes with a dedicated FRR instance

Static routes cover the basic exercise. BGP/EVPN needs a configured routing daemon and matching peer policy. This optional package-based example gives the new namespace its own FRR pathspace. Do not start a second speaker for an already configured peer. Adapt the launcher to the installed FRR release.

```sh
# Stop on a failed command, an unset variable or a failed pipeline.
set -euo pipefail

# Optional: an isolated FRR instance; static routing needs no FRR.
# Requires installed FRR with frr/frrvty groups and /etc/init.d/frr. If
# your distribution uses another launcher, follow its FRR namespace guide.
# Use the pathspace name dsx-net-rtr to match the Linux namespace. Refuse
# to reuse an existing FRR configuration directory; the failure stops this
# setup.
sudo test ! -e /etc/frr/dsx-net-rtr

# Create this dedicated FRR directory with the specified owner and group.
sudo install -d -o frr -g frr /etc/frr/dsx-net-rtr

# Create this dedicated FRR directory with the specified owner and group.
sudo install -d -o frr -g frrvty /var/run/frr/dsx-net-rtr

# Copy the installed FRR daemon defaults to this instance, owned by frr
# and readable only by owner/group.
sudo install -o frr -g frr -m 640 /etc/frr/daemons /etc/frr/dsx-net-rtr/daemons

# Enable zebra (routing-table integration) and bgpd (BGP) in this instance
# daemon file.
sudo sed -i -e 's/^zebra=.*/zebra=yes/' -e 's/^bgpd=.*/bgpd=yes/' \
  /etc/frr/dsx-net-rtr/daemons

# Append the namespace option to this FRR instance; tee writes with sudo
# and suppresses echoed output.
printf '\nwatchfrr_options="--netns"\n' | \
  sudo tee -a /etc/frr/dsx-net-rtr/daemons >/dev/null

# Write the initial configuration and router name for this dedicated FRR
# instance.
printf 'frr defaults traditional\nhostname dsx-linux-router\n' | \
  sudo tee /etc/frr/dsx-net-rtr/frr.conf >/dev/null

# Set this FRR configuration file owner and group to frr.
sudo chown frr:frr /etc/frr/dsx-net-rtr/frr.conf

# Allow the owner to read/write and the group to read this FRR
# configuration; deny other users access.
sudo chmod 640 /etc/frr/dsx-net-rtr/frr.conf

# Start only the FRR instance named dsx-net-rtr, associated with the
# matching namespace/pathspace.
sudo /etc/init.d/frr start dsx-net-rtr

# Show the active configuration of this FRR pathspace only; -N selects its
# separate control sockets.
sudo vtysh -N dsx-net-rtr -c 'show running-config'

# Always keep -N dsx-net-rtr: namespaces alone do not isolate VTY sockets.
```

## 5. Optional manual VRF and VXLAN packet exercise

Use fresh namespace names; requires kernel VRF/VXLAN support and ip vrf exec support. This demonstrates a software packet path. It neither applies a DSX VPC routing profile nor proves the existing rack DPUs have applied one. Use FRR and the matching fabric design when EVPN route-target exchange is required.

```sh
# Stop on a failed command, an unset variable or a failed pipeline.
set -euo pipefail

# Separate, optional point-to-point software VXLAN exercise. These
# addresses are isolated from the management exercise above. Create the
# named network namespace with its own interfaces, addresses and routing
# tables.
sudo ip netns add dsx-vtep-a

# Create the named network namespace with its own interfaces, addresses
# and routing tables.
sudo ip netns add dsx-vtep-b

# Create a connected pair of virtual Ethernet interfaces, like two ends of
# a cable.
sudo ip link add dsx-ul-a type veth peer name dsx-ul-b

# Move this end of the virtual cable into its assigned network namespace.
sudo ip link set dsx-ul-a netns dsx-vtep-a

# Move this end of the virtual cable into its assigned network namespace.
sudo ip link set dsx-ul-b netns dsx-vtep-b

# Rename the virtual interface to the local name used by the following
# commands.
sudo ip -n dsx-vtep-a link set dsx-ul-a name ul0

# Rename the virtual interface to the local name used by the following
# commands.
sudo ip -n dsx-vtep-b link set dsx-ul-b name ul0

# Repeat the following commands for each listed network namespace (an
# isolated network stack).
for ns in dsx-vtep-a dsx-vtep-b; do

  # Enable the loopback interface inside this namespace.
  sudo ip -n "$ns" link set lo up

  # Enable the underlay interface with MTU 1600 to leave room for tunnel
  # headers.
  sudo ip -n "$ns" link set ul0 mtu 1600 up

  # Create a Virtual Routing and Forwarding (VRF) interface using separate
  # routing table 1049.
  sudo ip -n "$ns" link add vrf-admin type vrf table 1049

  # Enable the named interface inside its namespace so it can carry
  # traffic.
  sudo ip -n "$ns" link set vrf-admin up

  # Add a fallback unreachable route in this VRF table so unmatched
  # traffic cannot fall through to another table.
  sudo ip -n "$ns" route add table 1049 unreachable default metric 4278198272
done

# Assign 192.0.2.1/30 to the named interface in this namespace; the prefix
# length defines its connected subnet.
sudo ip -n dsx-vtep-a address add 192.0.2.1/30 dev ul0

# Assign 192.0.2.2/30 to the named interface in this namespace; the prefix
# length defines its connected subnet.
sudo ip -n dsx-vtep-b address add 192.0.2.2/30 dev ul0

# Create a fixed-peer VXLAN tunnel: VNI 1049, the specified local/remote
# underlay IPs, and UDP port 4789.
sudo ip -n dsx-vtep-a link add vxlan49 type vxlan id 1049 \
  local 192.0.2.1 remote 192.0.2.2 dev ul0 dstport 4789

# Create a fixed-peer VXLAN tunnel: VNI 1049, the specified local/remote
# underlay IPs, and UDP port 4789.
sudo ip -n dsx-vtep-b link add vxlan49 type vxlan id 1049 \
  local 192.0.2.2 remote 192.0.2.1 dev ul0 dstport 4789

# Repeat the following commands for each listed network namespace (an
# isolated network stack).
for ns in dsx-vtep-a dsx-vtep-b; do

  # Attach the VXLAN interface to vrf-admin so its routes use table 1049.
  sudo ip -n "$ns" link set vxlan49 master vrf-admin

  # Enable the VXLAN interface with inner MTU 1500.
  sudo ip -n "$ns" link set vxlan49 mtu 1500 up
done

# Assign 10.49.0.1/30 to the named interface in this namespace; the prefix
# length defines its connected subnet.
sudo ip -n dsx-vtep-a address add 10.49.0.1/30 dev vxlan49

# Assign 10.49.0.2/30 to the named interface in this namespace; the prefix
# length defines its connected subnet.
sudo ip -n dsx-vtep-b address add 10.49.0.2/30 dev vxlan49

# Send three pings using the admin VRF and its VXLAN route to test the
# inner tunnel path.
sudo ip netns exec dsx-vtep-a ip vrf exec vrf-admin ping -c 3 10.49.0.2

# This fixed-peer tunnel has no EVPN control plane or physical DPU
# offload.
```

## 6. Record ownership and perform deliberate cleanup

These commands inspect the namespace processes. Cleanup is optional and manual; remove only resources created in this exercise. Stop the optional FRR pathspace and all probe/relay processes before deleting their namespaces.

```sh
# Only after confirming these are the namespaces you created for this
# exercise. Stop each HTTP server with Ctrl-C first. Stop the optional FRR
# pathspace first: Stop only this exercise FRR instance before cleaning up
# its namespace.
# sudo /etc/init.d/frr stop dsx-net-rtr

# Inspect processes before deleting; deleting a name does not stop its
# processes. Repeat the following commands for each listed network
# namespace (an isolated network stack).
for ns in dsx-net-oob dsx-net-svc dsx-net-edge dsx-net-rtr dsx-vtep-a dsx-vtep-b; do

  # List processes using this network namespace; stop owned processes
  # before deleting it.
  sudo ip netns pids "$ns"
done

# Delete only individually verified, process-free exercise namespaces,
# e.g.: Remove only the verified exercise namespace name after its
# processes have stopped.
# sudo ip netns delete dsx-net-oob

# Its owned veth peer disappears with the namespace. Do not flush host
# routes.
```

## References

- [Linux network namespaces](https://man7.org/linux/man-pages/man8/ip-netns.8.html)
- [Linux routing commands](https://man7.org/linux/man-pages/man8/ip-route.8.html)
- [Linux VRF configuration](https://docs.kernel.org/networking/vrf.html)
- [FRR namespace and pathspace setup](https://docs.frrouting.org/en/latest/setup.html#network-namespaces)
- [FRR EVPN and route targets](https://docs.frrouting.org/en/latest/evpn.html)
