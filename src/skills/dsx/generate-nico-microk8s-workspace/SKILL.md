---
name: generate-nico-microk8s-workspace
description: Generate a DANTE NICo workspace for DPF with the official NVIDIA BFB on ARM64 MicroK8s, or the separate StratumSIM-only workflow.
---

# Generate NICo MicroK8s Workspace

Generate from a Dante checkout. The VM deployment uses DPF, an unchanged
checksum-pinned NVIDIA BFB, and the virtual-board flavor. It creates three host/DPU
pairs, their six BMCs, and one ToR. DPF owns DPU installation and services.

For a named NGC bundle, first follow [use-ngc-bundle](../use-ngc-bundle/SKILL.md).
Preserve the requested tag and use the completed manifest's exact references and
compatible source inputs. The VM disk catalog contains five ARM64 images:
`host-blank`, `host-os`, `dpu-target`, `fabric`, and `bmc-arm64`.

For the separate simulator workflow, read
[StratumSIM-only workspaces](references/stratumsim.md) and pass
`--stratumsim-only`. Its two YAML files and simulator prerequisites remain
separate from the VM deployment.

## Prepare the host

Follow the host bootstrap in
`docs/examples/dsx/NICO_MICROK8S_WORKSPACE.md` and the DPF prerequisites in
`docs/examples/dsx/NICO_DPF_WORKSPACE.md`. Use an ARM64 KVM host with an existing
single-node MicroK8s cluster, Docker, Buildx, Helmfile, SSH, and passwordless sudo
for key-only access. Reuse a working SSH key; never overwrite or copy private
keys into the workspace. Read `docs/examples/dsx/NICO_SPARK_LOCAL.md` when the
runner and deployment are on the same Spark.

## Generate

Resolve checkout, workspace, and SSH key paths to absolute paths. Keep the
logical workspace name independent of the target hostname.

```bash
python3 src/skills/dsx/generate-nico-microk8s-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --output "$HOME/nico-workspace-2" \
  --workspace-name nico-workspace-2 \
  --target-host spark3 \
  --remote-user dt-admin \
  --ssh-key-path "$HOME/.ssh/id_ed25519" \
  --repository https://github.com/NVIDIA/infra-controller.git \
  --revision main \
  --visualizer-port 8889 \
  --openapi-port 8092 \
  --kubernetes-proxy-port 18002
```

The default emits exactly these VM workflow YAMLs and a README:

| File | Workflow |
| --- | --- |
| `dante-deploy-nico-microk8s.yaml` | `deploy-nico-microk8s` |
| `dante-destroy-nico-microk8s.yaml` | `destroy-nico-microk8s` |
| `dante-nico-microk8s.yaml` | `deploy-and-destroy-nico-microk8s` |

`--full-stack` selects the existing combined DSX application template instead.
Use `--force` only to refresh the selected workspace files. Preserve its `.env`
and unrelated files. Store credentials in the protected `.env`, outside YAML.

## Runtime and validation

Persist `global.block_on_exit: always` and `global.visualizer.enabled: true` in
all workspace YAMLs. For Docker bridge networking, bind the Visualizer to
`0.0.0.0` inside the container and publish its YAML port on host `127.0.0.1`.
Keep the target hostname routable from the runner for SSH and registry access.

Validate a separate copy with `global.exec_mode: dry-run` and
`tofu.iac_directory: <absolute-checkout>/iac`. Use the generated README's commands
for live deployment and teardown. Passing generation or dry-run checks does not
establish a live deployment.

Each orchestrator remains one workflow task. `--resume` uses the latest
compatible incomplete run; `--resume-report <run-id> --resume-from <task>` selects
an exact task boundary. Rerunning resumes that task from its beginning. Preserve
the recorded task order and rely on each stage's idempotency.
