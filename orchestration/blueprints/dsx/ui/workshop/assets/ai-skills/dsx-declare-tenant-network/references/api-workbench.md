# Create Tenant VPCs & Networks · API workbench

## Use the request helper

Run commands from this extracted skill directory. Requires Python 3.9+. The helper lists, previews or executes one request; it never retries or polls automatically.

```sh
cp references/config.example.json config.json
# Set baseUrl to the gateway origin, or http://127.0.0.1:8888/proxy/nico-rest
# for the Visualizer (use its configured port). Fill the required identity values.
# Set DSX_API_TOKEN privately in the agent's environment when the gateway needs bearer authentication.
python3 scripts/request.py
python3 scripts/request.py get-all-ipblock --config config.json
# Inspect the rendered URL, method and JSON, then send the selected request:
python3 scripts/request.py get-all-ipblock --config config.json --execute --output result.json
```

The local lab proxy may supply its development identity; a direct gateway requires valid authentication and the documented provider/tenant role. The helper's preview omits bearer credentials. Its execution reads `DSX_API_TOKEN` without printing it. Do not add tokens or private keys to config.json, prompts, scripts or evidence. Use a separate config for each provider/tenant organization when needed; an organization name in the URL is not a tenant UUID.

`--param name=value` overrides a documented path/query parameter; repeated query values can be supplied as an array through a config binding. `--body body.json` supplies a complete JSON body. Set `networkModel` to `FNN`, `ETHERNET_VIRTUALIZER` or `FLAT`; VPC creation and instance creation examples follow the selected model. The virtualization-update call accepts only FNN in the pinned contract. The helper rejects unresolved placeholders and mismatched prefix/subnet operations. It checks template bindings, not schema validity or backend support: review required fields and roles in requests.json before execution. Paginate list responses until all relevant records are examined.

Use the actual returned ID to replace the next request's corresponding placeholder. Reference CRUD calls are alternatives for inspection, maintenance or authorized cleanup; do not execute the workbench as a batch. Inspect existing state and skip creation when a matching owned resource already exists.

## Guided operation order

1. `get-all-ipblock` — GET `/v2/org/{org}/nico/ipblock`

2. `create-network-security-group` — POST `/v2/org/{org}/nico/network-security-group`
   Stateless HTTP example within one VPC: permit requests to TCP/8080 and replies from TCP/8080 in both directions. Replace the CIDRs and port with the allocated values. These rules do not track connections. Add scoped rules for required DSX services and external destinations before testing those paths.

3. `create-vpc` — POST `/v2/org/{org}/nico/vpc`

4. `get-vpc` — GET `/v2/org/{org}/nico/vpc/{vpcId}`

5. `create-subnet` — POST `/v2/org/{org}/nico/subnet`

6. `get-subnet` — GET `/v2/org/{org}/nico/subnet/{subnetId}`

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
| `get-all-ipblock` | GET | ipblock |
| `create-ipblock` | POST | ipblock |
| `get-ipblock` | GET | ipblock |
| `delete-ipblock` | DELETE | ipblock |
| `update-ipblock` | PATCH | ipblock |
| `get-all-derived-ipblock` | GET | ipblock |
| `get-all-vpc` | GET | vpc |
| `create-vpc` | POST | vpc |
| `get-vpc` | GET | vpc |
| `delete-vpc` | DELETE | vpc |
| `update-vpc` | PATCH | vpc |
| `update-vpc-virtualization` | PATCH | vpc |
| `get-all-vpc-prefix` | GET | vpc-prefix |
| `create-vpc-prefix` | POST | vpc-prefix |
| `get-vpc-prefix` | GET | vpc-prefix |
| `delete-vpc-prefix` | DELETE | vpc-prefix |
| `update-vpc-prefix` | PATCH | vpc-prefix |
| `get-all-subnet` | GET | subnet |
| `create-subnet` | POST | subnet |
| `get-subnet` | GET | subnet |
| `delete-subnet` | DELETE | subnet |
| `update-subnet` | PATCH | subnet |
| `get-all-instance` | GET | instance |
| `create-instance` | POST | instance |
| `get-instance` | GET | instance |
| `delete-instance` | DELETE | instance |
| `update-instance` | PATCH | instance |
| `get-instance-status-history` | GET | instance |
| `get-all-interface` | GET | instance |
| `get-all-machine` | GET | machine |
| `get-all-network-security-group` | GET | network-security-group |
| `create-network-security-group` | POST | network-security-group |
| `get-network-security-group` | GET | network-security-group |
| `update-network-security-group` | PATCH | network-security-group |
| `delete-network-security-group` | DELETE | network-security-group |

## Contract

Pinned API 2.0.0, source commit `d7f1b5b675cbad7c7630389ea555d3e214b1ee1e`, SHA-256 `37f9f31905670e312f1fb5d6bf806bad19a9ba3c561bba7ae5ec3624d9742211`. requests.json includes exact paths, parameters, caller-role descriptions, request schemas, response codes and referenced schemas. The course contract matches the pinned infrastructure source. Compare your deployment revision before using writes; if it differs, obtain its matching contract. No captured responses or browser rehearsal outcomes are included. Human-facing terms say DSX Services; technical API paths, schema names and source identifiers remain exact.
