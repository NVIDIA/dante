# DANTE

DANTE is a containerized workflow, validation, and diagnostics framework for
NVIDIA-accelerated infrastructure. It helps platform teams, developers, and
independent software vendor (ISV) engineers deploy, validate, and troubleshoot
cloud, Kubernetes, GPU, networking, and AI workload environments through
repeatable workflows.

DANTE supports environment bring-up and operational tasks such as validation,
failure triage, log collection, reporting, and debugging.

## Architecture

![DANTE workflow engine and task architecture](docs/DANTE.jpeg)

## Featured Workflow Architectures

### NICo: Bare-Metal Infrastructure Lifecycle

DANTE provides the repeatable workflow spine for deploying and operating
NVIDIA Infra Controller (NICo). The workflow connects typed lifecycle tasks,
live observability, and run reports to NICo's unified REST, workflow, Core, and
site-control services; their host-cluster dependencies; DPF-based BlueField DPU
operations; and the managed compute, DPU, and fabric infrastructure.

[![DANTE DSX NICo workflow architecture](docs/pages/docs/assets/dante_dsx_nico_workflow.jpeg)](docs/examples/dsx/DSX_WORKSPACE.md)

The [DSX Codex plugin](src/dsx/dsx-codex-plugin/README.md) adds NICo inspection,
readiness diagnostics, reusable connections, guided onboarding, and public-source
guidance for RMS, LaunchLayer, and VMaaS to Codex.

### NemoClaw: End-to-End Operationalization

DANTE provides a repeatable lifecycle for provisioning, deploying, validating,
observing, and destroying NemoClaw environments. The workflow connects cloud or
local GPU infrastructure, OpenShell isolation, OpenClaw or Hermes agent
runtimes, inference providers, messaging integrations, and operational reports.

[![NemoClaw end-to-end operationalization workflow](docs/pages/docs/assets/nemoclaw_workflow.jpeg)](docs/pages/docs/Tasks/deploy-nemoclaw.md)

### Omniverse Streaming on NVIDIA Cloud Functions

DANTE validates the control-plane and workload-plane dependencies used to
operate Omniverse streaming through NVIDIA Cloud Functions (NVCF), including
cloud service provider (CSP) infrastructure, Kubernetes services, GPU
enablement, storage, networking, secrets, observability, and low-latency
streaming.

[![Omniverse Streaming on NVCF workflow](docs/pages/docs/assets/ovs_on_nvcf_workflow.jpeg)](docs/pages/docs/Dante%20by%20Example/validate-nvcf-cluster.md)

## Core Features

1. **Containerized workflow runtime**
   - Builds from the checked-in `Dockerfile.dante`.
   - Accepts declarative YAML configuration for tasks and workflows.
   - Packages the DANTE binary and its supported command-line tools.

2. **Workflow orchestration**
   - Runs typed tasks sequentially or in parallel.
   - Supports retry, resume, dry-run, and lifecycle controls.

3. **Infrastructure and workload validation**
   - Checks cloud, Kubernetes, compute, network, storage, and GPU resources.
   - Runs functional validation against configured environments and workloads.

4. **Reports and diagnostics**
   - Collects task results, logs, statistics, and artifacts into run reports.
   - Provides a browser-based report visualizer for live and offline analysis.

5. **Extensible integrations**
   - Includes clients and tasks for public cloud, Kubernetes, infrastructure as
     code, NVIDIA services, and AI inference runtimes.
   - Provides bundled agent skills for selected AWS, Azure, CSP, and DSX
     workflows.

## Requirements

- Git.
- Docker with BuildKit support.
- Sufficient local disk space for the DANTE image and workflow dependencies.
- Credentials, network access, and target infrastructure required by the
  selected workflow.

