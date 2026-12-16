# Define Instance Types & Allocate Tenant Capacity · API workbench

## Use the request helper

Run commands from this extracted skill directory. Requires Python 3.9+. The helper lists, previews or executes one request; it never retries or polls automatically.

```sh
cp references/config.example.json config.json
# Set baseUrl to the gateway origin, or http://127.0.0.1:8888/proxy/nico-rest
# for the Visualizer (use its configured port). Fill the required identity values.
# Set DSX_API_TOKEN privately in the agent's environment when the gateway needs bearer authentication.
python3 scripts/request.py
python3 scripts/request.py get-current-infrastructure-provider --config config.json
# Inspect the rendered URL, method and JSON, then send the selected request:
python3 scripts/request.py get-current-infrastructure-provider --config config.json --execute --output result.json
```

The local lab proxy may supply its development identity; a direct gateway requires valid authentication and the documented provider/tenant role. The helper's preview omits bearer credentials. Its execution reads `DSX_API_TOKEN` without printing it. Do not add tokens or private keys to config.json, prompts, scripts or evidence. Use a separate config for each provider/tenant organization when needed; an organization name in the URL is not a tenant UUID.

`--param name=value` overrides a documented path/query parameter; repeated query values can be supplied as an array through a config binding. `--body body.json` supplies a complete JSON body. Set `networkModel` to `FNN`, `ETHERNET_VIRTUALIZER` or `FLAT`; VPC creation and instance creation examples follow the selected model. The virtualization-update call accepts only FNN in the pinned contract. The helper rejects unresolved placeholders and mismatched prefix/subnet operations. It checks template bindings, not schema validity or backend support: review required fields and roles in requests.json before execution. Paginate list responses until all relevant records are examined.

Use the actual returned ID to replace the next request's corresponding placeholder. Reference CRUD calls are alternatives for inspection, maintenance or authorized cleanup; do not execute the workbench as a batch. Inspect existing state and skip creation when a matching owned resource already exists.

## Guided operation order

1. `get-current-infrastructure-provider` — GET `/v2/org/{org}/nico/infrastructure-provider/current`

2. `get-current-tenant` — GET `/v2/org/{org}/nico/tenant/current`

3. `get-all-tenant-account` — GET `/v2/org/{org}/nico/tenant/account`

4. `get-all-machine` — GET `/v2/org/{org}/nico/machine`

5. `create-instance-type` — POST `/v2/org/{org}/nico/instance/type`

6. `create-instance-type-machine-association` — POST `/v2/org/{org}/nico/instance/type/{instanceTypeId}/machine`
   Associate only authorized, eligible hosts. Select one host for this allocation. The live CRUD reference requires explicit host selection.

7. `create-allocation` — POST `/v2/org/{org}/nico/allocation`
   This example reserves one machine. Keep the IPBlock constraint as a prefix length. Send this compute request, then choose IP address space in the workbench and send a second allocation. Each request has one constraint. Verify free space before requesting the example /26 and keep both returned allocation IDs.

8. `get-allocation` — GET `/v2/org/{org}/nico/allocation/{allocationId}`

9. `get-all-ipblock` — GET `/v2/org/{org}/nico/ipblock`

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
| `get-all-allocation` | GET | allocation |
| `create-allocation` | POST | allocation |
| `get-allocation` | GET | allocation |
| `delete-allocation` | DELETE | allocation |
| `update-allocation` | PATCH | allocation |
| `update-allocation-constraint` | PATCH | allocation |
| `get-all-ipblock` | GET | ipblock |
| `create-ipblock` | POST | ipblock |
| `get-ipblock` | GET | ipblock |
| `delete-ipblock` | DELETE | ipblock |
| `update-ipblock` | PATCH | ipblock |
| `get-all-derived-ipblock` | GET | ipblock |
| `get-all-instance-type` | GET | instance/type |
| `create-instance-type` | POST | instance/type |
| `get-instance-type` | GET | instance/type |
| `delete-instance-type` | DELETE | instance/type |
| `update-instance-type` | PATCH | instance/type |
| `get-instance-type-machine-association` | GET | instance/type |
| `create-instance-type-machine-association` | POST | instance/type |
| `delete-instance-type-machine-association` | DELETE | instance/type |
| `get-all-machine` | GET | machine |
| `get-machine` | GET | machine |
| `update-machine` | PATCH | machine |
| `delete-machine` | DELETE | machine |
| `get-all-machine-health-report` | GET | machine |
| `create-or-update-machine-health-report` | PUT | machine |
| `delete-machine-health-report` | DELETE | machine |
| `machine-power-control-machine` | PATCH | machine |
| `get-machine-status-history` | GET | machine |
| `get-dpu-machines` | GET | machine |

## Contract

Pinned API 2.0.0, source commit `d7f1b5b675cbad7c7630389ea555d3e214b1ee1e`, SHA-256 `37f9f31905670e312f1fb5d6bf806bad19a9ba3c561bba7ae5ec3624d9742211`. requests.json includes exact paths, parameters, caller-role descriptions, request schemas, response codes and referenced schemas. The course contract matches the pinned infrastructure source. Compare your deployment revision before using writes; if it differs, obtain its matching contract. No captured responses or browser rehearsal outcomes are included. Human-facing terms say DSX Services; technical API paths, schema names and source identifiers remain exact.
