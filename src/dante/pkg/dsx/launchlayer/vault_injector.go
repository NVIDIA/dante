// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import "github.com/nvidia/dante/src/dante/pkg/dsx/nico"

// EnableVaultAgentInjector turns on the HashiCorp Vault Agent Injector
// (the official hashicorp/vault chart's injector.enabled subcomponent) on
// the cluster's existing "vault" Helm release, via a `--reuse-values --set`
// upgrade rather than a full values replacement -- this release also owns
// the actual Vault server StatefulSet (server.*), which must not be
// touched.
//
// This is a completely different HashiCorp component from Vault Secrets
// Operator (VSO, deployed by eventbus.DeployReleases as its own separate
// "vault-secrets-operator" Helm release): VSO syncs Vault KV values into
// native Kubernetes Secrets via VaultAuth/VaultStaticSecret CRDs; the
// Agent Injector is a mutating webhook that injects a sidecar into any pod
// carrying vault.hashicorp.com/agent-inject annotations, rendering
// templated files (e.g. /vault/secrets/config-secrets.yaml) directly into
// the pod's filesystem at runtime. Confirmed live: compute-api,
// tenant-mgmt, and vpc (the CSC-tier launch-layer chart's own annotated
// pods) all crash-looped on "hot config file does not exist:
// /vault/secrets/config-secrets.yaml" because no injector webhook had
// ever fired to create it -- this cluster's "vault" release had
// injector.enabled=false the whole time. The role/policy
// (launch-layer-vault-agent) these pods' annotations reference already
// existed in Vault beforehand, pre-scoped to exactly the right
// ServiceAccounts/namespaces -- only the injector component itself was
// ever missing.
//
// Idempotent: `helm upgrade --reuse-values` against an already-enabled
// injector is a no-op.
//
// Pins --version to the release's own currently-installed chart version
// (read via `helm list`) rather than letting helm resolve whatever the
// local hashicorp/vault repo cache considers latest. Found live:
// --reuse-values alone doesn't pin the chart version, so an upgrade with
// no --version silently jumped from the installed 0.25.0 to a newer
// cached version (0.34.1) with a different templates/_helpers.tpl --
// server-statefulset.yaml's redundancyZones validation then nil-pointered
// on a values field the older chart's install never populated.
func EnableVaultAgentInjector(client nico.Client) error {
	return client.RunScript(enableVaultAgentInjectorScript, nil)
}

const enableVaultAgentInjectorScript = `
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
CHART_VERSION=$(helm list -n vault -o json | python3 -c 'import json,sys; print([r["chart"].rsplit("-",1)[1] for r in json.load(sys.stdin) if r["name"]=="vault"][0])')
helm upgrade vault hashicorp/vault --namespace vault \
  --version "${CHART_VERSION}" \
  --reuse-values --set injector.enabled=true \
  --wait --timeout 300s
`
