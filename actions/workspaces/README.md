# GitHub Actions Dante Workspaces

Each subdirectory here is a self-contained Dante workspace that the
[`Dante Workspaces`](../../.github/workflows/dante-workspaces.yml) workflow
validates on every pull request. Adding a directory is enough to get a status
check; no workflow edit is required.

| Workspace | Purpose |
| --- | --- |
| [`dsx/`](dsx) | NICo on DGX Spark with MicroK8s, covering the full deploy, destroy, and combined DSX task graph |

## Directory contract

A workspace directory must contain at least one `dante*.yaml`. Every matching
file is treated as an entrypoint and validated, so both naming conventions work:

```text
actions/workspaces/<name>/
  dante.yaml          # the repository-wide default, and Dante's own --config default
  dante-*.yaml        # or the canonical NICo filenames, or per-variant configs
  README.md           # optional
  credentials.sh      # optional: sourced placeholder credentials
```

Use `dante.yaml` when one config covers the workspace. Use the canonical
filenames that
[`generate-nico-microk8s-spark-workspace`](../../src/skills/dsx/generate-nico-microk8s-spark-workspace)
emits when you want a workspace that is a verbatim copy of the generator output,
which is the lowest-drift option for NICo Spark. `dsx/` takes the first approach;
see [Adding a NICo Spark workspace](#adding-a-nico-spark-workspace) for the
tradeoff.

Because every `dante*.yaml` is an entrypoint, do not commit partial or fragment
YAML under that name. There is no include or inheritance mechanism in the config
loader, so each file must stand alone.

`.gitignore` in this directory whitelists exactly the files above. Everything a
run produces (`reports/`, `.dante/`, `iac/`, `.env`, kubeconfigs) is ignored, so
runtime artifacts and secrets cannot be committed by accident.

The action discovers workflows by reading the top-level `workflows:` block, so
each workflow name must sit on its own line indented by exactly two spaces. That
is how the canonical Dante configs are already formatted.

## What validation actually proves

For every workflow of every config in every workspace, the action runs:

```bash
dante execute --workspace actions/workspaces/<name> --config <config> --workflow <workflow>
```

with `global.exec_mode` forced to `dry-run`. This confirms that the config
parses, that every task name resolves to a registered task, and that each task's
configuration and result plumbing runs end to end. Dante exits non-zero on an
unknown task or a missing workflow, so drift between a workspace and the Go task
registry fails the check.

It does **not** prove anything about real infrastructure. In dry-run,
`pkg/ssh.ConnectWithFallback` returns a nil client without dialing and
`pkg/exec` records commands instead of executing them. Nothing contacts a Spark
host, a registry, Kubernetes, or Helm.

## Running it locally

```bash
# Every workspace
./actions/validate-workspaces.sh

# One workspace
./actions/validate-workspaces.sh actions/workspaces/dsx

# Reuse a binary you already built
DANTE_BIN=/path/to/dante ./actions/validate-workspaces.sh
```

The script scrubs the environment with `env -i` before invoking Dante. Ambient
`SSH_USER`, `SSH_PASSWORD`, and other `envalias` variables would otherwise be
merged into the resolved config and make results depend on who ran it.

## Runner selection

Jobs default to `ubuntu-latest`, a GitHub-hosted runner. Override it with the
`runner` input on **Run workflow**, or pass `runner` when calling the workflow
from another workflow. `linux-amd64` is the label for NVIDIA's shared
self-hosted pool; confirm the current label at
<https://docs.gha-runners.nvidia.com> first, because the nv-gha-runners fleet
often uses labels more specific than a bare architecture.

The default is GitHub-hosted on purpose. A `pull_request` trigger builds and then
runs PR-authored code, which does not belong on persistent shared
infrastructure, and this check needs no special hardware: it is a Go build plus
dry-runs that finish in milliseconds. The sibling `NVIDIA/NemoClaw` repository
makes the same split, keeping lightweight checks on GitHub-hosted runners and
gating self-hosted jobs behind copy-pr-bot pushes to `pull-request/<number>`
branches. If you ever need this validation on the shared pool for more than a
one-off dispatch, follow that pattern rather than pointing the `pull_request`
trigger at a self-hosted label.

Note that the runner architecture describes the machine running Dante, not the
deployment target. The DSX workspace targets an Arm64 DGX Spark, and its
Machine-a-Tron image is `linux/amd64`; neither is exercised by a dry-run.

## Adding a NICo Spark workspace

Generate it from the canonical templates rather than writing it by hand:

```bash
python3 src/skills/dsx/generate-nico-microk8s-spark-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --workspace-name <name> \
  --output actions/workspaces/<name> \
  --spark-host <host> \
  --remote-user <user> \
  --repository <infra-controller-repo> \
  --revision <branch-or-commit>
```

The generator emits the three canonical workflow YAML files
(`dante-deploy-nico-microk8s-spark.yaml`,
`dante-destroy-nico-microk8s-spark.yaml`, `dante-nico-microk8s-spark.yaml`) and
a README. All three are picked up and validated as-is, so committing the
generator output unmodified is the lowest-drift option and keeps the workspace
compliant with the skill's file layout.

`dsx/` instead uses a single `dante.yaml` that merges the generated deploy,
destroy, and combined workflows and swaps in non-routable CI values. That reads
more clearly as a CI fixture, at the cost of being a hand-merged copy that can
drift from `docs/examples/dsx/` as those templates evolve. Note that the skill
tells you not to create a `dante.yaml`; that rule is about keeping an
operator-managed Spark workspace unambiguous about which config is authoritative,
and `dsx/` contains only one config, so there is nothing to disambiguate. Prefer
the generator's filenames for any workspace an operator might also run by hand.

Two invariants are easy to get wrong:

- **Keep `global.block_on_exit: always`.** `AGENTS.md` requires it, and
  `dsx/dante.yaml` complies. Because the Visualizer is enabled, that value makes
  `core.Run` park on `select {}` forever, so `validate-workspaces.sh` exports
  `DANTE_GLOBAL_BLOCKONEXIT=never` for the CI run. Do not change the committed
  value to stop a local run from hanging; export the override instead.
- **Keep CI values non-routable.** `dsx/dante.yaml` uses the RFC 2606 reserved
  `.invalid` TLD for its host and an all-zero synthetic image tag, so the
  workspace cannot touch real hardware even if `exec_mode` were changed.

## Relationship to `ci/workspaces`

`ci/workspaces` holds Dante's snapshot-test workspaces. Those commit a
`dante-actions.jsonl` dry-run action log and are checked with
`just dante-check-snapshots`, which fails when the recorded action stream
changes.

The workspaces here are validated by resolution and execution rather than by
snapshot diff. The DSX configs set `global.dry_run_action_log_enabled: false`
because the run report already contains the engine log, so there is no action log
to diff. A workspace added here that leaves the action log enabled can commit a
`dante-actions.jsonl`; the `.gitignore` allows it.

The two directories also differ in how many configs they exercise.
`dante-regenerate-snapshot` runs a single `dante.yaml` per workspace, whereas the
action here validates every `dante*.yaml` and every workflow each one declares.
