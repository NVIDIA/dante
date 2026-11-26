# Bundled Dante Skills

Dante bundles AWS, Azure, DSX, and provider-agnostic agent skills under `src/skills`:

- `src/skills/aws` for AWS and EKS workflows.
- `src/skills/azure` for Azure and AKS workflows.
- `src/skills/dsx` for DSX and NICo workflows.
- `src/skills/csp` for provider-agnostic cloud workflows.

The `manage-ec2-test-environment` skill manages independent EC2 hosts for
modeled NICo/DPF tests. Follow the
[EC2 test environment guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/docs/guides/ec2-test-environment.md) for cloud lifecycle and
workload preparation.

The DSX collection includes `generate-dsx-workspace` for full deployment,
full or warm teardown, separate destroy/deploy plans and checkpoint resume.
It keeps runtime artifacts under each `reports/<run-id>/` directory and
generates a workspace README with the selected workflow's launch instructions.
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

## DSX Workspaces

Use `/generate-dsx-workspace` for the full NICo, RMS, StratumSIM, DPF and
modeled vmctl stack. Follow the [DSX workflow guide](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/dsx/DSX_WORKSPACE.md)
for verified inputs, target requirements, generation and execution.

| Prompt | Workflow |
| --- | --- |
| Do a full DSX deploy workflow on `<remote-host>`. | `deploy-dsx-full` in `deploy-dsx-full.yaml` |
| Do a full DSX destroy workflow on `<remote-host>`. | `destroy-dsx-full` in `destroy-dsx-full.yaml` |
| Do a DSX warm destroy workflow on `<remote-host>`. | `destroy-dsx-warm` in `destroy-dsx-warm.yaml` |
| Do a DSX warm destroy and DSX full deploy on `<remote-host>`. | Separate warm-destroy and full-deploy workflows |
| Do a DSX full destroy and DSX full deploy on `<remote-host>`. | Separate full-destroy and full-deploy workflows |
| Do a full DSX resume workflow on `<remote-host>`. | Resume the existing interrupted workflow |

The target can be any host meeting the selected profile's requirements. The
suffix is optional when the selected workspace already identifies it. The
current full-deploy profile requires ARM64 Linux, MicroK8s and KVM/vhost-vsock.
Show the generated task list before launching. A combined request generates
`dsx-plan.json`; deploy starts only after the separate destroy succeeds and
resource checks pass. Generation itself does not launch either workflow.

The generated README includes engine-owned recovery commands: `--resume`
continues the latest compatible incomplete run, while
`--resume-report <run-id> --resume-from <task>[#occurrence]` selects an exact
boundary. Preserve the existing run's recorded names and graph when resuming.

The [NICo component guide](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/dsx/NICO_MICROK8S_WORKSPACE.md)
and [NICo/DPF component guide](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/dsx/NICO_DPF_WORKSPACE.md)
retain the existing component profiles for compatibility. Their saved names
and backend-specific configuration keys are unchanged; full-stack requests
use the DSX skill.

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
