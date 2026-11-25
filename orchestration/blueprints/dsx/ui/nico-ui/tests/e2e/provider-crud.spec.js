// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect, test } = require("./fixtures/nico-api");
const {
  control,
  expectTotal,
  navigateTo,
  openMockNICo,
  resource,
  submit,
  workflowAction,
  workflowDialog
} = require("./support/ui");

async function expectCollectionRefresh(nicoApi, path, previousCount) {
  await expect.poll(() => nicoApi.matchingRequests("GET", path).length).toBeGreaterThan(previousCount);
}

test.describe("provider CRUD workflows", () => {
  test("creates, replaces capabilities on, and deletes a tenant account", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    const initialRefreshes = nicoApi.matchingRequests("GET", "tenant/account").length;

    await workflowAction(page, "create-tenant-account").first().click();
    let dialog = workflowDialog(page, "Create tenant account");
    await control(dialog, "tenantOrg").fill("tenant-e2e-new");
    await submit(dialog, "Create invitation");

    expect(nicoApi.lastRequest("POST", "tenant/account")?.body).toEqual({ tenantOrg: "tenant-e2e-new" });
    await expectCollectionRefresh(nicoApi, "tenant/account", initialRefreshes);
    const account = nicoApi.state.tenantAccounts.find((candidate) => candidate.tenantOrg === "tenant-e2e-new");
    expect(account).toBeTruthy();
    await expectTotal(page, "tenant-account-total", 3);
    await expect(resource(page, "tenant", account.id)).toBeVisible();
    await expect(page.getByLabel("Resource detail").locator(".badge").first()).toHaveText("Invited");

    await workflowAction(page, "edit-tenant-account").click();
    dialog = workflowDialog(page, "Edit tenant account");
    await control(dialog, "defaultTargeted").check();
    await submit(dialog, "Replace capabilities");

    expect(nicoApi.lastRequest("PATCH", `tenant/account/${account.id}`)?.body).toEqual({
      siteCapabilities: [
        { siteIds: [], targetedInstanceCreation: true }
      ]
    });
    await expect(page.getByRole("heading", { name: "tenant-e2e-new" })).toBeVisible();
    await expect(page.getByLabel("Resource detail").getByText(/Account default enabled · 0 site overrides/)).toBeVisible();

    await workflowAction(page, "delete-tenant-account").click();
    dialog = workflowDialog(page, "Delete tenant account");
    await submit(dialog, "Delete tenant account");

    expect(nicoApi.lastRequest("DELETE", `tenant/account/${account.id}`)).toBeTruthy();
    await expectTotal(page, "tenant-account-total", 2);
    await expect(resource(page, "tenant", account.id)).toHaveCount(0);
  });

  test("replaces site capabilities only for an established tenant-site association", async ({ page, nicoApi }) => {
    nicoApi.state.sites.push({
      id: "site-unrelated",
      infrastructureProviderId: "provider-a",
      name: "Unrelated Provider Site",
      displayName: "Unrelated Provider Site",
      status: "Registered",
      isOnline: true,
      capabilities: {},
      created: "2026-08-28T17:00:00Z",
      updated: "2026-08-28T17:00:00Z"
    });
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    await resource(page, "tenant", "account-a").click();
    await workflowAction(page, "edit-tenant-account").click();
    const dialog = workflowDialog(page, "Edit tenant account");
    await expect(control(dialog, "siteCapability.site-unrelated")).toHaveCount(0);
    await control(dialog, "siteCapability.site-a").selectOption("false");
    await submit(dialog, "Replace capabilities");

    expect(nicoApi.lastRequest("PATCH", "tenant/account/account-a")?.body).toEqual({
      siteCapabilities: [
        { siteIds: [], targetedInstanceCreation: false },
        { siteIds: ["site-a"], targetedInstanceCreation: false },
        { siteIds: ["site-disabled"], targetedInstanceCreation: false }
      ]
    });
    await expect(page.getByLabel("Resource detail")).toContainText("Account default disabled · 2 site overrides");
  });

  test("keeps delete available for a stuck resource and stops on a post-delete Error", async ({ page, nicoApi }) => {
    const allocation = nicoApi.state.allocations.find((candidate) => candidate.id === "allocation-a");
    allocation.status = "Pending";
    nicoApi.deletionErrors.add(nicoApi.transitionKey("allocation", allocation.id));
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    await resource(page, "allocation", allocation.id).click();

    await expect(workflowAction(page, "edit-allocation")).toHaveCount(0);
    await expect(workflowAction(page, "delete-allocation")).toBeVisible();
    await workflowAction(page, "delete-allocation").click();
    await submit(workflowDialog(page, "Delete allocation"), "Delete allocation");

    await expect(page.getByRole("status")).toContainText("Allocation reached Error", { timeout: 7_500 });
    await expect(resource(page, "allocation", allocation.id)).toBeVisible();
    await expect(resource(page, "allocation", allocation.id)).toContainText("Error");
    expect(nicoApi.state.allocations.find((candidate) => candidate.id === allocation.id)?.status).toBe("Error");
  });

  test("creates, updates, constrains, navigates, and deletes an allocation", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    const initialRefreshes = nicoApi.matchingRequests("GET", "allocation").length;

    await workflowAction(page, "create-allocation").click();
    let dialog = workflowDialog(page, "Create allocation");
    await control(dialog, "name").fill("E2E burst reservation");
    await control(dialog, "description").fill("Created through Playwright");
    await control(dialog, "tenantId").selectOption("tenant-a");
    await control(dialog, "siteId").selectOption("site-a");
    await expect(control(dialog, "allocationConstraints")).toHaveCount(0);
    const rows = dialog.locator("[data-allocation-constraint-row]");
    await expect(rows).toHaveCount(1);
    const firstRow = rows.nth(0);
    await expect(control(firstRow, "resourceTypeId")).toBeDisabled();
    await control(firstRow, "resourceType").selectOption("InstanceType");
    const resourceSelector = control(firstRow, "resourceTypeId");
    await expect(resourceSelector).toBeEnabled();
    await expect(resourceSelector.locator('option[value="instance-type-a"]')).toContainText("e2e.gpu.small");
    await resourceSelector.selectOption("instance-type-a");
    await control(firstRow, "constraintValue").fill("9");
    await control(dialog, "siteId").selectOption("site-disabled");
    await expect(resourceSelector).toBeDisabled();
    await expect(resourceSelector).toHaveValue("");
    await expect(control(firstRow, "constraintValue")).toHaveValue("");
    await control(dialog, "siteId").selectOption("site-a");
    await control(firstRow, "resourceType").selectOption("IPBlock");
    await expect(resourceSelector.locator('option[value="ip-block-site-a"]')).toContainText("198.51.100.0/24");
    await expect(resourceSelector.locator('option[value="ip-block-derived-tenant-a"]')).toHaveCount(0);
    await expect(resourceSelector.locator('option[value="ip-block-site-disabled"]')).toHaveCount(0);
    await expect(resourceSelector.locator('option[value="ip-block-pending-site-a"]')).toHaveCount(0);
    await expect(resourceSelector.locator('option[value="ip-block-unknown-scope"]')).toHaveCount(0);
    await resourceSelector.selectOption("ip-block-site-a");
    await control(firstRow, "constraintType").selectOption("Reserved");
    await control(firstRow, "constraintValue").fill("28");

    await dialog.getByRole("button", { name: "Add constraint" }).click();
    await expect(rows).toHaveCount(2);
    const secondRow = rows.nth(1);
    await control(secondRow, "resourceType").selectOption("InstanceType");
    await control(secondRow, "resourceTypeId").selectOption("instance-type-a");
    await control(secondRow, "constraintType").selectOption("Reserved");
    await control(secondRow, "constraintValue").fill("3");
    await submit(dialog, "Create allocation");

    expect(nicoApi.lastRequest("POST", "allocation")?.body).toEqual({
      name: "E2E burst reservation",
      tenantId: "tenant-a",
      siteId: "site-a",
      description: "Created through Playwright",
      allocationConstraints: [
        {
          resourceType: "IPBlock",
          resourceTypeId: "ip-block-site-a",
          constraintType: "Reserved",
          constraintValue: 28
        },
        {
          resourceType: "InstanceType",
          resourceTypeId: "instance-type-a",
          constraintType: "Reserved",
          constraintValue: 3
        }
      ]
    });
    await expectCollectionRefresh(nicoApi, "allocation", initialRefreshes);
    const allocation = nicoApi.state.allocations.find((candidate) => candidate.name === "E2E burst reservation");
    const constraint = allocation.allocationConstraints[0];
    await expectTotal(page, "allocation-total", 3);
    await expect(page.getByRole("heading", { name: "E2E burst reservation" })).toBeVisible();
    await expect(page.getByLabel("Resource detail").locator(".badge").first()).toHaveText("Registered");

    await workflowAction(page, "edit-allocation").click();
    dialog = workflowDialog(page, "Edit allocation");
    await control(dialog, "name").fill("E2E steady reservation");
    await control(dialog, "description").fill("Updated through Playwright");
    await submit(dialog, "Save allocation");
    expect(nicoApi.lastRequest("PATCH", `allocation/${allocation.id}`)?.body).toEqual({
      name: "E2E steady reservation",
      description: "Updated through Playwright"
    });
    await expect(page.getByRole("heading", { name: "E2E steady reservation" })).toBeVisible();
    await expect(page.getByLabel("Resource detail").locator(".badge").first()).toHaveText("Registered");

    await page.getByRole("button", { name: "Update IPBlock", exact: true }).click();
    dialog = workflowDialog(page, "Edit allocation constraint");
    await expect(control(dialog, "resource")).toHaveValue(/IP block · Site Alpha public pool · 198\.51\.100\.0\/24 · ip-block-site-a/);
    await expect(dialog.getByLabel("Allocated prefix length")).toBeVisible();
    await control(dialog, "constraintValue").fill("29");
    await submit(dialog, "Update constraint");
    expect(nicoApi.lastRequest("PATCH", `allocation/${allocation.id}/constraint/${constraint.id}`)?.body).toEqual({ constraintValue: 29 });
    await expect(page.getByText(/29 Reserved · IPBlock · ip-block-site-a/)).toBeVisible();

    await page.locator('[data-related-kind="instanceType"][data-related-id="instance-type-a"]').click();
    await expect(page.getByRole("heading", { name: "e2e.gpu.small" })).toBeVisible();
    await navigateTo(page, "tenants");
    await resource(page, "allocation", allocation.id).click();

    await workflowAction(page, "delete-allocation").click();
    dialog = workflowDialog(page, "Delete allocation");
    await submit(dialog, "Delete allocation");
    expect(nicoApi.lastRequest("DELETE", `allocation/${allocation.id}`)).toBeTruthy();
    await expectTotal(page, "allocation-total", 2);
    await expect(resource(page, "allocation", allocation.id)).toHaveCount(0);
  });

  test("instance type forms omit blank device types and preserve valid enums on create and update", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    await workflowAction(page, "create-instance-type").click();
    let dialog = workflowDialog(page, "Create instance type");
    const capabilities = [
      { type: "Network", name: "ConnectX", count: 1, deviceType: "" },
      { type: "Network", name: "BlueField", count: 1, deviceType: "DPU" },
      { type: "GPU", name: "H100", count: 4, deviceType: "NVLink" }
    ];
    const expected = [{ type: "Network", name: "ConnectX", count: 1 }, ...capabilities.slice(1)];
    await control(dialog, "name").fill("e2e.network.capabilities");
    await control(dialog, "siteId").selectOption("site-a");
    await control(dialog, "machineCapabilities").fill(JSON.stringify(capabilities));
    await submit(dialog, "Create instance type");
    expect(nicoApi.lastRequest("POST", "instance/type").body.machineCapabilities).toEqual(expected);
    const instanceType = nicoApi.state.instanceTypes.find((item) => item.name === "e2e.network.capabilities");
    await workflowAction(page, "edit-instance-type").click();
    dialog = workflowDialog(page, "Edit instance type");
    capabilities[0].deviceType = "  ";
    await control(dialog, "machineCapabilities").fill(JSON.stringify(capabilities));
    await submit(dialog, "Save instance type");
    expect(nicoApi.lastRequest("PATCH", `instance/type/${instanceType.id}`).body.machineCapabilities).toEqual(expected);
  });

  test("creates and updates an instance type and manages machine associations", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");

    await workflowAction(page, "create-instance-type").click();
    let dialog = workflowDialog(page, "Create instance type");
    await control(dialog, "name").fill("e2e.gpu.large");
    await control(dialog, "description").fill("Created through Playwright");
    await control(dialog, "siteId").selectOption("site-a");
    await control(dialog, "controllerMachineType").fill("gpu-node");
    await control(dialog, "labels").fill('{"tier":"e2e"}');
    await control(dialog, "machineCapabilities").fill('[{"type":"CPU","name":"E2E CPU","frequency":"3.0GHz","count":2}]');
    await submit(dialog, "Create instance type");

    expect(nicoApi.lastRequest("POST", "instance/type")?.body).toEqual({
      name: "e2e.gpu.large",
      siteId: "site-a",
      labels: { tier: "e2e" },
      machineCapabilities: [{ type: "CPU", name: "E2E CPU", frequency: "3.0GHz", count: 2 }],
      description: "Created through Playwright",
      controllerMachineType: "gpu-node"
    });
    const instanceType = nicoApi.state.instanceTypes.find((candidate) => candidate.name === "e2e.gpu.large");
    await expect(page.getByRole("heading", { name: "e2e.gpu.large" })).toBeVisible();
    await expect(page.getByLabel("Resource detail").locator(".badge").first()).toHaveText("Ready");

    await workflowAction(page, "edit-instance-type").click();
    dialog = workflowDialog(page, "Edit instance type");
    await control(dialog, "name").fill("e2e.gpu.xlarge");
    await submit(dialog, "Save instance type");
    expect(nicoApi.lastRequest("PATCH", `instance/type/${instanceType.id}`)?.body).toEqual({
      name: "e2e.gpu.xlarge",
      description: "Created through Playwright",
      labels: { tier: "e2e" },
      machineCapabilities: [{
        type: "CPU",
        name: "E2E CPU",
        frequency: "3.0GHz",
        count: 2,
        cores: 18,
        threads: 36,
        hardwareRevision: "e2e-response-revision",
        inactiveDevices: []
      }]
    });
    await expect(page.getByRole("heading", { name: "e2e.gpu.xlarge" })).toBeVisible();
    await expect(page.getByLabel("Resource detail").locator(".badge").first()).toHaveText("Ready");

    await workflowAction(page, "associate-machines").click();
    dialog = workflowDialog(page, "Associate machines");
    await expect(dialog.locator('[name="machineIds"][value="machine-free"]')).toBeVisible();
    await expect(dialog.locator('[name="machineIds"][value="machine-reset"]')).toBeVisible();
    await expect(dialog.locator('[name="machineIds"][value="machine-a"]')).toHaveCount(0);
    await expect(dialog.locator('[name="machineIds"][value="machine-unhealthy"]')).toHaveCount(0);
    await expect(dialog.locator('[name="machineIds"][value="machine-restricted-free"]')).toHaveCount(0);
    await dialog.locator('[name="machineIds"][value="machine-free"]').check();
    await dialog.locator('[name="machineIds"][value="machine-reset"]').check();
    await submit(dialog, "Associate machines");
    expect(nicoApi.lastRequest("POST", `instance/type/${instanceType.id}/machine`)?.body).toEqual({ machineIds: ["machine-free", "machine-reset"] });
    expect(nicoApi.state.machineAssociations.find((candidate) => candidate.instanceTypeId === instanceType.id && candidate.machineId === "machine-free")).toBeTruthy();
    expect(nicoApi.state.machineAssociations.find((candidate) => candidate.instanceTypeId === instanceType.id && candidate.machineId === "machine-reset")).toBeTruthy();
    await expect(page.locator(".association-list")).toContainText("machine-free");
    await expect(page.locator(".association-list")).toContainText("machine-reset");

    for (const machineId of ["machine-free", "machine-reset"]) {
      await page.locator(`[data-workflow-action="delete-machine-association"][data-secondary-id="${machineId}"]`).click();
      dialog = workflowDialog(page, "Delete machine association");
      await submit(dialog, "Remove association");
      expect(nicoApi.lastRequest("DELETE", `instance/type/${instanceType.id}/machine/${machineId}`)).toBeTruthy();
      await expect(page.getByLabel("Resource detail")).not.toContainText(machineId);
    }
    await expect(page.getByLabel("Resource detail")).toContainText("No machines are associated");

    await workflowAction(page, "delete-instance-type").click();
    dialog = workflowDialog(page, "Delete instance type");
    await submit(dialog, "Delete instance type");
    expect(nicoApi.lastRequest("DELETE", `instance/type/${instanceType.id}`)).toBeTruthy();
    await expect(resource(page, "instanceType", instanceType.id)).toHaveCount(0);
  });

  test("allows association cleanup on an Error instance type", async ({ page, nicoApi }) => {
    const instanceType = nicoApi.state.instanceTypes.find((candidate) => candidate.id === "instance-type-a");
    instanceType.status = "Error";
    nicoApi.state.machineAssociations.push({
      instanceTypeId: instanceType.id,
      machineId: "machine-free",
      created: "2026-08-28T17:00:00Z",
      updated: "2026-08-28T17:00:00Z"
    });
    nicoApi.state.machines.find((machine) => machine.id === "machine-free").instanceTypeId = instanceType.id;
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    await resource(page, "instanceType", instanceType.id).click();

    await expect(workflowAction(page, "edit-instance-type")).toHaveCount(0);
    await expect(workflowAction(page, "associate-machines")).toHaveCount(0);
    const remove = page.locator('[data-workflow-action="delete-machine-association"][data-secondary-id="machine-free"]');
    await expect(remove).toBeVisible();
    await remove.click();
    await submit(workflowDialog(page, "Delete machine association"), "Remove association");

    expect(nicoApi.lastRequest("DELETE", "instance/type/instance-type-a/machine/machine-free")).toBeTruthy();
    await expect(page.getByLabel("Resource detail")).not.toContainText("machine-free");
    await expect(workflowAction(page, "delete-instance-type")).toBeVisible();
  });

  test("fails closed when no known Machine is eligible for association", async ({ page, nicoApi }) => {
    nicoApi.state.machines.find((machine) => machine.id === "machine-free").status = "Maintenance";
    nicoApi.state.machines.find((machine) => machine.id === "machine-reset").status = "Pending";
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    await resource(page, "instanceType", "instance-type-a").click();

    await workflowAction(page, "associate-machines").click();
    const dialog = workflowDialog(page, "Associate machines");
    await expect(control(dialog, "machineIds")).toHaveCount(0);
    await expect(dialog).toContainText("No known Ready or Reset unassociated Machines");
    await expect(dialog.getByRole("button", { name: "Associate machines", exact: true })).toBeDisabled();
    expect(nicoApi.matchingRequests("POST", "instance/type/instance-type-a/machine")).toHaveLength(0);
  });

  test("explains unavailable Machine inventory and never restores manual ID entry", async ({ page, nicoApi }) => {
    nicoApi.denials.add("GET machine");
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    await resource(page, "instanceType", "instance-type-a").click();

    await workflowAction(page, "associate-machines").click();
    const dialog = workflowDialog(page, "Associate machines");
    await expect(control(dialog, "machineIds")).toHaveCount(0);
    await expect(dialog).toContainText("Machine inventory is unavailable for this site");
    await expect(dialog.getByRole("textbox", { name: /machine ids/i })).toHaveCount(0);
    await expect(dialog.getByRole("button", { name: "Associate machines", exact: true })).toBeDisabled();
  });

  test("requires a fresh canonical association inventory before showing Machine choices", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    await resource(page, "instanceType", "instance-type-a").click();
    await expect(workflowAction(page, "associate-machines")).toBeVisible();
    nicoApi.denials.add("GET instance/type/instance-type-a/machine");

    await workflowAction(page, "associate-machines").click();
    await expect(workflowDialog(page, "Associate machines")).toHaveCount(0);
    await expect(page.getByRole("status")).toContainText("Machine associations unavailable");
    expect(nicoApi.matchingRequests("POST", "instance/type/instance-type-a/machine")).toHaveLength(0);
  });

  test("blocks association mutations while an Instance Type update converges", async ({ page, nicoApi }) => {
    nicoApi.instanceTypeUpdateTransitions = [...Array(12).fill("Registering"), "Ready"];
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    await resource(page, "instanceType", "instance-type-a").click();
    const remove = page.locator('[data-workflow-action="delete-machine-association"][data-secondary-id="machine-a"]');
    await expect(remove).toBeVisible();

    await workflowAction(page, "edit-instance-type").click();
    const dialog = workflowDialog(page, "Edit instance type");
    await control(dialog, "name").fill("e2e.gpu.small.updated");
    await submit(dialog, "Save instance type");

    await expect(workflowAction(page, "associate-machines")).toHaveCount(0);
    await expect(remove).toHaveCount(0);
    await expect(page.getByLabel("Resource detail").locator(".badge").first()).toHaveText("Ready", { timeout: 7_500 });
    await expect(workflowAction(page, "associate-machines")).toBeVisible();
    await expect(remove).toBeVisible();
  });
});

