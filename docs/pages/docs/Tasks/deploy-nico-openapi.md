<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# deploy-nico-openapi

Serves the NICo REST OpenAPI specification from a Swagger UI container on an
SSH-reachable NICo host. The remote container binds to host loopback by
default. DANTE opens a process-scoped SSH local forward so the UI can be
served through the Visualizer reverse proxy. The forward stays private inside
the DANTE process and is not published as a separate host port.

The task's remote commands and local forward share one logical SSH client. If
the transport closes, DANTE replaces it with bounded exponential backoff, and
new commands and tunnel connections use the replacement. DANTE does not replay
an operation that was already in flight when the transport ended.

Swagger UI runs in **Mock Mode**. Its browser plugin intercepts **Try it out**
before Swagger's request executor can perform a network request, then displays a
status, headers, content type, and JSON body derived from the canonical OpenAPI
specification. A second request-interceptor guard rejects every Swagger request
except loading the same-origin specification. The page also uses a restrictive
Content Security Policy, so mock mode cannot send requests to NICo REST.

Responses are stateless and deterministic. Write operations return realistic
success fixtures but do not affect later reads. The plugin ignores real
authentication and presents a harmless `Bearer mock-token` in its synthetic
request. A banner at the top of Swagger UI makes it clear that no real NICo
resources are affected.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---:|:---:|---|
| `skip` | boolean | `false` | No | Skip the task when `true`. |
| `source_path` | string | — | Yes when `spec_path` is relative | Remote unified `infra-controller` checkout. |
| `spec_path` | string | `rest-api/openapi/spec.yaml` | No | Absolute remote specification path or a path relative to `source_path`. |
| `container_name` | string | `dante-nico-openapi` | No | DANTE-owned Swagger UI container name on the remote host. |
| `image` | string | `swaggerapi/swagger-ui:v5.32.12` at its pinned digest | No | Swagger UI image reference. The version is pinned because the mock plugin wraps Swagger's request-execution action. |
| `remote_host` | string | `127.0.0.1` | No | Remote bind address. Only `127.0.0.1` and `0.0.0.0` are accepted. |
| `remote_port` | integer | `8091` | No | Remote host port mapped to Swagger UI container port `8080`. |

## Results

| Field | Description |
|---|---|
| `container_name` | Remote DANTE-owned Swagger UI container. |
| `remote_endpoint` | Spark-loopback Swagger endpoint. |
| `url` | Browser URL under the DANTE Visualizer proxy. |
| `spec_path` | Resolved remote OpenAPI specification path. |

## Example

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
    openapi_proxy:
      enabled: true
      path: /proxy/nico-openapi/
      local_host: 127.0.0.1
      local_port: 8091

ssh:
  ip_address: spark.example

tasks:
  deploy-nico-openapi:
    source_path: /home/operator/nico/infra-controller
    container_name: dante-nico-openapi-spark1
    remote_host: 127.0.0.1
    remote_port: 8091

workflows:
  serve-nico-openapi:
    - deploy-nico-openapi
```

When DANTE runs in Docker, publish only the Visualizer on macOS loopback:

```bash
-p 127.0.0.1:8888:8888
```

Then open <http://127.0.0.1:8888/proxy/nico-openapi/>. Keep the DANTE process
running because it owns both the SSH forward and the Visualizer proxy.

The task publishes this browser URL as `NICo OpenAPI` in the Visualizer's
workflow-level **Links** section. Swagger UI itself runs only on Spark.

## Fixtures

The checked-in baseline fixture map is generated from explicit response
examples first, then from documented response schemas. It covers every GET,
POST, PUT, PATCH, and DELETE operation in the canonical NICo specification.
Regenerate and verify it from the Dante repository root with:

```bash
cd src/dante
go run ./pkg/dsx/nico/openapi_mock/cmd/generate \
  --spec /path/to/infra-controller/rest-api/openapi/spec.yaml \
  --output pkg/dsx/nico/openapi_mock/assets/mock-fixtures.json

go run ./pkg/dsx/nico/openapi_mock/cmd/generate \
  --spec /path/to/infra-controller/rest-api/openapi/spec.yaml \
  --output pkg/dsx/nico/openapi_mock/assets/mock-fixtures.json \
  --check
```

Keep hand-curated demo data small and reviewable in
`src/dante/pkg/dsx/nico/openapi_mock/assets/mock-overrides.json`. An override uses
an existing `operationId` as its key and may replace fields such as `body`,
`status`, or `headers`:

```json
{
  "schemaVersion": 1,
  "fixtures": {
    "get-site": {
      "body": {
        "id": "demo-site",
        "name": "DANTE Demo Site"
      }
    }
  }
}
```

Try-it-out path identifiers and matching request-body fields are echoed into a
copy of the fixture when possible. Neither the generated baseline nor curated
overrides are mutated in the browser, so repeated requests remain stable.
