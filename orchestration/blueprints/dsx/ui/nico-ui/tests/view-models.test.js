// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const {
  adaptNICoResources,
  adaptIPBlock,
  adaptExpectedMachine,
  adaptOperatingSystem,
  adaptNetworkSecurityGroup,
  adaptVPC,
  adaptSubnet,
  adaptVPCPrefix,
  adaptInfiniBandPartition,
  adaptNVLinkLogicalPartition,
  adaptInstanceType,
  adaptMachineInstanceTypes,
  adaptInstance,
  adaptStatusHistory,
  adaptTaskRun,
  adaptKubernetesWorkloads
} = require("../adapters/view-models.js");

test("NICo adapter derives display aggregates without database access", () => {
  const data = adaptNICoResources({
    sites: [{ id: "site-1", name: "spark", status: "Registered" }],
    machines: [{ id: "host-1", siteId: "site-1", status: "Ready", health: { overall: "healthy" } }],
    instances: [], racks: [], instanceTypes: [], tenantAccounts: [], allocations: [], ipBlocks: [], vpcs: [], subnets: [],
    operatingSystems: [], sshKeyGroups: [], activity: [], taskRuns: []
  }, "2026-08-12T00:00:00Z");
  assert.equal(data.sites[0].machineStats.total, 1);
  assert.equal(data.machines[0].health.status, "Healthy");
  assert.deepEqual(data.credentials, []);
});

test("NICo adapter preserves canonical IP Block selector fields", () => {
  const block = adaptIPBlock({
    id: "ip-block-a",
    name: "Public pool",
    description: "Provider source block",
    siteId: "site-a",
    infrastructureProviderId: "provider-a",
    tenantId: null,
    routingType: "Public",
    prefix: "192.0.2.0",
    prefixLength: 24,
    protocolVersion: "IPv4",
    status: "Ready",
    usageStats: { availableIPs: 128 },
    created: "2026-08-01T00:00:00Z",
    updated: "2026-08-02T00:00:00Z"
  });

  assert.deepEqual(block, {
    id: "ip-block-a",
    name: "Public pool",
    description: "Provider source block",
    siteId: "site-a",
    infrastructureProviderId: "provider-a",
    tenantId: "",
    tenantIdKnown: true,
    isRoot: true,
    routingType: "Public",
    prefix: "192.0.2.0",
    prefixLength: 24,
    protocolVersion: "IPv4",
    status: "Ready",
    statusHistory: [],
    usageStats: { availableIPs: 128 },
    createdAt: "2026-08-01T00:00:00Z",
    updatedAt: "2026-08-02T00:00:00Z"
  });

  const incompleteScope = adaptIPBlock({ id: "ip-block-unknown-scope", status: "Ready" });
  assert.equal(incompleteScope.tenantIdKnown, false);
  assert.equal(incompleteScope.isRoot, false);
});

test("Expected Machine adaptation retains onboarding identity but never response credentials", () => {
  const secret = "sentinel-bmc-secret";
  const machine = adaptExpectedMachine({
    id: "expected-a",
    name: "rack-01-host-01",
    description: "First onboarding host",
    siteId: "site-a",
    bmcMacAddress: "02:00:00:00:00:01",
    bmcIpAddress: "192.0.2.10",
    defaultBmcUsername: secret,
    defaultBmcPassword: secret,
    chassisSerialNumber: "CHASSIS-001",
    fallbackDPUSerialNumbers: ["DPU-001", "DPU-002"],
    rackId: "rack-01",
    sku: { id: "sku-gb200", name: "GB200" },
    machine: { id: "machine-a" },
    manufacturer: "NVIDIA",
    model: "GB200 NVL72",
    slotId: 1,
    trayIdx: 2,
    hostId: 3,
    isDpfEnabled: true,
    labels: { phase: "onboarding" },
    status: "Pending",
    statusHistory: [{ status: "Pending", message: "Awaiting discovery", created: "2026-09-09T00:00:00Z" }],
    created: "2026-09-09T00:00:00Z",
    updated: "2026-09-09T00:01:00Z"
  });

  assert.deepEqual(machine, {
    id: "expected-a",
    name: "rack-01-host-01",
    description: "First onboarding host",
    siteId: "site-a",
    bmcMacAddress: "02:00:00:00:00:01",
    bmcIpAddress: "192.0.2.10",
    chassisSerialNumber: "CHASSIS-001",
    fallbackDPUSerialNumbers: ["DPU-001", "DPU-002"],
    rackId: "rack-01",
    skuId: "sku-gb200",
    machineId: "machine-a",
    manufacturer: "NVIDIA",
    model: "GB200 NVL72",
    slotId: 1,
    trayIdx: 2,
    hostId: 3,
    isDpfEnabled: true,
    labels: { phase: "onboarding" },
    status: "Pending",
    statusHistory: [{ status: "Pending", message: "Awaiting discovery", createdAt: "2026-09-09T00:00:00Z", updatedAt: null }],
    createdAt: "2026-09-09T00:00:00Z",
    updatedAt: "2026-09-09T00:01:00Z"
  });
  assert.equal(JSON.stringify(machine).includes(secret), false);

  const canonicalMachine = adaptExpectedMachine({ id: "expected-b", machineId: null });
  assert.equal(Object.hasOwn(canonicalMachine, "status"), false);
  assert.equal(Object.hasOwn(canonicalMachine, "statusHistory"), false);
});

test("NICo adapter preserves network security group scope for selectors", () => {
  const group = adaptNetworkSecurityGroup({
    id: "network-security-group-a",
    name: "Training firewall",
    tenantId: "tenant-a",
    siteId: "site-a",
    status: "Ready",
    rules: [{ name: "allow-https", action: "PERMIT" }],
    created: "2026-08-01T00:00:00Z",
    updated: "2026-08-02T00:00:00Z"
  });

  assert.equal(group.id, "network-security-group-a");
  assert.equal(group.tenantId, "tenant-a");
  assert.equal(group.siteId, "site-a");
  assert.equal(group.status, "Ready");
  assert.equal(group.rules[0].name, "allow-https");
  assert.equal(group.createdAt, "2026-08-01T00:00:00Z");
});

