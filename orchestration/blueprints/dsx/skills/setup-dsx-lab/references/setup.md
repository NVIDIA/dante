# Set up the DSX lab from a laptop

The laptop runs the DANTE container and serves the workshop at a localhost URL. DANTE uses SSH to deploy the lab on a dedicated ARM64 Linux host. Incus runs on that host. MicroK8s runs in its management system container. The workshop models a GB200 rack with three compute hosts, one BlueField per host, an Ethernet ToR, an NVLink switch tray and a power shelf.

## 1. Select the checkout and target

From the cloned NVIDIA/dante repository, record `git rev-parse HEAD`. Use the workshop's selected revision. Check Git, Docker with Buildx and OCI import, Python 3.11+, Node.js 22.12+ with npm, and the Go toolchain specified by `orchestration/engine/src/dante/go.mod`. Verify SSH, sudo and the target host key. The target hostname must resolve **inside the runner**. Even when one ARM64 machine serves both roles, use its reachable hostname.

Gather the target SSH user and absolute key path, private workspace path and name, an available localhost Visualizer port, and the approved Mirage profile and source inputs. Verify NICo, RMS, StratumSIM and its build dependencies are accessible at their pinned revisions, or use an authorized source mirror. Use architecture-compatible images, charts and registry credentials. Keep keys, tokens and the generated environment file outside Git. Check the outer host's Incus storage, build tools and kubelet sysctls with the [workspace skill](../../generate-dsx-workspace/SKILL.md).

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

From `orchestration/`, set the variables below to the verified inputs. Use a fresh private directory outside the checkout for `WORKSPACE`. Use the generated workspace's identity and report when resuming. The source inputs JSON describes pinned sources. The Mirage profile supplies the fleet, site network, registry, immutable images and Incus worker settings. For kubelet-managed workers, verify the generated `simulated_node_access_secret` is `<fleet>-node-access` and the DPF bootstrap CA ConfigMap is `<fleet>-bootstrap-ca`.

```sh
umask 077
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --dsx-mirage-deploy --mirage-profile "$MIRAGE_PROFILE" \
  --workspace-name "$WORKSPACE_NAME" --output "$WORKSPACE" \
  --target-host "$TARGET_HOST" --remote-user "$REMOTE_USER" --ssh-key-path "$SSH_KEY" \
  --full-deploy-inputs "$SOURCE_INPUTS_JSON" \
  --full-deploy-dataset blueprints/dsx/examples/nico-simulator-factory/workshop-equipment.yaml \
  --visualizer-port "$VISUALIZER_PORT"
```

Review the generated README, task list, protected `.env` and site settings. For live rack access, put the verified target's OpenSSH known_hosts entry in `$WORKSPACE/target.known_hosts` and set `ssh.fingerprint: /workspace/target.known_hosts` in the deploy YAML. The runner reads this file through the workspace mount. Validate a dry-run copy and follow the generated staging instructions, including running `stage-inputs.sh` on the target. The workshop uses `workshop-rack-1`, rack profile `WORKSHOP_3_1_1_NVIDIA`, DPF-enabled machines and a matching admin address range. Follow the [Mirage deployment guide](../../../examples/full-deploy-inputs/mirage.md) for storage, image reuse, worker join and stock-agent handoff.

## 4. Start DANTE on the laptop

Use the port configured in the generated YAML, with the Visualizer enabled, bound to `0.0.0.0` in the container, and `global.block_on_exit: always`. Mount the SSH key at the exact path referenced by the workspace. Mount any separately referenced SSH host-key file read-only at its configured path as well.

```sh
docker run -d --name "dsx-$WORKSPACE_NAME" \
  --env-file "$WORKSPACE/.env" \
  -p "127.0.0.1:$VISUALIZER_PORT:$VISUALIZER_PORT" \
  --mount "type=bind,source=$WORKSPACE,target=/workspace" \
  --mount "type=bind,source=$SSH_KEY,target=$SSH_KEY,readonly" \
  dante-dsx:local execute --workspace /workspace \
  --config deploy-dsx-mirage.yaml --workflow deploy-dsx-mirage
```

The workflow stages the equipment inventory, deploys NICo, RMS, StratumSIM and DPF, and enrolls the Mirage fleet. If the profile waits for learner declarations, the workshop becomes available during enrollment. Create the three Expected Machines, Expected Switch and Expected Power Shelf on the paired site using Day 0, or use the profile's inventory import when provisioning a demo-ready rack. Confirm each declaration by identity before retrying.

### Attach the workshop to an existing site

For workshop-only preparation on a DPF-enabled site, use the [simulator factory guide](../../../examples/nico-simulator-factory/README.md). In a fresh private workspace, copy its `workshop.yaml` to `dante.yaml` and the selected equipment YAML to `equipment-source.yaml`. Set the actual site name and UUID, existing Core service and namespace, REST namespace, authentication and port. Keep `global.dsx_workshop.inventory_file: factory-expected.json`. Verify the rack profile is installed on that Core. With the same loopback publication and mounts, run `execute --workspace /workspace --config dante.yaml --workflow prepare`, verify its terminal report, then release its port and run `workshop-start` with that config. Keep the second runner available for learners.

## 5. Verify and hand over

Open the Visualizer at `http://127.0.0.1:<port>/`, the Infra UI at `/nico-ui/`, and the first lesson at `/dsx-workshop/#access-instances`. In the Infra UI select the paired NICo site. Compare the discovered host and DPU identities with the prepared inventory, check switch and shelf declarations, verify the DPF workers and confirm both provider and tenant views. Open a running component in the first lesson and run `id -u`. A successful shell returns `0`.

Inspect the workflow's terminal report alongside live service and fleet health. Save the report directory, site UUID, rack ID, resource IDs, dataset and source/image identities. If interrupted, inspect the checkpoint and live resources, then resume the matching report. For a requested exercise replay, remove only that run's tenant resources in reverse dependency order. Use the generator's warm or full Mirage lifecycle when the operator requests rack teardown.
