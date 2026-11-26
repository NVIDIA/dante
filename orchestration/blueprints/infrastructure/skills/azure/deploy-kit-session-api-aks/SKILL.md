---
name: deploy-kit-session-api-aks
description: Use this skill when the user invokes /deploy-kit-session-api-aks or asks to deploy the kit-session-api Helm chart to AKS.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

Deploy the kit-session-api Helm chart to AKS after validating prerequisites.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

Assume the user already has an Azure resource group name and an AKS cluster running.

## Required behavior

### Step 1 — Ask for AKS context and namespace

Ask:
1. `Azure resource group name?`
2. `AKS cluster name?`
3. `Namespace? (default: kit-session-api)`
4. `Session workload namespace for created sessions? (default: kit-sessions)`

Set AKS context and validate access:
```bash
az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing
kubectl get nodes
```

### Step 2 — Validate prerequisites

1. Validate the chart exists:
   - `./kit-session-api/chart/Chart.yaml`
   - If missing: `Chart not found at ./kit-session-api/chart. Run /generate-kit-session-api-aks first.`

2. Ensure the `ngc-secret` image pull secret exists in the target namespace:
   - `kubectl get secret ngc-secret -n <namespace>`
   - If missing, ask the user for their NGC API key, then create it:
     ```bash
     kubectl create secret docker-registry ngc-secret \
       --namespace <namespace> \
       --create-namespace \
       --docker-server=nvcr.io \
       --docker-username='$oauthtoken' \
       --docker-password=<ngc-api-key>
     ```
   - Do not proceed until the secret exists.

### Step 3 — Ask for image

`Image to deploy? (default: kit-session-api:latest)`

### Step 4 — Deploy with Helm

```bash
helm upgrade --install <release> ./kit-session-api/chart \
  --namespace <namespace> --create-namespace --wait \
  --set image=<image> \
  --set kitNamespace=<session-namespace>
```

### Step 5 — Return results

Return:
- release name
- namespace
- image deployed
- helm status summary

## Inputs

- `release` (default: `kit-session-api`)
- `namespace` (default: `kit-session-api`)
- `image` (default: `kit-session-api:latest`)
- `session-namespace` (default: `kit-sessions`)
- optional extra values (`-f`, `--set`) as caller-provided overrides

## Guardrails

- Fail fast with actionable messages for missing prerequisites.
- Do not proceed past Step 2 if any prerequisite check fails.
