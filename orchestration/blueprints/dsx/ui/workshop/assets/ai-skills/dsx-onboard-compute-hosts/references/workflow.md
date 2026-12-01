# Ingest Compute Hosts

Day 0 · Step 3 of 17

Ingest a compute host: declare its identity, discover its BMC, validate the hardware and confirm readiness.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Inspect Sites & Hardware Inventory. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Declare expected host.** Confirm the selected site, management connectivity and securely prepared credentials. Inspect existing declarations, then register the intended host BMC MAC, chassis serial and supported placement/lifecycle settings. This is WISB: What It Should Be.

2. **Discover BMC.** Inspect Site Explorer endpoints. Check DHCP/relay connectivity, Redfish access, BMC identity and exploration errors. Reconcile the discovered chassis with the declaration before continuing.

3. **Inspect hardware.** Read the Machine inventory and record its returned ID. Check actual CPU architecture, memory, NICs, storage and any reported GPUs. These observations are WIRI: What It Really Is.

4. **Track ingestion.** Observe current status and status history through initialization and discovery. Host firmware/boot settings and the Scout discovery environment participate. Confirm that DPF handled ingestion; a true Expected Machine flag alone is insufficient. In this lab, DPU pairing and initialization can also block progress; use the next step for their details.

5. **Validate hardware.** Review reported inventory/SKU validation and health evidence. The captured Host 1 health-report GET returned 403; resolve the missing evidence rather than treating that denial as a passed check. Other hosts require their own observations.

6. **Confirm Ready.** Confirm identity, capabilities, required validation, health evidence and the reported Ready state. Record an admit/withhold decision. Tenant capacity allocation, tenant OS boot and application readiness are covered later.

## Operational guidance

Inspect existing Expected Machines first. After a course reset, declare all three hosts from the selected prepared fixture and complete the switch and power-shelf declarations before waiting for ingestion. Return for host and health reads after the connector has enrolled the complete fixture. For an already declared lab host, reuse its identity and perform discovery/validation reads. Create an Expected Machine only for a new, authorized backend host using its actual chassis serial and BMC MAC; example MACs/serials are not lab equipment. There is no POST /machine. BMC means Baseboard Management Controller: a physical service processor running management firmware, reachable independently of the host OS. A health-report 403 leaves evidence missing; resolve access or withhold admission.

## Completion evidence

A host ingestion record: expected/discovered identity, machine ID, lifecycle observations, validation and health evidence, and an admit/withhold decision.

Physical Scout validation, TPM, secure boot, erasure, GPU kernels, and benchmark results cannot be certified by these browser exercises.
