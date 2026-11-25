# Using the simulation lab

DSX OS Sim runs blueprint workflows through a reusable orchestration engine.
The `dante` executable, image tags and repository URL keep their existing
technical names. Commands below start from the checkout's `orchestration/`
directory; operational workspaces live outside the checkout.

## 1. Build and load a blueprint runner

The build host needs Docker with Buildx and OCI archive import support,
Python 3.11 or newer, Node.js 22.12 or newer with npm, Go as declared in
`engine/src/dante/go.mod`, and `just`. Component modules can request newer Go
toolchains, so allow automatic toolchain downloads. Check the tools first:

~~~bash
docker version
docker buildx version
python3 --version
node --version
npm --version
go version
~~~

Clone `https://github.com/NVIDIA/dante.git`, enter `dante/orchestration`, and
select the blueprint you want to run:

~~~bash
python3 -m venv .venv
source .venv/bin/activate
python3 -m pip install -r build/requirements.txt
# Skip if just is already installed.
bash install_just.sh
export PATH="$HOME/.local/bin:$PATH"

BLUEPRINT=dsx
just container-blueprint "$BLUEPRINT"
just load-blueprint "$BLUEPRINT"
docker run --rm "dante-$BLUEPRINT:local" --help
docker run --rm "dante-$BLUEPRINT:local" skills list
~~~

| Input | Selection |
| --- | --- |
| `BLUEPRINT` | `dsx`, `nemoclaw`, `ovonsm` or `infrastructure`. |
| Runner platform | Omit for the build host's native platform, or use `just container-blueprint dsx linux/arm64` / `linux/amd64`. |
| Image | `dante-<blueprint>:local` after `load-blueprint` verifies and loads the exported OCI archive. |
| Source version | Check out the desired repository Git tag before building to reproduce its source inputs. |
| Build output | Ignored `.build/<blueprint>/` beneath `orchestration/`. |

Building the generic engine alone does not include blueprint tasks.
The container recipe consumes assembled source; use `container-blueprint`
rather than building against a removed root Dockerfile.

## 2. Export and select the operational skill

~~~bash
WORKSPACE="$HOME/dsx-os-sim-workspaces/$BLUEPRINT-lab"
mkdir -p "$WORKSPACE"
docker run --rm \
  --mount "type=bind,source=$WORKSPACE,target=/workspace" \
  "dante-$BLUEPRINT:local" skills export --dest /workspace/skills
~~~

The command copies the selected image's available skill catalog to
`$WORKSPACE/skills`. It does not create infrastructure. Have your coding agent
read the appropriate exported `SKILL.md` using its absolute path. This works
without assuming the exported files were automatically installed into an agent.

| Blueprint | Skill selection and required operator inputs |
| --- | --- |
| DSX | `dsx/generate-dsx-workspace`. Supply target host/user, SSH access, deployment identity, pinned source inputs and equipment dataset. For a named published bundle, start with `dsx/use-ngc-bundle` and preserve its exact tag. |
| NemoClaw | `nemoclaw/exercise-nemoclaw-workflows`. Select the target/profile, OpenClaw or Hermes, inference provider/model, and AIPerf profile. Fill generated protected credential files. |
| OVonSM | Select the AWS/Azure/CSP Kit skills listed by the runner, such as `prep-kit-slim-eks`, `deploy-kit-slim-eks`, `validate-kit-slim-eks` and `destroy-kit-slim-eks`. Supply the target cluster/provider, namespace, chart/image and streaming requirements. These shared skills come from the declared infrastructure dependency. |
| Infrastructure | Select the provider/task-specific catalog entry, such as `nvcf/manage-qwen-nvcf`. Supply the target and account/resource selectors required by that skill. |

For example, give your agent the absolute workspace and checkout paths, then ask:

> Read my exported dsx/generate-dsx-workspace/SKILL.md. Prepare and run a full
> DSX deployment on the host I specify, using dante-dsx:local and my checkout's
> orchestration directory. Confirm the required host inputs and source pins,
> show the generated tasks, validate a dry-run copy, stage the inputs, execute,
> and inspect terminal reports and live readiness. Ask for missing inputs.

For NemoClaw:

> Read my exported nemoclaw/exercise-nemoclaw-workflows/SKILL.md. Generate a
> workspace for my selected GPU target and exercise the provider and agent
> runtime I choose using dante-nemoclaw:local. Ask which AIPerf profile to use,
> validate the generated configuration, run it, and review the results.

For OVonSM:

> Inspect the skills exported by dante-ovonsm:local. Use the Kit lifecycle skills
> for my selected provider and cluster to prepare, deploy and validate the
> streaming workload. Show the plan and required inputs first. Use the same
> workspace for the matching cleanup when I request it.

For NemoClaw CSP helpers, set `DANTE_REPO` to the selected assembled tree,
for example `export DANTE_REPO="$PWD/.build/nemoclaw"` from `orchestration/`.
Provider skills that refer to historical `src/...` paths also mean paths inside
the selected assembled tree. Execute operational commands in the selected
runner with the workspace/provider mounts required by that skill.

Read the selected skill before execution. Full DSX deploy does not deploy
NemoClaw or OVonSM, and building an image does not exercise any blueprint.

