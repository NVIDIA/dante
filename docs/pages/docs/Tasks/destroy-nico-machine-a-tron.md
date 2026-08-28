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
remain available. The task fails if it cannot inspect these canonical
dependencies. A missing namespace does not prove that persistent or external
Machine-a-Tron state is clean. When DPF custom-resource cleanup is requested,
the task also stops before cleanup if it finds a real DPF operator in the
canonical DPF namespace.

The `namespace` parameter selects only the Machine-a-Tron namespace. Shared
cleanup uses the canonical NICo dependency namespaces: `nico-system` for NICo
Core, `postgres` for PostgreSQL, `vault` for Vault, and
`dpf-operator-system` for DPF. Do not use this task on an installation that
places these dependencies in other namespaces.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | :---: | --- |
| `skip` | boolean | `false` | No | Skip the task. |
| `confirm` | boolean | `false` | Yes | Acknowledge that cleanup truncates all NICo machine inventory and is only safe for simulation-only clusters. The task fails unless this value is `true`. |
| `source_path` | string | none | Yes for a standalone run | Remote NICo deployment source that contains `helm-prereqs/cleanup-machine-a-tron.sh`. The task uses the `configure-nico` result when this value is empty. |
| `namespace` | string | `nico-mat` | No | Kubernetes namespace that contains Machine-a-Tron. This parameter does not change the namespaces of shared NICo dependencies. |
| `force_cleanup_without_release` | boolean | `false` | No | Permit global cleanup when neither the Machine-a-Tron Helm release nor a DANTE cleanup retry marker exists. Use this second destructive acknowledgement only to recover an interrupted upstream setup. |
| `delete_namespace` | boolean | `false` | No | Delete the Machine-a-Tron namespace, including its pull secret and copied secrets. This option cannot be combined with a `keep_*` option. |
| `wait_timeout_seconds` | integer | `300` | No | Maximum time to wait for NICo Core readiness and for namespace deletion when `delete_namespace` is enabled. |
| `keep_database` | boolean | `false` | No | Preserve the NICo machine graph instead of truncating simulated inventory. |
| `keep_nico_core_config` | boolean | `false` | No | Preserve the Machine-a-Tron BMC proxy settings in NICo Core. |
| `keep_vault_credential` | boolean | `false` | No | Preserve Machine-a-Tron site, factory, and per-MAC BMC credentials in Vault. |
| `keep_dpf_custom_resources` | boolean | `false` | No | Preserve DPF custom resources created for simulated machines. |

The `keep_*` settings are intended for targeted diagnostics. Leave them at
their defaults for a clean Machine-a-Tron redeployment. The task rejects
`delete_namespace: true` when any `keep_*` setting is enabled. Keep the
namespace so the DANTE cleanup marker remains available for a later full
cleanup. When a `keep_*` setting is enabled, the Machine-a-Tron namespace must
already exist so the task can retain and verify this marker.

The Helm release authorizes the first cleanup. An actual cleanup that keeps the
Machine-a-Tron namespace also keeps a DANTE cleanup marker. This marker
authorizes a later run to finish cleanup or delete the namespace.

The task verifies that NICo Core runs the clean BMC proxy configuration. If an
authorized cleanup starts with clean configuration, DANTE starts a new
`nico-api` rollout and verifies the new deployment generation. Before DANTE
deletes the Machine-a-Tron namespace, it also verifies that the namespace has
the same Kubernetes UID that it had when cleanup started.

If the task finds no Helm release, no cleanup marker, and no force setting, it
only verifies the requested cleanup state. It does not start global cleanup.
The task fails if that state is not clean. It also refuses to use an existing
namespace that has no Machine-a-Tron release or cleanup marker. Set
`force_cleanup_without_release: true` only when an interrupted upstream setup
changed shared NICo state before it created the Helm release. This setting does
not replace `confirm: true`.

In standard mode, missing Kubernetes tooling or an unavailable Kubernetes API
is treated as an already-clean cluster-scoped Machine-a-Tron deployment. The
task does not run the upstream shared-state cleanup in that case. Inventory,
RBAC, Helm, and postcondition errors still fail when the cluster is reachable.

## Results

| Field | Type | Description |
| --- | --- | --- |
| `source_path` | string | Remote NICo deployment source used for cleanup. |
| `release` | string | Machine-a-Tron Helm release checked by the task. |
| `namespace` | string | Kubernetes namespace checked by the task. |
| `removed` | boolean | Whether the task verified the requested cleanup. |
| `namespace_removed` | boolean | Whether the task verified namespace deletion. |

In dry-run mode, these fields describe the planned outcome. DANTE does not
contact the cluster or verify that cleanup occurred.

## Standalone remote example

The following workspace is complete for this task. Replace the SSH host, SSH
user, SSH key, and remote paths with values for your simulation cluster. The
`k8s.kubeconfig_path` and task `source_path` are paths on the remote host. The
`ssh.ssh_key_path` is a path on the host that runs DANTE.

```yaml
global:
  environment: microk8s
  exec_mode: standard
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

k8s:
  kubeconfig_path: /home/username1/.kube/config

ssh:
  ip_address: spark.example.com
  user: username1
  ssh_key_path: /home/local-user/.ssh/id_ed25519

tasks:
  destroy-nico-machine-a-tron:
    run_when: always
    confirm: true
    source_path: /home/username1/nico/infra-controller-fork-dante-lab
    namespace: nico-mat
    delete_namespace: true
    wait_timeout_seconds: 300

workflows:
  destroy-machine-a-tron:
    - destroy-nico-machine-a-tron
```

Save the file as `dante.yaml` in a workspace directory. From the Dante
repository root, build DANTE and run the workflow:

```bash
just dante-build
./src/dante/dante execute \
  --workspace /path/to/workspace \
  --config dante.yaml \
  --workflow destroy-machine-a-tron
```

The Visualizer listens on all interfaces so a workflow container can publish
it. If you run DANTE in a container, add
`-p 127.0.0.1:8888:8888` to the Docker command. This setting publishes the
Visualizer only on host loopback.
