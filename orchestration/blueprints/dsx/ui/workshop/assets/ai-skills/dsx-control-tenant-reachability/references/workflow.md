# Control Tenant Service & External Access

Day 2 · Step 14 of 15

Explain same-VPC forwarding, security rules, VPC isolation and the optional external interconnect.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Extend the Admin Overlay Across the Fabric. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Map selected NVL72 instances to two tenant VPCs.** Use the guide to map Hosts 1 and 2 into VPC A and Host 3 into VPC B under one tenant. Explain the expected forwarding and isolation before executing anything. The optional packet exercise requires three booted instances and supported forwarding; the topology walkthrough does not.

2. **Trace same-VPC HTTP traffic.** Follow Host 1 through its DPU and the existing fabric to Host 2 in VPC A. Match the interface source, VPC routing context and request/reply security rules. The linked guide provides an optional HTTP test; use it only with booted guests and working forwarding.

3. **Map an approved external destination.** Treat the customer network as a black box beyond the rack interconnect. Agree on the destination prefix, next hop or advertised route, tenant routing context, permitted service and return path. Add scoped NSG rules for the actual external destination. An EXTERNAL profile name alone does not create those routes.

4. **Explain security policy and VPC isolation.** Distinguish a security rule blocking a permitted route from VPC isolation keeping separate routing contexts apart. The optional NVL72 exercise first blocks/restores a working same-VPC HTTP flow, then tests VPC B with healthy listeners and permitting NSGs. A timeout alone proves neither policy enforcement nor isolation.

## Operational guidance

Select three allocated instances from the NVL72 rack. Place two in VPC A and one in VPC B under one tenant. Map addresses and forwarding first. The linked HTTP/security exercise is optional; customer network emulation is not a prerequisite. The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.

## Completion evidence

An address map and expected same-VPC, security-policy and separate-VPC outcomes; optional packet observations are recorded separately.

The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.
