// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect, test } = require("@playwright/test");
const { navigateTo, resource } = require("./support/ui");

async function openLiveNICo(page, options = {}) {
  const expectedRole = process.env.NICO_UI_E2E_EXPECTED_ROLE || "";
  const roleToken = options.requireTenant
    ? process.env.NICO_UI_E2E_TENANT_TOKEN || (/tenant/i.test(expectedRole) ? process.env.NICO_UI_E2E_TOKEN : "")
    : /provider/i.test(expectedRole)
    ? process.env.NICO_UI_E2E_PROVIDER_TOKEN
    : /tenant/i.test(expectedRole)
      ? process.env.NICO_UI_E2E_TENANT_TOKEN
      : process.env.NICO_UI_E2E_TENANT_TOKEN || process.env.NICO_UI_E2E_PROVIDER_TOKEN;
  const token = options.requireTenant
    ? roleToken || ""
    : process.env.NICO_UI_E2E_TOKEN || roleToken || "";
  if (token) {
    const storageKey = process.env.NICO_UI_E2E_TOKEN_STORAGE_KEY || "nico.jwt";
    await page.addInitScript(({ key, value }) => sessionStorage.setItem(key, value), { key: storageKey, value: token });
  }
  await page.goto("./");
  await expect(page.locator("html")).toHaveAttribute("data-nico-data-mode", "live", { timeout: 30_000 });
  await expect(page.getByRole("heading", { name: "Site overview" })).toBeVisible({ timeout: 30_000 });
  await expect(page.getByText("NICo UI could not load.")).toHaveCount(0);
  const perspective = page.getByLabel("Operator view");
  const desiredPerspective = options.requireTenant || /tenant/i.test(expectedRole)
    ? "tenant" : /provider/i.test(expectedRole) ? "provider" : "";
  if (desiredPerspective && await perspective.count()) await perspective.selectOption(desiredPerspective);
}

test.describe("live Kubernetes-backed NICo UI", () => {
  test.beforeEach(() => {
    test.skip(!process.env.NICO_UI_E2E_BASE_URL, "Set NICO_UI_E2E_BASE_URL to a deployed /nico-ui/ URL");
  });

  test("@live exposes a consistent authorized inventory", async ({ page }) => {
    await openLiveNICo(page);
    await navigateTo(page, "tenants");

    const role = page.getByTestId("operator-role");
    await expect(role).toBeVisible();
    if (process.env.NICO_UI_E2E_EXPECTED_ROLE) {
      const perspective = page.getByLabel("Operator view");
      if (await perspective.count()) {
        await expect(perspective.locator("option:checked")).toHaveText(process.env.NICO_UI_E2E_EXPECTED_ROLE, { ignoreCase: true });
      } else {
        await expect(role).toContainText(process.env.NICO_UI_E2E_EXPECTED_ROLE, { ignoreCase: true });
      }
    }

    for (const testId of ["tenant-account-total", "allocation-total"]) {
      await expect(page.getByTestId(testId)).toHaveAttribute("data-total", /^\d+$/);
    }

    await navigateTo(page, "instances");
    const perspective = page.getByLabel("Operator view");
    const activePerspective = await perspective.count()
      ? await perspective.inputValue()
      : /tenant admin/i.test((await role.textContent()) || "") ? "tenant" : "provider";
    if (activePerspective === "provider") {
      await expect(page.getByRole("heading", { name: "Instances belong to your Tenant view" })).toBeVisible();
      await expect(page.getByTestId("instance-total")).toHaveCount(0);
      await expect(page.locator('[data-resource-kind="instance"]')).toHaveCount(0);
    } else if (activePerspective === "tenant") {
      await expect(page.getByTestId("instance-total")).toHaveAttribute("data-total", /^\d+$/);
      const listTotal = Number(await page.getByTestId("instance-total").getAttribute("data-total"));
      await expect(page.locator('[data-resource-kind="instance"]')).toHaveCount(listTotal);
      const authorizedTotal = await page.evaluate(async () => (await window.NICO_RUNTIME.nicoClient.listAll("instances")).length);
      await navigateTo(page, "tenants");
      const tenantStatsTotal = page.getByText("Instance total", { exact: true }).locator("..").locator("strong");
      await expect(tenantStatsTotal).toHaveText(String(authorizedTotal));
    }
  });

  test("@live does not disclose a configured cross-tenant instance", async ({ page }) => {
    test.skip(!process.env.NICO_UI_E2E_FORBIDDEN_INSTANCE_ID, "Set a known cross-tenant instance ID to validate non-disclosure");
    await openLiveNICo(page, { requireTenant: true });
    const perspective = page.getByLabel("Operator view");
    const tenantAuthorized = await perspective.count()
      ? await perspective.locator('option[value="tenant"]').count() > 0 && await perspective.inputValue() === "tenant"
      : /tenant admin/i.test((await page.getByTestId("operator-role").textContent()) || "");
    test.skip(!tenantAuthorized, "Cross-tenant validation requires an authorized tenant token or DANTE development-auth tenant perspective");
    await navigateTo(page, "instances");

    const forbiddenId = process.env.NICO_UI_E2E_FORBIDDEN_INSTANCE_ID;
    await expect(resource(page, "instance", forbiddenId)).toHaveCount(0);
    await expect(page.getByText(forbiddenId, { exact: false })).toHaveCount(0);

    const result = await page.evaluate(async (instanceId) => {
      try {
        const value = await window.NICO_RUNTIME.nicoClient.getInstance(instanceId);
        return { status: 200, text: JSON.stringify(value) };
      } catch (error) {
        return { status: error.status || 0, text: JSON.stringify(error.body || {}) };
      }
    }, forbiddenId);
    expect([403, 404]).toContain(result.status);
    expect(result.text).not.toContain(forbiddenId);
  });
});

