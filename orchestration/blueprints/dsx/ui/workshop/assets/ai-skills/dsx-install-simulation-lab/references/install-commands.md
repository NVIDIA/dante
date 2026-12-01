## 1. Get DSX Simulation Lab source

Use the instructor-approved DSX Simulation Lab checkout and revision. Verify Git, Docker/Buildx, Python, SSH and the dedicated ARM64 target. Follow the simulator factory guide for the existing NICo platform, storage, charts, trust and pinned component image requirements.

```sh
git --version
docker info
docker buildx version
python3 --version

git clone 'https://github.com/NVIDIA/dante.git' dante &&
cd dante &&
git checkout 'REPLACE_WITH_WORKSHOP_SOURCE_REF' &&
git rev-parse HEAD &&
test -f orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md

# Complete the target host prerequisites in that guide.
# Keep this shell in the DSX Simulation Lab checkout for the next commands.
```

Check: Record the approved source revision and confirm the dedicated target satisfies the simulator factory prerequisites.

Source: orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md

## 2. Build the DSX Simulation Lab image

Build the DSX blueprint runner to package the DSX Simulation Lab runner and tools. The workshop consumes pinned NICo, RMS and StratumSIM images on its ARM64 target. Verify that the built runner starts and shows CLI help.

```sh
cd orchestration &&
bash install_just.sh &&
export PATH="$HOME/.local/bin:$PATH" &&
just container-blueprint dsx linux/arm64 &&
just load-blueprint dsx &&
cd .. &&
docker run --rm dante-dsx:local --help
```

Check: The image build exits successfully and docker run --help shows the DSX Simulation Lab CLI.

Source: README.md · Quickstart

## 3. Prepare the StratumSIM workspace

Copy workshop.yaml and workshop-equipment.yaml into a private workspace. Select workshop-rack-1 and the three-host workshop profile. Configure SSH, REST authentication and the site UUID paired to the existing NICo Core. Credentials stay in private operator configuration.

```sh
DSX_LAB_WORKSPACE='REPLACE_WITH_NEW_WORKSPACE_PATH'
DSX_LAB_SSH_KEY='REPLACE_WITH_LOCAL_SSH_PRIVATE_KEY_PATH'

# Use the NICo Core paired with the StratumSIM workshop site.
# Preserve instructor-prepared workspaces; do not overwrite their config.
test ! -e "$DSX_LAB_WORKSPACE/dante.yaml" &&
mkdir -p "$DSX_LAB_WORKSPACE" &&
cp orchestration/blueprints/dsx/examples/nico-simulator-factory/workshop.yaml "$DSX_LAB_WORKSPACE/dante.yaml" &&
cp 'orchestration/blueprints/dsx/examples/nico-simulator-factory/workshop-equipment.yaml' "$DSX_LAB_WORKSPACE/equipment-source.yaml" &&
chmod 0600 "$DSX_LAB_WORKSPACE/dante.yaml" "$DSX_LAB_WORKSPACE/equipment-source.yaml"

# Follow orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md.
# Set SSH target REPLACE_WITH_ARM64_TARGET, user REPLACE_WITH_TARGET_USER, and the external key path.
# Set global.dsx_workshop.site_name and tasks.deploy-mirage.site.site_id to the existing site name and UUID.
# Set existing_core_service, base_core_namespace and rest_namespace to the paired services.
# Configure the NICo REST endpoint, authentication and Visualizer port.
# Load the WORKSHOP_3_1_1_NVIDIA rack profile on that Core and select an available admin address range.
# Keep global.dsx_workshop.inventory_file: factory-expected.json.
# Run the prepare workflow first so fixture identities exist before serving the course.
vi "$DSX_LAB_WORKSPACE/dante.yaml"

DSX_LAB_WORKSPACE='REPLACE_WITH_NEW_WORKSPACE_PATH'
DSX_LAB_SSH_KEY='REPLACE_WITH_LOCAL_SSH_PRIVATE_KEY_PATH'
DSX_LAB_PORT='8888'

# Generated YAML: block_on_exit: always; Visualizer enabled,
# bound to 0.0.0.0 on the same port published below.
docker run --rm -it \
  --name 'dante-gtc-dsx-lab' \
  -p "127.0.0.1:$DSX_LAB_PORT:$DSX_LAB_PORT" \
  --mount "type=bind,source=$DSX_LAB_WORKSPACE,target=/workspace" \
  --mount "type=bind,source=$DSX_LAB_SSH_KEY,target=$DSX_LAB_SSH_KEY,readonly" \
  dante-dsx:local \
  execute --workspace /workspace \
  --config dante.yaml \
  --workflow prepare
```

