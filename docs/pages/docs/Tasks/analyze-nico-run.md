# analyze-nico-run

Creates a NICo lifecycle summary for DANTE's generic Visualizer Analysis tab.
The summary includes task order, recorded duration, success or failure status,
warning and error counts, selected log findings, a remote Spark system
snapshot, and structured workload health collected by `diagnose-nico`.
When `validate-nico` ran earlier, the summary also carries its namespace and
per-component readiness evidence, including failures returned alongside a task
error. When `validate-nico-api` ran in lifecycle mode, the analysis also writes
`nico-lifecycle-evidence.json`. That artifact is an evidence envelope containing
the readiness gate, deployed source and OpenAPI revision correlation, runtime
image identities, and authenticated read-only API results.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip analysis generation. |
| `title` | string | `NICo Full Lifecycle Run Analysis` | Analysis page title. |
| `output_dir` | string | active report's `analysis/` directory | Explicit output directory. |
| `include_system_snapshot` | boolean | `true` | Capture read-only remote host and runtime state. |
| `include_system_artifacts` | boolean | `true` | Capture detailed host, Docker, GPU, network, and MicroK8s command output. Individual command failures become warnings rather than failing the task. |
| `registry_name` | string | `nico-registry` | Registry container reported in the snapshot. |

## Outputs

The task writes `manifest.json`, `run-summary.json`, and `run-summary.html`. The
Visualizer discovers the manifest and displays the HTML in its Analysis tab.
When `diagnose-nico` ran earlier in the same workflow, the page includes
MicroK8s and registry health, Kubernetes readiness, pod phases and restart
history, storage binding, failed Jobs, and warning events. It also renders the
infra-controller source revision, Kubernetes version, a Helm release table, a
runtime container image and image-ID table, and selected configuration-file
SHA-256 hashes. When `validate-nico` ran, separate namespace-stability and
component-resource tables show desired versus ready counts, PASS/FAIL state,
and the exact generation, replica, endpoint, or missing-resource evidence.
The lifecycle evidence artifact is still written when readiness fails and the
API validation stops early. Its skipped-operation reason distinguishes this
prerequisite failure from an attempted API operation.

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
    registry_name: nico-registry
```
