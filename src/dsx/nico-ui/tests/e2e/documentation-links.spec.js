// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect, test } = require("./fixtures/nico-api");
const {
  openMockNICo,
  resource,
  workflowAction,
  workflowDialog
} = require("./support/ui");

const documentationRoot = "https://docs.nvidia.com/infra-controller";
const documentationURLs = Object.freeze({
  home: `${documentationRoot}/documentation/home`,
  apiGettingStarted: `${documentationRoot}/rest-api-reference/getting-started`,
  resourceOverview: `${documentationRoot}/rest-api-reference/resource-overview`,
  exampleWorkflows: `${documentationRoot}/rest-api-reference/example-rest-api-workflows`,
  quickStartPods: `${documentationRoot}/documentation/getting-started/quick-start-guide#check-that-all-pods-are-running`,
  ingestingHosts: `${documentationRoot}/documentation/provisioning-day-0/ingesting-hosts-rest-api`,
  tenantManagement: `${documentationRoot}/documentation/configuration-day-1/tenant-management`,
  monitoringAndHealth: `${documentationRoot}/documentation/operations-day-2/monitoring-and-health`,
  rackAdministration: `${documentationRoot}/documentation/operations-day-2/rack-level-administration`,
  siteApi: `${documentationRoot}/rest-api-reference/api-reference/site`,
  machineApi: `${documentationRoot}/rest-api-reference/api-reference/machine`,
  rackApi: `${documentationRoot}/rest-api-reference/api-reference/rack`,
  taskRunApi: `${documentationRoot}/rest-api-reference/api-reference/task-run`,
  tenantAccountApi: `${documentationRoot}/rest-api-reference/api-reference/tenant-account`,
  instanceTypeApi: `${documentationRoot}/rest-api-reference/api-reference/instance-type`,
  instanceApi: `${documentationRoot}/rest-api-reference/api-reference/instance`,
  siteVerification: `${documentationRoot}/documentation/getting-started/quick-start-guide#6-verify-your-site`,
  siteIPBlocks: `${documentationRoot}/rest-api-reference/getting-started#creating-site-level-ip-blocks`,
  createIPBlock: `${documentationRoot}/rest-api-reference/api-reference/ip-block/create-ipblock`,
  expectedMachineIngestion: `${documentationRoot}/documentation/provisioning-day-0/ingesting-hosts-rest-api#registering-expected-machines`,
  createExpectedMachine: `${documentationRoot}/rest-api-reference/api-reference/expected-machine/create-expected-machine`,
  machineIngestionLifecycle: `${documentationRoot}/documentation/provisioning-day-0/ingesting-hosts-rest-api#what-happens-after-approval-ingestion-to-ready`,
  tenantAccountEstablish: `${documentationRoot}/documentation/configuration-day-1/tenant-management#establishing-a-tenant-account`,
  instanceTypesGuide: `${documentationRoot}/documentation/configuration-day-1/tenant-management#instance-types`,
  assignInstanceTypes: `${documentationRoot}/rest-api-reference/example-rest-api-workflows#assigning-instance-types-to-machines`,
  createMachineAssociation: `${documentationRoot}/rest-api-reference/api-reference/instance-type/create-instance-type-machine-association`,
  computeAllocationGuide: `${documentationRoot}/documentation/configuration-day-1/tenant-management#creating-a-compute-allocation`,
  networkAllocationGuide: `${documentationRoot}/documentation/configuration-day-1/tenant-management#creating-a-network-allocation`,
  createAllocation: `${documentationRoot}/rest-api-reference/api-reference/allocation/create-allocation`,
  infiniBandPartitionGuide: `${documentationRoot}/documentation/configuration-day-1/infini-band/infini-band-partitioning#tenant-per-partition`,
  createInfiniBandPartition: `${documentationRoot}/rest-api-reference/api-reference/infini-band-partition/create-infiniband-partition`,
  nvLinkPartitionGuide: `${documentationRoot}/documentation/operations-day-2/nv-link-partitioning#creating-a-nvlink-logical-partition`,
  createNVLinkLogicalPartition: `${documentationRoot}/rest-api-reference/api-reference/nv-link-logical-partition/create-nvlink-logical-partition`,
  vpcCreationGuide: `${documentationRoot}/documentation/configuration-day-1/tenant-management#vpc-creation`,
  createVPC: `${documentationRoot}/rest-api-reference/api-reference/vpc/create-vpc`,
  addressSpacesGuide: `${documentationRoot}/rest-api-reference/example-rest-api-workflows#managing-subnets-and-vpc-prefixes`,
  createVPCPrefix: `${documentationRoot}/rest-api-reference/api-reference/vpc-prefix/create-vpc-prefix`,
  createSubnet: `${documentationRoot}/rest-api-reference/api-reference/subnet/create-subnet`,
  operatingSystemsWorkflow: `${documentationRoot}/rest-api-reference/example-rest-api-workflows#managing-operating-systems`,
  createOperatingSystem: `${documentationRoot}/rest-api-reference/api-reference/operating-system/create-operating-system`,
  launchInstanceGuide: `${documentationRoot}/documentation/configuration-day-1/tenant-management#launching-an-instance`,
  createInstance: `${documentationRoot}/rest-api-reference/api-reference/instance/create-instance`,
  instanceStatusHistory: `${documentationRoot}/rest-api-reference/api-reference/instance/get-instance-status-history`
});

const pageDocumentation = Object.freeze({
  onboarding: ["apiGettingStarted", "ingestingHosts"],
  overview: ["resourceOverview"],
  platform: ["quickStartPods"],
  sites: ["siteApi"],
  instances: ["instanceApi"],
  operations: ["taskRunApi", "monitoringAndHealth"],
  machines: ["machineApi", "ingestingHosts"],
  racks: ["rackApi", "rackAdministration"],
  tenants: ["tenantManagement"],
  network: ["exampleWorkflows"],
  configuration: ["resourceOverview"]
});

