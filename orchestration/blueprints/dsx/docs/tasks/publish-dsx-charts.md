<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# publish-dsx-charts

Publishes the Helm charts used by the DSX and NICo tasks to an OCI registry,
including their packaged dependencies. Chart names retain their upstream names.
The default destination is `oci://nvcr.io/0494871591892252/devtech-core`.

The catalog includes Launch Layer, Exchange, VMaaS, NICo prerequisites and
observability, modeled DPF, and RMS. Both pinned NICo source revisions and both
RMS revisions used by the runnable examples are included in one workflow.
Optional task charts, such as GPU Operator and Kyverno, are included as well.
Raw Kubernetes manifests are not Helm charts.

## Requirements

Run on a host with Git, Bash, Helm 3 with OCI support, Python 3 and PyYAML.
Building the batch command also requires the Go version in `src/dante/go.mod`.
Runtime chart selection also needs Python 3 and PyYAML on the host running Helm.
The Dante container and managed NICo hosts include them. On an existing Debian
or Ubuntu host, install `python3-yaml` before enabling chart selection.
The host needs access to the pinned Git repositories and original Helm
repositories. Private upstream Launch Layer and Exchange chart access is
separate from permission to publish to your destination team.

The original Launch Layer and VMaaS packages come from
`fcypcg1knhby/vmaas-dev`; Exchange comes from
`0837451325059433/components-dev`. If these versions are absent from the
destination, supply their respective authorized source keys below. A key for
`0494871591892252/devtech-core` alone does not grant access to those source teams.

Set `ngc.api_key` in the workspace YAML, or leave it empty and set
`NGC_PERSONAL_API_KEY`. The key is used automatically for NVCR chart operations;
it is not included in reports or command arguments. Existing Helm authentication
can be used when no key is configured. Keep private workspace copies outside
Git and do not upload them as artifacts.

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `chart_registry` | Global setting | Destination and per-chart overrides, described below. |
| `ngc_launchlayer_api_key` | Empty | Original Launch Layer/VMaaS source key, or `NGC_LAUNCHLAYER_API_KEY`. Used only for that exact source repository. |
| `ngc_exchange_api_key` | Empty | Original Exchange source key, or `NGC_EXCHANGE_API_KEY`. Used only for that exact source repository. |
| `work_dir` | `/var/tmp/dante-dsx-charts` | Dedicated absolute workspace for pristine checkouts, packages and `publication.json`. |
| `groups` | All | Any of `launch-layer`, `exchange`, `vmaas`, `nico`, `nico-dpf`, `rms`. |
| `sources` | Pinned catalog | Git `repository` and `revision` overrides keyed by `nico`, `nico-ci`, `rms`, `rms-release`, `doca-platform`, `exchange`. |
| `extra_charts` | Empty | Additional upstream packages, each with original `name`, exact `version` and HTTP or OCI parent `repository`. |
| `inventory_only` | `false` | Acquire pristine sources/packages and discover dependencies, without uploading charts. |

The source pins default to the image catalog's current NICo and RMS revisions;
the publication example explicitly shows the additional CI NICo revision, RMS
release revision, and DOCA source release. Overrides change the selected source
content and therefore its derived chart versions.

The Exchange catalog has one explicit source release recipe. After a confirmed
destination miss, if the original private `nats-event-bus:2.9.0` download returns
HTTP 403, it packages the public `dsx-ai-factory/dsx-exchange` v2.9.0 release at
commit `e0ce1b38c831fc107700caef948c35c1debaa262`. The chart keeps its original name
and is stamped `2.9.0` to match the Dante task; its source `appVersion: 0.2.0`
remains unchanged. Source version, content digest, Git repository and revision
are recorded in package annotations, and reports identify the source release.
This package is built from the public release rather than copied from the
inaccessible private archive. Destination authentication failures and other
upstream errors remain fatal. Source overrides still cannot replace different
content already published at `2.9.0`.

## Shared chart selection

Add the same global registry to a DSX workflow:

```yaml
ngc:
  api_key: "" # Or use NGC_PERSONAL_API_KEY.
global:
  block_on_exit: always
  visualizer:
    enabled: true
  chart_registry:
    repository: oci://nvcr.io/0494871591892252/devtech-core
```

| Registry field | Description |
| --- | --- |
| `repository` | OCI registry and parent namespace. |
| `enabled` | Defaults to `true`; `false` uses the original chart sources. |
| `version` | Optional common version override; normally leave unset to retain each chart's version. |
| `charts` | Overrides keyed by original chart name, with `repository`, `path`, `version`, and `enabled`. The final path component must remain the chart's name. |

Task `chart_registry` settings inherit the global configuration. For example:

