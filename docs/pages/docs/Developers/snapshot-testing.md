# Snapshot Testing and Dry-Run Action Logs

Use snapshot testing to quickly validate that existing workspace workflows still do what we expect, without running full deploy/destroy integration flows.

The output under review is `dante-actions.jsonl` in each workspace.

## Overall Idea

Snapshot checks are a fast regression signal for workflow behavior:

- Run a workspace in `dry-run` mode.
- Compare the resulting action log to the committed snapshot.
- Treat unexpected diffs as behavior changes.

Use this when you are changing task/client behavior and want quick confidence across existing workspaces.

Prefer full integration tests when you need runtime validation of real infrastructure behavior.

## What Gets Validated

- Primary artifact: `ci/workspaces/<workspace>/dante-actions.jsonl`
- Scope: action trace shape and contents for existing workflows
- Non-goal: replaying this file as a deployment script

## Local How-To

Always set non-blocking exit behavior before local runs:

```bash
export DANTE_GLOBAL_BLOCKONEXIT=never
```

Check all managed snapshots:

```bash
cd src/dante
just dante-build
just dante-check-snapshots
```

Regenerate one workspace if you are iterating on a targeted change:

```bash
cd src/dante
just dante-build
just dante-regenerate-snapshot ci/workspaces/ec2-oneshot
```

Regenerate all snapshots when broad changes are expected:

```bash
cd src/dante
just dante-build
just dante-regenerate-snapshots
```

Regenerate the NemoClaw snapshot when changing NemoClaw provider workflows or
the `provision-nemoclaw-vm` task:

```bash
cd src/dante
just dante-build
just dante-regenerate-snapshot ci/workspaces/nemoclaw_scheduled
```

## CI How-To for Expected Changes

When snapshot diffs are expected in an MR:

1. Open the pipeline for your branch.
2. Click the manual `Regenerate snapshots` job.
3. Wait for the job to push updated `ci/workspaces/*/dante-actions.jsonl` files to your branch.
4. Review the snapshot diffs and ensure they match your intended behavior change.

If no snapshot changes are expected, do not run this job; investigate the failing snapshot check instead.

## Troubleshooting Unexpected Diffs

- Confirm you are running the intended workspace(s).
- Re-run the same snapshot command once to rule out transient noise.
- Inspect the changed lines in `dante-actions.jsonl` and map them to the task/client you modified.
- If diffs suggest new external interactions, verify they are intentional and correctly modeled at package edges.

## Things to Think About When Changing Code

For snapshot-friendly changes, push side-effecting code to package/client edges and keep task logic orchestration-focused.

- Isolate 3rd-party calls in package-level clients (for example `pkg/<service>`).
- Keep task files thin: assemble inputs, call clients, handle result flow.
- Add or update dry-run mocks at those client edges so snapshots reflect intended behavior.

This keeps dry-run behavior maintainable and makes snapshot deltas easier to reason about.

## PR Checklist

- Did I isolate new 3rd-party calls at package/client boundaries?
- Did I update dry-run/mock behavior for new or changed external interactions?
- Are snapshot updates limited to the workspaces affected by my change?
- If snapshots changed, did I review the diffs line-by-line before merging?
