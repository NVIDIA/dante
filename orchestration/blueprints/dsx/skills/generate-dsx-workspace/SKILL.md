---
name: generate-dsx-workspace
description: Generate and operate DSX OS Sim Starter Kit (vmctl) and DSX Devlab (container workshop) workspaces for deployment, warm or full teardown, redeployment, and checkpoint resume.
---

# Generate DSX Workspaces

Use this skill for DSX Devlab and full DSX lifecycle requests. For Devlab use the dedicated routes below. The full DSX component scope is NICo,
RMS, StratumSIM, DPF and the modeled vmctl stack. Use the canonical generator
and profiles; do not reconstruct task graphs or manually patch generated task
wiring. User-requested Visualizer runtime options may be set in workspace YAML
while preserving the generated task graph.

## NICo source revision

For a repeat, redeploy or resume of a selected deployment, retain its verified
immutable source inputs and dataset, including the NICo revision in
`inputs-manifest.json`. The existing workspace identifies the version to repeat;
do not replace it merely because the repository default differs.

For a new deployment without selected workspace inputs, use the repository's
default pinned NICo commit unless the user requests another version. Read it from
`tasks.build-dpf.source_revision` in `blueprints/dsx/examples/images/bundle.yaml`;
keep checkout revisions, `--git-sha`/`nico_revision`, and derived image tags
aligned with that commit. A request to deploy, rebuild, or use the latest
DANTE does not authorize changing the NICo pin or selecting `main`.
For an explicitly requested NGC bundle, use its manifest's compatible NICo
commit as required by `use-ngc-bundle`.

Verify the selected commit against its configured source repository before
teardown. If unavailable, resolve that source/access problem rather than
silently changing the revision or removing the current stack first.

## Request routing

The `on <remote-host>` suffix accepts a hostname/IP and is optional when the
selected workspace identifies the target. An explicit target takes precedence;
ask for the host only when it is unavailable. Discover and verify that host's
SSH identity, build paths, API address and node name instead of reusing another
host's values. The VM-backed full-deploy profile requires ARM64 Linux, MicroK8s, KVM/vhost-vsock and its documented host prerequisites. On a fresh Ubuntu 24.04 ARM64 Devlab host, the first bootstrap invocation of `deploy-nico` installs the container runtime from the signed Zabbly stable repository if needed and creates a directory-backed `default` pool when missing. Existing installations must support both automatic startup and restart capabilities. Supply a preconfigured pool when selecting a custom pool. The default placement installs MicroK8s inside its management container.

When the Devlab profile builds StratumSIM from source, check `command -v mold` and run the configured `bazel_path` with `--version` on the ARM64 build host before starting the workflow. The Bazel version must match `.bazelversion` at the selected StratumSIM revision. On Ubuntu, `apt-get install mold` supplies the linker.

For Devlab deployments with MicroK8s in containers, check the outer host with `sysctl vm.overcommit_memory kernel.panic kernel.panic_on_oops`. Expect `1`, `10` and `1` respectively. For paired redeployments check before starting the destroy phase. The generated deploy workspace repeats this read-only check in `stage-inputs.sh`, and the first `deploy-nico` checks again before checkout or builds. Report any mismatches so the operator can decide whether to change the host's memory and crash policy.

For native Devlab racks, follow the [host preflight](references/devlab-host-preflight.md) before deploying and after a host reboot. On Spark NVL72, check the shared DPU workers' kernel key quota before teardown or enrollment. The lab sizing value is 12,000 keys per non-root UID.

