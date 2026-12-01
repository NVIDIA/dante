<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# deploy-nico-stratum-sim

This task belongs to the optional StratumSIM integration. Its task code lives
under `src/dante/tasks/dsx/stratumsim/`; the client, embedded adapters and lab
compatibility code live under `src/dante/pkg/dsx/stratumsim/`. See that package's
`README.md` for the dependency boundary and removal checklist.

## Operator-supplied equipment datasets (staged support)

Set `dataset_file` to a YAML file inside the workspace to load equipment such as
Brickyard instead of the default H100 fixture. The file is read by DANTE and
uploaded to the pod through `POST /api/v1/config/load`; it need not be built into
the image. It does **not** replace `/etc/stratumsim/config.yaml`, which configures
the simulator service itself.

```yaml
tasks:
  deploy-nico-stratum-sim:
    namespace: stratumsim-brickyard
    dataset_file: datasets/brickyard.yaml
    image: registry.example:5000/dante/stratumsim:tested-arm64-version
```

Copy the trusted equipment document to `datasets/brickyard.yaml` before running
the workflow. Absolute paths are accepted only after resolving inside the
workspace; escaping symlinks, URLs, multiple YAML documents, duplicate labels,
invalid references, containment cycles, and conflicting listeners are rejected.
The maximum file size is 32 MiB. The complete equipment document is preserved
in the upload, including power feeds, cooling records, protocol configuration,
and physical containment. Potential protocol credentials are excluded from
the manifest serialized into workflow reports.

Loading and starting are separate operations. Deployment verifies the source
fingerprint and every equipment label/type through the paginated inventory API;
it does not start the entire datacenter. A matching retry observes and reuses
the loaded document. A different or unowned document is rejected, not replaced.
The Deployment annotation also prevents switching an existing namespace between
dataset and single-host modes. Use a separate namespace/workspace or an explicitly
authorized teardown. Memory-mode pod replacement loses the inventory; rerun
deployment to reload the same workspace document.

Generate a separate workspace with `--stratumsim-only
--stratumsim-dataset-file datasets/brickyard.yaml` and the normal host, source,
SSH, image, and port arguments. The generator selects a dataset-specific
namespace consistently for deploy, integration, validation, and destroy. It does
not copy the YAML or change the legacy workflow families.

**Boundary:** this task verifies dataset loading, not NICo enrollment.
`integrate-nico-stratum-sim` starts the selected racks, registers their modeled
identities, reconciles per-host DHCP/PXE and simulated Scout enrollment, and
verifies managed inventory and REST/UI resources. Selection defaults to one
rack; the full loaded dataset is not implicitly started or enrolled. Rack and
component operational readiness still depends on compatible component managers.
Do not use a successful loader run as evidence that NICo/UI inventory is ready.
Without `dataset_file`, the existing single-host workflow is unchanged.

## Single-host deployment

Deploys one StratumSIM instance from an image already stored in the target
Spark registry. The task creates a DANTE-owned namespace, ConfigMap,
single-replica Deployment, and ClusterIP Service in MicroK8s. NICo components
use `http://stratumsim.stratumsim.svc.cluster.local:8088` by default.

The task starts a supervised Spark-loopback `microk8s kubectl port-forward` to
the Service, then uses DANTE's managed SSH-forward client to retain a private
operator-side listener. It verifies `/api/v1/health` through that exact path and
publishes `StratumSIM API` in the Visualizer Links tab. It never starts an
unmanaged `ssh -L` process or exposes the Spark API directly on the workstation.
By default it also loads and starts one `dgx-h100` simulator and exposes its
HTTPS Redfish listener at TCP 10000 for the NICo integration task. A small
sidecar launched from the matching versioned NICo runtime image normalizes a
trailing slash on Redfish collection paths before forwarding to StratumSIM;
this covers NICo clients that request `/Managers/` while the simulator serves
its advertised `/Managers` resource. The same compatibility sidecar normalizes
the `dgx-h100` service-root vendor from `ami` to `AMI`, matching NICo's
case-sensitive DGX platform detection, and supplies the current Redfish
Manager `DateTime` required by NICo's pre-ingestion time-sync check. For
simulator writes, it also removes `If-Match` before forwarding because this
StratumSIM release compares the supplied pre-write ETag with the post-write
representation and otherwise rejects NICo's valid BIOS update with HTTP 412.
The sidecar also maps NICo's legacy DGX lockdown path `/Bios/SD` to
StratumSIM's Redfish `/Bios/Settings` representation. Because the simulator's
support-only `dgx-h100` profile rejects state-changing BIOS and Host Interface
requests, the sidecar acknowledges only NICo's lockdown PATCHes and reports
their locked AMI state through the corresponding BIOS and Host Interface
reads. NICo still initiates and verifies the operation; no NICo persistence is
bypassed. These compatibility changes are confined to the dedicated lab
sidecar. Configuration loading and simulator startup are reconciled until
Redfish is live, so a Service endpoint transition during a Deployment rollout
cannot leave the replacement pod unconfigured.

