// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
import { test, expect } from "@playwright/test";
for (const automatic of [true, false])
  test(`managed VM request preserves automatic registration choice ${automatic}`, async ({
    page,
  }) => {
    let request: Record<string, unknown> | null = null;
    await page.route("**/api/managed-vms", async (route) => {
      if (route.request().method() === "POST") {
        request = route.request().postDataJSON();
        expect(route.request().headers()["x-dante-vm-token"]).toBe("test-csrf");
        await route.fulfill({
          status: 202,
          json: {
            ...request,
            id: "job-a",
            status: "running",
            stage: "Queued",
            message: "Preparing VM",
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
          },
        });
      } else
        await route.fulfill({
          json: {
            enabled: true,
            active: !!request,
            csrfToken: "test-csrf",
            jobs: request
              ? [
                  {
                    ...request,
                    id: "job-a",
                    status: "running",
                    stage: "Discovering",
                    message: "Waiting for Scout discovery",
                    expectedMachineId: "expected-a",
                    updatedAt: new Date().toISOString(),
                  },
                ]
              : [],
          },
        });
    });
    await page.goto("/#managed-vms");
    await expect(
      page.getByRole("heading", { name: "Managed VMs", exact: true }),
    ).toBeVisible();
    const box = page.getByRole("checkbox", { name: /Automatically add/ });
    await expect(box).toBeChecked();
    if (!automatic) await box.uncheck();
    await page.getByLabel("Name", { exact: true }).fill("vm-cpu-02");
    await page
      .getByRole("button", { name: "Create managed VM", exact: true })
      .click();
    await expect
      .poll(() => request)
      .toEqual({
        name: "vm-cpu-02",
        cpus: 1,
        memoryMiB: 16384,
        registerExpectedMachine: automatic,
      });
    await expect(
      page.getByRole("heading", { name: "vm-cpu-02" }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "VM creation in progress" }),
    ).toBeDisabled();
    await expect(page.getByText("Waiting for Scout discovery")).toBeVisible();
  });
test("a rejected creation remains visible and preserves the form", async ({
  page,
}) => {
  await page.route("**/api/managed-vms", (route) =>
    route.fulfill(
      route.request().method() === "POST"
        ? { status: 409, body: "that VM name is already recorded" }
        : {
            json: {
              enabled: true,
              active: false,
              csrfToken: "test-csrf",
              jobs: [],
            },
          },
    ),
  );
  await page.goto("/#managed-vms");
  await page.getByLabel("Name", { exact: true }).fill("existing-host");
  await page
    .getByRole("button", { name: "Create managed VM", exact: true })
    .click();
  await expect(
    page.getByRole("alert").filter({ hasText: "already recorded" }),
  ).toBeVisible();
  await page.waitForTimeout(3200);
  await expect(
    page.getByRole("alert").filter({ hasText: "already recorded" }),
  ).toBeVisible();
  await expect(page.getByLabel("Name", { exact: true })).toHaveValue(
    "existing-host",
  );
});
test("managed VM page remains usable on a narrow screen", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.route("**/api/managed-vms", (route) =>
    route.fulfill({
      json: { enabled: true, active: false, csrfToken: "test-csrf", jobs: [] },
    }),
  );
  await page.goto("/#managed-vms");
  await expect(
    page.getByRole("heading", { name: "Managed VMs", exact: true }),
  ).toBeVisible();
  await expect(page.getByAltText("Dante")).toBeVisible();
  const tab = page.getByRole("tab", { name: "Managed VMs" });
  await tab.scrollIntoViewIfNeeded();
  const bounds = await tab.boundingBox();
  expect(bounds).not.toBeNull();
  expect(bounds!.x).toBeGreaterThanOrEqual(0);
  expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(390);
  await page.getByLabel("Name", { exact: true }).fill("mobile-host");
  await expect(
    page.getByRole("button", { name: "Create managed VM", exact: true }),
  ).toBeEnabled();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth > innerWidth,
    ),
  ).toBe(false);
});
test("resuming setup keeps the same job and VM identity", async ({ page }) => {
  const job = {
    id: "existing-job",
    name: "paused-host",
    cpus: 4,
    memoryMiB: 16384,
    registerExpectedMachine: true,
    status: "failed",
    stage: "Needs attention",
    message: "BMC startup timed out",
    hostName: "nico-local-host-4",
    updatedAt: new Date().toISOString(),
  };
  let resumed = false;
  await page.route("**/api/managed-vms*", async (route) => {
    if (route.request().method() === "POST") {
      expect(new URL(route.request().url()).searchParams.get("retry")).toBe(
        "existing-job",
      );
      resumed = true;
      await route.fulfill({
        status: 202,
        json: { ...job, status: "running", stage: "Queued" },
      });
    } else
      await route.fulfill({
        json: {
          enabled: true,
          active: resumed,
          csrfToken: "test-csrf",
          jobs: [
            resumed ? { ...job, status: "running", stage: "Queued" } : job,
          ],
        },
      });
  });
  await page.goto("/#managed-vms");
  await page.getByRole("button", { name: "Resume setup" }).click();
  await expect.poll(() => resumed).toBe(true);
  await expect(
    page.getByRole("button", { name: "VM creation in progress" }),
  ).toBeDisabled();
  await expect(page.getByRole("heading", { name: "paused-host" })).toHaveCount(
    1,
  );
});
