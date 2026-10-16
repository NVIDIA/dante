---
name: generate-nico-microk8s-workspace
description: Generate or refresh a DANTE NICo MicroK8s workspace, choosing the VM-backed family with or without DPF or the separate StratumSIM-only deploy and destroy family, with run-scoped reports and kubeconfig.
---

# Generate NICo MicroK8s Workspace

Use this skill when asked to create, refresh, or normalize a DANTE workspace
for NICo on a host with MicroK8s, including when DANTE runs on that same host.

## Workspaces using a published NGC bundle

When the user names an NGC bundle tag, first follow
[use-ngc-bundle](../use-ngc-bundle/SKILL.md) to verify its manifest and select
compatible source inputs. Generate from the selected source's templates, then
apply the supported bundle configurator to every requested workflow file.
Preserve the requested tag exactly; it is not an infra-controller Git revision
or a replacement for every component's image tag or chart version. Keep the
canonical workspace filenames, credentials, and unrelated configuration intact.
An image/chart repository override alone does not select a published bundle.

## Running DANTE on Spark itself

For colocated execution, read the checkout's
`docs/examples/dsx/NICO_SPARK_LOCAL.md`. Generate the workspace on Spark with
Spark-local workspace/private-key paths and its real hostname as `--target-host`.
Prefer the existing bridge-network Docker commands; do not add a new workflow
family or change VM/StratumSIM task selection. Preserve this option in generated
READMEs. A Mac's working SSH key does not imply Spark has a usable private key.

Native Linux host networking is an advanced launch variant, not a generator
flag. Keep registry and service identities routable; never globally replace the
target hostname with loopback. Persist any SSH/Visualizer changes in all selected
workspace YAML files, remove Docker port publication only for host networking,
and keep browser access loopback-only. Do not claim a live colocated deployment
or a speedup from source inspection or a generator test.

## Source of truth

For NICo with StratumSIM only, read [StratumSIM-only workspaces](references/stratumsim.md)
and use `--stratumsim-only`. That mode uses separate templates and emits two
distinctly named YAML files. Do not apply the legacy three-file requirement or
VM/mock-data requirements below to that mode. Do not modify the
legacy templates, snapshot check, or existing no-VM snapshots to accommodate it.

Run from a Dante checkout. Use these files as the canonical templates:

- `docs/examples/dsx/dante-deploy-nico-microk8s.yaml`
- `docs/examples/dsx/dante-destroy-nico-microk8s.yaml`
- `docs/examples/dsx/dante-nico-microk8s.yaml`
- `docs/examples/dsx/NICO_MICROK8S_WORKSPACE.md`
- `docs/examples/dsx/dante-nico-dpf.yaml` and
  `docs/examples/dsx/NICO_DPF_WORKSPACE.md` for `--dpf`

Do not reconstruct task configuration from memory when the templates are
available.

## Configuration model

Every NICo stage runs inside one of two orchestrator tasks:

- `deploy-nico` runs its stages in a fixed internal order: source checkout,
  build-host validation, registry, image build, registry validation, cluster
  (`cluster_backend: microk8s` or `k3s`), kubeconfig export, lab config,
  configure, prerequisites, the NICo releases (Core, REST, OpenAPI, Flow,
  site agent), the VM lifecycle, and finally `diagnose-nico`, `validate-nico`,
  and `analyze-nico-run`, which always run even after a failed stage.
- `destroy-nico` runs the teardown stages in a fixed internal order and always
  finishes with `analyze-nico-run`. With `best_effort: true` a failed stage
  does not stop later stages.

Each stage is configured by a nested block keyed by its stage name, for example
`deploy-nico.deploy-nico-vms.machines`. Every stage accepts `skip: true`.
Optional stage groups are selected with flags on the orchestrator, never by
adding or reordering workflow steps:

