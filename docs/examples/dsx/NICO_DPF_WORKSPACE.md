<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo with DPF on MicroK8s

For a full DSX workflow covering NICo, RMS, StratumSIM, DPF and vmctl, use
the [DSX workflow guide](DSX_WORKSPACE.md). This guide describes the existing
NICo/DPF component profile and preserves its saved workflow names.

This workspace deploys NICo with DPF on a single-node MicroK8s cluster that
it installs when absent. Its 13 VMs are a ToR plus three groups of host,
DPU, host BMC, and DPU BMC. DPF installs the DPU OS and schedules DPU services.
The workspace uses Expected Machine enrollment and DPF readiness verification;
it does not include mock data.

| File | Workflow |
| --- | --- |
| `dante-deploy-nico-microk8s.yaml` | `deploy-nico-microk8s` |
| `dante-destroy-nico-microk8s.yaml` | `destroy-nico-microk8s` |
| `dante-nico-microk8s.yaml` | `deploy-and-destroy-nico-microk8s` |

Each workflow runs the single
[`deploy-nico`](../../pages/docs/Tasks/deploy-nico.md) or
[`destroy-nico`](../../pages/docs/Tasks/destroy-nico.md) task with
`dpf_lifecycle.enabled: true`. Deploy prepares the NICo checkout, builds
service images and charts, installs or reuses MicroK8s, builds the modeled VM
artifacts on the target (`build-nico-vm-images`, then `build-nico-vm-runtime`),
and runs the `prepare-nico-dpf` stage to prepare the modeled hardware before
Core starts. Its
`deploy-nico-vms` stage completes DPF lab configuration and the BFB readiness
gate, and its `exercise-nico-machine-flow` stage registers three DPF Expected
Machines, waits for controller-driven provisioning, and verifies the
deployment. See the task pages for the exact stage order. Teardown
deregisters the machines, removes NICo services and DPF
prerequisites, then destroys the modeled VMs and restores DANTE's network
attachments. It retains MicroK8s, the registry, source checkouts, images, and
the installed VM runtime. The DPF workspace has no separate cached-deploy or
full-host-cleanup workflow.

Use a dedicated NICo site with admin `192.168.49.0/24`, OOB
`192.168.50.0/24`, and fabric `10.120.0.0/24`. The cluster must run on the VM
host. Only one modeled DPF lab can use its fixed host bridges at a time.
MicroK8s Multus is enabled when missing and retained after cleanup.

<!-- NICO_HOST_BOOTSTRAP -->

DPF additionally requires usable Helm with OCI support and passwordless sudo.
Verify `helm version --short` on the target. The `install-nico-vm-prereqs` stage installs
Skopeo for publishing the validated CNI archive to the HTTP registry.
The first image build downloads Ubuntu, Go, DOCA/HBN, and CNI inputs and can
take hours. ARM64 DPUs use emulation on x86 hosts.

## Generate the workspace

Run from the DANTE checkout on the operator workstation:

```bash
python3 src/skills/dsx/generate-nico-microk8s-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --workspace-name nico-workspace-1 \
  --target-host nico-host-1 \
  --remote-user username1 \
  --visualizer-port 8888 \
  --openapi-port 8091 \
  --kubernetes-proxy-port 18001 \
  --repository https://github.com/OWNER/infra-controller.git \
  --revision BRANCH_OR_COMMIT
```

Use `--git-sha` with a complete 40-character commit to avoid resolving a branch
or tag during generation. A full commit passed as `--revision` also avoids
remote resolution. Use the matching revision and image tag for a deployment.
The generated `.env` is mode `0600`; set `SSH_USER` to the remote login name.
The generator automatically fills missing or empty development-auth slots with
NICo's public lab defaults: `NICO_DEV_CLIENT_SECRET=nico-local-secret` and
`NICO_DEV_ADMIN_PASSWORD=admin`. Nonempty existing `.env` values take precedence,
then nonempty generator environment variables, then lab defaults. Docker receives
the file through `--env-file`; credentials stay out of generated YAML and manifests.
For a customized deployment, provide its matching values before generation.
These defaults consume the upstream lab account; they do not create or rotate it.
The generator does not verify credentials against a running Keycloak.

