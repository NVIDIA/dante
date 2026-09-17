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
    await expect(page.getByTestId("instance-total")).toHaveAttribute("data-total", /^\d+$/);
    const listTotal = Number(await page.getByTestId("instance-total").getAttribute("data-total"));
    const rows = await page.locator('[data-resource-kind="instance"]').count();
    expect(rows).toBe(listTotal);
    const perspective = page.getByLabel("Operator view");
    const activePerspective = await perspective.count()
      ? await perspective.inputValue()
      : /tenant admin/i.test((await role.textContent()) || "") ? "tenant" : "provider";
    if (activePerspective === "provider") {
      expect(listTotal).toBe(0);
      await expect(page.getByText(/^(The API returned no instance records for this site\.|Instance inventory is unavailable for this site\.)$/)).toBeVisible();
    } else if (activePerspective === "tenant") {
      const authorizedTotal = page.getByText("All authorized instances", { exact: true }).locator("..").locator("strong");
      const tenantStatsTotal = page.getByText("TenantStats total", { exact: true }).locator("..").locator("strong");
      await expect(authorizedTotal).toHaveText(/^\d+$/);
      await expect(tenantStatsTotal).toHaveText(/^\d+$/);
      expect(await authorizedTotal.textContent()).toBe(await tenantStatsTotal.textContent());
      await expect(page.getByText(/Reconciled with TenantStats/)).toBeVisible();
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
  const siteId = await page.getByLabel('Inventory site scope').inputValue();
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
