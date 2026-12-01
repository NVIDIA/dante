# Inspect Sites & Hardware Inventory

Day 0 · Step 2 of 17

Confirm the prepared site and hardware inventory before the live demonstration.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Access AI Factory Lab Instances. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Discover.** Read the registered site and Site Explorer endpoints. Confirm three host/DPU pairs, one switch and one power shelf: eight separate BMC endpoints.

2. **Configure.** Use the prepared test-org provider and tenant identities and the site ID shown in the workbench. Do not rebuild the stack during this step.

3. **Register.** Compare the three Expected Machines with the selected simulator identities. Each declares one attached DPU, isDpfEnabled: true and the workshop rack association. After reset, replay their declarations rather than reusing historical IDs.

4. **Verify.** Require a terminal DSX Simulation Lab report, healthy services, authenticated DSX Services reads, and backend probes. Dry-run output and a running cursor are insufficient.

## Operational guidance

Start with read-only provider, tenant and site discovery. List every page of hosts, DPUs, Expected Machines and BMC endpoints. The StratumSIM workshop has three host/DPU pairs, one NVLink switch and one power shelf: eight BMC endpoints. Record actual counts and relationships. Do not create inventory to make a mismatched lab resemble the drawing.

## Completion evidence

A confirmed StratumSIM workshop rack on the shared DSX Services site, three host/DPU associations, one switch, one power shelf and eight BMC endpoints.

StratumSIM supplies simulated hardware and host/DPU agents. Verify every live API outcome and resulting state; guest OS boot and application execution require separate evidence.
