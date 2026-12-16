<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo simulator factory and workshop

The guided workshop uses a registered NICo site and its existing RMS and DPF services. The shared-site `workshop-start` workflow prepares the Expected Rack Group and Expected Rack. The active Core must list `DEVLAB_NVL72_NVIDIA` with 18 compute trays, nine NVLink switch trays and eight power shelves. Select the bundled `nvl72` rack when generating the workspace. Device declarations are learner exercises. Fleet attachment to a shared site is a separate integration step. Use rack-specific resource IDs for each exercise.

## Dedicated factory workflow

This workflow packages factory inventory preparation, a dedicated Core and
PostgreSQL database, site-agent pairing, a separate Flow service, Pod-local BMC
routing, and source-owned simulated Scout registration. DANTE owns deployment.
The equipment and Scout behavior come from the operator's Stratum source/image;
real RMS remains the component-management backend.

The target is a Linux MicroK8s **DANTE NICo lab**, on ARM64 or AMD64 with matching
images. This is not a deployment into an arbitrary production Kubernetes
cluster. Start with the existing [complete NICo lab profile](../../../../ci/dsx-nico-workspace/rms-stratumsim/README.md)
if no platform exists. The factory workflow creates a separate site and does
not reuse the VM site's Core, PostgreSQL database, Flow database, or Temporal
namespace. Shared platform services are explicit prerequisites.

The packaged workflow has local contract tests. Fresh installation of this
packaged revision must still be verified on a disposable target before treating
it as deployment-qualified. Earlier lab discovery is evidence for the protocol
path, not proof that this new packaged bootstrap works on another cluster.

## Inputs owned by the operator

| Input | Provider and requirement |
| --- | --- |
| SSH target, key and host trust | Your Linux lab account; never another operator's key, tunnel, or session |
| Kubernetes access | Remote kubeconfig; permission to manage the new namespaces, PostgreSQL CRs and certificate resources |
| NICo platform | Existing DANTE Vault, cert-manager, Zalando PostgreSQL operator, Temporal with `tctl` admin-tools, REST and site manager |
| Platform authorization | `nico-vault-token` and `vault-cluster-info` in the configured base Core namespace; the platform operator authorizes temporary admin certificates and creation of a namespace-scoped Vault role |
| REST authorization | Your provider service-account OAuth client and deployed REST OpenAPI checkout |
| Charts/images | Matching NICo Core, site-agent and Flow versions; chart paths are on the SSH target, OpenAPI path is local |
| Stratum source | Authorized Git URL and full immutable commit supporting equipment APIs, native VR Redfish, source-bound Forge discovery, file-backed settings and persisted machine credentials |
| Equipment | Copy the bundled full NVL72 equipment file into the private workspace as `equipment-source.yaml`. |
| Factory credentials | Credentials actually accepted by the simulator image; supplying them does not configure an otherwise incompatible image |
| Storage and privileges | A default PVC storage class (or explicit classes), Pod-local `NET_ADMIN` init container, and the `ip_unprivileged_port_start` sysctl; no host networking or host routes |
| Registry/build tools | Registry reachable by the cluster; Linux Docker, mold and the Bazel version from the pinned source's `.bazelversion` |

Do not use the source repository's moving branch name as an image compatibility
claim. The builder checks native container startup. A successful startup alone
does not prove the required Scout API or lifecycle capabilities. Main branches
that only send bootstrap discovery are not substitutes for the persisted-Scout
branch. The builder also publishes the bridge runtime containing Python and iproute2.
The same compatible Stratum build may serve both hardware and Scout;
`scout_image` can explicitly select a different compatible build.

## Run

1. Copy [dante.yaml](dante.yaml) and your equipment YAML into a new private
   workspace. Replace every `REPLACE_WITH_...` value and example path/address.
   Keep credentials out of Git. Use `chmod 600 dante.yaml`.
