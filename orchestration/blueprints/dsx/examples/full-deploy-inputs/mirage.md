<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX Mirage deployment

Stage the generated DPF manifests on the selected host by running `stage-inputs.sh` there. Mount the workspace at `/workspace`, pass its protected `.env` to the DANTE container, mount the SSH identity read-only and publish the configured Visualizer port on host loopback. Run the following command inside that container.

```sh
dante execute --workspace /workspace --config deploy-dsx-mirage.yaml --workflow deploy-dsx-mirage
```

DANTE prepares the selected equipment inventory, bootstraps MicroK8s and NICo prerequisites, deploys stock StratumSIM, builds and installs DPF, and deploys RMS. The second NICo invocation deploys the services and pairs the site agent. Mirage uses that site identity for its router and fleet. The final NICo invocation runs lifecycle validation after enrollment.

The deploy profile consumes the workshop source equipment dataset supplied with `--full-deploy-dataset`. Supply the matching fleet's immutable images, networking and site settings in the private `--mirage-profile`. Incus runs on the target host. The stock DPF Kamaji controller creates the tenant API Service. Mirage binds the new tenant endpoint to the control-plane address and the NodePort allocated to that Service.

For a fresh workshop fleet with `wait_expected_inventory: true`, open the workshop as soon as `deploy-mirage` has paired the site and registered the rack. Submit the three expected machines, switch and power shelf from the prepared inventory in the Day 0 lessons. Enrollment waits for those declarations. A profile with a configured `deploy-mirage.inventory` can import the declarations during deployment.

When the fleet uses `simulated_node_access_secret`, the Incus kubelets also require bootstrap against the new Kamaji cluster. After stock DPF creates the matching DPU objects and prepares their BFB, run the kubelet-managed binding, worker join and stock-agent handoff in the [Mirage task guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/docs/tasks/deploy-mirage.md). The build registry authority comes from `tasks.build-dpf.registry`. Use its address reachable from the worker network for `--http-registry-endpoint` when the authority contains a host-local alias. `deploy-mirage` provisions the router and waits for fleet readiness and both fabric links on every worker.

## Fast Mirage bring-up

For the first deployment, use `--dsx-mirage-deploy`. For another workshop run on the same host, use **“Do a DSX Mirage warm destroy and full Mirage deploy”**. From `orchestration/`, generate both phases together using the existing deployment identity, source pins, equipment dataset and fleet profile. Set `VISUALIZER_PORT` to the current live port and `PLAN_DIR` to a fresh local directory.

```sh
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --dsx-mirage-redeploy warm --mirage-profile "$MIRAGE_PROFILE" \
  --workspace-name "$WORKSPACE_NAME" --full-destroy-root "$REMOTE_ROOT" \
  --target-host "$TARGET_HOST" --remote-user "$REMOTE_USER" --ssh-key-path "$SSH_KEY" \
  --full-deploy-inputs "$SOURCE_INPUTS_JSON" --full-deploy-dataset "$EQUIPMENT_YAML" \
  --output "$PLAN_DIR" --visualizer-port "$VISUALIZER_PORT"
```

`SOURCE_INPUTS_JSON` contains the `sources` object from the selected deployment’s `inputs-manifest.json`. The warm destroy retains MicroK8s, the registry and its data volume, the source checkout and build caches. Follow `dsx-plan.json`: verify terminal destroy success and retained resources, then stage the new DPF inputs. After saving the outgoing report and completing checks that use its runner, stop that DANTE container. Launch the next container with its own generated workspace and publish `127.0.0.1:$VISUALIZER_PORT:$VISUALIZER_PORT`. Both live phases use the same URL.

| Where to check in `deploy-dsx-mirage.yaml` | Expected generated setting | Effect |
| --- | --- | --- |
| `tasks.deploy-nico.build-nico-images` in the paired warm plan | `reuse_retained_images: true`, `target: images`, `dpf.enabled: false`. The build tag equals the full NICo checkout revision and the registry is the retained destination. | DANTE checks all native service and base image manifests for the build host’s Linux architecture. The standalone DPF task owns DPF builds. |
| First `deploy-nico` entry in `workflows.deploy-dsx-mirage` | `config.build-nico-images.skip: false` | Runs the registry check and returns image references to downstream stages. |
| `tasks.deploy-nico.deploy-nico-core.values` → `nico-api.extraEnv` | `CARBIDE_API_MACHINE_STATE_CONTROLLER` = `{dpu_wait_time="5s",controller={iteration_time="10s"}}` | Applies a five-second DPU wait and a ten-second controller iteration on fresh and warm Mirage deploys. |
| Same `nico-api.extraEnv` list | `CARBIDE_API_SITE_EXPLORER` = `{run_interval="10s"}` | Stock NICo checks for newly declared endpoints every ten seconds. |

Use a DANTE runner that supports `reuse_retained_images`. The generated native stage uses the deployment registry and an empty external image-cache configuration. If an external image cache is explicitly selected, its own policy applies. A complete match logs `Reusing verified native NICo images in the deployment registry`. A missing manifest or platform triggers the grouped build. Registry access and inspection errors fail the stage.

After the Core rollout, read the settings from its deployment on the MicroK8s host.

```sh
microk8s kubectl -n nico-system get deployment nico-api -o json |
  jq -r '.spec.template.spec.containers[] | select(.name == "nico-api") | .env[] |
    select(.name == "CARBIDE_API_MACHINE_STATE_CONTROLLER" or .name == "CARBIDE_API_SITE_EXPLORER") |
    "\(.name)=\(.value)"'
```

For kubelet-managed Incus workers, run the join helper once for the fleet. Its default `--parallelism 4` allows the three workshop workers to join concurrently. Use the stock DPU-agent image published by **this run’s** completed `build-dpf` task when selecting the hardware-probe digest. Day 0 declarations, DPF ingestion, worker readiness and both fabric links per worker still determine when the workshop is ready.

## Workshop acceptance

Open `/nico-ui/` on the deployment Visualizer and select the paired site. Verify its three discovered host identities against the prepared workshop inventory and live NICo machine records, including lifecycle and health. Check expected rack, switch and power shelf registrations, tenant and provider access, and Kubernetes status. Run the live workshop browser course and retain its terminal DPF and instance evidence with the deployment report.

Run these read-only browser checks from the blueprint's `ui/nico-ui/` directory. Set `VISUALIZER_URL` to the deployment URL, `SITE_UUID` to the paired site UUID from the deploy report, and `INVENTORY_FILE` to the prepared inventory filename in the workspace.

```sh
export NICO_UI_E2E_BASE_URL="$VISUALIZER_URL/nico-ui/"
export NICO_UI_E2E_MIRAGE_SITE_ID="$SITE_UUID"
export NICO_UI_E2E_MIRAGE_INVENTORY="$WORKSPACE/$INVENTORY_FILE"
NICO_UI_E2E_EXPECTED_ROLE='Provider admin' npx --no-install playwright test tests/e2e/live.spec.js \
  --grep 'three healthy Mirage workshop hosts|consistent authorized inventory'
NICO_UI_E2E_EXPECTED_ROLE='Tenant admin' npx --no-install playwright test tests/e2e/live.spec.js \
  --grep 'consistent authorized inventory'
```

For teardown, supply the exact site UUID and fleet ownership settings recorded by this deployment to the Mirage warm or full destroy profile.