test("association picker keeps selections across search and supports keyboard and clear controls", async ({ page, nicoApi }) => {
  nicoApi.state.instanceTypes.find((item) => item.id === "instance-type-a").machineCapabilities = [];
  await openMockNICo(page, nicoApi, "provider");
  await navigateTo(page, "tenants");
  await resource(page, "instanceType", "instance-type-a").click();
  await workflowAction(page, "associate-machines").click();
  const dialog = workflowDialog(page, "Associate machines");
  const search = dialog.getByRole("searchbox", { name: "Search eligible machines" });
  const summary = dialog.locator('[data-machine-selection-summary]');
  const confirm = dialog.getByRole("button", { name: "Associate machines", exact: true });
  await expect(confirm).toBeDisabled();
  await search.fill("machine-free");
  await expect(dialog.getByRole("checkbox")).toHaveCount(1);
  await dialog.getByRole("button", { name: "Select shown", exact: true }).click();
  await expect(summary).toContainText("1 selected");
  await search.press("Enter");
  await expect(dialog).toBeVisible();
  expect(nicoApi.lastRequest("POST", "instance/type/instance-type-a/machine")).toBeFalsy();
  await search.fill("machine-reset");
  await expect(summary).toContainText("1 selected outside this search");
  const reset = dialog.getByRole("checkbox");
  await reset.focus();
  await page.keyboard.press("Space");
  await expect(reset).toBeChecked();
  await expect(summary).toContainText("2 selected");
  await search.fill("no-such-machine");
  await expect(dialog.locator('[data-machine-no-results]')).toBeVisible();
  await expect(summary).toContainText("2 selected outside this search");
  await dialog.getByRole("button", { name: "Clear selection", exact: true }).click();
  await expect(confirm).toBeDisabled();
  await search.fill("machine-reset");
  await dialog.getByRole("checkbox").check();
  await submit(dialog, "Associate machines");
  expect(nicoApi.lastRequest("POST", "instance/type/instance-type-a/machine")?.body).toEqual({ machineIds: ["machine-reset"] });
});

