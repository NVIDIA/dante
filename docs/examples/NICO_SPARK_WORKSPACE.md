<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo MicroK8s Spark workspace

The workspace runs DANTE on the operator's Mac and uses DANTE's SSH client for
NICo build, MicroK8s deployment, validation, diagnostics, and cleanup on the
Spark. DANTE itself does not run on the Spark.

## Canonical workflow files

The generated workspace contains exactly these three workflow YAML files:

| File | Workflow | Purpose |
|---|---|---|
| `dante-deploy-nico-microk8s-spark.yaml` | `deploy-nico-microk8s-spark` | Build, deploy, diagnose, validate, analyze, and export kubeconfig |
| `dante-destroy-nico-microk8s-spark.yaml` | `destroy-nico-microk8s-spark` | Remove NICo workloads, source trees, scoped images, the MicroK8s snap, and local registry data, then analyze |
| `dante-nico-microk8s-spark.yaml` | `deploy-and-destroy-nico-microk8s-spark` | Run the complete deploy-and-destroy lifecycle |

Do not create alternate `dante.yaml`, `dante-deploy-only.yaml`, reinstall
workflows, or pre-MicroK8s backups in the workspace root. Git history and the
templates in this directory are the source of truth.

## Generate the workspace

Use the bundled `generate-nico-microk8s-spark-workspace` skill, or copy the
three canonical YAML files and this README into an empty workspace. Replace all
`REPLACE_WITH_...` values.

The canonical destroy path is a clean-room reset for NICo. It removes the
authoritative and generated source trees, Docker image tags below the configured
NICo repository prefix, the dedicated NICo Buildx builder and its cache,
matching legacy build cache, the MicroK8s snap and cluster storage, and the
named registry container and data volume. It preserves unrelated host files, Docker
artifacts outside that repository prefix, and all local `reports/<run-id>/`
history.

If `.env` does not exist, create it with mode `0600` and only the Spark SSH
credentials:

```dotenv
SSH_USER=
SSH_PASSWORD=
```

Do not create `.env.example` or place API keys, model tokens, repository paths,
execution modes, or other settings in this file.

Source `.env`, then invoke DANTE directly:

```bash
set -a
source /path/to/nico-workspace/.env
set +a

export DANTE_GLOBAL_BLOCKONEXIT=never

/path/to/dante/src/dante/dante execute \
  --workspace /path/to/nico-workspace \
  --config dante-deploy-nico-microk8s-spark.yaml \
  --workflow deploy-nico-microk8s-spark

/path/to/dante/src/dante/dante execute \
  --workspace /path/to/nico-workspace \
  --config dante-destroy-nico-microk8s-spark.yaml \
  --workflow destroy-nico-microk8s-spark

/path/to/dante/src/dante/dante execute \
  --workspace /path/to/nico-workspace \
  --config dante-nico-microk8s-spark.yaml \
  --workflow deploy-and-destroy-nico-microk8s-spark
```

For dry-run, also set:

```bash
export DANTE_GLOBAL_EXECUTIONMODE=dry-run
export DANTE_TOFU_IACDIRECTORY=/path/to/dante/iac
```

## Reports, logs, and kubeconfig

Every invocation creates one `reports/<run-id>/` directory. A run ID always
uses `YYYY-MM-DD_HH-MM-SS-<16 lowercase letters or digits>`, for example
`2025-01-01_00-00-00-08tbk0oal269avs4`. Do not prepend stage or repair labels
to it. DANTE engine logs, task output, diagnostics, and analysis remain under
that directory. The canonical NICo workflows disable the redundant dry-run
`dante-actions.jsonl` artifact in DANTE configuration.

The deploy and combined workflows run `export-nico-kubeconfig`. Its protected
output is:

```text
reports/<run-id>/kubeconfig/nico-microk8s-spark.yaml
```

Import that file into Lens Desktop. It contains administrator credentials and
is created with owner-only (`0600`) permissions.

During a workflow, open `http://127.0.0.1:8888`. To inspect completed runs:

```bash
export DANTE_GLOBAL_BLOCKONEXIT=never
./src/dante/dante visualize --workspace /path/to/nico-workspace
```

The standalone `visualize` command reads existing run reports and does not
create a new report directory. The report selector is ordered by the canonical
run timestamp, newest first; an explicitly opened historical report remains
selected without being mislabeled as the latest run.

Detached visualizer stdout/stderr, when used, must be redirected to
`reports/<run-id>/visualizer/visualizer.log`; do not write
`nico-visualizer.log` at workspace root.
