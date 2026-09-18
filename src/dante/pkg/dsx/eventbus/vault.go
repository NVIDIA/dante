// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import "github.com/nvidia/dante/src/dante/pkg/dsx/nico"

// BootstrapVault enables the PKI secrets engine event-bus's cert-manager
// Issuer signs against, and writes the Vault policies + Kubernetes auth
// roles that the Vault Secrets Operator and the launch-layer Vault Agent
// Injector both depend on. Ported from dsx-exchange's
// scripts/00-vault-bootstrap.sh -- idempotent, safe to re-run.
//
// IMPORTANT: `vault write` on an existing Kubernetes auth role REPLACES the
// fields it specifies, it does not merge. Every bound_service_account_names
// list below must always be written in one combined call -- a second,
// separate `vault write` adding only a new name would silently drop every
// previously-bound name.
func BootstrapVault(client nico.Client) error {
	return client.RunScript(bootstrapVaultScript, nil)
}

const bootstrapVaultScript = `
export VAULT_SKIP_VERIFY=true
VAULT_TOKEN=$(microk8s kubectl get secret -n vault vaultroottoken -o jsonpath='{.data.token}' | base64 -d)
vexec() {
  microk8s kubectl exec -n vault vault-0 -c vault -- env VAULT_SKIP_VERIFY=true VAULT_TOKEN="$VAULT_TOKEN" vault "$@"
}

echo "== KV v2 stores =="
for mount in kv/components kv/ngc; do
  mounted="$(vexec secrets list -format=json | python3 -c 'import json,sys; m=json.load(sys.stdin).get(sys.argv[1] + "/"); print("" if m is None else m["type"] + ":" + str((m.get("options") or {}).get("version", "")))' "$mount")"
  if [ -z "$mounted" ]; then
    vexec secrets enable -path="$mount" -version=2 kv
  elif [ "$mounted" != kv:2 ]; then
    echo "Expected KV v2 secrets engine at $mount; found $mounted" >&2
    exit 1
  fi
done

echo "== PKI secrets engine =="
if ! vexec secrets list | grep -q '^event-bus-pki/'; then
  vexec secrets enable -path=event-bus-pki pki
  vexec secrets tune -max-lease-ttl=87600h event-bus-pki
  vexec write -field=certificate event-bus-pki/root/generate/internal \
    common_name="event-bus-lab-ca" ttl=87600h > /dev/null
else
  echo "event-bus-pki/ already enabled, skipping"
fi

echo "== PKI signing role =="
vexec write event-bus-pki/roles/dsx-dev-pki-backend-role \
  allow_any_name=true max_ttl=8760h

echo "== Vault policy granting PKI sign access =="
cat <<'POLICY_EOF' > /tmp/event-bus-pki-policy.hcl
path "event-bus-pki/sign/dsx-dev-pki-backend-role" {
  capabilities = ["create", "update"]
}
POLICY_EOF
microk8s kubectl cp /tmp/event-bus-pki-policy.hcl vault/vault-0:/tmp/event-bus-pki-policy.hcl -c vault
vexec policy write event-bus-pki-issuer /tmp/event-bus-pki-policy.hcl
rm -f /tmp/event-bus-pki-policy.hcl

echo "== Kubernetes auth role for cert-manager's Issuer =="
vexec write auth/kubernetes/role/event-bus-cert-issuer \
  bound_service_account_names=event-bus-cert-issuer \
  bound_service_account_namespaces=event-bus-csc,event-bus-dh \
  policies=event-bus-pki-issuer \
  ttl=1h

echo "== Vault policy granting VSO read access to kv/ngc and kv/components/{event-bus,nico,cnpg-shared} =="
cat <<'POLICY_EOF' > /tmp/event-bus-vso-policy.hcl
path "kv/ngc/data/*" {
  capabilities = ["read"]
}
path "kv/components/data/event-bus/*" {
  capabilities = ["read"]
}
path "kv/components/data/nico/*" {
  capabilities = ["read"]
}
path "kv/components/data/cnpg-shared/*" {
  capabilities = ["read"]
}
POLICY_EOF
microk8s kubectl cp /tmp/event-bus-vso-policy.hcl vault/vault-0:/tmp/event-bus-vso-policy.hcl -c vault
vexec policy write event-bus-vso-reader /tmp/event-bus-vso-policy.hcl
rm -f /tmp/event-bus-vso-policy.hcl

echo "== Kubernetes auth role for VSO (vault-dgxc-dsx-auth) =="
vexec write auth/kubernetes/role/vault-dgxc-dsx-auth \
  bound_service_account_names=vault-dgxc-dsx-auth \
  bound_service_account_namespaces=vault-secrets-operator-system,event-bus-csc,event-bus-dh,nico-system,launchlayer-dh,cnpg-shared,launchlayer-csc \
  policies=event-bus-vso-reader \
  ttl=1h

echo "== Vault policy granting the launch-layer Vault Agent Injector read access to kv/components/{nico,event-bus} =="
cat <<'POLICY_EOF' > /tmp/launch-layer-vault-agent-policy.hcl
path "kv/components/data/nico/*" {
  capabilities = ["read"]
}
path "kv/components/data/event-bus/*" {
  capabilities = ["read"]
}
POLICY_EOF
microk8s kubectl cp /tmp/launch-layer-vault-agent-policy.hcl vault/vault-0:/tmp/launch-layer-vault-agent-policy.hcl -c vault
vexec policy write launch-layer-vault-agent-reader /tmp/launch-layer-vault-agent-policy.hcl
rm -f /tmp/launch-layer-vault-agent-policy.hcl

# The VMaaS services (virtual-instance-controller, vm-image-controller,
# vm-images, sg-shard; tasks/vmaas enable-vmaas-dh-services) and the CSC
# security-group coordinator sg are bound here
# too: a service account missing from this list leaves its pod in
# PodInitializing forever ("service account name not authorized" from
# vault-agent-init, seen live).
echo "== Kubernetes auth role for the launch-layer Vault Agent Injector =="
vexec write auth/kubernetes/role/launch-layer-vault-agent \
  bound_service_account_names=inventory,baremetal-instance-controller,shard-allocation,shard-allocation-pool,compute-provisioning,vpc-shard,tenant-mgmt,vpc,sg,compute-api,events,events-monitor,settings,virtual-instance-controller,vm-image-controller,vm-images,sg-shard \
  bound_service_account_namespaces=launchlayer-dh,launchlayer-csc \
  policies=launch-layer-vault-agent-reader \
  ttl=1h

echo "Vault bootstrap complete."
`
