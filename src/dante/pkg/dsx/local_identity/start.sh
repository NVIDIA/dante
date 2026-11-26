#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Starts DANTE's OpenBao on this host: one container on host networking that
# serves TLS on IDENTITY_ADDRESS:8200 with the lab CA's server certificate.
# Idempotent: an existing CA, OpenBao data and init record are reused, and a
# sealed OpenBao (after a host or Docker restart) is unsealed.
# Inputs (environment): IDENTITY_ADDRESS, IDENTITY_DIR, OPENBAO_IMAGE,
# WAIT_TIMEOUT_SECONDS. Nothing secret is printed: the unseal key moves from a
# 0600 file to OpenBao on stdin.
set -euo pipefail

A=${IDENTITY_ADDRESS:?}
D=${IDENTITY_DIR:?}
deadline=$((SECONDS + ${WAIT_TIMEOUT_SECONDS:-600}))

die() { echo "local-identity: $*" >&2; exit 1; }
log() { echo "local-identity: $*"; }

for tool in docker openssl curl python3; do command -v "$tool" >/dev/null || die "$tool is required on the target host"; done
sudo -n true 2>/dev/null || die "passwordless sudo is required on the target host"
ip -4 addr show to "$A/32" | grep -qF "inet $A/" || die "$A is not an address on this host"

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
# HTTPS to OpenBao, verified against the lab CA, whose certificate is public (0644).
bao_api() { curl -fsS --max-time 10 --cacert "$D/pki/ca.pem" "$@"; }

sudo docker image inspect "$OPENBAO_IMAGE" >/dev/null 2>&1 || sudo docker pull -q "$OPENBAO_IMAGE" >/dev/null ||
  die "cannot pull the pinned OpenBao image"
# The server runs as the image's openbao user, which alone may read its data directory.
owner=$(sudo docker run --rm --network none --entrypoint id "$OPENBAO_IMAGE" -u openbao):$(sudo docker run --rm --network none --entrypoint id "$OPENBAO_IMAGE" -g openbao)
[[ $owner =~ ^[0-9]+:[0-9]+$ ]] || die "cannot read the OpenBao image's openbao user"

# data_dir is this task's alone: a marker records it, and destroy purges only a marked directory.
# A directory from a deployment before the marker has the init record instead.
if sudo test -d "$D" && [ -n "$(sudo ls -A "$D")" ] && ! sudo test -e "$D/.dante-local-identity" && ! sudo test -s "$D/openbao/init.json"; then
  die "$D exists and is not a local identity data directory; choose another data_dir"
fi
sudo install -d -m 0755 "$D"
sudo touch "$D/.dante-local-identity"
sudo install -d -m 0755 "$D/openbao" "$D/openbao/config" "$D/pki"
sudo install -d -m 0700 "$D/openbao/data"
sudo chown "$owner" "$D/openbao/data"
sudo chmod 0700 "$D/openbao/data"

# Each key and certificate is written under a .new name and renamed into place once complete, so an
# interrupted run never leaves a partial file that a rerun would keep.
if ! sudo test -s "$D/pki/ca.pem"; then
  sudo openssl req -x509 -newkey rsa:3072 -nodes -days 365 -subj "/CN=dante-local-identity-ca" \
    -keyout "$D/pki/ca.key.new" -out "$D/pki/ca.pem.new" 2>/dev/null
  sudo mv -f "$D/pki/ca.key.new" "$D/pki/ca.key"
  sudo mv -f "$D/pki/ca.pem.new" "$D/pki/ca.pem"
fi
if ! sudo test -s "$D/pki/server.pem"; then
  sudo openssl req -newkey rsa:3072 -nodes -subj "/CN=dante-local-identity" \
    -keyout "$D/pki/server.key.new" -out "$D/pki/server.csr" 2>/dev/null
  printf 'subjectAltName=IP:%s\nextendedKeyUsage=serverAuth\n' "$A" | sudo tee "$D/pki/server.ext" >/dev/null
  sudo openssl x509 -req -in "$D/pki/server.csr" -CA "$D/pki/ca.pem" -CAkey "$D/pki/ca.key" -CAcreateserial \
    -days 365 -extfile "$D/pki/server.ext" -out "$D/pki/server.pem.new" 2>/dev/null
  sudo mv -f "$D/pki/server.key.new" "$D/pki/server.key"
  sudo mv -f "$D/pki/server.pem.new" "$D/pki/server.pem"
fi
# The listener and the certificate name the address: a changed address needs a new deployment.
sudo openssl x509 -in "$D/pki/server.pem" -noout -ext subjectAltName | grep -qwF "IP Address:$A" ||
  die "the server certificate in $D/pki is not for $A; run destroy-local-identity with purge to change the address"
