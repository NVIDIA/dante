#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail
umask 077

# Sourced by dry-run snapshot generation and user-invoked deploy/destroy workflows.
WORKSPACE=${1:-ci/workspaces/nemoclaw_scheduled}

mkdir -p "${WORKSPACE}"
chmod 700 "${WORKSPACE}"

export AWS_REGION=us-west-2

if [ "${DANTE_GLOBAL_EXECUTIONMODE:-}" = "dry-run" ]; then
  cat > "${WORKSPACE}/.aws_credentials" <<'EOF'
AWS_ACCESS_KEY_ID=dante-snapshot-access-key
AWS_SECRET_ACCESS_KEY=dante-snapshot-secret-key
AWS_SESSION_TOKEN=dante-snapshot-session-token
EOF
  chmod 600 "${WORKSPACE}/.aws_credentials"

  cat > "${WORKSPACE}/.nemoclaw_env" <<'EOF'
NVIDIA_API_KEY=dante-snapshot-nvidia-api-key
NGC_API_KEY=dante-snapshot-ngc-api-key
EOF
  chmod 600 "${WORKSPACE}/.nemoclaw_env"

  cat > "${WORKSPACE}/terraform.tfstate" <<'EOF'
{
  "version": 4,
  "resources": [
    {
      "mode": "managed",
      "type": "aws_instance",
      "name": "nemoclaw",
      "instances": [
        {
          "attributes": {
            "id": "i-dante-dry-run-nemoclaw",
            "public_ip": "",
            "public_dns": "",
            "private_ip": "10.0.0.10",
            "availability_zone": "us-west-2a"
          }
        }
      ]
    }
  ]
}
EOF
  chmod 600 "${WORKSPACE}/terraform.tfstate"
else
  # Remove credentials emitted only for snapshot generation. Preserve a real
  # OpenTofu state when this script is sourced again for a destroy workflow.
  rm -f "${WORKSPACE}/.aws_credentials"
  if grep -q '"id": "i-dante-dry-run-nemoclaw"' "${WORKSPACE}/terraform.tfstate" 2>/dev/null; then
    rm -f "${WORKSPACE}/terraform.tfstate"
  fi

  # AWS credentials stay in the selected profile or environment chain.
  for aws_var in AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN; do
    if [ -n "${!aws_var:-}" ]; then
      export "${aws_var}"
    fi
  done

  : "${NGC_API_KEY:?NGC_API_KEY must be set}"
  cat > "${WORKSPACE}/.nemoclaw_env" <<EOF
NVIDIA_API_KEY=${NVIDIA_API_KEY:-}
NGC_API_KEY=${NGC_API_KEY}
EOF
  chmod 600 "${WORKSPACE}/.nemoclaw_env"
fi
