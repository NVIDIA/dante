---
name: deploy-kit-session-api
description: Use this skill when the user invokes /deploy-kit-session-api or asks to deploy the kit-session-api Helm chart to EKS.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

Deploy the kit-session-api Helm chart to EKS after validating prerequisites.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

## Required behavior

### Step 1 — Ask for namespace

`Namespace? (default: kit-session-api)`

### Step 2 — Validate prerequisites

1. Validate kubectl access:
   - `kubectl get nodes`
   - If it fails: `kubectl access check failed. Verify your kubeconfig and cluster connectivity before deploying.`

2. Validate AWS Load Balancer Controller exists:
   - `kubectl get deployment aws-load-balancer-controller -n kube-system`
   - If missing: `AWS Load Balancer Controller is not installed. Install it before deploying this chart.`

3. Validate the chart exists:
   - `./kit-session-api/chart/Chart.yaml`
   - If missing: `Chart not found at ./kit-session-api/chart. Run /generate-kit-session-api first.`

4. Ensure the `ngc-secret` image pull secret exists in the target namespace:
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
  --set image=<image>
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
- optional extra values (`-f`, `--set`) as caller-provided overrides

## Guardrails

- Fail fast with actionable messages for missing prerequisites.
- Do not proceed past Step 2 if any prerequisite check fails.
