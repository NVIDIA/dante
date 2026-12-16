<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# deploy-devlab

Prepare the selected NICo site, optionally import expected inventory, then connect StratumSIM through Devlab. A single task result records the site, inventory import, fleet enrollment and destroy target. Site preparation can reuse a paired Core or create dedicated Core, Flow and database infrastructure.

Rack image preparation, chassis setup, router setup and reconciliation, DPU bootstrap, and host Scout startup retry a confirmed temporary remote exit or a transient failure opening the SSH connection. Each step allows four attempts with delays of 5, 10, and 20 seconds within its existing deadline. The task logs the step, cause, delay, and next attempt. On each attempt, the step reads the current state and checks its inputs and ownership. The retry applies to that step alone. NICo enrollment writes keep their existing readback and recovery rules.

During these setup steps, the runner sends an SSH heartbeat every two seconds. The remote supervisor allows a 30-second gap during rack startup. Closing the control stream still signals cancellation immediately.

During a cold build, Scout downloads up to four NVIDIA packages in parallel. Each package allows ten retries after its initial request for timeouts, interrupted transfers, or temporary HTTP failures. Backoff starts at one second and caps at 30 seconds. Scout resumes the partial file when the mirror accepts byte ranges and restarts that package when the mirror rejects the range. The completed archive must match the size and SHA-256 from the signed APT index. Exhausting the retry budget fails the build. The DevLab Scout builder, host, BMC and DPU image recipes also configure APT to retry package transfers up to ten times.


| Parameter | Use |
| --- | --- |
| `rack` | Select `nvl72` (18 hosts, 36 DPUs) in the `deploy-devlab` section of the Devlab input profile. Workspace generation stages the matching equipment, worker identities and switch links. Native DevLab reads the bundled design. With StratumSIM enabled, DevLab consumes its verified Builder export. |
| `site` | Site preparation settings listed below. |
| `inventory` | Optional NICo expected inventory import settings. Supply the REST client settings to import the preceding inventory task’s records. Set `inventory_file` to select a different manifest. The site stage provides the UUID. |
| `fleet` | Fleet settings listed below. Native rack deployments with `rack_images` build the supervised runtime when `devlab_image` is omitted. Set `fleet.skip: true` for the site-only workshop preparation flow. |
| `initialize_site_credential` | Enable for fresh guestless sites. Initializes missing or empty stock Vault KV v2 BMC and UEFI credentials. Uses the simulator’s initial UEFI Secret when configured and generates rotation targets for unseeded credentials. Existing passwords take precedence. The NVL72 generator prepares these credentials and seeds the initial NIC lockdown key before the primary NICo Core release starts. |
| `chart_registry` | Optional private HTTP chart registry. Supply the DPF controller `namespace`, chart DNS authority `registry` and upstream HTTP authority `endpoint`. Devlab serves TLS for OCI manifest reads on Pod loopback using the fleet network image and a cert-manager certificate. |
| `tenant_endpoint` | Optional Kamaji binding. Set `namespace` and `cluster` to the generated DPUCluster and `address` to the worker-reachable control-plane IPv4 address. Devlab checks the tenant owner and uses the API Service’s allocated NodePort. |
| `connectx_addresses` | Legacy map for datasets without authored ConnectX addresses. New datasets declare the port MAC in `physical_network.ports` and its CIDR in `metadata.devlab.connectx_ipv4`. Duplicate declarations must agree. Requires `host_ssh_public_key`. Example: `{example-tray-a: 198.19.64.11/24, example-tray-b: 198.19.64.12/24}`. |
| `host_ssh_public_key` | OpenSSH public key for the workshop Linux login. Enables the four-container chassis for each router worker and one container per selected NVLink switch tray or power shelf on a shared DPF site. |
| `router` | Optional containerized ToR configuration for a guestless fleet with two uplinks per worker. |
| `skip` | Skip the entire task. Defaults to false. |

Use the [dedicated workshop example](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/nico-simulator-factory/workshop-dedicated.yaml) for a complete workflow and all three configuration sections. Run after `deploy-stratum-sim` for fleet enrollment.

### Fleet settings

