<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Host onboarding and site setup

Sources: [REST host ingestion](https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ingesting-hosts-rest-api),
and [site setup parity](https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/site-setup-api-parity).
See [source/version notes](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/api.md).

## Preconditions

Establish the existing site ID, functioning BMC DHCP forwarding, host BMC MAC,
chassis serial, and first-contact BMC credentials. The canonical workflow is
provider-side. Tenant access to Expected Machine registration depends on effective
targeted-instance-creation capability at the site; do not assume all tenants have it.

Use REST where the deployed version supports it. Current public parity
notes cover site BMC/host UEFI/DPU UEFI credentials, Expected Machines, measured-boot
trust, and Site Explorer actions. Consult that page to verify REST coverage for
the deployment; report unsupported operations as blockers.

## Registration and verification

Prepare deployment-matched Expected Machine input. The REST guide lists `siteId`,
`bmcMacAddress`, and `chassisSerialNumber` as required. First-contact credentials are
optional in schema but necessary in practice unless the configured credential
sources supply them. Send secrets through a protected input/file or stdin, not
inline arguments or conversation output.

Use individual create/update or documented batch operations for the intended
machines. Match REST bodies to the deployed schema, including camelCase field names.

Registration is not completed ingestion. Observe discovery, preingestion,
DPU pairing/provisioning, host initialization, validation, and readiness using the
actual state reports. Some phases depend on hardware/site policy. A temporary
predicted host ID can change after hardware discovery; correlate serial/BMC and
REST/controller identifiers rather than assuming one ID throughout.

Check Machine readiness and `isUsableByTenant` before moving to compute allocation
or instance provisioning. Use [inventory and diagnostics](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/inventory-and-diagnostics.md)
for failed discovery or stalled states.

## Trust and recovery scope

Measured-boot approval has a target and persistence mode. Prefer the exact
machine/profile and intended duration; do not turn a request for one host into a
wildcard persistent trust rule. Fetch the current measured-boot operation docs
before proposing approval or removal.

Site Explorer `ClearError` and `ReExplore` are actions, not inspection. Current
REST semantics distinguish `EndpointIds` (BMC IP addresses) from `All`. Preserve
the requested target. DPU OS installation and recovery can also reboot/power-cycle
the host; consult the relevant runbook and user's operational scope first.