2. Keep the same rack selection in inventory preparation and simulator
   deployment. `['*']` selects all racks. The NVL72 design includes 18 dual-DPU compute trays, six Ethernet switches,
   nine NVLink switch trays and eight power shelves.
3. Ensure images are accessible to the new namespaces. The simplest supported
   lab path uses the local registry already configured by DANTE. External
   registries need image-pull Secrets. For Core, Flow and Scout, set
   `deploy-devlab.image_pull_secrets` to Secrets in
   `base_core_namespace`; the task copies them into its owned namespaces.
   For Stratum/RMS, use the existing `prepare-rms-stratumsim-assets` task and
   the deployment tasks' image-pull Secret settings.
4. From the DANTE checkout:

   ```bash
   just dante-build
   .build/dsx/bin/dante --workspace /absolute/path/to/private-workspace execute --workflow deploy
   ```

The local inventory preparer writes `factory-equipment.yaml` and
`factory-expected.json` with mode 0600. The simulator-enabled deploy seeds the named Builder design and prepares both files
from its verified first revision. The standalone `prepare` workflow previews the
expected inventory from the design file. Both paths preserve its boot NICs,
management MACs and serials.
Prepared files cannot be silently replaced with different identities.

The `deploy` workflow invokes `deploy-nico` three times, enabling only the
simulator image build, site registration, or expected-inventory import in each
step. The intervening steps start Stratum and RMS, then prepare the dedicated
site before importing its inventory. Stage results remain available to later
steps. `deploy-rms` consumes the image built by the simulator stage and uses
its authoritative Helm chart. The dedicated Core reads that task's endpoint,
and the fleet connector reads its namespace and release, so attachment follows
the same RMS deployment without a second installer. Set inline Helm overrides
under `deploy-rms.values` when needed. The existing NICo platform's build,
cluster and release stages are explicitly skipped. The `build` workflow only builds the simulator images.

The connection task uses the observed simulator listener ports, not assumed
port numbers. A headless Service follows the hardware Pod after replacement.
Within the dedicated Core and RMS Pods, bounded TCP bridges forward encrypted
BMC traffic unchanged. The connector checks the RMS deployment against its DANTE
ownership marker and Helm release before attaching routing. Unique Scout source addresses are bound to NICo-owned host
interfaces before Stratum sends discovery. Machine keys stay in a private PVC;
only the CA is mounted from the Core Secret. Administrative credentials are
short-lived and revoked when the task exits.

When a simulator exposes additional rack protocols, the bridge route JSON can
also contain `ssh_routes` and `nmxc_routes`. They use the same source-address to
upstream-host/port mapping as `routes`, with listeners on TCP 22 and 9370 and
health endpoints on 8090 and 8091. These optional routes use a 300-second idle
timeout and the configured connection limit. The simulator must provide those
services; adding routes alone does not implement SSH or NMX-C behavior.

Progress logs show the phase, host-source ownership count, and successful Scout
registrations. The task has a bounded deadline; a timeout is a failure with
retained evidence, not a success. Look at the site selected in NICo UI after
site-agent/Flow synchronization.

## Reruns and limits

- The deployment name, site identity, namespaces, dataset, selected rack set and
  address ranges form the ownership boundary. Reruns refuse unrelated resources,
  conflicting interfaces, changed datasets, or changed site configuration.
- An enrollment marker is created before submitting Scout configuration. An
  uncertain submission is reconciled from the upstream session status; it is
  never blindly replayed. Lost sessions after a restart require explicit
  investigation of the persisted Scout state.
- Rerunning the workflow reloads the hardware simulator through its existing
  DANTE task. RMS Helm reconciliation may recreate its Pod; the connector restores
  its BMC bridge afterward. Changing an enrolled fleet or upgrading Core/Flow is a maintenance
  operation; the connector does not silently replace it.
