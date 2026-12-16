---
name: dsx-inspect-bluefield-dpus
description: "Execute the DSX Simulation Lab course step 3: Inspect BlueField DPUs & Network Interfaces. Use when a user asks an AI agent to run this training step, perform its infrastructure workflow, or verify its live lab results. Includes pinned DSX Services API templates and a request helper."
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Inspect BlueField DPUs & Network Interfaces

Match a host to its BlueField DPU and identify its management and data ports.

## Scope and inputs

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Ingest Compute Hosts. Inspect existing lab state rather than repeating installation.

Execute only this requested step on the user-selected lab. Downloading the skill does not select a target or grant access. Follow the executing agent's permission rules. Reuse the authorization and scope already provided by the user. If required lab inputs are missing, collect them before dependent operations while continuing independent inspection.

## Procedure

1. Read [workflow.md](references/workflow.md), including prerequisites and completion evidence.
2. Read [api-workbench.md](references/api-workbench.md), then inspect the relevant operations in [requests.json](references/requests.json). Copy [config.example.json](references/config.example.json) to config.json, bind current lab identities and select the supported network model. Use `python3 scripts/request.py` to list calls, preview the selected call, and add `--execute` to send that one request. Save real responses with `--output` and follow the workflow dependency order. Never execute every CRUD example as a batch.
3. Keep this step read-only: inspect site DPU inventory and the host-associated detail endpoint. Record host pairing, reported state, health, agent/software versions and interface configuration. Distinguish the BlueField BMC and DPU OS management addresses sharing the Out Of Band RJ45 connection from Port0/Port1. Record actual card and link capabilities. The DPU resource has no create/update API in this contract. Provisioning and NIC changes use a separate approved backend/DPF workflow; tenant network declaration and instance attachment belong to later steps.
4. Record current observations, returned resource IDs and checks in the platform ownership/evidence record. Advance only when prerequisites and actual outcomes agree.

## Reconciliation and completion

Inspect existing resources before creating new ones. Keep platform request identity, organization, tenant/site, returned IDs, resource ownership and last observed state together. The workshop uses WISB (What It Should Be) for intended inventory and WIRI (What It Really Is) for observed inventory; these mnemonics are not additional API resource types. Expected records and SKU validation remain distinct concepts. Neither an accepted request nor an Expected record proves readiness.

For asynchronous operations, poll the documented GET/task endpoint with backoff and a finite deadline (for example 5, 10, then 15 seconds, at most 10 minutes). On a timeout or lost POST response, read and reconcile by recorded identity before retrying. Do not blindly replay creates. Treat authorization failures as missing evidence. Never copy a browser rehearsal result into live evidence.

Report what was executed, actual HTTP/terminal results, resource IDs, readiness checks and any unmet capability or access requirement. A host/DPU relationship record, reported health and state observations, and a network interface map. Distinguish API reconciliation, guest connectivity, runtime health and application readiness. Verify guest boot and application health on a backend that runs the guest.

Do not run automatic teardown. If cleanup is requested, remove only resources recorded as owned in the Platform Database in reverse dependency order and verify completion; preserve shared infrastructure, other tenants, existing sites and backend-managed declarations.
