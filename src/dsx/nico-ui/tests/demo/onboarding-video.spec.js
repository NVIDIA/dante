// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { expect, test } = require("../e2e/fixtures/nico-api");
const {
  control,
  navigateTo,
  openMockNICo,
  workflowDialog
} = require("../e2e/support/ui");

const artifactPath = path.resolve(__dirname, "../../artifacts/nico-onboarding-walkthrough.webm");
const onboardingStep = (page, id) => page.locator(`[data-onboarding-step="${id}"]`);

function prepareOnboardingFixture(nicoApi) {
  nicoApi.setSession({
    role: "provider",
    organization: "acme-corp",
    authorizationRoles: ["PROVIDER_ADMIN", "TENANT_ADMIN"],
    serviceAccountMode: false
  });
  Object.assign(nicoApi.state.provider, {
    org: "acme-corp",
    orgDisplayName: "Acme Infrastructure Provider"
  });
  nicoApi.state.sites.find((site) => site.id === "site-a").infrastructureProviderId = "provider-a";
  Object.assign(nicoApi.state.currentTenant, {
    id: "tenant-a",
    org: "acme-corp",
    orgDisplayName: "Acme Corporation"
  });
  delete nicoApi.state.currentTenant.capabilities;
  nicoApi.state.tenantAccounts = nicoApi.state.tenantAccounts.filter((account) => account.tenantId !== "tenant-a");
  nicoApi.state.allocations = nicoApi.state.allocations.filter((allocation) => allocation.tenantId !== "tenant-a");
  nicoApi.state.ipBlocks = [];
  nicoApi.state.expectedMachines = [];
  nicoApi.state.instanceTypes = [];
  nicoApi.state.machineAssociations = [];
  nicoApi.state.machines = [];
  nicoApi.state.operatingSystems = [];
  nicoApi.state.vpcs = nicoApi.state.vpcs.filter((vpc) => vpc.tenantId !== "tenant-a");
  nicoApi.state.subnets = [];
  nicoApi.state.vpcPrefixes = [];
  nicoApi.state.infinibandPartitions = [];
  nicoApi.state.nvLinkLogicalPartitions = [];
  nicoApi.state.instances = nicoApi.state.instances.filter((instance) => instance.tenantId !== "tenant-a");
  nicoApi.state.statusHistory = {};
  nicoApi.state.statusSequences = {};
}

async function pause(page, milliseconds = 900) {
  await page.waitForTimeout(milliseconds);
}

async function typeSlow(page, locator, value, delay = 42) {
  await locator.click();
  await locator.fill("");
  await locator.pressSequentially(value, { delay });
  await pause(page, 360);
}

async function fillVisible(page, locator, value) {
  await locator.scrollIntoViewIfNeeded();
  await locator.click();
  await locator.fill(value);
  await pause(page, 520);
}

async function choose(page, locator, value) {
  await locator.scrollIntoViewIfNeeded();
  await locator.selectOption(value);
  await pause(page, 650);
}

async function markChapter(page, number, title, detail) {
  await page.evaluate(({ number, title, detail }) => {
    const chapter = document.querySelector("#nico-demo-chapter");
    if (!chapter) return;
    chapter.innerHTML = `<span>${number}</span><strong>${title}</strong><small>${detail}</small>`;
    chapter.classList.remove("pulse");
    void chapter.offsetWidth;
    chapter.classList.add("pulse");
  }, { number, title, detail });
  await pause(page, 1100);
}

async function spotlight(page, locator) {
  await locator.scrollIntoViewIfNeeded();
  await page.locator(".nico-demo-focus").evaluateAll((elements) => elements.forEach((element) => element.classList.remove("nico-demo-focus")));
  await locator.evaluate((element) => element.classList.add("nico-demo-focus"));
  await pause(page, 950);
}

async function openStep(page, id, buttonName, chapter) {
  await markChapter(page, chapter.number, chapter.title, chapter.detail);
  const step = onboardingStep(page, id);
  await spotlight(page, step);
  await step.getByRole("button", { name: buttonName, exact: true }).click();
  await pause(page, 750);
}