| Flag | Task | Selects |
|---|---|---|
| `vm_lifecycle` | both | `install-nico-vm-prereqs`, `deploy-nico-vms`, `exercise-nico-machine-flow`; `deregister-nico-machines`, `destroy-nico-vms`, `uninstall-nico-vm-prereqs` |
| `dpf_lifecycle.enabled` | both | `prepare-nico-dpf` (VM prerequisites move ahead of it) and DPF teardown ordering |
| `simulator_site_lifecycle.enabled` | `deploy-nico` | simulator image build, site registration, and inventory import |
| `recreate_hosts`, `hardware_validation` | `deploy-nico` | `recreate-nico-hosts`, `validate-nico-hardware` |

Non-NICo tasks such as `populate-mock-aifactory-data` and
`destroy-mock-aifactory-data`, and the standalone RMS tasks `deploy-rms`
and `destroy-rms`, and `deploy-dpf` in the DPF profile, remain separate workflow steps around the
orchestrators. Named workflows that vary a stage for one run, such as the
cached deploy or warm destroy, use a workflow step's `config:` override on the
orchestrator instead of a different task list.

Because each orchestrator is one task, `--resume-from` addresses
`deploy-nico` or `destroy-nico`, not an individual stage, and rerunning it
reruns its stages from the beginning. Each stage remains responsible for its
own idempotency.

## Required workflow files

The generated workspace must contain exactly these three workflow YAML files:

| File | Workflow |
|---|---|
| `dante-deploy-nico-microk8s.yaml` | `deploy-nico-microk8s` |
| `dante-destroy-nico-microk8s.yaml` | `destroy-nico-microk8s` |
| `dante-nico-microk8s.yaml` | `deploy-and-destroy-nico-microk8s` |

Remove superseded NICo workflow YAML names only when creating a fresh workspace
or when the user has authorized normalization. Do not create `dante.yaml`,
`dante-deploy-only.yaml`, reinstall-only YAML, or backup YAML files.

## Resume guidance

Generated README files must explain both supported recovery paths:

- `--resume` selects the latest compatible failed or incomplete run for the
  same workflow and restarts its recorded task.
- `--resume-report <run-id> --resume-from <task>[#occurrence]` selects an exact
  report boundary and reruns that task from its beginning.

Do not add resume fields or duplicate checkpoint configuration in the workspace
YAML. Boundary checkpointing is owned by the DANTE workflow engine. State that
the ordered task list must remain compatible, corrected task configuration is
allowed, and each task remains responsible for idempotency when rerun.

## Generation procedure

