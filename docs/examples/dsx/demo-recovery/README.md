<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# Capture and restore an owned demo

`recovery.py` saves a stopped vmctl installation and restores it from a mounted
bundle or through SSH. A profile supplies the owned VM stacks, application
shutdown and startup commands, and acceptance checks. The physical host stays
running. Application readiness is established by the profile's checks.

The target must be the prepared Linux host: the same architecture, OS version,
operator UID and absolute installation directory as the capture. Its native
vmctl host dependencies and user services must already be installed. Bundles
contain private demo state and executable operator configuration; use a bundle
from a trusted capture. Checksums detect corruption, not publisher identity.

## Commands

Capture using the installation's validated profile. The output directory must
be new and outside the owned installation:

```sh
python3 recovery.py capture --profile /home/demo/demo-recovery/kit/profile.json \
  --output /home/demo/demo-kits/golden
```

Restore a bundle from a mounted drive, as the installation owner:

```sh
python3 /media/demo/DEMO/golden/recovery.py restore \
  --bundle /media/demo/DEMO/golden --replace-demo
```

Upload a local bundle and restore it through an existing, trusted SSH alias:

```sh
python3 golden/recovery.py restore --bundle golden \
  --ssh demo-host --replace-demo
```

Restore a bundle already staged on the SSH target:

```sh
python3 recovery.py restore --ssh demo-host \
  --remote-bundle /home/demo/demo-kits/golden --replace-demo
```

Run the existing installation's application checks:

```sh
python3 recovery.py verify --profile /home/demo/demo-recovery/kit/profile.json
```

| Argument | Meaning |
| --- | --- |
| `capture --profile` | JSON profile for the owned installation. |
| `capture --output` | New bundle directory outside the installation. |
| `restore --bundle` | Bundle directory on the current computer. |
| `restore --remote-bundle` | Absolute bundle directory on the SSH target; requires `--ssh`. |
| `restore --ssh` | SSH alias or `user@hostname`; use SSH configuration for ports and credentials. |
| `restore --replace-demo` | Required acknowledgement that the owned demo will be replaced. |
| `verify --profile` | Existing profile whose application checks should run. |

Capture first checks the applications, stops the sidecars and applications,
then stops the VMs and their daemon. It checks the closed vmctl database and
archives the complete declared payload. It starts and checks the demo again
before producing `capture-verified.json`.

Profiles may set `quiesce_timeout_seconds` to an integer from 1 through 1800
when application shutdown needs a different budget. The defaults are 600 seconds
for capture and 60 seconds for replacement. Capture requires every application
shutdown command to succeed.

A profile may explicitly set `force_stop_after_quiesce: true` to finish a failed
graceful VM shutdown through native `vm kill`. Use this only when its shutdown
commands leave application data safe for that stop. The driver rechecks VM
ownership and requires every runtime to be absent before copying disks. The
option defaults to false and never permits capture after failed application
shutdown. Replacement retains its existing force-stop behavior.

Restore verifies all bundle checksums and host prerequisites before shutdown.
It stages the archive, checks the bundled runtime, preserves the old files under
`replaced/`, starts the replacement and runs acceptance. It records `READY` in
`restore-result.json` only after those checks pass. On a startup or acceptance
failure it attempts to restore and start the previous installation, records
`FAILED` and exits nonzero. A failed rollback leaves saved files for diagnosis;
it does not claim the previous applications are ready. If the previous VM
catalog was empty, rollback starts only its daemon and sidecars; it does not
create VMs from a retained stack declaration.

SSH delivery uses resumable rsync. The remote restore runs as a systemd user
job and writes a log in the remote bundle directory. Losing the SSH connection
does not cancel that job. The SSH command also requires a fresh `READY` record
matching the complete bundle fingerprint; a successful systemd exit alone is insufficient.
Inspect its printed log path before submitting a
second restore. A lock prevents simultaneous operations on the same owned root.
Use the recovery script shipped with the selected bundle, including for SSH
restoration. The fingerprint covers the archive, script, profile and any update
archive, so changing startup configuration creates a distinct remote job and
success identity even when the VM disks stay the same.

## Updating recovery helpers without repacking VM disks

