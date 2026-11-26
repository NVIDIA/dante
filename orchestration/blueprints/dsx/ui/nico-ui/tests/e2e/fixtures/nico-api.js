// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { test: base, expect } = require("@playwright/test");

const API_PREFIX = "/proxy/nico-rest/v2/org/test-org/nico/";
const API_PATH_PATTERN = /^\/proxy\/nico-rest\/v2\/org\/([^/]+)\/nico\/(.*)$/;
const FIXED_TIME = "2026-08-28T17:00:00Z";
const REBOOT_ACCEPTED_TIME = "2026-08-28T17:00:01Z";
const REBOOTING_TIME = "2026-08-28T17:00:02Z";
const REBOOT_TERMINAL_TIME = "2026-08-28T17:00:03Z";
const ROUTING_PROFILE_OVERRIDE_FIELDS = [
  "routeTargetImports",
  "routeTargetsOnExports",
  "leakDefaultRouteFromUnderlay",
  "leakTenantHostRoutesToUnderlay",
  "tenantLeakCommunitiesAccepted",
  "acceptedLeaksFromUnderlay",
  "allowedAnycastPrefixes"
];

function clone(value) {
  return value === undefined ? undefined : JSON.parse(JSON.stringify(value));
}

function validateCapabilityDeviceTypes(capabilities = []) {
  const index = capabilities.findIndex((capability) => capability.deviceType != null
    && !((capability.type === "Network" && capability.deviceType === "DPU")
      || (capability.type === "GPU" && capability.deviceType === "NVLink")));
  return index < 0 ? null : { status: 400, body: {
    message: "Error validating Instance Type request data",
    data: { [`machineCapabilities.${index}.deviceType`]: `Unsupported Device Type specified for ${capabilities[index].type} Capability ${capabilities[index].deviceType}` }
  } };
}

function routingProfileOverridesResponse(value = {}) {
  return Object.fromEntries(ROUTING_PROFILE_OVERRIDE_FIELDS.map((field) => [
    field,
    Object.prototype.hasOwnProperty.call(value, field) ? clone(value[field]) : null
  ]));
}

function interfaceResponse(networkInterface = {}, instanceId = "instance-e2e", index = 0) {
  const response = clone(networkInterface);
  const requestedIpAddress = response.ipAddress;
  delete response.ipAddress;
  return {
    id: response.id || `interface-${instanceId}-${index + 1}`,
    instanceId: response.instanceId || instanceId,
    ...response,
    ...(requestedIpAddress ? { requestedIpAddress } : {}),
    macAddress: response.macAddress || `02:00:00:00:00:${String(index + 1).padStart(2, "0")}`,
    ipAddresses: Array.isArray(response.ipAddresses) ? response.ipAddresses : [`198.51.100.${index + 10}`],
    status: response.status || "Ready",
    created: response.created || FIXED_TIME,
    updated: response.updated || FIXED_TIME
  };
}

function infinibandResponse(networkInterface = {}, instanceId = "instance-e2e", index = 0) {
  return {
    id: `infiniband-${instanceId}-${index + 1}`,
    instanceId,
    ...clone(networkInterface),
    guid: `946dae03003394${String(index).padStart(2, "0")}`,
    status: "Ready",
    created: FIXED_TIME,
    updated: FIXED_TIME
  };
}

function nvLinkResponse(networkInterface = {}, instanceId = "instance-e2e", index = 0) {
  return {
    id: `nvlink-${instanceId}-${index + 1}`,
    instanceId,
    ...clone(networkInterface),
    nvLinkDomainId: `nvlink-domain-response-${index + 1}`,
    gpuGuid: `gpu-guid-response-${index + 1}`,
    status: "Ready",
    created: FIXED_TIME,
    updated: FIXED_TIME
  };
}

function requestKeysFitExisting(requested, existing, keyFor) {
  const remaining = new Map();
  existing.forEach((item) => {
    const key = keyFor(item);
    remaining.set(key, (remaining.get(key) || 0) + 1);
  });
  return requested.every((item) => {
    const key = keyFor(item);
    const count = remaining.get(key) || 0;
    if (!count) return false;
    remaining.set(key, count - 1);
    return true;
  });
}

const infiniBandRequestKey = (networkInterface = {}) => `${networkInterface.partitionId || ""}\u0000${networkInterface.device || ""}\u0000${networkInterface.deviceInstance}`;
const nvLinkRequestKey = (networkInterface = {}) => `${networkInterface.nvLinkLogicalPartitionId || ""}\u0000${networkInterface.deviceInstance}`;

function dpuServiceResponse(deployment = {}, instanceId = "instance-e2e", index = 0) {
  const request = clone(deployment);
  const dpuExtensionServiceId = request.dpuExtensionServiceId;
  delete request.dpuExtensionServiceId;
  return {
    id: `dpu-deployment-${instanceId}-${index + 1}`,
    dpuExtensionService: {
      id: dpuExtensionServiceId,
      name: `Response-only DPU service ${index + 1}`,
      serviceType: "KubernetesPod",
      latestVersion: "response-only-latest",
      status: "Ready"
    },
    ...request,
    status: "Running",
    created: FIXED_TIME,
    updated: FIXED_TIME
  };
}

function enrichedMachineCapabilities(capabilities = []) {
  return clone(capabilities).map((capability) => capability.type === "CPU" ? {
    ...capability,
    cores: 18,
    threads: 36,
    hardwareRevision: "e2e-response-revision",
    responseOnlyInventoryId: "must-not-round-trip"
  } : capability);
}

