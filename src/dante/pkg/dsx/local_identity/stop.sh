#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Stops DANTE's local identity services on this host. It removes only the
# OpenBao and Keycloak containers that start.sh ran for IDENTITY_DIR: a
# container with the expected name that does not mount IDENTITY_DIR belongs to
# another deployment and stops the teardown. Each removal is verified. With
# PURGE=true it then deletes IDENTITY_DIR (lab CA, OpenBao data, realm
# file), only after both containers are gone. Anonymous volumes that the
# images declare go with their containers. Idempotent: absent
# containers and an absent directory are not errors.
# Inputs (environment): IDENTITY_DIR, PURGE.
set -euo pipefail

D=${IDENTITY_DIR:?}
die() { echo "local-identity: $*" >&2; exit 1; }
sudo -n true 2>/dev/null || die "passwordless sudo is required on the target host"

# present NAME: true when the container exists, false when Docker reports it absent. Any other
# Docker error stops the script, so a daemon failure never reads as "absent".
present() {
  local out
  out=$(sudo docker container inspect --format '{{.Name}}' "$1" 2>&1) && return 0
  grep -qi "no such container" <<<"$out" || die "cannot inspect container $1: ${out##*$'\n'}"
  return 1
}
# owned NAME: true when the container mounts a path under $D, compared as a literal path.
owned() {
  sudo docker container inspect --format '{{range .Mounts}}{{println .Source}}{{end}}' "$1" |
    { while IFS= read -r source; do case "$source" in "$D"/*) exit 0 ;; esac; done; exit 1; }
}

command -v docker >/dev/null || die "docker is required on the target host"
for name in dante-local-keycloak dante-local-openbao; do
  present "$name" || continue
  owned "$name" || die "container $name does not mount $D; it is not this deployment's, so it is left in place"
  # -v: also the container's anonymous volumes (the OpenBao image declares /openbao/file and /openbao/logs).
  sudo docker rm -f -v "$name" >/dev/null || die "cannot remove $name"
  ! present "$name" || die "$name is still present after removal"
  echo "removed $name"
done
if [ "${PURGE:-false}" = true ] && sudo test -e "$D"; then
  # Only a directory that deploy-local-identity made: its marker, or the init record of an older deployment.
  sudo test -e "$D/.dante-local-identity" || sudo test -s "$D/openbao/init.json" ||
    die "$D is not a local identity data directory; it is left in place"
  sudo rm -rf --one-file-system -- "$D"
  ! sudo test -e "$D" || die "$D is still present after purge"
  echo "purged $D"
fi
