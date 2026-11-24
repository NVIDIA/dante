<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# deploy-ncpdk

## Overview

Runs one action of the NVIDIA Control Plane Deployment Kit's (NCPDK's) OSS
common-services blueprint on the workflow's SSH target, as NCPDK's "Bring up a
site" page describes. The blueprint starts from a running Kubernetes cluster and
runs `bootstrapSecrets → argocd → argocdApps → siteHealth → machineIngest`.

The task writes the cluster specification to
`<site_config_dir>/configs/<site>/cluster-spec.yaml`, with
`spec.dsxCollectionSource` and `spec.blueprint` taken from the NCPDK checkout
that [install-ncpdk-tools](install-ncpdk-tools.md) installed, so no NGC access
is needed. It then runs from the collection's folder with its environment
active.

| Action | What runs |
| --- | --- |
| `validate` | `deployctl validate --quiet`. |
| `preview` | `validate`, then `deployctl apply --preview`. Changes nothing. The default. |
| `prepare` | Generates the inventory (with `inventory.generate`), writes the Argo CD repository secrets and applies the prerequisite manifests whose CRDs exist. Does not run deployctl. |
| `apply` | `validate`, the `prepare` steps, then `deployctl apply --yes`, writing the JSON summary. Prerequisite manifests with `after_crd` are applied while deployctl runs, once their CRD exists. |
| `check` | `deployctl check`, writing the JSON summary. |
| `delete` | `deployctl delete <selector> -y`. Needs `confirm_site` equal to `site`, and `force_bulk` for a selector that names several components. |
| `enroll` | Computes the SHA-256 fingerprint of `ca_file`'s PEM text, runs the collection's `nvidia.dsx.enroll_cluster_identity` playbook, checks the document's site and fingerprint, and moves it to `connectivity.identity_path` with mode `0600`. |

Every blueprint component checks the cluster identity document before it
changes the cluster, so run `enroll` once per cluster before `apply`.

## Requirements

- The workspace SSH connection, and an earlier `install-ncpdk-tools` result or
  `collections_dir` and `deployctl`.
