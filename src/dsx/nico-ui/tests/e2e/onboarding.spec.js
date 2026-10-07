// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect, test } = require("./fixtures/nico-api");
const {
  control,
  navigateTo,
  openMockNICo,
  submit,
  workflowDialog
} = require("./support/ui");

function prepareEmptyOnboarding(nicoApi) {
  nicoApi.setSession({
    role: "provider",
    organization: "acme-corp",
    authorizationRoles: ["PROVIDER_ADMIN", "TENANT_ADMIN"],
    serviceAccountMode: false
  });
  Object.assign(nicoApi.state.provider, { org: "acme-corp", orgDisplayName: "Acme Infrastructure Provider" });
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

const onboardingStep = (page, id) => page.locator(`[data-onboarding-step="${id}"]`);

async function closeDetails(page) {
  const close = page.getByRole("button", { name: "Close details" });
  if (await close.isVisible().catch(() => false)) await close.click();
}

test("guides provider and tenant through a complete onboarding dependency chain", async ({ page, nicoApi }) => {
  prepareEmptyOnboarding(nicoApi);
  await openMockNICo(page, nicoApi, "provider");
  await navigateTo(page, "onboarding");
  await expect(page.getByRole("heading", { name: "Guided onboarding", exact: true })).toBeVisible();
  await expect(page.locator("[data-onboarding-phase]")).toHaveCount(3);
  await expect(page.locator(".onboarding-step-index")).toHaveText(Array.from({ length: 13 }, (_, index) => String(index + 1)));
  await expect(onboardingStep(page, "infiniband")).toHaveCount(0);
  await expect(onboardingStep(page, "nvlink")).toHaveCount(0);
  await expect(onboardingStep(page, "site")).toContainText("Completed");

  await onboardingStep(page, "ip-block").getByRole("button", { name: "Create IP Block" }).click();
  let dialog = workflowDialog(page, "Create provider root IP Block");
  await control(dialog, "name").fill("Acme Site A provider overlay");
  await control(dialog, "siteId").selectOption("site-a");
  await control(dialog, "routingType").selectOption("DatacenterOnly");
  await control(dialog, "prefix").fill("10.60.0.0");
  await control(dialog, "prefixLength").fill("16");
  await control(dialog, "protocolVersion").selectOption("IPv4");
  await submit(dialog, "Create IP Block");
  const rootBlock = nicoApi.state.ipBlocks.find((block) => block.name === "Acme Site A provider overlay");
  expect(rootBlock).toMatchObject({ siteId: "site-a", tenantId: null, prefix: "10.60.0.0", prefixLength: 16 });

  await onboardingStep(page, "expected-machine").getByRole("button", { name: "Add expected machine" }).click();
  dialog = workflowDialog(page, "Add expected machine");
  await control(dialog, "name").fill("Acme GB200 node 01");
  await control(dialog, "siteId").selectOption("site-a");
  await control(dialog, "bmcMacAddress").fill("C4:5A:B1:C8:38:0D");
  await control(dialog, "bmcIpAddress").fill("192.0.2.25");
  await control(dialog, "chassisSerialNumber").fill("ACME-GB200-001");
  await control(dialog, "defaultBmcUsername").fill("root");
  await control(dialog, "defaultBmcPassword").fill("demo-password");
  await control(dialog, "manufacturer").fill("NVIDIA");
  await control(dialog, "labels").fill('{"environment":"production","rack":"A1"}');
  await submit(dialog, "Add expected machine");
  const expectedMachine = nicoApi.state.expectedMachines.find((machine) => machine.chassisSerialNumber === "ACME-GB200-001");
  await expect.poll(() => expectedMachine.machineId).toBeTruthy();
  expect(expectedMachine).not.toHaveProperty("defaultBmcUsername");
  expect(expectedMachine).not.toHaveProperty("defaultBmcPassword");
  await expect.poll(() => nicoApi.state.machines.find((machine) => machine.id === expectedMachine.machineId)?.status).toBe("Ready");
  await expect(onboardingStep(page, "machine-discovery")).toContainText("Completed");

  await onboardingStep(page, "tenant-account").getByRole("button", { name: "Invite tenant" }).click();
  dialog = workflowDialog(page, "Create tenant account");
  await control(dialog, "tenantOrg").fill("acme-corp");
  await submit(dialog, "Create invitation");
  const account = nicoApi.state.tenantAccounts.find((candidate) => candidate.tenantOrg === "acme-corp");
  await expect.poll(() => account.status).toBe("Invited");
  expect(nicoApi.lastRequest("POST", "tenant/account")?.organization).toBe("acme-corp");
  await closeDetails(page);

  await page.getByLabel("Operator view").selectOption("tenant");
  await expect(onboardingStep(page, "tenant-account").getByRole("button", { name: "Accept invitation" })).toBeVisible();
  await onboardingStep(page, "tenant-account").getByRole("button", { name: "Accept invitation" }).click();
  dialog = workflowDialog(page, "Accept tenant account invitation");
  await submit(dialog, "Accept invitation");
  expect(nicoApi.state.tenantAccounts.find((candidate) => candidate.id === account.id))
    .toMatchObject({ tenantId: "tenant-a", status: "Ready" });
  expect(nicoApi.lastRequest("PATCH", `tenant/account/${account.id}`)?.organization).toBe("acme-corp");
  await closeDetails(page);

  await page.getByLabel("Operator view").selectOption("provider");
  await onboardingStep(page, "instance-type").getByRole("button", { name: "Create instance type" }).click();
  dialog = workflowDialog(page, "Create instance type");
  await control(dialog, "name").fill("acme.gb200.production");
  await control(dialog, "description").fill("GB200 compute with tenant fabric access");
  await control(dialog, "siteId").selectOption("site-a");
  await control(dialog, "machineCapabilities").fill(JSON.stringify([
    { type: "InfiniBand", name: "MT2910 Family [ConnectX-7]", vendor: "NVIDIA", count: 1 },
    { type: "GPU", name: "H100", vendor: "NVIDIA", deviceType: "NVLink", count: 4 }
  ]));
  await submit(dialog, "Create instance type");
  const instanceType = nicoApi.state.instanceTypes.find((type) => type.name === "acme.gb200.production");
  await expect.poll(() => instanceType.status).toBe("Ready");
  expect(nicoApi.lastRequest("POST", "instance/type")?.organization).toBe("acme-corp");
  await closeDetails(page);

  await onboardingStep(page, "machine-association").getByRole("button", { name: "Associate machines" }).click();
  dialog = workflowDialog(page, "Associate machines");
  await control(dialog, "machineIds").selectOption(expectedMachine.machineId);
  await submit(dialog, "Associate machines");
  await expect.poll(() => nicoApi.state.machines.find((machine) => machine.id === expectedMachine.machineId)?.instanceTypeId).toBe(instanceType.id);

  await onboardingStep(page, "compute-allocation").getByRole("button", { name: "Create compute allocation" }).click();
  dialog = workflowDialog(page, "Create compute allocation");
  await control(dialog, "name").fill("acme-gpu-pool");
  await control(dialog, "tenantId").selectOption("tenant-a");
  await control(dialog, "siteId").selectOption("site-a");
  let constraint = dialog.locator("[data-allocation-constraint-row]").first();
  await expect(control(constraint, "resourceType")).toBeDisabled();
  await expect(control(constraint, "resourceType")).toHaveValue("InstanceType");
  await control(constraint, "resourceTypeId").selectOption(instanceType.id);
  await control(constraint, "constraintValue").fill("1");
  await submit(dialog, "Create compute allocation");
  const computeAllocation = nicoApi.state.allocations.find((allocation) => allocation.name === "acme-gpu-pool");
  await expect.poll(() => computeAllocation.status).toBe("Registered");
  await closeDetails(page);

  await onboardingStep(page, "network-allocation").getByRole("button", { name: "Create network allocation" }).click();
  dialog = workflowDialog(page, "Create network allocation");
  await control(dialog, "name").fill("acme-network");
  await control(dialog, "tenantId").selectOption("tenant-a");
  await control(dialog, "siteId").selectOption("site-a");
  constraint = dialog.locator("[data-allocation-constraint-row]").first();
  await expect(control(constraint, "resourceType")).toBeDisabled();
  await expect(control(constraint, "resourceType")).toHaveValue("IPBlock");
  await control(constraint, "resourceTypeId").selectOption(rootBlock.id);
  await control(constraint, "constraintValue").fill("24");
  await submit(dialog, "Create network allocation");
  const networkAllocation = nicoApi.state.allocations.find((allocation) => allocation.name === "acme-network");
  await expect.poll(() => networkAllocation.status).toBe("Registered");
  const networkConstraint = networkAllocation.allocationConstraints[0];
  const tenantBlock = nicoApi.state.ipBlocks.find((block) => block.id === networkConstraint.derivedResourceId);
  expect(tenantBlock).toMatchObject({ tenantId: "tenant-a", siteId: "site-a", prefixLength: 24 });
  await closeDetails(page);

  await page.getByLabel("Operator view").selectOption("tenant");

  await onboardingStep(page, "vpc").getByRole("button", { name: "Create VPC" }).click();
  dialog = workflowDialog(page, "Create VPC");
  await control(dialog, "name").fill("acme-prod-fnn");
  await control(dialog, "siteId").selectOption("site-a");
  await control(dialog, "networkVirtualizationType").selectOption("FNN");
  await submit(dialog, "Create VPC");
  const fnnVpc = nicoApi.state.vpcs.find((candidate) => candidate.name === "acme-prod-fnn");
  await expect.poll(() => fnnVpc.status).toBe("Ready");
  await closeDetails(page);

  await onboardingStep(page, "address-space").getByRole("button", { name: "Create address space" }).click();
  dialog = workflowDialog(page, "Create address space");
  await control(dialog, "vpcId").selectOption(fnnVpc.id);
  await control(dialog, "name").fill("acme-prod-prefix");
  await control(dialog, "prefixLength").fill("28");
  await control(dialog, "ipBlockId").selectOption(tenantBlock.id);
  await submit(dialog, "Create address space");
  const vpcPrefix = nicoApi.state.vpcPrefixes.find((prefix) => prefix.name === "acme-prod-prefix");
  await expect.poll(() => vpcPrefix.status).toBe("Ready");
  await closeDetails(page);

  await onboardingStep(page, "vpc").getByRole("button", { name: "Create VPC" }).click();
  dialog = workflowDialog(page, "Create VPC");
  await control(dialog, "name").fill("acme-services-ethernet");
  await control(dialog, "siteId").selectOption("site-a");
  await control(dialog, "networkVirtualizationType").selectOption("ETHERNET_VIRTUALIZER");
  await control(dialog, "vni").fill("12501");
  await submit(dialog, "Create VPC");
  const ethernetVpc = nicoApi.state.vpcs.find((candidate) => candidate.name === "acme-services-ethernet");
  await expect.poll(() => ethernetVpc.status).toBe("Ready");
  await closeDetails(page);

  await onboardingStep(page, "address-space").getByRole("button", { name: "Create address space" }).click();
  dialog = workflowDialog(page, "Create address space");
  await control(dialog, "vpcId").selectOption(ethernetVpc.id);
  await control(dialog, "name").fill("acme-services-subnet");
  await control(dialog, "description").fill("IPv4 Subnet for tenant platform services");
  await control(dialog, "prefixLength").fill("28");
  await control(dialog, "ipv4BlockId").selectOption(tenantBlock.id);
  await submit(dialog, "Create address space");
  const subnet = nicoApi.state.subnets.find((candidate) => candidate.name === "acme-services-subnet");
  await expect.poll(() => subnet.status).toBe("Ready");
  expect(`${subnet.ipv4Prefix}/${subnet.prefixLength}`).not.toBe(vpcPrefix.prefix);
  await closeDetails(page);

  await onboardingStep(page, "operating-system").getByRole("button", { name: "Register OS" }).click();
  dialog = workflowDialog(page, "Register raw iPXE operating system");
  await control(dialog, "name").fill("Acme Ubuntu 24.04 GPU");
  await control(dialog, "description").fill("Tenant iPXE and cloud-init profile");
  await control(dialog, "ipxeScript").fill("#!ipxe\ndhcp\nchain https://boot.acme.invalid/ubuntu-24.04.ipxe");
  await control(dialog, "userData").fill("#cloud-config\npackages:\n  - nvidia-container-toolkit");
  await submit(dialog, "Register OS");
  const operatingSystem = nicoApi.state.operatingSystems.find((os) => os.name === "Acme Ubuntu 24.04 GPU");
  expect(operatingSystem).toMatchObject({ tenantId: "tenant-a", type: "iPXE", status: "Ready", allowOverride: true });

  await onboardingStep(page, "instance").getByRole("button", { name: "Launch instance" }).click();
  dialog = workflowDialog(page, "Create instance");
  await control(dialog, "name").fill("acme-worker-01");
  await control(dialog, "tenantId").selectOption("tenant-a");
  await control(dialog, "siteId").selectOption("site-a");
  await control(dialog, "instanceTypeId").selectOption(instanceType.id);
  await control(dialog, "vpcId").selectOption(fnnVpc.id);
  await control(dialog, "operatingSystemId").selectOption(operatingSystem.id);
  await control(dialog, "interfaces").fill(JSON.stringify([{ vpcPrefixId: vpcPrefix.id, isPhysical: true }]));
  await control(dialog, "labels").fill('{"environment":"production","owner":"acme-platform"}');
  await control(dialog, "phoneHomeEnabled").check();
  await submit(dialog, "Launch instance");
  const instance = nicoApi.state.instances.find((candidate) => candidate.name === "acme-worker-01");
  await expect.poll(() => instance.status).toBe("Ready");
  expect(nicoApi.lastRequest("POST", "instance")?.body).toMatchObject({
    tenantId: "tenant-a",
    instanceTypeId: instanceType.id,
    vpcId: fnnVpc.id,
    operatingSystemId: operatingSystem.id,
    interfaces: [{ vpcPrefixId: vpcPrefix.id, isPhysical: true }]
  });
  expect(nicoApi.lastRequest("POST", "instance")?.organization).toBe("acme-corp");
  await expect(page.getByRole("heading", { name: "acme-worker-01" })).toBeVisible();
  await expect(page.getByTestId("instance-status-history")).toContainText("Ready");
  await expect(page.getByTestId("instance-status-history")).toContainText("BootCompleted");
  await closeDetails(page);
  await navigateTo(page, "onboarding");
  await expect(page.locator(".onboarding-progress")).toContainText("13 / 13");
});

test("redacts write-only Expected Machine credentials from rejected request details", async ({ page, nicoApi }) => {
  prepareEmptyOnboarding(nicoApi);
  nicoApi.authorizationRoles = ["PROVIDER_ADMIN"];
  const expectedMachineCollection = nicoApi.expectedMachineCollection.bind(nicoApi);
  nicoApi.expectedMachineCollection = (method, body) => method === "POST"
    ? nicoApi.validationError(`BMC ${body.defaultBmcPassword} was rejected`, {
      defaultBmcUsername: body.defaultBmcUsername,
      defaultBmcPassword: body.defaultBmcPassword,
      apiToken: "server-token-sentinel"
    })
    : expectedMachineCollection(method, body);

  await openMockNICo(page, nicoApi, "provider");
  await navigateTo(page, "onboarding");
  await onboardingStep(page, "expected-machine").getByRole("button", { name: "Add expected machine" }).click();
  const dialog = workflowDialog(page, "Add expected machine");
  await control(dialog, "siteId").selectOption("site-a");
  await control(dialog, "bmcMacAddress").fill("C4:5A:B1:C8:38:0E");
  await control(dialog, "chassisSerialNumber").fill("ACME-GB200-ERROR");
  await control(dialog, "defaultBmcUsername").fill("Z9");
  await control(dialog, "defaultBmcPassword").fill("Q7");
  await dialog.getByRole("button", { name: "Add expected machine", exact: true }).click();

  const alert = dialog.getByRole("alert");
  await expect(alert).toBeVisible();
  await expect(alert).toContainText("[redacted]");
  await expect(alert).not.toContainText("Q7");
  await expect(alert).not.toContainText("server-token-sentinel");
  await expect(alert).not.toContainText("Z9");
  await expect(control(dialog, "defaultBmcUsername")).toHaveValue("");
  await expect(control(dialog, "defaultBmcPassword")).toHaveValue("");
});

test("clears Expected Machine credentials before local JSON validation", async ({ page, nicoApi }) => {
  prepareEmptyOnboarding(nicoApi);
  nicoApi.authorizationRoles = ["PROVIDER_ADMIN"];

  await openMockNICo(page, nicoApi, "provider");
  await navigateTo(page, "onboarding");
  await onboardingStep(page, "expected-machine").getByRole("button", { name: "Add expected machine" }).click();
  const dialog = workflowDialog(page, "Add expected machine");
  await control(dialog, "siteId").selectOption("site-a");
  await control(dialog, "bmcMacAddress").fill("C4:5A:B1:C8:38:0F");
  await control(dialog, "chassisSerialNumber").fill("ACME-GB200-INVALID-JSON");
  await control(dialog, "defaultBmcUsername").fill("ephemeral-admin");
  await control(dialog, "defaultBmcPassword").fill("ephemeral-password");
  await control(dialog, "labels").fill("{");
  await dialog.getByRole("button", { name: "Add expected machine", exact: true }).click();

  await expect(dialog.getByRole("alert")).toBeVisible();
  await expect(control(dialog, "defaultBmcUsername")).toHaveValue("");
  await expect(control(dialog, "defaultBmcPassword")).toHaveValue("");
  expect(nicoApi.matchingRequests("POST", "expected-machine")).toHaveLength(0);
});

test("redacts submitted OS boot content from rejected request details", async ({ page, nicoApi }) => {
  nicoApi.authorizationRoles = ["TENANT_ADMIN"];
  const operatingSystemCollection = nicoApi.operatingSystemCollection.bind(nicoApi);
  nicoApi.operatingSystemCollection = (method, body) => method === "POST"
    ? nicoApi.validationError(`Rejected ${body.ipxeScript} with ${body.userData}`, {
      ipxeScript: body.ipxeScript,
      userData: body.userData,
      apiToken: "server-os-token-sentinel"
    })
    : operatingSystemCollection(method, body);

  await openMockNICo(page, nicoApi, "tenant");
  await page.locator('.nav-item[data-view="configuration"]').click();
  await page.locator('[data-workflow-action="create-operating-system"]').click();
  const dialog = workflowDialog(page, "Register raw iPXE operating system");
  await expect(control(dialog, "ipxeScript")).toHaveValue("");
  await control(dialog, "name").fill("Rejected secure OS");
  await control(dialog, "ipxeScript").fill("#!ipxe\nchain https://boot.example.com/os.ipxe?sig=signed-boot-token");
  await control(dialog, "userData").fill("#cloud-config\npassword: cloud-init-password");
  await dialog.getByRole("button", { name: "Register OS", exact: true }).click();

  const alert = dialog.getByRole("alert");
  await expect(alert).toBeVisible();
  await expect(alert).toContainText("[redacted]");
  await expect(alert).not.toContainText("signed-boot-token");
  await expect(alert).not.toContainText("cloud-init-password");
  await expect(alert).not.toContainText("server-os-token-sentinel");
});

test("rejects a discovered Machine linked from the wrong Site", async ({ page, nicoApi }) => {
  prepareEmptyOnboarding(nicoApi);
  nicoApi.authorizationRoles = ["PROVIDER_ADMIN"];
  const machineResource = nicoApi.machineResource.bind(nicoApi);
  nicoApi.machineResource = (method, id) => {
    const response = machineResource(method, id);
    if (method !== "GET" || !response?.body?.id?.startsWith("machine-e2e-")) return response;
    return { ...response, body: { ...response.body, siteId: "site-disabled" } };
  };

  await openMockNICo(page, nicoApi, "provider");
  await navigateTo(page, "onboarding");
  await onboardingStep(page, "expected-machine").getByRole("button", { name: "Add expected machine" }).click();
  const dialog = workflowDialog(page, "Add expected machine");
  await control(dialog, "siteId").selectOption("site-a");
  await control(dialog, "bmcMacAddress").fill("C4:5A:B1:C8:38:0F");
  await control(dialog, "chassisSerialNumber").fill("ACME-WRONG-SITE");
  await submit(dialog, "Add expected machine");

  const toast = page.locator("#nico-toast");
  await expect(toast).toContainText("Machine discovery tracking failed");
  await expect(toast).toContainText("wrong-Site");
  await expect(toast).not.toContainText("Machine discovered");
  await expect(onboardingStep(page, "machine-discovery")).not.toContainText("Completed");
});

test("creates and converges an Expected Machine for a targeted Tenant admin", async ({ page, nicoApi }) => {
  nicoApi.authorizationRoles = ["TENANT_ADMIN"];
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "onboarding");
  await onboardingStep(page, "expected-machine").getByRole("button", { name: "Add expected machine" }).click();
  const dialog = workflowDialog(page, "Add expected machine");
  await expect(control(dialog, "siteId").locator('option[value="site-a"]')).toHaveCount(1);
  await expect(control(dialog, "siteId").locator('option[value="site-disabled"]')).toHaveCount(0);
  await control(dialog, "siteId").selectOption("site-a");
  await control(dialog, "bmcMacAddress").fill("C4:5A:B1:C8:38:10");
  await control(dialog, "chassisSerialNumber").fill("TENANT-TARGETED-001");
  await submit(dialog, "Add expected machine");

  const created = nicoApi.state.expectedMachines.find((machine) => machine.chassisSerialNumber === "TENANT-TARGETED-001");
  expect(created).toBeTruthy();
  await expect.poll(() => created.machineId).not.toBeNull();
  await expect(onboardingStep(page, "expected-machine")).toContainText("Completed");
  await expect(onboardingStep(page, "machine-discovery")).toContainText("Completed");
});

