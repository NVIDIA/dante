# What needs to merge to reproduce LL tests on Spark

| Repository | What needs to merge | Why |
| --- | --- | --- |
| DANTE | [PR #66](https://github.com/NVIDIA/dante/pull/66) | The combined tenant-provisioning fixes, LaunchLayer deployment tasks, and TestWave setup used on SP15. Includes the work from #63 and #48; those do not need separate merges. |

Already merged: [Nico #5948](https://github.com/dsx-ai-factory/infra-controller/pull/5948)
and [vmctl #171](https://github.com/NVIDIA-dev/vmctl/pull/171).
No TestWave, LaunchLayer product-code, or QA-test PR is required. TestWave was
run as a separate component. The supplied TestWave ARM patch only records the
local source-build workaround used when the published image was unavailable;
it is not a merge dependency. Nico #6002 is documentation only.

Still missing from a clean checkout: DANTE must include the updated vmctl
version, and the documented setup steps need a fresh rebuild check. Merging
#66 alone does not yet provide a verified unattended install.

To reproduce the tested setup now, use [Kyle's integration branch](https://github.com/kfelternv/dante/tree/codex/spark-tenant-integration)
and the [setup instructions, pinned versions, and TestWave commands](README.md).

The result to reproduce is the selected LL VPC and bare-metal tests, including
Rocky ARM64 installation through Nico, SSH, and deletion. The full LL and Nico
test suites are not established as passing.
