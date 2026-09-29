// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect, test } = require("./fixtures/nico-api");
const { resource } = require("./support/ui");

for (const [perspective, view, kind, id] of [
  ["provider", "sites", "site", "site-a"],
  ["provider", "machines", "machine", "machine-a"],
  ["provider", "tenants", "tenant", "account-a"],
  ["provider", "tenants", "allocation", "allocation-a"],
  ["provider", "tenants", "instanceType", "instance-type-a"],
  ["tenant", "instances", "instance", "instance-a"],
  ["tenant", "network", "vpc", "vpc-a"],
  ["tenant", "network", "subnet", "subnet-a"],
  ["tenant", "network", "vpcPrefix", "vpc-prefix-primary-a"],
  ["tenant", "network", "infinibandPartition", "ib-partition-a"],
  ["tenant", "network", "nvLinkLogicalPartition", "nvlink-logical-partition-a"],
  ["tenant", "configuration", "os", "os-a"],
  ["tenant", "configuration", "ssh", "ssh-key-group-a"]
]) {
  test(`opens and reloads a direct ${perspective} ${kind} link`, async ({ page, nicoApi }) => {
    nicoApi.setRole(perspective);
    const hash = `#${perspective}/${view}/${kind}/${id}?site=site-a`;
    await page.goto(`./${hash}`);
    const drawer = page.getByLabel("Resource detail");
    await expect(drawer).toHaveAttribute("aria-hidden", "false");
    await expect(drawer).toContainText(id);
    await expect(page.getByTestId("operator-role")).toContainText(perspective === "provider" ? "Provider" : "Tenant");
    await expect(drawer.getByRole("link", { name: "Link to this resource" })).toHaveAttribute("href", hash);
    await page.reload();
    await expect(drawer).toContainText(id);
    await expect(drawer).toHaveAttribute("aria-hidden", "false");
  });
}

