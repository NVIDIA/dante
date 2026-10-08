<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# pull-dsx-artifacts

Copy published OCI containers, Helm charts, or VM artifacts into a staging
registry using ORAS. Sources must be pinned by digest. The task verifies the
copied manifest digest and rejects a destination tag containing different
content. Authentication and transport failures stop the workflow; they never
trigger builds or get treated as missing artifacts.

| Parameter | Default | Description |
| --- | --- | --- |
| `artifacts` | required | Nonempty list of source and destination pairs. |
| `artifacts[].source` | required | OCI reference ending in `@sha256:<digest>`. Source transport always uses HTTPS. |
| `artifacts[].destination` | required | Unique tagged destination reference. |
| `destination_tls` | `true` | Set false to explicitly use an HTTP lab registry. |
| `image_registry` | global registry | Standard shared registry authentication configuration. |

```yaml
global:
  block_on_exit: always
  visualizer: {enabled: true, host: 127.0.0.1, port: 8888}
  image_registry:
    repository: nvcr.io/0494871591892252/devtech-core
tasks:
  pull-dsx-artifacts:
    destination_tls: false
    artifacts:
      - source: nvcr.io/0494871591892252/devtech-core/build-artifacts@sha256:4e21ac8d0f57f82a1396dde6b71ebf1ae6a566bc81a07ea0ee8116a280d8f4dd
        destination: 127.0.0.1:5000/nico/build-artifacts:v1
workflows:
  stage-artifacts: [pull-dsx-artifacts]
```

With ORAS installed and registry authentication configured, save this as
`/var/tmp/dante-stage/dante.yaml` and run:

```bash
dante execute --workspace /var/tmp/dante-stage --workflow stage-artifacts
```

Results contain destination references and a completion flag. Dry-run validates
and records the copy plan without authenticating or contacting registries.
