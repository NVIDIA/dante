# Full DSX deployment

This workspace contains one deploy-only workflow, `deploy-dsx-full`,
in `deploy-dsx-full.yaml`.

[Deployment configuration](configuration.md) records the generated settings,
workspace versus target path rules, embedded runtime behavior, and cleanup and
resume boundaries. The generator supplies these settings; keep host identity,
immutable source inputs and credentials in their documented locations.

The canonical order is:

1. `deploy-nico`: source, registry, service/simulator builds, MicroK8s, lab configuration, VM host prerequisites and shared NICo prerequisites.
2. `deploy-stratum-sim`.
3. `build-dpf`.
4. `deploy-dpf`.
5. `deploy-rms`.
6. `build-nico-vm-images`.
7. `build-nico-vm-runtime`.
8. `deploy-nico`: DPF integration, NICo services, modeled VMs, enrollment and strict validation.

Before launching DANTE, execute `stage-inputs.sh` on the configured SSH target
using your approved SSH transport. It writes only the seven checksum-verified
DPF configuration files beneath `@FULL_ROOT@/config/dpf`. Keep its output as
evidence. Do not stage into a running deployment. No previous cluster, registry,
source checkout, operator values, or VM workspace is assumed.

The shared prerequisites are installed in phase one. Standalone tasks own DPF,
RMS, StratumSIM and VM artifact builds; their internal NICo counterparts are
disabled. Only bootstrap defers NICo validation. Phase two requires enrollment
and the authenticated lifecycle checks to pass. A workflow failure stops later
tasks; never relax validation or patch runtime code to force completion.

Run with the standard CLI:

```bash
dante execute --workspace /absolute/path/to/this/workspace \
  --config deploy-dsx-full.yaml \
  --workflow deploy-dsx-full
```

Container launches must mount this workspace and the selected external SSH key,
map the configured target hostname to its reachable IP when
needed, and publish `127.0.0.1:8888:8888`. The Visualizer is
`http://127.0.0.1:8888/`. `global.block_on_exit: always` is already configured;
do not add an environment override. Registry authentication belongs in a
protected `.env`/secret configuration, never in `inputs-manifest.json`.

Verify the remote host prerequisites before deployment: usable
Docker/Buildx, Git, Make, Snap, SSH, Helmfile, passwordless sudo (or protected
sudo credentials), `/dev/kvm` and `/dev/vhost-vsock`. DANTE owns installation of
its VM dependencies and MicroK8s. The selected Bazel toolchain and any private
dependency mirror configuration must be provisioned as explicit build inputs.

For recovery, inspect the terminal report first. `--resume` selects the latest
compatible incomplete run. `--resume-report <run-id> --resume-from deploy-nico#2`
targets the second NICo invocation; it reruns that task from its beginning.
Keep the ordered task list compatible and reconcile uncertain enrollment state
before retrying. A successful disk build or running cursor is not deployment
success; require terminal task results and direct readiness evidence.

## Visualizer development authentication

The generator fills missing or empty owner-only `.env` slots with NICo's public
lab credentials: `NICO_DEV_CLIENT_SECRET=nico-local-secret` and
`NICO_DEV_ADMIN_PASSWORD=admin`. No manual credential edit is needed for the
unchanged lab account. Existing nonempty `.env` values win over generator
environment variables, which win over the lab defaults. Customized deployments
must supply their current matching credentials; generation does not authenticate
against Keycloak or rotate its account.
Pass the protected file to Docker with `--env-file` and never commit it or include
it in an evidence bundle. The token endpoint must use a numeric loopback address;
redirects are rejected.


The values configure DANTE's Keycloak consumers; they do not provision or rotate
Keycloak credentials. The pinned upstream realm import and REST common chart
still carry the legacy lab default. Use the current deployment's matching values,
including for an existing realm, and coordinate other consumers before rotation.
MCP discovery remains disabled unless `global.visualizer.mcp.enabled: true` is
set. Optional prepared drafts are confined to the workspace unless an approved
`global.visualizer.nico_ui.prepared_files_root` is configured. Keep the generated
task graph intact when changing runtime options. See
[configuration.md](configuration.md#development-credentials-and-optional-endpoints)
for the credential and endpoint contract.
