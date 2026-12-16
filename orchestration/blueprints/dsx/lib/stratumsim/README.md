<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# StratumSIM integration boundary

This is an optional, **compile-time integration**, not a dynamically loaded Go
plugin or another deployed service. Simulator behavior lives here and in its
task group. Shared NICo clients provide transport and general API operations;
they do not import this package or hold simulator state.

## Ownership

Paths below are relative to the repository root.

| Location | Owns |
| --- | --- |
| `src/dante/pkg/dsx/stratumsim/` | Pod deployment/teardown, native API client, Redfish/DHCP adapters, networking, equipment models, enrollment, Scout identities, scoped connection orchestration, UI resource projection and orphan-instance recovery |
| `src/dante/pkg/dsx/stratumsim/dataset/` | Serializable equipment and compatibility report types, with no runtime dependencies |
| `src/dante/pkg/dsx/stratumsim/lab/` | Opt-in patches to the dedicated lab worktree: BMC proxy, hardware-health endpoint, ARM64 prerequisites, simulated host validation and controller concurrency |
| `src/dante/pkg/dsx/stratumsim/visualizer/` | Simulator browser-response rewriting, private endpoint defaults and host restriction |
| `src/dante/tasks/dsx/stratumsim/` | Deploy, integrate and destroy tasks, plus checkpoint-validation/tunnel recovery hooks |
| `src/skills/dsx/generate-nico-microk8s-workspace/scripts/stratumsim/` | Optional generator arguments, input validation, rendering and tests |
| `docs/examples/dsx/stratumsim/` | Separate workflow templates and operator instructions |

The Python helpers remain next to their Go owners for `go:embed`; they are not
installed as shared NICo utilities. The simulator's own upstream source tree is
not modified by this integration.

## Dependency direction

The plugin depends on `pkg/dsx/nico` and `pkg/dsx/nico_lab`, not the reverse.
`nico/extensions.go` and `nico/extension_helpers.go` expose reusable transport,
reflection, validation and scoped-session capabilities. Lab configuration accepts
trusted in-process patch fragments; their simulator-specific contents live here.
Ordinary callers do not acquire simulator behavior or automatic retries.

The plugin owns its dataset caches, Scout certificate/session cleanup, REST
reconciliation state and recovery guards. NICo certificate PEM fields remain
private; only transport TLS configuration crosses the boundary. A scoped client
reuses the same admin connection for both plugin and shared NICo operations.
REST token refresh is explicitly enabled for long-running sessions and never
replays a mutating API request.

There is no new runtime service, module dependency, registry image or database
writer. vmctl, mock-data workflows and replica counts are not
part of this package. General MicroK8s node-networking safeguards remain platform
behavior rather than simulator policy.

## Compatibility and composition points

The NICo-specific lifecycle uses `deploy-nico-stratum-sim` and
`destroy-nico-stratum-sim`; `integrate-nico-stratum-sim` is unchanged. Regenerate
NICo workspaces before running this version. Older checkpoints that include the
former deploy/destroy task names are not compatible with the renamed graph.
Upstream equipment workflows retain `deploy-stratum-sim` and
`destroy-stratum-sim`, including their configuration and result contracts.
Single-host NICo mode remains the default; dataset mode remains opt-in.
Go implementation imports move to `pkg/dsx/stratumsim`; old Go package symbols
are not retained as reverse-dependent shims inside `nico`.

The Devlab Scout command uses the equipment API client to restore selected listeners on simulator startup.

Devlab provisioning reads the selected deployment through `device_endpoints.go` and passes the typed hardware inventory to its containerized chassis. The workshop topology reader uses the dataset API for the equipment view. The integration boundary test lives in `tests/devlab/stratumsim/boundary_test.go`.

Small wiring points deliberately remain in the host application:

- The upstream equipment lifecycle tasks in `tasks/dsx/deploy_stratum_sim`
  and `tasks/dsx/destroy_stratum_sim`, and
  `scripts/prepare_rms_stratumsim/main.go`, use `NewEquipmentClient` and the
  equipment API/types. This client preserves their independent RMS workflow.
- Generated `core/tasks-registry.go` and `tasks/workflow.go` register the three
  tasks and their config/results. Regenerate them; do not maintain them manually.
- `deploy_nico/stages/config/prepare_nico_lab_config/types` embeds the plugin's
  dependency-free config type. The stage calls `lab.Apply`; both flags disabled
  leaves the request unchanged.
- `deploy_nico/stages/simulator/deploy_stratum_sim` composes the equipment
  client into the optional NICo deployment stage, records its endpoints and
  prepares image pull secrets. Simulator lifecycle behavior remains in this
  package; the stage is disabled by default.
- `deploy_nico/stages/validate/validate_nico` invokes the plugin's report,
  endpoint-recovery and lifecycle scoping hooks. Without simulator results
  these hooks are no-ops.
- `pkg/dsx/nico_factory` predates this integration and owns a separate,
  simulator-aware managed-host factory; it is not part of the removable
  plugin surface. The canonical `devlab/container/tasks/deploy_devlab/stages/fleet_test.go`
  and `devlab/container/tasks/deploy_devlab/stages/site_test.go` integration
  tests supply the upstream equipment result type to verify RMS result handling
  and independent configuration/checkpoint keys.
  Its `expected_wait.go` consumes selected equipment identities; `go_scout.go`
  consumes the existing synthetic discovery builder for explicitly enabled Go
  host agents, while native StratumSIM DPU agents remain separate;
  `chassis_test.go` checks rack and NVLink peer matching against modeled equipment.
  `factory_credentials_test.go`, `nvos_test.go`, `source_identity_test.go`
  and `workshop_test.go`
  verify credential, NVOS and device identity contracts against upstream
  equipment results. These remain part of the separate factory.
