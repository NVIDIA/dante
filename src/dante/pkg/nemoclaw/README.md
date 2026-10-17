# NemoClaw internal packages

These packages support the task family in `src/dante/tasks/nemoclaw`:

- `sandbox` resolves containers from OpenShell ownership labels in the default
  workspace/namespace, with a legacy naming fallback and ambiguity checks.
- `metrics` reads and publishes lifecycle, inference, and benchmark metrics.
- `dockerdaemon` validates and reloads the runtime configuration changed by
  NemoClaw deployment and teardown, including rollback on failure.
- `userservice` prepares the root session bus for the upstream gateway service
  and restores task-owned linger settings during teardown.
- `dashboard` owns the OpenClaw and NemoHermes HTTP proxies and dashboard URLs.
  Its `types` package contains configuration without workflow dependencies.

New NemoClaw-specific implementation belongs here. Shared SSH, execution,
cloud, and reporting infrastructure remains under `src/dante/pkg`. Shared HTTP
proxy helpers live in `pkg/proxy/httphelpers`; the Visualizer owns server wiring.

Task names, workflow YAML keys, metrics, remote state paths, and dashboard URLs
are independent of these internal package paths. Clients that execute commands
must implement dry-run support through DANTE's shared clients.
