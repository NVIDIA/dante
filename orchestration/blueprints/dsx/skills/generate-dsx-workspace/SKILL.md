---
name: generate-dsx-workspace
description: Generate and operate DSX Mirage and VM-backed DSX workspaces for deployment, warm or full teardown, redeployment, and checkpoint resume. Mirage runs the guestless workshop with host-side Incus.
---

# Generate DSX Workspaces

Use this skill for DSX Mirage and full DSX lifecycle requests. For Mirage use the dedicated routes below. The full DSX component scope is NICo,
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
host's values. The VM-backed full-deploy profile requires ARM64 Linux, MicroK8s, KVM/vhost-vsock and its documented host prerequisites. On a fresh Ubuntu 24.04 ARM64 Mirage host, the first bootstrap invocation of `deploy-nico` installs Incus from the signed Zabbly stable repository if needed and creates a directory-backed `default` pool when missing. Existing installations must support both Incus restart keys. Supply a preconfigured pool when selecting a custom pool. The default placement installs MicroK8s inside its management container.

When the Mirage profile builds StratumSIM from source, check `command -v mold` and run the configured `bazel_path` with `--version` on the ARM64 build host before starting the workflow. The Bazel version must match `.bazelversion` at the selected StratumSIM revision. On Ubuntu, `apt-get install mold` supplies the linker.

For Mirage deployments with MicroK8s in Incus, check the outer host with `sysctl vm.overcommit_memory kernel.panic kernel.panic_on_oops`. Expect `1`, `10` and `1` respectively. For paired redeployments check before starting the destroy phase. The generated deploy workspace repeats this read-only check in `stage-inputs.sh`, and the first `deploy-nico` checks again before checkout or builds. Report any mismatches so the operator can decide whether to change the host's memory and crash policy.

| Request | Generator / execution route |
| --- | --- |
| "DSX Mirage Deploy" | `--dsx-mirage-deploy` generates `deploy-dsx-mirage.yaml` for stock NICo, RMS, StratumSIM, DPF and the Mirage/Incus workshop. |
| "DSX Mirage Warm Destroy" | `--dsx-mirage-warm-destroy` generates `destroy-dsx-mirage-warm.yaml` and retains the image registry, source checkout and build caches. |
| "Do a DSX Mirage warm destroy and full Mirage deploy" | `--dsx-mirage-redeploy warm --mirage-profile <file>` generates both guestless workspaces and verifies retained native NICo images at deploy time. See the [redeployment procedure](references/redeploy.md). |
| "DSX Mirage full destroy and deploy" | `--dsx-mirage-redeploy full --mirage-profile <file>` creates the full destroy and deploy pair. |
| "DSX Mirage Full Destroy" | `--dsx-mirage-full-destroy` generates `destroy-dsx-mirage-full.yaml` and removes owned host infrastructure and build resources. |
| "Do a DSX full deploy" or "Do a full DSX deploy workflow" | `--full-dsx-deploy`; [full deployment](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-deploy.md). |
| "Do a DSX full destroy" or "Do a full DSX destroy workflow" | `--full-dsx-destroy`; [full teardown](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-destroy.md). |
| "Do a DSX warm destroy" | `--warm-dsx-destroy`; [warm teardown](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/warm-destroy.md). |
| "Do a DSX warm destroy and DSX full deploy" | `--dsx-redeploy warm`; [separate sequential workflows](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/redeploy.md). |
| "Do a DSX full destroy and DSX full deploy" | `--dsx-redeploy full`; [separate sequential workflows](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/redeploy.md). |
| "Do a DSX resume" or "Do a full DSX resume workflow" | [Resume](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-resume.md) the existing selected run or interrupted plan phase using engine checkpoints. |

DSX Mirage deploy, warm destroy and full destroy default to MicroK8s inside the Incus system container `default/dsx-management`. The generator derives a stable deployment UUID from the target hostname and remote workspace root and selects the in-container node name. For an existing rack, reuse its exact profile, UUID, storage pool and image pins. For an older host-installed cluster, set `management_cluster: {mirage_mode: false}` explicitly for its teardown. Verify the host advertises both required Incus restart keys before scheduling teardown. Use the [management placement guide](../../docs/guides/mirage-management.md) for pinned image selection, storage and UI qualification. On a fresh rack, the management host connects a standard Ethernet NIC to the learner rack’s ToR. The default Incus placement removes the management instance and both data volumes during warm and full destroy. For a custom placement, `management_cluster.delete_management_storage: true` selects this behavior. With storage deletion omitted or false, warm teardown retains the running cluster and standalone full teardown detaches its volumes. When qualifying the stock Forge handoff for a management-container profile, pass its `management_cluster.deployment_id` to `join_guestless_workers.py --management-deployment-id` alongside `--stock-forge-vip`. The Incus worker project remains `dsx-os-sim`.

