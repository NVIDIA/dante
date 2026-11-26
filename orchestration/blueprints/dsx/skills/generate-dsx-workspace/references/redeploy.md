# DSX destroy followed by full deployment

Use this route for "Do a DSX warm destroy and DSX full deploy" or
"Do a DSX full destroy and DSX full deploy", with an optional remote hostname/IP.
It produces an ordered plan containing two separate canonical workspaces.
Never mix destroy and deploy tasks into one workflow or infer a different host.

| Request | Generator selection | First workflow | Second workflow |
| --- | --- | --- | --- |
| Warm destroy then full deploy | `--dsx-redeploy warm` | `destroy-dsx-warm` | `deploy-dsx-full` |
| Full destroy then full deploy | `--dsx-redeploy full` | `destroy-dsx-full` | `deploy-dsx-full` |

## Generate the plan

Derive the existing deployment identity, remote root, component names and
builders from its selected deploy config. Verify target/source access and pin
the same source inputs. Use that identity for both phases, which allows warm
retention to benefit the subsequent full build. A new local output directory
provides separate fresh report directories without inventing new remote paths.

Read the selected deployment's `inputs-manifest.json` and equipment dataset to
populate the new plan. Retain those verified immutable revisions for a repeat;
the default for a new deployment does not override them. Verify source access
before launching teardown. Both combined plans and deploy-only workspaces
include `configuration.md` describing their rendered deploy settings.

```bash
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --workspace-name dsx-lab --target-host remote-host.example \
  --remote-user operator --output /tmp/dsx-redeploy-plan \
  --dsx-redeploy warm --full-destroy-root /home/operator/nico/dsx-lab \
  --full-deploy-inputs /absolute/path/to/private-inputs.json \
  --full-deploy-dataset /absolute/path/to/equipment.yaml
```

For `--dsx-redeploy full`, also provide both existing builder names as documented
in [Full teardown](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-destroy.md). Replace `warm` with `full`; other parameters
and target selection remain consistent.

| Argument | Meaning |
| --- | --- |
| `--dsx-redeploy warm\|full` | Select the destroy mode followed by the full deployment profile. |
| `--output` | Fresh local plan directory; existing nonempty output and `--force` are rejected to preserve reports. |
| `--workspace-name`, `--full-destroy-root` | Existing remote identity/root; must match for this same-identity redeployment route. |
| `--full-deploy-inputs`, `--full-deploy-dataset` | Required pinned build inputs and equipment data. |
| Full/warm teardown component and builder arguments | Exact cleanup scope from the existing deployment. |
| Standard host, SSH and port arguments | Same target for both phases; Visualizer ports can be reused sequentially. |

The generated layout is:

```text
dsx-plan.json
destroy/   # one destroy config, README, protected .env, reports/
deploy/    # deploy-dsx-full.yaml, dataset, DPF inputs/stager, reports/
```

`dsx-plan.json` records phase order, target, workflow/config references and the
deployment prerequisite: destroy's terminal state must be `completed`, followed
by resource checks. It is an execution plan for the skill, not another DANTE
workflow. Each phase uses the existing engine with its own reports and runner.
Both configs are fully rendered before the plan is published; failed generation
does not leave a runnable destroy-only half-plan.

## Execute the requested combination

1. Validate both generated configs in separate dry-run copies. Show both exact
   task lists and state what warm versus full teardown retains.
2. Execute only the destroy phase. Require terminal success for all its tasks
   and direct checks of the expected removed/retained resources. On failure,
   preserve evidence and stop before deployment.
3. Archive the terminal destroy logs and release its report server's port when
   needed. Keep its report directory. Stage the new deployment's generated DPF
   inputs after successful cleanup, so full teardown cannot remove staged data.
4. Launch a brand-new `deploy-dsx-full` run from the deploy workspace. Warm
   retention does not select cached/recovery skips: service builds, VM image
   rebuilding and strict final validation remain selected.
5. Monitor and verify deployment through terminal completion. Report each phase
   independently with its Visualizer/report evidence.

For resume, inspect the plan and both phase reports. Resume an incomplete
destroy first; after it passes, continue with deployment. If destroy is already
successful and deployment is incomplete, resume deployment without destroying
again. If destroy passed but deployment never started, run the planned deploy
as its first run after rechecking the gate. A currently running phase is
monitored rather than duplicated. See [Resume](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-resume.md).
