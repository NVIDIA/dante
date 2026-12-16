# Full DSX teardown

Use `--full-dsx-destroy` for a separate workspace containing only
`destroy-dsx-full.yaml`, workflow
`destroy-dsx-full`. This profile does not emit the legacy three files.
It copies the canonical full teardown template rather than transforming a
deployment workflow. It selects both VM and DPF cleanup.

The prompt "Do a full DSX destroy workflow on <target>" selects this profile.
`--full-destroy` remains an equivalent CLI alias. Resolve the existing deploy
workspace for that target first; preserve its workspace name, SSH target/user,
remote root, component names and exact NICo/DPF builder names. A new local report
workspace must still clean the existing remote deployment identity.

| Argument | Meaning |
| --- | --- |
| `--full-dsx-destroy` / `--full-destroy` | Select the destroy-only profile; mutually exclusive with other profiles. |
| `--full-destroy-root` | Required existing deployment root, exactly `/home/<remote-user>/nico/<deployment>`. |
| `--cleanup-builder-name` | Required exact existing DANTE-owned Buildx builder beginning with `dante-`. |
| `--cleanup-dpf-builder-name` | Second builder from `tasks.build-dpf.builder_name` when separate from the NICo builder; omitted for older single-builder deployments. |
| `--cleanup-stratum-namespace` | Existing simulator namespace; default `stratumsim`. |
| `--cleanup-stratum-name` | Existing simulator instance; default `stratumsim`. |
| `--cleanup-rms-namespace` | Existing RMS namespace; default `rack-manager`. |
| `--cleanup-rms-release` | Existing RMS release; default `rack-manager`. |

Keep `--workspace-name` equal to the existing deployment identity, so its
site and OpenAPI container names match. Common target, SSH, output and port
arguments still apply. Confirm the existing paths and ownership before running;
do not use a newly invented remote root to clean an old deployment.

```bash
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" --output /tmp/dsx-full-destroy \
  --workspace-name nico-workspace-1 --target-host nico-host-1 \
  --remote-user username1 --ssh-key-path "$HOME/.ssh/id_ed25519" \
  --full-dsx-destroy --full-destroy-root /home/username1/nico/nico-workspace-1 \
  --cleanup-builder-name dante-nico-nico-host-1 \
  --cleanup-dpf-builder-name dante-dpf-nico-workspace-1
```

Validate a separate dry-run copy using the runtime defaults from the main skill.
Run the generated full teardown workflow with the normal DANTE CLI. Containers
must mount the selected private key read-only and publish the YAML Visualizer
port on host loopback only. No environment override for block-on-exit is needed.

The five task entries stop NICo callers, remove StratumSIM, remove RMS, remove
the optional second DPF build cache, then remove DPF/prerequisites, modeled VMs,
NICo sources/scoped images/cache, MicroK8s, registry/data, and owned VM
prerequisites/disks. The extra cache-only `destroy-nico` invocation disables VM,
release, source, image, cluster and registry removal; its own cache stage is
skipped when no second builder was selected. Runtime ownership checks and
the RMS caller check remain active. A failed task stops subsequent tasks.
Inspect terminal reports and direct resource checks before claiming completion;
the caller must never automatically start deployment after this workflow.

This teardown removes the deployed stack and configured owned resources. Source
mirrors, equipment inputs, staged configuration and manual recovery files outside
the selected cleanup paths are retained. Do not describe it as an operating
system reinstall or an unrestricted deletion of the target's filesystem.

Check the registry data volume and both selected builder caches explicitly,
along with the VM workspace's disks, state, downloads and generated helpers.
The next full deploy uses `rebuild: true` for VM images and
`artifact_cache: false` for VM image/runtime builds. Shared installed toolchains
outside the deployment root may remain; record them separately from removed
deployment artifacts. Image cleanup is scoped to owned tags and can leave
untagged content that has other references.


## Full DevLab cleanup

Use `--dsx-devlab-full-destroy` with the live deployment's root, builder names,
site ID, router workers and management placement. Full destroy removes the rack and
both management volumes even if the site profile retained them on warm destroy.

For an install interrupted before NICo site registration, check the failed
deploy report and the management deployment UUID before teardown. In a verified
management cluster, DevLab can continue when the site-agent namespace, Core
deployment and fleet attachments are absent. A conflicting live site UUID
stops teardown. When repeating a completed full destroy, use the same host and
deployment identity. The management check probes for the instance and its named
volumes across remaining pools, including when the original pool was removed.

The final `destroy-devlab` task runs after registry cleanup. It retires workshop
Compose groups whose FMDS mounts identify a selected worker, clears their
forwarding rules, removes the dedicated rack build directory and its Incus
imports, checks the staged DPF configuration and removes management state.
The final task also retires the default-project images pinned in the destroy
router and management configuration, including their aliases. For a retired
migration or other historical site image, add its full fingerprint to the site
profile under `destroy-devlab.retire_image_fingerprints`. The generated README
lists the selected fingerprints. Cleanup checks all projects for instances and
snapshots using those images and stops if any are still in use. An already
absent fingerprint is safe to retry. Warm destroy retains these images.

For the next deployment, use a reproducible router image source and the
management `image_build` recipe, or reimport the exact pinned inputs.
Resume a failed final task from its checkpoint.

For installations that used the older shared `~/.cache/dsx/devlab-rack` cache,
copy `payload.results.DeployDevlab.rack_images` from the matching deploy
checkpoint into `destroy-devlab.legacy_rack_images` in the teardown profile.
Match the checkpoint's host, site ID, remote root and management deployment ID.
Check older reports for the same deployment if it went through warm cycles.
Use the corresponding role, registry digest and fingerprint to retire its
legacy archives and imports. For earlier incomplete attempts on that site, add
the verified imported image fingerprints from their installer logs to
`destroy-devlab.retire_image_fingerprints`. Match them to local role receipts
and the selected registry. Full destroy also removes the native Scout media,
runtime source archive and publication receipt that match the selected legacy
role build inputs. Verify their absence before the next deployment.
Check qualification receipts for optional
workshop services and compare those exact projects, networks and volumes with
the host. Resolve externally staged site build directories against install
evidence. Report any unexplained residue before counting a clean run.

Verify the deployment root, rack cache, management UUID directory, registry
container and volume, and both builders including their BuildKit state volumes
are absent on the SSH target. The operator's local report is the audit record.
Only warm destroy permits retention of deployment-owned caches.
