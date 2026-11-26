<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# VM launch and observation

Enable the tenant and grant sufficient pooled instance allowance in LaunchLayer.
Choose a VM instance type/profile, registered VM image and virtualized VPC. Submit
the VM request through LaunchLayer. Observe its resulting virtual-instance record
in VMaaS: instance type, provisioning phase and
readiness conditions. API acceptance is not proof of guest boot or reachability.

Verify applicable virtualization/controller, image, placement, networking and
storage dependencies before promising that a launch will succeed. A configured
type alone is insufficient; a healthy bare-metal host is not a running VM.

`nico_read.py --connection NAME inspect vms` reads virtual instances, VM images
and VM type settings through their own saved services, plus NICo site context.
The service scope is independent of NICo's site filter. An empty successful VM
list means no VMs visible in that scope. An empty successful image list means
no registered images; it does not mean the image service is undeployed.

For exact REST operations, use the [VM API guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/vmaas/references/api.md) and selected schema.
Compute API accepts requests; compute-provisioning exposes the resulting virtual
instances. They are separate services with separate endpoint contracts.
Schema origin and capture-time observations do not establish current service
configuration or health. Bare-metal request history is not needed for a current
virtual-instance inventory question.
