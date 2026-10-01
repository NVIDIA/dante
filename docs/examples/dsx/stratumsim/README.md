# NICo with StratumSIM

This separate workflow family runs a dedicated NICo lab with StratumSIM hosts.
There are no VM lifecycle, Machine-a-Tron, or mock AI Factory population tasks.
Generate with `--stratumsim-only`. The deployment checks the shared image
repository, pulls an available image, and builds missing images from pinned
Stratum source. To select another image, provide `--stratumsim-image` with a tag
and `--stratumsim-source-revision` with its full matching source commit. Override
the source URL with `--stratumsim-source-repository` when needed. Digest-only
overrides cannot be used as publication tags. The generator writes configuration;
the later Dante deployment performs the pull or build.
Do not use full destroy on a shared NICo/vmctl site: it removes NICo infrastructure.

The full deploy workflow derives its Redfish compatibility image from the
`build-nico-images` result (registry, tag, and detected architecture), so the
generated YAML does not pin a second copy of the NICo runtime image reference.
Cached deployment derives that same companion image from the registry-verified
NICo core revision and build-host architecture, and verifies its manifest before
deploying the simulator. It does not require rerunning the image build.
For `deploy-nico-stratum-sim-only` without build results, explicitly set
`tasks.deploy-nico-stratum-sim.redfish_proxy_image` to an existing versioned image
or digest containing `nginx`, `openssl`, and `python3`.

In the DANTE checkout, see `docs/pages/docs/Tasks/deploy-nico-stratum-sim.md` for
manual StratumSIM application packaging and build/push verification,
runtime-image provenance and Dockerfiles, registry naming, both DANTE-owned
sidecars, MicroK8s startup, and Redfish port routing. There is no separately
built or pushed Redfish image: both sidecars reuse the NICo runtime image.

## Run DANTE on Spark itself

The operator machine can be Spark itself. Generate the workspace from a DANTE
checkout on Spark, using Spark's real hostname for `--target-host` and a private
key already available on Spark for `--ssh-key-path`. The generated bridge-network
Docker commands work unchanged: SSH still connects to the host, while
`127.0.0.1` inside the container is not the host. Keep the workspace, dataset,
and read-only key mount paths local to Spark. Never copy a workstation private
key into the workspace or image.

In the checkout, follow `docs/examples/dsx/NICO_SPARK_LOCAL.md` for self-SSH
prerequisites, complete commands, browser access from a laptop, and the optional
native Linux host-network variant. The normal remote-workstation instructions
below remain valid; when colocated, Spark is also the operator workstation.
This does not change task selection or authorize a teardown of another lab.

## Native simulator compatibility

Use the unmodified StratumSIM image. DANTE's StratumSIM-only Redfish adapter
reads the native BMC lease to prevent host DHCP state from replacing the BMC
identity presented to NICo. It preserves upstream authentication failures and
fails closed when the configured BMC lease is unavailable. Native DHCP/PXE stays
in StratumSIM; the opt-in DANTE adapter owns simulated Scout enrollment.
No StratumSIM source patch or custom simulator build is required. DANTE also
maintains the explicit simulated BIOS/Host Interface state needed by NICo's
lockdown transitions; authenticated writes change subsequent reads instead of
returning a fixed status. Native relay socket failures are recovered by an
ownership-checked simulator-pod restart and bounded integration retry.
Physical machine-validation jobs are explicitly disabled by
the dedicated lab configuration, not reported as successful hardware tests.

New StratumSIM workspaces use `/home/username1/nico/infra-controller` for the
selected repository and `infra-controller-dante-lab` for the generated lab
worktree. The checkout task verifies the repository origin; it does not overwrite
an existing checkout from a different repository. Older workspaces retain their
configured paths until explicitly regenerated.

