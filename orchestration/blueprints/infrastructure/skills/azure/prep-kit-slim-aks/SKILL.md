---
name: prep-kit-slim-aks
description: Use this skill when the user invokes /prep-kit-slim-aks or asks to prepare the kit-slim chart for AKS public deployment with a LoadBalancer service and Azure load balancer annotations.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

## Dante Kit Slim Alignment

Dante's `deploy-slim-kit-task` renders its embedded Kit Slim chart with a per-instance `ClusterIP` service and a per-instance `NodePort` service by default. The chart uses `ngc-secret` as the image pull secret, exposes media as UDP port 80 targeting 47998, signaling as TCP port 443 targeting 49200, and health as TCP port 8080. Public LoadBalancer workflows must preserve that streaming port layout when adapting the chart for EKS or AKS.

For mixed MIG, set Dante workflow fields such as `tasks.deploy-slim-kit-task.gpu_resource_name` or `tasks.deploy-okas.bootstrap.app_manifests.profile_gpu_resource_name` to Kubernetes allocatable resource names from node status, for example `nvidia.com/mig-1g.24gb` or `nvidia.com/mig-2g.48gb`. The `+gfx` suffix can appear in GPU Operator MIG profile configuration to indicate graphics support, but it is not part of the Kubernetes resource name requested by workloads.

For AKS workflows, explicitly ask for the Azure resource group and AKS cluster, run `az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing`, and verify available GPU or MIG resources from node allocatable output before selecting `gpu_resource_name`.

Prepare a deployable AKS chart with a `LoadBalancer` service and Azure load balancer annotations.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

Assume the user already has an Azure resource group name and an AKS cluster running.

## Required behavior

### Step 1 — Ask for AKS context

Ask:

1. `Azure resource group name?`
2. `AKS cluster name?`

Set AKS context:

```bash
az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing
kubectl get nodes
```

### Step 2 — Ask about TLS

Ask:
`Use TLS for signaling? (yes/no, default: no)`

Port layout is fixed to match Dante's embedded Kit Slim chart:

| Service | Public service port | Target pod port |
| ------- | ------------------- | --------------- |
| Signaling | TCP/443 | 49200 |
| Media | UDP/80 | 47998 |
| Health | TCP/8080 | 8080 |

### Step 3 — Verify and copy chart

1. Verify source chart exists at `./vendor/kit-slim/Chart.yaml`.
   - If you are running from a Dante checkout and `./vendor/kit-slim` is missing, you may seed the scratch workspace from Dante's bundled chart:
     ```bash
     mkdir -p ./vendor
     cp -R <dante-repo>/src/dante/tasks/deploy_slim_kit_task/chart ./vendor/kit-slim
     ```
   - If neither path exists, stop with:
     `Source chart not found at ./vendor/kit-slim. Add it before running this skill.`
2. Create prepared chart directory at `./vendor/prep-kit-slim-aks` by copying `./vendor/kit-slim`.

### Step 4 — Modify chart for LoadBalancer exposure

- Keep labels/selectors aligned with existing deployment selectors.
- Add `service.type: LoadBalancer` defaults.
- Add annotation support under values, then apply annotations in service metadata.

### Step 5 — Apply AKS annotations

Use these default AKS annotations:

- `service.beta.kubernetes.io/azure-load-balancer-health-probe-request-path: "/"`
- `service.beta.kubernetes.io/azure-load-balancer-tcp-idle-timeout: "30"`

### Step 6 — Set service ports

Use Dante's fixed Kit Slim streaming layout:

```yaml
- port: 443
  protocol: TCP
  name: signaling
  targetPort: 49200
- port: 80
  protocol: UDP
  name: media
  targetPort: 47998
- port: 8080
  protocol: TCP
  name: health
  targetPort: 8080
```

### Step 7 — Render check

```bash
helm template kit-slim-prep ./vendor/prep-kit-slim-aks
```

Must pass without errors.

### Step 8 — Return results

Return the list of changed files, the TLS mode chosen, and a short success confirmation.

## Expected chart updates in `./vendor/prep-kit-slim-aks`

- `values.yaml`
  - Add:
    - `service.type` (default `LoadBalancer`)
    - `service.annotations` map containing AKS defaults above
- service template(s)
  - Ensure service `spec.type` uses `{{ .Values.service.type }}`
  - Ensure metadata includes:
    - `annotations:`
    - `{{- toYaml .Values.service.annotations | nindent 4 }}`
  - Ports per Step 5

## Guardrails

- Never deploy from `./vendor/kit-slim` directly for AKS public access; use `./vendor/prep-kit-slim-aks`.
- Keep this action idempotent (safe to run multiple times).
