# DSX blueprint

Devlab is a blueprint that developers can use to set up an InfraSim simulation environment using containers. The DSX blueprint offers two ways to run a simulated AI factory rack. Choose Devlab for hands-on training and interactive development on one host, or Vmctl for automated tests that exercise VM boot, enrollment and recovery.

## Devlab for workshops and single-host development

![Devlab deployment workflow showing DSX services, rack provisioning and direct connections to the containerized rack](assets/dante_dsx_nico_workflow_devlab.jpeg)

Devlab turns one Linux host into a training workshop and a real-time DSX development environment. It provisions the rack from equipment inventory. Each of the 18 NVL72 compute trays has a host OS and BMC plus two BlueFields, each with its own OS and BMC. NICo sends Redfish requests to the BMCs, while Scout and the DPU agent register directly with NICo.

In a workshop, learners can follow discovery and enrollment in the UI, then open a shell in a component to inspect its processes and logs. During development, an engineer can change a service, rebuild and redeploy that component, and observe how the running rack responds. [Developer workshop](guides/developer-workshop.md) · [Devlab deployment guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/full-deploy-inputs/devlab.md)

### Before launching either option

Run the examples from `orchestration/` on the machine hosting Docker. Build and load the DSX runner once.

```sh
just container-blueprint dsx
just load-blueprint dsx
```

Set these shell variables for the option you are launching.

| Variable | Value |
| --- | --- |
| `TARGET_HOST`, `REMOTE_USER` | ARM64 Linux hostname and login reachable from both your shell and the runner. |
| `SSH_KEY` | Absolute path to the SSH private key. The runner mounts it read-only. |
| `SOURCE_INPUTS_JSON` | Private JSON with pinned source revisions and target settings. |
| `WORKSPACE` | Fresh absolute directory outside the checkout, separate for each deployment. |
| `VISUALIZER_PORT` | Available localhost port for the workflow UI. |

