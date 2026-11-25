<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# Managed VMs

The **VM inventory** shows every VM in the configured runtime state directory,
including stopped machines and those created by deployment workflows or the
CLI. It does not reconstruct inventory from launcher jobs. The default view
includes hosts, DPUs, BMCs and other VMs; use the role and search filters to
narrow it. **Creation activity** remains the separate launcher job history.

The read-only `/api/managed-vms/inventory` endpoint invokes the configured
`bin/vm --state-dir state ps --format json` under the existing runtime user.
Only inventory fields are exposed: credentials, environment, disk paths and
bootstrap data are excluded. NICo associations match unique serial numbers
within the Expected Machine profile's site, using paginated REST inventory.
VM power state is independent of NICo lifecycle status. A VM without a NICo
match stays visible; unknown/ambiguous matches are not guessed. NICo failure
does not hide runtime VMs, and a runtime failure is shown as unavailable rather
than a successful empty fleet. Observations are cached for ten seconds. The
configured state directory defines the workspace boundary; unrelated runtime
state directories and physical machines are not imported.

The **Managed VMs** tab (`/#managed-vms`) creates an additional ARM64 NICo
managed-host VM group from an existing local lab profile and cached images.
Each group gets its own stack and host link. The existing BMC and fabric
networks are referenced as external networks; existing guests are not updated.
Before boot, the launcher extends the existing DHCP relay machine count when
needed, waits for the replacement relay to be ready, and waits for all old
relay pods to exit before creating guests. This prevents competing DHCP
replies during Kubernetes termination grace. It then verifies the DPU received
an underlay-subnet lease. Host PXE interfaces use the admin subnet;
lifecycle-managed DPU OOB interfaces use the underlay, as predicted by Core.
Legacy directly injected DPUs retain their admin leases. Expected Machine registration
precedes DPU readiness because Site Explorer owns creation in this mode.
Before registration, the launcher stops only the new blank host, detaches its
bootstrap configuration drive, verifies the detachment and restarts it.
Otherwise tenant cloud-init can read bootstrap data instead of NICo's SSH keys.
After DPU readiness and a valid admin-network projection, the launcher runs
the same embedded admin-fabric setup
as the standard DANTE host-boot flow, adding the new DPU to the router before
requesting host network boot. A host falling into the UEFI shell is reported
as a boot failure instead of continuing to display discovery progress.
The readiness marker alone is insufficient: enrollment may still be reimaging
the DPU or waiting for its first network configuration. Host boot waits for
that configuration and a successful fabric connection.

The form accepts a name, host CPU count, host memory size and **Automatically
add to NICo Expected Machines** (enabled initially). New hosts default to
1 vCPU and 16 GiB of memory; the CPU selector allows 1 through 16 vCPUs.
Selecting that option
submits the generated BMC identity through the server's NICo REST proxy and
watches discovery to Ready or Reset. Deselecting it creates and boots the VM
group without submitting an Expected Machine. Private prepared JSON remains
in the job directory. This does not provision a tenant Rocky Instance.

Enable only for a trusted development workspace with NICo live development
authentication. The DANTE process must run as the Linux VM daemon's user.
The frontend and binary build on macOS; VM creation runs on the configured
Linux host where DANTE is serving the page.

Configure `global.visualizer.managed_vms`:

| Parameter | Purpose |
| --- | --- |
| `enabled` | Opt-in, defaults to false |
| `working_directory` | Existing VM runtime directory containing `bin/vm` and `state` |
| `runtime_directory` | VM daemon user runtime directory, typically `/run/user/1000` |
| `manifest_file` | Existing ARM64 managed-host stack manifest used as the profile |
| `expected_machine_file` | Server-only Expected Machine JSON profile, including Site and BMC credentials |
| `jobs_directory` | Private persistent job directory |
| `kubectl_path` | Absolute path to the existing cluster's kubectl executable |
| `kubeconfig_path` | Optional kubeconfig; omitted for MicroK8s' kubectl wrapper |
| `cli_image` | Existing cached image containing `/opt/carbide/nico-admin-cli` |
| `cli_namespace` | Namespace for temporary boot-helper pods |
| `cli_secret` | Existing mTLS secret; prefer an automatically renewed certificate |
| `cli_certificate_key` | Certificate key in the secret, defaults to `client.crt`; use `tls.crt` for cert-manager |
| `cli_private_key_key` | Private-key key in the secret, defaults to `client.key`; use `tls.key` for cert-manager |
| `core_api_url` | Core endpoint used for per-DPU boot overrides |

