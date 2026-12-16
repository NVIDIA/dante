# DSX OS Starter Kit

DSX OS Starter Kit provides repeatable simulation labs and deployment, validation and
diagnostics workflows for NVIDIA-accelerated infrastructure. It brings together
an orchestration engine and blueprints for infrastructure lifecycle, AI agents,
cloud environments and Omniverse streaming.

Devlab is a blueprint that developers can use to set up an InfraSim simulation
environment using containers.

## Launch the VM-backed DSX lab from main

Run the Starter Kit on your laptop to deploy NICo, RMS, StratumSIM, DPF, and the modeled VMs on your target host. Start Docker on your laptop. Have an SSH login with sudo access to a dedicated ARM64 Linux host that supports KVM and vhost-vsock. The agent will ask for any missing equipment dataset, source pins, or build inputs.

1. **Open the [setup walkthrough](orchestration/blueprints/dsx/docs/guides/dante-setup.zip?raw=1).** Unzip it and open `dante-setup.html` in your browser. It includes the [setup skills ZIP](orchestration/blueprints/dsx/docs/guides/dante-setup-skills.zip?raw=1).
2. **Enter your SSH login and workspace.** The default is `~/dsx-os-starter-kit`. Choose **Codex** or **Claude** beside a step to open its prompt in the desktop app. Expand **Prompt** to review the text.
3. **Smoke test the lab.** Run the step 3 prompt. Review the eight workflow tasks, enrollment of the three modeled machines, and the NICo Infra UI check in your agent chat. Open the reported `/nico-ui/` link to explore the lab.

