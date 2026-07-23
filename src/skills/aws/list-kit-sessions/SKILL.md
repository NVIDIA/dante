---
name: list-kit-sessions
description: Use this skill when the user invokes /list-kit-sessions or asks to list active kit streaming sessions and their IP addresses via the kit-session-api service.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

List all active kit streaming sessions by calling `GET /sessions` on the kit-session-api service.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

## Required behavior

### Step 1 — Ask for namespace

`Namespace? (default: kit-session-api)`

### Step 2 — Resolve service endpoint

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

### Step 3 — Call the API

```bash
curl -s <endpoint>/sessions
```

### Step 4 — Cleanup and return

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
