// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";
const { test } = require("node:test");
const assert = require("node:assert/strict");
const { run, preflight } = require("../onboarding-bulk");
const { adaptNICoResources } = require("../adapters/view-models");

function fixture() {
  const data = {
    sites: [{ id: "site", infrastructureProviderId: "provider", status: "Registered", isOnline: true, capabilities: { nativeNetworking: true } }],
    machines: [{ id: "machine", siteId: "site", status: "Ready", health: { status: "Healthy" }, machineCapabilitiesAvailable: true, machineCapabilities: [{ type: "CPU", name: "cpu", count: 1 }] }],
    tenantAccounts: [], instanceTypes: [], allocations: [], ipBlocks: [], vpcs: [], subnets: [], vpcPrefixes: [], operatingSystems: [], instances: [], loadWarnings: []
  };
  const context = { providerAdmin: true, tenantAdmin: true, currentProviderId: "provider", currentTenantId: "tenant", currentTenantOrg: "org" };
  const writes = [];
  let persisted;
  const journal = { steps: {} };
  const add = (collection, body, extra = {}) => {
    const item = { ...structuredClone(body), id: `${collection}-${data[collection].length}`, status: "Ready", ...extra };
    data[collection].push(item);
    writes.push({ collection, body: structuredClone(body), journal: structuredClone(persisted) });
    return item;
  };
  const client = {
    get: async () => {}, getMachine: async () => {}, getInstanceType: async () => {}, getTenantAccount: async () => {}, getIPBlock: async () => {},
    createIPBlock: async (body) => add("ipBlocks", body, { isRoot: true, infrastructureProviderId: "provider" }),
    createTenantAccount: async (body) => add("tenantAccounts", body, { infrastructureProviderId: "provider", status: "Invited" }),
    updateTenantAccount: async (id) => Object.assign(data.tenantAccounts.find((item) => item.id === id), { tenantId: "tenant", status: "Ready" }),
    createInstanceType: async (body) => add("instanceTypes", body),
    createInstanceTypeMachineAssociations: async (id) => { data.machines[0].instanceTypeId = id; },
    createAllocation: async (body) => {
      const allocation = add("allocations", body, { status: "Registered" });
      const ip = allocation.allocationConstraints.find((item) => item.resourceType === "IPBlock");
      if (ip) {
        ip.derivedResourceId = "tenant-block";
        data.ipBlocks.push({ id: ip.derivedResourceId, tenantId: body.tenantId, siteId: body.siteId, prefixLength: 24, protocolVersion: "IPv4", status: "Ready" });
      }
      return allocation;
    },
    createVPC: async (body) => add("vpcs", body, { tenantId: "tenant" }),
    createVPCPrefix: async (body) => add("vpcPrefixes", body, { siteId: "site", tenantId: "tenant" }),
    createOperatingSystem: async (body) => add("operatingSystems", body, { tenantId: "tenant", type: "iPXE" })
  };
  const args = { client, data, context, siteId: "site", journal, save: (value) => { persisted = structuredClone(value); }, refresh: async () => data, intervalMs: 0, maxAttempts: 2 };
  return { data, args, journal, writes, client, persisted: () => persisted };
}

test("preflight rejects incomplete inventory and wrong providers, but permits busy hardware", () => {
  const { data, args } = fixture();
  data.loadWarnings = [{ resource: "allocations", partialCount: 1 }];
  assert.throws(() => preflight(data, args.context, "site"), /complete allocations/);
  data.loadWarnings = [];
  data.sites[0].infrastructureProviderId = "other";
  assert.throws(() => preflight(data, args.context, "site"), /current provider/);
  data.sites[0].infrastructureProviderId = "provider";
  data.machines[0].status = "InUse";
  assert.equal(preflight(data, args.context, "site").machine, undefined);
});

