<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo MicroK8s Spark workspace

The workspace runs DANTE on the operator's Mac and uses DANTE's SSH client for
NICo build, MicroK8s deployment, validation, diagnostics, and cleanup on the
Spark. DANTE itself does not run on the Spark.

## Canonical workflow files

The generated workspace contains exactly these three workflow YAML files:

| File | Workflow | Purpose |
|---|---|---|
| `dante-deploy-nico-microk8s-spark.yaml` | `deploy-nico-microk8s-spark` | Build and deploy NICo plus a persistent 10-instance Machine-a-Tron fleet, OpenAPI, diagnose, validate, analyze, and export kubeconfig |
| `dante-destroy-nico-microk8s-spark.yaml` | `destroy-nico-microk8s-spark` | Remove every NICo workload and persistent cluster resource, source trees, scoped images, the MicroK8s snap, and local registry data, then analyze |
| `dante-nico-microk8s-spark.yaml` | `deploy-and-destroy-nico-microk8s-spark` | Run the complete deploy-and-destroy lifecycle |

Do not create alternate `dante.yaml`, `dante-deploy-only.yaml`, reinstall
workflows, or pre-MicroK8s backups in the workspace root. Git history and the
templates in this directory are the source of truth.

## Generate the workspace

Use the bundled `generate-nico-microk8s-spark-workspace` skill and its generator
script. Supply a short logical workspace name; generated Docker commands append
it to `dante-local-run` so concurrent Spark workspaces do not share a container
name:

```bash
python3 src/skills/dsx/generate-nico-microk8s-spark-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --workspace-name spark1 \
  --spark-host spark-devtech1 \
  --remote-user devtech1 \
  --visualizer-port 8888 \
  --openapi-port 8091 \
  --kubernetes-proxy-port 18001 \
  --repository https://github.com/OWNER/infra-controller.git \
  --revision BRANCH_OR_COMMIT
```

For a branch or tag, the generator resolves its current 40-character commit
with `git ls-remote` and uses that immutable value for every image tag. In an
offline environment, pass `--git-sha COMMIT_SHA`. Alternatively, omit
`--repository` and `--revision` to generate a template, then replace every
`REPLACE_WITH_...` value before running a standard workflow.

The canonical destroy path is a clean-room reset for NICo. It removes the
NICo namespaces, databases, Vault state, persistent volumes and backing paths,
operators, CRDs, webhooks, RBAC, and storage classes before removing the
authoritative and generated source trees, Docker image tags below the configured
NICo repository prefix, the dedicated NICo Buildx builder and its cache,
matching legacy build cache, the MicroK8s snap and cluster storage, and the
named registry container and data volume. It preserves unrelated host files,
Docker artifacts outside that repository prefix, and all local
`reports/<run-id>/` history.

Every destroy task uses `run_when: always`. If an interrupted deployment never
created Kubernetes or an early teardown phase fails, DANTE still proceeds to
remove the NICo source trees, dedicated Buildx builder and driver containers,
MicroK8s, registry container, and registry data volume. The workflow reports
the first teardown error after attempting all cleanup stages.

The deploy and combined workflows explicitly enable the general
`build-nico-images` task's Machine-a-Tron build and require
`nico/machine-a-tron` during registry validation. After every NICo service is
ready, `nico-add-machine-a-tron-instance` reuses that build result to deploy ten
simulated hosts in `nico-mat`; diagnostics and validation include the namespace.
The local Spark registry requires no additional image credentials. The regular
and combined teardown workflows run `destroy-nico-machine-a-tron` before NICo
services or cluster state are removed. That simulation-only cleanup resets the
machine graph and BMC credentials and removes the `nico-mat` namespace. The
later `destroy-nico-cluster-state` step removes all remaining Kubernetes and
persistent-data artifacts, then the host-level steps remove its images.

Machine-a-Tron is built for fixed platform `linux/amd64`. On an Arm64 Spark,
the host must support the cross-build and MicroK8s must be able to execute that
image. A generated-workspace dry run validates configuration and task result
flow, but it does not establish that hardware/runtime compatibility.

If `.env` does not exist, create it with mode `0600` and only the Spark SSH
credentials:

```dotenv
SSH_USER=
SSH_PASSWORD=
```

