# DSX internal clients

This directory contains internal clients and support libraries owned by the
DSX task family in `src/dante/tasks/dsx`.

- `nico` owns NICo deployment, endpoint forwarding, diagnostics, mock data,
  OpenAPI support, shared release configuration, and task SSH connections.
- `nico_lab` owns NICo lab-host lifecycle, including source checkout, image
  builds, registries, Kubernetes runtimes, and system snapshots.

New DSX-specific client packages should be added below this directory. Shared
Dante infrastructure belongs directly under `src/dante/pkg` only when it has
non-DSX consumers.
