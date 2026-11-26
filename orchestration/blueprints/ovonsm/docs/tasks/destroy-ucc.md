# Destroy UCC Task

## Overview

The `destroy-ucc` task uninstalls the Omniverse USD Content Cache (UCC) Helm release and ensures PersistentVolumeClaims (PVCs) in the namespace are removed.

## What it does

- Runs `helm uninstall` for the release (default: `helm uninstall -n ucc ucc`).
- Deletes all PVCs in the namespace (`kubectl delete pvc -n ucc --ignore-not-found`).
- Polls for PVC deletion in the namespace and errors if any remain by timeout.

## Configuration (tasks.destroy-ucc)

```yaml
tasks:
  destroy-ucc:
    skip: false          # Optional: skip task
    name: ucc            # Helm release name (defaults to ucc)
    namespace: ucc       # Target namespace (defaults to ucc)
```

## Usage

```yaml
workflows:
  clear:
    - name: destroy-ucc
```


