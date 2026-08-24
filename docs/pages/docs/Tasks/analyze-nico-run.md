# analyze-nico-run

Creates a NICo lifecycle summary for DANTE's generic Visualizer Analysis tab.
The summary includes engine-recorded task invocation and attempt IDs, actual
start/end times, duration, success/warning/skipped/failed status, redacted
resolved inputs, evidence references, selected log findings, a remote Spark
system snapshot, and structured workload health collected by `diagnose-nico`.
When `validate-nico` ran earlier, the summary also carries its namespace and
per-component readiness evidence, including failures returned alongside a task
error. The analysis always writes the authoritative machine-readable
`nico-lifecycle-evidence.json` artifact. It contains the environment and
immutable source/image identity, exact readiness, authenticated secret-free API
operations, resource identifiers, discovery and inventory evidence, and a
scoped certification result. Lifecycle areas that the selected read-only
workflow cannot prove are recorded as `not_exercised` or `not_evaluated` with
an explicit reason; they are never reported as passing physical or full
lifecycle certification.

The complete `analysis/` directory is a portable evidence bundle. It includes
a sanitized task-log snapshot, local DANTE metrics, relative artifact paths and
SHA-256 checksums, plus a fail-closed bundle check for missing files, malformed
JSON, and remaining secret-shaped material. DANTE spans are exported to OTLP
when configured; because they are not retained locally, the summary records
local trace collection as `not_collected` instead of claiming trace evidence.
Redaction and the final secret scan are mandatory and cannot be disabled by
workspace configuration.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip analysis generation. |
| `title` | string | `NICo Full Lifecycle Run Analysis` | Analysis page title. |
| `output_dir` | string | active report's `analysis/` directory | Explicit output directory. |
| `include_system_snapshot` | boolean | `true` | Capture read-only remote host and runtime state. |
| `include_system_artifacts` | boolean | `true` | Capture detailed host, Docker, GPU, network, and MicroK8s command output. Individual command failures become warnings rather than failing the task. |
| `include_metrics` | boolean | `true` | Export the in-process DANTE metrics snapshot to `telemetry/metrics.json`. |
| `registry_name` | string | `nico-registry` | Registry container reported in the snapshot. |

## Outputs

The task writes `manifest.json`, `bundle-check.json`, `run-summary.json`,
`run-summary.html`, `nico-lifecycle-evidence.json`,
`logs/selected-task-log.json`, and (by default) `telemetry/metrics.json`.
The manifest contains only relative artifact paths with sizes and SHA-256
checksums, so the directory remains reviewable after the target is offline.
The evidence JSON is authoritative; the HTML renders the same evidence for
reviewers. The Visualizer discovers the manifest and displays the HTML in its
Analysis tab.
When `diagnose-nico` ran earlier in the same workflow, the page includes
MicroK8s and registry health, Kubernetes readiness, pod phases and restart
history, storage binding, failed Jobs, and warning events. It also renders the
infra-controller source revision, Kubernetes version, a Helm release table, a
runtime container image and image-ID table, and selected configuration-file
SHA-256 hashes. When `validate-nico` ran, separate namespace-stability and
component-resource tables show desired versus ready counts, PASS/FAIL state,
and the exact generation, replica, endpoint, or missing-resource evidence.
The lifecycle evidence artifact is still written when readiness fails, API
validation stops early, or no lifecycle API result is available. Its schema
separately records authenticated API operations, resource IDs, DANTE task
invocation IDs, attempt IDs, and ordered engine transitions, allocation and instance read coverage,
unsupported provisioning and power operations, negative-path coverage,
destroy-task outcomes, preservation evidence, clean-room classification, and
first- and second-cycle residual checks. Missing evidence remains explicit and
prevents a full-lifecycle certification claim.

By default, detailed command output is written beneath `analysis/system/` in
separate folders so host and cluster evidence is easy to inspect:

```text
analysis/system/
├── archive-warnings.txt
├── environment/
│   ├── date.txt
│   ├── df.txt
│   ├── free.txt
│   ├── id.txt
│   ├── lscpu.txt
│   ├── os-release
│   └── uname.txt
├── docker/
│   ├── docker-images.txt
│   ├── docker-info.txt
│   ├── docker-ps.json
│   ├── docker-version.txt
│   └── docker-volumes.txt
├── gpu/
│   ├── nvidia-smi.txt
│   └── nvidia-smi-query.csv
├── network/
│   └── ports.txt
└── microk8s/
    ├── all-resources.txt
    ├── cluster-info.txt
    ├── cronjobs.txt
    ├── daemonsets.txt
    ├── deployments.txt
    ├── events.txt
    ├── helm-releases.txt
    ├── ingresses.txt
    ├── jobs.txt
    ├── namespaces.txt
    ├── nodes.txt
    ├── persistent-volume-claims.txt
    ├── persistent-volumes.txt
    ├── pods.txt
    ├── replicasets.txt
    ├── services.txt
    ├── statefulsets.txt
    ├── storage-classes.txt
    ├── status.txt
    └── version.txt
```

Collection is best effort. Missing commands, unavailable Docker access, or an
unavailable MicroK8s cluster are noted in `archive-warnings.txt`, while the
other artifacts remain available.

## Example

```yaml
tasks:
  analyze-nico-run:
    title: NICo Spark1 Full Lifecycle Run
    include_system_snapshot: true
    include_system_artifacts: true
    include_metrics: true
    registry_name: nico-registry
```