| Parameter | Default | Meaning |
| --- | --- | --- |
| `dataset_file` | Explicit input or preceding task result | Prepared equipment YAML used by deploy-stratum-sim |
| `name` | `simulator-fleet` | Stable resource owner name |
| `rms_namespace` | `deploy-rms` result | Dedicated RMS namespace, distinct from Core and hardware namespaces |
| `rms_release` | `deploy-rms` result | DANTE-owned Helm release to attach BMC routing to |
| `namespace` | Explicit input or preceding task result | Selected Core namespace. Sharing the primary Core requires the site-agent pairing below. |
| `core_deployment` | Explicit input or preceding task result | Dedicated Core Deployment to attach simulator networking to |
| `core_service` | Explicit input or preceding task result | Dedicated Core gRPC Service |
| `core_ca_secret` | Explicit input or preceding task result | Existing Core certificate Secret containing ca.crt |
| `core_config_map` | Explicit input or preceding task result | Core site configuration ConfigMap |
| `site_id` | Explicit input or preceding task result | Registered simulator site UUID |
| `shared_site_agent_namespace` | Existing-site preparation result | Namespace of the paired site agent. Shared mode requires fleet-wide Go host Scout and DPU images. |
| `site_agent_config_map` | Explicit input or preceding task result | Site-agent ConfigMap in the Core namespace proving site ownership |
| `protected_namespaces` | Explicit input or preceding task result | Additional namespaces that must not be changed |
| `bmc_network` | `198.18.0.0/20` | Dedicated Pod-local IPv4 BMC prefix |
| `admin_network` | `10.224.0.0/20` | Source prefix for host PF links backed by attached DPUs; must match deploy-devlab. |
| `dpu_os_network` | `198.20.0.0/20` | Separate Underlay source prefix for the DPU OS. |
| `host_network` | `198.19.0.0/20` | Source prefix for standalone host NICs using HostInband |
| `network_image` | Build task result | Image containing Python and iproute2, built by `build-nico-simulator-images` with `build_fleet_network: true` |
| `runtime_binary` | `/stratumsim` | Scout executable; use `/infrasim` with renamed upstream images and their `INFRASIM_*` environment contract |
| `go_scout_image` | Empty | Optional immutable Go Scout image digest. Selects the shared Go host Scout. The compatibility proxy and DPU agent can each use a separately pinned image. Requires the same `deploy-devlab.simulation_probe_image`, a validation catalog tag and no receipt extension. |
| `devlab_image` | Empty | Immutable image for one non-root Devlab Engine container. Requires the host Scout and DPU agent image identities. PID 1 supervises the Go proxy, host Scout and DPU agent, with aggregate readiness on port 8094 at `/readyz`. A child exit restarts the group through Kubernetes. |
| `host_scout_runtime_image` | `go_scout_image` | Optional immutable host Scout binary image. Existing sites can upgrade the agent and retain their registered validation plugin digest. |
| `compatibility_proxy_image` | `go_scout_image` | Optional immutable proxy image for independent Core/RMS protocol updates; preserves host Scout image, catalog and credentials. |
| `nmxc_hello_minor` | `0` | Explicit translation of plaintext NMX-C Hello versions 5/20 to simulator minor 4, 5 or 20. Zero preserves TCP passthrough; other RPCs and application failures remain upstream-owned. |
| `dpu_agent_image` | Empty | Optional immutable DANTE image providing one DPU agent container for the whole fleet. Pair it with a compatibility proxy that exposes the modeled DPU OOB Ethernet interface. Site Explorer associates the interface before enrollment. The agent models the admin PF and a single IPv4 Ethernet Virtualizer tenant PF. |
| `go_scout_workers` | `32` | Maximum simultaneous Go Scout operations, 1–128. |
| `require_dpf_ingestion` | `false` | Check the selected Core’s active DPF setting before waiting for inventory. Require Ready for the fleet and NICo’s native `config.dpf.enabled` and `usedForIngestion` for each compute host. The guided workshop additionally verifies Kubernetes DPU conditions. |
| `wait_ready` | `false` | Observe all source-owned host and DPU machine states until NICo reports Ready. |
| `scout_image` | Explicit input or preceding task result | Stratum image with persisted Forge credentials and source-interface binding |
| `simulated_node_access_secret` | Empty | Fleet-owned Secret for the shared DPU agent. During cold enrollment DANTE reserves the Secret and mounts it before DPF creates devices. The agent reads the projected bindings when the installer publishes them. Requires DPF and `dpu_agent_image`. |
| `hardware_boot_receipt_secret` | Empty | Existing receipt token Secret in the owned hardware simulator namespace. Copies only its token into a Core-owned Secret and mounts a separate public source-binding ConfigMap. Pins the current hardware Pod UID, accepted inventory revision/generation and selected host PF MACs without changing the admitted Scout payload. Requires `deploy-stratum-sim.boot_receipt_auth_secret` and a compatible image. |
| `validation_catalog_tag` | Empty | Optional DNS-safe native catalog tag, at most 63 characters, selecting explicitly modeled simulator probes. Requires compatible Scout support and matching enabled/verified native catalog records. Physical stress/performance diagnostics remain unsupported; omitted preserves normal command selection. |
| `instance_services_enabled` | `false` | Enable native StratumSIM DPU instance services on the DPU OS address, port 7777 |
| `wait_expected_inventory` | `false` | Wait within `timeout_seconds` for missing Day 0 Expected device declarations. Existing conflicting MACs, serials or device types fail immediately. No installation or enrollment writes occur while waiting. |
| `reconcile_factory_credentials` | `false` | Reconcile per-MAC NICo credentials on an owned simulator replay only when the supplied factory credentials authenticate at the exact observed BMC listener; preserve rotated devices returning HTTP 401 during enrollment. For bound guestless DPUs, once stock DPF reaches Ready, Devlab also checks whether a per-MAC factory record still authenticates. If the device rejects that record and the site root authenticates, Devlab updates the record using its observed Vault version. Factory replay requires an existing terminal preingestion failure or a retained login lockout. Stock NICo owns initial password rotation for newly discovered and progressing endpoints. |
| `factory_bmc_username` | Empty | Explicit factory BMC username required when reconciliation is enabled. |
| `factory_bmc_password` | Empty | Private factory BMC password; excluded from results. |
| `explore_mode` | `nv-redfish` | NICo Site Explorer client: `nv-redfish` or `libredfish`, selected for the simulator's hardware contracts |
| `storage_class` | Explicit input or preceding task result | PVC storage class; empty uses the cluster default |
| `timeout_seconds` | `1800` | Whole enrollment deadline, 1 to 7200 seconds |
| `skip` | `false` | Skip simulator fleet connection |
| `vault_namespace` | `vault` | NICo PKI Vault namespace |
| `vault_pod` | `vault-0` | NICo PKI Vault Pod |
| `vault_token_namespace` | `nico-system` | Namespace containing the operator's Vault token Secret |
| `vault_token_secret` | `nico-vault-token` | Operator-managed Vault token Secret with token key |
| `vault_pki_mount` | `nicoca` | Vault PKI mount for temporary administrative certificates |
| `vault_role` | `nico-cli-client` | Vault role authorized for the dedicated Core |


### Site settings

