<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX Devlab deployment

The **Access AI Factory Lab Instances** lesson shows the rack and opens interactive root shells in its running containers. The generated management-container profile enables this with `global.dsx_workshop.allow_container_exec: true`. Publish the Visualizer on the developer's loopback address. Set the option to `false` for an inventory-only workshop.

For repeated deployments, the Devlab site profile accepts `deploy-dpf.operator_chart_path` as the absolute path to a packaged DPF operator Helm chart on the deployment host. Verify the downloaded archive against the SHA-256 digest in the publisher's chart index before using it. The deploy task checks the chart version against the selected release before installing it.

With MicroK8s in containers, `stage-inputs.sh` checks three kernel settings before writing the DPF manifests. On the outer host, `sysctl vm.overcommit_memory kernel.panic kernel.panic_on_oops` should report `1`, `10` and `1`. The deployment repeats this read-only check before building images. These values permit memory overcommit and configure a reboot ten seconds after a kernel panic, including one triggered by an oops.

For the NVL72 profile, also check the outer host's per-UID key usage in `/proc/key-users` against `sysctl kernel.keys.maxkeys`. The 36 guestless DPU workers on Spark2 share a mapped UID. Its usage exceeded 2,000 keys during enrollment, preventing kubelet from creating session keys. Spark2 uses a persistent quota of 12,000. Size the quota for the worker count and existing workloads on the selected host.

For a first install of a native rack with DPF ingestion, omit the fleet's `devlab_image`, `go_scout_image`, `dpu_agent_image`, `host_scout_runtime_image` and `compatibility_proxy_image`. The DSX runner carries the source corresponding to its own build. `deploy-devlab` builds the ARM64 runtime on the target, pushes it to the site's registry and passes the verified digest to the DPU OS build and fleet deployment. Repeat installs can reuse a matching source receipt while that digest is available in the registry. Omit `rack_images.scout_input`, `bmc_image`, `bmc_os_image` and `nvos_archive` to build those components from the selected inputs.

Stage the generated DPF manifests on the selected host by running `stage-inputs.sh` there. Mount the workspace at `/workspace`, pass its protected `.env` to the DANTE container, mount the SSH identity read-only and publish the configured Visualizer port on host loopback. Run the following command inside that container.

```sh
dante execute --workspace /workspace --config deploy-dsx-devlab.yaml --workflow deploy-dsx-devlab
```

DANTE prepares the selected equipment inventory, bootstraps MicroK8s and NICo prerequisites, optionally deploys stock Stratum Sim, builds and installs DPF, and deploys RMS. The second NICo invocation deploys the services and pairs the site agent. Devlab uses that site identity for its router and fleet. The final NICo invocation runs lifecycle validation after enrollment.

For a first deployment, copy the NVL72 site profile from `orchestration/blueprints/dsx/examples/full-deploy-inputs/devlab-nvl72.yaml` in the checkout and fill in the site credentials and address range. The starter resolves the public Debian ARM64 router image at workspace generation and records the exact fingerprint in the deploy YAML and input manifest. To repeat the same build, replace `router.image_stream` with the recorded `router.image_fingerprint` in your private profile. Pass that private copy to `--devlab-profile`. The rack selection is

```yaml
deploy-devlab:
  rack: nvl72  # 18 hosts and 36 DPUs
```

Every DevLab deployment uses the full NVL72 rack. Its explicit selector is `--devlab-rack nvl72`. The inventory task derives expected records from the authored equipment. The native route reads the checked-in YAML. With `--with-stratum-sim`, StratumSIM Builder saves the bundled NVL72 design as revision one of `devlab-nvl72`. The simulator task reads that immutable revision, verifies its SHA-256 and writes `stratumsim-builder/equipment.yaml`. DevLab derives expected inventory from the export and applies it to the rack. Supply the matching fleet's immutable images, networking and site settings in the private `--devlab-profile`. The default Devlab profile runs management MicroK8s in the system container `default/dsx-management`. Its standard Ethernet NIC connects to the workshop management network. A redeployment with storage deletion keeps the deployment UUID and creates a new management instance, MicroK8s cluster and application volumes. The stock DPF Kamaji controller creates the tenant API Service. Devlab binds the new tenant endpoint to the control-plane address and the NodePort allocated to that Service.

The generated `inputs-manifest.json` records the equipment source and seed digest. On the simulator-enabled route, the completed `deploy-stratum-sim` result records the Builder draft ID, revision, content SHA-256 and exported file path under `builder_export`. Resume uses the saved revision.

