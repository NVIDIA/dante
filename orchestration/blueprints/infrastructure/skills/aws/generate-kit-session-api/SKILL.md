---
name: generate-kit-session-api
description: Use this skill when the user invokes /generate-kit-session-api or asks to scaffold the kit-session-api Flask service, Dockerfile, and Helm chart.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

Generate all source files for the kit-session-api service under `./kit-session-api/`.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

## Required behavior

### Step 1 — Confirm prep chart exists

Check `./vendor/prep-kit-slim-eks/Chart.yaml`. If missing, warn:
`./vendor/prep-kit-slim-eks not found — run /prep-kit-slim-eks first. The Dockerfile requires it as a build artifact.`
Continue anyway (the user may prep before building).

### Step 2 — Write `./kit-session-api/requirements.txt`

```
flask==3.0.3
```

### Step 3 — Write `./kit-session-api/app.py`

```python
import subprocess
import json
import os
from flask import Flask, request, jsonify

app = Flask(__name__)

DEFAULT_NAMESPACE = os.environ.get("KIT_NAMESPACE", "omniverse")
CHART_PATH = "/chart/prep-kit-slim-eks"
DEFAULT_IMAGE = "nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1"
CMD_TIMEOUT_SECONDS = int(os.environ.get("CMD_TIMEOUT_SECONDS", "300"))


def run(cmd):
    try:
        return subprocess.run(cmd, capture_output=True, text=True, timeout=CMD_TIMEOUT_SECONDS)
    except subprocess.TimeoutExpired as exc:
        message = f"Command timed out after {CMD_TIMEOUT_SECONDS}s: {' '.join(cmd)}"
        app.logger.error(message)
        return subprocess.CompletedProcess(cmd, 124, exc.stdout or "", message)


@app.route("/sessions", methods=["POST"])
def create_session():
    body = request.get_json(force=True) or {}
    name = body.get("name", "kit-session")
    image = body.get("image", DEFAULT_IMAGE)
    namespace = body.get("namespace", DEFAULT_NAMESPACE)

    r = run([
        "helm", "upgrade", "--install", name, CHART_PATH,
        "--namespace", namespace, "--create-namespace", "--wait",
        "--set", f"image={image}",
    ])
    if r.returncode != 0:
        return jsonify({"error": r.stderr.strip()}), 500

    return jsonify({"release": name, "namespace": namespace, "status": "deployed"}), 201


@app.route("/sessions", methods=["GET"])
def list_sessions():
    namespace = request.args.get("namespace", DEFAULT_NAMESPACE)

    r = run(["helm", "list", "--namespace", namespace, "--output", "json"])
    if r.returncode != 0:
        return jsonify({"error": r.stderr.strip()}), 500
    releases = json.loads(r.stdout or "[]")

    r2 = run([
        "kubectl", "get", "svc",
        "-n", namespace,
        "-l", "app.kubernetes.io/name=kit-app",
        "-o", "json",
    ])
    services = []
    if r2.returncode == 0:
        for svc in json.loads(r2.stdout or '{"items":[]}').get("items", []):
            ingress = svc.get("status", {}).get("loadBalancer", {}).get("ingress", [])
            hostname = ingress[0].get("hostname", ingress[0].get("ip", "")) if ingress else ""
            ports = {p["name"]: p["port"] for p in svc.get("spec", {}).get("ports", []) if "name" in p}
            services.append({
                "name": svc["metadata"]["name"],
                "hostname": hostname,
                "signaling_port": ports.get("signaling"),
                "media_port": ports.get("media"),
            })

    return jsonify({
        "releases": [{"name": r["name"], "status": r["status"], "updated": r["updated"]} for r in releases],
        "services": services,
    })


@app.route("/sessions/<release>", methods=["DELETE"])
def delete_session(release):
    namespace = request.args.get("namespace", DEFAULT_NAMESPACE)

    r = run(["helm", "status", release, "--namespace", namespace])
    if r.returncode != 0:
        return jsonify({"error": f"Release {release} not found in namespace {namespace}"}), 404

    r2 = run(["helm", "uninstall", release, "--namespace", namespace, "--wait"])
    if r2.returncode != 0:
        return jsonify({"error": r2.stderr.strip()}), 500

    return jsonify({"release": release, "status": "uninstalled"})


if __name__ == "__main__":
    app.run(host="0.0.0.0", port=8000)
```

### Step 4 — Write `./kit-session-api/Dockerfile`

Build context is the **project root** (not `./kit-session-api/`).

```dockerfile
FROM python:3.11-slim

RUN apt-get update && apt-get install -y curl ca-certificates && rm -rf /var/lib/apt/lists/*

# Install helm
RUN curl -fsSL https://raw.githubusercontent.com/helm/helm/main/scripts/get-helm-3 | bash

# Install kubectl
RUN curl -fsSL -o /tmp/kubectl \
      "https://dl.k8s.io/release/$(curl -fsSL https://dl.k8s.io/release/stable.txt)/bin/linux/amd64/kubectl" \
    && install -o root -g root -m 0755 /tmp/kubectl /usr/local/bin/kubectl \
    && rm /tmp/kubectl

WORKDIR /app

COPY kit-session-api/requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

# Bake the prepared kit-slim chart into the image
COPY vendor/prep-kit-slim-eks /chart/prep-kit-slim-eks

COPY kit-session-api/app.py .

EXPOSE 8000
CMD ["python", "app.py"]
```

