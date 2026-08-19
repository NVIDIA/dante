// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const { adaptNICoResources, adaptTaskRun, adaptKubernetesWorkloads } = require("../adapters/view-models.js");

test("NICo adapter derives display aggregates without database access", () => {
  const data = adaptNICoResources({
    sites: [{ id: "site-1", name: "spark", status: "Registered" }],
    machines: [{ id: "host-1", siteId: "site-1", status: "Ready", health: { overall: "healthy" } }],
    instances: [], racks: [], instanceTypes: [], tenantAccounts: [], allocations: [], vpcs: [], subnets: [],
    operatingSystems: [], sshKeyGroups: [], activity: [], taskRuns: []
  }, "2026-08-12T00:00:00Z");
  assert.equal(data.sites[0].machineStats.total, 1);
  assert.equal(data.machines[0].health.status, "Healthy");
  assert.deepEqual(data.credentials, []);
});

test("NICo adapter preserves all canonical site capability booleans without legacy aliases", () => {
  const data = adaptNICoResources({
    sites: [{
      id: "site-1",
      isOnline: false,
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
    imageBasedOperatingSystem: true
  });
  assert.equal(data.sites[0].isOnline, false);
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

test("NICo adapter preserves the three-state health contract and observation aliases", () => {
  const data = adaptNICoResources({
    sites: [{ id: "site-a" }],
    machines: [
      { id: "missing-health", siteId: "site-a", status: "Ready" },
      {
        id: "empty-health",
        siteId: "site-a",
        status: "Ready",
        health: { source: "aggregate-host-health", observedAt: null, observed_at: null, successes: null, alerts: null }
      },
      { id: "explicit-healthy", siteId: "site-a", status: "Ready", health: { status: "Healthy" } },
      { id: "success-health", siteId: "site-a", status: "Ready", health: { successes: [{ id: "PowerSupply" }] } },
      {
        id: "alert-health",
        siteId: "site-a",
        status: "Ready",
        health: {
          observedAt: "2026-08-12T00:05:00Z",
          observed_at: "2026-08-12T00:04:00Z",
          successes: [{ id: "PowerSupply" }],
          alerts: [{ id: "Temperature", message: "Temperature is high" }]
        }
      },
      {
        id: "snake-observation-only",
        siteId: "site-a",
        status: "Ready",
        health: { observed_at: "2026-08-12T00:03:00Z", successes: [], alerts: [] }
      }
    ]
  }, "2026-08-12T01:00:00Z");

  assert.deepEqual(data.machines.map((machine) => machine.health.status), [
    "Unknown",
    "Unknown",
    "Healthy",
    "Healthy",
    "Degraded",
    "Unknown"
  ]);
  assert.deepEqual(data.machines.map((machine) => machine.health.observedAt), [
    null,
    null,
    null,
    null,
    "2026-08-12T00:05:00Z",
    "2026-08-12T00:03:00Z"
  ]);
  assert.deepEqual(data.machines.map((machine) => machine.lastSeenAt), [
    null,
    null,
    null,
    null,
    "2026-08-12T00:05:00Z",
    "2026-08-12T00:03:00Z"
  ]);
  assert.deepEqual(data.sites[0].machineStats, {
    total: 6,
    ready: 6,
    allocated: 0,
    provisioning: 0,
    attention: 1,
    unknownHealth: 3
  });
  assert.equal(data.repairs.length, 1);
  assert.equal(data.repairs[0].machineId, "alert-health");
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

test("NICo adapter excludes operating-system secrets from the presentation model", () => {
  const secret = "sentinel-super-secret-token";
  const data = adaptNICoResources({
    operatingSystems: [{
      id: "os-a",
      name: "safe-os",
      description: "Safe description",
      type: "Image",
      imageAuthToken: secret,
      userData: `password: ${secret}`,
      ipxeScript: `kernel https://example.invalid/${secret}`,
      ipxeTemplateId: "template-a",
      siteAssociations: [{ site: { id: "site-a" } }],
      status: "Ready"
    }]
  }, "2026-08-12T00:00:00Z");

  assert.deepEqual(data.operatingSystems[0], {
    id: "os-a",
    siteIds: ["site-a"],
    name: "safe-os",
    description: "Safe description",
    type: "Image",
    status: "Ready",
    isActive: null,
    siteCount: 1,
    ipxeTemplateId: "template-a",
    createdAt: null,
    updatedAt: null
  });
  assert.equal(JSON.stringify(data).includes(secret), false);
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