Check: The private workspace contains dante.yaml and the equipment source, with matching rack settings and the UUID of the DPF-enabled workshop site.

Source: orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md · Reduced workshop rack

## 4. Run the deployment

Run the workshop-start workflow from the built DSX Simulation Lab container. Mount the workspace and SSH key, and publish the configured Visualizer port on host loopback. The workflow checks the existing site and its Core pairing, registers the Expected Rack Group and imports the Expected Rack. Create the device declarations in Day 0. Matching declarations then unlock host/DPU discovery. Keep block_on_exit: always and the Visualizer enabled.

```sh
DSX_LAB_WORKSPACE='REPLACE_WITH_NEW_WORKSPACE_PATH'
DSX_LAB_SSH_KEY='REPLACE_WITH_LOCAL_SSH_PRIVATE_KEY_PATH'
DSX_LAB_PORT='8888'

# Generated YAML: block_on_exit: always; Visualizer enabled,
# bound to 0.0.0.0 on the same port published below.
docker run --rm -it \
  --name 'dante-gtc-dsx-lab' \
  -p "127.0.0.1:$DSX_LAB_PORT:$DSX_LAB_PORT" \
  --mount "type=bind,source=$DSX_LAB_WORKSPACE,target=/workspace" \
  --mount "type=bind,source=$DSX_LAB_SSH_KEY,target=$DSX_LAB_SSH_KEY,readonly" \
  dante-dsx:local \
  execute --workspace /workspace \
  --config dante.yaml \
  --workflow workshop-start

# Open http://127.0.0.1:8888/ in your browser.
# Keep the runner open for the Day 0 Expected device declarations after the Expected Rack import succeeds.
# Create the three hosts, switch and power shelf through the lesson APIs.
```

Check: The Visualizer opens on the selected port and the Expected Rack appears on the shared NICo site.

Source: orchestration/blueprints/dsx/examples/nico-simulator-factory/workshop.yaml

## 5. Verify the running lab

Inspect the selected rack and site service health. After creating the Day 0 Expected devices, read the terminal deployment report. Verify three host/DPU pairs, six BMC endpoints for those pairs, one switch BMC and one power-shelf BMC. Check discovered identities and agent registration separately from Ready capacity, provisioning and tenant networking. A running container or HTTP 200 alone is insufficient.

```sh
# Use a second terminal while the DSX Simulation Lab runner remains open.
DSX_LAB_WORKSPACE='REPLACE_WITH_NEW_WORKSPACE_PATH'

curl --fail --silent --show-error --output /dev/null \
  --write-out 'Visualizer HTTP %{http_code}\n' 'http://127.0.0.1:8888/'
curl --fail --silent --show-error --output /dev/null \
  --write-out 'DSX UI HTTP %{http_code}\n' 'http://127.0.0.1:8888/nico-ui/'
docker logs --tail 120 'dante-gtc-dsx-lab'
ls -lt "$DSX_LAB_WORKSPACE/reports"

# In the Visualizer, verify workshop-start prepared the Expected Rack.
# In the DSX UI, select the shared NICo site and confirm the StratumSIM workshop rack.
# After the Day 0 declarations, verify three hosts with attached DPUs, one switch and one power shelf.
# Confirm discovered inventory separately from Ready capacity.
# No guest boot, SSH or application execution is established by StratumSIM.
# HTTP 200 alone does not establish successful installation.
```

Check: Record setup service health now. After the Day 0 declarations, record the terminal result and observed inventory for three host/DPU pairs, one switch and one power shelf. State any readiness limitations.

Source: orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md · Runtime and limits

## Requested reset and replay

Use the resource IDs recorded for this site and workshop rack.

```sh
# Record the IDs created by this workshop run.
# Use the lesson APIs to remove the run’s tenant resources in reverse dependency order.
# Reuse the existing NICo site and confirm the selected rack before replay.
```
