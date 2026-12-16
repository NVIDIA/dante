# Run NICo workflows from the ARM64 host

For full-stack requests, use the host-neutral prompts in the
[DSX workflow guide](DSX_WORKSPACE.md), such as "Do a full DSX deploy workflow
on <remote-host>". The component-profile example below retains its existing
workflow names; colocated execution does not select a different DSX task list.

DANTE can run entirely from the ARM64 host, without a laptop or separate controller
machine. Keep the checkout, image build, workspace, SSH key, datasets, reports,
and runner on the ARM64 host. DANTE runs in Docker alongside NICo.
Host setup, source
checkout, image builds, MicroK8s, and Helm operations still use SSH; DANTE's
configuration, reports, embedded UI, and API clients run in the DANTE container.
This is not an SSH-free execution mode. No Docker socket mount or privileged
DANTE container is required for these workflows. A selected StratumSIM pod's
network capabilities are separate from the DANTE runner's privileges.

## Recommended: ordinary Docker bridge networking

Use a DANTE checkout, native Linux Docker Engine, and the selected workflow's
normal host prerequisites on the ARM64 host. The SSH account needs working Docker/Buildx
access and non-interactive sudo for key-only operation. Apply that workflow's
MicroK8s requirements; DPF, VM, and StratumSIM prerequisites are not interchangeable.

The private key must already exist on the ARM64 host, be unencrypted for DANTE's current
SSH client, and have its public key authorized for the selected account. A
working laptop-to-host login alone does not provide that private key on the ARM64 host.
Reuse an approved host-local key or provision a dedicated key through the normal
SSH bootstrap; do not overwrite existing keys or copy them into the workspace.

Run from the DANTE checkout on the ARM64 host (replace the example identity as needed):

```bash
NICO_TARGET=$(hostname -f)
NICO_USER=$(id -un)
NICO_KEY="$HOME/.ssh/id_rsa"
NICO_WORKSPACE="$HOME/nico-arm64-local"
test -f "$NICO_KEY"
getent hosts "$NICO_TARGET"
ssh -o BatchMode=yes -i "$NICO_KEY" "$NICO_USER@$NICO_TARGET" \
  'sudo -n true && docker info >/dev/null && docker buildx version'

docker build --progress=plain -f Dockerfile.dante -t dante-dsx:local .
docker run --rm dante-dsx:local --help

python3 blueprints/dsx/skills/generate-nico-microk8s-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --output "$NICO_WORKSPACE" \
  --workspace-name nico-arm64-local \
  --target-host "$NICO_TARGET" \
  --remote-user "$NICO_USER" \
  --ssh-key-path "$NICO_KEY" \
  --repository https://github.com/NVIDIA/infra-controller.git \
  --revision main \
  --visualizer-port 8889 \
  --stratumsim-only
```

This example selects the separate StratumSIM workflow. Its simulator image must
already be published at the configured registry; use `--stratumsim-image` for a
different versioned image. For Brickyard, also supply
`--stratumsim-dataset-file datasets/brickyard.yaml --stratumsim-dataset-racks '*'`
and place the supplied YAML at that workspace-relative path before deployment.
The generator resolves `main` to an immutable image revision at generation time;
it does not mean rebuild from a moving branch on every run.

Set `SSH_USER` to the value of `NICO_USER` and leave `SSH_PASSWORD` empty in the generated protected
`.env` for this key-only example. Use the resolved absolute key path from YAML
in the mount below if the supplied path was a symlink. Keep secrets out of YAML.
The component generator initializes the upstream public lab values in `.env`.
Override `NICO_DEV_CLIENT_SECRET` and `NICO_DEV_ADMIN_PASSWORD` when the
selected profile enables development authentication. They must match the current
Keycloak account; setting them does not rotate it.

```bash
docker run --rm -it --name dante-local-run-nico-arm64-local \
  --env-file "$NICO_WORKSPACE/.env" \
  -v "$NICO_WORKSPACE:/workspace" \
  -v "$NICO_KEY:$NICO_KEY:ro" \
  -p 127.0.0.1:8889:8889 \
  dante-dsx:local execute --workspace /workspace \
  --config dante-deploy-nico-stratumsim.yaml \
  --workflow deploy-nico-stratumsim
```

Use the generated README for warm destroy, full destroy, and resume commands;
their ownership and data-loss semantics do not change. Do not run competing
deploy/destroy controllers against the same site. For VM-backed NICo, omit
`--stratumsim-only`, use the default DPF VM workflow, and use that generated
README's filenames and workflow names instead.

The host name must resolve and SSH must be reachable **from the container**, not
just from the host's shell. Do not use `127.0.0.1` as the SSH target with bridge
networking: it names the container. If resolution or routing fails, fix that
specific path before deployment; do not broadly disable host firewall rules.
Keep `global.block_on_exit: always`, the Visualizer enabled and bound to
`0.0.0.0` inside the container, and loopback-only Docker publication as generated.
Do not repeat these settings in environment overrides.