test("network and fabric adapters preserve configuration and derive only API-backed associations", () => {
  const data = adaptNICoResources({
    vpcs: [{
      id: "vpc-a",
      name: "training-vpc",
      description: null,
      org: "tenant-org",
      tenantId: "tenant-a",
      siteId: "site-a",
      controllerVpcId: "controller-vpc-a",
      labels: { environment: "training" },
      networkVirtualizationType: "FNN",
      networkSecurityGroupId: null,
      networkSecurityGroupPropagationDetails: null,
      nvLinkLogicalPartitionId: "nvlink-a",
      requestedVni: 12001,
      vni: 12001,
      status: "Ready",
      statusHistory: [{ status: "Ready", message: "VPC reconciled", created: "2026-09-01T00:00:00Z" }]
    }],
    subnets: [{
      id: "subnet-a",
      name: "compute",
      vpcId: "vpc-a",
      siteId: "site-a",
      controllerNetworkSegmentId: "segment-a",
      ipv4BlockId: "block-v4",
      ipv4Gateway: "192.0.2.1",
      ipv4Prefix: "192.0.2.0",
      ipv6BlockId: null,
      ipv6Gateway: null,
      ipv6Prefix: null,
      prefixLength: 24,
      routingType: "Public",
      status: "Provisioning",
      statusHistory: [{ status: "Provisioning", message: "Programming switch", created: "2026-09-01T00:01:00Z" }]
    }],
    vpcPrefixes: [{
      id: "prefix-a",
      name: "fnn-compute",
      vpcId: "vpc-a",
      siteId: "site-a",
      ipBlockId: "block-fnn",
      prefix: "198.51.100.0",
      prefixLength: 24,
      usageStats: { acquiredIPs: 2, availableIPs: 254 },
      status: "Ready",
      statusHistory: [{ status: "Ready", message: "Prefix ready", created: "2026-09-01T00:02:00Z" }]
    }],
    infinibandPartitions: [{
      id: "ib-a",
      name: "training-ib",
      description: "SHARP partition",
      tenantId: "tenant-a",
      siteId: "site-a",
      controllerIBPartitionId: "controller-ib-a",
      partitionKey: "0x1",
      partitionName: "training-ib",
      enableSharp: true,
      mtu: 4000,
      rateLimit: 40,
      serviceLevel: 5,
      labels: { workload: "training" },
      status: "Pending",
      statusHistory: [{ status: "Pending", message: "Queued", created: "2026-09-01T00:03:00Z" }]
    }],
    nvLinkLogicalPartitions: [{
      id: "nvlink-a",
      name: "training-nvlink",
      description: null,
      tenantId: "tenant-a",
      siteId: "site-a",
      nvLinkLogicalPartitionStats: { totalGpus: 8, totalDistinctInstances: 2 },
      status: "Ready",
      statusHistory: [{ status: "Ready", message: "Topology ready", created: "2026-09-01T00:04:00Z" }]
    }],
    instances: [{
      id: "instance-a",
      tenantId: "tenant-a",
      siteId: "site-a",
      vpcId: "vpc-a",
      interfaces: [
        { id: "interface-subnet-a", subnetId: "subnet-a" },
        { id: "interface-prefix-a", vpcPrefixId: "prefix-a" }
      ],
      infinibandInterfaces: [
        { id: "ib-interface-a", partitionId: "ib-a", deviceInstance: 0 },
        { id: "ib-interface-b", partitionId: "ib-a", deviceInstance: 1 }
      ],
      nvLinkInterfaces: [{
        id: "nvlink-interface-a",
        nvLinkLogicalPartitionId: "nvlink-a",
        nvLinkDomainId: "domain-a",
        gpuGuid: "gpu-a",
        deviceInstance: 0
      }]
    }, {
      id: "instance-b",
      tenantId: "tenant-a",
      siteId: "site-a",
      secondaryVpcIds: ["vpc-a"],
      interfaces: [],
      infinibandInterfaces: [],
      nvLinkInterfaces: []
    }, {
      id: "instance-c",
      tenantId: "tenant-a",
      siteId: "site-a",
      vpcId: "vpc-a",
      interfaces: [],
      infinibandInterfaces: [],
      nvLinkInterfaces: []
    }],
    allocations: [],
    loadWarnings: []
  }, "2026-09-01T01:00:00Z");

  assert.deepEqual({
    id: data.vpcs[0].id,
    controllerVpcId: data.vpcs[0].controllerVpcId,
    description: data.vpcs[0].description,
    networkVirtualizationType: data.vpcs[0].networkVirtualizationType,
    networkSecurityGroupId: data.vpcs[0].networkSecurityGroupId,
    requestedVni: data.vpcs[0].requestedVni,
    vni: data.vpcs[0].vni,
    relatedSubnetIds: data.vpcs[0].relatedSubnetIds,
    relatedVpcPrefixIds: data.vpcs[0].relatedVpcPrefixIds,
    relatedInstanceIds: data.vpcs[0].relatedInstanceIds
  }, {
    id: "vpc-a",
    controllerVpcId: "controller-vpc-a",
    description: null,
    networkVirtualizationType: "FNN",
    networkSecurityGroupId: null,
    requestedVni: 12001,
    vni: 12001,
    relatedSubnetIds: ["subnet-a"],
    relatedVpcPrefixIds: ["prefix-a"],
    relatedInstanceIds: ["instance-a", "instance-b", "instance-c"]
  });
  assert.equal(data.vpcs[0].statusHistory[0].message, "VPC reconciled");
  assert.equal(data.vpcs[0].lifecycle.isReady, true);

  assert.deepEqual({
    tenantId: data.subnets[0].tenantId,
    controllerNetworkSegmentId: data.subnets[0].controllerNetworkSegmentId,
    ipv4BlockId: data.subnets[0].ipv4BlockId,
    ipv6BlockId: data.subnets[0].ipv6BlockId,
    prefix: data.subnets[0].prefix,
    relatedInterfaceIds: data.subnets[0].relatedInterfaceIds,
    relatedInstanceIds: data.subnets[0].relatedInstanceIds
  }, {
    tenantId: "tenant-a",
    controllerNetworkSegmentId: "segment-a",
    ipv4BlockId: "block-v4",
    ipv6BlockId: null,
    prefix: "192.0.2.0/24",
    relatedInterfaceIds: ["interface-subnet-a"],
    relatedInstanceIds: ["instance-a"]
  });
  assert.equal(data.vpcPrefixes[0].prefix, "198.51.100.0/24");
  assert.deepEqual(data.vpcPrefixes[0].usageStats, { acquiredIPs: 2, availableIPs: 254 });
  assert.deepEqual(data.vpcPrefixes[0].relatedInstanceIds, ["instance-a"]);

  assert.equal(data.infinibandPartitions[0].enableSharp, true);
  assert.equal(data.infinibandPartitions[0].mtu, 4000);
  assert.equal(data.infinibandPartitions[0].interfaceCount, 2);
  assert.deepEqual(data.infinibandPartitions[0].relatedInstanceIds, ["instance-a"]);

  assert.deepEqual(data.nvLinkLogicalPartitions[0].nvLinkLogicalPartitionStats, { totalGpus: 8, totalDistinctInstances: 2 });
  assert.deepEqual(data.nvLinkLogicalPartitions[0].relatedVpcIds, ["vpc-a"]);
  assert.deepEqual(data.nvLinkLogicalPartitions[0].explicitInstanceIds, ["instance-a"]);
  assert.deepEqual(data.nvLinkLogicalPartitions[0].defaultVpcInstanceIds, ["instance-a", "instance-c"]);
  assert.deepEqual(data.nvLinkLogicalPartitions[0].relatedInstanceIds, ["instance-a", "instance-c"]);
  assert.deepEqual(data.nvLinkLogicalPartitions[0].relatedNVLinkDomainIds, ["domain-a"]);
  assert.equal(data.instances[0].nvLinkInterfaces[0].gpuGuid, "gpu-a");
  [...data.vpcs, ...data.subnets, ...data.vpcPrefixes, ...data.infinibandPartitions, ...data.nvLinkLogicalPartitions].forEach((resource) => {
    assert.equal(Object.hasOwn(resource, "taskId"), false);
    assert.equal(Object.hasOwn(resource, "allocationIds"), false);
    assert.equal(Object.hasOwn(resource, "relatedAllocationIds"), false);
  });
});

test("network adapters distinguish returned nulls from omitted optional configuration", () => {
  const withNulls = adaptSubnet({
    id: "subnet-null",
    ipv4BlockId: null,
    ipv6BlockId: null,
    status: "Ready"
  });
  const omitted = adaptSubnet({ id: "subnet-omitted", status: "Ready" });
  const vpcWithNullDescription = adaptVPC({ id: "vpc-null", description: null, status: "Ready" });
  const vpcWithOmittedDescription = adaptVPC({ id: "vpc-omitted", status: "Ready" });

  assert.equal(withNulls.ipv4BlockId, null);
  assert.equal(withNulls.ipv6BlockId, null);
  assert.equal(Object.hasOwn(omitted, "ipv4BlockId"), false);
  assert.equal(Object.hasOwn(omitted, "ipv6BlockId"), false);
  assert.equal(vpcWithNullDescription.description, null);
  assert.equal(Object.hasOwn(vpcWithOmittedDescription, "description"), false);
});

