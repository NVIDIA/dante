---
name: create-kit-session
description: Use this skill when the user invokes /create-kit-session or asks to create/deploy a new kit streaming session via the kit-session-api service.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

Create a new kit streaming session by calling `POST /sessions` on the kit-session-api service.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

## Required behavior

### Step 1 — Ask for inputs

1. `Namespace? (default: kit-session-api)`
2. `Session name? (default: kit-session)`
3. `Image? (default: nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1)`

### Step 2 — Resolve service endpoint

```bash
kubectl get svc kit-session-api -n kit-session-api \
  -o jsonpath='{.spec.type} {.status.loadBalancer.ingress[0].hostname}'
```

- If type is `LoadBalancer` and hostname is set: use `http://<hostname>:8000` directly.
- Otherwise: start a port-forward:
  ```bash
  kubectl port-forward svc/kit-session-api -n kit-session-api 18000:8000 &
  echo $!
  ```
  Use `http://localhost:18000`. Capture the PID to kill after the call.

### Step 3 — Call the API

```bash
curl -s -X POST <endpoint>/sessions \
  -H "Content-Type: application/json" \
  -d '{"name": "<name>", "image": "<image>"}'
```

### Step 4 — Cleanup and return

If port-forward was started, kill it:
```bash
kill <PF_PID>
```

Print the response. On success (HTTP 201):
```
Session created.
Release:   <name>
Namespace: <namespace>
Status:    deployed
```

On error, show the error body and stop.

## Inputs

- `name` (default: `kit-session`)
- `image` (default: `nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1`)
- `service-namespace` (default: `kit-session-api`)
