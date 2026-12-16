# Ingest Compute Hosts

Day 0 · Step 2 of 10

Match the expected host to its BMC and discovered machine. Check its current state and health.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Access AI Factory Lab Instances. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Check site and rack.** Match the prepared rack ID and profile in the selected site. Declare the rack only if missing.

2. **Declare expected hosts.** Review the BMC MAC, chassis serial and placement for each host from the selected profile. Submit the missing declarations in one action and verify the result for every host. This is WISB: What It Should Be.

3. **Discover BMC.** Inspect Site Explorer endpoints. Check DHCP/relay connectivity, Redfish access, BMC identity and exploration errors. Reconcile the discovered chassis with the declaration before continuing.

4. **Inspect hardware.** Read the Machine inventory and record its returned ID. Check actual CPU architecture, memory, NICs, storage and any reported GPUs. These observations are WIRI: What It Really Is.

5. **Track ingestion.** Observe current status and status history through initialization and discovery. Host firmware/boot settings and the Scout discovery environment participate. Confirm that DPF handled ingestion; a true Expected Machine flag alone is insufficient. In this lab, DPU pairing and initialization can also block progress; use the next step for their details.

6. **Validate hardware.** Review reported inventory/SKU validation, health evidence and the Ready state. Record the current response. If access is denied, record the status and leave health unverified.

7. **Optional reset: remove host declarations.** Preview the expected-machine IDs and confirm the DELETE requests to repeat host declaration. Skip this step to keep the declarations for the next lesson.

## Operational guidance

Read the selected site’s Expected Rack. Reuse a matching rack and declare it only if missing. Inspect existing Expected Machines next. After a course reset, declare all hosts from the selected prepared fixture and complete the switch and power-shelf declarations before waiting for ingestion. Return for host and health reads after the connector has enrolled the complete fixture. For an already declared lab host, reuse its identity and perform discovery/validation reads. Create an Expected Machine only for a new, authorized backend host using its actual chassis serial and BMC MAC; example MACs/serials are not lab equipment. There is no POST /machine. BMC means Baseboard Management Controller: a physical service processor running management firmware, reachable independently of the host OS. A health-report 403 leaves evidence missing; resolve access or withhold admission.

## Completion evidence

A host ingestion record: expected/discovered identity, machine ID, lifecycle observations, validation and health evidence, and an admit/withhold decision.

Physical Scout validation, TPM, secure boot, erasure, GPU kernels, and benchmark results cannot be certified by these browser exercises.