for (const nativeNetworking of [true, false]) {
  test(`creates every onboarding resource without typing (${nativeNetworking ? "FNN" : "Ethernet"})`, async ({ page, nicoApi }) => {
    prepareEmptyOnboarding(nicoApi);
    nicoApi.state.sites.find((site) => site.id === "site-a").capabilities.nativeNetworking = nativeNetworking;
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "onboarding");
    const create = async (step, action, title = action, submitLabel = action) => {
      await closeDetails(page);
      await onboardingStep(page, step).getByRole("button", { name: action, exact: true }).click();
      const dialog = workflowDialog(page, title);
      await expect(dialog).toBeVisible();
      await expect.poll(() => dialog.locator("form").evaluate((form) => form.checkValidity())).toBe(true);
      await submit(dialog, submitLabel);
      if (action !== "Invite tenant" && step !== "instance") await expect(onboardingStep(page, step)).toContainText("Completed");
    };
    await create("ip-block", "Create IP Block", "Create provider root IP Block");
    expect(nicoApi.state.ipBlocks[0]).toMatchObject({ prefix: "10.60.0.0", prefixLength: 16, tenantId: null });
    await create("expected-machine", "Add expected machine");
    await expect.poll(() => nicoApi.state.expectedMachines[0]?.machineId).toBeTruthy();
    await expect(onboardingStep(page, "machine-discovery")).toContainText("Completed");
    await create("tenant-account", "Invite tenant", "Create tenant account", "Create invitation");
    await page.getByLabel("Operator view").selectOption("tenant");
    await create("tenant-account", "Accept invitation", "Accept tenant account invitation");
    await page.getByLabel("Operator view").selectOption("provider");
    await create("instance-type", "Create instance type");
    await create("machine-association", "Associate machines");
    await create("compute-allocation", "Create compute allocation");
    await create("network-allocation", "Create network allocation");
    const compute = nicoApi.state.allocations.find((item) => item.name === "dsx-demo-compute-allocation-1");
    const network = nicoApi.state.allocations.find((item) => item.name === "dsx-demo-network-allocation-1");
    expect(compute.allocationConstraints[0]).toMatchObject({ resourceTypeId: nicoApi.state.instanceTypes[0].id, constraintValue: 1 });
    expect(network.allocationConstraints[0]).toMatchObject({ resourceTypeId: nicoApi.state.ipBlocks[0].id, constraintValue: 24 });
    await page.getByLabel("Operator view").selectOption("tenant");
    await create("vpc", "Create VPC");
    await create("address-space", "Create address space");
    await create("operating-system", "Register OS", "Register raw iPXE operating system");
    expect(nicoApi.lastRequest("POST", "operating-system").body).toMatchObject({ ipxeScript: "#!ipxe\nexit", phoneHomeEnabled: false });
    await create("instance", "Launch instance", "Create instance");
    const instance = nicoApi.state.instances.find((item) => item.name === "dsx-demo-worker-1");
    await expect.poll(() => instance?.status).toBe("Ready");
    const createdVpc = nicoApi.state.vpcs.find((item) => item.name === "dsx-demo-vpc-1");
    const addressSpace = (nativeNetworking ? nicoApi.state.vpcPrefixes : nicoApi.state.subnets)[0];
    expect(instance).toMatchObject({ vpcId: createdVpc.id, operatingSystemId: nicoApi.state.operatingSystems[0].id,
      instanceTypeId: nicoApi.state.instanceTypes[0].id });
    expect(instance.interfaces[0]).toMatchObject({ [nativeNetworking ? "vpcPrefixId" : "subnetId"]: addressSpace.id });
    expect(instance.infinibandInterfaces).toEqual([]);
    expect(instance.nvLinkInterfaces).toEqual([]);
    expect(createdVpc.nvLinkLogicalPartitionId).toBeFalsy();
    await closeDetails(page);
    await navigateTo(page, "onboarding");
    await expect(page.locator(".onboarding-progress")).toContainText("13 / 13");
  });
}

