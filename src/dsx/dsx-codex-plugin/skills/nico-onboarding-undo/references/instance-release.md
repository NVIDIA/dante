<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Instance release execution

Use the deployment-matched [Delete Instance API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/instance/delete-instance)
and [list API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/instance/get-all-instance).
The API termination is asynchronous. The helper does not delete an Allocation,
Machine, registration, type association, or prerequisite; it sends only the
selected Instance's DELETE, without force, repair-tenant, or cascade options.

## Select and preview

`scripts/nico_instance_release.py list --connection NAME` reads all pages of the
visible instance collection. Optional `--site UUID` and `--tenant UUID` filter the
complete result locally. Display the returned tenant and Site IDs to disambiguate
names, including instances created outside any onboarding journal. Unplaced and
terminating instances remain visible but cannot be selected for this release flow.
The list performs no writes and does not require a saved onboarding run.

Before execution, verify the chosen deployment's DELETE contract and the actual
tenant organization/role allowed to delete the selected ID. An inventory row's
`tenantId` is not an organization name. Use an existing matching tenant connection
when required; do not guess an org, acquire new credentials, or change the default.
Use the matching provider connection for Site/Machine verification. Missing access
is a concrete blocker, not permission to widen scope.

Create a fresh release record outside the checkout/cache, normally under
`~/.local/state/nico/instance-releases/`. These are agent-side examples:

```sh
python3 <plugin-root>/scripts/nico_instance_release.py plan --connection TENANT_CONNECTION --provider-connection PROVIDER_CONNECTION --site SITE_UUID --instance INSTANCE_UUID --record /user/state/nico/instance-releases/selected.json
python3 <plugin-root>/scripts/nico_instance_release.py apply --record /user/state/nico/instance-releases/selected.json --execute
python3 <plugin-root>/scripts/nico_instance_release.py check --record /user/state/nico/instance-releases/selected.json
```

Omit `--provider-connection` only when the same saved context can verify the Site
and Machine. Plan records exact instance identity, placement, Machine/type
association, and both pinned endpoint/org/API/Site contexts. Plan writes only local
bookkeeping, not infrastructure. Reuse that record to check/resume a pending release;
do not create another record for an uncertain attempt. It does not fabricate a
forward creation record or claim ownership of the selected Instance.

## Release and verify

After selection and concrete authorization, apply once. The helper rereads the
Instance, Site, and Machine before writing and rejects changed identity, placement,
target, or allocation evidence. It records the attempt before network I/O. Check
boundedly after acceptance or an uncertain result; do not blindly resend DELETE.
A 409/4xx does not authorize removal of dependencies or another instance.

Instance absence needs canonical detail plus complete same-context inventory and
a visible Site. Machine release requires the recorded Machine and type association,
`status` Ready/Reset, and explicit `instanceId: null` and `tenantId: null` in the
REST response. The [Machine API](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/machine/get-machine)
reports assignment through those IDs. `allocationStatus` is derived by nico-ui;
do not require that UI field from REST. If a response also returns
`allocationStatus` or `isAssigned`, they must confirm Unallocated or false.
If any check is denied, inconsistent, or incomplete, report the exact pending check.
Use the forward guide's bounded polling (normally up to twelve minutes), with
meaningful updates. Do not add an unrequested background monitor.

The helper's `released` means the selected Instance is gone and the Machine gate
passes. Before saying another onboarding run can launch, verify the retained tenant
account, compute/network Allocations, VPC/address space, fabric and OS still pass
their applicable guide gates. Failure is reported without deleting or rebuilding
them. Keep the original onboarding journal and release record as history. Start a
new onboarding journal for the next pass, marking exact reused resources in order.
