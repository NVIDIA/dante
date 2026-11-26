---
name: validate-kit-slim-aks
description: Use this skill when the user invokes /validate-kit-slim-aks or asks to validate, test, or view the stream for the kit-slim AKS deployment.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

## Dante Kit Slim Alignment

Dante's `deploy-slim-kit-task` renders its embedded Kit Slim chart with a per-instance `ClusterIP` service and a per-instance `NodePort` service by default. The chart uses `ngc-secret` as the image pull secret, exposes media as UDP port 80 targeting 47998, signaling as TCP port 443 targeting 49200, and health as TCP port 8080. Public LoadBalancer workflows must preserve that streaming port layout when adapting the chart for EKS or AKS.

For mixed MIG, set Dante workflow fields such as `tasks.deploy-slim-kit-task.gpu_resource_name` or `tasks.deploy-okas.bootstrap.app_manifests.profile_gpu_resource_name` to Kubernetes allocatable resource names from node status, for example `nvidia.com/mig-1g.24gb` or `nvidia.com/mig-2g.48gb`. The `+gfx` suffix can appear in GPU Operator MIG profile configuration to indicate graphics support, but it is not part of the Kubernetes resource name requested by workloads.

For AKS workflows, explicitly ask for the Azure resource group and AKS cluster, run `az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing`, and verify available GPU or MIG resources from node allocatable output before selecting `gpu_resource_name`.

Validate the kit-slim AKS stream using DANTE, then leave the web client running for the user.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

Assume the user already has an Azure resource group name and an AKS cluster running.

## Required behavior

### Step 1 — Ask for AKS context and stream target

Ask:
1. `Azure resource group name?`
2. `AKS cluster name?`
3. `Namespace? (default: omniverse)`
4. `Start index? (default: 1)`

Set AKS context:
```bash
az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing
kubectl get nodes
```

### Step 2 — Ask for run mode and DANTE image

Ask:
`Use DANTE binary from PATH or Docker container? (binary/container, default: container)`

- If `binary`: skip Steps 1b and 4. Use `dante` from PATH for all commands.
- If `binary` points at a Dante checkout, verify the streamer web assets are embedded before building/running:
  ```bash
  test -f <dante-repo>/src/dante/pkg/streamer/build/index.html
  ```
  If missing, build and copy them first:
  ```bash
  cd <dante-repo>/src/web-client/web
  npm ci
  npm run build
  mkdir -p <dante-repo>/src/dante/pkg/streamer/build
  cp -R dist/* <dante-repo>/src/dante/pkg/streamer/build/
  cd <dante-repo>/src/dante
  go test ./pkg/streamer
  go build -o <path-to-dante-binary> .
  ```
  The streamer URL code should emit `forceWSS=false` when `force_wss: false` and emit `useNVCF=false` for `generic-k8s` or `microk8s`. If those fixes are not present, local validation can fail even when the stream is healthy.
- If `container` (or default): ask for the image:
  `Which DANTE image should I use? (default: dante:latest)`
  Use whatever they provide, or the default if they just press enter.

### Step 3 — Resolve LoadBalancer hostname, IP, signaling port, and media port

```bash
kubectl get svc -n <namespace> kit-clusterip-<startIndex> \
  -o jsonpath='{.status.loadBalancer.ingress[0].ip} {.status.loadBalancer.ingress[0].hostname} {.spec.ports[?(@.name=="signaling")].port} {.spec.ports[?(@.name=="media")].port}'
```

- If both IP and hostname are empty, the LoadBalancer is still provisioning. Tell the user to wait and retry.
- If the service is not found, stop and tell the user.
- Capture: `<lb-ip-or-hostname>`, `<signaling-port>`, and `<media-port>`.

Use `<lb-ip-or-hostname>` for `signaling_server_override` and `media_server_override` in the DANTE config.

### Step 4 — Check signaling endpoint

Verify the signaling server is reachable and responding correctly:
```bash
curl -o /dev/null -s -w "%{http_code}" --max-time 10 http://<lb-ip-or-hostname>:<signaling-port>/sign_in
```

- If the response is `501` → signaling is up, proceed.
- If the response is anything else (or connection refused/timeout) → stop and report:
  `Signaling check failed: expected 501 from http://<lb-ip-or-hostname>:<signaling-port>/sign_in, got <actual>. The service may not be ready.`

### Step 4b — Handle no-TLS signaling on public port 443

If TLS is disabled and `<signaling-port>` is `443`, the Omniverse web client may still attempt WSS because of the port number. If validation logs show `wss://.../sign_in` with `ERR_SSL_PROTOCOL_ERROR`, use a local TCP proxy for signaling:

