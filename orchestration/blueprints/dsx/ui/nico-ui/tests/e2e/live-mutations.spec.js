// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect, test } = require("@playwright/test");
const {
  control,
  expectTotal,
  navigateTo,
  resource,
  submit,
  verifyBatchInstance,
  workflowAction,
  workflowDialog
} = require("./support/ui");

const requiredProviderVariables = [
  "NICO_UI_E2E_SITE_ID",
  "NICO_UI_E2E_TENANT_ID",
  "NICO_UI_E2E_INSTANCE_TYPE_ID",
  "NICO_UI_E2E_UNASSIGNED_MACHINE_ID",
  "NICO_UI_E2E_INVITABLE_TENANT_ORG",
  "NICO_UI_E2E_DISPOSABLE_CAPACITY_UNITS",
  "NICO_UI_E2E_NAME_PREFIX"
];
const requiredTenantVariables = [
  "NICO_UI_E2E_SITE_ID",
  "NICO_UI_E2E_TENANT_ID",
  "NICO_UI_E2E_INSTANCE_TYPE_ID",
  "NICO_UI_E2E_VPC_ID",
  "NICO_UI_E2E_OPERATING_SYSTEM_ID",
  "NICO_UI_E2E_SUBNET_ID",
  "NICO_UI_E2E_DISPOSABLE_CAPACITY_UNITS",
  "NICO_UI_E2E_NAME_PREFIX"
];

test.describe.configure({ mode: "serial", retries: 0 });

function requireLiveMutationEnvironment(required) {
  test.skip(process.env.NICO_UI_E2E_ALLOW_MUTATIONS !== "1", "Live mutation tests require NICO_UI_E2E_ALLOW_MUTATIONS=1");
  test.skip(!process.env.NICO_UI_E2E_BASE_URL, "Set NICO_UI_E2E_BASE_URL to the deployed /nico-ui/ URL");
  const missing = required.filter((name) => !process.env[name]);
  test.skip(missing.length > 0, `Missing disposable live-test inputs: ${missing.join(", ")}`);
  const prefix = process.env.NICO_UI_E2E_NAME_PREFIX || "";
  if (!/^e2e-[a-z0-9][a-z0-9-]*$/.test(prefix)) {
    throw new Error("NICO_UI_E2E_NAME_PREFIX must begin with e2e- and contain only lowercase letters, numbers, and hyphens");
  }
  const capacityUnits = Number(process.env.NICO_UI_E2E_DISPOSABLE_CAPACITY_UNITS);
  if (!Number.isInteger(capacityUnits) || capacityUnits < 2) {
    throw new Error("NICO_UI_E2E_DISPOSABLE_CAPACITY_UNITS must declare at least 2 disposable instance-type capacity units");
  }
}

async function openLiveNICo(page, token, desiredPerspective) {
  if (token) {
    const storageKey = process.env.NICO_UI_E2E_TOKEN_STORAGE_KEY || "nico.jwt";
    await page.addInitScript(({ key, value }) => sessionStorage.setItem(key, value), { key: storageKey, value: token });
  }
  await page.goto("./");
  await expect(page.locator("html")).toHaveAttribute("data-nico-data-mode", "live", { timeout: 30_000 });
  await expect(page.getByRole("heading", { name: "Site overview" })).toBeVisible({ timeout: 30_000 });
  await expect(page.getByText("NICo UI could not load.")).toHaveCount(0);
  const perspective = page.getByLabel("Operator view");
  if (desiredPerspective && await perspective.count()) {
    await perspective.selectOption(desiredPerspective);
    await expect(perspective).toHaveValue(desiredPerspective);
  }
}

async function selectSite(page, siteId) {
  const selector = page.getByLabel("Inventory site scope");
  await expect(selector.locator(`option[value="${siteId}"]`)).toHaveCount(1);
  if (await selector.isEnabled()) await selector.selectOption(siteId);
  else await expect(selector).toHaveValue(siteId);
}

async function closeOpenWorkflowDialogs(page) {
  const visibleDialog = page.locator('[role="dialog"]:visible');
  while (await visibleDialog.count()) {
    const dialog = visibleDialog.last();
    const dismiss = dialog.getByRole("button", { name: /^(Cancel|Close)$/i }).last();
    if (await dismiss.count()) await dismiss.click();
    else await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden({ timeout: 5_000 });
  }
}

