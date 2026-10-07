# Dante Agent Guide

## Development-only EC2 Test Environment

The shared EC2 test-environment tooling is intended for `dev`, not `main`:

- `iac/one_shots/aws/dsx-test-hosts/`
- `src/skills/dsx/manage-ec2-test-environment/`
- `docs/pages/docs/Using Dante/ec2-test-environment.md`
- `.github/workflows/dante-ec2-environment.yml`
- Links, validation jobs, and other integration changes specific to these files.

When preparing or reviewing a `dev` to `main` merge, identify and exclude this
environment and its integration changes. Do not carry them into `main` unless
the user explicitly changes this development-only scope. Do not drop unrelated
DSX or RMS changes while excluding the environment. Include this section itself
in that exclusion review so the merge instructions do not become stale.

## Required Lifecycle Skills

The private repository `git@github.com:NVIDIA-dev/devtech-dante-skills.git` is
the source of truth for DANTE lifecycle policy. Install or load its current
skills and follow the applicable workflow completely:

| Operation | Required skill |
| --- | --- |
| Create a commit | `$validate-public-ready mode=commit-if-clean` |
| Push to GitHub | `$validate-public-ready mode=validate` |
| Open a draft MR | `$validate-draft-mr-readiness` |
| Move an MR out of draft/WIP | `$validate-mr-readiness` |
| Merge an MR | `$validate-merge-readiness` |
| Access Jira | `$access-jira` |

For a gated operation, require a current `PASS` for the exact repository state.
If a required skill or dependency is unavailable, fail closed. Skill invocation
and validation do not authorize Git, GitHub, Jira, credential, or other
mutations; obtain the user's explicit authorization separately.

## Known License Classifications

When reviewing license or compliance scanner output, preserve the raw findings
and apply these repository-specific classifications before determining the
final verdict:

- Existing `MIT` SPDX identifiers under `src/kit-apps/` are intentional for
  those Kit component files. Do not treat the identifier alone as a mismatch
  with DANTE's top-level Apache-2.0 license, and do not rewrite it to
  `Apache-2.0`. Continue to report unrelated findings in that subtree.
- `LicenseRef-NVIDIA-Branding` is the intentional license for NVIDIA branding
  assets. Its definition is `LICENSES/LicenseRef-NVIDIA-Branding.txt`, and
  matching `.license` sidecars must not be relabeled as `Apache-2.0` or counted
  as license-mismatch findings.
- These classifications guide review of scanner results; they do not authorize
  suppressing raw tool output or ignoring new findings outside these exact
  cases.

## Consume Published NGC Bundles

When a user asks to use images, charts, or artifacts from an NGC bundle tag
(for example, `bundle-1.0.3`), follow the repository-shared
[`use-ngc-bundle`](src/skills/dsx/use-ngc-bundle/SKILL.md) skill. Preserve the
requested tag exactly and resolve the completed bundle manifest before
configuring a workspace. Use its exact references and compatible source inputs;
do not guess component tags from suffixes or substring matches.

## Workflow Runtime Defaults

- Stable runtime behavior MUST be configured in the workspace YAML rather than
  repeated as environment overrides in each command.
- Workflow configs MUST set `global.block_on_exit: always` and enable the
  Visualizer with `global.visualizer.enabled: true`.
- Normal Docker and host command examples MUST NOT set
  `DANTE_GLOBAL_BLOCKONEXIT` when the selected config defines
  `global.block_on_exit`.
- Workflow containers MUST publish the Visualizer port configured in YAML. When
  Docker port publication is used, configure the Visualizer to bind to
  `0.0.0.0` inside the container and publish the port on `127.0.0.1` on the
  host.

Example:
```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
```

## Dry-Run Workflow Configuration

When running workflows locally in `dry-run` mode, configure all of the
following in a validation copy of the selected workspace YAML:

- `global.block_on_exit: always` (MUST)
- `global.visualizer.enabled: true` (MUST)
- `global.exec_mode: dry-run` (MUST)
- `tofu.iac_directory: <repo_root>/iac` (MUST)

Example:
```yaml
global:
  exec_mode: dry-run
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
tofu:
  iac_directory: /absolute/path/to/dante/iac
```

## Build, Format, Vet, and Test

- Build Dante with `just dante-build` before validating non-trivial changes (SHOULD).
- After editing Go code, run `just dante-fmt` (MUST).
- After larger refactors, run all of the following (MUST):
  - `just dante-build`
  - `just dante-vet`
  - all relevant tests

## Go Conventions (`src/dante/**/*.go`)

- In `Config` structs, field documentation SHOULD use `helptext:"..."` struct tags instead of per-field comments.
- Type-level comments MAY be used above type declarations when helpful.
- Intentional panics MUST NOT be replaced with silent returns or log-only warnings.

Example:
```go
type Config struct {
    Name string `yaml:"name" default:"example" helptext:"The name of the resource"`
}
```

## `pkg` Client Usage

- Task code MUST NOT call third-party CLIs/tools directly.
- Task code MUST use internal `pkg` clients rather than shelling out to external tools.
- New or updated `pkg` clients MUST implement explicit dry-run support.
- Task dry-run behavior MUST flow through `pkg` clients, not custom per-task bypass logic.

## Config Bool/Pointer Conventions (`**/types/*.go`)

- In config structs, booleans MUST be `*bool` (not `bool`) to represent true/false/unset.
- Every config `*bool` field MUST include a `default:"..."` tag.
- Task-type pointers are treated as non-nil by convention; code MAY assume pointer fields are initialized before use.

Example:
```go
type Config struct {
    Enabled *bool `yaml:"enabled,omitempty" default:"true" helptext:"Enable feature"`
}
```

## Task Delegation Rule (`src/dante/**/*.go`)

This rule covers delegation from one registered `tasks.Task` to another
registered `tasks.Task` (for example, a task calling another task's
`InitTask`). Delegated tasks must be self-contained and independently usable.

Delegated tasks SHOULD depend on:

1. Their own configuration
2. Results from non-parent tasks
3. Global/client configuration

Delegated tasks MUST NOT:

- reference parent task config (`Tasks.ParentTask.*`)
- reference parent task results (`results.ParentTask`)

## Stage Function Rule (`src/dante/tasks/deploy_nico/stages/**`, `src/dante/tasks/destroy_nico/stages/**`)

Stage functions are not registered tasks; the `deploy-nico` and `destroy-nico`
orchestrators call them in dependency order.

- Stage functions MUST depend only on their own `Config`, the `stages.Results`
  accumulator passed by the orchestrator, and global/client configuration.
- Stage functions MUST NOT reach into sibling stage `Config` directly (for
  example through `WorkflowConfig.Tasks`). When a stage needs another stage's
  configuration, the orchestrator passes it in explicitly.
- Each stage MUST record its result only on its own `stages.Results` field and
  read earlier stages' output from the accumulator.

## Documentation Standards (`docs/pages/**/*.md`)

- Task documentation SHOULD follow an Ansible-module style.
- Documentation MUST include working examples and all parameters.
- Parameter documentation MUST use tables.
- New docs SHOULD follow existing documentation structure and style.
- Markdown lists MUST be preceded by a blank line so they render correctly.
- `.just` files SHOULD be used as a source for command examples when appropriate.

## Documentation/Code Synchronization

- Each task in `src/dante/tasks/` SHOULD have corresponding docs in `docs/pages/Tasks`.
- Each client in `src/dante/clients/` SHOULD have corresponding docs in `docs/pages/Clients`.
- Docs MUST stay aligned with behavior and API changes in code.
