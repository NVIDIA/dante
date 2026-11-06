<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Full NICo, RMS and StratumSIM lab

This GitHub runner profile creates **the entire lab**, including MicroK8s, NICo,
RMS and StratumSIM. It does not require an existing NICo cluster.

Select it in [Dante DSX NICo](../../../.github/workflows/dante-dsx-nico.yml):

| Workflow choice | Result |
| --- | --- |
| `deploy-nico-rms-stratumsim` | Install the complete lab and leave it running |
| `destroy-nico-rms-stratumsim` | Remove the complete lab, including NICo and MicroK8s |
| `deploy-and-destroy-nico-rms-stratumsim` | Install, validate and remove the complete lab in one job |

The complete reviewed configurations are
[`canonical/dante-nico-rms-stratumsim.yaml`](canonical/dante-nico-rms-stratumsim.yaml)
for a dedicated host and
[`no-vm-lifecycle/dante-nico-rms-stratumsim.yaml`](no-vm-lifecycle/dante-nico-rms-stratumsim.yaml)
for `self_target`. A Go preparer composes the existing NICo lifecycle with
[`addons.yaml`](addons.yaml). Both complete configurations are checked against
committed snapshots before execution.

The canonical variant uses the DPF profile: its prerequisite stage leaves
`NICO_SKIP_DPF` unset, so NICo installs DPF. The no-VM variant disables DPF in
each selected NICo stage and keeps `NICO_SKIP_DPF: "true"`. Both keep
`NICO_SKIP_RMS: "true"`; the dedicated `deploy-rms` task owns the single RMS
deployment.

## What one run does

1. Run `deploy-nico`: check out pinned NICo source, validate the build host,
   create the local registry, pull shared NICo images and build missing images; install MicroK8s, export
   its kubeconfig, prepare NICo's lab values and install its prerequisites;
   deploy NICo Core, REST, OpenAPI, Flow and the site agent, with NICo's chart
   explicitly configured to use RMS at
   `http://rms-api-server.rack-manager.svc.cluster.local:8801`; then run the
   existing NICo machine/demo setup and validation. The dedicated-host variant
   includes the VM lifecycle; `self_target` omits VMs and expects no machines.
2. Transfer the RMS Helm chart from the runner to the new lab. When registry
   credentials are supplied, create owned image pull Secrets in both simulator
   and RMS namespaces.
3. Deploy StratumSIM, load the selected equipment, start its native listeners
   and publish stable per-device Kubernetes Services.
4. Deploy RMS with the standalone `deploy-rms` task using the staged chart.
   StratumSIM and RMS pull their configured cached images and build from pinned
   source when the registry confirms that an image is missing. Check the RMS
   rollout and TCP reachability. Additional
   Helm settings can be supplied through `deploy-rms.values` in `addons.yaml`;
   the configured namespace also determines NICo's RMS endpoint.
5. Populate the existing mock demo data.

The profile uses insecure RMS transport and memory persistence for a disposable
lab. Images and source builds must match the target's CPU architecture.
The simulator image must expose the equipment API supported by
Dante; Capsule-only images require an adapter.

## Choose where the lab runs

- **On the GitHub runner:** choose an ephemeral Linux runner with Docker,
  privileged sudo and snap support; set `self_target: true`. The workflow sets
  up loopback SSH and the NICo Helm/kubectl toolchain, then creates the cluster
  on that runner. Leave `target_host` and `remote_user` empty. Use the combined
  lifecycle for runners whose lifetime ends with the job. NICo service images
  are built for the runner's native `amd64` or `arm64` architecture; this profile
  omits VM boot and machine-validation images. It retains strict workload and
  stability checks, then probes REST `/readyz` through the existing loopback
  forward instead of requiring a populated managed-machine topology.
- **On a dedicated host:** leave `self_target: false`; set `target_host` and
  `remote_user`, and configure `SSH_USER` / `SSH_PASSWORD` repository secrets.
  The runner must reach that host over SSH. The host needs the existing NICo
  build-host prerequisites: Linux, sudo, Docker, Git, Make, Helm, helmfile and
  kubectl; the VM variant additionally needs hardware virtualization. MicroK8s
  and all application services are created by the workflow.

Use a host dedicated to this Dante lab: full destroy resets/removes MicroK8s,
removes the registry and deletes the generated NICo source/build artifacts.

## Configure GitHub inputs

Keep the workflow's pinned NICo `repository` and `revision` unless you have
validated another revision. They apply to this full profile, along with
`git_sha`, `disk_floor_gb` for `self_target`, and the job timeout.

Set these repository variables:

| Variable | Meaning |
| --- | --- |
| `DSX_RMS_REPOSITORY` | RMS source repository in `owner/repo` form; its `helm/` directory is packaged automatically |
| `DSX_RMS_REVISION` | Full 40-character commit SHA for that chart checkout |
| `DSX_STRATUM_REPOSITORY` | Optional Stratum source Git URL; defaults to the documented Stratum GitLab repository |
| `DSX_STRATUM_REVISION` | Full Stratum commit matching the selected simulator image; required for custom image versions |
| `DSX_RMS_IMAGE_REPOSITORY` | Published RMS image repository, without tag |
| `DSX_RMS_IMAGE_TAG` | Versioned RMS image tag compatible with that chart |
| `DSX_STRATUMSIM_IMAGE` | Versioned equipment-API simulator image |
| `DSX_STRATUMSIM_RACKS` | Optional comma-separated rack labels; empty selects the first sorted rack, `*` selects all |
| `DSX_STRATUMSIM_DATASET_FILE` | Optional absolute equipment YAML path on the runner, as an alternative to the dataset secret below |
| `DSX_KUBECONFIG_PATH` | Optional absolute remote path for the kubeconfig the workflow creates; defaults to `/home/<remote_user>/.kube/config` |