| Parameter | Default | Meaning |
| --- | --- | --- |
| `auto_register_expected_rack` | `true` | Automatically declare the expected rack when attaching to an existing site. Generated interactive profiles set this to `false` so the learner can declare it through NICo REST. |
| `rack_group_topology` | Empty | The static NVL72 preset uses `devlab_nvl72` and installs the matching 18-compute, 9-switch, 8-shelf NICo site profile. Optional GB200 expected-rack-group topology. Declares group members from prepared inventory through existing Core APIs before REST rack import. With `NVLINK_V5`, use `rack_profile_id` equal to the uppercased topology plus `_NVIDIA`. |
| `rack_group_protocol` | `NVLINK_V5` | Protocol for the optional NVIDIA GB200 rack group. |
| `inventory_file` | Earlier inventory task result | Prepared source inventory used for group identities and counts. |
| `vault_namespace` | `vault` | Vault namespace for temporary administrative certificates. |
| `vault_pod` | `vault-0` | Vault Pod. |
| `vault_token_namespace` | `nico-system` | Namespace of the operator Vault token Secret. |
| `vault_token_secret` | `nico-vault-token` | Operator Vault token Secret. |
| `vault_pki_mount` | `nicoca` | PKI mount. |
| `vault_role` | `nico-cli-client` | Authorized client certificate role; temporary certificates are revoked after use. |
| `simulation_probe_image` | Empty | Optional immutable Go Scout image digest. Enables the simulation plugin registry through supported NICo site configuration; privileged/full-host plugins remain disabled. |
| `chart_registry` | `global.chart_registry` | OCI cache settings for remote chart references; explicit local chart paths use the supplied source |
| `image_pull_secrets` | None | Registry Secret names copied from `base_core_namespace` into the owned Core and Flow namespaces |
| `existing_core_service` | Empty | Select the Core service in `base_core_namespace` for an existing site. Uses the preceding vmctl machine flow site UUID or an explicit site UUID, and requires a matching site agent in `rest_namespace`, and rack-group topology. Reads the active profile and reconciles the declared rack group. |
| `name` | Explicit input or preceding task result | Stable deployment owner and dedicated Core namespace |
| `site_id` | Explicit input or preceding task result | Site UUID returned by register-nico-simulator-site |
| `site_name` | Explicit input or preceding task result | Name of the separate simulator site |
| `core_chart` | Explicit input or preceding task result | Remote NICo Core Helm chart path |
| `agent_chart` | Explicit input or preceding task result | Remote NICo site-agent Helm chart path |
| `flow_chart` | Explicit input or preceding task result | Remote NICo Flow Helm chart path |
| `core_repository` | Explicit input or preceding task result | Operator-published NICo Core image repository |
| `core_tag` | Explicit input or preceding task result | Pinned Core image tag or tag@sha256 digest |
| `agent_repository` | Explicit input or preceding task result | NICo site-agent image repository prefix |
| `agent_tag` | Explicit input or preceding task result | Pinned site-agent image tag |
| `flow_repository` | Explicit input or preceding task result | Operator-published Flow image repository |
| `flow_tag` | Explicit input or preceding task result | Pinned Flow image tag |
| `rms_address` | `deploy-rms.endpoint` result | Dedicated RMS HTTP endpoint; an explicit address takes precedence |
| `base_core_namespace` | `nico-system` | Existing DANTE platform namespace supplying Vault trust and operator token |
| `database_namespace` | `postgres` | Namespace with the Zalando PostgreSQL operator |
| `database_storage_class` | Explicit input or preceding task result | PostgreSQL volume storage class; empty uses the default |
| `rest_namespace` | `nico-rest` | Existing NICo REST site-manager namespace |
| `flow_temporal_namespace` | `dante-flow-<site UUID>` | Isolate Flow workers and workflow history per registration. Explicit `<name>-flow` supports an existing site during migration; use the default for replay. |
| `temporal_namespace` | `temporal` | Existing Temporal installation namespace |
| `certificate_issuer` | `vault-nico-issuer` | Existing cert-manager ClusterIssuer trusted by Core and Temporal |
| `bmc_network` | `198.18.0.0/20` | Pod-local simulated BMC prefix |
| `host_network` | `198.19.0.0/20` | Pod-local simulated host prefix |
| `fabric_network` | `10.222.0.0/20` | Allocatable tenant fabric prefix, separate from management sources |
| `admin_network` | `10.224.0.0/20` | Dedicated admin allocation prefix, distinct from BMC, host, fabric and loopback prefixes. Core initializes this required network and a private FNN ASN pool for DPU creation. |
| `loopback_network` | `10.223.0.0/20` | DPU loopback allocation prefix, separate from management and fabric addresses |
| `timeout_seconds` | `900` | Bootstrap deadline, 1 to 3600 seconds |
| `skip` | `false` | Skip isolated simulator site preparation |

The containerized rack devices take their names from the selected equipment labels, such as
`nvl72-r01-nvlink-01` and `nvl72-r01-shelf-01`. Their
`user.dsx.role` values are `nvlink-switch-tray` and `power-shelf`.
The native NVL72 profile serves the device endpoints from the rack. A simulator-backed profile can relay Redfish to StratumSIM and tray NVUE,
SSH/SFTP, and NMX-C to the simulator's NVOS listeners. NICo and RMS use the
modeled management addresses.

For a GB200 33 kW Lite-On shelf, select `fleet.redfish_providers.power-shelf: rust`
to serve Redfish directly from the shelf container using the pinned NICo
`bmc-mock` profile. `rack_images` builds the matching role image, or
`fleet.endpoint_images.power-shelf` can select its existing image fingerprint.
The modeled address, serial, and management MAC remain the shelf's enrollment
identity. The native shelf reports its own simulated Redfish state.

For the GB200 NVLink tray, `fleet.redfish_providers.nvlink-switch-tray: rust`
selects the direct containerized BMC and NVOS endpoints. The build uses the same public
`infra-controller` source checkout and commit for Redfish, NVUE and NMX-C. Set
`rack_images.source_path` to the Spark checkout and `rack_images.revision` to
its full commit. `rack_images.nvos_builder_image` can override the default
digest-pinned ARM64 Rust builder. An existing ARM64 NVOS artifact can be selected
with `rack_images.nvos_archive` and its `rack_images.nvos_archive_sha256`.

Devlab uses the equipment's management addresses, MACs, serial and NVOS
version. It verifies the tray serial in the Redfish Chassis collection returned
by NICo Site Explorer. The public mock provides authenticated HTTPS NVUE reads,
plaintext NMX-C Hello, GPU inventory and in-memory partition operations, and a
confined SFTP endpoint. Partition membership requires explicit GPU fabric GUIDs.
The NMX-C listener is suitable for an isolated protocol test. Stock NICo's
default NMX-C transport requires a trusted TLS endpoint when partitioning is
enabled. RMS also relies on NMX-C static configuration, topology and reset RPCs,
NVUE revision writes and NVOS SSH commands. Those operations require a backend
that implements them.

