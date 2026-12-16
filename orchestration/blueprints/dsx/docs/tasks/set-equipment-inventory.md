<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# set-equipment-inventory

Prepare matching simulator identities, boot NICs and a private expected-inventory manifest before deployment.

See the [complete factory workflow](https://github.com/NVIDIA/dante/tree/dev/docs/examples/dsx/nico-simulator-factory)
for operator inputs, prerequisites, task ordering, reruns and verification limits.
This task does not establish machine Ready state or OS provisioning.

## Parameters

| Parameter | Default | Meaning |
| --- | --- | --- |
| `rest_interface_declarations` | `false` | Include `interfaces` in REST Expected Machine requests only when the deployed REST contract supports them. The fleet connector also verifies the prepared declarations through Core. |
| `dataset_file` | Explicit input or preceding task result | Workspace equipment YAML. Omit on the simulator-enabled DevLab route to read the preceding task’s verified Builder export. |
| `output_dataset` | `factory-equipment.yaml` | Prepared workspace equipment file |
| `output_inventory` | `factory-expected.json` | Prepared private expected-inventory file |
| `racks` | Explicit input or preceding task result | Rack labels to enroll; defaults to all racks |
| `bmc_network` | `198.18.0.0/20` | Dedicated simulated BMC IPv4 prefix |
| `admin_network` | `10.224.0.0/20` | Source prefix for host PF links backed by attached DPUs; must match deploy-devlab. |
| `dpu_os_network` | `198.20.0.0/20` | Separate Underlay source prefix for the DPU OS. |
| `host_network` | `198.19.0.0/20` | Source prefix for standalone host NICs using HostInband |
| `bmc_username` | Explicit input or preceding task result | Factory username supported by the selected Stratum image |
| `bmc_password` | Explicit input or preceding task result | Factory password supported by the selected Stratum image |
| `nvos_username` | Explicit input or preceding task result | Required for selected switches; factory username accepted by the hardware simulator NVOS runtime |
| `nvos_password` | Explicit input or preceding task result | Required for selected switches; private factory password accepted by the hardware simulator NVOS runtime |
| `skip` | `false` | Skip simulator inventory preparation |

## Execution

```bash
src/dante/dante --workspace /absolute/path/to/private-workspace execute --workflow deploy
```

Use the complete example's `deploy` workflow so prerequisite task results are
available. The local inventory preparer has a separate `prepare` workflow.
Dry-run mode validates declared inputs and returns a planned result without
remote connections. Local prepared files must exist for downstream tasks that
read them.

Switch preparation creates an NVOS protocol with separate NVUE, SSH/SFTP and
NMX-C listener ports, preserving the declared switch OS MAC. The switch OS
receives a static address descending from the last usable address in the BMC
prefix; its upper half is reserved for these addresses. GB200 uses the supported
NVOS 25.02.2553 profile and Vera Rubin uses 25.03.0762. The GB200 profile supports
RMS certificate cleanup's repeated configuration apply when no values change.
Factory credentials seed NICo expected inventory; configure matching credentials
in the selected hardware image. Credentials are not embedded into protocol
configuration.

BlueField preparation declares one UEFI HTTPv4 option for its own boot MAC,
with an ARM64 HTTP PXE profile and a required internal simulator DHCP lease at
the requested DPU OS address. An authored boot script URL is retained. This
internal lease is simulation state; NICo interface discovery and ownership
must still be verified independently by the connector. A boot option alone
does not prove a successful artifact fetch, agent registration or Ready state.

For the paired GB200 workshop, the host-facing PF belongs to the attached DPU.
Preparation moves that interface, retaining its MAC and Admin address, onto
the DPU and points the host's HGX firmware option at it. The DPU's own BlueField
option selects its separate OOB interface. Each physical MAC is declared once;
the connector resolves both source identities through these references.

## Failure and ownership

Errors stop the workflow. Existing resources from another owner or conflicting
identities are refused. No database machine records, cleanup completions, or
healthy/Ready states are injected. Retain the private workspace and task logs
for readback before retrying an uncertain enrollment.

Rack profile configuration for the reduced workshop is documented in
`docs/examples/dsx/nico-simulator-factory/README.md`.

| Parameter | Default | Meaning |
| --- | --- | --- |
| `rack_profile_id` | `VRNVL72_DS9` | Expected Rack profile ID matching the dedicated Core configuration. |
