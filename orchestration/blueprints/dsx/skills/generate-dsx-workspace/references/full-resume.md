# Full DSX workflow resume

Use this procedure for "Do a full DSX resume workflow on <target>". Resume
continues an existing full deploy or full destroy run. It uses the engine's
checkpoint support; do not generate a fresh workspace or invent a generator
`--full-dsx-resume` flag.

For a selected redeployment plan, inspect both phase reports first. Resume the
interrupted destroy or deploy phase, preserving an already successful destroy.
If destroy passed but deployment never started, the next action is the first
run of the planned deploy after verifying the success gate. See
[Redeployment](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/redeploy.md). Keep a historical run's recorded config filename
and workflow name unchanged, even when newly generated workspaces use DSX names.

## Select the existing run

Match the requested target against the selected workspace's SSH configuration
and runner metadata. Use its current workflow cursor, terminal report, logs,
checkpoint files and live runner state. A quoted example prompt is not an
instruction to launch a workflow.

| Existing state | Action |
| --- | --- |
| Running | Report the active task and Visualizer link; monitor that runner. Do not start another. |
| Completed | Report completion evidence. A resume request alone does not authorize a fresh deploy or destroy. |
| Failed or interrupted | Reconcile partial task state, then resume the same workflow from its recorded boundary. |
| Multiple plausible runs or unclear deploy/destroy selection | Use an explicitly selected workspace/report, or ask which one. Never choose another target's run. |
| No matching report/checkpoints | Explain what is missing; request the workspace/report instead of silently starting over. |

## Reconcile and resume

For a native Devlab rack recovering after an outer host reboot, repeat the [Devlab host preflight](devlab-host-preflight.md) for kernel keys, modules and management services before retrying enrollment.

1. Preserve the failed cursor, terminal report, logs and original generated
   inputs before a resumed run updates the same report directory. Inspect the
   failed task's partial resources and connectivity. For enrollment, reconcile
   Expected Machine/instance ownership before replaying uncertain mutations.
2. Keep the same task graph, pinned artifacts, workspace and compatible runner
   image. Correct generated configuration through its canonical template and
   generator when necessary; restage only required generated inputs. Do not
   add unrelated source fixes, force Helm ownership, or weaken readiness gates.
3. Show the exact selected workflow, report and resume task selector. Preserve
   completed task results through engine checkpoints; do not replace the
   workflow with a hand-built list of remaining tasks.
4. If a previous runner only serves a terminal report, archive its logs before
   stopping it to release the Visualizer port. Preserve other target workflows.
5. Preserve the private sibling `reports/.dante-private/` recovery store when
   retaining or moving reports. Sensitive checkpoint values are opaque references;
   a report bundle without its original private store is not a complete recovery
   workspace. Retain the engine's recorded absolute report paths as well; the
   private store alone does not make a relocated workspace resumable. Keep the
   store owner-only and out of shared evidence bundles.
6. Execute the existing workspace/config with the resume flags below. Retain
   YAML runtime defaults, external key mounts and loopback Visualizer publication.
7. Monitor through terminal state and verify the requested lifecycle evidence.
   If the task fails again, preserve its new error and investigate before a
   bounded retry. A repeat enrollment failure must not trigger automatic replay.

| DANTE execution argument | Purpose |
| --- | --- |
| `--resume` | Select the latest compatible incomplete run of the named workflow within the existing workspace. |
| `--resume-report <run-id>` | Select an exact existing report; also enables resume. Prefer this when several historical runs exist. |
| `--resume-from <task>[#occurrence]` | Restart an exact task from its beginning. Omit to use the recorded failed/interrupted boundary. |

For example, to retry the standalone DPF deployment after inspecting its partial
Helm state:

```bash
dante execute --workspace /absolute/path/to/existing/workspace \
  --config deploy-dsx-full.yaml \
  --workflow deploy-dsx-full \
  --resume-report EXISTING_RUN_ID --resume-from deploy-dpf
```

The final NICo deploy selector is `deploy-nico#2`. Full teardown has three NICo
entries: applications, optional DPF build-cache cleanup, and infrastructure.
Warm teardown has two NICo entries: applications and infrastructure.
Use the selected report's actual ordered graph when choosing an occurrence;
older teardown reports can have only two NICo entries. Resume an older report
with its existing graph rather than regenerating it into the newer shape.

For a final NICo task blocked by an HBN rollout, inspect pod/container readiness
on every expected node before selecting that resume boundary. Preserve enrolled
guest disks and detached cloud-init drives. Initial PXE recovery uses durable
per-VM receipts; reconcile an uncertain power operation instead of deleting its
receipt or manually replaying the mutation. The generated `configuration.md`
describes these runtime behaviors and the unchanged readiness gates.
