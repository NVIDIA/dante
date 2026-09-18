# Dante CI workspaces

Each subdirectory here is a self-contained Dante workspace. Three things consume
this directory:

- **Dry-run validation.** The
  [`Dante Validate Workspaces`](../../.github/workflows/dante-validate-workspaces.yml) workflow
  runs [`ci/validate-workspaces.sh`](../validate-workspaces.sh), which loads
  every `dante*.yaml` in a workspace and executes **every** workflow it declares
  in dry-run mode. Adding a directory is enough to get a status check; no
  workflow edit is required. On pull requests to `main`,
  [Dante Build](../README.md) runs these checks after lint, tests, and the
  runtime image build pass.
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

Deploying real hardware is a fourth workflow that deliberately does *not* read
this directory, because nothing committed here is deployable. See
[Deploying a real NICo lab](#deploying-a-real-nico-lab).

The three share [`ci/lib/dante-workspaces.sh`](../lib/dante-workspaces.sh),
which owns the definition of a workspace, the workflow-name parser, and the Go
build. That parser under-reports rather than fails when it is wrong, so it is
kept in exactly one place.

| Workspace | Purpose | Snapshot | `exec_mode` |
| --- | --- | --- | --- |
| [`broker-proxy-validate/`](broker-proxy-validate) | Broker proxy validation | yes | unset (`standard`) |
| [`dsx/`](dsx) | NICo with MicroK8s, covering the full deploy, destroy, and combined DSX task graph | no | `dry-run` |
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
[`generate-nico-microk8s-workspace`](../../src/skills/dsx/generate-nico-microk8s-workspace)
emits when you want a workspace that is a verbatim copy of the generator output,
which is the lowest-drift option for NICo. `dsx/` takes the first approach;
see [Adding a NICo workspace](#adding-a-nico-workspace) for the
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
`pkg/exec` records commands instead of executing them. Nothing contacts a target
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
./ci/run-workspace.sh dsx --workflow deploy-nico-microk8s --teardown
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

### Real deploys live outside this directory

No workspace committed here is deployable, and that is policy rather than
oversight. Hosts are non-routable (`nico-host.invalid`) or loopback, SSH keys are
`REPLACE_WITH_SSH_PUBLIC_KEY` placeholders, and the NemoClaw skill requires
checked-in `ci/workspaces` configs to stay at `dry-run` while real runs happen in
host-local workspaces under `$HOME`. So a workflow here that does reach
`standard` will attempt real work and then fail on a placeholder.

A real NICo deploy therefore uses a different workflow,
[`Dante DSX NICo`](../../.github/workflows/dante-dsx-nico.yml), which does not
read this directory at all. See
[Deploying a real NICo lab](#deploying-a-real-nico-lab).

### Keeping the dropdown current

The workspace field is a `workflow_dispatch` `choice`, which the Actions UI can
only populate from a static list, so adding a workspace means adding a line to
the `options:` block in `dante-run.yml`. `Dante Validate Workspaces` fails if
that list and this directory disagree, so the drift surfaces as a failed check
rather than a workspace you cannot select.

## Deploying a real NICo lab

[`Dante DSX NICo`](../../.github/workflows/dante-dsx-nico.yml) is the one
workflow in this repository that mutates real hardware. It runs
[`ci/run-dsx-nico.sh`](../run-dsx-nico.sh), which generates a workspace from the
canonical templates in [`docs/examples/dsx`](../../docs/examples/dsx) at dispatch
time and executes it. Locally:

```bash
# Rehearse the whole path without touching the target
SSH_USER=me SSH_PASSWORD=... ./ci/run-dsx-nico.sh \
  --target-host spark-1 --remote-user me \
  --repository https://github.com/NVIDIA/infra-controller.git --revision main \
  --exec-mode dry-run

# Deploy, then destroy, for real
SSH_USER=me SSH_PASSWORD=... ./ci/run-dsx-nico.sh \
  --target-host spark-1 --remote-user me \
  --repository https://github.com/NVIDIA/infra-controller.git --revision main
```

Generating rather than committing the workspace buys two things. The committed
fixtures stay `dry-run`, so the policy above is not weakened to get a real
deploy; and the run uses the canonical task graph, which includes the 12-VM
lifecycle (`install-nico-vm-prereqs`, `deploy-nico-vms`) that `dsx/` omits.

The cost is that the graph a deploy runs would not appear in any diff, which
matters because NICo tasks depend on side effects of earlier tasks: the ordering
is the thing under test. So the generated graph is committed as a snapshot under
[`ci/dsx-nico-workspace`](../dsx-nico-workspace), and
[its README](../dsx-nico-workspace/README.md) describes the contract in full.
Briefly:

- `dsx-nico (snapshot)` regenerates the workspace from pinned inputs and requires
  a byte-for-byte match, so an edit to the generator or to `docs/examples/dsx`
  arrives as a reviewable diff of the task graph.
- Every run re-derives its graph and compares it to that snapshot before
  executing, ignoring values but not ordering, so a run cannot deploy a graph
  nobody reviewed.
- `dsx-nico (generated)` dry-runs all three workflows, in both graph shapes, on
  every pull request, so a generator or template change fails there rather than
  at the start of a real deploy.

### Prerequisites

For copy-pasteable Ubuntu 22.04/24.04 installation, SSH-key setup,
virtualization checks, workspace generation, and manual Docker invocation, use
the canonical
[NICo workspace runbook](../../docs/examples/dsx/NICO_MICROK8S_WORKSPACE.md#prepare-a-new-ubuntu-2204-or-2404-target-host).

Three things must be true before a real run. The workflow can validate parts of
them, but it cannot provision the runner-to-target network path or add missing
hardware virtualization:

- **The runner must reach the Spark over SSH.** Dante runs on the runner and
  drives the target remotely, so this is the binding constraint rather than a
  detail. GitHub-hosted runners are on the public internet and the shared
  `linux-amd64-cpu4` fleet is in NVIDIA's AWS account, so neither reaches a lab
  host without network plumbing; expect to need a self-hosted runner on the lab
  network. `runner` is a required input with no default, because a label that
  cannot serve the job [queues indefinitely rather than
  failing](#finding-a-valid-label).
- **`SSH_USER` and `SSH_PASSWORD` repository secrets must exist.** The canonical
  templates leave `ssh.user` and `ssh.password` empty in YAML and take both from
  the environment. Without `SSH_USER`, Dante falls back to the `ssh.user` default
  `horde`, so the script refuses to start when either is empty. This repository
  has no secrets configured yet, which is the remaining gap before a first real
  run. `NICO_SUDO_PASSWORD`, `NICO_VM_SUDO_PASSWORD`,
  `NICO_LIFECYCLE_CLIENT_SECRET`, `REGISTRY_PULL_USERNAME`, and
  `REGISTRY_PULL_SECRET` are optional; the sudo passwords fall back to
  `ssh.password`.
- **The Spark must be dedicated, roomy, and online.** One Dante-owned MicroK8s
  cluster per host (the canonical runbook forbids two workspaces against one
  target, which is why `concurrency` is keyed to `target_host`), at least 150 GB
  free for `validate-nico-build-host`, and outbound access to GitHub, Docker Hub,
  and nvcr.io for the build that runs there.

### Timeouts

`build-nico-images` alone allows eight hours (`timeout_seconds: 28800`), and a
GitHub-hosted runner terminates any job at six. That is a second, independent
reason a real run needs a self-hosted runner. The `timeout_minutes` input
defaults to 600.

### Teardown and artifacts

`destroy_on_failure` runs `destroy-nico-microk8s` when a deploy fails or is
cancelled. It reuses the workspace the deploy generated rather than regenerating
it, which matters because regenerating would re-resolve `--revision` through
`git ls-remote`; if the branch moved during a long deploy, the destroy would
target different image tags than the ones deployed and leave the old images
behind. Every `destroy-nico-*` task is `run_when: always`, so teardown still
makes progress after a deploy that failed partway through.

`reports/` is uploaded as a job artifact **except** `reports/*/kubeconfig/`,
which `export-nico-kubeconfig` fills with MicroK8s admin credentials.

### No GPU is involved

Worth stating plainly, because the target is a DGX: nothing here needs a GPU. No
DSX task references CUDA or `nvidia-smi`, and `validate-nico-build-host` checks
only Linux, `git`/`make`/`docker`, and free disk. Machine-a-Tron *simulates*
managed hosts and the VM fleet is QEMU, so the whole stack is control plane. The
shared GPU runner groups (`nv-gpu-amd64-h100-1gpu`, `nv-gpu-amd64-a100-1gpu`)
therefore buy nothing over `nv-cpu-general` for this workflow: the runner only
has to be a Go toolchain plus an SSH client, which `linux-amd64-cpu4` already is.

### Trying it without a Spark

`self_target` makes the runner its own target over loopback SSH. It exists so the
deploy and destroy can be exercised for real before any Spark is reachable, and
it is an experiment rather than a substitute:

```bash
DANTE_SSH_SSHKEYPATH=~/.ssh/id_ed25519 ./ci/run-dsx-nico.sh --self-target \
  --repository https://github.com/NVIDIA/infra-controller.git --revision main
```

Two concessions make it fit on a shared runner, and both weaken the result:

- **No VM lifecycle.** `install-nico-vm-prereqs` and `deploy-nico-vms` need
  `/dev/kvm`, `modprobe vhost_vsock`, and QEMU binfmt handlers on the target.
  `nv-cpu-general` is non-metal EC2 (`m7i`/`m7g`), which exposes no hardware
  virtualization, and the NVKS GPU runners are themselves KVM guests, so they
  would need nested virt. All four VM tasks are removed, definitions included.
- **A lower disk floor.** The canonical `minimum_disk_gb: 150` can never be met
  on a runner whose whole disk is 150 GB, so `--disk-floor-gb` replaces it,
  defaulting to 50. When the floor is still too high the task reports the actual
  free space, so the first failure tells you the real number.

Both are applied by the generator, through `--no-vm-lifecycle` and
`--minimum-disk-gb`, rather than patched into the generated files afterwards. That
is what keeps the reduced graph reviewable: the generator asserts the canonical
ordering before removing anything and the reduced ordering afterwards, and the
result is committed at
[`ci/dsx-nico-workspace/no-vm-lifecycle`](../dsx-nico-workspace/no-vm-lifecycle).
`diff -r` against `canonical/` in that directory shows exactly what is given up.

It also inverts the architecture. A Spark is Arm64 and Machine-a-Tron is
`linux/amd64`, so an amd64 self-target run never performs the cross-build the
real target has to. **A pass shows the NICo control plane deploys and tears down;
it says nothing about Arm64.** `linux-amd64-cpu16` (16 vCPU, 64 GB) is a more
realistic label than `cpu4` for this, since the runner is now also building
images and hosting MicroK8s.

## Runner selection

The runner depends on the triggering event, and that split is imposed rather than
chosen:

| Event | Runner | Why |
| --- | --- | --- |
| `push`, `workflow_dispatch` | `linux-amd64-cpu4` | Shared NVIDIA fleet, `nv-cpu-general` group |
| `pull_request` (through Dante Build) | `ubuntu-24.04` | Shared fleet rejects `pull_request` jobs |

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
deployment target. The DSX workspace targets an Arm64 host, and its
Machine-a-Tron image is `linux/amd64`; neither is exercised by a dry-run.

## Adding a NICo workspace

Generate it from the canonical templates rather than writing it by hand:

```bash
python3 src/skills/dsx/generate-nico-microk8s-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --workspace-name <name> \
  --output ci/workspaces/<name> \
  --target-host <host> \
  --remote-user <user> \
  --repository <infra-controller-repo> \
  --revision <branch-or-commit>
```

The generator emits the three canonical workflow YAML files
(`dante-deploy-nico-microk8s.yaml`,
`dante-destroy-nico-microk8s.yaml`, `dante-nico-microk8s.yaml`) and
a README. All three are picked up and validated as-is, so committing the
generator output unmodified is the lowest-drift option and keeps the workspace
compliant with the skill's file layout.

`dsx/` instead uses a single `dante.yaml` that merges the generated deploy,
destroy, and combined workflows and swaps in non-routable CI values. That reads
more clearly as a CI fixture, at the cost of being a hand-merged copy that can
drift from `docs/examples/dsx/` as those templates evolve. Note that the skill
tells you not to create a `dante.yaml`; that rule is about keeping an
operator-managed NICo workspace unambiguous about which config is authoritative,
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
