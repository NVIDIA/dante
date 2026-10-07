// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";
const { expect, test } = require("./fixtures/nico-api");
const { openMockNICo, navigateTo } = require("./support/ui");

function configure(nicoApi) {
  nicoApi.terminalEnabled = true;
  nicoApi.serverAuthEnabled = true;
  nicoApi.sshAccess = { "site-a": { host: "demo@arbitrary-host", vmCommand: "/opt/demo/vm" } };
  nicoApi.state.expectedMachines.push({ id: "registration-a", name: "arbitrary-vm-73", siteId: "site-a", machineId: "machine-a", chassisSerialNumber: "E2E-MACHINE-A" });
}

test("interactive terminal sends keyboard input and resize, then disconnects on close", async ({ page, nicoApi }) => {
  configure(nicoApi);
  const messages = [];
  await page.routeWebSocket("**/terminal", (socket) => {
    socket.onMessage((raw) => {
      const message = JSON.parse(raw);
      messages.push(message);
      if (message.type === "connect") {
        socket.send(JSON.stringify({ type: "ready", message: "Connected as vm" }));
        socket.send(Buffer.from("vm@guest:~$ "));
      }
      if (message.type === "disconnect") socket.close();
    });
  });
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "instances");
  const action = page.getByRole("button", { name: "Open terminal for alpha-worker-01" });
  await action.click();
  const dialog = page.getByRole("dialog", { name: "Terminal · alpha-worker-01" });
  await expect(dialog).toHaveAttribute("data-connection", "connected");
  await expect(dialog.getByRole("status")).toHaveText("Connected as vm");
  await page.keyboard.type("hostname");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Control+c");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeVisible();
  await expect.poll(() => messages.filter((m) => m.type === "input").map((m) => m.data).join("")).toContain("hostname\r\x03\x1b");
  expect(messages[0]).toMatchObject({ type: "connect", instanceId: "instance-a" });
  expect(messages[0]).not.toHaveProperty("host");
  expect(messages[0]).not.toHaveProperty("token");
  const bounds = await dialog.boundingBox();
  const viewport = page.viewportSize();
  expect(Math.abs(bounds.x + bounds.width / 2 - viewport.width / 2)).toBeLessThan(2);
  expect(Math.abs(bounds.y + bounds.height / 2 - viewport.height / 2)).toBeLessThan(2);
  await page.setViewportSize({ width: 900, height: 650 });
  await expect.poll(() => messages.some((m) => m.type === "resize")).toBe(true);
  await dialog.getByRole("button", { name: "Close terminal" }).click();
  await expect(dialog).toHaveCount(0);
  await expect.poll(() => messages.some((m) => m.type === "disconnect")).toBe(true);
  await expect(action).toBeFocused();
  expect(nicoApi.requests.filter((r) => r.method !== "GET")).toHaveLength(0);
});

test("shows an SSH failure and allows a fresh connection", async ({ page, nicoApi }) => {
  configure(nicoApi);
  let attempts = 0;
  await page.routeWebSocket("**/terminal", (socket) => {
    socket.onMessage((raw) => {
      if (JSON.parse(raw).type !== "connect") return;
      attempts += 1;
      socket.send(JSON.stringify(attempts === 1
        ? { type: "error", message: "Guest SSH is not reachable" }
        : { type: "ready", message: "Connected as vm" }));
      if (attempts === 1) socket.close();
    });
  });
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "instances");
  await page.getByRole("button", { name: "Open terminal for alpha-worker-01" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toHaveAttribute("data-connection", "error");
  await expect(dialog.getByRole("status")).toHaveText("Guest SSH is not reachable");
  await dialog.getByRole("button", { name: "Reconnect" }).click();
  await expect(dialog).toHaveAttribute("data-connection", "connected");
  expect(attempts).toBe(2);
  await dialog.getByRole("button", { name: "Close terminal" }).click();
});

for (const condition of ["disabled", "provider", "pending", "wrong-tenant", "unconfigured"]) {
  test(`terminal action is hidden when ${condition}`, async ({ page, nicoApi }) => {
    configure(nicoApi);
    if (condition === "disabled") nicoApi.terminalEnabled = false;
    if (condition === "pending") nicoApi.state.instances[0].status = "Pending";
    if (condition === "wrong-tenant") nicoApi.state.instances.find((item) => item.id === "instance-a").tenantId = "other";
    if (condition === "unconfigured") nicoApi.sshAccess = {};
    await openMockNICo(page, nicoApi, condition === "provider" ? "provider" : "tenant");
    await navigateTo(page, "instances");
    await expect(page.getByRole("button", { name: /Open terminal/ })).toHaveCount(0);
  });
}


test("local VM profile offers a browser terminal and copies a local command", async ({ page, context, nicoApi }) => {
  configure(nicoApi);
  nicoApi.sshAccess["site-a"] = { mode: "local", vmCommand: "/opt/demo/vm" };
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.routeWebSocket("**/terminal", (socket) => {
    socket.onMessage((raw) => {
      if (JSON.parse(raw).type === "connect") socket.send(JSON.stringify({ type: "ready", message: "VM shell started · local VM host" }));
    });
  });
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "instances");
  await page.getByRole("button", { name: "Copy shell command for alpha-worker-01" }).click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("/opt/demo/vm shell arbitrary-vm-73");
  await page.getByRole("button", { name: "Open terminal for alpha-worker-01" }).click();
  await expect(page.getByRole("dialog").getByRole("status")).toHaveText("VM shell started · local VM host");
  await page.evaluate(() => { window.location.hash = "tenant/overview?site=site-a"; });
  await expect(page.getByRole("dialog")).toHaveCount(0);
});
