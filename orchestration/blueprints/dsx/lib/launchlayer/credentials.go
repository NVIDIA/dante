// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/keycloak"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// DefaultSSHSecretsDir is where SeedLaunchLayerDHCredentials generates and
// stores the baremetalnode SSH keypair on the target host, when sshSecretsDir
// is left empty. Deliberately an absolute /tmp path, never "~/...": a bare
// tilde only expands as the literal first character of an unquoted shell
// word, which this string never is by the time it reaches a script -- using
// "~" silently created a literal directory named "~" on a prior task in this
// same package family, found the hard way on a live run.
const DefaultSSHSecretsDir = "/tmp/dante-launch-layer-secrets"

// SeedLaunchLayerDHCredentials applies the real infrastructure fixes and
// seeds every Vault/Kubernetes credential the launchlayer-dh services need
// before they can start cleanly. Ported from dsx-exchange's scripts/08
// (Calico XDP retry-loop fix + nico-rest-api issuer fix), 09 (launch-layer
// NGC creds), 10 (inventory's NICo serviceAuth), 15 (shardAllocation's
// separate NATS serviceAuth, reusing the "launchlayer" Keycloak client
// ConfigureKeycloakRealm already created), and 22 (baremetalnode SSH
// keypair, seeded under both the real Secret names inventory and
// shardAllocation each separately look up). All idempotent.
//
// ngcLaunchlayerAPIKey is the fcypcg1knhby/vmaas-dev NGC org key (separate
// from the components-dev/carbide-dev key event-bus's SeedNGCCreds seeds).
// keycloakSecretsDir must match whatever eventbus.ConfigureKeycloakRealm was
// run with (reads launchlayer.secret from it) -- pass "" to use
// eventbus.DefaultKeycloakSecretsDir's value directly if importing that
// constant isn't desired; this function takes the resolved path instead, to
// keep the two packages independent. sshSecretsDir defaults to
// DefaultSSHSecretsDir when empty.
func SeedLaunchLayerDHCredentials(client nico.Client, ngcLaunchlayerAPIKey, keycloakSecretsDir, sshSecretsDir string, sourcePaths ...string) error {
	sourcePath := ""
	if len(sourcePaths) > 0 {
		sourcePath = sourcePaths[0]
	}
	if strings.TrimSpace(sshSecretsDir) == "" {
		sshSecretsDir = DefaultSSHSecretsDir
	}
	return client.RunScript(seedLaunchLayerDHCredentialsScript, map[string]string{
		"DANTE_LAUNCH_LAYER_NICO_SOURCE_PATH":          sourcePath,
		"DANTE_NGC_LAUNCHLAYER_API_KEY":                ngcLaunchlayerAPIKey,
		"DANTE_LAUNCH_LAYER_KEYCLOAK_SECRETS_DIR":      keycloakSecretsDir,
		"DANTE_LAUNCH_LAYER_SSH_SECRETS_DIR":           sshSecretsDir,
		"DANTE_NICO_REST_EXTERNAL_BASE_URL_FIX_VALUES": nicoRestExternalBaseURLFixValues,
	})
}