For a repeat deployment, preserve any site-specific simulator checkout and Bazel cache paths. The default source root is `<remote_root>/simulator-sources`, and the RMS chart defaults to `<source_root>/nv-rms/helm`. A private Devlab profile can select existing paths on the build host. The generator places Bazel outputs in a deployment-specific subdirectory of the selected cache. Staging records which external checkouts already existed so full cleanup can remove the clones created for this installation. For example:

```yaml
deploy-nico:
  build-nico-simulator-images:
    source_root: /srv/dsx/simulator-sources
    bazel_cache_path: /srv/dsx/bazel-cache
deploy-rms:
  chart_path: /srv/dsx/simulator-sources/nv-rms/helm
```

The workshop site name comes from the generated NICo site. Its inventory path comes from `set-equipment-inventory.output_inventory`. The native inventory task prepares that file and `output_dataset` from the selected route’s equipment YAML. The private deploy workspace holds any generated workshop operator login key. To reuse an operator key, supply its public half in `deploy-devlab.host_ssh_public_key` and use the corresponding private key on the client.

If the site seeds BlueField UEFI authentication, copy the existing deployment’s Secret **name** into the private Devlab profile:

```yaml
deploy-stratum-sim:
  initial_uefi_password_secret: workshop-bluefield-uefi
```

Use the site’s own name and credential source. Once the new management API is available, provision the caller-owned Secret in the configured simulator namespace before `deploy-stratum-sim` runs, or before `deploy-devlab` in static mode. It requires a nonempty `password` key. Check the name and presence of the key without logging its contents. The generator carries the reference into the deploy task; the secret value stays in the site’s credential store. An omitted reference selects the image default.

For a fresh workshop fleet with `wait_expected_inventory: true`, open the workshop once the site is online and the rack group is prepared. In Lesson 2, check for the expected rack and declare it if it is missing. Submit the expected devices from the prepared inventory in the remaining Day 0 lessons. NVL72 declares 18 machines, nine NVLink switch trays, and eight power shelves. The six Ethernet switches are visible as container components in the workshop. Enrollment waits for those declarations. A profile with a configured `deploy-devlab.inventory` can import the declarations during deployment.

When the fleet uses `simulated_node_access_secret`, the container kubelets also require bootstrap against the new Kamaji cluster. After stock DPF creates the matching DPU objects and prepares their BFB, run the kubelet-managed binding, worker join and stock-agent handoff in the [Devlab task guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/docs/tasks/deploy-devlab.md). The build registry authority comes from `tasks.build-dpf.registry`. Use its address reachable from the worker network for `--http-registry-endpoint` when the authority contains a host-local alias. `deploy-devlab` provisions the router and waits for fleet readiness and both fabric links on every worker.

## Fast Devlab bring-up

For the first deployment, use `--dsx-devlab-deploy`. For another workshop run on the same host, use **“Do a DSX Devlab warm destroy and full Devlab deploy”**. From `orchestration/`, generate both phases together using the existing deployment identity, source pins, equipment dataset and fleet profile. Set `VISUALIZER_PORT` to the current live port and `PLAN_DIR` to a fresh local directory.

```sh
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --dsx-devlab-redeploy warm --devlab-profile "$DEVLAB_PROFILE" \
  --workspace-name "$WORKSPACE_NAME" --full-destroy-root "$REMOTE_ROOT" \
  --target-host "$TARGET_HOST" --remote-user "$REMOTE_USER" --ssh-key-path "$SSH_KEY" \
  --full-deploy-inputs "$SOURCE_INPUTS_JSON" --devlab-rack nvl72 \
  --output "$PLAN_DIR" --visualizer-port "$VISUALIZER_PORT"
```

`SOURCE_INPUTS_JSON` contains the `sources` object from the selected deployment’s `inputs-manifest.json`. Warm destroy retains the registry and its data volume, source checkout and build caches. The default container placement sets `delete_management_storage: true`. Select the same setting for a custom profile when the next run needs fresh cluster and application state. Before staging DPF inputs, verify terminal destroy success, absence of the old management instance, both owned volumes and host kubeconfig, and the identities of the retained images. For a warm custom profile that keeps the management cluster, verify the retained instance and volumes instead. After saving the outgoing report and completing checks that use its runner, stop that DANTE container. Launch the next container with its own generated workspace and publish `127.0.0.1:$VISUALIZER_PORT:$VISUALIZER_PORT`. Both live phases use the same URL.