test("standalone network and fabric adapters expose unavailable association counts", () => {
  assert.equal(adaptVPC({ id: "vpc-a" }).instanceCount, null);
  assert.equal(adaptSubnet({ id: "subnet-a" }).instanceCount, null);
  assert.equal(adaptVPCPrefix({ id: "prefix-a" }).instanceCount, null);
  assert.equal(adaptInfiniBandPartition({ id: "ib-a" }).instanceCount, null);
  assert.equal(adaptNVLinkLogicalPartition({ id: "nvlink-a" }).vpcCount, null);
});

test("NVLink partition associations use the unbounded embedded API collections", () => {
  const nvLinkInterfaces = Array.from({ length: 25 }, (_, index) => ({
    id: `nvlink-interface-${index}`,
    instanceId: `instance-${index}`,
    nvLinkLogicalPartitionId: "nvlink-a",
    deviceInstance: index % 4,
    status: "Ready"
  }));
  const collectionPartition = adaptNVLinkLogicalPartition({
    id: "nvlink-a",
    status: "Ready",
    nvLinkInterfaces,
    vpcs: [{ id: "vpc-a", name: "Default VPC" }]
  }, {
    instances: [],
    vpcs: [],
    embeddedAssociationsComplete: true,
    loadWarnings: [{ resource: "instances", status: 503 }, { resource: "vpcs", status: 503 }]
  });

  assert.equal(collectionPartition.interfaceCount, 25);
  assert.equal(collectionPartition.instanceCount, 25);
  assert.equal(collectionPartition.vpcCount, 1);
  assert.equal(collectionPartition.instanceCollectionComplete, true);
  assert.equal(collectionPartition.vpcCollectionComplete, true);
  assert.deepEqual(collectionPartition.relatedInterfaceIds, nvLinkInterfaces.map((networkInterface) => networkInterface.id));

  const truncatedDetail = adaptNVLinkLogicalPartition({
    id: "nvlink-a",
    status: "Ready",
    nvLinkInterfaces: nvLinkInterfaces.slice(0, 20),
    vpcs: []
  }, {
    associationPartition: collectionPartition,
    instances: [],
    vpcs: []
  });
  assert.equal(truncatedDetail.interfaceCount, 25);
  assert.equal(truncatedDetail.vpcCount, 1);
  assert.equal(truncatedDetail.nvLinkInterfaces.length, 25);
  assert.equal(truncatedDetail.vpcs.length, 1);
  assert.equal(truncatedDetail.instanceCollectionComplete, true);
  assert.equal(truncatedDetail.vpcCollectionComplete, true);

  const standaloneDetail = adaptNVLinkLogicalPartition({
    id: "nvlink-a",
    status: "Ready",
    nvLinkInterfaces: nvLinkInterfaces.slice(0, 20),
    vpcs: []
  });
  assert.equal(standaloneDetail.instanceCollectionComplete, false);
  assert.equal(standaloneDetail.vpcCollectionComplete, false);
});

test("NICo adapter preserves all canonical site capability booleans without legacy aliases", () => {
  const data = adaptNICoResources({
    sites: [{
      id: "site-1",
      isOnline: false,
      isSerialConsoleSSHKeysEnabled: false,
      capabilities: {
        nativeNetworking: true,
        networkSecurityGroup: false,
        nvLinkPartition: true,
        flow: false,
        imageBasedOperatingSystem: true,
        infiniband: true,
        nvLink: false,
        dpf: true
      }
    }]
  }, "2026-08-12T00:00:00Z");

  assert.deepEqual(data.sites[0].capabilities, {
    nativeNetworking: true,
    networkSecurityGroup: false,
    nvLinkPartition: true,
    flow: false,
    imageBasedOperatingSystem: true,
    vpcSlaac: null,
    dpsPowerManagement: null
  });
  assert.equal(data.sites[0].isOnline, false);
  assert.equal(data.sites[0].tenantAssociated, true);
  assert.equal(data.sites[0].isSerialConsoleSSHKeysEnabled, false);
});

test("NICo adapter preserves machine allocation fields when instances are unavailable", () => {
  const data = adaptNICoResources({
    sites: [{ id: "site-1", name: "spark", status: "Registered" }],
    machines: [
      {
        id: "host-1",
        siteId: "site-1",
        instanceId: "instance-1",
        tenantId: "tenant-1",
        status: "Ready",
        health: { overall: "healthy" }
      },
      {
        id: "host-2",
        siteId: "site-1",
        instanceId: "instance-2",
        tenantId: "tenant-2",
        status: "Provisioning",
        health: { overall: "healthy" }
      },
      {
        id: "host-3",
        siteId: "site-1",
        tenantId: "tenant-3",
        status: "Ready",
        health: { overall: "healthy" }
      }
    ],
    instances: [],
    loadWarnings: [{ resource: "instances", status: 500, message: "instance flow failed" }]
  }, "2026-08-12T00:00:00Z");

  assert.deepEqual(data.machines.map(({ instanceId, tenantId, allocationStatus, status }) => ({ instanceId, tenantId, allocationStatus, status })), [
    { instanceId: "instance-1", tenantId: "tenant-1", allocationStatus: "Allocated", status: "Ready" },
    { instanceId: "instance-2", tenantId: "tenant-2", allocationStatus: "Allocated", status: "Provisioning" },
    { instanceId: null, tenantId: "tenant-3", allocationStatus: "Allocated", status: "Ready" }
  ]);
  assert.equal(data.sites[0].machineStats.allocated, 3);
  assert.equal(data.sites[0].machineStats.provisioning, 1);
  assert.deepEqual(data.loadWarnings, [{ resource: "instances", status: 500, message: "instance flow failed" }]);
});

test("NICo adapter reports 201 allocated machines when the successful instance collection is empty", () => {
  const machines = Array.from({ length: 288 }, (_, index) => ({
    id: `machine-${index + 1}`,
    siteId: "site-1",
    status: "Ready",
    ...(index < 201 ? {
      instanceId: `instance-${index + 1}`,
      tenantId: `tenant-${(index % 12) + 1}`
    } : {})
  }));
  const data = adaptNICoResources({
    sites: [{ id: "site-1", status: "Registered" }],
    machines,
    instances: [],
    loadWarnings: []
  }, "2026-08-12T00:00:00Z");

  assert.equal(data.machines.length, 288);
  assert.equal(data.machines.filter((machine) => machine.allocationStatus === "Allocated").length, 201);
  assert.equal(data.sites[0].machineStats.allocated, 201);
});

test("NICo adapter preserves canonical instance-type allocation statistics without reinterpreting fields", () => {
  const data = adaptNICoResources({
    instanceTypes: [{
      id: "type-a",
      siteId: "site-a",
      allocationStats: { assigned: 30, total: 10, used: 3, unused: 7, unusedUsable: 6, maxAllocatable: 20 }
    }],
    machines: [{ id: "machine-a", siteId: "site-a", instanceTypeId: "type-a", instanceId: "instance-a" }]
  }, "2026-08-12T00:00:00Z");

  assert.deepEqual(data.instanceTypes[0].allocationStats, {
    source: "api",
    assigned: 30,
    total: 10,
    used: 3,
    unused: 7,
    unusedUsable: 6,
    maxAllocatable: 20
  });
});