| Request | Generator / execution route |
| --- | --- |
| "Do a DSX OS Sim Starter Kit deployment" | `--dsx-starter-kit-deploy` selects the existing `--full-dsx-deploy` workflow. It deploys NICo, RMS, StratumSIM, DPF and vmctl using `deploy-dsx-full.yaml`. |
| "Deploy DSX OS Starter Kit DevLab" or "DSX Devlab Deploy" | `--dsx-devlab-deploy --devlab-rack nvl72` deploys NICo, RMS, DPF and the full NVL72 DevLab rack. |
| "Deploy DSX OS Starter Kit DevLab with Stratum SIM" | `--dsx-devlab-deploy --devlab-rack nvl72 --with-stratum-sim` deploys the same rack and services plus StratumSIM. |
| "DSX Devlab Warm Destroy" | `--dsx-devlab-warm-destroy` generates `destroy-dsx-devlab-warm.yaml` and retains the image registry, source checkout and build caches. |
| "Do a DSX Devlab warm destroy and full Devlab deploy" | `--dsx-devlab-redeploy warm --devlab-profile <file>` generates both guestless workspaces and verifies retained native NICo images at deploy time. See the [redeployment procedure](references/redeploy.md). |
| "DSX Devlab full destroy and deploy" | `--dsx-devlab-redeploy full --devlab-profile <file>` creates the full destroy and deploy pair. |
| "DSX Devlab Full Destroy" | `--dsx-devlab-full-destroy` generates `destroy-dsx-devlab-full.yaml` and removes owned host infrastructure and build resources. |
| "Do a DSX full deploy" or "Do a full DSX deploy workflow" | `--full-dsx-deploy`; [full deployment](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-deploy.md). |
| "Do a DSX full destroy" or "Do a full DSX destroy workflow" | `--full-dsx-destroy`; [full teardown](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-destroy.md). |
| "Do a DSX warm destroy" | `--warm-dsx-destroy`; [warm teardown](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/warm-destroy.md). |
| "Do a DSX warm destroy and DSX full deploy" | `--dsx-redeploy warm`; [separate sequential workflows](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/redeploy.md). |
| "Do a DSX full destroy and DSX full deploy" | `--dsx-redeploy full`; [separate sequential workflows](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/redeploy.md). |
| "Do a DSX resume" or "Do a full DSX resume workflow" | [Resume](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-resume.md) the existing selected run or interrupted plan phase using engine checkpoints. |

Every DevLab deployment uses the full NVL72 rack. The native route reads the bundled equipment file directly. Supply the selected site's `--devlab-profile` and pinned `--full-deploy-inputs` for either DevLab prompt. The generator derives worker identities and NICo expected inventory from the authored MACs, addresses and serials. Add `--with-stratum-sim` only when requested. StratumSIM Builder saves the bundled NVL72 design as revision one of `devlab-nvl72`. The simulator task reads that immutable revision, verifies its SHA-256 and writes `stratumsim-builder/equipment.yaml`. DevLab derives expected inventory from the export and applies it to the rack. On retries the simulator task reuses revision one. An export error stops deployment before inventory preparation. For resume use the selected workspace and checkpoint.

The bundled template is [NVL72 equipment](../../devlab/container/rack-configs/nvl72/equipment.yaml). The NVL72 file describes 18 dual-DPU trays, six Ethernet switches, nine NVLink switch trays and eight power shelves. For a cutover, take the destroy target and router from the existing deployment report and check the site UUID against live NICo. Use the new equipment file for deploy. For live NVL72 qualification, verify 18 machines, nine switch trays and eight power shelves through NICo. In the workshop verify both DPU pairs on each compute tray, the six Ethernet switches, and 131 running rack components plus the management host.

DSX Devlab deploy, warm destroy and full destroy default to MicroK8s inside the system container `default/dsx-management`. The generator derives a stable deployment UUID from the target hostname and remote workspace root and selects the in-container node name. For an existing rack, reuse its exact profile, UUID, storage pool and image pins. For an older host-installed cluster, set `management_cluster: {devlab_mode: false}` explicitly for its teardown. Verify the host advertises both required automatic startup and restart capabilities before scheduling teardown. Use the [management placement guide](../../docs/guides/devlab-management.md) for pinned image selection, storage and UI qualification. On a fresh rack, the management host connects a standard Ethernet NIC to the learner rack’s ToR. The default container placement removes the management instance and both data volumes during warm and full destroy. Full destroy removes both owned volumes, workers, deployment-owned caches and the selected router and management Incus images. List any retired migration images by full fingerprint in `destroy-devlab.retire_image_fingerprints`. On warm destroy, a custom placement with `management_cluster.delete_management_storage` omitted or false retains the running cluster and volumes. When qualifying the stock Forge handoff for a management-container profile, pass its `management_cluster.deployment_id` to `join_guestless_workers.py --management-deployment-id` alongside `--stock-forge-vip`. The container worker project remains `dsx-os-sim`.

When the Devlab profile selects router workers, DPF ingestion and a DPU agent image, the generator defaults the fleet's node access Secret to `<fleet>-node-access` and configures NICo with `<fleet>-bootstrap-ca`. Run the [worker bootstrap](../../docs/tasks/deploy-devlab.md#devlab-and-guestless-workload-execution) after DPF prepares the BFB. The bootstrap publishes the device bindings that Devlab uses to report each DPU boot.

For the Devlab workshop with router workers and DPF ingestion, the generator uses the profile’s `deploy-devlab.host_ssh_public_key` or creates `workshop-host-login` in the private deploy workspace. Each tray has a host OS and BMC and one DPU OS and BMC per BlueField. In an allocated paired-container deployment the enrolled Host OS (Scout) is stopped and its separate Debian tenant runs with the allocated MAC. Inspect their identities and states in the workshop rack view.