| Where to check in `deploy-dsx-devlab.yaml` | Expected generated setting | Effect |
| --- | --- | --- |
| `tasks.deploy-nico.build-nico-images` in the paired warm plan | `reuse_retained_images: true`, `target: images`, `dpf.enabled: false`. The build tag equals the full NICo checkout revision and the registry is the retained destination. | DANTE checks all native service and base image manifests for the build host’s Linux architecture. The standalone DPF task owns DPF builds. |
| First `deploy-nico` entry in `workflows.deploy-dsx-devlab` | `config.build-nico-images.skip: false` | Runs the registry check and returns image references to downstream stages. |
| `tasks.deploy-nico.deploy-nico-core.values` → `nico-api.extraEnv` | `CARBIDE_API_MACHINE_STATE_CONTROLLER` = `{dpu_wait_time="5s",controller={iteration_time="10s"}}` | Applies a five-second DPU wait and a ten-second controller iteration on fresh and warm Devlab deploys. |
| Same `nico-api.extraEnv` list | `CARBIDE_API_SITE_EXPLORER` = `{run_interval="10s"}` | Stock NICo checks for newly declared endpoints every ten seconds. |

Use a DANTE runner that supports `reuse_retained_images`. The generated native stage uses the deployment registry and an empty external image-cache configuration. If an external image cache is explicitly selected, its own policy applies. A complete match logs `Reusing verified native NICo images in the deployment registry`. A missing manifest or platform triggers the grouped build. Registry access and inspection errors fail the stage.

After the Core rollout, read the settings from its deployment on the MicroK8s host.

```sh
microk8s kubectl -n nico-system get deployment nico-api -o json |
  jq -r '.spec.template.spec.containers[] | select(.name == "nico-api") | .env[] |
    select(.name == "CARBIDE_API_MACHINE_STATE_CONTROLLER" or .name == "CARBIDE_API_SITE_EXPLORER") |
    "\(.name)=\(.value)"'
```

For kubelet-managed container workers, run the join helper once for the fleet. Its default `--parallelism 4` joins the 36 DPU workers in groups of up to four. Use the stock DPU-agent image published by **this run’s** completed `build-dpf` task when selecting the hardware-probe digest. Day 0 declarations, DPF ingestion, worker readiness and both fabric links per worker still determine when the workshop is ready.

## Workshop acceptance

For a normal developer installation, complete inventory preparation, worker enrollment and rack network setup. Keep the generated NICo and DPF readiness checks enabled. Hand over the rack when the deploy workflow succeeds, all 18 hosts are ready and unallocated, all 36 DPUs are operational, the configured network peers are established, and the workshop and Infra UI load for the selected site.

The full workshop walkthrough, tenant lifecycle exercises, Forge and DPF test suites, and browser regression tests belong to release qualification or an explicitly requested test campaign. Measure first-install time from the start of required input preparation through rack readiness. Record the deploy workflow duration and subsequent qualification time separately.

The guestless workshop profile sets `deploy-devlab.site.provider_ipv4_cidr` to the example address plan’s `10.60.0.0/16`. Set this field in the private profile to an available site range before generating a workspace. During site preparation Devlab creates or reuses the matching provider-owned IPv4 block and waits for NICo to report it Ready. The Day 1 capacity lesson allocates a /26 from that block.

Open `/nico-ui/` on the deployment Visualizer and select the paired site. Match each machine to the prepared rack, switch and power shelf inventory. Record registration and tenant execution separately.

1. Before allocation, verify all 18 discovered machines show **Ready · Healthy · Unallocated**, all DPUs report Ready and OperationalReady, and the stock Scouts hold site-issued machine certificates. For attested qualification, verify credential activation and the approved measured boot bundle for each signed quote. Compare each tray’s EK certificate fingerprint before and after restart and check all 18 are distinct.
2. Run the ten bundled Day 0 and Day 1 lessons. Retain browser and API receipts, including the rack terminal checks.
3. Allocate one tenant per machine. Match the live assignment, OS profile and pinned Debian ARM64 rootfs, then stage and start its paired tenant. Check the stock DHCP lease, FMDS instance identity, cloud-init completion, and SSH from the tenant VRF. Exercise Redfish power control against the active tenant. The tenant runs Debian userspace on the shared host kernel. [Tenant handoff and acceptance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/devlab/container/rack/tenant-os/README.md)
4. Recheck the rendered Infra UI beyond the NICo health evaluation interval. Record all 18 machines **InUse · Healthy · Allocated**, their corresponding tenant instances **Ready**, fresh health observations and zero alerts. Keep these receipts with the deployment report.

Run these read-only browser checks from the blueprint's `ui/nico-ui/` directory. Set `VISUALIZER_URL` to the deployment URL, `SITE_UUID` to the paired site UUID from the deploy report, and `INVENTORY_FILE` to the prepared inventory filename in the workspace.

