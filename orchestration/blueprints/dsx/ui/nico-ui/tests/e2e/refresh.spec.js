// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect, test } = require("./fixtures/nico-api");
const { control, navigateTo, openMockNICo, resource, workflowAction, workflowDialog } = require("./support/ui");

async function tick(page) {
  await page.clock.fastForward(15001);
}

for (const [view, selector] of [["machines", "#machine-search-v2"], ["platform", "#component-search"]]) {
  test(`${view} filter preserves typing order and caret when editing the query`, async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, view);
    const search = page.locator(selector);
    await search.click();
    // Send real keystrokes: fill() bypasses the per-character rerenders.
    await page.keyboard.type("hello");
    await expect(search).toHaveValue("hello");
    await expect(search).toBeFocused();
    expect(await search.evaluate((element) => element.selectionStart)).toBe(5);

    // Home scrolls the viewport on macOS. Set the starting point explicitly.
    await search.evaluate((element) => element.setSelectionRange(0, 0));
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    await page.keyboard.type("XYZ");
    await expect(search).toHaveValue("heXYZllo");
    expect(await search.evaluate((element) => element.selectionStart)).toBe(5);

    await search.evaluate((element) => element.setSelectionRange(2, 5, "backward"));
    await page.keyboard.insertText("QQ");
    await expect(search).toHaveValue("heQQllo");
    await page.keyboard.press("Backspace");
    await expect(search).toHaveValue("heQllo");
    await page.keyboard.press("Delete");
    await expect(search).toHaveValue("heQlo");
    expect(await search.evaluate((element) => [element.selectionStart, element.selectionEnd])).toEqual([3, 3]);

    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.press("Backspace");
    await expect(search).toHaveValue("");
    await page.keyboard.type("machine");
    await expect(search).toHaveValue("machine");
    if (view === "machines") await expect(resource(page, "machine", "machine-a")).toBeVisible();
    expect(nicoApi.requests.filter((request) => request.method !== "GET")).toHaveLength(0);
  });
}

test("background refresh reconciles external creates, updates and deletes and an open drawer", async ({ page, nicoApi }) => {
  await page.clock.install();
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "network");
  const original = nicoApi.state.vpcs[0];
  nicoApi.state.vpcs.push({ ...original, id: "vpc-external", name: "External VPC" });
  await tick(page);
  await expect(resource(page, "vpc", "vpc-external")).toContainText("External VPC");
  await resource(page, "vpc", "vpc-external").click();
  const drawer = page.getByLabel("Resource detail");
  await expect(drawer).toContainText("External VPC");
  nicoApi.state.vpcs.find((item) => item.id === "vpc-external").name = "Externally updated VPC";
  await tick(page);
  await expect(drawer).toContainText("Externally updated VPC");
  nicoApi.state.vpcs = nicoApi.state.vpcs.filter((item) => item.id !== "vpc-external");
  await tick(page);
  await expect(resource(page, "vpc", "vpc-external")).toHaveCount(0);
  await expect(drawer).toHaveAttribute("aria-hidden", "true");
});

test("background refresh preserves an open workflow and machine filters with input focus", async ({ page, nicoApi }) => {
  await page.clock.install();
  await openMockNICo(page, nicoApi, "provider");
  await page.locator('.nav-item[data-view="machines"]').click();
  const search = page.locator("#machine-search-v2");
  await search.fill("machine");
  await search.evaluate((element) => element.setSelectionRange(2, 4, "backward"));
  nicoApi.state.machines.find((item) => item.id === "machine-a").status = "Maintenance";
  await tick(page);
  await expect(resource(page, "machine", "machine-a")).toContainText("Maintenance");
  await expect(search).toHaveValue("machine");
  await expect(search).toBeFocused();
  expect(await search.evaluate((element) => [element.selectionStart, element.selectionEnd, element.selectionDirection])).toEqual([2, 4, "backward"]);
  await navigateTo(page, "tenants");
  await workflowAction(page, "create-instance-type").click();
  const dialog = workflowDialog(page, "Create instance type");
  await control(dialog, "name").fill("My unfinished type");
  const before = nicoApi.matchingRequests("GET", "site").length;
  await tick(page);
  await expect.poll(() => nicoApi.matchingRequests("GET", "site").length).toBeGreaterThan(before);
  await expect(dialog).toBeVisible();
  await expect(control(dialog, "name")).toHaveValue("My unfinished type");
});

test("background refresh retries failed collections and does not overlap slow requests", async ({ page, nicoApi }) => {
  await page.clock.install();
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "network");
  let attempts = 0;
  let release;
  await page.route("**/nico/vpc?*", async (route) => {
    attempts += 1;
    if (attempts === 1) {
      await new Promise((resolve) => { release = resolve; });
      await route.fulfill({ status: 503, contentType: "application/json", body: '{"message":"Temporary outage"}' });
    } else await route.fallback();
  });
  await tick(page);
  await expect.poll(() => attempts).toBe(1);
  // Cross a refresh interval while the first GET is still inside its 30s deadline.
  await tick(page);
  expect(attempts).toBe(1);
  release();
  await expect(page.getByText("Temporary outage").first()).toBeVisible();
  await tick(page);
  await expect.poll(() => attempts).toBe(2);
  await expect(resource(page, "vpc", "vpc-a")).toBeVisible();
});