test("prepares resources for canonical Ready, usable hardware with empty health and capabilities", async () => {
  const f = fixture();
  f.data.machines = adaptNICoResources({ machines: [{
    id: "machine", siteId: "site", status: "Ready", instanceId: null, tenantId: null,
    isUsableByTenant: true, machineCapabilities: [],
    health: { source: "aggregate-host-health", observedAt: null, successes: [], alerts: [] }
  }] }).machines;
  assert.equal(f.data.machines[0].health.status, "Healthy");
  assert.equal(preflight(f.data, f.args.context, "site").machine.id, "machine");
  await run(f.args);
  assert.equal(f.journal.complete, true);
  assert.deepEqual(f.data.instanceTypes[0].machineCapabilities, []);
  assert.equal(f.data.allocations.length, 2);
  assert.equal(f.data.vpcs.length, 1);
  assert.equal(f.data.operatingSystems.length, 1);
  assert.equal(f.data.instances.length, 0);
  assert.equal(f.data.machines[0].health.status, "Healthy");
});

test("discovered blank device types are omitted without changing valid capability constraints", async () => {
  const f = fixture();
  const discovered = [
    { type: "Network", name: "MT42822 BlueField-2 integrated ConnectX-6 Dx network controller", vendor: "Mellanox Technologies", count: 1, deviceType: "" },
    { type: "Network", name: "BlueField", count: 1, deviceType: "DPU" },
    { type: "GPU", name: "H100", count: 4, deviceType: "NVLink" },
    { type: "Memory", name: "RAM", capacity: "8192 MB", count: 1, deviceType: "  " },
    { type: "CPU", name: "Neoverse-V2", vendor: "ARM", count: 1, deviceType: null }
  ];
  f.data.machines[0].machineCapabilities = discovered;
  await run(f.args);
  assert.deepEqual(f.writes.find((write) => write.collection === "instanceTypes").body.machineCapabilities, [
    { type: "Network", name: discovered[0].name, vendor: "Mellanox Technologies", count: 1 },
    discovered[1], discovered[2],
    { type: "Memory", name: "RAM", capacity: "8192 MB", count: 1 },
    { type: "CPU", name: "Neoverse-V2", vendor: "ARM", count: 1 }
  ]);
  assert.equal(discovered[0].deviceType, "");
  assert.equal(f.journal.complete, true);
  const count = f.writes.length;
  await run(f.args);
  assert.equal(f.writes.length, count);
});

test("resource preparation does not associate assigned, unhealthy or unavailable machines", async () => {
  for (const override of [
    { isUsableByTenant: false }, { instanceId: "existing-instance" }, { tenantId: "other-tenant" },
    { allocationStatus: "Allocated" }, { isAssigned: true }, { status: "InUse" },
    { health: { status: "Degraded" } }, { health: { status: "Unknown", alertCount: 1 } },
    { isUsableByTenant: null, health: { status: "Unknown" } }
  ]) {
    const f = fixture();
    Object.assign(f.data.machines[0], { isUsableByTenant: true }, override);
    assert.equal(preflight(f.data, f.args.context, "site").machine, undefined, JSON.stringify(override));
    f.client.createInstanceTypeMachineAssociations = async () => assert.fail("Unavailable hardware must not be associated");
    await run(f.args);
    assert.equal(f.data.vpcs.length, 1);
    assert.equal(f.data.operatingSystems.length, 1);
    assert.equal(f.data.instanceTypes.length, 1);
    assert.equal(f.journal.complete, false);
    assert.match(f.journal.waitingForCapacity, /No free/);
  }
});

test("busy hardware does not block prerequisites and resumption reuses prepared resources", async () => {
  const f = fixture();
  f.data.machines[0].status = "InUse";
  let associations = 0;
  f.client.createInstanceTypeMachineAssociations = async (id) => {
    associations += 1;
    f.data.machines[0].instanceTypeId = id;
  };
  await run(f.args);
  assert.equal(f.journal.complete, false);
  assert.match(f.journal.waitingForCapacity, /resources are prepared/);
  assert.equal(f.data.instanceTypes.length, 1);
  assert.equal(f.data.allocations.length, 1);
  assert.equal(f.data.vpcs.length, 1);
  assert.equal(f.data.vpcPrefixes.length, 1);
  assert.equal(f.data.operatingSystems.length, 1);
  assert.equal(associations, 0);
  const writes = f.writes.length;
  await run(f.args);
  assert.equal(f.writes.length, writes);
  f.data.machines[0].status = "Ready";
  await run(f.args);
  assert.equal(f.journal.complete, true);
  assert.equal(f.journal.waitingForCapacity, undefined);
  assert.equal(f.writes.length, writes + 1); // Only the compute reservation remains.
  assert.equal(associations, 1);
  assert.equal(f.data.instances.length, 0);
});

