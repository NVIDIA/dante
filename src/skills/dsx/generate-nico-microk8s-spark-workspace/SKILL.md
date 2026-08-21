---
name: generate-nico-microk8s-spark-workspace
description: Generate or refresh a DANTE workspace for NICo on a DGX Spark using MicroK8s, with canonical deploy, destroy, and deploy-and-destroy workflows that build and deploy a Machine-a-Tron simulated-host fleet and retain run-scoped reports and kubeconfig.
---

# Generate NICo MicroK8s Spark Workspace

Use this skill when asked to create, refresh, or normalize a DANTE workspace
for NICo on a DGX Spark with MicroK8s.

## Source of truth

Run from a Dante checkout. Use these files as the canonical templates:

- `docs/examples/dsx/dante-deploy-nico-microk8s-spark.yaml`
- `docs/examples/dsx/dante-destroy-nico-microk8s-spark.yaml`
- `docs/examples/dsx/dante-nico-microk8s-spark.yaml`
- `docs/examples/dsx/NICO_SPARK_WORKSPACE.md`

Do not reconstruct task configuration from memory when the templates are
available.

## Required workflow files

The generated workspace must contain exactly these three workflow YAML files:

| File | Workflow |
|---|---|
| `dante-deploy-nico-microk8s-spark.yaml` | `deploy-nico-microk8s-spark` |
| `dante-destroy-nico-microk8s-spark.yaml` | `destroy-nico-microk8s-spark` |
| `dante-nico-microk8s-spark.yaml` | `deploy-and-destroy-nico-microk8s-spark` |

Remove superseded NICo workflow YAML names only when creating a fresh workspace
or when the user has authorized normalization. Do not create `dante.yaml`,
`dante-deploy-only.yaml`, reinstall-only YAML, or backup YAML files.

## Generation procedure

1. Resolve the target workspace, logical workspace name, and Dante checkout to
   absolute paths. The logical name is the short operator-facing name such as
   `spark1` or `spark2`, not necessarily the workspace directory basename.
2. Run the bundled generator. For example:

   ```bash
   python3 src/skills/dsx/generate-nico-microk8s-spark-workspace/scripts/generate_workspace.py \
     --dante-repo "$PWD" \
     --workspace-name spark2 \
     --spark-host spark-devtech2 \
     --remote-user devtech2 \
     --visualizer-port 8889 \
     --openapi-port 8092 \
     --kubernetes-proxy-port 18002 \
     --repository https://github.com/OWNER/infra-controller.git \
     --revision BRANCH_OR_COMMIT
   ```

   With no `--output`, the generator uses the neutral path
   `$HOME/nico_workspace_spark2`. Pass `--output /absolute/path` when the user
   requests a different location. The generator creates the workspace and
   `reports/` directory, copies the three canonical YAML templates without renaming them, and copies
   `NICO_SPARK_WORKSPACE.md` as `README.md`. It renders the Visualizer port in
   all four files and renders Docker commands with the container name
   `dante-local-run-<workspace-name>`. It also renders the standalone
   `serve-nico-openapi` workflow, its DANTE-owned remote container name, and
   distinct DANTE-private backend SSH-forward ports. The README must include complete
   manual commands for deploy, standalone OpenAPI serve, standalone OpenAPI
   destroy, full destroy, and the combined deploy-and-destroy workflow.
3. If the skill is exported outside the Dante checkout, pass the checkout root
   through `--dante-repo` so the script can locate the canonical templates.
4. Use `--force` only when the user has authorized replacing the generated YAML
   and README files. The generator preserves `.env` and `reports/`, but target
   substitutions and other YAML customizations must be reapplied after a forced
   refresh.
5. If `.env` does not exist, create it with mode `0600` and exactly:

   ```dotenv
   SSH_USER=
   SSH_PASSWORD=
   ```

   Do not create `.env.example`. If `.env` already exists, preserve it unless
   the user explicitly asks to normalize it. Never copy credentials into YAML.