The locked representation supplies both AMI (`KCSACP`, `USB000`, disabled Host
Interface) and Viking (`KcsInterfaceDisable`, `RedfishEnable`) fields because
NICo's two Redfish readers classify this DGX profile differently.

A second, non-root pod-local adapter corrects the unmodified simulator's BMC
identity projection after host DHCP. For BMC Ethernet-interface GETs it preserves
upstream authentication failures, then reads the exact native `dante-bmc` static
lease instead of the host lease. Missing or invalid native BMC state produces
HTTP 503; the initial empty network catalog passes the Redfish-only profile
through. Port 10002 is reserved on pod loopback and is not exposed by the
Service. No StratumSIM source patch is required; native DHCP/PXE stays unchanged.

The sidecar exposes the simulated host NIC and its HTTP boot option, including
the `Boot.BootOptions` collection link and `Boot.BootOrder` on the System
resource that NICo reads when verifying boot order.
Trailing-slash requests are routed through the same compatibility handlers,
so `/Systems/DGX/` and `/Systems/DGX` expose the same boot configuration.
The boot-options collection includes expanded member data for NICo's AMI
client, as well as links to the individual boot-option resource.
The System serial is normalized to the same deterministic short serial used
by NICo's Expected Machine registration; the upstream simulator serial remains
available through the control API and in DANTE's integration result.

## Images and build provenance

`redfish_proxy_image` is not the StratumSIM image and does not identify a
separately built Redfish product. The task uses two image references to launch
three containers when Redfish is enabled:

| Configuration | Image source | Containers using it |
|---|---|---|
| `image` | Operator-built or otherwise pre-published StratumSIM image in the target registry. This task does not build or push it. | `stratumsim` (or the configured `name`). |
| `redfish_proxy_image` | Existing `nico-runtime-container` image built and pushed by `build-nico-images`, unless explicitly overridden. | Both `redfish-path-proxy` and `bmc-identity-proxy`. |

