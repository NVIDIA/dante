# Install the Simulation Lab

Day 0 · Step 1 of 17

Prepare the StratumSIM rack on the DSX Services site paired with Mirage. The workshop rack contains three hosts, one BlueField DPU per host, one NVLink switch and one power shelf.

## Prerequisites

Instructor-approved source access and revisions, supported equipment dataset, operator tools, and a dedicated ARM64 target with SSH/sudo.

## Execute this workflow

1. **Get the source.** Use the instructor-approved DSX Simulation Lab checkout and revision. Check the operator tools and target prerequisites before building.

2. **Build DSX Simulation Lab.** Build the DSX blueprint runner and verify that the container exposes the DSX Simulation Lab command-line interface.

3. **Prepare a workspace.** Copy the factory workspace and workshop-equipment.yaml. Select workshop-rack-1, the GB200 hardware family and matching rack profile settings for three hosts, one switch and one shelf. Configure pinned compatible images, charts and authentication.

4. **Run the deployment.** Run workshop-start to prepare the Expected Rack on the shared site. Publish the configured Visualizer port on host loopback. The fleet connector waits for the Day 0 device declarations and verifies DPF ingestion during enrollment.

5. **Verify readiness.** Inspect the terminal report, service health and host/DPU inventory. Save the report directory and source/image identities before moving on.

## Operational guidance

Use a dedicated ARM64 target and a new workspace. Read the approved source-stack guide before running commands. Fill every source revision, target, dataset and SSH path. Run workshop-start and keep its runner open while completing the Day 0 device declarations. A built image, running cursor or HTTP 200 does not establish terminal deployment success.

## Completion evidence

A built DSX Simulation Lab image, a reviewed workspace, a running Visualizer and a verified lab ready for the hardware steps.

The browser records your installation checklist. Confirm command results, terminal reports and live health in your own lab.
