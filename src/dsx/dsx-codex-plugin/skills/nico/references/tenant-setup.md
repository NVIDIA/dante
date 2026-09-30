<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Tenant setup that can be run on the selected stack

Read this for tenant creation, tenant invitations, and failed tenant how-to
commands. NICo associates one Tenant with an organization. IdP membership makes
the caller eligible; `tenant current` initializes the NICo Tenant; a provider's
Tenant Account invitation and tenant acceptance establish their relationship.
Compute/network allocations are a subsequent operation with their own scope.

## Answer tenant inventory requests with live results

For “show all tenants, their account status, and site allocations”, execute the
[live inspection contract](response-presentation.md#complete-requested-live-inspection).
Read the complete provider-visible Tenant Account, Allocation, and Site collections
on the selected connection. In demo questions use `nico_read.py` REST resources
`tenant/account`, `allocation`, and `site` with `--all`. Apply the selected site
filter only where supported; Tenant Accounts remain organization-scoped.

Start from Tenant Accounts and join allocations by the actual tenant identity,
then resolve allocation site IDs against Site records. Include every visible
account, including Invited accounts and accounts with no allocations in scope.
Only say “no allocations” when the relevant allocation read is complete; otherwise
say that allocation coverage is incomplete or unavailable. Report tenant/org,
account status, and allocated sites in a compact table when useful, then explain
the creation workflow. Include Tenant Account links using `account.id` (not
`tenantId`) and relevant Site/Allocation links in Resources. Reading metadata or
describing these queries does not satisfy the inventory request. These reads do
not authorize tenant initialization, invitations, acceptance, or allocation writes.

## Establish the prerequisites for the selected workflow

Resolve the saved connection using [connections](connections.md). Determine the
actual API base, gateway prefix, API segment, provider organization, authentication
mode, and execution host. A loopback address belongs to that host. Never transplant
a prior environment's port, realm, organization, or client.

Use this turn's account reads to ground the answer; metadata alone is insufficient.
Summarize agent-side verification in prose; display commands only when requested
under [presentation](response-presentation.md#show-commands-only-when-requested).
A successful bundled read does not verify a separately composed shell login. Test
an authentication procedure and a metadata read only before describing that exact
user procedure as tested. Missing
tenant credentials are an explicit prerequisite for conditional **not executed**
examples, not a reason to replace the tenant workflow with provider diagnostics.
If the target is known to be unreachable or login failed, lead with that access
prerequisite and a narrow next check; do not claim dependent writes are runnable.

Check the API's metadata and matching schema/handler before relying on inferred
provider IDs, list filters, or acceptance payloads. For exact commands, payloads, or execution, a metadata version of `dev` requires
deployment image/source evidence to choose the matching revision. A conceptual
tenant workflow does not need a version-compatibility disclaimer. Before
using or supplying requested `nicocli` commands, check the installed help separately;
if the CLI is absent, label examples as syntax-checked or unverified. Do not add
curl alternatives unless requested.

How-to questions allow these observational checks, not tenant/IdP provisioning.
`infrastructure-provider current`, `tenant current`, and `service-account current`
can initialize entities despite using GET. Keep those calls in the proposed setup
sequence unless their execution is already authorized. An invited tenant uses
`tenant current`; an OAuth service-account token does not imply that it should use
NICo's combined provider/tenant `service-account current` setup path.

## Prepare each identity explicitly

For NICo's Keycloak authentication mode, use the **configured realm** and its
documented `<tenant-org>:TENANT_ADMIN` realm-role convention. The org prefix is
what NICo reads as membership; changing a REST URL or creating a Keycloak
Organization object does not grant it. A separate realm is not needed for each
tenant. For custom issuer mappings, use the deployment's mapping instead.

- Automation: use a confidential OIDC client with service accounts enabled, assign
  the tenant role to its service-account user, and verify NICo permits service
  accounts. The resulting token needs `client_id`, a nonempty `sub`, the required
  realm role, and an issuer accepted by this deployment.
- Human login: verify the required user profile/login fields and a stable, unique
  `oidc_id` attribute with a mapper that includes it in the token. Some Keycloak
  user-profile settings discard unmanaged attributes even after a successful
  update; inspect the resulting attribute and claim. Do not silently change realm
  policy as part of a how-to or substitute a client-credentials flow for a human.

Identify which Keycloak client/user already exists and which is proposed. Include
the actual IdP preparation needed before tenant login; do not give an unexplained
`TENANT_TOKEN` or imply the existing provider credential can access a new org.
Token acquisition must follow the selected issuer/routing configuration; a new
port-forward can change the token's issuer and make it unusable by NICo.

For a normal tenant how-to, state the two authentication prerequisites briefly:
provider access for the selected provider org, and a fresh tenant login carrying
the new org's role. Reuse existing authentication and describe any missing IdP
setup before the dependent resource steps. In requested commands, explain any
distinct `PROVIDER_TOKEN` and `TENANT_TOKEN` inputs. Do not imply the
provider credential can authenticate as the new tenant.

Show full token-acquisition commands only when the user asks for those commands,
following [CLI/auth](cli-and-auth.md#verified-shell-authentication). Kubernetes Secret
retrieval by the saved connection is not a tenant-creation step. An authentication
setup request or login blocker alone does not request command output. In requested
command guidance, put any necessary login section before the resource commands and
include only the requested interface(s). When both are requested, label the
**nicocli** and **curl** workflows separately; never combine them in a dispatcher.
Keep login and requests in compatible shell scope.

For a direct client-credentials exchange, encode the form with a library, pass it
to curl on stdin, and keep the secret/token out of argv and logs. With
`--data-binary @-`, Python must use `sys.stdout.write(urlencode(...))`: `print(...)`
adds a newline to the final form field and can cause `invalid_client`. Validate
that `.access_token` is a nonempty string with `jq -er`, propagate pipeline errors,
and unset stale token variables before acquisition. Do not print decoded tokens;
inspect only necessary nonsecret claims privately.

## Inspect the provider/tenant pair and resume from its actual state

Read every page of the provider-visible Tenant Account list before asserting
absence. Match both `tenantOrg` and `infrastructureProviderOrg` exactly, and record
the matching account's ID and status. `tenantOrg` is not a supported server-side
filter in the reviewed schema; filter the complete results locally. Use supported
provider/tenant ID filters only when the deployed version requires or supports
them. Rolling guide examples and deployed handlers can differ on required filters.
An incomplete list is insufficient evidence to create another invitation.

| Observed pair | Next operation |
| --- | --- |
| Absent in complete inventory | Initialize the intended provider/tenant if necessary, create one provider invitation, capture the returned ID, then accept as the tenant. |
| One `Invited` account | Reuse that ID; initialize the tenant if necessary, then accept as the tenant. Do not create again. |
| One `Ready` account | Verify the pair and report setup complete; skip creation and acceptance. |
| Other state, multiple matches, or incomplete coverage | Inspect the specific discrepancy before submitting dependent writes. |

After an ambiguous POST/PATCH result, inspect the exact pair/account again before
retrying. Do not attach automatic retries to these writes or treat an accepted
request as completion. Read back the account with the intended identity and
require the correct pair and `status: "Ready"` before reporting acceptance.

## Explain the workflow and supply commands only on request

Follow [presentation](response-presentation.md#show-commands-only-when-requested):
give a short workflow explanation and authentication prerequisites in prose.
Keep proposed steps prospective; label executable write examples **not executed**
when commands are requested. Keep the explanation proportional to the current branch: an existing invitation needs no
create recipe. Summarize background metadata/inventory checks.

Only when the user explicitly asks for commands, provide complete commands for the
requested interface(s) covering initialization, invitation, acceptance, and
verification as applicable. If both are requested, use separate **nicocli** and
**curl** blocks. The following authoring guidance applies to those requested blocks.
For an unspecified new organization, a clearly proposed literal such as `team-a`
keeps the example readable; it is not an observed or authorized resource. Show the
applicable path, not a configurable script covering every account state. Explain
Invited/Ready reuse briefly outside the new-account example. A compact read-back
of `id`, `tenantOrg`, `infrastructureProviderOrg`, and `status` with the expected
pair and Ready condition is sufficient for instructional verification.

Each independent command set defines its nonsecret settings and explicitly guards
any shared credential inputs; curl must not depend on running the CLI alternative.
Run each sequence in a Bash subshell with `set +x` and `set -euo pipefail`, require
nonempty tokens/inputs with `${VAR:?message}`, and keep dependent calls after
successful authentication. Define the provider and tenant prefixes from the
selected base/API segment and URL-encoded org components. Use shell quoting and
JSON encoders for user-selected values. Capture created IDs with a JSON parser
that fails for missing/empty IDs. Do not ask users to source an authentication
script; use the documented login prerequisite or private credential input.

The following is an **operation map for authoring**, not a runnable script. Resolve
the host, values, payload, current account state, pagination, and credentials
before turning it into a user command set. CLI global flags pin `--base-url`,
`--api-name`, and `--org`; provide the appropriate fresh token via `NICO_TOKEN`.

| Operation | `nicocli` command suffix | REST request relative to the appropriate org/API prefix |
| --- | --- | --- |
| API preflight | `metadata get` | `GET /metadata` |
| Account inventory | `tenant-account list --page-number N --page-size N --output json` | `GET /tenant/account?pageNumber=N&pageSize=N`, following `X-Pagination` |
| Provider initialization when needed | `infrastructure-provider current` | `GET /infrastructure-provider/current` with provider identity |
| Tenant initialization | `tenant current` | `GET /tenant/current` with tenant identity |
| New provider invitation | `tenant-account create --data "$BODY" --output json` | `POST /tenant/account`, JSON body containing the selected tenant org and other fields required by the deployed schema |
| Accept existing invitation | `tenant-account update --data '{}' "$ACCOUNT_ID"` | `PATCH /tenant/account/$ACCOUNT_ID`, JSON `{}`, with tenant identity when supported as below |
| Verify account | `tenant-account get --output json "$ACCOUNT_ID"` | `GET /tenant/account/$ACCOUNT_ID` |

Do not copy Markdown escapes into code: assignments contain plain URLs, names
such as `PROVIDER_TOKEN` contain literal underscores, and `--data` has no preceding
backslash. Check the inline Bash block with `bash -n`; syntax success alone is not a live
authentication or provisioning test. Never describe sample names, unavailable
credentials, or unexecuted writes as verified working commands.

## Acceptance payload and sources

Reviewed 2026-09-21. The current Day 1 guide documents empty-body acceptance. The
handler and schema at upstream revision
`12570fbe59c078773eff3a280a204bb550e8fa7b` also accept `{}` for an `Invited` account
and set its contact to the caller. API prose mentioning `tenantContactId` does not
make the field mandatory in that revision. Confirm the deployed behavior before
using this shortcut; if a different version requires a contact ID, retrieve the
actual requesting user ID through that version's documented interface. Do not
invent one or combine acceptance with provider capability changes.

- [Day 1 tenant management](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management)
- [Keycloak tenant setup and identity prerequisites](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management-with-keycloak)
- [API metadata](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/metadata/get-metadata)
- [Create Tenant Account](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/tenant-account/create-tenant-account)
- [Update/accept Tenant Account](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/tenant-account/update-tenant-account)
- [Reviewed OpenAPI schema](https://github.com/dsx-ai-factory/infra-controller/blob/12570fbe59c078773eff3a280a204bb550e8fa7b/rest-api/openapi/spec.yaml)
- [Reviewed account handler](https://github.com/dsx-ai-factory/infra-controller/blob/12570fbe59c078773eff3a280a204bb550e8fa7b/rest-api/api/pkg/api/handler/tenantaccount.go)
- [Version/source selection](api.md)