## 3. DSX workspace generation example

The full DSX profile currently requires an ARM64 Linux target supporting
MicroK8s, KVM and vhost-vsock, plus the documented Docker/Buildx, Git, Make,
Snap, SSH, Helmfile and selected source-build prerequisites.
See the [full-deploy contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-deploy.md)
for host requirements and every pinned-input JSON field.

Set the variables below to your own verified host and prepared files, then
generate outside the checkout:

~~~bash
WORKSPACE="$HOME/dsx-os-sim-workspaces/dsx-lab"
TARGET_HOST=lab-host.example
REMOTE_USER=operator
SSH_KEY="$HOME/.ssh/id_ed25519"
INPUTS="$HOME/dsx-os-sim-inputs/inputs.json"
DATASET="$HOME/dsx-os-sim-inputs/equipment.yaml"

python3 blueprints/dsx/skills/generate-dsx-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" --output "$WORKSPACE" \
  --workspace-name dsx-lab --target-host "$TARGET_HOST" \
  --remote-user "$REMOTE_USER" --ssh-key-path "$SSH_KEY" \
  --visualizer-port 8888 --full-dsx-deploy \
  --full-deploy-inputs "$INPUTS" --full-deploy-dataset "$DATASET"
~~~

| Argument / file | Meaning |
| --- | --- |
| `--dante-repo` | Checkout root or its `orchestration/` directory; pass explicitly when running an exported generator. |
| `--output` | External workspace directory for generated configuration, protected credentials and reports. |
| `--workspace-name` | Remote deployment identity; retain it for resume and cleanup. |
| `--target-host`, `--remote-user` | Verified SSH target and login user. |
| `--ssh-key-path` | Host private-key path; mount it read-only at the identical container path. |
| `--visualizer-port` | YAML and published Docker port, here `8888`. |
| `--full-dsx-deploy` | Select the eight-task NICo/RMS/StratumSIM/DPF/VM deployment profile. |
| `--full-deploy-inputs` | Private JSON with verified repository URLs, immutable commits, build paths, control-plane IP and target node name. |
| `--full-deploy-dataset` | Equipment YAML copied into the generated workspace. |
| `.env` | Protected credentials; pass with Docker `--env-file`. |
| `stage-inputs.sh` | Generated checksum/ownership-checked stager for seven DPF configuration files. |
| `configuration.md` | Rendered component settings and ownership/readiness contract. |

Review the generated task list and `configuration.md`. Verify source access
and host compatibility before any teardown. For a repeat deployment, use the
existing workspace's immutable source inputs and dataset.

## 4. Validate, stage and execute

Use a separate validation copy with `global.exec_mode: dry-run`. Keep
`global.block_on_exit: always` and the Visualizer enabled/bound to `0.0.0.0`.
For container validation, the assembled IaC directory is `/iac`; configure
`tofu.iac_directory` to that absolute container path. On the host it is
`<checkout>/orchestration/.build/<blueprint>/iac`.
Have the selected skill validate the generated graph and inspect its report.

For DSX, run the generated `stage-inputs.sh` on the selected target through
the approved SSH transport, as described in the generated README. Preserve
its receipt. In a combined destroy/deploy plan, stage only after successful
terminal destroy and direct cleanup checks.

Run a generated standard full-deploy workspace with the selected image:

~~~bash
docker run --rm -it --name dsx-lab-deploy \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount "type=bind,source=$WORKSPACE,target=/workspace" \
  --mount "type=bind,source=$SSH_KEY,target=$SSH_KEY,readonly" \
  dante-dsx:local execute --workspace /workspace \
  --config deploy-dsx-full.yaml --workflow deploy-dsx-full
~~~

Open <http://127.0.0.1:8888> for the live workflow, logs and report.
The port must match the selected YAML. NemoClaw profiles may select another
port and additional credential/provider mounts; follow their generated README
rather than reusing the DSX launch command.

The container stays available after terminal completion because YAML sets
`block_on_exit: always`. Stop that terminal report server with `Ctrl+C` before
reusing its published port. Reports remain in the mounted workspace.

## 5. Verify, resume and clean up

Require a successful terminal `reports/<run-id>/workflow-cursor.json` with every
task completed successfully, the structured engine report, and the selected
blueprint's live readiness checks. A running cursor, successful image build or
dry-run alone does not establish deployment success.

For a failed or interrupted run, preserve reports and `reports/.dante-private/`,
inspect partial resources and ownership, and use the matching workspace/config
and `--resume-report <run-id>`. Add `--resume-from <task>[#occurrence]` only after
reconciling that task's partial state. A running workflow is monitored, not duplicated.
The final DSX deployment task is `deploy-nico#2`.

Ask the DSX skill for a full or warm destroy of the existing deployment.
A combined full destroy/deploy request selects `--dsx-redeploy full` and creates
two workspaces with deployment gated on terminal cleanup success.
NemoClaw and OVonSM use the destroy/deprovision skill matching the actual
provider, runtime and workspace. Keep deployment identities and pinned inputs.

Continue with the [structure and assembly guide](migration/project-structure.md).
