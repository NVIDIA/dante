<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo MicroK8s workspace

The workspace runs DANTE on the operator's macOS or Linux workstation and uses
DANTE's SSH client for NICo build, MicroK8s deployment, validation, diagnostics,
and cleanup on the target host. DANTE itself does not run on the target host.

## Canonical workflow files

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
`install-nico-vm-prereqs` task loads `vhost_vsock`, installs and refreshes the
cross-architecture QEMU binfmt handlers, and grants the selected runtime user
access to `/dev/kvm` and `/dev/vhost-vsock`. Do not preinstall MicroK8s: the
generated workflow sets `install_if_missing: true` and installs it from the
configured snap channel.

The target also needs working DNS and outbound HTTPS access to its Ubuntu,
Docker, HashiCorp, Snap, Git, Go, and container-image sources. The value passed
as `--target-host` must resolve from the target itself and from MicroK8s pods
because it is also the address of the workflow's local image registry.

Use `--no-vm-lifecycle` only when `/dev/kvm` or `/dev/vhost-vsock` cannot be
provided. That reduced graph deploys the NICo control plane and
Machine-a-Tron, but it does not exercise the managed-host VM lifecycle.

## Generate the workspace

The default `--no-dpf` generates the normal NICo workspace described here.
For the imported DPF example, add `--dpf --dpf-vm-binary-path /absolute/target/path/to/vm`.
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
have registered. The Machine-flow task creates every remaining Expected
Machine and then enables Site Explorer creation through Forge before polling
Core's predicted-host links. It re-arms those DPUs only after every link is
present, then waits for DPU enrollment before requiring the final REST
Expected Machine associations.
The generated `validate-nico.expected_machine_count` is `10+M`, including the
ten Machine-a-Tron instances. The default `M=3`, `N=1` exercises both paths.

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
`NICO_SKIP_RMS: "true"` in the prerequisite task. These environments do not
provide the DPF control-plane or RMS image, registry credentials, and rack
management inputs that upstream NICo now installs by default. Remove an opt-out
only after supplying and validating the corresponding integration inputs.

The canonical destroy path is a clean-room reset for NICo. It removes the
VM stack, exported VM networks, NICo-specific Multus attachments and host prerequisites,
authoritative and generated source trees, Docker image tags below the configured
NICo repository prefix, the dedicated NICo Buildx builder and its cache,
matching legacy build cache, the MicroK8s snap and cluster storage, and the
named registry container and data volume. It preserves unrelated host files, Docker
artifacts outside that repository prefix, and all local `reports/<run-id>/`
history.

Every destroy task uses `run_when: always`. If an interrupted deployment never
created Kubernetes or an early teardown phase fails, DANTE still proceeds to
remove the NICo source trees, dedicated Buildx builder and driver containers,
MicroK8s, registry container, and registry data volume. The workflow reports
the first teardown error after attempting all cleanup stages.

For repeat deployments of the same immutable image tag, use
`destroy-nico-microk8s-warm` followed by `deploy-nico-microk8s-cached`. Warm
destroy still removes the Machine-a-Tron inventory, VM fleet, NICo workloads,
mock data, prerequisites, and generated lab worktree. It deliberately retains
the authoritative checkout, scoped Docker tags, dedicated Buildx cache,
running registry and its data volume, MicroK8s installation and cluster
storage, and VM prerequisite packages. The cached deploy starts or reuses the
registry and validates every required manifest before changing MicroK8s. It
does not fall back to a build: if any manifest is absent, run the regular
`deploy-nico-microk8s` workflow instead. Always use the regular workflow after
changing the configured source revision or immutable image tag.

The deploy and combined workflows explicitly enable the general
`build-nico-images` task's Machine-a-Tron build and require
`nico/machine-a-tron` during registry validation. After every NICo service is
ready, `nico-add-machine-a-tron-instance` reuses that build result to deploy ten
simulated hosts in `nico-mat`; diagnostics and validation include the namespace.
The target-host registry requires no additional image credentials. The regular
and combined teardown workflows run `destroy-nico-machine-a-tron` before NICo
services or prerequisites are removed. That simulation-only cleanup resets the
machine graph and BMC credentials and removes the `nico-mat` namespace; later
host cleanup removes its images with the rest of the lab.

