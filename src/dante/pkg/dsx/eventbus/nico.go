// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

const (
	// NICoEventBusClientID is the Keycloak client nico-api authenticates to
	// the event bus with. It is the client configure-event-bus-keycloak-realm
	// creates for exactly this purpose and the identity the auth-callout's
	// carbide-event-bus permission entry (NICO.v1.>, BMS.v1.NICO.>) is bound
	// to, mirroring dsx-sbom's nico-core <-> event-bus integration.
	NICoEventBusClientID = "carbide-event-bus"
	// NICoEventBusVaultPath is the KV v2 path (under the kv/components mount)
	// the client credential is seeded to; the Vault Secrets Operator syncs it
	// into NICoEventBusSecretName in the NICo namespace.
	NICoEventBusVaultPath = "nico/event-bus-credentials"
	// NICoEventBusSecretName is the Kubernetes Secret nico-api reads its MQTT
	// credential from (key mqtt_auth_by_credential_type, in the
	// {DsxExchangeEventBus={username=...,password=...}} shape NICo expects).
	NICoEventBusSecretName = "nico-event-bus-ssa-credentials"
	// DefaultNICoEventBusMQTTEndpoint is the CSC tier's NATS Service, whose
	// MQTT listener nico-api publishes through.
	DefaultNICoEventBusMQTTEndpoint = "nats.event-bus-csc.svc.cluster.local"
	// DefaultNICoEventBusMQTTPort is the NATS MQTT listener port.
	DefaultNICoEventBusMQTTPort = 1883
	// nicoEventBusEnvironmentVariable is what the nico-api chart renders
	// nico-api.dsxExchangeEventBusConfig into.
	nicoEventBusEnvironmentVariable = "CARBIDE_API_DSX_EXCHANGE_EVENT_BUS"
	// KeycloakClusterHost is NICo's Keycloak as reached from inside the
	// cluster. It is also the token issuer the auth-callout trusts
	// (values/nats-event-bus-{csc,dh}.yaml), so every client that fetches an
	// OAuth2 token for the bus, in-cluster or from the host, must obtain it
	// under this Host or the token's `iss` will not match.
	KeycloakClusterHost = "keycloak.nico-rest.svc.cluster.local:8082"
)

// WireNICoRequest controls WireNICo.
type WireNICoRequest struct {
	// ChartPath is the NICo umbrella chart directory (the deploy-nico-core
	// chart) used for the in-place `helm upgrade --reuse-values`.
	ChartPath string
	// Release and Namespace identify the NICo Helm release (nico/nico-system).
	Release, Namespace string
	ClientID           string
	MQTTEndpoint       string
	MQTTPort           int
	TimeoutSeconds     int
}

func (r WireNICoRequest) withDefaults() WireNICoRequest {
	def := func(v *string, d string) {
		if strings.TrimSpace(*v) == "" {
			*v = d
		}
	}
	def(&r.Release, "nico")
	def(&r.Namespace, "nico-system")
	def(&r.ClientID, NICoEventBusClientID)
	def(&r.MQTTEndpoint, DefaultNICoEventBusMQTTEndpoint)
	if r.MQTTPort <= 0 {
		r.MQTTPort = DefaultNICoEventBusMQTTPort
	}
	if r.TimeoutSeconds <= 0 {
		r.TimeoutSeconds = 300
	}
	return r
}

// WireNICoResult reports the wiring.
type WireNICoResult struct {
	ClientID, MQTTEndpoint string
	MQTTPort               int
	Release, Namespace     string
	// Changed is false when nico-api already carried exactly this
	// configuration and no Helm upgrade or rollout was needed.
	Changed bool
}

