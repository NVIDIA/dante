// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
import { test, expect } from "@playwright/test";
test.beforeEach(async ({ page }) => {
  await page.route("**/api/managed-vms/inventory", route => route.fulfill({json:{machines:[], observedAt:new Date().toISOString()}}));
});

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

test("runtime inventory includes deployment VMs without creation jobs", async ({page}) => {
  await page.route("**/api/managed-vms", route => route.fulfill({json:{enabled:true,active:false,jobs:[]}}));
  await page.route("**/api/managed-vms/inventory", route => route.fulfill({json:{observedAt:new Date().toISOString(), machines:[
    {id:"old-host",name:"nico-local-host-2",role:"host",state:"stopped",cpus:4,memoryMiB:16384,architecture:"aarch64",machineId:"real-host-id",machineStatus:"Ready"},
    {id:"other-host",name:"nico-local-host-1",role:"host",state:"running",cpus:4,memoryMiB:16384,architecture:"aarch64"},
    {id:"bmc",name:"nico-local-host-bmc-2",role:"host-bmc",state:"running",cpus:1,memoryMiB:1024,architecture:"x86_64"}
  ]}}));
  await page.goto("/#managed-vms");
  const table=page.getByRole("table",{name:"Managed VM inventory"});
  await expect(table.getByRole("row")).toHaveCount(4);
  await expect(table.getByRole("row").filter({hasText:"nico-local-host-2"})).toContainText("stopped");
  await expect(table.getByRole("link",{name:"Ready"})).toHaveAttribute("href","/nico-ui/#machines/real-host-id");
  await expect(table.getByRole("row").filter({hasText:"nico-local-host-1"})).toContainText("Not discovered");
  await page.getByLabel("VM role",{exact:true}).selectOption("host");
  await expect(table.getByRole("row")).toHaveCount(3);
  await page.getByLabel("Search VMs",{exact:true}).fill("host-2");
  await expect(table.getByRole("row")).toHaveCount(2);
  await expect(page.getByRole("heading",{name:"Creation activity"})).toBeVisible();
});
test("runtime failure is not presented as an empty inventory", async ({page}) => {
  await page.route("**/api/managed-vms", route => route.fulfill({json:{enabled:true,active:false,jobs:[]}}));
  await page.route("**/api/managed-vms/inventory", route => route.fulfill({status:503,json:{error:"unavailable"}}));
  await page.goto("/#managed-vms");
  await expect(page.getByRole("alert")).toContainText("VM inventory could not be refreshed");
  await expect(page.getByText("Inventory unavailable.",{exact:true})).toBeVisible();
  await expect(page.getByRole("table",{name:"Managed VM inventory"})).toHaveCount(0);
});

test("fixed topology exposes inventory without VM creation", async ({ page }) => {
  await page.route("**/api/managed-vms", route => route.fulfill({ json: { enabled: true, creationEnabled: false, active: false, jobs: [] } }));
  await page.route("**/api/managed-vms/inventory", route => route.fulfill({ json: { observedAt: new Date().toISOString(), machines: [{ id: "host", name: "nico-local-dpf-host-1", role: "host", state: "running", cpus: 2, memoryMiB: 8192, architecture: "aarch64" }] } }));
  await page.goto("/#managed-vms");
  await expect(page.getByRole("table", { name: "Managed VM inventory" })).toContainText("nico-local-dpf-host-1");
  await expect(page.getByText("Host creation is not configured for this workspace.", { exact: false })).toBeVisible();
  await expect(page.getByRole("button", { name: "Create managed VM", exact: true })).toHaveCount(0);
});

test("restored VMs have power controls without launcher jobs", async ({ page }) => {
  let request: Record<string, unknown> | null = null;
  await page.route("**/api/managed-vms", route => route.fulfill({ json: {
    enabled: true, creationEnabled: false, powerEnabled: true, csrfToken: "power-token", jobs: [], powerOperations: [],
  } }));
  await page.route("**/api/managed-vms/inventory", route => route.fulfill({ json: {
    observedAt: new Date().toISOString(), machines: [{ id: "restored-id", name: "restored-host", role: "host", state: "running", cpus: 2, memoryMiB: 8192, architecture: "aarch64" }],
  } }));
  await page.route("**/api/managed-vms/actions", async route => {
    request = route.request().postDataJSON();
    expect(route.request().headers()["x-dante-vm-token"]).toBe("power-token");
    await route.fulfill({ status: 202, json: { ...request, status: "running", message: "Waiting for runtime", updatedAt: new Date().toISOString() } });
  });
  await page.goto("/#managed-vms");
  const row = page.getByRole("row").filter({ hasText: "restored-host" });
  await expect(row.getByRole("button", { name: "Stop restored-host", exact: true })).toBeEnabled();
  page.once("dialog", dialog => dialog.dismiss());
  await row.getByRole("button", { name: "Stop restored-host", exact: true }).click();
  expect(request).toBeNull();
  page.once("dialog", dialog => dialog.accept());
  await row.getByRole("button", { name: "Pause restored-host", exact: true }).click();
  await expect.poll(() => request).toEqual({ machineId: "restored-id", name: "restored-host", action: "pause" });
  await expect(row.getByRole("status")).toContainText("in progress");
  await expect(row.getByRole("button", { name: "Pause restored-host", exact: true })).toBeDisabled();
  await expect(row).toContainText("running");
  await expect(page.getByText("Outside this launcher", { exact: true })).toHaveCount(0);
});

test("VM action rejection preserves the observed power state", async ({ page }) => {
  await page.route("**/api/managed-vms", route => route.fulfill({ json: { enabled: true, creationEnabled: false, powerEnabled: true, csrfToken: "token", jobs: [] } }));
  await page.route("**/api/managed-vms/inventory", route => route.fulfill({ json: { observedAt: new Date().toISOString(), machines: [{ id: "paused-id", name: "paused-host", role: "host", state: "frozen", cpus: 2, memoryMiB: 8192, architecture: "aarch64" }] } }));
  await page.route("**/api/managed-vms/actions", route => route.fulfill({ status: 409, body: "wait for VM creation to finish before changing power" }));
  await page.goto("/#managed-vms");
  await page.getByRole("button", { name: "Resume paused-host", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("wait for VM creation");
  await expect(page.getByRole("row").filter({ hasText: "paused-host" })).toContainText("frozen");
  await expect(page.getByRole("button", { name: "Resume paused-host", exact: true })).toBeEnabled();
});
