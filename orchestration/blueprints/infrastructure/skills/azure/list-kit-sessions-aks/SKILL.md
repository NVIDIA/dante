---
name: list-kit-sessions-aks
description: Use this skill when the user invokes /list-kit-sessions-aks or asks to list active kit streaming sessions and their IP addresses via the kit-session-api service on AKS.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

List all active kit streaming sessions by calling `GET /sessions` on the kit-session-api service on AKS.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

Assume the user already has an Azure resource group name and an AKS cluster running.

## Required behavior

### Step 1 — Ask for AKS context

1. `Azure resource group name?`
2. `AKS cluster name?`

Set AKS context:
```bash
az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing
kubectl get nodes
```

### Step 2 — Ask for namespace

1. `Service namespace? (default: kit-session-api)`
2. `Session workload namespace to query? (default: kit-sessions)`

### Step 3 — Resolve service endpoint

```bash
kubectl get svc kit-session-api -n <namespace> \
  -o jsonpath='{.spec.type} {.status.loadBalancer.ingress[0].hostname}'
```

- If type is `LoadBalancer` and hostname is set: use `http://<hostname>:8000` directly.
- Otherwise: start a port-forward:
  ```bash
  kubectl port-forward svc/kit-session-api -n <namespace> 18000:8000 &
  echo $!
  ```
  Use `http://localhost:18000`. Capture the PID to kill after the call.

### Step 4 — Call the API

```bash
curl -s "<endpoint>/sessions?namespace=<session-namespace>"
```

### Step 5 — Cleanup and return

If port-forward was started, kill it:
```bash
kill <PF_PID>
```

Format and print the response as a table:

**Releases:**
```
NAME            STATUS    UPDATED
<name>          deployed  <timestamp>
```

**Services (with LB endpoints):**
```
SERVICE              HOSTNAME                          SIGNALING   MEDIA
kit-clusterip-1      abc123.elb.us-west-2.amazonaws.com  80         443
```

If no releases exist: `No active sessions.`

## Inputs

- `service-namespace` (default: `kit-session-api`)
- `session-namespace` (default: `kit-sessions`)
