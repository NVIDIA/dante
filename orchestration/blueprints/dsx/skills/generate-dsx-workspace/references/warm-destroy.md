# DSX warm teardown

Use `--warm-dsx-destroy` (alias `--warm-destroy`) for
`destroy-dsx-warm.yaml`, workflow `destroy-dsx-warm`. Resolve the existing
deployment's target, identity, root, component names and SSH access first.
The generator uses the canonical warm template; it does not rewrite a full
destroy workspace or remove stages by hand.

The task order is:

1. `destroy-nico`, application phase: stop NICo callers and deregister machines.
2. `destroy-stratum-sim`.
3. `destroy-rms`.
4. `destroy-nico`, infrastructure phase: remove prerequisites/DPF, databases/PVs,
   modeled VMs and their network attachments, while retaining host inputs.

| Resource | Warm teardown |
| --- | --- |
| NICo/RMS/StratumSIM/DPF workloads and modeled VM guests | Removed. |
| Application databases and managed PVs | Removed by prerequisite cleanup; warm is not database retention. |
| MicroK8s installation and cluster | Retained without reset. |
| Registry container and data volume | Retained. |
| Source checkouts, tagged images, NICo and DPF build caches | Retained. |
| VM image workspace/disks, daemon, host dependencies and ownership markers | Retained for rebuild/redeployment. |

| Argument | Meaning |
| --- | --- |
| `--warm-dsx-destroy` / `--warm-destroy` | Select this separate warm teardown. |
| `--full-destroy-root` | Required existing root `/home/<remote-user>/nico/<deployment>`; shared cleanup-root parameter. |
| `--workspace-name` | Existing deployment identity, matching site and OpenAPI names. |
| `--cleanup-stratum-namespace`, `--cleanup-stratum-name` | Existing simulator namespace/instance. |
| `--cleanup-rms-namespace`, `--cleanup-rms-release` | Existing RMS namespace/release. |
| Standard target, user, key, output and port arguments | Host-specific workspace configuration. |

Build-cache names are not required because warm teardown keeps both builders.
Ownership, caller-detachment and failure checks remain enabled. For a following
deployment use the combined route in [Redeployment](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/redeploy.md); a warm-only
request does not also deploy.

```bash
python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --workspace-name dsx-lab --target-host remote-host.example \
  --remote-user operator --output /tmp/dsx-warm-destroy \
  --warm-dsx-destroy --full-destroy-root /home/operator/nico/dsx-lab
```
