// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { API_PREFIX, expect, test } = require("./fixtures/nico-api");
const {
  control,
  expectTotal,
  navigateTo,
  openMockNICo,
  resource,
  submit,
  workflowAction,
  workflowDialog
} = require("./support/ui");

async function expectCollectionRefresh(nicoApi, path, previousCount) {
  await expect.poll(() => nicoApi.matchingRequests("GET", path).length).toBeGreaterThan(previousCount);
}

async function expectReady(nicoApi, collection, id) {
  await expect.poll(() => nicoApi.state[collection].find((item) => item.id === id)?.status).toBe("Ready");
}

async function browserApi(page, method, path, body) {
  return page.evaluate(async ({ prefix, method: requestMethod, path: requestPath, body: requestBody }) => {
    const response = await fetch(`${prefix}${requestPath}`, {
      method: requestMethod,
      headers: requestBody === undefined ? {} : { "Content-Type": "application/json" },
      body: requestBody === undefined ? undefined : JSON.stringify(requestBody)
    });
    const text = await response.text();
    return {
      status: response.status,
      body: text ? JSON.parse(text) : undefined
    };
  }, { prefix: API_PREFIX, method, path, body });
}

async function openNetwork(page, nicoApi) {
  await openMockNICo(page, nicoApi, "tenant");
  await navigateTo(page, "network");
  await expect(page.getByRole("heading", { name: "Network", exact: true })).toBeVisible();
}

