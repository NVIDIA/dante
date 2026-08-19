# destroy-nico-machine-a-tron

Runs the upstream `helm-prereqs/cleanup-machine-a-tron.sh` contract against a
remote NICo cluster. It uninstalls Machine-a-Tron and, unless a corresponding
`keep_*` option is enabled, resets the NICo machine graph, removes simulator DPF
custom resources, reverts the NICo Core BMC proxy configuration, and deletes
Machine-a-Tron BMC credentials from Vault.

!!! danger

    This task is only safe for simulation-only clusters. Its default database
    cleanup truncates all NICo machine inventory, including inventory for real
    hardware. `confirm: true` is required.

Run this task before destroying NICo Core or its prerequisites because the
cleanup contract requires PostgreSQL, Vault, and the NICo API configuration to
remain available.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip the task. |
| `confirm` | boolean | `false` | Acknowledge that cleanup truncates all NICo machine inventory and is only safe for simulation-only clusters. |
| `source_path` | string | none | Remote NICo deployment source containing `helm-prereqs/cleanup-machine-a-tron.sh`. Uses the `configure-nico` result when omitted. |
| `namespace` | string | `nico-mat` | Kubernetes namespace containing Machine-a-Tron. |
| `delete_namespace` | boolean | `false` | Delete the namespace, including its pull secret and copied secrets. |
| `wait_timeout_seconds` | integer | `300` | Maximum time to wait for namespace deletion when `delete_namespace` is enabled. |
| `keep_database` | boolean | `false` | Preserve the NICo machine graph instead of truncating simulated inventory. |
| `keep_nico_core_config` | boolean | `false` | Preserve the Machine-a-Tron BMC proxy settings in NICo Core. |
| `keep_vault_credential` | boolean | `false` | Preserve Machine-a-Tron site, factory, and per-MAC BMC credentials in Vault. |
| `keep_dpf_custom_resources` | boolean | `false` | Preserve DPF custom resources created for simulated machines. |

The `keep_*` settings are intended for targeted diagnostics. Leave them at
their defaults for a clean Machine-a-Tron redeployment.

## Example

```yaml
tasks:
  destroy-nico-machine-a-tron:
    confirm: true
    source_path: /home/devtech1/nico/infra-controller-fork-dante-lab
    namespace: nico-mat
    delete_namespace: true

workflows:
  destroy-machine-a-tron:
    - destroy-nico-machine-a-tron
```
