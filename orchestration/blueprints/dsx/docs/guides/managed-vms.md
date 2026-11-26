<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Managed VMs

The Visualizer's Managed VMs page lists the configured vmctl runtime's inventory,
including machines created outside this launcher. Host, DPU, BMC, control-plane,
and fabric VMs are separate records. Creation activity lists launcher jobs only.
NICo Infrastructure lists hosts discovered by the selected NICo site, so its
count can be lower than the VM count. A running VM is not necessarily a discovered
or Ready NICo machine.

VM creation copies a non-DPF managed-host group and waits for its DPU to
project the admin network through the NVUE DPU shim. DPF DPUs do not run that
shim, so the Visualizer refuses to start creation for a DPF lab (a
`manifest_file` with `nico-local-dpf-` VMs) and asks for `inventory_only: true`
instead.

For a fixed VM topology, set `inventory_only: true` under
`global.visualizer.managed_vms`. Inventory and NICo associations remain visible;
create and creation-job retry requests return HTTP 405. Use NICo or LaunchLayer to provision
an existing available host. This option does not resize or create VM groups.

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 127.0.0.1
    port: 8888
    managed_vms:
      enabled: true
      inventory_only: true
      working_directory: /absolute/path/to/lab
      runtime_directory: /run/user/1000/lab
      expected_machine_file: /absolute/path/to/lab/expected.json
      jobs_directory: /absolute/path/to/lab/jobs
```

The working directory must contain `bin/vm`, configured to access the same vmctl
state as the lab. The expected-machine file identifies the NICo site used for
association. The NICo UI's REST authentication and endpoint must also be
configured for that site. Keep lab credentials on the server.

## Inventory settings

| Parameter | Default | Meaning |
| --- | --- | --- |
| `enabled` | `false` | Enable the Managed VMs handler |
| `inventory_only` | `false` | Display inventory while disabling launcher creation and resume |
| `power_enabled` | `false` | Enable start, stop, restart, pause and resume for existing VMs, independently of creation |
| `working_directory` | Required | Absolute lab directory containing `bin/vm` |
| `runtime_directory` | Required | Absolute `XDG_RUNTIME_DIR` for the VM runtime |
| `expected_machine_file` | Required | Absolute expected-machine JSON path with site identity |
| `jobs_directory` | Required | Absolute directory for launcher job records |

Creation mode additionally requires the launcher manifest, NICo helper command,
CLI image and credentials configuration. Existing creation-mode configurations
keep their behavior when `inventory_only` is omitted.

## Power controls

Set `power_enabled: true` to manage existing VMs, including restored VMs that have
no launcher job. This can be combined with `inventory_only: true`. It does not
enable VM creation or change NICo allocation. Stop, restart and pause interrupt
the selected VM and dependent services; the page asks for confirmation.

The page offers actions for the last observed runtime state and disables them
when inventory cannot be refreshed. Each request rechecks the VM's exact ID,
name and allowed state against the configured daemon. It does not depend on
NICo being reachable. Power changes are rejected in dry-run mode.

`POST /api/managed-vms/actions` accepts JSON with `machineId`, `name` and `action`
(`start`, `stop`, `restart`, `pause` or `resume`). It requires the same origin and
the `X-Dante-VM-Token` returned by `GET /api/managed-vms`. A successful submission
returns HTTP 202; poll `powerOperations` from the GET response for completion.
Duplicate actions for the same VM and concurrent creation are rejected. Runtime
state is refreshed after completion; acceptance alone does not prove it changed.

The latest operation for each VM is saved in `jobs_directory/power-operations.json`.
Interrupted operations are reported as failed after DANTE restarts and are never
replayed automatically. Keep the development console on a trusted interface or
authenticated SSH tunnel; the origin token is not a user authentication system.