async function withLiveCleanup(page, operation, cleanupSteps) {
  let primaryError = null;
  try {
    await operation();
  } catch (error) {
    primaryError = error;
  }

  const cleanupErrors = [];
  const attempt = async (label, cleanup) => {
    try {
      await cleanup();
    } catch (error) {
      cleanupErrors.push({ label, error });
    }
  };
  await attempt("close an open workflow dialog", () => closeOpenWorkflowDialogs(page));
  let resolvedSteps = [];
  await attempt("prepare cleanup steps", async () => {
    resolvedSteps = typeof cleanupSteps === "function" ? cleanupSteps() : cleanupSteps;
  });
  for (const [label, cleanup] of resolvedSteps) await attempt(label, cleanup);

  if (primaryError) {
    if (cleanupErrors.length) {
      const body = cleanupErrors.map(({ label, error }) => `${label}:\n${error?.stack || String(error)}`).join("\n\n");
      try {
        await test.info().attach("live-cleanup-errors", { body, contentType: "text/plain" });
      } catch {
        // Preserve the workflow failure even if reporting its cleanup diagnostics fails.
      }
    }
    throw primaryError;
  }
  if (cleanupErrors.length) {
    throw new AggregateError(cleanupErrors.map(({ error }) => error),
      `Live cleanup failed: ${cleanupErrors.map(({ label }) => label).join(", ")}`);
  }
}

function waitForMutation(page, method, suffix) {
  return page.waitForResponse((response) => response.request().method() === method
    && new URL(response.url()).pathname.endsWith(`/nico/${suffix}`));
}

async function submitAndReadJSON(page, dialog, submitName, method, suffix) {
  const responsePromise = waitForMutation(page, method, suffix);
  await submit(dialog, submitName);
  const response = await responsePromise;
  expect(response.ok()).toBeTruthy();
  return response.json();
}

function collectionPathForKind(kind) {
  return {
    tenant: "tenant/account",
    allocation: "allocation",
    instanceType: "instance/type",
    instance: "instance"
  }[kind];
}

async function liveApiGet(page, suffix, query = {}) {
  const runtime = await page.evaluate(() => ({
    apiBase: new URL(window.NICO_UI_CONFIG?.nicoApiBasePath || "/proxy/nico-rest/", window.location.href).href,
    organization: window.NICO_UI_CONFIG?.organization || "",
    token: sessionStorage.getItem(window.NICO_UI_CONFIG?.bearerTokenStorageKey || "nico.jwt") || ""
  }));
  const base = runtime.apiBase.endsWith("/") ? runtime.apiBase : `${runtime.apiBase}/`;
  const url = new URL(`v2/org/${encodeURIComponent(runtime.organization)}/nico/${suffix}`, base);
  Object.entries(query).forEach(([key, value]) => url.searchParams.set(key, String(value)));
  const authorization = runtime.token
    ? /^Bearer\s/i.test(runtime.token) ? runtime.token : `Bearer ${runtime.token}`
    : "";
  return page.request.get(url.href, {
    headers: authorization ? { Authorization: authorization } : undefined
  });
}

// A fresh NVL72 instance takes about six minutes to provision on the simulated rack.
const instanceConvergenceTimeout = process.env.NICO_UI_E2E_DEVLAB_SITE_ID ? 450_000 : 180_000;
// Core releases the machine before REST finishes publishing the deletion.
const instanceDeletionTimeout = process.env.NICO_UI_E2E_DEVLAB_SITE_ID ? 720_000 : 180_000;

