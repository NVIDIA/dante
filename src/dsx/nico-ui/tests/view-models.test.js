// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const { adaptNICoResources, adaptKubernetesWorkloads } = require("../adapters/view-models.js");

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

test("Kubernetes adapter computes workload readiness and pod restarts", () => {
  const workloads = [
    { kind: "Deployment", metadata: { name: "nico-api", namespace: "nico-system", creationTimestamp: "2026-08-11T00:00:00Z" }, spec: { replicas: 2 }, status: { readyReplicas: 1 } },
    { kind: "Pod", metadata: { name: "nico-api-abc", namespace: "nico-system" }, status: { containerStatuses: [{ restartCount: 3 }] } }
  ];
  const components = adaptKubernetesWorkloads(workloads, Date.parse("2026-08-12T00:00:00Z"));
  assert.equal(components[0].state, "Progressing");
  assert.equal(components[0].restarts, 3);
  assert.equal(components[0].plane, "NICo Core");
});