test('@live reconciles hardware inventory with site-scoped Nico REST reads', async ({ page }) => {
  test.skip(!process.env.NICO_UI_E2E_BASE_URL, 'Set NICO_UI_E2E_BASE_URL to a deployed /nico-ui/ URL');
  test.setTimeout(120_000);
  await openLiveNICo(page);
  await navigateTo(page, 'hardware');
  const sites = await page.evaluate(() => window.NICO_RUNTIME.nicoClient.listAll('sites'));
  const siteId = process.env.NICO_UI_E2E_DEVLAB_SITE_ID || sites[0]?.id;
  expect(sites.map(site => site.id), 'A returned site is required for site-scoped inventory reads').toContain(siteId);
  const scope = page.getByLabel('Inventory site scope');
  if (await scope.inputValue() !== siteId) await scope.selectOption(siteId);
  await expect(scope).toHaveValue(siteId);
  const tabs = [
    ['Expected racks', 'expectedRacks'], ['Expected machines', 'expectedMachines'],
    ['Expected switches', 'expectedSwitches'], ['Expected power shelves', 'expectedPowerShelves']
  ];
  for (const [label, resourceName] of tabs) {
    await page.getByRole('tab', { name: label, exact: true }).click();
    const canonical = await page.evaluate(async ({ resourceName, siteId }) => {
      try {
        return { ids: (await window.NICO_RUNTIME.nicoClient.listAll(resourceName, { siteId })).map((record) => record.id) };
      } catch (error) { return { status: error.status, message: error.message }; }
    }, { resourceName, siteId });
    if (canonical.status === 403) {
      await expect(page.locator('#hardware-content [data-hw-action="create"]')).toHaveCount(0);
      continue;
    }
    expect(canonical.status, canonical.message).toBeUndefined();
    await expect(page.getByRole('table', { name: label, exact: true })).toBeVisible({ timeout: 30_000 });
    await expect(page.locator('#hardware-content [role="alert"]')).toHaveCount(0);
    const ids = await page.locator('[data-hw-record]').evaluateAll((rows) => rows.map((row) => row.dataset.hwRecord));
    expect(ids.sort()).toEqual(canonical.ids.sort());
  }
});

