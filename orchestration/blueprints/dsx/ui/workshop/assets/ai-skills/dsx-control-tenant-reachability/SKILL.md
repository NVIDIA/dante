---
name: dsx-control-tenant-reachability
description: "Execute the DSX Simulation Lab course step 14: Control Tenant Service & External Access. Use when a user asks an AI agent to run this training step, perform its infrastructure workflow, or verify its live lab results. Includes read-only DSX Services templates and a version-gated routing runbook."
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Control Tenant Service & External Access

Explain same-VPC forwarding, security rules, VPC isolation and the optional external interconnect.

## Scope and inputs

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Extend the Admin Overlay Across the Fabric. Inspect existing lab state rather than repeating installation.

Execute only this requested step on the user-selected lab. Downloading the skill does not select a target or grant access. Follow the executing agent's permission rules. Reuse the authorization and scope already provided by the user. If required lab inputs are missing, collect them before dependent operations while continuing independent inspection.

## Procedure

1. Read [workflow.md](references/workflow.md), including prerequisites and completion evidence.
2. Read [api-workbench.md](references/api-workbench.md), then inspect the relevant operations in [requests.json](references/requests.json). Copy [config.example.json](references/config.example.json) to config.json, bind current lab identities and select the supported network model. Use `python3 scripts/request.py` to list calls, preview the selected call, and add `--execute` to send that one request. Save real responses with `--output` and follow the workflow dependency order. Never execute every CRUD example as a batch. Follow [the NVL72 east-west exercise](references/networking/east-west.md) for the address map, instance prerequisites and packet tests. The Day 2 request helper contains GET operations only. Use the Day 1 workbench and the deployed contract for the exercise-owned allocation/instance/NSG changes. External access can use an approved customer endpoint; no network emulator is required. Record live packet evidence separately from browser previews.
3. Select three allocated instances from the NVL72 rack. Place two in VPC A and one in VPC B under one tenant. Map addresses and forwarding first. The linked HTTP/security exercise is optional; customer network emulation is not a prerequisite. The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.
4. Record current observations, returned resource IDs and checks in the platform ownership/evidence record. Advance only when prerequisites and actual outcomes agree.

## Reconciliation and completion

Inspect existing resources before creating new ones. Keep platform request identity, organization, tenant/site, returned IDs, resource ownership and last observed state together. The workshop uses WISB (What It Should Be) for intended inventory and WIRI (What It Really Is) for observed inventory; these mnemonics are not additional API resource types. Expected records and SKU validation remain distinct concepts. Neither an accepted request nor an Expected record proves readiness.

For asynchronous operations, poll the documented GET/task endpoint with backoff and a finite deadline (for example 5, 10, then 15 seconds, at most 10 minutes). On a timeout or lost POST response, read and reconcile by recorded identity before retrying. Do not blindly replay creates. Treat authorization failures as missing evidence. Never copy a browser rehearsal result into live evidence.

Report what was executed, actual HTTP/terminal results, resource IDs, readiness checks and any unmet capability or access requirement. An address map and expected same-VPC, security-policy and separate-VPC outcomes; optional packet observations are recorded separately. Distinguish API reconciliation, guest connectivity, runtime health and application readiness. Topology explanations and API reads do not establish packet forwarding. Optional packet tests need running guests and actual DPU/fabric evidence.

Do not run automatic teardown. If cleanup is requested, remove only resources recorded as owned in the Platform Database in reverse dependency order and verify completion; preserve shared infrastructure, other tenants, existing sites and backend-managed declarations.
