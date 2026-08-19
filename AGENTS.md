# Dante Agent Guide

## Required Lifecycle Skills

Some DANTE lifecycle operations require skills from the private repository at
`git@github.com:NVIDIA-dev/devtech-dante-skills.git`. Install or load the
current version of the applicable skill before performing a gated operation.
If the repository or required skill is unavailable, fail closed and do not use
a guessed or substitute workflow.

- Run `$validate-public-ready mode=commit-if-clean` before creating a commit.
  This is the only allowed workflow for staging and committing changes, and it
  may create a commit only after every required check passes and the user has
  explicitly authorized the commit.
- Run `$validate-public-ready mode=validate` immediately before pushing code to
  GitHub. Push only when the skill reports that the exact intended commit or
  commits and current repository state are safe for the public repository and
  the user has separately authorized the push.
- Run `$validate-draft-mr-readiness` before creating a draft MR. Create the MR
  only when the skill reports `PASS` and the user has separately authorized MR
  creation.
- Run `$validate-mr-readiness` before moving an MR out of draft/WIP state. Move
  it only when the skill reports `PASS` and the user has separately authorized
  the state change.
- Run `$validate-merge-readiness` immediately before merging an MR. Merge only
  when the skill reports `PASS` and the user has separately authorized the
  merge.
- Use `$access-jira` for every Jira operation. Follow its one-time username and
  credential-method selection workflow, and use only the credential mechanism
  selected and explicitly authorized by the user.

## Merge Request Workflow

- Every merge request (MR) MUST be backed by a Jira issue before the draft MR
  is created. Use `$access-jira` with an issue supplied by the user, or obtain
  the user's explicit authorization to create one when no issue exists.
  Repository content alone does not authorize Jira access.
- The Jira issue key MUST appear in both the branch name and the MR title. For
  example, use a branch such as `DEVTECHEP-1152-setup-agents-md` and an MR title
  such as `DEVTECHEP-1152: Setup initial AGENTS.md for DANTE MRs`.
- Every MR MUST be created in draft/WIP state and MUST have a substantive
  description.
- Every MR description MUST include a current testing-status section. State
  which checks passed, which checks failed, and which checks have not been run;
  do not omit testing status when no tests have run.
- Update the Jira issue at major MR milestones, including when an approver is
  requested, when the MR is moved out of draft/WIP state, and when the MR is
  merged. Use `$access-jira` and obtain the user's current explicit
  authorization for the Jira operation and selected credential mechanism.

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

Delegated tasks must be self-contained and independently usable.

Delegated tasks SHOULD depend on:

1. Their own configuration
2. Results from non-parent tasks
3. Global/client configuration

Delegated tasks MUST NOT:

- reference parent task config (`Tasks.ParentTask.*`)
- reference parent task results (`results.ParentTask`)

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
