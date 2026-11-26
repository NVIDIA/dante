---
name: generate-dsx-workspace
description: Generate and operate host-neutral DSX full deploy, full or warm destroy, warm/full destroy followed by full deploy, and checkpoint resume workflows for NICo, RMS, StratumSIM, DPF and the modeled VM stack.
---

# Generate DSX Workspaces

Use this skill for full DSX lifecycle requests. The component scope is NICo,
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
host's values. The current full-deploy profile requires ARM64 Linux, MicroK8s,
KVM/vhost-vsock and the documented operator-owned host prerequisites.

| Request | Generator / execution route |
| --- | --- |
| "Do a DSX full deploy" or "Do a full DSX deploy workflow" | `--full-dsx-deploy`; [full deployment](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-deploy.md). |
| "Do a DSX full destroy" or "Do a full DSX destroy workflow" | `--full-dsx-destroy`; [full teardown](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-destroy.md). |
| "Do a DSX warm destroy" | `--warm-dsx-destroy`; [warm teardown](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/warm-destroy.md). |
| "Do a DSX warm destroy and DSX full deploy" | `--dsx-redeploy warm`; [separate sequential workflows](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/redeploy.md). |
| "Do a DSX full destroy and DSX full deploy" | `--dsx-redeploy full`; [separate sequential workflows](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/redeploy.md). |
| "Do a DSX resume" or "Do a full DSX resume workflow" | [Resume](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-resume.md) the existing selected run or interrupted plan phase using engine checkpoints. |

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

The full deploy generator also emits `configuration.md` from the canonical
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