test("NICo adapter clearly separates machine-derived assignment counts when API allocation statistics are absent", () => {
  const data = adaptNICoResources({
    instanceTypes: [{ id: "type-a", siteId: "site-a", allocationStats: {} }],
    machines: [
      { id: "machine-a", siteId: "site-a", instanceTypeId: "type-a", instanceId: "instance-a" },
      { id: "machine-b", siteId: "site-a", instanceTypeId: "type-a", tenantId: "tenant-a" },
      { id: "machine-c", siteId: "site-a", instanceTypeId: "type-a" }
    ],
    loadWarnings: [{ resource: "machines", status: 503, message: "page 2 unavailable" }]
  }, "2026-08-12T00:00:00Z");

  assert.deepEqual(data.instanceTypes[0].allocationStats, {
    source: "machine-derived",
    matchedMachines: 3,
    allocatedMachines: 2,
    unallocatedMachines: 1,
    collectionComplete: false
  });
});

test("NICo adapter normalizes canonical site scope for tasks, audit, OS images, and SSH groups", () => {
  const data = adaptNICoResources({
    machines: [{ id: "host-1", siteId: "site-c", status: "Error", health: { overall: "degraded" } }],
    taskRuns: [{ id: "task-1", site: { id: "site-a" } }],
    activity: [
      { id: "audit-1", site: { id: "site-b" } },
      { id: "audit-2", queryParams: JSON.stringify({ siteId: ["site-c"] }) },
      { id: "audit-3", queryParams: { site_id: "site-d" } }
    ],
    operatingSystems: [{ id: "os-1", siteAssociations: [{ site: { id: "site-a" } }, { site: { id: "site-b" } }] }],
    sshKeyGroups: [{ id: "ssh-1", siteAssociations: [{ site: { id: "site-c" } }] }]
  }, "2026-08-12T00:00:00Z");

  assert.equal(data.taskRuns[0].siteId, "site-a");
  assert.equal(data.activity[0].siteId, "site-b");
  assert.equal(data.activity[1].siteId, "site-c");
  assert.equal(data.activity[2].siteId, "site-d");
  assert.equal(data.repairs[0].siteId, "site-c");
  assert.deepEqual(data.operatingSystems[0].siteIds, ["site-a", "site-b"]);
  assert.equal(data.operatingSystems[0].siteCount, 2);
  assert.deepEqual(data.sshKeyGroups[0].siteIds, ["site-c"]);
  assert.equal(data.sshKeyGroups[0].siteCount, 1);
});

test("NICo adapter preserves lifecycle status and joins canonical rack placement and metadata", () => {
  const data = adaptNICoResources({
    sites: [{ id: "site-a" }],
    racks: [{
      id: "rack-a",
      siteId: "site-a",
      name: "Rack A",
      components: [{ componentId: "controller-host-a", slotId: 12, trayIdx: 1 }]
    }],
    machines: [{
      id: "host-a",
      controllerMachineId: "controller-host-a",
      controllerMachineType: "x86_64",
      hwSkuDeviceType: "gpu",
      siteId: "site-a",
      status: "Ready",
      instanceId: "instance-a",
      placementInRack: { slotNumber: 12, trayIndex: 1 },
      metadata: { bmcInfo: { ip: "192.0.2.12" } },
      health: {
        source: "aggregate-host-health",
        observedAt: "2026-08-12T00:01:00Z",
        successes: [{ id: "PowerSupply", target: "PS1" }],
        alerts: [{
          id: "Temperature",
          target: "GPU0",
          inAlertSince: "2026-08-12T00:00:00Z",
          message: "GPU temperature is high",
          tenantMessage: null,
          classifications: ["PreventAllocations"]
        }]
      }
    }]
  }, "2026-08-12T00:00:00Z");

  assert.equal(data.machines[0].status, "Ready");
  assert.equal(data.machines[0].allocationStatus, "Allocated");
  assert.equal(data.machines[0].controllerMachineType, "x86_64");
  assert.equal(data.machines[0].hwSkuDeviceType, "gpu");
  assert.deepEqual(data.machines[0].placementInRack, { rackId: "rack-a", rackName: "Rack A", rackUnit: "U12 · Tray 1" });
  assert.equal(data.machines[0].metadata.bmcIp, "192.0.2.12");
  assert.deepEqual(data.machines[0].health, {
    status: "Degraded",
    alertCount: 1,
    summary: "GPU temperature is high",
    source: "aggregate-host-health",
    observedAt: "2026-08-12T00:01:00Z",
    successes: [{ id: "PowerSupply", target: "PS1" }],
    alerts: [{
      id: "Temperature",
      target: "GPU0",
      inAlertSince: "2026-08-12T00:00:00Z",
      message: "GPU temperature is high",
      tenantMessage: null,
      classifications: ["PreventAllocations"]
    }]
  });
  assert.equal(data.racks[0].nodeCount, 1);
  assert.equal(data.racks[0].componentCount, 1);
  assert.equal(data.racks[0].utilization, 100);
});

test("NICo adapter never reports rack components as machines", () => {
  const data = adaptNICoResources({
    racks: [{ id: "rack-a", siteId: "site-a", components: [{ id: "switch-a", type: "NVSwitch" }] }],
    machines: []
  }, "2026-08-12T00:00:00Z");

  assert.equal(data.racks[0].nodeCount, 0);
  assert.equal(data.racks[0].componentCount, 1);
});

test("NICo adapter keeps same-named racks isolated by site", () => {
  const data = adaptNICoResources({
    racks: [
      { id: "rack-a", siteId: "site-a", name: "Rack 1", components: [{ componentId: "host-a" }] },
      { id: "rack-b", siteId: "site-b", name: "Rack 1", components: [{ componentId: "host-b" }] }
    ],
    machines: [
      { id: "machine-a", controllerMachineId: "host-a", siteId: "site-a", status: "Ready" },
      { id: "machine-b", controllerMachineId: "host-b", siteId: "site-b", status: "Ready" }
    ]
  }, "2026-08-12T00:00:00Z");

  assert.deepEqual(data.machines.map((machine) => machine.placementInRack.rackId), ["rack-a", "rack-b"]);
  assert.deepEqual(data.racks.map((rack) => rack.nodeCount), [1, 1]);
});

test("NICo adapter distinguishes unhealthy, not-ready, and unavailable health", () => {
  const data = adaptNICoResources({
    machines: [
      { id: "unhealthy", status: "Ready", health: { status: "Unhealthy" } },
      { id: "not-ready", status: "Ready", health: { status: "NotReady" } },
      { id: "unknown", status: "Ready" }
    ]
  }, "2026-08-12T00:00:00Z");

  assert.deepEqual(data.machines.map((machine) => machine.health.status), ["Degraded", "Degraded", "Unknown"]);
  assert.equal(data.machines[2].lastSeenAt, null);
  assert.equal(data.repairs.length, 2);
});

test("NICo adapter does not reinterpret record updates as health observations", () => {
  const data = adaptNICoResources({
    sites: [{ id: "site-a", updated: "2026-08-12T00:05:00Z" }],
    machines: [{ id: "machine-a", siteId: "site-a", updated: "2026-08-12T00:04:00Z" }]
  }, "2026-08-12T01:00:00Z");

  assert.equal(data.sites[0].lastSeenAt, null);
  assert.equal(data.sites[0].updatedAt, "2026-08-12T00:05:00Z");
  assert.equal(data.machines[0].lastSeenAt, null);
  assert.equal(data.machines[0].updatedAt, "2026-08-12T00:04:00Z");
});

