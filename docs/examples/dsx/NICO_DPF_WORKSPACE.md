<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo with DPF on MicroK8s

This workspace deploys the imported `nico-local-dpf` example on an existing
single-node MicroK8s cluster. Its 13 VMs are a ToR plus three groups of host,
DPU, host BMC, and DPU BMC. DPF installs the DPU OS and schedules DPU services.
The workspace uses Expected Machine enrollment and DPF readiness verification;
it does not include the normal workspace's Machine-a-Tron fleet or mock data.

| File | Workflow |
| --- | --- |
| `dante-deploy-nico-microk8s.yaml` | `deploy-nico-microk8s` |
| `dante-destroy-nico-microk8s.yaml` | `destroy-nico-microk8s` |
| `dante-nico-microk8s.yaml` | `deploy-and-destroy-nico-microk8s` |

Deploy prepares the NICo checkout, builds service images and charts, reuses
MicroK8s, and prepares the modeled hardware before Core starts.
`deploy-nico-vms` completes DPF lab configuration and the BFB readiness gate.
`exercise-nico-machine-flow` registers three DPF Expected Machines, waits for
controller-driven provisioning, and verifies the deployment. Teardown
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
Verify `helm version --short` on the target. The VM prerequisite task installs
Skopeo for publishing the validated CNI archive to the HTTP registry. Select a current vmctl binary
built from the checkout containing `examples/nico-local-dpf`; DANTE's bundled
binary predates its media support. DANTE checks that the selected binary
matches the active user daemon. The first image build downloads Ubuntu,
Go, DOCA/HBN, and CNI inputs and can take hours. ARM64 DPUs use emulation on
x86 hosts.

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
  --dpf \
  --dpf-host-arch DPF_HOST_ARCH \
  --dpf-vm-binary-path DPF_VM_BINARY_PATH \
  --repository https://github.com/OWNER/infra-controller.git \
  --revision BRANCH_OR_COMMIT
```

Use `--git-sha` with a complete 40-character commit to avoid resolving a branch
or tag during generation. A full commit passed as `--revision` also avoids
remote resolution. Use the matching revision and image tag for a deployment.
The generated `.env` is mode `0600`; set `SSH_USER` to the remote login name.
For key authentication, pass `--ssh-key-path` and leave `SSH_PASSWORD` empty.
The key stays on the workstation and is mounted read-only into DANTE.

| Option | Default | Behavior |
| --- | --- | --- |
| `--dpf` / `--no-dpf` | `--no-dpf` | Choose the DPF example or the normal NICo workspace. |
| `--dpf-vm-binary-path` | Required with DPF | Absolute target-host path to the current vmctl binary. |
| `--dpf-host-arch` | `arm64` | `arm64` selects `images-arm64`; `amd64` selects `images-all` to include x86 host PXE artifacts. DPF builds its own modeled ARM firmware. |
| `--machines` | `3` | The DPF example supports exactly three managed hosts. |
| `--force-inject` | `0` with DPF | DPF requires Expected Machine enrollment; direct injection is unavailable. |
| `--minimum-disk-gb` | `300` with DPF | Free-space floor for the remote build checkout. |

All task feature switches are nested under `dpf.enabled`. Service image and
chart settings live under `build-nico-images.dpf` and `prepare-nico-dpf.dpf`.
The latter also sets `pod_cidr`; its default `10.1.0.0/16` must match the
existing MicroK8s IPv4 pod CIDR. Hardware chart versions come from the imported
snapshot, while `dpf.chart_version` selects the four NICo service charts.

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
there as the tasks complete. `global.block_on_exit: always` keeps it available
until `Ctrl+C`. Close the preceding container before starting another command.

## Resume an interrupted workflow

Add `--resume` to the same deploy command to restart the recorded task from
the latest compatible failed or incomplete run. To select an exact boundary,
add `--resume-report <run-id> --resume-from prepare-nico-dpf` instead. The
ordered task list must remain compatible; corrected task configuration is
allowed. Each selected task reruns from its beginning and owns its idempotency.
The engine owns checkpoint files under the run directory; no extra resume
configuration is needed in YAML.

DPF preparation pins its snapshot and inputs. Changed inputs require cleanup
before rebuilding. Retain `/home/username1/nico/vm/dpf/runtime` until cleanup
finishes: it holds the ownership records and Kubernetes restoration state.

The generated teardown keeps `destroy-nico-vms.remove_vm_dir: false`, preserving
VM images and `/home/username1/nico/vm/dpf/cache`. DPF stores downloaded mkosi
packages and build artifacts there, so recreating `dpf/runtime` preserves them.
Changed inputs select a separate artifact directory while retaining package
downloads. Preparation migrates an older runtime's cache after cleanup.
Completed CNI packages are republished; the PXE builder and image exports still
run. To remove these caches, run `uninstall-nico-vm-prereqs` with
`remove_vm_dir: true` after DPF teardown.

## Reports and validation

Reports and analysis stay under `reports/<run-id>/`, with identifiers in the
form `YYYY-MM-DD_HH-MM-SS-<16 lowercase ASCII letters or digits>`. The exported
kubeconfig is `reports/<run-id>/kubeconfig/nico-microk8s.yaml` with mode `0600`.

For local dry-run validation, use a copy of each generated YAML with
`global.exec_mode: dry-run`, `global.block_on_exit: always`,
`global.visualizer.enabled: true`, and `tofu.iac_directory` set to the absolute
path of this checkout's `iac` directory. Dry-run checks task/result flow; live
DPF readiness requires deployment on the selected target.
