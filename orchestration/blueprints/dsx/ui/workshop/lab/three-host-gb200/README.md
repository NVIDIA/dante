# Three-host GB200 training inventory

`equipment.yaml` is the StratumSIM equipment document consumed by DANTE's
`deploy-stratum-sim` task. It provides one rack, three compute hosts, three
explicitly attached BlueField DPUs, one NVLink switch tray, one power shelf,
one busbar and one AC distribution node: 11 equipment records in total.
The three-host projection matches the course diagram. The underlying GB200
profile has richer device inventory; one course host represents one compute
tray. This is not a complete production NVL72 rack or a capacity qualification.

The course and deployed workspace have not been changed. These files are new
inputs for a separate, deliberately selected lab instance.

## Files and DANTE handoff

- `equipment.yaml`: feed this file to StratumSIM through DANTE.
- `dante-task.yaml`: task fragment for an existing generated DANTE workspace.
- `nico-rack-profile.toml`: separate NICo site-config fragment with expected
  counts 3/1/1 and RMS backends. StratumSIM does not consume this TOML.
- `validate.py`: local schema and training-inventory consistency checks.
- `validation.json`: the recorded validation scope and outstanding runtime checks.

Place `equipment.yaml` inside the mounted DANTE workspace. Copy the task
settings from `dante-task.yaml` into its existing `tasks.deploy-stratum-sim`
block, preserving its SSH, kubeconfig, registry and runtime settings. If the
dataset is in a subdirectory, change `dataset_file` to that workspace-relative
path. DANTE rejects datasets outside the mounted workspace.

The fragment selects a separate `dsx-lab-three-host` namespace and instance,
and uses `endpoint_mode: services` for this small inventory. The simulator image
reference comes from the existing workspace's configuration; its presence and
digest have not been checked against the registry. Resolve that before running.
This fragment is not a standalone workflow and does not install NICo or RMS.

Use the current `deploy-stratum-sim` equipment task. Its API loader understands
NVOS's multiple ports. The older `integrate-nico-stratum-sim` dataset enrollment
path is different: it requires a full Vera Rubin 18/9/4 inventory and declares
hosts with `NO_DPU`. It is not a supported ingestion path for this dataset.

## Rack and hardware identities

| Course component | Equipment label | Authored BMC MAC | Authored OOB address | Internal Redfish port |
|---|---|---|---|---:|
| Host 1 | `host-01` | `02:00:00:00:10:01` | `198.18.10.11` | 21001 |
| Host 1 DPU | `dpu-01` | `02:00:00:00:11:01` | `198.18.10.21` | 21101 |
| Host 2 | `host-02` | `02:00:00:00:10:02` | `198.18.10.12` | 21002 |
| Host 2 DPU | `dpu-02` | `02:00:00:00:11:02` | `198.18.10.22` | 21102 |
| Host 3 | `host-03` | `02:00:00:00:10:03` | `198.18.10.13` | 21003 |
| Host 3 DPU | `dpu-03` | `02:00:00:00:11:03` | `198.18.10.23` | 21103 |
| NVLink switch BMC | `nvlink-switch-01` | `02:00:00:00:20:01` | `198.18.10.51` | 21201 |
| Power-shelf controller | `power-shelf-01` | `02:00:00:00:30:01` | `198.18.10.31` | 21301 |

Host System and root Chassis serials are explicitly authored as `LAB-HOST-01`
through `LAB-HOST-03`; attached DPU System serials are `LAB-DPU-01` through
`LAB-DPU-03`. DMI product serials match those authored System identities.

Switch and power-shelf BMCs keep their native profile identities. The selected
authored Redfish identity bindings cover GB200 compute and BlueField, not these
other profiles. Read their actual chassis/System serials before creating the
corresponding Expected records. `LAB-SWITCH-01` is the authored **NVOS system**
serial; it must not be substituted for the switch BMC's observed serial.

The GB200 power-shelf System profile reports Lite-On, so the companion rack
profile selects `LiteOn`. Some additional PowerEquipment resources expose
Delta-style actions. The earlier Delta proposal has been corrected to align
the selected system-level identity and RMS vendor. Read back the selected
resources when checking NICo discovery and RMS dispatch.

The PDU feeds the shelf. The shelf feeds the busbar. The busbar feeds the three
compute trays and the NVLink switch tray. Physical containment uses `container`
independently: hosts/switch/shelf/busbar are in `rack-01`, and each DPU is inside
its host. Each host also declares the explicit PCIe card attachment. DANTE rack
selection therefore includes all three DPUs without treating PCIe as an AC feed.

## Network and protocol surfaces