MCP is disabled by default; set `global.visualizer.mcp.enabled: true` only when
needed. Prepared JSON drafts must stay beneath the workspace or an explicitly
configured absolute `global.visualizer.nico_ui.prepared_files_root`, including
symlink resolution. Set these runtime options without changing the task graph.
For key authentication, pass `--ssh-key-path` and leave `SSH_PASSWORD` empty.
The key stays on the workstation and is mounted read-only into DANTE.

| Option | Default | Behavior |
| --- | --- | --- |
| `--machines` | `3` | DPF deployment requires exactly three managed hosts. |
| `--minimum-disk-gb` | `300` with DPF | Free-space floor for the remote build checkout. |

ARM64 DPF uses the native service target for both registry cache hits and
source builds, including source revisions without
`images-machine-validation-arm`. `build-nico-vm-images` and
`build-nico-vm-runtime` build the modeled VM disks, firmware, and runtime
helpers in the `install-nico-vm-prereqs` working directory, and
`prepare-nico-dpf` binds to them. Keep the build stages' `working_directory`,
`registry`, `image_tag`, `chart_version`, and `scout_binary_path` equal to
`prepare-nico-dpf`'s; the generator rejects a template where they differ. The DPF lifecycle verifies OperationalReady, Expected Machine
associations, and MachineReady; the separate machine-validation artifact is
used by other deployment families.

The generator sets the top-level `deploy-nico.dpf_lifecycle.enabled` and
`destroy-nico.dpf_lifecycle.enabled` selectors, which run the DPF stages and
select DPF teardown ordering. Each stage's own DPF behavior is switched by the
`dpf.enabled` key nested in that stage block (`build-nico-images`,
`prepare-nico-lab-config`, `deploy-nico-prerequisites`, `deploy-nico-vms`,
`exercise-nico-machine-flow`, and `destroy-nico-vms`). Service image and
chart settings live under `build-nico-images.dpf` and `prepare-nico-dpf.dpf`.
The latter also sets `pod_cidr`; its default `10.1.0.0/16` must match the
MicroK8s IPv4 pod CIDR. Hardware chart versions are pinned in the
build assets, while `dpf.chart_version` selects the four NICo service charts.

The DPF adapter starts PXE after preparing its network attachments and before
starting NICo API. It requires HTTP 200 from the exact selected BFB URL and
the ARM iPXE bootloader URL; an AMD64 host also checks its x86 bootloader URL.
These bounded HEAD requests verify that the files are served without downloading
the full images. Activation retains the prepared PXE pod so an active BFB
download is not interrupted. Guest installation and enrollment still pass
through the normal DPF readiness checks.

This ordering prevents NICo from creating a BFB while PXE is stopped. In DPF
v26.4.0, a transient BFB download error waits ten minutes before its automatic
retry. Any such wait in an earlier run belongs to deployment defect time and
remains in the raw stage timing.

Public source checkout and archive extraction use readable file and directory
permissions even when the caller uses a private `077` umask. Credential and
runtime configuration files retain the caller's mask. The PXE cache rejects
restrictive mkosi source trees and includes their permissions in its identity;
recreate an affected lab checkout before rebuilding. Previously generated
installer images with inaccessible `/usr` directories are not reused by the
corrected recipe.

To change a workspace between DPF and normal NICo, clean up with its current
configuration first, then regenerate with the other option. `--force` replaces
generated YAML and README files, so preserve any custom settings before using
it. The generator retains `.env` and `reports/`.

## Run the workflows

From the generated workspace, edit `.env` and run DANTE using a locally built
`dante-local-run:latest` image containing this version of the generator's tasks:

```bash
cd "$HOME/nico-workspace-1"
WORKSPACE="$PWD"

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s.yaml \
  --workflow deploy-nico-microk8s

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-destroy-nico-microk8s.yaml \
  --workflow destroy-nico-microk8s

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-nico-microk8s.yaml \
  --workflow deploy-and-destroy-nico-microk8s
```

