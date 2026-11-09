#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Deploy a BMC container artifact without restarting its managed host or DPU.
set -eu
: "${VM_BIN:?VM_BIN is required}"
: "${VM_STATE_DIR:?VM_STATE_DIR is required}"
: "${NICO_LOCAL_BMC_NUMBERS:?Select the managed-host groups explicitly}"
: "${NICO_LOCAL_BMC_IMAGE:?An immutable BMC image reference is required}"
BMC_ROLES=${NICO_LOCAL_BMC_ROLES:-host dpu}
ALLOW_HOST_NETWORK_REARM=${NICO_LOCAL_ALLOW_HOST_NETWORK_REARM:-false}
case "$ALLOW_HOST_NETWORK_REARM" in true|false) ;; *) echo "Network rearm policy must be true or false" >&2; exit 2 ;; esac
if [ "$ALLOW_HOST_NETWORK_REARM" = true ] && [ "$BMC_ROLES" != host ]; then
  echo "Network-first rearm is supported only for an explicitly selected host-only rollout" >&2
  exit 2
fi
# Enable the exception only after the caller verifies a Ready, unallocated QA
# host. The BMC profile reapplies its network-first order without booting it.
for role in $BMC_ROLES; do
  case "$role" in host|dpu) ;; *) echo "BMC roles must be host or dpu" >&2; exit 2 ;; esac
done
printf '%s\n' "$NICO_LOCAL_BMC_IMAGE" |
  grep -Eq '^[A-Za-z0-9][A-Za-z0-9._:/-]*@sha256:[0-9a-f]{64}$' || {
    echo "NICO_LOCAL_BMC_IMAGE must be pinned by sha256 digest" >&2
    exit 2
  }
vm() { "$VM_BIN" --state-dir "$VM_STATE_DIR" "$@"; }
for number in $NICO_LOCAL_BMC_NUMBERS; do
  case "$number" in *[!0-9]*|'') echo "BMC group numbers must be positive integers" >&2; exit 2 ;; esac
  [ "$number" -gt 0 ] || exit 2
  for role in $BMC_ROLES; do
    vm inspect "nico-local-$role-bmc-$number" >/dev/null
  done
done
protected_boots() {
  for number in $NICO_LOCAL_BMC_NUMBERS; do
    for role in host dpu; do
      vm inspect "nico-local-$role-$number" |
        jq -ce '{id, name, state, boot_id: .runtime.boot_id, generation: .runtime.generation, pending_boot_once_network: (.pending_boot_once_network // false), pending_media_boot}'
    done
  done
}
evidence=$(mktemp -d "${TMPDIR:-/tmp}/nico-bmc-image-upgrade.XXXXXX")
finish() {
  result=$?
  trap - EXIT HUP INT TERM
  if [ "$result" -eq 0 ]; then
    rm -rf -- "$evidence"
  else
    printf 'BMC rollout failed; evidence retained at %s\n' "$evidence" >&2
  fi
  exit "$result"
}
trap finish EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
bmc_read() {
  vm shell "$1" -- curl --max-time 10 --fail --silent --show-error --insecure "https://127.0.0.1:8443$2"
}
# The host system ID depends on the BMC hardware profile (Dell:
# System.Embedded.1, HPE: 1); the DPU BMC always serves Systems/Bluefield.
role_system() {
  case "$2" in
    host)
      bmc_read "$1" /redfish/v1/Systems | jq -er '
        if (.Members | length) == 1 and (.Members[0]["@odata.id"] | startswith("/redfish/v1/Systems/"))
        then .Members[0]["@odata.id"] else error("expected exactly one host system") end'
      ;;
    dpu) printf '%s\n' /redfish/v1/Systems/Bluefield ;;
  esac
}
effective_boot() {
  # The BMC profile starts with an empty optional override. It serializes no
  # override keys until a PATCH, whereas clearing one serializes Disabled.
  # Normalize only that exact default; null, partial and unknown overrides
  # remain distinct and are rejected by preflight.
  jq -Sc '.Boot |
    if (has("BootSourceOverrideEnabled") or has("BootSourceOverrideTarget") or
        has("BootSourceOverrideMode") or has("UefiTargetBootSourceOverride"))
    then . else .BootSourceOverrideEnabled = "Disabled" end |
    if .BootSourceOverrideEnabled == "Disabled"
    then del(.BootSourceOverrideTarget, .BootSourceOverrideMode, .UefiTargetBootSourceOverride)
    else . end' "$1"
}
# Restarting the BMC loses its in-memory boot overrides and reapplies its
# profile boot order. Refuse incompatible settings before changing any BMC.
for number in $NICO_LOCAL_BMC_NUMBERS; do
  for role in $BMC_ROLES; do
    bmc="nico-local-$role-bmc-$number"
    system=$(role_system "$bmc" "$role")
    bmc_read "$bmc" "$system" > "$evidence/$bmc.before.json"
    effective_boot "$evidence/$bmc.before.json" > "$evidence/$bmc.before.effective-boot.json"
    jq -e '.BootSourceOverrideEnabled == "Disabled"' "$evidence/$bmc.before.effective-boot.json" >/dev/null || {
      echo "$bmc has an active or unknown boot override; cannot restart its BMC without losing it" >&2
      exit 1
    }
    options=$(jq -er '.Boot.BootOptions["@odata.id"]' "$evidence/$bmc.before.json")
    default_order=$(bmc_read "$bmc" "$options" | jq -c '[.Members[]."@odata.id" | split("/")[-1]]')
    current_order=$(jq -c '.Boot.BootOrder' "$evidence/$bmc.before.json")
    [ "$current_order" = "$default_order" ] || {
      echo "$bmc boot order differs from its startup profile; cannot restart without changing it" >&2
      exit 1
    }
  done
