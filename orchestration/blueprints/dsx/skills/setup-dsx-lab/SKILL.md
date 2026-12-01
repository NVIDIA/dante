---
name: setup-dsx-lab
description: Bring up the DSX Mirage workshop from a DANTE checkout on a developer laptop. Build the local runner, deploy or resume the lab on the selected ARM64 host, verify the paired site and return the workshop URL.
---

# Set up the DSX lab

Start in the user's checkout. Follow the [laptop setup guide](references/setup.md) for the build, private inputs, deployment and readiness checks. Resolve the target and existing deployment from the supplied workspace. Ask for missing access, a target or a compatible source/profile selection when you cannot verify it from that environment.

Use the sibling [generate-dsx-workspace skill](../generate-dsx-workspace/SKILL.md) for Mirage workspace generation, staging and checkpoint recovery. Select the existing-site procedure in the guide if the operator already has a paired NICo site and requests only workshop preparation.

Run the authorized setup through its completion checks. Give the operator the localhost Visualizer, Infra UI and workshop links, the target hostname, report directory and observed readiness. If Day 0 device declarations are reserved for learners, report that enrollment is waiting and identify exactly what they can open now.
