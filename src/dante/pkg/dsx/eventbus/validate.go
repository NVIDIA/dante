// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/keycloak"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// Validate runs the full event-bus post-deploy check suite (pod readiness,
// JetStream stream health, Gateway route attachment, CSC<->DH leafnode
// federation, an OAuth2 auth + pub/sub round trip, NICo<->event-bus wiring,
// and mTLS enforcement on the MQTT listener) and returns a real error --
// not just a logged warning -- if any check fails. Ported from
// dsx-exchange's scripts/06-validate-event-bus.sh, which was itself
// designed to double as a task's own success gate. Non-destructive: creates
// and deletes its own throwaway test pod only.
//
// secretsDir must match whatever ConfigureKeycloakRealm was run with (the
// OAuth2 check reads launchlayer.secret from it); pass "" to use
// DefaultKeycloakSecretsDir.
func Validate(client nico.Client, secretsDir string) error {
	if strings.TrimSpace(secretsDir) == "" {
		secretsDir = DefaultKeycloakSecretsDir
	}
	environment, err := client.HelperPodEnvironment("natsio/nats-box:0.14.5", map[string]string{
		"DANTE_EVENT_BUS_KEYCLOAK_SECRETS_DIR": secretsDir,
		"DANTE_EVENT_BUS_KEYCLOAK_HOST":        keycloak.ClusterHost,
	})
	if err != nil {
		return err
	}
	output, err := client.RunScriptCapture(validateEventBusScript, environment)
	if err != nil {
		return fmt.Errorf("event-bus validation failed:\n%s\n%w", output, err)
	}
	return nil
}