test("keeps onboarding defaults editable and avoids duplicate names and root networks", async ({ page, nicoApi }) => {
  prepareEmptyOnboarding(nicoApi);
  await openMockNICo(page, nicoApi, "provider");
  await navigateTo(page, "onboarding");
  await onboardingStep(page, "ip-block").getByRole("button", { name: "Create IP Block" }).click();
  let dialog = workflowDialog(page, "Create provider root IP Block");
  await submit(dialog, "Create IP Block");
  await onboardingStep(page, "ip-block").getByRole("button", { name: "Create IP Block" }).click();
  dialog = workflowDialog(page, "Create provider root IP Block");
  await expect(control(dialog, "name")).toHaveValue("dsx-demo-overlay-2");
  await expect(control(dialog, "prefix")).toHaveValue("10.61.0.0");
  await control(dialog, "name").fill("custom-overlay");
  await control(dialog, "prefix").fill("10.99.0.0");
  await control(dialog, "prefixLength").fill("20");
  await submit(dialog, "Create IP Block");
  expect(nicoApi.state.ipBlocks.find((item) => item.name === "custom-overlay")).toMatchObject({ prefix: "10.99.0.0", prefixLength: 20 });
  await navigateTo(page, "tenants");
  await page.locator('[data-workflow-action="create-instance-type"]').first().click();
  await expect(control(workflowDialog(page, "Create instance type"), "name")).toHaveValue("");
});

