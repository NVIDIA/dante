# Engine and blueprint project structure

DANTE source, build tooling and documentation live under `orchestration/`
and stay on one branch. Repository legal files, community guidance and GitHub
workflow entrypoints remain at the checkout root.
Run the build commands in this guide from that directory. The engine owns reusable workflow execution,
state, retries, logging, reports, common clients and extension contracts.
Blueprints own component behavior. Git tags identify repository releases; each
build uses engine and blueprint dependency source from the selected checkout.

## Source ownership

| Location | Contract |
| --- | --- |
| `orchestration/engine/src/dante/core/` | Generic scheduling, registered-task execution, checkpoints and recovery. |
| `orchestration/engine/src/dante/tasks/` | Common interfaces, built-in tasks and optional task-value lookup. |
| `orchestration/engine/src/dante/pkg/` | Generic clients and runtime support. |
| `orchestration/engine/src/report-visualizer/` | Generic report dashboard and view/panel extension API. |
| `orchestration/engine/tools/` | Configuration and UI generators from the selected checkout. |
| `orchestration/blueprints/<name>/workflows/` | Workflow composition. |
| `orchestration/blueprints/<name>/tasks/` | Registered operations. |
| `orchestration/blueprints/<name>/lib/` | Ordinary component clients and lifecycle helpers. |
| `orchestration/blueprints/<name>/docs/` | Component guides, references and architecture. |
| `orchestration/blueprints/<name>/assets/` | Owned manifests, infrastructure and native source inputs. |
| `orchestration/blueprints/<name>/container/` | Runtime dependency packaging. |
| `orchestration/blueprints/<name>/ui/` | Component views, routes, handlers and static assets. |
| `orchestration/blueprints/<name>/skills/` | Workspace generation and operating guidance. |
| `orchestration/blueprints/<name>/examples/` | Sanitized inputs and usage examples. |
| `orchestration/blueprints/<name>/tests/` | Integration, lifecycle and browser checks. |

Unit tests remain beside their implementation. Integration tests that extend an
engine package are declared test overlays at that package's staging destination;
they are excluded from the engine distribution. The engine's own workflow,
checkpoint, retry, reporting and client tests remain with the engine.

DSX's standalone topology generator lives under `blueprints/dsx/assets/scripts/`.
Kit network integration tests and their development container belong to OVonSM;
the KAS2 SBOM fixture belongs to infrastructure. Shared installer recipes and
development container definitions live under `orchestration/build/just/` and
`orchestration/build/containers/`. `orchestration/.build/` contains generated output only.

The former root `src/`, `iac/`, `scripts/`, `tests/` and `ci/` source layouts
are retired. Canonical IaC is under each owning blueprint's `assets/iac/`.
Historical import/module destinations such as `src/dante/` exist only inside an
assembled distribution. Preserve local caches and operational artifacts outside
the checkout when removing old layout remnants.

DSX owns NICo, RMS, StratumSIM, DPF, vmctl, LaunchLayer, VMaaS and Exchange. These
remain ordinary tasks and library packages. No engine backend categories or
component hierarchy are introduced. Existing library names are retained where
that preserves package and task compatibility.

## Selective assembly

```bash
python3 build/assemble.py dsx
just build-blueprint dsx
just test-blueprint dsx
```

The assembler copies `engine/` into a fresh staging directory, adds declared
blueprint mounts and checkout blueprint dependencies, then runs that engine's
generators. Unknown or conflicting destinations, unsafe paths, symlinks and
conflicting configuration/UI/task registrations fail the build. A failed assembly preserves
the previous staging directory. An existing unowned output is never removed.

`blueprint.yaml` is JSON-compatible YAML, so assembly needs only Python's standard
library. The checked-in schema is `build/schemas/blueprint.schema.json`.

| Manifest field | Meaning |
| --- | --- |
| `schema_version`, `name` | Contract version and blueprint identity. |
| `mounts[].source`, `mounts[].destination` | Blueprint-relative source and its exact distribution destination. |
| `blueprint_dependencies` | Explicit blueprint names read from the same checkout, such as `[{"name": "infrastructure"}]`. |
| `dependencies` | Additional owned artifact inputs with required checksums and destinations. |
| `configuration` | Additive typed configuration fields and their imports for engine-defined slots. |
| `hooks` | Functions implementing generic CLI, service lifecycle, Visualizer, resume and link extension points. |
| `ui`, `ui_links`, `stats_panels` | Selected views, links and metric panels. |
| `visualizer_fields` | Blueprint configuration fields copied into Visualizer startup. |
| `frontend_dependencies`, `frontend_packages` | Exact npm additions and integrity-locked package records. |
| `frontend_prepare`, `frontend_embed` | Declared staging-only frontend preparation and embed scripts. |
| `frontend_builds` | Additional selected npm projects and their declared embedded asset outputs. |
| `go_require`, `go_sum` | Exact module additions and their existing checksums. |
| `container` | Selected runtime container recipe and inputs. |
| `source_inputs` | Source/artifact/tool input documentation owned by the blueprint. |

