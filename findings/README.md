# NICo UI QA reconstruction findings

This directory records the static audit of the NICo QA automation suite and
the current `nico-ui` browser surface. It separates two different questions:

1. Which QA workflows are strategically most valuable, even when the UI does
   not expose them yet?
2. Which QA workflows can be reconstructed through the UI now, with the least
   overlap and the broadest practical NICo API coverage?

## Documents

- [Strategic top five](./nico-ui-qa-strategic-top-five.md) records the first
  audit: the largest, highest-value integration workflows and the UI gaps that
  prevent four of the five from being faithful browser tests today.
- [Current-UI top ten](./nico-ui-qa-expressible-top-ten.md) records the second
  audit: the ten tests selected for implementation now, the surface they cover,
  exact QA source locations, prerequisites, exclusions, and the recording plan.

## Audit snapshot

| Item | Audited state |
| --- | --- |
| Audit date | 2026-09-10 |
| QA repository | `forge-qa-automation`, clean `develop` at `6af1fee864ff6ca771a108128d4fb9c227ab19ea` |
| UI repository | `dante`, clean `main` at audit start at `d9895a53c7eee514c5a8d31b1c494dde272a23c7` |
| QA scan size | 116 `test_*.py` modules, 612 explicit `pytest.mark.T...` occurrences, plus IDs injected from nicocli maps |
| Method | Static source and transitive-fixture inspection; no live NICo mutations and no QA tests executed |

Parameterized cases and dynamically injected nicocli markers mean the marker
count is not a runtime test-case count.

## Executive result

The current-UI ten cover tenant-account acceptance, allocations, instance
types and machine associations, VPCs, classic subnets, FNN VPC prefixes,
network-security-group attachment, InfiniBand partitions, NVLink logical
partitions, and instance lifecycle/network replacement. The browser's normal
bootstrap also exercises the broad read-only inventory surface.

Two boundaries should remain explicit:

- The UI exposes positive Instance Batch creation, but the QA suite does not
  currently provide a sound passing positive oracle for it. Its nicocli case is
  a strict expected failure with the wrong request shape, while the valid
  explicit-IP negative is rejected by browser validation before the API call.
- The UI can list and attach an existing Network Security Group, but cannot
  create, edit, inspect rules for, or delete one. NSG setup is therefore a
  fixture prerequisite and is not counted as browser API coverage.

No reconstructed specs or recordings were generated as part of these audits.
The findings define what to implement next and how every resulting test should
be recorded.
