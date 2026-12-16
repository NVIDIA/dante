# NVL72 workshop inventory and live checks

The Devlab workspace generator packages [the authored equipment](../../devlab/container/rack-configs/nvl72/equipment.yaml) and derives the workshop declarations from it. Open the workshop through the deployment Visualizer and use the paired site throughout.

| Equipment | Authored count | Live check |
| --- | ---: | --- |
| Full rack | 1 | Match `nvl72-r01` and the `DEVLAB_NVL72_NVIDIA` Expected Rack profile. Inspect the discovered rack and validation differences. |
| Compute trays | 18 | Match each declaration to the discovered machine by chassis serial and BMC MAC. Check host health before allocation. |
| BlueField DPUs | 36 | On each tray, compare both authored serials to the two discovered device identities. Inspect DPF readiness for each DPU. |
| Ethernet switches | 6 | Inspect the rack's management and fabric connections. Check both fabric links for each DPU. |
| NVLink switch trays | 9 | Match each Expected Switch serial and BMC MAC to the selected tray and inspect its NVOS interfaces. |
| Power shelves | 8 | Match each Expected Power Shelf serial, BMC MAC and rack placement. |

The browser workbench resolves the organization, site and resource IDs through the same-origin NICo proxy. The equipment file supplies expected identity and wiring. Live GETs establish discovery, state and health. Tenant provisioning requires an allocation, a ready network, an operating system and an access key. Verify guest access after the instance reaches Ready.

[First installation and acceptance](../../examples/full-deploy-inputs/devlab.md) · [Learner guide](docs/beginners-guide/README.md)