async function waitForWorkshopBatchCapacity(page, siteId, instanceTypeId) {
  if (!process.env.NICO_UI_E2E_DEVLAB_SITE_ID) return;
  // NICo removes the Instance before its Machine finishes post-configuration checks.
  await expect.poll(async () => {
    const response = await liveApiGet(page, "machine", { siteId, pageSize: 100 });
    expect(response.ok()).toBeTruthy();
    const machines = await response.json();
    return machines.filter((machine) => machine.siteId === siteId && machine.instanceTypeId === instanceTypeId
      && machine.status === "Ready" && !machine.instanceId && !machine.tenantId
      && !(machine.health?.alerts || []).length).length;
  }, {
    message: "Waiting for two healthy, unassigned workshop machines for the batch",
    timeout: instanceDeletionTimeout,
    intervals: [2_000, 5_000, 10_000]
  }).toBeGreaterThanOrEqual(2);
}

async function waitForLiveInstanceReady(page, instanceId, expectedName) {
  await expect.poll(async () => {
    const response = await liveApiGet(page, `instance/${instanceId}`);
    expect(response.ok()).toBeTruthy();
    const instance = await response.json();
    const status = typeof instance?.status === "string"
      ? instance.status : instance?.status?.name || instance?.status?.status || "";
    return { name: instance?.name || "", status };
  }, {
    message: `instance ${instanceId} did not return Ready after its edit`,
    timeout: instanceConvergenceTimeout,
    intervals: [500, 1_000, 2_000]
  }).toEqual({ name: expectedName, status: "Ready" });
}

async function listLiveMachineAssociations(page, instanceTypeId) {
  const items = [];
  for (let pageNumber = 1; pageNumber <= 100; pageNumber += 1) {
    const response = await liveApiGet(page, `instance/type/${instanceTypeId}/machine`, { pageNumber, pageSize: 100 });
    expect(response.ok()).toBeTruthy();
    const body = await response.json();
    const pageItems = Array.isArray(body) ? body : body?.items || [];
    items.push(...pageItems);
    const paginationHeader = response.headers()["x-pagination"];
    const pagination = paginationHeader ? JSON.parse(paginationHeader) : null;
    const total = Number(pagination?.total);
    if ((Number.isFinite(total) && items.length >= total) || pageItems.length < 100) return items;
  }
  throw new Error(`Association pagination exceeded 100 pages for ${instanceTypeId}`);
}

async function waitForResourceGone(page, options) {
  const collectionPath = collectionPathForKind(options.kind);
  if (!collectionPath) throw new Error(`No live collection path is configured for ${options.kind}`);
  await expect.poll(async () => {
    const response = await liveApiGet(page, `${collectionPath}/${options.id}`);
    if (response.status() === 404) return 0;
    expect(response.ok()).toBeTruthy();
    return 1;
  }, {
    message: `${options.kind} ${options.id} remained visible after its accepted deletion`,
    timeout: options.kind === "instance" ? instanceDeletionTimeout : 180_000,
    intervals: [500, 1_000, 2_000]
  }).toBe(0);
  await expect(resource(page, options.kind, options.id)).toHaveCount(0, { timeout: 30_000 });
}

async function waitForMachineAssociationGone(page, instanceTypeId, machineId, siteId) {
  await expect.poll(async () => {
    const items = await listLiveMachineAssociations(page, instanceTypeId);
    return items.filter((association) => association.instanceTypeId === instanceTypeId && association.machineId === machineId).length;
  }, {
    message: `machine ${machineId} remained associated with instance type ${instanceTypeId}`,
    timeout: 180_000,
    intervals: [500, 1_000, 2_000]
  }).toBe(0);
  await expect(page.locator(`[data-workflow-action="delete-machine-association"][data-secondary-id="${machineId}"]`)).toHaveCount(0, { timeout: 30_000 });
}

async function waitForMachineAssociationPresent(page, instanceTypeId, machineId, siteId) {
  await expect.poll(async () => {
    const items = await listLiveMachineAssociations(page, instanceTypeId);
    return items.filter((association) => association.instanceTypeId === instanceTypeId && association.machineId === machineId).length;
  }, {
    message: `machine ${machineId} was not associated with instance type ${instanceTypeId}`,
    timeout: 180_000,
    intervals: [500, 1_000, 2_000]
  }).toBe(1);
  await expect(page.locator(`[data-workflow-action="delete-machine-association"][data-secondary-id="${machineId}"]`)).toHaveCount(1, { timeout: 30_000 });
}

