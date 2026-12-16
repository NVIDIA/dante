# DSX destroy followed by full deployment

Use this route for "Do a DSX warm destroy and DSX full deploy" or
"Do a DSX full destroy and DSX full deploy", with an optional remote hostname/IP.
It produces an ordered plan containing two separate canonical workspaces.
Never mix destroy and deploy tasks into one workflow or infer a different host.

| Request | Generator selection | First workflow | Second workflow |
| --- | --- | --- | --- |
| DSX Devlab warm destroy then full Devlab deploy | `--dsx-devlab-redeploy warm --devlab-profile <file>` | `destroy-dsx-devlab-warm` | `deploy-dsx-devlab` |
| DSX Devlab full destroy then full Devlab deploy | `--dsx-devlab-redeploy full --devlab-profile <file>` | `destroy-dsx-devlab-full` | `deploy-dsx-devlab` |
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
before launching teardown. The generated Devlab deploy README lists its fast bring-up settings. VM-backed full-deploy workspaces include `configuration.md`.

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

### Devlab management placement

Use the original target hostname, remote root and Devlab profile for each phase. The default management instance is `default/dsx-management`. Preserve any custom deployment UUID, image and pool from the selected rack. A full pair always retires the workers and deletes management storage. Select `delete_management_storage: true` for a warm pair that needs fresh management storage. Verify removal of the previous management instance, its two owned volumes, remote kubeconfig, management Ethernet bridge, learner fleet and shared workshop ToR before deploying. A warm pair retains the registry and build caches. A full pair also requires removal of the selected registry, registry volume, source checkouts and builders. Capture the new instance UUID, cluster UID, six established learner BGP peers, direct management Ethernet link and both UIs after deploy. See the [management guide](../../../docs/guides/devlab-management.md).

### Guestless Devlab warm redeployment

Use the [Devlab warm-plan command and settings](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/full-deploy-inputs/devlab.md#fast-devlab-bring-up). Pass the existing live Visualizer port once to the combined generator. It renders that port into both workspaces. The deploy workspace enables `tasks.deploy-nico.build-nico-images.reuse_retained_images`. Use a DANTE runner built with this setting. After teardown, the build stage checks the destination registry for the native service and base images at the selected NICo commit and Linux architecture. A complete inventory reuses the images and supplies the usual build result to downstream tasks. A missing image or platform runs the grouped NICo build. A registry access or inspection error fails the stage. DPF and simulator tasks retain their own build policies.

When the profile includes StratumSIM and a pinned DevLab helper image, the generated deployment selects a 1 GiB `local-path` volume for the stock StratumSIM SQLite database and takes the startup helper from `deploy-devlab.fleet.devlab_image`. Build DANTE and the Devlab image from this checkout and set that image digest in the profile before generating the plan. Both destroy phases remove the simulator database and inventory Secret. A normal process or container restart reopens the same SQLite data. On a fresh deployment check the new PVC identity and initial inventory, then verify the matching pinned NICo images against the warm registry.

### Redeploy the full NVL72 DevLab rack

Select `--dsx-devlab-redeploy warm` or `--dsx-devlab-redeploy full` with the private `--devlab-profile`. Both deploy the full NVL72 rack with NICo, RMS and DPF. Add `--with-stratum-sim` for the simulator-enabled DevLab deployment. The destroy phase uses the existing site's identity and router settings. The native deploy uses the bundled NVL72 equipment file. The simulator-enabled deploy seeds the Builder design and applies its verified revision-one export.

## Execute the requested combination

1. Validate both generated configs in separate dry-run copies. Show both exact
   task lists and state what warm versus full teardown retains.
2. Execute only the destroy phase. Require terminal success for all its tasks
   and direct checks of the expected removed/retained resources. On failure,
   preserve evidence and stop before deployment.
3. Archive the terminal destroy logs and release its report server's port when
   needed. Keep its report directory. Stage the new deployment's generated DPF
   inputs after successful cleanup, so full teardown cannot remove staged data.
4. Launch the deploy workflow named in the plan. The guestless Devlab warm plan checks retained NICo images at runtime. The VM-backed plan runs its configured service and VM image builds. Both run final validation.
   In a Devlab deploy, the final `deploy-nico` entry enables `diagnose-nico` and `validate-nico` together. Diagnostics collect the checkout revision and live container image identities after the fleet reaches readiness. Validation compares that revision with the deployed OpenAPI revision.
5. Monitor and verify deployment through terminal completion. Report each phase
   independently with its Visualizer/report evidence.

For resume, inspect the plan and both phase reports. Resume an incomplete
destroy first; after it passes, continue with deployment. If destroy is already
successful and deployment is incomplete, resume deployment without destroying
again. If destroy passed but deployment never started, run the planned deploy
as its first run after rechecking the gate. A currently running phase is
monitored rather than duplicated. See [Resume](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-resume.md).
