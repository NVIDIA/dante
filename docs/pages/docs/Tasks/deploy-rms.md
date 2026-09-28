# Deploy RMS

`deploy-rms` installs a pinned nv-rms release on an SSH-accessible MicroK8s host.
The task clones or updates a clean checkout, builds the release container on that
host, pushes it to the MicroK8s registry, and deploys the image by digest. The
RMS pod uses host networking for direct access to the management network. The
task does not deploy a device environment or run RMS tests.

For the complete MicroK8s test workflow, including the device environment,
fresh RMS test processes, test runner, Visualizer, and cleanup, see
[RMS tests on MicroK8s](https://github.com/NVIDIA/dante/blob/dev/docs/examples/dsx/RMS_MICROK8S.md).

## Example

Copy [`dante-deploy-rms-microk8s.yaml`](https://github.com/NVIDIA/dante/blob/dev/docs/examples/dsx/dante-deploy-rms-microk8s.yaml)
to the workspace as `dante.yaml`. Set `ssh.ip_address`, `ssh.user`,
and `tasks.deploy-rms.source_path`. The example pins public nv-rms commit
`9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb`.
Use SSH key authentication or set `SSH_PASSWORD` in the DANTE process
environment. MicroK8s and Docker must be installed on the host, and the SSH
user must be able to run both without sudo.
The remote Git origin must contain the selected ref and permit the SSH user to
fetch it without an interactive prompt.

```bash
dante execute --workspace /absolute/path/to/workspace \
  --config dante.yaml --workflow deploy
```

The task enables the MicroK8s registry at `localhost:32000` if needed. RMS
uses in-memory persistence and listens on host port `8801`. The deployment
contains no database, proxy, or device simulator.

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip deployment. |
| `repository` | `https://github.com/dsx-ai-factory/nv-rms.git` | Git origin for the RMS checkout. |
| `revision` | Required | Git ref to fetch and check out detached. |
| `source_path` | Required | Absolute source path on the MicroK8s host. Existing checkouts must have the configured origin and no local changes. |
| `namespace` | `rms` | Kubernetes namespace. |
| `deployment_name` | `rms` | Deployment, ConfigMap, and Service name. |

The task result records the resolved Git commit and registry image digest.
