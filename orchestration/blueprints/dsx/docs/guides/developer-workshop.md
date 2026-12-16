<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->
# DSX Developer Workshop

DANTE serves the curated DSX developer course at `/dsx-workshop/` on the
shared HTTP port, beside `/nico-ui/` and the report visualizer. Open
`http://127.0.0.1:8888/dsx-workshop/` directly. Neither UI contains workshop navigation.
No additional server or container is needed. Existing `/workshop/` URLs redirect
to `/dsx-workshop/`, preserving asset paths and query parameters.

The course uses live requests through DANTE's same-origin NICo REST proxy,
including Day 2 reads. Only pressing **Send live request** submits the displayed
operation; selecting an operation does not execute it. Live writes change
deployed resources. The mode selector is removed and stored simulation
preferences are ignored. Simulator code is retained for isolated tests and
future use, but is not loaded by the course. Connection failures remain visible
errors and never fall back to simulated responses.

The Day 0 and Day 1 lessons use 41 distinct NICo REST operations. The CRUD
reference exposes 118 NICo REST operations. NICo delegates supported hardware
operations to RMS and DPF internally. The course does not require a direct RMS
browser API. **API endpoints** lists every method and proxy path, plus configured
Kubernetes, Temporal, Keycloak, OpenAPI and StratumSIM supporting routes. An
enabled route is configuration information, not a successful health probe.

Live mode discovers current site, tenant, host/DPU and Expected Machine IDs
through read-only NICo requests. Ambiguous or missing identities remain editable
placeholders. They are never filled with snapshot or simulated IDs. Successful
create/read responses supply IDs for subsequent requests in the current page
session. No bearer token is exposed to workshop JavaScript: the existing NICo
proxy supplies the configured development identity. Cross-origin targets and
unfilled placeholders are rejected before sending; redirects are not followed,
and timed-out mutations are not automatically retried.

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
    nico_rest_proxy:
      enabled: true
      path: /proxy/nico-rest/
      local_host: 127.0.0.1
      local_port: 18388
  dsx_workshop:
    enabled: true
    execution_mode: live
    site_name: workshop-stratumsim
    agent_workspace: /absolute/path/to/dante/orchestration/blueprints/dsx/ui/workshop
