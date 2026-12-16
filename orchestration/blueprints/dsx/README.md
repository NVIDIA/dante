# DSX blueprint

![DSX OS AI Factory Blueprint](docs/assets/dante_dsx_nico_workflow.jpeg)

Devlab is a blueprint that developers can use to set up an InfraSim simulation
environment using containers. It models host operating systems, BMC endpoints,
BlueField workers and the top-of-rack network on a Linux host. NICo, RMS
and DPF provide the native NVL72 infrastructure services, with MicroK8s running
the site services. Developers can inspect the simulated rack, open component
terminals, and rebuild and redeploy services through the workshop.

Ask for a **DSX OS Sim Starter Kit deployment** to deploy NICo, RMS, StratumSIM,
DPF and the vmctl-managed VM stack. The workspace generator accepts
`--dsx-starter-kit-deploy` and `--full-dsx-deploy` for this profile.
See the [workflow guide](examples/DSX_WORKSPACE.md).

Native DevLab applies the bundled NVL72 equipment YAML. With StratumSIM enabled, DevLab applies the verified export from the initial Builder design.

Use the [Devlab workspace guide](examples/full-deploy-inputs/devlab.md) for
deploy and teardown, the [Devlab task guide](docs/tasks/deploy-devlab.md) for
image roles, and the [third-party notice](../../../THIRD_PARTY_NOTICE) for
host, router and image dependencies.

See [the blueprint guide](docs/index.md) for ownership, builds and validation.

The blueprint component is now named `devlab`. This is a breaking rename of package paths,
task names (`deploy-devlab` and `destroy-devlab`), workspace keys, CLI flags,
`DEVLAB_*` environment variables, image references and runtime resource names.
Update external scripts and workspace copies to the new names before using this
checkout. Existing deployments retain their original names; use their matching
checkout and workspace for resume or cleanup before deploying with the new names.