test("NICo adapter preserves tenant usability independently from readiness", () => {
  const data = adaptNICoResources({
    machines: [{ id: "maintenance-host", status: "Ready", isUsableByTenant: false }]
  }, "2026-08-12T00:00:00Z");

  assert.equal(data.machines[0].status, "Ready");
  assert.equal(data.machines[0].allocationStatus, "Unallocated");
  assert.equal(data.machines[0].isUsableByTenant, false);
});

test("NICo adapter preserves instance reference IDs when related collections fail", () => {
  const data = adaptNICoResources({
    instances: [{
      id: "instance-a",
      siteId: "site-a",
      machineId: "machine-a",
      instanceTypeId: "type-a",
      vpcId: "vpc-a",
      operatingSystemId: "os-a",
      interfaces: [{}]
    }],
    loadWarnings: [
      { resource: "machines", status: 503, message: "unavailable" },
      { resource: "instanceTypes", status: 503, message: "unavailable" },
      { resource: "vpcs", status: 503, message: "unavailable" },
      { resource: "operatingSystems", status: 503, message: "unavailable" }
    ]
  }, "2026-08-12T00:00:00Z");

  assert.deepEqual({
    machineId: data.instances[0].machineId,
    instanceTypeId: data.instances[0].instanceTypeId,
    vpcId: data.instances[0].vpcId,
    operatingSystemId: data.instances[0].operatingSystemId,
    address: data.instances[0].interfaces[0].address
  }, {
    machineId: "machine-a",
    instanceTypeId: "type-a",
    vpcId: "vpc-a",
    operatingSystemId: "os-a",
    address: "Not returned"
  });
});

test("NICo adapter represents canonical tenant capabilities and task summary omissions", () => {
  const data = adaptNICoResources({
    tenantAccounts: [{
      id: "account-a",
      tenant: { org: "tenant-org", orgDisplayName: "Canonical tenant name" },
      siteCapabilities: [
        { siteIds: [], targetedInstanceCreation: false },
        { siteIds: ["site-a", "site-b"], targetedInstanceCreation: true }
      ]
    }],
    taskRuns: [{
      id: "run-a",
      siteId: "site-a",
      operationCode: "power_on",
      status: "Running",
      created: "2026-08-12T00:00:00Z",
      started: "2026-08-12T00:01:00Z"
    }]
  }, "2026-08-12T01:00:00Z");

  assert.deepEqual(data.tenantAccounts[0].siteCapabilities, ["site-a", "site-b"]);
  assert.equal(data.tenantAccounts[0].displayName, "Canonical tenant name");
  assert.deepEqual(data.tenantAccounts[0].targetedInstanceCreation, {
    accountDefault: false,
    siteOverrides: [{ siteIds: ["site-a", "site-b"], enabled: true }]
  });
  assert.deepEqual({
    targetCount: data.taskRuns[0].targetCount,
    completedCount: data.taskRuns[0].completedCount,
    failedCount: data.taskRuns[0].failedCount,
    terminatedCount: data.taskRuns[0].terminatedCount,
    skippedCount: data.taskRuns[0].skippedCount,
    startedAt: data.taskRuns[0].startedAt,
    requestedBy: data.taskRuns[0].requestedBy
  }, {
    targetCount: null,
    completedCount: null,
    failedCount: null,
    terminatedCount: null,
    skippedCount: null,
    startedAt: "2026-08-12T00:01:00Z",
    requestedBy: ""
  });
});

test("NICo adapter exposes current tenant statistics and server-supplied actor context", () => {
  const data = adaptNICoResources({
    serviceAccount: {
      enabled: true,
      infrastructureProviderId: "provider-a",
      tenantId: "tenant-a"
    },
    currentProvider: {
      id: "provider-a",
      org: "provider-org",
      orgDisplayName: "Provider A",
      created: "2026-08-01T00:00:00Z",
      updated: "2026-08-02T00:00:00Z"
    },
    currentTenant: {
      id: "tenant-a",
      org: "tenant-org",
      orgDisplayName: "Tenant A",
      capabilities: { targetedInstanceCreation: false },
      deprecations: [{
        attribute: "capabilities.targetedInstanceCreation",
        replacedBy: "tenantAccount.siteCapabilities",
        takeActionBy: "2026-10-01T00:00:00Z",
        notice: "Use account capabilities"
      }],
      created: "2026-08-03T00:00:00Z",
      updated: "2026-08-04T00:00:00Z"
    },
    tenantStats: {
      instance: { total: "18", pending: 2, provisioning: 1, configuring: 2, ready: 8, rebooting: 1, repairing: 1, terminating: 2, error: 1, updating: 0, unknown: 0 },
      vpc: { total: 4, pending: 1, provisioning: 1, ready: 2, deleting: 0, error: 0 },
      subnet: { total: 4, pending: 1, provisioning: 1, ready: 2, deleting: 0, error: 0 },
      tenantAccount: { total: 8, pending: 0, invited: 3, ready: 5, error: 0 }
    },
    authorization: { role: "tenant", permissions: ["instance:create"], capabilities: { targetedInstanceCreation: false } },
    context: { actorRole: "tenant" }
  }, "2026-08-12T00:00:00Z");

  assert.deepEqual(data.serviceAccount, {
    enabled: true,
    infrastructureProviderId: "provider-a",
    tenantId: "tenant-a"
  });
  assert.deepEqual(data.currentProvider, {
    id: "provider-a",
    org: "provider-org",
    displayName: "Provider A",
    createdAt: "2026-08-01T00:00:00Z",
    updatedAt: "2026-08-02T00:00:00Z"
  });
  assert.equal(data.currentTenant.displayName, "Tenant A");
  assert.equal(data.currentTenant.targetedInstanceCreation, false);
  assert.equal(data.currentTenant.capabilities.targetedInstanceCreation, false);
  assert.equal(data.currentTenant.deprecations[0].replacedBy, "tenantAccount.siteCapabilities");
  assert.equal(data.tenantStats.instance.total, 18);
  assert.equal(data.tenantStats.instance.updating, 0);
  assert.equal(data.tenantStats.tenantAccount.invited, 3);
  assert.deepEqual(data.authorization, {
    role: "tenant",
    permissions: ["instance:create"],
    capabilities: { targetedInstanceCreation: false }
  });
  assert.deepEqual(data.context, {
    serviceAccount: data.serviceAccount,
    providerId: "provider-a",
    infrastructureProviderId: "provider-a",
    tenantId: "tenant-a",
    hasProviderContext: true,
    hasTenantContext: true,
    actorRole: "tenant"
  });
});

test("NICo adapter accepts currentTenantStats fallback and preserves unavailable count groups", () => {
  const data = adaptNICoResources({
    currentTenantStats: {
      instance: { total: 0, ready: 0 }
    }
  }, "2026-08-12T00:00:00Z");

  assert.equal(data.tenantStats.instance.total, 0);
  assert.equal(data.tenantStats.instance.ready, 0);
  assert.equal(data.tenantStats.instance.error, null);
  assert.equal(data.tenantStats.vpc, null);
});

