<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Export NICo Kubeconfig Task

## Overview

`export-nico-kubeconfig` connects to the configured NICo host over SSH,
captures the MicroK8s administrator kubeconfig, and writes a Lens-compatible
copy under `reports/<run-id>/kubeconfig/` on the DANTE operator host.

The task does not stream kubeconfig content into DANTE logs. It validates the
current context and Kubernetes API server before atomically replacing the
destination with owner-only (`0600`) permissions. The output path always
resolves inside the current run's report directory.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip the kubeconfig export |
| `sudo_password` | string | SSH password | No | Sudo password used to run `microk8s config`; `NICO_SUDO_PASSWORD` may supply it |
| `output_path` | string | `kubeconfig/nico-microk8s-spark.yaml` | No | Destination relative to `reports/<run-id>/`; use the `kubeconfig/` folder |

## Example

```yaml
tasks:
  export-nico-kubeconfig:
    output_path: kubeconfig/nico-microk8s-spark.yaml

workflows:
  export-spark1-kubeconfig:
    - export-nico-kubeconfig
```

Run the export with:

```bash
export DANTE_GLOBAL_BLOCKONEXIT=never
./src/dante/dante execute \
  --workspace /path/to/nico-workspace \
  --workflow export-spark1-kubeconfig
```

Import the resulting
`reports/<run-id>/kubeconfig/nico-microk8s-spark.yaml` into Lens Desktop. The
kubeconfig contains administrator credentials and must not be committed or
emailed.

## Output

The result records the local output path, current context, and Kubernetes API
server. Credential material is written only to the protected kubeconfig file.
