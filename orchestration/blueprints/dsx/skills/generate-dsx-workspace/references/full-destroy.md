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