```bash
python3 - <<'PY' 127.0.0.1 <local-proxy-port> <lb-ip-or-hostname> 443
import asyncio, sys
listen_host, listen_port, target_host, target_port = sys.argv[1], int(sys.argv[2]), sys.argv[3], int(sys.argv[4])
async def pipe(reader, writer):
    try:
        while data := await reader.read(65536):
            writer.write(data)
            await writer.drain()
    finally:
        writer.close()
async def handle(client_reader, client_writer):
    server_reader, server_writer = await asyncio.open_connection(target_host, target_port)
    await asyncio.gather(pipe(client_reader, server_writer), pipe(server_reader, client_writer), return_exceptions=True)
async def main():
    server = await asyncio.start_server(handle, listen_host, listen_port)
    async with server:
        await server.serve_forever()
asyncio.run(main())
PY
```

Then set DANTE `signaling_server_override: "127.0.0.1"` and `signaling_port_override: <local-proxy-port>`, while leaving `media_server_override` and `media_port_override` pointed at the LoadBalancer.

### Step 5 — Pull DANTE image (container mode only)

```bash
docker pull <dante-image>
```

Wait for this to complete before proceeding.

### Step 6 — Write DANTE workspace

Before writing the workspace, check whether local port `8080` is already in use.
- If it is free, use `8080`.
- If it is in use, choose another free local port such as `8081`, `8082`, and so on.
- Print which local port was chosen.

Create a temp workspace directory and write `dante.yaml`:
```yaml
global:
  environment: generic-k8s
  block_on_exit: always
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: <local-port>
    show_controls: true
    signaling_server_override: "<lb-ip-or-hostname>"
    signaling_port_override: <signaling-port>
    media_server_override: "<lb-ip-or-hostname>"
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

Replace `<lb-ip-or-hostname>`, `<signaling-port>`, and `<media-port>` with the values resolved in Step 3.
Replace `<local-port>` with the chosen free local port.

### Step 7 — Run DANTE validation (baseline capture pass)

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

Wait 1 minute, then tail the last 30 lines of the output and show them to the user.

- If logs show `Task performance-test completed successfully` → proceed to Step 8.
- `performance-test` may be skipped for `generic-k8s`; that is acceptable if `validate-kas` completed successfully.
- If logs show `Task validate-kas failed` or `Task performance-test failed` → report the failure and stop.
- If neither yet → tell the user validation is still in progress and wait for the background task to complete before proceeding.

### Step 8 — Optional golden comparison

For a smoke validation, `compare_to_golden: false` is intentional and Step 7 is sufficient. This avoids failing an otherwise healthy stream because `golden.png` is absent.

If the user explicitly wants a golden comparison pass, find the captured frame under `frames/` and copy it to `<temp-dir>/golden.png`.

- If no captured frame is present, stop and report failure.
- Print the chosen captured frame path and confirm `golden.png` was created.

### Step 9 — Optional DANTE validation again (golden comparison pass)

Update `<temp-dir>/dante.yaml` so golden comparison is enabled:

- change `compare_to_golden: false` to `compare_to_golden: true`

Then run the same DANTE command again (binary or container mode), writing logs to `<temp-dir>/validate-golden.log`.

Wait 1 minute, then tail the last 30 lines and show them to the user.

- If logs show `Task performance-test completed successfully` → proceed to Step 10.
- If logs show `Task validate-kas failed` or `Task performance-test failed` → report failure and stop.
- If neither yet → tell the user it is still in progress and wait for completion.

### Step 10 — Copy the captured frame locally

After validation succeeds, locate the captured frame in the DANTE workspace and copy it into the current local working directory.
- prefer the main captured frame under `frames/`
- preserve the original filename when practical
- print the copied local path

### Step 11 — Leave web client running

The validation process uses `block_on_exit: always`, so the DANTE process (container or binary) stays running and already serves the web client on the chosen local port. No new process needs to be started.

Extract the full web client URL (with query params) from the validation logs. If you ran the optional golden pass, use `<temp-dir>/validate-golden.log`; otherwise use `<temp-dir>/validate.log`:
```bash
grep "Serving the debug kit streaming web client" <temp-dir>/validate.log | tail -1 | sed 's/.*at //'
```

For container mode, get the container ID:
```bash
docker ps --filter "volume=<temp-dir>" --format "{{.ID}}"
```

Print:
```
Stream validated.
Copied frame: <local-frame-path>
Web client: <full-url-from-logs>
To stop: docker stop <container-id>   # container mode
To stop: kill <pid>                   # binary mode
```

If a local TCP proxy was started in Step 4b, include its PID and stop command in the final output.

## Inputs

- `namespace` (default: `omniverse`)
- `startIndex` (default: `1`) — which kit replica to connect to (matches kit-clusterip-<N>)

## Notes

- Check local port availability first and choose a free port if `8080` is already in use.