- The site inventory (`inventory/group_vars/<dsx_env>/vars.yml` and
  `inventory/group_vars/<site>/`) and an Ansible Vault password file on the
  target, for every action except `validate` and `preview`. Provide them, or
  set `inventory.generate: true` and the task writes them (see "Generated
  inventory"). Secrets in the inventory stay sealed with `ansible-vault`.
- `kubectl` on the target when `argocd_repositories` or
  `prerequisite_manifests` are set.
- A kubeconfig for the running cluster at `connectivity.kubeconfig_path`, and
  for `enroll` a trusted copy of the cluster's root CA that does not come
  through the Kubernetes API.
- The site's render on the revision Argo CD reads, before `apply` reaches
  `argocdApps` (see [render-ncpdk-site](render-ncpdk-site.md)).

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip the run. |
| `action` | string | `preview` | No | `validate`, `preview`, `prepare`, `apply`, `check`, `delete` or `enroll`. |
| `site_config_dir` | string | `/var/lib/dante/ncpdk/site-config` | No | Site configuration directory on the target. |
| `inventory_root` | string | `<site_config_dir>/inventory` | No | Site inventory folder on the target. |
| `vault_password_file` | string | — | All but `validate`, `preview` | Ansible Vault password file on the target. |
| `site` | string | — | Yes | Site name; equals the materialize specification's cluster name. |
| `dsx_env` | string | — | No | Inventory environment folder. |
| `argocd_url` | string | — | `apply` | HTTPS URL of the Argo CD user interface. |
| `carbide_url` | string | — | No | NICo API URL, used when `machineIngest` runs. |
| `connectivity.mode` | string | `direct` | No | `direct` or `proxy`. |
| `connectivity.kubeconfig_path` | string | — | Yes | Absolute kubeconfig path on the target. Defaults to `provision-nvke-csc`'s `kubeconfig_path` when that task ran in the workflow. |
| `connectivity.identity_path` | string | — | Yes | Absolute path of the cluster identity document; a different file from the kubeconfig. |
| `connectivity.target_kubeconfig_context` | string | — | No | Context when the kubeconfig holds several clusters. |
| `connectivity.ssh_jump_host` | string | — | `proxy` | SSH alias from the target user's `~/.ssh/config`. |
| `connectivity.kube_apiserver_local_port` | integer | `8443` | No | Local port of deployctl's forward in `proxy` mode. |
| `components` | map | `{}` | No | `spec.components`: each component's `enabled` and `parameters`. |
| `selector` | string | — | `delete` | Component selector, such as `argocdApps` or `argocdApps...`. |
| `force_bulk` | boolean | `false` | No | Allow `delete` to remove several components. |
| `confirm_site` | string | — | `delete` | Must equal `site`. |
| `ca_file` | string | `provision-nvke-csc`'s `ca_path`, else `/etc/kubernetes/pki/ca.crt` | No | Trusted copy of the cluster's root CA on the target, for `enroll`. |
| `collections_dir` | string | `install-ncpdk-tools`' result | No | The `dsx-ansible-collections` folder. |
| `deployctl` | string | `install-ncpdk-tools`' result | No | The deployctl binary. |
| `inventory.generate` | boolean | `false` | No | Write the inventory on every run. Needs `dsx_env` and `vault_password_file`. |
| `inventory.values` | map | lab defaults | No | Plain values for `group_vars/<dsx_env>/vars.yml`, over the defaults below. `nvcr_auth_token` and `argocd_oidc_client_secret` are generated and cannot be set here. |
| `argocd_repositories` | list | — | No | Argo CD repository secrets in the `argocd` namespace, written by `prepare` and `apply`. Each entry: `name`, `url`, `type` (`helm` default, or `git`), `enable_oci` (`false`), `secret_name` (`dante-repo-<name>`), `username`, and `password` or `password_env` (the name of an environment variable in DANTE's environment; preferred). |
| `prerequisite_manifests` | list | — | No | Local manifest files, relative to the workspace, applied by `prepare` and `apply`. Each entry: `path`, `name` (the file name), and `after_crd`, a CRD that an application installs; such a manifest is applied during `apply` once the CRD exists. Each apply is retried for 10 minutes, for admission webhooks that answer after their CRD. |
| `crd_timeout_seconds` | integer | `1800` | No | How long `apply` waits for an `after_crd`; the action fails when a manifest was not applied. |

When `render-ncpdk-site`'s result has `secret_store_ca`, `prepare` and `apply`
also apply a prerequisite manifest named `dante-secret-store-ca`: each listed
namespace, and in it the Secret `dante-secret-store-ca` with the secret
store's CA as `ca.crt`. The Secret carries the site's DANTE labels, so
[destroy-ncpdk-site](destroy-ncpdk-site.md) deletes it. See
[Secret store CA](render-ncpdk-site.md#secret-store-ca).

## Generated inventory

With `inventory.generate: true`, every action that needs the inventory first
writes:

- `hosts.yml` and `group_vars/all/*.yml`, copied from the collection's
  `inventory/`.
- `group_vars/<dsx_env>/vars.yml`: `inventory.values` over the lab defaults
  (`argocd_sso_enabled: false`, `argocd_admin_enabled: true`,
  `argocd_oidc_client_id` and `argocd_oidc_tenant_id: unused`,
  `argocd_rbac_admin_group_ids: []`, `argocd_redis_ha_enabled: false`,
  `argocd_apps_revision: main`, `argocd_apps_repo_creds: []`, and empty NICo
  token-service and data-hall credentials), plus two values sealed with
  `ansible-vault`: `nvcr_auth_token`, from the workflow's NGC API key
  (`ngc.api_key`, or `NGC_CLI_API_KEY`), and `argocd_oidc_client_secret`, a
  random value kept in `<vault_password_file folder>/.argocd-oidc-client-secret`
  so reruns do not change it. Set `argocd_apps_repo_url` to the URL Argo CD
  reads the render from.
- `group_vars/<site>/main.yml` with `connectivity_mode`.
- `vault_password_file`, mode `0600`, when it does not exist.

The NGC key and repository passwords reach the target over the SSH session's
standard input. They are not written to logs, command lines or results.

## Teardown

Remove deployctl's components with `action: delete` (for example
`selector: argocdApps...`, `force_bulk: true`, `confirm_site: <site>`). A
delete that selects `argocdApps` then waits up to 10 minutes until no Argo CD
Application is left in the `argocd` namespace, and fails with the names of
those left. The collection's role returns once the root Application is gone,
while the children's cascade still runs; deleting `argocd` before it ends
removes the controller that finalizes them, and the namespace stays
terminating. To tear a cluster down without each Application's cascade, set
`components.argocdApps.parameters.forceUninstall: true` on that delete.
When `connectivity.kubeconfig_path` is unset and `provision-nvke-csc`
(`report_only`) reports the cluster absent, `delete` does nothing and reports
`validation: cluster-absent`, so a teardown workflow can run again. Then
run [destroy-ncpdk-site](destroy-ncpdk-site.md) for the repository secrets,
prerequisite manifests, git server and, with `purge`, the inventory.

## Results

| Field | Description |
| --- | --- |
| `action`, `site`, `selector` | What ran. |
| `spec_path` | The generated cluster specification. |
| `summary_file` | deployctl's JSON summary for `apply`, `check` and `delete`. |
| `succeeded`, `not_validated` | From that summary: the components that succeeded, and every other component with deployctl's reason (for example `siteHealth: Disabled in Cluster`). A skipped component was not checked. |
| `identity_path`, `ca_sha256` | The enrolled identity document and the fingerprint it records. |
| `validation` | `validated`, `previewed`, `prepared`, `enrolled`, `apply-succeeded`, `check-succeeded`, `delete-succeeded`, or `dry-run`. |

## Example

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

tasks:
  deploy-ncpdk:
    action: apply
    site: site1
    dsx_env: lab
    argocd_url: https://argocd.site1.example.com
    vault_password_file: /var/lib/dante/ncpdk/site-config/.vault-password
    connectivity:
      kubeconfig_path: /home/ubuntu/.kube/site1.config
      identity_path: /home/ubuntu/.config/dsx/cluster-identities/site1.json
    inventory:
      generate: true
      values:
        argocd_apps_repo_url: git://192.0.2.1/site
    argocd_repositories:
      - name: mirror-charts
        url: registry.example.com/mirror/charts
        enable_oci: true
        username: reader
        password_env: MIRROR_REGISTRY_TOKEN
    prerequisite_manifests:
      - path: manifests/dnsendpoint-stub-crd.yaml
      - path: manifests/site-issuer-policy.yaml
        after_crd: certificaterequestpolicies.policy.cert-manager.io
    components:
      bootstrapSecrets:
        parameters:
          teleportTokenEnabled: false
      siteHealth:
        enabled: false
      machineIngest:
        enabled: false

workflows:
  deploy-ncpdk:
    - install-ncpdk-tools
    - deploy-ncpdk
```

## Dry run

With `global.exec_mode: dry-run` the task validates the configuration and the
generated cluster specification and reports the planned result with
`validation: dry-run`. It does not connect to the target or run deployctl.
