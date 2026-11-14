<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo component workspace

For full-stack deployment, full or warm teardown, redeployment and resume, use
the [DSX workflow guide](DSX_WORKSPACE.md) and its DSX prompts and workflow names.
This guide documents the existing NICo component profile; its historical
filenames and workflow names remain valid for that profile and saved runs.

The workspace runs DANTE on the operator's macOS or Linux workstation and uses
DANTE's SSH client for NICo build, MicroK8s deployment, validation, diagnostics,
and cleanup on the target host. DANTE itself does not run on the target host.

## Canonical workflow files

The complete NICo lifecycle is two DANTE tasks:
[`deploy-nico`](../../pages/docs/Tasks/deploy-nico.md) and
[`destroy-nico`](../../pages/docs/Tasks/destroy-nico.md). Each runs a fixed,
internal sequence of stages (checkout, image build, MicroK8s, NICo releases,
VM lifecycle, validation, and so on) that is selected by flags such as
`vm_lifecycle` and `dpf_lifecycle.enabled` and configured through one nested
block per stage. The workflows therefore list `deploy-nico` or `destroy-nico`
rather than individual NICo steps; see the task pages for the stage order and
every stage parameter.

The generated workspace contains exactly these three workflow YAML files:

| File | Workflow | Purpose |
|---|---|---|
| `dante-deploy-nico-microk8s.yaml` | `deploy-nico-microk8s`, `deploy-nico-microk8s-cached` | Build and deploy NICo, or deploy the exact configured immutable tag after proving every required manifest is already cached; deploy both simulated-host environments, validate, diagnose, analyze, and export kubeconfig |
| `dante-destroy-nico-microk8s.yaml` | `destroy-nico-microk8s`, `destroy-nico-microk8s-warm` | Perform a clean-room reset, or remove workloads and simulated hosts while retaining registry data, images, Buildx cache, source, MicroK8s, and VM prerequisite packages for a faster repeat deployment |
| `dante-nico-microk8s.yaml` | `deploy-and-destroy-nico-microk8s` | Run the complete deploy-and-destroy lifecycle |

Do not create alternate `dante.yaml`, `dante-deploy-only.yaml`, reinstall
workflows, or pre-MicroK8s backups in the workspace root. Git history and the
templates in this directory are the source of truth.

## Prepare a new Ubuntu 22.04 or 24.04 target host

Run the following commands after logging in to the target as the same non-root
user that will be passed to the generator as `--remote-user`. The account must
be able to use `sudo`. These commands install the host-owned prerequisites that
DANTE expects to find before it can deploy anything: SSH, Git, Make, Snap,
Helmfile, and the official Docker Engine with Buildx.

```bash
sudo apt-get -o DPkg::Lock::Timeout=300 update &&
sudo apt-get -o DPkg::Lock::Timeout=300 install -y \
  ca-certificates curl git make openssh-server snapd

sudo install -m 0755 -d /etc/apt/keyrings
sudo curl -fsSL https://download.docker.com/linux/ubuntu/gpg \
  -o /etc/apt/keyrings/docker.asc
sudo chmod a+r /etc/apt/keyrings/docker.asc

sudo tee /etc/apt/sources.list.d/docker.sources >/dev/null <<EOF
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: $(. /etc/os-release && echo "${UBUNTU_CODENAME:-$VERSION_CODENAME}")
Components: stable
Architectures: $(dpkg --print-architecture)
Signed-By: /etc/apt/keyrings/docker.asc
EOF

sudo apt-get -o DPkg::Lock::Timeout=300 update &&
sudo apt-get install -y \
  -o DPkg::Lock::Timeout=300 \
  docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin &&
sudo systemctl enable --now ssh docker &&
sudo usermod -aG docker "$USER"

NICO_HELMFILE_VERSION=1.7.4
NICO_HELMFILE_ARCH="$(dpkg --print-architecture)"
NICO_HELMFILE_ASSET="helmfile_${NICO_HELMFILE_VERSION}_linux_${NICO_HELMFILE_ARCH}.tar.gz"
NICO_HELMFILE_TMP="$(mktemp -d)"
curl -fsSL --retry 5 --retry-all-errors \
  -o "${NICO_HELMFILE_TMP}/${NICO_HELMFILE_ASSET}" \
  "https://github.com/helmfile/helmfile/releases/download/v${NICO_HELMFILE_VERSION}/${NICO_HELMFILE_ASSET}"
curl -fsSL --retry 5 --retry-all-errors \
  -o "${NICO_HELMFILE_TMP}/checksums.txt" \
  "https://github.com/helmfile/helmfile/releases/download/v${NICO_HELMFILE_VERSION}/helmfile_${NICO_HELMFILE_VERSION}_checksums.txt"
grep "  ${NICO_HELMFILE_ASSET}$" "${NICO_HELMFILE_TMP}/checksums.txt" \
  >"${NICO_HELMFILE_TMP}/selected-checksum.txt"
(cd "${NICO_HELMFILE_TMP}" && sha256sum -c selected-checksum.txt)
tar -xzf "${NICO_HELMFILE_TMP}/${NICO_HELMFILE_ASSET}" \
  -C "${NICO_HELMFILE_TMP}" helmfile
sudo install -m 0755 "${NICO_HELMFILE_TMP}/helmfile" /usr/local/bin/helmfile
rm -rf "${NICO_HELMFILE_TMP}"
```