6. When concrete `--repository` and `--revision` values are supplied, resolve
   the revision to an immutable 40-character commit with `git ls-remote` and
   replace every `REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA` image tag. Use
   `--git-sha COMMIT_SHA` when remote resolution is unavailable. Never leave
   that placeholder in a runnable standard-mode workspace because Helm uses
   the tag in RFC 1123 resource names. Replace any other required
   `REPLACE_WITH_...` values only with values supplied by the user or discovered
   from the selected repository and Spark.
7. Keep the canonical NICo clean-room destroy settings enabled in both the
   destroy-only and combined YAML:

   ```yaml
   destroy-nico-lab:
     remove_source: true
     remove_images: true
     image_repository_prefix: <spark-host>:5000/nico
     remove_build_cache: true
     build_cache_builder: dante-nico-<spark-host>
     build_cache_filter: description~=nico|infra-controller
   destroy-nico-microk8s:
     remove_snap: true
   destroy-nico-registry:
     remove_data_volume: true
   ```

   Set `build-nico-images.builder_name` in the deploy-only and combined YAML to
   the same host-specific builder name used by `build_cache_builder`.

   Set `build-nico-images.include_machine_a_tron: true` explicitly in the
   deploy-only and combined YAML, even though the task default is `true`, and
   require `nico/machine-a-tron` in the subsequent registry validation. The
   canonical all-task workflow must make this build scope visible and stable.

   Keep `deploy-nico-prerequisites.environment.NICO_SKIP_DPF: "true"` in the
   deploy-only and combined Spark workflows. DGX Spark has no DPF control-plane
   inputs, and upstream NICo installs the DPF stack by default unless this is
   set explicitly.

   Keep `global.block_on_exit: always` and
   `global.visualizer.enabled: true` in all three workflows. Docker run examples
   must publish the configured port as
   `127.0.0.1:<visualizer-port>:<visualizer-port>` and use `--rm` so the
   Visualizer remains available until the operator presses `Ctrl+C` and the
   stopped container is then removed automatically. Do not duplicate
   `global.block_on_exit` with a `DANTE_GLOBAL_BLOCKONEXIT` Docker environment
   override.

   Use a distinct logical workspace name for each concurrently usable
   workspace. Every generated Docker command must use
   `--name dante-local-run-<workspace-name>`. Use a distinct Visualizer port for
   each concurrently usable workspace as well; the generator keeps the YAML,
   Docker port publication, and README links aligned.

   Keep `serve-nico-openapi` as a standalone workflow in the canonical deploy
   YAML. It must run `checkout-nico-source` before `deploy-nico-openapi`, then
   mount the remote unified checkout's
   `rest-api/openapi/spec.yaml` read-only, publish the Swagger container only
   on Spark loopback, and use a DANTE SSH forward to the generated OpenAPI
   port. The SSH listener must bind to `127.0.0.1` inside DANTE and must not be
   published by the outer Docker command. Browser traffic must enter through
   the published Visualizer port and its `/proxy/nico-openapi/` reverse proxy.
   Add the task immediately after `deploy-nico-rest` in the full deploy and
   combined workflows so the Visualizer exposes OpenAPI together with the NICo
   endpoint links. Keep the standalone workflow for OpenAPI browser-mock runs.
   Swagger **Try it out** must remain stateless and browser-side: it must not
   contact NICo REST or affect real resources.
   The task must publish its Visualizer proxy URL as `NICo OpenAPI` in the
   workflow-level **Links** section. Keep `destroy-nico-openapi` first in the
   full destroy and combined teardown sequences so an interrupted lifecycle
   cannot leave its remote Swagger container behind.

   Enable `global.visualizer.nico_ui` so DANTE serves the built UI directly at
   `/nico-ui/`; do not create a UI container, copy UI assets to Spark, or add a
   UI-specific deploy/destroy task. Live mode must use `/proxy/nico-rest/` for
   every hardware and resource operation; it must not read PostgreSQL or fall
   back to static fixtures. Keep Kubernetes workload status on the separate
   `/proxy/nico-k8s/` route. That route is limited to read-only workload and pod
   list requests and is not part of the NICo API contract. The existing
   `deploy-nico-rest` and `destroy-nico-rest` tasks own that backend proxy and
   its SSH tunnel.

   Generated development workspaces must enable
   `global.visualizer.nico_ui.development_auth`. The Visualizer acquires and
   refreshes the short-lived Keycloak service token server-side and injects it
   into NICo REST proxy requests. Never put the token in browser JavaScript or
   bypass NICo APIs to read application data.

   Configure `nico-add-machine-a-tron-instance` with `instances: 10` and
   `namespace: nico-mat`. Do not duplicate its source path, kubeconfig,
   registry, or tag: it must consume the preceding NICo configuration,
   MicroK8s, and consolidated image-build results. Add it to the regular deploy
   and combined workflows immediately after `deploy-nico-site-agent`, then add
   `populate-mock-aifactory-data`. Include `nico-mat` in both
   `diagnose-nico.namespaces` and `validate-nico.namespaces`.

   Bound `diagnose-nico` log collection with `tail_lines: 200` and
   `follow_seconds: 0`. Do not capture unlimited historical logs or follow live
   logs in generated workspaces because the Visualizer polls the complete task
   report and large pod-log payloads can make the browser unresponsive.

   Configure `destroy-nico-machine-a-tron` with `confirm: true`, the generated
   lab checkout as `source_path`, `namespace: nico-mat`, and
   `delete_namespace: true`. Add it immediately after `destroy-nico-openapi`
   and before destroying site-agent, Core, or prerequisites. The cleanup is
   simulation-only and requires Core, PostgreSQL, and Vault to remain available
   while it resets all machine inventory and BMC credentials.

   Configure the existing `validate-nico` task with `api_validation_mode: lifecycle`.
   It must use the server-only Keycloak
   development identity and the private NICo REST forward, require at least
   the ten Machine-a-Tron hosts to be ingested, and archive the authenticated
   read-only NICo API assertions. It must not create, update, power, provision,
   cancel, or delete NICo resources. Classify the result as read-only API
   validation rather than physical hardware certification. Direct PostgreSQL
   fixtures and the stateless OpenAPI mock do not satisfy this gate.

   The Machine-a-Tron image always targets `linux/amd64`. A dry run verifies
   configuration and result flow but does not prove that an Arm64 Spark can
   cross-build or execute that image. Require standard-mode Buildx/binfmt and
   MicroK8s pod-readiness validation before claiming Arm64 compatibility.

   Generated NICo workspaces are isolated demo environments, so keep
   `populate-mock-aifactory-data.confirm: true` and cover `nico_rest`,
   `nico_system_nico`, `flow`, `psm`, and `nsm`. Add
   `destroy-mock-aifactory-data` immediately after `destroy-nico-core` and
   before `destroy-nico-prerequisites` in regular and combined teardown. Its
   `run_when` must be `always`, `confirm` must be `true`, and absent databases
   must be treated as skipped so interrupted deployments remain cleanable. The
   README must explain the deterministic, stateless demo dataset and cleanup.

   Enable the NICo REST, Temporal UI, and Keycloak Visualizer proxy routes in
   the canonical workflows. `deploy-nico-rest` must publish their browser URLs
   in the workflow-level **Links** section and establish only loopback-bound
   Spark port-forwards plus private DANTE SSH forwards. Do not publish their
   service ports from the outer Docker container. `destroy-nico-rest` must stop
   the DANTE-owned Spark port-forward processes before removing the platform.
   Keep the Spark service mappings explicit in `deploy-nico-rest`: REST is
   `nico-rest/nico-rest-api:8388`, Temporal is
   `temporal/temporal-web:8080`, and the reference Keycloak deployment is
   `nico-rest/keycloak:8082`. The Visualizer listener ports remain separate
   DANTE-private ports and must not be substituted for Kubernetes Service ports.

   Set `run_when: always` on every `destroy-nico-*` task and on
   `diagnose-nico`, `validate-nico`, and `analyze-nico-run` wherever those
   tasks appear in the three templates. `validate-nico` must retain a failed
   readiness result while skipping its integrated lifecycle API calls.
   Cleanup must continue through
   source, dedicated Buildx builder, MicroK8s, registry container, and
   registry-volume removal even when an earlier teardown phase is absent or
   fails after an interrupted deployment. Diagnostics, analysis, and system
   evidence must still be attempted after an earlier deploy, validation, or
   cleanup failure.

   The repository prefix must match the deploy workflow's registry. Do not
   replace the scoped image cleanup with an unscoped image prune. Keep builder
   cache cleanup limited to identifiable NICo and infra-controller descriptions;
   generic shared parent layers must be retained.

   Keep `include_system_snapshot: true` and
   `include_system_artifacts: true` on `analyze-nico-run`. The generated report
   must retain best-effort host, Docker, GPU, network, and MicroK8s evidence in
   separate `analysis/system/` subdirectories, with collection failures listed
   in `archive-warnings.txt`. Also retain the secret-free authenticated API
   lifecycle in `analysis/nico-lifecycle-evidence.json`.