### Step 5 — Write `./kit-session-api/chart/Chart.yaml`

```yaml
apiVersion: v2
name: kit-session-api
description: HTTP API for managing kit-slim streaming sessions on EKS
type: application
version: 0.1.0
appVersion: "0.1.0"
```

### Step 6 — Write `./kit-session-api/chart/values.yaml`

```yaml
image: ""
namespace: kit-session-api
kitNamespace: omniverse
replicaCount: 1
port: 8000

serviceAccount:
  name: kit-session-api

service:
  type: ClusterIP
  port: 8000
```

### Step 7 — Write `./kit-session-api/chart/templates/serviceaccount.yaml`

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: {{ .Values.serviceAccount.name }}
  namespace: {{ .Values.namespace }}
```

### Step 8 — Write `./kit-session-api/chart/templates/clusterrole.yaml`

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: kit-session-api
rules:
  # Core resources — full lifecycle management for helm-deployed workloads
  - apiGroups: [""]
    resources:
      - namespaces
      - services
      - secrets
      - configmaps
      - serviceaccounts
      - pods
      - pods/log
      - pods/exec
      - persistentvolumeclaims
      - nodes
      - events
    verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
  # Workloads
  - apiGroups: ["apps"]
    resources:
      - deployments
      - replicasets
      - statefulsets
      - daemonsets
    verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
  # RBAC escalation — for charts that provision their own roles
  - apiGroups: ["rbac.authorization.k8s.io"]
    resources:
      - roles
      - rolebindings
      - clusterroles
      - clusterrolebindings
    verbs: ["get", "list", "watch", "create", "update", "patch", "delete", "bind", "escalate"]
  # Batch workloads
  - apiGroups: ["batch"]
    resources:
      - jobs
      - cronjobs
    verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
  # Networking
  - apiGroups: ["networking.k8s.io"]
    resources:
      - ingresses
      - networkpolicies
    verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
  # Storage
  - apiGroups: ["storage.k8s.io"]
    resources:
      - storageclasses
    verbs: ["get", "list", "watch"]
  # AWS Load Balancer Controller CRDs
  - apiGroups: ["elbv2.k8s.aws"]
    resources:
      - targetgroupbindings
    verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
  # Nvidia GPU runtime classes
  - apiGroups: ["node.k8s.io"]
    resources:
      - runtimeclasses
    verbs: ["get", "list", "watch"]
```

### Step 9 — Write `./kit-session-api/chart/templates/clusterrolebinding.yaml`

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: kit-session-api
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: kit-session-api
subjects:
  - kind: ServiceAccount
    name: {{ .Values.serviceAccount.name }}
    namespace: {{ .Values.namespace }}
```

### Step 10 — Write `./kit-session-api/chart/templates/deployment.yaml`

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: kit-session-api
  namespace: {{ .Values.namespace }}
  labels:
    app: kit-session-api
spec:
  replicas: {{ .Values.replicaCount }}
  selector:
    matchLabels:
      app: kit-session-api
  template:
    metadata:
      labels:
        app: kit-session-api
    spec:
      serviceAccountName: {{ .Values.serviceAccount.name }}
      imagePullSecrets:
        - name: ngc-secret
      containers:
        - name: kit-session-api
          image: {{ .Values.image }}
          imagePullPolicy: Always
          ports:
            - containerPort: {{ .Values.port }}
              protocol: TCP
          env:
            - name: KIT_NAMESPACE
              value: {{ .Values.kitNamespace | quote }}
          readinessProbe:
            httpGet:
              path: /sessions
              port: {{ .Values.port }}
            initialDelaySeconds: 5
            periodSeconds: 10
```

### Step 11 — Write `./kit-session-api/chart/templates/service.yaml`

```yaml
apiVersion: v1
kind: Service
metadata:
  name: kit-session-api
  namespace: {{ .Values.namespace }}
spec:
  type: {{ .Values.service.type }}
  selector:
    app: kit-session-api
  ports:
    - name: http
      port: {{ .Values.service.port }}
      targetPort: {{ .Values.port }}
      protocol: TCP
```

### Step 12 — Return results

Print a summary of all files created and remind the user of the next steps:
```
Generated kit-session-api:
  kit-session-api/app.py
  kit-session-api/requirements.txt
  kit-session-api/Dockerfile          (build from project root)
  kit-session-api/chart/Chart.yaml
  kit-session-api/chart/values.yaml
  kit-session-api/chart/templates/serviceaccount.yaml
  kit-session-api/chart/templates/clusterrole.yaml
  kit-session-api/chart/templates/clusterrolebinding.yaml
  kit-session-api/chart/templates/deployment.yaml
  kit-session-api/chart/templates/service.yaml

Next steps:
  /build-kit-session-api   — build the Docker image
  /push-kit-session-api    — push to registry
```
