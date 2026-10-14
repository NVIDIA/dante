// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect, test } = require("./fixtures/nico-api");
const { navigateTo, openMockNICo } = require("./support/ui");
const command = "ssh -t operator@bastion.example.com '/opt/demo/vm shell demo-host-1'";

function configure(nicoApi) {
  nicoApi.sshAccess = { "site-a": { host: "operator@bastion.example.com", vmCommand: "/opt/demo/vm" } };
  nicoApi.state.expectedMachines.push({ id: "registration-a", name: "demo-host-1", siteId: "site-a", machineId: "machine-a", chassisSerialNumber: "E2E-MACHINE-A" });
}

test("copies the allocated machine command without opening a terminal or making a mutation", async ({ page, context, nicoApi }) => {
  configure(nicoApi);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const sockets = [];
  page.on("websocket", (socket) => sockets.push(socket.url()));
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "instances");
  await page.getByRole("button", { name: "Copy SSH command for alpha-worker-01" }).click();
  await expect(page.locator("#nico-toast")).toContainText("SSH command copied");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(sockets).toEqual([]);
  expect(nicoApi.requests.filter((request) => ["POST", "PUT", "PATCH", "DELETE"].includes(request.method))).toEqual([]);
});

test("offers a selected, readonly command when clipboard access fails", async ({ page, nicoApi }) => {
  configure(nicoApi);
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", { value: { writeText: async () => { throw new Error("denied"); } } });
  });
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "instances");
  const button = page.getByRole("button", { name: "Copy SSH command for alpha-worker-01" });
  await button.click();
  const dialog = page.getByRole("dialog", { name: "SSH · alpha-worker-01" });
  const field = dialog.getByRole("textbox", { name: "SSH command" });
  await expect(field).toHaveValue(command);
  await expect(field).toHaveAttribute("readonly", "");
  expect(await field.evaluate((el) => el.selectionEnd - el.selectionStart)).toBe(command.length);
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(button).toBeFocused();
});

for (const scenario of ["unconfigured", "wrong site", "missing registration", "not Ready", "no machine"]) {
  test(`hides SSH for an instance with ${scenario}`, async ({ page, nicoApi }) => {
    configure(nicoApi);
    const instance = nicoApi.state.instances.find((item) => item.id === "instance-a");
    if (scenario === "unconfigured") nicoApi.sshAccess = {};
    if (scenario === "wrong site") nicoApi.sshAccess = { "site-b": nicoApi.sshAccess["site-a"] };
    if (scenario === "missing registration") nicoApi.state.expectedMachines = [];
    if (scenario === "not Ready") instance.status = "Provisioning";
    if (scenario === "no machine") instance.machineId = null;
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await expect(page.getByRole("button", { name: /Copy SSH command/ })).toHaveCount(0);
  });
}

test("follows a replacement instance's machine allocation instead of its name or previous ID", async ({ page, context, nicoApi }) => {
  configure(nicoApi);
  const instance = nicoApi.state.instances.find((item) => item.id === "instance-a");
  instance.id = "replacement-instance";
  instance.name = "a-different-demo-name";
  nicoApi.state.machines.find((item) => item.id === instance.machineId).instanceId = instance.id;
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "instances");
  await page.getByRole("button", { name: "Copy SSH command for a-different-demo-name" }).click();
  await expect(page.locator("#nico-toast")).toContainText("SSH command copied");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command);
});


test("uses another SSH host and a newly registered VM name without per-machine configuration", async ({ page, context, nicoApi }) => {
  configure(nicoApi);
  nicoApi.sshAccess["site-a"] = { host: "demo@another-host.example.com", vmCommand: "/srv/other-demo/vm", proxyJump: "jump-one,jump-two" };
  nicoApi.state.expectedMachines[0].name = "arbitrary-vm-73";
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "instances");
  await page.getByRole("button", { name: "Copy SSH command for alpha-worker-01" }).click();
  await expect(page.locator("#nico-toast")).toContainText("SSH command copied");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("ssh -t -J jump-one,jump-two demo@another-host.example.com '/srv/other-demo/vm shell arbitrary-vm-73'");
  nicoApi.state.expectedMachines[0].name = "renamed-vm-99";
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await expect(page.getByTestId("instance-total")).toContainText("renamed-vm-99");
  await page.getByRole("button", { name: "Copy SSH command for alpha-worker-01" }).click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toContain("shell renamed-vm-99");
});