The default StratumSIM source is pinned to
`7e3296a19ec584055b52c52e4f5ea60454ee4361`, with cache tag `7e3296a19ec5`,
matching the shared image-publication workflow. Providing
`--stratumsim-source-revision` derives the cache tag from that revision's first
12 characters unless `--stratumsim-image` supplies an explicit tagged image.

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


No KVM, VM daemon, or Machine-a-Tron is required. Native StratumSIM DHCP/PXE
requires a single-node Linux target with Multus and bridge/static CNI plugins.
The workflow's `deploy-nico-microk8s` task configures and verifies Calico's
`kubernetes-internal-ip` address detection before simulator integration.
The numbered-transit helper retains its safety check and refuses `first-found`
without changing shared networking itself. No manual Calico configuration is
required when running the complete setup workflow.
The transit must use link-local IPv4 (`169.254.254.252/30` by default), which
MicroK8s excludes from its certificate address detection. Global bridge addresses
can trigger certificate regeneration and a cluster-wide container restart and
are rejected. Certificate management remains enabled. A connected link-local
/16 is allowed, but specific overlapping routes and assigned addresses are not.
Network readiness alone does not prove Scout enrollment or a healthy UI.
The StratumSIM image must already exist in the target registry at the immutable
reference configured under deploy-nico-stratum-sim. NICo images use the resolved
40-character revision. Resolve every REPLACE_WITH_ value before standard mode.

## Generate

From the DANTE checkout, use the existing generator with --stratumsim-only,
--workspace-name, --output, --target-host, --remote-user, --ssh-key-path,
--repository, --revision, and --git-sha. This emits only:

- dante-deploy-nico-stratumsim.yaml
- dante-destroy-nico-stratumsim.yaml

Use a distinct workspace directory from the legacy family. --force refreshes
only these files and README.md; it preserves .env and reports. Set SSH_USER in
.env; keep SSH_PASSWORD empty for key-only authentication. Never copy the key.

## Run

For a dedicated dataset stress test, generate with
`--stratumsim-dataset-performance-profile stress` together with
`--stratumsim-dataset-file`. This persists
`integrate-nico-stratum-sim.dataset_performance_profile: stress` in YAML.
It increases DANTE inventory/Scout workers to 64 and instance writers to 8,
with 200 concurrent NICo explorations and 400 machine-controller workers.
Before enrollment, stress also raises Core/REST PostgreSQL requests/limits to
4/8 CPUs and 8/32 GiB, Temporal PostgreSQL to 1/2 CPUs and 512 MiB/2 GiB,
and each site-agent to 500m/2 CPUs and 256 MiB/1 GiB. Replica counts and persistent
data are unchanged. The task waits for the resulting database/worker rollouts;
single-replica databases briefly become unavailable. Custom resource budgets
are rejected instead of overwritten. These allocations require a dedicated
host with sufficient capacity and are not automatically lowered on a populated
database when switching back to standard. Fresh stress runs reapply the profile;
an independent Helm apply may reset it. Other workflow families are unchanged.
NICo pre-ingestion separately uses 200 workers and a 2-second interval through
`firmware_global.concurrency_limit` and `firmware_global.run_interval`.
Firmware update policy, reset behavior, and upload limits are unchanged.
Stress also enables 16 listener-start workers, 32 expected-record writers with
a rack-before-device barrier, and 64 BMC credential writers. Standard keeps
these operations serial.
Expected-record verification uses exact-ID readbacks between initial and final
full-inventory collision checks, avoiding repeated whole-catalog downloads.
Stress DHCP uses 16 independent exchanges through the existing helper's single
relay socket, verifying every actual ACK; it adds no pod, service or host route.
It also enables 16 NICo Kea DHCP threads with a 256-packet queue, validated
by the installed binary before applying the change. An ownership receipt
restores the original threading block when switching to standard. The rollout
precedes DHCP endpoint resolution; NICo hooks and lease authority are preserved.
NICo admission stays enabled with 256 global and 128 per-client in-flight
requests, 1,024 global and 128 per-client queued requests, and a 5-second queue
timeout. Site-agent inventory publishing uses the existing Helm setting
`envConfig.TEMPORAL_INVENTORY_SCHEDULE: '@every 30s'`, down from three minutes.
This increases publication load for all collections without adding replicas;
use a fresh deployment because existing Temporal cron workflows may retain
their previous schedule. The generated integration task uses one attempt and a 1,200-second
enrollment/UI budget, without the standard profile's per-host timeout extension.
Remote operations may take time to unwind; stop the benchmark runner if a
strict wall-clock cutoff is required.
The generator also raises the NICo API CPU limit to 8 cores; replica counts
and memory limits are unchanged. It sets the NICo API termination grace to
30 seconds for this disposable-lab experiment: old API pods otherwise retain
long-lived gRPC clients for up to 240 seconds while rejecting requests with
`ShuttingDown`. Shorter grace may interrupt in-flight requests during rollout;
do not use it for a production or shared site. This is experimental, not a safe maximum or
performance guarantee; monitor errors and resource pressure. Regenerate with
`--stratumsim-dataset-performance-profile standard` to restore previous limits.
Single-host and VM workflows retain their existing behavior.

