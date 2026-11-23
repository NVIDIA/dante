# Full DSX deployment configuration

The generated profile selects the settings used by the validated ARM64,
single-node MicroK8s deployment. The generator substitutes the target identity,
source commits, dataset and tool paths supplied for this run. Machine-a-Tron
settings are retired; regenerate existing workspaces to remove them.

## Generated settings

Paths below are relative to `tasks` unless marked otherwise.

| Configuration | Generated selection and purpose |
| --- | --- |
| `deploy-nico.configure-nico` | `source_path: @FULL_ROOT@/infra-controller-dante-lab`, `flow_values_path: @FULL_ROOT@/infra-controller-dante-lab/helm/nico-flow/values.yaml`, and `require_all: true`. |
| `deploy-nico.deploy-nico-flow.chart_path` | `@FULL_ROOT@/infra-controller-dante-lab/helm/nico-flow`; selects the same standalone Flow layout as configuration discovery. |
| NICo checkout and image tags | Exact commit `@NICO_REVISION@`; NICo and DPF service tags stay aligned with that source. BMC helper sources retain their own explicit pin. |
| `deploy-nico.prepare-nico-lab-config` | Single-node scheduling, one PostgreSQL replica, one Vault replica, DPF enabled, and the modeled admin/OOB networks. |
| `deploy-nico.prepare-nico-lab-config.rms` | `http://rms-api-server.rack-manager.svc.cluster.local:8801` with `enforce_tls: false`, matching the generated in-memory, insecure lab RMS deployment. |
| `deploy-nico.deploy-nico-prerequisites.environment` | `NICO_SKIP_DPF: "true"` and `NICO_SKIP_RMS: "true"`; standalone tasks own those installations. |
| `config/dpf/*.yaml` | Seven staged, checksum-verified inputs: unconstrained single-node controller scheduling, no chart-managed Kamaji default DataStore, an explicit `default` DataStore, pinned DPF v26.4.0, and the supplied control-plane IP/node selector. |
| `build-nico-vm-images` | `architecture: arm64`, `accelerator: kvm`, `image_builder: packer`, `bfb_mode: stock-rshim`, `build_support_images: true`, `rebuild: true`, and `artifact_cache: false`. |
| `build-nico-vm-runtime.artifact_cache` | `false`; runtime helpers use this deployment's inputs and state. |
| `deploy-nico.deploy-nico-vms` | Three modeled host/DPU pairs, six BMCs and one ToR. DPF owns DPU provisioning. |
| `deploy-nico.validate-nico` | `expected_machine_count: 3`, `api_validation_mode: lifecycle`, `environment_type: simulator`, and `fail_on_error: true`; final validation remains enabled. |
| `global` | `block_on_exit: always`; Visualizer enabled and bound to `0.0.0.0` inside the container. Publish its configured port on host `127.0.0.1`. |

The bootstrap NICo invocation prepares infrastructure. The final NICo invocation
deploys services, enrolls machines and validates them. Preserve this split and
the standalone RMS, StratumSIM, DPF, VM-image and VM-runtime tasks.

## Path resolution

Relative path-tagged task YAML values, including `flow_values_path`, resolve
against the workflow workspace. With `/workspace/deploy-dsx-full.yaml`,
`flow_values_path: values/flow.yaml` becomes `/workspace/values/flow.yaml`.
Remote tasks read that absolute path on the SSH target. The generated profile
therefore writes absolute target paths beneath `@FULL_ROOT@`.

An empty Flow override discovers `helm/nico-flow/values.yaml` beneath
`source_path`, with a fallback to `helm/charts/nico-flow/values.yaml`. An explicit
override has no fallback and must exist with the generated `require_all: true`.
Direct Go client calls accept a
relative `ConfigureRequest.FlowValuesPath` beneath `SourcePath`; task YAML has
already passed through workspace path resolution before reaching that client.

## Runtime behavior supplied by DANTE

Use a runner built from the selected DANTE checkout: these behaviors are in its
clients and embedded VM adapters, rather than extra workspace switches.

- Vault certificate reloads signal only the `vault server` process. The sidecar
  shares its process namespace with Vault CLI commands; signalling every process
  named `vault` can interrupt initialization before its keys are saved.
- The stock-BFB PXE contract checks the required current payloads and digests.
  Site-CA publication supports the non-root PXE server, and the exported host
  disk is made readable after validation.
- The modeled topology validates 15 ToR uplink pairs. Existing enrolled guest
  disks and detached cloud-init drives are preserved across checkpoint resume.
- Admin return routes are installed before initial host discovery. A recognized
  initial PXE failure can receive one NICo-owned retry, fenced by a durable
  per-VM receipt; uncertain power mutations are not replayed automatically.
- HBN discovery waits for Ready pods on the expected nodes. FRR recovery waits
  for BGP readiness within a bound. Tenant service-return routes stay inside
  the selected tenant prefix and use the HBN-compatible common router MAC.
- The tenant OS chrony configuration uses the prepared NICo NTP servers. The
  modeled resolver publishes `carbide-ntp.forge` and `nico-ntp.forge` using the
  actual NTP Service addresses.
- Health checks use `/livez` and the configured RMS transport. Fresh empty
  tenant collections are valid for authenticated read-only API checks; machine
  enrollment and readiness requirements remain strict. Reports identify the
  achieved validation scope.

## Full teardown and checkpoint recovery

Full teardown selects both deployment-specific builders, scoped image tags,
the registry and its data volume, owned source checkouts, modeled bridges and
the VM workspace, including its disks, state and download/build caches.
Operator-owned source mirrors, dataset inputs and shared installed toolchains
can remain outside that scope. Verify removal of owned resources before the
next deploy; retained shared tools do not establish artifact-cache reuse.

If a deploy fails, preserve its report and reconcile partial state before
resuming the same checkpoint. In particular, observe HBN readiness before
retrying the final `deploy-nico#2` boundary. Keep successful tasks and enrolled
disks, and retain the original failure evidence and readiness gates.

Destroy also supports a deployment that failed before creating its DPF VM
runtime. An absent runtime needs no VM cleanup; an existing runtime still
requires its matching ownership marker, and symlinked paths are rejected.