A trusted operator may add `updates.tar.zst` to a bundle and include its SHA256
in the manifest's `sha256` map. Restore applies this archive after `demo.tar.zst`
in the temporary staging directory, before preflight or stopping the current
demo. Both archives use the same path, regular-file and directory restrictions;
updates must stay within the profile's declared payload paths. All checksums
are verified before either archive is applied.

Include the revised installed profile and recovery script in the update when
they are part of the saved kit, so a later capture uses the current startup
procedure. Update the outer profile, script and their manifest checksums too.
Set `logical_bytes` to cover the final expanded payload; adding all update-file
sizes to the original value gives a conservative storage requirement. Keep the
original capture evidence distinct from the revised bundle's restore proof.
A later full capture includes the updated files directly and needs no separate
update archive.

## Deduplicated recovery bundles

Restore also accepts `dante-demo-kit/restic-v1` bundles. These contain an
immutable Restic repository, its pinned executable and local repository key,
and a manifest identifying the snapshot, `demo.stream` path, decoded byte count
and SHA256. The decoder checks every stored file and the complete decoded tar
stream, including trailing padding, before it stops or replaces the existing
demo. The same path and file-type restrictions apply to both formats.

The local repository key is part of the private bundle. Treat the whole bundle
as confidential state; its local encryption does not provide a separate access
boundary when the key travels with it. Capture currently writes the regular
compressed format. A deduplicated producer must preserve the complete stream
and supply all manifest fields and checksums.

Deduplicated bundles may also include a checksum-listed `updates.tar.zst`.
The update is extracted separately after the base stream, so runtime fixes can
travel with existing immutable image data. Changing the update, profile or
driver changes the bundle fingerprint and requires fresh restore evidence.

## Nested ARM hosts

A nested deployment must supply a compatible guest kernel, writable KVM and
vsock devices, and enough host HugeTLB memory for its concurrent inner VMs.
Pin the kernel and native QEMU identity in the profile's host preflight checks.
Use `hugetlb_backed: true` on the inner VMs only after reserving that pool, and
start each host after its paired DPU. Include the matching vm client and daemon
in the payload. A runtime upgrade must be tested with its native QEMU frontend;
a binary or source update alone is not a successful restore.

Allow bounded startup time for native DPF and HBN reconciliation without
replacing their readiness checks. Accept provisioning only after an actual
guest login, and cleanup only after the allocation is gone and the host is
healthy and Ready. A process listed as running is insufficient proof that its
guest passed the startup gates.

## Disk space in recovery bundles

The bundled vm runtime forwards guest discard requests for writable QCOW2 root
disks. Guest filesystem trimming can reclaim unused space in the host overlay
when the guest's storage layers permit discard. It does not reduce the disk's
virtual capacity. Encrypted mappings must allow discard for trimming to reach
the virtual disk; retain the guest's intended encryption policy.

Capture preserves the declared payload, including retained images and writable
overlays. It does not remove caches or flatten image chains. Ciphertext usually
compresses poorly, so a stopped-state bundle containing encrypted worker disks
can be much larger than a bundle of prepared startup images. Record complete
download bytes, decoded payload bytes and virtual disk capacity separately.
After preparing smaller images or changing the capture scope, qualify the
resulting bundle with a fresh restore and the same application checks.

## Profile contract

The installation root must contain `owner.json` with
`{"owner":"dante-demo-recovery"}` and belong to the current user. Profiles and
bundles must be authored by the trusted operator of that installation.