// WireNICo connects nico-api to the DSX Exchange event bus: NICo Core's
// [dsx_exchange_event_bus] publisher (NICO.v1.machine.*.state, BMS.v1.NICO.>)
// is off unless its section is present, and no Helm default enables it.
// Ported from dsx-exchange's scripts/07-wire-nico-event-bus.sh, which was the
// one script of that repo the task port had left behind.
//
// Steps: read the client's secret from Keycloak's event-bus realm, seed it
// into Vault, apply a VaultStaticSecret that materializes it in the NICo
// namespace in the credential shape nico-api reads, then `helm upgrade
// --reuse-values` the NICo release with nico-api.dsxExchangeEventBusConfig
// pointed at the CSC tier's MQTT listener with OAuth2 client credentials
// against that realm. Idempotent: when the release already carries this exact
// configuration nothing is upgraded. Postconditions: the nico-api Deployment
// exposes the configuration and the CSC auth-callout logs an authorization
// for the client after the rollout.
func WireNICo(client nico.Client, req WireNICoRequest) (WireNICoResult, error) {
	req = req.withDefaults()
	if strings.TrimSpace(req.ChartPath) == "" {
		return WireNICoResult{}, fmt.Errorf("eventbus.WireNICo: the NICo chart path is required (deploy-nico-core's chart, e.g. <checkout>/helm)")
	}
	output, err := client.RunScriptCapture(wireNICoScript, map[string]string{
		"DANTE_NICO_CHART_PATH":                req.ChartPath,
		"DANTE_NICO_RELEASE":                   req.Release,
		"DANTE_NICO_NAMESPACE":                 req.Namespace,
		"DANTE_NICO_EVENT_BUS_CLIENT_ID":       req.ClientID,
		"DANTE_NICO_EVENT_BUS_MQTT_ENDPOINT":   req.MQTTEndpoint,
		"DANTE_NICO_EVENT_BUS_MQTT_PORT":       strconv.Itoa(req.MQTTPort),
		"DANTE_NICO_EVENT_BUS_TIMEOUT_SECONDS": strconv.Itoa(req.TimeoutSeconds),
		"DANTE_NICO_EVENT_BUS_VAULT_PATH":      NICoEventBusVaultPath,
		"DANTE_NICO_EVENT_BUS_SECRET_NAME":     NICoEventBusSecretName,
		"DANTE_NICO_EVENT_BUS_ENV_VARIABLE":    nicoEventBusEnvironmentVariable,
		"DANTE_EVENT_BUS_KEYCLOAK_HOST":        KeycloakClusterHost,
	})
	if err != nil {
		return WireNICoResult{}, fmt.Errorf("eventbus.WireNICo: %w\n%s", err, strings.TrimSpace(output))
	}
	return WireNICoResult{
		ClientID: req.ClientID, MQTTEndpoint: req.MQTTEndpoint, MQTTPort: req.MQTTPort,
		Release: req.Release, Namespace: req.Namespace,
		Changed: markerValue(output, "DANTE_NICO_EVENT_BUS_CHANGED") == "true",
	}, nil
}

// NICoEventBusValues returns the nico-api Helm values WireNICo set on a live
// NICo release, nested under "nico-api", so deploy-nico-core can carry them
// through its own `helm upgrade` instead of silently dropping the wiring (it
// installs from its default values file, not --reuse-values; that is how the
// lab lost the integration on a NICo redeploy). Empty when the release does
// not carry the configuration or the credential Secret is gone, in which case
// nothing is preserved and wire-nico-event-bus has to run again.
func NICoEventBusValues(client nico.Client, release, namespace string) (map[string]any, error) {
	if strings.TrimSpace(release) == "" {
		release = "nico"
	}
	if strings.TrimSpace(namespace) == "" {
		namespace = "nico-system"
	}
	output, err := client.RunScriptCapture(nicoEventBusValuesScript, map[string]string{
		"DANTE_NICO_RELEASE":               release,
		"DANTE_NICO_NAMESPACE":             namespace,
		"DANTE_NICO_EVENT_BUS_SECRET_NAME": NICoEventBusSecretName,
	})
	if err != nil {
		return nil, fmt.Errorf("eventbus.NICoEventBusValues: %w", err)
	}
	raw := markerValue(output, "DANTE_NICO_EVENT_BUS_VALUES")
	if raw == "" || raw == "{}" {
		return nil, nil
	}
	values := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, fmt.Errorf("eventbus.NICoEventBusValues: decode preserved values: %w", err)
	}
	if len(values) == 0 {
		return nil, nil
	}
	return map[string]any{"nico-api": values}, nil
}

// markerValue returns the value of a `KEY=value` line in a script's output.
func markerValue(output, key string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, key+"=") {
			return strings.TrimPrefix(line, key+"=")
		}
	}
	return ""
}

