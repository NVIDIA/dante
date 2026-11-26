<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# A separate NICo site for a simulated factory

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
| Equipment | Your authorized source dataset, copied into the private workspace; no private datacenter dataset is bundled |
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
   deployment. `['*']` selects all racks. The supplied VR profile describes
   18 compute trays, nine switches and eight power shelves per rack. Other
   rack families require an explicit profile/adapter, not renamed vendor data.
3. Ensure images are accessible to the new namespaces. The simplest supported
   lab path uses the local registry already configured by DANTE. External
   registries need image-pull Secrets. For Core, Flow and Scout, set
   `prepare-nico-simulator-site.image_pull_secrets` to Secrets in
   `base_core_namespace`; the task copies them into its owned namespaces.
   For Stratum/RMS, use the existing `prepare-rms-stratumsim-assets` task and
   the deployment tasks' image-pull Secret settings.
4. From the DANTE checkout:

   ```bash
   just dante-build
   .build/dsx/bin/dante --workspace /absolute/path/to/private-workspace execute --workflow deploy
   ```

The local inventory preparer writes `factory-equipment.yaml` and
`factory-expected.json` with mode 0600. It adds explicit deterministic simulator
identities where absent, matching boot NICs, and Redfish listeners for power
shelves that lack them. It preserves declared management MACs and serials.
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

**Discovery is not Ready capacity.** The current simulated Scout path stops
before modeled cleanup, reboot-triggered rediscovery and complete host inventory.
The connector never sends cleanup-completed or forces machine health/state.
VR power-shelf RMS support is also an independent compatibility gate. Firmware,
OS provisioning, tenant networking and SSH are not established by this workflow.