The 300-second APT lock timeout accommodates a newly booted Ubuntu host while
`unattended-upgrades` finishes. The `&&` boundaries intentionally prevent
Docker service and group configuration from running when package installation
did not complete. If either APT command still fails after the timeout, diagnose
the package manager process and rerun this block; do not delete APT or dpkg
lock files.

Log out completely and reconnect so the new `docker` group membership is
effective. Membership in the `docker` group grants root-equivalent access to
the host; use Docker rootless mode instead if that is the host's security
policy. DANTE only requires that the configured SSH user can run both
`docker info` and `docker buildx version` without `sudo`.

Stop here and return to the operator workstation before configuring SSH. Do
not run the following optional block from the target host. If the SSH command
you used to reach the target already works with the private key that you will
pass to the workspace generator, skip this block and reuse that key.

If key authentication is not already configured, run the following commands
on the operator workstation. Set `TARGET_SSH` to the real target user and
hostname or IP address. The overwrite check intentionally stops instead of
replacing an existing private key:

```bash
TARGET_SSH=username1@nico-host-1
SSH_KEY_PATH="$HOME/.ssh/id_ed25519"

install -d -m 0700 "$HOME/.ssh"
if test -e "$SSH_KEY_PATH" || test -e "${SSH_KEY_PATH}.pub"; then
  echo "Refusing to overwrite an existing SSH key: $SSH_KEY_PATH" >&2
  echo "Reuse it or choose a different SSH_KEY_PATH." >&2
  exit 1
fi
ssh-keygen -t ed25519 -N '' -f "$SSH_KEY_PATH" -C dante-nico
ssh "$TARGET_SSH" \
  'umask 077; mkdir -p "$HOME/.ssh"; cat >> "$HOME/.ssh/authorized_keys"' \
  <"${SSH_KEY_PATH}.pub"
ssh -i "$SSH_KEY_PATH" "$TARGET_SSH"
```

The private key stays on the operator workstation. DANTE currently requires an
unencrypted private key because it does not prompt for a key passphrase or use
an SSH agent. After the key test opens a target shell, or after reconnecting
with the key that already worked, run the following verification commands on
the target host. Verify the installed commands, Docker access, Snap, free
space, and sudo behavior:

```bash
command -v git
command -v make
command -v docker
command -v snap
command -v helmfile
helmfile --version
docker info >/dev/null
docker buildx version
df -h "$HOME"
sudo -n true
```

The canonical workflow requires at least 150 GB free on the filesystem holding
`/home/username1/nico`; adjust only through the generator's
`--minimum-disk-gb` option. `sudo -n true` must succeed for key-only operation.
Alternatively, password authentication can place the SSH user's sudo password
in the workspace's protected `SSH_PASSWORD` value; DANTE uses it as the default
for NICo sudo operations. Do not put a password in YAML or a shell command.

The full workflow also needs hardware virtualization. If the Ubuntu target is
itself a VM, enable nested virtualization in its hypervisor before continuing.
For the full VM lifecycle, verify the required host devices. DANTE later
installs QEMU, Packer, firmware, cross-compilers, binfmt handlers, and the VM
daemon:

```bash
test -c /dev/kvm
sudo modprobe vhost_vsock
test -c /dev/vhost-vsock
```