test("onboarding chooses among instance types and submits machines only to the selected target", async ({ page, nicoApi }) => {
  const original = nicoApi.state.instanceTypes[0];
  nicoApi.state.instanceTypes.push(
    { ...original, id: "instance-type-cpu", name: "CPU pool", machineCapabilities: [{ type: "CPU", name: "E2E CPU", frequency: "3.0GHz", count: 2 }] },
    { ...original, id: "instance-type-other-site", name: "Other site pool", siteId: "site-b" },
    { ...original, id: "instance-type-pending", name: "Pending pool", status: "Pending" }
  );
  await openMockNICo(page, nicoApi, "provider");
  await navigateTo(page, "onboarding");
  await page.getByRole("button", { name: "Associate machines", exact: true }).click();
  const dialog = workflowDialog(page, "Associate machines");
  const target = control(dialog, "associationInstanceTypeId");
  const confirm = dialog.getByRole("button", { name: "Associate machines", exact: true });
  await expect(target).toHaveValue("");
  await expect(confirm).toBeDisabled();
  await expect(target.locator('option[value="instance-type-other-site"]')).toHaveCount(0);
  await expect(target.locator('option[value="instance-type-pending"]')).toHaveCount(0);
  await target.selectOption("instance-type-a");
  await dialog.locator('[name="machineIds"][value="machine-free"]').check();
  await expect(confirm).toBeEnabled();
  await target.selectOption("instance-type-cpu");
  await expect(dialog.locator('[name="machineIds"][value="machine-free"]')).not.toBeChecked();
  await expect(confirm).toBeDisabled();
  await expect(dialog.locator('.machine-picker-context')).toContainText("CPU pool");
  await dialog.locator('[name="machineIds"][value="machine-reset"]').check();
  await submit(dialog, "Associate machines");
  expect(nicoApi.lastRequest("POST", "instance/type/instance-type-cpu/machine")?.body).toEqual({ machineIds: ["machine-reset"] });
  expect(nicoApi.matchingRequests("POST", "instance/type/instance-type-a/machine")).toHaveLength(0);
  await expect.poll(() => nicoApi.state.machines.find((machine) => machine.id === "machine-reset")?.instanceTypeId).toBe("instance-type-cpu");
});

