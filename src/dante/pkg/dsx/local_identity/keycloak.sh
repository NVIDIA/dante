#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Starts DANTE's Keycloak on this host with the realm that REALM_JSON
# describes, imported at start. Keycloak keeps an imported realm as it is, so
# when the image, the realm or the issuer changes, the container is created again from
# the new import; otherwise a rerun leaves it running. DANTE does not use
# Keycloak's admin API, so the master realm has no admin user.
# Inputs (environment): IDENTITY_ADDRESS, IDENTITY_DIR, KEYCLOAK_IMAGE, REALM,
# REALM_JSON, HTTP_ISSUER, WAIT_TIMEOUT_SECONDS. REALM_JSON holds the client
# secrets: it is written to a 0600 file that only the Keycloak user reads.
set -euo pipefail

A=${IDENTITY_ADDRESS:?}
D=${IDENTITY_DIR:?}
R=${REALM:?}
# The realm holds client secrets: keep it in an unexported variable before any command runs.
realm=${REALM_JSON:?}
unset REALM_JSON
deadline=$((SECONDS + ${WAIT_TIMEOUT_SECONDS:-600}))

die() { echo "local-identity: $*" >&2; exit 1; }
log() { echo "local-identity: $*"; }

sudo docker image inspect "$KEYCLOAK_IMAGE" >/dev/null 2>&1 || sudo docker pull -q "$KEYCLOAK_IMAGE" >/dev/null ||
  die "cannot pull the pinned Keycloak image"
user=$(sudo docker image inspect --format '{{.Config.User}}' "$KEYCLOAK_IMAGE")
[[ $user =~ ^[0-9]+(:[0-9]+)?$ ]] || die "the Keycloak image does not run as a numeric user"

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
sudo install -d -m 0755 "$D/keycloak"
sudo install -d -m 0700 "$D/keycloak/import"
sudo chown "${user%:*}" "$D/keycloak/import"
printf '%s' "$realm" | sudo install -m 0600 -o "${user%:*}" /dev/stdin "$D/keycloak/import/$R.json"
unset realm
# Keycloak imports every file in the folder: only this realm's stays.
sudo find "$D/keycloak/import" -mindepth 1 -maxdepth 1 ! -name "$R.json" -delete
# Keycloak reads its own 0400 copy of the server key.
sudo install -m 0400 -o "${user%:*}" "$D/pki/server.key" "$D/pki/keycloak.key"

# Keycloak's public address is the issuer in every token it signs. HTTP_ISSUER=true (private networks only) makes
# it the plain-HTTP listener, for site applications that cannot be given the lab CA.
hostname="https://$A:8543"
[ "${HTTP_ISSUER:-false}" = true ] && hostname="http://$A:8580"
args=(start-dev --import-realm --hostname="$hostname" --hostname-backchannel-dynamic=true
  --http-enabled=true --http-host="$A" --http-port=8580 --https-port=8543
  --https-certificate-file=/pki/server.pem --https-certificate-key-file=/pki/keycloak.key)
version=$( { printf '%s\n' "$KEYCLOAK_IMAGE" "${args[*]}"; sudo cat "$D/keycloak/import/$R.json"; } | sha256sum | cut -c1-64)
if present dante-local-keycloak; then
  owned dante-local-keycloak || die "container dante-local-keycloak does not mount $D; it is not this deployment's"
  current=$(sudo docker container inspect --format '{{index .Config.Labels "dante.realm-version"}}' dante-local-keycloak)
  if [ "$current" != "$version" ]; then
    log "the realm or its settings changed: creating Keycloak again"
    sudo docker rm -f -v dante-local-keycloak >/dev/null || die "cannot remove the old Keycloak container"
  fi
fi
if present dante-local-keycloak; then
  # A container that stopped (for example after a failed start) is started again.
  [ "$(sudo docker container inspect --format '{{.State.Running}}' dante-local-keycloak)" = true ] ||
    sudo docker start dante-local-keycloak >/dev/null || die "cannot start dante-local-keycloak"
else
  log "starting Keycloak"
  sudo docker run -d --name dante-local-keycloak --network host --restart unless-stopped --label "dante.realm-version=$version" \
    -v "$D/pki:/pki:ro" -v "$D/keycloak/import:/opt/keycloak/data/import:ro" \
    "$KEYCLOAK_IMAGE" "${args[@]}" >/dev/null
fi
# Ready once the imported realm answers on the issuer's listener (HTTPS checks the lab CA).
probe=(--cacert "$D/pki/ca.pem" "https://$A:8543/realms/$R")
[ "${HTTP_ISSUER:-false}" = true ] && probe=("http://$A:8580/realms/$R")
until curl -fs -o /dev/null --max-time 5 "${probe[@]}"; do
  if [ "$SECONDS" -ge "$deadline" ]; then
    sudo docker ps -a --filter name=dante-local-keycloak --format '{{.Names}} {{.Status}}' >&2 || true
    sudo docker logs --tail 40 dante-local-keycloak 2>&1 | sed 's/^/  /' >&2 || true
    die "Keycloak did not serve realm $R at ${probe[-1]}"
  fi
  sleep 5
done
log "Keycloak is up with realm $R on $A"