Mounts preserve the historical Go module and package destinations. For example,
DSX library code under `blueprints/dsx/lib/nico/` assembles at
`src/dante/pkg/dsx/nico/`. DSX fetches the pinned vmctl source at build time.
The generic Helm artifact cache was moved once to `pkg/chartcache`, with its
consumers updated in source. Assembly never rewrites imports or patches engine
implementation files.

Task declarations are discovered only within the assembled task directories.
The engine generates the selected task registry and typed task/result structs.
Configuration declarations generate typed configuration structs; UI declarations
generate view/panel registration. Generated files exist only in staging.

The assembler rejects blueprint files that overwrite engine files. An
engine-owned generator can create its reserved generated outputs; it cannot
silently overwrite an implementation file supplied by either source owner.

## Engine isolation and local development

```bash
just build-engine
just test-engine
python3 build/check_boundaries.py
just build-blueprint-local dsx
```

The engine is assembled without blueprint packages, UI panels, source modules or
component toolchains. Task-aware NVCF and signaling-proxy implementations belong to the infrastructure
blueprint; their shared configuration schemas remain in the engine. Kubernetes
client configuration uses an engine-defined resolver hook whose task-specific
fallback lives in that blueprint. Optional task-value lookup is available to
blueprint adapters without importing another blueprint's result types. A missing
optional task contributes no override; normal client configuration remains
authoritative.

All builds use engine source from the selected checkout. The existing
`build-blueprint-local` / `test-blueprint-local` recipes and `--local-engine`
flag remain compatibility aliases. Do not edit `.build/` to fix source.

## Git tags and build provenance

Git tags identify releases of this repository. To reproduce a release, check out
its existing tag and build the selected distribution:

```bash
git switch --detach v1.0.0
just build-blueprint dsx
```

`v1.0.0` is an example tag; use the release tag that exists in your repository.
There are no checked-in engine archives, separate engine adoption steps or
source-release helpers. A blueprint's declared dependencies use source from
`blueprints/<dependency>/` at the same checkout. Engine and dependency changes
therefore affect all consumers in that checkout.

`build-manifest.json` records the commit SHA, all Git tags pointing exactly at
that commit, dirty state, engine and blueprint source hashes, dependency source
hashes, staged file checksums, tool versions and produced artifact digests.
Dirty and untagged checkouts remain usable for development; publication requires
a clean tagged checkout and matching qualification evidence. Tags identify the
source version; hashes bind the specific source and artifact bytes.

Assembly preserves file licenses, attribution, branding sidecars and root legal
inputs. Validation reports and build receipts are local artifacts and are not
part of the source distribution.

## Publication qualification

Build, lint and unit tests are separate from lifecycle qualification. Publication
requires deploy, validate, destroy and browser reports for the exact engine,
blueprint source and built OCI image digest. Reports are checksummed; failed,
stale or incomplete evidence and dirty or untagged builds are rejected by
`build/validate_release.py`. Dry-run output does not qualify a live release.

Existing ARM64 host results from before this migration are historical validation;
they do not qualify a newly assembled image. Generate operational workspaces
outside the checkout and use the selected host's existing identity and inputs.
Do not restore the removed NemoClaw CI workspace. Retain an incomplete run's
reports and private checkpoint store when resuming; do not share that store as
evidence.

## Migration and retirement

1. Audit imports, task/result registration, configuration fields, embeds,
   runtime tools and tests. Record ownership before relocating source.
2. Extract owned source and declare its existing distribution destinations.
   Validate selective assembly and reject collisions without source mutation.
3. Remove engine imports and startup/resume/UI coupling. Build and test the
   engine independently, and run the selected blueprint's regression checks.
4. Build from the selected Git tag. Validate CI and qualify
   deploy/validate/destroy/browser behavior before publishing a distribution.

Public task names, configuration keys, workflow names and report/checkpoint
formats remain compatible. DSX workspace templates now live in `workflows/`;
input profiles and guides remain in `examples/`. The workspace renderer supports
canonical checkout paths and the historical assembled destinations. Existing
workspace identity, pinned source commits, dataset and resume boundary stay
unchanged during migration.

