// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// ValidateLaunchLayerCSC runs a post-deploy check suite for the
// launchlayer-csc "csc" release. Unlike ValidateLaunchLayerDH, this has no
// upstream dsx-exchange script to port from -- PLAN-step6-csc-services.md
// flags CSC-tier validation as an open TODO. Built from the same real
// per-service signals the DH-tier validation uses (pod Ready, Vault Agent
// secret rendering) for all seven services (settings, tenant-mgmt, vpc, sg,
// compute-api, events, events-monitor), plus a real psql migration-state
// check for settings and tenant-mgmt (the two with dbMigrate.enabled: true
// in their values). Deliberately does not grep service logs for
// service-specific startup markers the way ValidateLaunchLayerDH does --
// those exact log strings were confirmed against a live DH-tier run during
// that port; no equivalent live baseline exists yet for the CSC tier, so
// asserting on unverified strings here would just be guessing. Returns a
// real error if any check fails.
func ValidateLaunchLayerCSC(client nico.Client) error {
	environment, err := client.HelperPodEnvironment("postgres:16-alpine", nil)
	if err != nil {
		return err
	}
	output, err := client.RunScriptCapture(validateLaunchLayerCSCScript, environment)
	if err != nil {
		return fmt.Errorf("launch-layer CSC validation failed:\n%s\n%w", output, err)
	}
	return nil
}

const validateLaunchLayerCSCScript = nico.HelperPodShell + `
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
KC="microk8s kubectl"
FAILURES=0
dante_check_helper_pull_secret launchlayer-csc || exit 1

check() {
  local desc="$1"; shift
  if "$@" >/tmp/validate-launch-layer-csc.out 2>&1; then
    echo "PASS: $desc"
  else
    echo "FAIL: $desc"
    sed 's/^/    /' /tmp/validate-launch-layer-csc.out
    FAILURES=$((FAILURES + 1))
  fi
}

for svc in settings tenant-mgmt vpc sg compute-api events events-monitor; do
  echo "== $svc =="
  check "launchlayer-csc: $svc pod Ready" bash -c "
    [ -z \"\$($KC -n launchlayer-csc get pods -l app.kubernetes.io/name=$svc --no-headers | awk '\$3 != \"Completed\" {print \$2}' | grep -v -E '^([0-9]+)/\1\$')\" ]
  "
  # Not every CSC service has a Vault Agent sidecar -- confirmed live:
  # settings gets its config from its own bootstrapJob over HTTP instead,
  # and events' real-prod config has no vault: section at all (both
  # documented in their own values files, values/settings.yaml and
  # values/events.yaml). Detect per-service instead of assuming every
  # service has one -- assuming it universally failed twice live on
  # services that legitimately don't. The label selector can also match a
  # short-lived Job pod (bootstrap/migrate hook) sharing the same
  # app.kubernetes.io/name but lacking any sidecar; picking .items[0]
  # blindly grabbed one of those on a live run too, so this also filters to
  # a pod that actually has a vault-agent container before checking it.
  # "|| true" guards against set -euo pipefail: it's expected and normal
  # for this pipeline to find nothing (grep exits 1) for settings/events,
  # which killed the whole script silently on a live run before this guard
  # was added -- set -e doesn't distinguish "no match, as expected" from a
  # real failure.
  VAULT_AGENT_POD=$($KC -n launchlayer-csc get pods -l app.kubernetes.io/name=$svc \
    -o jsonpath='{range .items[*]}{.metadata.name}{" "}{.spec.containers[*].name}{"\n"}{end}' 2>/dev/null \
    | grep -E '(^| )vault-agent( |$)' | head -1 | awk '{print $1}' || true)
  if [ -z "$VAULT_AGENT_POD" ]; then
    echo "SKIP: $svc has no vault-agent sidecar (expected for this service)"
  else
    check "$svc: config-secrets.yaml present in the running pod" bash -c "
      $KC -n launchlayer-csc exec ${VAULT_AGENT_POD} -c vault-agent -- test -f /vault/secrets/config-secrets.yaml
    "
  fi
done

echo "== settings DB migration applied =="
check "settings-db-credentials secret present" bash -c "
  $KC -n launchlayer-csc get secret settings-db-credentials
"
check "real psql connection to ll_settings succeeds" bash -c "
  PASS=\$($KC -n launchlayer-csc get secret settings-db-credentials -o jsonpath='{.data.password}' | base64 -d)
  $KC -n launchlayer-csc run psql-settings-validate --rm -i --restart=Never --image=\"\$DANTE_HELPER_IMAGE\" --overrides=\"\$DANTE_HELPER_POD_OVERRIDES\" --env=\"PGPASSWORD=\$PASS\" --command -- \
    psql -h dsx-shared-pg-cluster-rw.cnpg-shared.svc.cluster.local -U ll_settings -d ll_settings -c 'SELECT 1' | grep -q '1 row'
"

echo "== tenant-mgmt DB migration applied =="
check "tenant-mgmt-db-credentials secret present" bash -c "
  $KC -n launchlayer-csc get secret tenant-mgmt-db-credentials
"
check "real psql connection to ll_tenant_mgmt succeeds" bash -c "
  PASS=\$($KC -n launchlayer-csc get secret tenant-mgmt-db-credentials -o jsonpath='{.data.password}' | base64 -d)
  $KC -n launchlayer-csc run psql-tenant-mgmt-validate --rm -i --restart=Never --image=\"\$DANTE_HELPER_IMAGE\" --overrides=\"\$DANTE_HELPER_POD_OVERRIDES\" --env=\"PGPASSWORD=\$PASS\" --command -- \
    psql -h dsx-shared-pg-cluster-rw.cnpg-shared.svc.cluster.local -U ll_tenant_mgmt -d ll_tenant_mgmt -c 'SELECT 1' | grep -q '1 row'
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
