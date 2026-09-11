// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// SeedNGCCreds writes the real NGC API key to the two Vault KV paths
// vault.yaml's VaultStaticSecrets read from, and adds the private NGC chart
// repo nats-event-bus is published to. Ported from dsx-exchange's
// scripts/02-seed-ngc-creds.sh. apiKey is passed via the remote script's
// environment, never interpolated into the script body, so it never appears
// in a rendered command line or log line. Idempotent -- vault kv put
// overwrites, helm repo add --force-update replaces.
func SeedNGCCreds(client nico.Client, apiKey string) error {
	if strings.TrimSpace(apiKey) == "" {
		return fmt.Errorf("eventbus: NGC API key is required")
	}
	return client.RunScript(seedNGCCredsScript, map[string]string{"NGC_CLI_API_KEY": apiKey})
}

const seedNGCCredsScript = `
: "${NGC_CLI_API_KEY:?Set NGC_CLI_API_KEY before running this script}"

export VAULT_SKIP_VERIFY=true
VAULT_TOKEN=$(microk8s kubectl get secret -n vault vaultroottoken -o jsonpath='{.data.token}' | base64 -d)
vexec() {
  microk8s kubectl exec -n vault vault-0 -c vault -- env VAULT_SKIP_VERIFY=true VAULT_TOKEN="$VAULT_TOKEN" vault "$@"
}

echo "== kv/ngc and kv/components secrets engines =="
if ! vexec secrets list | grep -q '^kv/ngc/'; then
  vexec secrets enable -path=kv/ngc -version=2 kv
else
  echo "kv/ngc/ already enabled, skipping"
fi
if ! vexec secrets list | grep -q '^kv/components/'; then
  vexec secrets enable -path=kv/components -version=2 kv
else
  echo "kv/components/ already enabled, skipping"
fi

echo "== seeding NGC API key at the paths vault.yaml expects =="
vexec kv put kv/ngc/dsx/api-key/39027718-3065-406d-90d5-2052fb003d5f key="$NGC_CLI_API_KEY" > /dev/null
vexec kv put kv/ngc/dsx/api-key/vmaas-a33f495d-ee77-4e90-a7cb-2145552340af key="$NGC_CLI_API_KEY" > /dev/null
echo "seeded."

echo "== helm repo add =="
helm repo add dsx-ngc "https://helm.ngc.nvidia.com/0837451325059433/components-dev/" \
  --username '$oauthtoken' --password "$NGC_CLI_API_KEY" --force-update
helm repo update dsx-ngc

echo "NGC creds bootstrap complete."
`
