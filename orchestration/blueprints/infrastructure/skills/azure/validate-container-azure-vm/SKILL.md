---
name: validate-container-azure-vm
description: Use this skill when the user asks to validate or test the Azure VM container deployment with DANTE and leave the DANTE web client running.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

Validate the Azure VM stream using DANTE, then leave the DANTE web client running for the user.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

Never assume the Azure subscription, resource group, VM name, or public IP from prior conversation state or the currently selected Azure CLI account. Discover current choices from Azure CLI output and ask the user to confirm them before proceeding.

## Required behavior

1. Ask for run mode:
   - `Use DANTE binary from PATH or Docker container? (binary/container, default: binary)`
2. If container mode, ask:
   - `Which DANTE image should I use? (default: dante:latest)`
3. Collect or confirm:
   - `subscription`
   - `resource_group`
   - `name`
   - list subscriptions first with `az account list --query "[].{name:name,id:id,isDefault:isDefault}" -o table`
   - do not auto-select a subscription even if one is marked default or was used in a prior turn
   - stop and wait for the user's choice before continuing
   - if the user does not already know the resource group or VM name, list candidates in the chosen subscription before proceeding
4. Resolve the public IP:
   - `az vm show -d --subscription <subscription> --resource-group <resource_group> --name <name> --query publicIps -o tsv`
5. Check signaling:
   - `curl -o /dev/null -s -w "%{http_code}" --max-time 10 http://<public-ip>:80/sign_in`
   - require `501`
6. Check whether local port `8080` is already in use.
   - If it is free, use `8080`.
   - If it is in use, choose another free local port such as `8081`, `8082`, and so on.
   - Print which local port was chosen.
7. Run the same DANTE flow as `csp/validate-stream`, with:
   - signaling host `<public-ip>`
   - signaling port `80`
   - media host `<public-ip>`
   - media port `443`
8. After validation succeeds, locate the captured frame in the DANTE workspace and copy it into the current local working directory.
   - prefer the main captured frame under `frames/`
   - preserve the original filename when practical
   - print the copied local path
   - if no frame is found, fail the validation instead of silently succeeding
9. Wait for `Task performance-test completed successfully`.
10. Print:
   - public IP
   - local port
   - workspace path
   - validate log path
   - copied frame path
   - web client URL
   - stop command

## Inline Procedure

```bash
MODE="${MODE:-binary}"
DANTE_IMAGE="${DANTE_IMAGE:-dante:latest}"
SUBSCRIPTION="<subscription>"
RESOURCE_GROUP="<resource-group>"
VM_NAME="<vm-name>"

PUBLIC_IP="$(az vm show -d --subscription "$SUBSCRIPTION" --resource-group "$RESOURCE_GROUP" --name "$VM_NAME" --query publicIps -o tsv)"
test -n "$PUBLIC_IP"

SIGNALING_HOST="$PUBLIC_IP"
SIGNALING_PORT=80
MEDIA_HOST="$PUBLIC_IP"
MEDIA_PORT=443
LOCAL_PORT="${LOCAL_PORT:-8080}"

if lsof -iTCP:"$LOCAL_PORT" -sTCP:LISTEN >/dev/null 2>&1; then
  for candidate in 8081 8082 8083 8084 8085; do
    if ! lsof -iTCP:"$candidate" -sTCP:LISTEN >/dev/null 2>&1; then
      LOCAL_PORT="$candidate"
      break
    fi
  done
fi

test "$(curl -o /dev/null -s -w "%{http_code}" --max-time 10 "http://${PUBLIC_IP}:80/sign_in")" = "501"

WORKDIR="$(mktemp -d /tmp/azure-vm-dante-validate-XXXXXX)"
cat > "$WORKDIR/dante.yaml" <<EOF
global:
  environment: generic-k8s
  block_on_exit: always
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: ${LOCAL_PORT}
    show_controls: true
    signaling_server_override: "${SIGNALING_HOST}"
    signaling_port_override: ${SIGNALING_PORT}
    media_server_override: "${MEDIA_HOST}"
    media_port_override: ${MEDIA_PORT}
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
EOF

if [ "$MODE" = "binary" ]; then
  dante --workspace "$WORKDIR" execute --workflow validate > "$WORKDIR/validate.log" 2>&1 &
  VALIDATE_PID=$!
  STOP_CMD="kill $VALIDATE_PID"
else
  docker pull "$DANTE_IMAGE"
  docker run --rm --network host -v "$WORKDIR:/workspace" "$DANTE_IMAGE" --workspace /workspace execute --workflow validate > "$WORKDIR/validate.log" 2>&1 &
  sleep 3
  CONTAINER_ID="$(docker ps --filter "volume=$WORKDIR" --format "{{.ID}}" | head -1)"
  STOP_CMD="docker stop $CONTAINER_ID"
fi

until grep -q "Task performance-test completed successfully" "$WORKDIR/validate.log"; do
  if grep -q "Task validate-kas failed\|Task performance-test failed" "$WORKDIR/validate.log"; then
    tail -30 "$WORKDIR/validate.log"
    exit 1
  fi
  sleep 10
done

FRAME_PATH="$(find "$WORKDIR/frames" -type f \( -name '*.png' -o -name '*.jpg' -o -name '*.jpeg' \) | head -1)"
test -n "$FRAME_PATH"
COPIED_FRAME="./$(basename "$FRAME_PATH")"
cp "$FRAME_PATH" "$COPIED_FRAME"

WEB_CLIENT="$(grep "Serving the debug kit streaming web client" "$WORKDIR/validate.log" | tail -1 | sed 's/.* at //')"
echo "Stream validated."
echo "public_ip: $PUBLIC_IP"
echo "local_port: $LOCAL_PORT"
echo "workspace: $WORKDIR"
echo "log_file: $WORKDIR/validate.log"
echo "copied_frame: $COPIED_FRAME"
echo "web_client: $WEB_CLIENT"
echo "stop_command: $STOP_CMD"
```

## Guardrails

- Do not mutate the Azure VM during validation.
- Prefer DANTE binary mode if `dante` is already on PATH.
- Check local port availability first and choose a free port if `8080` is already in use.
- If validation fails because signaling is down, report that first instead of trying to debug DANTE.
- Never infer subscription, resource group, VM name, or IP from the current shell state or a previous turn. Resolve them from CLI output and have the user choose.
