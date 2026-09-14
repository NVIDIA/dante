<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo DPF Client

`pkg/dsx/nico_dpf` adapts the vmctl `nico-local-dpf` source snapshot to DANTE's
existing single-node MicroK8s deployment. Tasks use this SSH client for host
operations and dry-run recording.

| Operation | Behavior |
| --- | --- |
| `Prepare` | Validates inputs, stages a verified source archive, derives a 13-VM manifest, exports networks, builds and publishes boot/install images, the pinned patched BMC simulator, CNI and the HBN and DPU hardware charts, and prepares Core values. |
| `Phase(..., "deploy")` | Attaches NICo with Multus, starts scoped proxies, DNS and VMs, publishes public CA trust, configures tenant Multus/Flannel, checks native topology and the selected BFB, and verifies basic attachment before enrollment. |
| `Phase(..., "wait")` | Observes the exact devices and nodes after Expected Machine enrollment, then verifies OperationalReady DPUs, stable CNI rollout, services, external FMDS metrics, firmware evidence, and VM topology. Does not patch cluster resources or resubmit enrollment. |
| `Phase(..., "verify")` | Repeats readiness verification without reprovisioning. |
| `Phase(..., "destroy")` | Requires removal of DPF prerequisites, restores owned attachment fields, stops scoped proxies and VMs, and removes network exports. Retains MicroK8s, registry, images, and the installed VM runtime. |

See [preparation parameters](../Tasks/prepare-nico-dpf.md) for the complete
configuration and a working example. The adapter uses a workspace lock and
ownership records, and Kubernetes restoration checks resource identity and
changed fields before applying patches. It refuses to overwrite conflicting
Kubernetes edits. The runtime directory must be retained until cleanup finishes.
Destruction stages the current cleanup code and uses the retained manifest and
ownership records, allowing cleanup fixes to recover an older deployment.
Build caches live in the owned `<working_directory>/dpf/cache` directory;
`dpf/runtime` links to its package cache and artifacts. Recreating a destroyed
runtime preserves these links' targets and migrates the older runtime's package
cache before removal. Generated artifacts use directories keyed by snapshot,
build adapter, host architecture, configuration, and supplied CNI contents;
mkosi package downloads survive changes to those inputs. Completed CNI packages
are validated and republished. PXE builds and image exports still run. Normal
DPF cleanup retains the cache; full workspace removal through
`uninstall-nico-vm-prereqs.remove_vm_dir: true` deletes it after DPF teardown.
Preparation records ownership of the MicroK8s certificate reissue lock after
checking the existing API identities. Destruction removes this lock after the
DPF networks, preserving preexisting locks and rejecting ownership changes.
Preparation also enables MicroK8s bootstrap-token authentication for DPF agent
certificate requests and restarts the control-plane service before deploying
prerequisites. Cleanup removes only the setting added by this runtime;
preexisting settings remain unchanged, and conflicting settings stop preparation.
DPU first boot requests NICo's DPU cloud-init endpoint, falling back to the
legacy endpoint only on HTTP 404. Both paths require one unambiguous machine
interface ID before discovery continues.

VM deployment allows up to twenty minutes for the selected BFB to become Ready
before Expected Machine enrollment can start provisioning.
This covers DPF's ten-minute retry interval when its initial image download
races PXE attachment. The adapter verifies the BFB URL against the built image
metadata and rejects a changed or ambiguous selection; it does not reset BFB
objects or shorten controller retries.
The SR-IOV and service-chain hardware checks select DaemonSets by their
`dpu.nvidia.com/component` and `tier=node` metadata labels. Their pod-only
`name` labels cannot select DaemonSets. The checks still require the modeled
sysfs mount and a successful rollout before topology configuration continues.
The agent DaemonSet can appear before its referenced native HBN Service. The
adapter polls for that exact Service for up to 300 one-second waits before
checking agent networking. It retries only a missing Service; other API
errors and invalid node-local routing fail immediately. The agent must retain
its chart-owned native NVUE environment; observation never repairs a DaemonSet.

NICo renders standard and GB200 HBN deployments. The adapter validates every
HBN deployment and its referenced configuration and template with the
reference's topology predicates, and rejects an empty deployment set.
The prepared Core values set the packaged DPU-agent chart's
`forgeSystem.apiServer` to `https://carbide-api.forge:1079`, matching Core's
direct attachment. This uses the chart's agent configuration together with
its existing signing and supplemental network settings.

Source inputs under `assets/reference` are separate from DANTE's host adapter
under `assets/adapter`. The importer verifies individual file SHA-256 values;
archive hashes include the adapter. Go source files are stored with `.txt`
suffixes and restored when staging, keeping vmctl packages outside DANTE's build.
The import excludes vmctl's `library/nico/images` and `library/nico/images-arm64`
directories because DANTE supplies NICo images through `build-nico-images`.

To refresh the reference from a local checkout, from the DANTE repository root:

```sh
python3 src/dante/scripts/import_nico_dpf.py /path/to/vmctl
python3 src/dante/scripts/import_nico_dpf.py /path/to/vmctl --check
```

The importer performs no Git operations. Adapter tests run the actual snapshot
transformation and check configuration preservation, shell syntax, dry-run,
and Kubernetes restoration. Reference contract changes fail the transformation
explicitly so a refresh can be reviewed before deploying it.