To retire a blueprint, remove its directory, catalog entry, CI selection and
active documentation publication. Retain the corresponding Git tags and
external artifact references when reproduction is required. Deployed resources and previously published images
need their own explicit cleanup; deleting source does not destroy them.

## Container builds and qualification commands

```bash
python3 -m pip install -r build/requirements.txt
just container-blueprint dsx linux/arm64
just load-blueprint dsx
python3 build/validate_release.py --stage .build/dsx --evidence /path/to/evidence.json
# After authorizing publication of that qualified artifact:
python3 build/publish_distribution.py --stage .build/dsx \
  --evidence /path/to/evidence.json --destination registry.example/dante-dsx:VERSION
```

Container builds resolve every declared base-image argument to its registry
digest before invoking BuildKit. They export `artifacts/image.oci.tar` and record
its checksum, OCI descriptor digest, platform, recipe checksum, resolved base
images and BuildKit metadata. The publisher verifies the archive again and copies
it with digest preservation; it does not rebuild the qualified image. Credentials
use the existing container registry auth store.

The evidence JSON has `source_tag`, `source_revision`, `engine_sha256`, `blueprint_sha256`,
`image_digest`, and a `checks` mapping with `deploy`, `validate`, `destroy` and
`browser` entries. Each entry supplies `status: passed`, a relative `report`
filename and that file's `sha256`; lifecycle entries also declare
`exec_mode: standard`. Lifecycle reports are terminal `workflow-cursor.json`
files with every task completed successfully. The browser report uses Playwright
JSON statistics with at least one passed test and no unexpected failures. Keep
these sanitized reports beside the evidence JSON, outside private checkpoints.

Use the selected blueprint's container command for new builds. Distribution
names are explicit (`dante-dsx`, `dante-nemoclaw`, `dante-ovonsm`,
`dante-infrastructure`). Existing deployed containers remain unchanged.

CI uses `build/affected.py`: engine edits test the engine and all blueprints;
blueprint edits test their owner and transitive dependency consumers. Shared
assembler and CI changes test every distribution. Git tag pushes also run the
build workflow for every distribution. CI fetches tags so build provenance
records the exact release identity.

CI builds the binary, runs Go verification/vet/tests and Staticcheck, validates
frontends, executes browser checks where provided, and validates workspace
fixtures in dry-run mode. DSX also checks its generator, Codex plugin and
canonical task graph snapshots. CI does not create tags or publish releases.

GitHub requires workflow entrypoints under `.github/workflows/`. Blueprint-specific
entrypoints have canonical sources under `blueprints/dsx/assets/ci/workflows/`; an explicit
`python3 build/sync_workflows.py --write` refreshes the GitHub copies, and CI
checks for drift. Assembly reads the blueprint-owned sources and never refreshes
canonical files as a build side effect.

OVonSM owns the Kit streaming service, Omniverse WebRTC browser client,
stream validation helpers and their Go/npm dependencies. The engine does not
build or start that client. Its saved `global.streamer` configuration envelope
remains readable for compatibility; OVonSM supplies its implementation through
`core_start`, `core_finalize` and `core_block` hooks. These callbacks receive
`WorkflowConfig`; startup/finalization return an error and blocking returns a
boolean. Other blueprints do not acquire a Kit service through these legacy
configuration values.

For local use, `build/load_image.py` verifies the exported OCI archive and loads
it under `dante-<blueprint>:local`. It never rebuilds the image. Use `--tag` when
an existing workspace explicitly selects another local image name. `orchestration/Justfile` is the supported interface for selected builds and checks.
Use `.build/<blueprint>/bin/dante` or the selected container image. Refresh workspace helpers
from `blueprints/<blueprint>/skills/` while retaining deployment identity, pinned
inputs, private credentials and resume checkpoints.

Source assembly follows tracked files and non-ignored development source. Git-ignored
Terraform state, provider directories, native build products, Python caches and
node_modules are excluded. An ignored artifact can be included only as an explicit
checksum-pinned dependency; the copied bytes are verified again in staging. The
repository explicitly retains npm lockfiles even when a user's global ignore
would hide them. These rules keep local caches out of a fresh distribution.

The OVonSM `stream` command is registered through the generic `commands` hook.
Engine, DSX, NemoClaw and infrastructure builds expose only their selected commands;
they do not advertise a Kit command without its implementation. Publication tooling
assembles its own DSX helpers and independently resolves the selected publisher:
new source layouts use the selected checkout's assembler inputs, while historical source refs
retain their original layout. Inherited VM bundle compatibility checks recognize
both canonical blueprint paths and their historical package destinations.
