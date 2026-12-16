# Set up the DSX lab from a laptop

The laptop runs the DANTE container and serves the workshop at a localhost URL. DANTE uses SSH to deploy the lab on a dedicated ARM64 Linux host. MicroK8s runs in its management system container. The workshop models a GB200 NVL72 rack with 18 dual-DPU compute trays, six Ethernet switches, nine NVLink trays and eight power shelves.

## 1. Select the checkout and target

From the cloned NVIDIA/dante repository, record `git rev-parse HEAD`. Use the workshop's selected revision. Check Git, Docker with Buildx and OCI import, Python 3.11+, Node.js 22.12+ with npm, and the Go toolchain specified by `orchestration/engine/src/dante/go.mod`. Verify SSH, sudo and the target host key. The target hostname must resolve **inside the runner**. Even when one ARM64 machine serves both roles, use its reachable hostname.

Gather the target SSH user and absolute key path, private workspace path and name, an available localhost Visualizer port, and the site's source pins and network assignments. Verify the pinned NICo and RMS inputs. When deploying Stratum Sim, also verify its source and build dependencies. Use architecture-compatible images, charts and registry credentials. Keep keys, tokens and the generated environment file outside Git. Check the outer host's container storage, build tools and kubelet sysctls with the [workspace skill](../../generate-dsx-workspace/SKILL.md).

## 2. Build the local runner

Run from the repository root. Choose the platform of the laptop's Docker engine when explicitly selecting a runner platform.

```sh
cd orchestration
python3 -m venv .venv
. .venv/bin/activate
python3 -m pip install -r build/requirements.txt
command -v just || bash install_just.sh
export PATH="$HOME/.local/bin:$PATH"
just container-blueprint dsx
just load-blueprint dsx
docker run --rm dante-dsx:local --help
```

## 3. Generate and stage the workspace

From `orchestration/`, copy the [NVL72 first-deploy profile](../../../examples/full-deploy-inputs/devlab-nvl72.yaml) into a private inputs directory and set `DEVLAB_PROFILE` to that copy. Fill in the BMC and NVOS credentials accepted by the selected role images. Select an available provider IPv4 range for tenant allocations. The attested profile requires the lab's trusted endorsement-key issuer and reviewed host measurement bundle. The [Devlab guide](../../../examples/full-deploy-inputs/devlab.md) covers worker enrollment and the stock-agent handoff.

The starter profile selects the public Debian Bookworm ARM64 Incus image stream. Workspace generation records its current container fingerprint in `inputs-manifest.json` and the deploy YAML. DANTE fetches that exact image on the target when its cache is empty. For repeat deployments replace `router.image_stream` in your private profile with `router.image_fingerprint` from the existing deploy YAML. The first installation builds the runtime and rack role images on the target and publishes them to the deployment registry.

Set `SOURCE_INPUTS_JSON` to a private JSON file containing `nico_repository`, `nico_revision`, `rms_repository`, `rms_revision`, `control_plane_ip` and `target_node_name`. Use full Git commit IDs for both revisions. Select a fresh private directory outside the checkout for `WORKSPACE`. The generated `simulated_node_access_secret` is derived from the fleet name, as is the DPF bootstrap CA ConfigMap.

```sh
umask 077
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --dsx-devlab-deploy --devlab-profile "$DEVLAB_PROFILE" \
  --workspace-name "$WORKSPACE_NAME" --output "$WORKSPACE" \
  --target-host "$TARGET_HOST" --remote-user "$REMOTE_USER" --ssh-key-path "$SSH_KEY" \
  --full-deploy-inputs "$SOURCE_INPUTS_JSON" \
  --devlab-rack nvl72 \
  --visualizer-port "$VISUALIZER_PORT"
```

Review the generated README, task list, protected `.env` and site settings. For live rack access, put the verified target's OpenSSH known_hosts entry in `$WORKSPACE/target.known_hosts` and set `ssh.fingerprint: /workspace/target.known_hosts` in the deploy YAML. The runner reads this file through the workspace mount. Validate a dry-run copy and follow the generated staging instructions, including running `stage-inputs.sh` on the target. The workshop uses `nvl72-r01`, rack profile `DEVLAB_NVL72_NVIDIA`, DPF-enabled machines and a matching admin address range. Follow the [Devlab deployment guide](../../../examples/full-deploy-inputs/devlab.md) for storage, image reuse, worker join and stock-agent handoff.

## 4. Start DANTE on the laptop

Use the port configured in the generated YAML, with the Visualizer enabled, bound to `0.0.0.0` in the container, and `global.block_on_exit: always`. Mount the SSH key at the exact path referenced by the workspace. Mount any separately referenced SSH host-key file read-only at its configured path as well.

```sh
docker run -d --name "dsx-$WORKSPACE_NAME" \
  --env-file "$WORKSPACE/.env" \
  -p "127.0.0.1:$VISUALIZER_PORT:$VISUALIZER_PORT" \
  --mount "type=bind,source=$WORKSPACE,target=/workspace" \
  --mount "type=bind,source=$SSH_KEY,target=$SSH_KEY,readonly" \
  dante-dsx:local execute --workspace /workspace \
  --config deploy-dsx-devlab.yaml --workflow deploy-dsx-devlab
```

The workflow stages the equipment inventory, deploys NICo, RMS and DPF, optionally exports the initial full rack design from StratumSIM Builder with `--with-stratum-sim`, and enrolls the Devlab fleet. If the profile waits for learner declarations, the workshop becomes available during enrollment. Create the 18 Expected Machines, nine Expected Switches and eight Expected Power Shelves on the paired site using Day 0, or use the profile's inventory import when provisioning a demo-ready rack. Confirm each declaration by identity before retrying.

### Attach the workshop to an existing site

For workshop-only preparation on a DPF-enabled site, use the [simulator factory guide](../../../examples/nico-simulator-factory/README.md). In a fresh private workspace, copy its `workshop.yaml` to `dante.yaml` and the selected equipment YAML to `equipment-source.yaml`. Set the actual site name and UUID, existing Core service and namespace, REST namespace, authentication and port. Keep `global.dsx_workshop.inventory_file: factory-expected.json`. Verify the rack profile is installed on that Core. With the same loopback publication and mounts, run `execute --workspace /workspace --config dante.yaml --workflow prepare`, verify its terminal report, then release its port and run `workshop-start` with that config. Keep the second runner available for learners.

## 5. Verify and hand over

Open the Visualizer at `http://127.0.0.1:<port>/`, the Infra UI at `/nico-ui/`, and the first lesson at `/dsx-workshop/#access-instances`. In the Infra UI select the paired NICo site. Compare the discovered host and DPU identities with the prepared inventory, check switch and shelf declarations, verify the DPF workers and confirm both provider and tenant views. Open a running component in the first lesson and run `id -u`. A successful shell returns `0`.

Inspect the workflow's terminal report alongside live service and fleet health. Save the report directory, site UUID, rack ID, resource IDs, dataset and source/image identities. If interrupted, inspect the checkpoint and live resources, then resume the matching report. For a requested exercise replay, remove only that run's tenant resources in reverse dependency order. Use the generator's warm or full Devlab lifecycle when the operator requests rack teardown.