async function deleteResourceThroughUI(page, options) {
  const row = resource(page, options.kind, options.id);
  if (options.kind === "instance") {
    const current = await liveApiGet(page, options.path);
    if (current.status() === 404 || (current.ok() && (await current.json()).status === "Terminating")) {
      await waitForResourceGone(page, options);
      return;
    }
    expect(current.ok()).toBeTruthy();
  }
  if (await row.count() === 0) {
    await waitForResourceGone(page, options);
    return;
  }
  await row.click();
  await workflowAction(page, options.workflow).click();
  const dialog = workflowDialog(page, options.dialog);
  const [response] = await Promise.all([
    waitForMutation(page, "DELETE", options.path),
    submit(dialog, options.submit)
  ]);
  expect(response.ok()).toBeTruthy();
  await waitForResourceGone(page, options);
}

test.describe("live provider mutations", () => {
  test("@live @mutating persists provider CRUD through the deployed NICo API", async ({ page }) => {
    requireLiveMutationEnvironment(requiredProviderVariables);
    test.setTimeout(600_000);

    const siteId = process.env.NICO_UI_E2E_SITE_ID;
    const tenantId = process.env.NICO_UI_E2E_TENANT_ID;
    const existingInstanceTypeId = process.env.NICO_UI_E2E_INSTANCE_TYPE_ID;
    const machineId = process.env.NICO_UI_E2E_UNASSIGNED_MACHINE_ID;
    const runName = `${process.env.NICO_UI_E2E_NAME_PREFIX}-${Date.now().toString(36)}`;
    let accountId = "";
    let allocationId = "";
    let newInstanceTypeId = "";
    let machineAssociated = false;

    await openLiveNICo(page, process.env.NICO_UI_E2E_PROVIDER_TOKEN || process.env.NICO_UI_E2E_TOKEN, "provider");
    await expect(page.getByTestId("operator-role")).toContainText("Provider admin");
    await selectSite(page, siteId);
    await navigateTo(page, "tenants");
    const initialAccountTotal = Number(await page.getByTestId("tenant-account-total").getAttribute("data-total"));
    const initialAllocationTotal = Number(await page.getByTestId("allocation-total").getAttribute("data-total"));

    await withLiveCleanup(page, async () => {
      await workflowAction(page, "create-tenant-account").first().click();
      let dialog = workflowDialog(page, "Create tenant account");
      await control(dialog, "tenantOrg").fill(process.env.NICO_UI_E2E_INVITABLE_TENANT_ORG);
      const account = await submitAndReadJSON(page, dialog, "Create invitation", "POST", "tenant/account");
      accountId = account.id;
      await expect(resource(page, "tenant", accountId)).toBeVisible();
      await expectTotal(page, "tenant-account-total", initialAccountTotal + 1);
      await expect(page.getByLabel("Resource detail")).toContainText("Invited", { timeout: 180_000 });

      await workflowAction(page, "edit-tenant-account").click();
      dialog = workflowDialog(page, "Edit tenant account");
      await control(dialog, "defaultTargeted").check();
      await submitAndReadJSON(page, dialog, "Replace capabilities", "PATCH", `tenant/account/${accountId}`);
      await expect(page.getByLabel("Resource detail")).toContainText("Account default enabled");

      await navigateTo(page, "tenants");
      await workflowAction(page, "create-allocation").click();
      dialog = workflowDialog(page, "Create allocation");
      await control(dialog, "name").fill(`${runName}-allocation`);
      await control(dialog, "tenantId").selectOption(tenantId);
      await control(dialog, "siteId").selectOption(siteId);
      await control(dialog, "resourceType").selectOption("InstanceType");
      await control(dialog, "resourceTypeId").selectOption(existingInstanceTypeId);
      await control(dialog, "constraintType").selectOption("Reserved");
      await control(dialog, "constraintValue").fill("1");
      const allocation = await submitAndReadJSON(page, dialog, "Create allocation", "POST", "allocation");
      allocationId = allocation.id;
      await expect(resource(page, "allocation", allocationId)).toBeVisible();
      await expectTotal(page, "allocation-total", initialAllocationTotal + 1);
      await expect(page.getByLabel("Resource detail")).toContainText("Registered", { timeout: 180_000 });

      await workflowAction(page, "edit-allocation").click();
      dialog = workflowDialog(page, "Edit allocation");
      await control(dialog, "name").fill(`${runName}-allocation-updated`);
      await submitAndReadJSON(page, dialog, "Save allocation", "PATCH", `allocation/${allocationId}`);
      await expect(page.getByRole("heading", { name: `${runName}-allocation-updated` })).toBeVisible();
      await expect(page.getByLabel("Resource detail")).toContainText("Registered", { timeout: 180_000 });

      const constraintId = allocation.allocationConstraints?.[0]?.id;
      if (!constraintId) throw new Error("Live allocation response did not return its constraint ID");
      await workflowAction(page, "edit-allocation-constraint").click();
      dialog = workflowDialog(page, "Edit allocation constraint");
      await control(dialog, "constraintValue").fill("2");
      await submitAndReadJSON(page, dialog, "Update constraint", "PATCH", `allocation/${allocationId}/constraint/${constraintId}`);
      await expect(page.getByLabel("Resource detail")).toContainText("2 Reserved");

      await navigateTo(page, "tenants");
      await workflowAction(page, "create-instance-type").click();
      dialog = workflowDialog(page, "Create instance type");
      await control(dialog, "name").fill(`${runName}.type`);
      await control(dialog, "siteId").selectOption(siteId);
      const instanceType = await submitAndReadJSON(page, dialog, "Create instance type", "POST", "instance/type");
      newInstanceTypeId = instanceType.id;
      await expect(resource(page, "instanceType", newInstanceTypeId)).toBeVisible();
      await expect(page.getByLabel("Resource detail")).toContainText("Ready", { timeout: 180_000 });

      await workflowAction(page, "edit-instance-type").click();
      dialog = workflowDialog(page, "Edit instance type");
      await control(dialog, "name").fill(`${runName}.type.updated`);
      await submitAndReadJSON(page, dialog, "Save instance type", "PATCH", `instance/type/${newInstanceTypeId}`);
      await expect(page.getByRole("heading", { name: `${runName}.type.updated` })).toBeVisible();
      await expect(page.getByLabel("Resource detail")).toContainText("Ready", { timeout: 180_000 });

      await workflowAction(page, "associate-machines").click();
      dialog = workflowDialog(page, "Associate machines");
      await dialog.locator(`[name="machineIds"][value="${machineId}"]`).check();
      await submitAndReadJSON(page, dialog, "Associate machines", "POST", `instance/type/${newInstanceTypeId}/machine`);
      machineAssociated = true;
      await waitForMachineAssociationPresent(page, newInstanceTypeId, machineId, siteId);

      const removeResponse = waitForMutation(page, "DELETE", `instance/type/${newInstanceTypeId}/machine/${machineId}`);
      await page.locator(`[data-workflow-action="delete-machine-association"][data-secondary-id="${machineId}"]`).click();
      dialog = workflowDialog(page, "Delete machine association");
      await submit(dialog, "Remove association");
      expect((await removeResponse).ok()).toBeTruthy();
      await waitForMachineAssociationGone(page, newInstanceTypeId, machineId, siteId);
      machineAssociated = false;

      await navigateTo(page, "tenants");
      await deleteResourceThroughUI(page, { kind: "allocation", id: allocationId, workflow: "delete-allocation", dialog: "Delete allocation", submit: "Delete allocation", path: `allocation/${allocationId}` });
      allocationId = "";
      await deleteResourceThroughUI(page, { kind: "instanceType", id: newInstanceTypeId, workflow: "delete-instance-type", dialog: "Delete instance type", submit: "Delete instance type", path: `instance/type/${newInstanceTypeId}` });
      newInstanceTypeId = "";
      await deleteResourceThroughUI(page, { kind: "tenant", id: accountId, workflow: "delete-tenant-account", dialog: "Delete tenant account", submit: "Delete tenant account", path: `tenant/account/${accountId}` });
      accountId = "";
      await expectTotal(page, "allocation-total", initialAllocationTotal);
      await expectTotal(page, "tenant-account-total", initialAccountTotal);
    }, () => [
      ["open provider inventory", () => navigateTo(page, "tenants")],
      ["remove the machine association", async () => {
        if (machineAssociated && newInstanceTypeId) {
          const type = resource(page, "instanceType", newInstanceTypeId);
          if (await type.count()) {
            await type.click();
            const remove = page.locator(`[data-workflow-action="delete-machine-association"][data-secondary-id="${machineId}"]`);
            if (await remove.count()) {
              await remove.click();
              await submit(workflowDialog(page, "Delete machine association"), "Remove association");
              await waitForMachineAssociationGone(page, newInstanceTypeId, machineId, siteId);
            }
          }
        }
      }],
      ["delete the allocation", async () => {
        if (allocationId) await deleteResourceThroughUI(page, { kind: "allocation", id: allocationId, workflow: "delete-allocation", dialog: "Delete allocation", submit: "Delete allocation", path: `allocation/${allocationId}` });
      }],
      ["delete the instance type", async () => {
        if (newInstanceTypeId) await deleteResourceThroughUI(page, { kind: "instanceType", id: newInstanceTypeId, workflow: "delete-instance-type", dialog: "Delete instance type", submit: "Delete instance type", path: `instance/type/${newInstanceTypeId}` });
      }],
      ["delete the tenant account", async () => {
        if (accountId) await deleteResourceThroughUI(page, { kind: "tenant", id: accountId, workflow: "delete-tenant-account", dialog: "Delete tenant account", submit: "Delete tenant account", path: `tenant/account/${accountId}` });
      }],
      ["reconcile provider totals", async () => {
        await expectTotal(page, "allocation-total", initialAllocationTotal);
        await expectTotal(page, "tenant-account-total", initialAccountTotal);
      }]
    ]);
  });
});