For a NICo target, follow the complete
[Ubuntu 22.04/24.04 host bootstrap and manual workflow runbook](docs/examples/dsx/NICO_MICROK8S_WORKSPACE.md#prepare-a-new-ubuntu-2204-or-2404-target-host).

For local source development, use the Go toolchain declared in
[`src/dante/go.mod`](src/dante/go.mod) and install
[`just`](https://github.com/casey/just).

Pull requests to `main` run the [Dante build checks](ci/README.md), covering
formatting, lint, tests, the runtime image, and workspace validation. The same
checks can be started on demand from the **Dante Build** GitHub Actions workflow.

## Quickstart

Clone the repository and build the local DANTE image:

```bash
git clone https://github.com/NVIDIA/dante.git
cd dante
docker build --progress=plain -t dante-local-run -f Dockerfile.dante .
```

Verify the command-line interface:

```bash
docker run --rm dante-local-run --help
```

Workflows use a workspace directory containing a DANTE YAML configuration and
any environment file required by that workflow. Use the
[DSX workspace generator](docs/examples/dsx/DSX_WORKSPACE.md) for requests such
as "Do a full DSX deploy workflow on <remote-host>". For a generated full DSX
workspace, the deployment command uses:

```bash
WORKSPACE="$HOME/dsx-lab"

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute \
  --workspace /workspace \
  --config deploy-dsx-full.yaml \
  --workflow deploy-dsx-full
```

Open <http://127.0.0.1:8888> to follow tasks while the workflow runs and to
inspect the final report. The container remains active after workflow
completion because the workspace YAML sets `global.block_on_exit: always`;
press `Ctrl+C` to stop it. The `--rm` option then removes the stopped container
automatically. Visualizer enablement, bind address, and port are also defined in
the YAML; Docker only publishes that configured container port to the host.

The workspace must contain the named configuration and a `.env` file with the
credentials required by the target. Follow its generated README to stage DPF
inputs and include any selected external SSH-key mounts in the launch command.
Continue with the
[workflow reference](docs/pages/docs/Using%20Dante/workflow-reference.md) or
choose one of the supported deployment guides:

<details>
<summary>Deployment guides</summary>

1. [DSX Deployment Guide](docs/examples/dsx/DSX_WORKSPACE.md)
2. [NemoClaw Deployment Guide](docs/pages/docs/Tasks/deploy-nemoclaw.md)
3. [OVS Deployment Guide](docs/pages/docs/Dante%20by%20Example/validate-nvcf-cluster.md)

</details>

## Project Structure

```text
src/
├── dante/              # Workflow engine and task implementations
├── kit-apps/           # Kit diagnostic applications
├── report-visualizer/  # Report visualization web application
├── skills/             # Bundled AWS, Azure, CSP, and DSX agent skills
├── udprouter/          # UDP routing service
└── web-client/         # Web-based streaming client
```

## Documentation

- [Documentation index](docs/pages/docs/index.md)
- [Workflow configuration reference](docs/pages/docs/Using%20Dante/workflow-reference.md)
- [Task documentation](docs/pages/docs/Tasks)
- [Client documentation](docs/pages/docs/Clients)

## Project Status and Maintenance

DANTE is in its initial open-source release. It is maintained by NVIDIA on a
best-effort basis. There is no guaranteed response time or service-level
agreement.

For non-security questions and reproducible problems, see
[Support](SUPPORT.md). Security vulnerabilities must be reported privately as
described in the [Security Policy](SECURITY.md).

## Contributions and Community

This project is currently not accepting contributions. See
[CONTRIBUTING.md](CONTRIBUTING.md) for the current contribution policy.

Participation in project spaces is governed by the
[Code of Conduct](CODE_OF_CONDUCT.md).

## License

DANTE is licensed under the [Apache License 2.0](LICENSE). Third-party
components and separately licensed files are documented in
[THIRD_PARTY_NOTICE](THIRD_PARTY_NOTICE).

The browser terminal bundles MIT-licensed xterm.js and its fit addon. Their licenses
are in [the UI vendor directory](src/dsx/nico-ui/vendor/xterm-LICENSE) and
[addon-fit-LICENSE](src/dsx/nico-ui/vendor/addon-fit-LICENSE), with identical
[xterm.js](src/dante/pkg/report_visualizer/nico_ui_dist/vendor/xterm-LICENSE) and
[fit addon](src/dante/pkg/report_visualizer/nico_ui_dist/vendor/addon-fit-LICENSE)
licenses beside the embedded copies. The portable server also bundles
MIT-licensed [wsproto](src/dsx/nico-ui/portable/vendor/wsproto/LICENSE) and
[h11](src/dsx/nico-ui/portable/vendor/h11/LICENSE).
The portable Codex configuration helper bundles MIT-licensed
[tomlkit](src/dsx/nico-ui/portable/vendor/tomlkit/LICENSE) to preserve TOML
formatting and comments when updating profiles.

The UI also includes the Kubernetes logo under Apache-2.0. Its
[license declaration](src/dsx/nico-ui/vendor/kubernetes-logo-LICENSE) and
[license text](src/dsx/nico-ui/vendor/kubernetes-LICENSE) are in the UI vendor
directory, with the same
[declaration](src/dante/pkg/report_visualizer/nico_ui_dist/vendor/kubernetes-logo-LICENSE)
and [license text](src/dante/pkg/report_visualizer/nico_ui_dist/vendor/kubernetes-LICENSE)
beside the embedded copy.

The plugin under `src/dsx/dsx-codex-plugin` is covered by DANTE's
[Apache-2.0 license](LICENSE). Include the root license when exporting the
plugin for distribution outside this repository.

The NICo DPF assets from vmctl under
[`src/dante/pkg/dsx/nico_vm/assets/reference`](src/dante/pkg/dsx/nico_vm/assets/reference)
retain their upstream file-level licenses, chiefly Apache-2.0, covered by
DANTE's [root license](LICENSE). The reference source archive omits the
redundant Apache-2.0 license copy. The mlx5 DMA driver source and Makefiles in this
snapshot retain their `GPL-2.0-only` declarations. Their GNU GPL version 2 text is included in
[the existing GPL license file](LICENSES/GPL-2.0-or-later.txt); the file name
does not change those source files' version restriction. See
`THIRD_PARTY_NOTICE` for the exact paths and attribution.

The RShim userspace DMA C support under
`src/vm/devices/rshim/guest` and its embedded reference copy retains
`GPL-2.0-or-later OR BSD-3-Clause`. Its
[upstream daemon license](LICENSES/RShim-user-space-LICENSE) and the
[GPL license text](LICENSES/GPL-2.0-or-later.txt) are distributed separately.
See `THIRD_PARTY_NOTICE` for paths, attribution, and the pinned source revision.

The QEMU native support files under
[`src/vm/internal/clients/qemu/native`](src/vm/internal/clients/qemu/native)
identified in `THIRD_PARTY_NOTICE` are licensed under GPL-2.0-or-later.
Their [GPL license text](LICENSES/GPL-2.0-or-later.txt) is distributed separately;
DANTE's Apache-2.0 license does not replace those file-level licenses.

The DANTE name and logo assets are separately governed NVIDIA brand assets and
are not licensed under Apache-2.0. The Apache License does not grant trademark
or branding rights. See [Branding and trademarks](BRANDING.md) and the
[NVIDIA branding asset notice](LICENSES/LicenseRef-NVIDIA-Branding.txt) for
details.

## External materials

NOTICE AND DISCLAIMER: This software automatically retrieves, accesses or interacts with external materials. Those retrieved materials are not distributed with this software and are governed solely by separate terms, conditions and licenses. You are solely responsible for finding, reviewing and complying with all applicable terms, conditions, and licenses, and for verifying the security, integrity and suitability of any retrieved materials for your specific use case. This software is provided "AS IS", without warranty of any kind. The author makes no representations or warranties regarding any retrieved materials, and assumes no liability for any losses, damages, liabilities or legal consequences from your use or inability to use this software or any retrieved materials. Use this software and the retrieved materials at your own risk.
