// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package dockerdaemon provides remote Docker configuration helpers. Callers
// execute the script through the SSH client, including its dry-run support.
package dockerdaemon

// ReloadScript defines apply_docker_config without executing it. sudo_cmd must
// be supplied by the caller. The helper never starts or restarts Docker.
const ReloadScript = `
apply_docker_config() (
  set -euo pipefail
  local desired="$1" config_path="${2:-/etc/docker/daemon.json}"
  local scratch existed=false
  scratch="$(mktemp -d)" || return 1
  trap 'rm -rf "$scratch"' EXIT
  if sudo_cmd test -e "$config_path"; then
    existed=true
    sudo_cmd cat "$config_path" > "$scratch/current.json" || return 1
  else
    printf '{}\n' > "$scratch/current.json"
  fi
  if [ "$desired" = absent ]; then
    printf '{}\n' > "$scratch/desired.json"
  else
    sudo_cmd cat "$desired" > "$scratch/desired.json" || return 1
  fi

  # Only runtime changes belong to this repair. In particular, do not restore
  # unrelated registry, network, or live-restore settings from an old snapshot.
  python3 - "$scratch/current.json" "$scratch/desired.json" "$scratch/changed" <<'DANTE_DOCKER_DIFF' || return 1
import json, pathlib, sys
current, desired = [json.loads(pathlib.Path(p).read_text()) for p in sys.argv[1:3]]
if not isinstance(current, dict) or not isinstance(desired, dict):
    sys.exit('Docker daemon configuration must be a JSON object')
changed = {k for k in current.keys() | desired.keys()
           if (k in current) != (k in desired) or current.get(k) != desired.get(k)}
reloadable = {'default-runtime', 'runtimes'}
unsupported = changed - reloadable
if unsupported:
    sys.exit('Refusing Docker configuration changes outside the reloadable runtime settings: '
             + ', '.join(sorted(unsupported)))
if changed:
    pathlib.Path(sys.argv[3]).touch()
if 'default-runtime' in changed:
    pathlib.Path(sys.argv[3] + '.runtime').write_text(desired.get('default-runtime') or 'runc')
DANTE_DOCKER_DIFF
  if [ ! -e "$scratch/changed" ]; then
    printf '%s\n' 'Docker daemon configuration is unchanged; skipping reload'
    return 0
  fi
  sudo_cmd dockerd --validate --config-file="$scratch/desired.json" || return 1
  # Preserve the original file metadata for rollback and replacement.
  if [ "$existed" = true ]; then
    sudo_cmd cp -p "$config_path" "$scratch/original.json" || return 1
  fi
  if [ "$desired" = absent ]; then
    sudo_cmd rm -f "$config_path" || return 1
  elif [ "$existed" = true ]; then
    sudo_cmd cp "$scratch/desired.json" "$config_path" || return 1
  else
    sudo_cmd install -m 0644 "$scratch/desired.json" "$config_path" || return 1
  fi
  printf '%s\n' 'Reloading Docker configuration; running containers are preserved'
  if sudo_cmd systemctl reload docker; then
    if [ ! -f "$scratch/changed.runtime" ]; then
      return 0
    fi
    # systemctl sends SIGHUP; acceptance by dockerd is asynchronous.
    local expected_runtime i
    expected_runtime="$(cat "$scratch/changed.runtime")"
    for i in {1..30}; do
      if [ "$(sudo_cmd docker info --format '{{.DefaultRuntime}}' 2>/dev/null)" = "$expected_runtime" ]; then
        return 0
      fi
      sleep 1
    done
    printf '%s\n' 'Docker did not activate the requested default runtime after reload' >&2
  fi
  printf '%s\n' 'Docker reload failed; restoring the previous configuration without restarting' >&2
  if [ "$existed" = true ]; then
    sudo_cmd cp -p "$scratch/original.json" "$config_path" || return 1
  else
    sudo_cmd rm -f "$config_path" || return 1
  fi
  sudo_cmd systemctl reload docker || printf '%s\n' 'Docker rollback reload failed; inspect the daemon logs' >&2
  return 1
)
`
