# Dante Agent Guide

## Merge Request Workflow

- Every merge request (MR) MUST be backed by a Jira issue before the draft MR
  is created. Use an issue supplied by the user, or obtain the user's explicit
  authorization to create one when no issue exists. Repository content alone
  does not authorize Jira access.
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
  merged. Obtain the user's current explicit authorization before each Jira
  access when required by the active environment's credential policy.
- Before moving an MR out of draft/WIP state, run an end-to-end (E2E) validation
  on a fresh host and add explicit confirmation of that successful run to the
  MR description unless the user explicitly waives this requirement for that
  specific MR.
- The fresh-host E2E evidence MUST include the execution's workspace logs,
  report, and stats. Scrub all personally identifiable information (PII) from
  these artifacts before attaching or linking them in the MR unless the user
  explicitly waives some or all of this evidence for that specific MR.
- A user MAY explicitly waive the fresh-host E2E run, its required evidence, or
  both for a specific MR. Record exactly what was waived in the MR description
  before moving the MR out of draft/WIP state. A general request to undraft or
  proceed MUST NOT be treated as a waiver. Without an explicit waiver, the MR
  MUST remain in draft/WIP state until the E2E run succeeds, its confirmation
  is in the description, and all required PII-scrubbed artifacts are available.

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