[Source checkout](https://github.com/NVIDIA/dante/tree/main) · [Manual deployment guide on main](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-deploy.md)

## How it works

![DSX OS Starter Kit AI-assisted developer environment](orchestration/docs/assets/diagrams/dsx-developer-workflow.png)

The reusable engine runs typed tasks, manages retries and checkpoints, and
publishes live logs and reports. Each blueprint owns its workflows, component
clients, assets, operational skills and documentation. Build a blueprint's
runner container, then use its bundled skills to prepare and exercise a workspace.

## Explore the blueprints

Each blueprint guide covers its workflows and operating instructions. Architecture
diagrams live with the blueprint documentation.

| Blueprint | Exercise it with | Guide |
| --- | --- | --- |
| DSX | **DSX OS Sim Starter Kit** deploys NICo, RMS, StratumSIM, DPF and vmctl. **Deploy DSX OS Starter Kit DevLab** deploys NICo, RMS, DPF and the full NVL72 DevLab rack. Native DevLab applies the bundled equipment YAML. Add **with Stratum SIM** to seed StratumSIM Builder with that design and apply its revision-one export. Use `generate-dsx-workspace` for these deployments and `use-ngc-bundle` for a named bundle. | [DSX guide](orchestration/blueprints/dsx/docs/index.md) |

Cloud and GPU workflows require the corresponding target hardware, accounts
and credentials. The Devlab workshop runs MicroK8s and its simulated components
in containers on an ARM64 Linux target.
The VM-backed profile also requires KVM and vhost-vsock. See the
[Devlab deployment guide](orchestration/blueprints/dsx/examples/full-deploy-inputs/devlab.md)
for the guestless profile and build-host prerequisites.
Each blueprint's skill is the authority for its target and lifecycle sequence.

## Build a runner and use its skills

Install Docker with Buildx and OCI archive import support, Python 3.11 or newer,
Node.js 22.12 or newer with npm, and the Go toolchain declared in
[engine/src/dante/go.mod](orchestration/engine/src/dante/go.mod).
Automatic Go toolchain downloads must be available for component modules.

~~~bash
git clone https://github.com/NVIDIA/dante.git
cd dante/orchestration

python3 -m venv .venv
source .venv/bin/activate
python3 -m pip install -r build/requirements.txt

# Skip this installer if just is already available.
bash install_just.sh
export PATH="$HOME/.local/bin:$PATH"

# Select dsx, nemoclaw, ovonsm, or infrastructure.
just container-blueprint dsx
just load-blueprint dsx
docker run --rm dante-dsx:local --help
docker run --rm dante-dsx:local skills list
~~~

The build uses the selected checkout and writes generated files under ignored
`orchestration/.build/`. `container-blueprint` exports an OCI image;
`load-blueprint` verifies and loads it as `dante-<blueprint>:local`. To select a
runner platform explicitly, use `just container-blueprint dsx linux/arm64` or
`linux/amd64`. Git tags identify reproducible source versions.

Export the selected runner's skills into a workspace outside the checkout:

~~~bash
WORKSPACE="$HOME/dsx-os-sim-workspaces/dsx-lab"
mkdir -p "$WORKSPACE"

docker run --rm \
  --mount "type=bind,source=$WORKSPACE,target=/workspace" \
  dante-dsx:local skills export --dest /workspace/skills
~~~

Ask your coding agent to read the exported skill's `SKILL.md` and follow it.
For example, provide the absolute workspace path and target host, then ask:

> Read the exported dsx/generate-dsx-workspace/SKILL.md and use it to prepare
> a full DSX deployment on my selected host. Use my checkout's orchestration
> directory as the generator source and dante-dsx:local as the runner.
> Confirm the required host inputs and source pins, show the task list, validate
> a dry-run copy, stage the generated inputs, and execute the deployment.
> Inspect the terminal report and live readiness results.

Exporting skills only copies guidance and helpers; it does not deploy anything.
The skill selects or generates the workspace YAML, validates the target and
credentials, and runs the selected workflow in the built container.
See [Using the simulation lab](orchestration/docs/getting-started.md) for target
requirements, blueprint-specific prompts, DSX generation, Docker execution,
Visualizer access, resume and cleanup.

## Project structure

~~~text
dante/
├── orchestration/
│   ├── engine/
│   ├── blueprints/
│   │   ├── dsx/
│   │   ├── nemoclaw/
│   │   ├── ovonsm/
│   │   └── infrastructure/
│   ├── build/
│   ├── docs/
│   ├── .build/          # Generated, ignored output
│   ├── Justfile
│   └── install_just.sh
├── LICENSES/
├── .github/             # GitHub-required workflow entrypoints
└── repository/legal files
~~~

Blueprints use `workflows/`, `tasks/`, `lib/`, `docs/`, `assets/`,
`container/`, `ui/`, `skills/`, `examples/` and `tests/`. Shared provider
skills may be supplied by a declared infrastructure dependency.
Unit tests remain beside implementation packages. Existing repository URLs,
`dante` commands, Go imports and image names retain their current identities.

See the [structure and assembly guide](orchestration/docs/migration/project-structure.md)
and [documentation catalog](orchestration/docs/index.md). For local development,
run `just build-engine`, `just test-engine`, or `just build-blueprint dsx`
and `just test-blueprint dsx` from `orchestration/`.

## Status, support and contributions

This is an initial open-source release, maintained on a best-effort basis
without a guaranteed response time or service-level agreement. The project is currently closed to outside contributions.
See [support](SUPPORT.md), [security reporting](SECURITY.md),
[contribution policy](CONTRIBUTING.md) and the [code of conduct](CODE_OF_CONDUCT.md).

## License

DSX OS Starter Kit is licensed under the [Apache License 2.0](LICENSE). Third-party
components and separately licensed files are documented in
[THIRD_PARTY_NOTICE](THIRD_PARTY_NOTICE).

The browser terminal bundles MIT-licensed xterm.js and its fit addon. Their licenses
are in [the UI vendor directory](orchestration/blueprints/dsx/ui/nico-ui/vendor/xterm-LICENSE) and
[addon-fit-LICENSE](orchestration/blueprints/dsx/ui/nico-ui/vendor/addon-fit-LICENSE), with identical
[xterm.js](orchestration/blueprints/dsx/ui/server/nico_ui_dist/vendor/xterm-LICENSE) and
[fit addon](orchestration/blueprints/dsx/ui/server/nico_ui_dist/vendor/addon-fit-LICENSE)
licenses beside the embedded copies. The portable server also bundles
MIT-licensed [wsproto](orchestration/blueprints/dsx/ui/nico-ui/portable/vendor/wsproto/LICENSE) and
[h11](orchestration/blueprints/dsx/ui/nico-ui/portable/vendor/h11/LICENSE).
The portable Codex configuration helper bundles MIT-licensed
[tomlkit](orchestration/blueprints/dsx/ui/nico-ui/portable/vendor/tomlkit/LICENSE) to preserve TOML
formatting and comments when updating profiles.

The UI also includes the Kubernetes logo under Apache-2.0. Its
[license declaration](orchestration/blueprints/dsx/ui/nico-ui/vendor/kubernetes-logo-LICENSE) and
[license text](orchestration/blueprints/dsx/ui/nico-ui/vendor/kubernetes-LICENSE) are in the UI vendor
directory, with the same
[declaration](orchestration/blueprints/dsx/ui/server/nico_ui_dist/vendor/kubernetes-logo-LICENSE)
and [license text](orchestration/blueprints/dsx/ui/server/nico_ui_dist/vendor/kubernetes-LICENSE)
beside the embedded copy.

The plugin under `orchestration/blueprints/dsx/ui/dsx-codex-plugin` is covered by DSX OS Starter Kit's
[Apache-2.0 license](LICENSE). Include the root license when exporting the
plugin for distribution outside this repository.

The independently distributable developer workshop under `orchestration/blueprints/dsx/ui/workshop`
retains its [Apache-2.0 license](orchestration/blueprints/dsx/ui/workshop/LICENSE),
[API metadata license](orchestration/blueprints/dsx/ui/workshop/LICENSE.api-metadata), and
[provenance and notices](orchestration/blueprints/dsx/ui/workshop/NOTICE). Its NVIDIA Icons geometry
is licensed under CC-BY-4.0; the upstream
[license](orchestration/blueprints/dsx/ui/workshop/assets/nvidia-icons/LICENSE) and
[attribution](orchestration/blueprints/dsx/ui/workshop/assets/nvidia-icons/NOTICE) are preserved.
The Starter Kit icon retains its separate
[NVIDIA branding license](orchestration/blueprints/dsx/ui/workshop/LICENSES/LicenseRef-NVIDIA-Branding.txt).
DSX assembly includes these licenses in the embedded workshop bundle.

The Devlab device plugin ships with [its Go dependency notices](LICENSES/Devlab-Go-notices.txt). The Devlab image also includes the package notices from its worker base and vendor Open vSwitch filesystem. The container runtime is installed separately on the target host.

The NICo DPF assets from vmctl under
[`orchestration/blueprints/dsx/lib/nico_vm/assets/reference`](orchestration/blueprints/dsx/lib/nico_vm/assets/reference)
and the vmctl inputs fetched during DSX assembly retain their upstream file-level
licenses, chiefly Apache-2.0, covered by DSX OS Starter Kit's [root license](LICENSE).
The assembled mlx5 DMA driver source and Makefiles retain their `GPL-2.0-only` declarations. Their GNU GPL version 2 text is included in
[the existing GPL license file](LICENSES/GPL-2.0-or-later.txt); the file name
does not change those source files' version restriction. See
`THIRD_PARTY_NOTICE` for the exact paths and attribution.

The RShim userspace DMA C support included by DSX assembly retains
`GPL-2.0-or-later OR BSD-3-Clause`. Its
[upstream daemon license](LICENSES/RShim-user-space-LICENSE) and the
[GPL license text](LICENSES/GPL-2.0-or-later.txt) are distributed separately.
See `THIRD_PARTY_NOTICE` for paths, attribution, and the pinned source revision.

The DSX container and publication tools build [OSS vmctl](https://github.com/dsx-ai-factory/vmctl)
from a full commit SHA. The [source downloader](orchestration/blueprints/dsx/assets/ci/vmctl-artifacts/fetch-release.sh)
verifies the archive checksum before extraction. The DSX site builds from its
own pair of vmctl and vmctl-library commits, the pins in
[dsx-site.sh](orchestration/blueprints/dsx/lib/dsx_os_sim/assets/dsx-site.sh).

The bundled orchestration name and logo assets are separately governed NVIDIA brand assets and
are not licensed under Apache-2.0. The Apache License does not grant trademark
or branding rights. See [Branding and trademarks](BRANDING.md) and the
[NVIDIA branding asset notice](LICENSES/LicenseRef-NVIDIA-Branding.txt) for
details.

## External materials

NOTICE AND DISCLAIMER: This software automatically retrieves, accesses or interacts with external materials. Those retrieved materials are not distributed with this software and are governed solely by separate terms, conditions and licenses. You are solely responsible for finding, reviewing and complying with all applicable terms, conditions, and licenses, and for verifying the security, integrity and suitability of any retrieved materials for your specific use case. This software is provided "AS IS", without warranty of any kind. The author makes no representations or warranties regarding any retrieved materials, and assumes no liability for any losses, damages, liabilities or legal consequences from your use or inability to use this software or any retrieved materials. Use this software and the retrieved materials at your own risk.

The DSX developer workshop retains its [source license](orchestration/blueprints/dsx/ui/workshop/LICENSE),
[API metadata license](orchestration/blueprints/dsx/ui/workshop/LICENSE.api-metadata),
[NVIDIA Icons license](orchestration/blueprints/dsx/ui/workshop/assets/nvidia-icons/LICENSE),
and [branding terms](orchestration/blueprints/dsx/ui/workshop/LICENSES/LicenseRef-NVIDIA-Branding.txt).
