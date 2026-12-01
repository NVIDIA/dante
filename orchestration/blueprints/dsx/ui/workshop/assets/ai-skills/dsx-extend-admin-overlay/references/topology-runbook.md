# Extend the Admin Overlay Across the Fabric

Explain DSX configuration against the customer-provided network and its agreed rack interconnect. No external network emulator is required. Keep prefixes, VLAN/VRF context, next hops/BGP peers, service VIPs, MTU, permitted protocols and reciprocal routes together. [linux-networking.md](linux-networking.md) is an optional manual reference.

## 1. Read existing DPU and admin-network identities

Read the actual host-associated DPU record. Distinguish DPU OS/BMC management addresses, host PF/admin address and VTEP identity. Host-PF DHCP stays local to the DPU; management reachability follows a different path. Keep the existing agent and fabric configuration.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Read the existing DSX service addresses for the provisioning path.
kubectl -n nico-system get services -o wide

# Use the matching host-associated DPU API read below.
# Record DPU OS/BMC management IPs, host PF/admin IP and VTEP separately.
# Keep host-PF DHCP local to the existing DPU.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ip-and-network-configuration)

## 2. Check DSX ASN, loopback and VNI allocations

Identify the DSX ASN, DPU loopback/VTEP allocation, MTU and the fabric agreement. The existing underlay carries encapsulated traffic between the required endpoints. Explain which addresses must be reachable; the customer supplies the network between them.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Set the name of the existing DSX Core Helm release.
: "${DSX_CORE_RELEASE:?Set the existing DSX Core Helm release name}"

# Save the full current values privately for comparison; this is a read.
umask 077
helm get values "$DSX_CORE_RELEASE" -n nico-system -o yaml > dsx-values.before.yaml

# Match the DSX settings to the customer-provided interconnect agreement.
# Do not replace a working site with a small example configuration.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/network)

## 3. Match admin and service routing policy

Trace host-PF DHCP, then the existing admin overlay toward the required PXE/iPXE, Scout and API services. Match the admin routing context and reciprocal service return policy. The customer network carries the underlay; the workshop does not build a second VXLAN tunnel.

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

## 4. Trace the host provisioning sequence

Follow Redfish boot order, DPU-local host-PF DHCP, PXE/iPXE artifact fetch and Scout registration across the existing path. Use desired DPU configuration, agent status and applied state as distinct views. The controller-side BlueField comparison is an optional architecture variant, not a required addition.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Inspect the actual PXE/API service endpoints and ports.
kubectl -n nico-system get services,endpointslices -o wide

# For a live boot demonstration, retain the workflow's actual observations:
# boot action → host-PF lease → artifact fetch → Scout → host state.
# The DPU API read below shows pairing and desired dpuNetworkConfig.
# Read agent-reported status using the configured site CLI credentials:
nico-admin-cli dpu network status --extended
# Compare reported versions with desired state, then inspect applied
# HBN/NVUE/FRR configuration and routes on the affected DPUs.
# No re-imaging or power cycle is started by the browser.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/network)

A copied command is not execution evidence. Never execute newer-release reference routes against the pinned lab.
