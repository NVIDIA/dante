---
name: vmaas
description: Explain NVIDIA DSX VM lifecycle and inspect virtual instances and images.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# VMaaS

Use `../../scripts/vmaas_read.py` for virtual instances/images, `launchlayer_read.py` for requests, grants, settings and VPCs, and `nico_read.py` for NICo context. Follow [live reading](../nico/references/reading.md), including follow-ups.

Consult only the relevant [API guide](references/api.md) section and schema operation. VM launch needs tenant enablement/grants, suitable capacity/type, image, network and working controllers. Distinguish host readiness, VM provisioning, guest boot and reachability. Report missing evidence specifically. A NICo instance is not VM evidence. Use prepared access; questions authorize reads only.

Keep explanations to 150–250 words. Finish with **Resources** listing relevant [official architecture](https://docs.nvidia.com/dsx/ncp/part-1-software-reference-guide/infrastructure-as-a-service), API references actually used and verified [nico-ui links](../nico/references/ui-links.md). Show commands only when requested.