Do not create `.env.example` or place API keys, model tokens, repository paths,
execution modes, or other settings in this file.

Set the workspace path, then run DANTE from the locally built container. Docker
loads the Spark SSH credentials from `.env`; it does not copy the file into the
image.

```bash
WORKSPACE="$PWD"

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s-spark.yaml \
  --workflow deploy-nico-microk8s-spark

# Populate the deployed demo with deterministic AI factory records. First set
# tasks.populate-mock-aifactory-data.confirm: true in the selected YAML.
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s-spark.yaml \
  --workflow populate-mock-aifactory-data

# Serve the checked-in NICo REST OpenAPI specification through Swagger UI Mock
# Mode. Try it out returns stateless browser fixtures and never calls NICo REST.
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s-spark.yaml \
  --workflow serve-nico-openapi

# Remove the DANTE-owned Swagger UI container and mock assets on Spark. This is
# also the first cleanup step in the full destroy workflow below.
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-destroy-nico-microk8s-spark.yaml \
  --workflow destroy-nico-openapi-only

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-destroy-nico-microk8s-spark.yaml \
  --workflow destroy-nico-microk8s-spark

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-nico-microk8s-spark.yaml \
  --workflow deploy-and-destroy-nico-microk8s-spark
```

Run these commands from the root of either generated Spark workspace. Each run
uses the same `dante-local-run` container name; `--rm` releases the name when
the command exits. The selected YAML owns execution mode, Visualizer settings,
and `global.block_on_exit: always`. Docker only supplies credentials, mounts the
workspace, and publishes the configured Visualizer port. Open
<http://127.0.0.1:8888> while tasks are running or after the workflow completes.
Press `Ctrl+C` when finished; Docker then removes the container. Run only one of
these commands at a time.

The regular deploy workflow runs `populate-mock-aifactory-data` after the NICo
services are deployed. It modifies `nico_rest`, `nico_system_nico`, `flow`,
`psm`, and `nsm` directly, so this generated workflow is for isolated demo
deployments only. Reusing the same scenario and seed is idempotent; it does not
seed Keycloak or Temporal platform state. The canonical destroy workflow is a
clean-room reset, so `destroy-nico-cluster-state` removes the complete NICo
database and Vault volumes rather than relying on row-scoped mock-data cleanup.
Use `destroy-mock-aifactory-data` only for a targeted reset that intentionally
retains NICo prerequisites and persistent storage.

## Web endpoint quick reference

The Visualizer is the browser entry point for DANTE-owned interfaces and
private service forwards. Its routes are available while the configured DANTE
workflow is running or waiting because `global.block_on_exit` is `always`.
NICo Core's native Admin WebUI and Kubernetes NodePort services have a separate
lifecycle and remain available while their MicroK8s workloads are running.

### Browser interfaces

| Interface | Operator URL | Authentication | Notes |
|---|---|---|---|
| DANTE Report Visualizer | <http://127.0.0.1:8888/> | None | Live task status and archived run reports. |
| DANTE documentation | <http://127.0.0.1:8888/docs/> | None | Built documentation served by the same Visualizer process. |
| NICo Core Admin WebUI | `https://<nico-api-external-ip>/admin/` | HTTP Basic Auth; username `admin`; retrieve the generated password with the command below | NICo's native, server-rendered admin/debug UI. It is built into `nico-api` and is not the DANTE embedded NICo UI. The private certificate may produce a browser warning when the service is opened by IP. |
| DANTE embedded NICo UI | <http://127.0.0.1:8888/nico-ui/> | DANTE injects the configured development token | DANTE's control-plane client, configured for live NICo REST data. |
| NICo REST Swagger/OpenAPI | <http://127.0.0.1:8888/proxy/nico-openapi/> | None | Mock Mode. Swagger actions return deterministic browser fixtures and do not call or mutate live NICo REST. |
| Machine-a-Tron fleet UI | `https://<machine-a-tron-service-cluster-ip>:1266/` on Spark | None | Simulator inventory and machine state. The ClusterIP changes after redeployment; discover it with the command below or create an explicitly secured forward. |
| Temporal Web | <http://127.0.0.1:8888/proxy/nico-temporal/> | None | Visualizer proxy to `temporal/temporal-web:8080`. |
| Keycloak Admin Console | <http://127.0.0.1:8888/proxy/nico-keycloak/> | Deployment-specific Keycloak administrator login | Visualizer proxy to `nico-rest/keycloak:8082`. |
| Keycloak Account Console | <http://127.0.0.1:8888/proxy/nico-keycloak/realms/nico/account/> | A user in the `nico` realm | End-user profile, password, session, and application access management. |
| Adminer | `http://<spark-address>:<adminer-node-port>/` | PostgreSQL login | Database administration through `postgres/adminer-nodeport`; discover the current NodePort with the command below. |

