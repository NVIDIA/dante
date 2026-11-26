# Engine workflow configuration

The engine executes task names registered by the selected distribution. A
blueprint contributes its own typed task settings, results and Visualizer views.

| Parameter | Meaning |
| --- | --- |
| `global.exec_mode` | `standard` executes operations; `dry-run` records planned operations. |
| `global.block_on_exit` | Set `always` for an interactive workflow runner. |
| `global.visualizer.enabled` | Enables the workflow report dashboard. |
| `workflows` | Named, ordered lists of task names or `{name, config}` invocations. |
| `tasks` | Settings for tasks included by this distribution. |

```yaml
global:
  exec_mode: dry-run
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
workflows:
  example:
    - dummy
tasks:
  dummy:
    output_file: example.txt
```

Publish the configured container port on host loopback. Blueprint-owned
credentials, component settings and lifecycle examples are documented by that
blueprint. Existing report/checkpoint formats remain unchanged.

## Proxy

`global.proxy` configures the shared signaling proxy client. Tasks that start or
consume a proxy belong to the selected blueprint. Set `host` and `port` for the
local endpoint and select the documented proxy `mode` for that workflow. The selected blueprint documents the modes and settings used by its tasks.

## Blueprint extensions

Engine-owned generators assemble task/configuration registration and Visualizer
view, handler, resume and link hooks. The optional `kubeconfig` hook resolves
a task-produced client configuration without embedding task names in the engine.
Its callback has signature `func(WorkflowConfig, WorkflowResults) string`; return
an empty string to retain the configured Kubernetes client path.

Visualizer handler extensions can use the shared HTTP helpers
`NormalizeHandlerPath`, `NormalizeProxyPath`, `NetHostPort`, `ForwardedProto`,
`SameRequestHost`, `IsVisualizerOwnedPath`, `IsWebSocketUpgrade`,
`VisualizerBrowserBaseURL` and `RewriteProxyHeaders`. Blueprint handlers remain
responsible for their component routes and authorization.

Optional blueprint background services use `core_start`, `core_finalize` and
`core_block` callbacks. The engine owns their invocation, while the selected
blueprint owns its service implementation. The Kit streaming client is supplied
by OVonSM; legacy `global.streamer` values do not add it to other distributions.
