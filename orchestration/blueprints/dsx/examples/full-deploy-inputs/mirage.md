<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX Mirage deployment

The **Access AI Factory Lab Instances** lesson shows the rack and opens interactive root shells in its running Incus containers. The generated management-container profile enables this with `global.dsx_workshop.allow_container_exec: true`. Publish the Visualizer on the developer's loopback address. Set the option to `false` for an inventory-only workshop.

With MicroK8s in Incus, `stage-inputs.sh` checks three kernel settings before writing the DPF manifests. On the outer host, `sysctl vm.overcommit_memory kernel.panic kernel.panic_on_oops` should report `1`, `10` and `1`. The deployment repeats this read-only check before building images. These values permit memory overcommit and configure a reboot ten seconds after a kernel panic, including one triggered by an oops.

Stage the generated DPF manifests on the selected host by running `stage-inputs.sh` there. Mount the workspace at `/workspace`, pass its protected `.env` to the DANTE container, mount the SSH identity read-only and publish the configured Visualizer port on host loopback. Run the following command inside that container.

```sh
dante execute --workspace /workspace --config deploy-dsx-mirage.yaml --workflow deploy-dsx-mirage
```

DANTE prepares the selected equipment inventory, bootstraps MicroK8s and NICo prerequisites, deploys stock StratumSIM, builds and installs DPF, and deploys RMS. The second NICo invocation deploys the services and pairs the site agent. Mirage uses that site identity for its router and fleet. The final NICo invocation runs lifecycle validation after enrollment.

The deploy profile consumes the workshop source equipment dataset supplied with `--full-deploy-dataset`. Supply the matching fleet's immutable images, networking and site settings in the private `--mirage-profile`. Incus runs on the ARM64 host. The default Mirage profile runs management MicroK8s in the system container `default/dsx-management`. Its standard Ethernet NIC connects to the same workshop Ethernet ToR as the three learner hosts. A redeployment with storage deletion keeps the deployment UUID and creates a new management instance, MicroK8s cluster and application volumes. The stock DPF Kamaji controller creates the tenant API Service. Mirage binds the new tenant endpoint to the control-plane address and the NodePort allocated to that Service.

For a repeat deployment, preserve any site-specific simulator checkout and Bazel cache paths. The default source root is `<remote_root>/simulator-sources`, and the RMS chart defaults to `<source_root>/nv-rms/helm`. A private Mirage profile can select existing paths on the build host. For example:

```yaml
deploy-nico:
  build-nico-simulator-images:
    source_root: /srv/dsx/simulator-sources
    bazel_cache_path: /srv/dsx/bazel-cache
deploy-rms:
  chart_path: /srv/dsx/simulator-sources/nv-rms/helm
```

The workshop site name comes from the generated NICo site. Its inventory path comes from `set-equipment-inventory.output_inventory`. The inventory task prepares that file and `output_dataset` from the equipment supplied with `--full-deploy-dataset`. The private deploy workspace holds any generated workshop operator login key. To reuse an operator key, supply its public half in `deploy-mirage.host_ssh_public_key` and use the corresponding private key on the client.

If the site seeds BlueField UEFI authentication, copy the existing deployment’s Secret **name** into the private Mirage profile:

```yaml
deploy-stratum-sim:
  initial_uefi_password_secret: workshop-bluefield-uefi
```

Use the site’s own name and credential source. Once the new management API is available, provision the caller-owned Secret in the configured simulator namespace before `deploy-stratum-sim` runs. It requires a nonempty `password` key. Check the name and presence of the key without logging its contents. The generator carries the reference into the deploy task; the secret value stays in the site’s credential store. An omitted reference selects the image default.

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

`SOURCE_INPUTS_JSON` contains the `sources` object from the selected deployment’s `inputs-manifest.json`. Warm destroy retains the registry and its data volume, source checkout and build caches. The default Incus placement sets `delete_management_storage: true`. Select the same setting for a custom profile when the next run needs fresh cluster and application state. Before staging DPF inputs, verify terminal destroy success, absence of the old management instance, both owned volumes and host kubeconfig, and the identities of the retained images. For a warm custom profile that keeps the management cluster, verify the retained instance and volumes instead. After saving the outgoing report and completing checks that use its runner, stop that DANTE container. Launch the next container with its own generated workspace and publish `127.0.0.1:$VISUALIZER_PORT:$VISUALIZER_PORT`. Both live phases use the same URL.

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

The guestless workshop profile sets `deploy-mirage.site.provider_ipv4_cidr` to the example address plan’s `10.60.0.0/16`. Set this field in the private profile to an available site range before generating a workspace. During site preparation Mirage creates or reuses the matching provider-owned IPv4 block and waits for NICo to report it Ready. The Day 1 capacity lesson allocates a /26 from that block.

Open `/nico-ui/` on the deployment Visualizer and select the paired site. Match each machine to the prepared rack, switch and power shelf inventory. Record registration and tenant execution separately.

1. Before allocation, verify three discovered machines show **Ready · Healthy · Unallocated**, all DPUs report Ready and OperationalReady, and the stock Scouts hold site-issued machine certificates. For attested qualification, verify credential activation and the approved measured boot bundle for each signed quote. Compare each tray’s EK certificate fingerprint before and after restart and check all three are distinct.
2. Run every live Day 0, Day 1 and Day 2 workshop lesson. Retain browser and API receipts, including the lab shell and topology lessons.
3. Allocate one tenant per machine. Match the live assignment, OS profile and pinned Debian ARM64 rootfs, then stage and start its paired tenant. Check the stock DHCP lease, FMDS instance identity, cloud-init completion, and SSH from the tenant VRF. Exercise Redfish power control against the active tenant. The tenant runs Debian userspace on the shared host kernel. [Tenant handoff and acceptance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/mirage/container/rack/tenant-os/README.md)
4. Recheck the rendered Infra UI beyond the NICo health evaluation interval. Record all three machines **InUse · Healthy · Allocated**, all three corresponding tenant instances **Ready**, fresh health observations and zero alerts. Keep these receipts with the deployment report.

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


