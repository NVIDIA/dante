# Connect a Routed Out Of Band Network

Day 2 · Step 13 of 17

Explain how management endpoints reach DSX through a customer-provided network, and which DSX segment and relay settings must match.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Provision Tenant Instances & Integrate Your Platform. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Identify the rack management interconnect.** Locate the existing host BMC, DPU BMC and DPU OS management endpoints. Identify their Out Of Band segment and the DSX DHCP/Redfish service path. The customer supplies the management network; the course records its interconnect into the rack, without recreating its routers or firewall.

2. **Match DSX management segments to the network handoff.** Reuse the stored management segment when it matches the relay scope. A siteConfig network block seeds a missing segment at startup; editing an existing block does not update the stored segment. Check its prefix, gateway, MTU and allocation policy before using the release-supported change procedure. The customer network operator owns the VLAN/SVI and relay configuration; DSX must match that agreed scope.

3. **Map management requests and return routes.** Trace DSX-to-BMC Redfish requests and their replies through the customer network. Agree on the exact management and service prefixes, next hops, routing context and permitted protocols. If a remote DHCP relay is used, include its address and client prefix in management return routing; keep them outside tenant VRFs.

4. **Match the DHCP relay to the DSX segment.** Where the design uses a relay, its giaddr identifies the client segment and its helper targets the actual DSX DHCP VIP. Reuse the existing relay and allocation pool when they match. A direct segment needs no extra relay. Setting dhcp_servers alone does not configure a relay.

## Operational guidance

Identify BMC/DPU management endpoints, the Out Of Band scope, DHCP relay agreement and reciprocal management/service routes. Keep the existing three-host rack. The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.

## Completion evidence

A management interconnect map with matching DSX scope, relay selection and request/return paths.

The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.
