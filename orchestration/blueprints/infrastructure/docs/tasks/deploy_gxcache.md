# Deploy GxCache

## Overview

Deploys the `nvcf-byoc/gxcache` Helm chart into an existing Kubernetes cluster (BYOC flow). Intended for the `byoc-validation` workspace and the `nvcf-byoc` environment.

### Add to your workspace

Update your `workspaces/byoc-validation/dante.yaml`:

```yaml
tasks:
  deploy-gxcache:
    # optional overrides (see Config below)
    version: ""          # pin a chart version
    values: {}            # chart values overrides
    storage_class:
      enabled: true
      name: gp2
    registry_secret:
      enabled: true
      name: nvcr-creds
      server: nvcr.io
    check_ebs_csi_driver: true
    ebs_csi_rollout_timeout_seconds: 600

workflows:
  setup:
    - name: deploy-ovonsm
    - name: deploy-gxcache
  clear:
    - name: destroy-ovonsm
    - name: destroy-gxcache
```

### What it does

- Ensures namespace exists (default `gxcache`).
- Optionally creates a `gp2` AWS EBS `StorageClass`.
- Creates a docker-registry secret for `nvcr.io` (default name `nvcr-creds`).
- Optionally checks EBS CSI driver presence and waits for readiness.
- Adds/authenticates the NGC BYOC Helm repo.
- Installs/updates the `gxcache` Helm release and waits for readiness.

### Config (tasks.deploy-gxcache)

- **name**: Helm release name. Default: `gxcache`
- **namespace**: Target namespace. Default: `gxcache`
- **chart**: Chart ref. Default: `nvcf-byoc/gxcache`
- **version**: Chart version. Default: empty (latest available)
- **values**: Map of Helm values to merge (overrides defaults below)
- **storage_class.enabled**: Create a `StorageClass`. Default: `false`
- **storage_class.name**: Name for the `StorageClass`. Default: `gp2`
- **registry_secret.enabled**: Create `docker-registry` secret. Default: `true`
- **registry_secret.name**: Secret name. Default: `nvcr-creds`
- **registry_secret.server**: Registry server. Default: `nvcr.io`
- **check_ebs_csi_driver**: Verify/wait for EBS CSI driver. Default: `true`
- **ebs_csi_rollout_timeout_seconds**: Wait timeout. Default: `600`
- **skip**: Skip the task. Default: `false`

### Built-in default Helm values

The task supplies sensible defaults you can override via `values`:

```yaml
webhook:
  nodeSelector:
    node-type: compute
  deployment:
    secret: nvcr-creds
  client:
    config:
      tls:
        enabled: false
  metrics:
    enabled: false

service:
  nodeSelector:
    node-type: compute
  deployment:
    imageSecret: nvcr-creds
  vault:
    enabled: false
  kns:
    enabled: true
    keyset:
      endpoint: https://notary-service.nvcf.nvidia.com
      api: /.well-known/jwks.json
  persistence:
    enabled: true
    storageClass: gp2
    accessMode: ReadWriteOnce
    size: 20Gi
  metrics:
    enabled: false
```

Notes:
- `storageClass` defaults to the configured `storage_class.name` (gp2).
- The registry secret defaults to `nvcr-creds` and uses `ngc.api_key` + username `'$oauthtoken'`.
- If EBS CSI is not enabled/ready, set `check_ebs_csi_driver: false` or increase the timeout.


