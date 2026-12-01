# Publish DSX Service Routes

Explain DSX configuration against the customer-provided network and its agreed rack interconnect. No external network emulator is required. Keep prefixes, VLAN/VRF context, next hops/BGP peers, service VIPs, MTU, permitted protocols and reciprocal routes together. [linux-networking.md](linux-networking.md) is an optional manual reference.

## 1. Identify the DSX service addresses

Read the deployed DHCP, DNS, API and PXE service VIPs and ports. These are the destinations that the rack and customer network must reach. Keep the existing working service advertisement; the workshop does not require an extra gateway.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Read deployed service VIPs, ports and address pools.
kubectl -n nico-system get services -o wide
kubectl -n metallb-system get ipaddresspools -o yaml

# Record which services each management, admin or tenant source needs.
# Match these destinations to the customer-provided routing and access policy.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ip-and-network-configuration)

## 2. Define the routing handoff

Determine whether the agreed interconnect uses static routes or BGP. For BGP, match peer addresses, ASNs and exact advertised/accepted prefixes; for static routing, agree on both next hops and return routes. The network operator configures its devices. Retain the existing DSX service peer when it already satisfies this design.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Inspect existing DSX BGP peers and advertised service prefixes.
kubectl -n metallb-system get bgppeers,bgpadvertisements -o yaml

# Compare peer IPs, ASNs and prefix filters with the customer agreement.
# A static-route design instead needs the matching forward and return next hops.
# Do not add a competing peer or change router settings for this walkthrough.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/network)

## 3. Match DSX route targets and service return policy

Match the selected DSX routing model to the fabric interconnect. Where the deployment uses EVPN routing profiles, service imports and reciprocal return route targets must agree. Prefix filters, firewall rules and route targets serve different purposes. A profile name or an established BGP session alone does not establish reachability.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Compare the existing DSX profile with the network team's agreement.
# These are conventional RT suffixes, not VNI assignments:
# Service export :50100; admin return :50400;
# internal tenant return :50200; external tenant return :50500.
# The actual datacenter ASN and suffixes must agree at both ends.

# Inspect the deployed full siteConfig through the existing Helm release.
: "${DSX_CORE_RELEASE:?Set the existing DSX core Helm release name}"
helm get values "$DSX_CORE_RELEASE" -n nico-system -o yaml

# Keep DPU VTEP/HBN/EVPN and existing ToR service-return handling in place.
# Do not infer a default route, NAT or isolation from a profile name.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-network-virtualization)

## 4. Trace a service request and its reply

Follow one required service from its actual source interface to the service VIP and back. Explain which DSX setting, external route and access rule each hop needs. Running a real protocol test is optional and requires a working path; reading the diagram or an API response is not packet evidence.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Read the actual listeners/endpoints behind service VIPs.
kubectl -n nico-system get endpointslices -o wide

# Match source CIDR -> service VIP/protocol/port -> return prefix.
# If running an optional test, use the actual source interface and service auth.
# Record observed results separately from this topology walkthrough.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/network)

A copied command is not execution evidence. Never execute newer-release reference routes against the pinned lab.
