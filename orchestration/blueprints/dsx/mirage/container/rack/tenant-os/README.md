# Mirage tenant userspace on Incus

The Host OS role has two boot environments. Stock Scout retains its enrolled disk and TPM devices. A Debian ARM64 system container boots the tenant root filesystem on the Spark kernel. Each allocation has its own tenant disk. Exactly one environment runs with the allocated MAC.

The rack builder publishes the tenant image and packages its registry digest into a pinned Incus image. The site operator selects the mapping between NICo's Debian installer artifacts and that image. Keep the machine ID, instance UUID, OS profile UUID, kernel and initrd URLs, kernel arguments, allocated MAC, tenant bridge, Incus fingerprint and rootfs SHA-256 together in the reviewed selection file. The tenant container retains the same record in `user.dsx.boot-selection`. The Debian installer kernel and initrd identify the requested OS. Incus starts Debian systemd on the shared kernel.

## Tray handoff

On Spark2, run `qualification/hbn/wire-tenant` with the Docker tray name and chassis name. It connects the stock DHCP server on its agent-configured interface and prints the host bridge for the selection. With the Compose HBN layout, select the existing `<tray>-hbn_host_pf` network behind the host PF MACVLAN. With the standalone HBN bridge layout, select `<tray>-tenant-access`. On this harness the stock DPU service supplies DHCP and FMDS. Tenant SSH authorization goes in the assigned instance's cloud-init user data using NICo's normal tenant API. Use a tenant-owned OS profile if the shared profile disallows overrides.

Run the following on the authorized runner for each action. The selection file and image receipt on Spark must match the reviewed build. The runner reads the current assignment from NICo for each invocation. The Spark command accepts that readback on standard input.

```sh
python3 read_assignment.py "$NICO_ORG_API" "$SELECTION" |
  "$ON_SPARK" 'd=/var/lib/dsx/mirage/tenant-boot/workshop-host-1; sudo -n python3 "$d/handoff.py" stage dsx-os-sim workshop-host-1 "$d/selection.json" "$d/image-receipt.json" -'
```

Use `stage` to create the stopped tenant, `tenant` to hand off from Scout, and `scout` to return to the enrolled Scout while the assignment is still active. Each transition checks the machine, instance, boot profile, image and NIC. The power handler uses the logical host's active instance UUID to route subsequent Rust BMC On and Off transitions to Debian. The handoff records a timestamp so an older observation cannot power down the newly allocated tenant. Explicit teardown and deallocation are separate operations.

## Acceptance evidence

Measure from the accepted handoff to a successful SSH command in the tenant VRF and to cloud-init's final timestamp. Record the stock DHCP ACK and networkd journal for the same MAC, the HBN neighbor entry, the instance ID returned by FMDS inside Debian, and cloud-init's result file. Verify that the stopped Scout retains its TPM devices, the tenant has only its root disk and tenant NIC, and NICo reports the assignment and alerts after its health evaluation window.