// wireNICoScript runs on the target host. Secrets never reach stdout: the
// client secret travels in shell variables and a mode-600 temp file only.
const wireNICoScript = `
set -euo pipefail
K="microk8s kubectl"
chart="${DANTE_NICO_CHART_PATH}"
release="${DANTE_NICO_RELEASE}"
ns="${DANTE_NICO_NAMESPACE}"
client_id="${DANTE_NICO_EVENT_BUS_CLIENT_ID}"
endpoint="${DANTE_NICO_EVENT_BUS_MQTT_ENDPOINT}"
port="${DANTE_NICO_EVENT_BUS_MQTT_PORT}"
timeout="${DANTE_NICO_EVENT_BUS_TIMEOUT_SECONDS}"
vault_path="${DANTE_NICO_EVENT_BUS_VAULT_PATH}"
secret_name="${DANTE_NICO_EVENT_BUS_SECRET_NAME}"
env_var="${DANTE_NICO_EVENT_BUS_ENV_VARIABLE}"
REALM=event-bus

echo "== preconditions =="
[ -f "$chart/Chart.yaml" ] || { echo "PRECONDITION FAILED: NICo chart not found at $chart (deploy-nico-core's checkout <source_path>/helm)" >&2; exit 1; }
helm status "$release" -n "$ns" >/dev/null 2>&1 || { echo "PRECONDITION FAILED: Helm release $release missing in $ns (run deploy-nico-core)" >&2; exit 1; }
$K -n "$ns" get deployment nico-api >/dev/null 2>&1 || { echo "PRECONDITION FAILED: nico-api Deployment missing in $ns" >&2; exit 1; }
$K -n event-bus-csc get statefulset nats >/dev/null 2>&1 || { echo "PRECONDITION FAILED: event-bus-csc NATS missing (run deploy-event-bus)" >&2; exit 1; }
$K -n vault-secrets-operator-system get vaultauth vault-dgxc-dsx-auth >/dev/null 2>&1 || { echo "PRECONDITION FAILED: VaultAuth vault-dgxc-dsx-auth missing (run bootstrap-event-bus-vault and deploy-event-bus)" >&2; exit 1; }
$K -n vault get pod vault-0 >/dev/null 2>&1 || { echo "PRECONDITION FAILED: vault-0 missing in namespace vault" >&2; exit 1; }
getent hosts "${endpoint%%:*}" >/dev/null 2>&1 || $K -n event-bus-csc get svc nats >/dev/null 2>&1 || { echo "PRECONDITION FAILED: MQTT endpoint $endpoint does not resolve and event-bus-csc/nats is missing" >&2; exit 1; }

echo "== Keycloak: secret of client $client_id in realm $REALM =="
KC_IP=$($K -n nico-rest get service keycloak -o jsonpath='{.spec.clusterIP}')
KC_BASE="http://${KC_IP}:8082"
ADMIN_TOKEN=$(curl -sf -X POST "$KC_BASE/realms/master/protocol/openid-connect/token" \
  -d grant_type=password -d client_id=admin-cli \
  -d username=admin -d password=admin | sed -n 's/.*"access_token":"\([^"]*\).*/\1/p')
[ -n "$ADMIN_TOKEN" ] || { echo "PRECONDITION FAILED: could not obtain a Keycloak admin token from $KC_BASE" >&2; exit 1; }
kc() { curl -sf -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" "$@"; }
cid=$(kc "$KC_BASE/admin/realms/$REALM/clients?clientId=$client_id" | python3 -c 'import json,sys; c=json.load(sys.stdin); print(c[0]["id"] if c else "")')
[ -n "$cid" ] || { echo "PRECONDITION FAILED: Keycloak client $client_id missing in realm $REALM (run configure-event-bus-keycloak-realm)" >&2; exit 1; }
client_secret=$(kc "$KC_BASE/admin/realms/$REALM/clients/$cid/client-secret" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("value",""))')
[ -n "$client_secret" ] || { echo "PRECONDITION FAILED: Keycloak client $client_id has no secret" >&2; exit 1; }
echo "  client found (secret length ${#client_secret}, not printed)"

echo "== Vault: kv/components/$vault_path =="
export VAULT_SKIP_VERIFY=true
VAULT_TOKEN=$($K get secret -n vault vaultroottoken -o jsonpath='{.data.token}' | base64 -d)
[ -n "$VAULT_TOKEN" ] || { echo "PRECONDITION FAILED: vault/vaultroottoken Secret is empty" >&2; exit 1; }
vexec() {
  $K exec -n vault vault-0 -c vault -- env VAULT_SKIP_VERIFY=true VAULT_TOKEN="$VAULT_TOKEN" vault "$@"
}
current_client=$(vexec kv get -field=client_id "kv/components/$vault_path" 2>/dev/null || true)
current_secret=$(vexec kv get -field=secret "kv/components/$vault_path" 2>/dev/null || true)
if [ "$current_client" = "$client_id" ] && [ "$current_secret" = "$client_secret" ]; then
  echo "  credential already current"
else
  vexec kv put "kv/components/$vault_path" client_id="$client_id" secret="$client_secret" >/dev/null
  echo "  credential seeded"
fi

echo "== VaultStaticSecret $ns/$secret_name =="
cat <<EOF | $K apply -f - >/dev/null
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata:
  name: ${secret_name}
  namespace: ${ns}
spec:
  type: kv-v2
  vaultAuthRef: vault-secrets-operator-system/vault-dgxc-dsx-auth
  mount: kv/components
  path: ${vault_path}
  refreshAfter: 60s
  rolloutRestartTargets:
    - kind: Deployment
      name: nico-api
  destination:
    name: ${secret_name}
    create: true
    overwrite: true
    type: Opaque
    transformation:
      excludeRaw: true
      excludes:
        - .*
      templates:
        mqtt_auth_by_credential_type:
          text: |-
            {{- \$clientID := get .Secrets "client_id" -}}{{- \$clientSecret := get .Secrets "secret" -}}{{- printf "{DsxExchangeEventBus={username=%q,password=%q}}" \$clientID \$clientSecret -}}
EOF
# VSO emits only a SecretSynced Event (no status condition), so poll for the
# destination Secret's key instead of kubectl wait.
for attempt in $(seq 1 45); do
  synced=$($K -n "$ns" get secret "$secret_name" -o jsonpath='{.data.mqtt_auth_by_credential_type}' 2>/dev/null || true)
  if [ -n "$synced" ]; then break; fi
  [ "$attempt" -ne 45 ] || { echo "POSTCONDITION FAILED: Secret $ns/$secret_name was not synced by the Vault Secrets Operator within 90s" >&2; $K -n "$ns" describe vaultstaticsecret "$secret_name" 2>/dev/null | tail -15 >&2; exit 1; }
  sleep 2
done
echo "  Secret synced"

echo "== nico-api: dsxExchangeEventBusConfig =="
token_url="http://${DANTE_EVENT_BUS_KEYCLOAK_HOST}/realms/${REALM}/protocol/openid-connect/token"
config="{enabled=true,mqtt_endpoint=\"${endpoint}\",mqtt_broker_port=${port},auth={auth_mode=\"oauth2\",oauth2={token_url=\"${token_url}\",scopes=[\"mqtt\"]}}}"
current=$(helm get values "$release" -n "$ns" -o json 2>/dev/null | python3 -c 'import json,sys; d=json.load(sys.stdin) or {}; print((d.get("nico-api") or {}).get("dsxExchangeEventBusConfig",""))')
current_env=$($K -n "$ns" get deployment nico-api -o jsonpath="{.spec.template.spec.containers[?(@.name=='nico-api')].env[?(@.name=='${env_var}')].value}" 2>/dev/null || true)
[ -n "$current_env" ] || current_env=$($K -n "$ns" get deployment nico-api -o jsonpath="{.spec.template.spec.containers[0].env[?(@.name=='${env_var}')].value}" 2>/dev/null || true)
changed=false
if [ "$current" = "$config" ] && [ "$current_env" = "$config" ]; then
  echo "  release already carries this configuration; no upgrade needed"
else
  values_file=$(mktemp)
  chmod 600 "$values_file"
  trap 'rm -f "$values_file"' EXIT
  cat >"$values_file" <<EOF
nico-api:
  dsxExchangeEventBusConfig: >-
    ${config}
  extraEnv:
    - name: CARBIDE_CREDENTIALS_ENV_ENABLED
      value: "true"
    - name: CARBIDE_STATIC_CREDENTIAL__MQTT_AUTH_BY_CREDENTIAL_TYPE
      valueFrom:
        secretKeyRef:
          name: ${secret_name}
          key: mqtt_auth_by_credential_type
EOF
  echo "  helm upgrade $release $chart -n $ns --reuse-values (only nico-api.dsxExchangeEventBusConfig and nico-api.extraEnv change)"
  helm upgrade "$release" "$chart" -n "$ns" --reuse-values -f "$values_file" --timeout "${timeout}s" >/dev/null
  changed=true
fi
started=$(date -u +%Y-%m-%dT%H:%M:%SZ)
$K -n "$ns" rollout status deployment/nico-api --timeout="${timeout}s" >/dev/null

echo "== postconditions =="
rendered=$($K -n "$ns" get deployment nico-api -o jsonpath="{.spec.template.spec.containers[*].env[?(@.name=='${env_var}')].value}")
[ "$rendered" = "$config" ] || { echo "POSTCONDITION FAILED: nico-api Deployment does not carry ${env_var}=${config} (got: ${rendered:-<unset>})" >&2; exit 1; }
echo "  nico-api carries ${env_var}"
# The proof is an authorization for the client after the *current* nico-api
# started: the upgrade time when this run rolled it, otherwise the running
# pod's start time (a stale match from an earlier pod would prove nothing).
if [ "$changed" = true ]; then
  since_time="$started"
else
  since_time=$($K -n "$ns" get pods -l app.kubernetes.io/name=nico-api --field-selector=status.phase=Running -o jsonpath='{.items[0].status.startTime}' 2>/dev/null || true)
  [ -n "$since_time" ] || since_time="$started"
fi
# Capture to a file before grepping: with pipefail, grep -q closing the pipe
# early makes kubectl exit 141 and the loop would never see the match.
callout_log=$(mktemp)
trap 'rm -f "$callout_log" ${values_file:-}' EXIT
deadline=$(( $(date +%s) + timeout ))
while :; do
  $K -n event-bus-csc logs -l app.kubernetes.io/name=auth-callout --tail=-1 --since-time="$since_time" >"$callout_log" 2>/dev/null || true
  if grep -q "\"azp\":\"${client_id}\"" "$callout_log"; then break; fi
  if [ "$(date +%s)" -ge "$deadline" ]; then
    echo "POSTCONDITION FAILED: the event-bus-csc auth-callout logged no authorization for ${client_id} since ${since_time} (nico-api start) within ${timeout}s" >&2
    $K -n "$ns" logs deployment/nico-api --since-time="$since_time" 2>/dev/null | grep -iE "mqtt|dsx|exchange|event.?bus" | tail -10 >&2 || true
    exit 1
  fi
  sleep 10
done
echo "  auth-callout authorized ${client_id} after nico-api started at ${since_time} (nico-api is publishing on the bus)"
echo "DANTE_NICO_EVENT_BUS_CHANGED=${changed}"
`

// nicoEventBusValuesScript prints the nico-api values WireNICo manages as one
// JSON marker line, or {} when the wiring is absent or its Secret is gone.
const nicoEventBusValuesScript = `
set -eu
K="microk8s kubectl"
release="${DANTE_NICO_RELEASE}"
ns="${DANTE_NICO_NAMESPACE}"
secret_name="${DANTE_NICO_EVENT_BUS_SECRET_NAME}"
values="{}"
if helm status "$release" -n "$ns" >/dev/null 2>&1 && $K -n "$ns" get secret "$secret_name" >/dev/null 2>&1; then
  values=$(helm get values "$release" -n "$ns" -o json 2>/dev/null | python3 -c '
import json, sys
d = json.load(sys.stdin) or {}
api = d.get("nico-api") or {}
config = api.get("dsxExchangeEventBusConfig") or ""
out = {}
if config:
    out["dsxExchangeEventBusConfig"] = config
    if api.get("extraEnv"):
        out["extraEnv"] = api["extraEnv"]
print(json.dumps(out, separators=(",", ":")))
' 2>/dev/null || echo "{}")
fi
echo "DANTE_NICO_EVENT_BUS_VALUES=${values}"
`