test("@live shows the healthy Devlab workshop hosts at their paired site", async ({ page }) => {
  const siteId = process.env.NICO_UI_E2E_DEVLAB_SITE_ID;
  const inventory = process.env.NICO_UI_E2E_DEVLAB_INVENTORY;
  test.skip(!process.env.NICO_UI_E2E_BASE_URL || !siteId || !inventory, "Requires a deployed Devlab site and its prepared inventory");
  test.setTimeout(360_000);
  const fixture = JSON.parse(require("node:fs").readFileSync(inventory, "utf8"));
  const hosts = fixture.filter(record => record.Kind === "expected-machine");
  expect(hosts).toHaveLength(18);
  const dpuSerials = hosts.flatMap(host => {
    expect(host.Desired.fallbackDPUSerialNumbers).toHaveLength(2);
    return host.Desired.fallbackDPUSerialNumbers;
  });
  expect(new Set(dpuSerials).size).toBe(36);
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  await openLiveNICo(page);
  const sites = await page.evaluate(() => window.NICO_RUNTIME.nicoClient.listAll("sites"));
  expect(sites.find(site => site.id === siteId)).toMatchObject({ status: "Registered", isOnline: true });
  const scope = page.getByLabel("Inventory site scope");
  if (await scope.inputValue() !== siteId) await scope.selectOption(siteId);
  await expect(scope).toHaveValue(siteId);
  // Site inventory reaches REST on its own sync interval after Core is Ready.
  const serials = hosts.map(h => h.Desired.chassisSerialNumber).sort();
  let machines;
  await expect.poll(async () => {
    machines = await page.evaluate(siteId => window.NICO_RUNTIME.nicoClient.listAll("machines", { siteId }), siteId);
    return machines.filter(m => ["Ready", "InUse"].includes(m.status)).map(m => m.serialNumber).sort();
  }, { timeout: 300_000, intervals: [2000, 5000, 10000], message: "Workshop machines published as Ready or InUse in site REST inventory" }).toEqual(serials);
  expect(machines.map(m => m.serialNumber).sort()).toEqual(serials);
  await navigateTo(page, "machines");
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  const rows = page.locator('tr[data-detail-kind="machine"]');
  await expect(rows).toHaveCount(hosts.length);
  for (const host of hosts) {
    const machine = machines.find(m => m.serialNumber === host.Desired.chassisSerialNumber);
    expect(machine.siteId).toBe(siteId);
    expect(new Set(machine.associatedDpuMachineIds).size).toBe(2);
    expect(machine.health?.source).toBe("aggregate-host-health");
    expect([null, 0]).toContain(machine.health.alerts === null ? null : machine.health.alerts?.length);
    expect(["Ready", "InUse"]).toContain(machine.status);
    const row = page.locator('tr[data-detail-kind="machine"]').filter({ has: page.getByText(host.Desired.name, { exact: true }) });
    await expect(row).toHaveAttribute("data-detail-id", machine.id);
    await expect(row.locator("td").nth(1).locator(".table-primary")).toHaveText(machine.status);
    await expect(row.locator("td").nth(2)).toContainText(/\bHealthy\b/);
  }
  await navigateTo(page, "hardware");
  for (const [kind, label, identity] of [
    ["expected-rack", "Expected racks", "name"],
    ["expected-machine", "Expected machines", "chassisSerialNumber"],
    ["expected-switch", "Expected switches", "switchSerialNumber"],
    ["expected-power-shelf", "Expected power shelves", "shelfSerialNumber"]
  ]) {
    const records = fixture.filter(record => record.Kind === kind);
    expect(records.length).toBeGreaterThan(0);
    await page.getByRole("tab", { name: label, exact: true }).click();
    const table = page.getByRole("table", { name: label, exact: true });
    await expect(table.locator("tr[data-hw-record]")).toHaveCount(records.length);
    for (const record of records) await expect(table).toContainText(record.Desired[identity]);
  }
  await page.getByRole("navigation", { name: "Infrastructure workspace" })
    .getByRole("button", { name: "Racks & equipment", exact: true }).click();
  const rack = fixture.find(record => record.Kind === "expected-rack").Desired.name;
  const observed = page.getByRole("table", { name: "Observed racks", exact: true });
  const rackRow = observed.locator("tr[data-hw-record]").filter({ hasText: rack });
  await expect(rackRow).toHaveCount(1);
  await rackRow.getByRole("button", { name: /View summary/ }).click();
  const detail = page.getByRole("dialog", { name: "Hardware detail" });
  await expect(detail).toContainText(rack);
  await page.keyboard.press("Escape");
  await navigateTo(page, "platform");
  await expect(page.locator(".notice-time")).toHaveText(/^Live cluster · [1-9]\d* namespaces$/, { timeout: 30_000 });
  await expect(page.getByRole("table", { name: "NICo Kubernetes component inventory" })).toContainText("nico-system");
  expect(errors).toEqual([]);
});