function createInitialState() {
  return {
    serviceAccount: {
      enabled: false,
      infrastructureProviderId: null,
      tenantId: null
    },
    provider: {
      id: "provider-a",
      org: "test-org",
      orgDisplayName: "E2E Infrastructure Provider"
    },
    currentTenant: {
      id: "tenant-a",
      org: "tenant-a",
      orgDisplayName: "Tenant Alpha",
      status: "Ready",
      capabilities: { targetedInstanceCreation: true }
    },
    tenantStats: {
      instance: { pending: 0, provisioning: 0, ready: 1, error: 0, terminating: 0, total: 1 },
      tenantAccount: { invited: 0, pending: 0, ready: 1, error: 0, total: 1 },
      vpc: { pending: 0, provisioning: 0, ready: 2, error: 0, deleting: 0, total: 2 },
      subnet: { pending: 0, provisioning: 0, ready: 1, error: 0, deleting: 0, total: 1 },
      vpcPrefix: { pending: 0, provisioning: 0, ready: 2, error: 0, deleting: 0, total: 2 },
      infinibandPartition: { pending: 0, provisioning: 0, ready: 1, error: 0, deleting: 0, total: 1 },
      nvLinkLogicalPartition: { pending: 0, provisioning: 0, ready: 1, error: 0, deleting: 0, total: 1 }
    },
    sites: [
      {
        id: "site-a",
        name: "E2E Site Alpha",
        displayName: "E2E Site Alpha",
        status: "Registered",
        isOnline: true,
        isSerialConsoleSSHKeysEnabled: false,
        capabilities: {
          nativeNetworking: true,
          networkSecurityGroup: true,
          infinibandPartition: true,
          nvLinkPartition: true,
          flow: true,
          imageBasedOperatingSystem: true,
          dpsPowerManagement: true
        },
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "site-disabled",
        name: "E2E Site Restricted",
        displayName: "E2E Site Restricted",
        status: "Registered",
        isOnline: true,
        isSerialConsoleSSHKeysEnabled: false,
        capabilities: {
          nativeNetworking: false,
          networkSecurityGroup: false,
          nvLinkPartition: false,
          flow: false,
          imageBasedOperatingSystem: true
        },
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    tenantAccounts: [
      {
        id: "account-a",
        infrastructureProviderId: "provider-a",
        infrastructureProviderOrg: "test-org",
        tenantId: "tenant-a",
        tenantOrg: "tenant-a",
        tenant: { id: "tenant-a", org: "tenant-a", orgDisplayName: "Tenant Alpha" },
        status: "Ready",
        siteCapabilities: [
          { siteIds: [], targetedInstanceCreation: false },
          { siteIds: ["site-a"], targetedInstanceCreation: true },
          { siteIds: ["site-disabled"], targetedInstanceCreation: false }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "account-secret",
        infrastructureProviderId: "provider-a",
        infrastructureProviderOrg: "test-org",
        tenantId: "tenant-secret",
        tenantOrg: "tenant-secret",
        tenant: { id: "tenant-secret", org: "tenant-secret", orgDisplayName: "Secret Tenant" },
        status: "Ready",
        siteCapabilities: [
          { siteIds: [], targetedInstanceCreation: false },
          { siteIds: ["site-a"], targetedInstanceCreation: true }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    allocations: [
      {
        id: "allocation-a",
        name: "Alpha GPU reservation",
        description: "Initial deterministic reservation",
        tenantId: "tenant-a",
        siteId: "site-a",
        status: "Registered",
        allocationConstraints: [
          {
            id: "constraint-a",
            allocationId: "allocation-a",
            resourceType: "InstanceType",
            resourceTypeId: "instance-type-a",
            constraintType: "Reserved",
            constraintValue: 2,
            created: FIXED_TIME,
            updated: FIXED_TIME
          }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "allocation-secret",
        name: "Secret reservation",
        tenantId: "tenant-secret",
        siteId: "site-a",
        status: "Registered",
        allocationConstraints: [],
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    ipBlocks: [
      {
        id: "ip-block-site-a",
        name: "Site Alpha public pool",
        description: "Provider-owned allocation source",
        siteId: "site-a",
        infrastructureProviderId: "provider-a",
        tenantId: null,
        routingType: "Public",
        prefix: "198.51.100.0",
        prefixLength: 24,
        protocolVersion: "IPv4",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "ip-block-site-disabled",
        name: "Restricted site private pool",
        siteId: "site-disabled",
        infrastructureProviderId: "provider-a",
        tenantId: null,
        routingType: "DatacenterOnly",
        prefix: "203.0.113.0",
        prefixLength: 24,
        protocolVersion: "IPv4",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "ip-block-derived-tenant-a",
        name: "Derived tenant allocation",
        siteId: "site-a",
        infrastructureProviderId: "provider-a",
        tenantId: "tenant-a",
        routingType: "Public",
        prefix: "198.51.100.0",
        prefixLength: 24,
        protocolVersion: "IPv4",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "ip-block-pending-site-a",
        name: "Pending provider pool",
        siteId: "site-a",
        infrastructureProviderId: "provider-a",
        tenantId: null,
        routingType: "Public",
        prefix: "192.0.2.0",
        prefixLength: 24,
        protocolVersion: "IPv4",
        status: "Pending",
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "ip-block-unknown-scope",
        name: "Unknown ownership pool",
        siteId: "site-a",
        infrastructureProviderId: "provider-a",
        routingType: "Public",
        prefix: "192.0.3.0",
        prefixLength: 24,
        protocolVersion: "IPv4",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    networkSecurityGroups: [
      {
        id: "network-security-group-a",
        name: "Tenant Alpha VPC firewall",
        description: "Ready policy selectable by Tenant Alpha at Site Alpha",
        tenantId: "tenant-a",
        siteId: "site-a",
        labels: { environment: "e2e" },
        rules: [{
          name: "allow-https",
          direction: "INGRESS",
          action: "PERMIT",
          protocol: "TCP",
          sourcePrefix: "0.0.0.0/0",
          destinationPrefix: "198.51.100.0/24",
          sourcePortRange: "1-65535",
          destinationPortRange: "443",
          priority: 100
        }],
        status: "Ready",
        statusHistory: [
          { status: "Ready", message: "Network security group is ready", created: FIXED_TIME, updated: FIXED_TIME }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "network-security-group-secret",
        name: "Secret tenant firewall",
        tenantId: "tenant-secret",
        siteId: "site-a",
        rules: [],
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    instanceTypes: [
      {
        id: "instance-type-a",
        name: "e2e.gpu.small",
        description: "Deterministic GPU shape",
        siteId: "site-a",
        machineCapabilities: [
          { type: "InfiniBand", name: "MT2910 Family [ConnectX-7]", vendor: "NVIDIA", count: 2, inactiveDevices: [1] },
          { type: "GPU", name: "H100", vendor: "NVIDIA", deviceType: "NVLink", count: 4 }
        ],
        status: "Ready",
        allocationStats: {
          assigned: 2,
          total: 2,
          used: 1,
          unused: 1,
          unusedUsable: 1,
          maxAllocatable: 1
        },
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    machineAssociations: [
      {
        instanceTypeId: "instance-type-a",
        machineId: "machine-a",
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    instances: [
      {
        id: "instance-a",
        name: "alpha-worker-01",
        description: "Existing tenant workload",
        tenantId: "tenant-a",
        siteId: "site-a",
        machineId: "machine-a",
        instanceTypeId: "instance-type-a",
        vpcId: "vpc-a",
        operatingSystemId: "os-a",
        status: "Ready",
        labels: { environment: "e2e" },
        interfaces: [{ subnetId: "subnet-a", ipAddresses: ["10.10.0.10"] }],
        infinibandInterfaces: [
          {
            id: "infiniband-instance-a-1",
            instanceId: "instance-a",
            partitionId: "ib-partition-a",
            device: "MT2910 Family [ConnectX-7]",
            vendor: "NVIDIA",
            deviceInstance: 0,
            isPhysical: true,
            guid: "946dae0300339400",
            status: "Ready",
            created: FIXED_TIME,
            updated: FIXED_TIME
          }
        ],
        nvLinkInterfaces: [
          {
            id: "nvlink-instance-a-1",
            instanceId: "instance-a",
            nvLinkLogicalPartitionId: "nvlink-logical-partition-a",
            nvLinkDomainId: "nvlink-domain-a",
            deviceInstance: 0,
            gpuGuid: "gpu-guid-instance-a-1",
            status: "Ready",
            created: FIXED_TIME,
            updated: FIXED_TIME
          }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "instance-secret",
        name: "secret-worker-01",
        tenantId: "tenant-secret",
        siteId: "site-a",
        machineId: "machine-secret",
        instanceTypeId: "instance-type-a",
        vpcId: "vpc-secret",
        operatingSystemId: "os-a",
        status: "Ready",
        interfaces: [{ subnetId: "subnet-secret", ipAddresses: ["10.99.0.10"] }],
        infinibandInterfaces: [
          {
            id: "infiniband-instance-secret-1",
            instanceId: "instance-secret",
            partitionId: "infiniband-partition-secret",
            device: "Secret fabric adapter",
            deviceInstance: 0,
            isPhysical: true,
            guid: "secret-guid",
            status: "Ready",
            created: FIXED_TIME,
            updated: FIXED_TIME
          }
        ],
        nvLinkInterfaces: [
          {
            id: "nvlink-instance-secret-1",
            instanceId: "instance-secret",
            nvLinkLogicalPartitionId: "nvlink-logical-partition-secret",
            nvLinkDomainId: "nvlink-domain-secret",
            deviceInstance: 0,
            gpuGuid: "secret-gpu-guid",
            status: "Ready",
            created: FIXED_TIME,
            updated: FIXED_TIME
          }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    vpcs: [
      {
        id: "vpc-a",
        name: "Tenant Alpha VPC",
        tenantId: "tenant-a",
        siteId: "site-a",
        status: "Ready",
        routingProfile: "internal",
        description: "Classic network for the existing tenant workload",
        labels: { environment: "e2e" },
        controllerVpcId: "controller-vpc-a",
        org: "tenant-a",
        requestedVni: 12001,
        vni: 12001,
        statusHistory: [
          { status: "Ready", message: "VPC has been successfully provisioned on Site", created: FIXED_TIME, updated: FIXED_TIME }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "vpc-secondary",
        name: "Tenant Alpha secondary VPC",
        tenantId: "tenant-a",
        siteId: "site-a",
        status: "Ready",
        routingProfile: "internal",
        description: "FNN network used by advanced interface fixtures",
        labels: { environment: "e2e", fabric: "fnn" },
        networkVirtualizationType: "FNN",
        nvLinkLogicalPartitionId: "nvlink-logical-partition-a",
        controllerVpcId: "controller-vpc-secondary",
        org: "tenant-a",
        statusHistory: [
          { status: "Ready", message: "FNN VPC has been successfully provisioned on Site", created: FIXED_TIME, updated: FIXED_TIME }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "vpc-secret",
        name: "Secret VPC",
        tenantId: "tenant-secret",
        siteId: "site-a",
        status: "Ready",
        routingProfile: "internal",
        networkVirtualizationType: "ETHERNET_VIRTUALIZER",
        controllerVpcId: "controller-vpc-secret",
        org: "tenant-secret",
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "vpc-secret-fnn",
        name: "Secret FNN VPC",
        tenantId: "tenant-secret",
        siteId: "site-a",
        status: "Ready",
        routingProfile: "internal",
        networkVirtualizationType: "FNN",
        controllerVpcId: "controller-vpc-secret-fnn",
        org: "tenant-secret",
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    subnets: [
      {
        id: "subnet-a",
        name: "Tenant Alpha subnet",
        siteId: "site-a",
        vpcId: "vpc-a",
        ipv4Prefix: "10.10.0.0",
        prefixLength: 24,
        routingType: "DatacenterOnly",
        status: "Ready",
        controllerNetworkSegmentId: "controller-subnet-a",
        statusHistory: [
          { status: "Ready", message: "Subnet has been successfully provisioned on Site", created: FIXED_TIME, updated: FIXED_TIME }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "subnet-secret",
        name: "Secret subnet",
        siteId: "site-a",
        vpcId: "vpc-secret",
        ipv4Prefix: "10.99.0.0",
        prefixLength: 24,
        routingType: "DatacenterOnly",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    vpcPrefixes: [
      {
        id: "vpc-prefix-primary-a",
        name: "Tenant Alpha primary FNN prefix",
        siteId: "site-a",
        vpcId: "vpc-secondary",
        ipBlockId: "ip-block-derived-tenant-a",
        prefix: "198.51.100.0/29",
        prefixLength: 29,
        status: "Ready",
        usageStats: {
          acquiredIPs: 2,
          acquiredPrefixes: 0,
          availableIPs: 6,
          availablePrefixes: ["198.51.100.0/30", "198.51.100.4/30"],
          availableSmallestPrefixes: 2
        },
        statusHistory: [
          { status: "Ready", message: "VPC prefix has been successfully provisioned", created: FIXED_TIME, updated: FIXED_TIME }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "vpc-prefix-secondary-a",
        name: "Tenant Alpha secondary FNN prefix",
        siteId: "site-a",
        vpcId: "vpc-secondary",
        ipBlockId: "ip-block-derived-tenant-a",
        prefix: "198.51.100.8/30",
        prefixLength: 30,
        status: "Ready",
        usageStats: {
          acquiredIPs: 1,
          acquiredPrefixes: 0,
          availableIPs: 2,
          availablePrefixes: [],
          availableSmallestPrefixes: 0
        },
        statusHistory: [
          { status: "Ready", message: "VPC prefix has been successfully provisioned", created: FIXED_TIME, updated: FIXED_TIME }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "vpc-prefix-secret",
        name: "Secret FNN prefix",
        siteId: "site-a",
        vpcId: "vpc-secret-fnn",
        ipBlockId: "ip-block-site-a",
        prefix: "198.51.100.128/28",
        prefixLength: 28,
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    infinibandPartitions: [
      {
        id: "ib-partition-a",
        name: "Tenant Alpha training fabric",
        description: "InfiniBand partition for distributed training",
        tenantId: "tenant-a",
        siteId: "site-a",
        controllerIBPartitionId: "controller-ib-partition-a",
        partitionKey: "0x1a",
        partitionName: "tenant-alpha-training",
        mtu: 4000,
        rateLimit: 100,
        serviceLevel: 5,
        enableSharp: true,
        labels: { purpose: "training", environment: "e2e" },
        status: "Ready",
        statusHistory: [
          { status: "Pending", message: "Request received, pending processing", created: "2026-08-28T16:58:00Z", updated: "2026-08-28T16:58:00Z" },
          { status: "Ready", message: "InfiniBand partition is configured", created: FIXED_TIME, updated: FIXED_TIME }
        ],
        created: "2026-08-28T16:58:00Z",
        updated: FIXED_TIME
      },
      {
        id: "infiniband-partition-secret",
        name: "Secret training fabric",
        tenantId: "tenant-secret",
        siteId: "site-a",
        controllerIBPartitionId: "controller-ib-partition-secret",
        partitionKey: "0x7f",
        partitionName: "secret-training",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    nvLinkLogicalPartitions: [
      {
        id: "nvlink-logical-partition-a",
        name: "Tenant Alpha GPU domain",
        description: "NVLink logical partition for the training allocation",
        tenantId: "tenant-a",
        siteId: "site-a",
        status: "Ready",
        statusHistory: [
          { status: "Pending", message: "Request received, pending processing", created: "2026-08-28T16:58:00Z", updated: "2026-08-28T16:58:00Z" },
          { status: "Ready", message: "NVLink logical partition is configured", created: FIXED_TIME, updated: FIXED_TIME }
        ],
        created: "2026-08-28T16:58:00Z",
        updated: FIXED_TIME
      },
      {
        id: "nvlink-logical-partition-secret",
        name: "Secret GPU domain",
        tenantId: "tenant-secret",
        siteId: "site-a",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    operatingSystems: [
      {
        id: "os-a",
        name: "Ubuntu 24.04 E2E",
        infrastructureProviderId: "provider-a",
        type: "Image",
        allowOverride: true,
        isActive: true,
        status: "Ready",
        siteAssociations: [{ siteId: "site-a" }]
      }
    ],
    expectedMachines: [],
    machines: [
      {
        id: "machine-a",
        controllerMachineId: "machine-a",
        siteId: "site-a",
        rackId: "rack-a",
        instanceTypeId: "instance-type-a",
        instanceId: "instance-a",
        tenantId: "tenant-a",
        isAssigned: true,
        isUsableByTenant: true,
        status: "Ready",
        serialNumber: "E2E-MACHINE-A",
        bmcIp: "192.0.2.10",
        health: { status: "Healthy", observedAt: FIXED_TIME }
      },
      {
        id: "machine-free",
        controllerMachineId: "machine-free",
        siteId: "site-a",
        rackId: "rack-a",
        isAssigned: false,
        isUsableByTenant: true,
        status: "Ready",
        serialNumber: "E2E-MACHINE-FREE",
        bmcIp: "192.0.2.11",
        machineCapabilities: [
          { type: "CPU", name: "E2E CPU", frequency: "3.0GHz", count: 2 },
          { type: "InfiniBand", name: "MT2910 Family [ConnectX-7]", vendor: "NVIDIA", count: 2, inactiveDevices: [1] },
          { type: "GPU", name: "H100", vendor: "NVIDIA", deviceType: "NVLink", count: 2 }
        ],
        health: { status: "Healthy", observedAt: FIXED_TIME }
      },
      {
        id: "machine-reset",
        controllerMachineId: "machine-reset",
        siteId: "site-a",
        rackId: "rack-a",
        isAssigned: false,
        isUsableByTenant: true,
        status: "Reset",
        serialNumber: "E2E-MACHINE-RESET",
        bmcIp: "192.0.2.14",
        machineCapabilities: [{ type: "CPU", name: "E2E CPU", frequency: "3.0GHz", count: 2 }],
        health: { status: "Healthy", observedAt: FIXED_TIME }
      },
      {
        id: "machine-unhealthy",
        controllerMachineId: "machine-unhealthy",
        siteId: "site-a",
        rackId: "rack-a",
        isAssigned: false,
        isUsableByTenant: false,
        status: "Maintenance",
        serialNumber: "E2E-MACHINE-UNHEALTHY",
        bmcIp: "192.0.2.13",
        health: {
          status: "Degraded",
          summary: "Provider-authorized maintenance exception",
          alertCount: 1,
          observedAt: FIXED_TIME
        }
      },
      {
        id: "machine-restricted-free",
        controllerMachineId: "machine-restricted-free",
        siteId: "site-disabled",
        rackId: "rack-disabled",
        isAssigned: false,
        isUsableByTenant: true,
        status: "Ready",
        serialNumber: "E2E-MACHINE-RESTRICTED",
        bmcIp: "192.0.2.12",
        health: { status: "Healthy", observedAt: FIXED_TIME }
      },
      {
        id: "machine-secret",
        controllerMachineId: "machine-secret",
        siteId: "site-a",
        rackId: "rack-a",
        instanceTypeId: "instance-type-a",
        instanceId: "instance-secret",
        tenantId: "tenant-secret",
        isAssigned: true,
        isUsableByTenant: true,
        status: "Ready",
        serialNumber: "E2E-MACHINE-SECRET",
        bmcIp: "192.0.2.99",
        health: { status: "Healthy", observedAt: FIXED_TIME }
      }
    ],
    racks: [
      {
        id: "rack-a",
        siteId: "site-a",
        name: "E2E-RACK-A",
        status: "Ready",
        components: [
          { id: "component-a", externalId: "machine-a", slotId: 1 },
          { id: "component-free", externalId: "machine-free", slotId: 2 },
          { id: "component-reset", externalId: "machine-reset", slotId: 4 },
          { id: "component-unhealthy", externalId: "machine-unhealthy", slotId: 3 }
        ]
      }
    ],
    statusHistory: {
      "instance-a": [
        { status: "Pending", message: "Request accepted", created: "2026-08-28T16:58:00Z", updated: "2026-08-28T16:58:00Z" },
        { status: "Ready", message: "Provisioning complete", created: "2026-08-28T16:59:00Z", updated: "2026-08-28T16:59:00Z" }
      ]
    },
    statusSequences: {},
    taskRuns: [],
    sshKeyGroups: [
      {
        id: "ssh-key-group-a",
        name: "Tenant Alpha operators",
        tenantId: "tenant-a",
        status: "Ready",
        sshKeys: [{ id: "ssh-key-a" }],
        siteAssociations: [{ siteId: "site-a" }]
      }
    ],
    activity: []
  };
}

class NicoMockApi {
  constructor(page) {
    this.page = page;
    this.role = "provider";
    this.state = createInitialState();
    this.requests = [];
    this.denials = new Set();
    this.rebootTerminalStatus = "Ready";
    this.instanceTypeUpdateTransitions = ["Registering", "Ready"];
    this.instanceDetailResponses = [];
    this.statusHistoryFailures = new Map();
    this.statusHistoryFailureStatuses = new Map();
    this.authorizationRoles = null;
    this.developmentAuthEnabled = true;
    this.sshAccess = {};
    this.terminalEnabled = false;
    this.serverAuthEnabled = false;
    this.organization = "test-org";
    this.serviceAccountMode = false;
    this.nextId = 1;
    this.resourceTransitions = new Map();
    this.pendingDeletions = new Map();
    this.deletionErrors = new Set();
    this.heldInstanceDeletions = new Set();
    this.pendingAssociationDeletions = new Set();
    this.pendingExpectedMachineDiscoveries = new Map();
  }

  transitionKey(kind, id) {
    return `${kind}\u0000${id}`;
  }

  holdInstanceDeletion(id) {
    this.heldInstanceDeletions.add(id);
    return () => this.heldInstanceDeletions.delete(id);
  }

  advanceTransition(kind, item) {
    const key = this.transitionKey(kind, item.id);
    const states = this.resourceTransitions.get(key);
    if (!states?.length) return clone(item);
    const response = clone(item);
    const nextStatus = states.shift();
    item.status = nextStatus;
    item.updated = FIXED_TIME;
    item.statusHistory ||= [];
    if (item.statusHistory.at(-1)?.status !== nextStatus) {
      item.statusHistory.push({
        status: nextStatus,
        message: nextStatus === "Configuring"
          ? "NICo is reconciling the requested configuration"
          : `${kind} reached ${nextStatus}`,
        created: FIXED_TIME,
        updated: FIXED_TIME
      });
    }
    if (!states.length) this.resourceTransitions.delete(key);
    return response;
  }

  deletingResource(kind, id, collection) {
    const key = this.transitionKey(kind, id);
    if (!this.pendingDeletions.has(key)) return null;
    const item = collection.find((candidate) => candidate.id === id);
    if (!item) {
      this.pendingDeletions.delete(key);
      return this.notFound();
    }
    const response = clone(item);
    if (this.deletionErrors.has(key)) {
      item.status = "Error";
      item.updated = FIXED_TIME;
      item.statusHistory ||= [];
      item.statusHistory.push({
        status: "Error",
        message: `${kind} deletion failed`,
        created: FIXED_TIME,
        updated: FIXED_TIME
      });
      this.deletionErrors.delete(key);
      this.pendingDeletions.delete(key);
      return { body: response };
    }
    collection.splice(collection.indexOf(item), 1);
    this.pendingDeletions.delete(key);
    return { body: response };
  }

  async install() {
    await this.page.route("**/config.js", async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "text/javascript; charset=utf-8",
        body: `window.NICO_UI_CONFIG = Object.freeze(${JSON.stringify({
          dataMode: "live",
          preparedMachineURL: this.preparedMachineURL || "",
          preparedOSURL: this.preparedOSURL || "",
          onboardingCLIURL: "/nico-ui/cli/",
          instanceSSHJumpHost: this.instanceSSHJumpHost || "",
          instanceSSHHelper: this.instanceSSHHelper || "",
          instanceSSHUser: "rocky",
          instanceTerminalEnabled: Boolean(this.instanceTerminalEnabled),
          instanceTerminalURL: "/terminal/",
          organization: this.organization,
          nicoApiBasePath: "/proxy/nico-rest/",
          kubernetesApiBasePath: "/proxy/nico-k8s/",
          kubernetesStatusEnabled: this.kubernetesStatusEnabled === true,
          developmentAuthEnabled: this.developmentAuthEnabled,
          sshAccess: this.sshAccess,
          terminalEnabled: this.terminalEnabled,
          serverAuthEnabled: this.serverAuthEnabled,
          terminalPath: "/terminal",
          bearerTokenStorageKey: "nico.jwt",
          ...(Array.isArray(this.authorizationRoles) ? { authorizationRoles: this.authorizationRoles } : {}),
          instancePollIntervalMs: 50,
          instancePollMaxAttempts: 20
        })});`
      });
    });
    await this.page.route("**/proxy/nico-rest/**", (route) => this.handle(route));
  }

  setRole(role) {
    if (!["provider", "tenant"].includes(role)) throw new Error(`unsupported E2E role ${role}`);
    this.role = role;
    this.state.serviceAccount = {
      enabled: this.serviceAccountMode,
      infrastructureProviderId: this.serviceAccountMode ? this.state.provider.id : null,
      tenantId: this.serviceAccountMode ? this.state.currentTenant.id : null
    };
  }

  setSession({ role, organization, authorizationRoles, serviceAccountMode = false }) {
    this.organization = organization;
    this.authorizationRoles = serviceAccountMode
      ? ["PROVIDER_ADMIN", "TENANT_ADMIN"]
      : clone(authorizationRoles);
    this.serviceAccountMode = serviceAccountMode;
    if (serviceAccountMode) {
      this.state.provider.org = organization;
      this.state.currentTenant.org = organization;
      const account = this.state.tenantAccounts.find((candidate) => candidate.infrastructureProviderId === this.state.provider.id
        && candidate.tenantId === this.state.currentTenant.id);
      if (account) {
        account.infrastructureProviderOrg = organization;
        account.tenantOrg = organization;
        account.status = "Ready";
      }
    }
    this.setRole(role);
  }

  effectiveRoles() {
    return new Set([
      ...(this.authorizationRoles || []),
      ...(this.serviceAccountMode
        ? ["PROVIDER_ADMIN", "TENANT_ADMIN"]
        : this.authorizationRoles === null
          ? [this.role === "provider" ? "PROVIDER_ADMIN" : "TENANT_ADMIN"]
          : [])
    ]);
  }

  isProviderAdmin() {
    return this.effectiveRoles().has("PROVIDER_ADMIN");
  }

  isProviderReader() {
    const roles = this.effectiveRoles();
    return roles.has("PROVIDER_ADMIN") || roles.has("PROVIDER_VIEWER");
  }

  isTenantAdmin() {
    return this.effectiveRoles().has("TENANT_ADMIN");
  }

  matchingRequests(method, path) {
    return this.requests.filter((request) => request.method === method && request.path === path);
  }

  lastRequest(method, path) {
    return this.matchingRequests(method, path).at(-1);
  }

  async handle(route) {
    const request = route.request();
    const url = new URL(request.url());
    const match = url.pathname.match(API_PATH_PATTERN);
    if (!match) return route.fallback();
    const requestOrganization = decodeURIComponent(match[1]);
    if (requestOrganization !== this.organization) {
      const denied = this.forbidden();
      return this.fulfill(route, denied.status, denied.body);
    }

    const path = decodeURIComponent(match[2]).replace(/\/+$/, "");
    const method = request.method();
    let body;
    if (request.postData()) {
      try { body = request.postDataJSON(); } catch { body = request.postData(); }
    }
    this.requests.push({ organization: requestOrganization, method, path, query: Object.fromEntries(url.searchParams), body: clone(body) });

    try {
      if (this.denials.has(`${method} ${path}`)) {
        const denied = this.forbidden();
        return this.fulfill(route, denied.status, denied.body);
      }
      const response = this.dispatch(method, path, body, Object.fromEntries(url.searchParams));
      return this.fulfill(route, response.status || 200, response.body, response.headers);
    } catch (error) {
      return this.fulfill(route, 500, { message: error.message });
    }
  }

  dispatch(method, path, body, query = {}) {
    if (method === "GET" && path === "service-account/current") {
      return { body: this.state.serviceAccount };
    }
    if (method === "GET" && ["provider/current", "infrastructure-provider/current"].includes(path)) {
      return this.isProviderReader()
        ? { body: this.state.provider } : this.forbidden();
    }
    if (method === "GET" && path === "tenant/current") {
      return this.isTenantAdmin()
        ? { body: this.state.currentTenant } : this.forbidden();
    }
    if (method === "GET" && path === "tenant/current/stats") {
      return this.isTenantAdmin()
        ? { body: this.reconcileTenantStats() } : this.forbidden();
    }
    if (path === "tenant/account") return this.tenantAccountCollection(method, body);
    if (path.startsWith("tenant/account/")) return this.tenantAccountResource(method, path.slice("tenant/account/".length), body);
    if (path === "allocation") return this.allocationCollection(method, body);
    if (path.startsWith("allocation/")) return this.allocationResource(method, path.slice("allocation/".length), body);
    if (path === "expected-machine") return this.expectedMachineCollection(method, body);
    if (path.startsWith("expected-machine/")) {
      return this.expectedMachineResource(method, path.slice("expected-machine/".length));
    }
    if (path === "ipblock") return this.ipBlockCollection(method, body);
    if (path.startsWith("ipblock/")) return this.ipBlockResource(method, path.slice("ipblock/".length));
    if (path === "operating-system") return this.operatingSystemCollection(method, body);
    if (path.startsWith("operating-system/")) {
      return this.operatingSystemResource(method, path.slice("operating-system/".length));
    }
    if (path === "vpc") return this.vpcCollection(method, body);
    if (path.startsWith("vpc/")) return this.vpcResource(method, path.slice("vpc/".length), body);
    if (path === "subnet") return this.subnetCollection(method, body);
    if (path.startsWith("subnet/")) return this.subnetResource(method, path.slice("subnet/".length), body);
    if (path === "vpc-prefix") return this.vpcPrefixCollection(method, body);
    if (path.startsWith("vpc-prefix/")) return this.vpcPrefixResource(method, path.slice("vpc-prefix/".length), body);
    if (path === "infiniband-partition") return this.infinibandPartitionCollection(method, body);
    if (path.startsWith("infiniband-partition/")) {
      return this.infinibandPartitionResource(method, path.slice("infiniband-partition/".length), body);
    }
    if (path === "nvlink-logical-partition") return this.nvLinkLogicalPartitionCollection(method, body, query);
    if (path.startsWith("nvlink-logical-partition/")) {
      return this.nvLinkLogicalPartitionResource(method, path.slice("nvlink-logical-partition/".length), body, query);
    }
    if (path === "instance/type") return this.instanceTypeCollection(method, body);
    if (path.startsWith("instance/type/")) return this.instanceTypeResource(method, path.slice("instance/type/".length), body);
    if (path === "instance/batch") return this.batchInstanceCollection(method, body);
    if (path === "instance") return this.instanceCollection(method, body);
    if (path.startsWith("instance/")) return this.instanceResource(method, path.slice("instance/".length), body);
    if (path.startsWith("machine/")) return this.machineResource(method, path.slice("machine/".length));

    const collections = {
      site: "sites",
      ipblock: "ipBlocks",
      "operating-system": "operatingSystems",
      machine: "machines",
      rack: "racks",
      "task/run": "taskRuns",
      sshkeygroup: "sshKeyGroups",
      audit: "activity",
      "network-security-group": "networkSecurityGroups"
    };
    if (method === "GET" && collections[path]) {
      return { body: this.visibleCollection(collections[path]) };
    }
    return { status: 404, body: { message: "Resource not found" } };
  }

  machineResource(method, id) {
    if (method !== "GET") return this.methodNotAllowed();
    const machine = this.state.machines.find((candidate) => candidate.id === id);
    if (!machine) return this.notFound();
    if (this.isProviderReader()) return { body: machine };
    const visible = this.visibleCollection("machines").some((candidate) => candidate.id === id);
    return visible ? { body: machine } : this.forbidden();
  }

  currentTenantId() {
    return this.state.currentTenant.id;
  }

  accountBelongsToCurrentTenant(account) {
    if (!account) return false;
    if (account.tenantId && account.tenantId === this.currentTenantId()) return true;
    return !account.tenantId
      && Boolean(account.tenantOrg)
      && account.tenantOrg === this.state.currentTenant.org;
  }

  tenantSite(siteId, capability) {
    const account = this.state.tenantAccounts.find((candidate) => candidate.tenantId === this.currentTenantId());
    const associatedByCapability = account?.siteCapabilities
      ?.some((siteCapability) => (siteCapability.siteIds || []).includes(siteId));
    const associatedByResource = this.state.allocations
      .some((allocation) => allocation.tenantId === this.currentTenantId() && allocation.siteId === siteId)
      || this.state.vpcs.some((vpc) => vpc.tenantId === this.currentTenantId() && vpc.siteId === siteId)
      || this.state.instances.some((instance) => instance.tenantId === this.currentTenantId() && instance.siteId === siteId);
    const associated = account?.status === "Ready" && (associatedByCapability || associatedByResource);
    const site = this.state.sites.find((candidate) => candidate.id === siteId);
    if (!associated || !site || site.status !== "Registered" || site.isOnline !== true) return null;
    if (capability && site.capabilities?.[capability] !== true) return null;
    return site;
  }

  tenantTargetedInstanceCreationAt(siteId) {
    const account = this.state.tenantAccounts.find((candidate) => candidate.tenantId === this.currentTenantId());
    if (account?.status !== "Ready" || !this.tenantSite(siteId)) return false;
    const defaultCapability = account.siteCapabilities
      ?.find((capability) => !(capability.siteIds || []).length)?.targetedInstanceCreation;
    const override = account.siteCapabilities
      ?.find((capability) => (capability.siteIds || []).includes(siteId));
    return (override?.targetedInstanceCreation ?? defaultCapability) === true;
  }

  tenantVpcs() {
    return this.state.vpcs.filter((vpc) => vpc.tenantId === this.currentTenantId());
  }

  tenantAddressSpaces(collectionName) {
    const vpcIds = new Set(this.tenantVpcs().map((vpc) => vpc.id));
    return this.state[collectionName].filter((item) => vpcIds.has(item.vpcId));
  }

  validationError(message, data) {
    return { status: 400, body: { message, ...(data ? { source: "body", data } : {}) } };
  }

  conflict(message) {
    return { status: 409, body: { message } };
  }

  beginReconciliation(kind, item, message = "Request received, pending processing") {
    item.status = "Pending";
    item.updated = FIXED_TIME;
    item.statusHistory ||= [];
    item.statusHistory.push({ status: "Pending", message, created: FIXED_TIME, updated: FIXED_TIME });
    this.resourceTransitions.set(this.transitionKey(kind, item.id), ["Configuring", "Ready"]);
  }

  beginDeletion(kind, item) {
    item.status = "Deleting";
    item.updated = FIXED_TIME;
    item.statusHistory ||= [];
    item.statusHistory.push({
      status: "Deleting",
      message: "Deletion request was accepted",
      created: FIXED_TIME,
      updated: FIXED_TIME
    });
    this.resourceTransitions.delete(this.transitionKey(kind, item.id));
    this.pendingDeletions.set(this.transitionKey(kind, item.id), true);
  }

  validName(value) {
    return typeof value === "string" && value.trim().length > 0;
  }

  validLabels(value) {
    return value === undefined || (value !== null && typeof value === "object" && !Array.isArray(value));
  }

  validateIpBlock(blockId, siteId, protocolVersion, prefixLength) {
    const block = this.state.ipBlocks.find((candidate) => candidate.id === blockId
      && candidate.tenantId === this.currentTenantId());
    if (!block || block.siteId !== siteId || block.status !== "Ready") {
      return { error: this.validationError("IP block must be Ready, tenant-accessible, and at the VPC site") };
    }
    if (protocolVersion && block.protocolVersion !== protocolVersion) {
      return { error: this.validationError(`${protocolVersion} fields require an ${protocolVersion} IP block`) };
    }
    const maximumLength = block.protocolVersion === "IPv6" ? 128 : 32;
    if (!Number.isInteger(prefixLength) || prefixLength < Number(block.prefixLength) || prefixLength > maximumLength) {
      return { error: this.validationError(`prefixLength must be between ${block.prefixLength} and ${maximumLength} for this IP block`) };
    }
    return { block };
  }

  allocatedPrefix(block, prefixLength, ordinal = 0) {
    if (!block) return `10.100.${ordinal}.0`;
    if (block.protocolVersion === "IPv6") return block.prefix.replace(/::$/, `:${ordinal.toString(16)}::`);
    const octets = String(block.prefix).split(".").map(Number);
    if (octets.length !== 4 || octets.some((octet) => !Number.isInteger(octet))) return block.prefix;
    const base = ((((octets[0] * 256) + octets[1]) * 256 + octets[2]) * 256 + octets[3]) >>> 0;
    const hostBits = 32 - prefixLength;
    const span = hostBits === 32 ? 0x100000000 : 2 ** hostBits;
    const address = (base + (ordinal * span)) >>> 0;
    return `${(address >>> 24) & 255}.${(address >>> 16) & 255}.${(address >>> 8) & 255}.${address & 255}`;
  }

  addressSpaceCountForBlock(blockId) {
    return this.state.subnets.filter((candidate) => candidate.ipv4BlockId === blockId).length
      + this.state.vpcPrefixes.filter((candidate) => candidate.ipBlockId === blockId).length;
  }

  expectedMachineCollection(method, body) {
    if (method === "GET") {
      if (!this.isProviderReader() && !this.isTenantAdmin()) return this.forbidden();
      return { body: this.visibleCollection("expectedMachines") };
    }
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isProviderAdmin() && !this.isTenantAdmin()) return this.forbidden();
    if (!body?.siteId || !body?.bmcMacAddress || !body?.chassisSerialNumber) {
      return this.validationError("Expected Machine requires siteId, bmcMacAddress, and chassisSerialNumber");
    }
    const site = this.state.sites.find((candidate) => candidate.id === body.siteId);
    if (!site || site.status !== "Registered") {
      return this.validationError("Expected Machine site must be Registered");
    }
    if (!this.isProviderAdmin() && !this.tenantTargetedInstanceCreationAt(body.siteId)) {
      return this.forbidden();
    }
    if (!/^([0-9A-Fa-f]{2}[:-]){5}([0-9A-Fa-f]{2})$/.test(body.bmcMacAddress)) {
      return this.validationError("bmcMacAddress must be a valid MAC address");
    }
    if (this.state.expectedMachines.some((candidate) => candidate.siteId === body.siteId
      && (candidate.bmcMacAddress.toLowerCase() === body.bmcMacAddress.toLowerCase()
        || candidate.chassisSerialNumber === body.chassisSerialNumber))) {
      return this.conflict("An Expected Machine with this BMC MAC address or chassis serial number already exists at the site");
    }

    const ordinal = this.nextId++;
    const machineId = `machine-e2e-${ordinal}`;
    const request = clone(body);
    delete request.defaultBmcUsername;
    delete request.defaultBmcPassword;
    const expectedMachine = {
      id: `expected-machine-e2e-${ordinal}`,
      ...request,
      machineId: null,
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    const machine = {
      id: machineId,
      controllerMachineId: machineId,
      siteId: body.siteId,
      ...(body.rackId ? { rackId: body.rackId } : {}),
      isAssigned: false,
      isUsableByTenant: true,
      status: "Ready",
      serialNumber: body.chassisSerialNumber,
      ...(body.bmcIpAddress ? { bmcIp: body.bmcIpAddress } : {}),
      machineCapabilities: [
        { type: "CPU", name: "Onboarded CPU", frequency: "3.0GHz", count: 2 },
        { type: "InfiniBand", name: "MT2910 Family [ConnectX-7]", vendor: "NVIDIA", count: 2 },
        { type: "GPU", name: "H100", vendor: "NVIDIA", deviceType: "NVLink", count: 4 }
      ],
      health: { status: "Healthy", observedAt: FIXED_TIME },
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.state.expectedMachines.push(expectedMachine);
    this.pendingExpectedMachineDiscoveries.set(expectedMachine.id, machine);
    return { status: 201, body: clone(expectedMachine) };
  }

  expectedMachineResource(method, id) {
    if (method !== "GET") return this.methodNotAllowed();
    if (!this.isProviderReader() && !this.isTenantAdmin()) return this.forbidden();
    const expectedMachine = this.state.expectedMachines.find((candidate) => candidate.id === id);
    if (!expectedMachine) return this.notFound();
    if (!this.isProviderReader() && !this.tenantTargetedInstanceCreationAt(expectedMachine.siteId)) {
      return this.forbidden();
    }
    const discoveredMachine = this.pendingExpectedMachineDiscoveries.get(id);
    if (discoveredMachine) {
      expectedMachine.machineId = discoveredMachine.id;
      expectedMachine.updated = FIXED_TIME;
      this.state.machines.push(discoveredMachine);
      this.pendingExpectedMachineDiscoveries.delete(id);
    }
    return { body: clone(expectedMachine) };
  }

  ipBlockCollection(method, body) {
    if (method === "GET") return { body: this.visibleCollection("ipBlocks") };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isProviderAdmin()) return this.forbidden();
    if (!this.validName(body?.name) || !body?.siteId || !body?.routingType
      || !body?.prefix || !body?.protocolVersion || !Number.isInteger(body?.prefixLength)) {
      return this.validationError("IP block requires name, siteId, routingType, prefix, prefixLength, and protocolVersion");
    }
    const site = this.state.sites.find((candidate) => candidate.id === body.siteId);
    if (!site || site.status !== "Registered") return this.validationError("IP block site must be Registered");
    if (!["Public", "DatacenterOnly"].includes(body.routingType)) {
      return this.validationError("routingType must be Public or DatacenterOnly");
    }
    if (!["IPv4", "IPv6"].includes(body.protocolVersion)) {
      return this.validationError("protocolVersion must be IPv4 or IPv6");
    }
    const maximumPrefixLength = body.protocolVersion === "IPv6" ? 128 : 32;
    if (body.prefixLength < 1 || body.prefixLength > maximumPrefixLength) {
      return this.validationError(`prefixLength must be between 1 and ${maximumPrefixLength}`);
    }
    const ipBlock = {
      id: `ip-block-e2e-${this.nextId++}`,
      name: body.name.trim(),
      description: body.description || "",
      siteId: body.siteId,
      infrastructureProviderId: this.state.provider.id,
      tenantId: null,
      routingType: body.routingType,
      prefix: body.prefix,
      prefixLength: body.prefixLength,
      protocolVersion: body.protocolVersion,
      status: "Ready",
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.state.ipBlocks.push(ipBlock);
    return { status: 201, body: clone(ipBlock) };
  }

  ipBlockResource(method, id) {
    if (method !== "GET") return this.methodNotAllowed();
    const ipBlock = this.state.ipBlocks.find((candidate) => candidate.id === id);
    if (!ipBlock) return this.notFound();
    const visible = this.visibleCollection("ipBlocks").some((candidate) => candidate.id === id);
    return visible ? { body: clone(ipBlock) } : this.forbidden();
  }

  operatingSystemCollection(method, body) {
    if (method === "GET") return { body: this.visibleCollection("operatingSystems") };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isTenantAdmin() && !this.isProviderAdmin()) return this.forbidden();
    if (!this.validName(body?.name)) return this.validationError("Operating System requires a name");
    const variants = [body?.ipxeScript, body?.imageUrl, body?.ipxeTemplateId].filter(Boolean);
    if (variants.length > 1) {
      return this.validationError("Operating System accepts only one of ipxeScript, imageUrl, or ipxeTemplateId");
    }
    if (this.isProviderAdmin() && !this.isTenantAdmin() && !body?.ipxeTemplateId) {
      return this.forbidden();
    }
    const request = clone(body || {});
    delete request.imageAuthToken;
    if (Array.isArray(request.ipxeTemplateArtifacts)) {
      request.ipxeTemplateArtifacts = request.ipxeTemplateArtifacts.map((artifact) => {
        const responseArtifact = clone(artifact);
        delete responseArtifact.authToken;
        return responseArtifact;
      });
    }
    const type = body?.imageUrl ? "Image" : body?.ipxeTemplateId ? "TemplatedIpxe" : "iPXE";
    const operatingSystem = {
      id: `os-e2e-${this.nextId++}`,
      ...request,
      infrastructureProviderId: type === "TemplatedIpxe" && this.isProviderAdmin()
        ? this.state.provider.id : null,
      tenantId: type === "TemplatedIpxe" && this.isProviderAdmin()
        ? null : this.currentTenantId(),
      type,
      isCloudInit: Boolean(body?.userData),
      phoneHomeEnabled: body?.phoneHomeEnabled === true,
      allowOverride: body?.allowOverride === true,
      isActive: true,
      siteAssociations: (body?.siteIds || []).map((siteId) => ({ siteId })),
      status: "Ready",
      statusHistory: [{ status: "Ready", message: "Operating System is ready", created: FIXED_TIME, updated: FIXED_TIME }],
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    delete operatingSystem.siteIds;
    this.state.operatingSystems.push(operatingSystem);
    return { status: 201, body: clone(operatingSystem) };
  }

  operatingSystemResource(method, id) {
    if (method !== "GET") return this.methodNotAllowed();
    const operatingSystem = this.state.operatingSystems.find((candidate) => candidate.id === id);
    if (!operatingSystem) return this.notFound();
    const visible = this.visibleCollection("operatingSystems").some((candidate) => candidate.id === id);
    return visible ? { body: clone(operatingSystem) } : this.forbidden();
  }

  ipv4Gateway(prefix) {
    const octets = String(prefix).split("/")[0].split(".").map(Number);
    if (octets.length !== 4 || octets.some((octet) => !Number.isInteger(octet))) return null;
    const address = (((((octets[0] * 256) + octets[1]) * 256 + octets[2]) * 256 + octets[3]) + 1) >>> 0;
    return `${(address >>> 24) & 255}.${(address >>> 16) & 255}.${(address >>> 8) & 255}.${address & 255}`;
  }

  validateNVLinkPartition(partitionId, siteId) {
    if (partitionId === undefined || partitionId === null || partitionId === "") return null;
    const partition = this.state.nvLinkLogicalPartitions.find((candidate) => candidate.id === partitionId
      && candidate.tenantId === this.currentTenantId());
    if (!partition || partition.siteId !== siteId || partition.status !== "Ready") {
      return this.validationError("NVLink logical partition must be Ready and at the VPC site");
    }
    return null;
  }

  validateNetworkSecurityGroup(groupId, siteId) {
    if (groupId === undefined || groupId === null || groupId === "") return null;
    const group = this.state.networkSecurityGroups.find((candidate) => candidate.id === groupId
      && candidate.tenantId === this.currentTenantId());
    if (!group || group.siteId !== siteId || group.status !== "Ready") {
      return this.validationError("Network security group must be Ready, tenant-accessible, and at the VPC site");
    }
    return null;
  }

  nvLinkLogicalPartitionResponse(partition, query = {}) {
    const interfaces = this.state.instances.flatMap((instance) => (instance.nvLinkInterfaces || [])
      .filter((networkInterface) => networkInterface.nvLinkLogicalPartitionId === partition.id)
      .map((networkInterface) => ({ ...networkInterface, instanceId: instance.id })));
    return {
      ...clone(partition),
      ...(query.includeInterfaces === "true" ? { nvLinkInterfaces: interfaces.map((networkInterface) => ({
        id: networkInterface.id,
        instanceId: networkInterface.instanceId,
        nvLinkLogicalPartitionId: networkInterface.nvLinkLogicalPartitionId,
        deviceInstance: networkInterface.deviceInstance,
        status: networkInterface.status
      })) } : {}),
      ...(query.includeVpcs === "true" ? { vpcs: this.state.vpcs
        .filter((vpc) => vpc.nvLinkLogicalPartitionId === partition.id)
        .map((vpc) => ({ id: vpc.id, name: vpc.name, siteId: vpc.siteId, status: vpc.status })) } : {}),
      ...(query.includeStats === "true" ? { nvLinkLogicalPartitionStats: {
        totalGpus: interfaces.length,
        totalDistinctInstances: new Set(interfaces.map((networkInterface) => networkInterface.instanceId)).size
      } } : {})
    };
  }

  vpcCollection(method, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    if (method === "GET") return { body: clone(this.tenantVpcs()) };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.validName(body?.name) || !body?.siteId) {
      return this.validationError("VPC requires name and siteId");
    }
    const site = this.tenantSite(body.siteId);
    if (!site) return this.validationError("Site must be online and tenant-associated");
    if (!this.validLabels(body.labels)) return this.validationError("labels must be a JSON object");
    const virtualizationType = body.networkVirtualizationType
      || (site.capabilities?.nativeNetworking === true ? "FNN" : "ETHERNET_VIRTUALIZER");
    if (!["FLAT", "ETHERNET_VIRTUALIZER", "FNN"].includes(virtualizationType)) {
      return this.validationError("networkVirtualizationType must be FLAT, ETHERNET_VIRTUALIZER, or FNN");
    }
    if (virtualizationType === "FNN" && site.capabilities?.nativeNetworking !== true) {
      return this.validationError("FNN requires a site that supports native networking");
    }
    if ((body.routingProfile || body.routingProfileOverrides) && virtualizationType !== "FNN") {
      return this.validationError("routingProfile and routingProfileOverrides are supported only by FNN VPCs");
    }
    if (body.routingProfile && !["internal", "external", "privileged-internal"].includes(body.routingProfile)) {
      return this.validationError("routingProfile is not permitted for this tenant and site");
    }
    if (body.routingProfileOverrides !== undefined && !this.validLabels(body.routingProfileOverrides)) {
      return this.validationError("routingProfileOverrides must be a JSON object");
    }
    const requestedVni = body.requestedVni ?? body.vni;
    if (body.requestedVni !== undefined && body.vni !== undefined && body.requestedVni !== body.vni) {
      return this.validationError("vni and requestedVni cannot conflict");
    }
    if (requestedVni !== undefined
      && (!Number.isInteger(requestedVni) || requestedVni < 0 || requestedVni > 65535)) {
      return this.validationError("vni must be an integer between 0 and 65535");
    }
    if (this.tenantVpcs().some((candidate) => candidate.siteId === body.siteId
      && candidate.name.toLowerCase() === body.name.trim().toLowerCase())) {
      return this.conflict("A VPC with this name already exists at the site");
    }
    const partitionError = this.validateNVLinkPartition(body.nvLinkLogicalPartitionId, body.siteId);
    if (partitionError) return partitionError;
    const networkSecurityGroupError = this.validateNetworkSecurityGroup(body.networkSecurityGroupId, body.siteId);
    if (networkSecurityGroupError) return networkSecurityGroupError;
    const id = `vpc-e2e-${this.nextId++}`;
    const vpc = {
      id,
      name: body.name.trim(),
      tenantId: this.currentTenantId(),
      siteId: body.siteId,
      org: this.state.currentTenant.org,
      description: body.description || "",
      labels: clone(body.labels || {}),
      networkVirtualizationType: virtualizationType,
      ...(body.routingProfile ? { routingProfile: body.routingProfile } : {}),
      ...(body.routingProfileOverrides ? { routingProfileOverrides: routingProfileOverridesResponse(body.routingProfileOverrides) } : {}),
      ...(requestedVni !== undefined ? { requestedVni, vni: requestedVni } : {}),
      ...(body.networkSecurityGroupId ? { networkSecurityGroupId: body.networkSecurityGroupId } : {}),
      ...(body.nvLinkLogicalPartitionId ? { nvLinkLogicalPartitionId: body.nvLinkLogicalPartitionId } : {}),
      controllerVpcId: `controller-${id}`,
      status: "Pending",
      statusHistory: [],
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.beginReconciliation("vpc", vpc);
    this.state.vpcs.push(vpc);
    return { status: 201, body: clone(vpc) };
  }

  vpcResource(method, suffix, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    const [id, nested] = suffix.split("/");
    const deleting = method === "GET" && !nested ? this.deletingResource("vpc", id, this.state.vpcs) : null;
    if (deleting) return deleting;
    const index = this.state.vpcs.findIndex((candidate) => candidate.id === id
      && candidate.tenantId === this.currentTenantId());
    if (index < 0) return this.notFound();
    const vpc = this.state.vpcs[index];
    if (nested) {
      if (nested !== "virtualization") return this.notFound();
      if (method !== "PATCH") return this.methodNotAllowed();
      if (!this.tenantSite(vpc.siteId)) return this.validationError("Site must be Registered, online, and tenant-associated");
      const virtualizationType = body?.networkVirtualizationType;
      if (!["FLAT", "ETHERNET_VIRTUALIZER", "FNN"].includes(virtualizationType)) {
        return this.validationError("networkVirtualizationType must be FLAT, ETHERNET_VIRTUALIZER, or FNN");
      }
      if (virtualizationType === "FNN" && this.state.subnets.some((subnet) => subnet.vpcId === id)) {
        return this.conflict("Delete classic subnets before converting this VPC to FNN");
      }
      if (virtualizationType !== "FNN" && this.state.vpcPrefixes.some((prefix) => prefix.vpcId === id)) {
        return this.conflict("Delete FNN prefixes before changing this VPC virtualization type");
      }
      if (virtualizationType === "ETHERNET_VIRTUALIZER" && this.state.instances.some((instance) =>
        (instance.interfaces || []).some((networkInterface) => networkInterface.vpcId === id))) {
        return this.conflict("Detach VPC-backed instance interfaces before enabling Ethernet virtualization");
      }
      vpc.networkVirtualizationType = virtualizationType;
      this.beginReconciliation("vpc", vpc, `VPC virtualization conversion to ${virtualizationType} was accepted`);
      return { body: clone(vpc) };
    }
    if (method === "GET") return { body: this.advanceTransition("vpc", vpc) };
    if (method === "PATCH") {
      if (body?.name !== undefined && !this.validName(body.name)) return this.validationError("VPC name cannot be empty");
      if (!this.validLabels(body?.labels)) return this.validationError("labels must be a JSON object");
      if (body?.routingProfileOverrides !== undefined && !this.validLabels(body.routingProfileOverrides)) {
        return this.validationError("routingProfileOverrides must be a JSON object");
      }
      if (body?.routingProfileOverrides !== undefined && vpc.networkVirtualizationType !== "FNN") {
        return this.validationError("routingProfileOverrides are supported only by FNN VPCs");
      }
      if (body?.name && this.tenantVpcs().some((candidate) => candidate.id !== id
        && candidate.siteId === vpc.siteId && candidate.name.toLowerCase() === body.name.trim().toLowerCase())) {
        return this.conflict("A VPC with this name already exists at the site");
      }
      if (Object.prototype.hasOwnProperty.call(body || {}, "nvLinkLogicalPartitionId")
        && this.state.sites.find((site) => site.id === vpc.siteId)?.capabilities?.nvLinkPartition !== true) {
        return this.validationError("Site does not support NVLink logical partitions");
      }
      const partitionError = this.validateNVLinkPartition(body?.nvLinkLogicalPartitionId, vpc.siteId);
      if (partitionError) return partitionError;
      const networkSecurityGroupError = this.validateNetworkSecurityGroup(body?.networkSecurityGroupId, vpc.siteId);
      if (networkSecurityGroupError) return networkSecurityGroupError;
      for (const key of ["name", "description", "labels", "networkSecurityGroupId", "nvLinkLogicalPartitionId", "routingProfileOverrides"]) {
        if (Object.prototype.hasOwnProperty.call(body || {}, key)) {
          if (key === "routingProfileOverrides") vpc[key] = routingProfileOverridesResponse(body[key]);
          else {
            vpc[key] = ["networkSecurityGroupId", "nvLinkLogicalPartitionId"].includes(key) && body[key] === ""
              ? null : clone(body[key]);
          }
        }
      }
      if (vpc.name) vpc.name = vpc.name.trim();
      this.beginReconciliation("vpc", vpc, "VPC configuration update was accepted");
      return { body: clone(vpc) };
    }
    if (method === "DELETE") {
      if (!this.tenantSite(vpc.siteId)) return this.validationError("Site must be Registered, online, and tenant-associated");
      if (this.state.subnets.some((subnet) => subnet.vpcId === id)
        || this.state.vpcPrefixes.some((prefix) => prefix.vpcId === id)) {
        return this.conflict("Delete the VPC address spaces before deleting the VPC");
      }
      if (this.state.instances.some((instance) => instance.vpcId === id || (instance.secondaryVpcIds || []).includes(id))) {
        return this.conflict("Detach all Instances before deleting the VPC");
      }
      this.beginDeletion("vpc", vpc);
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  subnetCollection(method, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    if (method === "GET") return { body: clone(this.tenantAddressSpaces("subnets")) };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.validName(body?.name) || !body?.vpcId || !Number.isInteger(body?.prefixLength)) {
      return this.validationError("Subnet requires name, vpcId, and an integer prefixLength");
    }
    const vpc = this.tenantVpcs().find((candidate) => candidate.id === body.vpcId);
    if (!vpc || vpc.status !== "Ready") return this.validationError("Subnet VPC must be Ready and tenant-accessible");
    if (!this.tenantSite(vpc.siteId)) return this.validationError("Site must be Registered, online, and tenant-associated");
    if (vpc.networkVirtualizationType && vpc.networkVirtualizationType !== "ETHERNET_VIRTUALIZER") {
      return this.validationError("Subnets can be created only in Ethernet virtualizer VPCs; FNN VPCs use VPC Prefixes");
    }
    if (!body.ipv4BlockId) {
      return this.validationError("Error validating Subnet create request data", {
        ipv4BlockId: "REST Subnet creation requires ipv4BlockId"
      });
    }
    if (body.ipv6BlockId !== undefined && body.ipv6BlockId !== null) {
      return this.validationError("Error validating Subnet create request data", {
        ipv6BlockId: "ipv6BlockId is not supported for Subnets in Ethernet virtualizer VPCs; FNN VPCs use VPC Prefixes"
      });
    }
    if (body.prefixLength < 8 || body.prefixLength > 30) {
      return this.validationError("Error validating Subnet create request data", {
        prefixLength: body.prefixLength < 8 ? "prefixLength must be at least 8" : "prefixLength must be at most 30"
      });
    }
    const ipv4Result = this.validateIpBlock(body.ipv4BlockId, vpc.siteId, "IPv4", body.prefixLength);
    if (ipv4Result.error) return ipv4Result.error;
    if (this.tenantAddressSpaces("subnets").some((candidate) => candidate.vpcId === vpc.id
      && candidate.name.toLowerCase() === body.name.trim().toLowerCase())) {
      return this.conflict("A subnet with this name already exists in the VPC");
    }
    const id = `subnet-e2e-${this.nextId++}`;
    const sameBlockCount = this.addressSpaceCountForBlock(body.ipv4BlockId);
    const ipv4Prefix = this.allocatedPrefix(ipv4Result.block, body.prefixLength, sameBlockCount);
    const subnet = {
      id,
      name: body.name.trim(),
      description: body.description || "",
      vpcId: vpc.id,
      siteId: vpc.siteId,
      prefixLength: body.prefixLength,
      ipv4BlockId: body.ipv4BlockId,
      ipv4Prefix,
      ipv4Gateway: this.ipv4Gateway(ipv4Prefix),
      routingType: ipv4Result.block?.routingType || "DatacenterOnly",
      controllerNetworkSegmentId: `controller-${id}`,
      status: "Pending",
      statusHistory: [],
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.beginReconciliation("subnet", subnet);
    this.state.subnets.push(subnet);
    return { status: 201, body: clone(subnet) };
  }

  subnetResource(method, id, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    const deleting = method === "GET" ? this.deletingResource("subnet", id, this.state.subnets) : null;
    if (deleting) return deleting;
    const visibleIds = new Set(this.tenantAddressSpaces("subnets").map((subnet) => subnet.id));
    const index = this.state.subnets.findIndex((candidate) => candidate.id === id && visibleIds.has(candidate.id));
    if (index < 0) return this.notFound();
    const subnet = this.state.subnets[index];
    if (method === "GET") return { body: this.advanceTransition("subnet", subnet) };
    if (method === "PATCH") {
      if (body?.name !== undefined && !this.validName(body.name)) return this.validationError("Subnet name cannot be empty");
      if (body?.name && this.tenantAddressSpaces("subnets").some((candidate) => candidate.id !== id
        && candidate.vpcId === subnet.vpcId && candidate.name.toLowerCase() === body.name.trim().toLowerCase())) {
        return this.conflict("A subnet with this name already exists in the VPC");
      }
      for (const key of ["name", "description"]) {
        if (Object.prototype.hasOwnProperty.call(body || {}, key)) subnet[key] = body[key];
      }
      if (subnet.name) subnet.name = subnet.name.trim();
      this.beginReconciliation("subnet", subnet, "Subnet configuration update was accepted");
      return { body: clone(subnet) };
    }
    if (method === "DELETE") {
      if (!this.tenantSite(subnet.siteId)) return this.validationError("Site must be Registered, online, and tenant-associated");
      if (this.state.instances.some((instance) =>
        (instance.interfaces || []).some((networkInterface) => networkInterface.subnetId === id))) {
        return this.conflict("Detach all Instance interfaces before deleting the subnet");
      }
      this.beginDeletion("subnet", subnet);
      return { status: 204 };
    }
    return this.methodNotAllowed();
  }

  vpcPrefixCollection(method, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    if (method === "GET") return { body: clone(this.tenantAddressSpaces("vpcPrefixes")) };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.validName(body?.name) || !body?.vpcId || !body?.ipBlockId || !Number.isInteger(body?.prefixLength)) {
      return this.validationError("VPC prefix requires name, vpcId, ipBlockId, and an integer prefixLength");
    }
    const vpc = this.tenantVpcs().find((candidate) => candidate.id === body.vpcId);
    if (!vpc || vpc.status !== "Ready") return this.validationError("VPC prefix VPC must be Ready and tenant-accessible");
    if (!this.tenantSite(vpc.siteId)) return this.validationError("Site must be Registered, online, and tenant-associated");
    if (vpc.networkVirtualizationType !== "FNN") {
      return this.validationError("VPC prefixes can be created only in FNN VPCs");
    }
    const blockResult = this.validateIpBlock(body.ipBlockId, vpc.siteId, null, body.prefixLength);
    if (blockResult.error) return blockResult.error;
    if (this.tenantAddressSpaces("vpcPrefixes").some((candidate) => candidate.vpcId === vpc.id
      && candidate.name.toLowerCase() === body.name.trim().toLowerCase())) {
      return this.conflict("A VPC prefix with this name already exists in the VPC");
    }
    const id = `vpc-prefix-e2e-${this.nextId++}`;
    const sameBlockCount = this.addressSpaceCountForBlock(body.ipBlockId);
    const prefix = {
      id,
      name: body.name.trim(),
      vpcId: vpc.id,
      siteId: vpc.siteId,
      ipBlockId: body.ipBlockId,
      prefixLength: body.prefixLength,
      prefix: `${this.allocatedPrefix(blockResult.block, body.prefixLength, sameBlockCount)}/${body.prefixLength}`,
      usageStats: {
        acquiredIPs: 0,
        acquiredPrefixes: 0,
        availableIPs: blockResult.block.protocolVersion === "IPv4" ? Math.max((2 ** (32 - body.prefixLength)) - 2, 0) : null,
        availablePrefixes: [],
        availableSmallestPrefixes: 0
      },
      status: "Pending",
      statusHistory: [],
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.beginReconciliation("vpcPrefix", prefix);
    this.state.vpcPrefixes.push(prefix);
    return { status: 201, body: clone(prefix) };
  }

  vpcPrefixResource(method, id, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    const deleting = method === "GET" ? this.deletingResource("vpcPrefix", id, this.state.vpcPrefixes) : null;
    if (deleting) return deleting;
    const visibleIds = new Set(this.tenantAddressSpaces("vpcPrefixes").map((prefix) => prefix.id));
    const index = this.state.vpcPrefixes.findIndex((candidate) => candidate.id === id && visibleIds.has(candidate.id));
    if (index < 0) return this.notFound();
    const prefix = this.state.vpcPrefixes[index];
    if (method === "GET") return { body: this.advanceTransition("vpcPrefix", prefix) };
    if (method === "PATCH") {
      if (body?.name !== undefined && !this.validName(body.name)) return this.validationError("VPC prefix name cannot be empty");
      if (body?.name && this.tenantAddressSpaces("vpcPrefixes").some((candidate) => candidate.id !== id
        && candidate.vpcId === prefix.vpcId && candidate.name.toLowerCase() === body.name.trim().toLowerCase())) {
        return this.conflict("A VPC prefix with this name already exists in the VPC");
      }
      if (Object.prototype.hasOwnProperty.call(body || {}, "name")) prefix.name = body.name;
      if (prefix.name) prefix.name = prefix.name.trim();
      this.beginReconciliation("vpcPrefix", prefix, "VPC prefix configuration update was accepted");
      return { body: clone(prefix) };
    }
    if (method === "DELETE") {
      if (!this.tenantSite(prefix.siteId)) return this.validationError("Site must be Registered, online, and tenant-associated");
      if (this.state.instances.some((instance) =>
        (instance.interfaces || []).some((networkInterface) => networkInterface.vpcPrefixId === id))) {
        return this.conflict("Detach all Instance interfaces before deleting the VPC prefix");
      }
      this.beginDeletion("vpcPrefix", prefix);
      return { status: 204 };
    }
    return this.methodNotAllowed();
  }

  infinibandPartitionCollection(method, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    if (method === "GET") {
      return { body: clone(this.state.infinibandPartitions.filter((item) => item.tenantId === this.currentTenantId())) };
    }
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.validName(body?.name) || !body?.siteId) {
      return this.validationError("InfiniBand partition requires name and siteId");
    }
    if (!this.tenantSite(body.siteId)) return this.validationError("Site must be online and tenant-associated");
    if (!this.validLabels(body.labels)) return this.validationError("labels must be a JSON object");
    if (this.state.infinibandPartitions.some((candidate) => candidate.tenantId === this.currentTenantId()
      && candidate.siteId === body.siteId && candidate.name.toLowerCase() === body.name.trim().toLowerCase())) {
      return this.conflict("An InfiniBand partition with this name already exists at the site");
    }
    const sequence = this.nextId++;
    const id = `infiniband-partition-e2e-${sequence}`;
    const partition = {
      id,
      name: body.name.trim(),
      description: body.description || "",
      labels: clone(body.labels || {}),
      tenantId: this.currentTenantId(),
      siteId: body.siteId,
      controllerIBPartitionId: `controller-${id}`,
      partitionKey: `0x${(0x20 + sequence).toString(16)}`,
      partitionName: body.name.trim().toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, ""),
      mtu: 4000,
      rateLimit: 100,
      serviceLevel: 5,
      enableSharp: false,
      status: "Pending",
      statusHistory: [],
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.beginReconciliation("infinibandPartition", partition);
    this.state.infinibandPartitions.push(partition);
    return { status: 201, body: clone(partition) };
  }

  infinibandPartitionResource(method, id, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    const deleting = method === "GET"
      ? this.deletingResource("infinibandPartition", id, this.state.infinibandPartitions) : null;
    if (deleting) return deleting;
    const index = this.state.infinibandPartitions.findIndex((candidate) => candidate.id === id
      && candidate.tenantId === this.currentTenantId());
    if (index < 0) return this.notFound();
    const partition = this.state.infinibandPartitions[index];
    if (method === "GET") return { body: this.advanceTransition("infinibandPartition", partition) };
    if (method === "PATCH") {
      if (body?.name !== undefined && !this.validName(body.name)) return this.validationError("InfiniBand partition name cannot be empty");
      if (!this.validLabels(body?.labels)) return this.validationError("labels must be a JSON object");
      if (body?.name && this.state.infinibandPartitions.some((candidate) => candidate.id !== id
        && candidate.tenantId === this.currentTenantId() && candidate.siteId === partition.siteId
        && candidate.name.toLowerCase() === body.name.trim().toLowerCase())) {
        return this.conflict("An InfiniBand partition with this name already exists at the site");
      }
      for (const key of ["name", "description", "labels"]) {
        if (Object.prototype.hasOwnProperty.call(body || {}, key)) partition[key] = clone(body[key]);
      }
      if (partition.name) partition.name = partition.name.trim();
      this.beginReconciliation("infinibandPartition", partition, "InfiniBand partition update was accepted");
      return { body: clone(partition) };
    }
    if (method === "DELETE") {
      if (this.state.instances.some((instance) =>
        (instance.infinibandInterfaces || []).some((networkInterface) => networkInterface.partitionId === id))) {
        return this.conflict("Detach all Instance InfiniBand interfaces before deleting the partition");
      }
      this.beginDeletion("infinibandPartition", partition);
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  nvLinkLogicalPartitionCollection(method, body, query = {}) {
    if (!this.isTenantAdmin()) return this.forbidden();
    if (method === "GET") {
      return { body: this.state.nvLinkLogicalPartitions
        .filter((item) => item.tenantId === this.currentTenantId())
        .map((partition) => this.nvLinkLogicalPartitionResponse(partition, query)) };
    }
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.validName(body?.name) || !body?.siteId) {
      return this.validationError("NVLink logical partition requires name and siteId");
    }
    if (!this.tenantSite(body.siteId, "nvLinkPartition")) {
      return this.validationError("Site must be online, tenant-associated, and support NVLink partitioning");
    }
    if (this.state.nvLinkLogicalPartitions.some((candidate) => candidate.tenantId === this.currentTenantId()
      && candidate.siteId === body.siteId && candidate.name.toLowerCase() === body.name.trim().toLowerCase())) {
      return this.conflict("An NVLink logical partition with this name already exists at the site");
    }
    const id = `nvlink-logical-partition-e2e-${this.nextId++}`;
    const partition = {
      id,
      name: body.name.trim(),
      description: body.description || "",
      tenantId: this.currentTenantId(),
      siteId: body.siteId,
      status: "Pending",
      statusHistory: [],
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.beginReconciliation("nvLinkLogicalPartition", partition);
    this.state.nvLinkLogicalPartitions.push(partition);
    return { status: 201, body: clone(partition) };
  }

  nvLinkLogicalPartitionResource(method, id, body, query = {}) {
    if (!this.isTenantAdmin()) return this.forbidden();
    const deleting = method === "GET"
      ? this.deletingResource("nvLinkLogicalPartition", id, this.state.nvLinkLogicalPartitions) : null;
    if (deleting) return deleting;
    const index = this.state.nvLinkLogicalPartitions.findIndex((candidate) => candidate.id === id
      && candidate.tenantId === this.currentTenantId());
    if (index < 0) return this.notFound();
    const partition = this.state.nvLinkLogicalPartitions[index];
    if (method === "GET") {
      return { body: this.nvLinkLogicalPartitionResponse(this.advanceTransition("nvLinkLogicalPartition", partition), query) };
    }
    if (method === "PATCH") {
      if (body?.name !== undefined && !this.validName(body.name)) return this.validationError("NVLink logical partition name cannot be empty");
      if (body?.name && this.state.nvLinkLogicalPartitions.some((candidate) => candidate.id !== id
        && candidate.tenantId === this.currentTenantId() && candidate.siteId === partition.siteId
        && candidate.name.toLowerCase() === body.name.trim().toLowerCase())) {
        return this.conflict("An NVLink logical partition with this name already exists at the site");
      }
      for (const key of ["name", "description"]) {
        if (Object.prototype.hasOwnProperty.call(body || {}, key)) partition[key] = body[key];
      }
      if (partition.name) partition.name = partition.name.trim();
      this.beginReconciliation("nvLinkLogicalPartition", partition, "NVLink logical partition update was accepted");
      return { body: clone(partition) };
    }
    if (method === "DELETE") {
      if (this.state.vpcs.some((vpc) => vpc.nvLinkLogicalPartitionId === id)
        || this.state.instances.some((instance) =>
          (instance.nvLinkInterfaces || []).some((networkInterface) => networkInterface.nvLinkLogicalPartitionId === id))) {
        return this.conflict("Detach all VPC and Instance NVLink associations before deleting the partition");
      }
      this.beginDeletion("nvLinkLogicalPartition", partition);
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  tenantAccountCollection(method, body) {
    if (method === "GET") return { body: this.visibleCollection("tenantAccounts") };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isProviderAdmin()) return this.forbidden();
    const account = {
      id: `account-e2e-${this.nextId++}`,
      infrastructureProviderId: "provider-a",
      infrastructureProviderOrg: this.state.provider.org,
      tenantId: null,
      tenantOrg: body?.tenantOrg || "",
      status: "Pending",
      siteCapabilities: [{ siteIds: [], targetedInstanceCreation: false }],
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.state.tenantAccounts.push(account);
    this.resourceTransitions.set(this.transitionKey("tenant", account.id), ["Invited"]);
    return { status: 201, body: account };
  }

  tenantAccountResource(method, id, body) {
    const deleting = method === "GET" ? this.deletingResource("tenant", id, this.state.tenantAccounts) : null;
    if (deleting) return deleting;
    const index = this.state.tenantAccounts.findIndex((account) => account.id === id);
    if (index < 0) return this.notFound();
    const account = this.state.tenantAccounts[index];
    if (!this.isProviderReader() && this.isTenantAdmin() && !this.accountBelongsToCurrentTenant(account)) return this.forbidden();
    if (method === "GET") return { body: this.advanceTransition("tenant", account) };
    if (method === "PATCH") {
      const keys = Object.keys(body || {});
      const tenantAccept = this.isTenantAdmin()
        && this.accountBelongsToCurrentTenant(account)
        && account.status === "Invited"
        && keys.every((key) => key === "tenantContactId");
      const providerUpdate = this.isProviderAdmin() && keys.every((key) => key === "siteCapabilities");
      if (!tenantAccept && !providerUpdate) return this.forbidden();
      if (providerUpdate && body?.siteCapabilities
        && !body.siteCapabilities.some((capability) => Array.isArray(capability?.siteIds) && capability.siteIds.length === 0)) {
        return { status: 400, body: { message: "siteCapabilities requires an account-default entry" } };
      }
      if (providerUpdate && body?.siteCapabilities) {
        const associatedSiteIds = new Set([
          ...(account.siteCapabilities || []).flatMap((capability) => capability.siteIds || []),
          ...this.state.allocations.filter((allocation) => allocation.tenantId === account.tenantId).map((allocation) => allocation.siteId),
          ...this.state.vpcs.filter((vpc) => vpc.tenantId === account.tenantId).map((vpc) => vpc.siteId),
          ...this.state.instances.filter((instance) => instance.tenantId === account.tenantId).map((instance) => instance.siteId)
        ].filter(Boolean));
        const unassociated = body.siteCapabilities.flatMap((capability) => capability.siteIds || [])
          .find((siteId) => !associatedSiteIds.has(siteId));
        if (unassociated) return { status: 400, body: { message: "Site is not associated with the Tenant" } };
      }
      const accepted = tenantAccept;
      let tenantId = account.tenantId;
      if (accepted && !tenantId) {
        tenantId = this.currentTenantId() || `tenant-e2e-${this.nextId++}`;
        this.state.currentTenant.id = tenantId;
      }
      if (accepted) this.resourceTransitions.delete(this.transitionKey("tenant", account.id));
      this.state.tenantAccounts[index] = {
        ...account,
        ...clone(body || {}),
        ...(accepted ? {
          tenantId,
          tenant: {
            id: tenantId,
            org: this.state.currentTenant.org,
            orgDisplayName: this.state.currentTenant.orgDisplayName
          },
          status: "Ready"
        } : {}),
        updated: FIXED_TIME
      };
      return { body: this.state.tenantAccounts[index] };
    }
    if (method === "DELETE") {
      if (!this.isProviderAdmin()) return this.forbidden();
      this.pendingDeletions.set(this.transitionKey("tenant", id), true);
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  allocationCollection(method, body) {
    if (method === "GET") return { body: this.visibleCollection("allocations") };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isProviderAdmin()) return this.forbidden();
    if (!body?.name || !body?.tenantId || !body?.siteId || (body.allocationConstraints !== undefined && !Array.isArray(body.allocationConstraints))) {
      return { status: 400, body: { message: "Allocation requires name, tenantId, siteId, and an optional constraint array" } };
    }
    const invalidConstraint = (body.allocationConstraints || []).some((constraint) => {
      const commonInvalid = constraint?.constraintType !== "Reserved"
        || !Number.isInteger(constraint?.constraintValue)
        || constraint.constraintValue < 0;
      if (commonInvalid) return true;
      if (constraint.resourceType === "InstanceType") {
        return !this.state.instanceTypes.some((instanceType) => instanceType.id === constraint.resourceTypeId
          && instanceType.siteId === body.siteId && instanceType.status === "Ready");
      }
      if (constraint.resourceType === "IPBlock") {
        return !this.state.ipBlocks.some((ipBlock) => ipBlock.id === constraint.resourceTypeId
          && ipBlock.siteId === body.siteId
          && Object.prototype.hasOwnProperty.call(ipBlock, "tenantId")
          && ipBlock.tenantId === null
          && ipBlock.status === "Ready");
      }
      return true;
    });
    if (invalidConstraint) return { status: 400, body: { message: "Allocation constraint resource is not eligible for this site" } };
    const allocationId = `allocation-e2e-${this.nextId++}`;
    const allocation = {
      id: allocationId,
      ...clone(body || {}),
      allocationConstraints: (body?.allocationConstraints || []).map((constraint, index) => ({
        id: `constraint-e2e-${this.nextId++}-${index}`,
        allocationId,
        ...clone(constraint),
        created: FIXED_TIME,
        updated: FIXED_TIME
      })),
      status: "Pending",
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    allocation.allocationConstraints.forEach((constraint, index) => {
      if (constraint.resourceType !== "IPBlock") return;
      const source = this.state.ipBlocks.find((candidate) => candidate.id === constraint.resourceTypeId);
      if (!source) return;
      const derivedResourceId = `ip-block-derived-e2e-${this.nextId++}`;
      constraint.derivedResourceId = derivedResourceId;
      this.state.ipBlocks.push({
        id: derivedResourceId,
        name: `${allocation.name} tenant IP block`,
        description: `Allocated from ${source.name}`,
        siteId: allocation.siteId,
        infrastructureProviderId: source.infrastructureProviderId || this.state.provider.id,
        tenantId: allocation.tenantId,
        routingType: source.routingType,
        prefix: this.allocatedPrefix(source, constraint.constraintValue, index),
        prefixLength: constraint.constraintValue,
        protocolVersion: source.protocolVersion,
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      });
    });
    this.state.allocations.push(allocation);
    this.resourceTransitions.set(this.transitionKey("allocation", allocation.id), ["Registered"]);
    return { status: 201, body: allocation };
  }

  allocationResource(method, suffix, body) {
    const [id, nested, constraintId] = suffix.split("/");
    const deleting = method === "GET" && !nested ? this.deletingResource("allocation", id, this.state.allocations) : null;
    if (deleting) return deleting;
    const index = this.state.allocations.findIndex((allocation) => allocation.id === id);
    if (index < 0) return this.notFound();
    const allocation = this.state.allocations[index];
    if (!this.isProviderReader() && this.isTenantAdmin() && allocation.tenantId !== this.currentTenantId()) return this.forbidden();
    if (nested === "constraint") {
      if (!this.isProviderAdmin() || method !== "PATCH") return this.forbidden();
      const constraint = allocation.allocationConstraints.find((candidate) => candidate.id === constraintId);
      if (!constraint) return this.notFound();
      Object.assign(constraint, clone(body || {}), { updated: FIXED_TIME });
      return { body: constraint };
    }
    if (method === "GET") return { body: this.advanceTransition("allocation", allocation) };
    if (!this.isProviderAdmin()) return this.forbidden();
    if (method === "PATCH") {
      this.state.allocations[index] = { ...allocation, ...clone(body || {}), id, status: "Pending", updated: FIXED_TIME };
      this.resourceTransitions.set(this.transitionKey("allocation", id), ["Registered"]);
      return { body: this.state.allocations[index] };
    }
    if (method === "DELETE") {
      this.state.allocations[index].status = "Deleting";
      this.pendingDeletions.set(this.transitionKey("allocation", id), true);
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  instanceTypeCollection(method, body) {
    if (method === "GET") return { body: this.state.instanceTypes };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isProviderAdmin()) return this.forbidden();
    const capabilityError = validateCapabilityDeviceTypes(body?.machineCapabilities);
    if (capabilityError) return capabilityError;
    const instanceType = {
      id: `instance-type-e2e-${this.nextId++}`,
      ...clone(body || {}),
      machineCapabilities: enrichedMachineCapabilities(body?.machineCapabilities),
      status: "Pending",
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.state.instanceTypes.push(instanceType);
    this.resourceTransitions.set(this.transitionKey("instanceType", instanceType.id), ["Registering", "Ready"]);
    return { status: 201, body: instanceType };
  }

  instanceTypeResource(method, suffix, body) {
    const [id, nested, machineId] = suffix.split("/");
    if (nested === "machine" && !this.isProviderAdmin()) return this.forbidden();
    const deleting = method === "GET" && !nested ? this.deletingResource("instanceType", id, this.state.instanceTypes) : null;
    if (deleting) return deleting;
    const index = this.state.instanceTypes.findIndex((instanceType) => instanceType.id === id);
    if (index < 0) return this.notFound();
    if (nested === "machine") {
      if (method === "GET") {
        const associations = this.state.machineAssociations.filter((association) => association.instanceTypeId === id);
        const pendingMachineIds = [...this.pendingAssociationDeletions]
          .filter((key) => key.startsWith(`${id}\u0000`))
          .map((key) => key.slice(id.length + 1));
        pendingMachineIds.forEach((pendingMachineId) => {
          const associationIndex = this.state.machineAssociations.findIndex((association) => association.instanceTypeId === id && association.machineId === pendingMachineId);
          if (associationIndex >= 0) this.state.machineAssociations.splice(associationIndex, 1);
          this.pendingAssociationDeletions.delete(`${id}\u0000${pendingMachineId}`);
        });
        return { body: associations };
      }
      if (method === "POST") {
        const machineIds = body?.machineIds || [];
        if (!Array.isArray(machineIds) || !machineIds.length || new Set(machineIds).size !== machineIds.length) {
          return { status: 400, body: { message: "machineIds must contain one or more unique Machine IDs" } };
        }
        const invalidMachine = machineIds.some((machineId) => {
          const machine = this.state.machines.find((candidate) => candidate.id === machineId);
          return !machine || machine.siteId !== this.state.instanceTypes[index].siteId
            || !["Ready", "Reset"].includes(machine.status) || machine.instanceTypeId;
        });
        if (invalidMachine) {
          return { status: 400, body: { message: "Machine must be Ready or Reset, unassociated, and at the Instance Type site" } };
        }
        const requiredCapabilities = this.state.instanceTypes[index].machineCapabilities || [];
        const incompatibleMachine = machineIds.some((machineId) => {
          const machine = this.state.machines.find((candidate) => candidate.id === machineId);
          return requiredCapabilities.some((required) => !(machine?.machineCapabilities || []).some((available) => {
            const identityFields = ["type", "name", "frequency", "capacity", "vendor", "deviceType"];
            const identityMatches = identityFields.every((field) => required[field] === undefined || required[field] === available[field]);
            const countMatches = required.count === undefined || Number(available.count) >= Number(required.count);
            return identityMatches && countMatches;
          }));
        });
        if (incompatibleMachine) return { status: 400, body: { message: "Machine does not satisfy the Instance Type capabilities" } };
        const associations = machineIds.map((machineId) => {
          const association = {
            instanceTypeId: id,
            machineId,
            created: FIXED_TIME,
            updated: FIXED_TIME
          };
          this.state.machineAssociations.push(association);
          const machine = this.state.machines.find((candidate) => candidate.id === machineId);
          if (machine) machine.instanceTypeId = id;
          return association;
        });
        return { status: 201, body: associations };
      }
      if (method === "DELETE") {
        const associationIndex = this.state.machineAssociations.findIndex((association) => association.instanceTypeId === id
          && association.machineId === machineId);
        if (associationIndex < 0) return this.notFound();
        const association = this.state.machineAssociations[associationIndex];
        const machine = this.state.machines.find((candidate) => candidate.id === association.machineId);
        if (machine?.instanceTypeId === id) delete machine.instanceTypeId;
        this.pendingAssociationDeletions.add(`${id}\u0000${machineId}`);
        return { status: 202, body: { message: "Deletion request was accepted" } };
      }
      return this.methodNotAllowed();
    }
    if (method === "GET") return { body: this.advanceTransition("instanceType", this.state.instanceTypes[index]) };
    if (!this.isProviderAdmin()) return this.forbidden();
    if (method === "PATCH") {
      const capabilityError = validateCapabilityDeviceTypes(body?.machineCapabilities);
      if (capabilityError) return capabilityError;
      this.state.instanceTypes[index] = { ...this.state.instanceTypes[index], ...clone(body || {}), id, status: "Pending", updated: FIXED_TIME };
      this.resourceTransitions.set(this.transitionKey("instanceType", id), [...this.instanceTypeUpdateTransitions]);
      return { body: this.state.instanceTypes[index] };
    }
    if (method === "DELETE") {
      this.state.instanceTypes[index].status = "Deleting";
      this.pendingDeletions.set(this.transitionKey("instanceType", id), true);
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  batchInstanceCollection(method, body) {
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isTenantAdmin()) return this.forbidden();
    if (!this.canMutateTenant(body?.tenantId)) return this.forbidden();
    const validationError = this.validateInstancePayload(body, { batch: true });
    if (validationError) return validationError;
    const instances = [];
    for (let index = 1; index <= Number(body?.count || 0); index += 1) {
      instances.push(this.createInstance({
        ...body,
        name: `${body.namePrefix}-${String(index).padStart(2, "0")}`
      }));
    }
    return { status: 201, body: instances };
  }

  instanceCollection(method, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    if (method === "GET") return { body: this.visibleCollection("instances") };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.canMutateTenant(body?.tenantId)) return this.forbidden();
    const validationError = this.validateInstancePayload(body);
    if (validationError) return validationError;
    return { status: 201, body: this.createInstance(body) };
  }

  createInstance(body) {
    const vpc = this.state.vpcs.find((candidate) => candidate.id === body?.vpcId);
    const instanceId = `instance-e2e-${this.nextId++}`;
    const nvLinkInterfaces = Object.prototype.hasOwnProperty.call(body || {}, "nvLinkInterfaces")
      ? (body.nvLinkInterfaces || [])
      : vpc?.nvLinkLogicalPartitionId
        ? [{ nvLinkLogicalPartitionId: vpc.nvLinkLogicalPartitionId, deviceInstance: 0 }]
        : [];
    const instance = {
      id: instanceId,
      ...clone(body || {}),
      siteId: body?.siteId || vpc?.siteId || "site-a",
      status: "Pending",
      interfaces: (body?.interfaces || []).map((networkInterface, index) => interfaceResponse(networkInterface, instanceId, index)),
      infinibandInterfaces: (body?.infinibandInterfaces || []).map((networkInterface, index) => infinibandResponse(networkInterface, instanceId, index)),
      nvLinkInterfaces: nvLinkInterfaces.map((networkInterface, index) => nvLinkResponse(networkInterface, instanceId, index)),
      dpuExtensionServiceDeployments: (body?.dpuExtensionServiceDeployments || []).map((deployment, index) => dpuServiceResponse(deployment, instanceId, index)),
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.state.instances.push(instance);
    this.state.statusHistory[instance.id] = [
      { status: "Pending", message: "Request accepted", created: FIXED_TIME, updated: FIXED_TIME }
    ];
    this.state.statusSequences[instance.id] = ["Provisioning", "Ready"];
    return instance;
  }

  instanceResource(method, suffix, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    const [id, nested] = suffix.split("/");
    const index = this.state.instances.findIndex((instance) => instance.id === id);
    if (index < 0) return this.notFound();
    const instance = this.state.instances[index];
    if (instance.tenantId !== this.currentTenantId()) return this.forbidden();
    if (["infiniband-interface", "nvlink-interface"].includes(nested)) {
      if (method !== "GET") return this.methodNotAllowed();
      return {
        body: clone(nested === "infiniband-interface"
          ? (instance.infinibandInterfaces || [])
          : (instance.nvLinkInterfaces || []))
      };
    }
    if (nested === "status-history") {
      if (method !== "GET") return this.methodNotAllowed();
      const failuresRemaining = Number(this.statusHistoryFailures.get(id) || 0);
      if (failuresRemaining > 0) {
        this.statusHistoryFailures.set(id, failuresRemaining - 1);
        const status = Number(this.statusHistoryFailureStatuses.get(id) || 503);
        return { status, body: { message: status === 404 ? "Status history was not found" : "Status history is temporarily unavailable" } };
      }
      return { body: this.state.statusHistory[id] || [] };
    }
    if (method === "GET") {
      const sequence = this.state.statusSequences[id];
      const deletionHeld = sequence?.[0] === "__deleted__" && this.heldInstanceDeletions.has(id);
      const nextStatus = deletionHeld ? undefined : sequence?.shift();
      if (nextStatus === "__deleted__") {
        this.state.instances.splice(index, 1);
        delete this.state.statusSequences[id];
        return this.notFound();
      }
      if (nextStatus === "__stale__") {
        this.instanceDetailResponses.push({ id, status: instance.status, updated: instance.updated, transition: "stale" });
        return { body: instance };
      }
      if (nextStatus) {
        instance.status = nextStatus;
        instance.updated = nextStatus === "Rebooting" ? REBOOTING_TIME
          : this.state.statusHistory[id]?.some((entry) => entry.status === "Rebooting") ? REBOOT_TERMINAL_TIME
            : FIXED_TIME;
        this.state.statusHistory[id] ||= [];
        this.state.statusHistory[id].push({ status: nextStatus, message: `Instance entered ${nextStatus}`, created: FIXED_TIME, updated: FIXED_TIME });
        if (nextStatus === "Ready" && instance.phoneHomeEnabled === true
          && !this.state.statusHistory[id].some((entry) => entry.status === "BootCompleted")) {
          this.state.statusHistory[id].push({
            status: "BootCompleted",
            message: "The Instance successfully completed boot",
            created: FIXED_TIME,
            updated: FIXED_TIME
          });
        }
      }
      this.instanceDetailResponses.push({ id, status: instance.status, updated: instance.updated, transition: nextStatus || "unchanged" });
      return { body: instance };
    }
    if (!this.canMutateTenant(instance.tenantId)) return this.forbidden();
    if (method === "PATCH") {
      const validationError = this.validateInstancePayload(body, { update: true, instance });
      if (validationError) return validationError;
      const update = clone(body || {});
      if (body?.interfaces) update.interfaces = body.interfaces.map((networkInterface, childIndex) => interfaceResponse(networkInterface, id, childIndex));
      if (Array.isArray(body?.infinibandInterfaces)) {
        if (!requestKeysFitExisting(body.infinibandInterfaces, instance.infinibandInterfaces || [], infiniBandRequestKey)) {
          update.infinibandInterfaces = body.infinibandInterfaces.map((networkInterface, childIndex) => infinibandResponse(networkInterface, id, childIndex));
        } else delete update.infinibandInterfaces;
      }
      if (Array.isArray(body?.nvLinkInterfaces)) {
        if (!requestKeysFitExisting(body.nvLinkInterfaces, instance.nvLinkInterfaces || [], nvLinkRequestKey)) {
          update.nvLinkInterfaces = body.nvLinkInterfaces.map((networkInterface, childIndex) => nvLinkResponse(networkInterface, id, childIndex));
        } else delete update.nvLinkInterfaces;
      }
      if (body?.dpuExtensionServiceDeployments) update.dpuExtensionServiceDeployments = body.dpuExtensionServiceDeployments.map((deployment, childIndex) => dpuServiceResponse(deployment, id, childIndex));
      const statusBeforeUpdate = instance.status;
      Object.assign(instance, update, { updated: FIXED_TIME });
      if (body?.reboot === true || body?.triggerReboot === true || /reboot/i.test(String(body?.action || body?.operation || body?.status || ""))) {
        instance.status = statusBeforeUpdate;
        instance.updated = REBOOT_ACCEPTED_TIME;
        this.state.statusSequences[id] = ["__stale__", "Rebooting", this.rebootTerminalStatus];
      }
      return { body: instance };
    }
    if (method === "DELETE") {
      this.state.statusHistory[id] ||= [];
      this.state.statusHistory[id].push({ status: instance.status, message: "Deletion accepted; termination has not started yet", created: FIXED_TIME, updated: FIXED_TIME });
      this.state.statusSequences[id] = this.deletionErrors.has(this.transitionKey("instance", id))
        ? ["__stale__", "Terminating", "Error"]
        : ["__stale__", "Terminating", "__deleted__"];
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  visibleCollection(name) {
    const collection = this.state[name] || [];
    const dualRoleUnion = this.authorizationRoles?.includes("PROVIDER_ADMIN")
      && this.authorizationRoles?.includes("TENANT_ADMIN");
    if (name === "operatingSystems") {
      const providerOwned = (item) => item.infrastructureProviderId === this.state.provider.id;
      const tenantOwned = (item) => item.tenantId === this.currentTenantId();
      if (dualRoleUnion) return clone(collection.filter((item) => providerOwned(item) || tenantOwned(item)));
      if (this.isProviderReader()) return clone(collection.filter(providerOwned));
      return clone(collection.filter((item) => !item.tenantId || tenantOwned(item)));
    }
    if (dualRoleUnion || this.isProviderReader() || name === "sites" || name === "instanceTypes") {
      return clone(collection);
    }
    if (name === "tenantAccounts") return clone(collection.filter((item) => this.accountBelongsToCurrentTenant(item)));
    if (["allocations", "networkSecurityGroups", "instances", "vpcs"].includes(name)) {
      return clone(collection.filter((item) => item.tenantId === this.currentTenantId()));
    }
    if (name === "ipBlocks") return clone(collection.filter((item) => item.tenantId === this.currentTenantId()));
    if (name === "expectedMachines") {
      return clone(collection.filter((item) => this.tenantTargetedInstanceCreationAt(item.siteId)));
    }
    if (name === "subnets") {
      const allowedVpcs = new Set(this.state.vpcs
        .filter((vpc) => vpc.tenantId === this.currentTenantId()).map((vpc) => vpc.id));
      return clone(collection.filter((item) => allowedVpcs.has(item.vpcId)));
    }
    if (name === "machines") {
      const activeInstanceIds = new Set(this.state.instances
        .filter((instance) => instance.tenantId === this.currentTenantId())
        .map((instance) => instance.id));
      return clone(collection.filter((machine) => activeInstanceIds.has(machine.instanceId)
        || (!machine.instanceId && !machine.tenantId && this.tenantTargetedInstanceCreationAt(machine.siteId))));
    }
    return clone(collection);
  }

  networkStats(items, baseline = {}) {
    return {
      ...baseline,
      pending: items.filter((item) => item.status === "Pending").length,
      provisioning: items.filter((item) => item.status === "Configuring").length,
      ready: items.filter((item) => item.status === "Ready").length,
      error: items.filter((item) => item.status === "Error").length,
      deleting: items.filter((item) => item.status === "Deleting").length,
      total: items.length
    };
  }

  reconcileTenantStats() {
    const instances = this.state.instances.filter((instance) => instance.tenantId === this.currentTenantId());
    const accounts = this.state.tenantAccounts.filter((account) => this.accountBelongsToCurrentTenant(account));
    const vpcs = this.tenantVpcs();
    const subnets = this.tenantAddressSpaces("subnets");
    const vpcPrefixes = this.tenantAddressSpaces("vpcPrefixes");
    const infinibandPartitions = this.state.infinibandPartitions.filter((item) => item.tenantId === this.currentTenantId());
    const nvLinkLogicalPartitions = this.state.nvLinkLogicalPartitions.filter((item) => item.tenantId === this.currentTenantId());
    return {
      ...this.state.tenantStats,
      instance: {
        ...this.state.tenantStats.instance,
        pending: instances.filter((instance) => instance.status === "Pending").length,
        provisioning: instances.filter((instance) => instance.status === "Provisioning").length,
        ready: instances.filter((instance) => instance.status === "Ready").length,
        error: instances.filter((instance) => instance.status === "Error").length,
        terminating: instances.filter((instance) => instance.status === "Terminating").length,
        total: instances.length
      },
      tenantAccount: {
        ...this.state.tenantStats.tenantAccount,
        invited: accounts.filter((account) => account.status === "Invited").length,
        pending: accounts.filter((account) => account.status === "Pending").length,
        ready: accounts.filter((account) => account.status === "Ready").length,
        error: accounts.filter((account) => account.status === "Error").length,
        total: accounts.length
      },
      vpc: this.networkStats(vpcs, this.state.tenantStats.vpc),
      subnet: this.networkStats(subnets, this.state.tenantStats.subnet),
      vpcPrefix: this.networkStats(vpcPrefixes, this.state.tenantStats.vpcPrefix),
      infinibandPartition: this.networkStats(infinibandPartitions, this.state.tenantStats.infinibandPartition),
      nvLinkLogicalPartition: this.networkStats(nvLinkLogicalPartitions, this.state.tenantStats.nvLinkLogicalPartition)
    };
  }

  canMutateTenant(tenantId) {
    return this.isTenantAdmin() && tenantId === this.currentTenantId();
  }

  placementCapabilityInventory(body, options, predicate) {
    const instanceTypeId = body.instanceTypeId || options.instance?.instanceTypeId;
    const machineId = body.machineId || options.instance?.machineId;
    const instanceType = this.state.instanceTypes.find((candidate) => candidate.id === instanceTypeId);
    const machine = this.state.machines.find((candidate) => candidate.id === machineId);
    if (body.machineId) {
      return {
        known: Boolean(machine && Object.prototype.hasOwnProperty.call(machine, "machineCapabilities")),
        capabilities: (machine?.machineCapabilities || []).filter(predicate)
      };
    }
    const instanceTypeCapabilities = (instanceType?.machineCapabilities || []).filter(predicate);
    if (instanceTypeCapabilities.length) return { known: true, capabilities: instanceTypeCapabilities };
    if (machine && Object.prototype.hasOwnProperty.call(machine, "machineCapabilities")) {
      return { known: true, capabilities: (machine.machineCapabilities || []).filter(predicate) };
    }
    return { known: false, capabilities: [] };
  }

  validateInstancePayload(body = {}, options = {}) {
    const invalid = (message) => ({ status: 400, body: { message } });
    if (!options.update) {
      if (options.batch) {
        if (!body.instanceTypeId || body.machineId) return invalid("Batch instances require instanceTypeId and do not accept machineId");
      } else if (Boolean(body.instanceTypeId) === Boolean(body.machineId)) {
        return invalid("Exactly one of instanceTypeId or machineId is required");
      }
      if (body.machineId) {
        const machine = this.state.machines.find((candidate) => candidate.id === body.machineId);
        if (!machine || machine.instanceId || machine.tenantId) return invalid("Targeted machine is not available");
        if (machine.isUsableByTenant === false && body.allowUnhealthyMachine !== true) {
          return invalid("Allow unhealthy targeted machine is required for this machine");
        }
      }
      if (!body.operatingSystemId && !body.ipxeScript) return invalid("operatingSystemId or ipxeScript is required");
    }
    if (body.autoNetwork === true && ((body.interfaces || []).length || (body.secondaryVpcIds || []).length)) {
      return invalid("autoNetwork cannot be combined with interfaces or secondaryVpcIds");
    }
    if (!options.update && body.autoNetwork !== true && !(body.interfaces || []).length) {
      return invalid("Explicit networking requires at least one interface");
    }
    for (const networkInterface of body.interfaces || []) {
      const backingCount = [networkInterface.subnetId, networkInterface.vpcPrefixId, networkInterface.vpcId].filter(Boolean).length;
      if (backingCount !== 1) return invalid("Each interface requires exactly one of subnetId, vpcPrefixId, or vpcId");
      if (options.batch && networkInterface.ipAddress) return invalid("Batch instance interfaces do not accept ipAddress");
      if (networkInterface.ipAddress && !networkInterface.vpcPrefixId) {
        return invalid("ipAddress requires a vpcPrefixId-backed interface");
      }
      if (networkInterface.vpcId && (!Array.isArray(networkInterface.ipFamilies) || !networkInterface.ipFamilies.length)) {
        return invalid("A vpcId-backed interface requires at least one ipFamily");
      }
      if (!networkInterface.vpcId && networkInterface.ipFamilies !== undefined) {
        return invalid("ipFamilies is accepted only on a vpcId-backed interface");
      }
    }
    if (body.infinibandInterfaces !== undefined && !Array.isArray(body.infinibandInterfaces)) {
      return invalid("infinibandInterfaces must be an array");
    }
    if (body.nvLinkInterfaces !== undefined && !Array.isArray(body.nvLinkInterfaces)) {
      return invalid("nvLinkInterfaces must be an array");
    }
    const selectedVpc = this.state.vpcs.find((candidate) => candidate.id === (body.vpcId || options.instance?.vpcId)
      && candidate.tenantId === this.currentTenantId());
    const instanceSiteId = body.siteId || selectedVpc?.siteId || options.instance?.siteId;
    const infiniBandInventory = this.placementCapabilityInventory(body, options,
      (capability) => String(capability?.type || "").toLowerCase() === "infiniband");
    const nvLinkInventory = this.placementCapabilityInventory(body, options,
      (capability) => String(capability?.type || "").toLowerCase() === "gpu"
        && String(capability?.deviceType || "").toLowerCase() === "nvlink");
    const infinibandKeys = new Set();
    for (const networkInterface of body.infinibandInterfaces || []) {
      const partition = this.state.infinibandPartitions.find((candidate) => candidate.id === networkInterface?.partitionId
        && candidate.tenantId === this.currentTenantId());
      if (!partition || partition.siteId !== instanceSiteId || partition.status !== "Ready") {
        return invalid("InfiniBand partition must be Ready, tenant-accessible, and at the Instance site");
      }
      if (!String(networkInterface.device || "").trim()) return invalid("InfiniBand device is required");
      if (!Number.isInteger(networkInterface.deviceInstance) || networkInterface.deviceInstance < 0) {
        return invalid("InfiniBand deviceInstance must be a non-negative integer");
      }
      if (networkInterface.isPhysical !== true) return invalid("InfiniBand interfaces must be physical");
      if (Object.prototype.hasOwnProperty.call(networkInterface, "virtualFunctionId")) {
        return invalid("InfiniBand interfaces do not support virtualFunctionId");
      }
      const associationKey = `${networkInterface.device}\u0000${networkInterface.deviceInstance}`;
      if (infinibandKeys.has(associationKey)) return invalid("InfiniBand interface assignments must be unique");
      infinibandKeys.add(associationKey);
      if (infiniBandInventory.known) {
        const capability = infiniBandInventory.capabilities.find((candidate) => candidate.name === networkInterface.device);
        if (!capability) return invalid("InfiniBand device is not advertised by the selected Machine or Instance Type");
        const vendors = new Set(infiniBandInventory.capabilities.map((candidate) => candidate.vendor).filter(Boolean));
        if (networkInterface.vendor && !vendors.has(networkInterface.vendor)) {
          return invalid("InfiniBand vendor is not advertised by the selected Machine or Instance Type");
        }
        const count = Number(capability.count);
        if (Number.isInteger(count) && networkInterface.deviceInstance >= count) {
          return invalid("InfiniBand deviceInstance exceeds the advertised device count");
        }
        if ((capability.inactiveDevices || []).includes(networkInterface.deviceInstance)) {
          return invalid("InfiniBand deviceInstance is inactive");
        }
      }
    }
    const nvLinkDeviceInstances = new Set();
    for (const networkInterface of body.nvLinkInterfaces || []) {
      const partition = this.state.nvLinkLogicalPartitions.find((candidate) =>
        candidate.id === networkInterface?.nvLinkLogicalPartitionId
        && candidate.tenantId === this.currentTenantId());
      if (!partition || partition.siteId !== instanceSiteId || partition.status !== "Ready") {
        return invalid("NVLink logical partition must be Ready, tenant-accessible, and at the Instance site");
      }
      if (!Number.isInteger(networkInterface.deviceInstance) || networkInterface.deviceInstance < 0 || networkInterface.deviceInstance > 3) {
        return invalid("NVLink deviceInstance must be an integer from 0 through 3");
      }
      if (nvLinkDeviceInstances.has(networkInterface.deviceInstance)) {
        return invalid("NVLink deviceInstance assignments must be unique");
      }
      nvLinkDeviceInstances.add(networkInterface.deviceInstance);
    }
    if ((body.nvLinkInterfaces || []).length && nvLinkInventory.known) {
      const counts = nvLinkInventory.capabilities.map((capability) => Number(capability.count))
        .filter((count) => Number.isInteger(count) && count >= 0);
      if (!nvLinkInventory.capabilities.length) return invalid("Selected Machine does not advertise NVLink GPUs");
      if (counts.length) {
        const availableCount = Math.min(...counts);
        if (body.nvLinkInterfaces.length > availableCount
          || body.nvLinkInterfaces.some((networkInterface) => networkInterface.deviceInstance >= availableCount)) {
          return invalid("NVLink deviceInstance exceeds the advertised GPU count");
        }
      }
    }
    if ((body.nvLinkInterfaces || []).length && selectedVpc?.nvLinkLogicalPartitionId
      && body.nvLinkInterfaces.some((networkInterface) => networkInterface.nvLinkLogicalPartitionId !== selectedVpc.nvLinkLogicalPartitionId)) {
      return invalid("Instance NVLink interfaces must use the VPC NVLink logical partition association");
    }
    return null;
  }

  forbidden() {
    return { status: 403, body: { message: "You are not authorized to access this resource" } };
  }

  notFound() {
    return { status: 404, body: { message: "Resource not found" } };
  }

  methodNotAllowed() {
    return { status: 405, body: { message: "Method not allowed" } };
  }

  async fulfill(route, status, body, headers = {}) {
    const pagination = Array.isArray(body)
      ? { "X-Pagination": JSON.stringify({ pageNumber: 1, pageSize: 100, total: body.length }) }
      : {};
    return route.fulfill({
      status,
      contentType: "application/json; charset=utf-8",
      headers: { ...pagination, ...headers },
      body: body === undefined ? "" : JSON.stringify(body)
    });
  }
}

const test = base.extend({
  nicoApi: async ({ page }, use) => {
    const nicoApi = new NicoMockApi(page);
    await nicoApi.install();
    await use(nicoApi);
  }
});

module.exports = { API_PREFIX, NicoMockApi, expect, test };
