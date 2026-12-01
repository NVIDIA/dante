<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# destroy-mirage

Detach a fleet from Core and RMS, wait for both deployments, then remove its published device Services, runtime discovery Service and route ConfigMaps. The task checks the site-agent pairing, fleet labels and resource versions. Warm teardown retains enrolled credentials, site configuration and hardware inventory. In a full teardown, run this step before removing NICo, RMS and StratumSIM. Incus worker provisioning has a separate lifecycle.

| Parameter | Meaning |
| --- | --- |
| `chart_namespace` | DPF controller namespace containing the fleet-owned TLS chart reader. Detaches the reader and removes its certificate and key. |
| `name`, `site_id` | Fleet name and paired site UUID. |
| `namespace`, `core_deployment`, `core_service` | Core namespace, deployment and service. |
| `site_agent_namespace`, `site_agent_config_map` | Paired agent namespace and identity ConfigMap. |
| `rms_namespace` | RMS installation namespace. |
| `simulator_namespace`, `simulator_name` | Selected simulator installation. |
| `router` | Router configuration recorded at deploy. Removes the owned router, link devices and isolated segments. |
| `remove_workers` | Defaults to false. For a full teardown, remove the router profile’s fleet-owned Incus workers, host Forge relays and VTEP tables. |
| `timeout_seconds` | Total timeout in seconds, default 600. |
| `skip` | Skip teardown, default false. |

A workflow that previously ran deploy-mirage can use its recorded target directly. For a separate destroy workspace, copy the target and router settings from that deployment report into the task configuration.

```yaml
tasks:
  destroy-mirage:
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
    - destroy-mirage
```