const seedLaunchLayerDHCredentialsScript = keycloak.ClientSecretShellFunction + `
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
export PATH="$PATH:/usr/local/bin"
export VAULT_SKIP_VERIFY=true
VAULT_TOKEN=$(microk8s kubectl get secret -n vault vaultroottoken -o jsonpath='{.data.token}' | base64 -d)
vexec() {
  microk8s kubectl exec -n vault vault-0 -c vault -- env VAULT_SKIP_VERIFY=true VAULT_TOKEN="$VAULT_TOKEN" vault "$@"
}

echo "== fix 1: Calico XDP BPF retry loop =="
microk8s kubectl patch felixconfiguration default --type merge -p '{"spec":{"xdpEnabled":false}}'

echo "== fix 2: nico-rest-api issuer (externalBaseURL) fix =="
NICO_REST_FIX_VALUES_FILE="$(mktemp)"
printf '%s' "${DANTE_NICO_REST_EXTERNAL_BASE_URL_FIX_VALUES}" > "${NICO_REST_FIX_VALUES_FILE}"
NICO_SOURCE_PATH="${DANTE_LAUNCH_LAYER_NICO_SOURCE_PATH:-$HOME/nico/infra-controller-fork-dante-lab}"
helm upgrade nico-rest "${NICO_SOURCE_PATH}/helm/rest/nico-rest" -n nico-rest \
  --reuse-values -f "${NICO_REST_FIX_VALUES_FILE}"
microk8s kubectl -n nico-rest rollout restart deployment/nico-rest-api
microk8s kubectl -n nico-rest rollout status deployment/nico-rest-api --timeout=120s

echo "== launch-layer NGC creds (fcypcg1knhby/vmaas-dev) =="
vexec kv put kv/ngc/dsx/api-key/launchlayer-vmaas-dev key="${DANTE_NGC_LAUNCHLAYER_API_KEY}" > /dev/null
if [ -n "${DANTE_NGC_LAUNCHLAYER_API_KEY}" ]; then
# Validate the private VMaaS credential without replacing the caller's DSX
# registry login. Kubernetes pulls use the separately seeded Vault secret.
(
  registry_config=$(mktemp -d)
  trap 'rm -rf -- "$registry_config"' EXIT
  export DOCKER_CONFIG="$registry_config"
  printf '%s' "$DANTE_NGC_LAUNCHLAYER_API_KEY" | docker login nvcr.io -u '$oauthtoken' --password-stdin
)
helm repo add dsx-ngc-ll "https://helm.ngc.nvidia.com/fcypcg1knhby/vmaas-dev/" \
  --username '$oauthtoken' --password "${DANTE_NGC_LAUNCHLAYER_API_KEY}" --force-update
helm repo update dsx-ngc-ll
else
  echo "Using local LaunchLayer images; registry login is unnecessary"
fi

echo "== inventory NICo serviceAuth =="
vexec kv put kv/components/nico/inventory-serviceauth \
  client_id="ncx-service" client_secret="nico-local-secret" > /dev/null

echo "== shardAllocation's separate NATS serviceAuth (reuses the launchlayer Keycloak client) =="
# Keycloak first, secrets-directory copy only as an unreachable-Keycloak
# fallback (a stale copy here would break NATS auth for every service).
CLIENT_SECRET=$(keycloak_client_secret event-bus launchlayer "${DANTE_LAUNCH_LAYER_KEYCLOAK_SECRETS_DIR}/launchlayer.secret") || exit 1
vexec kv put kv/components/event-bus/launchlayer-nats-serviceauth \
  client_id="launchlayer" client_secret="$CLIENT_SECRET" > /dev/null

echo "== baremetalnode SSH keypair =="
mkdir -p "${DANTE_LAUNCH_LAYER_SSH_SECRETS_DIR}"
KEY_FILE="${DANTE_LAUNCH_LAYER_SSH_SECRETS_DIR}/baremetalnode-ssh-key"
if [ ! -f "$KEY_FILE" ]; then
  ssh-keygen -t ed25519 -N '' -f "$KEY_FILE" -C 'baremetalnode-ssh-secret' >/dev/null
  echo "generated new keypair at $KEY_FILE"
else
  echo "reusing existing keypair at $KEY_FILE"
fi

microk8s kubectl -n launchlayer-dh create secret generic baremetalnode-ssh-secret \
  --from-literal=username=ubuntu \
  --from-file=privateKey="$KEY_FILE" \
  --from-file=authorized_keys="$KEY_FILE.pub" \
  --dry-run=client -o yaml | microk8s kubectl apply -f -

microk8s kubectl -n launchlayer-dh create secret generic compute-provisioning-ssh \
  --from-literal=username=ubuntu \
  --from-file=privateKey="$KEY_FILE" \
  --from-file=authorized_keys="$KEY_FILE.pub" \
  --dry-run=client -o yaml | microk8s kubectl apply -f -

echo "Launch-layer DH credentials seeded."
`
