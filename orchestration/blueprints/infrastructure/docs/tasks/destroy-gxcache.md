# Destroy GxCache Task

## Overview

Removes the `gxcache` Helm release from the cluster and ensures PersistentVolumeClaims (PVCs) in the namespace are removed.

## What it does

- Uninstalls the Helm release (default: `helm uninstall -n gxcache gxcache`).
- Deletes all PVCs in the namespace (`kubectl delete pvc -n gxcache --ignore-not-found`).
- Polls the namespace until no PVCs remain, failing on timeout.

## Configuration (tasks.destroy-gxcache)

```yaml
tasks:
  destroy-gxcache:
    skip: false           # Optional: skip task
    name: gxcache         # Helm release name (defaults to gxcache)
    namespace: gxcache    # Namespace to target (defaults to gxcache)
```

## Usage

```yaml
workflows:
  clear:
    - name: destroy-gxcache
```
