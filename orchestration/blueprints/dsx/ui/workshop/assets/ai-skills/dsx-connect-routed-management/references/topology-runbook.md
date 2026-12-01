# Connect a Routed Out Of Band Network

Explain DSX configuration against the customer-provided network and its agreed rack interconnect. No external network emulator is required. Keep prefixes, VLAN/VRF context, next hops/BGP peers, service VIPs, MTU, permitted protocols and reciprocal routes together. [linux-networking.md](linux-networking.md) is an optional manual reference.

## 1. Identify the rack management interconnect

Locate the existing host BMC, DPU BMC and DPU OS management endpoints. Identify their Out Of Band segment and the DSX DHCP/Redfish service path. The customer supplies the management network; the course records its interconnect into the rack, without recreating its routers or firewall.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Read the existing DSX service addresses and ports.
kubectl -n nico-system get services -o wide

# Use the matching DSX API read below for discovered management endpoints.
# Record the management CIDR, gateway, routing context and DHCP relay owner.
# Keep the host BMC, DPU BMC and DPU OS identities distinct.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/bmc-and-out-of-band-setup)

## 2. Match DSX management segments to the network handoff

Reuse the stored management segment when it matches the relay scope. A siteConfig network block seeds a missing segment at startup; editing an existing block does not update the stored segment. Check its prefix, gateway, MTU and allocation policy before using the release-supported change procedure. The customer network operator owns the VLAN/SVI and relay configuration; DSX must match that agreed scope.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```toml
# Fragment for review/merge into the existing siteConfig TOML.
# Use the real management segment selected by the relay, not these markers.
[networks.workshop-oob]
type = "underlay"
prefix = "REPLACE_WITH_ALLOCATED_OOB_CIDR"
gateway = "REPLACE_WITH_OOB_GATEWAY"
mtu = 1500
reserve_first = 5

# Reuse the existing segment if it already covers the client scope.
# At the pinned release, [networks.*] seeds missing segments at startup.
# Editing an existing block does not update its stored prefix/gateway/MTU.
# Read the stored segment and use the release-supported change procedure.
# A relay link/giaddr must select the intended segment and DHCP pool.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ip-and-network-configuration)

## 3. Map management requests and return routes

Trace DSX-to-BMC Redfish requests and their replies through the customer network. Agree on the exact management and service prefixes, next hops, routing context and permitted protocols. If a remote DHCP relay is used, include its address and client prefix in management return routing; keep them outside tenant VRFs.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Read the actual DSX service addresses and current advertisements.
kubectl -n nico-system get services -o wide
kubectl -n metallb-system get ipaddresspools,bgppeers,bgpadvertisements -o yaml

# Compare with the customer-provided management and service route agreement.
# Check both directions: DSX -> BMC and BMC/relay -> DSX services.
# The external network operator supplies its route and firewall configuration.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/bmc-and-out-of-band-setup)

## 4. Match the DHCP relay to the DSX segment

Where the design uses a relay, its giaddr identifies the client segment and its helper targets the actual DSX DHCP VIP. Reuse the existing relay and allocation pool when they match. A direct segment needs no extra relay. Setting dhcp_servers alone does not configure a relay.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Read the DSX DHCP service VIP and port; this does not configure a relay.
kubectl -n nico-system get service nico-dhcp -o wide

# Match the customer's relay giaddr and client scope to the stored DSX segment.
# Confirm the helper target, permitted DHCP traffic and reciprocal routes.
# Observe actual leases and Redfish pairing separately if exercising the path.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/bmc-and-out-of-band-setup)

A copied command is not execution evidence. Never execute newer-release reference routes against the pinned lab.