The full workflow first checks out the configured `infra-controller` revision
and runs [build-nico-images](deploy-nico.md#build-nico-images) on the SSH build host.
That task invokes the checkout's `make images` target with the configured
registry, image tag, and detected target architecture. The upstream
`images-core` target invokes `images-base`, which builds and pushes the NICo
runtime image with Docker Buildx:

| Target architecture | Dockerfile relative to the `infra-controller` checkout | Base image in the inspected Dockerfile |
|---|---|---|
| `arm64` (DGX Spark) | `dev/docker/Dockerfile.runtime-container-aarch64` | `arm64v8/debian:12-slim` |
| `amd64` | `dev/docker/Dockerfile.runtime-container-x86_64` | `debian:12-slim` |

The Dockerfiles belong to NICo, not DANTE or StratumSIM. Their contents are
determined by the selected NICo revision. DANTE reuses the runtime environment
for `nginx`, `openssl`, and `python3`; an explicit override must provide those
tools as well.

For ARM64, the runtime-image portion of the upstream build is equivalent to
the following command, run from that checkout after setting
`NICO_IMAGE_REGISTRY` to the registry namespace and `NICO_IMAGE_TAG` to the
selected version tag. This illustrates what `build-nico-images` already
triggers; it is not an additional step required by `deploy-nico-stratum-sim`.

```bash
docker buildx build \
  --platform linux/arm64 \
  --push \
  --file dev/docker/Dockerfile.runtime-container-aarch64 \
  --tag "${NICO_IMAGE_REGISTRY}/nico-runtime-container:${NICO_IMAGE_TAG}-arm64" \
  .
```

The destination is `<registry>/nico-runtime-container:<tag>-<architecture>`.
Here, `registry` is the complete namespace returned by `build-nico-images`,
including any host, port, and repository prefix; for example, a registry
namespace ending in `/nico` produces repository `nico/nico-runtime-container`.
Neither a Spark hostname nor a NICo revision is hardcoded in this task's
default image selection.

There are no separate image builds or registry pushes named
`redfish-path-proxy` or `bmc-identity-proxy`. Those are container names in the
pod. DANTE supplies their compatibility code at deployment time:

- `src/dante/pkg/dsx/stratumsim/stratumsim.go` generates the nginx configuration and
  startup command, and embeds the Python adapter into the manifest.
- `src/dante/pkg/dsx/stratumsim/stratumsim_bmc_proxy.py` implements the BMC identity
  and simulated BIOS/Host Interface adapter. It is mounted from a ConfigMap,
  not baked into the NICo runtime image.

Updating this adapter requires deploying the updated DANTE-generated
configuration and restarting the affected processes, not rebuilding the NICo
runtime image unless its tool requirements change. A ConfigMap-only update
does not itself trigger a Kubernetes Deployment rollout. No StratumSIM source
modification is required for these adapters.

## Manually build and publish the StratumSIM application image

This manual lab packaging procedure uses the runtime Dockerfile below and an
existing lab registry. It builds the StratumSIM application image,
independently of `build-nico-images` and the shared NICo runtime image used by
the two proxies. These commands are instructions; adding this documentation
does not execute a build, push, or deployment.

### Prepare the Linux ARM64 binaries and build context

Run the build and push commands on the ARM64 host through your existing SSH access.
Use a directory containing exactly the Dockerfile below and the two trusted
release binaries named `stratumsim` and `stratumsimctl`. Both binaries must be
Linux aarch64/ARM64 builds of `v0.2.0-rc10` for the example tag. An ARM64 macOS
binary will not work. Docker `--platform` selects the image platform; this
Dockerfile only copies binaries and does not cross-compile Rust.

Obtain the two binaries from the matching StratumSIM Linux ARM64 release or
build both from the selected source revision on a configured native Linux
ARM64 development host. The source-build alternative is:

```bash
cargo build --locked --release -p stratumsim -p stratumsimctl --bins
```

For a source build, copy `target/release/stratumsim` and
`target/release/stratumsimctl` into the separate image directory. Use the
checkout's required Rust toolchain, native build dependencies, and existing
authenticated access to private dependencies. Use a new version/source-specific
tag when building a revision other than the release shown here. Keep source
packaging outside the upstream product workflow; `Dockerfile.registry` builds
a different registry service, not this simulator.

```bash
file stratumsim stratumsimctl
sha256sum stratumsim stratumsimctl
```

Require ELF aarch64/ARM64 binaries and retain their checksums and source/release
revision. The build directory should contain `Dockerfile`, `stratumsim`, and
`stratumsimctl`.

### Save this runtime Dockerfile

```dockerfile
FROM ubuntu:24.04

RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      ca-certificates curl libssl3 libsqlite3-0 \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 --create-home stratumsim

COPY stratumsim /usr/local/bin/stratumsim
COPY stratumsimctl /usr/local/bin/stratumsimctl

RUN chmod 0755 /usr/local/bin/stratumsim* \
 && mkdir -p /etc/stratumsim /var/lib/stratumsim \
 && chown -R stratumsim:stratumsim /var/lib/stratumsim

USER stratumsim
WORKDIR /var/lib/stratumsim

EXPOSE 8088/tcp
EXPOSE 8089/udp

HEALTHCHECK --interval=10s --timeout=3s --retries=12 \
  CMD curl --fail http://127.0.0.1:8088/api/v1/health || exit 1

ENTRYPOINT ["/usr/local/bin/stratumsim"]
CMD ["--simulator-config", "/etc/stratumsim/config.yaml", \
     "--db-mode", "file", \
     "--db-path", "/var/lib/stratumsim/state.db"]
```

The binaries are supplied at build time; simulator configuration is supplied
at deployment time. DANTE mounts `/etc/stratumsim/config.yaml` and the writable
state directory, and supplies Kubernetes arguments as described under
[How MicroK8s launches the containers](#how-microk8s-launches-the-containers).
The image's `CMD` is its default and may be replaced by those pod arguments.
Kubernetes readiness uses the probe in the pod manifest; the Dockerfile
`HEALTHCHECK` is not automatically a Kubernetes readiness probe.

### Build and check the local ARM64 image

From the image directory on the ARM64 host, run:

```bash
docker build --platform linux/arm64 \
  --tag dante/stratumsim:v0.2.0-rc10-arm64 .

STRATUMSIM_LOCAL_IMAGE=dante/stratumsim:v0.2.0-rc10-arm64
docker image inspect "$STRATUMSIM_LOCAL_IMAGE" \
  --format '{{.Os}}/{{.Architecture}}'
docker run --rm --platform linux/arm64 \
  "$STRATUMSIM_LOCAL_IMAGE" --version
docker run --rm --platform linux/arm64 \
  --entrypoint /usr/local/bin/stratumsimctl \
  "$STRATUMSIM_LOCAL_IMAGE" --version
```

Require `linux/arm64` and the expected release version from both executables.
These short-lived `docker run` commands check binary startup; DANTE still
deploys the service through Kubernetes. Resolve missing shared libraries before
publishing. These checks do not prove simulator startup with the mounted
configuration or NICo registration.

### Tag and push to the lab registry

Replace the example registry hostname in `registry.example:5000` with your registry hostname. This example uses `registry_insecure: true`.
For that HTTP lab registry, Docker Engine must already allow the exact registry
endpoint in its existing `insecure-registries` configuration; preserve other
daemon settings. DANTE's YAML flag alone does not configure an arbitrary Docker
client. For a TLS registry, use its HTTPS endpoint and trusted CA configuration
instead. MicroK8s image-pull trust is configured separately.

```bash
STRATUMSIM_REGISTRY=registry.example:5000
STRATUMSIM_TAG=v0.2.0-rc10-arm64
STRATUMSIM_REMOTE_IMAGE="${STRATUMSIM_REGISTRY}/dante/stratumsim:${STRATUMSIM_TAG}"

curl --fail --silent --show-error \
  --noproxy "${STRATUMSIM_REGISTRY%:*}" \
  "http://${STRATUMSIM_REGISTRY}/v2/"
docker tag "$STRATUMSIM_LOCAL_IMAGE" "$STRATUMSIM_REMOTE_IMAGE"
docker push "$STRATUMSIM_REMOTE_IMAGE"
```

Destination: registry `registry.example:5000`; repository `dante/stratumsim`;
tag `v0.2.0-rc10-arm64`. Preserve an existing published tag; use a new tag for
rebuilt or changed binaries because the deployment uses
`imagePullPolicy: IfNotPresent`.

### Verify publication and configure DANTE

```bash
docker image inspect "$STRATUMSIM_REMOTE_IMAGE" \
  --format '{{json .RepoDigests}}'
curl --fail --silent --show-error --head \
  --noproxy "${STRATUMSIM_REGISTRY%:*}" \
  -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json' \
  "http://${STRATUMSIM_REGISTRY}/v2/dante/stratumsim/manifests/${STRATUMSIM_TAG}"
```

Require successful push output, a repository digest, and HTTP 200 for the
manifest. Record the image reference, digest, binary checksums, and source
revision. Set the deployment's StratumSIM application image to the published
reference. Leave `redfish_proxy_image` derived from the NICo build results, or
keep its explicit override pointing to the NICo runtime image for a standalone
run without those results:

```yaml
tasks:
  deploy-nico-stratum-sim:
    image: registry.example:5000/dante/stratumsim:v0.2.0-rc10-arm64
    registry_insecure: true
```

Apply the image choice through the workspace's canonical configuration/generator
rather than editing only rendered workflow output. The StratumSIM-only generator
exposes `--stratumsim-image` together with `--stratumsim-only` and a matching
`--stratumsim-source-revision` full commit. The generated task uses the selected
tag for its registry lookup and builds that source only when the image is
missing. Set `--stratumsim-source-repository` for another source mirror. Keep the remaining
workspace settings and the selected release's fixture/API contract consistent.
Then run the existing `deploy-nico-stratum-sim-only` workflow and verify rollout,
readiness, and the running container image ID. Pushing an image does not change
an existing pod by itself. On the MicroK8s host, inspect each container's image
reference and resolved image ID with:

```bash
microk8s kubectl -n stratumsim get pods -l app=stratumsim \
  -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{range .status.containerStatuses[*]}{.name}{"\t"}{.image}{"\t"}{.imageID}{"\n"}{end}{end}'
```

## How MicroK8s launches the containers

The task connects to the target over SSH and its NICo package client generates
and applies the following resources. Names below use the defaults:

| Resource | Name | Purpose |
|---|---|---|
| Namespace | `stratumsim` | Dedicated namespace labeled as DANTE-owned; an existing namespace with a different owner is rejected. |
| ConfigMap | `stratumsim-config` | Simulator configuration and DANTE adapter scripts, mounted read-only at `/etc/stratumsim`. |
| Deployment | `stratumsim` | One replica with the simulator and, when enabled, both compatibility containers in the same pod. |
| ClusterIP Service | `stratumsim` | Stable in-cluster API, WebTransport, and NICo-facing Redfish endpoints. |

DANTE sends the generated YAML to `microk8s kubectl apply -f -` on the target;
it does not start these containers with `docker run`. MicroK8s schedules the
pod and its container runtime pulls the referenced images from the registry
as needed. All three containers use `imagePullPolicy: IfNotPresent`, so cached
images can be reused. Registry reachability and any insecure-registry trust
must already be configured for MicroK8s; this task's `registry_insecure`
parameter controls its HTTP manifest preflight, not container-runtime trust.

When the selected simulator image is hosted at `nvcr.io`, a nonempty workflow
`ngc.api_key` and empty `image_pull_secrets` create or refresh the dedicated
`dante-dsx-registry` Secret before deployment. The task first verifies that the
namespace is DANTE-owned, or creates it with that ownership label. It refuses
an existing foreign namespace or a non-Dante-owned Secret of the same name.
Explicit `image_pull_secrets` are preserved and must already exist in the
namespace. When pull secrets are present, Kubernetes pulls all Pod images and
the existing rollout/readiness checks validate them; anonymous manifest probes
are skipped for both the simulator and its compatibility image.

| Container | Startup command or arguments | Role |
|---|---|---|
| `stratumsim` | Image entrypoint with `--simulator-config /etc/stratumsim/config.yaml --db-mode <database_mode>`. | Runs the actual simulator. |
| `redfish-path-proxy` | `/bin/sh -ec <DANTE-generated command>`; generates a self-signed TLS certificate and nginx configuration under `/tmp`, then runs `nginx -c /tmp/redfish-proxy.conf -g 'daemon off;'`. | NICo-facing HTTPS and Redfish compatibility handling. |
| `bmc-identity-proxy` | `python3 /etc/stratumsim/bmc-proxy.py --api-port <api_port> --redfish-port <redfish_port> --label <redfish_label>`. | Native BMC identity projection and supported simulated lifecycle state. |

Both helper containers explicitly override the image startup command; they do
not launch another NICo server. The pod runs non-root (UID `10001` by default),
and its containers share a network namespace, permitting localhost traffic.
When the integration task enables native host networking, it adjusts the
simulator to UID 0 with only `NET_ADMIN` and `NET_BIND_SERVICE`, and adds a
DHCP compatibility sidecar with only `NET_BIND_SERVICE`. Redfish helpers remain
non-root; no container uses privileged mode or host networking.
With `redfish_enabled: false`, only the simulator container is created and no
Redfish proxy image is required.

### Service ports and request routing

The default NICo Redfish endpoint is
`https://stratumsim.stratumsim.svc.cluster.local:10000`. Service port 10000
targets the nginx container's named `redfish-proxy` port, **10001**, rather
than directly exposing the simulator's native Redfish listener.

| Entry point | Pod destination | Behavior |
|---|---|---|
| Service TCP `8088` | Simulator TCP `8088` | StratumSIM control API and health endpoint. |
| Service UDP `8089` | Simulator UDP `8089` | WebTransport. |
| Service TCP `10000` | nginx HTTPS TCP `10001` | NICo-facing Redfish requests receive DANTE compatibility handling. |
| nginx native forwarding | Simulator HTTPS `127.0.0.1:10000` | Native Redfish requests, with the configured normalization. |
| nginx adapter forwarding | Python HTTP `127.0.0.1:10002` | Selected BMC identity and BIOS/Host Interface operations; this port is not exposed by the Service. |

Some compatibility resources are answered directly by nginx. NICo-to-simulator
traffic stays inside the cluster and does not require an SSH forward. The
separate managed forwards described above provide operator/Visualizer access
to the simulator control API.

After applying the resources, DANTE waits for the Deployment rollout, checks
that the Service has exactly one ready endpoint, and reconciles simulator
configuration/loading until Redfish is available. It then establishes and
checks its managed operator access path. To inspect the resources without
changing them, run on the MicroK8s host:

```bash
microk8s kubectl -n stratumsim get deployment,pods,service
microk8s kubectl -n stratumsim get deployment stratumsim -o yaml
microk8s kubectl -n stratumsim logs deployment/stratumsim -c redfish-path-proxy --tail=100
microk8s kubectl -n stratumsim logs deployment/stratumsim -c bmc-identity-proxy --tail=100
```

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---:|:---:|---|
| `skip` | boolean | `false` | No | Skip deployment when `true`. |
| `image` | string | — | Yes | Existing target-registry image with an immutable tag or digest. |
| `image_pull_secrets` | list of strings | `[]` | No | Existing registry Secret names. Empty enables the owned `dante-dsx-registry` Secret for a selected NVCR image when `ngc.api_key` is configured. |
| `dataset_file` | string | empty | No | Workspace-contained equipment YAML. Replaces automatic H100 fixture loading, not the simulator runtime config. Dataset onboarding is staged as described above. |
| `namespace` | string | `stratumsim` | No | Dedicated DANTE-owned Kubernetes namespace. |
| `name` | string | `stratumsim` | No | Deployment and Service name. |
| `api_host` | string | `0.0.0.0` | No | API bind address inside the pod; other values are rejected. |
| `api_port` | integer | `8088` | No | Control API Service port. |
| `webtransport_port` | integer | `8089` | No | WebTransport UDP Service port. |
| `redfish_enabled` | boolean | `true` | No | Load and start the DANTE-owned NICo Redfish fixture. |
| `redfish_port` | integer | `10000` | No | In-cluster HTTPS Redfish Service port. |
| `redfish_proxy_image` | string | Derived from build results or verified cached NICo image and host architecture | Only for Redfish runs without either result set | Optional versioned image or digest containing `nginx`, `openssl`, and `python3`; overrides the NICo runtime image used for Redfish compatibility and native BMC identity projection. Its registry manifest is checked before deployment when no pull secrets are configured; otherwise Kubernetes rollout validates the pull. |
| `redfish_label` | string | `nico-dgx-h100` | No | Stable simulator label used for identity observation. |
| `redfish_type` | string | `dgx-h100` | No | NICo-facing StratumSIM equipment type. |
| `database_mode` | string | `memory` | No | Database mode for the single shared instance. |
| `run_as_user` | integer | `10001` | No | Non-root container UID. |
| `registry_insecure` | boolean | `true` | No | Use HTTP for the Spark registry manifest preflight. |
| `remote_forward_port` | integer | `18089` | No | Spark-loopback port forwarded to the ClusterIP Service. |
| `wait_timeout_seconds` | integer | `300` | No | Deployment rollout timeout. |

## Results

| Field | Description |
|---|---|
| `namespace` | StratumSIM namespace. |
| `name` | Deployment name. |
| `service` | ClusterIP Service name. |
| `image` | Deployed registry image. |
| `in_cluster_endpoint` | Stable endpoint used by NICo pods. |
| `redfish_endpoint` | Stable in-cluster HTTPS Redfish endpoint. |
| `redfish_proxy_image` | Resolved compatibility image when Redfish is enabled. |
| `redfish_label` | Simulator label containing the NICo-facing identity. |
| `private_endpoint` | DANTE-local managed SSH-forward endpoint. |
| `remote_forward_port` | Target-loopback port used by the managed Service forward. |
| `url` | Browser-facing Visualizer Swagger URL. |

## Example

The full StratumSIM workflow omits `redfish_proxy_image`: DANTE derives
`<registry>/nico-runtime-container:<tag>-<architecture>` from the preceding
`build-nico-images` result, including the detected target architecture.
An explicit override takes precedence. Standalone runs without that result
must supply the override; otherwise the task fails before changing deployment
state or forwards. No proxy image is required when Redfish is disabled.
Dry-run retains the build client's `remote` architecture placeholder without
probing the host; standard execution requires a resolved `arm64` or `amd64` result.

For this standalone example, replace the image placeholders with existing
registry images and versioned tags or digests:

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
    stratumsim_proxy:
      enabled: true
      path: /proxy/stratumsim/
      local_host: 127.0.0.1
      local_port: 18089

tasks:
  deploy-nico-stratum-sim:
    image: REGISTRY/STRATUMSIM_REPOSITORY:VERSION
    redfish_proxy_image: REGISTRY/PROXY_REPOSITORY:VERSION
    registry_insecure: true
    remote_forward_port: 18089

workflows:
  deploy-nico-stratum-sim-only:
    - deploy-nico-stratum-sim
```

The Service exposes TCP 8088, UDP 8089, and—when enabled—the single
NICo-facing Redfish listener on TCP 10000. Additional simulated device
protocols still need deterministic ports and explicit Kubernetes Services.
