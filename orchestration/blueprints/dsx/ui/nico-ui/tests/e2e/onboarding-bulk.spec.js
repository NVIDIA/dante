// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";
const { expect, test } = require("./fixtures/nico-api");
const { openMockNICo, navigateTo, workflowDialog, control } = require("./support/ui");

function prepare(nicoApi, nativeNetworking = true) {
  nicoApi.setSession({ role: "provider", organization: "acme-corp", authorizationRoles: ["PROVIDER_ADMIN", "TENANT_ADMIN"], serviceAccountMode: false });
  Object.assign(nicoApi.state.provider, { org: "acme-corp" });
  Object.assign(nicoApi.state.currentTenant, { id: "tenant-a", org: "acme-corp" });
  Object.assign(nicoApi.state.sites.find((site) => site.id === "site-a"), { infrastructureProviderId: "provider-a" });
  nicoApi.state.sites.find((site) => site.id === "site-a").capabilities.nativeNetworking = nativeNetworking;
  const machine = nicoApi.state.machines.find((item) => item.id === "machine-free");
  nicoApi.state.machines = [machine];
  for (const key of ["tenantAccounts", "instanceTypes", "allocations", "ipBlocks", "operatingSystems", "vpcs", "subnets", "vpcPrefixes", "instances", "machineAssociations"]) nicoApi.state[key] = [];
}
const panel = (page) => page.locator(".onboarding-bulk");
const writes = (api) => api.requests.filter((request) => ["POST", "PATCH", "DELETE"].includes(request.method));

