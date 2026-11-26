# DANTE workflow engine

This tree contains reusable execution and scheduling, task interfaces, typed
configuration composition, state and checkpoint recovery, retries, logging,
reports, shared clients and generic Visualizer extension hooks. It contains no
blueprint imports or component toolchain builds.

From the repository root, enter `orchestration/`:

```bash
cd orchestration
just build-engine
just test-engine
python3 build/check_boundaries.py
```

These commands assemble into `.build/engine/` without blueprint packages.
Go task/result registration, extension configuration and UI registration are
engine-owned generated outputs. Canonical source is not modified by assembly.

Blueprint source mounts keep declared Go package destinations. Every build uses
the engine and its configuration/UI generators from the selected checkout. Git
tags identify releases of the engine and blueprints together; check out an
existing tag to reproduce its source inputs.

Generic clients receive optional task values through the common task contract;
they do not import concrete blueprint task or result packages. Blueprint
configuration and UI handlers are added only by generated registration.

The engine builds with its declared Go toolchain and generic dashboard build
inputs. Native vmctl, DPF, Kit and other component builds belong to their owning
blueprint. Assembled distributions include the repository's license and notice inputs.