The Visualizer is at `http://127.0.0.1:8888`; NICo UI and service links appear
there as the stages complete. `global.block_on_exit: always` keeps it available
until `Ctrl+C`. Close the preceding container before starting another command.

## Resume an interrupted workflow

Add `--resume` to the same deploy command to restart the recorded task from
the latest compatible failed or incomplete run. Checkpoints are recorded per
workflow task, and each workflow here contains only `deploy-nico` or
`destroy-nico`, so resume reruns that task from its first stage.
`--resume-from` accepts only workflow task names; individual stages such as
`prepare-nico-dpf` cannot be selected. Corrected task configuration is
allowed between attempts: to avoid repeating long completed stages, set
`skip: true` on their blocks (for example `deploy-nico.build-nico-images.skip:
true` once the images for the configured tag are published). Each stage owns
its idempotency. The engine owns checkpoint files under the run directory; no
extra resume configuration is needed in YAML.

DPF preparation pins its assets and inputs. Changed inputs require cleanup
before rebuilding. Retain `/home/username1/nico/vm/dpf/runtime` until cleanup
finishes: it holds the ownership records and Kubernetes restoration state.

The generated teardown keeps `destroy-nico.destroy-nico-vms.remove_vm_dir: false`, preserving
VM images and `/home/username1/nico/vm/dpf/cache`. DPF stores downloaded mkosi
packages and build artifacts there, so recreating `dpf/runtime` preserves them.
Changed inputs select a separate artifact directory while retaining package
downloads. Preparation migrates an older runtime's cache after cleanup.
Completed CNI packages are republished; the PXE builder and image exports still
run. The generated DPF teardown skips the `uninstall-nico-vm-prereqs` stage.
To remove these caches after DPF teardown, run `destroy-nico` again with
`uninstall-nico-vm-prereqs.skip: false` and
`uninstall-nico-vm-prereqs.remove_vm_dir: true`, for example through a
workflow-level `config` override. Also set `deregister-nico-machines.skip:
true` for that run, because NICo REST is already gone; the other completed
teardown stages are no-ops.

## Reports and validation

Reports and analysis stay under `reports/<run-id>/`, with identifiers in the
form `YYYY-MM-DD_HH-MM-SS-<16 lowercase ASCII letters or digits>`. The exported
kubeconfig is `reports/<run-id>/kubeconfig/nico-microk8s.yaml` with mode `0600`.

For local dry-run validation, use a copy of each generated YAML with
`global.exec_mode: dry-run`, `global.block_on_exit: always`,
`global.visualizer.enabled: true`, and `tofu.iac_directory` set to the absolute
path of this checkout's `iac` directory. Dry-run checks stage/result flow; live
DPF readiness requires deployment on the selected target.


### DPF installation

The three-file NICo component profile runs `deploy-dpf` before `deploy-nico`,
including in the combined workflow, on an existing MicroK8s cluster. The
standalone `dante-nico-dpf.yaml` template instead installs MicroK8s when absent
and lets NICo prerequisites install DPF. Both use the official NVIDIA BFB.
`deploy-dpf` uses the existing MicroK8s kubeconfig and the pinned published
DPF operator chart. Before deployment, install DPF's prerequisite controllers
(cert-manager, Kamaji, Argo CD, maintenance-operator, and NFD) and prepare
`/home/<remote-user>/nico/dpf/operator-values.yaml` and
`/home/<remote-user>/nico/dpf/cluster.yaml` on the target. The latter contains
the site's DPFOperatorConfig and DPUCluster resources. These are site inputs;
the template does not infer network interfaces or cluster VIPs. The task's
`releases` list can also install the prerequisite charts in order; see
[deploy-dpf](../../pages/docs/Tasks/deploy-dpf.md).

To install DPF yourself instead, for example on an existing cluster that
already runs DPF, add the standalone
[deploy-dpf](../../pages/docs/Tasks/deploy-dpf.md) task before `deploy-nico`
and set `NICO_SKIP_DPF: "true"` in the prerequisite stage's environment. The
full-stack templates use that arrangement and require MicroK8s and the DPF
inputs before their first deployment task.