| Profile field | Required | Meaning |
| --- | --- | --- |
| `root` | Yes | Absolute, non-symlink owned installation directory. |
| `vm_client` | Yes | Executable vmctl wrapper inside `root`, selecting this installation's state. |
| `daemon_service` | Yes | systemd user service for this owned VM daemon. |
| `sidecar_services` | No | User services stopped before the VMs and started after them. |
| `stacks` | Yes | Allowed stack names; an unexpected VM owner blocks replacement. |
| `stack_files` | Yes | Absolute manifests, started in order and stopped in reverse order. |
| `stack_start_command` | No | Nonempty argument array for an operator-supplied startup helper. The driver appends the owned VM client and one stack manifest. It replaces the direct `vmctl stack up` call and must return zero only when that stack is ready. |
| `payload_paths` | Yes | Unique, non-overlapping paths relative to `root` that form the complete saved state. |
| `quiesce_commands` | No | Argument arrays that stop application writes before a capture. A failed quiesce blocks capture. |
| `start_mode` | No | `stack` (default) reconciles manifests; `snapshot` starts only the existing owned VM identities without replaying stack creation. |
| `start_first` | No | Ordered VM names started before the other captured VMs in snapshot mode. Missing names fail startup. |
| `shutdown_retry_seconds` | No | Wait 0 to 120 seconds before one graceful stack-stop retry during capture; default 0. This does not authorize force-stop. |
| `resume_commands` | No | Argument arrays run after VM startup, including application services stopped during capture. |
| `host_preflight_commands` | No | Argument arrays that verify prepared host prerequisites before replacement. Use `{stage}` for scripts shipped in the verified payload, such as `["python3", "{stage}/kit/check-host.py"]`. |
| `verify_commands` | Yes | Nonempty list of real application acceptance commands; each must return zero. |
| `acceptance_scope` | Yes | Human-readable description of what those checks establish. |

VM boot services must resume any application needed by the VM's readiness probe.
`resume_commands` run after `stack up` finishes, so they cannot start a service
that `stack up` itself waits for. For example, after quiescing MicroK8s, the
control-plane VM must start its snap services before Vault unseal and NICo
readiness checks. Test this ordering on a cold VM boot before relying on a
capture.

If a captured image needs a boot service repaired while native startup is still
waiting for readiness, package a helper such as
`"stack_start_command": ["python3", "/home/demo/demo-recovery/kit/start-stack.py"]`.
The helper receives the VM client and stack manifest as its last two arguments.
It must keep the native readiness checks, propagate startup failures, and finish
before `resume_commands` or sidecars start. Include it in the declared payload;
without this field, the driver continues to call native `stack up` directly.

The archive saves persistent files, not guest RAM. A profile using in-memory
event streams must recreate their prerequisites through its saved startup
workflow and restrict capture to an idle baseline, or use separately validated
persistent storage. Do not describe such a bundle as an in-flight transaction
checkpoint.

The supported payload layout contains `state/state.db`, `runtime/bin/vm` and
`runtime/qemu-10.2.4/bin`. Host preflight must check the actual native QEMU and
other dependencies selected by the installed runtime. Include all VM disks,
firmware, device packages, persistent device volumes, runtime configuration,
credentials, console configuration, helper scripts and cached application
images that the demo needs. Do not substitute a root-disk-only image capture
for that inventory.

Payload symlinks and special files are rejected. The restore stages regular
files and directories only, rejects escaping archive paths, and checks free
space against the archive's logical file sizes. This deliberately favors a
complete replacement over assuming sparse-file allocation will remain small.
Preflight scripts can run from this staged payload even when the old demo's
copy of those scripts is broken.

The target needs Python 3.12+, systemd user services, GNU tar, zstd and the
prepared vmctl runtime. SSH upload also needs rsync and OpenSSH on the sender
and target. `--remote-bundle` avoids uploading bytes that are already there.

Validate a newly prepared profile by capturing, removing its owned demo, and
restoring the bundle. Then repeat the user-facing operation, such as a fresh
LaunchLayer deployment and authenticated guest SSH, and its cleanup. Keep
that proof separate from a successful archive or source test. Cross-host
migration, replacement of the physical OS, recovery from corrupt vmctl
metadata, and restoration after certificate expiry need separate validation.

## HBN logging on Ubuntu DPU VMs

The optional `hbn-rsyslog.apparmor` fragment extends Ubuntu's existing
`rsyslogd` profile inside an owned DPU VM. It permits HBN's rotation helper,
its configuration-file lock, required file ownership changes and supervisor
signals while retaining profile enforcement. Append it to the profile's local
include and reload `/etc/apparmor.d/usr.sbin.rsyslogd` with `apparmor_parser`
inside that VM. Verify the installed base profile uses this local include;
this fragment is not a standalone replacement profile.

