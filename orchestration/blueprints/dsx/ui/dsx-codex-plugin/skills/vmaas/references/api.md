<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# VMaaS REST APIs

## Schemas and operations

VMaaS uses the shared Launch Layer `compute-provisioning` service for virtual
instances and a separate `vm-images` service for images. The shared service also
has bare-metal operations; do not describe it as a VM-only server or substitute
NICo's bare-metal API. Use the [Launch Layer API guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/api.md)
for compute requests, VPCs, tenancy, settings, and endpoint discovery.

| API / OpenAPI 3.1.0 schema | Origin | Operations |
| --- | --- | --- |
| [Virtual instances (compute-provisioning)](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/openapi/compute-provisioning.openapi.yaml) | Downloaded from the running service on 2026-09-28 | `GET, POST, PATCH, DELETE /v1/virtual-instances`; `GET /v1/virtual-instances/{id}` |
| [VM images](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/vmaas/references/openapi/vm-images.openapi.yaml) | Source snapshot; runtime match unverified | `GET, POST /v1/vm-images`; `GET, DELETE /v1/vm-images/{name}` |

Read `paths` and the referenced request/response schemas before providing bodies,
filters, selectors, or lifecycle states. PATCH and DELETE for virtual instances
are collection operations in this contract, not per-ID operations. The shared
schema also documents `/v1/events`, `/v1/status`, and `/v1/baremetal-instances`.

[Schema provenance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/api-schema-provenance.json) records hashes,
retrieval origins, source paths, and the image tag. The files are bundled with the
plugin; no source checkout or external helper is needed to read them. Do not call
them a universal VMaaS release contract. Prefer a matching live schema when one
is available and identify the source-only fallback when it is not.

Use [live read access](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/service-read-access.md) to select saved
service endpoints and invoke `vmaas_read.py`. The shared reader also supports
LaunchLayer compute requests, settings, and VPC reads through `launchlayer_read.py`.

## Served documentation and endpoint selection

The observed compute-provisioning service served OpenAPI YAML at `/openapi.yaml`
and Swagger UI at `/swagger/index.html`, both HTTP 200. These paths are relative
to its own service base URL; they are not paths under NICo's API base. The VM-image
schema was found in source only. Do not promise a served VM-image schema or invent
an `/openapi.json` endpoint.

Use the selected deployment's saved service routing and credentials directly.
Inspect Service, namespace, port and backends only during requested access setup
or an actual connection failure, rather than assuming a default host.
The observed compute-provisioning Service was in `launchlayer-dh`; that namespace
is a discovery hint, not a fixed requirement. A Kubernetes ClusterIP needs cluster
routing or forwarding from another host. Schema retrieval does not authorize
publishing a gateway, deploying a missing service, or changing authentication.

When asked to provide APIs or schemas, give a separate VMaaS table with the
relevant methods, service base, actual YAML links, and verified live documentation
URLs. State when only a source file is available. Resolve authentication from the
actual routing layer and operation's schema; the lab's unauthenticated GETs do
not establish production access requirements.

## Check VM readiness separately

A responding virtual-instance list or served schema does not establish an
operational VM service. Check the virtual-instance controller, VM-image service
and controller, available images/capacity, network and storage dependencies, and
the tenant cluster selected by the deployment. The inspected implementation's
VirtualInstance controller manages KubeVirt VM/VMI resources; its image controller
uses CDI DataVolumes. Verify that the selected deployment uses this implementation
before assuming those dependencies.

An empty successful inventory means no visible resources, not an absent service
or a working provisioning controller. Schema provenance describes the capture,
not current deployment health. Establish current configuration from current evidence.
For an actual VM, distinguish API acceptance, controller reconciliation, VM state,
guest boot, and reachability. No provisioning writes or guest-boot tests were part
of the schema capture.
