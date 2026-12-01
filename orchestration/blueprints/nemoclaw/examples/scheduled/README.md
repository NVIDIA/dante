# NemoClaw scheduled workflow fixtures

These sanitized examples use `global.exec_mode: dry-run`. The assembler combines
`blueprints/nemoclaw/workflows/scheduled/` with this directory at
`ci/workspaces/nemoclaw_scheduled/` in the selected distribution. `credentials.sh`
provides synthetic inputs for those checks.

Generate a host-local workspace in standard mode through the blueprint skill:

```bash
python3 blueprints/nemoclaw/skills/exercise-nemoclaw-workflows/scripts/generate_workspace.py \
  --profile csp --output /tmp/nemoclaw-workspace
```

The generated README contains the selected runtime configuration, container
build/load commands, credentials setup and deployment workflow commands. Use
`--profile arm64-host-1` or `--profile arm64-host-2` when that host is explicitly selected.

Build and validate the checked-in fixtures from the repository root:

```bash
just build-blueprint nemoclaw
python3 build/check_distribution.py nemoclaw --workspaces
```