Both device tests must succeed. Hardware virtualization and the host kernel's
`vhost_vsock` support cannot be installed by DANTE. The
`install-nico-vm-prereqs` stage of `deploy-nico` loads `vhost_vsock`, installs and refreshes the
cross-architecture QEMU binfmt handlers, and grants the selected runtime user
access to `/dev/kvm` and `/dev/vhost-vsock`. Do not preinstall MicroK8s: the
generated workflow sets `install_if_missing: true` and installs it from the
configured snap channel.

The target also needs working DNS and outbound HTTPS access to its Ubuntu,
Docker, HashiCorp, Snap, Git, Go, and container-image sources. The value passed
as `--target-host` must resolve from the target itself and from MicroK8s pods
because it is also the address of the workflow's local image registry.

Use `--no-vm-lifecycle` only when `/dev/kvm` or `/dev/vhost-vsock` cannot be
provided. It sets `vm_lifecycle: false` on `deploy-nico` and `destroy-nico`, so
only the NICo control plane is deployed and no managed-host lifecycle is
exercised. This profile uses `build-nico-images.target: images` to build service
images for the target host's native architecture (`amd64` or `arm64`), without
the VM boot and machine-validation images. Normal VM workspaces retain
`images-arm64` and require an Arm64 target.

The reduced profile retains upstream health checks, strict workload readiness
and the stability interval, then probes the REST `/readyz` endpoint for HTTP
200. The probe runs on the SSH target through the existing REST forward at
`http://127.0.0.1:18388/readyz`; the generator derives the port from
`global.visualizer.nico_rest_proxy.local_port`. Keep `validate-nico.api_url`
in sync if changing that port manually. Full VM workspaces keep the authenticated
`lifecycle` API suite, whose populated-topology checks require racks and
allocations that an empty no-VM lab does not create.

## Run DANTE on Spark itself

Spark may also be the operator workstation. Generate the workspace on Spark
using its real hostname for `--target-host`, a Spark-local workspace, and an
existing Spark-local private key for `--ssh-key-path`. Use the generated
bridge-network Docker commands unchanged; do not set the SSH target to
`127.0.0.1` inside a bridge-network container. The configured user must still
authenticate to Spark's SSH server and satisfy the normal sudo/Docker checks.

See `docs/examples/dsx/NICO_SPARK_LOCAL.md` in the DANTE checkout for complete
commands, laptop browser access, and the optional native Linux host-network
variant. This changes where DANTE runs, not the chosen VM, DPF, or StratumSIM
workflow family. The remote-workstation instructions below remain valid.

## Generate the workspace

The default `--no-dpf` generates the normal NICo workspace described here.
To enable DPF, add `--dpf`.
DPF uses the existing single-node MicroK8s cluster and generates its own README;
see [DPF workspace details](NICO_DPF_WORKSPACE.md). Use `--dpf-host-arch amd64`
for an x86 target; the DPF default is `arm64`.

Build DANTE on the operator workstation from the checkout that contains this
guide:

```bash
docker build --progress=plain -t dante-local-run -f Dockerfile.dante .
docker run --rm dante-local-run:latest --help
```

Use the bundled `generate-nico-microk8s-workspace` skill and its generator
script. Supply a short logical workspace name; generated Docker commands append
it to `dante-local-run` so concurrent NICo workspaces do not share a container
name:

```bash
python3 src/skills/dsx/generate-nico-microk8s-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --workspace-name nico-workspace-1 \
  --target-host nico-host-1 \
  --remote-user username1 \
  --visualizer-port 8888 \
  --openapi-port 8091 \
  --kubernetes-proxy-port 18001 \
  --machines 3 \
  --force-inject 1 \
  --repository https://github.com/OWNER/infra-controller.git \
  --revision BRANCH_OR_COMMIT
```

SSH always requires the target-host username. To authenticate with a private
key instead of a password, also pass an existing key path:

```bash
  --ssh-key-path "$HOME/.ssh/id_ed25519"
```

The generator resolves the path, writes it to `ssh.ssh_key_path`, and adds a
read-only bind mount for the same path to every generated Docker command. It
does not copy the private key into the workspace or image. The key must be an
unencrypted private key that DANTE can read. Omit `--ssh-key-path` to use
password authentication instead.

