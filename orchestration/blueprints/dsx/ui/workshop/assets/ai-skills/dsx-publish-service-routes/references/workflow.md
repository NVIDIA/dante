# Publish DSX Service Routes

Day 2 · Step 14 of 17

Explain how DSX service VIPs are advertised and reached through the rack interconnect.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Connect a Routed Out Of Band Network. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Identify the DSX service addresses.** Read the deployed DHCP, DNS, API and PXE service VIPs and ports. These are the destinations that the rack and customer network must reach. Keep the existing working service advertisement; the workshop does not require an extra gateway.

2. **Define the routing handoff.** Determine whether the agreed interconnect uses static routes or BGP. For BGP, match peer addresses, ASNs and exact advertised/accepted prefixes; for static routing, agree on both next hops and return routes. The network operator configures its devices. Retain the existing DSX service peer when it already satisfies this design.

3. **Match DSX route targets and service return policy.** Match the selected DSX routing model to the fabric interconnect. Where the deployment uses EVPN routing profiles, service imports and reciprocal return route targets must agree. Prefix filters, firewall rules and route targets serve different purposes. A profile name or an established BGP session alone does not establish reachability.

4. **Trace a service request and its reply.** Follow one required service from its actual source interface to the service VIP and back. Explain which DSX setting, external route and access rule each hop needs. Running a real protocol test is optional and requires a working path; reading the diagram or an API response is not packet evidence.

## Operational guidance

Start with actual DSX service VIPs. Match static routing or existing BGP peers to the customer agreement, then distinguish prefix policy, routing context and service permissions. The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.

## Completion evidence

A service VIP/port map with the agreed routing handoff, allowed sources and return paths.

The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.
