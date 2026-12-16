---
name: dsx-declare-tenant-network
description: "Execute the DSX Simulation Lab course step 8: Create Tenant VPCs & Networks. Use when a user asks an AI agent to run this training step, perform its infrastructure workflow, or verify its live lab results. Includes pinned DSX Services API templates and a request helper."
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Create Tenant VPCs & Networks

Create a tenant VPC and its network using the selected site model.

## Scope and inputs

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Define Instance Types & Allocate Tenant Capacity. Inspect existing lab state rather than repeating installation.

Execute only this requested step on the user-selected lab. Downloading the skill does not select a target or grant access. Follow the executing agent's permission rules. Reuse the authorization and scope already provided by the user. If required lab inputs are missing, collect them before dependent operations while continuing independent inspection.

## Procedure

1. Read [workflow.md](references/workflow.md), including prerequisites and completion evidence.
2. Read [api-workbench.md](references/api-workbench.md), then inspect the relevant operations in [requests.json](references/requests.json). Copy [config.example.json](references/config.example.json) to config.json, bind current lab identities and select the supported network model. Use `python3 scripts/request.py` to list calls, preview the selected call, and add `--execute` to send that one request. Save real responses with `--output` and follow the workflow dependency order. Never execute every CRUD example as a batch.
3. Ethernet Virtualizer is the workshop default. Read site capabilities and tenant-owned IP space before selecting a model. Create a Network Security Group using the actual tenant CIDRs and service ports, and bind its returned ID through supported fields. The stateless HTTP example permits request and reply legs within one VPC; add scoped rules for required DSX services and approved external destinations. Create the VPC and poll it to Ready. FNN uses create-vpc-prefix and vpcPrefixId; ETHERNET_VIRTUALIZER uses create-subnet and subnetId; FLAT skips both, requires autoNetwork: true and omitted interfaces/secondaryVpcIds, and needs an eligible zero-DPU/NIC-mode host with operator-created HostInband segments with no conflicting VPC binding. Shared segments may be unbound; any binding must match the requested Flat VPC. The NVL72 rack cannot run that alternative; the operator must enforce underlay routing and firewall isolation. The guided calls use Subnets; substitute VPC Prefix operations only for a supported FNN deployment. Verify policy enforcement with real allowed/denied traffic after instance attachment.
4. Record current observations, returned resource IDs and checks in the platform ownership/evidence record. Advance only when prerequisites and actual outcomes agree.

## Reconciliation and completion

Inspect existing resources before creating new ones. Keep platform request identity, organization, tenant/site, returned IDs, resource ownership and last observed state together. The workshop uses WISB (What It Should Be) for intended inventory and WIRI (What It Really Is) for observed inventory; these mnemonics are not additional API resource types. Expected records and SKU validation remain distinct concepts. Neither an accepted request nor an Expected record proves readiness.

For asynchronous operations, poll the documented GET/task endpoint with backoff and a finite deadline (for example 5, 10, then 15 seconds, at most 10 minutes). On a timeout or lost POST response, read and reconcile by recorded identity before retrying. Do not blindly replay creates. Treat authorization failures as missing evidence. Never copy a browser rehearsal result into live evidence.

Report what was executed, actual HTTP/terminal results, resource IDs, readiness checks and any unmet capability or access requirement. A VPC → prefix/subnet → interface plan, tenant CIDR and a permitted/denied traffic matrix. Distinguish API reconciliation, guest connectivity, runtime health and application readiness. Verify guest boot and application health on a backend that runs the guest.

Do not run automatic teardown. If cleanup is requested, remove only resources recorded as owned in the Platform Database in reverse dependency order and verify completion; preserve shared infrastructure, other tenants, existing sites and backend-managed declarations.
