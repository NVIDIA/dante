# Kit network service integration tests

These manual integration tests and their shared Kit application helpers belong
to OVonSM. Assembly places this directory at the distribution's `tests/` path,
preserving its existing Python imports and relative Kit asset paths.

Build the selected OVonSM distribution before using the test harness. Running
these tests requires the corresponding Kit application source and toolchains;
they launch real local Kit processes. They are separate from the mocked browser
suite and are not run by the standard CI distribution checks.
