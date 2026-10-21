// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/keycloak"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// runScriptWithRetry retries an idempotent RunScript call on failure. Found
// live: the long-running CNPG/CSC password-sync wait scripts (many
// sequential kubectl exec round-trips over one held SSH session) sometimes
// hit a transient "SSH keepalive failed; connection is likely closed" that
// kills the whole remote script with a generic non-real exit status, even
// though nothing about the script's own state was wrong -- confirmed by
// simply re-running the exact same task standalone immediately after, which
// passed cleanly in under a minute. Safe here specifically because every
// script this wraps (apply-cnpg-resources, apply-csc-resources) is
// idempotent: kubectl apply, cluster annotate, and the wait loops all just
// re-check or continue from wherever they left off.
func runScriptWithRetry(client nico.Client, script string, env map[string]string, attempts int) error {
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			time.Sleep(10 * time.Second)
		}
		if lastErr = client.RunScript(script, env); lastErr == nil {
			return nil
		}
	}
	return fmt.Errorf("after %d attempts: %w", attempts, lastErr)
}

// ApplyLaunchLayerDHResources applies the namespace, CRD, VaultAuth
// ServiceAccounts, and NGC-pull/serviceAuth VaultStaticSecrets the
// launchlayer-dh services need before the "inventory" Helm release can
// install. Ported from dsx-exchange's scripts/11-apply-inventory-resources.sh.
// The BareMetalInstance CRD is deliberately NOT applied here -- unlike
// InventorySync, baremetalInstanceController is enabled and the chart's
// own templates/crd.yaml owns that CRD itself via a Helm hook; applying it
// out of band caused a real ownership conflict on the first live run this
// was ported from. Idempotent: kubectl apply is safe to re-run.
func ApplyLaunchLayerDHResources(client nico.Client) error {
	return client.RunScript(applyLaunchLayerDHResourcesScript, map[string]string{
		"DANTE_LAUNCHLAYER_DH_NAMESPACE_MANIFEST": launchlayerDHNamespaceManifest,
		"DANTE_INVENTORYSYNC_CRD_MANIFEST":        inventorySyncCRDManifest,
		"DANTE_VAULT_AUTH_MANIFEST":               vaultAuthManifest,
		"DANTE_INVENTORY_SECRETS_MANIFEST":        inventorySecretsManifest,
	})
}

const applyLaunchLayerDHResourcesScript = `
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"

echo "== launchlayer-dh namespace =="
NS_FILE="$(mktemp)"
printf '%s' "${DANTE_LAUNCHLAYER_DH_NAMESPACE_MANIFEST}" > "${NS_FILE}"
microk8s kubectl apply -f "${NS_FILE}"

echo "== InventorySync CRD =="
CRD_FILE="$(mktemp)"
printf '%s' "${DANTE_INVENTORYSYNC_CRD_MANIFEST}" > "${CRD_FILE}"
microk8s kubectl apply --server-side -f "${CRD_FILE}"

echo "== VaultAuth ServiceAccounts =="
VAULT_AUTH_FILE="$(mktemp)"
printf '%s' "${DANTE_VAULT_AUTH_MANIFEST}" > "${VAULT_AUTH_FILE}"
microk8s kubectl apply -f "${VAULT_AUTH_FILE}"

echo "== inventory secrets (NGC pull creds + NICo serviceAuth) =="
SECRETS_FILE="$(mktemp)"
printf '%s' "${DANTE_INVENTORY_SECRETS_MANIFEST}" > "${SECRETS_FILE}"
microk8s kubectl apply -f "${SECRETS_FILE}"
`

