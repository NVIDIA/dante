<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX OS simulator on one host

This workspace runs the DSX OS simulator on one arm64 host over SSH. DANTE
stages the dsx-site assets on the host and runs their stages as root. The
global environment is `noop`: DANTE makes no infrastructure.

## Prerequisites

- An arm64 host that DANTE can reach over SSH. The SSH user must run
  `sudo -n` without a password.
- The host must pass `validate-dsx-site-host`. The default minimums are 72
  CPUs, 350 GiB of memory and 1000 GiB of free disk under `work_dir`.
- For arm64 nested KVM, Linux 6.16 or later and `kvm-arm.mode=nested` on the
  kernel command line. The task does not install a kernel or reboot the host.
- Without the host container, Ubuntu 22.04 or 24.04. With
  `host_container.enabled: true`, Ubuntu 22.04 or later and Docker on the
  host.

## Configure

1. Copy this directory into a new DANTE workspace.
2. In `dante.yaml`, set `ssh.ip_address`, `ssh.user` and `ssh.ssh_key_path`.
3. Set `registry` to the OCI repository that holds the dsx-site artifacts.
   Set it to `""` to build every artifact on the host.
4. If the registry is private, set `DSX_SITE_REGISTRY_USER` and
   `DSX_SITE_REGISTRY_TOKEN` in the environment of the DANTE process.
5. If the host runs Ubuntu 22.04 or 24.04, you can set
   `host_container.enabled` to `false`.

The site settings are in `tasks.validate-dsx-site` under the YAML anchor
`&dsx-site`. The other tasks merge them with `<<: *dsx-site`. Change them in
one place.

## Run the workflows

Run each command from the DANTE repository root:

```bash
just dante-build
.build/dsx/bin/dante execute --workspace /absolute/path/to/workspace --workflow deploy-dsx-os-sim
.build/dsx/bin/dante execute --workspace /absolute/path/to/workspace --workflow destroy-dsx-os-sim
```

| Workflow | Tasks | Result |
| --- | --- | --- |
| `deploy-dsx-os-sim` | `validate-dsx-site-host`, `deploy-dsx-site`, `validate-dsx-site` | Host checks, all bring-up stages, then the health check |
| `destroy-dsx-os-sim` | `destroy-dsx-site` | Stops the simulator. State and the artifact cache stay under `work_dir` |

`validate-dsx-site-host` writes one `PASS`, `FAIL` or `FIX` line for each host
check. With `fix: true`, it applies the settings that need no reboot.

To delete the state, set `purge: true` on `destroy-dsx-site`. To remove the
host container, set `remove_container: true`.

When you run DANTE in Docker, publish the Visualizer port with
`-p 127.0.0.1:8888:8888`.

## Dry-run

To check the workspace without a host, make a copy of `dante.yaml` and set
these values in the copy:

- `global.exec_mode: dry-run`
- `tofu.iac_directory: /absolute/path/to/dante/iac`

Keep `global.block_on_exit` and the Visualizer settings. In dry-run, the tasks
record the staging, host container and script actions and do not connect to
the host.

## Reference

- Task pages: `deploy-dsx-site`, `validate-dsx-site`, `validate-dsx-site-host`
  and `destroy-dsx-site` in `docs/pages/docs/Tasks/`.
- Package README: `src/dante/pkg/dsx/dsx_os_sim/README.md`.
