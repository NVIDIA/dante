# Deploy UCC Task

## Overview

The `deploy-ucc` task deploys the NVIDIA Omniverse USD Content Cache (UCC) Helm chart into an existing Kubernetes cluster. It can optionally create a StorageClass, ensure the AWS EBS CSI driver is ready, and configure image pull credentials from NGC.

## Configuration

Define under `tasks.deploy-ucc` in your `dante.yaml`:

```yaml
tasks:
  deploy-ucc:
    skip: false                  # Optional: skip this task
    name: "ucc"                  # Helm release name
    namespace: "ucc"             # Target namespace
    chart: "omniverse/usd-content-cache"  # Full chart ref
    version: ""                  # Optional chart version
    values: {}                   # Optional values overrides

    storage_class:               # Optional: create StorageClass before install
      enabled: true
      name: "gp3"

    registry_secret:             # Create/push docker-registry secret for nvcr.io
      enabled: true
      name: "nvcr-creds"
      server: "nvcr.io"

    check_ebs_csi_driver: true   # Ensure EBS CSI driver is present and ready
    ebs_csi_rollout_timeout_seconds: 600
```

### Parameters

- **skip**: When true, the task is not executed.
- **name**: Helm release name. Defaults to `ucc`.
- **namespace**: Kubernetes namespace to deploy into. Defaults to `ucc`.
- **chart**: Chart reference. Defaults to `omniverse/usd-content-cache`.
- **version**: Optional chart version to pin.
- **values**: Additional Helm values; merged over the task's defaults.
- **storage_class.enabled**: Create a StorageClass prior to install.
- **storage_class.name**: StorageClass name. Defaults to `gp3`.
- **registry_secret.enabled**: Create an NGC docker-registry secret and pass to chart.
- **registry_secret.name**: Secret name. Defaults to `nvcr-creds`.
- **registry_secret.server**: Registry server. Defaults to `nvcr.io`.
- **check_ebs_csi_driver**: If true, verifies EBS CSI controller/daemonset readiness.
- **ebs_csi_rollout_timeout_seconds**: Max seconds to wait for driver rollout.

### Prerequisites

- A valid kubeconfig is available from prior tasks (e.g., `deploy-k8s` or `get-kube-config`).
- NGC API key configured under clients to authenticate Helm repo and registry secret.

### Notes

- The task ensures the `omniverse` Helm repo is added and authenticated with NGC.
- By default, the task passes image pull secret and basic defaults for node selectors and persistence. You can override any values via `values`.

