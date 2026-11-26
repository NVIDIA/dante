---
name: deploy-kit-slim-aks
description: Use this skill when the user invokes /deploy-kit-slim-aks or asks to deploy the prepared kit-slim chart to AKS with a public LoadBalancer service.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

## Dante Kit Slim Alignment

Dante's `deploy-slim-kit-task` renders its embedded Kit Slim chart with a per-instance `ClusterIP` service and a per-instance `NodePort` service by default. The chart uses `ngc-secret` as the image pull secret, exposes media as UDP port 80 targeting 47998, signaling as TCP port 443 targeting 49200, and health as TCP port 8080. Public LoadBalancer workflows must preserve that streaming port layout when adapting the chart for EKS or AKS.

For mixed MIG, set Dante workflow fields such as `tasks.deploy-slim-kit-task.gpu_resource_name` or `tasks.deploy-okas.bootstrap.app_manifests.profile_gpu_resource_name` to Kubernetes allocatable resource names from node status, for example `nvidia.com/mig-1g.24gb` or `nvidia.com/mig-2g.48gb`. The `+gfx` suffix can appear in GPU Operator MIG profile configuration to indicate graphics support, but it is not part of the Kubernetes resource name requested by workloads.

For AKS workflows, explicitly ask for the Azure resource group and AKS cluster, run `az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing`, and verify available GPU or MIG resources from node allocatable output before selecting `gpu_resource_name`.

Deploy the prepared kit-slim chart to AKS only after validating prerequisites.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

Assume the user already has an Azure resource group name and an AKS cluster running.

## Required behavior

### Step 1 — Ask for AKS context and namespace

Ask:
1. `Azure resource group name?`
2. `AKS cluster name?`
3. `Namespace to deploy into? (default: omniverse)`

Then set kube context:
```bash
az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing
kubectl get nodes
```

### Step 2 — Validate prerequisites

1. Validate prepared chart exists:
   - `./vendor/prep-kit-slim-aks/Chart.yaml`
   - If missing: `Prepared chart not found at ./vendor/prep-kit-slim-aks. Run /prep-kit-slim-aks first.`
2. Ensure the `ngc-secret` image pull secret exists in the target namespace:
   - `kubectl get secret ngc-secret -n <namespace>`
   - If missing, ask the user for their NGC API key, then create it:
     ```bash
     kubectl create secret docker-registry ngc-secret \
       --namespace <namespace> \
       --docker-server=nvcr.io \
       --docker-username='$oauthtoken' \
       --docker-password=<ngc-api-key>
     ```
   - The Docker username must be the literal string `$oauthtoken`. Do not escape it as `\$oauthtoken`; that creates an invalid pull secret and can produce `401 Unauthorized`.
   - If a pull fails with `401 Unauthorized` or `403 Forbidden`, inspect the secret structure without printing the password:
     ```bash
     kubectl get secret ngc-secret -n <namespace> -o jsonpath='{.data.\.dockerconfigjson}' \
       | base64 -d \
       | python3 -c 'import json,sys; d=json.load(sys.stdin); print({s: {"username": v.get("username"), "has_password": bool(v.get("password")), "has_auth": bool(v.get("auth"))} for s,v in d.get("auths",{}).items()})'
     ```
   - Do not proceed until the secret exists.

### Step 3 — Ask for TLS mode

Dante's Kit Slim service ports are fixed: signaling is TCP/443, media is UDP/80, and health is TCP/8080. Do not infer TLS mode from the service port. Ask:

`Enable Envoy TLS for signaling? (yes/no, default: no)`

If yes, proceed to Step 4 and pass `--set enableEnvoyTLS=true` with certificate files. If no, skip to Step 5.

### Step 4 — Generate self-signed TLS certificate (TLS mode only)

```bash
openssl req -x509 -nodes -days 365 -newkey rsa:2048 \
  -keyout /tmp/kit-slim-tls.key \
  -out /tmp/kit-slim-tls.crt \
  -subj "/CN=kit-slim-aks"
```

These will be passed to Helm in Step 7.

### Step 5 — Destroy existing release if present

Check whether the release already exists:
```bash
helm status <release> -n <namespace>
```

If it exists, uninstall it before proceeding:
```bash
helm uninstall <release> -n <namespace> --wait
```

This ensures a clean install rather than an upgrade, which avoids state drift from previous deployments.

### Step 6 — Calculate per-GPU memory

Query GPU node memory and GPU count to determine the kit-app memory request:

```bash
kubectl get nodes -o json | python3 -c "
import json, sys
nodes = json.load(sys.stdin)['items']
gpu_nodes = [(n['status']['allocatable'].get('nvidia.com/gpu','0'),
              n['status']['allocatable']['memory']) for n in nodes
             if int(n['status']['allocatable'].get('nvidia.com/gpu','0')) > 0]
gpus = int(gpu_nodes[0][0])
mem_gi = int(gpu_nodes[0][1].replace('Ki','')) / 1024 / 1024
per_gpu = int((mem_gi - 12) / gpus)
print(f'{per_gpu}Gi')
"
```

Capture the result as `<kit-memory>`. If the command fails (no GPU nodes found), default to `24Gi` and warn the user.

For AKS smoke validation only, if the user explicitly asks to exercise the LoadBalancer and stream path without GPU scheduling, and node allocatable output has no `nvidia.com/gpu` or MIG resources:

- Do not configure MIG.
- Set `gpuResourceQuantity=0`.
- Patch only the prepared scratch chart at `./vendor/prep-kit-slim-aks` so GPU requests/limits are omitted when `gpuResourceQuantity` is `"0"`.
- If the cluster has no `nvidia` `RuntimeClass`, patch only the prepared scratch chart so `runtimeClassName` is omitted when `.Values.runtimeClassName` is empty, and add `runtimeClassName: ""` to values.
- Clearly report this as a smoke-test path, not a production GPU deployment.

### Step 7 — Deploy with Helm

Ask the user for the image if not already known.
Default image: `nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1`

**No TLS:**
```bash
helm upgrade --install <release> ./vendor/prep-kit-slim-aks \
  --namespace <namespace> --create-namespace --wait \
  --set image=<image> \
  --set kitMemory=<kit-memory>
```

**AKS smoke validation without GPU request:**
```bash
helm upgrade --install <release> ./vendor/prep-kit-slim-aks \
  --namespace <namespace> --create-namespace --wait \
  --set image=<image> \
  --set kitMemory=24Gi \
  --set gpuResourceQuantity=0
```

**TLS:**
```bash
helm upgrade --install <release> ./vendor/prep-kit-slim-aks \
  --namespace <namespace> --create-namespace --wait \
  --set image=<image> \
  --set kitMemory=<kit-memory> \
  --set enableEnvoyTLS=true \
  --set-file tlsCert=/tmp/kit-slim-tls.crt \
  --set-file tlsKey=/tmp/kit-slim-tls.key
```

### Step 8 — Return results

Return:
- release name
- namespace
- TLS mode (yes/no)
- helm status summary

## Inputs

- `release` (default: `kit-slim-aks`)
- `namespace` (default: `omniverse`)
- `image` (default: `nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1`)
- optional extra values (`-f`, `--set`) as caller-provided overrides

## Guardrails

- Fail fast with actionable messages for missing prerequisites.
- Never deploy from `./vendor/kit-slim` directly; use `./vendor/prep-kit-slim-aks`.
