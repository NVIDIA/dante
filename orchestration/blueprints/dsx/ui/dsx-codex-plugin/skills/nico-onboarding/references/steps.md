<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Guided onboarding steps and official documentation

Follow these NICo UI titles and order. Introduce each step with its chosen setting,
action, and observed state; report the verified result before advancing. Reuse
verified resources and explain completed or inapplicable steps as
the sequence advances. Request bodies and readiness gates are in
[operations](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/operations.md).

These links are the documentation catalog, not a response template. Follow
[response presentation](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md): put the
current step's guide/API and evidence links in one deduplicated bottom Resources
list. Keep question cards plain
text, with relevant links in the preceding response's Resources list. Preserve
the numbered order and documentation destinations below.

## Phase 1 · Provider foundation

**Register capacity sources.** Prepare the provider overlay and turn a hardware
manifest into a discovered Machine.

### 1. Use the registered Site

Select the existing Registered Site created by the Site Agent during deployment;
do not create a duplicate Site. Verify its connection state and capabilities.

[Site verification](https://docs.nvidia.com/infra-controller/documentation/getting-started/quick-start-guide#6-verify-your-site)
· [Site API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/site)

### 2. Create the provider root IP Block

Establish the Site overlay from which a later network allocation gives the tenant
an address range. Reuse matching Ready blocks, including blocks automatically
created by deployments that report fabric prefixes.

[IP Block guide](https://docs.nvidia.com/infra-controller/rest-api-reference/getting-started#creating-site-ip-blocks)
· [Create API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/ip-block/create-ipblock)

### 3. Declare an Expected Machine

Register the hardware identity so NICo can discover the intended machine. Obtain
required BMC credentials from a protected source; measured-boot approval remains
an operator prerequisite outside this resource workflow.

[Host ingestion guide](https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ingesting-hosts-rest-api#registering-expected-machines)
· [Create API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/expected-machine/create-expected-machine)

### 4. Verify Machine discovery

Follow the Expected Machine's linked Machine and wait for Ready or Reset before
associating it with an Instance Type. NICo discovery creates the Machine.

[Discovery lifecycle](https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ingesting-hosts-rest-api#what-happens-after-approval-ingestion-to-ready)
· [Machine API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/machine)

## Phase 2 · Provider → tenant handoff

**Grant compute and network capacity.** Establish the relationship, describe
eligible hardware, then reserve compute and network capacity separately.

### 5. Invite and accept the Tenant Account

Use the shared [tenant setup reference](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/tenant-setup.md) for
separate identity preparation, full invitation matching, and resuming Invited or
Ready accounts. Retain this step's original order and authorization boundary.

The provider invites the intended tenant organization; that tenant accepts the
invitation. Verify a Ready account before granting allocations.

[Tenant Account guide](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management#establishing-a-tenant-account)
· [Tenant Account API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/tenant-account)

### 6. Create an Instance Type

Describe a machine shape at this Site using actual hardware capabilities, or
reuse a compatible Ready type. This is the compute resource the tenant receives.

[Instance Types guide](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management#instance-types)
· [Instance Type API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/instance-type)

### 7. Associate Ready Machines

Associate eligible, unassigned Ready or Reset machines with the selected Instance
Type, then verify those exact links.

[Association guide](https://docs.nvidia.com/infra-controller/rest-api-reference/example-rest-api-workflows#assigning-instance-types-to-machines)
· [Association API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/instance-type/create-instance-type-machine-association)

### 8. Create the compute Allocation

Reserve the chosen machine count from the Instance Type for the accepted tenant.
Verify that the allocation reaches Registered.

[Compute allocation guide](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management#creating-a-compute-allocation)
· [Create API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/allocation/create-allocation)

### 9. Create the network Allocation

Reserve a child prefix from the provider root IP Block. Verify both the Registered
allocation and its derived Ready tenant block before using tenant address space.

[Network allocation guide](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management#creating-a-network-allocation)
· [Create API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/allocation/create-allocation)

## Phase 3 · Tenant workload

**Build and boot the tenant environment.** Resolve optional fabric needs before
the VPC, add address space, register a boot definition, then launch the Instance.

### Optional: Create an InfiniBand partition

When a physical InfiniBand interface is needed and supported, create or reuse its
Ready partition before launch.

[InfiniBand guide](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/infini-band/infini-band-partitioning#tenant-per-partition)
· [Create API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/infini-band-partition/create-infiniband-partition)

### Optional: Create an NVLink logical partition

When the workload needs a supported NVLink fabric, create or reuse its Ready
partition before selecting it as the VPC's default GPU partition.

[NVLink guide](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/nv-link-partitioning#creating-a-nvlink-logical-partition)
· [Create API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/nv-link-logical-partition/create-nvlink-logical-partition)

### 10. Create the VPC

Create or reuse a Ready tenant network at the selected Site. Explain available
network types using Site capabilities and the Registered allocations.

[VPC guide](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management#vpc-creation)
· [Create API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/vpc/create-vpc)

### 11. Create VPC address space

Use the derived tenant block for a Ready VPC Prefix with FNN or a Ready IPv4
Subnet with Ethernet virtualizer. For FLAT, mark this step inapplicable: launch
with `autoNetwork: true` and omit `interfaces`.

[Address-space guide](https://docs.nvidia.com/infra-controller/rest-api-reference/example-rest-api-workflows#managing-subnets-and-vpc-prefixes)
· [VPC Prefix API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/vpc-prefix/create-vpc-prefix)
· [Subnet API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/subnet/create-subnet)

### 12. Register an Operating System

Reuse a compatible Ready OS or register the user's raw iPXE boot definition from
a protected source. Explain phone-home and user-data override choices.

[Operating System guide](https://docs.nvidia.com/infra-controller/rest-api-reference/example-rest-api-workflows#managing-operating-systems)
· [Create API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/operating-system/create-operating-system)

### 13. Launch the Instance

Select the capacity source, VPC, networking and OS, then verify the returned
Instance reaches Ready. When phone-home is enabled, also verify the separate
BootCompleted status-history event before reporting confirmed boot.

[Launch guide](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management#launching-an-instance)
· [Create API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/instance/create-instance)
· [Status history API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/instance/get-instance-status-history)

## Source and link verification

Step titles, phases and documentation destinations come from Dante revision
`a91417b1468264dd2e61b50076b6568a5e5d9e35`,
`src/dsx/nico-ui/app.js` (`renderOnboarding` and the official documentation
registry). Guide/API pages and fragment targets were checked on 2026-09-16.
The IP Block guide uses the current verified fragment `#creating-site-ip-blocks`;
Dante's `#creating-site-level-ip-blocks` no longer exists. See
[source and parity notes](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/source-and-parity.md) for the execution differences.
