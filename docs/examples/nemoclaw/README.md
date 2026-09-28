# NemoClaw workspace

NemoClaw task implementations live in `src/dante/tasks/nemoclaw`; supporting
packages live in `src/dante/pkg/nemoclaw`. The
[task reference](../../pages/docs/Tasks/nemoclaw/deploy-nemoclaw.md) covers
deployment parameters, and the
[workflow overview](../../pages/docs/index.md#nemoclaw-and-local-inference)
links provisioning, providers, validation, evaluation, and teardown.

## Generate a workspace

From the repository root:

```bash
python3 src/dante/tasks/nemoclaw/skills/exercise-nemoclaw-workflows/scripts/generate_workspace.py \
  --profile spark2 --output /tmp/nemoclaw-workspace
```

Set the target hostname, SSH user, and key path in the generated workspace before
running it. Supply credentials at runtime as described by its generated README.
The generator is the source of truth for YAML examples; do not maintain a second
set of workflow templates here.

Generated workspaces use `nemoclaw_repo_ref: "main"` for both NemoClaw and
NemoHermes. Each deploy refreshes the selected ref and runs that checkout's
`install.sh` with `NEMOCLAW_REPO_ROOT` set to the checkout, so the installer
builds that source. The resolved commit is logged and saved as
`NEMOCLAW_SOURCE_REVISION` in the remote `deploy.env` state file. Repeat deploys
reset tracked source and remove untracked source overrides, while preserving
ignored build artifacts until upstream verifies and rebuilds its installed CLI.
DANTE does not unlink the CLI before that verification.

The integration was reviewed against upstream commit
[`26922313bba9`](https://github.com/NVIDIA/NemoClaw/tree/26922313bba96184e65c3663b351683ebae9504d)
(v0.0.129). Its root installer delegates to `scripts/install.sh`, which builds
the source CLI and plugin and manages OpenShell installation. The
[Spark guide](https://github.com/NVIDIA/NemoClaw/blob/26922313bba96184e65c3663b351683ebae9504d/spark-install.md)
requires no separate Spark setup script. DANTE retains the optional legacy
`setup-spark.sh` path for older refs. Non-interactive onboarding, provider/model
selection, and fresh/resume controls remain in use. The DeepAgents streaming
workaround supports both legacy and current provider configuration layouts.

These are source and local validation checks; a live Spark deploy/validate run
is still needed to establish runtime compatibility with this revision. `main`
can advance between deploys; use an explicit release tag when a repeatable
release is required.

The checked-in [Ollama example](dante-ollama-nemoclaw.yaml) uses the placeholder
host `spark-example` and user `operator`. Regenerate it, or check it for drift,
with:

```bash
python3 src/dante/tasks/nemoclaw/skills/exercise-nemoclaw-workflows/scripts/generate_examples.py
python3 src/dante/tasks/nemoclaw/skills/exercise-nemoclaw-workflows/scripts/generate_examples.py --check
```

The generated `dante-ollama-nemoclaw.yaml` provides a single-provider lifecycle:

```bash
src/dante/dante execute --workspace /tmp/nemoclaw-workspace --config dante-ollama-nemoclaw.yaml --workflow deploy-nemoclaw-with-ollama
src/dante/dante execute --workspace /tmp/nemoclaw-workspace --config dante-ollama-nemoclaw.yaml validate-nemoclaw
src/dante/dante execute --workspace /tmp/nemoclaw-workspace --config dante-ollama-nemoclaw.yaml --workflow destroy-nemoclaw-with-ollama
```

Keep `global.block_on_exit: always` and `global.visualizer.enabled: true` in the
workspace YAML. When running in Docker, set `global.visualizer.host: 0.0.0.0` in
that YAML and publish its configured port on host loopback; the Spark2 profile
uses `-p 127.0.0.1:8890:8890`. The workflow stays running for inspection after
completion; stop that runner before starting the next phase on the same port.

Host-local generated workspaces use `standard` execution. Checked-in workspaces
under `ci/workspaces` use `dry-run`. For local dry-run validation, use a separate
YAML copy with `global.exec_mode: dry-run` and
`tofu.iac_directory: <absolute-repository-path>/iac`, keeping the Visualizer and
block-on-exit settings above.
