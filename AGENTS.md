# DSX OS Sim Agent Guide

DSX OS Sim implementation and build commands live under `orchestration/`. Run Just
commands from that directory; shared repository documentation and legal files
remain at the repository root.

## EC2 Test Environment

Use the repository-shared
[`manage-ec2-test-environment`](orchestration/blueprints/dsx/skills/manage-ec2-test-environment/SKILL.md)
skill to provision and manage EC2 hosts for DSX OS Sim NICo/DPF tests. Its Terraform
module and lifecycle helper live in `orchestration/blueprints/dsx/assets/iac/one_shots/aws/dsx-test-hosts/`; the
[environment guide](orchestration/blueprints/dsx/docs/guides/ec2-test-environment.md)
documents host setup and modeled workload preparation.

## Full DSX Workflows

For requests such as "do a full DSX deploy workflow", "do a full DSX destroy
workflow", or "do a full DSX resume workflow", use the repository-shared
[`generate-dsx-workspace`](orchestration/blueprints/dsx/skills/generate-dsx-workspace/SKILL.md)
skill. “Do a DSX OS Sim Starter Kit deployment” selects `--dsx-starter-kit-deploy`,
an alias for the existing VM-backed `--full-dsx-deploy` (`--full-deploy`) workflow.
It deploys NICo, RMS, StratumSIM, DPF and vmctl. Destroy selects
`--full-dsx-destroy` (alias `--full-destroy`) with the existing deployment's
identity and cleanup paths. Warm destroy selects `--warm-dsx-destroy`. A request
such as "DSX warm destroy and DSX full deploy" selects `--dsx-redeploy warm`;
full destroy followed by full deploy selects `--dsx-redeploy full`. Each emits
separate destroy/deploy workspaces, with deployment gated on successful terminal
cleanup and resource checks. Use `deploy-dsx-full.yaml`, `destroy-dsx-full.yaml`
and `destroy-dsx-warm.yaml` as the public generated filenames.
Resume follows the skill's full-resume reference:
reuse the matching workspace, workflow and report checkpoint with DSX OS Sim's
`--resume` flags rather than generating a new workspace. These operations cover
NICo, RMS, StratumSIM, DPF and the modeled vmctl stack.
Resolve the remote hostname/IP and pinned inputs from the request or selected
workspace. The prompt does not require a host when the selected workspace
already identifies it; otherwise ask which remote host to use. The named host
takes precedence over prior context. Do not default to Spark or reuse another
host's credentials, paths, IPs or node identity. Verify host compatibility and
ask only for required information that is unavailable. Show the generated task
list or resume boundary, validate, and execute the requested operation. Preserve
the selected checkout and local work. A combined request authorizes both phases
in the stated order; a standalone operation does not imply another phase.
Do not start a second runner when the selected workflow is already running.

For DSX Devlab Deploy, Warm Destroy and Full Destroy, use the Devlab routes
in the same skill. “Deploy DSX OS Starter Kit DevLab” selects NICo, RMS, DPF
and the full NVL72 DevLab container rack (`--dsx-devlab-deploy --devlab-rack nvl72`).
“Deploy DSX OS Starter Kit DevLab with Stratum SIM” adds `--with-stratum-sim`.
Native DevLab reads the bundled equipment YAML. With StratumSIM enabled, seed its Builder with the full rack design and apply the exported first revision in DevLab. Both DevLab routes disable the vmctl lifecycle.
Include the live Infra UI and workshop in deployment qualification.

## Required Lifecycle Skills

The private repository `git@github.com:NVIDIA-dev/devtech-dante-skills.git` is
the source of truth for DSX OS Sim lifecycle policy. Install or load its current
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

- Existing `MIT` SPDX identifiers under `orchestration/blueprints/ovonsm/assets/kit-apps/` are intentional for
  those Kit component files. Do not treat the identifier alone as a mismatch
  with DSX OS Sim's top-level Apache-2.0 license, and do not rewrite it to
  `Apache-2.0`. Continue to report unrelated findings in that subtree.
- The vmctl-library files listed in `THIRD_PARTY_NOTICE` under
  `orchestration/blueprints/dsx/lib/nico_vm/assets/nico-local/bmc-mock/`
  retain their upstream MIT identifiers. The DANTE-authored
  `adapter/src/pki.rs` and `adapter/src/pki/tests.rs` use Apache-2.0.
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
[`use-ngc-bundle`](orchestration/blueprints/dsx/skills/use-ngc-bundle/SKILL.md) skill. Preserve the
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
- `tofu.iac_directory: <repo_root>/orchestration/.build/dsx/iac` (MUST)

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
  iac_directory: /absolute/path/to/dante/orchestration/.build/dsx/iac
```

## Build, Format, Vet, and Test

- Build DSX OS Sim with `just dante-build` before validating non-trivial changes (SHOULD).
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

## Documentation Standards (`orchestration/engine/docs/pages/**/*.md`)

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


## Engine and Blueprint Source

Canonical shared source is under `orchestration/engine/`; component source is under
`orchestration/blueprints/<name>/`. Each blueprint uses `workflows/`, `tasks/`, `lib/`, `docs/`,
`assets/`, `container/`, `ui/`, `skills/`, `examples/`, and `tests/`.
Go conventions above apply to canonical orchestration/engine/blueprint Go source and its
assembled `src/dante/` destinations. Task behavior and import destinations must
remain compatible unless a migration explicitly documents a change.

Use `just build-engine` / `just test-engine` for the engine, and
`just build-blueprint <name>` / `just test-blueprint <name>` for assembly from
the selected checkout. Git tags track repository releases; engine and declared
blueprint dependencies use the same checkout. `build-blueprint-local` remains
a compatibility alias. `just dante-build`, `dante-vet`, and
`dante-test` select DSX; `just dante-fmt` formats
canonical implementation source. Never edit `.build/<name>/` as a source fix.

Assembly must reject destination conflicts and preserve canonical source; no
build-time import rewrites or component-specific engine abstractions. Keep
operational workspaces outside the checkout, preserve pinned inputs for resume,
and do not restore the removed NemoClaw CI workspace. Existing sanitized
scheduled examples remain blueprint-owned.

Blueprint publication requires artifact-bound deploy/validate/destroy and browser
qualification. A successful build or dry-run is insufficient for publication.
