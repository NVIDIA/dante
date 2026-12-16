<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# destroy-devlab

Detach a fleet from Core and RMS, wait for both deployments, then remove its published device Services, runtime discovery Service and route ConfigMaps. The task checks the site-agent pairing, fleet labels and resource versions. This task detaches the fleet from the current site. Subsequent warm or full workflow stages remove DSX workloads and their managed data. With management storage deletion enabled the workflow also retires the MicroK8s cluster and both owned volumes. In a full teardown, run this step before removing NICo, RMS and StratumSIM. A second invocation at the end of a full destroy clears host artifacts after the infrastructure checkpoint.

| Parameter | Meaning |
| --- | --- |
| `chart_namespace` | DPF controller namespace containing the fleet-owned TLS chart reader. Detaches the reader and removes its certificate and key. |
| `name`, `site_id` | Fleet name and paired site UUID. |
| `namespace`, `core_deployment`, `core_service` | Core namespace, deployment and service. |
| `site_agent_namespace`, `site_agent_config_map` | Paired agent namespace and identity ConfigMap. |
| `rms_namespace` | RMS installation namespace. |
| `simulator_namespace`, `simulator_name` | Selected simulator installation. |
| `router` | Router configuration recorded at deploy. Removes the owned router, link devices, isolated segments and paired tenant containers. Teardown verifies each tenant container’s fleet, chassis, allocation UUID and image fingerprint before deleting it. |
| `remove_workers` | Defaults to false. The generator enables this for full teardown or a fresh-state warm teardown when router workers are configured. It removes the fleet-owned container workers, host Forge relays and VTEP tables. |
| `finalize_root`, `rack_builder` | The generated final step targets the dedicated remote root and its exact image builder. It requires matching teardown checkpoints. |
| `legacy_rack_images` | Role-to-image receipts from the selected legacy DevLab checkpoint, including registry digest and Incus fingerprint. Full destroy matches their build keys to the native Scout filesystem, runtime source archive and publication receipt in the shared cache. Additional role fingerprints from earlier attempts can be supplied in `retire_image_fingerprints`. |
| `retire_image_fingerprints` | Additional default-project Incus image fingerprints to remove during full teardown, for example a retired migration image. The generator includes the configured router and management pins in the final task. Provide full lowercase SHA-256 fingerprints. Instances and snapshots in any project block deletion of an image they use. |
| `timeout_seconds` | Total timeout in seconds, default 600. |
| `skip` | Skip teardown, default false. |

Both warm and full teardown delete the fleet-owned NVLink tray and power shelf containers. They also remove the host OS and two BMC containers for each selected chassis, detach its host PF, delete its isolated host link, remove the shared ConnectX bridge after detaching its hosts, and retire the fleet power timer. The `remove_workers` option removes the existing DPU workers and then deletes their fleet-owned management bridge after all attachments are gone. Use a runner that supports the deployed chassis layout.

A workflow that previously ran deploy-devlab can use its recorded target directly. For a separate destroy workspace, copy the target and router settings from that deployment report into the task configuration.

```yaml
tasks:
  destroy-devlab:
    name: workshop-fleet
    site_id: 11111111-1111-4111-8111-111111111111
    namespace: nico-system
    core_deployment: nico-api
    core_service: nico-api
    site_agent_namespace: nico-rest
    site_agent_config_map: nico-rest-site-agent-config
    rms_namespace: rack-manager
    simulator_namespace: stratumsim
    simulator_name: stratumsim
workflows:
  detach-workshop:
    - destroy-devlab
```