- All eight Redfish listeners bind `0.0.0.0` on distinct ports and select HTTPS.
- Switch NVOS selects the supported `25.02` / `gb200-nvl-switch-tray` pair.
  NVUE uses port 22001, SSH/SFTP uses 22101 and NMX-C uses 22201. Optional gNMI
  and remote-transfer workflows are disabled. There is no fake `port` property
  on the NVOS configuration.
- The NVOS interface has MAC `02:00:00:00:20:02` and authored address
  `198.18.10.52`, distinct from the switch BMC.
- Each DPU has separate BMC and OS OOB identities. DPU OS authored addresses
  are `198.18.10.41` through `.43`; MACs are `02:00:00:00:13:01` through `:03`.
- A host-visible `hostpf0` boot interface belongs to each attached DPU. Its MAC
  is `02:00:00:00:12:01` through `:03`; it has no initial IP assignment.
  Host boot options reference that exact interface, not the BMC or DPU OS MAC.
- `Port0` and `Port1` are connector metadata for the course. They are not extra
  BMC endpoints, two tenant networks, running Linux interfaces or a packet fabric.
- No Ethernet Top of Rack switch is claimed by the NVLink tray model.

`0.0.0.0` is a bind address, not a destination. In services mode DANTE publishes
the observed BMC listeners on separate ClusterIPs at port 443 and NVOS on a
separate Service at 443/22/9370. Use the returned `devices[].bmc` and
`devices[].nvos` endpoint data, not guessed Service names or Pod IPs.

The `198.18.*` addresses are authored interface facts. `host_network: disabled`
does not install routes, and internal DHCP/IPAM does not send DHCP requests to
NICo. Publishing a Service does not make those authored addresses routable or
enroll an endpoint into Site Explorer. An enrollment adapter or correctly
prepared external DHCP/routing setup must establish that next layer.

## NICo/RMS ingestion and course use

The equipment document does not create a NICo Site, Expected Rack, Expected
Machine, Expected Switch, Expected Power Shelf, tenant, VPC, OS or instance.
Its `metadata` values are simulated annotations, not control-plane commands.

The intended course sequence is to select the actual site; install the companion
rack profile in its Core config; declare an Expected Rack referencing
`DSX_LAB_GB200_3H_1SW_1PS`; then have learners declare and ingest hosts, the
switch and the shelf through the respective NICo APIs. RMS handles the supported
hardware operations using the selected role/vendor/product-family descriptors.
BMC credentials and TLS policy must come from the prepared environment, not
this YAML. A successful Expected record POST is not a discovery or Ready result.

Native Scout/DPU `forge_agent` sections are intentionally absent. They need an
actual Forge service and trust binding, a source-preserving routable network,
separate private agent state, and returned host-interface UUIDs. No service URL
or UUID is fabricated here. Loading this YAML alone does not make host/DPU
GETs populated or bring the hosts to Ready, and it does not exercise DPF.
The integration phase must provide those bindings before those course outcomes
can be claimed. Do not select `NO_DPU` to conceal a missing DPU path.

For the native DPU integration described by the pinned source, use the supported
physical IPv4 Ethernet Virtualizer path initially. FNN/VF and other unsupported
features need separate backend proof. Real guest boot, SSH, data-plane isolation
and Platform application readiness require executable-backend verification.

## Validation and provenance

The inputs were checked against local StratumSIM source
`ad4203328b946fdeaffda3c047dcc52a4f4d2d0d`, DANTE's `deploy-stratum-sim`
equipment API loader at `afb02ad4a7dd260495ca7974c3fa3ee9a4a8be9b`, and NICo rack-profile definitions at
`956544eb66ab86b60df9452d9ec649a711f82304`. RMS source in the reference checkout
is `ec04289a8d9271ae1d0ab276aeb543b273a00bf3`.

Starting references are the synthetic two-host/BlueField fixture, the reduced
NVOS switch fixture, `schemas/datacenter-schema.yaml`, and
`docs/nvos-version-platform-support.md` in the Stratum checkout. New identities
are synthetic training data rather than captured hardware observations.

Run the repeatable schema/identity checks with Python containing PyYAML and
jsonschema:

```sh
python3 validate.py --stratum-repo /path/to/stratum
```

When `stratumsimctl` from that same revision is available, also run its native
semantic validator:

```sh
stratumsimctl builder validate equipment.yaml --mode simulator
```

See `validation.json` for exactly which checks ran. The native Rust validator,
registry/image availability, runtime listener startup and NICo/RMS end-to-end
ingestion require separate evidence; schema/parser checks do not establish them.
