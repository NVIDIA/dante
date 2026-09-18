// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package keycloak holds the shell snippets dante's event-bus and
// LaunchLayer scripts share for talking to NICo's in-cluster Keycloak.
package keycloak

// ClusterHost is NICo's Keycloak as reached from inside the cluster, and the
// token issuer the event bus trusts: every OAuth2 token for the bus must be
// minted under this Host or its `iss` will not match.
const ClusterHost = "keycloak.nico-rest.svc.cluster.local:8082"

// ClientSecretShellFunction defines `keycloak_client_secret <realm> <client>
// [fallback_file]` for the target-host scripts. It reads the client's current
// secret from Keycloak's admin API (the source of truth; the Service IP is
// resolved with microk8s kubectl) and only falls back to a file when Keycloak
// itself cannot be reached. The file copies configure-event-bus-keycloak-realm
// writes default to /tmp and do not survive a host reboot, and a copy from an
// earlier realm is silently stale: seeding Vault from such a copy broke NATS
// auth for every LaunchLayer service on a live lab. The secret is written to
// stdout only, never echoed elsewhere.
const ClientSecretShellFunction = `
keycloak_client_secret() {
  local realm="$1" client_id="$2" fallback="${3:-}" kc_ip admin cid secret
  kc_ip=$(microk8s kubectl -n nico-rest get service keycloak -o jsonpath='{.spec.clusterIP}' 2>/dev/null || true)
  if [ -n "$kc_ip" ]; then
    admin=$(curl -sf -m 20 -X POST "http://${kc_ip}:8082/realms/master/protocol/openid-connect/token" \
      -d grant_type=password -d client_id=admin-cli -d username=admin -d password=admin 2>/dev/null \
      | sed -n 's/.*"access_token":"\([^"]*\).*/\1/p')
    if [ -n "$admin" ]; then
      cid=$(curl -sf -m 20 -H "Authorization: Bearer $admin" "http://${kc_ip}:8082/admin/realms/${realm}/clients?clientId=${client_id}" 2>/dev/null \
        | python3 -c 'import json,sys; c=json.load(sys.stdin); print(c[0]["id"] if c else "")' 2>/dev/null || true)
      if [ -n "$cid" ]; then
        secret=$(curl -sf -m 20 -H "Authorization: Bearer $admin" "http://${kc_ip}:8082/admin/realms/${realm}/clients/${cid}/client-secret" 2>/dev/null \
          | python3 -c 'import json,sys; print(json.load(sys.stdin).get("value",""))' 2>/dev/null || true)
        if [ -n "$secret" ]; then printf '%s' "$secret"; return 0; fi
      fi
      echo "Keycloak realm ${realm} has no client ${client_id} (run configure-event-bus-keycloak-realm)" >&2
      return 1
    fi
  fi
  if [ -n "$fallback" ] && [ -s "$fallback" ]; then
    echo "warning: Keycloak unreachable; using ${client_id} secret from ${fallback}, which may be stale" >&2
    cat "$fallback"
    return 0
  fi
  echo "could not obtain the Keycloak client secret for ${client_id} (realm ${realm}): Keycloak unreachable and no usable ${fallback:-secret file}" >&2
  return 1
}
`
