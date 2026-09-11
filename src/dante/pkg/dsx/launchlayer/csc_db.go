// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import "github.com/nvidia/dante/src/dante/pkg/dsx/nico"

// SeedCSCDBCredentials generates and writes a fresh random Postgres
// password for each of the five CSC-tier roles into Vault. Ported from
// dsx-exchange's scripts/21-seed-csc-db-credentials.sh. Idempotent: `vault
// kv put` overwrites; existing consumers pick up the new password on their
// next Vault Agent / VaultStaticSecret sync.
func SeedCSCDBCredentials(client nico.Client) error {
	return client.RunScript(seedCSCDBCredentialsScript, nil)
}

const seedCSCDBCredentialsScript = `
export VAULT_SKIP_VERIFY=true
VAULT_TOKEN=$(microk8s kubectl get secret -n vault vaultroottoken -o jsonpath='{.data.token}' | base64 -d)
vexec() {
  microk8s kubectl exec -n vault vault-0 -c vault -- env VAULT_SKIP_VERIFY=true VAULT_TOKEN="$VAULT_TOKEN" vault "$@"
}

for svc in settings tenant-mgmt vpc compute-api events; do
  PASSWORD=$(openssl rand -base64 24)
  vexec kv put "kv/components/cnpg-shared/ll-${svc}-db-credentials" password="$PASSWORD" > /dev/null
  echo "seeded kv/components/cnpg-shared/ll-${svc}-db-credentials"
done
`
