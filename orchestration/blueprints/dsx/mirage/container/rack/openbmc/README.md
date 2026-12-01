# Local BMC userspace

The ARM64 ASPEED AST2700 reference release supplies the original OpenBMC
`bmcweb`, phosphor inventory and user managers, D-Bus object mapper and
settings service. The systemd target starts these services inside the BMC.
A one-shot initializer calls the stock inventory manager with the system serial
read from the active Stratum deployment. Firmware flashing, GPIO and board
power operations need separate hardware integration.

This directory records the earlier OpenBMC prototype. The current Host BMC
and DPU BMC image builder consumes infra-controller’s Rust binary from the
Spark registry. See the [BMC build instructions](../bmc-mock/README.md).

The recipe checks the ASPEED v11.04 archive SHA-256
`04f60ce01466233134ef9164b667199e81c01ac96c9a07fbceb97bbb429c7a40`.
The release identifies bmcweb revision `71d859e85d`. Platform-specific NVIDIA
BMC firmware equivalence and DPF OEM operations require separate validation.
Use the exact Incus fingerprint from each build receipt in the workshop.
