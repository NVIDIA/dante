# Define Instance Types & Allocate Tenant Capacity

Day 1 · Step 7 of 10

Identify the provider and tenant, select an eligible machine, and allocate compute and IP capacity.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Validate Infrastructure Inventory. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Discover.** Read the Tenant Account and eligible machines. Reuse an existing account; establish a new relationship through the account API only when needed. Record provider organization, tenant UUID and site UUID.

2. **Configure.** Name an ARM64 compute offering and describe its required capabilities. Choose the number of machines and the size of the tenant IP prefix.

3. **Register.** Create the Instance Type and associate matching machines. Create a compute Allocation with one Reserved InstanceType constraint, then select IP address space and send a second Allocation with one Reserved IPBlock constraint. Save both returned allocation IDs.

4. **Verify.** Read both allocations until Registered, then read the derived tenant IP Block. Confirm site, ownership and available capacity before declaring a VPC.

## Operational guidance

Read the current provider and tenant identities in their organization scope. Reuse the tenant account when it already exists. Read actual host capabilities, existing type associations and allocations; choose an authorized, available host. Derive the type body from inventory rather than assuming the sample CPU/memory. As provider, create the type, associate machines, then create separate Reserved compute and IP allocations, each with exactly one constraint. Use the default create-allocation body for compute, then --body references/allocation-ip.json for address space. Read each allocation until Registered and retain both IDs. As tenant, read the Ready derived tenant IP Block; the provider block ID is not the tenant-derived block ID.

## Completion evidence

A tenant → site → instance type → eligible host → allocation map, with the tenant-owned IP Block ID.

An allocation grants capacity and address space. Instance creation, OS boot and application readiness are later steps.