```yaml
tasks:
  deploy-rms:
    chart_registry:
      charts:
        rack-manager:
          repository: oci://registry.example/my-team
  deploy-event-bus:
    chart_registry:
      enabled: false
```

Consumers prefer the selected OCI package. Only a confirmed missing chart
falls back to its original source; authentication, network, malformed-package,
and version-collision errors remain errors. An explicit original chart path or
reference bypasses automatic selection for that chart. Version-only and values
overrides retain registry preference. Deployment-specific values and runtime
chart modifications are applied locally after retrieving the pristine chart.

For NICo, explicit `chart_registry` settings on `deploy-nico-core`,
`deploy-nico-rest`, `deploy-nico-flow`, and `deploy-nico-site-agent` select the
pristine charts during `prepare-nico-lab-config`, before lab values and patches
are applied. Their original chart names are `nico`, `nico-rest`, `nico-flow`,
and `nico-rest-site-agent`. Unset release settings preserve preparation's
overrides. A release-wide repository/version/enablement choice applies to its
primary chart; explicit `charts` entries apply to the named charts. Parent
`nico` and nested `nico-flow` selections are independent.

A new explicit release selection requires preparation to run. Skipping it is
allowed when the workflow retains a successful preparation result with the same
selection; unrelated stage-only reruns and existing source-only workflows stay
supported. The release source must be the prepared output. Enabling a release
cache while preparation caching is disabled is rejected: enable preparation
caching and disable unwanted charts individually instead. An explicit external
`chart_path` remains a source override. Internal known leaf paths are protected
from parent hydration; a custom parent or unknown path inside the prepared
worktree requires moving the override outside that tree or disabling preparation
caching.

## Versions and preservation

Existing published upstream packages retain their exact `Chart.yaml` names and
versions, including a leading `v` where present. Source charts use the original
version plus `+source.<content-hash>` so two revisions with different content
cannot replace one another. An absent source version starts at `0.0.1`.
Helm represents `+` as `_` in the OCI tag while retaining `+` in chart metadata.

Dependencies remain bundled inside their unchanged parent package and are also
published individually. Children stored as source directories receive their own
source variants because unrelated parents can reuse generic names and versions
such as `crds:0.0.0`. Existing dependency `.tgz` packages retain their versions
unless different payloads collide, in which case both receive distinct source
variants. Reports retain the original version. Generated site values,
credentials and prepared deployment worktrees are not publication inputs.

The publisher compares existing chart content before reuse and rejects a
different artifact at the same name/version. OCI charts and containers share
the registry's name/tag space; a container occupying the selected tag is an
error. No existing versions are deleted or intentionally overwritten.

Publication overrides must resolve to the package's actual name and version;
the publisher does not relabel an upstream archive to satisfy a version override.

If a required source is inaccessible, the default inventory remains incomplete.
An operator can deliberately exclude individual charts with
`chart_registry.charts.<name>.enabled: false`; this changes the selected scope
and skips fetching those packages.
The report's `excluded` list records these deliberate omissions; a completed
selection does not claim that excluded charts were uploaded.

## Run

Use `docs/examples/dsx/charts/dante.yaml` as a template.
From the repository root:

```bash
cd src/dante
go run ./scripts/publish_dsx_charts \
  --workspace ../../docs/examples/dsx/charts --workflow charts-inventory
go run ./scripts/publish_dsx_charts \
  --workspace ../../docs/examples/dsx/charts --workflow charts-publish
```

Inventory first reuses matching charts already in the destination, then acquires
missing original packages and pristine Git checkouts to resolve real metadata
and dependency closure. It needs source access but does not
publish. A Dante dry run records the selected catalog without downloading or
publishing it. The batch entrypoint exits with the result while the regular
Dante task retains the workspace's Visualizer and `block_on_exit` behavior.

The `Dante DSX chart publication` GitHub Actions workflow exposes the same two
operations. Supply a prepared runner label and the `DSX_NVCR_KEY` Actions secret.
Optional `NGC_LAUNCHLAYER_API_KEY` and `NGC_EXCHANGE_API_KEY` Actions secrets
authorize their original source repositories when a destination chart is absent.
It uploads sanitized JSON reports; command output remains in Actions logs.

## Results

`reports/chart-publication.json` contains the aggregate result and selected
profile identities. Each workspace also records progress in
`work_dir/publication.json` before acquisition and after each publication.
Charts record name, selected version, source version/digest where applicable,
OCI reference, dependency status, group, origin, local package path and status. `complete` is true
only after all selected charts are verified available. Inventory reports have
`planned: true` and `complete: false`. Any unresolved acquisition, dependency,
collision or publication error keeps the result incomplete and exits nonzero.