done
before=$(protected_boots)
printf '%s\n' "$before" > "$evidence/protected.before.jsonl"
: > "$evidence/boot.jsonl"
for number in $NICO_LOCAL_BMC_NUMBERS; do
  for role in $BMC_ROLES; do
    bmc="nico-local-$role-bmc-$number"
    vm shell "$bmc" -- sudo -n sh -eu -c '
      image=$1
      defaults=/etc/vm/nico-local-defaults
      [ -f "$defaults" ]
      # Pull by digest before changing the active service configuration.
      if ! podman image exists "$image"; then podman pull "$image"; fi
      image_id=$(podman image inspect --format "{{.Id}}" "$image")
      healthy() {
        [ "$(podman inspect --format "{{.Image}}" nico-bmc 2>/dev/null || true)" = "$image_id" ] &&
        [ "$(podman inspect --format "{{.State.Running}}" nico-bmc 2>/dev/null || true)" = true ] &&
        [ -f /run/vm-nico-bmc-ready ] &&
        curl --max-time 3 --fail --silent --show-error --insecure https://127.0.0.1:8443/redfish/v1/ >/dev/null
      }
      if grep -Fxq "NICO_BMC_IMAGE=$image" "$defaults" && healthy; then
        printf "BMC image already verified: %s (%s)\n" "$image" "$image_id"
        exit 0
      fi
      backup=$(mktemp /etc/vm/nico-local-defaults.before-image.XXXXXX)
      cp --preserve=mode,ownership "$defaults" "$backup"
      staged=$(mktemp /etc/vm/.nico-local-defaults.XXXXXX)
      trap "rm -f -- \"$staged\"" EXIT HUP INT TERM
      sed "/^NICO_BMC_IMAGE=/d" "$defaults" > "$staged"
      printf "NICO_BMC_IMAGE=%s\n" "$image" >> "$staged"
      chmod --reference="$defaults" "$staged"
      chown --reference="$defaults" "$staged"
      mv -f "$staged" "$defaults"
      systemctl restart vm-nico-bmc.service
      attempt=0
      until healthy; do
        attempt=$((attempt + 1))
        if [ "$attempt" -ge 60 ]; then
          printf "BMC artifact failed verification; previous configuration: %s\n" "$backup" >&2
          exit 1
        fi
        sleep 2
      done
      printf "BMC image verified: %s (%s); previous configuration: %s\n" "$image" "$image_id" "$backup"
    ' sh "$NICO_LOCAL_BMC_IMAGE"
    system=$(role_system "$bmc" "$role")
    bmc_read "$bmc" "$system" > "$evidence/$bmc.after.json"
    effective_boot "$evidence/$bmc.after.json" > "$evidence/$bmc.after.effective-boot.json"
    after=$(protected_boots)
    printf '%s\n' "$after" > "$evidence/protected.after.jsonl"
    previous_boot=$(cat "$evidence/$bmc.before.effective-boot.json")
    current_boot=$(cat "$evidence/$bmc.after.effective-boot.json")
    [ "$previous_boot" = "$current_boot" ] || {
      echo "$bmc effective boot settings changed during rollout; stopping" >&2
      exit 1
    }
    jq -ne --argjson allow "$ALLOW_HOST_NETWORK_REARM" \
      --slurpfile before "$evidence/protected.before.jsonl" \
      --slurpfile after "$evidence/protected.after.jsonl" '
      ($before | length) == ($after | length) and
      all(range(0; $before | length); . as $i |
        $before[$i] == $after[$i] or
        ($allow and ($before[$i].name | startswith("nico-local-host-")) and
         ($before[$i].pending_boot_once_network == false) and
         ($after[$i].pending_boot_once_network == true) and
         ($before[$i] | del(.pending_boot_once_network)) == ($after[$i] | del(.pending_boot_once_network))))
    ' >/dev/null || {
      echo "Managed host or DPU runtime or unexpected boot setting changed during BMC rollout; stopping" >&2
      exit 1
    }
    jq -nc --arg name "$bmc" --slurpfile before "$evidence/$bmc.before.json" \
      --slurpfile after "$evidence/$bmc.after.json" \
      '{bmc: $name, before: $before[0].Boot, after: $after[0].Boot}' >> "$evidence/boot.jsonl"
  done
done
jq -nc --arg image "$NICO_LOCAL_BMC_IMAGE" --arg roles "$BMC_ROLES" \
  --argjson allow "$ALLOW_HOST_NETWORK_REARM" \
  --slurpfile before "$evidence/protected.before.jsonl" \
  --slurpfile after "$evidence/protected.after.jsonl" \
  --slurpfile boot "$evidence/boot.jsonl" \
  '{verified: true, image: $image, roles: $roles, allowed_host_network_rearm: $allow, protected_before: $before, protected_after: $after, redfish_boot: $boot}'
