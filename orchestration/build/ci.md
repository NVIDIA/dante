<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# DANTE build checks

[Dante Build](../../.github/workflows/dante-build.yml) validates selected engine and
blueprint distributions on pull requests to `main` or `dev`, repository tag
pushes, and manual dispatch. `build/affected.py` selects owners and transitive
consumers; shared engine, assembler, or workflow changes validate every distribution.

| Check | What runs |
| --- | --- |
| Ownership | Assembly/provenance tests, source-boundary audit, and workflow mirror checks. |
| Workflow lint | Actionlint and canonical Go formatting. |
| Distribution build | Selected Go binary, frontends, and strict MkDocs build. |
| Distribution regression | Go module verification, vet, tests, frontend lint, selected unit/browser tests, and Staticcheck. |
| Workspace fixtures | Blueprint-owned sanitized workflows execute in dry-run mode; DSX also checks its generated graph and lifecycle fixtures. |
| Images | Every selected distribution builds an OCI archive on native amd64 and arm64 runners. The exported archive is imported and its entrypoint smoke-tested. |
| Quality gate | All selected checks must finish successfully. |

Container jobs prune their dedicated BuildKit cache after OCI export and before
import so the archive and an expanded runtime image fit on the hosted runner.
The exported image and recorded digest remain the smoke-test inputs.

DSX-specific workflows have canonical definitions under
`blueprints/dsx/assets/ci/workflows/`. `build/sync_workflows.py` checks the copies
GitHub requires under `.github/workflows/`; `--write` refreshes them explicitly.
The DSX publication-check workflow additionally exercises Ubuntu 22.04's Python
3.10 host scripts in a separate container after assembly on the main runner.

Reproduce selected checks from `orchestration/`:

```bash
python3 -m unittest discover -s build/tests -v
python3 build/check_boundaries.py
python3 build/sync_workflows.py
just build-blueprint dsx
python3 build/check_distribution.py dsx --browser
python3 build/check_distribution.py dsx --workspaces
```

See [workspace fixtures](../engine/ci/workspaces/README.md) and the
[source-layout guide](../docs/migration/project-structure.md) for ownership and
reproduction details. CI builds development artifacts; it does not create Git
tags, publish releases, or replace artifact-bound live lifecycle qualification.