test("a site without discovered machines can prepare network and OS resources", async () => {
  const f = fixture();
  f.data.machines = [];
  await run(f.args);
  assert.equal(f.data.ipBlocks.length, 2);
  assert.equal(f.data.tenantAccounts.length, 1);
  assert.equal(f.data.vpcs.length, 1);
  assert.equal(f.data.operatingSystems.length, 1);
  assert.equal(f.data.instanceTypes.length, 0);
  assert.equal(f.journal.complete, false);
  assert.match(f.journal.waitingForCapacity, /hardware capabilities/);
  const count = f.writes.length;
  await run(f.args);
  assert.equal(f.writes.length, count);
  f.data.instanceTypes.push({ id: "manual-type", siteId: "site", status: "Ready", machineCapabilities: [] });
  await run(f.args);
  assert.equal(f.journal.steps.type.id, "manual-type");
  assert.equal(f.writes.length, count);
  assert.match(f.journal.waitingForCapacity, /No free/);
});

test("reconciles an accepted write with a lost response without repeating POST", async () => {
  const f = fixture();
  const create = f.client.createIPBlock;
  let attempts = 0;
  f.client.createIPBlock = async (body) => { attempts += 1; await create(body); throw new Error("Connection lost"); };
  await assert.rejects(run(f.args), /Connection lost/);
  assert.equal(f.persisted().steps.root.pending, true);
  assert.equal(f.writes[0].journal.steps.root.pending, true);
  await run({ ...f.args, journal: f.persisted() });
  assert.equal(attempts, 1);
  assert.equal(f.data.instances.length, 0);
  assert.equal(f.data.allocations.length, 2);
});

test("an unknown write outcome with no observed resource is never replayed", async () => {
  const f = fixture();
  let attempts = 0;
  f.client.createIPBlock = async () => { attempts += 1; throw new Error("Connection lost"); };
  await assert.rejects(run(f.args), /Connection lost/);
  await assert.rejects(run(f.args), /has not converged/);
  assert.equal(attempts, 1);
  assert.equal(f.data.tenantAccounts.length, 0);
});

test("a denied write stops the chain, preserves resources and can be retried", async () => {
  const f = fixture();
  const create = f.client.createVPC;
  f.client.createVPC = async () => { throw Object.assign(new Error("Forbidden"), { status: 403 }); };
  await assert.rejects(run(f.args), /Forbidden/);
  assert.equal(f.data.allocations.length, 1);
  assert.equal(f.data.operatingSystems.length, 0);
  assert.equal(f.journal.complete, false);
  f.client.createVPC = create;
  await run(f.args);
  assert.equal(f.data.allocations.length, 2);
  assert.equal(f.data.instanceTypes.length, 1);
  assert.equal(f.journal.complete, true);
});

test("a pending resource is polled without creating downstream dependencies", async () => {
  const f = fixture();
  const create = f.client.createInstanceType;
  f.client.createInstanceType = async (body) => Object.assign(await create(body), { status: "Pending" });
  await assert.rejects(run(f.args), /Instance Type has not converged/);
  assert.equal(f.data.allocations.length, 1);
  assert.equal(f.data.operatingSystems.length, 1);
  f.data.instanceTypes[0].status = "Ready";
  await run(f.args);
  assert.equal(f.data.instanceTypes.length, 1);
  assert.equal(f.journal.complete, true);
});

test("changed ownership of a recorded resource blocks resumption", async () => {
  const f = fixture();
  await run(f.args);
  const count = f.writes.length;
  f.data.vpcs[0].tenantId = "someone-else";
  await assert.rejects(run(f.args), /saved resource no longer matches/);
  assert.equal(f.writes.length, count);
  assert.equal(f.journal.complete, false);
});

