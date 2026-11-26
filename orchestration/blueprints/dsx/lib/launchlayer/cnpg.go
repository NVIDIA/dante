// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import "github.com/nvidia/dante/src/dante/pkg/dsx/nico"

// ApplyCNPGResources seeds a fresh random password for the
// ll_shard_allocation Postgres role into Vault (dsx-exchange's
// scripts/13-seed-cnpg-shared-db-credentials.sh) and applies the
// namespaces, VaultAuth ServiceAccounts, and the two-namespace
// VaultStaticSecret mirror of that password (scripts/14) that the shared
// CNPG cluster and shardAllocation both need. Idempotent: the Vault
// password is regenerated on every run. Existing shard allocation consumers
// are restarted after both Secret mirrors synchronize because their database
// passwords are injected through environment variables at container startup.
//
// Waits for the new password to actually work (a real psql connection,
// not just "the Secret exists") before returning. Found live: CNPG's
// managed-role reconciler does NOT watch a role's passwordSecret for
// changes on its own -- deploy-launch-layer-dh's pre-upgrade
// shard-allocation-migrate-database Job failed with a real "password
// authentication failed", and the stale password was confirmed still
// failing over ten minutes later with zero role-reconciliation log lines
// from the CNPG operator in between (status.managedRolesStatus even
// reported "reconciled", just against a stale, superseded
// resourceVersion). The actual fix isn't a longer wait -- it's forcing a
// reconcile: annotating the Cluster CR (cnpg.io/reconciliationLoop) makes
// CNPG immediately notice and apply the current secret content. Confirmed
// live: the annotate-then-poll sequence below applies the password within
// seconds, where blind polling alone never converged at all.
//
// Also pre-creates the launchlayer-dh and launchlayer-csc namespaces
// (idempotent Namespace applies, nothing else) before applying the shared
// VaultAuth manifest. That manifest defines a vault-dgxc-dsx-auth
// ServiceAccount in both namespaces, but this task (deploy-launch-layer
// step 3) always runs before the tasks that otherwise create those
// namespaces (apply-launch-layer-dh-resources, step 5, and
// apply-csc-resources, step 11) -- confirmed live: without this, `kubectl
// apply` on the VaultAuth manifest fails outright with "namespaces
// \"launchlayer-csc\" not found", aborting the whole workflow this early
// regardless of which tier(s) are being deployed.
//
// Also disables Calico's felix xdpEnabled here, this task's earliest safe
// point (step 3, before any tier-specific work). This was previously only
// applied by seed-launch-layer-dh-credentials (step 4) -- but it's a
// cluster-wide dataplane fix, not a DH-tier credential, and a CSC-only run
// that skips the DH task never applied it. Confirmed live: without it,
// felix gets stuck in a continuous XDP-program resync failure loop on the
// lo interface ("Can't replace active BPF XDP link", repeating every
// ~0.5s), which starves felix's real dataplane reconciliation and broke
// pod-to-pod networking cluster-wide -- DNS resolution timed out even for
// a direct query to CoreDNS's own pod IP, bypassing kube-proxy/NAT
// entirely. Idempotent: patching an already-disabled field is a no-op.
func ApplyCNPGResources(client nico.Client) error {
	environment, err := client.HelperPodEnvironment("postgres:16-alpine", map[string]string{
		"DANTE_CNPG_NAMESPACES_MANIFEST":            cnpgNamespacesManifest,
		"DANTE_LAUNCHLAYER_DH_NAMESPACE_MANIFEST":   launchlayerDHNamespaceManifest,
		"DANTE_LAUNCHLAYER_CSC_NAMESPACE_MANIFEST":  launchlayerCSCNamespaceManifest,
		"DANTE_VAULT_AUTH_MANIFEST":                 vaultAuthManifest,
		"DANTE_CNPG_SHARED_DB_CREDENTIALS_MANIFEST": cnpgSharedDBCredentialsManifest,
	})
	if err != nil {
		return err
	}
	return runScriptWithRetry(client, applyCNPGResourcesScript, environment, 3)
}

