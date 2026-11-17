#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Every BMC starts on its factory credentials, as DANTE's and real ones do: the host BMCs bmc-mock's factory_password,
# the DPU BMCs BlueField's 0penBmc, which a DPU BMC accepts only to change it (403 PasswordChangeRequired elsewhere).
# Accounts persist across BMC restarts (vm-bmc-mock's --state-file). NICo's ingest rotates the DHS and DH BMCs to the
# site credential, so this only checks them. The CSC is not ingested: its BMCs get the site credential here, once, and
# again only after a factory reset (check-dsx-new-hardware-contracts.sh resets the DPU BMCs). Rerunning is safe.
set -Eeuo pipefail

readonly secrets=${DSX_SITE_SECRETS_DIR:?DSX_SITE_SECRETS_DIR is required}
readonly root=${DSX_SITE_ROOT:?DSX_SITE_ROOT is required}
readonly certificates="$root/certificates"
readonly redfish_password="$secrets/redfish-password"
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

[[ -s "$redfish_password" && -s "$client_config" ]]
password=$(<"$redfish_password")
[[ $password =~ ^[0-9A-Fa-f]{64}$ ]]
factory_config=$(mktemp)
payload=$(mktemp)
trap 'rm -f -- "$factory_config" "$payload"' EXIT
chmod 0600 "$factory_config" "$payload"
printf '{"Password":"%s"}\n' "$password" >"$payload"

for entry in "${bmcs[@]}"; do
  IFS=: read -r bmc address <<<"$entry"
  selected "$bmc" || continue
  case $bmc in
    *-host-bmc) factory=factory_password ;;
    *-dpu-bmc) factory=0penBmc ;;
  esac
  printf 'user = "root:%s"\n' "$factory" >"$factory_config"
  certificate="$certificates/$bmc.pem"
  url="https://library-bmc/redfish/v1"
  status() {
    curl --cacert "$certificate" --noproxy library-bmc --resolve "library-bmc:443:$address" \
      --silent --output /dev/null --write-out '%{http_code}' "$@"
  }

  ready=0
  for attempt in {1..60}; do
    if [[ $(status "$url/Systems") == 401 ]]; then
      ready=1
      break
    fi
    sleep 2
  done
  [[ $ready = 1 ]] || {
    echo "authenticated Redfish endpoint did not become ready: $bmc ($address)" >&2
    exit 1
  }

  if [[ $(status --config "$client_config" "$url/Systems") == 200 ]]; then
    echo "PASS $bmc: site credential"
    continue
  fi
  # Factory credentials are accepted at least by AccountService on every BMC.
  [[ $(status --config "$factory_config" "$url/AccountService/Accounts") == 200 ]] || {
    echo "BMC accepts neither the site credential nor its factory credential: $bmc" >&2
    exit 1
  }
  if [[ $bmc != csc-* ]]; then
    echo "PASS $bmc: factory credential (NICo's ingest rotates it)"
    continue
  fi
  account=$(curl --config "$factory_config" --cacert "$certificate" \
    --noproxy library-bmc --resolve "library-bmc:443:$address" \
    --fail --silent "$url/AccountService/Accounts" |
    python3 -c 'import json,sys; members=json.load(sys.stdin).get("Members", []); print(members[0]["@odata.id"] if len(members) == 1 else "")')
  [[ $account =~ ^/redfish/v1/AccountService/Accounts/[A-Za-z0-9._-]+$ ]] || {
    echo "BMC did not expose exactly one rotatable Redfish account: $bmc" >&2
    exit 1
  }
  code=$(curl --config "$factory_config" --cacert "$certificate" \
    --noproxy library-bmc --resolve "library-bmc:443:$address" \
    --request PATCH --header 'Content-Type: application/json' \
    --data-binary @"$payload" --silent --show-error --output /dev/null \
    --write-out '%{http_code}' "https://library-bmc$account")
  [[ $code = 200 || $code = 204 ]] || {
    echo "Redfish factory password rotation failed: $bmc (HTTP $code)" >&2
    exit 1
  }
  [[ $(status --config "$client_config" "$url/Systems") == 200 ]] || {
    echo "the site credential does not work after the rotation: $bmc" >&2
    exit 1
  }
  echo "PASS $bmc: rotated to the site credential"
done
unset password

echo 'PASS authenticated Redfish BMCs'