For native container endpoint initialization, `fleet.initialize_from_equipment: true`
binds the hardware fields from the prepared equipment file, verified against the
enrollment dataset digest. The Rust BMC uses its stock profile defaults and any
`metadata.devlab.firmware` overrides in the equipment entry. `managers` and
`inventory` are maps from Redfish member IDs to version strings. The generated native
workflow runs StratumSIM once. It captures the selected devices and protocol
ports, saves the inventory result, and keeps the StratumSIM Deployment, API Service and database online.
Devlab enrolls the rack from the saved metadata. All selected devices
require direct container endpoints. The site UEFI credential comes from the named
Kubernetes Secret.

The NVL72 lab profile requests one CPU and sets a two-CPU limit for the PostgreSQL instance shared by NICo REST and Temporal. The installer applies this setting to the stock StatefulSet in the detached lab copy before startup. Explicit CPU customizations take precedence.

Use the workshop rack view to inspect the selected fleet and role identities. Open the relevant component terminal for interface, route and service diagnostics.


## Isolated DPF simulation nodes

After the workshop routes and DPF device objects exist, the installer can create
one Kubernetes Node per modeled BlueField in the selected DPU cluster. The shared
agent acknowledges a boot after it verifies the running simulator, NICo machine
identity and image digest for the current DPF object. It reports the selected
bundle versions and heartbeats Nodes with zero CPU, memory and pod capacity.
Each Node is cordoned and carries a fleet-specific `NoSchedule` taint.

Run from the repository root, using the selected management kubeconfig and fleet.

```bash
python3 orchestration/blueprints/dsx/assets/devlab/prepare_simulated_nodes.py \
  --kubeconfig "$KUBECONFIG" --core-namespace nico-system \
  --dpf-namespace dpf-operator-system --cluster carbide-dpf-cluster \
  --fleet workshop-fleet
```

Set `simulated_node_access_secret: workshop-fleet-node-access` on the connector.
The installer needs access to the tenant administrator kubeconfig during setup.
Tenant API requests allow 60 seconds so the initial OpenAPI schema download
can finish through management-cluster port-forwarding before validated writes.
The agent receives a tenant service-account token to read its named Nodes and
patch their status. The connector verifies each boot receipt against the live DPF
object and reports startup through its existing installer access. The installer
requests a 24-hour token lifetime. Rerun it
before token expiration to rotate access. The running agent reads its token file
on each API request as Kubernetes updates the mount. Changes to device bindings
or BFB versions require reloading the agent configuration.

DPF evaluates provisioning and service readiness separately. Deployments that
require service pods on each BlueField keep their maintenance requests active
until DPF observes those pods Ready. An isolated Node heartbeat supplies only
the node readiness observation.

The native NVL72 rack models zero host VFs. With the stock DPF v26.4.0
configuration, each DPU requests one host PF representor and 14 VF
representors. These interfaces stay Pending on all 36 DPUs, leaving one PF
and 14 VF interface sets Pending. The workshop uses the two physical uplinks
and their patch interfaces. Qualify those interfaces, service chains and tenant
boot independently. Record the pending host interfaces when reporting rack
readiness.

## Devlab and guestless workload execution

New native DPU OS images include cloud-init and an apt archive cache, with
`dpu-agent` initially uninstalled. After the DPU's successful BFB transfer,
Devlab stages the matching DPF NoCloud seed and starts the packaged cloud-init systemd units while DPF
is waiting for the agent's startup report. The DPF-generated installer runs
netplan, refreshes the selected BFB registry's apt index, installs the stock
agent and starts its packaged service. Devlab verifies the archive against the
live registry's package record. If the cached archive differs, apt downloads
the matching package. Even a warm cache requires the live apt index.
The image build resolves packages from the signed Ubuntu snapshot, uses APT
to fetch the selected archives in parallel, and reuses snapshot-specific
BuildKit caches on retries.

On native images with kubeadm, DPF configures containerd, the provision link
and DNS, runs its tenant cluster's kubeadm join, and controls kubelet startup.
Devlab reserves the Node for the bound hardware serial and supplies the real
host kernel configuration read-only for kubeadm preflight. A DPU UID change
retires the previous provisioning identity and kubelet client certificate.
Ordinary power cycles preserve both. Earlier pinned images use the legacy
worker enrollment path.

The container-specific launcher verifies the NICo provision lease. The
NICo-generated GB200 flavor requires a software translation for its DOCA OVS
script and BlueField bootloader parameters. A flavor authored for the software
datapath can supply its OVS script directly through DPF cloud-init. Devlab
continues to model PCI identity, firmware, the E-Switch and power control.

On the first native rack deployment, the DSX runner sends its packaged runtime source to the configured ARM64 build host. The rack builder pushes the resulting image into the site registry, verifies the digest and records it as `runtime_image` in the task result. The DPU OS build and fleet consume that digest. To select an existing published runtime, supply the immutable fleet image references in the site profile. For local development, `just container-devlab linux/arm64` builds and loads `devlab:latest` from `orchestration/`. The worker base includes the workshop tenant's
Kubernetes v1.34 kubelet. A tenant using another Kubernetes version needs a compatible worker base.

| Role | How to launch it |
| --- | --- |
| Host Scout | `docker run --rm --name devlab devlab:latest scout --help` shows the configuration flags |
| Protocol proxy | `docker run --rm --name devlab devlab:latest proxy --help` shows the route and listener flags |
| Supervised proxy, Host Scout and DPU agent | `deploy-devlab` supplies the three argument lists and mounts to the Pod container named `devlab` |
| Guestless worker | Supply the same digest to the join helper below. The container runtime boots systemd from the image filesystem with its per-worker identity. The Docker entrypoint also accepts `guestless-host` for a rootful system container configured for nested workloads. |

The canonical build recipe is `orchestration/blueprints/dsx/devlab/container/Dockerfile`.
The Scout entry point, device plugin and OVS shim live beside it in `scout/`, `guestless-sf/`
and `guestless-ovs/`. Protocol and Scout implementations are under
`orchestration/blueprints/dsx/lib/devlab/{simproxy,simscout}/`. The worker scripts are in
`orchestration/blueprints/dsx/assets/devlab/` and are installed at `/opt/dsx/devlab/`
in both the DSX runner and the Devlab image.