- The static rack reader in `nico_factory/authored_inventory.go` uses the local equipment parser and result schema. The factory inventory result and Devlab fleet stage share that schema across static and simulator-backed deployments. The DevLab task and its rack test use the same parser to check the equipment digest and full NVL72 counts before provisioning. With StratumSIM enabled, the inventory task reads the verified Builder revision export from the simulator task result.
- `tasks/types.go`, `core/lib.go` and `pkg/report_visualizer` carry/register the
  `stratumsim_proxy` setting. Simulator response policy lives in this package;
  shared routing and proxy transport remain in the Visualizer.
- The workspace generator's explicit optional-module list discovers its local
  `stratumsim` directory. Rendering policy and arguments live in that directory.

`boundary_test.go` rejects new imports outside this documented Go wiring surface
and rejects simulator identifiers in shared NICo/lab production clients. It also
rejects direct dependencies from this plugin, the simulator factory, interceptor
and Go Scout onto the VM lifecycle client.

## Removing the integration later

1. If deployed resources need removal, first run the appropriate ownership-aware
   teardown with explicit operator authorization. Removing source does not stop
   pods, remove networking, revoke credentials or delete NICo records.
2. Move the equipment parser and result types used by the static rack reader, factory inventory result, and deploy-devlab fleet stage before removing their source packages. Remove the plugin client/task directories, the equipment lifecycle tasks and
   RMS preparation script listed above, its generator directory, its
   workflow examples and its three task documentation pages. Remove the
   generator skill's StratumSIM reference/entry and plugin-specific configuration
   example test (`pkg/config/nico_stratumsim_examples_test.go`).
3. Remove the lab config embedding/`lab.Apply` wiring and the validation hook
   calls/imports listed above. Remove the optional
   `deploy_nico/stages/simulator/deploy_stratum_sim` stage and its orchestrator,
   config and result wiring. Update the simulator-fleet integration test's
   equipment result fixture if that result type is removed. Update the separate
   factory’s `expected_wait.go`, `go_scout.go` and credential/NVOS/source-identity/workshop tests when
   replacing their upstream equipment result imports. Keep generic NICo
   readiness and VM behavior.
4. Remove the StratumSIM Visualizer config field, core forwarding and proxy
   registration/URL/validation entries and their wiring tests.
5. Run `just dante-build` to regenerate registry/config code, then
   `just dante-fmt`, `just dante-vet` and relevant tests. Generic transport APIs
   can remain; deleting them is not required to remove the integration.

Removing the generator plugin directory alone leaves the legacy generator
usable; a regression test exercises that case. Existing simulator workspaces and
checkpoints naturally require the plugin and cannot be resumed without it.

## Local validation

From the repository root:

```bash
just dante-build
just dante-fmt
just dante-vet
python3 -m unittest discover -s src/skills/dsx/generate-nico-microk8s-workspace/scripts -p 'test*.py'
python3 -m unittest discover -s src/dante/pkg/dsx/stratumsim -p '*_test.py'
bash ci/check-dsx-nico-snapshot.sh
```

From `src/dante`:

```bash
go test ./pkg/dsx/nico/... ./pkg/dsx/nico_lab/... ./pkg/dsx/nico_vm/... ./pkg/dsx/stratumsim/...
go test ./tasks/dsx/stratumsim/... ./tasks/deploy_nico/stages/config/prepare_nico_lab_config/... ./tasks/deploy_nico/stages/validate/validate_nico/... ./pkg/config ./pkg/report_visualizer
go test -race ./pkg/dsx/stratumsim/...
```

These checks do not deploy to Spark or establish live NICo UI readiness.

# StratumSIM lifecycle client

This package owns one namespaced simulator Deployment, runtime and inventory
ConfigMaps, and stable management Services. Tasks provide workflow inputs and
SSH-backed `kube.Client` operations; Kubernetes reconciliation, ownership checks,
dataset selection, and endpoint publication remain in Go.

`NewEquipmentClient(kubernetes, httpClient, dryRun)` exposes `Deploy` and `Destroy`.
Tests inject the small `Kubernetes` interface and simulator API adapter. Result
DTOs live in dependency-free `types` so task configuration does not import
execution/logging packages.

Deployment selects a caller-provided versioned image and a local workspace
dataset. The `api` package verifies the source, owns equipment API load/start
operations, and returns observed listener ports. The lifecycle maps those ports
to BMC and NVOS ClusterIP Services and verifies TCP reachability. No fixed device
IP plan, shell/Python lifecycle, synthesized vendor, or enrollment is involved.

Existing resources must have matching instance, dataset, and selection
ownership metadata. Dataset/rack-selection replacement requires a different
instance name or explicit cleanup. Repeat deployment preserves allocated
Service IPs. Cleanup validates the complete scope before deleting any object
and retains the namespace.

The image must support the equipment API contract documented in the task docs;
Capsule-only APIs are unsupported. Memory-mode state requires rerunning Deploy
after pod replacement. Native profile compatibility, credentials, enrollment,
and functional RMS/NICo acceptance remain separate concerns.

See `docs/pages/docs/Tasks/deploy-stratum-sim.md` and
`docs/pages/docs/Tasks/destroy-stratum-sim.md` for configuration and operational
limits. Tests run with:

```console
go test ./pkg/dsx/stratumsim/...
```