test("NICo adapter models tenant accounts and rich allocation constraints without conflating totals", () => {
  const data = adaptNICoResources({
    tenantAccounts: [{
      id: "account-a",
      infrastructureProviderId: "provider-a",
      infrastructureProviderOrg: "provider-org",
      tenantId: "tenant-a",
      tenantOrg: "tenant-org",
      tenantContact: {
        id: "contact-a",
        email: "tenant@example.com",
        firstName: "Tess",
        lastName: "Tenant"
      },
      allocationCount: 2,
      status: "Ready",
      statusHistory: [{ status: "Ready", message: "Invite accepted", created: "2026-08-01T00:00:00Z" }],
      siteCapabilities: [
        { siteIds: [], targetedInstanceCreation: true },
        { siteIds: ["site-a"], targetedInstanceCreation: false }
      ],
      updated: "2026-08-02T00:00:00Z"
    }],
    allocations: [{
      id: "allocation-a",
      name: "GPU capacity",
      description: "Reserved capacity",
      infrastructureProviderId: "provider-a",
      tenantId: "tenant-a",
      siteId: "site-a",
      status: "Registered",
      statusHistory: [{ status: "Registered", message: "Ready", created: "2026-08-01T00:00:00Z" }],
      allocationConstraints: [
        {
          id: "constraint-type",
          resourceType: "InstanceType",
          resourceTypeId: "type-a",
          constraintType: "Reserved",
          constraintValue: "4",
          instanceType: { name: "gpu.large", siteId: "site-a", status: "Ready" }
        },
        {
          id: "constraint-ip",
          resourceType: "IPBlock",
          resourceTypeId: "ip-block-a",
          constraintType: "Reserved",
          constraintValue: 24,
          derivedResourceId: "tenant-ip-block-a",
          ipBlock: { name: "public-a", routingType: "Public", prefix: "192.0.2.0", prefixLength: 24, status: "Ready" }
        }
      ],
      updated: "2026-08-02T00:00:00Z"
    }],
    instances: [
      { id: "instance-a", tenantId: "tenant-a", siteId: "site-a", instanceTypeId: "type-a" },
      { id: "instance-b", tenantId: "tenant-a", siteId: "site-a", instanceTypeId: "type-b" }
    ]
  }, "2026-08-12T00:00:00Z");

  const account = data.tenantAccounts[0];
  assert.equal(account.infrastructureProviderId, "provider-a");
  assert.equal(account.tenantContact.email, "tenant@example.com");
  assert.equal(account.statusHistory[0].message, "Invite accepted");
  assert.equal(account.allocationCount, 2);
  assert.equal(account.loadedAllocationCount, 1);
  assert.deepEqual(account.siteCapabilityEntries, [
    { siteIds: [], targetedInstanceCreation: true },
    { siteIds: ["site-a"], targetedInstanceCreation: false }
  ]);

  const allocation = data.allocations[0];
  assert.equal(allocation.constraintCount, 2);
  assert.equal(allocation.instanceTypeCapacity, 4);
  assert.deepEqual(allocation.relatedInstanceIds, ["instance-a"]);
  assert.equal(allocation.loadedInstanceCount, 1);
  assert.equal(allocation.allocationConstraints[0].allocationId, "allocation-a");
  assert.deepEqual(allocation.allocationConstraints[0].instanceType, {
    id: "type-a",
    name: "gpu.large",
    infrastructureProviderId: "",
    siteId: "site-a",
    status: "Ready"
  });
  assert.equal(allocation.allocationConstraints[1].derivedResourceId, "tenant-ip-block-a");
  assert.equal(allocation.allocationConstraints[1].ipBlock.prefixLength, 24);
  assert.equal(data.instances[0].relatedAllocationIds[0], "allocation-a");
  assert.deepEqual(data.instances[1].relatedAllocationIds, []);
});

test("instance type adapter distinguishes provider machine associations from tenant omission", () => {
  const providerType = adaptInstanceType({
    id: "type-a",
    name: "gpu.large",
    description: "GPU hosts",
    siteId: "site-a",
    infrastructureProviderId: "provider-a",
    controllerMachineType: "gpu-host",
    labels: { family: "gpu" },
    machineCapabilities: [{ type: "GPU", name: "H100", count: 8, inactiveDevices: [1, "3"] }],
    machineInstanceTypes: [{
      id: "association-a",
      machineId: "machine-a",
      instanceTypeId: "type-a",
      created: "2026-08-01T00:00:00Z"
    }],
    status: "Ready",
    statusHistory: [{ status: "Ready", message: "Registered" }]
  });
  const tenantType = adaptInstanceType({ id: "type-a", name: "gpu.large", status: "Ready" });
  const onDemandAssociations = adaptMachineInstanceTypes({ items: [{ id: "association-b", machineId: "machine-b" }] }, "type-a");

  assert.equal(providerType.machineAssociationsVisible, true);
  assert.equal(providerType.machineCount, 1);
  assert.deepEqual(providerType.machineIds, ["machine-a"]);
  assert.equal(providerType.machineInstanceTypes[0].id, "association-a");
  assert.deepEqual(providerType.machineCapabilities[0].inactiveDevices, [1, 3]);
  assert.equal(providerType.statusHistory[0].status, "Ready");
  assert.equal(tenantType.machineAssociationsVisible, false);
  assert.equal(tenantType.machineCount, null);
  assert.deepEqual(tenantType.machineInstanceTypes, []);
  assert.deepEqual(onDemandAssociations.map(({ instanceTypeId, machineId }) => ({ instanceTypeId, machineId })), [
    { instanceTypeId: "type-a", machineId: "machine-b" }
  ]);
});

