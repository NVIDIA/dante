---
name: generate-nico-microk8s-workspace
description: Generate NICo component workspaces using DPF and the official NVIDIA BFB, or StratumSIM-only profiles. Use generate-dsx-workspace for DSX full deploy, destroy, redeploy and resume requests.
---

# Generate NICo Component Workspaces

Generate from a Dante checkout. The VM deployment uses DPF, an unchanged
checksum-pinned NVIDIA BFB, and the virtual-board flavor. It creates three host/DPU
pairs, their six BMCs, and one ToR. DPF owns DPU installation and services.

Use this compatibility entrypoint for existing NICo component profiles,
including when DANTE runs on the target host. Its historical skill name and
generated workflow names remain valid for those profiles.

For full DSX deployment, full or warm teardown, redeployment and checkpoint
resume, use [generate-dsx-workspace](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/SKILL.md).
The DSX skill owns those canonical profiles and their public workflow names.
Requests such as "Do a full DSX deploy workflow on <remote-host>" and
"Do a DSX warm destroy and DSX full deploy on <remote-host>" must use that
skill, rather than the component profiles below. Use DSX terminology in prompts
and full-stack handoffs; preserve a saved run's actual names when resuming it.

For a named NGC bundle, first follow [use-ngc-bundle](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/use-ngc-bundle/SKILL.md).
Preserve the requested tag and use the completed manifest's exact references and
compatible source inputs. The VM disk catalog contains five ARM64 images:
`host-blank`, `host-os`, `dpu-target`, `fabric`, and `bmc-arm64`.

For the separate simulator workflow, read
[StratumSIM-only workspaces](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-nico-microk8s-workspace/references/stratumsim.md) and pass
`--stratumsim-only`. Its two YAML files and simulator prerequisites remain
separate from the VM deployment.

## NICo source revision

For a selected existing workspace, retain its verified source commit when the
user asks to repeat or resume that deployment. For a new deployment without
selected inputs, use the repository's default pinned NICo commit unless the
user requests another version. Read the default from
`tasks.build-dpf.source_revision` in `blueprints/dsx/examples/images/bundle.yaml`;
keep checkout revisions, `--git-sha`/`nico_revision`, and derived image tags
aligned with that commit. A request to deploy, rebuild, or use the latest
DANTE does not authorize changing the NICo pin or selecting `main`.
For an explicitly requested NGC bundle, use its manifest's compatible NICo
commit as required by `use-ngc-bundle`.

Verify source access for the exact selected revision before replacing a stack.
For full DSX profiles, use the generated `configuration.md` and the canonical
[configuration contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/full-deploy-inputs/configuration.md).
Keep Flow values and chart paths aligned. Relative path-tagged task YAML,
including `flow_values_path`, resolves against the workflow workspace; remote
profiles must supply absolute target paths. Client-level source-relative path
support is not the task YAML path rule.

## Prepare the host

Follow the host bootstrap in
`blueprints/dsx/examples/NICO_MICROK8S_WORKSPACE.md` and the DPF prerequisites in
`blueprints/dsx/examples/NICO_DPF_WORKSPACE.md`. Use an ARM64 KVM host with an existing
single-node MicroK8s cluster, Docker, Buildx, Helmfile, SSH, and passwordless sudo
for key-only access. Reuse a working SSH key; never overwrite or copy private
keys into the workspace. Read `blueprints/dsx/examples/NICO_SPARK_LOCAL.md` when the
runner and deployment are on the same Spark.

## Generate

Resolve checkout, workspace, and SSH key paths to absolute paths. Keep the
logical workspace name independent of the target hostname.

```bash
python3 blueprints/dsx/skills/generate-nico-microk8s-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --output "$HOME/nico-workspace-2" \
  --workspace-name nico-workspace-2 \
  --target-host spark3 \
  --remote-user dt-admin \
  --ssh-key-path "$HOME/.ssh/id_ed25519" \
  --repository https://github.com/NVIDIA/infra-controller.git \
  --revision b2a72e643609a8c188d06fb31ee2781c638d6bf8 \
  --visualizer-port 8889 \
  --openapi-port 8092 \
  --kubernetes-proxy-port 18002
```

For full DSX workflows, follow the [DSX workspace skill](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/SKILL.md).

For NICo with StratumSIM only, read [StratumSIM-only workspaces](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-nico-microk8s-workspace/references/stratumsim.md)
and use `--stratumsim-only`. That mode uses separate templates and emits two
distinctly named YAML files. Do not apply the legacy three-file requirement or
VM/mock-data requirements below to that mode. Do not modify the
legacy templates, snapshot check, or existing no-VM snapshots to accommodate it.

The default emits exactly these VM workflow YAMLs and a README:

| File | Workflow |
| --- | --- |
| `dante-deploy-nico-microk8s.yaml` | `deploy-nico-microk8s` |
| `dante-destroy-nico-microk8s.yaml` | `destroy-nico-microk8s` |
| `dante-nico-microk8s.yaml` | `deploy-and-destroy-nico-microk8s` |

`--full-stack` selects the existing combined DSX application template instead.
Use `--force` only to refresh the selected workspace files. Preserve its `.env`
and unrelated files. Store credentials in the protected `.env`, outside YAML.
For component development-auth profiles, generation automatically fills missing
or empty `.env` slots with the public upstream lab values:
`NICO_DEV_CLIENT_SECRET=nico-local-secret` and `NICO_DEV_ADMIN_PASSWORD=admin`.
Nonempty existing workspace values win, then nonempty generator environment
values, then lab defaults. Verify the selected revision's realm/chart/bootstrap
matches this lab profile. For an existing customized realm, retrieve its current
matching credentials from the selected deployment/secret provider and supply them
before generation. The generator does not authenticate against Keycloak or rotate
accounts. Pass the protected `.env` through Docker's `--env-file`; preserve explicit
operator choices and coordinate legacy helper/LaunchLayer consumers before rotation. See the
[credential and endpoint contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/full-deploy-inputs/configuration.md#development-credentials-and-optional-endpoints).

MCP defaults to disabled; enable `global.visualizer.mcp.enabled` only when
requested. Prepared JSON files must be within the workspace or an explicit
approved `global.visualizer.nico_ui.prepared_files_root`. Preserve the generated
task graph when configuring these runtime settings. Retain the private sibling
`reports/.dante-private/` store for resume; keep it out of shared report bundles.

## Runtime and validation

Persist `global.block_on_exit: always` and `global.visualizer.enabled: true` in
all workspace YAMLs. For Docker bridge networking, bind the Visualizer to
`0.0.0.0` inside the container and publish its YAML port on host `127.0.0.1`.
Keep the target hostname routable from the runner for SSH and registry access.

Validate a separate copy with `global.exec_mode: dry-run` and
`tofu.iac_directory: <absolute-checkout>/iac`. Use the generated README's commands
for live deployment and teardown. Passing generation or dry-run checks does not
establish a live deployment.

Each orchestrator remains one workflow task. `--resume` uses the latest
compatible incomplete run; `--resume-report <run-id> --resume-from <task>` selects
an exact task boundary. Rerunning resumes that task from its beginning. Preserve
the recorded task order and rely on each stage's idempotency.