const applyCNPGResourcesScript = nico.HelperPodShell + `
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
export VAULT_SKIP_VERIFY=true
VAULT_TOKEN=$(microk8s kubectl get secret -n vault vaultroottoken -o jsonpath='{.data.token}' | base64 -d)
vexec() {
  microk8s kubectl exec -n vault vault-0 -c vault -- env VAULT_SKIP_VERIFY=true VAULT_TOKEN="$VAULT_TOKEN" vault "$@"
}

echo "== Calico XDP BPF retry loop fix (cluster-wide, needed regardless of tier) =="
microk8s kubectl patch felixconfiguration default --type merge -p '{"spec":{"xdpEnabled":false}}'

echo "== seed ll_shard_allocation Postgres password =="
PASSWORD=$(openssl rand -base64 24)
vexec kv put kv/components/cnpg-shared/ll-shard-allocation-db-credentials password="$PASSWORD" > /dev/null

echo "== cnpg-system + cnpg-shared namespaces =="
NAMESPACES_FILE="$(mktemp)"
printf '%s' "${DANTE_CNPG_NAMESPACES_MANIFEST}" > "${NAMESPACES_FILE}"
microk8s kubectl apply -f "${NAMESPACES_FILE}"

echo "== launchlayer-dh + launchlayer-csc namespaces (needed by the VaultAuth manifest below, before either tier's own resources task runs) =="
LL_DH_NS_FILE="$(mktemp)"
printf '%s' "${DANTE_LAUNCHLAYER_DH_NAMESPACE_MANIFEST}" > "${LL_DH_NS_FILE}"
microk8s kubectl apply -f "${LL_DH_NS_FILE}"
LL_CSC_NS_FILE="$(mktemp)"
printf '%s' "${DANTE_LAUNCHLAYER_CSC_NAMESPACE_MANIFEST}" > "${LL_CSC_NS_FILE}"
microk8s kubectl apply -f "${LL_CSC_NS_FILE}"

echo "== VaultAuth ServiceAccounts =="
VAULT_AUTH_FILE="$(mktemp)"
printf '%s' "${DANTE_VAULT_AUTH_MANIFEST}" > "${VAULT_AUTH_FILE}"
microk8s kubectl apply -f "${VAULT_AUTH_FILE}"

echo "== cnpg-shared db credentials (two-namespace mirror) =="
CREDS_FILE="$(mktemp)"
printf '%s' "${DANTE_CNPG_SHARED_DB_CREDENTIALS_MANIFEST}" > "${CREDS_FILE}"
microk8s kubectl apply -f "${CREDS_FILE}"

echo "== waiting for the VaultStaticSecret sync to land the new password =="
# Two SEPARATE VaultStaticSecrets mirror the same Vault password into two
# namespaces on independent sync schedules -- cnpg-shared's copy (the one
# CNPG's Cluster.spec.postgresql.roles[].passwordSecret actually reads) and
# launchlayer-dh's copy (only for the app). Must wait for the cnpg-shared
# one specifically before annotating the Cluster: waiting on the DH mirror
# instead let the annotate race ahead of the cnpg-shared sync on a live
# run, so CNPG faithfully reconciled the role against a still-stale
# password and every downstream psql check kept failing.
DEADLINE=$((SECONDS + 120))
while :; do
  if microk8s kubectl -n cnpg-shared get secret ll-shard-allocation-db-credentials >/dev/null 2>&1; then
    SYNCED=$(microk8s kubectl -n cnpg-shared get secret ll-shard-allocation-db-credentials -o jsonpath='{.data.password}' | base64 -d)
    if [ "$SYNCED" = "$PASSWORD" ]; then
      echo "VaultStaticSecret sync confirmed"
      break
    fi
  fi
  if [ "$SECONDS" -ge "$DEADLINE" ]; then
    echo "timed out waiting for VaultStaticSecret to sync the new ll_shard_allocation password" >&2
    exit 1
  fi
  sleep 5
done

echo "== forcing CNPG to reconcile the role against the new password =="
microk8s kubectl -n cnpg-shared annotate cluster dsx-shared-pg-cluster \
  "cnpg.io/reconciliationLoop=forced-$(date +%s)" --overwrite

echo "== waiting for the new password to actually work against Postgres =="
# One long-lived pod, checked via exec, instead of a fresh "kubectl run
# --rm -i" per attempt -- per-iteration pod create/schedule/delete overhead
# ate most of the wait budget on the CSC-tier equivalent of this wait
# (see ApplyCSCResources), leaving too few real psql attempts inside the
# deadline.
CHECK_POD="cnpg-password-sync-wait"
microk8s kubectl -n launchlayer-dh delete pod "$CHECK_POD" --ignore-not-found --wait=true >/dev/null 2>&1 || true
dante_check_helper_pull_secret launchlayer-dh || exit 1
microk8s kubectl -n launchlayer-dh run "$CHECK_POD" --image="$DANTE_HELPER_IMAGE" --overrides="$DANTE_HELPER_POD_OVERRIDES" --restart=Never --command -- sleep 600
microk8s kubectl -n launchlayer-dh wait --for=condition=Ready "pod/${CHECK_POD}" --timeout=60s

cleanup_check_pod() {
  microk8s kubectl -n launchlayer-dh delete pod "$CHECK_POD" --ignore-not-found >/dev/null 2>&1 || true
}
trap cleanup_check_pod EXIT

DEADLINE=$((SECONDS + 420))
while :; do
  if PSQL_OUT="$(microk8s kubectl -n launchlayer-dh exec "$CHECK_POD" -- env PGPASSWORD="$PASSWORD" \
    psql -h dsx-shared-pg-cluster-rw.cnpg-shared.svc.cluster.local -U ll_shard_allocation -d ll_shard_allocation -c 'SELECT 1' 2>&1)"; then
    echo "password sync confirmed -- real psql connection succeeded"
    break
  fi
  echo "ll_shard_allocation: not yet ($PSQL_OUT)" >&2
  if [ "$SECONDS" -ge "$DEADLINE" ]; then
    echo "timed out waiting for CNPG to sync the new ll_shard_allocation password" >&2
    exit 1
  fi
  sleep 5
done

# The launchlayer-dh app-facing mirror (what shard-allocation's Deployment
# and pre-upgrade migrate Job actually mount) syncs from Vault on its own
# independent schedule, separate from the cnpg-shared copy just confirmed
# above -- same class of bug found live on the CSC-tier equivalent of this
# wait (see ApplyCSCResources): deploy-launch-layer-dh could start before
# this mirror catches up and its migrate Job would authenticate with a
# stale password. Wait for it to match too before returning.
echo "== waiting for the launchlayer-dh app-facing mirror to catch up =="
DEADLINE=$((SECONDS + 300))
while :; do
  # "|| true": guards against set -euo pipefail killing the script when
  # the secret genuinely doesn't exist yet (VSO hasn't synced it from the
  # VaultStaticSecret CR) -- same class of bug found live in
  # ApplyCSCResources / ValidateLaunchLayerCSC.
  APP_PASS=$(microk8s kubectl -n launchlayer-dh get secret shard-allocation-db-credentials -o jsonpath='{.data.password}' 2>/dev/null | base64 -d || true)
  if [ "$APP_PASS" = "$PASSWORD" ]; then
    echo "app-facing mirror (launchlayer-dh/shard-allocation-db-credentials) confirmed in sync"
    break
  fi
  if [ "$SECONDS" -ge "$DEADLINE" ]; then
    echo "timed out waiting for launchlayer-dh/shard-allocation-db-credentials to mirror the new password" >&2
    exit 1
  fi
  sleep 3
done

# Secret-backed environment variables do not refresh in running containers.
# A retry can rotate the database password without changing the Helm pod
# template, leaving existing consumers with a superseded credential.
for DEPLOYMENT in shard-allocation; do
  EXISTING_DEPLOYMENT=$(microk8s kubectl -n launchlayer-dh get deployment "$DEPLOYMENT" --ignore-not-found -o name)
  if [ -n "$EXISTING_DEPLOYMENT" ]; then
    echo "== refreshing database credentials in $DEPLOYMENT =="
    microk8s kubectl -n launchlayer-dh rollout restart deployment "$DEPLOYMENT"
    microk8s kubectl -n launchlayer-dh rollout status deployment "$DEPLOYMENT" --timeout=300s
  fi
done
`
