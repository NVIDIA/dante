// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import "github.com/nvidia/dante/src/dante/pkg/dsx/nico"

// GenerateNKeys generates the NATS NKey material event-bus-resources'
// values.yaml documents and seeds it into Vault at
// kv/components/event-bus/nkeys/v2/{csc,cpc-1}/<name>. Ported from
// dsx-exchange's scripts/03-generate-nkeys.sh -- see that script's own
// header comment for the cross-referencing logic between CSC and DH
// (cpc-1) keypairs, reconstructed from the chart's values.yaml comments
// since auth-callout's own source isn't vendored anywhere accessible.
//
// Requires the `nk` NATS NKey CLI to already be installed on the target
// host (e.g. via `go install github.com/nats-io/nkeys/nk@latest`) and on
// PATH under $(go env GOPATH)/bin -- this task does not install it.
//
// NOT idempotent in the sense of reproducing the same keys on a re-run:
// every run generates fresh keypairs and overwrites Vault's existing
// seeds/pubkeys. Re-running after nats-event-bus is already deployed with
// the old keys will desynchronize CSC and DH's leafnode federation until
// both nats-event-bus releases are redeployed to pick up the new secrets.
func GenerateNKeys(client nico.Client) error {
	return client.RunScript(generateNKeysScript, nil)
}

const generateNKeysScript = `
export PATH="$PATH:$(go env GOPATH)/bin"
export VAULT_SKIP_VERIFY=true
VAULT_TOKEN=$(microk8s kubectl get secret -n vault vaultroottoken -o jsonpath='{.data.token}' | base64 -d)
vexec() {
  microk8s kubectl exec -n vault vault-0 -c vault -- env VAULT_SKIP_VERIFY=true VAULT_TOKEN="$VAULT_TOKEN" vault "$@"
}

nkeys_workdir=$(mktemp -d)
trap 'rm -rf "$nkeys_workdir"' EXIT

genkey() {
  local type="$1" seedfile="$nkeys_workdir/seed.$$"
  nk -gen "$type" > "$seedfile"
  local seed pub
  seed=$(cat "$seedfile")
  pub=$(nk -inkey "$seedfile" -pubout)
  rm -f "$seedfile"
  echo "$seed $pub"
}

VPATH="event-bus/nkeys/v2"

echo "== self-contained keypairs (seed+pubkey together) =="
for name in nats-mtls-leaf nats-mtls-authx-leaf nats-mtls-sys-leaf nats-surveyor; do
  read -r seed pub < <(genkey user)
  vexec kv put "kv/components/$VPATH/csc/$name" seed="$seed" pubkey="$pub" > /dev/null
  echo "  csc/$name seeded"
done

read -r seed pub < <(genkey user)
vexec kv put "kv/components/$VPATH/csc/nats-nack-user" nack-user.nk="$seed" pubkey="$pub" > /dev/null
echo "  csc/nats-nack-user seeded"

echo "== auth-callout linked triple =="
read -r as_seed as_pub < <(genkey account)
read -r xk_seed xk_pub < <(genkey curve)
read -r ax_seed ax_pub < <(genkey user)

vexec kv put "kv/components/$VPATH/csc/nats-auth-signing" pubkey="$as_pub" > /dev/null
vexec kv put "kv/components/$VPATH/csc/nats-xkey" pubkey="$xk_pub" > /dev/null
vexec kv put "kv/components/$VPATH/csc/nats-authx-user" pubkey="$ax_pub" > /dev/null
vexec kv put "kv/components/$VPATH/csc/auth-callout-keys" \
  nkey-seed="$ax_seed" issuer-seed="$as_seed" xkey-seed="$xk_seed" > /dev/null
echo "  csc/{nats-auth-signing,nats-xkey,nats-authx-user,auth-callout-keys} seeded"

echo "== CSC<->DH(cpc-1) leaf connection keypairs =="
for account in "" launchlayer agentgatewaybridge dsxidentitykeys; do
  read -r leaf_seed leaf_pub < <(genkey user)
  if [ -z "$account" ]; then
    csc_name="nats-leaf-cpc-1"
    cpc_name="nats-leaf-csc"
  else
    csc_name="nats-leaf-${account}-cpc-1"
    cpc_name="nats-leaf-${account}-csc"
  fi
  vexec kv put "kv/components/$VPATH/csc/$csc_name" pubkey="$leaf_pub" > /dev/null
  vexec kv put "kv/components/$VPATH/cpc-1/$cpc_name" seed="$leaf_seed" > /dev/null
  echo "  csc/$csc_name (pubkey) <-> cpc-1/$cpc_name (seed) seeded"
done

echo "== DH(cpc-1): self-contained keypairs (seed+pubkey together) =="
for name in nats-mtls-leaf nats-mtls-authx-leaf nats-mtls-sys-leaf nats-surveyor; do
  read -r seed pub < <(genkey user)
  vexec kv put "kv/components/$VPATH/cpc-1/$name" seed="$seed" pubkey="$pub" > /dev/null
  echo "  cpc-1/$name seeded"
done

read -r seed pub < <(genkey user)
vexec kv put "kv/components/$VPATH/cpc-1/nats-nack-user" nack-user.nk="$seed" pubkey="$pub" > /dev/null
echo "  cpc-1/nats-nack-user seeded"

echo "== DH(cpc-1): auth-callout linked triple =="
read -r as_seed as_pub < <(genkey account)
read -r xk_seed xk_pub < <(genkey curve)
read -r ax_seed ax_pub < <(genkey user)

vexec kv put "kv/components/$VPATH/cpc-1/nats-auth-signing" pubkey="$as_pub" > /dev/null
vexec kv put "kv/components/$VPATH/cpc-1/nats-xkey" pubkey="$xk_pub" > /dev/null
vexec kv put "kv/components/$VPATH/cpc-1/nats-authx-user" pubkey="$ax_pub" > /dev/null
vexec kv put "kv/components/$VPATH/cpc-1/auth-callout-keys" \
  nkey-seed="$ax_seed" issuer-seed="$as_seed" xkey-seed="$xk_seed" > /dev/null
echo "  cpc-1/{nats-auth-signing,nats-xkey,nats-authx-user,auth-callout-keys} seeded"

echo "NKey generation and seeding complete."
`
