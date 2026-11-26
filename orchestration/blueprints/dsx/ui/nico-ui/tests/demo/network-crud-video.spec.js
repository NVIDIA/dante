// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { expect, test } = require("../e2e/fixtures/nico-api");
const {
  control,
  expectTotal,
  navigateTo,
  openMockNICo,
  resource,
  submit,
  workflowAction,
  workflowDialog
} = require("../e2e/support/ui");

const artifactPath = path.resolve(__dirname, "../../artifacts/nico-network-crud-demo.webm");

async function beat(page, milliseconds = 650) {
  await page.waitForTimeout(milliseconds);
}

async function enter(page, locator, value) {
  await locator.click();
  await locator.fill("");
  await locator.pressSequentially(value, { delay: 28 });
  await beat(page, 250);
}

async function choose(page, locator, value) {
  await locator.selectOption(value);
  await beat(page, 450);
}

async function showFixtureDisclosure(page) {
  await page.evaluate(() => {
    const style = document.createElement("style");
    style.textContent = `
      #nico-demo-disclosure {
        position: fixed;
        left: 18px;
        bottom: 18px;
        z-index: 10000;
        padding: 8px 12px;
        border: 1px solid rgba(118, 185, 0, .7);
        border-radius: 999px;
        background: rgba(8, 12, 18, .92);
        color: #e8f5d0;
        box-shadow: 0 8px 28px rgba(0, 0, 0, .35);
        font: 600 12px/1.2 Inter, system-ui, sans-serif;
        letter-spacing: .02em;
        pointer-events: none;
      }
      #nico-demo-intro {
        position: fixed;
        inset: 0;
        z-index: 9999;
        display: grid;
        place-items: center;
        background: rgba(4, 8, 14, .84);
        backdrop-filter: blur(10px);
        transition: opacity .35s ease;
        pointer-events: none;
      }
      #nico-demo-intro > div {
        width: min(660px, calc(100vw - 64px));
        padding: 34px 38px;
        border: 1px solid rgba(118, 185, 0, .55);
        border-radius: 18px;
        background: #101720;
        color: #f4f7fb;
        box-shadow: 0 24px 80px rgba(0, 0, 0, .5);
        font-family: Inter, system-ui, sans-serif;
      }
      #nico-demo-intro h1 { margin: 0 0 12px; font-size: 30px; }
      #nico-demo-intro p { margin: 6px 0; color: #c8d0da; font-size: 17px; line-height: 1.5; }
      #nico-demo-intro strong { color: #a8dd55; }
    `;
    document.head.append(style);

    const disclosure = document.createElement("div");
    disclosure.id = "nico-demo-disclosure";
    disclosure.textContent = "DEMO · Deterministic NICo API fixture · Not live fabric hardware";
    document.body.append(disclosure);

    const intro = document.createElement("div");
    intro.id = "nico-demo-intro";
    intro.innerHTML = `<div>
      <h1>NICo network lifecycle UI</h1>
      <p><strong>Demonstration environment:</strong> deterministic NICo REST fixture.</p>
      <p>VPC, Subnet, FNN VPC Prefix, InfiniBand, and NVLink workflows are exercised through the same UI and HTTP client used by the live dashboard.</p>
      <p>This recording does not represent live fabric hardware.</p>
    </div>`;
    document.body.append(intro);
  });
  await beat(page, 2600);
  await page.evaluate(() => {
    const intro = document.querySelector("#nico-demo-intro");
    if (intro) intro.style.opacity = "0";
  });
  await beat(page, 450);
  await page.evaluate(() => document.querySelector("#nico-demo-intro")?.remove());
}

async function waitForReady(nicoApi, collection, id) {
  await expect.poll(() => nicoApi.state[collection].find((item) => item.id === id)?.status).toBe("Ready");
}

test.afterEach(async ({ page }) => {
  const video = page.video();
  if (!video) return;
  await page.close();
  fs.mkdirSync(path.dirname(artifactPath), { recursive: true });
  await video.saveAs(artifactPath);
});

