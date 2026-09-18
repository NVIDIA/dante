# StratumSIM lifecycle client

This package owns one namespaced simulator Deployment, runtime and inventory
ConfigMaps, and stable management Services. Tasks provide workflow inputs and
SSH-backed `kube.Client` operations; Kubernetes reconciliation, ownership checks,
dataset selection, and endpoint publication remain in Go.

`NewClient(kubernetes, httpClient, dryRun)` exposes `Deploy` and `Destroy`.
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
