---
name: dsx-change-routing-policy
description: "Execute the DSX Simulation Lab course step 15: Change Routing Policy & Plan Rollback. Use when a user asks an AI agent to run this training step, perform its infrastructure workflow, or verify its live lab results. Includes read-only DSX Services templates and a version-gated routing runbook."
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Change Routing Policy & Plan Rollback

Explain the requirements, impact and reversal of a supported DSX routing-policy change.

## Scope and inputs

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Control Tenant Service & External Access. Inspect existing lab state rather than repeating installation.

Execute only this requested step on the user-selected lab. Downloading the skill does not select a target or grant access. Follow the executing agent's permission rules. Reuse the authorization and scope already provided by the user. If required lab inputs are missing, collect them before dependent operations while continuing independent inspection.

## Procedure

1. Read [workflow.md](references/workflow.md), including prerequisites and completion evidence.
2. Read [api-workbench.md](references/api-workbench.md), then inspect the relevant operations in [requests.json](references/requests.json). Copy [config.example.json](references/config.example.json) to config.json, bind current lab identities and select the supported network model. Use `python3 scripts/request.py` to list calls, preview the selected call, and add `--execute` to send that one request. Save real responses with `--output` and follow the workflow dependency order. Never execute every CRUD example as a batch. Read [topology-runbook.md](references/topology-runbook.md). Explain the topology, map the customer interconnect agreement to DSX settings, and use the bundled GET operations only for requested live inspection. No gateway deployment is required. The manual Linux reference is optional; execute it only when separately requested. Newer profile mutations remain release-gated and absent from requests.json.
3. Record existing DSX ownership and routing state, match the customer agreement, and plan one change and its inverse. Keep newer profile mutations and inactive-VNI release gated by the deployed contract. The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.
4. Record current observations, returned resource IDs and checks in the platform ownership/evidence record. Advance only when prerequisites and actual outcomes agree.

## Reconciliation and completion

Inspect existing resources before creating new ones. Keep platform request identity, organization, tenant/site, returned IDs, resource ownership and last observed state together. The workshop uses WISB (What It Should Be) for intended inventory and WIRI (What It Really Is) for observed inventory; these mnemonics are not additional API resource types. Expected records and SKU validation remain distinct concepts. Neither an accepted request nor an Expected record proves readiness.

For asynchronous operations, poll the documented GET/task endpoint with backoff and a finite deadline (for example 5, 10, then 15 seconds, at most 10 minutes). On a timeout or lost POST response, read and reconcile by recorded identity before retrying. Do not blindly replay creates. Treat authorization failures as missing evidence. Never copy a browser rehearsal result into live evidence.

Report what was executed, actual HTTP/terminal results, resource IDs, readiness checks and any unmet capability or access requirement. A change plan with the DSX setting, customer interconnect dependency, release eligibility and reversal/convergence checks. Distinguish API reconciliation, guest connectivity, runtime health and application readiness. Topology explanations and API reads do not establish packet forwarding. Optional packet tests need running guests and actual DPU/fabric evidence.

Do not run automatic teardown. If cleanup is requested, remove only resources recorded as owned in the Platform Database in reverse dependency order and verify completion; preserve shared infrastructure, other tenants, existing sites and backend-managed declarations.