Set these secrets as needed:

| Secret | Meaning |
| --- | --- |
| `DSX_RMS_SOURCE_TOKEN` | Read access to a private RMS source repository when the workflow's normal token cannot access it |
| `DSX_NVCR_KEY` | Optional NVCR Docker credential for the runner and target; both must already be authenticated when absent |
| `DSX_STRATUMSIM_DATASET_YAML` | Equipment YAML contents, allowing a fresh runner to start without a pre-staged file; provide exactly one of this secret or `DSX_STRATUMSIM_DATASET_FILE` |
| `DSX_SIM_REGISTRY_CONFIG_JSON` | Optional Docker config JSON containing `auths` for the RMS and StratumSIM registries; creates pull Secrets automatically |
| `SSH_USER`, `SSH_PASSWORD` | Required for a separate target; `self_target` uses its generated SSH key |

The existing NICo build credentials, such as `REGISTRY_PULL_USERNAME`,
`REGISTRY_PULL_SECRET`, `DOCKER_LOGIN` and `DOCKER_PAT`, retain their existing
roles. They are separate from the Kubernetes image pull credentials above.
Large datasets can use the runner-file option when unsuitable for a GitHub secret.

The image repository and tag variables are recorded as per-image overrides in
`image_registry`, so a cached hit uses the requested reference. A missing image
builds the explicitly configured source revision. Custom tags require matching
`DSX_STRATUM_REVISION` and `DSX_RMS_REVISION`; the preparer only supplies a known
default revision when the tag already matches that revision. Digest-only image
inputs are rejected for this publication path because a missing digest cannot
be recreated as a publication tag. Source access is required only when an image
or its independently staged chart must be built or fetched.

The workflow fetches the pinned RMS source, validates the real chart's rendering
with the Helm values contract tests, and packages its chart on the runner. These
checks cover inline overrides, disposable memory storage, TLS and external
database settings before any remote deployment. They do not exercise live RMS
RPCs. No pre-existing RMS checkout or Kubernetes Secret is required on the target.
The equipment file, chart archive and optional registry JSON are staged privately
inside the job workspace. Reports are uploaded; these input files and exported
kubeconfigs are excluded.

Prepared workspaces created with the former `deploy-nico-rms` task names must
be regenerated in a new workspace. Keep the old workspace for teardown with
the Dante version that created it; do not discard its target configuration.
The new profile preserves the existing Helm release and Service defaults.

## Dispatch and cleanup

In **Actions → Dante DSX NICo → Run workflow**, choose the branch containing
this profile and one of its three workflow choices. Start with `exec_mode:
dry-run` to validate configuration and task ordering. Choose `standard` to run
the installation. Dry run does not create the cluster or prove image pulls,
SSH reachability or device compatibility.

Destroy first runs `destroy-nico` with `phase: applications`: it deregisters
machines while NICo is available, removes VMs, and uninstalls NICo's releases.
The standalone `destroy-rms` and `destroy-stratum-sim` tasks then remove their
services while the cluster remains available. Finally, `destroy-nico` with
`phase: infrastructure` removes prerequisites, lab files, MicroK8s and build
resources. The two NICo phases share the existing teardown implementation and
retain the application cleanup results in the final report.

The profile keeps `destroy-rms.clients_detached: false`, so RMS removal checks
that its NICo callers have actually stopped. Destructive steps stop after any
teardown failure: unsuccessful NICo removal prevents RMS uninstall, and a failed
RMS or simulator uninstall prevents cluster reset. Diagnostic/report stages
still run inside each NICo phase.

For a failure before MicroK8s was installed, the RMS and simulator cleanup tasks
verify that its snap installation/data paths are absent and skip Kubernetes
operations, allowing source/build/registry cleanup to proceed. An installed but
unreachable cluster is an error and keeps the destructive tail stopped.

With `destroy_on_failure: true`, Actions attempts a separate destroy invocation
using the exact prepared configuration. It skips cleanup if deployment execution
never started. Cleanup is best effort after cancellation or runner loss; rerun
the full destroy workflow on the same target/settings if needed. A self-target
job cannot clean up a different, already-discarded runner.

## What deployment validation proves

This is an end-to-end **installation and teardown** workflow. It connects NICo
to RMS and publishes simulator endpoints. It does not automatically enroll the
StratumSIM dataset as NICo inventory or reproduce the example repositories'
protocol adapters. NICo's baseline machine validation covers its existing
VM setup; it is not a NICo → RMS → StratumSIM device-action test.
See the [integration example](../../../docs/examples/dsx/rms-stratumsim/README.md)
for device enrollment and protocol compatibility checks.

## Validate changes to this profile

```bash
ci/check-rms-stratumsim-workspace.sh
# After an intentional graph/settings change, review the resulting snapshot diff:
ci/check-rms-stratumsim-workspace.sh --update-snapshots
```

The check verifies both snapshots, dry-runs all three lifecycles for both target
modes, exercises configuration reuse after source artifacts disappear, and checks
failure-cleanup routing. It also runs in **Dante Validate Workspaces**.
