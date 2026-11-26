# Native frontend diagnostic trace

Set `VMCTL_PCI_TRACE_DIR` in the **QEMU process environment** to an existing,
writable directory before starting a disposable VM using the instrumented native
QEMU build. Setting it only on a client talking to an existing daemon does not
configure that daemon's environment. Use the supported `vm` workflow and an
isolated test daemon; do not replace the QEMU installation used by a retained
deployment or launch QEMU directly.

Tracing is off when the variable is absent or empty. Each device creates a new
owner-readable file named `vmctl-pci-PID-ADDRESS.trace`, using exclusive creation.
The file contains a 64-byte header and 4,096 records of 64 bytes each. Older
records are overwritten. Files remain after device teardown for collection;
remove collected diagnostic files when no longer needed. Creation/mapping errors
produce a warning and leave tracing disabled for that device.

Read a snapshot, including while the guest or a callback is stuck:

```sh
python3 trace-read.py /path/to/vmctl-pci-PID-ADDRESS.trace
```

The reader emits JSON lines sorted by event number. Records whose sequence
changes during the read are skipped. It handles either byte order. Snapshots are
not globally atomic. Repeated snapshots can capture progress, but the file is a
recent-event buffer, not a complete history or cumulative counter set.

Each record includes outer-host monotonic nanoseconds, a call identifier,
operation, phase, OS thread ID and two operation-specific arguments:

| Operation | Recorded data |
| --- | --- |
| read/write | Entry: BAR offset in arg0; BAR index in arg1's upper 32 bits and access size in its lower 32 bits. No guest payload values. |
| events | Backend-return: ABI result in arg0. |
| poll | Entry and exit cover the full poll callback. |
| irq | Observation: MSI-X enabled in arg0; entry and exit bracket the IRQ update. |
| pending | Backend-return: pending vector bitmap in arg0. Shares the IRQ call ID. |
| msix | Entry: vector in arg0 and effective masked state in arg1. Exit brackets `msix_notify`; shares the IRQ call ID. |

For reads, writes and events, backend-return separates time in the Go ABI call
from subsequent IRQ work. Compare entry and exit timestamps for the same call
and operation. An entry without an exit can identify an in-flight call, but an
absent entry can simply have been overwritten. MSI-X notification is not proof
that the guest serviced the interrupt. Correlate timestamps with outer-kernel
KVM timer/GIC traces.

All writes originate in callbacks serialized by QEMU's BQL; the Go-worker notify
callback deliberately does not write the buffer. The record path performs no
allocation, formatting or explicit file I/O. Mapping page faults, clock reads,
thread-ID reads and memory writes can still perturb timing. This instrumentation
is diagnostic; it is not a fix for the RCU stall.

Build integration embeds the header and includes it in the native QEMU build ID.
The buffer test is a standalone C test under `tests/trace-test.c`; it checks the
binary layout, disabled behavior, paired records and overwrite behavior. The
reader can be syntax checked with `python3 -m py_compile trace-read.py`.