// ApplyCSCResources applies the launchlayer-csc namespace, VaultAuth
// ServiceAccounts, the mirrored NGC-pull secret, the six mirrored
// per-service DB credential VaultStaticSecrets, and the plain
// existingSecret the chart's natsStreamCreate hook Job needs (it has no
// Vault Agent sidecar of its own). Ported from dsx-exchange's
// manifests/{csc-db-credentials,csc-nats-streamcreate-credentials,
// launchlayer-csc-namespace,inventory-secrets,02-vault-auth}.yaml.
// Idempotent.
//
// Also seeds kv/components/event-bus/launchlayer-nats-serviceauth itself,
// the Vault value the natsStreamCreate hook's secret reads from. This
// value is also seeded by SeedLaunchLayerDHCredentials (shardAllocation
// needs the same credential), and in the full deploy-launch-layer
// workflow that task already runs first, so this looked redundant there.
// But deploy-launch-layer-csc's own chart has its own natsStreamCreate
// hook Job for compute-api/vpc, independent of shardAllocation's -- found
// live running the CSC tier on its own, skipping the DH-only credentials
// task: the hook Job sat in CreateContainerConfigError forever ("secret
// csc-nats-streamcreate-credentials not found") because nothing had ever
// written this Vault path. Seeding it here too (idempotent, same
// deterministic source file) means apply-csc-resources no longer has a
// hidden dependency on a DH-named task to deploy the CSC tier standalone.
// keycloakSecretsDir must match whatever eventbus.ConfigureKeycloakRealm
// was run with (reads launchlayer.secret from it).
//
// Also seeds kv/ngc/dsx/api-key/launchlayer-vmaas-dev itself -- the
// fcypcg1knhby/vmaas-dev NGC org key inventorySecretsManifest's
// ngc-launchlayer-vmaas-dev-registry-creds VaultStaticSecret (applied
// above) reads to build launchlayer-csc's own image pull secret. Same gap
// as the NATS serviceAuth above: only SeedLaunchLayerDHCredentials seeded
// this previously. Confirmed live: without it, every launchlayer-csc pod
// pulling a v1.1.34 image (e.g. compute-api-migrate-database) sat in
// ImagePullBackOff, and nvcr.io correctly 403'd the anonymous pull attempt
// once the (empty) pull secret failed to authenticate. ngcLaunchlayerAPIKey
// is the same fcypcg1knhby/vmaas-dev NGC org key
// SeedLaunchLayerDHCredentials takes -- pass "" to skip seeding (e.g. a
// rerun where the key is already correctly in Vault).
//
// Also seeds kv/components/nico/inventory-serviceauth -- the static
// (non-secret-generated) NICo REST client_id/client_secret pair
// compute-api's own Vault Agent-injected config reads (a "sharedSsa"
// target it references for calling NICo). Same gap as the two seeds
// above: only SeedLaunchLayerDHCredentials wrote this path previously.
// Confirmed live: with the Vault Agent Injector newly enabled (see
// EnableVaultAgentInjector) but this path never seeded, compute-api's
// vault-agent-init container sat retrying with exponential backoff
// forever ("no secret exists at kv/components/data/nico/inventory-
// serviceauth"), so the pod never left Init. The value itself is fixed,
// not per-environment: "ncx-service"/"nico-local-secret" is the same
// NICo development-auth client dante's own Visualizer nico_ui config
// (global.visualizer.nico_ui.development_auth) already uses.
//
// Waits for all six seeded passwords to actually work (a real psql
// connection each) before returning, for the same reason
// ApplyCNPGResources does: CNPG's managed-role reconciler needs real time
// to apply a changed password to the running Postgres role, and
// deploy-launch-layer-csc's pre-upgrade DB-migration Jobs would otherwise
// race it.
func ApplyCSCResources(client nico.Client, keycloakSecretsDir, ngcLaunchlayerAPIKey string) error {
	environment, err := client.HelperPodEnvironment("postgres:16-alpine", map[string]string{
		"DANTE_LAUNCHLAYER_CSC_NAMESPACE_MANIFEST":         launchlayerCSCNamespaceManifest,
		"DANTE_VAULT_AUTH_MANIFEST":                        vaultAuthManifest,
		"DANTE_INVENTORY_SECRETS_MANIFEST":                 inventorySecretsManifest,
		"DANTE_CSC_DB_CREDENTIALS_MANIFEST":                cscDBCredentialsManifest,
		"DANTE_CSC_NATS_STREAMCREATE_CREDENTIALS_MANIFEST": cscNatsStreamcreateCredentialsManifest,
		"DANTE_LAUNCH_LAYER_KEYCLOAK_SECRETS_DIR":          keycloakSecretsDir,
		"DANTE_NGC_LAUNCHLAYER_API_KEY":                    ngcLaunchlayerAPIKey,
	})
	if err != nil {
		return err
	}
	return runScriptWithRetry(client, applyCSCResourcesScript, environment, 3)
}

