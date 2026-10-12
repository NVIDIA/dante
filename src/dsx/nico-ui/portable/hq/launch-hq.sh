#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x
bundle_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
case "${1:-}" in
  ''|--check|--stop-tunnel) ;;
  *) printf '%s\n' 'Usage: bash launch-hq.sh [--check | --stop-tunnel]'; exit 2 ;;
esac
[[ $# -le 1 ]] || exit 2
source "$bundle_dir/demo-env.sh"
load_demo_env "$bundle_dir/hq.env"
[[ -f "$bundle_dir/hq-connections.json" ]] || {
  printf '%s\n' 'Run bash setup-hq.sh first.' >&2; exit 1;
}
mkdir -p "$HOME/.cache/dsx-codex-ssh"
profile_hash="$("${NICO_PYTHON:-python3}" -c 'import hashlib,sys; print(hashlib.sha256(sys.argv[1].encode()).hexdigest()[:16])' "$DSX_CODEX_NVCF_HOME")"
control="$HOME/.cache/dsx-codex-ssh/hq-dsx-$profile_hash.sock"
ssh_options=(-o BatchMode=yes -o ConnectTimeout=10)
if [[ "${1:-}" == --stop-tunnel ]]; then
  status=0
  bash "$bundle_dir/launch-codex.sh" "$bundle_dir/hq.env" --stop-tunnel || status=$?
  if ssh "${ssh_options[@]}" -S "$control" -O check "$DSX_CODEX_NVCF_SSH_HOST" >/dev/null 2>&1; then
    ssh "${ssh_options[@]}" -S "$control" -O exit "$DSX_CODEX_NVCF_SSH_HOST"
  fi
  exit "$status"
fi
if ! ssh "${ssh_options[@]}" -S "$control" -O check "$DSX_CODEX_NVCF_SSH_HOST" >/dev/null 2>&1; then
  forwards=(-L 127.0.0.1:58388:127.0.0.1:28388 -L 127.0.0.1:18931:127.0.0.1:18815)
  for port in 52210 52211 52212 52213 52214 52215 52216 52217 52218; do
    forwards+=(-L "127.0.0.1:$port:127.0.0.1:$port")
  done
  ssh "${ssh_options[@]}" -S "$control" -M -fNT -o ControlPersist=no \
    -o ExitOnForwardFailure=yes -o ServerAliveInterval=30 -o ServerAliveCountMax=3 \
    "${forwards[@]}" "$DSX_CODEX_NVCF_SSH_HOST"
fi
if [[ "${1:-}" == --check ]]; then
  reader="$bundle_dir/codex-marketplace/plugins/dsx-codex-plugin/scripts/nico_read.py"
  for resource in metadata site; do
    arguments=(--connection station rest "$resource")
    [[ "$resource" != site ]] || arguments+=(--all)
    NICO_CONNECTIONS_FILE="$bundle_dir/hq-connections.json" \
      "${NICO_PYTHON:-python3}" "$reader" "${arguments[@]}" >/dev/null
  done
  printf '%s\n' 'PASS: HQ NICo authentication, metadata and site inventory.'
fi
bash "$bundle_dir/launch-codex.sh" "$bundle_dir/hq.env" "$@"