for (const fnn of [true, false]) {
  test(`bulk prepares a complete ${fnn ? "FNN" : "Ethernet"} launch and reuses it on retry`, async ({ page, nicoApi }) => {
    prepare(nicoApi, fnn);
    await openMockNICo(page, nicoApi);
    await navigateTo(page, "onboarding");
    await panel(page).getByRole("button", { name: "Create prerequisites" }).click();
    await expect(panel(page).getByRole("button", { name: "Launch prepared instance" })).toBeVisible({ timeout: 20000 });
    expect(nicoApi.state.instances).toHaveLength(0);
    expect(nicoApi.state.instanceTypes).toHaveLength(1);
    expect(nicoApi.state.allocations).toHaveLength(2);
    expect(nicoApi.state.ipBlocks).toHaveLength(2);
    expect(nicoApi.state.vpcs).toHaveLength(1);
    expect(nicoApi.state.operatingSystems).toHaveLength(1);
    expect(writes(nicoApi).some((request) => /expected-machine|infiniband|nvlink/.test(request.path))).toBe(false);
    if (fnn) await page.screenshot({ path: "/tmp/dsx-bulk-onboarding.png", fullPage: false });
    const count = writes(nicoApi).length;
    await page.reload();
    await panel(page).getByRole("button", { name: "Check prerequisites" }).click();
    await expect(panel(page).getByRole("button", { name: "Launch prepared instance" })).toBeVisible();
    expect(writes(nicoApi)).toHaveLength(count);
    await panel(page).getByRole("button", { name: "Launch prepared instance" }).click();
    const dialog = workflowDialog(page, "Create instance");
    await expect(dialog).toBeVisible();
    await expect(control(dialog, "instanceTypeId")).toHaveValue(nicoApi.state.instanceTypes[0].id);
    await expect(control(dialog, "vpcId")).toHaveValue(nicoApi.state.vpcs[0].id);
    await expect(control(dialog, "operatingSystemId")).toHaveValue(nicoApi.state.operatingSystems[0].id);
    if (fnn) await expect(control(dialog, "interfaces")).toHaveValue(new RegExp(nicoApi.state.vpcPrefixes[0].id));
    else await expect(control(dialog, "subnetId")).toHaveValue(nicoApi.state.subnets[0].id);
    expect(nicoApi.state.instances).toHaveLength(0);
    await dialog.getByRole("button", { name: "Launch instance", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect.poll(() => nicoApi.state.instances.length).toBe(1);
    expect(nicoApi.state.instances[0]).toMatchObject({ instanceTypeId: nicoApi.state.instanceTypes[0].id, vpcId: nicoApi.state.vpcs[0].id, operatingSystemId: nicoApi.state.operatingSystems[0].id });
  });
}

test("bulk prepares independent resources before hardware discovery", async ({ page, nicoApi }) => {
  prepare(nicoApi);
  nicoApi.state.machines = [];
  await openMockNICo(page, nicoApi);
  await navigateTo(page, "onboarding");
  await panel(page).getByRole("button", { name: "Create prerequisites" }).click();
  await expect(panel(page).locator("[data-bulk-capacity]")).toContainText("hardware capabilities");
  expect(nicoApi.state.vpcs).toHaveLength(1);
  expect(nicoApi.state.operatingSystems).toHaveLength(1);
  expect(nicoApi.state.instanceTypes).toHaveLength(0);
  await expect(panel(page).getByRole("button", { name: "Check capacity" })).toBeEnabled();
  await expect(panel(page).getByRole("button", { name: "Launch prepared instance" })).toHaveCount(0);
});

test("busy machines allow prerequisite setup and resume safely when a machine becomes free", async ({ page, nicoApi }) => {
  prepare(nicoApi);
  const machine = nicoApi.state.machines[0];
  machine.status = "InUse";
  machine.isUsableByTenant = false;
  await openMockNICo(page, nicoApi);
  await navigateTo(page, "onboarding");
  await panel(page).getByRole("button", { name: "Create prerequisites" }).click();
  await expect(panel(page).locator("[data-bulk-capacity]")).toContainText("resources are prepared");
  expect(nicoApi.state.vpcs).toHaveLength(1);
  expect(nicoApi.state.operatingSystems).toHaveLength(1);
  expect(nicoApi.state.instanceTypes).toHaveLength(1);
  expect(nicoApi.state.machineAssociations).toHaveLength(0);
  expect(nicoApi.state.instances).toHaveLength(0);
  await expect(panel(page).getByRole("button", { name: "Launch prepared instance" })).toHaveCount(0);
  const count = writes(nicoApi).length;
  await page.reload();
  await expect(panel(page).getByRole("button", { name: "Check capacity" })).toBeEnabled();
  let releaseInventory;
  let inventoryRequested;
  const inventoryGate = new Promise((resolve) => { releaseInventory = resolve; });
  const inventoryRead = new Promise((resolve) => { inventoryRequested = resolve; });
  const holdInventory = async (route) => {
    inventoryRequested();
    await inventoryGate;
    await route.fallback();
  };
  await page.route("**/nico/machine?*", holdInventory);
  await panel(page).getByRole("button", { name: "Check capacity" }).click();
  await inventoryRead;
  try {
    await expect(panel(page)).toHaveAttribute("aria-busy", "true");
  } finally {
    releaseInventory();
  }
  await expect(panel(page)).toHaveAttribute("aria-busy", "false");
  await page.unroute("**/nico/machine?*", holdInventory);
  await expect(panel(page).locator("[data-bulk-capacity]")).toBeVisible();
  await expect(panel(page).getByRole("button", { name: "Check capacity" })).toBeEnabled();
  expect(writes(nicoApi)).toHaveLength(count);
  Object.assign(machine, { status: "Ready", isUsableByTenant: true });
  await panel(page).getByRole("button", { name: "Check capacity" }).click();
  await expect(panel(page).getByRole("button", { name: "Launch prepared instance" })).toBeVisible();
  expect(nicoApi.state.vpcs).toHaveLength(1);
  expect(nicoApi.state.operatingSystems).toHaveLength(1);
  expect(nicoApi.state.instanceTypes).toHaveLength(1);
  expect(nicoApi.state.allocations).toHaveLength(2);
  expect(nicoApi.state.instances).toHaveLength(0);
});

test("bulk prepares Data Hall resources without optional health reports or capability constraints", async ({ page, nicoApi }) => {
  prepare(nicoApi);
  Object.assign(nicoApi.state.machines[0], {
    isUsableByTenant: true, machineCapabilities: [],
    health: { source: "aggregate-host-health", observedAt: null, successes: [], alerts: [] }
  });
  await openMockNICo(page, nicoApi);
  await navigateTo(page, "onboarding");
  await page.getByLabel("Operator view").selectOption("tenant");
  await panel(page).getByRole("button", { name: "Create prerequisites" }).click();
  await expect(panel(page).getByRole("button", { name: "Launch prepared instance" })).toBeVisible({ timeout: 20000 });
  expect(nicoApi.state.instanceTypes).toHaveLength(1);
  expect(nicoApi.state.instanceTypes[0].machineCapabilities).toEqual([]);
  expect(nicoApi.state.allocations).toHaveLength(2);
  expect(nicoApi.state.vpcs).toHaveLength(1);
  expect(nicoApi.state.operatingSystems).toHaveLength(1);
  expect(nicoApi.state.instances).toHaveLength(0);
});

test("bulk omits an empty discovered Network device type from the create request", async ({ page, nicoApi }) => {
  prepare(nicoApi, false);
  nicoApi.state.machines[0].machineCapabilities = [
    { type: "Network", name: "MT42822 BlueField-2 integrated ConnectX-6 Dx network controller", vendor: "Mellanox Technologies", count: 1, deviceType: "" },
    { type: "DPU", name: "DPU", count: 5 },
    { type: "Memory", name: "RAM", capacity: "8192 MB", count: 1 },
    { type: "CPU", name: "Neoverse-V2", vendor: "ARM", count: 1 }
  ];
  await openMockNICo(page, nicoApi);
  await navigateTo(page, "onboarding");
  await panel(page).getByRole("button", { name: "Create prerequisites" }).click();
  await expect(panel(page).getByRole("button", { name: "Launch prepared instance" })).toBeVisible({ timeout: 20000 });
  const capabilities = nicoApi.lastRequest("POST", "instance/type").body.machineCapabilities;
  expect(capabilities).toHaveLength(4);
  expect(capabilities[0]).toMatchObject({ type: "Network", vendor: "Mellanox Technologies", count: 1 });
  expect(capabilities[0]).not.toHaveProperty("deviceType");
  expect(nicoApi.state.machines[0].machineCapabilities[0].deviceType).toBe("");
  expect(nicoApi.state.instances).toHaveLength(0);
});

test("bulk requires both admin roles", async ({ page, nicoApi }) => {
  prepare(nicoApi);
  nicoApi.authorizationRoles = ["PROVIDER_ADMIN"];
  await openMockNICo(page, nicoApi);
  await navigateTo(page, "onboarding");
  await expect(panel(page).getByRole("button", { name: "Create prerequisites" })).toBeDisabled();
  await expect(panel(page)).toContainText("Provider admin and Tenant admin access");
  expect(writes(nicoApi)).toHaveLength(0);
});

test("a slow initial refresh shows immediate progress and prevents duplicate clicks", async ({ page, nicoApi }) => {
  prepare(nicoApi);
  await openMockNICo(page, nicoApi);
  await navigateTo(page, "onboarding");
  let release;
  const pending = new Promise((resolve) => { release = resolve; });
  await page.route("**/nico/machine?*", async (route) => {
    await pending;
    await route.fallback();
  });
  await panel(page).getByRole("button", { name: "Create prerequisites" }).click();
  await expect(panel(page).getByRole("button", { name: "Preparing resources…" })).toBeDisabled();
  await expect(panel(page).getByRole("status")).toContainText("Checking current site resources");
  expect(writes(nicoApi)).toHaveLength(0);
  release();
  await expect(panel(page).getByRole("button", { name: "Launch prepared instance" })).toBeVisible();
  expect(nicoApi.state.vpcs).toHaveLength(1);
});


test("retry after a forbidden VPC create preserves earlier resources across reload", async ({ page, nicoApi }) => {
  prepare(nicoApi);
  nicoApi.denials.add("POST vpc");
  await openMockNICo(page, nicoApi);
  await navigateTo(page, "onboarding");
  await panel(page).getByRole("button", { name: "Create prerequisites" }).click();
  await expect(panel(page).getByRole("alert")).toBeVisible();
  expect(nicoApi.state.allocations).toHaveLength(1);
  expect(nicoApi.state.operatingSystems).toHaveLength(0);
  nicoApi.denials.delete("POST vpc");
  await page.reload();
  await panel(page).getByRole("button", { name: "Retry setup" }).click();
  await expect(panel(page).getByRole("button", { name: "Launch prepared instance" })).toBeVisible();
  expect(nicoApi.state.allocations).toHaveLength(2);
  expect(nicoApi.state.instanceTypes).toHaveLength(1);
  expect(nicoApi.state.instances).toHaveLength(0);
});

test("partial inventory blocks bulk creation", async ({ page, nicoApi }) => {
  prepare(nicoApi);
  nicoApi.denials.add("GET allocation");
  await openMockNICo(page, nicoApi);
  await navigateTo(page, "onboarding");
  await expect(panel(page).getByRole("button", { name: "Create prerequisites" })).toBeDisabled();
  await expect(panel(page)).toContainText("Refresh complete allocations inventory");
  expect(writes(nicoApi)).toHaveLength(0);
});

for (const previousError of ["NICo API POST /proxy/nico-rest/v2/org/acme-corp/nico/allocation returned 409", "Network allocation has not converged yet. Progress is saved; retry to check the same resources.", ""]) {
test(`resumes a saved network request after ${previousError.includes("409") ? "conflict" : previousError ? "timeout" : "interrupted polling"}`, async ({ page, nicoApi }) => {
  prepare(nicoApi);
  for (const [suffix, size] of [["first", 29], ["complete", 25]]) {
    nicoApi.state.ipBlocks.push(
      { id: `root-${suffix}`, name: `root-${suffix}`, siteId: "site-a", infrastructureProviderId: "provider-a", tenantId: null, prefix: suffix === "first" ? "10.60.0.0" : "10.61.0.0", prefixLength: 24, protocolVersion: "IPv4", status: "Ready" },
      { id: `block-${suffix}`, name: `block-${suffix}`, siteId: "site-a", infrastructureProviderId: "provider-a", tenantId: "tenant-a", prefix: suffix === "first" ? "10.60.0.0" : "10.61.0.0", prefixLength: size, protocolVersion: "IPv4", status: "Ready" }
    );
    nicoApi.state.allocations.push({ id: `network-${suffix}`, name: `network-${suffix}`, tenantId: "tenant-a", siteId: "site-a", infrastructureProviderId: "provider-a", status: "Registered",
      allocationConstraints: [{ resourceType: "IPBlock", resourceTypeId: `root-${suffix}`, constraintType: "Reserved", constraintValue: size, derivedResourceId: `block-${suffix}` }] });
  }
  nicoApi.state.vpcs.push({ id: "existing-vpc", name: "Existing VPC", siteId: "site-a", tenantId: "tenant-a", networkVirtualizationType: "FNN", status: "Ready" });
  nicoApi.state.vpcPrefixes.push({ id: "existing-prefix", name: "Existing prefix", siteId: "site-a", tenantId: "tenant-a", vpcId: "existing-vpc", ipBlockId: "block-complete", prefix: "10.61.0.0/29", prefixLength: 29, status: "Ready" });
  await openMockNICo(page, nicoApi);
  await navigateTo(page, "onboarding");
  await page.evaluate((previousError) => {
    const client = window.NICO_RUNTIME.nicoClient;
    const key = `nico-onboarding-bulk-v1:${JSON.stringify([client.basePath, client.organization, "provider-a", "tenant-a", "site-a"])}`;
    localStorage.setItem(key, JSON.stringify({ steps: {
      root: { id: "root-first", label: "Provider IP Block", state: "Reused", pending: false },
      network: { label: "Network allocation", name: "dsx-demo-network-allocation-1", pending: true, state: previousError ? "Needs attention" : "Waiting" }
    }, error: previousError }));
  }, previousError);
  await page.reload();
  if (!previousError) {
    await expect(panel(page).locator("[data-bulk-paused]")).toContainText("no requests are running");
    await expect(panel(page).locator(".onboarding-bulk-progress")).not.toContainText("Waiting");
    await expect(panel(page).locator(".onboarding-bulk-progress")).toContainText("Paused");
    expect(writes(nicoApi)).toHaveLength(0);
  }
  await panel(page).getByRole("button", { name: previousError ? "Retry setup" : "Resume setup" }).click();
  await expect(panel(page).getByRole("button", { name: "Launch prepared instance" })).toBeVisible();
  await expect(panel(page)).toContainText("network-complete");
  if (!previousError.includes("409")) await expect(panel(page).locator("[data-bulk-recovery-note]")).toContainText("has not been submitted again");
  expect(nicoApi.state.ipBlocks).toHaveLength(4);
  expect(nicoApi.state.allocations).toHaveLength(3); // Only the missing compute allocation was created.
  expect(nicoApi.state.vpcs).toHaveLength(1);
  expect(nicoApi.state.vpcPrefixes).toHaveLength(1);
  expect(writes(nicoApi).filter((request) => request.path === "allocation" && request.body.allocationConstraints[0].resourceType === "IPBlock")).toHaveLength(0);
  await panel(page).getByRole("button", { name: "Launch prepared instance" }).click();
  const dialog = workflowDialog(page, "Create instance");
  await expect(control(dialog, "vpcId")).toHaveValue("existing-vpc");
  await expect(control(dialog, "interfaces")).toHaveValue(/existing-prefix/);
});

}
