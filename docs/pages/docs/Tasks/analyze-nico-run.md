# analyze-nico-run

Creates a NICo lifecycle summary for DANTE's generic Visualizer Analysis tab.
The summary includes task order, recorded duration, success or failure status,
warning and error counts, selected log findings, a remote Spark system
snapshot, and structured workload health collected by `diagnose-nico`.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip analysis generation. |
| `title` | string | `NICo Full Lifecycle Run Analysis` | Analysis page title. |
| `output_dir` | string | active report's `analysis/` directory | Explicit output directory. |
| `include_system_snapshot` | boolean | `true` | Capture read-only remote host and runtime state. |
| `registry_name` | string | `nico-registry` | Registry container reported in the snapshot. |

## Outputs

The task writes `manifest.json`, `run-summary.json`, and `run-summary.html`. The
Visualizer discovers the manifest and displays the HTML in its Analysis tab.
When `diagnose-nico` ran earlier in the same workflow, the page includes
MicroK8s and registry health, Kubernetes readiness, pod phases and restart
history, Helm release state, storage binding, failed Jobs, and warning events.

## Example

```yaml
tasks:
  analyze-nico-run:
    title: NICo Spark1 Full Lifecycle Run
    include_system_snapshot: true
    registry_name: nico-registry
```
