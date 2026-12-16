<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX workflows

Use the [generate-dsx-workspace skill](../../../blueprints/dsx/skills/generate-dsx-workspace/SKILL.md)
to build and deploy NICo, RMS, StratumSIM, DPF and the modeled vmctl stack,
tear down that stack, or resume an existing run. The generator supplies the
canonical task sequence and deployment configuration; do not assemble a task
list or patch the generated YAML by hand.

## Prompts and workflow names

Replace `<remote-host>` with the target hostname or IP. Omit the suffix when
the selected workspace already identifies the host. Requests use DSX terminology
regardless of the host's hardware brand.

| Prompt | Generator selection | Workflow |
| --- | --- | --- |
| Do a DSX OS Sim Starter Kit deployment on `<remote-host>`. | `--dsx-starter-kit-deploy` (alias for `--full-dsx-deploy`) | `deploy-dsx-full` with NICo, RMS, StratumSIM, DPF and vmctl |
| Deploy DSX OS Starter Kit DevLab on `<remote-host>` (also “DSX Devlab Deploy”). | `--dsx-devlab-deploy --devlab-rack nvl72 --devlab-profile <file>` | `deploy-dsx-devlab` with NICo, RMS, DPF and the full NVL72 DevLab rack |
| Deploy DSX OS Starter Kit DevLab with Stratum SIM on `<remote-host>`. | Add `--with-stratum-sim` to the DevLab command above | `deploy-dsx-devlab` with the same rack and services plus StratumSIM |
| DSX Devlab Warm Destroy on `<remote-host>`. | `--dsx-devlab-warm-destroy --devlab-profile <file>` | `destroy-dsx-devlab-warm` |
| Do a DSX Devlab warm destroy and full Devlab deploy on `<remote-host>`. | `--dsx-devlab-redeploy warm --devlab-profile <file>` | `destroy-dsx-devlab-warm`, then `deploy-dsx-devlab` |
| DSX Devlab Full Destroy on `<remote-host>`. | `--dsx-devlab-full-destroy --devlab-profile <file>` | `destroy-dsx-devlab-full` |
| Do a full DSX deploy workflow on `<remote-host>`. | `--full-dsx-deploy` | `deploy-dsx-full` |
| Do a full DSX destroy workflow on `<remote-host>`. | `--full-dsx-destroy` | `destroy-dsx-full` |
| Do a DSX warm destroy workflow on `<remote-host>`. | `--warm-dsx-destroy` | `destroy-dsx-warm` |
| Do a DSX warm destroy and DSX full deploy on `<remote-host>`. | `--dsx-redeploy warm` | `destroy-dsx-warm`, then a separate `deploy-dsx-full` |
| Do a DSX full destroy and DSX full deploy on `<remote-host>`. | `--dsx-redeploy full` | `destroy-dsx-full`, then a separate `deploy-dsx-full` |
| Do a full DSX resume workflow on `<remote-host>`. | Engine checkpoints in the existing workspace | The existing interrupted workflow |

Each standalone workflow's YAML filename matches its workflow name, for example
`deploy-dsx-full.yaml`. Combined requests generate `dsx-plan.json` and separate
destroy and deploy workspaces. Deployment starts only after teardown succeeds
and its resource checks pass. Resume preserves the selected report's original
filenames, task graph and completed work.

## Generate and run

Both DevLab profiles deploy NICo, RMS and DPF. Native DevLab reads the bundled NVL72 YAML. With StratumSIM enabled, StratumSIM Builder saves the bundled NVL72 design as revision one of `devlab-nvl72`. The simulator task reads that immutable revision, verifies its SHA-256 and writes `stratumsim-builder/equipment.yaml`. DevLab derives expected inventory from the export and applies it to the rack. See [Devlab deployment and Infra UI acceptance](full-deploy-inputs/devlab.md).