async function submitSlow(page, dialog, buttonName, after = 1500) {
  const submit = dialog.getByRole("button", { name: buttonName, exact: true });
  await submit.scrollIntoViewIfNeeded();
  await pause(page, 700);
  await submit.click();
  await expect(dialog).toBeHidden();
  await pause(page, after);
}

async function closeDetails(page, dwell = 1600) {
  const close = page.getByRole("button", { name: "Close details" });
  if (!await close.isVisible().catch(() => false)) return;
  await pause(page, dwell);
  await close.click();
  await pause(page, 650);
}

async function installDemoChrome(page, showIntro = true) {
  await page.evaluate((showIntro) => {
    const style = document.createElement("style");
    style.textContent = `
      #nico-demo-disclosure {
        position: fixed; left: 18px; bottom: 16px; z-index: 10000;
        padding: 8px 12px; border: 1px solid rgba(118,185,0,.7); border-radius: 999px;
        background: rgba(8,12,18,.94); color: #e8f5d0; box-shadow: 0 8px 28px rgba(0,0,0,.4);
        font: 650 11px/1.2 Inter,system-ui,sans-serif; letter-spacing: .025em; pointer-events: none;
      }
      #nico-demo-chapter {
        position: fixed; top: 72px; right: 22px; z-index: 9998; display: grid;
        grid-template-columns: auto minmax(0,1fr); gap: 2px 10px; width: 350px; padding: 12px 14px;
        border: 1px solid rgba(118,185,0,.42); border-radius: 8px; background: rgba(11,17,24,.95);
        color: #f4f7fb; box-shadow: 0 12px 38px rgba(0,0,0,.42); font-family: Inter,system-ui,sans-serif;
        pointer-events: none; transition: transform .22s ease, border-color .22s ease;
      }
      #nico-demo-chapter span { grid-row: 1 / 3; display: grid; place-items: center; align-self: center;
        min-width: 48px; height: 27px; padding: 0 7px; border-radius: 999px; background: #76b900;
        color: #071000; font-size: 10px; font-weight: 800; }
      #nico-demo-chapter strong { font-size: 13px; line-height: 1.25; }
      #nico-demo-chapter small { color: #aeb8c4; font-size: 10px; line-height: 1.35; }
      #nico-demo-chapter.pulse { transform: translateY(3px); border-color: rgba(118,185,0,.9); }
      .nico-demo-focus { position: relative; z-index: 2; border-color: rgba(118,185,0,.95) !important;
        box-shadow: 0 0 0 2px rgba(118,185,0,.22), 0 12px 36px rgba(0,0,0,.24) !important; }
      #nico-demo-intro { position: fixed; inset: 0; z-index: 10001; display: grid; place-items: center;
        background: rgba(3,7,12,.88); backdrop-filter: blur(12px); transition: opacity .45s ease; pointer-events: none; }
      #nico-demo-intro > div { width: min(760px,calc(100vw - 70px)); padding: 39px 43px;
        border: 1px solid rgba(118,185,0,.58); border-radius: 18px; background: #0f1720;
        color: #f4f7fb; box-shadow: 0 28px 90px rgba(0,0,0,.55); font-family: Inter,system-ui,sans-serif; }
      #nico-demo-intro h1 { margin: 0 0 15px; font-size: 31px; }
      #nico-demo-intro p { margin: 8px 0; color: #c5ced8; font-size: 16px; line-height: 1.55; }
      #nico-demo-intro strong { color: #a8dd55; }
    `;
    document.head.append(style);
    const disclosure = document.createElement("div");
    disclosure.id = "nico-demo-disclosure";
    disclosure.textContent = "DESIGN WALKTHROUGH · Deterministic NICo REST fixture · No live hardware";
    document.body.append(disclosure);
    const chapter = document.createElement("div");
    chapter.id = "nico-demo-chapter";
    chapter.innerHTML = "<span>GUIDE</span><strong>NICo AI factory onboarding</strong><small>Provider foundation → capacity handoff → tenant workload</small>";
    document.body.append(chapter);
    if (showIntro) {
      const intro = document.createElement("div");
      intro.id = "nico-demo-intro";
      intro.innerHTML = `<div>
        <h1>NICo end-to-end onboarding</h1>
        <p><strong>Docs-driven UI reconstruction:</strong> the current infra-controller REST onboarding order, expressed as one guided experience.</p>
        <p>We will create every core resource from the provider root IP Block and Expected Machine through tenant capacity, both network address-space branches, reusable boot and fabric resources, and a running Instance.</p>
        <p>The browser uses NICo's production HTTP client against a deterministic API fixture. A dual-role API identity changes Provider/Tenant perspective within the same <strong>acme-corp</strong> organization. This is a product walkthrough—not evidence of live machine, network, or fabric reconciliation.</p>
      </div>`;
      document.body.append(intro);
    }
  }, showIntro);
  if (!showIntro) return;
  await pause(page, 4800);
  await page.evaluate(() => {
    const intro = document.querySelector("#nico-demo-intro");
    if (intro) intro.style.opacity = "0";
  });
  await pause(page, 550);
  await page.evaluate(() => document.querySelector("#nico-demo-intro")?.remove());
}

