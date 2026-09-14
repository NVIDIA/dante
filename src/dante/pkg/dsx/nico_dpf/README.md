<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo DPF host adapter and reference inputs

`assets/reference` contains a source snapshot of the vmctl `nico-local-dpf`
example and its build dependencies. It excludes generated disks, firmware,
build outputs, caches, and vmctl's `library/nico/images` and
`library/nico/images-arm64` directories. DANTE supplies NICo images through
`build-nico-images`. The manifest records each original path and SHA-256
so changes to the example can be imported again without a Git operation.
Go inputs are stored with a `.txt` suffix; the archive restores their original
names without adding vmctl packages to DANTE's Go build.

From the DANTE repository root, refresh or check the snapshot with:

```sh
python3 src/dante/scripts/import_nico_dpf.py /path/to/vmctl
python3 src/dante/scripts/import_nico_dpf.py /path/to/vmctl --check
```

Keep DANTE runtime adapters outside `assets/reference`. The importer replaces
only snapshot files and removes obsolete files listed in the previous manifest.

This package supplies the reference archive, host adaptation scripts, and pure
path/staging helpers. The lifecycle tasks execute their own embedded scripts
through the existing SSH client. Preparation derives a manifest that removes
the reference's control-plane VM and retains 13 VMs.
The unmodified guest provisioning script is never run on the existing host;
the adapter builds only the modeled hardware and configures host attachment.

Use `prepare-nico-dpf` before deploying DPF prerequisites and Core,
`deploy-nico-vms` with `dpf.enabled: true` for VM and DPF lab setup, then
`exercise-nico-machine-flow` with `dpf.enabled: true` and `register_only: false`
for Expected Machine enrollment and readiness verification. Remove DPF
prerequisites before DPF VM cleanup.

The task scripts are in each task's `scripts/dpf.sh`: preparation validates and
stages inputs, VM deployment activates the lab and finishes setup, machine flow
observes provisioning after Expected Machine enrollment, and VM destruction
uses current cleanup scripts with the saved ownership records. SSH provides
streamed task logs and dry-run recording for those operations.
The workflow example is `docs/examples/dsx/dante-nico-dpf.yaml` at repository root.
All DPF task flags default to disabled. A current explicit vmctl runtime override
is required; DANTE's older bundled runtime lacks the reference's media support.