const applyCSCResourcesScript = keycloak.ClientSecretShellFunction + nico.HelperPodShell + `
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
export VAULT_SKIP_VERIFY=true
VAULT_TOKEN=$(microk8s kubectl get secret -n vault vaultroottoken -o jsonpath='{.data.token}' | base64 -d)
vexec() {
  microk8s kubectl exec -n vault vault-0 -c vault -- env VAULT_SKIP_VERIFY=true VAULT_TOKEN="$VAULT_TOKEN" vault "$@"
}

echo "== launchlayer-csc namespace =="
NS_FILE="$(mktemp)"
printf '%s' "${DANTE_LAUNCHLAYER_CSC_NAMESPACE_MANIFEST}" > "${NS_FILE}"
microk8s kubectl apply -f "${NS_FILE}"

echo "== VaultAuth ServiceAccounts =="
VAULT_AUTH_FILE="$(mktemp)"
printf '%s' "${DANTE_VAULT_AUTH_MANIFEST}" > "${VAULT_AUTH_FILE}"
microk8s kubectl apply -f "${VAULT_AUTH_FILE}"

echo "== NGC pull secret (mirrored into launchlayer-csc) =="
SECRETS_FILE="$(mktemp)"
printf '%s' "${DANTE_INVENTORY_SECRETS_MANIFEST}" > "${SECRETS_FILE}"
microk8s kubectl apply -f "${SECRETS_FILE}"

echo "== launch-layer NGC key (fcypcg1knhby/vmaas-dev) =="
if [ -n "${DANTE_NGC_LAUNCHLAYER_API_KEY}" ]; then
  vexec kv put kv/ngc/dsx/api-key/launchlayer-vmaas-dev key="${DANTE_NGC_LAUNCHLAYER_API_KEY}" > /dev/null
else
  echo "DANTE_NGC_LAUNCHLAYER_API_KEY not set; assuming kv/ngc/dsx/api-key/launchlayer-vmaas-dev is already seeded"
fi

echo "== NICo REST serviceAuth (compute-api's vault-agent-injected sharedSsa target) =="
vexec kv put kv/components/nico/inventory-serviceauth \
  client_id="ncx-service" client_secret="nico-local-secret" > /dev/null

echo "== CSC-tier DB credentials (two-namespace mirror, 6 services) =="
DB_CREDS_FILE="$(mktemp)"
printf '%s' "${DANTE_CSC_DB_CREDENTIALS_MANIFEST}" > "${DB_CREDS_FILE}"
microk8s kubectl apply -f "${DB_CREDS_FILE}"

echo "== NATS serviceAuth Vault value (natsStreamCreate hook's own source of truth) =="
# Keycloak is the source of truth for the launchlayer client secret; the
# secrets-directory copy is only a fallback when Keycloak is unreachable.
# Seeding Vault from a stale file copy would break NATS auth for every
# LaunchLayer service at once.
CLIENT_SECRET=$(keycloak_client_secret event-bus launchlayer "${DANTE_LAUNCH_LAYER_KEYCLOAK_SECRETS_DIR}/launchlayer.secret") || exit 1
vexec kv put kv/components/event-bus/launchlayer-nats-serviceauth \
  client_id="launchlayer" client_secret="$CLIENT_SECRET" > /dev/null

echo "== natsStreamCreate hook Job credentials =="
NATS_CREDS_FILE="$(mktemp)"
printf '%s' "${DANTE_CSC_NATS_STREAMCREATE_CREDENTIALS_MANIFEST}" > "${NATS_CREDS_FILE}"
microk8s kubectl apply -f "${NATS_CREDS_FILE}"

echo "== waiting for the cnpg-shared VaultStaticSecrets to sync =="
# Wait on the cnpg-shared copy specifically -- that's the one
# Cluster.spec.postgresql.roles[].passwordSecret actually reads, and it
# syncs on an independent schedule from the launchlayer-csc app-facing
# mirror. Found live on the DH-tier equivalent of this wait (see
# ApplyCNPGResources): waiting on the app-facing mirror instead let the
# reconcile-forcing annotate below race ahead of the cnpg-shared sync, so
# CNPG kept faithfully reconciling against a stale password.
for pair in settings:ll_settings tenant-mgmt:ll_tenant_mgmt vpc:ll_vpc sg:ll_sg compute-api:ll_compute_api events:ll_events; do
  cnpg_secret="ll-${pair%%:*}-db-credentials"
  DEADLINE=$((SECONDS + 120))
  while ! microk8s kubectl -n cnpg-shared get secret "$cnpg_secret" >/dev/null 2>&1; do
    if [ "$SECONDS" -ge "$DEADLINE" ]; then
      echo "timed out waiting for $cnpg_secret to sync" >&2
      exit 1
    fi
    sleep 5
  done
done

echo "== forcing CNPG to reconcile all managed roles against their current secrets =="
# CNPG's managed-role reconciler does not watch a role's passwordSecret for
# changes on its own -- confirmed live during this port's DH-tier work (see
# ApplyCNPGResources). One annotation forces a full reconcile of every
# managed role on this Cluster, not just one -- no need to repeat it per
# CSC-tier role.
microk8s kubectl -n cnpg-shared annotate cluster dsx-shared-pg-cluster \
  "cnpg.io/reconciliationLoop=forced-$(date +%s)" --overwrite

echo "== waiting for the new CSC-tier passwords to actually work against Postgres =="
# Use one long-lived pod for every check instead of a fresh "kubectl run
# --rm -i" per attempt -- pod create/schedule/delete overhead per iteration
# was eating most of the wait budget on a live run, leaving too few real
# psql attempts inside the deadline. exec into the same pod repeatedly
# instead; it's deleted once at the end regardless of outcome.
CHECK_POD="cnpg-password-sync-wait"
microk8s kubectl -n cnpg-shared delete pod "$CHECK_POD" --ignore-not-found --wait=true >/dev/null 2>&1 || true
dante_check_helper_pull_secret cnpg-shared || exit 1
microk8s kubectl -n cnpg-shared run "$CHECK_POD" --image="$DANTE_HELPER_IMAGE" --overrides="$DANTE_HELPER_POD_OVERRIDES" --restart=Never --command -- sleep 600
microk8s kubectl -n cnpg-shared wait --for=condition=Ready "pod/${CHECK_POD}" --timeout=60s

cleanup_check_pod() {
  microk8s kubectl -n cnpg-shared delete pod "$CHECK_POD" --ignore-not-found >/dev/null 2>&1 || true
}
trap cleanup_check_pod EXIT

for triple in settings:ll_settings:settings tenant-mgmt:ll_tenant_mgmt:tenant-mgmt vpc:ll_vpc:vpc sg:ll_sg:sg compute-api:ll_compute_api:compute-api events:ll_events:events; do
  svc="${triple%%:*}"
  rest="${triple#*:}"
  role="${rest%%:*}"
  cnpg_secret="ll-${svc}-db-credentials"
  app_secret="${svc}-db-credentials"
  DEADLINE=$((SECONDS + 420))
  while :; do
    # Read the authoritative cnpg-shared copy -- the same one CNPG itself
    # just reconciled against -- not the launchlayer-csc app-facing mirror,
    # which syncs independently and may still be stale at this point.
    PASS=$(microk8s kubectl -n cnpg-shared get secret "$cnpg_secret" -o jsonpath='{.data.password}' | base64 -d)
    if PSQL_OUT="$(microk8s kubectl -n cnpg-shared exec "$CHECK_POD" -- env PGPASSWORD="$PASS" \
      psql -h dsx-shared-pg-cluster-rw.cnpg-shared.svc.cluster.local -U "$role" -d "$role" -c 'SELECT 1' 2>&1)"; then
      echo "$role: password sync confirmed against Postgres"
      break
    fi
    echo "$role: not yet ($PSQL_OUT)" >&2
    if [ "$SECONDS" -ge "$DEADLINE" ]; then
      echo "timed out waiting for CNPG to sync the new $role password" >&2
      echo "-- diagnostics: cluster managed-role status --" >&2
      microk8s kubectl -n cnpg-shared get cluster dsx-shared-pg-cluster -o jsonpath='{.status.managedRolesStatus}' >&2 || true
      echo >&2
      exit 1
    fi
    sleep 3
  done

  # The launchlayer-csc app-facing mirror (what each service's Deployment
  # and pre-upgrade migrate Job actually mount as postgres.existingSecret)
  # syncs from Vault on its own independent schedule, separate from the
  # cnpg-shared copy just confirmed above. Found live: deploy-launch-layer-csc
  # ran immediately after this function returned and its
  # compute-api-migrate-database pre-upgrade hook Job hit BackoffLimitExceeded
  # -- the app-facing mirror hadn't caught up yet, so the Job authenticated
  # with a stale password. Wait for this mirror to match too before returning.
  DEADLINE=$((SECONDS + 300))
  while :; do
    # "|| true": the secret may genuinely not exist yet on a cold cluster
    # (VSO hasn't created it from the VaultStaticSecret CR yet) -- under
    # this script's set -euo pipefail, an unguarded failure here killed the
    # whole script silently on a live run (see the identical class of bug
    # in ValidateLaunchLayerCSC's VAULT_AGENT_POD lookup).
    APP_PASS=$(microk8s kubectl -n launchlayer-csc get secret "$app_secret" -o jsonpath='{.data.password}' 2>/dev/null | base64 -d || true)
    if [ "$APP_PASS" = "$PASS" ]; then
      echo "$role: app-facing mirror (launchlayer-csc/$app_secret) confirmed in sync"
      break
    fi
    if [ "$SECONDS" -ge "$DEADLINE" ]; then
      echo "timed out waiting for launchlayer-csc/$app_secret to mirror the new $role password" >&2
      exit 1
    fi
    sleep 3
  done
done
`
