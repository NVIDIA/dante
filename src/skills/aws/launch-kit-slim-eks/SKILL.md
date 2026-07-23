---
name: launch-kit-slim-eks
description: Use this skill when the user invokes /launch-kit-slim-eks or asks to fully set up kit-slim on EKS end-to-end (prep chart, deploy, and validate stream).
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

## Dante Kit Slim Alignment

Dante's `deploy-slim-kit-task` renders its embedded Kit Slim chart with a per-instance `ClusterIP` service and a per-instance `NodePort` service by default. The chart uses `ngc-secret` as the image pull secret, exposes media as UDP port 80 targeting 47998, signaling as TCP port 443 targeting 49200, and health as TCP port 8080. Public LoadBalancer workflows must preserve that streaming port layout when adapting the chart for EKS or AKS.

For mixed MIG, set Dante workflow fields such as `tasks.deploy-slim-kit-task.gpu_resource_name` or `tasks.deploy-okas.bootstrap.app_manifests.profile_gpu_resource_name` to Kubernetes allocatable resource names from node status, for example `nvidia.com/mig-1g.24gb` or `nvidia.com/mig-2g.48gb`. The `+gfx` suffix can appear in GPU Operator MIG profile configuration to indicate graphics support, but it is not part of the Kubernetes resource name requested by workloads.

For EKS mixed MIG workflows, verify allocatable resources with `kubectl get nodes -o json` or `kubectl describe node`, then use the `nvidia.com/mig-*` resource reported by Kubernetes.

Prepare, deploy, and validate the kit-slim EKS deployment in a single run.

## Validation Prerequisites and Gotchas

- If `./vendor/kit-slim` is missing in a scratch workspace, seed it from `<dante-repo>/src/dante/tasks/deploy_slim_kit_task/chart`.
- The `ngc-secret` Docker username must be the literal `$oauthtoken`; do not escape it as `\$oauthtoken`.
- If validating with a local Dante binary, ensure `src/dante/pkg/streamer/build/index.html` exists. If it does not, build `src/web-client/web`, copy `dist/*` into `src/dante/pkg/streamer/build/`, then rebuild Dante.
- The streamer URL code should emit `forceWSS=false` when `force_wss: false` and `useNVCF=false` for `generic-k8s` or `microk8s`; otherwise local validation can fail even when the stream is healthy.
- Baseline validation should set `compare_to_golden: false` unless the user explicitly provides a `golden.png`.
- With no TLS and signaling exposed on public port `443`, the Omniverse web client may try WSS. If logs show `wss://.../sign_in` with `ERR_SSL_PROTOCOL_ERROR`, run a local TCP proxy from `127.0.0.1:<proxy-port>` to `<lb-hostname>:443`, point DANTE signaling at the proxy, and leave media pointed at the LoadBalancer.
- `performance-test` may be skipped for `generic-k8s`; `validate-kas` success is the primary stream pass criterion.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

## Step 0 — Gather all inputs upfront

Ask these questions before doing any work:

1. `Use TLS for signaling? (yes/no, default: no)`
2. `Image to deploy? (default: nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1)`
3. `Use DANTE binary from PATH or Docker container for validation? (binary/container, default: container)`
4. If container: `Which DANTE image? (default: dante:latest)`

Collect all answers, then proceed without further interruption.

---

## Phase 1 — Prep

### Step 1.1 — Verify and copy chart

1. Verify source chart exists at `./vendor/kit-slim/Chart.yaml`.
   - If missing in a Dante checkout scratch workspace, seed it:
     ```bash
     mkdir -p ./vendor
     cp -R <dante-repo>/src/dante/tasks/deploy_slim_kit_task/chart ./vendor/kit-slim
     ```
   - If still missing, stop:
     `Source chart not found at ./vendor/kit-slim. Add it before running this skill.`
2. Remove `./vendor/prep-kit-slim-eks` if it exists, then copy `./vendor/kit-slim` to `./vendor/prep-kit-slim-eks`.

### Step 1.2 — Update values.yaml

Add to `./vendor/prep-kit-slim-eks/values.yaml`:

```yaml
service:
  type: LoadBalancer
  annotations:
    service.beta.kubernetes.io/aws-load-balancer-type: "external"
    service.beta.kubernetes.io/aws-load-balancer-nlb-target-type: "ip"
    service.beta.kubernetes.io/aws-load-balancer-scheme: "internet-facing"
    service.beta.kubernetes.io/aws-load-balancer-cross-zone-load-balancing-enabled: "true"
    service.beta.kubernetes.io/aws-load-balancer-healthcheck-protocol: "TCP"
    service.beta.kubernetes.io/aws-load-balancer-healthcheck-port: "49200"
```

### Step 1.3 — Update service-clusterip.yaml

In `./vendor/prep-kit-slim-eks/templates/service-clusterip.yaml`:

- Set `spec.type` to `{{ $.Values.service.type }}`
- Add under `metadata`:
  ```yaml
  annotations:
    {{- toYaml $.Values.service.annotations | nindent 4 }}
  ```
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

### Step 1.4 — Render check

```bash
helm template kit-slim-prep ./vendor/prep-kit-slim-eks
```

Must pass without errors. If it fails, stop and report the error.

---

## Phase 2 — Deploy

### Step 2.1 — Validate prerequisites

1. `kubectl get deployment aws-load-balancer-controller -n kube-system`
   - If missing: stop with `AWS Load Balancer Controller is not installed.`
2. `kubectl get secret ngc-secret -n <namespace>`
   - If missing, ask the user for their NGC API key, then create it:
     ```bash
     kubectl create secret docker-registry ngc-secret \
       --namespace <namespace> \
       --docker-server=nvcr.io \
       --docker-username='$oauthtoken' \
       --docker-password=<ngc-api-key>
     ```
   - Verify the username is `$oauthtoken` if image pulls fail with `401` or `403`; do not print the password.