Run from the generated workspace. The YAML retains the Visualizer after the
workflow finishes; Ctrl+C stops it. Use distinct containers for each phase.
Only the Visualizer port is published; API forwards remain private.

```bash
docker run --rm -it --name dante-local-run-nico-workspace-1-deploy \
  --env-file .env -v "$PWD:/workspace"@SSH_KEY_MOUNT@ \
  -p 127.0.0.1:8888:8888 dante-local-run:latest execute --workspace /workspace \
  --config dante-deploy-nico-stratumsim.yaml \
  --workflow deploy-nico-stratumsim
```

Cached deploy uses the same file and --workflow deploy-nico-stratumsim-cached;
it requires all images for the exact configured immutable revision.

```bash
docker run --rm -it --name dante-local-run-nico-workspace-1-destroy \
  --env-file .env -v "$PWD:/workspace"@SSH_KEY_MOUNT@ \
  -p 127.0.0.1:8888:8888 dante-local-run:latest execute --workspace /workspace \
  --config dante-destroy-nico-stratumsim.yaml \
  --workflow destroy-nico-stratumsim
```

Warm destroy uses --workflow destroy-nico-stratumsim-warm and retains the
registry, images, host packages, and MicroK8s installation. Both destroy modes
are for the dedicated lab and remove its NICo workloads.

## Resume and evidence

Append --resume to the deploy command to resume the latest compatible failed
run, or --resume-report <run-id> --resume-from <task> for an exact boundary.
Configuration corrections are allowed; keep the ordered task list compatible.
Do not resume a legacy-family report using this different task graph.

Keep global.block_on_exit: always and the Visualizer enabled. Dry-run validation
uses a copy with global.exec_mode: dry-run and tofu.iac_directory: <repo>/iac.
Dry-run is not live host or UI verification.

Reports and kubeconfig remain under reports/<run-id>/; run IDs use
YYYY-MM-DD_HH-MM-SS-abcdefghijklmnop. Do not create workspace-root log, exit,
or kubeconfig files. The live UI is http://127.0.0.1:8888/nico-ui/.
Native PXE fetch validation is not Scout execution. DANTE's optional simulated
Scout adapter does not certify physical boot, erasure, TPM, or validation.
The standalone DGX fixture contains no racks. Validation accepts a successful
empty rack collection and records `count=0` without a configuration override.
Rack API errors and malformed responses still fail validation. Dataset import
completeness must be checked against the selected dataset's expected inventory.
When resuming at `validate-nico`, DANTE restores missing REST, Keycloak,
Temporal, and Kubernetes-status UI tunnels alongside the StratumSIM tunnel.
These private listeners remain alive after validation while the runner stays
open; restoring them does not redeploy NICo services.