Run these commands on Spark to discover the native NICo Admin WebUI address,
retrieve its generated password, find the Adminer NodePort, and locate the
Machine-a-Tron fleet UI:

```bash
microk8s kubectl -n nico-system get svc nico-api-external \
  -o jsonpath='https://{.status.loadBalancer.ingress[0].ip}/admin/{"\n"}'

microk8s kubectl -n nico-system get secret nico-api-web-basic-auth \
  -o jsonpath='{.data.password}' | base64 -d; echo

microk8s kubectl -n postgres get svc adminer-nodeport \
  -o jsonpath='{.spec.ports[0].nodePort}{"\n"}'

microk8s kubectl -n nico-mat \
  get svc nico-machine-a-tron-mat-0-bmc-mock \
  -o jsonpath='https://{.spec.clusterIP}:1266/{"\n"}'
```

Do not store generated passwords in the workspace README or workflow YAML.
The Admin WebUI's TLS certificate is issued by NICo's private site CA and may
contain only internal DNS names. Direct access through the LoadBalancer IP can
therefore require trusting the site CA and accepting a hostname mismatch in a
development lab.

Temporal and Keycloak currently emit root-relative browser asset paths. If a
Visualizer-proxied page returns its HTML shell but its assets fail to load, use
an explicitly secured direct forward to the Kubernetes service. Do not publish
DANTE's private `180xx` backend listeners from the outer container.

### Supporting HTTP endpoints

These routes are useful for health checks and integrations but are not
standalone browser UIs.

| Purpose | URL | Notes |
|---|---|---|
| Authenticated NICo REST proxy | <http://127.0.0.1:8888/proxy/nico-rest/> | DANTE obtains and injects the configured development JWT. The REST root has no index page. |
| NICo REST health | <http://127.0.0.1:8888/proxy/nico-rest/healthz> | Expected response contains `"is_healthy": true`. |
| Restricted Kubernetes proxy | <http://127.0.0.1:8888/proxy/nico-k8s/version> | Read-only proxy for selected workload, pod, and version paths. Mutation methods and Secret access are rejected. |
| Keycloak OIDC discovery | <http://127.0.0.1:8888/proxy/nico-keycloak/realms/nico/.well-known/openid-configuration> | Discovery document for the `nico` realm when the bundled reference Keycloak deployment is enabled. |
| Spark-local OCI registry API | `http://127.0.0.1:5000/v2/` on Spark | Registry API only; no browser management UI is installed. |

The live NICo REST service does not provide another Swagger, Redoc, `/docs`,
or `/admin` page. Vault is deployed without its browser UI. Metrics endpoints,
Kubernetes webhooks, and PXE content endpoints are intentionally omitted from
this browser-focused reference. The reference stack does not deploy Grafana or
Kubernetes Dashboard.

The full deploy workflow starts OpenAPI immediately after NICo REST. For the
standalone OpenAPI workflow, open the Visualizer and select
`NICo OpenAPI` in its **Links** section. The browser URL is
<http://127.0.0.1:8888/proxy/nico-openapi/>. Swagger UI runs only on Spark
loopback. DANTE keeps a private SSH forward inside its own process and exposes
that forward through the Visualizer proxy; do not publish port `8091` from the
outer Docker container. The standalone workflow first refreshes the remote
`infra-controller` checkout, then mounts its specification read-only. Swagger
rendering and **Try it out** work independently of NICo REST availability.
Mock responses are deterministic and stateless, and the browser does not send
requests to NICo REST or change real resources.