## Inspect the workshop chassis on the DGX Spark

Read the [Mirage workshop address plan](../../ui/workshop/assets/guides/mirage-address-plan.html) alongside this rack setup. It records the course network reservations, the sample ARM64 host endpoint snapshot, IP ownership and physical-rack equivalents. Proposed CIDRs require instructor verification; the guide does not pin Incus DHCP or modify NICo allocations.

The Mirage workspace generator enables four chassis roles when the profile configures router workers. A paired tenant adds an allocation-specific OS container to its tray. Each PCIe attachment in the equipment inventory binds one compute host to its existing DPF worker. The shared ToR adds one container per rack.

| Incus role | Function |
| --- | --- |
| `host-os` | Discovery environment. The stock Scout profile retains its enrolled filesystem and per-tray vTPM. The container stops when Debian takes the host-facing link. |
| `tenant-os` | Debian ARM64 userspace for one NICo allocation. The running tenant owns the allocated MAC and gets its IP from the DPU DHCP service. |
| `host-bmc` | Redfish endpoint for the compute tray. The native profile runs the pinned Rust BMC with the tray identity from equipment inventory. |
| `dpu-bmc` | Separate Redfish endpoint for the attached BlueField and its DPF provisioning operations. |
| `dpu-os` | Existing BlueField worker running kubelet, containerd and DPF services. Its Incus name preserves its Kubernetes node identity. |
| `mirage-tor` | Shared FRRouting top-of-rack router. |

New fleets use the Incus project `dsx-os-sim`, with the display description `dsx os sim`. The project shares the host’s image store and fleet-owned bridges. Use `sudo incus list --all-projects type=container` to see the project column. Mirage discovers an existing fleet in the legacy `default` project by its ownership labels. For an unmigrated fleet, pass `--incus-project default` to the worker join helper.

Run these inventory commands on the Incus host. Replace the example fleet or chassis label with the one in your profile.

```bash
sudo incus list --project dsx-os-sim user.dsx.workshop=workshop-fleet -c user.dsx.chassis:chassis,user.dsx.role:role,ns
sudo incus list --project dsx-os-sim user.dsx.chassis=workshop-host-1 -c user.dsx.role:role,n4
sudo incus list --project dsx-os-sim user.dsx.role=host-os -c ns4
sudo incus list --project dsx-os-sim user.dsx.role=tenant-os -c ns4
```

For the management-login profile, `tasks.deploy-mirage.host_ssh_public_key` supplies a dedicated operator key. If omitted, the generator creates `workshop-host-login` in the private deploy workspace. Tenant SSH uses the selected NICo instance’s tenant key and DHCP address through its VRF.

After handoff, `workshop-host-N-host-os` is normally stopped and `workshop-host-N-tenant-<instance UUID>` is running. Scout keeps its machine certificate, private key and TPM devices for its return to discovery. Only the active environment uses the host-facing link and MAC. Check `tenant0` inside the active tenant and the neighbor on the DPU’s `pf0hpf_if`.

The native BMC profile routes Redfish to each Incus BMC listener. StratumSIM supplies the modeled hardware data that Mirage uses to configure the rack. Profiles using the Stratum compatibility provider route the selected BMC requests to StratumSIM instead. The host-side `dsx-chassis-power-<fleet>.timer` applies accepted Redfish `ComputerSystem.Reset` requests to the paired OS. Its receipt records the equipment serial and the last shutdown or restart. The BMC stays reachable when its OS stops. Use a Mirage image and DSX runner built from the same checkout for chassis power support.

Warm and full `destroy-mirage` remove the three companion containers per chassis, their private links and the power timer. The existing `remove_workers` setting controls retirement of the DPU workers.

### Inspect ConnectX and NVLink

During discovery, each GB200 host OS in the three-host workshop has a virtual Ethernet interface named `connectx0`. The input equipment YAML assigns `198.19.64.11/24`, `.12/24` and `.13/24` to hosts 1, 2 and 3 on a shared Incus bridge. It provides host-to-host IP connectivity. The bridge has no gateway, DHCP or NAT. The BlueField tenant and ToR paths use separate links.

Edit the compute tray in the original workshop equipment YAML before generating the workspace. Its stock `physical_network.ports` entry supplies the `connectx0` name and standalone MAC. Its `metadata.mirage.connectx_ipv4` supplies the host CIDR, and `metadata.mirage.nvlink_switch` names the switch equipment in the same rack. Use unique addresses on one unused IPv4 subnet. The inventory task preserves these declarations while assigning the BMC and NVOS management identities. StratumSIM loads the prepared equipment, and Mirage reads that same file to configure Incus. Warm destroy removes the bridge and lets the next deploy select another range.

For a GB200 compute tray with a modeled NVLink peer, `/etc/mirage-nvlink.json` records its rear GPU connection, the switch label and its Ethernet BMC and NVOS addresses from equipment inventory. NVLink data links are unnumbered. GPU traffic, RDMA and hardware counters require hardware support beyond this Ethernet simulation.

```bash
sudo incus list --project dsx-os-sim user.dsx.workshop=workshop-fleet user.dsx.role=host-os -c n,user.dsx.connectx:connectx,user.dsx.nvlink-switch:switch
sudo incus exec --project dsx-os-sim workshop-host-1-host-os -- ip route get 198.19.64.12
sudo incus exec --project dsx-os-sim workshop-host-1-host-os -- cat /etc/mirage-nvlink.json
```