test.describe("live tenant mutations", () => {
  test("@live @mutating persists instance CRUD, batch, and lifecycle convergence", async ({ page }) => {
    requireLiveMutationEnvironment(requiredTenantVariables);
    // Creation, edit, reboot, batch provisioning, three terminations and machine reclaim.
    test.setTimeout(process.env.NICO_UI_E2E_DEVLAB_SITE_ID ? 4 * instanceConvergenceTimeout + 4 * instanceDeletionTimeout + 60_000 : 900_000);

    const siteId = process.env.NICO_UI_E2E_SITE_ID;
    const tenantId = process.env.NICO_UI_E2E_TENANT_ID;
    const instanceTypeId = process.env.NICO_UI_E2E_INSTANCE_TYPE_ID;
    const vpcId = process.env.NICO_UI_E2E_VPC_ID;
    const operatingSystemId = process.env.NICO_UI_E2E_OPERATING_SYSTEM_ID;
    const subnetId = process.env.NICO_UI_E2E_SUBNET_ID;
    const runName = `${process.env.NICO_UI_E2E_NAME_PREFIX}-${Date.now().toString(36)}`;
    const cleanupIds = new Set();

    await openLiveNICo(page, process.env.NICO_UI_E2E_TENANT_TOKEN || process.env.NICO_UI_E2E_TOKEN, "tenant");
    await expect(page.getByTestId("operator-role")).toContainText("Tenant admin");
    await selectSite(page, siteId);
    await navigateTo(page, "instances");
    const initialTotal = Number(await page.getByTestId("instance-total").getAttribute("data-total"));

    await withLiveCleanup(page, async () => {
      await workflowAction(page, "create-instance").click();
      let dialog = workflowDialog(page, "Create instance");
      await control(dialog, "name").fill(`${runName}-instance`);
      await control(dialog, "tenantId").selectOption(tenantId);
      await control(dialog, "siteId").selectOption(siteId);
      await control(dialog, "instanceTypeId").selectOption(instanceTypeId);
      await control(dialog, "vpcId").selectOption(vpcId);
      await control(dialog, "operatingSystemId").selectOption(operatingSystemId);
      await control(dialog, "subnetId").selectOption(subnetId);
      await control(dialog, "labels").fill(`{"e2e-run":"${runName}"}`);
      const instance = await submitAndReadJSON(page, dialog, "Launch instance", "POST", "instance");
      cleanupIds.add(instance.id);
      await expectTotal(page, "instance-total", initialTotal + 1);
      await expect(page.getByRole("heading", { name: `${runName}-instance` })).toBeVisible();
      await expect(page.getByTestId("instance-status-history")).toContainText("Ready", { timeout: instanceConvergenceTimeout });

      await workflowAction(page, "edit-instance").click();
      dialog = workflowDialog(page, "Edit instance");
      await control(dialog, "name").fill(`${runName}-instance-updated`);
      await control(dialog, "labels").fill(`{"e2e-run":"${runName}","revision":"2"}`);
      await submitAndReadJSON(page, dialog, "Save instance", "PATCH", `instance/${instance.id}`);
      await waitForLiveInstanceReady(page, instance.id, `${runName}-instance-updated`);
      await expect(page.getByRole("heading", { name: `${runName}-instance-updated` })).toBeVisible({ timeout: 30_000 });
      await expect(page.getByLabel("Resource detail").locator(".badge").first()).toHaveText("Ready", { timeout: instanceConvergenceTimeout });

      await workflowAction(page, "reboot-instance").click();
      dialog = workflowDialog(page, "Reboot instance");
      await submitAndReadJSON(page, dialog, "Reboot instance", "PATCH", `instance/${instance.id}`);
      await expect(page.getByTestId("instance-status-history")).toContainText("Rebooting", { timeout: 120_000 });
      await expect(page.getByLabel("Resource detail").locator(".badge").first()).toHaveText("Ready", { timeout: instanceConvergenceTimeout });

      await navigateTo(page, "instances");
      await deleteResourceThroughUI(page, { kind: "instance", id: instance.id, workflow: "delete-instance", dialog: "Delete instance", submit: "Terminate instance", path: `instance/${instance.id}` });
      cleanupIds.delete(instance.id);
      await expect(resource(page, "instance", instance.id)).toHaveCount(0, { timeout: instanceConvergenceTimeout });
      await expectTotal(page, "instance-total", initialTotal);

      await waitForWorkshopBatchCapacity(page, siteId, instanceTypeId);
      await workflowAction(page, "batch-create-instances").click();
      dialog = workflowDialog(page, "Create instance batch");
      await control(dialog, "namePrefix").fill(`${runName}-batch`);
      await control(dialog, "count").fill("2");
      if (process.env.NICO_UI_E2E_DEVLAB_SITE_ID) {
        // The workshop reserves two machines without promising a shared NVLink domain.
        await control(dialog, "topologyOptimized").uncheck();
      }
      await control(dialog, "tenantId").selectOption(tenantId);
      await control(dialog, "siteId").selectOption(siteId);
      await control(dialog, "instanceTypeId").selectOption(instanceTypeId);
      await control(dialog, "vpcId").selectOption(vpcId);
      await control(dialog, "operatingSystemId").selectOption(operatingSystemId);
      await control(dialog, "subnetId").selectOption(subnetId);
      const batch = await submitAndReadJSON(page, dialog, "Launch batch", "POST", "instance/batch");
      for (const created of batch) cleanupIds.add(created.id);
      expect(new Set(batch.map((created) => created.id)).size).toBe(2);
      await expectTotal(page, "instance-total", initialTotal + 2);
      for (const created of batch) {
        const expectedStatus = process.env.NICO_UI_E2E_DEVLAB_SITE_ID ? "Ready" : /^(Ready|Error)$/;
        await verifyBatchInstance(page, created, expectedStatus, instanceConvergenceTimeout);
      }

    }, () => [
      ["open tenant instance inventory", () => navigateTo(page, "instances")],
      ...[...cleanupIds].map((id) => [`terminate instance ${id}`, async () => {
        await deleteResourceThroughUI(page, { kind: "instance", id, workflow: "delete-instance", dialog: "Delete instance", submit: "Terminate instance", path: `instance/${id}` });
        await expect(resource(page, "instance", id)).toHaveCount(0, { timeout: instanceConvergenceTimeout });
      }]),
      ["reconcile the original instance total", () => expectTotal(page, "instance-total", initialTotal)],
      ["verify workshop capacity after release", () => waitForWorkshopBatchCapacity(page, siteId, instanceTypeId)]
    ]);
  });
});
