# What needs to merge to reproduce LL tests on Spark

| Repository | What needs to merge | Why |
| --- | --- | --- |
| DANTE | [PR #66](https://github.com/NVIDIA/dante/pull/66) | The combined tenant-provisioning fixes, LaunchLayer deployment tasks, and TestWave setup used on SP15. Includes the work from #63 and #48; those do not need separate merges. |
| TestWave | ARM artifact-uploader fix: [patch](qa/testwave-native-arm.patch), upstream MR not yet opened | Removes the hardcoded x86 build target so the uploader runs on Spark. Apply the supplied patch until it is merged. |

Already merged: [Nico #5948](https://github.com/dsx-ai-factory/infra-controller/pull/5948)
and [vmctl #171](https://github.com/NVIDIA-dev/vmctl/pull/171).
No LaunchLayer product-code or QA-test changes need merging. Nico #6002 is
documentation only, not required to reproduce the tests.

Still missing from a clean checkout: DANTE must include the updated vmctl
version, and the documented setup steps need a fresh rebuild check. Merging
#66 alone does not yet provide a verified unattended install.

To reproduce the tested setup now, use [Kyle's integration branch](https://github.com/kfelternv/dante/tree/codex/spark-tenant-integration)
and the [setup instructions, pinned versions, and TestWave commands](README.md).

The result to reproduce is the selected LL VPC and bare-metal tests, including
Rocky ARM64 installation through Nico, SSH, and deletion. The full LL and Nico
test suites are not established as passing.