Choose the NICo profile before generation. The default `--no-dpf` copies the
normal VM-backed templates described below. `--dpf` copies the DPF template,
whose orchestrators select `dpf_lifecycle`; follow
[DPF workspaces](#dpf-workspaces) for its topology, prerequisites, and
retention policy. Both profiles use the same three workflow filenames and
names. Common SSH, Visualizer, reports, and resume rules apply to both.
Normal-profile cached-deploy and clean-room teardown requirements do not apply
to DPF.

Before generation, direct the operator to the canonical README section
`Prepare a new Ubuntu 22.04 or 24.04 target host` and preserve that section in
every generated README. The documented bootstrap must install the host-owned
prerequisites with these commands or their current official equivalents:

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

Require a complete logout and reconnect before verification. The generated
README must include commands that verify `git`, `make`, `docker`, `snap`, `helmfile`,
`docker info`, Docker Buildx, free disk, and non-interactive sudo. It must also
include the full-lifecycle hardware checks:

```bash
test -c /dev/kvm
sudo modprobe vhost_vsock
test -c /dev/vhost-vsock
```

All documented APT operations must use `DPkg::Lock::Timeout=300` so a newly
booted Ubuntu host can wait for `unattended-upgrades`. Chain Docker package
installation, service enablement, and group membership with `&&` so later
steps cannot run after an incomplete install. Tell operators to diagnose and
retry after a timeout and never to delete APT or dpkg lock files.

Keep the ownership boundary explicit: Git, Make, Snap, SSH, Helmfile, and usable
Docker are preinstalled by the operator; the `install-nico-vm-prereqs` stage
installs QEMU, Packer, firmware, cross-compilers, binfmt handlers, and the VM
daemon; and the generated `deploy-nico.deploy-nico-microk8s` configuration
installs MicroK8s. Do not tell
operators to preinstall DANTE-owned packages, because ownership-aware teardown
intentionally leaves pre-existing packages in place. Explain that key-only SSH
requires passwordless sudo, unless a protected password is supplied for NICo
sudo operations.

Keep SSH key setup in an explicitly operator-workstation-only subsection after
the target package installation commands. State that operators whose selected
private key already reaches the target must skip key generation and reuse that
key. The optional commands must use named `TARGET_SSH` and `SSH_KEY_PATH`
variables, must refuse to overwrite an existing private or public key, and
must install only the public key on the target. Explicitly tell the operator
when to return to or reconnect to the target before running host verification;
never present example target placeholders as if they should resolve on the
target host itself.

1. Resolve the target workspace, logical workspace name, and Dante checkout to
   absolute paths. The logical name is the short operator-facing name such as
   `nico-workspace-1` or `nico-workspace-2`. Keep this identity independent of
   the target host name.
2. Run the bundled generator. For example:

   ```bash
   python3 src/skills/dsx/generate-nico-microk8s-workspace/scripts/generate_workspace.py \
     --dante-repo "$PWD" \
     --workspace-name nico-workspace-2 \
     --target-host nico-host-2 \
     --remote-user username2 \
     --ssh-key-path "$HOME/.ssh/id_ed25519" \
     --visualizer-port 8889 \
     --openapi-port 8092 \
     --kubernetes-proxy-port 18002 \
     --machines 3 \
     --force-inject 1 \
     --repository https://github.com/OWNER/infra-controller.git \
     --revision BRANCH_OR_COMMIT
   ```

   With no `--output`, the generator uses the neutral path
   `$HOME/nico-workspace-2`. Pass `--output /absolute/path` when the user
   requests a different location. The generator renders and validates all
   files before writing, then creates the workspace and `reports/` directory,
   copies the three canonical YAML templates without renaming them, and copies
   `NICO_MICROK8S_WORKSPACE.md` as `README.md`. It only substitutes values in
   the templates: target host, remote user paths, workspace and site names,
   Visualizer, OpenAPI, and Kubernetes proxy ports, the infra-controller
   repository, revision, and image tag, and the SSH key path. It renders Docker
   commands with the container name `dante-local-run-<workspace-name>` and the
   DANTE-owned OpenAPI container name `dante-nico-openapi-<workspace-name>`.

   `--image-repository` and `--chart-repository` set the independent global
   image and Helm chart caches in every generated profile, including DPF,
   StratumSIM, and full-stack. The chart default is
   `oci://nvcr.io/0494871591892252/devtech-core`. Preserve an explicit argument
   instead of replacing it with the template's repository. Set `ngc.api_key`
   in the generated workspace for Docker and Helm registry authentication;
   credentials must never appear in generator command arguments. Operators can
   set `global.chart_registry.enabled: false` to retain original chart sources,
   or disable only a named chart under `global.chart_registry.charts`.

   `--remote-user` supplies the required SSH username. `--ssh-key-path` is
   optional and selects key authentication instead of requiring a password.
   When supplied, the generator must resolve an existing private-key file,
   write its absolute path to `ssh.ssh_key_path` in all three workflow files,
   and add a read-only same-path bind mount to every generated Docker command.
   Never copy the private key into the workspace or image. The current SSH
   client accepts unencrypted private keys; it does not prompt for a key
   passphrase or use an SSH agent. When `--ssh-key-path` is omitted, preserve
   the canonical empty `ssh_key_path` and password-based flow.
   `--machines M` sets `deploy-nico.deploy-nico-vms.machines`; that stage
   creates `4M` guests and `M+2` networks. `--force-inject N` sets
   `deploy-nico.deploy-nico-vms.force_inject` and must be in `0..M`; the first
   `N` groups use direct DPU-agent registration and the
   `exercise-nico-machine-flow` stage fully onboards groups `N+1..M`. The
   generator also sets `deploy-nico.validate-nico.expected_machine_count` to
   `M`. Defaults `M=3` and `N=1` intentionally cover both onboarding paths.
3. If the skill is exported outside the Dante checkout, pass the checkout root
   through `--dante-repo` so the script can locate the canonical templates.
4. Use `--force` only when the user has authorized replacing the generated YAML
   and README files. The generator preserves `.env` and `reports/`, but target
   substitutions and other YAML customizations must be reapplied after a forced
   refresh.
5. If `.env` does not exist, create it with mode `0600` and exactly:

   ```dotenv
   SSH_USER=
   SSH_PASSWORD=
   ```

   `SSH_USER` is required for both password and key authentication. For
   key-only authentication, leave `SSH_PASSWORD` empty. If both a key and a
   password are configured, DANTE tries the key first and uses the password as
   a fallback. Keep the private-key path in generated YAML and the key itself
   in its external host location; do not add either to `.env`.

   Do not create `.env.example`. If `.env` already exists, preserve it unless
   the user explicitly asks to normalize it. Never copy credentials into YAML.
6. When concrete `--repository` and `--revision` values are supplied, resolve
   the revision to an immutable 40-character commit with `git ls-remote` and
   replace every `REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA` image tag. Use
   `--git-sha COMMIT_SHA` when remote resolution is unavailable. Never leave
   that placeholder in a runnable standard-mode workspace because Helm uses
   the tag in RFC 1123 resource names. Replace any other required
   `REPLACE_WITH_...` values only with values supplied by the user or discovered
   from the selected repository and target host.
7. The generator enforces these template contracts and fails closed, without
   writing any file, when a template violates one. Change the canonical
   template, not the generated files, when one of them must change.

   - **Stage selection.** Each file defines exactly the orchestrator(s) it
     runs (`deploy-nico`, `destroy-nico`, or both for the combined file). The
     normal profile selects `vm_lifecycle: true` and leaves the DPF, RMS,
     and simulator-site lifecycles, `recreate_hosts`, and
     `hardware_validation` disabled. The DPF profile differs only by
     `dpf_lifecycle.enabled: true`.
   - **Clean-room destroy.** The destroy-only and combined YAML keep
     `destroy-nico.destroy-nico-lab` removing source, scoped images
     (`image_repository_prefix: <target-host>:5000/nico`), and the
     `dante-nico-<target-host>` Buildx cache limited to
     `description~=nico|infra-controller`, plus `destroy-nico-microk8s`
     `reset`/`remove_snap` and `destroy-nico-registry.remove_data_volume`.
     Never replace the scoped image cleanup with an unscoped prune.
   - **Repeat deployment.** `deploy-nico-microk8s-cached` overrides
     `deploy-nico` with `build-nico-images.skip: true`, the complete
     `validate-nico-registry.images` list, and
     `deploy-nico-vms.pxe_artifact_base_image:
     127.0.0.1:5000/nico/nico:<immutable-tag>`, so a missing manifest fails
     before MicroK8s changes and never falls back to a build.
     `destroy-nico-microk8s-warm` overrides `destroy-nico` to keep source,
     images, build cache, and MicroK8s, and sets `skip: true` on
     `destroy-nico-registry` and `uninstall-nico-vm-prereqs`. Both are only
     for the same immutable image tag.
   - **Core image.** `build-nico-images.registry` is `<target-host>:5000/nico`,
     `deploy-nico-core.values.global.image.repository` is
     `<target-host>:5000/nico/nico`, and every image-validating workflow checks
     `nico/nico`. A template containing the retired `create_core_alias` option
     or `nvmetal-carbide` repository is rejected.
   - **Prerequisite opt-outs.** The normal profile keeps
     `deploy-nico-prerequisites.environment.NICO_SKIP_DPF: "true"` and
     `NICO_SKIP_RMS: "true"`; upstream NICo installs both stacks unless told
     otherwise. It also explicitly sets `dpf.enabled: false` on
     `build-nico-images`, `prepare-nico-lab-config`, `deploy-nico-prerequisites`,
     `deploy-nico-vms`, `exercise-nico-machine-flow`, and `destroy-nico-vms`.
     The lifecycle selector controls stage selection; it does not override
     these stage defaults. A missing or enabled nested DPF flag is rejected
     in normal templates. The dedicated `--dpf` profile keeps its enabled flags.
   - **Diagnostics and analysis.** `deploy-nico.diagnose-nico` is bounded to
     `tail_lines: 200` and `follow_seconds: 0` so large pod-log payloads cannot
     make the Visualizer unresponsive. Every enabled `analyze-nico-run` stage
     keeps `include_metrics: true`, with `include_system_snapshot` and
     `include_system_artifacts` retaining host, Docker, GPU, network, and
     MicroK8s evidence under `analysis/system/`.
   - **Runtime.** All three files keep `global.block_on_exit: always` and
     `global.visualizer.enabled: true`. Docker examples publish
     `127.0.0.1:<visualizer-port>:<visualizer-port>`, use `--rm`, and never add
     `DANTE_GLOBAL_BLOCKONEXIT`. Use a distinct workspace name and Visualizer
     port for each concurrently usable workspace.

   The templates also carry behavior the generator does not rewrite: the
   `deploy-nico-openapi` stage serves the stateless Swagger mock on target-host
   loopback behind the `/proxy/nico-openapi/` Visualizer route;
   `global.visualizer.nico_ui` with `development_auth` serves the UI at
   `/nico-ui/` over `/proxy/nico-rest/` and the read-only `/proxy/nico-k8s/`
   route; `deploy-nico-rest` owns the REST, Temporal, and Keycloak proxy
   forwards with explicit service mappings; `validate-nico` runs with
   `api_validation_mode: lifecycle`; and the demo dataset is populated by
   `populate-mock-aifactory-data` after `deploy-nico` and removed by
   `destroy-mock-aifactory-data` before `destroy-nico`, since `destroy-nico`
   removes the databases it cleans.
8. Validate all three YAML files by loading their named workflows with DANTE in
   dry-run mode.

Stable execution behavior belongs in each generated YAML:

```yaml
global:
  block_on_exit: always
```

For dry-run validation, use a validation copy of the config with:

```yaml
global:
  exec_mode: dry-run
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
tofu:
  iac_directory: <dante-repo>/iac
```

## Reduced workspaces for targets without virtualization

`--no-vm-lifecycle` sets `vm_lifecycle: false` on `deploy-nico` and
`destroy-nico`, sets `deploy-nico.validate-nico.expected_machine_count: 0`, and
drops the six VM stage blocks (and any workflow-step overrides of them), so the
reduced workspace does not describe a fleet that will never be created. Use it
only when the target cannot host the VM fleet, which needs `/dev/kvm`,
`vhost_vsock`, and QEMU binfmt handlers. It also sets
`deploy-nico.build-nico-images.target: images` to build service images for the
target host's native architecture (`amd64` or `arm64`), omitting the VM boot and
machine-validation images. Normal VM workspaces retain `images-arm64`.
The reduced profile retains upstream health, exact workload readiness and
stability checks, then uses `validate-nico.api_validation_mode: probe` with
`api_expected_status: 200`. Its `api_url` is
`http://127.0.0.1:<nico_rest_proxy.local_port>/readyz`, reached on the SSH target
through the REST forward created by `deploy-nico-rest`. The generator derives
the port from `global.visualizer.nico_rest_proxy.local_port`; keep both values
in sync if editing a generated workspace. This readiness probe does not run the
authenticated populated-topology suite. Normal VM workspaces retain `lifecycle`
mode, which requires populated racks and allocations even when machine count
is zero.
`--minimum-disk-gb` overrides the
canonical `validate-nico-build-host.minimum_disk_gb: 150` floor for the same
class of target.

Never deselect VM stages individually by editing a generated workspace: the
orchestrators treat the six stages as one lifecycle. `deploy-nico-vms` needs the
prerequisites stage, the Machine flow needs the deployed topology, and
deregistration owns records created by that flow.

A reduced workspace is weaker than the canonical one and should be described
that way to the user. It exercises the NICo control plane; it says nothing
about the VM fleet. Both shapes are snapshotted for review under
[`ci/dsx-nico-workspace`](../../../../ci/dsx-nico-workspace), so a change to
this generator or its templates surfaces as a reviewable diff.

## DPF workspaces

Use `--dpf` to generate the 13-VM NICo deployment with DPF on the target's
existing single-node MicroK8s cluster. `--dpf-host-arch arm64` is the default
and sets `deploy-nico.build-nico-images.target: images`; choose `amd64`
for an x86 target so the build uses `images-all` and includes x86 host PXE
artifacts. DPF builds its own modeled ARM firmware. Its lifecycle checks DPF
OperationalReady, Expected Machine associations, and MachineReady. The
separate machine-validation image belongs to the non-DPF lifecycle. Selecting
native services keeps source fallback compatible with pinned sources that
lack `images-machine-validation-arm`.

The DPF workspace is derived from `dante-nico-dpf.yaml`, whose `deploy-nico` and
`destroy-nico` blocks select `dpf_lifecycle.enabled: true` and carry each
stage's own `dpf.enabled` settings. The generator places `deploy-dpf` before `deploy-nico` in the deploy file,
`destroy-nico` in the destroy file, and all three in the combined file.
NICo prerequisites preserve `NICO_SKIP_DPF: "true"`, because the standalone
task owns DPF deployment. Prepare the operator values and cluster manifest
paths declared by that task and the DPF prerequisite controllers before running.
The generator changes only:

- `checkout-nico-source`, which the template skips, is replaced by the normal
  template's block so `--repository` and `--revision` take effect;
- `build-nico-images.target` follows `--dpf-host-arch`;
- `destroy-nico` gets `run_when: always` so cleanup is attempted after a failed
  deploy; and
- `analyze-nico-run` runs once, in whichever orchestrator runs last.

The generator rejects a DPF template that does not select `dpf_lifecycle` and
`vm_lifecycle`, enable DPF on its DPF stages, reuse MicroK8s
(`install_if_missing: false`), wait for provisioning
(`exercise-nico-machine-flow.register_only: false`), model three machines, or
retain the host (`skip: true` on `destroy-nico-lab`, `destroy-nico-microk8s`,
`destroy-nico-registry`, and `uninstall-nico-vm-prereqs`).

DPF requires `--machines 3` and the VM lifecycle; other counts and
`--no-vm-lifecycle` are rejected. It uses a dedicated NICo site and does not
add Machine-a-Tron or mock data. The generated minimum disk floor is 300 GB by
default. Do not append the normal workspace's full-host teardown or
cached-deploy workflows.

Generate the DPF README from `NICO_DPF_WORKSPACE.md`, including the common
Ubuntu bootstrap section adjusted to require an existing MicroK8s cluster.
Document Helm OCI support, passwordless sudo, architecture selection, the
MicroK8s pod CIDR, and cleanup before switching profiles. Preserve `.env` and
`reports/` on forced regeneration. Validate all three named workflows in
dry-run mode using validation copies as above.

## Full-stack workspaces (NICo, RMS, DSX Exchange, Launch Layer, VMaaS)

Use `--full-stack` when the operator wants NICo (with DPF), RMS, DSX Exchange,
Launch Layer, and VMaaS on one existing MicroK8s cluster. Unlike the
deploy-nico/destroy-nico orchestrators above, DSX Exchange, Launch Layer, and
VMaaS have no orchestrator task: each stage (`bootstrap-event-bus-vault`,
`deploy-cnpg-operator`, `deploy-kamaji`, and so on) is its own independently
registered top-level task with a mostly self-defaulting `Config`. There is
therefore no three-file deploy/destroy/combined convention to generate here;
`--full-stack` copies the single canonical template
`docs/examples/dsx/dante-nico-full-stack.yaml` to `<output>/dante.yaml`,
rendering only the target host, remote user, SSH key path, an optional
`--ssh-port` (for targets reached through a forwarded port, such as a VM whose
SSH port is published on a loopback-only host port), and the Visualizer port.
It does not run the DPF/normal profiles' per-stage `validate_*` checks,
because there is no proven canonical run of DSX Exchange, Launch Layer, or
VMaaS to validate against yet — see the template's header comment.

RMS uses the standalone `deploy-rms` and `destroy-rms` tasks. Before running,
replace the RMS image placeholder and supply the matching remote `chart_path`.
The template configures Core's RMS URL and keeps `NICO_SKIP_RMS: "true"` to
avoid a second installer. Put chart-specific overrides under `deploy-rms.values`
in `dante.yaml`; for example, `apiServer.logLevel: debug`. The destroy workflow
first invokes `destroy-nico` with `phase: applications` to remove NICo callers,
then `destroy-rms`, then `destroy-nico` with `phase: infrastructure`. Keep
`clients_detached: false` so RMS verifies that NICo stopped, and keep
`best_effort: false` on the orchestrator and `run_when: healthy` on teardown
tasks so a failure retains dependencies for recovery. Other RMS callers must
be stopped before running that workflow.

The DSX Exchange, Launch Layer, and VMaaS tasks accept their defaults except
the shared `ngc_launchlayer_api_key` field on `apply-csc-resources`,
`deploy-launch-layer-csc`, `seed-launch-layer-dh-credentials`,
`apply-vmaas-tenant-resources`, and `install-vmaas-tenant-sdn`: dante's config
loader auto-sources it from the `NGC_LAUNCHLAYER_API_KEY` environment
variable via its `envalias` struct tag. Do not write the NGC key into the
workspace YAML or template it with `${...}` — dante's loader does not expand
yaml scalars that way. Export `NGC_LAUNCHLAYER_API_KEY` (and, separately,
`NGC_CLI_API_KEY`/`NGC_PERSONAL_API_KEY` for `seed-event-bus-ngc-creds`'s
`ngc.api_key`) in the environment the `dante` process runs in instead. If the
target cluster already has the `ngc-launchlayer-vmaas-dev-registry-creds`
dockerconfigjson Secret seeded (for example, mirrored from another cluster),
leave the env var unset and the tasks skip re-seeding it.

The task order in `dante-nico-full-stack.yaml` follows the field-level
dependencies documented in each task's `Config` struct
(`src/dante/tasks/dsx-exchange/*/types/lib.go`,
`src/dante/tasks/launch-layer/*/types/lib.go`,
`src/dante/tasks/vmaas/*/types/lib.go`) — for example
`wire-nico-event-bus.client_id` defaults to the client
`configure-event-bus-keycloak-realm` creates, and `deploy-launch-layer-csc`
depends on `apply-csc-resources`' preflight. DSX Exchange and Launch Layer's
Go tasks mirror a hand-run numbered script sequence used as their reference
implementation (see a station host's `~/dsx-exchange/scripts/00-*.sh`), but
have not themselves been exercised end-to-end in this repo. Treat a
`--full-stack` run as unvalidated until proven against a disposable cluster,
and update this template and `dante-nico-full-stack.yaml`'s ordering comments
when that changes.

## Artifact layout

All runtime artifacts belong under the matching `reports/<run-id>/` directory.
Do not redirect detached workflow output into workspace-root `.log` or `.exit`
files.

Run directories must use DANTE's canonical identifier format:

```text
YYYY-MM-DD_HH-MM-SS-abcdefghijklmnop
```

The suffix is exactly 16 lowercase ASCII letters or digits. Let DANTE create
the directory; never manually prefix a run ID with a stage, sequence, hardware,
or repair label such as `0000-arm64-regenerate-`.

The kubeconfig stage must use:

```yaml
tasks:
  deploy-nico:
    export-nico-kubeconfig:
      output_path: kubeconfig/nico-microk8s.yaml
```

The resulting file is
`reports/<run-id>/kubeconfig/nico-microk8s.yaml` with mode `0600`.

The canonical NICo YAML files set `global.dry_run_action_log_enabled: false`
because the run report already contains the engine log. Do not add a shell
cleanup step for `dante-actions.jsonl`.

## Validation and handoff

Verify:

- Only the three canonical NICo workflow YAML files exist at workspace root.
- No root-level `*.log`, `*.exit`, `dante-actions.jsonl`, or kubeconfig exists.
- Every immediate child of `reports/` matches
  `^[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{2}-[0-9]{2}-[0-9]{2}-[a-z0-9]{16}$`.
- All named workflows load successfully.
- Normal NICo workspaces select `vm_lifecycle: true` with
  `deploy-nico-vms.machines: M` and `force_inject: N`, and no other optional
  lifecycle; reduced workspaces select `vm_lifecycle: false` and carry no VM
  stage configuration.
- DPF workspaces select `dpf_lifecycle.enabled: true` on both orchestrators,
  reuse existing MicroK8s, model three machines with
  `exercise-nico-machine-flow.register_only: false`, and skip the lab,
  MicroK8s, registry, and VM-prerequisite teardown stages.
- `.env` has mode `0600` and contains only `SSH_USER` and `SSH_PASSWORD` in a
  newly generated or explicitly normalized workspace.
- When `--ssh-key-path` was supplied, all three YAML files contain the same
  resolved absolute `ssh.ssh_key_path`, every Docker command mounts that file
  read-only at the same path, and `.env` may leave `SSH_PASSWORD` empty.
- When `--ssh-key-path` was omitted, all three YAML files retain an empty
  `ssh.ssh_key_path` and generated Docker commands do not add a key mount.
- Existing `reports/` run directories were preserved.

Report the generated paths and list any unresolved placeholders. Never print
SSH passwords, tokens, certificates, or kubeconfig credential data.

## Source-built NICo, RMS, StratumSIM and DPF

Use `--source-stack` for the combined ARM64 stack without Exchange, Launch Layer
or VMaaS. Read `docs/examples/dsx/NICO_SOURCE_STACK_WORKSPACE.md`. This opt-in
profile overlays `docs/examples/dsx/nico-source-stack/overlay.yaml` on the canonical DPF
configuration and preserves the three-file workspace contract. It requires
PyYAML, immutable RMS/Stratum commits and an existing equipment dataset.

Unlike the existing-cluster `--dpf` profile, it installs MicroK8s and enables the
existing NICo prerequisite installer's DPF path. It does not also run standalone
`deploy-dpf`. Its first `deploy-nico` invocation uses the explicit
`stop_after: install-nico-vm-prereqs` preparation boundary with the complete VM
lifecycle selected. Two existing VM build tasks then run with `local: false` on
the target. The final invocation resumes deployment using earlier results and
skips the completed preparation stages, including VM prerequisite installation.
This deliberate phase boundary is specific to the source-stack profile; do not
apply it to existing normal or DPF workflows. Do not change default behavior or
claim live success from generation, rendering, or dry-run evidence.
