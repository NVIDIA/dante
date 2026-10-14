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
    await expect(page.getByRole("button", { name: "Open all terminals" })).toHaveCount(0);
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

function configureMany(nicoApi, count) {
  configure(nicoApi);
  const instance = nicoApi.state.instances.find((item) => item.id === "instance-a");
  const machine = nicoApi.state.machines.find((item) => item.id === "machine-a");
  for (let i = 2; i <= count; i += 1) {
    nicoApi.state.instances.push({ ...structuredClone(instance), id: `instance-${i}`, name: `worker-${i}`, machineId: `machine-${i}` });
    nicoApi.state.machines.push({ ...structuredClone(machine), id: `machine-${i}`, controllerMachineId: `machine-${i}`, instanceId: `instance-${i}`, serialNumber: `SERIAL-${i}` });
    nicoApi.state.expectedMachines.push({ id: `registration-${i}`, siteId: "site-a", machineId: `machine-${i}`, chassisSerialNumber: `SERIAL-${i}`, name: `any-vm-${i}` });
  }
  // These records must never turn into terminal connections.
  nicoApi.state.instances.push({ ...structuredClone(instance), id: "pending-instance", status: "Pending" });
  nicoApi.state.instances.push({ ...structuredClone(instance), id: "other-site-instance", siteId: "site-b" });
  nicoApi.state.instances.push({ ...structuredClone(instance), id: "unregistered-instance", machineId: "no-registration" });
}

for (const count of [3, 5, 8]) {
  test(`opens ${count} independent terminals in a responsive grid and closes every session`, async ({ page, nicoApi }) => {
    configureMany(nicoApi, count);
    const connections = [];
    await page.routeWebSocket("**/terminal", (socket) => {
      const connection = { socket, messages: [], closed: false };
      connections.push(connection);
      socket.onMessage((raw) => {
        const message = JSON.parse(raw);
        connection.messages.push(message);
        if (message.type === "connect") {
          connection.id = message.instanceId;
          socket.send(JSON.stringify({ type: "ready", message: "Connected as vm" }));
          socket.send(Buffer.from(`${message.instanceId}:~$ `));
        }
        if (message.type === "disconnect") { connection.closed = true; socket.close(); }
      });
    });
    await page.setViewportSize({ width: 1600, height: 1000 });
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    const action = page.getByRole("button", { name: "Open all terminals" });
    await action.click();
    const dialog = page.getByRole("dialog", { name: "Instance terminals" });
    const panes = dialog.locator(".instance-terminal-pane");
    await expect(dialog.locator('[data-connection="connected"]')).toHaveCount(count);
    expect(connections.map((item) => item.id).sort()).toEqual(["instance-a", ...Array.from({ length: count - 1 }, (_, i) => `instance-${i + 2}`)].sort());
    const first = await panes.nth(0).boundingBox();
    const second = await panes.nth(1).boundingBox();
    const third = await panes.nth(2).boundingBox();
    expect(Math.abs(first.y - second.y)).toBeLessThan(2);
    expect(second.x).toBeGreaterThan(first.x + first.width);
    expect(third.y).toBeGreaterThan(first.y + first.height);
    expect(first.height).toBeGreaterThanOrEqual(320);
    const grid = dialog.locator(".instance-terminal-grid");
    expect(await grid.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    if (count > 3) expect(await grid.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);

    // Input only goes to the focused pane, including a pane reached by scrolling.
    const last = panes.last();
    await last.locator(".xterm-helper-textarea").focus();
    await page.keyboard.type("hostname");
    await page.keyboard.press("Enter");
    await expect.poll(() => connections.find((item) => item.id === `instance-${count}`).messages.filter((m) => m.type === "input").map((m) => m.data).join("")).toBe("hostname\r");
    expect(connections.filter((item) => item.id !== `instance-${count}`).every((item) => !item.messages.some((m) => m.type === "input"))).toBe(true);

    await page.setViewportSize({ width: 650, height: 800 });
    await expect.poll(async () => {
      const a = await panes.nth(0).boundingBox();
      const b = await panes.nth(1).boundingBox();
      return Math.abs(a.x - b.x) < 2 && b.y >= a.y + a.height;
    }).toBe(true);
    await expect.poll(() => connections.some((item) => item.messages.some((m) => m.type === "resize"))).toBe(true);
    await last.getByRole("button", { name: "Close terminal", exact: true }).click();
    await expect(panes).toHaveCount(count - 1);
    await expect.poll(() => connections.filter((item) => item.closed).length).toBe(1);
    await dialog.getByRole("button", { name: "Close all terminals" }).click();
    await expect(dialog).toHaveCount(0);
    await expect.poll(() => connections.every((item) => item.closed)).toBe(true);
    await expect(action).toBeFocused();
    expect(nicoApi.requests.filter((r) => r.method !== "GET")).toHaveLength(0);
  });
}

test("grid isolates failures and reconnects; late connections preserve focus and navigation closes all", async ({ page, nicoApi }) => {
  configureMany(nicoApi, 3);
  const connections = [];
  await page.routeWebSocket("**/terminal", (socket) => {
    const connection = { socket, closed: false };
    connections.push(connection);
    socket.onMessage((raw) => {
      const message = JSON.parse(raw);
      if (message.type === "connect") {
        connection.id = message.instanceId;
        if (message.instanceId === "instance-2" && connections.filter((item) => item.id === "instance-2").length === 1) {
          socket.send(JSON.stringify({ type: "error", message: "Guest SSH is not reachable" }));
          connection.closed = true;
          socket.close();
        } else if (message.instanceId !== "instance-3") {
          socket.send(JSON.stringify({ type: "ready", message: "Connected" }));
        }
      }
      if (message.type === "disconnect") { connection.closed = true; socket.close(); }
    });
  });
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "instances");
  await page.getByRole("button", { name: "Open all terminals" }).click();
  const dialog = page.getByRole("dialog");
  const first = dialog.locator('[data-instance-id="instance-a"]');
  const failed = dialog.locator('[data-instance-id="instance-2"]');
  await expect(first).toHaveAttribute("data-connection", "connected");
  await expect(failed).toHaveAttribute("data-connection", "error");
  await expect(failed.getByRole("status")).toHaveText("Guest SSH is not reachable");
  await failed.getByRole("button", { name: "Reconnect" }).click();
  await expect(failed).toHaveAttribute("data-connection", "connected");
  connections.find((item) => item.id === "instance-3").socket.send(JSON.stringify({ type: "ready", message: "Connected later" }));
  await expect(dialog.locator('[data-connection="connected"]')).toHaveCount(3);
  await expect(failed.locator(".xterm-helper-textarea")).toBeFocused();
  expect(connections.filter((item) => item.id === "instance-a")).toHaveLength(1);
  await page.evaluate(() => { window.location.hash = "tenant/overview?site=site-a"; });
  await expect(dialog).toHaveCount(0);
  await expect.poll(() => connections.every((item) => item.closed)).toBe(true);
});
