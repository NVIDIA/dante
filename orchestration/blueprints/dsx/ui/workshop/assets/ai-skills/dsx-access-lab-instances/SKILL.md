---
name: dsx-access-lab-instances
description: "Execute the DSX Simulation Lab course step 1: Access AI Factory Lab Instances. Use when a user asks an AI agent to run this training step, perform its infrastructure workflow, or verify its live lab results. Includes live rack selection and container shell checks."
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Access AI Factory Lab Instances

Select a running component, open its shell, and inspect it with id -u and ps.

## Scope and inputs

A deployed DSX workshop and access to its local Visualizer. The operator sets up the lab using the setup-dsx-lab skill in the DANTE checkout.

Execute only this requested step on the user-selected lab. Downloading the skill does not select a target or grant access. Follow the executing agent's permission rules. Reuse the authorization and scope already provided by the user. If required lab inputs are missing, collect them before dependent operations while continuing independent inspection.

## Procedure

1. Read [workflow.md](references/workflow.md), including prerequisites and completion evidence.
2. Use the deployed workshop rack view to inspect the container components for the selected chassis. Confirm one shell reports UID 0 and identify its processes. Record the instance identity, timestamp and observed interfaces.
3. Open the Access AI Factory Lab Instances lesson on the assigned Visualizer. Select a chassis and verify its project, instance name and live interfaces. Open one running role in a new tab. In its shell run id -u and ps, then exit. A stopped or unresolved role has no terminal.
4. Record current observations, returned resource IDs and checks in the platform ownership/evidence record. Advance only when prerequisites and actual outcomes agree.

## Reconciliation and completion

Inspect existing resources before creating new ones. Keep platform request identity, organization, tenant/site, returned IDs, resource ownership and last observed state together. The workshop uses WISB (What It Should Be) for intended inventory and WIRI (What It Really Is) for observed inventory; these mnemonics are not additional API resource types. Expected records and SKU validation remain distinct concepts. Neither an accepted request nor an Expected record proves readiness.

For asynchronous operations, poll the documented GET/task endpoint with backoff and a finite deadline (for example 5, 10, then 15 seconds, at most 10 minutes). On a timeout or lost POST response, read and reconcile by recorded identity before retrying. Do not blindly replay creates. Treat authorization failures as missing evidence. Never copy a browser rehearsal result into live evidence.

Report what was executed, actual HTTP/terminal results, resource IDs, readiness checks and any unmet capability or access requirement. Identify a chassis role, its container instance and the interfaces visible in its shell. Distinguish API reconciliation, guest connectivity, runtime health and application readiness. Verify guest boot and application health on a backend that runs the guest.

Do not run automatic teardown. If cleanup is requested, remove only resources recorded as owned in the Platform Database in reverse dependency order and verify completion; preserve shared infrastructure, other tenants, existing sites and backend-managed declarations.
