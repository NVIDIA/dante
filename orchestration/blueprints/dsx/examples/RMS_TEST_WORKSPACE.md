# RMS Test Workspace

Run the 109-step VR NVL72 RMS procedure against public nv-rms commit
`9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb`. The
Visualizer reports 17 groups. Switch image tests call RMS
`UpdateSwitchSystemImage` and check recovery after reboot.

## Source and image ownership

| Input | Provisioned by | DANTE behavior |
|---|---|---|
| nv-rms source | Clean local checkout at `9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb` when building | Pulls `rms-test-service:9a8549cfb322`, or builds it from this checkout if absent; uses local alias `rms-test-service:local`. |
| RMS test runner | Current DANTE Go module (`src/dante`) | Pulls `dante-local-run:0.0.1`, or builds it from the module if absent; uses `/bin/rms-test-runner` through local alias `dante-dsx:local`. |
| Device environment | Clean Stratum checkout at `e3828b16616eb15270125352fe16756a0d1f0ee9` when building | Pulls `rms-test-device-environment:e3828b16616e`, or builds it from this checkout if absent; uses local alias `rms-test-device-environment:local`. |

These references inherit `global.image_registry.repository`, defaulting in the
example to `nvcr.io/0494871591892252/devtech-core`. Authentication and connection
errors fail preparation; only a missing image permits a source build. Keep
`rms_path` and `rms_revision` configured for test identity and fallback. Source
checkouts are accessed only when their images need to be built.

The RMS services use in-memory persistence and device management networking.

## Prerequisites

| Requirement | Verification |
|---|---|
| Git | `git --version` |
| Access to the nv-rms repository | `git ls-remote https://github.com/dsx-ai-factory/nv-rms.git HEAD` |
| Go version required by `src/dante/go.mod` | `go version` |
| Running Docker engine | `docker info` |
| Docker Compose plugin | `docker compose version` |
| Shared registry authentication | Authenticate Docker to the configured registry before the workflow; keep keys outside YAML. |
| Missing device-image source fallback | Clean pinned Stratum checkout and an active SSH agent with access to its private Git dependencies. |

## Prepare the RMS checkout

Prepare this checkout if the RMS service image may be absent from the registry.

```bash
RMS_REPO=/absolute/path/to/nv-rms

git clone https://github.com/dsx-ai-factory/nv-rms.git "$RMS_REPO"
git -C "$RMS_REPO" checkout --detach 9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb
git -C "$RMS_REPO" status --short --untracked-files=all
git -C "$RMS_REPO" rev-parse HEAD
```

The status command must produce no output.

Prepare the device source if its cached image may be absent. Docker forwards the
existing SSH agent during this build; private keys are not copied into the image.

```bash
DEVICE_REPO=/absolute/path/to/stratum

git clone "https://github.com/NVIDIA/infrasim.git" "$DEVICE_REPO"
git -C "$DEVICE_REPO" checkout --detach e3828b16616eb15270125352fe16756a0d1f0ee9
git -C "$DEVICE_REPO" status --short --untracked-files=all
git -C "$DEVICE_REPO" rev-parse HEAD
```

This checkout must also be clean and match `device_revision`.

## Create the workspace

```bash
DANTE_REPO=/absolute/path/to/dante
RMS_WORKSPACE=/absolute/path/to/rms-test-workspace

mkdir -p "$RMS_WORKSPACE/reports" "$RMS_WORKSPACE/rms-tests"
cp "$DANTE_REPO/docs/examples/dsx/dante-rms-tests.yaml" "$RMS_WORKSPACE/dante.yaml"
```

Set these values in `dante.yaml`:

- `rms_path` to the absolute `RMS_REPO` path
- `rms_revision` to `9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb`
- `dante_source_path` to the absolute `$DANTE_REPO/src/dante` module path
- `device_source_path` to the absolute `DEVICE_REPO` path when source fallback is needed
- `device_revision` to `e3828b16616eb15270125352fe16756a0d1f0ee9`
- `output_dir` to the directory for lifecycle logs

The defaults select rack 1. For rack 2, set `rack_index: 2`, `rack_label:
lab-vera-rubin-rack-02`, `rack_name: rack-02`, and `rack_id:
00000000-0000-4000-8000-000000000002` together.

## Build DANTE

```bash
cd "$DANTE_REPO/src/dante"
go build -o dante .
```

`build-rms-tests` prepares all three cached images and builds only missing ones.
After changing source inputs, select new image tags and run `build-rms-tests`
again; existing registry tags are retained.

## Run all 109 test steps

The workflow prepares the images, starts a fresh stack, runs all tests, and cleans up.

```bash
"$DANTE_REPO/.build/dsx/bin/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow test-rms
```

Open <http://127.0.0.1:8888> for the Visualizer. Press Ctrl+C after reviewing
the report.

The lifecycle is also available as separate workflows:

```bash
"$DANTE_REPO/.build/dsx/bin/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow deploy

"$DANTE_REPO/.build/dsx/bin/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow validate

"$DANTE_REPO/.build/dsx/bin/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow destroy
```

| Workflow | Behavior |
|---|---|
| `deploy` | Build and start the device environment and both RMS processes. |
| `validate` | Start a fresh stack and run the procedure. Requires a prior build. |
| `destroy` | Remove stack containers, networks, and volumes. Preserve `runtime.json`. |
| `test-rms` | Build, validate, and destroy. |

## Run one test group

Set `tasks.validate-rms.test_group` in `dante.yaml` to a group such as
`compute-firmware-updates`. Each group runs its own setup against a fresh stack.

```bash
"$DANTE_REPO/.build/dsx/bin/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  build-rms-tests validate-rms destroy-rms-tests
```

## Resume a run

Resume from the latest compatible report:

```bash
"$DANTE_REPO/.build/dsx/bin/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow test-rms \
  --resume
```

Resume from an exact report and task:

```bash
"$DANTE_REPO/.build/dsx/bin/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow test-rms \
  --resume-report '<run-id>' \
  --resume-from validate-rms
```

## Cleanup only

```bash
"$DANTE_REPO/.build/dsx/bin/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  destroy-rms-tests
```

Run artifacts are written under the configured `output_dir`.

## Common failures

| Failure | Required action |
|---|---|
| RMS checkout has local changes or untracked files | Clean the checkout or use a separate clean checkout. |
| RMS checkout is at a different commit | Check out the configured `rms_revision`, or update the workspace to the intended ref. |
| Runner image cannot be resolved | Check registry access; for a missing tag, configure `dante_source_path`, then rerun `build-rms-tests`. |
| Device-environment image is missing | Select cache tag `e3828b16616e`, or provide the clean matching Stratum checkout and SSH agent for fallback. |
| `runtime.json` does not match current inputs | Rerun `build-rms-tests` before deploy or validation. |
| Port 8888 is unavailable | Stop the process using the port or change `global.visualizer.port` in `dante.yaml`. |
