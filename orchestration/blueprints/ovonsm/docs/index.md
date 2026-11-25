# OVonSM blueprint

Prepare and validate cloud, Kubernetes, GPU, networking, storage, streaming
and observability dependencies for Kit and NVIDIA Cloud Functions workloads.

![Omniverse streaming workflow](assets/ovs_on_nvcf_workflow.jpeg)

This blueprint owns its workflows, tasks, library helpers, documentation,
assets, runtime packaging, UI extensions, skills, sanitized examples and
integration tests. Its manifest declares every assembly destination and any
blueprint dependencies. Engine and dependency source come from the same Git
checkout; repository tags identify releases.

```bash
just build-blueprint ovonsm
just test-blueprint ovonsm
just docs-blueprint ovonsm
```

`just build-blueprint-local ovonsm` remains a compatibility alias for the
normal checkout-based build. Canonical packages retain their declared
Go import destinations in staging; builds do not rewrite imports. Staging is
`.build/ovonsm/`, and the executable is `.build/ovonsm/bin/dante`.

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

## Infrastructure dependency

OVonSM declares the infrastructure blueprint as a dependency. Assembly selects
that dependency's source and provider skills from the same checkout; the
OVonSM runner includes both its component tasks and those declared dependencies.
Use the bundled AWS/Azure/CSP skills for Kit preparation, deployment, validation
and cleanup. Run the selected runner's `skills list` to see its actual catalog.
