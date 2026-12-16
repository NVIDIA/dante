# Validate Infrastructure Inventory · API workbench

## Use the request helper

Run commands from this extracted skill directory. Requires Python 3.9+. The helper lists, previews or executes one request; it never retries or polls automatically.

```sh
cp references/config.example.json config.json
# Set baseUrl to the gateway origin, or http://127.0.0.1:8888/proxy/nico-rest
# for the Visualizer (use its configured port). Fill the required identity values.
# Set DSX_API_TOKEN privately in the agent's environment when the gateway needs bearer authentication.
python3 scripts/request.py
python3 scripts/request.py get-all-rack --config config.json
# Inspect the rendered URL, method and JSON, then send the selected request:
python3 scripts/request.py get-all-rack --config config.json --execute --output result.json
```

The local lab proxy may supply its development identity; a direct gateway requires valid authentication and the documented provider/tenant role. The helper's preview omits bearer credentials. Its execution reads `DSX_API_TOKEN` without printing it. Do not add tokens or private keys to config.json, prompts, scripts or evidence. Use a separate config for each provider/tenant organization when needed; an organization name in the URL is not a tenant UUID.

`--param name=value` overrides a documented path/query parameter; repeated query values can be supplied as an array through a config binding. `--body body.json` supplies a complete JSON body. Set `networkModel` to `FNN`, `ETHERNET_VIRTUALIZER` or `FLAT`; VPC creation and instance creation examples follow the selected model. The virtualization-update call accepts only FNN in the pinned contract. The helper rejects unresolved placeholders and mismatched prefix/subnet operations. It checks template bindings, not schema validity or backend support: review required fields and roles in requests.json before execution. Paginate list responses until all relevant records are examined.

Use the actual returned ID to replace the next request's corresponding placeholder. Reference CRUD calls are alternatives for inspection, maintenance or authorized cleanup; do not execute the workbench as a batch. Inspect existing state and skip creation when a matching owned resource already exists.

## Guided operation order

1. `get-all-rack` — GET `/v2/org/{org}/nico/rack`
   Use the returned discovered rack ID for subsequent detail, validation and task reads.

2. `validate-racks` — GET `/v2/org/{org}/nico/rack/validation`
   Inspect the report counts and diffs even when the HTTP request succeeds. This site-wide call does not require inventing or registering a rack.

3. `get-rack` — GET `/v2/org/{org}/nico/rack/{id}`
   Requires a real rack ID returned by discovery and its owning siteId. Skip this live read if no registered rack exists.

4. `validate-rack` — GET `/v2/org/{org}/nico/rack/{id}/validation`
   Read missing, unexpected and mismatched component details for the selected registered rack.

5. `get-rack-tasks` — GET `/v2/org/{org}/nico/rack/{id}/task`
   Read task states and results; request includeReport=true only when a detailed task report is needed.

The guided order is a live workflow with capability gates. Run identity and prerequisite reads first; skip create operations when a matching resource exists. Apply the capability gates in workflow.md. Ethernet Virtualizer is the default. Network steps substitute VPC Prefix operations for FNN and skip prefix/subnet operations for Flat.

## Available calls

| Operation | Method | Resource |
|---|---|---|
| `get-current-infrastructure-provider` | GET | infrastructure-provider/current |
| `get-current-tenant` | GET | tenant/current |
| `get-all-site` | GET | site |
| `create-site` | POST | site |
| `get-site` | GET | site |
| `update-site` | PATCH | site |
| `delete-site` | DELETE | site |
| `create-expected-rack` | POST | expected-rack |
| `get-all-expected-rack` | GET | expected-rack |
| `replace-all-expected-rack-legacy` | PUT | expected-rack |
| `get-expected-rack` | GET | expected-rack |
| `update-expected-rack` | PATCH | expected-rack |
| `delete-expected-rack` | DELETE | expected-rack |
| `get-all-rack` | GET | rack |
| `get-rack` | GET | rack |
| `validate-racks` | GET | rack |
| `validate-rack` | GET | rack |
| `get-rack-power-state` | GET | rack |
| `power-control-rack` | PATCH | rack |
| `get-rack-tasks` | GET | rack |

## Contract

Pinned API 2.0.0, source commit `d7f1b5b675cbad7c7630389ea555d3e214b1ee1e`, SHA-256 `37f9f31905670e312f1fb5d6bf806bad19a9ba3c561bba7ae5ec3624d9742211`. requests.json includes exact paths, parameters, caller-role descriptions, request schemas, response codes and referenced schemas. The course contract matches the pinned infrastructure source. Compare your deployment revision before using writes; if it differs, obtain its matching contract. No captured responses or browser rehearsal outcomes are included. Human-facing terms say DSX Services; technical API paths, schema names and source identifiers remain exact.