- No automatic destructive teardown is included. Disconnect consuming site
  agents/controllers before removing only the owned factory namespaces, database
  CR/PVCs, Vault role, Temporal namespaces and REST site. Do not run a whole-lab
  destroy workflow on a shared host.
- For a dry run, first run the local `prepare` workflow to create validated
  inputs. In a validation copy, set `global.exec_mode: dry-run`, keep the
  Visualizer and `block_on_exit: always`, set `tofu.iac_directory`, and supply
  the prepared dataset/inventory paths. No remote connection is made by the
  three new tasks in dry-run mode.

**Discovery is not Ready capacity.** Discovery and enrollment do not by themselves verify modeled cleanup,
reboot-triggered rediscovery or complete host inventory.
The connector never sends cleanup-completed or forces machine health/state.
VR power-shelf RMS support is also an independent compatibility gate. Firmware,
OS provisioning, tenant networking and SSH are not established by this workflow.

The connector uses the pinned Stratum `forge_agent` / `forge_services` configuration
and `/api/v1/forge-agent/status` contract. Its private Forge sessions are stored
under the Scout PVC via `STRATUMSIM_FORGE_STATE_DIR`; retired
`forge_discovery` configuration is not submitted.


## NVL72 workshop rack

### StratumSIM hardware and Go Scout

The `workshop-dedicated.yaml` profile pins StratumSIM
`e63d399c834df6b8bfa86df0b1b65dc0b35e634f` and selects `/infrasim`.
The upstream source and image are unmodified. Set
`redfish_compatibility_proxy: true` on `deploy-stratum-sim` to omit unsupported
switch/shelf identity overrides from its private runtime payload. The prepared
source YAML retains the exact course inventory. The Go proxy uses that same
inventory to present authored serials and BMC MACs, a current BlueField BMC
clock, manager links and the shelf manufacturer expected by NICo. Power/reset
requests pass to StratumSIM; its modeled state remains authoritative. Failed
upstream authentication and operations remain failures.

The Go Scout image also runs the proxy as a separate container in the owned
Core Pod. It serves all modeled BMCs and forwards NVOS, SSH and NMX-C traffic;
no per-device VMs or containers are created. NICo reaches these private device
addresses through Pod-local routes. Use only in the dedicated simulation site;
the proxy terminates lab TLS and accepts self-signed upstream simulator TLS.

The workshop uses one StratumSIM hardware process, one DANTE host Scout and one DANTE DPU agent for the fleet. The Core and RMS pods each have their own DANTE network proxy. Each device has its own source address, machine identity and credentials.
Its expected-rack group uses the same prepared device serials and rack
membership as the simulator. Core derives `DEVLAB_NVL72_NVIDIA` from
`rack_group_topology: devlab_nvl72` and the declared NVIDIA members; the
private simulator site configures that profile with 18 compute, nine switch and eight power-shelf members.
Conflicting existing groups are rejected, never overwritten.
NICo source and images remain unmodified. Supported NICo site configuration
allows the synthetic probe image, and ordinary API calls register its immutable
validation-plugin revision. The Go process handles discovery, machine
certificates, simulated cleanup, validation results and observed restart
callbacks. NICo owns the state transitions to Ready.

Build the Devlab image from `orchestration/`:

```bash
just container-devlab linux/arm64
docker tag devlab:latest registry.example.com/lab/devlab:latest
docker push registry.example.com/lab/devlab:latest
```

Resolve the pushed immutable digest and set `simulation_probe_image` in
`workshop-dedicated.yaml`; its YAML aliases select the same build for `go_scout_image`, `dpu_agent_image` and `compatibility_proxy_image`. The image supports all three entry points. `go_scout_workers` bounds concurrency;
`wait_ready: true` requires source-owned host and DPU machines to reach NICo
Ready rather than treating registration as completion. Keep the hardware and
Scout state PVCs for resume. Uncertain callbacks remain fenced for readback.

