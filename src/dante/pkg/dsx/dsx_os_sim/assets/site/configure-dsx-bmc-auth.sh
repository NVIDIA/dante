#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -Eeuo pipefail

readonly secrets=${DSX_SITE_SECRETS_DIR:?DSX_SITE_SECRETS_DIR is required}
readonly root=${DSX_SITE_ROOT:?DSX_SITE_ROOT is required}
readonly vm="$root/bin/vm"
readonly certificates="$root/certificates"
readonly redfish_password="$secrets/redfish-password"
readonly factory_password="$secrets/redfish-factory-password"
readonly client_config="$secrets/redfish.curl"
readonly bmcs=(
  csc-host-bmc:10.44.1.14
  csc-dpu-bmc:10.44.1.11
  dhs-host-bmc:10.44.1.24
  dhs-dpu-bmc:10.44.1.21
  dh-host-bmc:10.45.1.34
  dh-dpu-bmc:10.45.1.31
  dh2-host-bmc:10.45.1.44
  dh2-dpu-bmc:10.45.1.41
  dh3-host-bmc:10.45.1.54
  dh3-dpu-bmc:10.45.1.51
)
# DSX_SITE_ROLES limits a rerun to some units (e.g. "dhs" after recreating it).
readonly roles=" ${DSX_SITE_ROLES:-csc dhs dh dh2 dh3} "
selected() { [[ $roles == *" ${1%%-*} "* ]]; }

[[ -s "$redfish_password" && -s "$factory_password" && -s "$client_config" ]]
password=$(<"$redfish_password")
factory=$(<"$factory_password")
[[ $password =~ ^[0-9A-Fa-f]{64}$ ]]
[[ $factory =~ ^[0-9A-Fa-f]{64}$ && $factory != "$password" ]]
factory_config=$(mktemp)
payload=$(mktemp)
trap 'rm -f -- "$factory_config" "$payload"' EXIT
chmod 0600 "$factory_config" "$payload"
printf 'user = "root:%s"\n' "$factory" >"$factory_config"
printf '{"Password":"%s"}\n' "$password" >"$payload"

# NICo ingests the DHS and DH units, so their BMCs get factory credentials, as real ones arrive: the host BMCs
# DANTE's factory_password and the DPU BMCs BlueField's default 0penBmc (NICo's DPU default); NICo rotates them to
# the site credential during ingest. They are not secrets: the BMCs are reachable only inside the simulator.
# The BMC image accepts only a 64-hex seed, so they are set through Redfish like the CSC BMCs' site password.
ingest_factory() {
  case $1 in
    dhs-host-bmc|dh-host-bmc|dh2-host-bmc|dh3-host-bmc) echo factory_password ;;
    dhs-dpu-bmc|dh-dpu-bmc|dh2-dpu-bmc|dh3-dpu-bmc) echo 0penBmc ;;
  esac
}

for entry in "${bmcs[@]}"; do
  IFS=: read -r bmc address <<<"$entry"
  selected "$bmc" || continue
  seed=$(ingest_factory "$bmc")
  printf '%s\n' "$factory" | "$vm" shell "$bmc" -- sudo sh -c '
    set -eu
    install -d -m 0755 -o root -g root /etc/nico-local
    pending=$(mktemp /etc/nico-local/.redfish-password.XXXXXX)
    trap '\''rm -f -- "$pending"'\'' EXIT HUP INT TERM
    chmod 0600 "$pending"
    cat >"$pending"
    chown root:root "$pending"
    mv -f -- "$pending" /etc/nico-local/redfish-password
    trap - EXIT HUP INT TERM
  '
  "$vm" shell "$bmc" -- sudo systemctl restart vm-nico-bmc.service
  if [[ ${DSX_BMC_SEED_ONLY:-0} = 1 ]]; then
    continue
  fi
  certificate="$certificates/$bmc.pem"
  url="https://library-bmc/redfish/v1"

  ready=0
  for attempt in {1..30}; do
    if curl --config "$factory_config" --cacert "$certificate" \
        --noproxy library-bmc --resolve "library-bmc:443:$address" \
        --fail --silent --output /dev/null "$url/AccountService/Accounts"; then
      ready=1
      break
    fi
    sleep 2
  done
  [[ $ready = 1 ]] || {
    echo "authenticated Redfish endpoint did not become ready: $bmc ($address)" >&2
    exit 1
  }
  account=$(curl --config "$factory_config" --cacert "$certificate" \
    --noproxy library-bmc --resolve "library-bmc:443:$address" \
    --fail --silent "$url/AccountService/Accounts" |
    python3 -c 'import json,sys; members=json.load(sys.stdin).get("Members", []); print(members[0]["@odata.id"] if len(members) == 1 else "")')
  [[ $account =~ ^/redfish/v1/AccountService/Accounts/[A-Za-z0-9._-]+$ ]] || {
    echo "BMC did not expose exactly one rotatable Redfish account: $bmc" >&2
    exit 1
  }
  if [[ -n $seed ]]; then
    body=$(printf '{"Password":"%s"}' "$seed")
  else
    body=$(<"$payload")
  fi
  code=$(printf '%s\n' "$body" | curl --config "$factory_config" --cacert "$certificate" \
    --noproxy library-bmc --resolve "library-bmc:443:$address" \
    --request PATCH --header 'Content-Type: application/json' \
    --data-binary @- --silent --show-error --output /dev/null \
    --write-out '%{http_code}' "https://library-bmc$account")
  unset body
  [[ $code = 204 ]] || {
    echo "Redfish factory password rotation failed: $bmc (HTTP $code)" >&2
    exit 1
  }
  if [[ -n $seed ]]; then
    printf 'user = "root:%s"\n' "$seed" | curl --config - --cacert "$certificate" --noproxy library-bmc \
      --resolve "library-bmc:443:$address" --fail --silent --show-error \
      --output /dev/null "$url/Systems"
  else
    curl --config "$client_config" --cacert "$certificate" --noproxy library-bmc \
      --resolve "library-bmc:443:$address" --fail --silent --show-error \
      --output /dev/null "$url/Systems"
  fi
  code=$(curl --cacert "$certificate" --noproxy library-bmc \
    --resolve "library-bmc:443:$address" --silent --show-error \
    --output /dev/null --write-out '%{http_code}' "$url/Systems")
  [[ $code = 401 ]]
done
unset factory password

if [[ ${DSX_BMC_SEED_ONLY:-0} = 1 ]]; then
  echo 'PASS seeded Redfish BMC secrets'
  exit 0
fi
echo 'PASS authenticated Redfish BMCs'