`--machines M` creates `M` managed-host groups as `4M` guests on `M+2`
networks. `--force-inject N` assigns the first `N` groups to the existing
direct DPU-agent registration path and the remaining `M-N` groups to the full
Expected Machine, Site Explorer/Redfish, PXE/Scout, and DPU enrollment flow.
Deploy holds Site Explorer Machine creation off until all `N` direct agents
have registered. The `exercise-nico-machine-flow` stage creates every remaining Expected
Machine and then enables Site Explorer creation through Forge before polling
Core's predicted-host links. It re-arms those DPUs only after every link is
present, then waits for DPU enrollment before requiring the final REST
Expected Machine associations.
The generated `deploy-nico.validate-nico.expected_machine_count` is `M`. The default
`M=3`, `N=1` exercises both VM onboarding paths.

The generated lab config declares the VM admin and BMC relay networks as
`192.168.49.0/24` and `192.168.50.0/24` before NICo Core first starts, because
NICo materializes configuration-defined NetworkSegments during database
bootstrap. MetalLB uses the separate `192.168.176.0/24` range. During VM
deployment, the relay forwards DPU registry requests from
`192.168.49.1:5000` to the target host's local registry.

For a branch or tag, the generator resolves its current 40-character commit
with `git ls-remote` and uses that immutable value for every image tag. In an
offline environment, pass `--git-sha COMMIT_SHA`. Alternatively, omit
`--repository` and `--revision` to generate a template, then replace every
`REPLACE_WITH_...` value before running a standard workflow.

The generated Spark lab workflows explicitly set `NICO_SKIP_DPF: "true"` and
`NICO_SKIP_RMS: "true"` in `deploy-nico.deploy-nico-prerequisites.environment`.
They also set `dpf.enabled: false` in the image build, lab configuration,
prerequisite, VM deployment, machine-flow and VM teardown stages. These nested
flags control each stage's behavior independently of `dpf_lifecycle.enabled`;
the prerequisite stage derives `NICO_SKIP_DPF` from its own flag. Use the
dedicated `--dpf` profile to enable the supported DPF integration. Keep the RMS
prerequisite opt-out when deploying RMS through the separate `deploy-rms` task.

The canonical destroy path is a clean-room reset for NICo. It removes the
VM stack, exported VM networks, NICo-specific Multus attachments and host prerequisites,
authoritative and generated source trees, Docker image tags below the configured
NICo repository prefix, the dedicated NICo Buildx builder and its cache,
matching legacy build cache, the MicroK8s snap and cluster storage, and the
named registry container and data volume. It preserves unrelated host files, Docker
artifacts outside that repository prefix, and all local `reports/<run-id>/`
history.

`destroy-nico` uses `run_when: always` and `best_effort: true`. If an
interrupted deployment never created Kubernetes or an early teardown stage
fails, DANTE still proceeds to remove the NICo source trees, dedicated Buildx
builder and driver containers, MicroK8s, registry container, and registry data
volume. The task reports every teardown error after attempting all cleanup
stages.

For repeat deployments of the same immutable image tag, use
`destroy-nico-microk8s-warm` followed by `deploy-nico-microk8s-cached`. These
workflows override stage blocks for that workflow only (for example
`build-nico-images.skip: true` and `destroy-nico-registry.skip: true`). Warm
destroy still removes the VM fleet, NICo workloads,
mock data, prerequisites, and generated lab worktree. It deliberately retains
the authoritative checkout, scoped Docker tags, dedicated Buildx cache,
running registry and its data volume, MicroK8s installation and cluster
storage, and VM prerequisite packages. The cached deploy starts or reuses the
registry and its `validate-nico-registry` stage checks every required manifest
before the MicroK8s stage runs. It
does not fall back to a build: if any manifest is absent, run the regular
`deploy-nico-microk8s` workflow instead. Always use the regular workflow after
changing the configured source revision or immutable image tag.

The deploy and combined workflows build only the images required by the NICo
control plane and VM-backed lifecycle. They install the workspace-local VM
runtime and deploy the 12-VM NICo managed-host lab: three
hosts, three DPUs, and their six BMC VMs. The VM deployment builds its current
images from the generated lab checkout, exports host networks, attaches NICo
workloads through Multus, and verifies VM and pre-provision readiness. The VM
lab is the workflow's only simulated-machine surface, so NICo discovery,
provisioning, and power validation exercise the VM-backed lifecycle.
The VM stack uses fixed resource names and supports only one NICo VM lab per
target host; do not run two generated workspaces against the same host at once.