test("instance type switching ignores late replies and keeps failed association reads blocked", async ({ page, nicoApi }) => {
  nicoApi.state.instanceTypes.push({ ...nicoApi.state.instanceTypes[0], id: "instance-type-cpu", name: "CPU pool" });
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  await page.route("**/instance/type/instance-type-cpu/machine*", async (route) => {
    await gate;
    await route.fulfill({ status: 503, contentType: "application/json", body: '{"message":"associations unavailable"}' });
  });
  try {
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "onboarding");
    await page.getByRole("button", { name: "Associate machines", exact: true }).click();
    const dialog = workflowDialog(page, "Associate machines");
    const target = control(dialog, "associationInstanceTypeId");
    const confirm = dialog.getByRole("button", { name: "Associate machines", exact: true });
    await target.selectOption("instance-type-cpu");
    await expect(dialog).toContainText("Loading eligible machines");
    await expect(confirm).toBeDisabled();
    await target.selectOption("instance-type-a");
    await dialog.locator('[name="machineIds"][value="machine-free"]').check();
    const reply = page.waitForResponse((response) => response.url().includes('/instance/type/instance-type-cpu/machine'));
    release();
    await (await reply).finished();
    await expect(dialog.locator('.machine-picker-context')).toContainText("e2e.gpu.small");
    await expect(dialog.locator('[name="machineIds"][value="machine-free"]')).toBeChecked();
    await expect(confirm).toBeEnabled();
    await target.selectOption("instance-type-cpu");
    await expect(dialog).toContainText("Machine associations could not be loaded");
    await expect(confirm).toBeDisabled();
    await expect(dialog.locator('[name="machineIds"]')).toHaveCount(0);
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
    expect(nicoApi.requests.filter((request) => request.method !== "GET")).toHaveLength(0);
  } finally { release(); }
});