test("instance adapter exposes mutable configuration, relationships, and polling lifecycle", () => {
  const secretCertificate = "private-tpm-certificate";
  const instance = adaptInstance({
    id: "instance-a",
    name: "gpu-worker",
    description: "Training worker",
    tenantId: "tenant-a",
    infrastructureProviderId: "provider-a",
    siteId: "site-a",
    machineId: "machine-a",
    instanceTypeId: "type-a",
    vpcId: "vpc-a",
    secondaryVpcIds: ["vpc-b"],
    operatingSystemId: "os-a",
    networkSecurityGroupId: "nsg-a",
    networkSecurityGroupInherited: false,
    networkSecurityGroupPropagationDetails: {
      objectId: "instance-a",
      detailedStatus: "Partial",
      status: "Synchronizing",
      details: "One peer remains",
      unpropagatedInstanceIds: ["instance-b"],
      relatedInstanceIds: ["instance-a", "instance-b"]
    },
    controllerInstanceId: "controller-instance-a",
    powerProfile: "balanced",
    ipxeScript: "#!ipxe",
    alwaysBootWithCustomIpxe: false,
    phoneHomeEnabled: true,
    userData: "#cloud-config",
    labels: { workload: "training" },
    isUpdatePending: true,
    autoNetwork: false,
    serialConsoleUrl: "ssh://console/instance-a",
    interfaces: [{
      id: "interface-a",
      subnetId: "subnet-a",
      ipAddresses: ["192.0.2.10"],
      macAddress: "00:11:22:33:44:55",
      isPhysical: true,
      status: "Ready"
    }],
    infinibandInterfaces: [{ id: "ib-a", partitionId: "partition-a", deviceInstance: 0, isPhysical: true, status: "Ready" }],
    nvLinkInterfaces: [{ id: "nvlink-a", nvLinkLogicalPartitionId: "nvpartition-a", nvLinkDomainId: "domain-a", deviceInstance: 2, status: "Ready" }],
    dpuExtensionServiceDeployments: [{
      id: "deployment-a",
      dpuExtensionService: { id: "service-a", name: "telemetry", serviceType: "KubernetesPod", latestVersion: "v2", status: "Ready" },
      version: "v1",
      status: "Running"
    }],
    sshKeyGroupIds: ["ssh-a"],
    sshKeyGroups: [{ id: "ssh-b", name: "operators", status: "Ready" }],
    status: "Rebooting",
    tpmEkCertificate: secretCertificate,
    updated: "2026-08-02T00:00:00Z"
  }, {
    statusHistory: { items: [
      { status: "Rebooting", message: "Power cycle requested", created: "2026-08-02T00:00:00Z" },
      { status: "Ready", message: "Previously ready", created: "2026-08-01T00:00:00Z" }
    ] },
    allocations: [{
      id: "allocation-a",
      tenantId: "tenant-a",
      siteId: "site-a",
      allocationConstraints: [{ resourceType: "InstanceType", resourceTypeId: "type-a" }]
    }]
  });

  assert.equal(instance.description, "Training worker");
  assert.deepEqual(instance.secondaryVpcIds, ["vpc-b"]);
  assert.equal(instance.networkSecurityGroupInherited, false);
  assert.equal(instance.networkSecurityGroupPropagationDetails.status, "Synchronizing");
  assert.equal(instance.alwaysBootWithCustomIpxe, false);
  assert.equal(instance.phoneHomeEnabled, true);
  assert.equal(instance.isUpdatePending, true);
  assert.equal(instance.interfaces[0].address, "192.0.2.10");
  assert.equal(instance.interfaces[0].ipAddress, "192.0.2.10");
  assert.equal(instance.interfaces[0].macAddress, "00:11:22:33:44:55");
  assert.equal(instance.infinibandInterfaces[0].partitionId, "partition-a");
  assert.equal(instance.nvLinkInterfaces[0].deviceInstance, 2);
  assert.equal(instance.dpuExtensionServiceDeployments[0].dpuExtensionServiceId, "service-a");
  assert.deepEqual(instance.sshKeyGroupIds, ["ssh-a", "ssh-b"]);
  assert.deepEqual(instance.relatedAllocationIds, ["allocation-a"]);
  assert.deepEqual(instance.lifecycle, {
    isReady: false,
    isError: false,
    isTerminating: false,
    isSettled: false,
    shouldPoll: true,
    latest: {
      status: "Rebooting",
      message: "Power cycle requested",
      createdAt: "2026-08-02T00:00:00Z",
      updatedAt: null
    }
  });
  assert.equal(JSON.stringify(instance).includes(secretCertificate), false);
});

test("status-history adapter preserves API order and terminal Ready/Error states", () => {
  const history = adaptStatusHistory([
    { status: "Error", message: null, created: "2026-08-02T00:00:00Z", updated: "2026-08-02T00:01:00Z" },
    { status: "Terminating", message: "Deleting", created: "2026-08-01T00:00:00Z" }
  ]);
  const ready = adaptInstance({ id: "ready", status: "Ready", statusHistory: [{ status: "Ready" }] });
  const error = adaptInstance({ id: "error", status: "Error", statusHistory: history });
  const terminating = adaptInstance({ id: "terminating", status: "Terminating" });

  assert.deepEqual(history.map((detail) => detail.status), ["Error", "Terminating"]);
  assert.equal(history[0].message, "");
  assert.equal(history[0].updatedAt, "2026-08-02T00:01:00Z");
  assert.equal(ready.lifecycle.isSettled, true);
  assert.equal(ready.lifecycle.shouldPoll, false);
  assert.equal(error.lifecycle.isError, true);
  assert.equal(error.lifecycle.shouldPoll, false);
  assert.equal(terminating.lifecycle.isTerminating, true);
  assert.equal(terminating.lifecycle.shouldPoll, true);
});

test("task detail adapter preserves canonical lifecycle fields and every terminal outcome", () => {
  const run = adaptTaskRun({
    id: "run-a",
    siteId: "site-a",
    name: "Firmware rollout",
    description: "Update rack firmware",
    operationType: "FirmwareControl",
    operationCode: "firmware_update",
    status: "CompletedWithFailures",
    statusReason: "PhaseGate",
    statusMessage: "One target failed",
    totalPhases: 3,
    created: "2026-08-12T00:00:00Z",
    updated: "2026-08-12T00:10:00Z",
    started: "2026-08-12T00:01:00Z",
    finished: "2026-08-12T00:09:00Z",
    stats: {
      currentPhase: {
        phaseIndex: 2,
        selectedTargets: 4,
        outcomeCounts: { completed: 1, failed: 1, terminated: 1, skipped: 1 }
      },
      cumulativePhase: {
        phaseIndex: 2,
        selectedTargets: 10,
        outcomeCounts: { completed: 6, failed: 1, terminated: 1, skipped: 2 }
      }
    }
  });

  assert.deepEqual(run.stats, {
    currentPhase: {
      phaseIndex: 2,
      selectedTargets: 4,
      outcomeCounts: { completed: 1, failed: 1, terminated: 1, skipped: 1 }
    },
    cumulativePhase: {
      phaseIndex: 2,
      selectedTargets: 10,
      outcomeCounts: { completed: 6, failed: 1, terminated: 1, skipped: 2 }
    }
  });
  assert.deepEqual({
    targetCount: run.targetCount,
    completedCount: run.completedCount,
    failedCount: run.failedCount,
    terminatedCount: run.terminatedCount,
    skippedCount: run.skippedCount,
    statusReason: run.statusReason,
    statusMessage: run.statusMessage,
    totalPhases: run.totalPhases,
    finishedAt: run.finishedAt
  }, {
    targetCount: 10,
    completedCount: 6,
    failedCount: 1,
    terminatedCount: 1,
    skippedCount: 2,
    statusReason: "PhaseGate",
    statusMessage: "One target failed",
    totalPhases: 3,
    finishedAt: "2026-08-12T00:09:00Z"
  });
});

test("task adapter preserves current-only and cumulative-only stats without inventing phases", () => {
  const currentOnly = adaptTaskRun({
    id: "run-current",
    stats: {
      currentPhase: { phaseIndex: 0, selectedTargets: 0, outcomeCounts: { completed: 0, failed: 0, terminated: 0, skipped: 0 } }
    }
  });
  const cumulativeOnly = adaptTaskRun({
    id: "run-cumulative",
    stats: {
      cumulativePhase: { phaseIndex: 1, selectedTargets: 0, outcomeCounts: { completed: 0, failed: 0, terminated: 0, skipped: 0 } }
    }
  });

  assert.deepEqual(currentOnly.stats, {
    currentPhase: { phaseIndex: 0, selectedTargets: 0, outcomeCounts: { completed: 0, failed: 0, terminated: 0, skipped: 0 } },
    cumulativePhase: null
  });
  assert.deepEqual(cumulativeOnly.stats, {
    currentPhase: null,
    cumulativePhase: { phaseIndex: 1, selectedTargets: 0, outcomeCounts: { completed: 0, failed: 0, terminated: 0, skipped: 0 } }
  });
  assert.deepEqual({
    targetCount: cumulativeOnly.targetCount,
    completedCount: cumulativeOnly.completedCount,
    failedCount: cumulativeOnly.failedCount,
    terminatedCount: cumulativeOnly.terminatedCount,
    skippedCount: cumulativeOnly.skippedCount
  }, { targetCount: 0, completedCount: 0, failedCount: 0, terminatedCount: 0, skippedCount: 0 });
});

