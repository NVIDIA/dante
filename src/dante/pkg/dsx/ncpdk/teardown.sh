#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Removes what DANTE added around deployctl for one NCPDK site, and only what
# it owns: the git server unit (when its file carries DANTE's marker), the
# site's secrets in any namespace by DANTE's labels (Argo CD repositories,
# the secret store's CA), the prerequisite
# manifests (the objects DANTE applied) and, with PURGE=true, the site
# configuration and site repository folders. Each removal is verified; on a
# failure the script exits non-zero and leaves the rest in place for a retry.
# Missing objects are not an error, so a rerun on a clean host changes nothing.
# Inputs (environment): GIT_UNIT, UNIT_DIR (default /etc/systemd/system),
# SITE, KUBECONFIG_PATH (empty skips the cluster objects), MANIFESTS_JSON,
# PURGE, SITE_CONFIG_DIR, SITE_REPO_DIR.
set -euo pipefail

say() { echo "ncpdk-teardown: $*"; }
die() { echo "ncpdk-teardown: $*" >&2; exit 1; }
unit_file=${UNIT_DIR:-/etc/systemd/system}/$GIT_UNIT

# 1. Consumers first: the cluster objects.
if [ -n "${KUBECONFIG_PATH:-}" ]; then
  command -v kubectl >/dev/null || die "kubectl is required to remove the cluster objects"
  kc() { kubectl --kubeconfig "$KUBECONFIG_PATH" --request-timeout=30s "$@"; }
  kc version >/dev/null 2>&1 || die "the cluster does not answer through $KUBECONFIG_PATH; nothing removed (leave kubeconfig_path empty when the cluster is gone)"
  selector="app.kubernetes.io/managed-by=dante,dante.nvidia.com/ncpdk-site=$SITE"
  kc delete secret -l "$selector" -A --ignore-not-found >/dev/null || die "could not delete DANTE's secrets"
  [ -z "$(kc get secret -l "$selector" -A -o name)" ] || die "secrets labeled $selector remain"
  say "DANTE's secrets for $SITE removed"
  if [ "${MANIFESTS_JSON:-[]}" != "[]" ] && [ "${MANIFESTS_JSON:-}" != null ]; then
    d=$(mktemp -d)
    trap 'rm -r "$d"' EXIT
    python3 - "$MANIFESTS_JSON" "$d" <<'PY'
import json, os, sys
for i, m in enumerate(reversed(json.loads(sys.argv[1]))):
    with open(os.path.join(sys.argv[2], "%02d-%s.yaml" % (i, m["name"])), "w") as f:
        f.write(m["content"])
PY
    for f in "$d"/*.yaml; do
      kc delete -f "$f" --ignore-not-found --wait=true --timeout=120s >/dev/null || die "could not delete prerequisite $(basename "$f" .yaml)"
      [ -z "$(kc get -f "$f" --ignore-not-found -o name 2>/dev/null)" ] || die "prerequisite $(basename "$f" .yaml) still exists"
    done
    say "prerequisite manifests removed"
  fi
fi

# 2. The git server, only when DANTE wrote its unit.
if [ -e "$unit_file" ]; then
  grep -q '^# Managed by DANTE render-ncpdk-site' "$unit_file" || die "$unit_file was not written by DANTE; left in place"
  sudo -n systemctl disable --now "$GIT_UNIT" >/dev/null || die "could not stop $GIT_UNIT"
  ! systemctl is-active --quiet "$GIT_UNIT" || die "$GIT_UNIT is still running"
  sudo -n rm -f "$unit_file"
  sudo -n systemctl daemon-reload || die "systemctl daemon-reload failed"
  [ ! -e "$unit_file" ] || die "$unit_file remains"
  say "removed $GIT_UNIT"
fi

# 3. State last.
if [ "${PURGE:-false}" = true ]; then
  for dir in "$SITE_CONFIG_DIR" "$SITE_REPO_DIR"; do
    case "$dir" in / | /var | /var/lib | /home | /root | /etc | /usr | /opt | "") die "refusing to remove $dir" ;; esac
    if [ -e "$dir" ]; then
      sudo -n rm -r -- "$dir" || die "could not remove $dir"
      [ ! -e "$dir" ] || die "$dir remains"
      say "removed $dir"
    fi
  done
fi
say "done"