When the Mirage profile selects router workers, DPF ingestion and a DPU agent image, the generator defaults the fleet's node access Secret to `<fleet>-node-access` and configures NICo with `<fleet>-bootstrap-ca`. Run the [worker bootstrap](../../docs/tasks/deploy-mirage.md#mirage-and-guestless-workload-execution) after DPF prepares the BFB. The bootstrap publishes the device bindings that Mirage uses to report each DPU boot.

For the Mirage workshop with router workers and DPF ingestion, the generator uses the profile’s `deploy-mirage.host_ssh_public_key` or creates `workshop-host-login` in the private deploy workspace. Each compute tray has four chassis roles. In an allocated paired-container deployment the enrolled Host OS (Scout) is stopped and its separate Debian tenant runs with the allocated MAC. List them with `sudo incus list --project dsx-os-sim user.dsx.workshop=<fleet> -c user.dsx.chassis:chassis,user.dsx.role:role,ns`.

Mirage routes require `--mirage-profile` with the selected fleet's task settings. Deploy takes the full-deploy source inputs and workshop equipment dataset. Teardown takes the existing remote root and the matching `destroy-mirage` target from the deploy report. Full teardown also takes the deployment's builder names. Use the generated filename stem as the workflow name. For a warm Mirage redeploy, generate both workspaces in one invocation with the combined route above. Follow the destroy completion and resource checks in `dsx-plan.json` before starting deploy. For a clean workshop cycle, verify removal of the old rack, management instance, its two volumes and exported host kubeconfig before deploy. Check retained registry images on warm destroy or removal of the owned registry and selected builders on full destroy. Record the fresh cluster and instance identities. Qualify attested registration, all workshop lessons, and all tenant assignments and hosts in the live Infra UI using the [Mirage guide](../../examples/full-deploy-inputs/mirage.md#workshop-acceptance).

For a warm Mirage pair, check the first `deploy-nico` workflow entry has
`config.build-nico-images.skip: false` and the task has
`tasks.deploy-nico.build-nico-images.reuse_retained_images: true`. The enabled
stage checks the retained registry against the full NICo source pin. Read its
result before counting a cache hit. Pass the existing live `--visualizer-port`
to the plan generator, keep each phase’s report and release the completed
runner’s port before launching the next workspace. The generated deploy README
includes the [expected YAML and runtime checks](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/full-deploy-inputs/mirage.md#fast-mirage-bring-up).

Preserve `deploy-mirage.site.provider_ipv4_cidr` from the selected site address plan on repeat deployments. The guestless workshop profile reconciles the provider block through NICo REST during site preparation. Verify that a single provider-owned block matching the configured prefix is Ready before the Day 1 IP allocation.

For repeat deployments, preserve custom simulator source and Bazel cache paths in the private profile’s `deploy-nico.build-nico-simulator-images` mapping, and any custom RMS Helm chart in `deploy-rms.chart_path`. The generator derives workshop settings from the selected site and inventory task. Before removing the old cluster, identify caller-provisioned inputs. For a site with BlueField UEFI authentication, preserve its Secret name in `deploy-stratum-sim.initial_uefi_password_secret` in the private Mirage profile. Provision that Secret from the site's credential source into the new simulator namespace after MicroK8s starts and before the simulator task runs. Check for a nonempty `password` key without printing its value. The [generated deploy guide](../../examples/full-deploy-inputs/mirage.md) covers staging and the separate post-deploy tenant qualification.

For the guestless Mirage deploy profile the generator sets the stock NICo API's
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
| `deploy-dsx-mirage.yaml` | `deploy-dsx-mirage` |
| `destroy-dsx-mirage-warm.yaml` | `destroy-dsx-mirage-warm` |
| `destroy-dsx-mirage-full.yaml` | `destroy-dsx-mirage-full` |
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