# The certificates are public. The keys stay 0600; OpenBao reads its own 0400 copy of the server key.
sudo chmod 0644 "$D/pki/ca.pem" "$D/pki/server.pem"
sudo chmod 0600 "$D/pki/ca.key" "$D/pki/server.key"
sudo install -m 0400 -o "${owner%:*}" -g "${owner#*:}" "$D/pki/server.key" "$D/pki/openbao.key"

sudo tee "$D/openbao/config/bao.hcl" >/dev/null <<EOF
storage "file" { path = "/openbao/data" }
listener "tcp" {
  address       = "$A:8200"
  tls_cert_file = "/openbao/pki/server.pem"
  tls_key_file  = "/openbao/pki/openbao.key"
}
api_addr      = "https://$A:8200"
disable_mlock = true
EOF
# The OpenBao user reads the configuration, whatever the caller's umask.
sudo chmod 0644 "$D/openbao/config/bao.hcl"

# The container runs the configuration it started with: a changed image, user or configuration, or a
# container from before this label, means creating it again. The data is in $D, so it stays.
version=$( { sudo docker image inspect --format '{{.Id}}' "$OPENBAO_IMAGE"; echo "$owner"; sudo cat "$D/openbao/config/bao.hcl"; } | sha256sum | cut -c1-64)
if present dante-local-openbao; then
  owned dante-local-openbao || die "container dante-local-openbao does not mount $D; it is not this deployment's"
  if [ "$(sudo docker container inspect --format '{{index .Config.Labels "dante.openbao-version"}}' dante-local-openbao)" != "$version" ]; then
    log "the OpenBao image or settings changed: creating its container again"
    sudo docker rm -f -v dante-local-openbao >/dev/null || die "cannot remove the old OpenBao container"
  elif [ "$(sudo docker container inspect --format '{{.State.Running}}' dante-local-openbao)" != true ]; then
    # A container that stopped (for example after a failed start) is started again.
    sudo docker start dante-local-openbao >/dev/null || die "cannot start dante-local-openbao"
  fi
fi
if ! present dante-local-openbao; then
  log "starting OpenBao"
  sudo docker run -d --name dante-local-openbao --network host --restart unless-stopped --user "$owner" \
    --label "dante.openbao-version=$version" \
    -v "$D/openbao/config:/etc/dante-openbao:ro" -v "$D/openbao/data:/openbao/data" -v "$D/pki:/openbao/pki:ro" \
    --entrypoint bao "$OPENBAO_IMAGE" server -config=/etc/dante-openbao/bao.hcl >/dev/null
fi
until status=$(bao_api "https://$A:8200/v1/sys/seal-status" 2>/dev/null); do
  if [ "$SECONDS" -ge "$deadline" ]; then
    sudo docker ps -a --filter name=dante-local-openbao --format '{{.Names}} {{.Status}}' >&2 || true
    sudo docker logs --tail 40 dante-local-openbao 2>&1 | sed 's/^/  /' >&2 || true
    die "OpenBao did not answer at https://$A:8200"
  fi
  sleep 5
done

if ! sudo test -s "$D/openbao/init.json"; then
  grep -q '"initialized":false' <<<"$status" ||
    die "OpenBao is initialized but $D/openbao/init.json is missing; run destroy-local-identity with purge, then deploy again"
  # The record is written to a 0600 file and renamed into place, so a partial write never counts as the record.
  bao_api -X PUT --data '{"secret_shares":1,"secret_threshold":1}' "https://$A:8200/v1/sys/init" |
    sudo install -m 0600 /dev/stdin "$D/openbao/init.json.new"
  sudo mv -f "$D/openbao/init.json.new" "$D/openbao/init.json"
  status=$(bao_api "https://$A:8200/v1/sys/seal-status")
fi
if grep -q '"sealed":true' <<<"$status"; then
  log "unsealing OpenBao"
  # The unseal key travels as a JSON body on stdin, never on a command line or in a log.
  sudo python3 -c 'import json, sys
with open(sys.argv[1]) as f: print(json.dumps({"key": json.load(f)["keys_base64"][0]}))' "$D/openbao/init.json" |
    bao_api -o /dev/null -X PUT --data @- "https://$A:8200/v1/sys/unseal" || die "OpenBao did not unseal"
  bao_api "https://$A:8200/v1/sys/seal-status" | grep -q '"sealed":false' || die "OpenBao is still sealed"
fi
log "OpenBao is up and unsealed on https://$A:8200"
