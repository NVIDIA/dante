# Local fork of dsx-sbom's event-bus-resources chart

Copied from `dsx-sbom/components/event-bus/helm/event-bus-resources/` at the
commit checked out under `/home/wsamuels/workspace/dsx` when this was made.
Two templates dropped, three kept as upstream:

**Dropped:**
- `certificate.yaml` — hardcodes `spec.vault.server: https://prod.vault.nvidia.com`
  (a real external Vault, not configurable via values). Replaced by our own
  Issuer/Certificate manifests in `../../manifests/{csc,dh}/issuer.yaml` and
  `certificates.yaml`, pointed at our local Vault's `event-bus-pki/` engine
  instead, using the same mechanism (cert-manager's native Vault issuer type).
- `policies.yaml` — a `CertificateRequestPolicy` hardcoded to namespace
  `event-bus` (not templated), incompatible with our two-namespace
  (`event-bus-csc`/`event-bus-dh`) layout. Not needed anyway: NICo's
  cert-manager runs with the default built-in approver active (verified via
  `kubectl get deploy -n cert-manager cert-manager -o yaml`), so no
  CertificateRequestPolicy is required for certs to get approved.
- `dns-endpoint.yaml` — an `externaldns.k8s.io/v1alpha1 DNSEndpoint` for
  publishing a real external DNS record. Neither the CRD nor an external-dns
  controller exists on this cluster, and nothing in-cluster depends on the
  record (we reach everything by ClusterIP/Gateway address, not DNS).

**Kept, with one small modification:**
- `gateway.yaml` — Gateway, unmodified.
- `envoyproxy.yaml` — upstream hardcodes `envoyHpa.minReplicas: 3` /
  `maxReplicas: 6` directly in the template (not values-driven). Parameterized
  as `.Values.envoyHpa.minReplicas` / `.maxReplicas` (defaulting to the same
  3/6 if unset) so our lab overrides can scale it down to 1 without forking
  the whole file's logic.
- `vault.yaml` — VaultStaticSecrets for NGC pull creds + NATS NKeys. Works
  unmodified against our own Vault because it already uses the generic
  `vaultAuthRef: vault-secrets-operator-system/vault-dgxc-dsx-auth` VSO
  pattern -- we supplied a matching `VaultAuth` CRD with that exact
  name/namespace (see `../../manifests/02-vault-auth.yaml`) rather than
  forking this file.
- `issuer-service-account-token-job.yaml` — kept for parity/toggle-ability
  but disabled via `issuerTokenJob.enabled: false` in our values overrides;
  our hand-authored Issuers use `serviceAccountRef` directly (cert-manager
  1.17.1 supports it natively), so this workaround Job isn't needed.
- `security-policy.yaml`, `traffic-policy.yaml` — unmodified.
