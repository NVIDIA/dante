// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// DefaultKeycloakSecretsDir is where ConfigureKeycloakRealm writes client
// secrets on the target host when Config.SecretsDir is left empty. The
// original manual script wrote to ~/dante-nico-ll/.secrets, which assumed a
// live checkout of that repo on the target host; this task doesn't require
// one, so it gets its own directory instead. Deliberately an absolute path,
// not a "~/..." one: a leading "~" only expands when it's the literal first
// character of an UNQUOTED shell word, which this string never is by the
// time it reaches a script (it always arrives already inside a variable,
// e.g. "${SECRETS_DIR}", where tilde expansion never applies) -- using "~"
// here silently created a literal directory named "~" instead of resolving
// to $HOME, found the hard way on a live run.
const DefaultKeycloakSecretsDir = "/tmp/dante-event-bus-secrets"

// ConfigureKeycloakRealm creates a dedicated Keycloak realm + client-credentials
// clients for event-bus's auth-callout to validate against, reusing NICo's
// own already-running Keycloak instance instead of standing up a second one.
// Ported from dsx-exchange's scripts/04-keycloak-event-bus-realm.sh.
// Idempotent -- uses create-if-absent semantics throughout. Client secrets
// are written to secretsDir on the target host (mode 600, directory mode
// 700), never returned or logged.
func ConfigureKeycloakRealm(client nico.Client, secretsDir string, frontendURLs ...string) error {
	frontendURL := ""
	if len(frontendURLs) > 0 {
		frontendURL = frontendURLs[0]
	}
	if strings.TrimSpace(secretsDir) == "" {
		secretsDir = DefaultKeycloakSecretsDir
	}
	return client.RunScript(configureKeycloakRealmScript, map[string]string{
		"DANTE_EVENT_BUS_KEYCLOAK_SECRETS_DIR": secretsDir,
		"DANTE_EVENT_BUS_FRONTEND_URL":         frontendURL,
	})
}

const configureKeycloakRealmScript = `
KC_IP=$(microk8s kubectl -n nico-rest get service keycloak -o jsonpath='{.spec.clusterIP}')
KC_BASE="http://${KC_IP}:8082"
REALM="event-bus"
SECRETS_DIR="${DANTE_EVENT_BUS_KEYCLOAK_SECRETS_DIR}"

echo "== admin token =="
ADMIN_TOKEN=$(curl -sf -X POST "$KC_BASE/realms/master/protocol/openid-connect/token" \
  -d grant_type=password -d client_id=admin-cli \
  -d username=admin -d password=admin | sed -n 's/.*"access_token":"\([^"]*\).*/\1/p')

kc() { curl -sf -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" "$@"; }

echo "== realm =="
if ! kc "$KC_BASE/admin/realms/$REALM" -o /dev/null -w '%{http_code}' | grep -q 200; then
  kc -X POST "$KC_BASE/admin/realms" -d "{\"realm\":\"$REALM\",\"enabled\":true}"
  echo "realm created"
else
  echo "realm already exists, skipping"
fi

if [ -n "${DANTE_EVENT_BUS_FRONTEND_URL}" ]; then
  realm_file=$(mktemp)
  chmod 600 "$realm_file"
  kc "$KC_BASE/admin/realms/$REALM" > "$realm_file"
  python3 - "$realm_file" <<'PY_REALM'
import json, os, sys
path = sys.argv[1]
with open(path) as source:
    realm = json.load(source)
realm.setdefault("attributes", {})["frontendUrl"] = os.environ["DANTE_EVENT_BUS_FRONTEND_URL"]
with open(path, "w") as destination:
    json.dump(realm, destination)
PY_REALM
  kc -X PUT "$KC_BASE/admin/realms/$REALM" --data-binary "@$realm_file"
  rm -f "$realm_file"
fi

first_json_field() {
  grep -o "\"$2\":\"[^\"]*\"" <<<"$1" | head -1 | sed 's/.*:"\(.*\)"/\1/' || true
}

create_client() {
  local client_id="$1"
  local resp existing
  resp=$(kc "$KC_BASE/admin/realms/$REALM/clients?clientId=$client_id")
  existing=$(first_json_field "$resp" id)
  if [ -n "$existing" ]; then
    echo "  client $client_id already exists ($existing), skipping"
    return
  fi
  kc -X POST "$KC_BASE/admin/realms/$REALM/clients" -d "{
    \"clientId\": \"$client_id\",
    \"enabled\": true,
    \"protocol\": \"openid-connect\",
    \"publicClient\": false,
    \"serviceAccountsEnabled\": true,
    \"standardFlowEnabled\": false,
    \"directAccessGrantsEnabled\": false
  }"
  echo "  client $client_id created"
}

echo "== client scope 'mqtt' =="
existing_scope=$(kc "$KC_BASE/admin/realms/$REALM/client-scopes" | grep -o '"name":"mqtt"' || true)
if [ -z "$existing_scope" ]; then
  kc -X POST "$KC_BASE/admin/realms/$REALM/client-scopes" -d '{
    "name": "mqtt",
    "protocol": "openid-connect",
    "attributes": {"include.in.token.scope": "true", "display.on.consent.screen": "false"}
  }'
  echo "  client scope 'mqtt' created"
else
  echo "  client scope 'mqtt' already exists, skipping"
fi
MQTT_SCOPE_ID=$(kc "$KC_BASE/admin/realms/$REALM/client-scopes" | grep -o '{"id":"[^"]*","name":"mqtt"' | sed 's/{"id":"\([^"]*\)".*/\1/')
kc -X PUT "$KC_BASE/admin/realms/$REALM/default-default-client-scopes/$MQTT_SCOPE_ID" || true

echo "== clients =="
create_client launchlayer
create_client csc-admin-test
create_client carbide-event-bus

echo "== ensure 'mqtt' scope attached to existing clients =="
for client_id in launchlayer csc-admin-test carbide-event-bus; do
  cid=$(first_json_field "$(kc "$KC_BASE/admin/realms/$REALM/clients?clientId=$client_id")" id)
  kc -X PUT "$KC_BASE/admin/realms/$REALM/clients/$cid/default-client-scopes/$MQTT_SCOPE_ID" || true
done

echo "== client secrets: written to ${SECRETS_DIR} (mode 600, not printed) =="
mkdir -p "${SECRETS_DIR}"
chmod 700 "${SECRETS_DIR}"
for client_id in launchlayer csc-admin-test carbide-event-bus; do
  resp=$(kc "$KC_BASE/admin/realms/$REALM/clients?clientId=$client_id")
  secret=$(first_json_field "$resp" secret)
  echo -n "$secret" > "${SECRETS_DIR}/${client_id}.secret"
  chmod 600 "${SECRETS_DIR}/${client_id}.secret"
  echo "  $client_id -> ${SECRETS_DIR}/${client_id}.secret (len=${#secret})"
done

echo "Keycloak event-bus realm setup complete. Token endpoint:"
echo "  $KC_BASE/realms/$REALM/protocol/openid-connect/token"
echo "JWKS endpoint (for auth-callout.serviceConfig.jwks.url):"
echo "  $KC_BASE/realms/$REALM/protocol/openid-connect/certs"
`