Use the native HBN chart's supervisor initializer, including its rsyslog
PID-file signal hook. The pinned HBN image's original rotation hook invokes
an unavailable `killall`. When rotation fails, NVUE logging can stop at its
size limit, preventing the startup validator from observing a successful
configuration. The validator then shuts down HBN after ten minutes, even
though a socket-readiness probe may have passed. Verify actual rotation,
successful native startup validation and stable container restart counts.
Keep this validator enabled and retain the log evidence with the recovery
test. A restore profile must also start background command consumers after
their streams exist; test both a fresh deployment and its asynchronous cleanup.

When checking a restarted consumer, select a Ready pod owned by the current
Deployment revision and exclude terminating replicas. A successful rollout
can overlap an old pod, and `kubectl logs deployment/...` may select that pod
and return an earlier failure. Check the current pod identity with its logs
before accepting or rejecting the application startup.

## Optional VM console trust for browser SSH

A fresh guest generates a new SSH host key. `ssh_vm_console.py` can serve as
DANTE's simulator terminal helper for a trusted development-identity profile.
It resolves the address through the local authorized REST proxy, requires one
Ready instance in the configured site and tenant, and matches its machine serial
to one running VM in the owned stack. It reads that VM's console fingerprints
before calling `verify_console_key.py` inside the configured control-plane VM.
The verifier scans the guest through the router container's network namespace
and updates only that address in the SSH trust file when the key matches the
console. The existing simulator SSH helper then uses strict host-key checking.
A missing or mismatched identity stops the connection.

Install `verify_console_key.py` in the control-plane VM and `ssh_vm_console.py`
on its vmctl host. Point the DANTE simulator profile's `helper_path` at the host
script. Its `helper_config_file` is private operator configuration containing:

| Field | Provider |
| --- | --- |
| `allowed_cidrs`, `guest_user` | The terminal profile's permitted tenant networks and guest account. |
| `rest_base_url` | The loopback DANTE REST proxy URL, including the organization and NICo path. |
| `site_id`, `tenant_id`, `owned_stack` | The exact owned demo scope. |
| `vm_client`, `control_plane` | The host vmctl wrapper and control-plane VM name. |
| `guest_key_verifier` | Installed path to `verify_console_key.py` inside that VM. |
| `guest_helper`, `guest_config` | Existing simulator SSH helper and its private configuration inside that VM. |

The guest configuration supplies the existing simulator helper's `kubectl`,
optional `kubeconfig`, `namespace`, `router_selector`, `router_container`,
`containerd_command`, `allowed_cidrs`, `known_hosts_file`, routing and key paths.
The verifier requires Linux namespace access and the privilege to enter the
router container's network namespace. The host must be allowed to run it using
noninteractive sudo through `vm shell`. Save both helpers and their configuration
in the recovery payload.

This adapter assumes that the local development REST proxy is already authorized.
It does not forward an individual production user's bearer token and is not a
replacement for production SSH authorization or physical-host attestation.
Validate a fresh browser connection before any separate test prepopulates its
host-key trust file.

## Focused tests

```sh
python3 -m unittest discover -s docs/examples/dsx/demo-recovery -p 'test_*.py'
```

For native VM snapshots, use `start_mode: "snapshot"` with the control-plane VM
in `start_first`. This preserves the restored inventory rather than reconciling
it against an older stack declaration. `shutdown_retry_seconds: 15` allows a
guest already shutting down to finish before one graceful retry. Keep application
resume commands idempotent: wait for an activating service instead of restarting
it while its boot transaction is still in progress.

A bundle writer that has read back every sparse archive member may record its
data-byte total as `allocated_bytes`. Restore then reserves that size plus 10 GiB
for staging; older manifests reserve their logical size plus the same margin.
This is additional free space alongside the installation retained for rollback.
The count must cover every archive layer and cannot exceed `logical_bytes`.

Large single-file bundles require a ZIP64-capable launcher. On Python 3.12, use
a shell entrypoint that opens the archive with `zipfile.ZipFile` and executes its
verified entrypoint; automatic `python bundle.pyz` zipimport is not sufficient
for large ZIP64 archives. Keep installation-specific units, host preparation,
credentials and image payloads in the private recovery bundle.