test("preserves edited onboarding interfaces when dependent selectors change", async ({ page, nicoApi }) => {
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "onboarding");
  await onboardingStep(page, "instance").getByRole("button", { name: "Launch instance" }).click();
  const dialog = workflowDialog(page, "Create instance");
  await expect(control(dialog, "instanceTypeId")).not.toHaveValue("");
  await expect(control(dialog, "operatingSystemId")).not.toHaveValue("");
  const customInterfaces = '[{"subnetId":"subnet-a","isPhysical":true}]';
  await control(dialog, "interfaces").fill(customInterfaces);
  await control(dialog, "infinibandInterfaces").fill("[]");
  await control(dialog, "instanceTypeId").selectOption("instance-type-a");
  await control(dialog, "vpcId").selectOption("vpc-a");
  await expect(control(dialog, "interfaces")).toHaveValue(customInterfaces);
  await expect(control(dialog, "infinibandInterfaces")).toHaveValue("[]");
});

test("associates the machine used for the suggested instance type when names sort differently", async ({ page, nicoApi }) => {
  const source = structuredClone(nicoApi.state.machines[0]);
  prepareEmptyOnboarding(nicoApi);
  Object.assign(source, { id: "machine-z", controllerMachineId: "machine-z", instanceTypeId: null, instanceId: null, isAssigned: false, status: "Ready" });
  nicoApi.state.machines = [source, { ...structuredClone(source), id: "machine-a", controllerMachineId: "machine-a", machineCapabilities: [] }];
  await openMockNICo(page, nicoApi, "provider");
  await navigateTo(page, "onboarding");
  await onboardingStep(page, "instance-type").getByRole("button", { name: "Create instance type" }).click();
  await submit(workflowDialog(page, "Create instance type"), "Create instance type");
  await expect(onboardingStep(page, "instance-type")).toContainText("Completed");
  await onboardingStep(page, "machine-association").getByRole("button", { name: "Associate machines" }).click();
  const dialog = workflowDialog(page, "Associate machines");
  await expect(control(dialog, "machineIds")).toHaveValues(["machine-z"]);
  await submit(dialog, "Associate machines");
  await expect(onboardingStep(page, "machine-association")).toContainText("Completed");
  expect(nicoApi.state.machineAssociations[0].machineId).toBe("machine-z");
});
