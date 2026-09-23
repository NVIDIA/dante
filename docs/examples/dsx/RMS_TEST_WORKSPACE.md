# RMS Test Workspace

Run the 109-step VR NVL72 RMS procedure against public nv-rms commit
`9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb`. The
Visualizer reports 17 groups. Switch image tests call RMS
`UpdateSwitchSystemImage` and check recovery after reboot.

## Source and image ownership

| Input | Provisioned by | DANTE behavior |
|---|---|---|
| nv-rms source | Clean local checkout at `9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb` | Builds `rms-test-service:local`. |
| RMS test runner | Current DANTE checkout | Uses `/bin/rms-test-runner` from `dante-local-run:latest`. |
| Device environment | Local image `rms-test-device-environment:local` | Uses the existing image without pulling or building it. |

The RMS services use in-memory persistence and device management networking.

## Prerequisites

| Requirement | Verification |
|---|---|
| Git | `git --version` |
| Access to the nv-rms repository | `git ls-remote https://github.com/dsx-ai-factory/nv-rms.git HEAD` |
| Go version required by `src/dante/go.mod` | `go version` |
| Running Docker engine | `docker info` |
| Docker Compose plugin | `docker compose version` |
| Registry access for DANTE base images | `docker login nvcr.io` if required |
| Device-environment image | `docker image inspect rms-test-device-environment:local` |

## Prepare the RMS checkout

```bash
RMS_REPO=/absolute/path/to/nv-rms

git clone https://github.com/dsx-ai-factory/nv-rms.git "$RMS_REPO"
git -C "$RMS_REPO" checkout --detach 9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb
git -C "$RMS_REPO" status --short --untracked-files=all
git -C "$RMS_REPO" rev-parse HEAD
```

The status command must produce no output.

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
- `output_dir` to the directory for lifecycle logs

The defaults select rack 1. For rack 2, set `rack_index: 2`, `rack_label:
lab-vera-rubin-rack-02`, `rack_name: rack-02`, and `rack_id:
00000000-0000-4000-8000-000000000002` together.

## Build DANTE and the test runner image

```bash
cd "$DANTE_REPO/src/dante"
go build -o dante .

cd "$DANTE_REPO"
docker build -t dante-local-run:latest -f Dockerfile.dante .

docker image inspect dante-local-run:latest --format '{{.Id}}'
docker image inspect rms-test-device-environment:local --format '{{.Id}}'
```

Run `build-rms-tests` again after changing an image.

## Run all 109 test steps

The workflow builds RMS, starts a fresh stack, runs all tests, and cleans up.

```bash
"$DANTE_REPO/src/dante/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow test-rms
```

Open <http://127.0.0.1:8888> for the Visualizer. Press Ctrl+C after reviewing
the report.

The lifecycle is also available as separate workflows:

```bash
"$DANTE_REPO/src/dante/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow deploy

"$DANTE_REPO/src/dante/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow validate

"$DANTE_REPO/src/dante/dante" execute \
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
"$DANTE_REPO/src/dante/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  build-rms-tests validate-rms destroy-rms-tests
```

## Resume a run

Resume from the latest compatible report:

```bash
"$DANTE_REPO/src/dante/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow test-rms \
  --resume
```

Resume from an exact report and task:

```bash
"$DANTE_REPO/src/dante/dante" execute \
  --workspace "$RMS_WORKSPACE" \
  --config dante.yaml \
  --workflow test-rms \
  --resume-report '<run-id>' \
  --resume-from validate-rms
```

## Cleanup only

```bash
"$DANTE_REPO/src/dante/dante" execute \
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
| Runner image cannot be resolved | Rebuild `dante-local-run:latest`, then rerun `build-rms-tests`. |
| Device-environment image is missing | Obtain and tag `rms-test-device-environment:local`. |
| `runtime.json` does not match current inputs | Rerun `build-rms-tests` before deploy or validation. |
| Port 8888 is unavailable | Stop the process using the port or change `global.visualizer.port` in `dante.yaml`. |