test("a tenant link selects the tenant perspective for a dual-role identity", async ({ page, nicoApi }) => {
  nicoApi.setSession({ role: "provider", organization: "test-org", serviceAccountMode: true });
  nicoApi.state.sites.forEach((site) => { site.infrastructureProviderId = "provider-a"; });
  await page.goto("./#tenant/instances/instance/instance-a?site=site-a");
  await expect(page.getByLabel("Operator view")).toHaveValue("tenant");
  await expect(page.getByLabel("Resource detail")).toContainText("instance-a");
  await expect(page.getByLabel("Resource detail")).not.toContainText("FOREIGN");
  await page.getByLabel("Operator view").selectOption("provider");
  await expect(page).toHaveURL(/#provider\/instances\?site=site-a$/);
  await expect(page.getByLabel("Resource detail")).toHaveAttribute("aria-hidden", "true");
  await page.goBack();
  await expect(page.getByLabel("Operator view")).toHaveValue("tenant");
  await expect(page.getByLabel("Resource detail")).toContainText("instance-a");
});

test("resource navigation, close, back and forward preserve page and site context", async ({ page, nicoApi }) => {
  nicoApi.setRole("provider");
  const allocation = { ...nicoApi.state.allocations[0], id: "allocation-other-site", siteId: "site-disabled", name: "Other site capacity" };
  nicoApi.state.allocations.push(allocation);
  await page.goto("./#provider/tenants/allocation/allocation-other-site?site=site-disabled");
  await expect(page.getByLabel("Inventory site scope")).toHaveValue("site-disabled");
  await expect(page.getByLabel("Resource detail")).toContainText(allocation.name);
  await page.getByRole("button", { name: "Close details" }).click();
  await expect(page).toHaveURL(/#provider\/tenants\?site=site-disabled$/);
  await resource(page, "allocation", allocation.id).click();
  await expect(page).toHaveURL(/\/allocation\/allocation-other-site\?site=site-disabled$/);
  await page.locator('.nav-item[data-view="sites"]').click();
  await expect(page).toHaveURL(/#provider\/sites\?site=site-disabled$/);
  await page.goBack();
  await expect(page.getByLabel("Resource detail")).toContainText(allocation.name);
  await page.goBack();
  await expect(page.getByLabel("Resource detail")).toHaveAttribute("aria-hidden", "true");
  await page.goForward();
  await expect(page.getByLabel("Resource detail")).toContainText(allocation.name);
});

test("unavailable perspectives, foreign resources, wrong sites and malformed URLs never open a detail", async ({ page, nicoApi }) => {
  nicoApi.setRole("tenant");
  for (const hash of [
    "#provider/tenants/tenant/account-secret?site=site-a",
    "#tenant/instances/instance/instance-secret?site=site-a",
    "#tenant/network/vpc/vpc-a?site=site-disabled",
    "#tenant/network/vpc/%E0%A4%A?site=site-a",
    "#tenant/network/vpc/vpc-a?site=site-a&site=site-disabled"
  ]) {
    await page.goto(`./${hash}`);
    await expect(page.getByTestId("route-unavailable")).toBeVisible();
    await expect(page.getByLabel("Resource detail")).toHaveAttribute("aria-hidden", "true");
    await expect(page.locator("#main-content")).not.toContainText("Foreign Secret");
  }
  expect(nicoApi.matchingRequests("GET", "instance/instance-secret")).toHaveLength(0);
  expect(nicoApi.matchingRequests("GET", "tenant/account/account-secret")).toHaveLength(0);
});

test("a missing linked resource appears after an external create and disappears after deletion", async ({ page, nicoApi }) => {
  await page.clock.install();
  nicoApi.setRole("tenant");
  await page.goto("./#tenant/network/vpc/external-link?site=site-a");
  await expect(page.getByTestId("route-unavailable")).toBeVisible();
  nicoApi.state.vpcs.push({ ...nicoApi.state.vpcs[0], id: "external-link", name: "Created outside UI" });
  await page.clock.fastForward(15001);
  await expect(page.getByLabel("Resource detail")).toContainText("Created outside UI");
  nicoApi.state.vpcs = nicoApi.state.vpcs.filter((vpc) => vpc.id !== "external-link");
  await page.clock.fastForward(15001);
  await expect(page.getByTestId("route-unavailable")).toBeVisible();
  await expect(page.getByLabel("Resource detail")).toHaveAttribute("aria-hidden", "true");
  await expect(page).toHaveURL(/\/vpc\/external-link\?site=site-a$/);
});

test("legacy machine and instance links still open resources", async ({ page, nicoApi }) => {
  nicoApi.setRole("tenant");
  await page.goto("./#machines/machine-a");
  await expect(page.getByLabel("Resource detail")).toContainText("machine-a");
  await page.goto("./#instances/instance-a");
  await expect(page.getByLabel("Resource detail")).toContainText("instance-a");
});


test("tenant attached machine links hydrate without list membership and survive reload and refresh", async ({ page, nicoApi }) => {
  await page.clock.install();
  nicoApi.setRole("tenant");
  await page.route("**/nico/machine?*", (route) => route.fulfill({ status: 200, json: [], headers: { "X-Pagination": '{"pageNumber":1,"pageSize":100,"total":0}' } }));
  await page.goto("./#tenant/machines/machine/machine-a?site=site-a");
  const drawer = page.getByLabel("Resource detail");
  await expect(drawer).toHaveAttribute("aria-hidden", "false");
  await expect(drawer).toContainText("machine-a");
  await page.reload();
  await expect(drawer).toHaveAttribute("aria-hidden", "false");
  await expect(drawer).toContainText("machine-a");
  const before = nicoApi.matchingRequests("GET", "machine/machine-a").length;
  await page.clock.fastForward(15001);
  await expect.poll(() => nicoApi.matchingRequests("GET", "machine/machine-a").length).toBeGreaterThan(before);
  await expect(drawer).toHaveAttribute("aria-hidden", "false");
});


test("an explicit site remains selected after its collection temporarily disappears", async ({ page, nicoApi }) => {
  await page.clock.install();
  nicoApi.setRole("provider");
  const sites = [...nicoApi.state.sites];
  nicoApi.state.machines.push({ ...nicoApi.state.machines[0], id: "machine-other-site", controllerMachineId: "machine-other-site", siteId: "site-disabled" });
  await page.goto("./#provider/machines?site=site-disabled");
  await expect(resource(page, "machine", "machine-other-site")).toBeVisible();
  nicoApi.state.sites = sites.filter((site) => site.id !== "site-disabled");
  await page.clock.fastForward(15001);
  await expect(page.getByTestId("route-unavailable")).toBeVisible();
  await expect(resource(page, "machine", "machine-a")).toHaveCount(0);
  nicoApi.state.sites = sites;
  await page.clock.fastForward(15001);
  await expect(page.getByTestId("route-unavailable")).toHaveCount(0);
  await expect(page.getByLabel("Inventory site scope")).toHaveValue("site-disabled");
  await expect(resource(page, "machine", "machine-other-site")).toBeVisible();
  await expect(resource(page, "machine", "machine-a")).toHaveCount(0);
  await expect(page).toHaveURL(/#provider\/machines\?site=site-disabled$/);
});


test("all-sites page links show the aggregate scope in the site selector", async ({ page, nicoApi }) => {
  nicoApi.setRole("provider");
  nicoApi.state.machines.push({ ...nicoApi.state.machines[0], id: "machine-other-site", controllerMachineId: "machine-other-site", siteId: "site-disabled" });
  await page.goto("./#provider/machines?site=all");
  await expect(page.getByLabel("Inventory site scope").locator("option:checked")).toContainText("All returned site scopes");
  await expect(resource(page, "machine", "machine-a")).toBeVisible();
  await expect(resource(page, "machine", "machine-other-site")).toBeVisible();
});
