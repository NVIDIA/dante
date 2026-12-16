# Inspect BlueField DPUs & Network Interfaces

Day 0 · Step 3 of 10

Match a host to its BlueField DPU and identify its management and data ports.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Ingest Compute Hosts. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Discover.** List DPU machines for the site. Retrieve the host-associated DPU view for detailed network configuration.

2. **Inspect configuration.** Inspect reported MAC addresses, interfaces and DPU network configuration. Distinguish BMC and DPU OS management from Port0 and Port1 data ports, and compare the host association with inventory.

3. **Track provisioning.** Read the associated DPU’s state, agent version and software components to follow the configured backend’s provisioning results. These requests observe progress and do not start DPF deployment.

4. **Check reported state.** Confirm host-to-DPU identity, reported health and network configuration. Record missing or unready observations. Tenant isolation is tested later with instance traffic on an executable backend.

## Operational guidance

Keep this step read-only: inspect site DPU inventory and the host-associated detail endpoint. Record host pairing, reported state, health, agent/software versions and interface configuration. Distinguish the BlueField BMC and DPU OS management addresses sharing the Out Of Band RJ45 connection from Port0/Port1. Record actual card and link capabilities. The DPU resource has no create/update API in this contract. Provisioning and NIC changes use a separate approved backend/DPF workflow; tenant network declaration and instance attachment belong to later steps.

## Completion evidence

A host/DPU relationship record, reported health and state observations, and a network interface map.

The DPU list intentionally omits network configuration. Use the associated DPU/detail view. Simulated isolation policy is not proof of physical offload or packet isolation.
