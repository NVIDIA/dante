<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# RMS tests on MicroK8s

Use [dante-deploy-rms-microk8s.yaml](dante-deploy-rms-microk8s.yaml) as the
workspace `dante.yaml`. The `test-rms` workflow builds and deploys the pinned
RMS release on the MicroK8s host. `deploy-rms-tests` builds the device and
test-runner images on the DANTE host and publishes them to the MicroK8s
registry. `validate-rms` runs the
grouped procedure in one fresh Kubernetes Job, and removes the Job and its
ConfigMap. The 17 reporting groups contain 111 executable test steps.

## Requirements

| Input | Requirement |
| --- | --- |
| `ssh.ip_address`, `ssh.user` | SSH access to a host with MicroK8s, Docker, and a working local registry at `localhost:32000`. The user must run `docker` and `microk8s` without sudo. |
| `tasks.deploy-rms.source_path` | Clean checkout path on the MicroK8s host. DANTE clones the configured RMS repository when this path does not exist. |
| `tasks.deploy-rms-tests.dante_source_path` | Absolute path to the DANTE Go module on the DANTE host. |
| `tasks.deploy-rms-tests.device_source_path` | Clean local checkout of the device-environment source at `device_revision`. DANTE builds this image with Docker BuildKit SSH forwarding. |
| `tasks.deploy-rms-tests.device_revision` | Exact source commit to build. |
| Docker SSH agent | `SSH_AUTH_SOCK` must be available to Docker if the device-environment source has private Git dependencies. |

Supply SSH authentication through a key or the `SSH_PASSWORD` process
environment. Do not put a password in `dante.yaml`.

## Run

```bash
cd /absolute/path/to/dante/src/dante
go build -o dante .
./dante execute --workspace /absolute/path/to/workspace \
  --config dante.yaml --workflow test-rms
```

Open the Visualizer at `http://127.0.0.1:8888` (or the port configured in
`dante.yaml`). The workflow config keeps the process running after cleanup so
the report remains available. Press Ctrl+C after reviewing the report.

The standalone `deploy` workflow deploys RMS and publishes the test images.
The `validate` workflow uses the pinned image digests from `deploy-rms` and
`deploy-rms-tests` tasks in the same run, then
starts the device environment, two fresh RMS processes, and the runner in one
Kubernetes Pod. The test Pod has its own network namespace; the standalone RMS
Deployment stays available. The `test-rms` workflow removes the test Job and
test ConfigMap but leaves the standalone RMS Deployment running. The `destroy`
workflow removes the test resources, then the RMS Deployment, Service, and
ConfigMap. It retains the namespace, source checkout, and registry images.

For one retryable group, set `tasks.validate-rms.test_group` to a group ID and
run `test-rms`. The selected group runs in a fresh Job with its own setup steps.
The complete procedure leaves `test_group` empty.

Test logs and diagnostics are retained under `tasks.validate-rms.output_dir`.
Each `validate-rms` task retry replaces the previous Kubernetes Job and reuses
the published images. It does not rebuild or push images.