`destroy-nico` runs its `destroy-nico-vms` stage while NICo and MicroK8s are still available so captured
Kubernetes configuration and Multus state can be restored. After NICo,
MicroK8s, and the registry are removed, its `uninstall-nico-vm-prereqs` stage removes only
the apt packages and host policy that DANTE recorded as owned by the VM setup.

If `.env` does not exist, create it with mode `0600` and only the target-host SSH
username and optional password fallback:

```dotenv
SSH_USER=
SSH_PASSWORD=
```

Set `SSH_USER` for both authentication modes. For key-only authentication,
leave `SSH_PASSWORD` empty; when a password is present, DANTE tries the
configured key first and uses the password only if key authentication fails.

Do not create `.env.example` or place API keys, model tokens, repository paths,
execution modes, or other settings in this file.

The generator's default output for the example above is
`$HOME/nico-workspace-1`. Open its protected environment file and set
`SSH_USER` to the same value used for `--remote-user`. For key-only SSH, leave
`SSH_PASSWORD` empty:

```bash
cd "$HOME/nico-workspace-1"
chmod 0600 .env
vi .env
```

Set the workspace path, then run DANTE from the locally built container. Docker
loads the target-host SSH username and optional password from `.env`; it does
not copy the file into the image. When the workspace was generated with
`--ssh-key-path`, the generated commands also define `SSH_KEY_PATH` and mount
that private key read-only at the path recorded in the workflow YAML.

```bash
WORKSPACE="$PWD"

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s.yaml \
  --workflow deploy-nico-microk8s

# Repeat deployment only: require every image for the exact configured tag to
# be present in the retained registry, then skip the full service image build.
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s.yaml \
  --workflow deploy-nico-microk8s-cached

# Populate the deployed demo with deterministic AI factory records. First set
# tasks.populate-mock-aifactory-data.confirm: true in the selected YAML.
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s.yaml \
  --workflow populate-mock-aifactory-data

# Repeat deployment only: remove NICo workloads and simulated hosts while
# retaining the registry, images, source, Buildx cache, MicroK8s, and VM host
# packages. Follow this with deploy-nico-microk8s-cached for the same tag.
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-destroy-nico-microk8s.yaml \
  --workflow destroy-nico-microk8s-warm

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-destroy-nico-microk8s.yaml \
  --workflow destroy-nico-microk8s

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-nico-microk8s.yaml \
  --workflow deploy-and-destroy-nico-microk8s
```

## Resume an interrupted workflow

DANTE writes an atomic checkpoint before the first task and after every
successful or intentionally skipped task. Resume keeps the original report ID,
restores the successful `WorkflowResults`, action-log, lifecycle, and metrics
prefix, and reruns the selected task from its beginning. The earlier failed
attempt is not retained in the final report history.

Checkpoints are recorded per workflow task, not per NICo stage. `deploy-nico`
is a single task, so resuming a failed deployment reruns `deploy-nico` from its
first stage. The stages are idempotent and reuse existing state (checkout,
registry, cached VM images, installed releases), but long stages such as the
image build still repeat unless skipped. To avoid that, correct the
configuration and set `skip: true` on the stage blocks that already completed,
for example `deploy-nico.build-nico-images.skip: true` after images for the
configured tag were published.

Resume the latest compatible failed or interrupted deploy run at the task
recorded in its `workflow-cursor.json`:

```bash
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s.yaml \
  --workflow deploy-nico-microk8s \
  --resume
```

For deterministic selection or an intentional rewind, provide the original
report ID and the workflow task to rerun. `--resume-from` accepts only workflow
task names such as `deploy-nico` or `populate-mock-aifactory-data`; individual
NICo stages such as `deploy-nico-vms` cannot be selected. If a task name occurs
more than once, append its one-based occurrence, such as
`populate-mock-aifactory-data#2`:

```bash
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s.yaml \
  --workflow deploy-nico-microk8s \
  --resume-report <run-id> \
  --resume-from populate-mock-aifactory-data
```

The ordered workflow task list must remain compatible, but task configuration,
including stage `skip` settings, can be corrected between attempts. Each NICo
stage remains responsible for being safe and idempotent when rerun. To resume a completed report without
rerunning tasks, select it with `--resume-report <run-id>` and omit
`--resume-from`.

