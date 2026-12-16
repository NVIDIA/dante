---
name: setup-dsx-lab
description: Bring up the DSX Devlab workshop from a DANTE checkout on a developer laptop. Build the local runner, deploy or resume the lab on the selected ARM64 host, verify the paired site and return the workshop URL.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Set up the DSX lab

Start in the user's checkout. Follow the [laptop setup guide](references/setup.md) for the build, private inputs, deployment and readiness checks. Resolve the target and existing deployment from the supplied workspace. Ask for missing access, a target or a compatible source/profile selection when you cannot verify it from that environment.

“Deploy DSX OS Starter Kit DevLab” selects the full NVL72 container rack with NICo, RMS and DPF. “Deploy DSX OS Starter Kit DevLab with Stratum SIM” adds StratumSIM to that rack. Both use the DevLab route with vmctl disabled.

Use the sibling [generate-dsx-workspace skill](../generate-dsx-workspace/SKILL.md) for Devlab workspace generation, staging and checkpoint recovery. Select the existing-site procedure in the guide if the operator already has a paired NICo site and requests only workshop preparation.

Run the [Devlab host preflight](../generate-dsx-workspace/references/devlab-host-preflight.md) on the selected simulation host before a native rack deployment. For Spark NVL72 it includes the runtime key quota required by the 36 DPU workers.

Run the authorized setup through its completion checks. Give the operator the localhost Visualizer, Infra UI and workshop links, the target hostname, report directory and observed readiness. If Day 0 device declarations are reserved for learners, report that enrollment is waiting and identify exactly what they can open now.
