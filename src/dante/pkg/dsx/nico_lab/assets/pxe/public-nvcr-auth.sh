#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# BuildKit authenticates every base pull with the CLI's Docker configuration.
# A private organization key can deny access to NVIDIA's public base images.
# Only source builds use this temporary per-registry override; cache operations
# and publication retain the caller's credentials.
dante_nico_with_public_nvcr_auth() (
  set -euo pipefail
  staging_host="$1"
  shift
  if [ "${staging_host}" = nvcr.io ]; then
    # BuildKit must retain the same host's credentials for authenticated pushes.
    "$@"
    exit $?
  fi
  original_config="${DOCKER_CONFIG:-${HOME}/.docker}"
  original_config="$(python3 -c 'import os,sys; print(os.path.abspath(sys.argv[1]))' "${original_config}")"
  umask 077
  anonymous_config="$(mktemp -d)"
  trap 'rm -rf -- "${anonymous_config}"' EXIT
  python3 - "${original_config}/config.json" "${anonymous_config}/config.json" <<'PY'
import json
import os
import sys
from urllib.parse import urlsplit

source, destination = sys.argv[1:]
with open(source) if os.path.isfile(source) else open(os.devnull) as stream:
    raw = stream.read()
config = json.loads(raw) if raw.strip() else {}

def is_nvcr(key):
    return urlsplit(key if "://" in key else "//" + key).hostname == "nvcr.io"

for field in ("auths", "credHelpers"):
    config[field] = {key: value for key, value in config.get(field, {}).items() if not is_nvcr(key)}
# An explicit helper takes precedence over a global credsStore, preventing a
# credential-store fallback without disabling credentials for other registries.
config["credHelpers"]["nvcr.io"] = "dante-anonymous"
with open(destination, "w") as stream:
    json.dump(config, stream)
PY
  for entry in buildx contexts cli-plugins; do
    if [ -e "${original_config}/${entry}" ]; then
      ln -s "${original_config}/${entry}" "${anonymous_config}/${entry}"
    fi
  done
  mkdir "${anonymous_config}/bin"
  cat >"${anonymous_config}/bin/docker-credential-dante-anonymous" <<'SH'
#!/usr/bin/env sh
case "$1" in
  get) printf '%s\n' '{"ServerURL":"nvcr.io","Username":"","Secret":""}' ;;
  list) printf '%s\n' '{}' ;;
  *) exit 1 ;;
esac
SH
  chmod 0700 "${anonymous_config}/bin/docker-credential-dante-anonymous"
  DOCKER_CONFIG="${anonymous_config}" PATH="${anonymous_config}/bin:${PATH}" "$@"
)
