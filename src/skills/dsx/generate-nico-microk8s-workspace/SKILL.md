---
name: generate-nico-microk8s-workspace
description: Generate or refresh a DANTE NICo MicroK8s workspace with or without DPF, using canonical deploy, destroy, and combined workflows and run-scoped reports and kubeconfig.
---

# Generate NICo MicroK8s Workspace

Use this skill when asked to create, refresh, or normalize a DANTE workspace
for NICo on a remote host with MicroK8s.

## Source of truth

Run from a Dante checkout. Use these files as the canonical templates:

- `docs/examples/dsx/dante-deploy-nico-microk8s.yaml`
- `docs/examples/dsx/dante-destroy-nico-microk8s.yaml`
- `docs/examples/dsx/dante-nico-microk8s.yaml`
- `docs/examples/dsx/NICO_MICROK8S_WORKSPACE.md`
- `docs/examples/dsx/dante-nico-dpf.yaml` and
  `docs/examples/dsx/NICO_DPF_WORKSPACE.md` for `--dpf`

Do not reconstruct task configuration from memory when the templates are
available.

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

Choose the NICo profile before generation. The default `--no-dpf` uses the
normal VM and Machine-a-Tron workflows described below. `--dpf` selects the
DPF workflow; follow [DPF workspaces](#dpf-workspaces) for its task order,
topology, prerequisites, and retention policy. Both profiles use the same three
workflow filenames and names. Common SSH, Visualizer, reports, and resume rules
apply to both. Normal-profile simulator, cached-deploy, and clean-room teardown
requirements do not apply to DPF.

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
Docker are preinstalled by the operator; `install-nico-vm-prereqs` installs QEMU,
Packer, firmware, cross-compilers, binfmt handlers, and the VM daemon; and the
generated `deploy-nico-microk8s` configuration installs MicroK8s. Do not tell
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
   requests a different location. The generator creates the workspace and
   `reports/` directory, copies the three canonical YAML templates without renaming them, and copies
   `NICO_MICROK8S_WORKSPACE.md` as `README.md`. It renders the Visualizer port in
   all four files and renders Docker commands with the container name
   `dante-local-run-<workspace-name>`. It also renders the standalone
   `serve-nico-openapi` workflow, its DANTE-owned remote container name, and
   distinct DANTE-private backend SSH-forward ports. The README must include complete
   manual commands for deploy, immutable cached deploy, standalone OpenAPI
   serve, standalone OpenAPI destroy, warm destroy, full destroy, the combined
   deploy-and-destroy workflow, automatic resume, and exact report/task rewind.

   `--remote-user` supplies the required SSH username. `--ssh-key-path` is
   optional and selects key authentication instead of requiring a password.
   When supplied, the generator must resolve an existing private-key file,
   write its absolute path to `ssh.ssh_key_path` in all three workflow files,
   and add a read-only same-path bind mount to every generated Docker command.
   Never copy the private key into the workspace or image. The current SSH
   client accepts unencrypted private keys; it does not prompt for a key
   passphrase or use an SSH agent. When `--ssh-key-path` is omitted, preserve
   the canonical empty `ssh_key_path` and password-based flow.
   `--machines M` sets the managed-host count. `deploy-nico-vms` must create
   `4M` guests and `M+2` networks. `--force-inject N` must be in `0..M`; the
   first `N` groups use direct DPU-agent registration and
   `exercise-nico-machine-flow` fully onboards groups `N+1..M`. Deploy must
   disable Site Explorer Machine creation and wait for all `N` direct agents
   to receive Machine certificates. The Machine-flow task must create all
   `M-N` Expected Machines before enabling Site Explorer creation through
   Forge and polling their associations. Render
   `validate-nico.expected_machine_count` as `10+M` for the ten
   Machine-a-Tron instances plus the `M` VM-backed Machines. Defaults `M=3`
   and `N=1` intentionally cover both onboarding paths.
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
7. Keep the canonical NICo clean-room destroy settings enabled in both the
   destroy-only and combined YAML:

   ```yaml
   destroy-nico-lab:
     remove_source: true
     remove_images: true
     image_repository_prefix: <target-host>:5000/nico
     remove_build_cache: true
     build_cache_builder: dante-nico-<target-host>
     build_cache_filter: description~=nico|infra-controller
   destroy-nico-microk8s:
     remove_snap: true
   destroy-nico-registry:
     remove_data_volume: true
   ```

   Keep the regular clean-room workflows unchanged and add these named repeat
   deployment paths within the same canonical deploy and destroy YAML files:

   - `destroy-nico-microk8s-warm` must remove workloads, mock data, the VM
     fleet, Machine-a-Tron inventory, and the generated lab worktree, but set
     `remove_source`, `remove_images`, `remove_build_cache`, `reset`, and
     `remove_snap` to `false`. It must omit `destroy-nico-registry` and
     `uninstall-nico-vm-prereqs` so the registry/data and owned host packages
     remain available.
   - `deploy-nico-microk8s-cached` must start or reuse the registry and validate
     the complete required manifest list before changing MicroK8s. It must omit
     `build-nico-images`, configure the VM PXE base from
     `127.0.0.1:5000/nico/nico:<immutable-tag>`, and pass the retained registry
     and immutable tag explicitly to Machine-a-Tron. A missing manifest must
     fail the cached workflow; it must never silently fall back to a build.

   Document that these paths are only for the same immutable image tag and that
   a revision or tag change requires the regular build workflow.

   Set `build-nico-images.builder_name` in the deploy-only and combined YAML to
   the same host-specific builder name used by `build_cache_builder`.

   Set `build-nico-images.include_machine_a_tron: true` explicitly in the
   deploy-only and combined YAML, even though the task default is `true`, and
   require `nico/machine-a-tron` in the subsequent registry validation. The
   canonical all-task workflow must make this build scope visible and stable.

   Build, registry validation, and Core deployment must use the canonical Core
   image consistently: build beneath `<target-host>:5000/nico`, validate
   `nico/nico`, and set `deploy-nico-core.values.global.image.repository` to
   `<target-host>:5000/nico/nico`. The generator must fail closed if a template
   contains the retired `create_core_alias` option or `nvmetal-carbide`
   repository name.

   Keep `deploy-nico-prerequisites.environment.NICO_SKIP_DPF: "true"` in the
   deploy-only and combined workflows when the target environment has no DPF
   control-plane inputs. Upstream NICo installs the DPF stack by default unless
   this is set explicitly.

   Keep `deploy-nico-prerequisites.environment.NICO_SKIP_RMS: "true"` in the
   deploy-only and combined workflows when the target environment has no RMS
   image, registry credentials, or rack-management inputs. Upstream NICo
   installs RMS by default unless this is set explicitly.

   Keep `global.block_on_exit: always` and
   `global.visualizer.enabled: true` in all three workflows. Docker run examples
   must publish the configured port as
   `127.0.0.1:<visualizer-port>:<visualizer-port>` and use `--rm` so the
   Visualizer remains available until the operator presses `Ctrl+C` and the
   stopped container is then removed automatically. Do not duplicate
   `global.block_on_exit` with a `DANTE_GLOBAL_BLOCKONEXIT` Docker environment
   override.

   Use a distinct logical workspace name for each concurrently usable
   workspace. Every generated Docker command must use
   `--name dante-local-run-<workspace-name>`. Use a distinct Visualizer port for
   each concurrently usable workspace as well; the generator keeps the YAML,
   Docker port publication, and README links aligned.

   Keep `serve-nico-openapi` as a standalone workflow in the canonical deploy
   YAML. It must run `checkout-nico-source` before `deploy-nico-openapi`, then
   mount the remote unified checkout's
   `rest-api/openapi/spec.yaml` read-only, publish the Swagger container only
   on target-host loopback, and use a DANTE SSH forward to the generated OpenAPI
   port. The SSH listener must bind to `127.0.0.1` inside DANTE and must not be
   published by the outer Docker command. Browser traffic must enter through
   the published Visualizer port and its `/proxy/nico-openapi/` reverse proxy.
   Add the task immediately after `deploy-nico-rest` in the full deploy and
   combined workflows so the Visualizer exposes OpenAPI together with the NICo
   endpoint links. Keep the standalone workflow for OpenAPI browser-mock runs.
   Swagger **Try it out** must remain stateless and browser-side: it must not
   contact NICo REST or affect real resources.
   The task must publish its Visualizer proxy URL as `NICo OpenAPI` in the
   workflow-level **Links** section. Keep `destroy-nico-openapi` first in the
   full destroy and combined teardown sequences so an interrupted lifecycle
   cannot leave its remote Swagger container behind.

   Enable `global.visualizer.nico_ui` so DANTE serves the built UI directly at
   `/nico-ui/`; do not create a UI container, copy UI assets to the target host, or add a
   UI-specific deploy/destroy task. Live mode must use `/proxy/nico-rest/` for
   every hardware and resource operation; it must not read PostgreSQL or fall
   back to static fixtures. Keep Kubernetes workload status on the separate
   `/proxy/nico-k8s/` route. That route is limited to read-only workload and pod
   list requests and is not part of the NICo API contract. The existing
   `deploy-nico-rest` and `destroy-nico-rest` tasks own that backend proxy and
   its SSH tunnel.

   Generated development workspaces must enable
   `global.visualizer.nico_ui.development_auth`. The Visualizer acquires and
   refreshes the short-lived Keycloak service token server-side and injects it
   into NICo REST proxy requests. Never put the token in browser JavaScript or
   bypass NICo APIs to read application data.

   Configure `install-nico-vm-prereqs` with the narrow remote working directory
   `/home/<remote-user>/nico/vm` and `runtime_user_id: 0`. Configure
   `prepare-nico-lab-config` with `lab_admin_cidr: 192.168.49.0/24` and
   `lab_oob_cidr: 192.168.50.0/24`, before Core is first deployed, so NICo
   materializes the VM relay networks in its database during bootstrap. Keep
   both MetalLB ranges outside those CIDRs.
   Configure
   `deploy-nico-vms` with that same working directory, the generated lab
   checkout, the MicroK8s kubeconfig, and
   `/snap/microk8s/current/kubectl`, `machines: M`, and `force_inject: N`. Add
   `install-nico-vm-prereqs`, `deploy-nico-vms`, and
   `exercise-nico-machine-flow` to the regular deploy and combined workflows
   immediately after `deploy-nico-site-agent`. The VM lifecycle must finish
   before the other simulator and validation tasks run. When a target cannot
   host the fleet at all, use
   `--no-vm-lifecycle` rather than editing the generated files; see
   [Reduced graphs for targets without virtualization](#reduced-graphs-for-targets-without-virtualization).

   Configure `nico-add-machine-a-tron-instance` with `instances: 10` and
   `namespace: nico-mat`. Do not duplicate its source path, kubeconfig,
   registry, or tag: it must consume the preceding NICo configuration,
   MicroK8s, and consolidated image-build results. Add it immediately after
   `exercise-nico-machine-flow`, then add `populate-mock-aifactory-data`. Include
   `nico-mat` in both `diagnose-nico.namespaces` and
   `validate-nico.namespaces`.

   Bound `diagnose-nico` log collection with `tail_lines: 200` and
   `follow_seconds: 0`. Do not capture unlimited historical logs or follow live
   logs in generated workspaces because the Visualizer polls the complete task
   report and large pod-log payloads can make the browser unresponsive.

   Configure `destroy-nico-machine-a-tron` with `confirm: true`, the generated
   lab checkout as `source_path`, `namespace: nico-mat`, and
   `delete_namespace: true`. Add it immediately after `destroy-nico-openapi`
   and before destroying the VM lab, site-agent, Core, or prerequisites. The
   cleanup is simulation-only and requires Core, PostgreSQL, and Vault to
   remain available while it resets all machine inventory and BMC credentials.

   Configure `destroy-nico-vms` with `run_when: always`, the same narrow VM
   working directory, the MicroK8s kubeconfig, and the MicroK8s kubectl path.
   Run it immediately after `destroy-nico-machine-a-tron` and before removing
   any NICo service so it can restore captured Kubernetes and Multus state,
   withdraw exported networks, and destroy the VM stack while the control plane
   is still reachable. Configure `uninstall-nico-vm-prereqs` with
   `run_when: always`, the same working directory, and `runtime_user_id: 0`.
   Run it after `destroy-nico-registry` and before `analyze-nico-run` so owned
   host packages and policy are removed after every platform teardown step has
   been attempted.

   Configure the existing `validate-nico` task with `api_validation_mode: lifecycle`.
   It must use the server-only Keycloak
   development identity and the private NICo REST forward, require at least
   the ten Machine-a-Tron hosts to be ingested, and archive the authenticated
   read-only NICo API assertions. It must not create, update, power, provision,
   cancel, or delete NICo resources. Classify the result as read-only API
   validation rather than physical hardware certification. Direct PostgreSQL
   fixtures and the stateless OpenAPI mock do not satisfy this gate.

   The Machine-a-Tron image always targets `linux/amd64`. A dry run verifies
   configuration and result flow but does not prove that an Arm64 target can
   cross-build or execute that image. Require standard-mode Buildx/binfmt and
   MicroK8s pod-readiness validation before claiming Arm64 compatibility.

   Generated NICo workspaces are isolated demo environments, so keep
   `populate-mock-aifactory-data.confirm: true` and cover `nico_rest`,
   `nico_system_nico`, `flow`, `psm`, and `nsm`. Add
   `destroy-mock-aifactory-data` immediately after `destroy-nico-core` and
   before `destroy-nico-prerequisites` in regular and combined teardown. Its
   `run_when` must be `always`, `confirm` must be `true`, and absent databases
   must be treated as skipped so interrupted deployments remain cleanable. The
   README must explain the deterministic, stateless demo dataset and cleanup.

   Enable the NICo REST, Temporal UI, and Keycloak Visualizer proxy routes in
   the canonical workflows. `deploy-nico-rest` must publish their browser URLs
   in the workflow-level **Links** section and establish only loopback-bound
   target-host port-forwards plus private DANTE SSH forwards. Do not publish their
   service ports from the outer Docker container. `destroy-nico-rest` must stop
   the DANTE-owned target-host port-forward processes before removing the platform.
   Keep the target service mappings explicit in `deploy-nico-rest`: REST is
   `nico-rest/nico-rest-api:8388`, Temporal is
   `temporal/temporal-web:8080`, and the reference Keycloak deployment is
   `nico-rest/keycloak:8082`. The Visualizer listener ports remain separate
   DANTE-private ports and must not be substituted for Kubernetes Service ports.

   Set `run_when: always` on every `destroy-nico-*` task and on
   `diagnose-nico`, `validate-nico`, and `analyze-nico-run` wherever those
   tasks appear in the three templates. `validate-nico` must retain a failed
   readiness result while skipping its integrated lifecycle API calls.
   Cleanup must continue through
   source, dedicated Buildx builder, MicroK8s, registry container, and
   registry-volume removal even when an earlier teardown phase is absent or
   fails after an interrupted deployment. Diagnostics, analysis, and system
   evidence must still be attempted after an earlier deploy, validation, or
   cleanup failure.

   The repository prefix must match the deploy workflow's registry. Do not
   replace the scoped image cleanup with an unscoped image prune. Keep builder
   cache cleanup limited to identifiable NICo and infra-controller descriptions;
   generic shared parent layers must be retained.

   Keep `include_system_snapshot: true` and
   `include_system_artifacts: true` on `analyze-nico-run`. The generated report
   must retain best-effort host, Docker, GPU, network, and MicroK8s evidence in
   separate `analysis/system/` subdirectories, with collection failures listed
   in `archive-warnings.txt`. Also retain the secret-free authenticated API
   lifecycle in `analysis/nico-lifecycle-evidence.json`.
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

## Reduced graphs for targets without virtualization

`--no-vm-lifecycle` emits a workspace with `install-nico-vm-prereqs`,
`deploy-nico-vms`, `exercise-nico-machine-flow`,
`deregister-nico-machines`, `destroy-nico-vms`, and
`uninstall-nico-vm-prereqs` removed, task definitions included rather than
left defined but unreachable. Use it only
when the target cannot host the VM fleet, which needs `/dev/kvm`, `vhost_vsock`,
and QEMU binfmt handlers. `--minimum-disk-gb` overrides the canonical
`minimum_disk_gb: 150` floor for the same class of target.

Never remove those tasks from a generated workspace by editing it afterwards. The
generator asserts the canonical ordering before removing anything and asserts the
reduced ordering afterwards, so the reduced graph is checked rather than assumed.
An edit made after generation bypasses both assertions, and because NICo tasks
depend on side effects of earlier tasks, a graph missing a task its successors
relied on fails confusingly or passes while proving less than it appears to.

The six tasks are removed as a set and never individually: `deploy-nico-vms`
needs the prerequisites task to have installed KVM, the Machine flow needs the
deployed topology, deregistration owns records created by that flow, and
destroying VMs that were never created is a failure rather than a no-op.

A reduced graph is weaker than the canonical one and should be described that way
to the user. It exercises the NICo control plane; it says nothing about the VM
fleet. Both shapes are snapshotted for review under
[`ci/dsx-nico-workspace`](../../../../ci/dsx-nico-workspace), so a change to this
generator that moves either ordering surfaces as a reviewable diff.

## DPF workspaces

Use `--dpf` to generate the
13-VM NICo deployment with DPF on the target's existing single-node MicroK8s
cluster. VM runtime installation uses `install-nico-vm-prereqs`.
`--dpf-host-arch arm64` is the default; choose `amd64` for
an x86 target so the image build includes x86 host PXE artifacts; DPF builds its own modeled ARM firmware.

Derive the task definitions and ordering from `dante-nico-dpf.yaml`, with
`checkout-nico-source` from the normal deploy template prepended for the
generator's repository/revision inputs. Keep DPF switches under each task's
`dpf.enabled`. Prepare DPF after MicroK8s, NICo configuration, and VM runtime
installation, before prerequisites and Core deployment. VM deployment finishes
DPF lab configuration and waits for the selected BFB. Then run
`exercise-nico-machine-flow` with `register_only: false` to enroll Expected
Machines and observe controller-driven DPF provisioning and verification.

DPF requires `--machines 3` and the VM lifecycle. Reject other counts and
`--no-vm-lifecycle`. It uses a dedicated NICo site and does not add Machine-a-Tron
or mock data. The generated minimum disk floor is 300 GB by default.

Keep `deploy-nico-microk8s.install_if_missing: false`. DPF cleanup deregisters
the machines before Core removal, removes DPF prerequisites before destroying
VMs, and retains MicroK8s, the registry, source checkouts, images, and installed
VM runtime. Keep cleanup tasks and analysis runnable after earlier failures;
the DPF tasks enforce ownership and ordering. Do not append the normal
workspace's full-host teardown or cached-deploy workflows.

Generate the DPF README from `NICO_DPF_WORKSPACE.md`, including the common
Ubuntu bootstrap section adjusted to require an existing MicroK8s cluster.
Document Helm OCI support, passwordless sudo,
architecture selection, the MicroK8s pod CIDR, and cleanup before switching
profiles. Preserve `.env` and `reports/` on forced regeneration. Validate all
three named workflows in dry-run mode using validation copies as above.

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

The kubeconfig task must use:

```yaml
tasks:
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
- Normal NICo deploy and combined workflows configure the scalable `M`-machine,
  `4M`-guest lifecycle immediately
  after `deploy-nico-site-agent`, then explicitly build and registry-check
  `nico/machine-a-tron`, configure a 10-instance `nico-mat` fleet, and include
  its namespace in diagnostics and validation.
- Normal NICo destroy and combined workflows clean Machine-a-Tron inventory,
  destroy the VM lab before NICo services, and uninstall VM prerequisites after registry
  cleanup. Destroy-only does not run either simulator deployment task; scoped
  image removal, Buildx cleanup, registry-volume removal, and MicroK8s reset
  remove the remaining generated fleet artifacts.
- DPF deploy and combined workflows reuse existing MicroK8s, prepare DPF before
  prerequisites and Core, start 13 VMs, and enroll three Expected Machines
  through `exercise-nico-machine-flow` with `register_only: false`.
- DPF teardown deregisters Machines before removing NICo, removes DPF
  prerequisites before VM cleanup, and retains the cluster, registry, VM
  runtime, source checkouts, and caches.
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
