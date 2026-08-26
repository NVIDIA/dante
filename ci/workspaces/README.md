# Dante CI workspaces

Each subdirectory here is a self-contained Dante workspace. Three things consume
this directory:

- **Dry-run validation.** The
  [`Dante Validate Workspaces`](../../.github/workflows/dante-validate-workspaces.yml) workflow
  runs [`ci/validate-workspaces.sh`](../validate-workspaces.sh), which loads
  every `dante*.yaml` in a workspace and executes **every** workflow it declares
  in dry-run mode. Adding a directory is enough to get a status check; no
  workflow edit is required.
- **Snapshot diffing.** `just dante-check-snapshots` runs a single workflow per
  workspace and diffs the resulting `dante-actions.jsonl` against the committed
  copy, so a change in *planned actions* fails the check.
- **Actual execution.** The
  [`Dante Run`](../../.github/workflows/dante-run.yml) workflow runs
  [`ci/run-workspace.sh`](../run-workspace.sh) for one workspace and one workflow
  chosen at dispatch, honouring whatever `global.exec_mode` the YAML declares.
  See [Running a workspace for real](#running-a-workspace-for-real).

The first two are checks and are complementary: snapshots catch behavioural drift
in one workflow, dry-run validation catches configs and workflows that no
snapshot covers. The third is not a check but a tool, and is manual-dispatch
only.

The three share [`ci/lib/dante-workspaces.sh`](../lib/dante-workspaces.sh),
which owns the definition of a workspace, the workflow-name parser, and the Go
build. That parser under-reports rather than fails when it is wrong, so it is
kept in exactly one place.

| Workspace | Purpose | Snapshot | `exec_mode` |
| --- | --- | --- | --- |
| [`broker-proxy-validate/`](broker-proxy-validate) | Broker proxy validation | yes | unset (`standard`) |
| [`dsx/`](dsx) | NICo on DGX Spark with MicroK8s, covering the full deploy, destroy, and combined DSX task graph | no | `dry-run` |
| [`ec2-oneshot/`](ec2-oneshot) | One-shot EC2 provisioning | yes | unset (`standard`) |
| [`isaac-sim-6-slim-kit/`](isaac-sim-6-slim-kit) | Isaac Sim 6 slim kit deployment | yes | unset (`standard`) |
| [`nemoclaw_scheduled/`](nemoclaw_scheduled) | NemoClaw and NemoHermes across 21 inference-provider variants | yes | `dry-run` |

## Directory contract

A workspace directory must contain at least one `dante*.yaml`. Every matching
file is treated as an entrypoint and validated, so both naming conventions work:

```text
ci/workspaces/<name>/
  dante.yaml            # the repository-wide default, and Dante's own --config default
  dante-*.yaml          # or the canonical NICo filenames, or per-variant configs
  README.md             # optional
  credentials.sh        # optional, see below
  dante-actions.jsonl   # optional, only if the workspace is snapshot-tested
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
run produces (`reports/`, `.dante/`, `iac/`, `.env`, kubeconfigs, synthetic
credential files) is ignored, so runtime artifacts and secrets cannot be
committed by accident.

### `credentials.sh`

A workspace that needs credentials to resolve provides a `credentials.sh`, which
both checks source before running Dante. In dry-run these scripts write synthetic
secrets and a mock OpenTofu state into the workspace rather than reading anything
real, which is what lets a credential-dependent workspace such as
`nemoclaw_scheduled` validate on a runner with no cloud access. The validation
script removes those generated files afterwards, leaving a real
`terraform.tfstate` alone if one is present.

### Workflow discovery

Workflow names are read from the top-level `workflows:` block, so each name must
sit at exactly two spaces of indentation. Both value spellings are recognised:

```yaml
workflows:
  deploy-inline: task-one, task-two, task-three
  deploy-block:
    - name: task-one
    - name: task-two
```

## What validation actually proves

For every workflow of every config in every workspace, the action runs:

```bash
dante execute --workspace ci/workspaces/<name> --config <config> --workflow <workflow>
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
./ci/validate-workspaces.sh

# One workspace
./ci/validate-workspaces.sh ci/workspaces/dsx

# Reuse a binary you already built
DANTE_BIN=/path/to/dante ./ci/validate-workspaces.sh
```

The script scrubs the environment with `env -i` before invoking Dante. Ambient
`SSH_USER`, `SSH_PASSWORD`, and other `envalias` variables would otherwise be
merged into the resolved config and make results depend on who ran it.

It also exports `DANTE_GLOBAL_DRYRUNACTIONLOGENABLED=false`. That override is
load-bearing rather than cosmetic: `tasks.Global.ExecutionFile` is
`envconfig:"-"`, so the `dante-actions.jsonl` path cannot be redirected out of
the workspace, and without the override a validation run rewrites the committed
snapshot of every workspace that owns one and silently moves the baseline
`just dante-check-snapshots` diffs against.

## Running a workspace for real

[`Dante Run`](../../.github/workflows/dante-run.yml) executes one workflow of one
workspace. It appears under **Actions → Dante Run → Run workflow** with fields
for the workspace (a dropdown), the workflow name, the config filename, the
runner label, and a job timeout. Locally the same thing is:

```bash
./ci/run-workspace.sh dsx --workflow serve-nico-openapi
./ci/run-workspace.sh dsx --workflow deploy-nico-microk8s-spark --teardown
```

**The workspace YAML decides whether anything real happens.**
`ci/run-workspace.sh` deliberately does not set `DANTE_GLOBAL_EXECUTIONMODE`, so
the `exec_mode` column in the table above tells you what a run will do. `dsx` and
`nemoclaw_scheduled` pin `dry-run` and stay rehearsals; the other three leave
`exec_mode` unset, take the `standard` default from `tasks.GlobalConfig`, and
really execute. The script prints the mode it resolved before it starts.

It differs from the validation path in three further ways, all deliberate:

- **No environment scrub.** Validation uses `env -i` for determinism; a real run
  needs the ambient `NGC_API_KEY`, `SSH_USER`, and AWS variables, so they are
  passed through. `Dante Run` wires them from repository secrets of the same
  names.
- **No artifact cleanup.** `reports/` is the record of the run and is uploaded as
  a job artifact, and `terraform.tfstate` must survive because a later destroy
  needs it.
- **Teardown on failure.** When a run fails or is cancelled, the workflow runs
  the matching destroy workflow, derived by rewriting a leading `deploy` to
  `destroy` and skipped when no such workflow is declared. This is a step in the
  same job rather than a dependent job, because destroying cloud resources needs
  the OpenTofu state the deploy just wrote into the workspace and these runners
  are ephemeral. Treat it as best-effort: a hard runner failure defeats any
  in-job cleanup.

### What is not ready yet

No workspace committed here is currently deployable, and that is policy rather
than oversight. Hosts are non-routable (`nico-spark.invalid`) or loopback, SSH
keys are `REPLACE_WITH_SSH_PUBLIC_KEY` placeholders, and the NemoClaw skill
requires checked-in `ci/workspaces` configs to stay at `dry-run` while real runs
happen in host-local workspaces under `$HOME`. The repository also has no secrets
configured. So the workflows that do reach `standard` will attempt real work and
then fail on a placeholder. `Dante Run` is the mechanism; a deployable workspace
and its secrets are still to come.

### Keeping the dropdown current

The workspace field is a `workflow_dispatch` `choice`, which the Actions UI can
only populate from a static list, so adding a workspace means adding a line to
the `options:` block in `dante-run.yml`. `Dante Validate Workspaces` fails if
that list and this directory disagree, so the drift surfaces as a failed check
rather than a workspace you cannot select.

## Runner selection

The runner depends on the triggering event, and that split is imposed rather than
chosen:

| Event | Runner | Why |
| --- | --- | --- |
| `push`, `workflow_dispatch` | `linux-amd64-cpu4` | Shared NVIDIA fleet, `nv-cpu-general` group |
| `pull_request` | `ubuntu-latest` | Shared fleet rejects `pull_request` jobs |

Override either with the `runner` input on **Run workflow**, or pass `runner`
when calling the workflow from another workflow.

`linux-amd64-cpu4` is an `m7i.xlarge`. It is the smallest CPU runner and ample
for this check, which is a Go build plus dry-runs; size up only if the matrix
starts contending.

### Why `pull_request` cannot use the shared fleet

A job-started hook on the shared runners rejects PR-triggered jobs during runner
setup, before any step executes:

```text
Workflows triggered by "pull_request" events are not allowed to run on
self-hosted runners.
```

See <https://docs.gha-runners.nvidia.com/pull-request-testing/>. The documented
way to get shared-fleet coverage of PR code is
[copy-pr-bot](https://docs.gha-runners.nvidia.com/pull-request-testing/), which
mirrors approved pull requests to `pull-request/<number>` branches that arrive as
ordinary `push` events. `NVIDIA/NemoClaw` onboards it with a
`.github/copy-pr-bot.yaml`; this repository has none, so PR validation stays
GitHub-hosted until it does.

### Finding a valid label

There is no bare `linux-amd64` label. Every label in the fleet carries a size
suffix, so the CPU options are `linux-amd64-cpu4`, `-cpu8`, `-cpu16`, `-cpu32`,
their `m` memory-optimised variants in `nv-cpu-memory`, and the `linux-arm64-*`
equivalents. The authoritative list is
[`docs/runner-groups.md`](https://github.com/nv-gha-runners/enterprise-runner-configuration/blob/main/docs/runner-groups.md)
in `nv-gha-runners/enterprise-runner-configuration`.

Requesting a label that does not exist leaves jobs **queued indefinitely rather
than failing**, so a typo looks like a stuck runner rather than a bad workflow.
If a job sits in `queued` with no runner assigned, suspect the label first.

Be aware of the tradeoff this default carries. The `pull_request` trigger builds
and then runs PR-authored code, which on a persistent shared runner is a
meaningful supply-chain surface, and this check needs no special hardware: it is
a Go build plus dry-runs that finish in seconds. The sibling `NVIDIA/NemoClaw`
repository keeps lightweight checks on GitHub-hosted runners and gates
self-hosted jobs behind copy-pr-bot pushes to `pull-request/<number>` branches.
This repository is INTERNAL, so contributors are enterprise members and the
exposure is bounded; adopt NemoClaw's split if it ever accepts pull requests from
untrusted forks.

Note that the runner architecture describes the machine running Dante, not the
deployment target. The DSX workspace targets an Arm64 DGX Spark, and its
Machine-a-Tron image is `linux/amd64`; neither is exercised by a dry-run.

## Adding a NICo Spark workspace

Generate it from the canonical templates rather than writing it by hand:

```bash
python3 src/skills/dsx/generate-nico-microk8s-spark-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --workspace-name <name> \
  --output ci/workspaces/<name> \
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