Run these commands from the root of either generated NICo workspace. Each run
uses the same `dante-local-run` container name; `--rm` releases the name when
the command exits. The selected YAML owns execution mode, Visualizer settings,
and `global.block_on_exit: always`. Docker only supplies credentials, mounts the
workspace, and publishes the configured Visualizer port. Open
<http://127.0.0.1:8888> while tasks are running or after the workflow completes.
Press `Ctrl+C` when finished; Docker then removes the container. Run only one of
these commands at a time.

The regular deploy workflow installs and deploys the VM lab after the NICo
services are ready, then runs `populate-mock-aifactory-data`. The mock-data task modifies `nico_rest`,
`nico_system_nico`, `flow`, and any compatible `psm` or `nsm` PostgreSQL
database that is present. Current Flow defaults keep PSM and NSM in memory, so
their PostgreSQL databases can be absent and are reported as skipped rather
than failing mock population. This generated workflow is for isolated demo
deployments only. Reusing the same scenario and seed is idempotent; it does not
seed Keycloak or Temporal platform state. The
regular destroy workflow runs
`destroy-mock-aifactory-data` before `destroy-nico` removes the PostgreSQL
prerequisites and deletes only rows belonging to the matching deterministic
dataset.

`deploy-nico` runs its `deploy-nico-openapi` stage immediately after the
`deploy-nico-rest` stage, serving the checked-in NICo REST OpenAPI
specification through Swagger UI Mock Mode. Open the Visualizer and select
`NICo OpenAPI` in its **Links** section. The browser URL is
<http://127.0.0.1:8888/proxy/nico-openapi/>. Swagger UI runs only on target-host
loopback. DANTE keeps a private SSH forward inside its own process and exposes
that forward through the Visualizer proxy; do not publish port `8091` from the
outer Docker container. The container mounts the specification from the
`infra-controller` checkout read-only. Swagger
rendering and **Try it out** work independently of NICo REST availability.
Mock responses are deterministic and stateless, and the browser does not send
requests to NICo REST or change real resources.

The Visualizer serves the embedded NICo UI directly at
<http://127.0.0.1:8888/nico-ui/> and publishes it in the **Links** section.
No UI assets or web container are copied to the target host. After the `deploy-nico-rest`
stage establishes the backend tunnels, the UI uses them for live data.
The generated development configuration enables a DANTE-managed Keycloak
service identity for `test-org`. The Visualizer acquires and refreshes its JWT
server-side and injects it into the NICo REST proxy; the browser receives
neither the client secret nor the token. This is a loopback-only development
convenience and must not be enabled with production credentials.
The UI uses `/proxy/nico-rest/` for every hardware, inventory, tenant, network,
allocation, and lifecycle operation. It has no database endpoint or database
fallback. Store a short-lived NICo JWT in browser session storage and reload:

```javascript
sessionStorage.setItem("nico.jwt", "YOUR_JWT")
location.reload()
```

Kubernetes workload and pod status is intentionally separate from the NICo
API. `/proxy/nico-k8s/` allows only `GET` and `HEAD` requests for deployments,
stateful sets, daemon sets, jobs, and pods. Other Kubernetes paths and all
mutation methods are rejected by the Visualizer proxy.

The full deploy workflow publishes these additional NICo links after the
`deploy-nico-rest` stage succeeds:

| Visualizer link | Browser route | Target-host Kubernetes service |
|---|---|---|
| `NICo REST API` | `/proxy/nico-rest/` | `nico-rest/nico-rest-api:8388` |
| `NICo UI` | `/nico-ui/` | Embedded static assets in the DANTE Visualizer |
| `NICo Temporal UI` | `/proxy/nico-temporal/` | `temporal/temporal-web:8080` |
| `NICo Keycloak` | `/proxy/nico-keycloak/` | `nico-rest/keycloak:8082` |

Each service remains a Kubernetes ClusterIP. DANTE creates a loopback-only
`microk8s kubectl port-forward` on the target host, carries it through a private SSH
forward inside the DANTE container, and exposes only the route on the
Visualizer port. DANTE supervises each target-host `kubectl` process and restarts
unexpected exits with bounded backoff. The `destroy-nico-rest` stage of `destroy-nico` disables the
supervisors and stops these DANTE-owned remote forwards, including the read-only
Kubernetes status proxy, before removing the REST platform. The status proxy
uses port-specific ownership state and a unique launch marker; DANTE leaves
unrelated processes untouched and fails safely when an unowned process occupies
the configured proxy port.

