# Full DSX build and deployment

“Do a DSX OS Sim Starter Kit deployment” selects `--dsx-starter-kit-deploy`, an alias
for `--full-dsx-deploy`. It deploys NICo, RMS, StratumSIM, DPF and the vmctl stack
on an ARM64 Linux host. Use the canonical `blueprints/dsx/workflows/deploy-dsx-full.yaml`
and the `blueprints/dsx/examples/full-deploy-inputs/` assets. Do not assemble a different task graph or patch
generated YAML. Do not combine this profile with `--dpf`, `--full-stack`,
`--full-destroy`, or `--no-vm-lifecycle`.

`--full-deploy` remains an equivalent CLI alias. Natural-language requests such
as "do a full DSX deploy workflow on <hostname-or-IP>" select this profile and
its complete sequence. The target suffix is optional when the selected workspace
already identifies the host. Infer known inputs from that workspace, verify them, and ask
only for required inputs that are unavailable. Show the generated list, validate,
stage the generated configuration and execute; no additional sequence prompt is
needed. A fresh destroy remains a separate explicit request.

## Required sequence

| Order | Task | Selected work |
| --- | --- | --- |
| 1 | `deploy-nico` | Checkout pinned source; validate build host; create registry; build NICo, RMS and StratumSIM images; install MicroK8s; export kubeconfig; prepare/configure lab; install VM host prerequisites and shared NICo prerequisites. |
| 2 | `deploy-stratum-sim` | Deploy the newly built simulator and equipment dataset. |
| 3 | `build-dpf` | Build/publish DPF service images, charts and Scout from the pinned NICo source. |
| 4 | `deploy-dpf` | Install pinned Argo CD, Kamaji, maintenance operator, NFD and DPF operator; create service credentials; apply the DataStore and DPF configuration. |
| 5 | `deploy-rms` | Deploy the built RMS image using its checked-out authoritative chart. |
| 6 | `build-nico-vm-images` | Build native VM disks and missing support images on the selected host, with disk rebuilding enabled and portable artifact reuse disabled. |
| 7 | `build-nico-vm-runtime` | Build runtime helpers and device packages without starting the VM stack. |
| 8 | `deploy-nico` | Prepare DPF integration; deploy NICo services and modeled VMs; enroll machines; diagnose, strictly validate and analyze. |

Every NICo stage is explicitly selected or disabled per invocation. Optional
internal RMS, StratumSIM and VM build stages stay disabled. The shared
prerequisite installer keeps `NICO_SKIP_DPF: "true"` and
`NICO_SKIP_RMS: "true"`; standalone tasks own those components. Bootstrap
defers NICo validation because its services are not deployed yet. Completion
keeps `fail_on_error: true`, authenticated lifecycle validation and the three
machine enrollment gate. Do not weaken them to obtain a successful workflow.

## Inputs and generation

| Argument | Requirement |
| --- | --- |
| `--full-dsx-deploy` / `--full-deploy` / `--dsx-starter-kit-deploy` | Select the DSX OS Sim Starter Kit deployment. |
| `--full-deploy-inputs` | Required path to private JSON with the exact inputs below. No credentials. |
| `--full-deploy-dataset` | Required nonempty equipment YAML, copied to `datasets/equipment.yaml`. |
| `--workspace-name` | New deployment identity; target root is `/home/<remote-user>/nico/<workspace-name>`. |
| Standard target, SSH, output and port arguments | Same meaning as the main skill. |

The full profile sets `deploy-nico.deploy-nico-vms.machines: 3` and the matching
`validate-nico.expected_machine_count: 3` for its fixed modeled DPF topology.

| JSON field | Meaning |
| --- | --- |
| `nico_repository` | Authorized infra-controller Git repository. |
| `nico_revision` | Full lowercase 40-character NICo commit. |
| `stratum_repository` | Authorized Stratum repository or explicitly prepared Git mirror. |
| `stratum_revision` | Full lowercase 40-character Stratum commit. |
| `rms_repository` | Authorized RMS Git repository. |
| `rms_revision` | Full lowercase 40-character RMS commit. |
| `bazel_path` | Absolute target-host Bazel executable matching Stratum's `.bazelversion`. |
| `git_config_path` | Optional absolute target-host Git mirror configuration; never embed credentials. |
| `control_plane_ip` | Explicit target-host IPv4 address reachable from modeled DPUs; MicroK8s API uses port 16443. |
| `target_node_name` | Exact target Kubernetes hostname used by the DPU cluster's keepalived selector. |

