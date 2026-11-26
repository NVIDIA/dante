// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
import { test, expect, type Page } from "@playwright/test";
const profile = {
  id: "onboarding",
  name: "Onboarding Rocky",
  user: "rocky",
  route: "Simulator route",
  siteIds: ["site-a"],
  fingerprint: "SHA256:test-public-fingerprint",
  publicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFixturePublicKey",
  groups: [],
};
async function setup(
  page: Page,
  { authenticate = true, deny = false, multiple = false } = {},
) {
  const requests: Record<string, unknown>[] = [],
    messages: { type: string; data?: string; rows?: number; cols?: number }[] =
      [];
  let closes = 0;
  await page.route("**/api/instance-ssh/**", async (route) => {
    const path = new URL(route.request().url()).pathname.split("/").at(-1);
    if (path === "config")
      return route.fulfill({
        json: {
          csrfToken: "csrf",
          developmentAuth: true,
          connectionProfiles: true,
        },
      });
    if (path === "setup") {
      if (route.request().method() === "POST") {
        expect(route.request().headers()["x-nico-terminal-csrf"]).toBe("csrf");
        requests.push(route.request().postDataJSON());
        return route.fulfill(
          deny
            ? {
                status: 403,
                json: { error: "NICo denied the key association" },
              }
            : {
                json: {
                  keyGroupId: "key-group-a",
                  keyGroupName: "DANTE onboarding",
                },
              },
        );
      }
      return route.fulfill({ json: { profiles: [profile] } });
    }
    if (path === "instances")
      return route.fulfill({
        json: {
          instances: [
            {
              id: "instance-a",
              name: "rocky-onboarding",
              siteId: "site-a",
              address: "7.243.100.1",
              user: "rocky",
              profileId: multiple ? "" : "onboarding",
              profileName: "Onboarding Rocky",
            },
          ],
        },
      });
    if (path === "profiles")
      return route.fulfill({
        json: {
          profiles: multiple
            ? [
                profile,
                {
                  ...profile,
                  id: "bastion",
                  name: "Bastion SSH",
                  route: "SSH bastion",
                },
              ]
            : [profile],
        },
      });
    if (path === "sessions") {
      requests.push(route.request().postDataJSON());
      return route.fulfill({
        status: 201,
        json: {
          ticket: "fixture-ticket",
          websocketPath: "/api/instance-ssh/connect",
          target: { user: "rocky", address: "7.243.100.1" },
        },
      });
    }
    return route.abort();
  });
  await page.routeWebSocket("**/api/instance-ssh/connect", (ws) => {
    ws.onMessage((data) => messages.push(JSON.parse(data.toString())));
    ws.onClose(() => closes++);
    if (authenticate)
      ws.send(
        Buffer.from("\x1b]777;dante-ssh-connected\x07Rocky shell ready\r\n$ "),
      );
  });
  await page.goto("/instance-ssh/");
  await expect(
    page.getByRole("heading", { name: "Connect to your instances" }),
  ).toBeVisible();
  return { requests, messages, closes: () => closes };
}
test("DANTE registers a public key and configures an instance through its API", async ({
  page,
}) => {
  const s = await setup(page);
  await page.getByRole("button", { name: "Register with NICo" }).click();
  await expect(
    page.getByText("Public key registered.", { exact: false }),
  ).toBeVisible();
  expect(s.requests[0]).toEqual({ profileId: "onboarding", siteId: "site-a" });
  await page
    .getByRole("button", { name: "Configure SSH", exact: true })
    .click();
  await expect(
    page.getByText("SSH key group associated.", { exact: false }),
  ).toBeVisible();
  expect(s.requests[1]).toEqual({
    profileId: "onboarding",
    siteId: "site-a",
    instanceId: "instance-a",
  });
  expect(JSON.stringify(s.requests)).not.toContain("PRIVATE");
  await page
    .getByRole("button", { name: "Copy public key", exact: true })
    .click();
});
test("DANTE owns terminal input, resize, disconnect, reconnect and close", async ({
  page,
}) => {
  const s = await setup(page);
  await page.getByRole("button", { name: "Open SSH terminal" }).click();
  const status = page.locator("[data-terminal-status]");
  await expect(status).toHaveText("Connected");
  await page.keyboard.type("hostname");
  await page.keyboard.press("Enter");
  await expect
    .poll(() =>
      s.messages
        .filter((m) => m.type === "input")
        .map((m) => m.data)
        .join(""),
    )
    .toContain("hostname\r");
  await page.getByRole("button", { name: "Ctrl+C", exact: true }).click();
  expect(s.messages.some((m) => m.data === "\x03")).toBeTruthy();
  await page.setViewportSize({ width: 1000, height: 700 });
  await expect
    .poll(() => s.messages.filter((m) => m.type === "resize").length)
    .toBeGreaterThan(1);
  await page.getByRole("button", { name: "Disconnect", exact: true }).click();
  await expect(status).toHaveText("Disconnected");
  await page.getByRole("button", { name: "Reconnect", exact: true }).click();
  await expect(status).toHaveText("Connected");
  await page.getByRole("button", { name: "Close SSH terminal" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect.poll(s.closes).toBe(2);
});
test("unconfirmed SSH remains authenticating and supports early close", async ({
  page,
}) => {
  const s = await setup(page, { authenticate: false });
  await page.getByRole("button", { name: "Open SSH terminal" }).click();
  await expect(page.locator("[data-terminal-status]")).toHaveText(
    "Authenticating…",
  );
  await expect(
    page.getByRole("button", { name: "Ctrl+C", exact: true }),
  ).toBeDisabled();
  await page.getByRole("button", { name: "Close SSH terminal" }).click();
  await expect.poll(s.closes).toBe(1);
});
test("NICo setup denial remains visible and never starts SSH", async ({
  page,
}) => {
  const s = await setup(page, { deny: true });
  await page
    .getByRole("button", { name: "Configure SSH", exact: true })
    .click();
  await expect(page.getByText("NICo denied the key association")).toBeVisible();
  expect(s.requests).toHaveLength(1);
});
test("multiple profiles require explicit selection", async ({ page }) => {
  const s = await setup(page, { multiple: true });
  await page.getByRole("button", { name: "Open SSH terminal" }).click();
  await expect(page.locator("[data-terminal-status]")).toHaveText(
    "Choose profile",
  );
  expect(s.requests).toHaveLength(0);
  await page.getByLabel("SSH connection profile").selectOption("bastion");
  await page.getByRole("button", { name: "Connect", exact: true }).click();
  await expect(page.locator("[data-terminal-status]")).toHaveText("Connected");
  expect(s.requests[0].profileId).toBe("bastion");
});
test("DANTE SSH setup and connected terminal fit mobile", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await setup(page);
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBeTruthy();
  await page.getByRole("button", { name: "Open SSH terminal" }).click();
  await expect(page.locator("[data-terminal-status]")).toHaveText("Connected");
  for (const selector of [
    ".instance-terminal-window",
    ".instance-terminal-footer",
    ".instance-terminal-toolbar",
  ]) {
    const b = await page.locator(selector).boundingBox();
    expect(b!.x).toBeGreaterThanOrEqual(0);
    expect(b!.x + b!.width).toBeLessThanOrEqual(390);
    expect(b!.y + b!.height).toBeLessThanOrEqual(844);
  }
});