Devlab routes require `--devlab-profile` with the selected fleet's task settings. Deploy takes the full-deploy source inputs and workshop equipment dataset. Teardown takes the existing remote root and the matching `destroy-devlab` target from the deploy report. Full teardown also takes the deployment's builder names. Follow the [full cleanup and host verification procedure](references/full-destroy.md#full-devlab-cleanup), including legacy image receipts. Use the generated filename stem as the workflow name. For a warm Devlab redeploy, generate both workspaces in one invocation with the combined route above. Follow the destroy completion and resource checks in `dsx-plan.json` before starting deploy. For a clean workshop cycle, verify removal of the old rack, management instance, its two volumes and exported host kubeconfig before deploy. Check retained registry images on warm destroy or removal of the owned registry and selected builders on full destroy. Record the fresh cluster and instance identities. For a normal developer install, complete the provisioning steps and generated readiness gates, verify the site, hosts and DPUs, and open the workshop and Infra UI. Report the install time at ready-rack handoff. For a requested qualification campaign or blueprint publication, also exercise tenant boot, all workshop lessons, and the extended test suites. Report qualification time separately. See the [DevLab acceptance guide](../../examples/full-deploy-inputs/devlab.md#workshop-acceptance).

For a warm Devlab pair, check the first `deploy-nico` workflow entry has
`config.build-nico-images.skip: false` and the task has
`tasks.deploy-nico.build-nico-images.reuse_retained_images: true`. The enabled
stage checks the retained registry against the full NICo source pin. Read its
result before counting a cache hit. Pass the existing live `--visualizer-port`
to the plan generator, keep each phase’s report and release the completed
runner’s port before launching the next workspace. The generated deploy README
includes the [expected YAML and runtime checks](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/full-deploy-inputs/devlab.md#fast-devlab-bring-up).

Preserve `deploy-devlab.site.provider_ipv4_cidr` from the selected site address plan on repeat deployments. The guestless workshop profile reconciles the provider block through NICo REST during site preparation. Verify that a single provider-owned block matching the configured prefix is Ready before the Day 1 IP allocation.

For repeat deployments, preserve custom simulator source and Bazel cache paths in the private profile’s `deploy-nico.build-nico-simulator-images` mapping, and any custom RMS Helm chart in `deploy-rms.chart_path`. The generator derives workshop settings from the selected site and inventory task. Before removing the old cluster, identify caller-provisioned inputs. For a site with BlueField UEFI authentication, preserve its Secret name in `deploy-stratum-sim.initial_uefi_password_secret` in the private Devlab profile. Provision that Secret from the site's credential source after MicroK8s starts and before the simulator or NICo Core starts, whichever comes first. The native route reads the same Secret when Core initializes the rack's site credentials. Check for a nonempty `password` key without printing its value. The [generated deploy guide](../../examples/full-deploy-inputs/devlab.md) covers staging and the separate post-deploy tenant qualification.

For the guestless Devlab deploy profile the generator sets the stock NICo API's
`machine_state_controller.dpu_wait_time` to `5s`, `machine_state_controller.controller.iteration_time`
to `10s` and `site_explorer.run_interval` to `10s`. The Core release carries the
overrides in `nico-api.extraEnv`. NICo merges these fields over the site TOML
on startup. Check the `nico-api` container environment when verifying a deployment.

Generation alone does not launch a workflow. A request to deploy, destroy or
resume authorizes the named operation. For a combined request, show both task
lists and execute destroy first; start a brand-new full-deploy workflow only
after its terminal success and resource checks. Preserve separate configs,
reports and runners. Stop on failure. Resume the incomplete phase rather than
repeating a successful destroy or starting duplicate runners.

Use the existing deployment identity for teardown and retained-input redeploys.
Reuse verified pinned inputs/dataset from its selected workspace, ask only for
missing required information, preserve the selected checkout and local changes,
and do not create a branch solely to generate workspaces. No quoted example
prompt authorizes a live action.

## Canonical interface

Entrypoint: `scripts/generate_workspace.py` from this skill directory.
Run the repository-relative command examples from `orchestration/`.
`--dante-repo` accepts either the Git checkout root or its `orchestration/` directory.

| Generated file | Workflow |
| --- | --- |
| `deploy-dsx-devlab.yaml` | `deploy-dsx-devlab` |
| `destroy-dsx-devlab-warm.yaml` | `destroy-dsx-devlab-warm` |
| `destroy-dsx-devlab-full.yaml` | `destroy-dsx-devlab-full` |
| `deploy-dsx-full.yaml` | `deploy-dsx-full` |
| `destroy-dsx-full.yaml` | `destroy-dsx-full` |
| `destroy-dsx-warm.yaml` | `destroy-dsx-warm` |
| `dsx-plan.json` | Ordered references to separate destroy/deploy workspaces; not a mixed task graph. |

Workflow templates live in `blueprints/dsx/workflows/`, with sanitized inputs and examples in `blueprints/dsx/examples/`, with DPF configuration under
`full-deploy-inputs/`. Correct those canonical inputs, regenerate and stage them
when needed. Keep existing report filenames/graphs intact for checkpoint
recovery; the new public names do not rename historical workspaces.

Use DSX terminology for workflow names, prompts and public guide links; the
[DSX workflow guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/DSX_WORKSPACE.md) is the
documentation entrypoint. Backend stage configuration keys, including
`deploy-nico-microk8s` and `destroy-nico-microk8s`, retain their runtime-defined
names. Do not rename stage keys, kubeconfig paths or the shared renderer to
change workflow terminology.

The VM-backed full deploy generator also emits `configuration.md` from the canonical
[deployment configuration contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/full-deploy-inputs/configuration.md).
Use it when reviewing Flow paths, component ownership, DPF operator values,
cache settings, readiness gates or recovery behavior. Generated Flow values and
chart paths must select the same standalone chart and use absolute target
paths. Relative path-tagged task YAML resolves against the workspace.
Keep strict values discovery, VM image rebuilding and disabled portable
artifact reuse in the canonical profile. Runtime adapter fixes require a
matching DANTE runner; generating YAML does not update an older binary.

## Runtime and evidence

Keep `global.block_on_exit: always`, Visualizer enabled and bound to `0.0.0.0`
inside workflow containers, and publish its YAML port on host `127.0.0.1`.
Mount the external SSH key read-only; protect credential environment files and
never put tokens/passwords in input manifests.
The full-deploy generator automatically fills missing/empty protected `.env`
slots with NICo's public development-lab values: `NICO_DEV_CLIENT_SECRET=nico-local-secret`
and `NICO_DEV_ADMIN_PASSWORD=admin`. Keep the Visualizer runtime's credential
defaults empty. Nonempty existing workspace values win, then nonempty generator
environment values, then lab defaults. Pass `.env` to Docker with `--env-file`.
For a standard fresh lab, no manual secret edit is needed.
These are consumer inputs, not Keycloak provisioning/rotation inputs. The selected
NICo source owns its realm import and REST common chart bootstrap defaults;
`ConfigureDevelopmentAuth` only grants roles. Before execution, inspect the selected
NICo revision's realm import, REST Secret defaults and administrator bootstrap to
confirm they match the generated lab profile. For an existing/customized realm,
obtain current credentials from that deployment or its secret provider before
teardown and supply them through the protected environment. Generation does not
validate a live Keycloak. Do not invent replacements, print private credentials,
or reintroduce a Visualizer runtime fallback.
Coordinate the REST Secret and legacy helper/LaunchLayer consumers before an
account rotation; a full DSX test does not cover a separate LaunchLayer workflow.
Regeneration preserves nonempty credentials and unrelated `.env` settings while
filling empty/missing slots; files are atomically written with mode `0600`.
Do not override block-on-exit through the environment when YAML defines it.

MCP defaults to disabled; set `global.visualizer.mcp.enabled: true` only for a
requested MCP integration and use its documented bounded discovery endpoints.
Prepared JSON drafts default to the workspace root. Set an approved absolute
`global.visualizer.nico_ui.prepared_files_root` for external drafts; do not weaken
Host/origin or symlink containment checks to make an external path work. Follow
the [credential and endpoint contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/full-deploy-inputs/configuration.md#development-credentials-and-optional-endpoints).
For checkpoint resume, retain `reports/.dante-private/` with the matching reports;
exclude that recovery store from shared evidence bundles.

Validate a separate copy with `global.exec_mode: dry-run`, the same Visualizer
and block settings, and an absolute `tofu.iac_directory` for the selected
checkout. Run the generator tests for profile changes. A successful dry-run or
running cursor is not lifecycle completion: require terminal task reports and
direct checks. Preserve failure evidence and strict enrollment/readiness gates;
do not add unrelated runtime fixes or automatically replay uncertain enrollment.

When consuming a named NGC bundle, follow the repository's use-ngc-bundle skill
first and preserve its exact manifest references and compatible source inputs.