The lab certificate example is `docs/examples/dsx/dante-managed-vm-client.yaml`.
It preserves the existing `dante-nico-vm` CLI identity and uses the lab site CA.
Configure its secret name and `tls.crt`/`tls.key` mappings instead of retaining
an expiring test-run certificate. Cert-manager renews it before expiration.

Creation uses the existing ARM64 DPU imager in PXE storage and preserves the
lab profile's image tags. It does not build images or deploy the control plane.
One creation runs at a time. Jobs persist across page reloads. A DANTE restart
marks unfinished jobs interrupted instead of silently creating another group.
The launcher waits for the BMC-requested boot generation before reading its
console, so an earlier UEFI shell is not mistaken for failure of a new boot.
Errors retain the current stage and private `runner.log`; partial groups are
preserved for inspection, never automatically destroyed. **Resume setup**
continues with the same reserved VM identity before REST registration has been
attempted. It is blocked after a possibly ambiguous registration POST to avoid
duplicate Expected Machines. A job with a confirmed Expected Machine ID can
use **Resume discovery** instead: this validates the saved VM stack, Site, MAC
and chassis identity, then only observes the existing registration through REST.
It never replays VM creation, power actions or a registration POST. Polling and commands
have bounded deadlines: 20 minutes for discovery and 40 minutes for the entire
job. Failed boot and NICo machine errors terminate sooner. Duplicate names are rejected unless the earlier job
failed before reserving a VM group. Expected Machine registration is not
blindly retried after a failed or ambiguous POST.

Validation: `npm run build`, `npm run lint`, `npm run test:e2e` in this directory;
`go test ./pkg/dsx/managed_vm ./pkg/report_visualizer ./core` in `src/dante`;
`python3 -m unittest discover -s src/dante/pkg/dsx/managed_vm -p '*_test.py'`
from the repository root. Live validation must create an isolated VM group,
verify automatic REST registration, and inspect the existing guests for changes.
Tenant provisioning validation must also verify an actual SSH login with the
key supplied through NICo; a Ready machine or instance alone does not prove this.

## NICo registration and tenant provisioning

The inventory counts VM hosts separately from their DPU and BMC guests. A VM can
be running while NICo has not discovered it. Match the VM's chassis serial to
NICo Infrastructure in the selected site; registration requires Expected Machine
identity, working BMC access, and the native DPU and host discovery sequence.
Creation activity contains launcher jobs only and is not the fleet inventory.

LaunchLayer can allocate a discovered VM-backed host through NICo's bare-metal
path. The guest still boots and installs its operating system through NICo PXE.
Use Tenant admin in NICo Instances to inspect the resulting workload. A
LaunchLayer custom boot script is displayed as **Custom iPXE** when no catalog OS
is associated; validate the installed OS in the guest over SSH.

The NICo VM lab's DPU image restores its ephemeral metadata interfaces before
starting the native agent after a reboot. Its metadata relay listens within each
tenant VRF. The PXE artifact builder adapts the upstream Scout loader to honor
its `pxe_uri` kernel argument when fetching `scout.squashfs`; unsupported loader
layouts fail the build for inspection. The lab router preserves DNS access while
a guest returns from its tenant network for cleanup. Rebuild the DPU and PXE
artifacts when changing these assets, and finish a native allocation and release
cycle before treating the updated lab as reusable.