```sh
export NICO_UI_E2E_BASE_URL="$VISUALIZER_URL/nico-ui/"
export NICO_UI_E2E_DEVLAB_SITE_ID="$SITE_UUID"
export NICO_UI_E2E_DEVLAB_INVENTORY="$WORKSPACE/$INVENTORY_FILE"
NICO_UI_E2E_EXPECTED_ROLE='Provider admin' npx --no-install playwright test tests/e2e/live.spec.js \
  --grep 'healthy Devlab workshop hosts|consistent authorized inventory'
NICO_UI_E2E_EXPECTED_ROLE='Tenant admin' npx --no-install playwright test tests/e2e/live.spec.js \
  --grep 'consistent authorized inventory'
```

For teardown, supply the exact site UUID and fleet ownership settings recorded by this deployment to the Devlab warm or full destroy profile.


## Inspect the workshop chassis on the DGX Spark

Read the [Devlab workshop address plan](../../ui/workshop/assets/guides/workshop-address-plan.html) alongside this rack setup. It records the course network reservations, the sample ARM64 host endpoint snapshot, IP ownership and physical-rack equivalents. Proposed CIDRs require instructor verification; the guide does not pin containers DHCP or modify NICo allocations.

The Devlab workspace generator enables four chassis roles when the profile configures router workers. A paired tenant adds an allocation-specific OS container to its tray. Each PCIe attachment in the equipment inventory binds one compute host to its existing DPF worker. The shared ToR adds one container per rack.

| Container role | Function |
| --- | --- |
| `host-os` | Discovery environment. The stock Scout profile retains its enrolled filesystem and per-tray vTPM. The container stops when Debian takes the host-facing link. |
| `tenant-os` | Debian ARM64 userspace for one NICo allocation. The running tenant owns the allocated MAC and gets its IP from the DPU DHCP service. |
| `host-bmc` | Redfish endpoint for the compute tray. The native profile runs the pinned Rust BMC with the tray identity from equipment inventory. |
| `dpu-bmc` | Separate Redfish endpoint for the attached BlueField and its DPF provisioning operations. |
| `dpu-os` | Existing BlueField worker running kubelet, containerd and DPF services. Its container name preserves its Kubernetes node identity. |
| `devlab-tor` | Shared FRRouting top-of-rack router. |

New fleets use the runtime project `dsx-os-sim`, with the display description `dsx os sim`. The project shares the host’s image store and fleet-owned bridges. Use the workshop rack view to inspect fleet and component identities. Devlab discovers an existing fleet in the legacy `default` project by its ownership labels. For a legacy fleet, use the worker join helper’s documented project override to select its existing project.

Run these inventory commands on the simulation host. Replace the example fleet or chassis label with the one in your profile.

Use the workshop rack view to inspect the selected fleet and role identities. Open the relevant component terminal for interface, route and service diagnostics.

For the management-login profile, `tasks.deploy-devlab.host_ssh_public_key` supplies a dedicated operator key. If omitted, the generator creates `workshop-host-login` in the private deploy workspace. Tenant SSH uses the selected NICo instance’s tenant key and DHCP address through its VRF.

After handoff, `nvl72-r01-host-NN-host-os` is normally stopped and `nvl72-r01-host-NN-tenant-<instance UUID>` is running. Scout keeps its machine certificate, private key and TPM devices for its return to discovery. Only the active environment uses the host-facing link and MAC. Check `tenant0` inside the active tenant and the neighbor on the DPU’s `pf0hpf_if`.

The native BMC profile routes Redfish to each containerized BMC listener. StratumSIM supplies the modeled hardware data that Devlab uses to configure the rack. Profiles using the Stratum compatibility provider route the selected BMC requests to StratumSIM instead. The host-side `dsx-chassis-power-<fleet>.timer` applies accepted Redfish `ComputerSystem.Reset` requests to the paired OS. Its receipt records the equipment serial and the last shutdown or restart. The BMC stays reachable when its OS stops. Use a Devlab image and DSX runner built from the same checkout for chassis power support.

Warm and full `destroy-devlab` remove the owned chassis components, their private links and the power timer. The existing `remove_workers` setting controls retirement of the DPU workers.

### Inspect ConnectX and NVLink

The NVL72 equipment assigns four ConnectX ports to each compute tray. Their rail memberships and upstream endpoints describe the physical topology. Use the equipment cable map and live interface inventory when inspecting connectivity.

For a GB200 compute tray with a modeled NVLink peer, `/etc/devlab-nvlink.json` records its rear GPU connection, the switch label and its Ethernet BMC and NVOS addresses from equipment inventory. NVLink data links are unnumbered. GPU traffic, RDMA and hardware counters require hardware support beyond this Ethernet simulation.

Use the workshop rack view to inspect the selected fleet and role identities. Open the relevant component terminal for interface, route and service diagnostics.