test.describe("tenant network CRUD and reconciliation", () => {
  test("creates a classic VPC and subnet, converts it to FNN, and manages its prefix", async ({ page, nicoApi }) => {
    await openNetwork(page, nicoApi);
    await expectTotal(page, "vpc-total", 2);
    await expectTotal(page, "address-space-total", 3);

    const initialVpcRefreshes = nicoApi.matchingRequests("GET", "vpc").length;
    await workflowAction(page, "create-vpc").click();
    let dialog = workflowDialog(page, "Create VPC");
    await control(dialog, "name").fill("E2E network lifecycle");
    await control(dialog, "description").fill("Created through the network Playwright workflow");
    await control(dialog, "siteId").selectOption("site-a");
    await control(dialog, "networkVirtualizationType").selectOption("FNN");
    await expect(control(dialog, "routingProfile")).toBeEnabled();
    await expect(control(dialog, "routingProfile").locator("option")).toHaveText([
      "Use site default",
      "internal",
      "external",
      "privileged-internal"
    ]);
    await control(dialog, "networkVirtualizationType").selectOption("ETHERNET_VIRTUALIZER");
    await control(dialog, "vni").fill("12501");
    await control(dialog, "labels").fill('{"purpose":"network-e2e"}');
    await submit(dialog, "Create VPC");

    expect(nicoApi.lastRequest("POST", "vpc")?.body).toEqual({
      name: "E2E network lifecycle",
      siteId: "site-a",
      description: "Created through the network Playwright workflow",
      networkVirtualizationType: "ETHERNET_VIRTUALIZER",
      vni: 12501,
      labels: { purpose: "network-e2e" }
    });
    await expectCollectionRefresh(nicoApi, "vpc", initialVpcRefreshes);
    const vpc = nicoApi.state.vpcs.find((candidate) => candidate.name === "E2E network lifecycle");
    expect(vpc).toBeTruthy();
    await expectReady(nicoApi, "vpcs", vpc.id);
    await expectTotal(page, "vpc-total", 3);
    await expect(resource(page, "vpc", vpc.id)).toContainText("Ready");
    expect(vpc.statusHistory.map((entry) => entry.status)).toEqual(["Pending", "Configuring", "Ready"]);

    await workflowAction(page, "edit-vpc").click();
    dialog = workflowDialog(page, "Update VPC");
    await control(dialog, "name").fill("E2E network lifecycle updated");
    await control(dialog, "description").fill("Updated before topology conversion");
    await control(dialog, "labels").fill('{"purpose":"network-e2e","revision":"2"}');
    await submit(dialog, "Save VPC");
    expect(nicoApi.lastRequest("PATCH", `vpc/${vpc.id}`)?.body).toEqual({
      name: "E2E network lifecycle updated",
      description: "Updated before topology conversion",
      labels: { purpose: "network-e2e", revision: "2" }
    });
    await expectReady(nicoApi, "vpcs", vpc.id);

    await navigateTo(page, "network");
    await workflowAction(page, "create-address-space").click();
    dialog = workflowDialog(page, "Create address space");
    await control(dialog, "vpcId").selectOption(vpc.id);
    await control(dialog, "name").fill("E2E classic subnet");
    await control(dialog, "description").fill("Classic address space before FNN conversion");
    await control(dialog, "prefixLength").fill("29");
    await control(dialog, "ipv4BlockId").selectOption("ip-block-derived-tenant-a");
    await submit(dialog, "Create address space");

    expect(nicoApi.lastRequest("POST", "subnet")?.body).toEqual({
      name: "E2E classic subnet",
      vpcId: vpc.id,
      prefixLength: 29,
      description: "Classic address space before FNN conversion",
      ipv4BlockId: "ip-block-derived-tenant-a"
    });
    const subnet = nicoApi.state.subnets.find((candidate) => candidate.name === "E2E classic subnet");
    expect(subnet).toBeTruthy();
    await expectReady(nicoApi, "subnets", subnet.id);
    await expectTotal(page, "address-space-total", 4);
    await expect(resource(page, "subnet", subnet.id)).toContainText("Ready");

    await workflowAction(page, "edit-subnet").click();
    dialog = workflowDialog(page, "Update subnet");
    await control(dialog, "name").fill("E2E classic subnet updated");
    await control(dialog, "description").fill("Ready to remove before conversion");
    await submit(dialog, "Save subnet");
    expect(nicoApi.lastRequest("PATCH", `subnet/${subnet.id}`)?.body).toEqual({
      name: "E2E classic subnet updated",
      description: "Ready to remove before conversion"
    });
    await expectReady(nicoApi, "subnets", subnet.id);

    await workflowAction(page, "delete-subnet").click();
    await submit(workflowDialog(page, "Delete subnet"), "Delete subnet");
    expect(nicoApi.lastRequest("DELETE", `subnet/${subnet.id}`)).toBeTruthy();
    await expect(resource(page, "subnet", subnet.id)).toHaveCount(0, { timeout: 7_500 });
    await expectTotal(page, "address-space-total", 3);

    await resource(page, "vpc", vpc.id).click();
    await workflowAction(page, "convert-vpc-to-fnn").click();
    await submit(workflowDialog(page, "Convert VPC to FNN"), "Convert to FNN");
    expect(nicoApi.lastRequest("PATCH", `vpc/${vpc.id}/virtualization`)?.body).toEqual({
      networkVirtualizationType: "FNN"
    });
    await expectReady(nicoApi, "vpcs", vpc.id);
    await expect(page.getByLabel("Resource detail")).toContainText("FNN");

    await navigateTo(page, "network");
    await workflowAction(page, "create-address-space").click();
    dialog = workflowDialog(page, "Create address space");
    await control(dialog, "vpcId").selectOption(vpc.id);
    await expect(control(dialog, "description")).toBeDisabled();
    await control(dialog, "name").fill("E2E FNN prefix");
    await control(dialog, "prefixLength").fill("29");
    await control(dialog, "ipBlockId").selectOption("ip-block-derived-tenant-a");
    await submit(dialog, "Create address space");

    expect(nicoApi.lastRequest("POST", "vpc-prefix")?.body).toEqual({
      name: "E2E FNN prefix",
      vpcId: vpc.id,
      ipBlockId: "ip-block-derived-tenant-a",
      prefixLength: 29
    });
    const prefix = nicoApi.state.vpcPrefixes.find((candidate) => candidate.name === "E2E FNN prefix");
    expect(prefix).toBeTruthy();
    await expectReady(nicoApi, "vpcPrefixes", prefix.id);
    await expectTotal(page, "address-space-total", 4);
    await expect(resource(page, "vpcPrefix", prefix.id)).toContainText("Ready");

    await workflowAction(page, "edit-vpc-prefix").click();
    dialog = workflowDialog(page, "Update FNN prefix");
    await control(dialog, "name").fill("E2E FNN prefix updated");
    await submit(dialog, "Save FNN prefix");
    expect(nicoApi.lastRequest("PATCH", `vpc-prefix/${prefix.id}`)?.body).toEqual({
      name: "E2E FNN prefix updated"
    });
    await expectReady(nicoApi, "vpcPrefixes", prefix.id);

    await workflowAction(page, "delete-vpc-prefix").click();
    await submit(workflowDialog(page, "Delete FNN prefix"), "Delete FNN prefix");
    expect(nicoApi.lastRequest("DELETE", `vpc-prefix/${prefix.id}`)).toBeTruthy();
    await expect(resource(page, "vpcPrefix", prefix.id)).toHaveCount(0, { timeout: 7_500 });
    await expectTotal(page, "address-space-total", 3);

    await resource(page, "vpc", vpc.id).click();
    await workflowAction(page, "delete-vpc").click();
    await submit(workflowDialog(page, "Delete VPC"), "Delete VPC");
    expect(nicoApi.lastRequest("DELETE", `vpc/${vpc.id}`)).toBeTruthy();
    await expect(resource(page, "vpc", vpc.id)).toHaveCount(0, { timeout: 7_500 });
    await expectTotal(page, "vpc-total", 2);
  });

  test("treats a legacy VPC with no virtualization type as a classic Subnet parent", async ({ page, nicoApi }) => {
    const vpc = nicoApi.state.vpcs.find((candidate) => candidate.id === "vpc-a");
    vpc.networkVirtualizationType = null;
    await openNetwork(page, nicoApi);

    await workflowAction(page, "create-address-space").click();
    const dialog = workflowDialog(page, "Create address space");
    await control(dialog, "vpcId").selectOption(vpc.id);
    await expect(control(dialog, "ipv4BlockId")).toBeEnabled();
    await expect(control(dialog, "ipBlockId")).toBeDisabled();
    await control(dialog, "name").fill("Legacy classic subnet");
    await control(dialog, "prefixLength").fill("29");
    await control(dialog, "ipv4BlockId").selectOption("ip-block-derived-tenant-a");
    await submit(dialog, "Create address space");

    expect(nicoApi.lastRequest("POST", "subnet")?.body).toEqual({
      name: "Legacy classic subnet",
      vpcId: vpc.id,
      prefixLength: 29,
      ipv4BlockId: "ip-block-derived-tenant-a"
    });
    const subnet = nicoApi.state.subnets.find((candidate) => candidate.name === "Legacy classic subnet");
    await expectReady(nicoApi, "subnets", subnet.id);
  });

  test("accepts VNI zero from the deployed VPC contract", async ({ page, nicoApi }) => {
    await openNetwork(page, nicoApi);

    await workflowAction(page, "create-vpc").click();
    const dialog = workflowDialog(page, "Create VPC");
    await control(dialog, "name").fill("E2E VNI zero");
    await control(dialog, "siteId").selectOption("site-a");
    await control(dialog, "networkVirtualizationType").selectOption("ETHERNET_VIRTUALIZER");
    await control(dialog, "vni").fill("0");
    await submit(dialog, "Create VPC");

    expect(nicoApi.lastRequest("POST", "vpc")?.body).toEqual({
      name: "E2E VNI zero",
      siteId: "site-a",
      networkVirtualizationType: "ETHERNET_VIRTUALIZER",
      vni: 0,
      labels: {}
    });
    const vpc = nicoApi.state.vpcs.find((candidate) => candidate.name === "E2E VNI zero");
    await expectReady(nicoApi, "vpcs", vpc.id);
    expect(vpc.requestedVni).toBe(0);
  });

  test("blocks registered-site-only network workflows when a Site is merely Ready", async ({ page, nicoApi }) => {
    const site = nicoApi.state.sites.find((candidate) => candidate.id === "site-a");
    site.status = "Ready";
    nicoApi.state.instances.forEach((instance) => {
      instance.interfaces = [];
      instance.secondaryVpcIds = [];
      if (instance.vpcId === "vpc-a") instance.vpcId = "vpc-secondary";
    });
    nicoApi.state.vpcs.push({
      ...nicoApi.state.vpcs.find((candidate) => candidate.id === "vpc-a"),
      id: "vpc-site-registration-check",
      name: "Registration check VPC",
      networkVirtualizationType: "FLAT",
      status: "Ready",
      statusHistory: []
    });
    await openNetwork(page, nicoApi);

    await expect(workflowAction(page, "create-vpc")).toHaveCount(0);
    const subnetPostCount = nicoApi.matchingRequests("POST", "subnet").length;
    await workflowAction(page, "create-address-space").click();
    let dialog = workflowDialog(page, "Create address space");
    await expect(dialog.getByRole("alert")).toContainText(/requires Site .* to be Registered.*Ready/i);
    await expect(dialog.getByRole("button", { name: "Create address space", exact: true })).toBeDisabled();
    expect(nicoApi.matchingRequests("POST", "subnet")).toHaveLength(subnetPostCount);
    await dialog.getByRole("button", { name: "Cancel" }).click();

    const subnetDeleteCount = nicoApi.matchingRequests("DELETE", "subnet/subnet-a").length;
    await resource(page, "subnet", "subnet-a").click();
    await workflowAction(page, "delete-subnet").click();
    dialog = workflowDialog(page, "Delete subnet");
    await expect(dialog.getByRole("alert")).toContainText(/Registered.*Ready/i);
    await expect(dialog.getByRole("button", { name: "Delete subnet", exact: true })).toBeDisabled();
    expect(nicoApi.matchingRequests("DELETE", "subnet/subnet-a")).toHaveLength(subnetDeleteCount);
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await page.getByRole("button", { name: "Close details" }).click();

    const prefixDeleteCount = nicoApi.matchingRequests("DELETE", "vpc-prefix/vpc-prefix-primary-a").length;
    await resource(page, "vpcPrefix", "vpc-prefix-primary-a").click();
    await workflowAction(page, "delete-vpc-prefix").click();
    dialog = workflowDialog(page, "Delete FNN prefix");
    await expect(dialog.getByRole("alert")).toContainText(/Registered.*Ready/i);
    await expect(dialog.getByRole("button", { name: "Delete FNN prefix", exact: true })).toBeDisabled();
    expect(nicoApi.matchingRequests("DELETE", "vpc-prefix/vpc-prefix-primary-a")).toHaveLength(prefixDeleteCount);
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await page.getByRole("button", { name: "Close details" }).click();

    const vpcPath = "vpc/vpc-site-registration-check";
    await resource(page, "vpc", "vpc-site-registration-check").click();
    await workflowAction(page, "convert-vpc-to-fnn").click();
    dialog = workflowDialog(page, "Convert VPC to FNN");
    await expect(dialog.getByRole("alert")).toContainText(/Registered.*Ready/i);
    await expect(dialog.getByRole("button", { name: "Convert to FNN", exact: true })).toBeDisabled();
    expect(nicoApi.matchingRequests("PATCH", `${vpcPath}/virtualization`)).toHaveLength(0);
    await dialog.getByRole("button", { name: "Cancel" }).click();

    await workflowAction(page, "delete-vpc").click();
    dialog = workflowDialog(page, "Delete VPC");
    await expect(dialog.getByRole("alert")).toContainText(/Registered.*Ready/i);
    await expect(dialog.getByRole("button", { name: "Delete VPC", exact: true })).toBeDisabled();
    expect(nicoApi.matchingRequests("DELETE", vpcPath)).toHaveLength(0);
  });

  test("converts an empty non-FNN VPC through its TenantSite without requiring an Allocation", async ({ page, nicoApi }) => {
    const vpc = nicoApi.state.vpcs.find((candidate) => candidate.id === "vpc-a");
    vpc.networkVirtualizationType = "FLAT";
    nicoApi.state.subnets = nicoApi.state.subnets.filter((subnet) => subnet.vpcId !== vpc.id);
    nicoApi.state.instances.find((instance) => instance.id === "instance-a").vpcId = "vpc-secondary";
    nicoApi.state.allocations = nicoApi.state.allocations.filter((allocation) => allocation.siteId !== vpc.siteId);
    await openNetwork(page, nicoApi);

    await resource(page, "vpc", vpc.id).click();
    await expect(workflowAction(page, "edit-vpc")).toHaveCount(0);
    await workflowAction(page, "convert-vpc-to-fnn").click();
    await submit(workflowDialog(page, "Convert VPC to FNN"), "Convert to FNN");
    expect(nicoApi.lastRequest("PATCH", `vpc/${vpc.id}/virtualization`)?.body).toEqual({
      networkVirtualizationType: "FNN"
    });
    await expectReady(nicoApi, "vpcs", vpc.id);
    expect(vpc.networkVirtualizationType).toBe("FNN");
  });

  test("queues an immediate subnet delete while its update is still converging", async ({ page, nicoApi }) => {
    nicoApi.state.instances.forEach((instance) => {
      instance.interfaces = (instance.interfaces || []).filter((networkInterface) => networkInterface.subnetId !== "subnet-a");
    });
    await openNetwork(page, nicoApi);
    await resource(page, "subnet", "subnet-a").click();
    await workflowAction(page, "edit-subnet").click();
    const updateDialog = workflowDialog(page, "Update subnet");

    let releaseMutationRefresh;
    const mutationRefreshGate = new Promise((resolve) => { releaseMutationRefresh = resolve; });
    let patchAccepted = false;
    let mutationRefreshHeld = false;
    const originalFulfill = nicoApi.fulfill.bind(nicoApi);
    nicoApi.fulfill = async (route, status, body, headers) => {
      const request = route.request();
      const url = new URL(request.url());
      const path = decodeURIComponent(url.pathname.slice(url.pathname.indexOf(API_PREFIX) + API_PREFIX.length)).replace(/\/+$/, "");
      const method = request.method();

      if (method === "PATCH" && path === "subnet/subnet-a") patchAccepted = true;
      if (patchAccepted && !mutationRefreshHeld && method === "GET" && path === "subnet") {
        mutationRefreshHeld = true;
        await mutationRefreshGate;
      }
      await originalFulfill(route, status, body, headers);
    };

    await control(updateDialog, "description").fill("Update with an immediate queued delete");
    await submit(updateDialog, "Save subnet");
    await expect.poll(() => mutationRefreshHeld).toBe(true);
    await expect(workflowAction(page, "delete-subnet")).toBeVisible();
    await expect(workflowAction(page, "delete-subnet")).toBeDisabled();

    const deleteClick = workflowAction(page, "delete-subnet").click();
    releaseMutationRefresh();
    await deleteClick;

    const deleteDialog = workflowDialog(page, "Delete subnet");
    await expect(deleteDialog).toBeVisible();
    await submit(deleteDialog, "Delete subnet");
    expect(nicoApi.lastRequest("DELETE", "subnet/subnet-a")).toBeTruthy();
    await expect(resource(page, "subnet", "subnet-a")).toHaveCount(0, { timeout: 7_500 });
  });

  test("uses explicit empty strings for VPC detach and clear operations", async ({ page, nicoApi }) => {
    const vpc = nicoApi.state.vpcs.find((candidate) => candidate.id === "vpc-secondary");
    vpc.networkSecurityGroupId = "nsg-e2e-attached";
    await openNetwork(page, nicoApi);

    await resource(page, "vpc", vpc.id).click();
    await workflowAction(page, "edit-vpc").click();
    const dialog = workflowDialog(page, "Update VPC");
    await control(dialog, "description").fill("");
    await control(dialog, "clearNetworkSecurityGroup").check();
    await control(dialog, "nvLinkLogicalPartitionId").selectOption("");
    await submit(dialog, "Save VPC");

    expect(nicoApi.lastRequest("PATCH", `vpc/${vpc.id}`)?.body).toEqual({
      name: "Tenant Alpha secondary VPC",
      description: "",
      labels: { environment: "e2e", fabric: "fnn" },
      networkSecurityGroupId: "",
      nvLinkLogicalPartitionId: ""
    });
    await expectReady(nicoApi, "vpcs", vpc.id);
    expect(vpc.description).toBe("");
    expect(vpc.networkSecurityGroupId).toBeNull();
    expect(vpc.nvLinkLogicalPartitionId).toBeNull();
  });

  test("converges Go-shaped routing-profile overrides with explicit null fields", async ({ page, nicoApi }) => {
    await openNetwork(page, nicoApi);
    const vpc = nicoApi.state.vpcs.find((candidate) => candidate.id === "vpc-secondary");

    await resource(page, "vpc", vpc.id).click();
    await workflowAction(page, "edit-vpc").click();
    let dialog = workflowDialog(page, "Update VPC");
    await control(dialog, "routingProfileOverrides").fill('{"leakDefaultRouteFromUnderlay":true}');
    await submit(dialog, "Save VPC");
    expect(nicoApi.lastRequest("PATCH", `vpc/${vpc.id}`)?.body.routingProfileOverrides).toEqual({
      leakDefaultRouteFromUnderlay: true
    });
    await expect(page.getByRole("status")).toContainText("VPC converged", { timeout: 7_500 });
    expect(vpc.routingProfileOverrides).toEqual({
      routeTargetImports: null,
      routeTargetsOnExports: null,
      leakDefaultRouteFromUnderlay: true,
      leakTenantHostRoutesToUnderlay: null,
      tenantLeakCommunitiesAccepted: null,
      acceptedLeaksFromUnderlay: null,
      allowedAnycastPrefixes: null
    });

    await workflowAction(page, "edit-vpc").click();
    dialog = workflowDialog(page, "Update VPC");
    await control(dialog, "routingProfileOverrides").fill("{}");
    await submit(dialog, "Save VPC");
    expect(nicoApi.lastRequest("PATCH", `vpc/${vpc.id}`)?.body.routingProfileOverrides).toEqual({});
    await expect(page.getByRole("status")).toContainText("VPC converged", { timeout: 7_500 });
    expect(Object.values(vpc.routingProfileOverrides)).toEqual(Array(7).fill(null));
  });

  test("blocks a VPC default NVLink change while an Instance consumes it", async ({ page, nicoApi }) => {
    const instance = nicoApi.state.instances.find((candidate) => candidate.id === "instance-a");
    instance.vpcId = "vpc-secondary";
    instance.interfaces = [{ vpcId: "vpc-secondary", ipFamilies: ["IPv4"], isPhysical: true }];
    await openNetwork(page, nicoApi);

    await resource(page, "vpc", "vpc-secondary").click();
    await workflowAction(page, "edit-vpc").click();
    let dialog = workflowDialog(page, "Update VPC");
    await expect(control(dialog, "nvLinkLogicalPartitionId")).toBeDisabled();
    await expect(control(dialog, "clearNVLinkLogicalPartition")).toBeDisabled();
    await expect(dialog).toContainText("1 primary-VPC Instance");
    await dialog.getByRole("button", { name: "Cancel" }).click();

    await navigateTo(page, "instances");
    await resource(page, "instance", instance.id).click();
    await workflowAction(page, "edit-instance").click();
    dialog = workflowDialog(page, "Edit instance");
    await expect(control(dialog, "nvLinkInterfaces")).toBeDisabled();
    await expect(dialog).toContainText("current NICo does not remove existing InfiniBand or NVLink rows");
    await expect(dialog).toContainText("VPC-default NVLink rows remain read-only");
  });

  test("blocks assigning a first VPC default when a primary Instance already has NVLink rows", async ({ page, nicoApi }) => {
    await openNetwork(page, nicoApi);

    await resource(page, "vpc", "vpc-a").click();
    await workflowAction(page, "edit-vpc").click();
    const dialog = workflowDialog(page, "Update VPC");
    await expect(control(dialog, "nvLinkLogicalPartitionId")).toBeDisabled();
    await expect(dialog).toContainText("1 primary-VPC Instance");
  });

  test("does not offer or submit a stale VPC NVLink default clear after site capability is disabled", async ({ page, nicoApi }) => {
    nicoApi.state.sites.find((candidate) => candidate.id === "site-a").capabilities.nvLinkPartition = false;
    nicoApi.state.instances.forEach((instance) => {
      if (instance.vpcId === "vpc-secondary") instance.vpcId = "vpc-a";
    });
    await openNetwork(page, nicoApi);

    await resource(page, "vpc", "vpc-secondary").click();
    await workflowAction(page, "edit-vpc").click();
    const dialog = workflowDialog(page, "Update VPC");
    const clearControl = control(dialog, "clearNVLinkLogicalPartition");
    await expect(control(dialog, "nvLinkLogicalPartitionId")).toBeDisabled();
    await expect(clearControl).toBeDisabled();
    await expect(dialog).toContainText(/no longer advertises NVLink partition support/i);

    const patchCount = nicoApi.matchingRequests("PATCH", "vpc/vpc-secondary").length;
    await clearControl.evaluate((element) => { element.disabled = false; });
    await clearControl.check();
    await dialog.getByRole("button", { name: "Save VPC", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText(/does not advertise NVLink partition support/i);
    expect(nicoApi.matchingRequests("PATCH", "vpc/vpc-secondary")).toHaveLength(patchCount);
  });

  test("blocks fabric removals and vendor-only edits that deployed NICo treats as no-ops", async ({ page, nicoApi }) => {
    const instance = nicoApi.state.instances.find((candidate) => candidate.id === "instance-a");
    const instanceType = nicoApi.state.instanceTypes.find((candidate) => candidate.id === instance.instanceTypeId);
    instanceType.machineCapabilities.find((capability) => capability.type === "InfiniBand").inactiveDevices = [];
    instance.infinibandInterfaces.push({
      ...instance.infinibandInterfaces[0],
      id: "infiniband-instance-a-2",
      deviceInstance: 1,
      guid: "946dae0300339401"
    });
    instance.nvLinkInterfaces.push({
      ...instance.nvLinkInterfaces[0],
      id: "nvlink-instance-a-2",
      deviceInstance: 1,
      gpuGuid: "gpu-guid-instance-a-2"
    });
    await openNetwork(page, nicoApi);
    await navigateTo(page, "instances");
    await resource(page, "instance", instance.id).click();
    await workflowAction(page, "edit-instance").click();
    const dialog = workflowDialog(page, "Edit instance");
    const patchCount = nicoApi.matchingRequests("PATCH", `instance/${instance.id}`).length;
    const currentInfiniBand = await control(dialog, "infinibandInterfaces").inputValue();
    const currentNVLink = await control(dialog, "nvLinkInterfaces").inputValue();

    await control(dialog, "infinibandInterfaces").fill("[]");
    await dialog.getByRole("button", { name: "Save instance", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText("does not remove existing InfiniBand interfaces");
    expect(nicoApi.matchingRequests("PATCH", `instance/${instance.id}`)).toHaveLength(patchCount);

    await control(dialog, "infinibandInterfaces").fill(currentInfiniBand);
    await control(dialog, "nvLinkInterfaces").fill("[]");
    await dialog.getByRole("button", { name: "Save instance", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText("does not remove existing NVLink interfaces");
    expect(nicoApi.matchingRequests("PATCH", `instance/${instance.id}`)).toHaveLength(patchCount);

    const infiniBandSubset = JSON.parse(currentInfiniBand).slice(0, 1);
    await control(dialog, "nvLinkInterfaces").fill(currentNVLink);
    await control(dialog, "infinibandInterfaces").fill(JSON.stringify(infiniBandSubset));
    await dialog.getByRole("button", { name: "Save instance", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText("only omits existing rows");
    expect(nicoApi.matchingRequests("PATCH", `instance/${instance.id}`)).toHaveLength(patchCount);

    const nvLinkSubset = JSON.parse(currentNVLink).slice(0, 1);
    await control(dialog, "infinibandInterfaces").fill(currentInfiniBand);
    await control(dialog, "nvLinkInterfaces").fill(JSON.stringify(nvLinkSubset));
    await dialog.getByRole("button", { name: "Save instance", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText("only omits existing rows");
    expect(nicoApi.matchingRequests("PATCH", `instance/${instance.id}`)).toHaveLength(patchCount);

    const vendorOnlyEdit = JSON.parse(currentInfiniBand);
    delete vendorOnlyEdit[0].vendor;
    await control(dialog, "nvLinkInterfaces").fill(currentNVLink);
    await control(dialog, "infinibandInterfaces").fill(JSON.stringify(vendorOnlyEdit));
    await dialog.getByRole("button", { name: "Save instance", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText("vendor-only replacement");
    expect(nicoApi.matchingRequests("PATCH", `instance/${instance.id}`)).toHaveLength(patchCount);
  });

  test("does not replay transitional Deleting fabric rows during an Instance edit", async ({ page, nicoApi }) => {
    const instance = nicoApi.state.instances.find((candidate) => candidate.id === "instance-a");
    instance.infinibandInterfaces.push({
      ...instance.infinibandInterfaces[0],
      id: "infiniband-instance-a-deleting",
      deviceInstance: 1,
      guid: "946dae03003394ff",
      status: "Deleting"
    });
    instance.nvLinkInterfaces.push({
      ...instance.nvLinkInterfaces[0],
      id: "nvlink-instance-a-deleting",
      deviceInstance: 1,
      gpuGuid: "gpu-guid-instance-a-deleting",
      status: "Deleting"
    });
    await openNetwork(page, nicoApi);
    await navigateTo(page, "instances");
    await resource(page, "instance", instance.id).click();
    await expect(page.locator('[data-related-kind="infinibandPartition"][data-related-id="ib-partition-a"]')).toHaveCount(2);
    await expect(page.locator('[data-related-kind="nvLinkLogicalPartition"][data-related-id="nvlink-logical-partition-a"]')).toHaveCount(2);

    await workflowAction(page, "edit-instance").click();
    const dialog = workflowDialog(page, "Edit instance");
    const editableInfiniBand = JSON.parse(await control(dialog, "infinibandInterfaces").inputValue());
    const editableNVLink = JSON.parse(await control(dialog, "nvLinkInterfaces").inputValue());
    expect(editableInfiniBand).toHaveLength(1);
    expect(editableNVLink).toHaveLength(1);
    expect(editableInfiniBand[0].deviceInstance).toBe(0);
    expect(editableNVLink[0].deviceInstance).toBe(0);

    await control(dialog, "description").fill("Unrelated edit while fabric cleanup is in progress");
    await submit(dialog, "Save instance");
    const request = nicoApi.lastRequest("PATCH", `instance/${instance.id}`)?.body;
    expect(request.infinibandInterfaces).toHaveLength(1);
    expect(request.nvLinkInterfaces).toHaveLength(1);
    expect(request.infinibandInterfaces[0].deviceInstance).toBe(0);
    expect(request.nvLinkInterfaces[0].deviceInstance).toBe(0);
    await expect(page.getByRole("status")).toContainText("Instance Ready", { timeout: 7_500 });
    expect(instance.infinibandInterfaces.some((networkInterface) => networkInterface.status === "Deleting")).toBe(true);
    expect(instance.nvLinkInterfaces.some((networkInterface) => networkInterface.status === "Deleting")).toBe(true);
  });

  test("requires a current site Allocation for VPC and InfiniBand updates", async ({ page, nicoApi }) => {
    nicoApi.state.allocations = nicoApi.state.allocations.filter((allocation) => allocation.siteId !== "site-a");
    await openNetwork(page, nicoApi);

    await resource(page, "vpc", "vpc-a").click();
    await expect(workflowAction(page, "edit-vpc")).toHaveCount(0);
    await expect(workflowAction(page, "delete-vpc")).toBeVisible();

    await page.getByRole("button", { name: "Close details" }).click();
    await resource(page, "infinibandPartition", "ib-partition-a").click();
    await expect(workflowAction(page, "edit-infiniband-partition")).toHaveCount(0);
    await expect(workflowAction(page, "delete-infiniband-partition")).toBeVisible();
  });

  test("surfaces canonical detail failures instead of presenting list rows as authoritative detail", async ({ page, nicoApi }) => {
    const cases = [
      ["vpc", "vpc-a", "vpc/vpc-a"],
      ["subnet", "subnet-a", "subnet/subnet-a"],
      ["vpcPrefix", "vpc-prefix-primary-a", "vpc-prefix/vpc-prefix-primary-a"],
      ["infinibandPartition", "ib-partition-a", "infiniband-partition/ib-partition-a"],
      ["nvLinkLogicalPartition", "nvlink-logical-partition-a", "nvlink-logical-partition/nvlink-logical-partition-a"]
    ];
    cases.forEach(([, , path]) => nicoApi.denials.add(`GET ${path}`));
    await openNetwork(page, nicoApi);

    for (const [kind, id] of cases) {
      await resource(page, kind, id).click();
      await expect(page.getByTestId("canonical-detail-state")).toContainText("Canonical detail unavailable");
      await expect(page.getByTestId("canonical-detail-state")).toContainText("HTTP 403");
      await page.getByRole("button", { name: "Close details" }).click();
    }
  });

  test("shows topology blockers before submission and preserves API conflict detail", async ({ page, nicoApi }) => {
    nicoApi.state.vpcs.find((candidate) => candidate.id === "vpc-a").networkVirtualizationType = "ETHERNET_VIRTUALIZER";
    await openNetwork(page, nicoApi);

    await resource(page, "vpc", "vpc-a").click();
    await expect(page.getByLabel("Resource detail")).toContainText("Subnet Tenant Alpha subnet");
    await expect(page.getByLabel("Resource detail")).toContainText("Instance alpha-worker-01");
    await expect(workflowAction(page, "convert-vpc-to-fnn")).toHaveCount(0);

    const deleteCount = nicoApi.matchingRequests("DELETE", "vpc/vpc-a").length;
    await workflowAction(page, "delete-vpc").click();
    const deleteDialog = workflowDialog(page, "Delete VPC");
    await expect(deleteDialog).toContainText(/Remove 1 subnet\(s\).*1 instance association\(s\) first/);
    await expect(deleteDialog.getByRole("button", { name: "Delete VPC", exact: true })).toBeDisabled();
    expect(nicoApi.matchingRequests("DELETE", "vpc/vpc-a")).toHaveLength(deleteCount);
    await deleteDialog.getByRole("button", { name: "Cancel" }).click();

    await navigateTo(page, "network");
    const subnetPosts = nicoApi.matchingRequests("POST", "subnet").length;
    await workflowAction(page, "create-address-space").click();
    const addressDialog = workflowDialog(page, "Create address space");
    await control(addressDialog, "vpcId").selectOption("vpc-a");
    await control(addressDialog, "name").fill("Missing allocation");
    await control(addressDialog, "prefixLength").fill("29");
    await addressDialog.getByRole("button", { name: "Create address space", exact: true }).click();
    await expect(addressDialog.getByRole("alert")).toContainText(/known Ready tenant IPv4 block/i);
    expect(nicoApi.matchingRequests("POST", "subnet")).toHaveLength(subnetPosts);
    await addressDialog.getByRole("button", { name: "Cancel" }).click();

    let response = await browserApi(page, "POST", "subnet", {
      name: "Wrong topology",
      vpcId: "vpc-secondary",
      prefixLength: 29,
      ipv4BlockId: "ip-block-derived-tenant-a"
    });
    expect(response).toEqual({
      status: 400,
      body: { message: "Subnets can be created only in Ethernet virtualizer VPCs; FNN VPCs use VPC Prefixes" }
    });

    response = await browserApi(page, "POST", "vpc-prefix", {
      name: "Wrong topology",
      vpcId: "vpc-a",
      ipBlockId: "ip-block-derived-tenant-a",
      prefixLength: 29
    });
    expect(response).toEqual({
      status: 400,
      body: { message: "VPC prefixes can be created only in FNN VPCs" }
    });

    response = await browserApi(page, "POST", "subnet", {
      name: "Wrong address family",
      vpcId: "vpc-a",
      prefixLength: 29,
      ipv4BlockId: "ip-block-derived-tenant-a",
      ipv6BlockId: "ip-block-derived-tenant-a"
    });
    expect(response.status).toBe(400);
    expect(response.body.data.ipv6BlockId).toContain("ipv6BlockId is not supported");

    const originalSubnetCollection = nicoApi.subnetCollection.bind(nicoApi);
    nicoApi.subnetCollection = (method, body) => method === "POST"
      ? nicoApi.validationError("Error validating Subnet create request data", {
        prefixLength: "prefixLength conflicts with an existing network assignment"
      })
      : originalSubnetCollection(method, body);
    await navigateTo(page, "network");
    await workflowAction(page, "create-address-space").click();
    const apiValidationDialog = workflowDialog(page, "Create address space");
    await control(apiValidationDialog, "vpcId").selectOption("vpc-a");
    await control(apiValidationDialog, "name").fill("API topology conflict");
    await control(apiValidationDialog, "prefixLength").fill("29");
    await control(apiValidationDialog, "ipv4BlockId").selectOption("ip-block-derived-tenant-a");
    await apiValidationDialog.getByRole("button", { name: "Create address space", exact: true }).click();
    await expect(apiValidationDialog.getByRole("alert")).toContainText("Error validating Subnet create request data");
    await expect(apiValidationDialog.getByRole("alert")).toContainText("prefixLength: prefixLength conflicts with an existing network assignment");
    await apiValidationDialog.getByRole("button", { name: "Cancel" }).click();
    nicoApi.subnetCollection = originalSubnetCollection;

    response = await browserApi(page, "DELETE", "vpc/vpc-a");
    expect(response).toEqual({
      status: 409,
      body: { message: "Delete the VPC address spaces before deleting the VPC" }
    });

    nicoApi.setRole("provider");
    response = await browserApi(page, "GET", "vpc");
    expect(response).toEqual({
      status: 403,
      body: { message: "You are not authorized to access this resource" }
    });
    expect(response.body).not.toHaveProperty("tenantId");
  });

  test("lists fabric topology and reconciles InfiniBand and NVLink partition CRUD", async ({ page, nicoApi }) => {
    await openNetwork(page, nicoApi);
    await expectTotal(page, "infiniband-partition-total", 1);
    await expectTotal(page, "nvlink-partition-total", 1);
    await expect(page.getByText(/these NICo mutations do not return Task IDs/i)).toBeVisible();

    await resource(page, "nvLinkLogicalPartition", "nvlink-logical-partition-a").click();
    await expect(page.getByLabel("Resource detail")).toContainText("alpha-worker-01");
    await expect.poll(() => nicoApi.lastRequest("GET", "nvlink-logical-partition/nvlink-logical-partition-a")?.query).toEqual({
      includeStats: "true",
      includeInterfaces: "true",
      includeVpcs: "true"
    });
    await page.getByRole("button", { name: "Close details" }).click();

    await resource(page, "infinibandPartition", "ib-partition-a").click();
    await expect(page.getByLabel("Resource detail")).toContainText("alpha-worker-01");
    await expect(page.getByLabel("Resource detail")).toContainText("controller-ib-partition-a");
    await page.locator('[data-related-kind="instance"][data-related-id="instance-a"]').click();
    await expect(page.getByRole("heading", { name: "alpha-worker-01" })).toBeVisible();
    await expect.poll(() => nicoApi.matchingRequests("GET", "instance/instance-a/infiniband-interface").length).toBeGreaterThan(0);
    await expect.poll(() => nicoApi.matchingRequests("GET", "instance/instance-a/nvlink-interface").length).toBeGreaterThan(0);
    await expect(page.locator('[data-related-kind="infinibandPartition"][data-related-id="ib-partition-a"]')).toBeVisible();
    await expect(page.locator('[data-related-kind="nvLinkLogicalPartition"][data-related-id="nvlink-logical-partition-a"]')).toBeVisible();

    await navigateTo(page, "network");
    await workflowAction(page, "create-infiniband-partition").click();
    let dialog = workflowDialog(page, "Create InfiniBand partition");
    await control(dialog, "name").fill("E2E isolated training fabric");
    await control(dialog, "description").fill("Created through Playwright");
    await control(dialog, "siteId").selectOption("site-a");
    await control(dialog, "labels").fill('{"purpose":"e2e"}');
    await submit(dialog, "Create partition");
    expect(nicoApi.lastRequest("POST", "infiniband-partition")?.body).toEqual({
      name: "E2E isolated training fabric",
      siteId: "site-a",
      description: "Created through Playwright",
      labels: { purpose: "e2e" }
    });
    const infiniband = nicoApi.state.infinibandPartitions.find((candidate) => candidate.name === "E2E isolated training fabric");
    expect(infiniband).toBeTruthy();
    await expectReady(nicoApi, "infinibandPartitions", infiniband.id);
    await expectTotal(page, "infiniband-partition-total", 2);

    await workflowAction(page, "edit-infiniband-partition").click();
    dialog = workflowDialog(page, "Update InfiniBand partition");
    await control(dialog, "name").fill("E2E isolated training fabric updated");
    await control(dialog, "description").fill("Updated through Playwright");
    await control(dialog, "labels").fill('{"purpose":"e2e","revision":"2"}');
    await submit(dialog, "Save partition");
    expect(nicoApi.lastRequest("PATCH", `infiniband-partition/${infiniband.id}`)?.body).toEqual({
      name: "E2E isolated training fabric updated",
      description: "Updated through Playwright",
      labels: { purpose: "e2e", revision: "2" }
    });
    await expectReady(nicoApi, "infinibandPartitions", infiniband.id);

    await workflowAction(page, "delete-infiniband-partition").click();
    await submit(workflowDialog(page, "Delete InfiniBand partition"), "Delete partition");
    expect(nicoApi.lastRequest("DELETE", `infiniband-partition/${infiniband.id}`)).toBeTruthy();
    await expect(resource(page, "infinibandPartition", infiniband.id)).toHaveCount(0, { timeout: 7_500 });
    await expectTotal(page, "infiniband-partition-total", 1);

    await workflowAction(page, "create-nvlink-logical-partition").click();
    dialog = workflowDialog(page, "Create NVLink logical partition");
    await control(dialog, "name").fill("E2E isolated GPU domain");
    await control(dialog, "description").fill("Created through Playwright");
    await control(dialog, "siteId").selectOption("site-a");
    await submit(dialog, "Create partition");
    expect(nicoApi.lastRequest("POST", "nvlink-logical-partition")?.body).toEqual({
      name: "E2E isolated GPU domain",
      siteId: "site-a",
      description: "Created through Playwright"
    });
    const nvLink = nicoApi.state.nvLinkLogicalPartitions.find((candidate) => candidate.name === "E2E isolated GPU domain");
    expect(nvLink).toBeTruthy();
    await expectReady(nicoApi, "nvLinkLogicalPartitions", nvLink.id);
    await expectTotal(page, "nvlink-partition-total", 2);

    await workflowAction(page, "edit-nvlink-logical-partition").click();
    dialog = workflowDialog(page, "Update NVLink logical partition");
    await control(dialog, "name").fill("E2E isolated GPU domain updated");
    await control(dialog, "description").fill("Updated through Playwright");
    await submit(dialog, "Save partition");
    expect(nicoApi.lastRequest("PATCH", `nvlink-logical-partition/${nvLink.id}`)?.body).toEqual({
      name: "E2E isolated GPU domain updated",
      description: "Updated through Playwright"
    });
    await expectReady(nicoApi, "nvLinkLogicalPartitions", nvLink.id);

    await workflowAction(page, "delete-nvlink-logical-partition").click();
    await submit(workflowDialog(page, "Delete NVLink logical partition"), "Delete partition");
    expect(nicoApi.lastRequest("DELETE", `nvlink-logical-partition/${nvLink.id}`)).toBeTruthy();
    await expect(resource(page, "nvLinkLogicalPartition", nvLink.id)).toHaveCount(0, { timeout: 7_500 });
    await expectTotal(page, "nvlink-partition-total", 1);
  });

  test("replaces and reads canonical Instance fabric associations", async ({ page, nicoApi }) => {
    await openNetwork(page, nicoApi);

    await navigateTo(page, "instances");
    await workflowAction(page, "create-instance").click();
    let dialog = workflowDialog(page, "Create instance");
    await control(dialog, "vpcId").selectOption("vpc-secondary");
    await expect(control(dialog, "nvLinkInterfaces")).toBeEnabled();
    await expect(control(dialog, "nvLinkInterfaces").locator("xpath=following-sibling::small")).toContainText("every entry must use that partition");
    await dialog.getByRole("button", { name: "Cancel" }).click();

    await resource(page, "instance", "instance-a").click();
    await workflowAction(page, "edit-instance").click();
    dialog = workflowDialog(page, "Edit instance");
    const patchCount = nicoApi.matchingRequests("PATCH", "instance/instance-a").length;
    await control(dialog, "infinibandInterfaces").fill(JSON.stringify([{
      partitionId: "ib-partition-a",
      device: "MT2910 Family [ConnectX-7]",
      deviceInstance: 1,
      isPhysical: false,
      virtualFunctionId: 4
    }]));
    await dialog.getByRole("button", { name: "Save instance", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText(/must set isPhysical to true/i);
    expect(nicoApi.matchingRequests("PATCH", "instance/instance-a")).toHaveLength(patchCount);
    await dialog.getByRole("button", { name: "Cancel" }).click();

    let response = await browserApi(page, "PATCH", "instance/instance-a", {
      infinibandInterfaces: [{
        partitionId: "ib-partition-a",
        device: "MT2910 Family [ConnectX-7]",
        vendor: "NVIDIA",
        deviceInstance: 0,
        isPhysical: true
      }],
      nvLinkInterfaces: [{ nvLinkLogicalPartitionId: "nvlink-logical-partition-a", deviceInstance: 1 }]
    });
    expect(response.status).toBe(200);
    expect(response.body.infinibandInterfaces[0]).toEqual(expect.objectContaining({
      instanceId: "instance-a",
      partitionId: "ib-partition-a",
      deviceInstance: 0,
      guid: expect.any(String),
      status: "Ready"
    }));
    expect(response.body.nvLinkInterfaces[0]).toEqual(expect.objectContaining({
      instanceId: "instance-a",
      nvLinkLogicalPartitionId: "nvlink-logical-partition-a",
      deviceInstance: 1,
      nvLinkDomainId: expect.any(String),
      gpuGuid: expect.any(String),
      status: "Ready"
    }));

    response = await browserApi(page, "GET", "instance/instance-a/infiniband-interface");
    expect(response.status).toBe(200);
    expect(response.body).toHaveLength(1);
    expect(response.body[0].partitionId).toBe("ib-partition-a");

    response = await browserApi(page, "GET", "instance/instance-a/nvlink-interface");
    expect(response.status).toBe(200);
    expect(response.body).toHaveLength(1);
    expect(response.body[0].nvLinkLogicalPartitionId).toBe("nvlink-logical-partition-a");

    response = await browserApi(page, "PATCH", "instance/instance-a", {
      infinibandInterfaces: [{
        partitionId: "ib-partition-a",
        device: "MT2910 Family [ConnectX-7]",
        deviceInstance: 0,
        isPhysical: false,
        virtualFunctionId: 4
      }]
    });
    expect(response.status).toBe(400);
    expect(response.body.message).toContain("physical");

    response = await browserApi(page, "PATCH", "instance/instance-a", {
      infinibandInterfaces: [{ partitionId: "infiniband-partition-secret", deviceInstance: 0 }]
    });
    expect(response.status).toBe(400);
    expect(response.body.message).toContain("tenant-accessible");

    response = await browserApi(page, "PATCH", "instance/instance-a", {
      infinibandInterfaces: [],
      nvLinkInterfaces: []
    });
    expect(response.status).toBe(200);
    expect(response.body.infinibandInterfaces).toHaveLength(1);
    expect(response.body.nvLinkInterfaces).toHaveLength(1);
  });
});
