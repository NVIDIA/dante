// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function seedNICoMockData() {
  const siteId = "5b21b7f2-5a3c-4ed7-a5a5-80b634dd4ac1";

  window.NICO_MOCK_DATA = {
    generatedAt: "2026-08-07T16:42:18Z",
    kubernetesStatus: { enabled: true, available: true, complete: true, podsAvailable: true, error: "" },
    sites: [
      {
        id: siteId,
        infrastructureProviderId: "provider-nvidia-dsx",
        name: "sjc-01",
        description: "San Jose AI factory",
        status: "Registered",
        location: { city: "San Jose", region: "us-west", country: "US" },
        capabilities: { nativeNetworking: true, networkSecurityGroup: true, nvLinkPartition: true, flow: true, imageBasedOperatingSystem: true },
        machineStats: { total: 128, ready: 46, allocated: 71, provisioning: 8, attention: 3 },
        agentVersion: "1.8.0",
        lastSeenAt: "2026-08-07T16:41:54Z"
      },
      {
        id: "6c744cf1-a2d2-48f9-b030-3141c5a527ca",
        infrastructureProviderId: "provider-nvidia-dsx",
        name: "dfw-02",
        description: "Dallas expansion site",
        status: "Registering",
        location: { city: "Dallas", region: "us-central", country: "US" },
        capabilities: { nativeNetworking: true, networkSecurityGroup: true, nvLinkPartition: false, flow: true, imageBasedOperatingSystem: true },
        machineStats: { total: 64, ready: 38, allocated: 20, provisioning: 4, attention: 2 },
        agentVersion: "1.8.0",
        lastSeenAt: "2026-08-07T16:41:31Z"
      }
    ],

    racks: [
      { id: "rack-sjc01-r01", siteId, name: "R01", status: "Ready", nodeCount: 21, utilization: 82, attention: 0 },
      { id: "rack-sjc01-r02", siteId, name: "R02", status: "Ready", nodeCount: 23, utilization: 91, attention: 0 },
      { id: "rack-sjc01-r03", siteId, name: "R03", status: "Ready", nodeCount: 19, utilization: 74, attention: 0 },
      { id: "rack-sjc01-r04", siteId, name: "R04", status: "Validating", nodeCount: 22, utilization: 86, attention: 1 },
      { id: "rack-sjc01-r05", siteId, name: "R05", status: "Degraded", nodeCount: 20, utilization: 79, attention: 2 },
      { id: "rack-sjc01-r06", siteId, name: "R06", status: "Ready", nodeCount: 23, utilization: 90, attention: 0 }
    ],

    instanceTypes: [
      { id: "it-gb200-nvl72", siteId, name: "GB200-NVL72", status: "Registered", allocationStats: { source: "api", assigned: 72, total: 49, used: 49, unused: 0, unusedUsable: 0, maxAllocatable: 23 } },
      { id: "it-hgx-h100-8g", siteId, name: "HGX-H100-8G", status: "Registered", allocationStats: { source: "api", assigned: 40, total: 19, used: 19, unused: 0, unusedUsable: 0, maxAllocatable: 21 } },
      { id: "it-hgx-b200-8g", siteId, name: "HGX-B200-8G", status: "Registered", allocationStats: { source: "api", assigned: 16, total: 3, used: 3, unused: 0, unusedUsable: 0, maxAllocatable: 13 } }
    ],

    machines: [
      {
        id: "machine-sjc01-r03-u18",
        controllerMachineId: "sjc01-r03-u18",
        controllerMachineType: "x86_64",
        hwSkuDeviceType: "gpu",
        siteId,
        instanceTypeId: "it-gb200-nvl72",
        instanceId: null,
        tenantId: null,
        allocationStatus: "Unallocated",
        isUsableByTenant: true,
        status: "Ready",
        health: { status: "Healthy", alertCount: 0, source: "aggregate-host-health", observedAt: "2026-08-07T16:42:00Z", successes: [], alerts: [] },
        placementInRack: { rackId: "rack-sjc01-r03", rackName: "R03", rackUnit: "U18" },
        metadata: { serialNumber: "NV-SJC-032118", bmcIp: "10.48.3.118", powerState: "On" },
        associatedDpuMachineIds: ["dpu-sjc01-r03-u18-a", "dpu-sjc01-r03-u18-b"],
        lastSeenAt: "2026-08-07T16:42:00Z"
      },
      {
        id: "machine-sjc01-r02-u06",
        controllerMachineId: "sjc01-r02-u06",
        controllerMachineType: "x86_64",
        hwSkuDeviceType: "gpu",
        siteId,
        instanceTypeId: "it-gb200-nvl72",
        instanceId: "instance-inference-042",
        tenantId: "tenant-inference-prod",
        allocationStatus: "Allocated",
        isUsableByTenant: true,
        status: "Ready",
        health: { status: "Healthy", alertCount: 0, source: "aggregate-host-health", observedAt: "2026-08-07T16:41:57Z", successes: [], alerts: [] },
        placementInRack: { rackId: "rack-sjc01-r02", rackName: "R02", rackUnit: "U06" },
        metadata: { serialNumber: "NV-SJC-020906", bmcIp: "10.48.2.106", powerState: "On" },
        associatedDpuMachineIds: ["dpu-sjc01-r02-u06-a", "dpu-sjc01-r02-u06-b"],
        lastSeenAt: "2026-08-07T16:41:57Z"
      },
      {
        id: "machine-sjc01-r04-u27",
        controllerMachineId: "sjc01-r04-u27",
        controllerMachineType: "x86_64",
        hwSkuDeviceType: "gpu",
        siteId,
        instanceTypeId: "it-hgx-h100-8g",
        instanceId: "instance-research-118",
        tenantId: "tenant-applied-research",
        allocationStatus: "Allocated",
        isUsableByTenant: true,
        status: "Provisioning",
        health: { status: "Healthy", alertCount: 0, source: "aggregate-host-health", observedAt: "2026-08-07T16:42:11Z", successes: [], alerts: [] },
        placementInRack: { rackId: "rack-sjc01-r04", rackName: "R04", rackUnit: "U27" },
        metadata: { serialNumber: "NV-SJC-041627", bmcIp: "10.48.4.127", powerState: "On" },
        associatedDpuMachineIds: ["dpu-sjc01-r04-u27"],
        lastSeenAt: "2026-08-07T16:42:11Z"
      },
      {
        id: "machine-sjc01-r05-u11",
        controllerMachineId: "sjc01-r05-u11",
        controllerMachineType: "x86_64",
        hwSkuDeviceType: "gpu",
        siteId,
        instanceTypeId: "it-gb200-nvl72",
        instanceId: "instance-training-204",
        tenantId: "tenant-training-west",
        allocationStatus: "Allocated",
        isUsableByTenant: true,
        status: "Error",
        health: { status: "Degraded", alertCount: 2, summary: "NVLink domain warning", source: "aggregate-host-health", observedAt: "2026-08-07T16:40:58Z", successes: [], alerts: [] },
        placementInRack: { rackId: "rack-sjc01-r05", rackName: "R05", rackUnit: "U11" },
        metadata: { serialNumber: "NV-SJC-051011", bmcIp: "10.48.5.111", powerState: "On" },
        associatedDpuMachineIds: ["dpu-sjc01-r05-u11-a", "dpu-sjc01-r05-u11-b"],
        lastSeenAt: "2026-08-07T16:40:58Z"
      },
      {
        id: "machine-sjc01-r01-u31",
        controllerMachineId: "sjc01-r01-u31",
        controllerMachineType: "x86_64",
        hwSkuDeviceType: "gpu",
        siteId,
        instanceTypeId: "it-hgx-h100-8g",
        instanceId: "instance-vision-079",
        tenantId: "tenant-vision-platform",
        allocationStatus: "Allocated",
        isUsableByTenant: true,
        status: "Ready",
        health: { status: "Healthy", alertCount: 0, source: "aggregate-host-health", observedAt: "2026-08-07T16:41:50Z", successes: [], alerts: [] },
        placementInRack: { rackId: "rack-sjc01-r01", rackName: "R01", rackUnit: "U31" },
        metadata: { serialNumber: "NV-SJC-012031", bmcIp: "10.48.1.131", powerState: "On" },
        associatedDpuMachineIds: ["dpu-sjc01-r01-u31"],
        lastSeenAt: "2026-08-07T16:41:50Z"
      },
      {
        id: "machine-sjc01-r06-u04",
        controllerMachineId: "sjc01-r06-u04",
        controllerMachineType: "x86_64",
        hwSkuDeviceType: "gpu",
        siteId,
        instanceTypeId: "it-hgx-b200-8g",
        instanceId: null,
        tenantId: null,
        allocationStatus: "Unallocated",
        isUsableByTenant: true,
        status: "Ready",
        health: { status: "Healthy", alertCount: 0, source: "aggregate-host-health", observedAt: "2026-08-07T16:41:46Z", successes: [], alerts: [] },
        placementInRack: { rackId: "rack-sjc01-r06", rackName: "R06", rackUnit: "U04" },
        metadata: { serialNumber: "NV-SJC-060304", bmcIp: "10.48.6.104", powerState: "On" },
        associatedDpuMachineIds: ["dpu-sjc01-r06-u04"],
        lastSeenAt: "2026-08-07T16:41:46Z"
      }
    ],

    tenantAccounts: [
      { id: "ta-inference-prod", tenantId: "tenant-inference-prod", tenantOrg: "inference-prod", displayName: "Inference Production", status: "Registered", siteCapabilities: ["sjc-01"], createdAt: "2026-05-19T17:12:00Z" },
      { id: "ta-applied-research", tenantId: "tenant-applied-research", tenantOrg: "applied-research", displayName: "Applied Research", status: "Registered", siteCapabilities: ["sjc-01"], createdAt: "2026-06-02T10:20:00Z" },
      { id: "ta-training-west", tenantId: "tenant-training-west", tenantOrg: "training-west", displayName: "Training West", status: "Registered", siteCapabilities: ["sjc-01"], createdAt: "2026-06-18T14:08:00Z" },
      { id: "ta-vision-platform", tenantId: "tenant-vision-platform", tenantOrg: "vision-platform", displayName: "Vision Platform", status: "Pending", siteCapabilities: ["sjc-01"], createdAt: "2026-08-07T15:21:00Z" }
    ],

    allocations: [
      { id: "alloc-8f31", name: "inference-gb200", tenantId: "tenant-inference-prod", siteId, status: "Registered", allocationConstraints: [{ resourceType: "InstanceType", resourceTypeId: "it-gb200-nvl72", constraintType: "Reserved", constraintValue: 16 }] },
      { id: "alloc-72ab", name: "research-h100", tenantId: "tenant-applied-research", siteId, status: "Registered", allocationConstraints: [{ resourceType: "InstanceType", resourceTypeId: "it-hgx-h100-8g", constraintType: "Reserved", constraintValue: 8 }] },
      { id: "alloc-913c", name: "training-gb200", tenantId: "tenant-training-west", siteId, status: "Registered", allocationConstraints: [{ resourceType: "InstanceType", resourceTypeId: "it-gb200-nvl72", constraintType: "Reserved", constraintValue: 32 }] },
      { id: "alloc-net-23", name: "inference-network", tenantId: "tenant-inference-prod", siteId, status: "Registered", allocationConstraints: [{ resourceType: "IPBlock", resourceTypeId: "ipblock-sjc-tenant", derivedResourceId: "ipblock-inference-10-80", constraintType: "Reserved", constraintValue: 20 }] }
    ],

    vpcs: [
      { id: "vpc-inference-prod", tenantId: "tenant-inference-prod", siteId, name: "inference-prod", status: "Registered", routingProfile: "External", networkSecurityGroupId: "nsg-inference-default", nvLinkLogicalPartitionId: "nvlp-inference-01" },
      { id: "vpc-research", tenantId: "tenant-applied-research", siteId, name: "research-lab", status: "Registered", routingProfile: "Internal", networkSecurityGroupId: "nsg-research", nvLinkLogicalPartitionId: null },
      { id: "vpc-training-west", tenantId: "tenant-training-west", siteId, name: "training-west", status: "Updating", routingProfile: "External", networkSecurityGroupId: "nsg-training", nvLinkLogicalPartitionId: "nvlp-training-01" }
    ],

    subnets: [
      { id: "subnet-inference-a", vpcId: "vpc-inference-prod", siteId, name: "inference-a", prefix: "10.80.16.0/24", status: "Registered" },
      { id: "subnet-inference-b", vpcId: "vpc-inference-prod", siteId, name: "inference-b", prefix: "10.80.17.0/24", status: "Registered" },
      { id: "subnet-research", vpcId: "vpc-research", siteId, name: "research-a", prefix: "10.81.4.0/24", status: "Registered" },
      { id: "subnet-training", vpcId: "vpc-training-west", siteId, name: "training-a", prefix: "10.82.8.0/23", status: "Updating" }
    ],

    instances: [
      { id: "instance-inference-042", name: "infer-gb200-042", tenantId: "tenant-inference-prod", siteId, machineId: "machine-sjc01-r02-u06", instanceTypeId: "it-gb200-nvl72", vpcId: "vpc-inference-prod", operatingSystemId: "os-ubuntu-2404", status: "BootCompleted", interfaces: [{ subnetId: "subnet-inference-a", address: "10.80.16.42" }], createdAt: "2026-08-07T15:31:10Z" },
      { id: "instance-research-118", name: "research-h100-118", tenantId: "tenant-applied-research", siteId, machineId: "machine-sjc01-r04-u27", instanceTypeId: "it-hgx-h100-8g", vpcId: "vpc-research", operatingSystemId: "os-rhel-95", status: "Pending", interfaces: [{ subnetId: "subnet-research", address: "10.81.4.118" }], createdAt: "2026-08-07T16:35:42Z" },
      { id: "instance-training-204", name: "train-gb200-204", tenantId: "tenant-training-west", siteId, machineId: "machine-sjc01-r05-u11", instanceTypeId: "it-gb200-nvl72", vpcId: "vpc-training-west", operatingSystemId: "os-ubuntu-2404", status: "Error", interfaces: [{ subnetId: "subnet-training", address: "10.82.8.204" }], createdAt: "2026-08-06T22:11:18Z" },
      { id: "instance-vision-079", name: "vision-batch-079", tenantId: "tenant-vision-platform", siteId, machineId: "machine-sjc01-r01-u31", instanceTypeId: "it-hgx-h100-8g", vpcId: "vpc-research", operatingSystemId: "os-ubuntu-2404", status: "Ready", interfaces: [{ subnetId: "subnet-research", address: "10.81.4.79" }], createdAt: "2026-08-07T12:02:08Z" }
    ],

    taskRuns: [
      { id: "run-rack-validation-882", siteId, operationCode: "RackValidation", status: "Running", targetCount: 6, completedCount: 4, failedCount: 0, terminatedCount: 0, skippedCount: 0, startedAt: "2026-08-07T16:29:05Z", requestedBy: "ahunnargikar@nvidia.com" },
      { id: "run-fw-441", siteId, operationCode: "RackFirmwareUpdate", status: "Completed", targetCount: 2, completedCount: 2, failedCount: 0, terminatedCount: 0, skippedCount: 0, startedAt: "2026-08-07T14:04:22Z", requestedBy: "platform-automation" },
      { id: "run-bmc-rotation-219", siteId, operationCode: "CredentialRotation", status: "Completed", targetCount: 16, completedCount: 16, failedCount: 0, terminatedCount: 0, skippedCount: 0, startedAt: "2026-08-07T16:07:00Z", requestedBy: "security-automation" },
      { id: "run-dpu-reprovision-118", siteId, operationCode: "DPUReprovision", status: "Failed", targetCount: 1, completedCount: 0, failedCount: 1, terminatedCount: 0, skippedCount: 0, startedAt: "2026-08-07T13:18:51Z", requestedBy: "site-operator" }
    ],

    kubernetesComponents: [
      { id: "k8s-nico-api", name: "nico-api", plane: "NICo Core", namespace: "nico-system", kind: "Deployment", ready: 3, desired: 3, state: "Healthy", restarts: 0, version: "v2025.12.30-rc1", age: "14d", lastEvent: "gRPC and metrics probes passing" },
      { id: "k8s-nico-bmc-proxy", name: "nico-bmc-proxy", plane: "NICo Core", namespace: "nico-system", kind: "Deployment", ready: 2, desired: 2, state: "Healthy", restarts: 0, version: "v2025.12.30-rc1", age: "14d", lastEvent: "BMC proxy endpoints ready" },
      { id: "k8s-nico-dhcp", name: "nico-dhcp", plane: "NICo Core", namespace: "nico-system", kind: "Deployment", ready: 2, desired: 2, state: "Healthy", restarts: 0, version: "v2025.12.30-rc1", age: "14d", lastEvent: "DHCP metrics endpoint returned 200" },
      { id: "k8s-nico-dns", name: "nico-dns", plane: "NICo Core", namespace: "nico-system", kind: "StatefulSet", ready: 3, desired: 3, state: "Healthy", restarts: 0, version: "v2025.12.30-rc1", age: "14d", lastEvent: "Authoritative DNS replicas synchronized" },
      { id: "k8s-nico-pxe", name: "nico-pxe", plane: "NICo Core", namespace: "nico-system", kind: "Deployment", ready: 2, desired: 2, state: "Healthy", restarts: 0, version: "v2025.12.30-rc1", age: "14d", lastEvent: "PXE metrics endpoint returned 200" },
      { id: "k8s-nico-hardware-health", name: "nico-hardware-health", plane: "NICo Core", namespace: "nico-system", kind: "Deployment", ready: 1, desired: 2, state: "Degraded", restarts: 5, version: "v2025.12.30-rc1", age: "14d", lastEvent: "Pod nico-hardware-health-7b9 restarted after failed liveness probe" },
      { id: "k8s-nico-ssh-console", name: "nico-ssh-console-rs", plane: "NICo Core", namespace: "nico-system", kind: "Deployment", ready: 2, desired: 2, state: "Healthy", restarts: 0, version: "v2025.12.30-rc1", age: "14d", lastEvent: "SSH console service ready" },
      { id: "k8s-nico-dsx-consumer", name: "nico-dsx-exchange-consumer", plane: "NICo Core", namespace: "nico-system", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "v2025.12.30-rc1", age: "14d", lastEvent: "DSX Exchange subscription active" },
      { id: "k8s-nico-ntp", name: "nico-ntp", plane: "NICo Core", namespace: "nico-system", kind: "StatefulSet", ready: 2, desired: 2, state: "Healthy", restarts: 0, version: "v2025.12.30-rc1", age: "14d", lastEvent: "NTP pods running" },
      { id: "k8s-unbound", name: "unbound", plane: "NICo Core", namespace: "nico-system", kind: "Deployment", ready: 0, desired: 0, state: "Disabled", restarts: 0, version: "chart 0.1.0", age: "—", lastEvent: "Optional recursive DNS service disabled by values" },
      { id: "k8s-machine-a-tron", name: "nico-machine-a-tron", plane: "NICo Core", namespace: "nico-system", kind: "Deployment", ready: 0, desired: 0, state: "Disabled", restarts: 0, version: "chart 0.1.0", age: "—", lastEvent: "Optional machine ingestion service disabled by values" },

      { id: "k8s-rest-api", name: "nico-rest-api", plane: "REST & Workflow", namespace: "nico-rest", kind: "Deployment", ready: 2, desired: 2, state: "Healthy", restarts: 0, version: "1.6.0", age: "9d", lastEvent: "REST readiness and authentication checks passing" },
      { id: "k8s-rest-cert-manager", name: "nico-rest-cert-manager", plane: "REST & Workflow", namespace: "nico-rest", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.6.0", age: "9d", lastEvent: "REST certificate controller ready" },
      { id: "k8s-rest-site-manager", name: "nico-rest-site-manager", plane: "REST & Workflow", namespace: "nico-rest", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 1, version: "1.6.0", age: "9d", lastEvent: "Site registration service connected" },
      { id: "k8s-rest-cloud-worker", name: "nico-rest-cloud-worker", plane: "REST & Workflow", namespace: "nico-rest", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.6.0", age: "9d", lastEvent: "Temporal cloud namespace polling" },
      { id: "k8s-rest-site-worker", name: "nico-rest-site-worker", plane: "REST & Workflow", namespace: "nico-rest", kind: "Deployment", ready: 0, desired: 1, state: "Progressing", restarts: 2, version: "1.6.0", age: "9d", lastEvent: "Waiting for site Temporal certificate mount" },
      { id: "k8s-rest-site-agent", name: "nico-rest-site-agent", plane: "REST & Workflow", namespace: "nico-rest", kind: "StatefulSet", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.6.0", age: "9d", lastEvent: "Site agent registered and Flow connection ready" },
      { id: "k8s-flow", name: "flow", plane: "REST & Workflow", namespace: "flow", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "v2025.12.30-rc1", age: "9d", lastEvent: "Flow gRPC service and Temporal namespace ready" },
      { id: "k8s-keycloak", name: "keycloak", plane: "REST & Workflow", namespace: "nico-rest", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "24.0", age: "9d", lastEvent: "Development OIDC realm imported" },
      { id: "k8s-nico-mcp", name: "nico-mcp", plane: "REST & Workflow", namespace: "nico-rest", kind: "Deployment", ready: 0, desired: 0, state: "Disabled", restarts: 0, version: "chart 0.1.0", age: "—", lastEvent: "Optional standalone MCP service not installed" },

      { id: "k8s-temporal-frontend", name: "temporal-frontend", plane: "Temporal", namespace: "temporal", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.22.6", age: "9d", lastEvent: "Frontend TLS endpoint ready" },
      { id: "k8s-temporal-history", name: "temporal-history", plane: "Temporal", namespace: "temporal", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.22.6", age: "9d", lastEvent: "History shard ownership stable" },
      { id: "k8s-temporal-matching", name: "temporal-matching", plane: "Temporal", namespace: "temporal", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.22.6", age: "9d", lastEvent: "Task queue matching ready" },
      { id: "k8s-temporal-worker", name: "temporal-worker", plane: "Temporal", namespace: "temporal", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.22.6", age: "9d", lastEvent: "System workflows healthy" },
      { id: "k8s-temporal-admin", name: "temporal-admintools", plane: "Temporal", namespace: "temporal", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.22.6", age: "9d", lastEvent: "cloud, site, and flow namespaces verified" },
      { id: "k8s-temporal-web", name: "temporal-web", plane: "Temporal", namespace: "temporal", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.22.6", age: "9d", lastEvent: "Temporal Web UI available" },

      { id: "k8s-postgres-operator", name: "postgres-operator", plane: "Data & Security", namespace: "postgres", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.15.1", age: "14d", lastEvent: "PostgreSQL custom resources reconciled" },
      { id: "k8s-postgres", name: "nico-pg-cluster", plane: "Data & Security", namespace: "postgres", kind: "StatefulSet", ready: 3, desired: 3, state: "Healthy", restarts: 0, version: "PostgreSQL 17", age: "14d", lastEvent: "Patroni HA cluster and NICo databases ready" },
      { id: "k8s-vault", name: "vault", plane: "Data & Security", namespace: "vault", kind: "StatefulSet", ready: 3, desired: 3, state: "Healthy", restarts: 0, version: "chart 0.25.0", age: "14d", lastEvent: "All replicas initialized, unsealed, and HA enabled" },
      { id: "k8s-cert-manager", name: "cert-manager", plane: "Data & Security", namespace: "cert-manager", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "v1.17.1", age: "14d", lastEvent: "ClusterIssuers and certificates ready" },
      { id: "k8s-cert-cainjector", name: "cert-manager-cainjector", plane: "Data & Security", namespace: "cert-manager", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "v1.17.1", age: "14d", lastEvent: "CA bundles synchronized" },
      { id: "k8s-cert-webhook", name: "cert-manager-webhook", plane: "Data & Security", namespace: "cert-manager", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "v1.17.1", age: "14d", lastEvent: "Admission webhook ready" },
      { id: "k8s-external-secrets", name: "external-secrets", plane: "Data & Security", namespace: "external-secrets", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "0.14.3", age: "14d", lastEvent: "NICo ExternalSecrets synchronized" },
      { id: "k8s-external-secrets-cert", name: "external-secrets-cert-controller", plane: "Data & Security", namespace: "external-secrets", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "0.14.3", age: "14d", lastEvent: "Webhook certificates current" },
      { id: "k8s-external-secrets-webhook", name: "external-secrets-webhook", plane: "Data & Security", namespace: "external-secrets", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "0.14.3", age: "14d", lastEvent: "Admission webhook ready" },

      { id: "k8s-metallb-controller", name: "metallb-controller", plane: "Cluster Networking", namespace: "metallb-system", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "0.14.5", age: "14d", lastEvent: "LoadBalancer address pools reconciled" },
      { id: "k8s-metallb-speaker", name: "metallb-speaker", plane: "Cluster Networking", namespace: "metallb-system", kind: "DaemonSet", ready: 3, desired: 3, state: "Healthy", restarts: 0, version: "0.14.5", age: "14d", lastEvent: "BGP peers established and service VIPs reachable" },
      { id: "k8s-local-path", name: "local-path-provisioner", plane: "Cluster Networking", namespace: "local-path-storage", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "installer manifest", age: "14d", lastEvent: "Default storage class available" },

      { id: "k8s-dpf-operator", name: "dpf-operator-controller-manager", plane: "DOCA Platform", namespace: "dpf-operator-system", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "v26.4.0", age: "11d", lastEvent: "DPF resources reconciled" },
      { id: "k8s-kamaji", name: "kamaji", plane: "DOCA Platform", namespace: "dpf-operator-system", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "1.2.0", age: "11d", lastEvent: "DPUCluster control plane ready" },
      { id: "k8s-maintenance-operator", name: "maintenance-operator", plane: "DOCA Platform", namespace: "dpf-operator-system", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "0.3.0", age: "11d", lastEvent: "Node maintenance requests reconciled" },
      { id: "k8s-nfd", name: "node-feature-discovery-master", plane: "DOCA Platform", namespace: "dpf-operator-system", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "0.18.3", age: "11d", lastEvent: "Node feature labels current" },
      { id: "k8s-argo-repo", name: "argo-cd-argocd-repo-server", plane: "DOCA Platform", namespace: "dpf-operator-system", kind: "Deployment", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "chart 9.4.1", age: "11d", lastEvent: "DPF application manifests available" },
      { id: "k8s-argo-controller", name: "argo-cd-argocd-application-controller", plane: "DOCA Platform", namespace: "dpf-operator-system", kind: "StatefulSet", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "chart 9.4.1", age: "11d", lastEvent: "DPF applications synchronized" },
      { id: "k8s-dpucluster", name: "carbide-dpf-cluster", plane: "DOCA Platform", namespace: "dpf-operator-system", kind: "DPUCluster", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "v26.4.0", age: "11d", lastEvent: "Custom resource phase Ready" },
      { id: "k8s-dpf-config", name: "dpfoperatorconfig", plane: "DOCA Platform", namespace: "dpf-operator-system", kind: "DPFOperatorConfig", ready: 1, desired: 1, state: "Healthy", restarts: 0, version: "v26.4.0", age: "11d", lastEvent: "Ready condition True; DPU services scheduled" },

      { id: "k8s-job-vault-pki", name: "vault-pki-config", plane: "Lifecycle Jobs", namespace: "nico-system", kind: "Job", ready: 1, desired: 1, state: "Completed", restarts: 0, version: "bootstrap", age: "14d", lastEvent: "Vault PKI and AppRole configuration completed" },
      { id: "k8s-job-core-migrate", name: "nico-api-migrate-7kz2m", plane: "Lifecycle Jobs", namespace: "nico-system", kind: "Job", ready: 1, desired: 1, state: "Completed", restarts: 0, version: "v2025.12.30-rc1", age: "14d", lastEvent: "Core database migration completed" },
      { id: "k8s-job-rest-migrate", name: "nico-rest-db-migrate", plane: "Lifecycle Jobs", namespace: "nico-rest", kind: "Job", ready: 1, desired: 1, state: "Completed", restarts: 0, version: "1.6.0", age: "9d", lastEvent: "REST and Temporal database migration completed" },
      { id: "k8s-job-flow-tokens", name: "flow-vault-tokens", plane: "Lifecycle Jobs", namespace: "nico-system", kind: "Job", ready: 1, desired: 1, state: "Completed", restarts: 0, version: "bootstrap", age: "9d", lastEvent: "Flow Vault tokens issued" },
      { id: "k8s-job-site-agent", name: "nico-rest-site-agent-bootstrap", plane: "Lifecycle Jobs", namespace: "nico-rest", kind: "Job", ready: 1, desired: 1, state: "Completed", restarts: 0, version: "1.6.0", age: "9d", lastEvent: "Site registration secret generated" }
    ],

    repairs: [
      { id: "repair-sjc-r05-u11", siteId, machineId: "machine-sjc01-r05-u11", instanceId: "instance-training-204", summary: "NVLink domain health degraded", healthStatus: "Degraded", alertCount: 1, observedAt: "2026-08-07T16:24:09Z" },
      { id: "repair-sjc-r04-u09", siteId, machineId: "machine-sjc01-r04-u09", instanceId: null, summary: "DPU NIC firmware outside baseline", healthStatus: "Degraded", alertCount: 1, observedAt: "2026-08-07T12:47:33Z" }
    ],

    operatingSystems: [
      { id: "os-ubuntu-2404", siteIds: [siteId, "6c744cf1-a2d2-48f9-b030-3141c5a527ca"], name: "Ubuntu 24.04 LTS", status: "Registered", siteCount: 2, ipxeTemplateId: "ipxe-ubuntu-2404" },
      { id: "os-rhel-95", siteIds: [siteId], name: "Red Hat Enterprise Linux 9.5", status: "Registered", siteCount: 1, ipxeTemplateId: "ipxe-rhel-95" },
      { id: "os-dgx-711", siteIds: [siteId], name: "DGX OS 7.1.1", status: "Validating", siteCount: 1, ipxeTemplateId: "ipxe-dgx-711" }
    ],

    sshKeyGroups: [
      { id: "sshg-platform", siteIds: [siteId, "6c744cf1-a2d2-48f9-b030-3141c5a527ca"], name: "platform-operators", keyCount: 7, status: "Registered", siteCount: 2 },
      { id: "sshg-research", siteIds: [siteId], name: "research-admins", keyCount: 4, status: "Registered", siteCount: 1 },
      { id: "sshg-breakfix", siteIds: [siteId], name: "break-fix", keyCount: 3, status: "Updating", siteCount: 1 }
    ],

    credentials: [
      { id: "credential-bmc-site", kind: "BMC", scope: "sjc-01", status: "Current", rotatedAt: "2026-08-05T19:11:00Z" },
      { id: "credential-uefi-site", kind: "UEFI", scope: "sjc-01", status: "Current", rotatedAt: "2026-08-01T08:40:00Z" },
      { id: "credential-ufm", kind: "UFM", scope: "sjc-01", status: "ExpiresSoon", rotatedAt: "2026-05-12T13:30:00Z" }
    ],

    activity: [
      { id: "event-1", siteId, kind: "success", title: "Instance infer-gb200-042 reached BootCompleted", detail: "Inference Production · sjc01-r02-u06", occurredAt: "2026-08-07T16:40:18Z" },
      { id: "event-2", siteId, kind: "info", title: "Allocation inference-gb200 registered", detail: "16 × GB200-NVL72 · inference-prod", occurredAt: "2026-08-07T16:31:10Z" },
      { id: "event-3", siteId, kind: "warning", title: "Machine health degraded", detail: "sjc01-r05-u11 · NVLink domain warning", occurredAt: "2026-08-07T16:24:09Z" },
      { id: "event-4", siteId, kind: "success", title: "BMC credential rotation completed", detail: "16 machines · rack R02", occurredAt: "2026-08-07T16:08:12Z" }
    ]
  };
})();
