# Create Kube Users Task

## Overview

The `create-kube-users` task configures **Kubernetes RBAC only** access for dev clusters by creating one ServiceAccount per configured user and binding RBAC roles to that ServiceAccount.

When kubeconfig export is enabled, the task generates a ServiceAccount token at runtime and embeds that token directly into each exported kubeconfig.

This task does **not** use EKS access entries and does **not** modify the `aws-auth` ConfigMap.

## Configuration

```yaml
tasks:
  create-kube-users:
    skip: false
    workspace: "kube_user_configs"
    default_namespace: "default"
    service_account_namespace: "default"
    export_kubeconfigs: true
    use_legacy_token: true
    token_duration: "168h"
    users:
      - name: "cluster-admin-alice"
        access: "admin"
        scope: "cluster"
      - name: "team-readonly-bob"
        access: "read_only"
        scope: "namespace"
        namespaces: ["tools", "observability"]
        service_account_namespace: "identity"
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | If true, skip this task |
| `workspace` | string | `"kube_user_configs"` | No | Output directory for generated kubeconfig files (`path:"true"` resolution) |
| `default_namespace` | string | `"default"` | No | Fallback namespace for namespace-scoped users without explicit namespaces |
| `service_account_namespace` | string | `"default"` | No | Default namespace where generated ServiceAccounts are created |
| `export_kubeconfigs` | boolean | `true` | No | Export a kubeconfig for each user entry with an embedded bearer token |
| `use_legacy_token` | boolean | `false` | No | If true, create legacy Secret-backed ServiceAccount tokens (long-lived) instead of TokenRequest tokens |
| `token_duration` | duration | `"168h"` | No | Duration requested when creating ServiceAccount tokens for kubeconfig export |
| `users` | list | - | Yes | User entries to map to ServiceAccounts, RBAC, and optional kubeconfig export |

### `users[]` Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `name` | string | - | Yes | Required immutable ID used for idempotent ServiceAccount/RBAC naming and kubeconfig filename (`<name>_kubeconfig.yaml`) |
| `access` | string | `"read_only"` | No | Access profile: `admin`, `read_only`, `edit` |
| `scope` | string | `"cluster"` | No | Scope for binding creation: `cluster` or `namespace` |
| `namespaces` | list | `[]` | No | Namespaces for namespace-scoped bindings |
| `service_account_namespace` | string | task default | No | ServiceAccount namespace override for this user |

## Access Mapping

- `admin` -> `cluster-admin`
- `read_only` -> `view`
- `edit` -> `edit`

Cluster scope creates `ClusterRoleBinding`.

Namespace scope creates one `RoleBinding` per namespace.

## Token Behavior

- Generated kubeconfigs include `users[].user.token`.
- By default, tokens are created at generation time by running `kubectl create token`.
- If `use_legacy_token: true`, tokens are read from a `kubernetes.io/service-account-token` Secret bound to the ServiceAccount.
- Exported kubeconfigs are directly handoff-ready without requiring recipient-side `kubectl` exec plugins.
- Re-export is required when tokens expire.

## Examples

### Cluster-Wide Admin User

```yaml
tasks:
  create-kube-users:
    users:
      - name: "alice-admin"
        access: "admin"
        scope: "cluster"
```

### Namespace Read-Only Users

```yaml
tasks:
  create-kube-users:
    default_namespace: "default"
    users:
      - name: "bob-readonly"
        access: "read_only"
        scope: "namespace"
        namespaces: ["tools", "monitoring"]
```

### Export Disabled

```yaml
tasks:
  create-kube-users:
    export_kubeconfigs: false
    users:
      - name: "devs-edit"
        access: "edit"
        scope: "namespace"
        namespaces: ["apps"]
```

## Output

The task returns:

- `kubeconfig_output_dir`: output directory for generated files (from `workspace`).
- `users[]` entries containing:
  - `service_account_name`
  - `service_account_namespace`
  - `binding_names`
  - `kubeconfig_path` (when export is enabled, written as `<name>_kubeconfig.yaml`)

## Required Permissions

The executing identity must be allowed to:

- create/apply `v1` `ServiceAccount`
- create/apply `rbac.authorization.k8s.io/v1` `RoleBinding` and `ClusterRoleBinding`
- use `kubectl create token` against created ServiceAccounts during task execution (default mode)
- create/apply/get `v1` `Secret` of type `kubernetes.io/service-account-token` when `use_legacy_token: true`

## Related Tasks

- `get-kube-config`
- `deploy-k8s`