const onboardingDocumentation = Object.freeze({
  site: ["siteVerification", "siteApi"],
  "ip-block": ["siteIPBlocks", "createIPBlock"],
  "expected-machine": ["expectedMachineIngestion", "createExpectedMachine"],
  "machine-discovery": ["machineIngestionLifecycle", "machineApi"],
  "tenant-account": ["tenantAccountEstablish", "tenantAccountApi"],
  "instance-type": ["instanceTypesGuide", "instanceTypeApi"],
  "machine-association": ["assignInstanceTypes", "createMachineAssociation"],
  "compute-allocation": ["computeAllocationGuide", "createAllocation"],
  "network-allocation": ["networkAllocationGuide", "createAllocation"],
  infiniband: ["infiniBandPartitionGuide", "createInfiniBandPartition"],
  nvlink: ["nvLinkPartitionGuide", "createNVLinkLogicalPartition"],
  vpc: ["vpcCreationGuide", "createVPC"],
  "address-space": ["addressSpacesGuide", "createVPCPrefix", "createSubnet"],
  "operating-system": ["operatingSystemsWorkflow", "createOperatingSystem"],
  instance: ["launchInstanceGuide", "createInstance", "instanceStatusHistory"]
});

async function blockDocumentationRequests(page) {
  const attempts = [];
  await page.route(`${documentationRoot}/**`, (route) => {
    attempts.push(route.request().url());
    return route.abort();
  });
  return attempts;
}

async function expectDocumentationLink(link, key) {
  await expect(link).toHaveCount(1);
  expect(await link.evaluate((element) => element.hasAttribute("data-doc-link"))).toBe(true);
  await expect(link).toHaveAttribute("data-doc-key", key);
  await expect(link).toHaveAttribute("href", documentationURLs[key]);
  await expect(link).toHaveAttribute("target", "_blank");
  await expect(link).toHaveAttribute("rel", "noopener noreferrer");
  await expect(link).toHaveAttribute("referrerpolicy", "no-referrer");
}

async function expectExactDocumentation(scope, expectedKeys) {
  const links = scope.locator("a[data-doc-link]");
  await expect(links).toHaveCount(expectedKeys.length);
  const actualKeys = await links.evaluateAll((elements) => elements.map((element) => element.dataset.docKey).sort());
  expect(actualKeys).toEqual([...expectedKeys].sort());
  for (const key of expectedKeys) {
    await expectDocumentationLink(scope.locator(`a[data-doc-key="${key}"]`), key);
  }
}

async function expectAllOfficialAnchorsMarked(page) {
  const officialAnchors = page.locator(`a[href^="${documentationRoot}"]`);
  const markedAnchors = page.locator("a[data-doc-link]");
  expect(await officialAnchors.count()).toBe(await markedAnchors.count());
  const invalidTargets = await markedAnchors.evaluateAll((elements, root) => elements
    .map((element) => element.getAttribute("href") || "")
    .filter((href) => !href.startsWith(`${root}/`)), documentationRoot);
  expect(invalidTargets).toEqual([]);
}

async function navigateFromSidebar(page, view) {
  const item = page.locator(`.nav-item[data-view="${view}"]`);
  await item.click();
  await expect(item).toHaveClass(/active/);
}

test("links every major view to canonical official NICo documentation", async ({ page, nicoApi }) => {
  const documentationRequests = await blockDocumentationRequests(page);
  await openMockNICo(page, nicoApi, "provider");

  const help = page.locator('.topbar a.top-icon-button[data-doc-key="home"]');
  await expectDocumentationLink(help, "home");
  await expect(help).toHaveAttribute("aria-label", /official NICo documentation/i);
  await expect(help.locator('use[href="#i-help"]')).toHaveCount(1);

  for (const [view, expectedKeys] of Object.entries(pageDocumentation)) {
    await navigateFromSidebar(page, view);
    await expectExactDocumentation(page.locator("#main-content .page-head"), expectedKeys);
    await expectAllOfficialAnchorsMarked(page);
  }

  expect(documentationRequests).toEqual([]);
});

test("links every onboarding step to its exact guide and API references", async ({ page, nicoApi }) => {
  const documentationRequests = await blockDocumentationRequests(page);
  await openMockNICo(page, nicoApi, "provider");
  await navigateFromSidebar(page, "onboarding");

  for (const [step, expectedKeys] of Object.entries(onboardingDocumentation)) {
    await expectExactDocumentation(page.locator(`[data-onboarding-step="${step}"]`), expectedKeys);
  }

  await expectAllOfficialAnchorsMarked(page);
  expect(documentationRequests).toEqual([]);
});

test("adds contextual documentation to resource details and mutation workflows", async ({ page, nicoApi }) => {
  const documentationRequests = await blockDocumentationRequests(page);
  await openMockNICo(page, nicoApi, "provider");

  await navigateFromSidebar(page, "machines");
  await resource(page, "machine", "machine-a").click();
  await expectExactDocumentation(page.getByLabel("Resource detail"), ["machineApi"]);
  await page.getByRole("button", { name: "Close details" }).click();

  await navigateFromSidebar(page, "onboarding");
  await workflowAction(page.locator('[data-onboarding-step="expected-machine"]'), "create-expected-machine").click();
  await expectExactDocumentation(workflowDialog(page, "Add expected machine"), ["createExpectedMachine"]);

  await expectAllOfficialAnchorsMarked(page);
  expect(documentationRequests).toEqual([]);
});
