# Spark tenant provisioning: merge report

Status checked September 11, 2026. The integration source is Kyle's private
[DANTE branch](https://github.com/kfelternv/dante/tree/codex/spark-tenant-integration).
The [reproduction notes](README.md) contain pinned sources, local image builds,
Helm values, network setup and the real QA commands. This is not yet a verified
empty-Spark, unattended rebuild.

## Merge queue

| Change | PR / destination | Status and next action |
|---|---|---|
| Blank managed hosts, separate DPU installer, tenant routing and metadata | [DANTE #63](https://github.com/NVIDIA/dante/pull/63) | Open, approved; needs current-head lifecycle validation. |
| VM-backed default workflow instead of Machine-a-tron | [DANTE #48](https://github.com/NVIDIA/dante/pull/48) | Open; this behavior is also present in the integration branch. Reconcile the overlap before merging. |
| Current Nico Vault FQDN | [DANTE #46](https://github.com/NVIDIA/dante/pull/46) | Open draft; check against current main before retaining as a separate requirement. |
| LL event-bus and deployment tasks, local-image setup, database waits | DANTE follow-up PR needed | Integration includes Will's four task commits and the six local runtime fixes. No LL product source was modified. |
| TCP DNS relay and DPU EVPN cleanup | DANTE follow-up PR needed | Regression tests and fixes are in the integration checkout; required for the successful LL install/delete cycle. |
| Pinned runner builds, QA workflows, local service routes, Helm values and handoff | DANTE follow-up PR needed | Included under this directory; retain the limitations in the README. |
| Native ARM TestWave artifact uploader | [TestWave source](https://gitlab-master.nvidia.com/testwave/testwave) | One-line Dockerfile patch is preserved in `qa/testwave-native-arm.patch`; still needs an upstream MR. |
| Explicit virtio OS image disk | [Nico #5948](https://github.com/dsx-ai-factory/infra-controller/pull/5948) | Merged September 11. No duplicate implementation PR needed. |
| Document blank virtio disk selection | [Nico #6002](https://github.com/dsx-ai-factory/infra-controller/pull/6002) | Open; documentation follow-up. |
| Detach bootstrap config drive before tenant provisioning | [vmctl #171](https://github.com/NVIDIA-dev/vmctl/pull/171) | Merged. DANTE still needs its vendored vmctl updated to include it. |

Suggested order: finish #63 and reconcile #48, then merge the LL/setup and
QA follow-ups. Update DANTE's vendored vmctl before claiming a clean rebuild.
Do not replace #63 with a duplicate PR containing the same tenant changes.
The TestWave patch is available here for reproduction, but that does not mean
it is merged into TestWave.

## What passed, and what did not

The earlier result was **84 passes across five selected suites**, not all
tests in either repository. The selected LL lifecycle run provisioned Rocky
10.2 ARM64 onto a blank host through LL and Nico, verified SSH with the
QA-generated key, and deleted the instance and VPC. No manual intervention
occurred during that final lifecycle run. Earlier failed runs still count as
failed attempts and are not erased by the rerun.

| Full repository run | Collected | Status |
|---|---:|---|
| [Nico QA](http://127.0.0.1:8895/taskruns/spark-qa/nico-full-qa-run-zfrjv?cluster=sp15) | 2,017 | Started; missing API auth configuration produces skips. |
| [LL QA](http://127.0.0.1:8895/taskruns/spark-qa/launchlayer-full-qa-run-84s0o?cluster=sp15) | 1,669 | Started; missing services and role scopes produce failures/errors. |

These localhost links require the SP15 TestWave UI tunnel on port 8895.
Neither full repository is established as passing. No QA assertions were
modified. Nico's upstream QA hook suppresses some HTTP exceptions; any such
warning needs separate investigation and must not be advertised as a verified
pass. The selected LL run used empty security groups, so it did not validate
the full security-group or permission matrix.

## Remaining work

1. Configure the full Nico QA suite for the lab's real Keycloak authentication,
   without pretending SP15 is another site or assigning fake credentials.
2. Supply the missing LL services and distinct role scopes needed by the full
   tests. Preserve failures, errors, skips and expected failures in the report.
3. Finish the upstream TestWave MR and DANTE's vmctl vendor update.
4. Turn the captured deployment steps into one repeatable workflow, then
   validate a fresh rebuild using the exact published commits.
5. Revalidate tenant isolation and broader host counts. BMC helpers still use
   x86 emulation; the result is not physical-DPU or production-security proof.

## Local checks for the consolidated changes

DANTE formatting, build, full Go vet, focused DNS regression, LL/event-bus
task tests, DPU shim tests/vet, strict documentation build, shell/Python syntax
and whitespace checks passed. The secret scan reported no findings. Generated
npm lockfiles, compiled binaries, private keys and credentials are not part of
the source changes. These checks do not replace the unfinished full QA runs.