const validateEventBusScript = keycloak.ClientSecretShellFunction + nico.HelperPodShell + `
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
SECRETS_DIR="${DANTE_EVENT_BUS_KEYCLOAK_SECRETS_DIR}"
KC="microk8s kubectl"
FAILURES=0
KC_IP=$($KC -n nico-rest get service keycloak -o jsonpath='{.spec.clusterIP}')
KC_BASE="http://${KC_IP}:8082"
# Keycloak derives a token's issuer from the request's Host header. The
# auth-callout trusts the in-cluster issuer (http://<KC_HOST>/realms/event-bus,
# what nico-api and the LaunchLayer services use), so the host-side token
# request must present that Host or the bus rejects the token with
# "token has invalid issuer" (seen live as "Authorization Violation").
KC_HOST="${DANTE_EVENT_BUS_KEYCLOAK_HOST}"

check() {
  local desc="$1"; shift
  if "$@" >/tmp/validate-event-bus.out 2>&1; then
    echo "PASS: $desc"
  else
    echo "FAIL: $desc"
    sed 's/^/    /' /tmp/validate-event-bus.out
    FAILURES=$((FAILURES + 1))
  fi
}

echo "== pod readiness =="
# Exclude Completed pods (one-shot Jobs like the *-nats-streams stream
# creators) -- a finished Job pod correctly reports 0 ready containers
# forever, that's success, not a readiness failure. The upstream script
# this was ported from didn't account for this and would perma-fail once
# any such Job existed in the namespace.
for ns in event-bus-csc event-bus-dh; do
  check "$ns: all pods Ready" bash -c "
    [ -z \"\$($KC -n $ns get pods --no-headers | awk '\$3 != \"Completed\" {print \$2}' | grep -v -E '^([0-9]+)/\1\$')\" ]
  "
done

echo "== JetStream streams =="
for ns in event-bus-csc event-bus-dh; do
  check "$ns: all JetStream streams Ready" bash -c "
    [ -z \"\$($KC -n $ns get streams.jetstream.nats.io -o jsonpath='{range .items[*]}{.status.conditions[?(@.type==\"Ready\")].status}{\"\n\"}{end}' | grep -v True)\" ] && \
    [ -n \"\$($KC -n $ns get streams.jetstream.nats.io --no-headers | head -1)\" ]
  "
done

echo "== Gateway routes attached =="
for ns in event-bus-csc event-bus-dh; do
  check "$ns: all Gateway listeners have attachedRoutes > 0" bash -c "
    [ -z \"\$($KC get gateway -n $ns event-bus-gateway -o jsonpath='{range .status.listeners[*]}{.attachedRoutes}{\"\n\"}{end}' | grep -x 0)\" ]
  "
done

echo "== CSC<->DH leafnode federation =="
# The monitor reports one server, and leaf connections can land on any replica.
# Inspect the full StatefulSet rather than requiring a connection on nats-0.
check_csc_leaf_connections() {
  local pods pod response count total=0
  response=$($KC -n event-bus-csc get statefulset nats -o json) || return 1
  pods=$(printf '%s' "$response" | python3 -c '
import json,sys
state=json.load(sys.stdin)
replicas=state["spec"].get("replicas",1)
start=state["spec"].get("ordinals",{}).get("start",0)
if type(replicas) is not int or replicas < 1 or type(start) is not int or start < 0:
    raise ValueError("expected a nonempty NATS StatefulSet with valid ordinals")
print(" ".join(state["metadata"]["name"]+"-"+str(i) for i in range(start,start+replicas)))
') || return 1
  [ -n "$pods" ] || return 1
  for pod in $pods; do
    response=$($KC -n event-bus-csc exec "$pod" -c nats -- wget -qO- http://localhost:8222/leafz) || return 1
    count=$(printf '%s' "$response" | python3 -c '
import json,sys
value=json.load(sys.stdin)["leafnodes"]
if type(value) is not int or value < 0:
    raise ValueError("invalid leaf connection count")
print(value)
') || return 1
    printf '%s: %s leaf connections\n' "$pod" "$count"
    total=$((total + count))
  done
  [ "$total" -gt 0 ]
}
check "CSC cluster has leaf connections" check_csc_leaf_connections

echo "== OAuth2 (Keycloak) auth + pub/sub round trip =="
dante_check_helper_pull_secret event-bus-csc || exit 1
LAUNCHLAYER_SECRET=$(keycloak_client_secret event-bus launchlayer "${SECRETS_DIR}/launchlayer.secret" || true)
check "launchlayer client-credentials token authenticates and round-trips a message" bash -c "
  SECRET=\"${LAUNCHLAYER_SECRET}\"
  [ -n \"\$SECRET\" ] || { echo 'launchlayer client secret unavailable: no ${SECRETS_DIR}/launchlayer.secret and Keycloak lookup failed' >&2; exit 1; }
  TOKEN=\$(curl -sf -X POST -H 'Host: ${KC_HOST}' '${KC_BASE}/realms/event-bus/protocol/openid-connect/token' \
    -d grant_type=client_credentials -d client_id=launchlayer -d client_secret=\"\$SECRET\" \
    | sed -n 's/.*\"access_token\":\"\([^\"]*\).*/\1/p')
  [ -n \"\$TOKEN\" ] || exit 1
  $KC -n event-bus-csc run natsvalidate --rm -i --restart=Never --image=\"\$DANTE_HELPER_IMAGE\" --overrides=\"\$DANTE_HELPER_POD_OVERRIDES\" --command -- \
    nats --server nats://nats.event-bus-csc.svc.cluster.local:4222 --user=\"\$TOKEN\" pub validate.smoke ok \
    2>&1 | grep -q 'Published'
"

echo "== NICo (nico-api) <-> event-bus wiring =="
check "nico-api successfully authenticates to event-bus as carbide-event-bus" bash -c "
  $KC -n event-bus-csc logs -l app.kubernetes.io/name=auth-callout --tail=5000 | \
    grep -q '\"azp\":\"carbide-event-bus\"'
"

echo "== mTLS client cert auth (MQTT listener, nats-mtls) =="
# TLS 1.3 can deliver the client-certificate rejection after s_client has
# verified the server certificate. Keep reading after stdin closes so neither
# an early EOF nor a server-verification success hides that alert.
check "server rejects connection without a client cert" bash -c "
  CIP=\$($KC -n event-bus-csc get svc nats-mtls -o jsonpath='{.spec.clusterIP}')
  CRT=\$(mktemp -d)
  $KC -n event-bus-csc get secret event-bus-mtls-certificate-generic-client -o jsonpath='{.data.ca\.crt}' | base64 -d > \$CRT/ca.crt
  rc=0
  out=\$(echo | timeout 5 openssl s_client -ign_eof -verify_return_error -connect \$CIP:1883 -CAfile \$CRT/ca.crt 2>&1) || rc=\$?
  rm -rf \$CRT
  [ \"\$rc\" -eq 1 ] && echo \"\$out\" | grep -q 'certificate required'
"
check "server accepts connection with a valid client cert" bash -c "
  CIP=\$($KC -n event-bus-csc get svc nats-mtls -o jsonpath='{.spec.clusterIP}')
  CRT=\$(mktemp -d)
  $KC -n event-bus-csc get secret event-bus-mtls-certificate-generic-client -o jsonpath='{.data.tls\.crt}' | base64 -d > \$CRT/tls.crt
  $KC -n event-bus-csc get secret event-bus-mtls-certificate-generic-client -o jsonpath='{.data.tls\.key}' | base64 -d > \$CRT/tls.key
  $KC -n event-bus-csc get secret event-bus-mtls-certificate-generic-client -o jsonpath='{.data.ca\.crt}' | base64 -d > \$CRT/ca.crt
  rc=0
  out=\$(echo | timeout 5 openssl s_client -ign_eof -verify_return_error -connect \$CIP:1883 -cert \$CRT/tls.crt -key \$CRT/tls.key -CAfile \$CRT/ca.crt 2>&1) || rc=\$?
  rm -rf \$CRT
  { [ \"\$rc\" -eq 0 ] || [ \"\$rc\" -eq 124 ]; } && \
    echo \"\$out\" | grep -q 'Verify return code: 0' && \
    ! echo \"\$out\" | grep -qi 'alert\|verify error'
"

echo
if [ "$FAILURES" -eq 0 ]; then
  echo "All checks passed."
  exit 0
else
  echo "$FAILURES check(s) failed."
  exit 1
fi
`
