#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

config=${1:?configuration path is required}
jq -n --slurpfile config "$config" '{
  source: {type: "inline_config", config: $config[0]},
  clear_existing: false,
  start_datacenter: true,
  reason: "DANTE RMS test deployment",
  idempotency_key: null
}' >/tmp/deploy-request.json
curl -fsS \
  -H 'Content-Type: application/json' \
  --data-binary @/tmp/deploy-request.json \
  http://127.0.0.1:8088/api/v1/deployments >/tmp/deploy.json
jq -e '
  .data.phase == "started"
  and .data.validation.valid == true
  and .data.started_count == 1391
  and (.data.failures | length) == 0
' /tmp/deploy.json >/dev/null

for _ in $(seq 1 300); do
  if curl -fsS http://127.0.0.1:8088/api/v1/direct-connect/status \
    | jq -e '.data.endpoints | length == 2814 and all(.status == "ready")' >/dev/null; then
    exit 0
  fi
  sleep 2
done

echo "Device environment direct-connect endpoints did not become ready" >&2
exit 1