A vanilla target has no DANTE cluster, registry, sources or VM artifacts; it still
needs its operator-owned Docker/Buildx, Git, Make, Snap, SSH, Helmfile, usable
KVM/vhost-vsock, selected Bazel toolchain and authorized source access. Verify
these inputs before launch. Do not silently replace missing private source
inputs or claim a source build based on a cached image.

The target is not tied to a hardware brand. This profile currently selects
ARM64 Linux, MicroK8s, three modeled machines, and KVM/vhost-vsock; verify those
requirements on the requested remote host. A host-neutral prompt does not
remove these architecture and virtualization requirements.

```bash
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" --output /tmp/dsx-full-deploy \
  --workspace-name nico-full-lab --target-host nico-host-1 \
  --remote-user username1 --ssh-key-path "$HOME/.ssh/id_ed25519" \
  --full-dsx-deploy --full-deploy-inputs /absolute/path/to/private-inputs.json \
  --full-deploy-dataset /absolute/path/to/equipment.yaml
```

The generator renders the canonical graph, copies the dataset and seven DPF
input files, and writes `inputs-manifest.json`, `stage-inputs.sh` and README.
It also renders `configuration.md`, the target-specific copy of the
[configuration contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/full-deploy-inputs/configuration.md).
That document identifies the settings established by the successful modeled
deployment and which behaviors come from the DANTE runtime. Preserve explicit
`configure-nico.require_all: true`, matching absolute standalone Flow paths,
RMS transport settings, separate DPF/RMS ownership, `rebuild: true` for VM
images, and `artifact_cache: false` for both VM build tasks. Bootstrap and final
validation remain separate; final enrollment and readiness gates stay enabled.

`flow_values_path` in task YAML is a path-tagged field: relative values resolve
against the workspace containing the YAML. Remote profiles therefore render an
absolute target path below the selected deployment root. Only a direct Go
client call interprets a relative Flow override beneath `SourcePath`.

The generator validates all required inputs before writing. Repeating generation with the
same inputs is deterministic. Never place passwords or registry tokens in the
input JSON. Preserve protected `.env` contents independently of regeneration.

## Stage, validate, execute

1. Execute the generated `stage-inputs.sh` on the selected target using the
   approved SSH transport. It verifies SHA256 and ownership and writes only
   the seven configuration files beneath the dedicated deployment root. It
   installs no packages and makes no Kubernetes changes. Preserve its receipt.
2. Validate a separate dry-run copy using `exec_mode: dry-run`, Visualizer
   enabled, `block_on_exit: always` and an absolute repository IaC path.
3. Show the exact eight-task graph before launching. Use the generated standard
   config with the requested main runner. Publish the YAML Visualizer port on
   host loopback and mount the SSH key read-only. Do not mix destroy tasks into
   this workflow or automatically redeploy after a failed enrollment.
4. Monitor the report and logs through terminal completion. Verify component
   readiness and VM/enrollment results before claiming deployment success.

Kamaji values deliberately disable its initial default DataStore selection and
chart-managed DataStore, allowing the controller/webhook to become ready.
`deploy-dpf` then applies the chart-compatible `default` DataStore. The pinned
DPF controller explicitly selects that name. This is configuration sequencing;
do not patch admission failure policies or runtime source. Controller affinity
does not require kubeadm role labels on the single-node MicroK8s host.

For recovery, use the documented `--resume` or
`--resume-report <run-id> --resume-from deploy-nico#2` boundaries. Keep the graph
compatible; reconcile uncertain enrollment results before restarting a task.
If an unrelated runtime bug blocks deployment, capture evidence and report it
without introducing an unrequested source fix.
