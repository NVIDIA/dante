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

Use the bundled `generate-nico-microk8s-spark-workspace` skill and its generator
script. Supply a short logical workspace name; generated Docker commands append
it to `dante-local-run` so concurrent Spark workspaces do not share a container
name:

```bash
python3 src/skills/csp/generate-nico-microk8s-spark-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --workspace-name spark1 \
  --visualizer-port 8888
```

Replace all `REPLACE_WITH_...` values after generation.

The canonical destroy path is a clean-room reset for NICo. It removes the
authoritative and generated source trees, Docker image tags below the configured
NICo repository prefix, the dedicated NICo Buildx builder and its cache,
matching legacy build cache, the MicroK8s snap and cluster storage, and the
named registry container and data volume. It preserves unrelated host files, Docker
artifacts outside that repository prefix, and all local `reports/<run-id>/`
history.

Every destroy task uses `run_when: always`. If an interrupted deployment never
created Kubernetes or an early teardown phase fails, DANTE still proceeds to
remove the NICo source trees, dedicated Buildx builder and driver containers,
MicroK8s, registry container, and registry data volume. The workflow reports
the first teardown error after attempting all cleanup stages.

If `.env` does not exist, create it with mode `0600` and only the Spark SSH
credentials:

```dotenv
SSH_USER=
SSH_PASSWORD=
```

Do not create `.env.example` or place API keys, model tokens, repository paths,
execution modes, or other settings in this file.

Set the workspace path, then run DANTE from the locally built container. Docker
loads the Spark SSH credentials from `.env`; it does not copy the file into the
image.

```bash
WORKSPACE="$PWD"

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s-spark.yaml \
  --workflow deploy-nico-microk8s-spark

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-destroy-nico-microk8s-spark.yaml \
  --workflow destroy-nico-microk8s-spark

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-nico-microk8s-spark.yaml \
  --workflow deploy-and-destroy-nico-microk8s-spark
```

Run these commands from the root of either generated Spark workspace. Each run
uses the same `dante-local-run` container name; `--rm` releases the name when
the command exits. The selected YAML owns execution mode, Visualizer settings,
and `global.block_on_exit: always`. Docker only supplies credentials, mounts the
workspace, and publishes the configured Visualizer port. Open
<http://127.0.0.1:8888> while tasks are running or after the workflow completes.
Press `Ctrl+C` when finished; Docker then removes the container. Run only one of
these commands at a time.

For an intentional dry run, change the selected YAML rather than adding Docker
environment overrides:

```yaml
global:
  exec_mode: dry-run
  block_on_exit: always
tofu:
  iac_directory: /iac
```

The generated Spark workspace is a live workspace and therefore uses
`global.exec_mode: standard` by default.

## Reports, logs, and kubeconfig

Every invocation creates one `reports/<run-id>/` directory. A run ID always
uses `YYYY-MM-DD_HH-MM-SS-<16 lowercase letters or digits>`, for example
`2025-01-01_00-00-00-08tbk0oal269avs4`. Do not prepend stage or repair labels
to it. DANTE engine logs, task output, diagnostics, and analysis remain under
that directory. The canonical NICo workflows disable the redundant dry-run
`dante-actions.jsonl` artifact in DANTE configuration.

The final `analyze-nico-run` step also captures detailed remote evidence under
`reports/<run-id>/analysis/system/`. Host facts, Docker state, NVIDIA GPU
telemetry, listening ports, and MicroK8s inventory are separated into
`environment/`, `docker/`, `gpu/`, `network/`, and `microk8s/` directories.
Best-effort collection failures are listed in
`analysis/system/archive-warnings.txt` without discarding the other files.

The deploy and combined workflows run `export-nico-kubeconfig`. Its protected
output is:

```text
reports/<run-id>/kubeconfig/nico-microk8s-spark.yaml
```

Import that file into Lens Desktop. It contains administrator credentials and
is created with owner-only (`0600`) permissions.

During a workflow, open `http://127.0.0.1:8888`. To inspect completed runs:

```bash
./src/dante/dante visualize --workspace /path/to/nico-workspace
```

The standalone `visualize` command reads existing run reports and does not
create a new report directory. The report selector is ordered by the canonical
run timestamp, newest first; an explicitly opened historical report remains
selected without being mislabeled as the latest run.

Detached visualizer stdout/stderr, when used, must be redirected to
`reports/<run-id>/visualizer/visualizer.log`; do not write
`nico-visualizer.log` at workspace root.