Native worker enrollment waits for DPF to acknowledge the installation reboot. A paired DPU can retain a failed reboot condition after the controller encounters a Kubernetes update conflict. In that case DevLab checks the same DPU identity, its OS installation and agent reboot timestamps, the worker's systemd startup, and the parent DPU node's completed external reboot before starting kubelet. The deploy log records the DPU UID when this recovery path succeeds.

Keep the enrolled `go_scout_image` and `dpu_agent_image` identities. The connector uses
the existing fleet PVC, listener ports and per-device IPs. The network init container
prepares the Pod namespace. In the non-root Devlab container, PID 1 runs the protocol
proxy, host Scout and DPU agent as separate children. Kubernetes restarts the group
if a child exits. Port 8094 serves aggregate JSON readiness at `/readyz`, and the
individual health endpoints remain on 8089, 8092 and 8093. StratumSIM runs in its own Pod.

For DPF workload execution, run the following from the DSX runner with the scripts
available together. The selected Linux worker host needs the container runtime, Docker, cgroup v2,
and capacity for the tenant workloads. Each container worker has a four-CPU and 10 GiB ceiling. The tenant needs its kubeadm
kubelet configuration and bootstrap controller, plus its deployed flannel configuration.
The command scopes each worker to a DPF Node name and the selected fleet.

With `--kubelet-managed`, the installer copies the public site CA from the Core namespace into the tenant ConfigMap named `<fleet>-bootstrap-ca`. The stock agent and the Devlab hardware probe both use that bundle on first boot. The installer publishes the NICo API, PXE and NTP load balancer addresses as headless Services in the tenant’s `forge` namespace. After a worker reports its kubelet identity, it releases the bootstrap taint so CoreDNS and the stock DPF services can run.

```bash
scripts=/opt/dsx/devlab
python3 "$scripts/prepare_simulated_nodes.py" \
  --kubeconfig "$KUBECONFIG" --core-namespace nico-system \
  --dpf-namespace dpf-operator-system --cluster carbide-dpf-cluster \
  --fleet workshop-fleet --kubelet-managed
python3 "$scripts/join_guestless_workers.py" \
  --kubeconfig "$KUBECONFIG" --core-namespace nico-system \
  --dpf-namespace dpf-operator-system --cluster carbide-dpf-cluster \
  --fleet workshop-fleet --host "$TARGET" --key "$SSH_KEY" --known-hosts "$KNOWN_HOSTS" \
  --bundled-runtime --worker-image "$DEVLAB_IMAGE_DIGEST" --cni-plugins "$HOST_CNI_DIRECTORY" \
  --http-registry "$TENANT_IMAGE_REGISTRY" --software-ovs \
  --mft-package "$HOST_MFT_DEB" --mft-sha256 "$MFT_SHA256" --preserve-conntrack-size
```

A fleet invocation joins up to four workers concurrently. Use `--parallelism N`
(1–32) to tune the limit for the target host, or `--node NAME` to retry one
bound worker. Invoke the helper once per fleet for each phase of a rack bring-up.
When NICo runs inside the management system container, pass its profile UUID with
`--management-deployment-id "$MANAGEMENT_DEPLOYMENT_ID"` to the stock Forge
handoff. The relay resolves the Core pod in that instance and the stock agent in
the workshop worker project.

With `--stock-forge-vip`, the helper prepares the individual relays concurrently
and publishes the selected owners in one Secret update and one Core rollout
after all selected workers succeed. Rerunning a failed phase rechecks the
bindings and reconciles the rollout with the saved owner set.

The host pulls the pinned Devlab image and imports its filesystem into the container image store.
The CNI directory and MFT package are paths on the selected Linux host. Supply
`--http-registry` only for a development registry that serves plain HTTP. Use the
authority from the DPF image references. When that name resolves only on the
build host, pass the same registry's worker-reachable address and port through
`--http-registry-endpoint`.
`--software-ovs` installs Open vSwitch inside each worker and starts the userspace
datapath. The MFT options install the selected package's userspace files.
With `--preserve-conntrack-size`, containerd loads Devlab's worker-local NRI plugin
before kubelet starts its first Pods. The plugin derives kube-proxy's configuration
from the live mounted ConfigMap and preserves the host's conntrack table size on
that worker. Legacy worker images lacking the startup plugin use the tenant
ConfigMap during bootstrap and the hardware adapter after qualification.

Kubelet-managed mode revokes the shared agent's Node status privileges. Reload
the agent after changing its boot configuration. Each worker bootstraps a separate
kubelet identity, rotates its client certificate, and manages its own containerd,
Pod network and service status. The helper removes the fleet placeholder taint
after the tenant API reports the worker's machine ID and IP. The existing cordon
admits DPF DaemonSets. container workers persist on the selected host across connector
restarts. The vmctl destroy task does not manage those containers.

The ARM64 workshop profile uses 33 software Ethernet subfunctions per worker.
The kubelet advertises them as `nvidia.com/bf_sf`. Multus moves the allocated
veth endpoints into HBN (17), DHCP (15) and FMDS (1). The peer interfaces
stay on the worker's OVS bridges. The vendor userspace switch supports the
extended OpenFlow fields used by stock HBN. RDMA and hardware offload require
separate hardware qualification.

The Devlab image includes the worker Open vSwitch and LLDP packages, the device plugin at `/usr/local/lib/dsx/device-plugin` and the
vendor OVS root filesystem at `/opt/dsx/ovs/vendor/`. After the service DaemonSets are
scheduled, repeat the join command with the same digest and bootstrap options, adding:

```bash
--node "$DPF_NODE" --project-hardware --hardware-probe-image "$STOCK_AGENT_DIGEST" \
  --nic-firmware "$NIC_FIRMWARE" --hbn-host-prereqs
```

Supply the pinned stock init image digest for this deployment and the selected device's
firmware version. As soon as the stock agent DaemonSet has scheduled a Pod on the worker,
Devlab can qualify that image. If kubelet has yet to report its image ID, Devlab pulls the
Pod's declared image through the worker's container runtime and verifies the repository
digest before running the hardware probe. This allows qualification while Multus and
kube-proxy are still starting. Existing workers built from a standalone `kindest/node` image
can continue using `--sf-plugin` and `--vendor-ovs-image` to supply their separate artifacts.