### Step 2.2 — Generate TLS cert (TLS mode only)

```bash
openssl req -x509 -nodes -days 365 -newkey rsa:2048 \
  -keyout /tmp/kit-slim-tls.key \
  -out /tmp/kit-slim-tls.crt \
  -subj "/CN=kit-slim-eks"
```

### Step 2.3 — Deploy with Helm

**No TLS:**
```bash
helm upgrade --install <release> ./vendor/prep-kit-slim-eks \
  --namespace <namespace> --create-namespace --wait \
  --set image=<image>
```

**TLS:**
```bash
helm upgrade --install <release> ./vendor/prep-kit-slim-eks \
  --namespace <namespace> --create-namespace --wait \
  --set image=<image> \
  --set enableEnvoyTLS=true \
  --set-file tlsCert=/tmp/kit-slim-tls.crt \
  --set-file tlsKey=/tmp/kit-slim-tls.key
```

---

## Phase 3 — Validate

### Step 3.1 — Pull DANTE image (container mode only)

```bash
docker pull <dante-image>
```

### Step 3.2 — Resolve LoadBalancer hostname, IP, and ports

```bash
kubectl get svc -n <namespace> kit-clusterip-<startIndex> \
  -o jsonpath='{.status.loadBalancer.ingress[0].hostname} {.spec.ports[?(@.name=="signaling")].port} {.spec.ports[?(@.name=="media")].port}'
```

- If hostname is empty, poll every 15 seconds (up to 5 minutes) until it appears.
- Resolve hostname to IP: `dig +short <lb-hostname> | head -1`

### Step 3.3 — Check signaling endpoint

```bash
curl -o /dev/null -s -w "%{http_code}" --max-time 10 http://<lb-hostname>:<signaling-port>/sign_in
```

- `501` → proceed.
- Anything else → stop: `Signaling check failed: expected 501, got <actual>.`

### Step 3.4 — Write DANTE workspace

Before writing the workspace, check whether local port `8080` is already in use.
- If it is free, use `8080`.
- If it is in use, choose another free local port such as `8081`, `8082`, and so on.
- Print which local port was chosen.

Create a temp directory and write `dante.yaml`:

```yaml
global:
  environment: generic-k8s
  block_on_exit: always
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: <local-port>
    show_controls: true
    signaling_server_override: "<lb-ip>"
    signaling_port_override: <signaling-port>
    media_server_override: "<lb-ip>"
    media_port_override: <media-port>
    width: 1920
    height: 1080
    force_wss: false

tasks:
  validate-kas:
    frame_capture:
      capture_frame: true
      compare_to_golden: false
      capture_delay: 2m
      bake_delay: 15s
      capture_browsers:
        - chromium
      output_dir: frames/
      skip_install: false
    latency:
      measure: false
      samples: 10
  performance-test:
    kit_log_file: "kit-app.log"
    command_macro:
      execute_command_macro: true
      command_macro_name: "MACRO_BASIC_BENCHMARK"
      wait_time: 20m
    browser_fps:
      enabled: true
      collection_duration: 30s
      delay_before_start: 5s
    interaction_latency:
      enabled: true
      num_runs: 10
      key_press: "F7"
      delay_before_key_press: 5s
      change_threshold: 0.90
      detection_timeout: 10s
      save_debug_screenshots: true
    wait_before_finish: 60s

workflows:
  validate:
    - name: validate-kas
    - name: performance-test
```

Replace `<local-port>` with the chosen free local port.

### Step 3.5 — Run DANTE validation

**Binary mode:**
```bash
dante --workspace <temp-dir> execute --workflow validate \
  > <temp-dir>/validate.log 2>&1 &
```

**Container mode:**
```bash
docker run --rm --network host \
  -v <temp-dir>:/workspace \
  <dante-image> \
  --workspace /workspace execute --workflow validate \
  > <temp-dir>/validate.log 2>&1 &
```

Wait for `Task performance-test completed successfully`, `Task validate-kas failed`, or `Task performance-test failed` in the log, then report.

### Step 3.6 — Copy the captured frame locally

After validation succeeds, locate the captured frame in the DANTE workspace and copy it into the current local working directory.
- prefer the main captured frame under `frames/`
- preserve the original filename when practical
- print the copied local path

### Step 3.7 — Leave web client running

Extract URL from logs:
```bash
grep "Serving the debug kit streaming web client" <temp-dir>/validate.log | tail -1 | sed 's/.*at //'
```

For container mode, get container ID:
```bash
docker ps --filter "volume=<temp-dir>" --format "{{.ID}}"
```

---

## Final output

Print a summary:
```
✅ Phase 1 — Prep:     complete (TLS: yes/no)
✅ Phase 2 — Deploy:   complete (release: <release>, namespace: <namespace>)
✅ Phase 3 — Validate: complete

Copied frame: <local-frame-path>
Web client: <full-url-from-logs>
To stop: docker stop <container-id>   # container mode
To stop: kill <pid>                   # binary mode
```

## Inputs

- `release` (default: `kit-slim-eks`)
- `namespace` (default: `omniverse`)
- `startIndex` (default: `1`)
- `image` (default: `nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1`)
- `dante-image` (default: `dante:latest`)

## Guardrails

- Never deploy from `./vendor/kit-slim` directly; always use `./vendor/prep-kit-slim-eks`.
- Fail fast with actionable messages at any phase.
- Check local port availability first and choose a free port if `8080` is already in use before starting DANTE.
