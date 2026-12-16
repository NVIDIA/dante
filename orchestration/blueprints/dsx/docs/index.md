# DSX blueprint

Deploy and operate NICo, RMS, StratumSIM, DPF and modeled compute, DPU and fabric
infrastructure, with live observability and enrollment/readiness checks.

![DSX OS AI Factory Blueprint](assets/dante_dsx_nico_workflow.jpeg)

This blueprint owns its workflows, tasks, library helpers, documentation,
assets, runtime packaging, UI extensions, skills, sanitized examples and
integration tests. Its manifest declares every assembly destination and any
blueprint dependencies. The checkout supplies the engine and blueprint code.

DANTE owns the NICo topology, provisioning phases, Redfish integration and
deployment checks. DSX assembly uses `curl` to fetch pinned core and library
archives from `dsx-ai-factory/vmctl` and `dsx-ai-factory/vmctl-library`.
Assembly verifies archive SHA-256 pins before selecting dependency files.
It generates a file inventory for deployment and publication.
For offline assembly, populate `${XDG_CACHE_HOME:-$HOME/.cache}/dante/sources/`
on a connected machine by running `python3 build/assemble.py dsx` from
`orchestration/`, then copy that cache to the build machine. Other build
dependencies have separate caches. Deploying the assembled NICo snapshot
requires no additional source download.

```bash
just build-blueprint dsx
just test-blueprint dsx
just docs-blueprint dsx
```

`just build-blueprint-local dsx` remains a compatibility alias for the
normal checkout-based build. Canonical packages retain their declared
Go import destinations in staging; builds do not rewrite imports. Staging is
`.build/dsx/`, and the executable is `.build/dsx/bin/dante`.

| Directory | Role |
| --- | --- |
| `workflows/` | Workflow composition and declarations. |
| `tasks/` | Registered operations using the common task contract. |
| `lib/` | Ordinary component API/lifecycle helpers and tooling. |
| `docs/` | Blueprint guides, task/client references and architecture. |
| `assets/` | Explicitly declared manifests, native source inputs and infrastructure. |
| `container/` | Blueprint runtime dependencies and packaging. |
| `ui/` | Blueprint views, handlers and static assets. |
| `skills/` | Workspace generation and operating guidance. |
| `examples/` | Sanitized inputs and usage examples. |
| `tests/` | Integration, browser and lifecycle checks; unit tests remain colocated. |

Publication requires a clean tagged checkout and evidence for its exact engine,
blueprint source and image digest. Successful compilation does not establish live deployment
readiness. Deploy, validate, destroy and browser reports must pass before
publication. Dirty or untagged builds cannot qualify as releases.

## DSX lifecycle workspaces

See the [deployment task reference](tasks/deploy-nico.md) for configuration,
workflow examples and readiness checks.

Generate workspaces with `skills/generate-dsx-workspace/scripts/generate_workspace.py`.
The public workflow names and `deploy-dsx-full.yaml`, `destroy-dsx-full.yaml`
and `destroy-dsx-warm.yaml` filenames are unchanged. Generate workspaces outside
this checkout and retain existing identities, source pins, checkpoints and
private credential stores for resume.

NICo, RMS, StratumSIM, DPF, vmctl, LaunchLayer, VMaaS and Exchange remain ordinary
DSX task/library code. The engine gains no component categories or backends.
See the preserved guides in `guides/`, task references in `tasks/`, and
component profiles and inputs in `../examples/`.
