# Extend the Admin Overlay Across the Fabric

Day 2 · Step 15 of 17

Explain the host provisioning path across DPU-local DHCP, the underlay and the admin overlay.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Publish DSX Service Routes. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Read existing DPU and admin-network identities.** Read the actual host-associated DPU record. Distinguish DPU OS/BMC management addresses, host PF/admin address and VTEP identity. Host-PF DHCP stays local to the DPU; management reachability follows a different path. Keep the existing agent and fabric configuration.

2. **Check DSX ASN, loopback and VNI allocations.** Identify the DSX ASN, DPU loopback/VTEP allocation, MTU and the fabric agreement. The existing underlay carries encapsulated traffic between the required endpoints. Explain which addresses must be reachable; the customer supplies the network between them.

3. **Match admin and service routing policy.** Trace host-PF DHCP, then the existing admin overlay toward the required PXE/iPXE, Scout and API services. Match the admin routing context and reciprocal service return policy. The customer network carries the underlay; the workshop does not build a second VXLAN tunnel.

4. **Trace the host provisioning sequence.** Follow Redfish boot order, DPU-local host-PF DHCP, PXE/iPXE artifact fetch and Scout registration across the existing path. Use desired DPU configuration, agent status and applied state as distinct views. The controller-side BlueField comparison is an optional architecture variant, not a required addition.

## Operational guidance

Trace management boot control separately from host-PF DHCP and PXE/iPXE/Scout traffic. Keep the existing DPU and fabric configuration; identify the underlay reachability and DSX routing settings the design needs. The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.

## Completion evidence

A provisioning path showing management control, DPU-local DHCP and admin/service traffic as distinct stages.

The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.
