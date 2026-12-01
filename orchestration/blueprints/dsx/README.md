# DSX blueprint

![DSX OS AI Factory Blueprint](docs/assets/dante_dsx_nico_workflow.jpeg)

The guestless workshop pairs NICo, RMS, StratumSIM and DPF with Mirage.
MicroK8s runs the site services. Incus runs on the Linux host and manages the
workshop host OSes, BMC endpoints, BlueField workers and the FRRouting top-of-rack router. The same
Mirage image supplies the supervised proxy and simulated agents and the worker
filesystem. The VM-backed profile uses vmctl.

Use the [Mirage workspace guide](examples/full-deploy-inputs/mirage.md) for
deploy and teardown, the [Mirage task guide](docs/tasks/deploy-mirage.md) for
image roles, and the [third-party notice](../../../THIRD_PARTY_NOTICE) for
host, router and image dependencies.

See [the blueprint guide](docs/index.md) for ownership, builds and validation.