8. Validate all three YAML files by loading their named workflows with DANTE in
   dry-run mode.

Stable execution behavior belongs in each generated YAML:

```yaml
global:
  block_on_exit: always
```

For dry-run validation, use a validation copy of the config with:

```yaml
global:
  exec_mode: dry-run
tofu:
  iac_directory: <dante-repo>/iac
```

## Artifact layout

All runtime artifacts belong under the matching `reports/<run-id>/` directory.
Do not redirect detached workflow output into workspace-root `.log` or `.exit`
files.

Run directories must use DANTE's canonical identifier format:

```text
YYYY-MM-DD_HH-MM-SS-abcdefghijklmnop
```

The suffix is exactly 16 lowercase ASCII letters or digits. Let DANTE create
the directory; never manually prefix a run ID with a stage, sequence, hardware,
or repair label such as `0000-arm64-regenerate-`.

The kubeconfig task must use:

```yaml
tasks:
  export-nico-kubeconfig:
    output_path: kubeconfig/nico-microk8s-spark.yaml
```

The resulting file is
`reports/<run-id>/kubeconfig/nico-microk8s-spark.yaml` with mode `0600`.

The canonical NICo YAML files set `global.dry_run_action_log_enabled: false`
because the run report already contains the engine log. Do not add a shell
cleanup step for `dante-actions.jsonl`.

## Validation and handoff

Verify:

- Only the three canonical NICo workflow YAML files exist at workspace root.
- No root-level `*.log`, `*.exit`, `dante-actions.jsonl`, or kubeconfig exists.
- Every immediate child of `reports/` matches
  `^[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{2}-[0-9]{2}-[0-9]{2}-[a-z0-9]{16}$`.
- All named workflows load successfully.
- Deploy and combined workflows explicitly build and registry-check
  `nico/machine-a-tron`, configure a 10-instance `nico-mat` fleet, run it after
  `deploy-nico-site-agent`, and include its namespace in diagnostics and
  validation.
- Destroy-only does not run the add task; its scoped image removal, Buildx
  cleanup, registry-volume removal, and MicroK8s reset remove the generated
  fleet artifacts.
- `.env` has mode `0600` and contains only `SSH_USER` and `SSH_PASSWORD` in a
  newly generated or explicitly normalized workspace.
- Existing `reports/` run directories were preserved.

Report the generated paths and list any unresolved placeholders. Never print
SSH passwords, tokens, certificates, or kubeconfig credential data.