test("Operating System adaptation retains safe metadata but excludes boot and authentication content", () => {
  const secret = "sentinel-super-secret-token";
  const operatingSystem = adaptOperatingSystem({
    id: "os-a",
    infrastructureProviderId: "provider-a",
    tenantId: "tenant-a",
    name: "safe-os",
    description: "Safe description",
    type: "Image",
    imageUrl: "https://images.example.test/ubuntu.raw",
    imageSha: "sha256-value",
    imageAuthType: "Bearer",
    imageAuthToken: secret,
    imageDisk: "/dev/sda",
    rootFsId: "root-fs-id",
    rootFsLabel: "cloudimg-rootfs",
    ipxeScript: "#!ipxe\nchain https://boot.example.test/ubuntu.ipxe",
    ipxeTemplateId: "template-a",
    ipxeTemplateParameters: [{ name: "release", value: "noble" }],
    ipxeTemplateArtifacts: [{
      name: "kernel",
      url: "https://boot.example.test/vmlinuz",
      sha: "artifact-sha",
      authType: "Bearer",
      authToken: secret,
      cacheStrategy: "Always"
    }],
    userData: "#cloud-config\npackages: [curl]",
    isCloudInit: true,
    phoneHomeEnabled: true,
    allowOverride: false,
    enableBlockStorage: true,
    siteAssociations: [{
      site: { id: "site-a", name: "SJC" },
      status: "Ready",
      version: "v1",
      created: "2026-09-09T00:00:00Z",
      updated: "2026-09-09T00:01:00Z"
    }],
    status: "Ready",
    statusHistory: [{ status: "Ready", message: "Synchronized", created: "2026-09-09T00:01:00Z" }],
    isActive: true,
    deactivationNote: null,
    created: "2026-09-09T00:00:00Z",
    updated: "2026-09-09T00:01:00Z"
  });

  assert.equal(operatingSystem.phoneHomeEnabled, true);
  assert.equal(operatingSystem.allowOverride, false);
  assert.deepEqual(operatingSystem.siteIds, ["site-a"]);
  assert.deepEqual(operatingSystem.siteAssociations, [{
    siteId: "site-a",
    siteName: "SJC",
    status: "Ready",
    version: "v1",
    createdAt: "2026-09-09T00:00:00Z",
    updatedAt: "2026-09-09T00:01:00Z"
  }]);
  ["imageUrl", "imageSha", "imageAuthType", "imageAuthToken", "imageDisk", "rootFsId", "rootFsLabel",
    "ipxeScript", "ipxeTemplateParameters", "ipxeTemplateArtifacts", "userData"].forEach((field) => {
    assert.equal(Object.hasOwn(operatingSystem, field), false);
  });
  assert.equal(JSON.stringify(operatingSystem).includes(secret), false);
});

test("Kubernetes adapter computes workload readiness and pod restarts", () => {
  const workloads = [
    { kind: "Deployment", metadata: { name: "nico-api", namespace: "nico-system", creationTimestamp: "2026-08-11T00:00:00Z" }, spec: { replicas: 2, selector: { matchLabels: { app: "nico-api" } } }, status: { readyReplicas: 1 } },
    { kind: "Pod", metadata: { name: "nico-api-abc", namespace: "nico-system", labels: { app: "nico-api" } }, status: { containerStatuses: [{ restartCount: 3 }] } }
  ];
  const components = adaptKubernetesWorkloads(workloads, Date.parse("2026-08-12T00:00:00Z"));
  assert.equal(components[0].state, "Progressing");
  assert.equal(components[0].restarts, 3);
  assert.equal(components[0].plane, "NICo Core");
});

test("Kubernetes adapter attributes each pod once when workload names share prefixes", () => {
  const workloads = [
    { kind: "Deployment", metadata: { name: "api", namespace: "nico-system" }, spec: { replicas: 1, selector: { matchLabels: { app: "api" } } }, status: { readyReplicas: 1 } },
    { kind: "Deployment", metadata: { name: "api-worker", namespace: "nico-system" }, spec: { replicas: 1, selector: { matchLabels: { app: "api-worker" } } }, status: { readyReplicas: 1 } },
    { kind: "Job", metadata: { name: "api-migrate", namespace: "nico-system", uid: "job-uid" }, spec: { completions: 1 }, status: { succeeded: 1 } },
    { kind: "Pod", metadata: { name: "api-abc", namespace: "nico-system", labels: { app: "api" } }, status: { containerStatuses: [{ restartCount: 2 }] } },
    { kind: "Pod", metadata: { name: "api-worker-abc", namespace: "nico-system", labels: { app: "api-worker" } }, status: { containerStatuses: [{ restartCount: 3 }] } },
    { kind: "Pod", metadata: { name: "api-migrate-abc", namespace: "nico-system", labels: { app: "api" }, ownerReferences: [{ controller: true, kind: "Job", name: "api-migrate", uid: "job-uid" }] }, status: { containerStatuses: [{ restartCount: 5 }] } }
  ];

  const components = adaptKubernetesWorkloads(workloads, Date.parse("2026-08-12T00:00:00Z"));

  assert.deepEqual(components.map(({ name, restarts }) => ({ name, restarts })), [
    { name: "api", restarts: 2 },
    { name: "api-worker", restarts: 3 },
    { name: "api-migrate", restarts: 5 }
  ]);
  assert.equal(components.reduce((sum, component) => sum + component.restarts, 0), 10);
});

test("Kubernetes adapter marks restart counts unavailable when the Pod collection fails", () => {
  const components = adaptKubernetesWorkloads([
    { kind: "Deployment", metadata: { name: "api", namespace: "nico-system" }, spec: { replicas: 1 }, status: { readyReplicas: 1 } }
  ], Date.parse("2026-08-12T00:00:00Z"), { podsAvailable: false });

  assert.equal(components[0].restarts, null);
});


test("native empty health reports are healthy without inventing observations", () => {
  const report = { source: "aggregate-host-health", successes: [], alerts: [], observedAt: null };
  const data = adaptNICoResources({
    racks: [{ id: "rack-a", name: "rack-a", siteId: "site-a" }],
    machines: [
      { id: "healthy", siteId: "site-a", status: "Ready", rackId: "rack-a", health: report },
      { id: "empty-slices", health: { ...report, alerts: null, successes: null } },
      { id: "missing", health: null },
      { id: "incomplete", health: { source: "aggregate-host-health" } },
      { id: "malformed", health: { ...report, alerts: {} } },
      { id: "alert", health: { ...report, alerts: [{ id: "SerialNumberMismatch" }] } },
      { id: "explicit-unknown", health: { ...report, status: "Unknown" } },
      { id: "explicit-degraded", health: { ...report, status: "Degraded" } }
    ]
  });
  assert.deepEqual(data.machines.map(m => m.health.status),
    ["Healthy", "Healthy", "Unknown", "Unknown", "Unknown", "Degraded", "Unknown", "Degraded"]);
  assert.equal(data.machines[0].health.observedAt, null);
  assert.equal(data.racks[0].nodeCount, 1);
  assert.equal(data.racks[0].unknownHealth, 0);
  assert.equal(data.racks[0].attention, 0);
});


test("rack lifecycle uses the returned operation status without assuming readiness", () => {
  const data = adaptNICoResources({ racks: [
    { id: "initializing", operationStatus: "Initializing" },
    { id: "ready", operationStatus: "Ready" },
    { id: "legacy", status: "Validating" },
    { id: "missing" }
  ] });
  assert.deepEqual(data.racks.map(r => r.status), ["Initializing", "Ready", "Validating", "Unknown"]);
});
