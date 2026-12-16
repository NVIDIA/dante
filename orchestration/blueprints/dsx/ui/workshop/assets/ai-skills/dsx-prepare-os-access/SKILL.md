---
name: dsx-prepare-os-access
description: "Execute the DSX Simulation Lab course step 9: Register OS Definitions & SSH Key Groups. Use when a user asks an AI agent to run this training step, perform its infrastructure workflow, or verify its live lab results. Includes pinned DSX Services API templates and a request helper."
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Register OS Definitions & SSH Key Groups

Register the ARM64 boot definition and a site-associated SSH key group. Keep both IDs for provisioning.

## Scope and inputs

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Create Tenant VPCs & Networks. Inspect existing lab state rather than repeating installation.

Execute only this requested step on the user-selected lab. Downloading the skill does not select a target or grant access. Follow the executing agent's permission rules. Reuse the authorization and scope already provided by the user. If required lab inputs are missing, collect them before dependent operations while continuing independent inspection.

## Procedure

1. Read [workflow.md](references/workflow.md), including prerequisites and completion evidence.
2. Read [api-workbench.md](references/api-workbench.md), then inspect the relevant operations in [requests.json](references/requests.json). Copy [config.example.json](references/config.example.json) to config.json, bind current lab identities and select the supported network model. Use `python3 scripts/request.py` to list calls, preview the selected call, and add `--execute` to send that one request. Save real responses with `--output` and follow the workflow dependency order. Never execute every CRUD example as a batch.
3. Inspect the iPXE template and its required parameters/artifacts first. Supply reachable, bootable ARM64 kernel/initrd artifacts and validated kernel parameters. Verify the OS is Ready and its OS list response has a Synced association with the selected site before creating an instance. Register public SSH keys only; keep private keys outside APIs and reports. Associate the key group with the correct site. For key-group PATCH, use the current version from GET. Verify retrieval from the booting machine network; an OS record alone does not prove boot or SSH.
4. Record current observations, returned resource IDs and checks in the platform ownership/evidence record. Advance only when prerequisites and actual outcomes agree.

## Reconciliation and completion

Inspect existing resources before creating new ones. Keep platform request identity, organization, tenant/site, returned IDs, resource ownership and last observed state together. The workshop uses WISB (What It Should Be) for intended inventory and WIRI (What It Really Is) for observed inventory; these mnemonics are not additional API resource types. Expected records and SKU validation remain distinct concepts. Neither an accepted request nor an Expected record proves readiness.

For asynchronous operations, poll the documented GET/task endpoint with backoff and a finite deadline (for example 5, 10, then 15 seconds, at most 10 minutes). On a timeout or lost POST response, read and reconcile by recorded identity before retrying. Do not blindly replay creates. Treat authorization failures as missing evidence. Never copy a browser rehearsal result into live evidence.

Report what was executed, actual HTTP/terminal results, resource IDs, readiness checks and any unmet capability or access requirement. A boot/access bundle: OS ID, template/artifact inputs, bootstrap settings and site-associated SSH key-group ID. Distinguish API reconciliation, guest connectivity, runtime health and application readiness. Verify guest boot and application health on a backend that runs the guest.

Do not run automatic teardown. If cleanup is requested, remove only resources recorded as owned in the Platform Database in reverse dependency order and verify completion; preserve shared infrastructure, other tenants, existing sites and backend-managed declarations.
