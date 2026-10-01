// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import "github.com/nvidia/dante/src/dante/pkg/dsx/nico"

// ApplyCertResources creates the event-bus-{csc,dh} namespaces and their
// cert-manager Issuers/Certificates, backed by BootstrapVault's PKI role
// instead of the upstream chart's hardcoded prod.vault.nvidia.com Issuer.
// Ported from dsx-exchange's scripts/01-apply-cert-resources.sh (+
// manifests/01-namespaces.yaml, manifests/{csc,dh}/{issuer,certificates}.yaml,
// now embedded directly rather than read from a synced checkout). Idempotent
// -- kubectl apply is safe to re-run. Requires BootstrapVault to have already
// run (the Issuers reference the PKI role it creates).
//
// Also applies the vault-dgxc-dsx-auth VaultAuth CR + ServiceAccounts that
// this chart's own vault.yaml hardcodes as vaultAuthRef for every
// VaultStaticSecret it creates. Nothing else in this package created that
// VaultAuth before -- only tasks/launch-layer's own copy of the same
// manifest did, silently making deploy-dsx-exchange depend on
// deploy-launch-layer having already run, contradicting this package's own
// documented ordering. Applied here (not in BootstrapVault) because it
// needs the event-bus-{csc,dh} namespaces this task creates a few lines
// above to already exist.
func ApplyCertResources(client nico.Client) error {
	env := map[string]string{
		"DANTE_EVENT_BUS_NAMESPACES_MANIFEST":       namespacesManifest,
		"DANTE_EVENT_BUS_VAULT_AUTH_MANIFEST":       vaultAuthManifest,
		"DANTE_EVENT_BUS_ISSUER_CSC_MANIFEST":       issuerCSCManifest,
		"DANTE_EVENT_BUS_ISSUER_DH_MANIFEST":        issuerDHManifest,
		"DANTE_EVENT_BUS_CERTIFICATES_CSC_MANIFEST": certificatesCSCManifest,
		"DANTE_EVENT_BUS_CERTIFICATES_DH_MANIFEST":  certificatesDHManifest,
	}
	return client.RunScript(applyCertResourcesScript, env)
}

const applyCertResourcesScript = `
set -euo pipefail
workdir="$(mktemp -d)"
trap 'rm -rf "${workdir}"' EXIT
printf '%s' "${DANTE_EVENT_BUS_NAMESPACES_MANIFEST}" > "${workdir}/namespaces.yaml"
printf '%s' "${DANTE_EVENT_BUS_VAULT_AUTH_MANIFEST}" > "${workdir}/vault-auth.yaml"
printf '%s' "${DANTE_EVENT_BUS_ISSUER_CSC_MANIFEST}" > "${workdir}/issuer-csc.yaml"
printf '%s' "${DANTE_EVENT_BUS_ISSUER_DH_MANIFEST}" > "${workdir}/issuer-dh.yaml"
printf '%s' "${DANTE_EVENT_BUS_CERTIFICATES_CSC_MANIFEST}" > "${workdir}/certificates-csc.yaml"
printf '%s' "${DANTE_EVENT_BUS_CERTIFICATES_DH_MANIFEST}" > "${workdir}/certificates-dh.yaml"

echo "== namespaces =="
microk8s kubectl apply -f "${workdir}/namespaces.yaml"

echo "== vault-dgxc-dsx-auth VaultAuth =="
microk8s kubectl apply -f "${workdir}/vault-auth.yaml"

echo "== fetch Vault CA bundle =="
CA_BUNDLE=$(microk8s kubectl get secret -n vault vault-raft-tls -o jsonpath='{.data.ca\.crt}')

for tier in csc dh; do
  echo "== ${tier}: Issuer =="
  sed "s|__CA_BUNDLE__|${CA_BUNDLE}|" "${workdir}/issuer-${tier}.yaml" | microk8s kubectl apply -f -
done

echo "== waiting for Issuers to become Ready =="
microk8s kubectl wait --for=condition=Ready issuer/event-bus-certificate-issuer -n event-bus-csc --timeout=60s
microk8s kubectl wait --for=condition=Ready issuer/event-bus-certificate-issuer -n event-bus-dh --timeout=60s

for tier in csc dh; do
  echo "== ${tier}: Certificates =="
  microk8s kubectl apply -f "${workdir}/certificates-${tier}.yaml"
done

echo "== waiting for Certificates to become Ready =="
microk8s kubectl wait --for=condition=Ready certificate --all -n event-bus-csc --timeout=120s
microk8s kubectl wait --for=condition=Ready certificate --all -n event-bus-dh --timeout=120s

echo "Cert resources applied."
`