test("same names and resource counts at another site or tenant do not satisfy setup", async () => {
  const f = fixture();
  f.data.ipBlocks.push({ id: "wrong-root", name: "dsx-demo-overlay-1", isRoot: true, siteId: "elsewhere", protocolVersion: "IPv4", prefixLength: 16, status: "Ready" });
  f.data.vpcs.push({ id: "wrong-vpc", name: "dsx-demo-vpc-1", tenantId: "other", siteId: "site", networkVirtualizationType: "FNN", status: "Ready" });
  f.data.operatingSystems.push({ id: "wrong-os", name: "dsx-demo-local-disk-1", tenantId: "other", type: "iPXE", status: "Ready" });
  const selection = await run(f.args);
  assert.notEqual(f.journal.steps.root.id, "wrong-root");
  assert.notEqual(selection.vpcs, "wrong-vpc");
  assert.notEqual(selection.operatingSystems, "wrong-os");
});

test("unavailable durable storage prevents the first mutation", async () => {
  const f = fixture();
  await assert.rejects(run({ ...f.args, save: () => { throw new Error("Storage unavailable"); } }), /Storage unavailable/);
  assert.equal(f.writes.length, 0);
});


test("an OS from another site and unsupported image boot cannot be selected", async () => {
  const f = fixture();
  f.data.operatingSystems.push({ id: "wrong-site-os", type: "iPXE", tenantId: "tenant", siteIds: ["elsewhere"], status: "Ready" },
    { id: "unsupported-image", type: "Image", tenantId: "tenant", status: "Ready", siteAssociations: [{ siteId: "site", status: "Ready" }] });
  const selection = await run(f.args);
  assert.equal(selection.operatingSystems, "operatingSystems-2");
});

function addNetwork(f, suffix, prefixLength, withAddress = false) {
  const root = { id: `root-${suffix}`, name: `root-${suffix}`, siteId: "site", infrastructureProviderId: "provider", isRoot: true, protocolVersion: "IPv4", prefixLength: 24, status: "Ready" };
  const block = { id: `block-${suffix}`, siteId: "site", tenantId: "tenant", protocolVersion: "IPv4", prefixLength, status: "Ready" };
  const allocation = { id: `network-${suffix}`, name: `network-${suffix}`, siteId: "site", tenantId: "tenant", infrastructureProviderId: "provider", status: "Registered",
    allocationConstraints: [{ resourceType: "IPBlock", resourceTypeId: root.id, constraintValue: prefixLength, constraintType: "OnDemand", derivedResourceId: block.id }] };
  f.data.ipBlocks.push(root, block);
  f.data.allocations.push(allocation);
  if (withAddress) {
    f.data.vpcs.push({ id: `vpc-${suffix}`, name: `vpc-${suffix}`, siteId: "site", tenantId: "tenant", networkVirtualizationType: "FNN", status: "Ready" });
    f.data.vpcPrefixes.push({ id: `prefix-${suffix}`, siteId: "site", tenantId: "tenant", vpcId: `vpc-${suffix}`, ipBlockId: block.id, prefixLength: 29, status: "Ready", usageStats: { availableIPs: 4 } });
  }
  return { root, block, allocation };
}

for (const prefixLength of [29, 30, 31]) {
  test(`reuses a /${prefixLength} allocation and fits the FNN prefix inside it`, async () => {
    const f = fixture();
    const { allocation } = addNetwork(f, "small", prefixLength);
    await run(f.args);
    assert.equal(f.journal.steps.network.id, allocation.id);
    assert.equal(f.data.vpcPrefixes[0].prefixLength, prefixLength);
    assert.equal(f.writes.filter((write) => write.collection === "allocations" && write.body.allocationConstraints[0].resourceType === "IPBlock").length, 0);
  });
}

test("prefers a complete network chain over the first root or an unrelated VPC", async () => {
  const f = fixture();
  addNetwork(f, "first", 29);
  f.data.vpcs.push({ id: "unrelated-vpc", siteId: "site", tenantId: "tenant", networkVirtualizationType: "FNN", status: "Ready" });
  addNetwork(f, "complete", 25, true);
  await run(f.args);
  assert.equal(f.journal.steps.root.id, "root-complete");
  assert.equal(f.journal.steps.network.id, "network-complete");
  assert.equal(f.journal.selection.vpcs, "vpc-complete");
  assert.equal(f.journal.selection.vpcPrefixes, "prefix-complete");
  assert.equal(f.writes.filter((write) => ["ipBlocks", "vpcs", "vpcPrefixes"].includes(write.collection)).length, 0);
});

