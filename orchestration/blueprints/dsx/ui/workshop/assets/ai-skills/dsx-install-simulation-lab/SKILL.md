---
name: dsx-install-simulation-lab
description: "Execute the DSX Simulation Lab course step 1: Install the Simulation Lab. Use when a user asks an AI agent to run this training step, perform its infrastructure workflow, or verify its live lab results. Includes installation commands and readiness checks."
---

# Install the Simulation Lab

Prepare the StratumSIM rack on the DSX Services site paired with Mirage. The workshop rack contains three hosts, one BlueField DPU per host, one NVLink switch and one power shelf.

## Scope and inputs

Instructor-approved source access and revisions, supported equipment dataset, operator tools, and a dedicated ARM64 target with SSH/sudo.

Execute only this requested step on the user-selected lab. Downloading the skill does not select a target or grant access. Follow the executing agent's permission rules. Reuse the authorization and scope already provided by the user. If required lab inputs are missing, collect them before dependent operations while continuing independent inspection.

## Procedure

1. Read [workflow.md](references/workflow.md), including prerequisites and completion evidence.
2. Read [install-commands.md](references/install-commands.md) for the five command stages and their checks. Review [install-settings.example.json](references/install-settings.example.json) to collect inputs. Replace every placeholder in the command blocks, then run the stages in order in the approved source checkout. Use the actual source guide for host preparation. Edit the protected .env through the agent file tools instead of launching the interactive vi command. Start the foreground Docker runner in a persistent PTY session, keep it open and use a second terminal for verification. Commands are the same defaults as the course Build & run panel; downloaded bundles do not include browser-entered settings.
3. Use a dedicated ARM64 target and a new workspace. Read the approved source-stack guide before running commands. Fill every source revision, target, dataset and SSH path. Run workshop-start and keep its runner open while completing the Day 0 device declarations. A built image, running cursor or HTTP 200 does not establish terminal deployment success.
4. Record current observations, returned resource IDs and checks in the platform ownership/evidence record. Advance only when prerequisites and actual outcomes agree.

## Reconciliation and completion

Inspect existing resources before creating new ones. Keep platform request identity, organization, tenant/site, returned IDs, resource ownership and last observed state together. The workshop uses WISB (What It Should Be) for intended inventory and WIRI (What It Really Is) for observed inventory; these mnemonics are not additional API resource types. Expected records and SKU validation remain distinct concepts. Neither an accepted request nor an Expected record proves readiness.

For asynchronous operations, poll the documented GET/task endpoint with backoff and a finite deadline (for example 5, 10, then 15 seconds, at most 10 minutes). On a timeout or lost POST response, read and reconcile by recorded identity before retrying. Do not blindly replay creates. Treat authorization failures as missing evidence. Never copy a browser rehearsal result into live evidence.

Report what was executed, actual HTTP/terminal results, resource IDs, readiness checks and any unmet capability or access requirement. A built DSX Simulation Lab image, a reviewed workspace, a running Visualizer and a verified lab ready for the hardware steps. Distinguish API reconciliation, guest connectivity, runtime health and application readiness. StratumSIM-only work cannot establish executable guest/application success.

Do not run automatic teardown. If cleanup is requested, remove only resources recorded as owned in the Platform Database in reverse dependency order and verify completion; preserve shared infrastructure, other tenants, existing sites and backend-managed declarations.