The Visualizer serves the embedded NICo UI directly at
<http://127.0.0.1:8888/nico-ui/> and publishes it in the **Links** section.
No UI assets or web container are copied to Spark. After `deploy-nico-rest`
establishes the backend tunnels, the UI uses them for live data.
The generated development configuration enables a DANTE-managed Keycloak
service identity for `test-org`. The Visualizer acquires and refreshes its JWT
server-side and injects it into the NICo REST proxy; the browser receives
neither the client secret nor the token. This is a loopback-only development
convenience and must not be enabled with production credentials.
The UI uses `/proxy/nico-rest/` for every hardware, inventory, tenant, network,
allocation, and lifecycle operation. It has no database endpoint or database
fallback. Store a short-lived NICo JWT in browser session storage and reload:

```javascript
sessionStorage.setItem("nico.jwt", "YOUR_JWT")
location.reload()
```

Kubernetes workload and pod status is intentionally separate from the NICo
API. `/proxy/nico-k8s/` allows only `GET` and `HEAD` requests for deployments,
stateful sets, daemon sets, jobs, and pods. Other Kubernetes paths and all
mutation methods are rejected by the Visualizer proxy.

The full deploy workflow publishes these additional NICo links after
`deploy-nico-rest` succeeds:

| Visualizer link | Browser route | Spark-side Kubernetes service |
|---|---|---|
| `NICo REST API` | `/proxy/nico-rest/` | `nico-rest/nico-rest-api:8388` |
| `NICo UI` | `/nico-ui/` | Embedded static assets in the DANTE Visualizer |
| `NICo Temporal UI` | `/proxy/nico-temporal/` | `temporal/temporal-web:8080` |
| `NICo Keycloak` | `/proxy/nico-keycloak/` | `nico-rest/keycloak:8082` |

Each service remains a Kubernetes ClusterIP. DANTE creates a loopback-only
`microk8s kubectl port-forward` on Spark, carries it through a private SSH
forward inside the DANTE container, and exposes only the route on the
Visualizer port. The REST destroy task stops these DANTE-owned remote forwards,
including the read-only Kubernetes status proxy, before removing the REST
platform.

For an intentional dry run, change the selected YAML rather than adding Docker
environment overrides:

```yaml
global:
  exec_mode: dry-run
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
tofu:
  iac_directory: /absolute/path/to/dante/iac
```

The generated Spark workspace is a live workspace and therefore uses
`global.exec_mode: standard` by default.

## Reports, logs, and kubeconfig

Every invocation creates one `reports/<run-id>/` directory. A run ID always
uses `YYYY-MM-DD_HH-MM-SS-<16 lowercase letters or digits>`, for example
`2025-01-01_00-00-00-08tbk0oal269avs4`. Do not prepend stage or repair labels
to it. DANTE engine logs, task output, diagnostics, and analysis remain under
that directory. The canonical NICo workflows disable the redundant dry-run
`dante-actions.jsonl` artifact in DANTE configuration.

The final `analyze-nico-run` step also captures detailed remote evidence under
`reports/<run-id>/analysis/system/`. Host facts, Docker state, NVIDIA GPU
telemetry, listening ports, and MicroK8s inventory are separated into
`environment/`, `docker/`, `gpu/`, `network/`, and `microk8s/` directories.
Best-effort collection failures are listed in
`analysis/system/archive-warnings.txt` without discarding the other files.

The Visualizer Analysis tab and `analysis/run-summary.json` also retain the
deployed infra-controller source revision, Kubernetes version, every Helm
release and revision, runtime container image and image ID, selected
configuration-file SHA-256 hashes, and the namespace and exact-component
readiness evidence produced by `validate-nico`. This makes a partial deployment
traceable to the failing component without relying only on aggregate counts.

The deploy and combined workflows run `export-nico-kubeconfig`. Its protected
output is:

```text
reports/<run-id>/kubeconfig/nico-microk8s-spark.yaml
```

Import that file into Lens Desktop. It contains administrator credentials and
is created with owner-only (`0600`) permissions.

During a workflow, open `http://127.0.0.1:8888`. To inspect completed runs:

```bash
./src/dante/dante visualize --workspace /path/to/nico-workspace
```

The standalone `visualize` command reads existing run reports and does not
create a new report directory. The report selector is ordered by the canonical
run timestamp, newest first; an explicitly opened historical report remains
selected without being mislabeled as the latest run.

Detached visualizer stdout/stderr, when used, must be redirected to
`reports/<run-id>/visualizer/visualizer.log`; do not write
`nico-visualizer.log` at workspace root.