## Optional: native Linux host networking

Use this variant only with native Linux Docker Engine after checking that the
selected Visualizer and backend ports are free or owned by this workspace.
Docker host networking shares the host network namespace and ignores `-p`;
Docker Desktop has a separate opt-in implementation with limitations, so it is
not the environment assumed by these instructions. See
[Docker's host-network documentation](https://docs.docker.com/engine/network/drivers/host/).

Generate with the host's real hostname as above. The generator uses `--target-host`
for registry/image identities too; do **not** pass loopback there or globally
replace hostnames. Pods must continue pulling images from a reachable registry.
In each selected workspace YAML (deploy and destroy, plus combined if used),
persist only these networking adjustments, retaining all other settings:

```yaml
ssh:
  ip_address: 127.0.0.1
  # Retain the generated SSH port, authentication, and private-key path.
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 127.0.0.1
    port: 8889
    # Retain each proxy's generated enablement, paths, and ports.
    nico_rest_proxy:
      local_host: 127.0.0.1
    keycloak_proxy:
      local_host: 127.0.0.1
    nico_kubernetes_proxy:
      local_host: 127.0.0.1
    temporal_proxy:
      local_host: 127.0.0.1
    openapi_proxy:
      local_host: 127.0.0.1
```

These are field edits, not replacement top-level objects. Forced workspace
regeneration currently restores bridge-mode defaults; reapply this documented
variant afterward. No new generator flag is required.

The same YAML networking settings apply when running the native DANTE binary
directly on the ARM64 host; Docker launch options do not apply in that case. Keep the
SSH target and backend listener addresses consistent. `127.0.0.2` is a distinct
loopback address: a service bound only to `127.0.0.1` needs a separate forward
before a proxy configured for `127.0.0.2` can reach it. When changing the Keycloak
proxy address on an existing deployment, also apply the matching REST issuer
configuration through `deploy-nico-rest`; changing the browser-facing port does
not require changing the issuer.

Replace only the launch networking option with `--network host` and remove `-p`:

```bash
docker run --rm -it --name dante-local-run-nico-arm64-local \
  --network host \
  --env-file "$NICO_WORKSPACE/.env" \
  -v "$NICO_WORKSPACE:/workspace" \
  -v "$NICO_KEY:$NICO_KEY:ro" \
  dante-dsx:local execute --workspace /workspace \
  --config dante-deploy-nico-stratumsim.yaml \
  --workflow deploy-nico-stratumsim
```

`StartLocalForwardUnlessSelfLoop` in `src/dante/pkg/ssh/port_forward.go`
reuses an existing endpoint only for a loopback SSH target when both forwarding
ends name the same loopback address and their ports match. Different addresses
or ports still require a tunnel;
the helper does not resolve arbitrary target hostnames or verify network-namespace
identity. Dry-run still records forwarding intent. This optimization is not a
blanket guarantee against port conflicts or a substitute for SSH authentication.

## Browser access and verification

On the host's desktop, open `http://127.0.0.1:8889/` for the Visualizer or
`http://127.0.0.1:8889/nico-ui/` for NICo. A browser is not required for workflow
execution: on a headless ARM64 host, follow the container logs and run-scoped reports
locally. Keep the terminal/session alive, or use the same command with `-d`
instead of `-it` and follow it with `docker logs -f dante-local-run-nico-arm64-local`.
With `block_on_exit: always`, a running container does not prove the workflow
is still progressing or has succeeded; inspect the task results.

When a checkpoint resume skips `deploy-nico`, DANTE reconnects the enabled REST,
Keycloak, Kubernetes status, Temporal, and OpenAPI proxies to the endpoints from
the existing deployment. This also applies when reopening a completed report
to serve its UI. Resume restores local SSH listeners and checks that each
upstream answers HTTP; it does not redeploy services or restart pods. A missing
upstream fails resume with its endpoint name and address. Check the remote
forward or service before retrying. Older binaries that only restore report
links can show a healthy Kubernetes cluster while the UI returns 502 because
the previous process's SSH listeners no longer exist.

Optionally, if another machine is available for browser access, forward only
the Visualizer port from that machine:

```bash
ssh -N -L 127.0.0.1:8889:127.0.0.1:8889 labuser@arm64-host.example
```

Use a different client-side port if it is occupied. Keep REST, Keycloak, and
other backend ports private behind the Visualizer proxy. In host mode, leaving
the generated Visualizer bind at `0.0.0.0` would expose it on the host's interfaces,
including its development-auth proxy; use the loopback bind shown above.

Confirm the newest report's task results, actual UI collections, and the running
image before claiming success. Generated configuration and self-loop unit tests
do not prove a live colocated deployment. This execution option removes the
requirement for a separate operator machine; it does not change NICo processing
or the workflow's readiness criteria.