The worker runs LLDP and scopes its containerd NRI hardware mounts to the stock
agent's init container. HBN uses its normal supervisor and `nl2docad`. A worker
library allows that daemon to allocate its requested netlink buffers through
ordinary socket options. The vendor runtime requires 600 MiB send and receive
buffer ceilings on the Linux host. HBN setup also loads netfilter modules and
configures host sysctls. The original values are saved in
`/var/lib/dsx/guestless-hbn/kernel-before.json`. For additional Flannel peers reached through a routed OOB network, `--flannel-peer-gateway "$OOB_GATEWAY"`
installs worker-specific routes on the other Flannel nodes and a simulation-host
source NAT rule for their VXLAN traffic. Reconcile these settings after reboot.

When the DPF-managed stock init exits zero, rerun the join helper with
`--node "$DPF_NODE" --stock-forge-vip "$SITE_API_VIP"` and the same connection
settings. Devlab releases that serial's Forge session. A per-worker host
service relays the stock agent's TLS stream from its enrolled address. The
worker gates creation of the main agent container on the relay publishing the
current sandbox ID. During initial handoff, replace the existing stock agent
Pod through its owning DaemonSet and verify that it obtains its own credentials.
After installing the vendor runtime, replace the worker's HBN Pod to pick up
its netlink adapter.

Stock HBN requests OpenFlow port 1 on `br-hbn` for its explicit VXLAN tunnel.
The Devlab CNI keeps that number available when Multus attaches a representor
before HBN starts. In the DPU worker, the following command should return
`1` twice. A different actual port can leave BGP
established while tenant TCP fails during tunnel encapsulation or decapsulation.

```bash
ovs-vsctl get Interface vxlan0 ofport ofport_request
```

For a single guestless FNN worker, add `--node "$WORKER_NODE"` and
`--fnn-software-forwarding` to the bundled hardware-projection bootstrap
with `--hbn-host-prereqs`. Recreate its stock HBN Pod through the owning
DaemonSet and bind its NVUE endpoint to the replacement Pod. The HBN init
hook registers a Devlab ifupdown2 addon. For a host PF with a tenant VRF and
an IPv4 /31, it disables parallel Linux forwarding on the PF, its VRF and
the tenant SVI. Linux discovers the peer by ARP and refreshes the neighbor
while idle. The stock neighbor manager uses the ordinary receive buffer when
the kernel can supply the entire requested size in the container namespace.

On the Spark2 tray 3 canary, stock HBN 3.5.0 enforced an ingress rule on the
software OVS datapath. With the tenant wiring fixed, a NICo deny for TCP/8080
blocked new tenant connections while the TCP/8081 control returned HTTP 200.
After restoring the rule, both ports returned HTTP 200. The same sequence
passed after the DaemonSet replaced the HBN Pod and the node-local NVUE
endpoint was rebound to its new address. Repeat each phase
after confirming its effective NVUE ACL. Capture on both the worker and
tenant to identify any parallel forwarding path. This qualifies the tested
IPv4 host-PF flow. Hardware offload requires separate qualification.

Check the `nl2docad` PID, its live ACL control filesystem, the stock agent's
`/ready` endpoint, and LLDP snapshot updates. Verify six Ready service Pods
per worker, automatic DPF maintenance clearance, successful packet transfer
after Pod replacement and the connector's terminal report.

### Guestless top-of-rack router

Set `tasks.deploy-devlab.router` in the Devlab profile passed to the full DSX generator with `--devlab-profile`. The task uses the workspace SSH connection to provision an unprivileged system container on the simulation host. FRR runs inside that container. The host provides a management bridge with package access and a separate 9216-byte Ethernet segment for each worker port. Each segment connects one router interface to the corresponding worker's `p0` or `p1`.

The NVL72 fleet's 36 DPU workers can share a mapped host UID. If tenant Pod events report `unable to join session keyring` and `disk quota exceeded`, compare that UID's usage in `/proc/key-users` with `kernel.keys.maxkeys` on the simulation host. The Spark NVL72 environment uses a runtime `kernel.keys.maxkeys` value of `12000` to give the workload room to create its session keys.

| Router parameter | Required value |
| --- | --- |
| `name` | Unique container instance name for the fleet router. |
| `image_fingerprint` | Full Incus fingerprint of a Debian system image with systemd and apt. On deploy, DANTE uses the copy in the default project or retrieves that exact fingerprint from the Incus `images:` remote. Pre-import custom images into the default project. The NVL72 first-install profile supplies `image_stream: debian:bookworm:arm64:default` to the workspace generator, which resolves this field to an exact fingerprint before the task runs. |
| `router_id` | Unique IPv4 loopback address advertised by FRR. |
| `asn` | Local BGP ASN accepted by the HBN workers. |
| `workers` | Exact container names of the fleet-owned workers. |

The task checks each worker's fleet label, container NIC and host bridge peer before binding the port to the worker's OVS datapath. On Docker hosts, setup adds forwarding rules scoped to the fleet management bridge so package and image downloads remain reachable under Docker's default forwarding policy. Inbound forwarding from outside the bridge permits established replies. Each isolated rack link also permits IPv4 and IPv6 traffic whose incoming and outgoing bridge both match that link, including the IPv6 neighbor discovery required by unnumbered BGP. Teardown removes the rules with their owned bridges. Enrollment and router convergence share the fleet timeout. Inspect FRR on the simulation host with `vtysh -c 'show bgp summary'` from the router component terminal and inspect each HBN peer from its service Pod. The independent vmctl fleet continues to use its own router.

### Recover an enrolled simulated host

When NICo records a terminal DPF provisioning error, first match the failed
machine to its successful Devlab Scout session, BMC MAC and DPF serial. Confirm
that the replacement runtime is healthy and that the host has no pending reset.
Request a reset of that host through `nico-admin-cli managed-host reset set
--machine "$HOST_ID" --update-message "$REASON"` and read back the request.
Stock NICo removes and recreates its DPF resources.