```

Publish Docker's port with `-p 127.0.0.1:8888:8888`. `agent_workspace` is
on the browser user's workstation, not inside DANTE's container. Leave it
empty for learners to choose their own folder. Do not put credentials in
public workshop defaults.

| Parameter | Default | Meaning |
| --- | --- | --- |
| `global.dsx_workshop.enabled` | `false` | Mount the workshop on the shared HTTP listener; requires `global.visualizer.enabled: true` for that listener. |
| `global.dsx_workshop.allow_container_exec` | `false` | Enable interactive root shells from the live Devlab rack. The generator enables this for deployments with a containerized management controller. Set it to `false` for a read-only rack view. |
| `global.dsx_workshop.site_name` | Empty | Exact NICo site name for live identity discovery and inventory filtering; empty requires a single unambiguous site. |
| `global.dsx_workshop.inventory_file` | Empty | Prepared Expected inventory manifest used for public fixture identities in creation examples. Credentials and free-form metadata are excluded; learners supply BMC credentials explicitly. |
| `global.dsx_workshop.execution_mode` | `live` | Requests always use the live DANTE proxy. Legacy `simulation` values are accepted for configuration compatibility but ignored. There is no browser mode selector. |
| `global.dsx_workshop.agent_workspace` | Empty | Optional local course folder used by desktop AI launchers; learners can override it in browser settings. |

Set up the lab from the laptop checkout using the [setup skill](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/setup-dsx-lab/SKILL.md). Open **Access AI Factory Lab Instances** to start the course. Each running component opens in its own terminal tab. The Visualizer checks its container identity and uses the deployment’s SSH connection to start the shell, even when the instance has no IP address. The rack refreshes every five seconds while visible. A stale observation keeps its timestamp and disables terminal links until the next successful refresh.

Use the loopback-published Visualizer for terminal access. The workspace requires standard execution and a pinned SSH host key. When the Infra UI is enabled, its development identity must also be enabled.

API template and infrastructure UI paths follow the Visualizer's configured
NICo proxy and UI paths. Runtime settings do not rewrite snapshot metadata. The NICo REST and Keycloak forwards must be reachable from the DANTE process; the workspace must configure the existing NICo proxy authentication. Replacing the runner while skipping release stages requires restoring those SSH forwards.
Verify current IDs, permissions and the selected source revision before using
copied command templates. Some course runbooks target the upstream course's
pinned DANTE version; use the reviewed workflow for your deployment.

Frontend source and assets live under `orchestration/blueprints/dsx/ui/workshop/`.
Backend handlers and tests live under `orchestration/blueprints/dsx/lib/workshop/`.
Configuration types and legacy configuration migration are in its `types/` folder. Application startup
in `core/web_apps.go` mounts the independent handler through `pkg/web_host`.
The report visualizer does not import, embed or register the workshop. The shared
proxy supplies authentication and service routes without exposing credentials.

Use `global.dsx_workshop` for new workspaces. The loader also accepts the previous
`global.workshop` key and the former nested workshop section under
`global.visualizer`. Only the oldest nested form is enabled implicitly.
An explicit `global.dsx_workshop` section takes precedence as a whole; set
`enabled: false` there to disable the course even in an older workspace.

From `orchestration/`, run `just assemble-blueprint dsx` to populate
`.build/dsx/src/dante/pkg/dsx/workshop/dist/` from the workshop's
`bundle-manifest.json`, or `just dante-build` to compile the embedded assets
into the DSX binary. Run `node --test blueprints/dsx/ui/workshop/tests/packaging.test.cjs`
to check the browser allowlist.

The source import manifest records each upstream file hash and originating
commit. Documentation, tests, lab source and authoring scripts stay outside
the served bundle. Downloadable lab/skill archives are intentional assets.
Recordings and development screenshots are excluded. `PROVENANCE.json`,
licenses and notices ship with the browser bundle. See the source
`INTEGRATION.md` for the repeatable snapshot review procedure and adaptations.

For a first Devlab workshop, generate the `--dsx-devlab-deploy` workspace. For repeat runs on the same host, use `--dsx-devlab-redeploy warm --devlab-profile <file>` and the current `--visualizer-port`. The paired plan retains the registry and enables verified NICo image reuse. The generated deploy README gives the exact controller and discovery intervals and how to check them. [Devlab fast bring-up](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/examples/full-deploy-inputs/devlab.md#fast-devlab-bring-up)

Open **Links → DSX Workshop** in the deployment Visualizer to start the course. Open the Infra UI from the same Links tab, select the paired site, and match the 18 compute trays to the deployment inventory. See the generated workspace README for deployment and acceptance checks.

For a workshop alongside vmctl, use the dedicated StratumSIM workspace at `orchestration/blueprints/dsx/examples/nico-simulator-factory/workshop-dedicated.yaml`. Both sites use the same NICo REST API and Infra UI. Each site has its own Core, site agent and machine IDs. Set `global.dsx_workshop.site_name` to the registered simulator site name and put the vmctl site UUID in `protected_site_ids`. On an already enrolled rack, open that site's workshop and use the existing equipment for the tenant lessons.

For a fresh dedicated site, run `prepare` and then `workshop-start`. The workshop imports the expected rack and waits for the Day 0 declarations of 18 hosts, nine NVLink switch trays and eight power shelves. Each host has two modeled DPUs. With `require_dpf_ingestion` enabled, the connector reads the selected Core’s active DPF setting before waiting for lesson declarations. The dedicated site template requires a separately configured DPF integration for this workflow. Successful enrollment requires NICo to record native DPF ingestion for each declared host.

The existing-site workspace at `orchestration/blueprints/dsx/examples/nico-simulator-factory/workshop.yaml` prepares a rack on an operator-selected Core with the active `DEVLAB_NVL72_NVIDIA` profile.

## Replay on a shared site

Save the site UUID, rack ID, returned resource IDs and report. Clean up the lesson-owned tenant resources in reverse dependency order. The site-wide reset workflow belongs to the dedicated factory workspace.
