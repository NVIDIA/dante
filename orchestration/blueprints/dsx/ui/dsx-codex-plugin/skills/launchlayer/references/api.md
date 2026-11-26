<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Launch Layer REST APIs

## Select the service and contract

Launch Layer exposes multiple REST services. Compute API owns requests and
instances; VPC owns networks. Compute-provisioning exposes both bare-metal and
virtual-instance resource operations. Use the [VMaaS guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/vmaas/references/api.md)
for the VM-specific routes. Do not infer two independent API servers from the
Launch Layer and VMaaS names.

The bundled files are OpenAPI 3.1.0 snapshots captured on 2026-09-28. **Served**
means downloaded from the running service; **source** means copied from the
source tree, without a verified match to its deployed image. They are reference
contracts, not connection settings or evidence of current service health.
[Provenance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/api-schema-provenance.json) records exact byte hashes,
source paths, origins, the observed image tag, and retrieval results.

## Schema catalog

Read only the schema for the selected service. Search its `paths` and follow the
request/response `$ref` entries into `components.schemas`; do not load every
schema for a simple question. Preserve case-sensitive parameter names.

| Service / schema | Origin | Main operations |
| --- | --- | --- |
| [compute-api](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/openapi/compute-api.openapi.yaml) | Source | `GET, POST /v1/requests`; `GET /v1/requests/{request_id}`; `GET, DELETE /v1/instances`; `GET, PUT /v1/instances/{instance_id}` |
| [vpc](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/openapi/vpc.openapi.yaml) | Source | `GET, POST /v1/vpcs`; `GET, PUT, DELETE /v1/vpcs/{vpcID}`; `GET /v1/power/profiles` |
| [compute-provisioning](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/openapi/compute-provisioning.openapi.yaml) | Served | `GET, POST, PATCH, DELETE /v1/baremetal-instances`; `GET /v1/baremetal-instances/{id}`; equivalent `/v1/virtual-instances` routes; `POST /v1/events`; `GET /v1/status` |
| [inventory](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/openapi/inventory.openapi.yaml) | Served | Machine reads, host CRUD, inventory CRUD/batch/sync; see `/v1/machines`, `/v1/hosts`, `/v1/inventory` |
| [tenant-mgmt](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/openapi/tenant-mgmt.openapi.yaml) | Source | `GET, POST /v1/tenants`; `GET, PUT, DELETE /v1/tenants/{org_id}`; `GET, POST /v1/tenants/settings` |
| [settings](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/openapi/settings.openapi.yaml) | Served | `GET, PATCH /v1/settings`; instance-type and provisioning-profile operations |
| [events](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/openapi/events.openapi.yaml) | Served | `GET, POST /v1/events/metering` |
| [events-monitor](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/openapi/events-monitor.openapi.yaml) | Served | `GET /v1/ping`; `GET /healthz` |

This is a discovery index, not a replacement for request bodies, responses,
filters, or security definitions in the YAML. Collection-level delete/patch
operations must use the schema's actual selector/body; do not turn them into
invented per-ID routes. The Compute API snapshot uses `/v1/requests` for creation;
its instance collection has no documented POST in this snapshot.

## Discover the live endpoints and documentation

For a live question, reuse the user's selected deployment and authorized access.
Use existing saved service endpoints directly. Discover Service/Ingress/Gateway
endpoints and backends only for requested setup or an actual connection failure.
A ClusterIP is internal, not a listener on the SSH host's address.
Do not copy historical lab IPs into a new environment or use NICo connection
credentials/routing for these services. The bundled `launchlayer_read.py` uses
independent saved service profiles; see [live read access](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/service-read-access.md).

In the inspected deployment, compute-api, vpc, settings, tenant-mgmt, events, and
events-monitor lived in `launchlayer-csc`; inventory and compute-provisioning lived
in `launchlayer-dh`. These are discovery hints, not universal namespace defaults.

| Service | Observed OpenAPI / Swagger behavior on 2026-09-28 |
| --- | --- |
| compute-provisioning, inventory, settings, events, events-monitor | `GET /openapi.yaml` returned OpenAPI YAML; `GET /swagger/index.html` returned Swagger UI; both HTTP 200 |
| tenant-mgmt | Both paths returned HTTP 404 from a responding service; source schema available |
| compute-api, vpc | Connection refused; no documentation handler was found in the inspected source; source schemas available |
| vm-images | Not deployed; source schema available through the VMaaS guide |

Verify a response is a schema with `openapi` and `paths`, not an HTML login page
with HTTP 200. Do not assume `/openapi.json` or promise a schema route merely
because the source contains an OpenAPI file. A down service's serving capability
remains unverified until checked. Expose no new listener just to answer a schema
question; supply the bundled file when no live route is available.

## Version, authentication, and evidence limits

The observed image tag was `fd96e71dc364-acceptance20260921`; source Git revision
matching was not established. The served compute-provisioning, inventory, and
settings schemas differed from the source copies. The bundled files for those
services use the served bytes. In particular, the served settings schema includes
instance-type and provisioning-profile endpoints missing from that source copy.
Dante's older SP15 demo references another build; do not treat it as the version
of every current deployment.

Many schemas describe JWT/authz enforcement by an Envoy sidecar. The lab's direct
service GETs could succeed without a bearer, which does not define production
gateway authentication. Resolve the actual gateway, identity, tenant scope, and
operation-level security; absence of a top-level `security` field is not proof
that authentication is unnecessary. Preserve the selected deployment's TLS trust.

Schema existence, HTTP availability, controller readiness, successful provisioning,
and guest boot are separate claims. Inspection and schema questions authorize
reads, not resource creation, repair, or exposure changes. For authorized writes,
validate the request against the selected schema and read back the resulting
resource/status; do not infer completion from an accepted request.
