# QA source changes relative to the pinned canonical revision

Baseline: canonical `forgeqa/forge-qa-automation` develop commit `ff3692a0662f90e0b5ab3eab1606a385fbb12a69`. The patch template reproduces the r14 source changes after site configuration is rendered. The original 193 identities, the approved 191 identities and their 154/37 partition are retained independently from source changes.

## Actual assertion changes

The whole patch must not be described as assertion-unchanged. The r14 FNN increment preserved existing assertions relative to r13, but the cumulative patch contains these earlier changes:

| Existing test | Assertion change | Reason |
| --- | --- | --- |
| `test_create_tenant_account_missing_fields` (T3090817) | Replaced two alternatives accepting either 400 or 403 with a provider-authenticated loop requiring exactly 400, the validation message and a `tenantOrg` field error. | Provider ID is optional; the test now omits or empties the actual required tenant identity and checks field validation rather than accidentally accepting a permission denial. |
| `test_provider_access_to_instance_types` | Added an assertion that the real provider tenant-account response contains a tenant ID. No previous assertion was removed. | Replaced unsupported `GET tenant` setup with `GET tenant/account` and uses its `tenantId` field. |

`provenance/assertion-changes.json` lists exact added/removed assertion source for each changed function. It also identifies new setup/cleanup assertions in the temporary machine association and invitation fixtures. All other pre-existing assertion ASTs in changed files match the canonical base. No xfails, manufactured API responses or pass-on-error behavior were added.

## Fixture and harness changes

| Files/area | Change | Preserved boundary |
| --- | --- | --- |
| Root and CLI conftest | Explicit runtime machine allowlist. | No implicit selection of another host for destructive lifecycle operations. |
| Auth helper, Starfleet adapter, conftest and role decorators | Opt-in real Keycloak client credentials with separate provider, tenant, viewer and invitee identities; refresh normal CLI tokens but preserve deliberate missing/invalid-token cases. Skip a role case only when disconnected-site credentials actually combine privileges. | Real authorization requests and original permission assertions. The flag alone is not proof of independent roles. |
| Product URL and admin CLI adapter | Configurable API product segment and supplied mTLS paths; disable automatic certificate management only when all three certificate paths are supplied. | Actual REST/Core APIs, not response shims. |
| Site constants and OS map | Explicit disconnected-site registration, actual VNI pools and a verified tenant-visible QA OS entry. | Existing CI OS-map guard. The template supplies site/OS/VNI inputs rather than committing runtime identities. |
| Generic OS delete/cloud-init tests | Choose iPXE record setup on a site without image-based OS support. | Existing deletion, cloud-init, phone-home and update assertions. These are record tests, not boot proof. |
| Tenant invitation update | Create a dedicated invited account and remove only that account afterward; accept asynchronous DELETE and poll to 404. | Existing update assertions and completed cleanup. |
| Provider machine metadata | Create and clean a temporary instance-type association for the canonical allowlisted Ready host. | Original metadata test body and assertions; no VM allocation. |
| Machine labels | Query the allowlisted host ID instead of choosing the first site machine. | Original label preservation/restoration assertions. |
| Reboot, extension and NSG OS fixtures | Optional site iPXE/user-data inputs, including distinct reboot script. | Default hardware setup and all lifecycle/extension/NSG assertions. |
| Three extension/NSG instance network fixtures | Shared validated `NICO_TEST_NETWORK_MODEL=auto|fnn`. Explicit FNN reuses the existing provision/cleanup branch for a true one-DPU host. | Actual DPU count, nativeNetworking capability check, service pod specs and existing test methods. Default `auto` hardware policy is unchanged. |
| Runner | Record exact requested identities and actual pytest exit. Default per-case safety timeout is 7200 seconds rather than 1200. | Original native lifecycle waits, test membership and test assertions. |
| TestWave renderer | Require an explicit `taskrun_timeout` before launch; the full slow-profile example budgets 12 hours instead of hardcoding six hours. | Per-case timeouts, selected tests, assertions and active TaskRuns. |

The FNN selector affects eight original cases: `test_instance_not_ready_before_ext_service_ready`, `test_instance_fails_with_invalid_image_ext_service`, `test_upgrade_extension_service_version_on_running_instance`, `test_remove_extension_service_from_instance`, `test_single_instance_single_service_full_lifecycle`, `test_deploy_with_observability_reaches_ready`, `test_create_instance_with_security_group`, and `test_update_instance_add_security_group`. VPC-only NSG API cases retain their original legacy VPC setup. The seven selector unit checks are separate checks and are not added to the 191 acceptance cases.

## Exclusions and evidence

The two original API exclusions are machine association with an invalid machine ID and VPC creation with an NSG. Their full identities are in `manifests/exclusions.json`. Additional exclusions and the final retained suite remain pending actual completed run results.

Offline collection, package checks and source-hash comparisons do not prove live simulator fidelity. The default source lock remains historical r14. The optional r15 candidate adds a bounded tolerance for the exact current missing-prefix inventory error in two readiness helpers. It logs that error and still requires Ready before the existing deadline; stale history, ambiguous timestamps, missing history, different errors and persistent Error remain nonpassing. No existing integration test definition, decorator, assertion, timeout or membership changed in this increment. Its 32 focused regression checks and 45 focused-plus-adjacent unit checks are separate from gate execution.

The immutable r15 overlay differs from r14 only in `lib/api/utils.py`, `tests/api/vpc_prefix/test_api_vpc_prefix_crud.py` and the new `tests/unit/test_vpc_prefix_readiness.py`. Exact offline collection of 191 cases passed with CI/FNN enabled and networking disabled. Live verification against unpatched NICo remains pending. The package neither applies nor requires a production NICo prefix implementation patch, and does not yet claim that patch can be removed without affecting results.
