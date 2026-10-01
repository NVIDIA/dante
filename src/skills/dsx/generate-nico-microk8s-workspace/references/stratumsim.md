# NICo with StratumSIM only

Use this mode when the user requests a NICo control plane with StratumSIM hosts
and no vmctl, Machine-a-Tron, or mock AI Factory population. It is a separate
workflow family, not another mutation of the legacy reduced graph.

The implementation and its tests are isolated in `scripts/stratumsim/`.
The existing `generate_workspace.py --stratumsim-only` entrypoint remains
compatible; the shared generator only registers, validates and dispatches the
optional module. Removing that directory leaves legacy workspace generation
usable. Run all generator tests with `python3 -m unittest discover -s
src/skills/dsx/generate-nico-microk8s-workspace/scripts -p 'test*.py'` from the
repository root.

Canonical templates are under `docs/examples/dsx/stratumsim/`:

| Generated file | Workflow |
| --- | --- |
| `dante-deploy-nico-stratumsim.yaml` | `deploy-nico-stratumsim` |
| `dante-destroy-nico-stratumsim.yaml` | `destroy-nico-stratumsim` |

Run the existing generator entrypoint with `--stratumsim-only` and the normal
workspace, host, SSH key, repository, immutable revision, and port arguments.
Use `--stratumsim-image <versioned-image>` together with
`--stratumsim-source-revision <full-commit>` to select a tested native simulator
build and its matching source fallback without editing generated YAML. These
options are exclusive to StratumSIM-only mode. The generated task pulls the
selected image, or builds the pinned source when the image is missing. Optional
`--stratumsim-source-repository` overrides the Stratum Git URL. Digest-only
inputs cannot serve as publication tags.
Use the unmodified simulator image. The DANTE-owned pod-local BMC adapter reads
the native static BMC lease to correct Redfish identity projection after host
DHCP, and maintains explicit BIOS/Host Interface state for NICo lockdown writes
that the native support-only profile rejects. Relay recovery restarts only the
owned simulator pod on its specific address-in-use error. Do not generate or
require StratumSIM source patches for these workarounds.
Use a new output directory when separating an existing legacy workspace.
Reject a mixed-family directory even with `--force`; never delete legacy YAML
to make room. Preserve existing `.env` and reports during same-family refresh.
Generation does not authorize deployment or teardown.

These workflows install/remove the NICo control plane and are for a dedicated
lab, not for destroying StratumSIM on a shared NICo/vmctl site. For an existing
site, inspect ownership and use only explicitly authorized StratumSIM tasks.
The full destroy file removes NICo infrastructure and must not run against a
site used by another implementation.

The graph must contain no VM lifecycle, Machine-a-Tron, or mock-population task
definitions or invocations. Disable the Machine-a-Tron image build and exclude
its registry assertion and namespace. StratumSIM hardware comes through Redfish;
logical objects are created through NICo APIs, never direct database writes.
Keep recovery deletion disabled. Native DHCP/PXE and DANTE's explicitly
simulated Scout adapter are opt-in in the integration task; they do not prove
physical boot, media erasure, TPM attestation, or machine validation.
The dedicated lab sets `prepare-nico-lab-config.stratumsim_host_lifecycle: true`
to disable physical validation jobs explicitly. Other workflow families retain
their existing validation policy.

