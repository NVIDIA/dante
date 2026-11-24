<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# destroy-ncpdk-site

## Overview

Removes what [render-ncpdk-site](render-ncpdk-site.md) and
[deploy-ncpdk](deploy-ncpdk.md) added around deployctl for one site. Remove
deployctl's own components first with `deploy-ncpdk` `action: delete`.

The task removes, in this order, and only what DANTE owns:

1. The site's secrets in all namespaces, found by the labels
   `app.kubernetes.io/managed-by=dante` and `dante.nvidia.com/ncpdk-site=<site>`:
   the Argo CD repository secrets and the secret store's CA Secret. The
   namespaces stay.
2. The objects of the prerequisite manifests listed in
   `prerequisite_manifests`, in reverse order.
3. The `dante-ncpdk-git.service` unit, only when its file carries DANTE's
   marker comment. A unit that DANTE did not write stops the task.
4. With `purge: true`, `site_config_dir` (inventory, Ansible Vault password,
   identity documents, summaries) and `site_repo_dir`.

Each removal is checked. When one fails, the task exits with an error and
keeps everything after it in place, so a rerun can finish the job. Objects
that are already gone are not an error: a rerun on a clean host changes
nothing.

## Requirements

- The workspace SSH connection, with passwordless `sudo` on the target.
- With `cluster_objects: true`, `kubectl` on the target and a cluster that
  answers through `kubeconfig_path`. When the cluster is already gone, set
  `cluster_objects: false`; an unreachable cluster otherwise stops the task
  before any removal. `provision-nvke-csc` with `report_only` earlier in the
  workflow tells the task when the cluster is gone.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip the teardown. |
| `site` | string | — | Yes | Site name, as in `deploy-ncpdk`. |
| `site_config_dir` | string | `/var/lib/dante/ncpdk/site-config` | No | Site configuration directory that `purge` removes. |
| `site_repo_dir` | string | `/var/lib/dante/ncpdk/site` | No | Site Git repository that `purge` removes. |
| `cluster_objects` | boolean | `true` | No | Remove the repository secrets and prerequisite manifests from the cluster. Skipped, with a notice, when `kubeconfig_path` is unset and `provision-nvke-csc` (`report_only`) reports the cluster absent. |
| `kubeconfig_path` | string | `provision-nvke-csc`'s kubeconfig | With `cluster_objects` | Absolute kubeconfig path on the target. |
| `prerequisite_manifests` | list | — | No | The manifests `deploy-ncpdk` applied (`path`, `name`); their objects are deleted. Needs `cluster_objects: true`. |
| `purge` | boolean | `false` | No | Also remove `site_config_dir` and `site_repo_dir`. |

## Results

| Field | Description |
| --- | --- |
| `removed` | What the task removed, or would remove in dry-run. |
| `validation` | `removed`, or `dry-run`. |

## Example

```yaml
tasks:
  deploy-ncpdk:
    action: delete
    site: site1
    selector: argocdApps...
    force_bulk: true
    confirm_site: site1
    vault_password_file: /var/lib/dante/ncpdk/site-config/.vault-password
    connectivity:
      identity_path: /var/lib/dante/ncpdk/site-config/identities/site1.json
  destroy-ncpdk-site:
    site: site1
    prerequisite_manifests:
      - path: manifests/dnsendpoint-stub-crd.yaml
      - path: manifests/site-issuer-policy.yaml
    purge: true

workflows:
  teardown:
    - provision-nvke-csc
    - deploy-ncpdk
    - destroy-ncpdk-site
```

## Dry run

With `global.exec_mode: dry-run` the task validates the configuration and
lists what it would remove with `validation: dry-run`. It does not connect to
the target.
