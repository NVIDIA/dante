# Inspect Sites & Hardware Inventory · API workbench

## Use the request helper

Run commands from this extracted skill directory. Requires Python 3.9+. The helper lists, previews or executes one request; it never retries or polls automatically.

```sh
cp references/config.example.json config.json
# Set baseUrl to the gateway origin, or http://127.0.0.1:8888/proxy/nico-rest
# for the Visualizer (use its configured port). Fill the required identity values.
# Set DSX_API_TOKEN privately in the agent's environment when the gateway needs bearer authentication.
python3 scripts/request.py
python3 scripts/request.py get-all-site --config config.json
# Inspect the rendered URL, method and JSON, then send the selected request:
python3 scripts/request.py get-all-site --config config.json --execute --output result.json
```

The local lab proxy may supply its development identity; a direct gateway requires valid authentication and the documented provider/tenant role. The helper's preview omits bearer credentials. Its execution reads `DSX_API_TOKEN` without printing it. Do not add tokens or private keys to config.json, prompts, scripts or evidence. Use a separate config for each provider/tenant organization when needed; an organization name in the URL is not a tenant UUID.

`--param name=value` overrides a documented path/query parameter; repeated query values can be supplied as an array through a config binding. `--body body.json` supplies a complete JSON body. Set `networkModel` to `FNN`, `ETHERNET_VIRTUALIZER` or `FLAT`; VPC creation and instance creation examples follow the selected model. The virtualization-update call accepts only FNN in the pinned contract. The helper rejects unresolved placeholders and mismatched prefix/subnet operations. It checks template bindings, not schema validity or backend support: review required fields and roles in requests.json before execution. Paginate list responses until all relevant records are examined.

Use the actual returned ID to replace the next request's corresponding placeholder. Reference CRUD calls are alternatives for inspection, maintenance or authorized cleanup; do not execute the workbench as a batch. Inspect existing state and skip creation when a matching owned resource already exists.

## Guided operation order

1. `get-all-site` — GET `/v2/org/{org}/nico/site`

2. `get-all-site-explorer-endpoint` — GET `/v2/org/{org}/nico/site-explorer/endpoint`

3. `create-expected-rack` — POST `/v2/org/{org}/nico/expected-rack`
   Check GET /expected-rack on the selected site first. If the rack is missing, submit its prepared site ID, rack ID and name.

The guided order is a live workflow with capability gates. Run identity and prerequisite reads first; skip create operations when a matching resource exists. Apply the capability gates in workflow.md. Ethernet Virtualizer is the default. Network steps substitute VPC Prefix operations for FNN and skip prefix/subnet operations for Flat.

## Available calls

| Operation | Method | Resource |
|---|---|---|
| `get-current-infrastructure-provider` | GET | infrastructure-provider/current |
| `get-current-tenant` | GET | tenant/current |
| `get-all-tenant-account` | GET | tenant/account |
| `create-tenant-account` | POST | tenant/account |
| `get-tenant-account` | GET | tenant/account |
| `update-tenant-account` | PATCH | tenant/account |
| `delete-tenant-account` | DELETE | tenant/account |
| `get-all-site` | GET | site |
| `create-site` | POST | site |
| `get-site` | GET | site |
| `update-site` | PATCH | site |
| `delete-site` | DELETE | site |
| `get-all-site-explorer-endpoint` | GET | site-explorer/endpoint |
| `create-site-explorer-endpoint-action` | POST | site-explorer/endpoint |
| `create-expected-machine` | POST | expected-machine |
| `get-all-expected-machine` | GET | expected-machine |
| `get-expected-machine` | GET | expected-machine |
| `update-expected-machine` | PATCH | expected-machine |
| `delete-expected-machine` | DELETE | expected-machine |
| `create-expected-rack` | POST | expected-rack |
| `get-all-expected-rack` | GET | expected-rack |
| `replace-all-expected-rack-legacy` | PUT | expected-rack |
| `get-expected-rack` | GET | expected-rack |
| `update-expected-rack` | PATCH | expected-rack |
| `delete-expected-rack` | DELETE | expected-rack |
| `get-all-machine` | GET | machine |
| `get-machine` | GET | machine |
| `update-machine` | PATCH | machine |
| `delete-machine` | DELETE | machine |
| `get-all-machine-health-report` | GET | machine |
| `create-or-update-machine-health-report` | PUT | machine |
| `delete-machine-health-report` | DELETE | machine |
| `machine-power-control-machine` | PATCH | machine |
| `get-machine-status-history` | GET | machine |
| `get-all-dpu-machines` | GET | dpu |
| `get-dpu-machine` | GET | dpu |
| `get-dpu-machines` | GET | machine |

## Contract

Pinned API 2.0.0, source commit `d7f1b5b675cbad7c7630389ea555d3e214b1ee1e`, SHA-256 `37f9f31905670e312f1fb5d6bf806bad19a9ba3c561bba7ae5ec3624d9742211`. requests.json includes exact paths, parameters, caller-role descriptions, request schemas, response codes and referenced schemas. The course contract matches the pinned infrastructure source. Compare your deployment revision before using writes; if it differs, obtain its matching contract. No captured responses or browser rehearsal outcomes are included. Human-facing terms say DSX Services; technical API paths, schema names and source identifiers remain exact.
