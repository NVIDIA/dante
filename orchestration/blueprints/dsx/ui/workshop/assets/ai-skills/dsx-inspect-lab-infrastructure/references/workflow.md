# Inspect Sites & Hardware Inventory

Day 0 · Step 2 of 17

Confirm the prepared site and hardware inventory before the live demonstration.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Access AI Factory Lab Instances. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Discover.** Read the site list, confirm the workshop site is registered and online, then list its Site Explorer endpoints. Match the BMC addresses to the selected equipment profile.

2. **Configure.** Use the prepared test-org provider and tenant identities and the site ID shown in the workbench. Do not rebuild the stack during this step.

3. **Declare expected rack.** Check for an existing Expected Rack. If it is missing, submit the rack ID and name from the selected equipment profile. DSX Services derives the profile from the prepared rack group. The next lesson declares the hosts.

4. **Verify.** Require a terminal DSX Simulation Lab report, healthy services, authenticated DSX Services reads, and backend probes. Dry-run output and a running cursor are insufficient.

## Operational guidance

Start with read-only provider, tenant and site discovery. List every page of hosts, DPUs, Expected Machines and BMC endpoints. Match the returned endpoints to the selected equipment profile. Read Expected Racks for the selected site. If the prepared rack ID is absent and the learner authorizes the declaration, submit its site ID, rack ID and name. Continue with the existing record when it matches. NICo derives the rack profile from the prepared rack group.

## Completion evidence

The registered workshop site, its discovered BMC endpoints, and the expected rack for the selected equipment profile.

The lab models hardware for the selected site. Verify every live API outcome and resulting state; guest OS boot and application execution require separate evidence.
