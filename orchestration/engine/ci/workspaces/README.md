# DANTE workspace fixtures

Sanitized workflow fixtures belong to their blueprint. Workflow definitions live
under `blueprints/<name>/workflows/`; profiles and other inputs live under that
blueprint's `examples/` or `assets/ci/`. Manifests explicitly mount selected
fixtures into the distribution's `ci/workspaces/` directory.

| Purpose | Behavior |
| --- | --- |
| Dry-run validation | `build/check_distribution.py <name> --workspaces` executes the selected staged fixtures through the engine's shared `ci/validate-workspaces.sh`. |
| Action snapshots | DSX's blueprint-owned scripts compare the generated workspace/task graph with its committed expectations. |
| Manual fixture execution | The staged shared `ci/run-workspace.sh` operates on an explicitly selected staged workspace and workflow. |
| Live operations | Generate a private workspace outside the checkout with the appropriate blueprint skill, retaining its target identity, pinned inputs and resume checkpoint. |

```bash
just build-blueprint dsx
python3 build/check_distribution.py dsx --workspaces
```

Checked-in fixtures keep their intentional dry-run settings. A generated live
workspace has its own execution mode; do not normalize one to match the other.
Never add credentials, deployment reports, private checkpoints, Terraform state,
or local operational workspaces to a blueprint's sanitized fixtures.

The reusable validation/dispatch scripts and fixture ignore policy are owned by
`engine/ci/`. Component examples and workflow definitions are blueprint-owned.
