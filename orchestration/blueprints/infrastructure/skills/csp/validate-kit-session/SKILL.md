---
name: validate-kit-session
description: Use this skill when the user invokes /validate-kit-session or asks to validate a specific kit streaming session by name using DANTE.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

Validate a specific kit streaming session using DANTE, then leave the web client running.

## Required behavior

### Step 1 — Gather inputs

Ask:
1. `Session name to validate?`
2. `Use DANTE binary from PATH or Docker container? (binary/container, default: container)`
3. If container: `Which DANTE image? (default: dante:latest)`

### Step 2 — Resolve session LB hostname, IP, and ports

Call the list endpoint to find the session's service info.

Resolve the endpoint (same pattern as other API skills):
```bash
kubectl get svc kit-session-api -n kit-session-api \
  -o jsonpath='{.spec.type} {.status.loadBalancer.ingress[0].hostname}'
```

Port-forward if needed:
```bash
kubectl port-forward svc/kit-session-api -n kit-session-api 18000:8000 &
PF_PID=$!
```

Fetch sessions:
```bash
curl -s <endpoint>/sessions
```

Kill port-forward immediately after:
```bash
kill $PF_PID
```

From the response:
- Find the service entry whose `name` matches `kit-clusterip-<N>` belonging to the session's release.
  - If multiple services exist, use the one for `startIndex=1` (i.e., `kit-clusterip-1`).
- Capture `<lb-hostname>`, `<signaling-port>`, `<media-port>`.
- If the session is not found or hostname is empty: stop and report.

Resolve hostname to IP:
```bash
dig +short <lb-hostname> | head -1
```

Capture as `<lb-ip>`.

### Step 3 — Check signaling endpoint

```bash
curl -o /dev/null -s -w "%{http_code}" --max-time 10 http://<lb-hostname>:<signaling-port>/sign_in
```

- `501` → proceed.
- Anything else → stop: `Signaling check failed: expected 501, got <actual>.`

### Step 4 — Pull DANTE image (container mode only)

```bash
docker pull <dante-image>
```

### Step 5 — Write DANTE workspace

Create a temp directory and write `dante.yaml`:

```yaml
global:
  environment: generic-k8s
  block_on_exit: always
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 8080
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
      capture_delay: 2m
      bake_delay: 15s
      capture_browsers:
        - chromium
      output_dir: frames/
      skip_install: false
    latency:
      measure: false

workflows:
  validate:
    - name: validate-kas
```

### Step 6 — Run DANTE validation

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

Wait for `Task validate-kas completed successfully` or `Task validate-kas failed` in the log, then report.

### Step 7 — Leave web client running

Extract URL from logs:
```bash
grep "Serving the debug kit streaming web client" <temp-dir>/validate.log | tail -1 | sed 's/.*at //'
```

For container mode, get container ID:
```bash
docker ps --filter "volume=<temp-dir>" --format "{{.ID}}"
```

Print:
```
Stream validated.
Session:    <session-name>
Web client: <full-url-from-logs>
To stop: docker stop <container-id>   # container mode
To stop: kill <pid>                   # binary mode
```

## Inputs

- `session-name` — required, no default
- `dante-image` (default: `dante:latest`)
- `service-namespace` (default: `kit-session-api`)

## Notes

- Port 8080 must be free locally before starting DANTE.
