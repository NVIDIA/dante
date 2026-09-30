# Bundled Dante Skills

Dante bundles AWS, Azure, DSX, and provider-agnostic agent skills under `src/skills`:

- `src/skills/aws` for AWS and EKS workflows.
- `src/skills/azure` for Azure and AKS workflows.
- `src/skills/dsx` for DSX and NICo workflows.
- `src/skills/csp` for provider-agnostic cloud workflows.

The development-only `manage-ec2-test-environment` skill manages independent
EC2 hosts for modeled NICo/DPF tests. Follow the
[EC2 test environment guide](ec2-test-environment.md) for cloud lifecycle and
workload preparation. This skill and its integration stay on `dev` and are
excluded from promotion to `main`.

The DSX collection also includes
`generate-nico-microk8s-workspace`, which creates the three canonical
NICo/MicroK8s workflow files and keeps runtime artifacts under each
`reports/<run-id>/` directory. It also copies the complete workspace README.
The generated YAML owns stable runtime settings such as execution mode,
Visualizer enablement/bind/port, and `block_on_exit`; Docker commands retain
only container concerns such as mounts, credential files, host port
publication, image, and container name.

The old task-local copies under `src/dante/tasks/deploy_slim_kit_task/skills` are deprecated forwarding notes. Update the canonical files under `src/skills` when Dante task behavior changes so the skill guidance and task implementation stay aligned.

## Discover And Export

Use the Dante CLI to find and export bundled skills:

```bash
dante skills path
dante skills list
dante skills export --dest ./dante-skills
```

Export one skill collection by passing its name. Use `--workspace` when the
destination is a Dante workspace; Dante writes the collection under that
workspace's `skills/` directory.

```bash
dante skills export nemoclaw --workspace /out/workspace
```

This creates:

```text
/out/workspace/skills/nemoclaw/exercise-nemoclaw-workflows/
```

Container images set `DANTE_SKILLS_DIR=/dante/src/skills`. Local builds resolve the repo tree automatically when run from the Dante checkout or from `src/dante/dante`.

## Maintenance Rules

Every skill directory must include `SKILL.md`. Optional agent metadata can live at `agents/openai.yaml`. Validation checks require `name` and `description` frontmatter, parse optional `agents/openai.yaml`, reject duplicate skill names, and guard against stale MIG examples such as `gpu.Mig` or using `+gfx` in Kubernetes workload resource request names.

## NICo MicroK8s Workspace

Use `/generate-nico-microk8s-workspace` to create or normalize a NICo
workspace. It generates only:

```text
dante-deploy-nico-microk8s.yaml
dante-destroy-nico-microk8s.yaml
dante-nico-microk8s.yaml
```

The bundled `scripts/generate_workspace.py` requires a logical workspace name,
such as `nico-workspace-1` or `nico-workspace-2`. It renders Docker container names as
`dante-local-run-<workspace-name>` and keeps a selected Visualizer port aligned
across all three YAML files, Docker port publication, and README links. The
default output is `$HOME/<workspace-name>`; `--output` accepts an
explicit destination when needed.

Use `--dpf` to generate a NICo deployment with DPF and 13 VMs on existing single-node
MicroK8s. The default `--no-dpf` keeps the normal NICo workflow. Both choices
produce the same three filenames and workflow names, with a matching README.

| Generator option | Default | Description |
| --- | --- | --- |
| `--dpf` / `--no-dpf` | `--no-dpf` | Enable the modeled DPF deployment. |
| `--dpf-host-arch` | `arm64` | Target architecture: `arm64` selects `images-arm64`; `amd64` selects `images-all` to include x86 host PXE artifacts. DPF preparation builds the modeled ARM firmware. |

For example, add `--dpf --dpf-host-arch arm64` to the generator command.
DPF uses exactly three managed hosts. It requires the VM lifecycle and retains
MicroK8s, the registry, images, source checkouts, and VM runtime during cleanup.
Clean up with the existing
workspace before regenerating it for the other profile.

The generated README includes engine-owned workflow recovery commands:
`--resume` continues the latest compatible incomplete run, while
`--resume-report <run-id> --resume-from <task>[#occurrence]` selects and rewinds
an exact boundary. The generator does not add resume configuration to the YAML;
individual NICo tasks remain responsible for idempotency when rerun.

The deploy and combined workflows export the Lens kubeconfig to
`reports/<run-id>/kubeconfig/nico-microk8s.yaml`. Logs, diagnostics,
and analysis stay under the same run directory. The normal NICo workflows
explicitly build and registry-check the fixed-`linux/amd64` Machine-a-Tron
image, deploy a ten-instance `nico-mat` simulator fleet, and include that
namespace in diagnostics and validation. They disable the redundant root
`dante-actions.jsonl` directly in DANTE configuration.

Run IDs use only
`YYYY-MM-DD_HH-MM-SS-<16 lowercase ASCII letters or digits>`; the skill never
adds stage or hardware prefixes.

When updating skills, compare the guidance with the current Dante tasks they reference, especially:

- `deploy-slim-kit-task`, which renders the embedded Kit Slim chart.
- `deploy-okas`, which generates OKAS values and ApplicationProfile resources.
- `deploy-gpu-operator`, which reports MIG allocatable resources after GPU Operator setup.

For Kit Slim, Dante's embedded chart uses `ngc-secret` as the image pull secret. It renders per-instance `ClusterIP` and `NodePort` services by default. The streaming port layout is media on UDP port 80 targeting 47998, signaling on TCP port 443 targeting 49200, and health on TCP port 8080.

## MIG Guidance

For mixed MIG, workloads must request Kubernetes allocatable resource names reported by the node, for example:

```yaml
gpu_resource_name: nvidia.com/mig-1g.24gb
```

Other valid examples include `nvidia.com/mig-2g.48gb` when that resource appears in node allocatable output. The `+gfx` suffix can appear in GPU Operator MIG profile configuration to indicate graphics support, but it is not part of the Kubernetes resource name requested by workloads.

Verify resources before selecting a value:

```bash
kubectl describe node <gpu-node> | grep -A20 Allocatable
```

## AWS/EKS Kit Slim Workflow

Use the bundled AWS skills for a public EKS Kit Slim workflow:

```text
/prep-kit-slim-eks
/deploy-kit-slim-eks
/validate-kit-slim-eks
```

For mixed MIG, verify the allocatable resource and set the Dante workflow resource request to the Kubernetes name:

```yaml
tasks:
  deploy-slim-kit-task:
    gpu_resource_name: nvidia.com/mig-1g.24gb
```

## Azure/AKS Kit Slim Workflow

Use the bundled Azure skills for a public AKS Kit Slim workflow:

```text
/prep-kit-slim-aks
/deploy-kit-slim-aks
/validate-kit-slim-aks
```

The AKS skills must ask explicitly for the Azure resource group and AKS cluster before running:

```bash
az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing
kubectl describe node <gpu-node> | grep -A20 Allocatable
```

Choose `gpu_resource_name` from the GPU or MIG resources shown in node allocatable output.
