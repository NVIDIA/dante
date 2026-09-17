// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// CreateLaunchLayerNATSStreams runs the three real, vendored
// create-nats-streams.sh scripts (compute-api's, vpc's and sg's, taken
// verbatim from the mono-launch-layer chart's own files/{compute-api,vpc,
// sg}/) as one-shot Pods in event-bus-csc, reproducing the CSC-side
// JetStream stream/KV-bucket prerequisites shardAllocation, vpcShard and
// sgShard reach into via the CSC<->DH leaf federation. sg's creates the
// launchlayer_v1_sg_shards KV bucket and the SG_COMMAND/SG_STATUS streams;
// without them sg-shard exits at startup ("open shard registry KV bucket:
// nats: bucket not found", seen live). Ported from dsx-exchange's
// scripts/16,17,19,20. Idempotent: both real scripts already treat
// "already exists" as success. keycloakSecretsDir must match whatever
// eventbus.ConfigureKeycloakRealm was run with.
func CreateLaunchLayerNATSStreams(client nico.Client, keycloakSecretsDir string) error {
	if strings.TrimSpace(keycloakSecretsDir) == "" {
		return fmt.Errorf("launchlayer.CreateLaunchLayerNATSStreams: keycloakSecretsDir must not be empty")
	}
	if err := client.RunScript(runNATSStreamsPodScript, map[string]string{
		"DANTE_STREAM_JOB_NAME":                   "compute-api-nats-streams",
		"DANTE_STREAM_CONFIGMAP_NAME":             "compute-api-nats-streams-script",
		"DANTE_STREAM_CREATE_SCRIPT":              createComputeAPINatsStreamsScript,
		"DANTE_LAUNCH_LAYER_KEYCLOAK_SECRETS_DIR": keycloakSecretsDir,
	}); err != nil {
		return fmt.Errorf("create compute-api NATS streams: %w", err)
	}
	if err := client.RunScript(runNATSStreamsPodScript, map[string]string{
		"DANTE_STREAM_JOB_NAME":                   "vpc-nats-streams",
		"DANTE_STREAM_CONFIGMAP_NAME":             "vpc-nats-streams-script",
		"DANTE_STREAM_CREATE_SCRIPT":              createVPCNatsStreamsScript,
		"DANTE_LAUNCH_LAYER_KEYCLOAK_SECRETS_DIR": keycloakSecretsDir,
	}); err != nil {
		return fmt.Errorf("create vpc NATS streams: %w", err)
	}
	if err := client.RunScript(runNATSStreamsPodScript, map[string]string{
		"DANTE_STREAM_JOB_NAME":                   "sg-nats-streams",
		"DANTE_STREAM_CONFIGMAP_NAME":             "sg-nats-streams-script",
		"DANTE_STREAM_CREATE_SCRIPT":              createSGNatsStreamsScript,
		"DANTE_LAUNCH_LAYER_KEYCLOAK_SECRETS_DIR": keycloakSecretsDir,
	}); err != nil {
		return fmt.Errorf("create sg NATS streams: %w", err)
	}
	return nil
}

const runNATSStreamsPodScript = `
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"

# The launchlayer Keycloak client secret. Source of truth is Vault
# (kv/components/event-bus/launchlayer-nats-serviceauth), materialized by
# apply-csc-resources as launchlayer-csc/csc-nats-streamcreate-credentials
# -- the same credentials the running services authenticate to NATS with.
# The launchlayer.secret file configure-event-bus-keycloak-realm wrote is
# only a fallback: on a lab that was redeployed it can be a stale copy from
# an earlier realm (seen live: 401 from Keycloak, then "Authorization
# Violation" from NATS).
CLIENT_SECRET="$(microk8s kubectl -n launchlayer-csc get secret csc-nats-streamcreate-credentials -o jsonpath='{.data.client_secret}' 2>/dev/null | base64 -d 2>/dev/null || true)"
if [ -n "$CLIENT_SECRET" ]; then
  echo "using the launchlayer NATS client secret from launchlayer-csc/csc-nats-streamcreate-credentials (Vault)"
else
  SECRET_FILE="${DANTE_LAUNCH_LAYER_KEYCLOAK_SECRETS_DIR}/launchlayer.secret"
  if [ ! -f "$SECRET_FILE" ]; then
    echo "Missing $SECRET_FILE and no launchlayer-csc/csc-nats-streamcreate-credentials Secret -- run configure-event-bus-keycloak-realm / apply-csc-resources first." >&2
    exit 1
  fi
  CLIENT_SECRET=$(cat "$SECRET_FILE")
fi

SCRIPT_FILE="$(mktemp)"
printf '%s' "${DANTE_STREAM_CREATE_SCRIPT}" > "${SCRIPT_FILE}"

microk8s kubectl -n event-bus-csc create configmap "${DANTE_STREAM_CONFIGMAP_NAME}" \
  --from-file=create-nats-streams.sh="${SCRIPT_FILE}" \
  --dry-run=client -o yaml | microk8s kubectl apply -f -

microk8s kubectl -n event-bus-csc delete pod "${DANTE_STREAM_JOB_NAME}" --ignore-not-found --wait=true

POD_FILE="$(mktemp)"
cat > "${POD_FILE}" <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: ${DANTE_STREAM_JOB_NAME}
  namespace: event-bus-csc
spec:
  restartPolicy: Never
  containers:
    - name: create-streams
      image: natsio/nats-box:latest
      command: ["/bin/sh", "/scripts/create-nats-streams.sh"]
      env:
        - name: NATS_SERVER
          value: "nats://nats.event-bus-csc.svc.cluster.local:4222"
        - name: OAUTH_ISSUER_URL
          value: "http://keycloak.nico-rest.svc.cluster.local:8082/realms/event-bus"
        - name: OAUTH_CLIENT_ID
          value: "launchlayer"
        - name: OAUTH_CLIENT_SECRET
          value: "$CLIENT_SECRET"
        - name: OAUTH_SCOPES
          value: "mqtt"
      volumeMounts:
        - name: script
          mountPath: /scripts
  volumes:
    - name: script
      configMap:
        name: ${DANTE_STREAM_CONFIGMAP_NAME}
        defaultMode: 0755
EOF
microk8s kubectl apply -f "${POD_FILE}"
microk8s kubectl -n event-bus-csc wait --for=condition=Ready "pod/${DANTE_STREAM_JOB_NAME}" --timeout=30s || true
microk8s kubectl -n event-bus-csc logs -f "pod/${DANTE_STREAM_JOB_NAME}" 2>&1 || true
microk8s kubectl -n event-bus-csc wait --for=jsonpath='{.status.phase}'=Succeeded "pod/${DANTE_STREAM_JOB_NAME}" --timeout=30s
echo "${DANTE_STREAM_JOB_NAME} complete."
`