The target is API-layer simulation: modeled hosts, DPUs, BMCs, switches, shelves
and racks can expose healthy state without a VM per host. This does not start
host or DPU operating systems. Qualify a new image/profile on an isolated site
before scaling; a local build or simulated-protocol test is not live proof.

### Prepare the full rack

Copy the [NVL72 equipment file](../../devlab/container/rack-configs/nvl72/equipment.yaml) into the private workspace as `equipment-source.yaml`. Both workshop examples preserve the authored identities. Run `prepare` to generate the expected inventory. On a dedicated site, `workshop-start` waits for learner declarations and `deploy` imports the records for you. Verify all 18 expected machines and both DPU serials on each, nine NVLink switch trays and eight shelves. The six Ethernet switches are separate from the expected NVLink switch records.

| Component | Required behavior |
| --- | --- |
| StratumSIM | Preserve paired host/DPU identities, project boot options, report the current BMC clock, and admit repeated missing-value DMI board/chassis serial sentinels without relaxing real serial uniqueness. |
| NICo Core | Recognize generic NVIDIA BlueField DPU, NVLink switch and chassis-only NVIDIA P3809 shelf Redfish identities. |
| RMS | Resolve `powershelf/nvidia/gb200` as a distinct NVIDIA identity and support its PMC power transport. Firmware support requires separate validation. |
| Switch OS | Start the supported NVOS protocol with its declared MAC, assigned address and matching bootstrap credentials. |

The prepared GB200 model declares each host-facing PF once on its attached DPU.
The host's HGX boot option references that PF; the DPU's BlueField option
references its separate OOB boot interface. Use a simulator build that resolves
both the hardware MAC projection and native factory identity from those
authored references. Single-interface assumptions cannot represent this model.

The prepared BlueField HTTP boot option requires an internal simulator DHCP
lease. Preserve an authored `pxe.boot_script_url_template` when artifact-fetch
validation is needed. Internal DHCP and an independently registered native
agent do not prove an HTTP artifact fetch or executable guest boot.

## Reset and replay

The `reset-workshop` workflow removes this dedicated site's lesson resources,
retires its NICo registration, waits for inventory deletion, and removes the
owned Core/Flow database, RMS release and StratumSIM instance. Set both
`reset-nico-simulator-site.confirm` and `destroy-stratum-sim.confirm` to `true`
in the private workspace. Populate `protected_site_ids` with existing sites.
The reset resolves the current UUID from the owned Core namespace each time.

```bash
src/dante/dante --workspace /absolute/path/to/private-workspace execute --workflow reset-workshop
src/dante/dante --workspace /absolute/path/to/private-workspace execute --workflow workshop-start
```

Exit the blocked Visualizer process after each completed workflow before
starting the next command. Keep UUIDs result-derived and omit
`flow_temporal_namespace` so each registration uses its own Flow history.
The live workshop stores resource bindings per site UUID and names its global
OS/SSH examples `workshop-<site UUID>-...` for scoped cleanup. Shared global
records without that prefix are preserved. A rejected or uncertain mutation
requires reconciliation before replay. See
[reset-nico-simulator-site](../../../pages/docs/Tasks/reset-nico-simulator-site.md)
for all reset parameters and completion checks.

For BlueField factory UEFI authentication, provision a private Secret with key
`password` in the simulator namespace and set
`deploy-stratum-sim.initial_uefi_password_secret` to its name. Use the factory
credential required by the selected native NICo profile. The simulator consumes
this seed at construction; it does not bypass password changes or modeled resets.
The scoped reset retains that namespace and its caller-provisioned Secret for
subsequent replays. A full cluster destroy removes both. On a fresh cluster,
create the simulator namespace and restore the Secret before running
`deploy-stratum-sim`. For example, with the simulator namespace already present
and a private seed file containing the exact password bytes:

```bash
kubectl -n stratumsim create secret generic workshop-bluefield-uefi --from-file=password=/absolute/path/to/private-uefi-seed
```

