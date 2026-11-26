<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# pull-dsx-images

Pull explicitly selected containers on the local DANTE runner. Missing manifests,
registry failures, and platform mismatches fail the task. It never builds images.
Optionally copy them to a staging registry or extract build inputs without
starting a container.

| Parameter | Default | Description |
| --- | --- | --- |
| `working_directory` | unset | Dedicated absolute directory for extracted inputs. |
| `image_registry` | global registry | Source registry authentication settings. |
| `destination_tls` | `true` | Verify staging registry TLS; use false for a local HTTP registry. |
| `images` | required | Explicit container selections. |
| `images[].name` | required | Unique identifier; also the extraction subdirectory. |
| `images[].source` | required | Published image tag or digest reference. |
| `images[].destination` | unset | Optional staging-registry tag. |
| `images[].platform` | `linux/arm64` | Required platform; also supports `linux/amd64`. |
| `images[].extract_path` | unset | Absolute directory within the image, copied to `working_directory/name`. |

```yaml
global:
  block_on_exit: always
  visualizer: {enabled: true, host: 127.0.0.1, port: 8888}
tasks:
  pull-dsx-images:
    working_directory: /var/tmp/dante-image-inputs
    destination_tls: false
    images:
      - name: scout
        source: nvcr.io/0494871591892252/devtech-core/build-artifacts:b2a72e643609a8c188d06fb31ee2781c638d6bf8
        destination: 127.0.0.1:5000/nico/build-artifacts:b2a72e643609a8c188d06fb31ee2781c638d6bf8
        platform: linux/arm64
        extract_path: /release
workflows:
  pull-inputs: [pull-dsx-images]
```

The runner needs Docker, Skopeo, access to the source registry, and an existing
staging registry when destinations are selected. Dry-run records the plan
without registry access, extraction, or image writes. Results contain references,
extraction directories, and `complete`.