test.afterEach(async ({ page }) => {
  const video = page.video();
  if (!video) return;
  await page.close();
  fs.mkdirSync(path.dirname(artifactPath), { recursive: true });
  await video.saveAs(artifactPath);
});

test("records the complete NICo onboarding walkthrough", async ({ page, nicoApi }) => {
  prepareOnboardingFixture(nicoApi);
  await openMockNICo(page, nicoApi, "provider");
  await navigateTo(page, "onboarding");
  await expect(page.getByRole("heading", { name: "Guided onboarding", exact: true })).toBeVisible();
  await installDemoChrome(page);
  await spotlight(page, onboardingStep(page, "site"));
  await pause(page, 1500);

  await openStep(page, "ip-block", "Create IP Block", {
    number: "02 / 13", title: "Create the provider root IP Block", detail: "The Site overlay is the source for a later tenant network Allocation."
  });
  let dialog = workflowDialog(page, "Create provider root IP Block");
  await typeSlow(page, control(dialog, "name"), "Acme Site A provider overlay");
  await typeSlow(page, control(dialog, "description"), "Private Site overlay for tenant address allocation", 24);
  await choose(page, control(dialog, "siteId"), "site-a");
  await choose(page, control(dialog, "routingType"), "DatacenterOnly");
  await typeSlow(page, control(dialog, "prefix"), "10.60.0.0");
  await typeSlow(page, control(dialog, "prefixLength"), "16");
  await choose(page, control(dialog, "protocolVersion"), "IPv4");
  await submitSlow(page, dialog, "Create IP Block");
  const rootBlock = nicoApi.state.ipBlocks.find((block) => block.name === "Acme Site A provider overlay");

  await openStep(page, "expected-machine", "Add expected machine", {
    number: "03 / 13", title: "Declare expected hardware", detail: "One-time BMC credentials are write-only; discovery creates the Machine."
  });
  dialog = workflowDialog(page, "Add expected machine");
  await typeSlow(page, control(dialog, "name"), "Acme GB200 node 01");
  await choose(page, control(dialog, "siteId"), "site-a");
  await typeSlow(page, control(dialog, "bmcMacAddress"), "C4:5A:B1:C8:38:0D");
  await typeSlow(page, control(dialog, "bmcIpAddress"), "192.0.2.25");
  await typeSlow(page, control(dialog, "chassisSerialNumber"), "ACME-GB200-001");
  await typeSlow(page, control(dialog, "defaultBmcUsername"), "root");
  await typeSlow(page, control(dialog, "defaultBmcPassword"), "demo-password");
  await typeSlow(page, control(dialog, "rackId"), "rack-a1");
  await typeSlow(page, control(dialog, "manufacturer"), "NVIDIA");
  await fillVisible(page, control(dialog, "fallbackDPUSerialNumbers"), '["ACME-DPU-001","ACME-DPU-002"]');
  await fillVisible(page, control(dialog, "labels"), '{"environment":"production","rack":"A1"}');
  await submitSlow(page, dialog, "Add expected machine", 1900);
  const expectedMachine = nicoApi.state.expectedMachines.find((machine) => machine.chassisSerialNumber === "ACME-GB200-001");
  await expect.poll(() => expectedMachine.machineId).toBeTruthy();
  await expect.poll(() => nicoApi.state.machines.find((machine) => machine.id === expectedMachine.machineId)?.status).toBe("Ready");
  await markChapter(page, "04 / 13", "Machine discovered and Ready", "NICo linked the Expected Machine to the controller-owned Machine lifecycle object.");
  await spotlight(page, onboardingStep(page, "machine-discovery"));
  await pause(page, 1900);

  await openStep(page, "tenant-account", "Invite tenant", {
    number: "05 / 13", title: "Invite the tenant organization", detail: "The Provider creates the relationship; the matching Tenant accepts it."
  });
  dialog = workflowDialog(page, "Create tenant account");
  await typeSlow(page, control(dialog, "tenantOrg"), "acme-corp");
  await submitSlow(page, dialog, "Create invitation", 1250);
  const account = nicoApi.state.tenantAccounts.find((candidate) => candidate.tenantOrg === "acme-corp");
  await expect.poll(() => account.status).toBe("Invited");
  await closeDetails(page, 1800);

  await markChapter(page, "05 / 13", "Tenant accepts the invitation", "The dual-role acme-corp identity changes to Tenant perspective; NICo verifies the same organization before acceptance.");
  await page.getByLabel("Operator view").selectOption("tenant");
  await pause(page, 1500);
  await spotlight(page, onboardingStep(page, "tenant-account"));
  await onboardingStep(page, "tenant-account").getByRole("button", { name: "Accept invitation" }).click();
  dialog = workflowDialog(page, "Accept tenant account invitation");
  await pause(page, 1100);
  await submitSlow(page, dialog, "Accept invitation", 1500);
  await closeDetails(page, 1500);

  await markChapter(page, "06 / 13", "Describe provider compute", "Return to the Provider perspective to create the Site-local Instance Type.");
  await page.getByLabel("Operator view").selectOption("provider");
  await pause(page, 1500);
  await spotlight(page, onboardingStep(page, "instance-type"));
  await onboardingStep(page, "instance-type").getByRole("button", { name: "Create instance type" }).click();
  dialog = workflowDialog(page, "Create instance type");
  await typeSlow(page, control(dialog, "name"), "acme.gb200.production");
  await typeSlow(page, control(dialog, "description"), "GB200 compute with tenant GPU fabric access", 25);
  await choose(page, control(dialog, "siteId"), "site-a");
  await typeSlow(page, control(dialog, "controllerMachineType"), "gpu-node");
  await fillVisible(page, control(dialog, "labels"), '{"platform":"gb200","tier":"production"}');
  await fillVisible(page, control(dialog, "machineCapabilities"), JSON.stringify([
    { type: "InfiniBand", name: "MT2910 Family [ConnectX-7]", vendor: "NVIDIA", count: 1 },
    { type: "GPU", name: "H100", vendor: "NVIDIA", deviceType: "NVLink", count: 4 }
  ], null, 2));
  await submitSlow(page, dialog, "Create instance type", 1300);
  const instanceType = nicoApi.state.instanceTypes.find((type) => type.name === "acme.gb200.production");
  await expect.poll(() => instanceType.status).toBe("Ready");
  await closeDetails(page, 1850);

  await openStep(page, "machine-association", "Associate machines", {
    number: "07 / 13", title: "Associate discovered capacity", detail: "Only Ready or Reset, unassigned Machines at this Site are selectable."
  });
  dialog = workflowDialog(page, "Associate machines");
  await choose(page, control(dialog, "machineIds"), expectedMachine.machineId);
  await submitSlow(page, dialog, "Associate machines", 1800);
  await expect.poll(() => nicoApi.state.machines.find((machine) => machine.id === expectedMachine.machineId)?.instanceTypeId).toBe(instanceType.id);

  await openStep(page, "compute-allocation", "Create compute allocation", {
    number: "08 / 13", title: "Reserve compute capacity", detail: "One Allocation reserves one unit of the new Instance Type for Acme."
  });
  dialog = workflowDialog(page, "Create compute allocation");
  await typeSlow(page, control(dialog, "name"), "acme-gpu-pool");
  await typeSlow(page, control(dialog, "description"), "GB200 allocation for Acme Corporation", 25);
  await choose(page, control(dialog, "tenantId"), "tenant-a");
  await choose(page, control(dialog, "siteId"), "site-a");
  let constraint = dialog.locator("[data-allocation-constraint-row]").first();
  await choose(page, control(constraint, "resourceTypeId"), instanceType.id);
  await typeSlow(page, control(constraint, "constraintValue"), "1");
  await submitSlow(page, dialog, "Create compute allocation", 1300);
  const computeAllocation = nicoApi.state.allocations.find((allocation) => allocation.name === "acme-gpu-pool");
  await expect.poll(() => computeAllocation.status).toBe("Registered");
  await closeDetails(page, 1750);

  await openStep(page, "network-allocation", "Create network allocation", {
    number: "09 / 13", title: "Derive tenant IP space", detail: "The network Allocation carves a /24 tenant block from the provider /16."
  });
  dialog = workflowDialog(page, "Create network allocation");
  await typeSlow(page, control(dialog, "name"), "acme-network");
  await typeSlow(page, control(dialog, "description"), "Tenant address pool derived from the Site overlay", 23);
  await choose(page, control(dialog, "tenantId"), "tenant-a");
  await choose(page, control(dialog, "siteId"), "site-a");
  constraint = dialog.locator("[data-allocation-constraint-row]").first();
  await choose(page, control(constraint, "resourceTypeId"), rootBlock.id);
  await typeSlow(page, control(constraint, "constraintValue"), "24");
  await submitSlow(page, dialog, "Create network allocation", 1300);
  const networkAllocation = nicoApi.state.allocations.find((allocation) => allocation.name === "acme-network");
  await expect.poll(() => networkAllocation.status).toBe("Registered");
  const tenantBlock = nicoApi.state.ipBlocks.find((block) => block.id === networkAllocation.allocationConstraints[0].derivedResourceId);
  await closeDetails(page, 1900);

  await markChapter(page, "TENANT", "Begin the tenant workload", "Return to the Tenant perspective; optional fabric defaults must exist before a VPC references them.");
  await page.getByLabel("Operator view").selectOption("tenant");
  await pause(page, 1500);

  await openStep(page, "infiniband", "Create partition", {
    number: "OPTIONAL", title: "Create the InfiniBand partition", detail: "Fabric resources precede any Instance interface that references them."
  });
  dialog = workflowDialog(page, "Create InfiniBand partition");
  await typeSlow(page, control(dialog, "name"), "Acme training fabric");
  await typeSlow(page, control(dialog, "description"), "Physical InfiniBand partition for GPU workers", 22);
  await choose(page, control(dialog, "siteId"), "site-a");
  await fillVisible(page, control(dialog, "labels"), '{"tenant":"acme-corp","purpose":"training"}');
  await submitSlow(page, dialog, "Create partition", 1400);
  const infiniband = nicoApi.state.infinibandPartitions.find((partition) => partition.name === "Acme training fabric");
  await expect.poll(() => infiniband.status).toBe("Ready");
  await closeDetails(page, 1500);

  await openStep(page, "nvlink", "Create partition", {
    number: "OPTIONAL", title: "Create the NVLink logical partition", detail: "Create it before a VPC that selects it as the default GPU fabric."
  });
  dialog = workflowDialog(page, "Create NVLink logical partition");
  await typeSlow(page, control(dialog, "name"), "Acme NVLink island");
  await typeSlow(page, control(dialog, "description"), "Logical GPU fabric partition for Acme", 24);
  await choose(page, control(dialog, "siteId"), "site-a");
  await submitSlow(page, dialog, "Create partition", 1400);
  const nvLink = nicoApi.state.nvLinkLogicalPartitions.find((partition) => partition.name === "Acme NVLink island");
  await expect.poll(() => nvLink.status).toBe("Ready");
  await closeDetails(page, 1600);

  await openStep(page, "vpc", "Create VPC", {
    number: "10 / 13", title: "Create the FNN VPC", detail: "Native networking uses VPC Prefix address space and the NVLink default."
  });
  dialog = workflowDialog(page, "Create VPC");
  await typeSlow(page, control(dialog, "name"), "acme-prod-fnn");
  await typeSlow(page, control(dialog, "description"), "Native production network for Acme GPU workers", 22);
  await choose(page, control(dialog, "siteId"), "site-a");
  await choose(page, control(dialog, "networkVirtualizationType"), "FNN");
  await choose(page, control(dialog, "nvLinkLogicalPartitionId"), nvLink.id);
  await fillVisible(page, control(dialog, "labels"), '{"environment":"production","network":"native"}');
  await submitSlow(page, dialog, "Create VPC", 1400);
  const fnnVpc = nicoApi.state.vpcs.find((vpc) => vpc.name === "acme-prod-fnn");
  await expect.poll(() => fnnVpc.status).toBe("Ready");
  await closeDetails(page, 1700);

  await openStep(page, "address-space", "Create address space", {
    number: "11 / 13", title: "Create the FNN VPC Prefix", detail: "The derived tenant IP Block backs a /28 native prefix."
  });
  dialog = workflowDialog(page, "Create address space");
  await choose(page, control(dialog, "vpcId"), fnnVpc.id);
  await typeSlow(page, control(dialog, "name"), "acme-prod-prefix");
  await typeSlow(page, control(dialog, "prefixLength"), "28");
  await choose(page, control(dialog, "ipBlockId"), tenantBlock.id);
  await submitSlow(page, dialog, "Create address space", 1350);
  const vpcPrefix = nicoApi.state.vpcPrefixes.find((prefix) => prefix.name === "acme-prod-prefix");
  await expect.poll(() => vpcPrefix.status).toBe("Ready");
  await closeDetails(page, 1600);

  await openStep(page, "vpc", "Create VPC", {
    number: "BRANCH", title: "Create the Ethernet VPC", detail: "The alternative virtualization branch uses a classic IPv4 Subnet."
  });
  dialog = workflowDialog(page, "Create VPC");
  await typeSlow(page, control(dialog, "name"), "acme-services-ethernet");
  await typeSlow(page, control(dialog, "description"), "Ethernet service network demonstrating the Subnet branch", 20);
  await choose(page, control(dialog, "siteId"), "site-a");
  await choose(page, control(dialog, "networkVirtualizationType"), "ETHERNET_VIRTUALIZER");
  await typeSlow(page, control(dialog, "vni"), "12501");
  await fillVisible(page, control(dialog, "labels"), '{"environment":"production","network":"ethernet"}');
  await submitSlow(page, dialog, "Create VPC", 1350);
  const ethernetVpc = nicoApi.state.vpcs.find((vpc) => vpc.name === "acme-services-ethernet");
  await expect.poll(() => ethernetVpc.status).toBe("Ready");
  await closeDetails(page, 1500);

  await openStep(page, "address-space", "Create address space", {
    number: "BRANCH", title: "Create the classic Subnet", detail: "The same tenant block can supply the Ethernet virtualizer path."
  });
  dialog = workflowDialog(page, "Create address space");
  await choose(page, control(dialog, "vpcId"), ethernetVpc.id);
  await typeSlow(page, control(dialog, "name"), "acme-services-subnet");
  await typeSlow(page, control(dialog, "description"), "IPv4 Subnet for tenant platform services", 22);
  await typeSlow(page, control(dialog, "prefixLength"), "28");
  await choose(page, control(dialog, "ipv4BlockId"), tenantBlock.id);
  await submitSlow(page, dialog, "Create address space", 1350);
  const subnet = nicoApi.state.subnets.find((candidate) => candidate.name === "acme-services-subnet");
  await expect.poll(() => subnet.status).toBe("Ready");
  expect(`${subnet.ipv4Prefix}/${subnet.prefixLength}`).not.toBe(vpcPrefix.prefix);
  await closeDetails(page, 1750);

  await openStep(page, "operating-system", "Register OS", {
    number: "12 / 13", title: "Register the tenant boot definition", detail: "After networking, create the reusable raw iPXE Operating System and cloud-init defaults."
  });
  dialog = workflowDialog(page, "Register raw iPXE operating system");
  await typeSlow(page, control(dialog, "name"), "Acme Ubuntu 24.04 GPU");
  await typeSlow(page, control(dialog, "description"), "Tenant iPXE and cloud-init profile", 25);
  await fillVisible(page, control(dialog, "ipxeScript"), "#!ipxe\ndhcp\nchain https://boot.acme.invalid/ubuntu-24.04.ipxe");
  await fillVisible(page, control(dialog, "userData"), "#cloud-config\npackages:\n  - nvidia-container-toolkit");
  await submitSlow(page, dialog, "Register OS", 1800);
  const operatingSystem = nicoApi.state.operatingSystems.find((os) => os.name === "Acme Ubuntu 24.04 GPU");

  await openStep(page, "instance", "Launch instance", {
    number: "13 / 13", title: "Launch the tenant Instance", detail: "Compute, native address space, boot definition, and both fabrics converge here."
  });
  dialog = workflowDialog(page, "Create instance");
  await typeSlow(page, control(dialog, "name"), "acme-worker-01");
  await typeSlow(page, control(dialog, "description"), "Production GPU worker created by guided onboarding", 22);
  await choose(page, control(dialog, "tenantId"), "tenant-a");
  await choose(page, control(dialog, "siteId"), "site-a");
  await choose(page, control(dialog, "instanceTypeId"), instanceType.id);
  await choose(page, control(dialog, "vpcId"), fnnVpc.id);
  await choose(page, control(dialog, "operatingSystemId"), operatingSystem.id);
  await fillVisible(page, control(dialog, "interfaces"), JSON.stringify([{ vpcPrefixId: vpcPrefix.id, isPhysical: true }], null, 2));
  await fillVisible(page, control(dialog, "infinibandInterfaces"), JSON.stringify([{
    partitionId: infiniband.id,
    device: "MT2910 Family [ConnectX-7]",
    vendor: "NVIDIA",
    deviceInstance: 0,
    isPhysical: true
  }], null, 2));
  await fillVisible(page, control(dialog, "nvLinkInterfaces"), JSON.stringify([{
    nvLinkLogicalPartitionId: nvLink.id,
    deviceInstance: 0
  }], null, 2));
  await fillVisible(page, control(dialog, "labels"), '{"environment":"production","owner":"acme-platform"}');
  await fillVisible(page, control(dialog, "userData"), "#cloud-config\nwrite_files:\n  - path: /etc/acme-onboarded\n    content: ready");
  await control(dialog, "phoneHomeEnabled").check();
  await pause(page, 650);
  await submitSlow(page, dialog, "Launch instance", 1500);

  const instance = nicoApi.state.instances.find((candidate) => candidate.name === "acme-worker-01");
  await expect.poll(() => instance.status).toBe("Ready");
  await expect(page.getByRole("heading", { name: "acme-worker-01" })).toBeVisible();
  const statusHistory = page.getByTestId("instance-status-history");
  await expect(statusHistory).toContainText("Ready");
  await expect(statusHistory).toContainText("BootCompleted");
  await markChapter(page, "READY", "Onboarding complete", "The Instance reached top-level Ready and its phone-home produced a separate BootCompleted history event.");
  await spotlight(page, statusHistory);
  await pause(page, 3300);
  await closeDetails(page, 800);
  await navigateTo(page, "onboarding");
  await page.locator(".onboarding-hero").scrollIntoViewIfNeeded();
  await markChapter(page, "DONE", "All required outcomes observed", "No resources are deleted; the final inventory remains visible for inspection.");
  await spotlight(page, page.locator(".onboarding-hero"));
  await expect(page.locator(".onboarding-progress")).toContainText("13 / 13");
  await pause(page, 5200);
});
