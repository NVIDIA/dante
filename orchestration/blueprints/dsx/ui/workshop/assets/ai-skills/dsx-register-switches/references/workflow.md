# Ingest NVLink Switches

Day 0 · Step 5 of 17

Connect switch identity and rack topology to the resources your cloud can offer.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Inspect BlueField DPUs & Network Interfaces. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Discover.** Inspect explored BMC endpoints and the selected dataset. Identify NVSwitch versus Ethernet equipment and each control-plane owner.

2. **Configure.** Prepare expected switch identity and rack placement. Obtain the supported rack profile and component manufacturers from the selected backend dataset.

3. **Register.** Create the Expected Switch. Rack profile membership and lifecycle still need to reconcile through the selected workflow.

4. **Verify.** Read expected switches and rack detail/task results. Confirm associations and supported topology. Use RMS/backend evidence for firmware and switch operations.

## Operational guidance

First inspect whether the dataset has the intended switch, rack profile and BMC endpoints. Treat Ethernet Top of Rack switches and NVLink Switch Trays as separate equipment and fabrics. Read the switch serial from BMC discovery, not from an unrelated NVOS serial. The pinned schema requires nvosInterfaces with at least one entry; nvosMacAddresses is deprecated and ignored. Obtain the deployment-matched schema before writes. Declare an Expected Switch only when its backend identity and rack placement exist; otherwise record the missing extension. Expected inventory does not prove port configuration, firmware readiness or fabric performance.

## Completion evidence

A switch identity map showing NVLink versus Ethernet responsibilities.

Generic Ethernet switch onboarding, NVLink partition performance, RDMA bandwidth and firmware changes are capability-gated extensions. No invented switch configuration endpoint is supplied.
