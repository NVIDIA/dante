<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Provision NICo DPF Task

`provision-nico-dpf` reconciles the three modeled DPUs after
`deploy-nico-vms.dpf.enabled: true` and DPF Expected Machine enrollment.
It runs the imported example's provisioning and verification logic against
the existing MicroK8s control plane and its DPF-managed DPU cluster.

Enrollment must use `exercise-nico-machine-flow.dpf.enabled: true` with
`register_only: true`. DPF then owns DPU OS installation and service scheduling.
This task checks three OperationalReady DPUs with healthy nodes, unique OOB
node addresses, the published BFB, the immutable OVS CNI image and stable rollout,
service readiness and image tags, credentials, and modeled firmware installation
evidence. It also verifies Ready tenant nodes, connected external FMDS metrics,
the 13 running VMs, and NICo's Multus attachments. It does not perform the non-DPF
Machine power and machine-validation sequence.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip provisioning and verification. |
| `working_directory` | path | VM deployment or DPF preparation result | Remote prepared DPF workspace. |
| `dpf.enabled` | boolean | `false` | Enable provisioning and verification. |

## Example

```yaml
tasks:
  exercise-nico-machine-flow:
    working_directory: /home/ubuntu/nico/vm
    register_only: true
    dpf:
      enabled: true
  provision-nico-dpf:
    working_directory: /home/ubuntu/nico/vm
    dpf:
      enabled: true
workflows:
  enroll-and-provision-dpf:
    - exercise-nico-machine-flow
    - provision-nico-dpf
```

Run this after the site's NICo services, DPF prerequisites, and modeled VMs are
ready. The result records `working_directory`, `ready_dpus: 3`, and `verified`.
In dry-run these describe the planned result; no readiness is observed remotely.
