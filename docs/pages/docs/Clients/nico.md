# NICo Client

## Overview

The internal NICo client provides dry-run-aware operations used by the DSX NICo tasks. It validates a unified `infra-controller` checkout, runs the upstream common-prerequisite and machine-a-tron install and cleanup contracts, gates Core startup on a service-routed writable PostgreSQL primary, reproduces the ordered REST, Flow, and site-agent bootstrap boundaries, installs or upgrades independently packaged Helm releases, populates and removes deterministic demo data across the NICo domain databases, and returns structured component readiness and deployment-inventory results. Its lifecycle HTTP client also authenticates through Keycloak, exercises live NICo APIs, and records secret-free validation evidence. Machine-a-tron always runs through `helm-prereqs/setup-machine-a-tron.sh`; an optional task values path is forwarded to that installer as `VALUES_FILE` rather than deployed directly with Helm.

Task code does not invoke `helm`, `kubectl`, or NICo shell entrypoints directly. Standard execution uses DANTE's existing Helm, Kubernetes, and command clients; dry-run execution records actions without changing the cluster.

Lifecycle API requests validate their routes against the OpenAPI document and
Git revision loaded from the deployed NICo checkout, then use the private NICo
REST and Keycloak forwards. Client secrets and bearer tokens are held only for
the request lifetime and are never included in operation results, logs, or
archived reports.

## Configuration

The NICo client uses existing workflow configuration rather than adding a new top-level client block.

| Input | Source | Description |
|---|---|---|
| Kubeconfig | `k8s.kubeconfig_path` or earlier task result | Kubernetes cluster targeted by deploy and validation operations |
| NICo checkout | `configure-nico.source_path` or deploy task `source_path` | Unified NVIDIA `infra-controller` checkout containing `helm/` and `helm-prereqs/` |
| Values | Task `values_path` or `configure-nico` result | Site-specific Helm base values on the configured NICo SSH host. For `nico-add-machine-a-tron-instance`, an absolute path is forwarded to the upstream installer as `VALUES_FILE`; the installer still owns generated overlays and the full lifecycle. |

REST database credentials are read from the operator-generated `nico-rest-pg-creds` Secret and written only to a mode-0600 temporary Helm values file. They are not placed in command arguments or task results.

## Dry-run behavior

Set `global.exec_mode: dry-run`. Prerequisite, bootstrap, Helm, and Kubernetes operations are written to DANTE's action log without mutating external systems. Secret reads use deterministic redacted placeholders.

## Related tasks

- `configure-nico`
- `deploy-nico-prerequisites`
- `deploy-nico-core`
- `deploy-nico-rest`
- `deploy-nico-flow`
- `deploy-nico-site-agent`
- `nico-add-machine-a-tron-instance`
- `destroy-nico-machine-a-tron`
- `populate-mock-aifactory-data`
- `destroy-mock-aifactory-data`
- `validate-nico`
