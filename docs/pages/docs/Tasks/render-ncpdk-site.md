<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# render-ncpdk-site

## Overview

Renders one cluster's Argo CD manifests with the DSX OS SBOM materializer, as
NCPDK's "How the SBOM is applied" page describes, in a site Git repository on
the workflow's SSH target. Argo CD later reads the render from that repository.

The task:

- Writes `site_files_dir` and `site_files` to
  `clusters/<cluster_name>/files/` before the render, for SBOM applications
  that read site files at render time (for example NICo's
  `nicoCore.siteFiles`), and commits them with the render.
- Writes the cluster's materialize specification to
  `clusters/<cluster_name>/materialize.cluster-spec.yaml` in the site
  repository, creating the repository when it does not exist.
- Sets `spec.vault` and `spec.authServices.oauth` from
  [deploy-local-identity](deploy-local-identity.md)'s result unless they are
  configured, so the applications never fall back to a secret store or issuer
  the site cannot use.
- When `spec.vault.address` is `deploy-local-identity`'s `vault_address`,
  reads its lab CA (`ca_path` on the target) and gives it to the secret
  store's clients through their SBOM overrides. See
  [Secret store CA](#secret-store-ca).
- Points the NICo REST site agent bootstrap at the Keycloak client by default.
  The bootstrap job does not read `spec.authServices`.
- Runs the materializer image as the SSH user, with the site repository
  mounted at `/work`. Without `materializer_image`, the image is the one that
  `install-ncpdk-tools` got through its artifact catalog (pulled or built from
  the NCPDK checkout): the task loads its archive into Docker unless Docker
  already holds that image under the tag. A configured `materializer_image`
  is pulled when Docker does not have it.
- Fails when the render contains an unresolved template key (`<no value>`), and
  reports the number of `warning:` lines, each a chart that did not render.
- Commits the specification and `materialized_files/<cluster_name>/` with the
  author `DANTE` when `commit` is `true` and the render changed. With
  `preflight`, the commit comes after the preflight passes. It does not
  push.
- With `preflight` (the default), checks that the render's images and charts
  can be reached from the target with the credentials, before any deployment. See
  [Pull preflight](#pull-preflight).
- With `git_server.enabled`, serves the repository's folder read-only with
  `git daemon` under the systemd unit `dante-ncpdk-git.service`, as the SSH
  user, so a cluster that cannot reach a Git server reads
  `git://<address>/<repository folder>`. A rerun with the same settings leaves
  the running unit alone; the task refuses to replace a unit that DANTE did
  not write. [destroy-ncpdk-site](destroy-ncpdk-site.md) removes it.

## Requirements

- The workspace SSH connection.
- `git`, `docker`, `helm` (for the pull preflight) and `python3` on the
  target, and the materializer image:
  `install-ncpdk-tools`' result, or a `materializer_image` the target can
  pull.
- A secret store address, from `vault_address` or an earlier
  `deploy-local-identity` result.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip the render. |
| `site_repo_dir` | string | `/var/lib/dante/ncpdk/site` | No | Absolute path of the site Git repository on the target. |
| `cluster_name` | string | — | Yes | Cluster name, a DNS label. The render lands in `materialized_files/<cluster_name>`. |
| `cluster_role` | string | — | Yes | SBOM role layer, such as `common-services`, `datahall` or `nico-only`. |
| `materializer_image` | string | — | No | Materializer image to pull, `repository[:tag]@sha256:<digest>`. Empty uses `install-ncpdk-tools`' `materializer_image` and `materializer_archive`. |
| `dsx_repo` | string | — | Yes | Git repository URL Argo CD reads the render from: `https://`, `ssh://`, `git@host:`, or, for a repository served read-only from the host, `git://` or `http://`. |
| `dsx_repo_path` | string | `materialized_files` | No | Folder in that repository that holds the renders. |
| `dsx_repo_ref` | string | `main` | No | Revision Argo CD reads. |
| `helm_repo` | string | — | No | Helm chart repository the applications pull from. |
| `oci_repo` | string | — | No | OCI chart registry the applications pull from. |
| `image_repo` | string | — | Yes | Container image registry the applications pull from. |
| `vault_address` | string | `deploy-local-identity`'s `vault_address` | Yes | Secret store address. |
| `vault_namespace` | string | `deploy-local-identity`'s `namespace` | No | Secret store namespace. Empty inherits `deploy-local-identity`'s namespace. |
| `root_vault_namespace` | boolean | `false` | No | Use the secret store's root namespace even when `deploy-local-identity` reports one. |
| `oauth.issuer_url`, `oauth.jwks_url`, `oauth.token_url`, `oauth.audience` | string | `deploy-local-identity`'s values | No | `spec.authServices.oauth`. Set all four or none. |
| `site_bootstrap.enabled` | boolean | `true` | No | Point the site agent bootstrap at Keycloak. |
| `site_bootstrap.url` | string | `deploy-local-identity`'s HTTP endpoint | No | Keycloak base URL reachable from the cluster. |
| `site_bootstrap.realm` | string | `deploy-local-identity`'s realm | No | Keycloak realm. |
| `site_bootstrap.client_id` | string | `nico-rest-site` | No | Keycloak client the bootstrap uses. |
| `apps` | map | `{}` | No | `spec.apps` entries, for example `dsxSbomLegacy: {enabled: false}`. |
| `overrides` | map | `{}` | No | `spec.overrides` chart values. |
| `spec` | map | `{}` | No | Other `spec` fields; fields this task sets take precedence. |
| `commit` | boolean | `true` | No | Commit the specification and render. |
| `site_files_dir` | string | — | No | Local folder, relative to the workspace; each file is written to `clusters/<cluster_name>/files/<same path>`. |
| `site_files` | list | — | No | Single files, each `{path, source}`: `path` under `clusters/<cluster_name>/files`, `source` a local file relative to the workspace. Wins over `site_files_dir` for the same path. At most 64 files of 1 MiB. |
| `git_server.enabled` | boolean | `false` | No | Install and start `dante-ncpdk-git.service`. Needs a `git://` `dsx_repo`. |
| `git_server.address` | string | `deploy-local-identity`'s address | No | IPv4 address on the target that the cluster reaches. |
| `git_server.port` | integer | `9418` | No | `git daemon` port. |
| `git_server.base_dir` | string | the folder that holds `site_repo_dir` | No | Exported folder; `site_repo_dir` must be directly in it. |
| `preflight` | boolean | `true` | No | After the render, check that the registries serve each image's manifest and each chart's metadata with the credentials; stop and list each one that they do not. See [Pull preflight](#pull-preflight). |

## Secret store CA

`deploy-local-identity`'s OpenBao serves TLS only, with a certificate from its
lab CA. The task sets each of these overrides unless the configuration
already sets it:

| Client | Override | Value |
| --- | --- | --- |
| Vault Secrets Operator | `vaultSecretsOperator.defaultVaultConnection.caCertSecret` | `dante-secret-store-ca`, a Secret with the CA as `ca.crt` |
| SPIRE server (dsx-identity) | `dsxIdentity.spire.spire-server.upstreamAuthority.vault.caCert` | `{type: Secret, name: dante-secret-store-ca}` |
| Event bus certificate issuer | `eventBusResources.vault.caBundle` | The CA PEM, base64-encoded |

The result's `secret_store_ca` lists the namespaces that need the Secret:
`spec.apps.<app>.namespace` of each client that names it, or the SBOM's
default (`vault-secrets-operator-system`, `dsx-identity`).
[deploy-ncpdk](deploy-ncpdk.md) writes the Secret there during `prepare` and
`apply`, before Argo CD syncs the clients.

cert-manager's Vault agent also reads `spec.vault.address`, but only with the
SBOM feature gate `featureGates.certManagerNVaultPki`, which is off by default
and in the example workspace. The task does not change it.

## Pull preflight

The task reads the render with the reader that `deploy-local-identity` uses
for its seed plan: the cluster's Applications,
`helm template` of the charts in the site repository, and the plain manifest
folders. It lists every container image of these manifests, and every chart
that an Application fetches from a Helm repository or an OCI registry. A
source in the site repository that it cannot read, such as a Kustomize folder,
stops the task, because its images would be missing from the list.

On the target, the task then checks each one: an image's manifest with
`docker manifest inspect`, which downloads no layers, and a chart with
`helm show chart`, which fetches the chart. The check finds a missing image
or chart, a wrong reference and missing access. It does not prove that every
image layer can be downloaded. It reaches NGC (`nvcr.io`, `helm.ngc.nvidia.com`) with
the workflow's NGC API key (`ngc.api_key`) and other registries anonymously,
as the cluster does. The key goes to `docker` and `helm` through a private
temporary folder and stdin. When an image or chart cannot be pulled, the task
stops and lists each one in the error and in `preflight.failed`. When `helm`
cannot log in to NGC with the key, the task stops before any check.

The images that a fetched chart deploys are not in the render, so the check
covers the chart itself, not its images. A chart in a private repository
other than NGC fails the check, which has only the NGC key; Argo CD gets
that repository's credentials later, from `deploy-ncpdk`'s
`argocd_repositories`. Set `preflight: false` for such a render.

## Results

| Field | Description |
| --- | --- |
| `site_repo_dir`, `spec_path`, `output_dir` | The repository, the specification and the render. |
| `commit`, `changed` | The repository's commit after the run, and whether the render changed it. |
| `apps` | Applications in the render's `apps.json`. |
| `warnings` | Charts the materializer could not render; Argo CD cannot sync them. |
| `site_files` | Site files written. |
| `git_server`, `git_url` | The git daemon unit and the URL it serves the repository at, when `git_server` is enabled. |
| `preflight` | The pull check: `images`, `charts`, `failed` and `validation` (`pullable`, `failed` or `dry-run`). |
| `secret_store_ca` | With `deploy-local-identity`'s secret store: `secret`, `namespaces` and `pem`, the CA Secret that `deploy-ncpdk` writes. |
| `validation` | `rendered`, or `dry-run`. |

## Example

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

tasks:
  render-ncpdk-site:
    cluster_name: site1
    cluster_role: common-services
    # Without these two, the render takes them from install-ncpdk-tools and deploy-local-identity.
    materializer_image: registry.example.com/dsx/materializer:<release>@sha256:<digest>
    vault_address: https://192.0.2.10:8200
    site_bootstrap:
      enabled: false
    dsx_repo: https://git.example.com/site.git
    image_repo: registry.example.com/dsx/images
    helm_repo: https://charts.example.com/dsx/
    oci_repo: oci://registry.example.com/dsx/charts
    apps:
      dsxSbomLegacy:
        enabled: false

workflows:
  render-ncpdk-site:
    - render-ncpdk-site
```

The `docs/examples/dsx/dsx-os-sim-ncpdk` workspace runs the task after
`install-ncpdk-tools` and `deploy-local-identity`.

## Dry run

With `global.exec_mode: dry-run` the task validates the configuration and the
generated specification and reports the planned paths with `validation:
dry-run`. It does not connect to the target or pull the image.
