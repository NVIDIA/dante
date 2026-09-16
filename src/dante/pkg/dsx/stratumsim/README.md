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
writer. vmctl, Machine-a-Tron, mock-data workflows and replica counts are not
part of this package. General MicroK8s node-networking safeguards remain platform
behavior rather than simulator policy.

## Compatibility and composition points

Task names, YAML keys, report field names, HTTP routes and the workspace CLI are
unchanged. Single-host mode remains the default; dataset mode remains opt-in.
Go implementation imports move to `pkg/dsx/stratumsim`; old Go package symbols
are not retained as reverse-dependent shims inside `nico`.

Small wiring points deliberately remain in the host application:

- Generated `core/tasks-registry.go` and `tasks/workflow.go` register the three
  tasks and their config/results. Regenerate them; do not maintain them manually.
- `prepare_nico_lab_config/types` embeds the plugin's dependency-free config
  type. The task calls `lab.Apply`; both flags disabled leaves the request unchanged.
- `validate_nico` invokes the plugin's report, endpoint-recovery and lifecycle
  scoping hooks. Without simulator results these hooks are no-ops.
- `tasks/types.go`, `core/lib.go` and `pkg/report_visualizer` carry/register the
  `stratumsim_proxy` setting. Simulator response policy lives in this package;
  shared routing and proxy transport remain in the Visualizer.
- The workspace generator's explicit optional-module list discovers its local
  `stratumsim` directory. Rendering policy and arguments live in that directory.

`boundary_test.go` rejects new imports outside this documented Go wiring surface
and rejects simulator identifiers in shared NICo/lab production clients. It also
rejects direct dependencies from this plugin onto the VM lifecycle client.

## Removing the integration later

1. If deployed resources need removal, first run the appropriate ownership-aware
   teardown with explicit operator authorization. Removing source does not stop
   pods, remove networking, revoke credentials or delete NICo records.
2. Remove the plugin client/task directories, its generator directory, its
   workflow examples and its three task documentation pages. Remove the
   generator skill's StratumSIM reference/entry and plugin-specific configuration
   example test (`pkg/config/nico_stratumsim_examples_test.go`).
3. Remove the lab config embedding/`lab.Apply` wiring and the validation hook
   calls/imports listed above. Keep generic NICo readiness and VM behavior.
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
go test ./tasks/dsx/stratumsim/... ./tasks/dsx/prepare_nico_lab_config/... ./tasks/dsx/validate_nico/... ./pkg/config ./pkg/report_visualizer
go test -race ./pkg/dsx/stratumsim/...
```

These checks do not deploy to Spark or establish live NICo UI readiness.