test("recovers the old saved 409 journal without deleting resources or repeating the rejected allocation", async () => {
  const f = fixture();
  addNetwork(f, "first", 29);
  addNetwork(f, "complete", 25, true);
  f.journal.steps.root = { id: "root-first", state: "Reused", pending: false };
  f.journal.steps.network = { label: "Network allocation", state: "Needs attention", pending: true, name: "dsx-demo-network-allocation-1" };
  f.journal.error = "NICo API POST /proxy/nico-rest/v2/org/example/nico/allocation returned 409";
  await run(f.args);
  assert.equal(f.journal.steps.root.id, "root-complete");
  assert.equal(f.journal.steps.network.id, "network-complete");
  assert.equal(f.journal.complete, true);
  assert.equal(f.writes.filter((write) => write.collection === "allocations" && write.body.allocationConstraints[0].resourceType === "IPBlock").length, 0);
});

test("retains an ambiguous request and completes using an existing network without replaying it", async () => {
  const f = fixture();
  addNetwork(f, "first", 29);
  addNetwork(f, "complete", 25, true);
  f.journal.steps.root = { id: "root-first", state: "Reused", pending: false };
  f.journal.steps.network = { label: "Network allocation", pending: true, name: "lost-request" };
  f.journal.error = "Connection lost";
  await run(f.args);
  assert.equal(f.journal.complete, true);
  assert.equal(f.journal.steps.root.id, "root-complete");
  assert.deepEqual(f.journal.unresolvedRequests, [{ step: "network", name: "lost-request", rootId: "root-first", state: "Outcome unknown" }]);
  await run(f.args);
  assert.equal(f.journal.unresolvedRequests.length, 1);
  assert.equal(f.writes.filter((write) => write.collection === "allocations" && write.body.allocationConstraints[0].resourceType === "IPBlock").length, 0);
});

test("a new 409 preserves the server explanation and records a rejected request", async () => {
  const f = fixture();
  const create = f.client.createAllocation;
  f.client.createAllocation = async (body) => {
    if (body.allocationConstraints[0].resourceType === "IPBlock") throw Object.assign(new Error("Request returned 409"), { status: 409, body: { message: "Requested prefix is unavailable" } });
    return create(body);
  };
  await assert.rejects(run({ ...f.args, describeError: (error) => error.body?.message || error.message }), /returned 409/);
  assert.equal(f.journal.error, "HTTP 409: Requested prefix is unavailable");
  assert.equal(f.journal.steps.network.pending, false);
  assert.equal(f.journal.steps.network.rejectedStatus, 409);
});


test("an accepted allocation still being processed is never bypassed by a ready alternative", async () => {
  const f = fixture();
  const first = addNetwork(f, "first", 29);
  first.allocation.status = "Pending";
  addNetwork(f, "complete", 25, true);
  f.journal.steps.root = { id: "root-first", pending: false };
  f.journal.steps.network = { name: first.allocation.name, pending: true };
  await assert.rejects(run(f.args), /has not converged/);
  assert.equal(f.journal.steps.network.id, first.allocation.id);
  assert.equal(f.journal.steps.root.id, "root-first");
  assert.equal(f.journal.unresolvedRequests, undefined);
});

test("an unknown allocation outcome remains blocked without a complete ready network", async () => {
  const f = fixture();
  addNetwork(f, "first", 29);
  f.journal.steps.root = { id: "root-first", pending: false };
  f.journal.steps.network = { name: "unknown-request", pending: true };
  await assert.rejects(run(f.args), /has not converged/);
  assert.equal(f.journal.steps.root.id, "root-first");
  assert.equal(f.journal.unresolvedRequests, undefined);
  assert.equal(f.writes.filter((write) => write.collection === "allocations" && write.body.allocationConstraints[0].resourceType === "IPBlock").length, 0);
});