Native networking currently requires a single-node Linux lab with Multus and
bridge/static CNI plugins already available. Do not silently enable a
cluster-wide CNI option, modify vmctl bridges, or install VM prerequisites.
Refuse overlapping network ranges and foreign ownership.
The MicroK8s setup task configures Calico to use `kubernetes-internal-ip`
before installing Multus, preserving the node's existing InternalIP. The
numbered-transit adapter verifies this prerequisite and rejects `first-found`
before mutations; it does not modify Calico itself. Successful setup is
distinct from successful simulator lifecycle verification.
Use a link-local IPv4 /30 transit (`169.254.254.252/30` by default). MicroK8s
ignores link-local IPs when detecting API certificate changes; a global bridge
address can trigger certificate regeneration and restart all containers,
resealing Vault. Do not disable certificate management to accommodate transit.
Allow only the connected link-local /16 aggregate exception; reject specific
route overlaps and already assigned transit addresses. Verify stable runtime
and Vault readiness across simulator rollouts before claiming isolation.
Native networking runs the StratumSIM container as UID 0 with
`NET_ADMIN` and `NET_BIND_SERVICE`; it retains all other capability drops and
disabled privilege escalation. The DHCP compatibility sidecar uses UID 0 with
only `NET_BIND_SERVICE` to receive DHCP on port 67. Redfish compatibility proxies
stay non-root; no container uses host networking or privileged mode.

Retain `block_on_exit: always`, the enabled Visualizer bound to `0.0.0.0`
inside Docker, and loopback-only publication of its configured port. Keep API
ports private. Use an external read-only SSH key mount; never copy credentials.
Read the generated README for bootstrap requirements and full deploy/destroy,
cached/warm, and resume commands. Preserve run-scoped report/kubeconfig layout.

Validate both files by loading their named workflows in a validation copy with
`exec_mode: dry-run`, `block_on_exit: always`, an enabled Visualizer, and
`tofu.iac_directory: <repo>/iac`. Run the separate generator tests and the
unchanged legacy snapshot check. Do not claim live enrollment or healthy UI
inventory from generator tests or dry-run results.

## Workspace-local equipment datasets

For a dedicated stress lab, `--stratumsim-dataset-performance-profile stress`
sets the preparation task's matching profile and site-agent Helm resource values.
Database budgets are applied only to the detached lab before deployment, avoiding
resource-change restarts during integration. Integration still checks workload
ownership and resource budgets. Standard and single-host generation are unchanged.

Use `--stratumsim-dataset-file datasets/brickyard.yaml` with `--stratumsim-only`
when the operator supplies an equipment YAML. The path must remain inside the
workspace. The generator does not copy the source dataset. It generates a
dataset-specific namespace in both deploy and destroy YAML; never redirect a
new dataset workflow at an existing single-host namespace to bypass the
fingerprint/ownership guard.

The deploy task uploads the document to the running pod's configuration API,
checks its fingerprint and complete paginated inventory, and does not start all
equipment. This is independent of the pod's `--simulator-config` file. Default
H100 loading is suppressed only when `dataset_file` is set. Keep the existing
single-host output unchanged when this option is absent.

Dataset integration starts the selected rack (the first rack by default), records
source Redfish inventory and an explicit one-compute-tray-per-lab-host model,
and prepares an isolated per-device router. With simulated lifecycle enabled it
adds per-host boot interfaces while preserving every source equipment record.
DANTE acquires real NICo DHCP leases inside the simulator pod and imports them
through StratumSIM's supported lease API, avoiding its per-request relay socket
leak. Native PXE validation and independent Scout sessions precede managed-host
readiness. Shared logical resources and a targeted instance per selected compute
tray are created through NICo REST; the task checks actual rack component links
and logical-resource status. Resume pins the recorded workspace source file's SHA.

These gates are scoped to the selected racks, not the entire loaded dataset.
Do not describe a full dataset workflow as passing without live evidence for
every selected device. Inventory linkage does not prove RMS, switch or shelf
operational readiness. The adapter does not fabricate attestation or physical
validation. `deploy-nico-stratum-sim-only` still validates loading independently.

Keep synthetic MACs/UUIDs and virtual BMC addresses labeled as modeled values;
retain original source identities in the report. Keep switches and power
shelves separate from compute hosts, and never infer DPUs or RAM capacity from
the equipment count. Physical rack membership follows `container`, not power
parents. Before a full warm cycle, inspect the outgoing workspace's namespace:
the new dataset namespace does not identify the previous H100 deployment.