test("records the NICo network and fabric UI workflows", async ({ page, nicoApi }) => {
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "network");
  await expect(page.getByRole("heading", { name: "Network", exact: true })).toBeVisible();
  await showFixtureDisclosure(page);
  await beat(page, 900);

  // Create and update an Ethernet virtualizer VPC.
  await workflowAction(page, "create-vpc").click();
  let dialog = workflowDialog(page, "Create VPC");
  await enter(page, control(dialog, "name"), "Demo training network");
  await enter(page, control(dialog, "description"), "Created through the NICo network workflow");
  await choose(page, control(dialog, "siteId"), "site-a");
  await choose(page, control(dialog, "networkVirtualizationType"), "ETHERNET_VIRTUALIZER");
  await enter(page, control(dialog, "vni"), "12501");
  await control(dialog, "labels").fill('{"purpose":"demo"}');
  await beat(page);
  await submit(dialog, "Create VPC");

  const vpc = nicoApi.state.vpcs.find((candidate) => candidate.name === "Demo training network");
  expect(vpc).toBeTruthy();
  await waitForReady(nicoApi, "vpcs", vpc.id);
  await expect(page.getByLabel("Resource detail")).toContainText("Ready");
  await beat(page, 1400);

  await workflowAction(page, "edit-vpc").click();
  dialog = workflowDialog(page, "Update VPC");
  await enter(page, control(dialog, "name"), "Demo training network · updated");
  await enter(page, control(dialog, "description"), "Validated before topology conversion");
  await control(dialog, "labels").fill('{"purpose":"demo","revision":"2"}');
  await beat(page);
  await submit(dialog, "Save VPC");
  await waitForReady(nicoApi, "vpcs", vpc.id);
  await expect(page.getByLabel("Resource detail")).toContainText("Demo training network · updated");
  await beat(page, 1200);

  // Create, inspect, update, and delete a classic subnet.
  await navigateTo(page, "network");
  await workflowAction(page, "create-address-space").click();
  dialog = workflowDialog(page, "Create address space");
  await choose(page, control(dialog, "vpcId"), vpc.id);
  await enter(page, control(dialog, "name"), "Demo compute subnet");
  await enter(page, control(dialog, "description"), "IPv4 allocation for the training tier");
  await enter(page, control(dialog, "prefixLength"), "29");
  await choose(page, control(dialog, "ipv4BlockId"), "ip-block-derived-tenant-a");
  await submit(dialog, "Create address space");

  const subnet = nicoApi.state.subnets.find((candidate) => candidate.name === "Demo compute subnet");
  expect(subnet).toBeTruthy();
  await waitForReady(nicoApi, "subnets", subnet.id);
  await expect(page.getByLabel("Resource detail")).toContainText("Classic subnet");
  await beat(page, 1400);

  await workflowAction(page, "edit-subnet").click();
  dialog = workflowDialog(page, "Update subnet");
  await enter(page, control(dialog, "name"), "Demo compute subnet · updated");
  await enter(page, control(dialog, "description"), "Ready for FNN migration");
  await submit(dialog, "Save subnet");
  await waitForReady(nicoApi, "subnets", subnet.id);
  await beat(page, 1100);

  await workflowAction(page, "delete-subnet").click();
  dialog = workflowDialog(page, "Delete subnet");
  await beat(page, 700);
  await submit(dialog, "Delete subnet");
  await expect(resource(page, "subnet", subnet.id)).toHaveCount(0);
  await beat(page, 900);

  // Convert the empty VPC to FNN and manage its VPC Prefix.
  await resource(page, "vpc", vpc.id).click();
  await workflowAction(page, "convert-vpc-to-fnn").click();
  dialog = workflowDialog(page, "Convert VPC to FNN");
  await beat(page, 900);
  await submit(dialog, "Convert to FNN");
  await waitForReady(nicoApi, "vpcs", vpc.id);
  await expect(page.getByLabel("Resource detail")).toContainText("FNN");
  await beat(page, 1300);

  await navigateTo(page, "network");
  await workflowAction(page, "create-address-space").click();
  dialog = workflowDialog(page, "Create address space");
  await choose(page, control(dialog, "vpcId"), vpc.id);
  await enter(page, control(dialog, "name"), "Demo FNN prefix");
  await enter(page, control(dialog, "prefixLength"), "29");
  await choose(page, control(dialog, "ipBlockId"), "ip-block-derived-tenant-a");
  await submit(dialog, "Create address space");

  const prefix = nicoApi.state.vpcPrefixes.find((candidate) => candidate.name === "Demo FNN prefix");
  expect(prefix).toBeTruthy();
  await waitForReady(nicoApi, "vpcPrefixes", prefix.id);
  await expect(page.getByLabel("Resource detail")).toContainText("FNN VPC prefix");
  await beat(page, 1400);

  await workflowAction(page, "edit-vpc-prefix").click();
  dialog = workflowDialog(page, "Update FNN prefix");
  await enter(page, control(dialog, "name"), "Demo FNN prefix · updated");
  await submit(dialog, "Save FNN prefix");
  await waitForReady(nicoApi, "vpcPrefixes", prefix.id);
  await beat(page, 1000);

  await workflowAction(page, "delete-vpc-prefix").click();
  dialog = workflowDialog(page, "Delete FNN prefix");
  await beat(page, 700);
  await submit(dialog, "Delete FNN prefix");
  await expect(resource(page, "vpcPrefix", prefix.id)).toHaveCount(0);
  await beat(page, 900);

  await resource(page, "vpc", vpc.id).click();
  await workflowAction(page, "delete-vpc").click();
  dialog = workflowDialog(page, "Delete VPC");
  await beat(page, 700);
  await submit(dialog, "Delete VPC");
  await expect(resource(page, "vpc", vpc.id)).toHaveCount(0);
  await expectTotal(page, "vpc-total", 2);
  await beat(page, 1200);

  // Exercise the standalone fabric-partition CRUD exposed by NICo.
  await workflowAction(page, "create-infiniband-partition").click();
  dialog = workflowDialog(page, "Create InfiniBand partition");
  await enter(page, control(dialog, "name"), "Demo InfiniBand partition");
  await enter(page, control(dialog, "description"), "Fixture-backed fabric workflow");
  await choose(page, control(dialog, "siteId"), "site-a");
  await submit(dialog, "Create partition");
  const infiniBand = nicoApi.state.infinibandPartitions.find((candidate) => candidate.name === "Demo InfiniBand partition");
  await waitForReady(nicoApi, "infinibandPartitions", infiniBand.id);
  await beat(page, 1100);

  await workflowAction(page, "edit-infiniband-partition").click();
  dialog = workflowDialog(page, "Update InfiniBand partition");
  await enter(page, control(dialog, "name"), "Demo InfiniBand partition · updated");
  await submit(dialog, "Save partition");
  await waitForReady(nicoApi, "infinibandPartitions", infiniBand.id);
  await beat(page, 900);

  await workflowAction(page, "delete-infiniband-partition").click();
  dialog = workflowDialog(page, "Delete InfiniBand partition");
  await beat(page, 550);
  await submit(dialog, "Delete partition");
  await expect(resource(page, "infinibandPartition", infiniBand.id)).toHaveCount(0);
  await beat(page, 800);

  await workflowAction(page, "create-nvlink-logical-partition").click();
  dialog = workflowDialog(page, "Create NVLink logical partition");
  await enter(page, control(dialog, "name"), "Demo NVLink partition");
  await enter(page, control(dialog, "description"), "Fixture-backed GPU topology workflow");
  await choose(page, control(dialog, "siteId"), "site-a");
  await submit(dialog, "Create partition");
  const nvLink = nicoApi.state.nvLinkLogicalPartitions.find((candidate) => candidate.name === "Demo NVLink partition");
  await waitForReady(nicoApi, "nvLinkLogicalPartitions", nvLink.id);
  await beat(page, 1100);

  await workflowAction(page, "edit-nvlink-logical-partition").click();
  dialog = workflowDialog(page, "Update NVLink logical partition");
  await enter(page, control(dialog, "name"), "Demo NVLink partition · updated");
  await submit(dialog, "Save partition");
  await waitForReady(nicoApi, "nvLinkLogicalPartitions", nvLink.id);
  await beat(page, 900);

  await workflowAction(page, "delete-nvlink-logical-partition").click();
  dialog = workflowDialog(page, "Delete NVLink logical partition");
  await beat(page, 550);
  await submit(dialog, "Delete partition");
  await expect(resource(page, "nvLinkLogicalPartition", nvLink.id)).toHaveCount(0);
  await beat(page, 900);

  // Finish with fabric inventory and the associations exposed by NICo.
  await resource(page, "infinibandPartition", "ib-partition-a").click();
  await expect(page.getByLabel("Resource detail")).toContainText("alpha-worker-01");
  await beat(page, 1600);
  await page.locator('[data-related-kind="instance"][data-related-id="instance-a"]').click();
  await expect(page.getByRole("heading", { name: "alpha-worker-01" })).toBeVisible();
  await expect(page.getByLabel("Resource detail")).toContainText("InfiniBand interfaces");
  await expect(page.getByLabel("Resource detail")).toContainText("NVLink interfaces");
  await beat(page, 1800);

  await navigateTo(page, "network");
  await resource(page, "nvLinkLogicalPartition", "nvlink-logical-partition-a").click();
  await expect(page.getByLabel("Resource detail")).toContainText("Observed NVLink domains");
  await expect(page.getByLabel("Resource detail")).toContainText("alpha-worker-01");
  await beat(page, 3200);
});