Replace `stratumsim` with the namespace selected in the workspace.

For a hardware process and a separate Scout process, use compatible Stratum
images supporting authenticated host boot receipts. This optional legacy native-host-Scout path is separate from the Go workshop profile, which reads native lifecycle history. Provision a second
caller-managed Secret, using a private file containing 32 to 512 printable
token bytes without whitespace:

```bash
kubectl -n stratumsim create secret generic workshop-boot-receipts --from-file=token=/absolute/path/to/private-receipt-token
```

Use its name for both receipt settings in the NVL72 example. DANTE
copies the token into a Secret in the dedicated Core namespace and mounts it
as a file. The separate binding ConfigMap contains only public source and
host identities. Hardware and Scout keep their own deployment generations;
the binding pins the producer generation without rewriting it. Reset removes
the Core copy and retains the caller-managed hardware Secret.

A receipt proves a completed modeled hardware reboot and firmware selection
of the authored UEFI HTTP option. It does not prove a DHCP exchange, artifact
download or guest OS execution. The `stratumsim-workshop` native validation
catalog likewise contains explicit modeled boot, inventory and storage probes.
Use a compatible Core image whose normal migrations provision that catalog.
These probes do not run physical `stress-ng`, DCGM or NVMe diagnostics.

### Replay the Day 0 and Day 1 workshop

Use `--workflow workshop-start` for the course. It prepares the dedicated site,
StratumSIM hardware and Expected Rack, then serves the Visualizer while waiting
for the Day 0 device declarations. In the lessons, create the 18 Expected
Machines, nine Expected Switches and eight Expected Power Shelves from the selected
fixture. Enrollment continues after these declarations match the prepared
identities. The enrollment deadline includes this wait; the example allows two
hours. Inspect and resume after a timeout rather than replaying uncertain POSTs.

The `deploy` workflow imports all Expected records automatically. Reserve it for
operator-led full deployment; pre-created devices conflict with the course's
create exercises. After completing the course, run the scoped `reset-workshop`
workflow described above, then `workshop-start` again. The new registration has a
new site UUID and Temporal namespace; use the current site and returned resource
IDs throughout the next replay.

The source networks represent different physical links. An attached DPU's
host-facing PF uses `admin_network`, matching the site's Admin segment; its
independent OS interface uses the Underlay `dpu_os_network`. BMCs use
`bmc_network`. `host_network` retains HostInband addressing for standalone host
NICs. Keep these prefixes distinct and use the same Admin prefix in inventory
preparation, site preparation and fleet connection. The preparer writes each
address into its matching StratumSIM management network before enrollment.

## Coexistence with vmctl

Use `deploy-devlab.site` for site preparation and `deploy-devlab.fleet` for enrollment. The optional `inventory` section imports expected records between them. A separate `destroy-devlab` task detaches the runtime before platform teardown.

Keep vmctl and StratumSIM in separate NICo sites, with distinct Core, Flow and
RMS namespaces, simulator resource names and workspace/report directories. List
custom vmctl namespaces in `protected_namespaces`. Core attachment also requires
the simulator namespace owner label and the selected site UUID. A generic
DANTE-owned deployment or a matching site-agent ID is insufficient.

Simulator address routes are installed inside the dedicated Core/RMS Pods.
They do not replace host routes or attach sidecars to the vmctl Core. The Go
Scout/proxy is explicit through `go_scout_image`; omitting it preserves the
native bridge and agents. Both backends can use the shared REST/identity
platform, but each retains its own inventory and lifecycle ownership.

Scope workshop qualification to the lesson API operations and Infra UI views
being exercised. Inventory display, successful registration and usable Ready
capacity are separate outcomes. Partial API results must remain visible as
partial results; do not force machine health or bypass required lifecycle gates
to make a workshop screen appear healthy. Mixed-backend live teardown and
provisioning qualification must be reported separately from package tests.