Before Machine-a-Tron and mock-data population, the same workflows install the
workspace-local VM runtime and deploy the 12-VM NICo managed-host lab: three
hosts, three DPUs, and their six BMC VMs. The VM deployment builds its current
images from the generated lab checkout, exports host networks, attaches NICo
workloads through Multus, and verifies VM and pre-provision readiness. The VM
lab and Machine-a-Tron remain separate simulator surfaces and both are retained
so operators can exercise their respective NICo paths in one lifecycle.
The VM stack uses fixed resource names and supports only one NICo VM lab per
target host; do not run two generated workspaces against the same host at once.

Destroy first resets the Machine-a-Tron machine graph, then runs
`destroy-nico-vms` while NICo and MicroK8s are still available so captured
Kubernetes configuration and Multus state can be restored. After NICo,
MicroK8s, and the registry are removed, `uninstall-nico-vm-prereqs` removes only
the apt packages and host policy that DANTE recorded as owned by the VM setup.

Machine-a-Tron is built for fixed platform `linux/amd64`. On an Arm64 host,
the host must support the cross-build and MicroK8s must be able to execute that
image. A generated-workspace dry run validates configuration and task result
flow, but it does not establish that hardware/runtime compatibility.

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

# Serve the checked-in NICo REST OpenAPI specification through Swagger UI Mock
# Mode. Try it out returns stateless browser fixtures and never calls NICo REST.
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s.yaml \
  --workflow serve-nico-openapi

# Remove the DANTE-owned Swagger UI container and mock assets on the target host. This is
# also the first cleanup step in the full destroy workflow below.
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-destroy-nico-microk8s.yaml \
  --workflow destroy-nico-openapi-only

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
report ID and the task to rerun. If a task name occurs more than once, append
its one-based occurrence, such as `deploy-nico-vms#2`:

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
  --resume-from deploy-nico-vms
```

The ordered workflow task list must remain compatible, but task configuration
can be corrected between attempts. Each NICo task remains responsible for
being safe and idempotent when rerun. To resume a completed report without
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
services are ready, then adds Machine-a-Tron and runs
`populate-mock-aifactory-data`. The mock-data task modifies `nico_rest`,
`nico_system_nico`, `flow`, and any compatible `psm` or `nsm` PostgreSQL
database that is present. Current Flow defaults keep PSM and NSM in memory, so
their PostgreSQL databases can be absent and are reported as skipped rather
than failing mock population. This generated workflow is for isolated demo
deployments only. Reusing the same scenario and seed is idempotent; it does not
seed Keycloak or Temporal platform state. The
regular destroy workflow runs
`destroy-mock-aifactory-data` before PostgreSQL prerequisites are removed and
deletes only rows belonging to the matching deterministic dataset.

The full deploy workflow starts OpenAPI immediately after NICo REST. For the
standalone OpenAPI workflow, open the Visualizer and select
`NICo OpenAPI` in its **Links** section. The browser URL is
<http://127.0.0.1:8888/proxy/nico-openapi/>. Swagger UI runs only on target-host
loopback. DANTE keeps a private SSH forward inside its own process and exposes
that forward through the Visualizer proxy; do not publish port `8091` from the
outer Docker container. The standalone workflow first refreshes the remote
`infra-controller` checkout, then mounts its specification read-only. Swagger
rendering and **Try it out** work independently of NICo REST availability.
Mock responses are deterministic and stateless, and the browser does not send
requests to NICo REST or change real resources.

The Visualizer serves the embedded NICo UI directly at
<http://127.0.0.1:8888/nico-ui/> and publishes it in the **Links** section.
No UI assets or web container are copied to the target host. After `deploy-nico-rest`
establishes the backend tunnels, the UI uses them for live data.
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

The full deploy workflow publishes these additional NICo links after
`deploy-nico-rest` succeeds:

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
unexpected exits with bounded backoff. The REST destroy task disables the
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

The final `analyze-nico-run` step also captures detailed remote evidence under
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
readiness fails and API operations are skipped. The Machine-a-Tron
profile is classified as read-only API evidence and is never reported as
physical-machine certification.

The deploy and combined workflows run `export-nico-kubeconfig`. Its protected
output is:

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