DPF can rotate a simulated BMC's root password during provisioning. When
credential reconciliation is enabled for bound guestless DPUs, the fleet
discovery check also handles an early `AvoidLockout` on a fleet-owned DPU. It
verifies the per-MAC record and the observed simulator listener, repairs a
confirmed factory-to-site rotation using the Vault record version, and permits
one authenticated recovery per endpoint during discovery. The terminal
readiness check reads Site Explorer's result for each DPU. If a completed DPU
has an `AvoidLockout` error, Devlab matches its BMC IP and MAC, asks Core to
explore it with the current credential, and verifies its system serial. Only
then does Devlab clear the error on that IP and verify the refreshed report.
An unresolved error fails the task and identifies the affected DPU.

If Site
Explorer reports an authentication failure, verify the deployment credential
against the administrator account on that exact Redfish endpoint. Use NICo's
per-MAC BMC credential API for the verified credential, clear the exploration
error for that IP and MAC, and refresh that endpoint. Inspect the persisted
exploration result. A successful refresh command can also persist an error.

Once the replacement DPU has its own BFB transfer and boot receipt, run
`join_guestless_workers.py` for its bound Node using the original tenant, host
and fleet settings, including `--preserve-conntrack-size` for this profile.
On each kube-proxy container creation, the worker's NRI adapter projects the
current kubelet-mounted configuration with `conntrack.maxPerCore=0`. This
preserves the host's shared conntrack size across tenant ConfigMap regeneration.
The helper can recreate the cordoned tenant Node after DPF removes it. Its
kubelet supplies the new Node status. Flannel's bridge delegate reconciles the
gateway if the tenant assigned a different Pod subnet. Verify the new DPU UID,
service Pods, Node health, fabric peers and the host/DPU pair in NICo.

Once NICo reports the host Ready and the reset request has cleared, inspect
the host's `host-update` health report. Match the issuer, target and message
to the operator's reset request. If that report contains only the matching
`HostUpdateInProgress` alert, clear it with `nico-admin-cli machine
health-report remove "$HOST_ID" host-update`. Verify the host becomes
tenant-usable in the REST inventory and Healthy in Infra UI.

## Execution

```bash
src/dante/dante --workspace /absolute/path/to/private-workspace execute --workflow deploy
```

Use the complete example's `deploy` workflow so prerequisite task results are
available. The local inventory preparer has a separate `prepare` workflow.
Initial Scout configuration loading uses the remaining workflow deadline,
capped at StratumSIM's supported one-hour request limit, for the client and
owned Scout server. The whole enrollment deadline can also include waiting for
Day 0 declarations. An uncertain submission retains its marker and is never
automatically replayed.

The connector saves the exact Scout payload in a dedicated, owned ConfigMap,
bound to the fleet fingerprint and current Core CA. It configures the Scout
process with `--config` before fresh admission. Startup restores models and
catalogs, but does not admit missing agents. Only a prepared admission intent
and zero native records, including unsupported records, permit the single HTTP
configuration submission. A lost reply leaves that intent fenced.

Existing admitted agents use startup restoration only. The connector requires
consistent saved generations, verifies the active inventory generation, and
refuses to overwrite a changed payload or CA. A bootstrap rollout requires idle
native actions. The attached Deployment uses `Recreate` so two Pods cannot run
actors against the same persistent journal. Transient Core connection setup is
retried before the enrollment callback begins; callback failures are not
automatically retried.

For GB200 hosts with attached BlueField DPUs, the Scout image must support
native physical-pair factory-MAC derivation. The connector preserves the
selected rack and its power ancestors as metadata, with protocol listeners
disabled for the retained physical metadata. Each native DPU agent also has a
Redfish device model in `port_map` mode bound to `127.0.0.1`, with port `0`
requesting a unique runtime port. This provides the device state used by native
health reporting; these internal listeners have no hardware BMC address or
published route. Faults in the separate hardware simulator process do not
automatically propagate into the agent process. The host boot MAC supplies the
DPU's host-facing factory identity;
the DPU uses its separate boot MAC and source address for management traffic.
The hardware image must project these same identities into Redfish.
After native admission succeeds, the connector observes the selected DPU models
and starts only those that are stopped, then verifies their actual loopback
listeners. Recovery observes running models without reloading the configuration
or replaying Forge registration.

For the workshop's tenant network exercise, the Scout image must validate and
store the resolved IPv4 security-group rules with its modeled DPU interface.
Native status must report the policy ID, version and source only after reading
back that committed configuration. Invalid or unsupported policies must reject
the configuration; returning to the admin network must clear the tenant policy.
This models configuration convergence, not packet filtering or guest traffic.

Dry-run mode validates declared inputs and returns a planned result without
remote connections. Local prepared files must exist for downstream tasks that
read them.

For switches, the connector verifies the prepared NVOS MAC and static address
against expected inventory and observed NVUE, SSH/SFTP and NMX-C listeners.
It sets `nvosIpAddress` through native Core reconciliation, allowing Site
Explorer to reserve the interface and the switch controller to associate it.
Core and dedicated RMS Pods forward the switch address on ports 443, 22 and
9370 to the observed hardware simulator ports. This uses the existing isolated
Pod routes and `pod-ports` deployment mode; no Stratum direct-connect gateway is
required. Missing transports, conflicting addresses and changed fleet identities
stop enrollment.

## Failure and ownership

The current Core chart may publish both `carbide-api-site-config.toml` and
`nico-api-site-config.toml`. The connector updates both when their complete
contents are identical. Conflicting aliases or unrelated duplicate
`site_explorer` sections stop the workflow before either file is changed.

Errors stop the workflow. Existing resources from another owner or conflicting
identities are refused. No database machine records, cleanup completions, or
healthy/Ready states are injected. Retain the private workspace and task logs
for readback before retrying an uncertain enrollment.


Selected `bluefield-dpu` equipment must be attached to a selected compute host
using `attachments: [{kind: pcie_card, slot: "1", equipment: <dpu-label>}]`.
Prepare and import inventory before connecting the fleet. DANTE declares each
DPU's BMC and OS interfaces on its expected host, preserves `DPU_MODE`, and
starts a native DPU agent bound to the discovered host/interface IDs. DPF and
VM lifecycle remain disabled. Each DPU's mutable admin interface is separate
from its Forge source interface. Successful registration does not prove Ready
capacity, OS boot or tenant connectivity.

## Go host Scout

