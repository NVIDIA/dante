// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import "github.com/nvidia/dante/src/dante/pkg/dsx/nico"

// SeedCSCDBCredentials writes a fresh random Postgres password for each of
// the six CSC-tier roles into Vault, skipping roles that already have one.
// Ported from dsx-exchange's scripts/21-seed-csc-db-credentials.sh, which
// overwrote on every run; re-running the CSC workflow then rotated every
// live password at once and CNPG's cached-password reconcile window (see
// deployReleaseWithRetry) made migrate hooks fail. Adding a service (sg) to
// a running site must not touch the others' credentials.
func SeedCSCDBCredentials(client nico.Client) error {
	return client.RunScript(seedCSCDBCredentialsScript, nil)
}

const seedCSCDBCredentialsScript = `
export VAULT_SKIP_VERIFY=true
VAULT_TOKEN=$(microk8s kubectl get secret -n vault vaultroottoken -o jsonpath='{.data.token}' | base64 -d)
vexec() {
  microk8s kubectl exec -n vault vault-0 -c vault -- env VAULT_SKIP_VERIFY=true VAULT_TOKEN="$VAULT_TOKEN" vault "$@"
}

for svc in settings tenant-mgmt vpc sg compute-api events; do
  if vexec kv get -field=password "kv/components/cnpg-shared/ll-${svc}-db-credentials" >/dev/null 2>&1; then
    echo "kv/components/cnpg-shared/ll-${svc}-db-credentials already seeded; keeping it"
    continue
  fi
  PASSWORD=$(openssl rand -base64 24)
  vexec kv put "kv/components/cnpg-shared/ll-${svc}-db-credentials" password="$PASSWORD" > /dev/null
  echo "seeded kv/components/cnpg-shared/ll-${svc}-db-credentials"
done
`