[Runner setup](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/setup-dsx-lab/references/setup.md#2-build-the-local-runner) · [Source input fields](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-deploy.md#inputs-and-generation)

### Launch Devlab

“Deploy DSX OS Starter Kit DevLab” runs NICo, RMS, DPF and the full NVL72 DevLab rack. For “Deploy DSX OS Starter Kit DevLab with Stratum SIM”, add `--with-stratum-sim` to the command below and provide `stratum_repository`, `stratum_revision` and `bazel_path` in the source inputs. Both selections run the guestless DevLab workflow with vmctl disabled.

Set `DEVLAB_PROFILE` to the private fleet YAML for the NVL72 workshop. Native DevLab uses the bundled NVL72 equipment. With StratumSIM enabled, StratumSIM Builder saves the bundled NVL72 design as revision one of `devlab-nvl72`. The simulator task reads that immutable revision, verifies its SHA-256 and writes `stratumsim-builder/equipment.yaml`. DevLab derives expected inventory from the export and applies it to the rack. [Devlab host prerequisites and workspace setup](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/setup-dsx-lab/references/setup.md#3-generate-and-stage-the-workspace)

```sh
umask 077
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --dsx-devlab-deploy --devlab-rack nvl72 --devlab-profile "$DEVLAB_PROFILE" \
  --full-deploy-inputs "$SOURCE_INPUTS_JSON" --workspace-name devlab-workshop \
  --output "$WORKSPACE" --target-host "$TARGET_HOST" --remote-user "$REMOTE_USER" \
  --ssh-key-path "$SSH_KEY" --visualizer-port "$VISUALIZER_PORT"
```

Review the generated README and supply the credentials required in `$WORKSPACE/.env`. For workshop terminals, configure the target’s verified SSH host key as described in the [laptop setup guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/setup-dsx-lab/references/setup.md#3-generate-and-stage-the-workspace). Stage the inputs on the target and start DANTE locally.

```sh
ssh -i "$SSH_KEY" "$REMOTE_USER@$TARGET_HOST" 'bash -s' < "$WORKSPACE/stage-inputs.sh" &&
docker run -d --env-file "$WORKSPACE/.env" \
  -p "127.0.0.1:$VISUALIZER_PORT:$VISUALIZER_PORT" \
  --mount "type=bind,source=$WORKSPACE,target=/workspace" \
  --mount "type=bind,source=$SSH_KEY,target=$SSH_KEY,readonly" \
  dante-dsx:local execute --workspace /workspace \
  --config deploy-dsx-devlab.yaml --workflow deploy-dsx-devlab
```

Open `http://127.0.0.1:<VISUALIZER_PORT>/dsx-workshop/#access-instances` for the rack view and component terminals. If the profile waits for inventory declarations, complete the Day 0 lesson to continue enrollment.

## DSX OS Sim Starter Kit with vmctl

![DSX OS AI Factory Blueprint with Vmctl-managed QEMU guests](assets/dante_dsx_nico_workflow.jpeg)

Vmctl gives automated test pipelines independent QEMU guests for the host OS, BMCs and DPUs. Use the VM-backed workflow to exercise guest boot and PXE discovery, validate NICo enrollment and DPF readiness, and collect stage results and logs across repeated deploy, validate and destroy runs.

### Launch the Starter Kit

Vmctl loads its guest topology and hardware specifications from its own stack manifest and device definitions. The full DSX workflow also deploys StratumSIM. Set `EQUIPMENT_YAML` to the dataset for that service. Complete the shared runner setup and verify that the target provides `/dev/kvm`, `/dev/vhost-vsock`, and the toolchain required to build the VM images. [Shared runner setup](#before-launching-either-option) · [Vmctl host prerequisites and inputs](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-deploy.md#inputs-and-generation)

```sh
umask 077
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --dsx-starter-kit-deploy --full-deploy-dataset "$EQUIPMENT_YAML" \
  --full-deploy-inputs "$SOURCE_INPUTS_JSON" --workspace-name vmctl-lab \
  --output "$WORKSPACE" --target-host "$TARGET_HOST" --remote-user "$REMOTE_USER" \
  --ssh-key-path "$SSH_KEY" --visualizer-port "$VISUALIZER_PORT"
```

Review the generated README and supply the credentials required in `$WORKSPACE/.env`. Stage the generated inputs on the target, then start the workflow in the local DANTE runner.

```sh
ssh -i "$SSH_KEY" "$REMOTE_USER@$TARGET_HOST" 'bash -s' < "$WORKSPACE/stage-inputs.sh" &&
docker run -d --env-file "$WORKSPACE/.env" \
  -p "127.0.0.1:$VISUALIZER_PORT:$VISUALIZER_PORT" \
  --mount "type=bind,source=$WORKSPACE,target=/workspace" \
  --mount "type=bind,source=$SSH_KEY,target=$SSH_KEY,readonly" \
  dante-dsx:local execute --workspace /workspace \
  --config deploy-dsx-full.yaml --workflow deploy-dsx-full
```

Follow the run at `http://127.0.0.1:<VISUALIZER_PORT>/`. For a pipeline pass, check the terminal workflow report for successful enrollment of all three modeled machines and the final lifecycle validation. Starting the runner alone only confirms the container launched.

## Shared blueprint structure and build

This blueprint owns its workflows, tasks, library helpers, documentation,
assets, runtime packaging, UI extensions, skills, sanitized examples and
integration tests. Its manifest declares every assembly destination and any
blueprint dependencies. The checkout supplies the engine and blueprint code.

DANTE owns the NICo topology, provisioning phases, Redfish integration and
deployment checks. DSX assembly uses `curl` to fetch pinned core and library
archives from `dsx-ai-factory/vmctl` and `dsx-ai-factory/vmctl-library`.
Assembly verifies archive SHA-256 pins before selecting dependency files.
It generates a file inventory for deployment and publication.
For offline assembly, populate `${XDG_CACHE_HOME:-$HOME/.cache}/dante/sources/`
on a connected machine by running `python3 build/assemble.py dsx` from
`orchestration/`, then copy that cache to the build machine. Other build
dependencies have separate caches. Deploying the assembled NICo snapshot
requires no additional source download.

```bash
just build-blueprint dsx
just test-blueprint dsx
just docs-blueprint dsx
```

`just build-blueprint-local dsx` remains a compatibility alias for the
normal checkout-based build. Canonical packages retain their declared
Go import destinations in staging; builds do not rewrite imports. Staging is
`.build/dsx/`, and the executable is `.build/dsx/bin/dante`.

| Directory | Role |
| --- | --- |
| `workflows/` | Workflow composition and declarations. |
| `tasks/` | Registered operations using the common task contract. |
| `lib/` | Ordinary component API/lifecycle helpers and tooling. |
| `docs/` | Blueprint guides, task/client references and architecture. |
| `assets/` | Explicitly declared manifests, native source inputs and infrastructure. |
| `container/` | Blueprint runtime dependencies and packaging. |
| `ui/` | Blueprint views, handlers and static assets. |
| `skills/` | Workspace generation and operating guidance. |
| `examples/` | Sanitized inputs and usage examples. |
| `tests/` | Integration, browser and lifecycle checks; unit tests remain colocated. |

Publication requires a clean tagged checkout and evidence for its exact engine,
blueprint source and image digest. Successful compilation does not establish live deployment
readiness. Deploy, validate, destroy and browser reports must pass before
publication. Dirty or untagged builds cannot qualify as releases.

## DSX lifecycle workspaces

See the [deployment task reference](tasks/deploy-nico.md) for configuration,
workflow examples and readiness checks.

Generate workspaces with `skills/generate-dsx-workspace/scripts/generate_workspace.py`.
The public workflow names and `deploy-dsx-full.yaml`, `destroy-dsx-full.yaml`
and `destroy-dsx-warm.yaml` filenames are unchanged. Generate workspaces outside
this checkout and retain existing identities, source pins, checkpoints and
private credential stores for resume.

NICo, RMS, StratumSIM, DPF, Vmctl, LaunchLayer, VMaaS and Exchange remain ordinary
DSX task/library code. The engine gains no component categories or backends.
See the preserved guides in `guides/`, task references in `tasks/`, and
component profiles and inputs in `../examples/`.

## Developer workshop

The [embedded Developer Workshop](guides/developer-workshop.md) is available at
`/dsx-workshop/` beside the NICo UI.