The [dedicated NVL72 workshop profile](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/nico-simulator-factory/workshop-dedicated.yaml)
selects a shared Go host Scout and a separate shared Go DPU agent. A single Go
process manages the hosts through bounded workers. Source addresses, interface
IDs, serials and per-machine certificates remain distinct. Private machine
credentials and mutation journals live on the fleet PVC. A lost registration or
callback reply is retained as uncertain; it is not replayed automatically.

The Go sidecar exposes `/healthz`, `/config` and `/status` on private Pod port
8092. Status omits private credentials and stays responsive during slow Core
calls. The hardware inventory generation and revision fence every fleet probe.
The synthetic validation plugin accepts only the configured immutable Scout
image and the fixed `probe device-running` entrypoint. NICo owns the normal
validation, discovery, reboot and Ready state transitions.

Each workshop DPU represents one BlueField attached to a simulated host. StratumSIM
supplies the hardware model. The fleet proxy serves its Redfish BMC, and one shared
Go DPU agent maintains a distinct NICo session for each device. These components
run in containers without a guest OS or KVM.

In the BlueField-3 DPF profile, the proxy persists the BMC RShim setting for each
device. A DPF Redfish `SimpleUpdate` for `DPU_OS` records the selected BlueField
bundle and returns a simulated task that DPF can poll. The device-specific
configuration in the request must match the DPU's MAC. Task completion confirms
that the proxy persisted the simulated image selection. OS startup and DPU
cluster membership have separate readiness checks.

The shared DPU agent persists the modeled interface assignment before reporting it to NICo. For a workshop instance it checks the NICo instance ID, network configuration version, parent interface and tenant interface UUID. The current Go implementation supports one physical IPv4 Ethernet Virtualizer interface with no attached security group. Returning to the admin network clears the modeled tenant assignment. Native DPU instance services on port 7777 are available in native-agent mode. For GB200 compute trays, the proxy can answer NICo’s one-level Systems and BootOptions collection reads by fetching each member from the same authenticated BMC.

When `fleet.initialize_hardware` is enabled, Devlab reads the
active Stratum deployment using `GET /api/v1/deployments/current` before
creating the role containers. A local Redfish provider or a Scout Host OS image enables this read automatically. The selected dataset digest, PCIe attachments,
system serials and host boot PF must agree. The hardware view is mounted
read-only at `/etc/devlab/hardware.json`. The optional router setting
`host_os_image_fingerprint` selects the upstream Scout discovery image for
the Host OS. With this image selected, Devlab omits its host Scout reporter.
Each Host OS requests the site's NICo PXE instructions on its host-facing PF.
The launcher checks the selected ARM64 discovery image, PF MAC and NICo
interface UUID before releasing the upstream `forge-scout.service`. The
service checks the PXE-delivered CA against the selected site's CA. Bootstrap
waits for the stock process and a site-issued machine certificate in each guest.

Set `router.dpu_os_image_fingerprint` to the imported ARM64 DPU OS
fingerprint to prepare the paired BlueField worker during chassis setup.
This selects the live Stratum hardware read as well. Pass the same fingerprint
to the worker join helper's `--worker-image` option. The helper checks the
read-only hardware record before starting the worker. DPF and Kubernetes install
the agent and service pods after the worker joins.

For host and DPU BMCs, `fleet.redfish_providers` selects the owner of Redfish
separately for each role. Set `local` with that role's native OpenBMC image
fingerprint in `endpoint_images`, or use `stratum` for its compatibility
route. With `local`, the published TCP listener connects to port 443 of the
containerized BMC and preserves its TLS, credentials and response body. A disconnected
BMC fails its request. Provider selection never changes in response to a
timeout or a Redfish status. Omitted roles keep the existing routing. The
factory account is initialized on first boot and later account rotation is
owned by the BMC.

### Chassis image preparation

Generated chassis workspaces set `tasks.deploy-devlab.rack_images` from the selected
DSX build inputs. This first stage runs on the configured ARM64 SSH host, publishes the four
role images in its registry, and imports their container archives into the shared image store.
The Host BMC and DPU BMC use the same inventory-enabled Rust parent built from
the pinned infra-controller source and runtime image. At startup the service binds the
Stratum tray and attached DPU serials and interface MACs to the library's Wiwynn
and BlueField models. The report records the OCI digest and image fingerprint per role. Provisioning takes these
fingerprints directly from the stage result. To run image preparation alone, set the site's
and fleet's `skip` values to `true` and run the same task.

To resume with images already running on a rack, omit `rack_images` and supply
the verified Host OS and DPU OS fingerprints under `router` and the two BMC
fingerprints under `fleet.endpoint_images`. For container management placement,
worker bootstrap and its reconciliation timer use the deployment's own
`kubectl`. The native DPU join waits for the DPF installation reboot before
starting the tenant kubelet bootstrap.

| Parameter under `rack_images` | Meaning |
| --- | --- |
| `registry` | Build-host OCI registry and repository namespace. |
| `revision` | Full infra-controller commit selected for this deployment. |
| `source_path` | Absolute path of the build-host infra-controller checkout. |
| `builder` | Name of the configured Buildx builder on that host. |
| `registry_insecure` | Use HTTP for manifest lookup in an explicitly configured HTTP registry. Defaults to false. |
| `bmc_image` | Optional digest-pinned upstream Rust BMC image in that registry. Otherwise resolve the revision tag and build it from the selected commit if missing. |
| `bmc_os_image` | Optional digest of the ARM64 `bmc-packages` stage in the site registry. A warm build can reuse this Ubuntu system package layer while rebuilding the BMC from its selected source. |
| `scout_input` | Optional absolute build-host directory containing the upstream Scout discovery receipt and squashfs. Otherwise build them from the selected revision. |

For example, the following task configures a build-only run, using the same SSH host as the parent DSX deployment.

```yaml
tasks:
  deploy-devlab:
    rack_images:
      registry: spark-devtech2:5000/nico
      revision: d7f1b5b675cbad7c7630389ea555d3e214b1ee1e
      source_path: /home/devtech2/nico/nico-full-spark2-20261112/infra-controller
      builder: dante-nico-nico-full-spark2-20261112
      registry_insecure: true
    site:
      skip: true
    fleet:
      skip: true
```