The current full deployment profile requires ARM64 Linux, usable KVM/vhost-vsock
and the documented host prerequisites. It configures MicroK8s and three modeled
machines. Follow the [host bootstrap instructions](NICO_MICROK8S_WORKSPACE.md#prepare-a-new-ubuntu-2204-or-2404-target-host)
and the [full deployment inputs and sequence](../../../blueprints/dsx/skills/generate-dsx-workspace/references/full-deploy.md).
The private inputs JSON records exact source revisions and verified target
settings; the equipment YAML supplies the simulator dataset. Keep credentials
outside those files.

Each generated Devlab deploy README includes the [fast bring-up configuration and verification steps](full-deploy-inputs/devlab.md#fast-devlab-bring-up). The VM-backed full-deploy workspace includes a `configuration.md` guide.
Its [canonical configuration contract](full-deploy-inputs/configuration.md)
covers the standalone Flow layout, strict values discovery, separate component
ownership, DPF operator inputs, VM cache controls, enrollment gates, time
services and checkpoint recovery used by the validated deployment. Generated
Flow paths are absolute paths on the target. Relative path-tagged task YAML
values resolve against the workflow workspace, including `flow_values_path`.

For repeat/redeploy operations, reuse the selected workspace's verified
`inputs-manifest.json` source pins, dataset and deployment identity. For a new
deployment without selected inputs, use the repository's documented default
NICo pin. Verify that every exact commit is available from its configured
repository before starting teardown. Keep explicit source selections and bundle
manifest inputs intact.

Run from the DANTE checkout with the actual target identity and existing SSH key:

```bash
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" --output /tmp/dsx-full-deploy \
  --workspace-name dsx-lab --target-host remote-host.example \
  --remote-user operator --ssh-key-path "$HOME/.ssh/id_ed25519" \
  --full-dsx-deploy \
  --full-deploy-inputs /absolute/path/to/private-inputs.json \
  --full-deploy-dataset /absolute/path/to/equipment.yaml
```

| Procedure | Parameters, sequence and execution guidance |
| --- | --- |
| Full deployment | [Build inputs, required tasks, staging and launch](../../../blueprints/dsx/skills/generate-dsx-workspace/references/full-deploy.md) |
| Full teardown | [Existing deployment identity, cleanup paths and builders](../../../blueprints/dsx/skills/generate-dsx-workspace/references/full-destroy.md) |
| Warm teardown | [Required identity and retained resources](../../../blueprints/dsx/skills/generate-dsx-workspace/references/warm-destroy.md) |
| Destroy followed by deployment | [Separate workspaces, plan parameters and success gate](../../../blueprints/dsx/skills/generate-dsx-workspace/references/redeploy.md) |
| Resume | [Run selection, partial-state checks and engine arguments](../../../blueprints/dsx/skills/generate-dsx-workspace/references/full-resume.md) |

Generation does not execute the workflow. Show the generated task list, stage
the generated DPF inputs, validate a separate dry-run copy, and launch using the
generated README. It includes target-specific mounts and Visualizer settings.
Keep `global.block_on_exit: always`, enable the Visualizer, and publish its
configured port on host loopback. Verify terminal task reports and resource
readiness before reporting completion.

## Development credentials and optional Visualizer features

Full-deploy generation automatically fills missing or empty owner-only `.env`
slots with NICo's public lab defaults: `NICO_DEV_CLIENT_SECRET=nico-local-secret`
and `NICO_DEV_ADMIN_PASSWORD=admin`. Existing nonempty workspace values win,
then nonempty generator environment values, then lab defaults. Supply matching
custom credentials for a modified account; generation does not verify Keycloak.
Pass the file through Docker's `--env-file` option. These values
configure DANTE's consumers; they do not create or rotate Keycloak credentials.
The upstream realm import and REST common Secret still supply the legacy lab
account defaults. Removing the Visualizer fallback requires explicit matching
credentials, not removal of the upstream account.

MCP discovery is opt-in through `global.visualizer.mcp.enabled: true`. Optional
prepared JSON drafts default to the workspace root; set
`global.visualizer.nico_ui.prepared_files_root` for an external approved directory.
Preserve the generated task graph when setting these runtime options.

See the [configuration contract](full-deploy-inputs/configuration.md#development-credentials-and-optional-endpoints)
for credential ownership, legacy helper/LaunchLayer compatibility, endpoint
limits and private checkpoint recovery.

## Existing component workspaces

The [NICo component guide](NICO_MICROK8S_WORKSPACE.md) and
[NICo/DPF component guide](NICO_DPF_WORKSPACE.md) document existing component
profiles and their saved workflow names. Use them for those profiles and
historical runs; use the DSX skill for full-stack requests.

Workflow naming does not change backend configuration: nested stage keys such
as `deploy-nico-microk8s` and `destroy-nico-microk8s`, and existing kubeconfig
paths, retain their runtime-defined names.
