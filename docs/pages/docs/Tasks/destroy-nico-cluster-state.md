# destroy-nico-cluster-state

Deletes the complete NICo footprint from a Kubernetes cluster and verifies that
the targeted resources and persistent data are gone. The task removes NICo
application and prerequisite releases, dedicated namespaces, databases, Vault
state, persistent volumes and their exact local-path backing directories,
operators, CRDs, webhooks, RBAC, and storage classes.

The Kubernetes runtime and the existing cert-manager release are preserved.
Before deleting anything, the task records cert-manager object identities and
requires cert-manager to be ready. Its final checks require those identities to
be unchanged and fail when a targeted NICo resource remains.

!!! danger

    This task permanently deletes all NICo application data and credentials.
    `confirm: true` is required. It also removes the local-path provisioner when
    no non-NICo persistent volume uses it; if another workload uses that
    provisioner, the task refuses to start cleanup. Use it only on a dedicated
    NICo lab: its fixed namespace allowlist includes the NICo observability and
    DPF namespaces as well as the core application namespaces.

The task is self-contained and idempotent for a partially destroyed NICo
deployment. It deliberately does not invoke the broad upstream
`helm-prereqs/clean.sh`, which also removes cert-manager.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip the task. |
| `confirm` | boolean | `false` | Acknowledge permanent deletion of every targeted NICo resource and its persistent data. |
| `wait_timeout_seconds` | integer | `600` | Maximum time to wait for each bounded cleanup phase. |
| `sweep_image` | string | local-path helper image, then `busybox:1.36` | Optional container image used by the per-node exact host-path cleanup pods. |
| `local_path_directory` | string | auto-detected | Optional clean absolute path to the remote local-path provisioner root. |

## Example

```yaml
tasks:
  destroy-nico-cluster-state:
    run_when: always
    confirm: true
    wait_timeout_seconds: 600

workflows:
  destroy-nico-cluster-state-only:
    - destroy-nico-cluster-state
```

For an orderly full teardown, run Machine-a-Tron and application-specific
destroy tasks first, then run this task immediately after `destroy-nico-core`.
The deep cleanup also sweeps those components when an earlier teardown was
interrupted.