For an intentional dry run, change the selected YAML rather than adding Docker
environment overrides:

```yaml
global:
  exec_mode: dry-run
  block_on_exit: always
tofu:
  iac_directory: /iac
```

The generated NICo workspace is a live workspace and therefore uses
`global.exec_mode: standard` by default.

## Reports, logs, and kubeconfig

Every invocation creates one `reports/<run-id>/` directory. A run ID always
uses `YYYY-MM-DD_HH-MM-SS-<16 lowercase letters or digits>`, for example
`2025-01-01_00-00-00-08tbk0oal269avs4`. Do not prepend stage or repair labels
to it. DANTE engine logs, task output, diagnostics, and analysis remain under
that directory. The canonical NICo workflows disable the redundant dry-run
`dante-actions.jsonl` artifact in DANTE configuration.

Resumable runs also contain `workflow-cursor.json` and boundary snapshots under
`checkpoints/000000.json`, `checkpoints/000001.json`, and subsequent invocation
indexes. These files belong to the report and must remain together when a run
is archived or copied.

The final `analyze-nico-run` stage also captures detailed remote evidence under
`reports/<run-id>/analysis/system/`. Host facts, Docker state, NVIDIA GPU
telemetry, listening ports, and MicroK8s inventory are separated into
`environment/`, `docker/`, `gpu/`, `network/`, and `microk8s/` directories.
Best-effort collection failures are listed in
`analysis/system/archive-warnings.txt` without discarding the other files.

The Visualizer Analysis tab, `analysis/run-summary.json`, and
`analysis/nico-lifecycle-evidence.json` also retain the
deployed infra-controller source revision, Kubernetes version, every Helm
release and revision, runtime container image and image ID, selected
configuration-file SHA-256 hashes, and the namespace and exact-component
readiness evidence produced by `validate-nico`. This makes a partial deployment
traceable to the failing component without relying only on aggregate counts.
The lifecycle evidence correlates that readiness with the deployed source SHA,
the OpenAPI SHA, and runtime image identities before recording authenticated
read-only operations, collection counts, selected resource identifiers,
detail-ID consistency, and assertion failures. It is also written when
readiness fails and API operations are skipped. The VM profile is classified
as simulated-hardware evidence and is never reported as physical-machine
certification.

The deploy and combined workflows run the `export-nico-kubeconfig` stage of
`deploy-nico`. Its protected output is:

```text
reports/<run-id>/kubeconfig/nico-microk8s.yaml
```

Import that file into Lens Desktop. It contains administrator credentials and
is created with owner-only (`0600`) permissions.

During a workflow, open `http://127.0.0.1:8888`. To inspect completed runs:

```bash
./src/dante/dante visualize --workspace /path/to/nico-workspace
```

The standalone `visualize` command reads existing run reports and does not
create a new report directory. The report selector is ordered by the canonical
run timestamp, newest first; an explicitly opened historical report remains
selected without being mislabeled as the latest run.

Detached visualizer stdout/stderr, when used, must be redirected to
`reports/<run-id>/visualizer/visualizer.log`; do not write
`nico-visualizer.log` at workspace root.


### Standalone DPF deployment

The DPF profile runs `deploy-dpf` before `deploy-nico`, including in the
combined deploy/destroy workflow. Normal non-DPF profiles are unchanged.
`deploy-dpf` uses the existing MicroK8s kubeconfig and the pinned published
DPF operator chart. Before deployment, install DPF's prerequisite controllers
(cert-manager, Kamaji, Argo CD, maintenance-operator, and NFD) and prepare
`/home/<remote-user>/nico/dpf/operator-values.yaml` and
`/home/<remote-user>/nico/dpf/cluster.yaml` on the target. The latter contains
the site's DPFOperatorConfig and DPUCluster resources. These are site inputs;
the template does not infer network interfaces or cluster VIPs. The task's
`releases` list can also install the prerequisite charts in order; see
[deploy-dpf](../../pages/docs/Tasks/deploy-dpf.md).

NICo prerequisites set `NICO_SKIP_DPF: "true"` to retain the standalone task's
operator and cluster configuration. Simulation-specific DPU OS and RShim
adaptations remain in the VM deployment layer. The full-stack templates also
require MicroK8s and these DPF inputs before their first deployment task.
