---
name: build-kit-session-api
description: Use this skill when the user invokes /build-kit-session-api or asks to build the kit-session-api Docker image.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

Build the kit-session-api Docker image from the project root.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

If Docker is not available locally, fall back to building via a Kaniko Job on the cluster.

## Required behavior

### Step 1 — Verify prerequisites

1. Check `./kit-session-api/Dockerfile` exists. If not: `Run /generate-kit-session-api first.`
2. Check `./vendor/prep-kit-slim-eks/Chart.yaml` exists. If not: `Run /prep-kit-slim-eks first — the Dockerfile bakes the chart in at build time.`

### Step 2 — Ask for image tag

`Image tag to build? (e.g. myrepo/kit-session-api:latest)`

### Step 3 — Detect Docker

```bash
command -v docker >/dev/null 2>&1
```

- **If Docker is present**: proceed to Step 4 (local build).
- **If Docker is absent**: proceed to Step 5 (Kaniko cluster build).

---

### Step 4 — Local Docker build

Run from the **project root** (not from `./kit-session-api/`) so the build context includes `./vendor/prep-kit-slim-eks`:

```bash
docker build -f kit-session-api/Dockerfile -t <image-tag> .
```

Stream output to the user as it runs.

On success, go to Step 7. On failure, show the last 20 lines of build output and stop.

---

### Step 5 — Kaniko cluster build (no Docker fallback)

#### 5a — Validate cluster access

```bash
kubectl get nodes
```

If this fails: `kubectl access check failed. Verify your kubeconfig before building.`

#### 5b — Ensure registry secret exists

```bash
kubectl get secret ngc-secret -n kaniko-build 2>/dev/null
```

If missing, ask the user for their NGC API key, then create it:

```bash
kubectl create secret docker-registry ngc-secret \
  --namespace kaniko-build \
  --create-namespace \
  --docker-server=nvcr.io \
  --docker-username='$oauthtoken' \
  --docker-password=<ngc-api-key>
```

#### 5c — Package build context

```bash
tar -czf /tmp/kit-session-api-context.tar.gz \
  --exclude='.git' \
  -C . \
  kit-session-api/Dockerfile \
  kit-session-api \
  vendor/prep-kit-slim-eks
```

#### 5d — Create PVC and copy context in

```bash
kubectl apply -n kaniko-build -f - <<EOF
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: kaniko-context
spec:
  accessModes: [ReadWriteOnce]
  resources:
    requests:
      storage: 2Gi
EOF
```

Spin up a helper pod to receive the tarball:

```bash
kubectl run kaniko-context-loader \
  --namespace kaniko-build \
  --image=busybox \
  --restart=Never \
  --command -- sh -c "mkdir -p /workspace && sleep 3600" \
  --overrides='{"spec":{"volumes":[{"name":"ctx","persistentVolumeClaim":{"claimName":"kaniko-context"}}],"containers":[{"name":"kaniko-context-loader","volumeMounts":[{"name":"ctx","mountPath":"/workspace"}]}]}}'
```

Wait for the pod to be running, then copy:

```bash
kubectl wait pod/kaniko-context-loader -n kaniko-build --for=condition=Ready --timeout=60s
kubectl cp /tmp/kit-session-api-context.tar.gz kaniko-build/kaniko-context-loader:/workspace/context.tar.gz
kubectl exec -n kaniko-build kaniko-context-loader -- sh -c "cd /workspace && tar -xzf context.tar.gz && rm context.tar.gz"
kubectl delete pod kaniko-context-loader -n kaniko-build
```

#### 5e — Run Kaniko Job

```bash
kubectl apply -n kaniko-build -f - <<EOF
apiVersion: batch/v1
kind: Job
metadata:
  name: kaniko-kit-session-api
spec:
  ttlSecondsAfterFinished: 300
  template:
    spec:
      restartPolicy: Never
      volumes:
        - name: context
          persistentVolumeClaim:
            claimName: kaniko-context
        - name: kaniko-secret
          secret:
            secretName: ngc-secret
            items:
              - key: .dockerconfigjson
                path: config.json
      containers:
        - name: kaniko
          image: gcr.io/kaniko-project/executor:latest
          args:
            - "--dockerfile=kit-session-api/Dockerfile"
            - "--context=dir:///workspace"
            - "--destination=<image-tag>"
          volumeMounts:
            - name: context
              mountPath: /workspace
            - name: kaniko-secret
              mountPath: /kaniko/.docker
EOF
```

#### 5f — Stream logs

```bash
kubectl wait job/kaniko-kit-session-api -n kaniko-build --for=condition=Complete --timeout=600s &
kubectl logs -n kaniko-build -l job-name=kaniko-kit-session-api -f
```

On failure (job condition `Failed`), show the last 20 lines of pod logs and stop.

#### 5g — Clean up

```bash
kubectl delete job kaniko-kit-session-api -n kaniko-build
kubectl delete pvc kaniko-context -n kaniko-build
```

---

### Step 7 — Return results

On success:
```
Built: <image-tag>
Next: /push-kit-session-api
```

## Inputs

- `image-tag` — required, no default
