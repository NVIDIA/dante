// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect, test } = require("./fixtures/nico-api");
const {
  control,
  expectTotal,
  navigateTo,
  openMockNICo,
  resource,
  submit,
  verifyBatchInstance,
  workflowAction,
  workflowDialog
} = require("./support/ui");

test.describe("tenant instance CRUD and lifecycle", () => {
  test("opens the launch modal before inventory loads, then fills fresh defaults", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    let release;
    const inventoryGate = new Promise((resolve) => { release = resolve; });
    await page.route("**/nico/site?*", async (route) => {
      await inventoryGate;
      await route.fallback();
    });
    nicoApi.state.instances.find((instance) => instance.id === "instance-a").name = "dsx-demo-worker-1";
    await workflowAction(page, "create-instance").click();
    const dialog = workflowDialog(page, "Create instance");
    await expect(dialog).toBeVisible();
    await expect(dialog).toHaveAttribute("aria-busy", "true");
    await expect(dialog.getByRole("status")).toContainText("Loading launch options");
    await expect(dialog.getByRole("button", { name: "Launch instance", exact: true })).toBeDisabled();
    await expect(dialog.locator("form")).toHaveCount(0);
    await expect(dialog.locator(".workflow-spinner")).toHaveCSS("animation-name", "workflow-spin");
    await page.emulateMedia({ reducedMotion: "reduce" });
    await expect(dialog.locator(".workflow-spinner")).toHaveCSS("animation-name", "none");
    release();
    await expect(dialog).toHaveAttribute("aria-busy", "false");
    await expect(control(dialog, "name")).toHaveValue("dsx-demo-worker-2");
    await expect(control(dialog, "name")).toBeFocused();
    await expect(control(dialog, "operatingSystemId")).toHaveValue("os-a");
    await expect(dialog.getByRole("button", { name: "Launch instance", exact: true })).toBeEnabled();
    expect(nicoApi.matchingRequests("POST", "instance")).toHaveLength(0);
  });

  for (const dismissal of ["Cancel", "Escape"]) {
    test(`respects ${dismissal} while launch options are loading`, async ({ page, nicoApi }) => {
      await openMockNICo(page, nicoApi, "tenant");
      await navigateTo(page, "instances");
      let release;
      const inventoryGate = new Promise((resolve) => { release = resolve; });
      await page.route("**/nico/site?*", async (route) => {
        await inventoryGate;
        await route.fallback();
      });
      nicoApi.state.instances.find((instance) => instance.id === "instance-a").name = "Refreshed instance";
      await workflowAction(page, "create-instance").click();
      const dialog = workflowDialog(page, "Create instance");
      await expect(dialog).toHaveAttribute("aria-busy", "true");
      if (dismissal === "Escape") await page.keyboard.press("Escape");
      else await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
      await expect(dialog).toBeHidden();
      if (dismissal === "Cancel") {
        await workflowAction(page, "batch-create-instances").click();
        await expect(workflowDialog(page, "Create instance batch")).toBeVisible();
      }
      release();
      await expect(resource(page, "instance", "instance-a")).toContainText("Refreshed instance");
      await expect(page.locator('[data-workflow="create-instance"]')).toHaveCount(0);
      if (dismissal === "Cancel") await expect(workflowDialog(page, "Create instance batch")).toBeVisible();
      else await expect(page.getByRole("dialog")).toHaveCount(0);
      expect(nicoApi.matchingRequests("POST", "instance")).toHaveLength(0);
    });
  }

  for (const network of ["ETHERNET_VIRTUALIZER", "FNN", "FLAT"]) {
    test(`launches from Instances without editing the ${network} defaults`, async ({ page, nicoApi }) => {
      nicoApi.state.instances.find((instance) => instance.id === "instance-a").name = "dsx-demo-worker-1";
      nicoApi.state.vpcs.find((vpc) => vpc.id === "vpc-a").networkVirtualizationType = network;
      nicoApi.state.tenantAccounts = [];
      if (network !== "ETHERNET_VIRTUALIZER") {
        nicoApi.state.subnets = nicoApi.state.subnets.filter((subnet) => subnet.vpcId !== "vpc-a");
      }
      if (network === "FNN") nicoApi.state.vpcPrefixes[0].vpcId = "vpc-a";
      await openMockNICo(page, nicoApi, "tenant");
      await navigateTo(page, "instances");
      await workflowAction(page, "create-instance").click();
      const dialog = workflowDialog(page, "Create instance");
      await expect(control(dialog, "name")).toHaveValue("dsx-demo-worker-2");
      await expect(control(dialog, "instanceTypeId")).toHaveValue("instance-type-a");
      await expect(control(dialog, "operatingSystemId")).toHaveValue("os-a");
      expect(nicoApi.matchingRequests("POST", "instance")).toHaveLength(0);
      await submit(dialog, "Launch instance");
      expect(nicoApi.matchingRequests("POST", "instance")).toHaveLength(1);
      const payload = nicoApi.lastRequest("POST", "instance").body;
      expect(payload).toMatchObject({
        name: "dsx-demo-worker-2", tenantId: "tenant-a", vpcId: "vpc-a",
        instanceTypeId: "instance-type-a", operatingSystemId: "os-a",
        autoNetwork: network === "FLAT",
        interfaces: network === "FLAT" ? [] : network === "FNN"
          ? [{ vpcPrefixId: "vpc-prefix-primary-a", isPhysical: true }]
          : [{ subnetId: "subnet-a", isPhysical: true }]
      });
      expect(payload).not.toHaveProperty("machineId");
      expect(payload).not.toHaveProperty("secondaryVpcIds");
      const created = nicoApi.state.instances.find((instance) => instance.name === "dsx-demo-worker-2");
      await expect(resource(page, "instance", created.id)).toContainText("dsx-demo-worker-2");
    });
  }

  test("prefills a healthy targeted machine when allocated instance types have no capacity", async ({ page, nicoApi }) => {
    nicoApi.state.instanceTypes[0].allocationStats.maxAllocatable = 0;
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await workflowAction(page, "create-instance").click();
    const dialog = workflowDialog(page, "Create instance");
    await expect(control(dialog, "instanceTypeId")).toHaveValue("");
    await expect(control(dialog, "machineId")).toHaveValue("machine-free");
    await expect(control(dialog, "allowUnhealthyMachine")).not.toBeChecked();
    await submit(dialog, "Launch instance");
    const payload = nicoApi.lastRequest("POST", "instance").body;
    expect(payload.machineId).toBe("machine-free");
    expect(payload).not.toHaveProperty("instanceTypeId");
    expect(payload).not.toHaveProperty("allowUnhealthyMachine");
  });

  test("deletes from the instance row without removing the demo foundation", async ({ page, nicoApi }) => {
    const retainedCollections = ["tenantAccounts", "allocations", "vpcs", "subnets", "vpcPrefixes", "operatingSystems", "instanceTypes", "machines", "expectedMachines", "infinibandPartitions", "nvLinkLogicalPartitions"];
    const retained = Object.fromEntries(retainedCollections.map((name) => [name, structuredClone(nicoApi.state[name])]));
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    const row = resource(page, "instance", "instance-a");
    const deleteButton = row.getByRole("button", { name: "Delete alpha-worker-01", exact: true });
    await expect(deleteButton).toBeInViewport();
    await deleteButton.focus();
    await deleteButton.press("Enter");
    let dialog = workflowDialog(page, "Delete instance");
    await expect(dialog).toContainText("alpha-worker-01");
    await expect(dialog).toContainText("Keeps the tenant relationship");
    await expect(dialog).toContainText("Ready");
    await expect(dialog.locator("input, select, textarea")).toHaveCount(0);
    await expect(page.getByLabel("Resource detail")).toHaveAttribute("aria-hidden", "true");
    expect(nicoApi.matchingRequests("DELETE", "instance/instance-a")).toHaveLength(0);
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(dialog).toBeHidden();
    expect(nicoApi.requests.filter(({ method }) => method === "DELETE")).toHaveLength(0);

    await deleteButton.click();
    dialog = workflowDialog(page, "Delete instance");
    const releaseDeletion = nicoApi.holdInstanceDeletion("instance-a");
    await submit(dialog, "Delete instance");
    await expect(row).toContainText("Terminating");
    await expect(row.getByRole("button", { name: "Delete alpha-worker-01", exact: true })).toHaveCount(0);
    releaseDeletion();
    await expect(row).toHaveCount(0);
    await expectTotal(page, "instance-total", 0);
    expect(nicoApi.requests.filter(({ method }) => method === "DELETE")).toEqual([
      expect.objectContaining({ path: "instance/instance-a", body: undefined })
    ]);
    for (const name of retainedCollections) expect(nicoApi.state[name]).toEqual(retained[name]);
  });

  test("does not offer row deletion in provider view or for terminating instances", async ({ page, nicoApi }) => {
    nicoApi.setSession({ role: "provider", organization: "combined-org", serviceAccountMode: true });
    await page.goto("./");
    await navigateTo(page, "instances");
    await expect(page.getByLabel("Operator view")).toHaveValue("provider");
    await expect(workflowAction(page, "release-instance")).toHaveCount(0);

    nicoApi.state.instances.find((instance) => instance.id === "instance-a").status = "Terminating";
    await page.reload();
    await page.getByLabel("Operator view").selectOption("tenant");
    await navigateTo(page, "instances");
    await expect(resource(page, "instance", "instance-a")).toContainText("Terminating");
    await expect(workflowAction(page, "release-instance")).toHaveCount(0);
  });

  test("shows detail, status history, and related machine and allocation navigation", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await resource(page, "instance", "instance-a").click();

    await expect(page.getByRole("heading", { name: "alpha-worker-01" })).toBeVisible();
    await expect(page.getByTestId("instance-status-history")).toContainText("Pending");
    await expect(page.getByTestId("instance-status-history")).toContainText("Provisioning complete");
    expect(nicoApi.matchingRequests("GET", "instance/instance-a/status-history").length).toBeGreaterThan(0);

    await page.locator('[data-related-kind="machine"][data-related-id="machine-a"]').click();
    await expect(page).toHaveURL(/#tenant\/machines\/machine\/machine-a\?site=site-a$/);
    await expect(page.getByRole("heading", { name: "machine-a" })).toBeVisible();
    await expect(page.locator('[data-view="machines"]')).toHaveClass(/active/);

    await navigateTo(page, "instances");
    await resource(page, "instance", "instance-a").click();
    await page.locator('[data-related-kind="allocation"][data-related-id="allocation-a"]').click();
    await expect(page.getByRole("heading", { name: "Alpha GPU reservation" })).toBeVisible();
    await expect(page.locator('[data-view="tenants"]')).toHaveClass(/active/);
  });

  test("launches, updates, reboots, polls, and terminates a single instance", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    const initialInstanceRefreshes = nicoApi.matchingRequests("GET", "instance").length;

    await workflowAction(page, "create-instance").click();
    let dialog = workflowDialog(page, "Create instance");
    await control(dialog, "name").fill("alpha-worker-e2e");
    await control(dialog, "description").fill("Launched through Playwright");
    await control(dialog, "tenantId").selectOption("tenant-a");
    await control(dialog, "siteId").selectOption("site-a");
    await control(dialog, "instanceTypeId").selectOption("instance-type-a");
    await control(dialog, "vpcId").selectOption("vpc-a");
    await control(dialog, "operatingSystemId").selectOption("os-a");
    await control(dialog, "subnetId").selectOption("subnet-a");
    await control(dialog, "labels").fill('{"purpose":"playwright"}');
    await submit(dialog, "Launch instance");

    expect(nicoApi.lastRequest("POST", "instance")?.body).toEqual({
      name: "alpha-worker-e2e",
      tenantId: "tenant-a",
      vpcId: "vpc-a",
      instanceTypeId: "instance-type-a",
      description: "Launched through Playwright",
      operatingSystemId: "os-a",
      alwaysBootWithCustomIpxe: false,
      phoneHomeEnabled: false,
      autoNetwork: false,
      interfaces: [{ subnetId: "subnet-a", isPhysical: true }],
      infinibandInterfaces: [{
        partitionId: "ib-partition-a", device: "MT2910 Family [ConnectX-7]",
        vendor: "NVIDIA", deviceInstance: 0, isPhysical: true
      }],
      dpuExtensionServiceDeployments: [],
      sshKeyGroupIds: [],
      labels: { purpose: "playwright" }
    });
    await expect.poll(() => nicoApi.matchingRequests("GET", "instance").length).toBeGreaterThan(initialInstanceRefreshes);
    const instance = nicoApi.state.instances.find((candidate) => candidate.name === "alpha-worker-e2e");
    await expectTotal(page, "instance-total", 2);
    await expect(page.getByRole("heading", { name: "alpha-worker-e2e" })).toBeVisible();
    await expect.poll(() => nicoApi.state.instances.find((candidate) => candidate.id === instance.id)?.status).toBe("Ready");
    await expect(page.getByTestId("instance-status-history")).toContainText("Ready");
    expect(nicoApi.matchingRequests("GET", `instance/${instance.id}/status-history`).length).toBeGreaterThan(0);

    await workflowAction(page, "edit-instance").click();
    dialog = workflowDialog(page, "Edit instance");
    await control(dialog, "name").fill("alpha-worker-e2e-updated");
    await control(dialog, "description").fill("Updated through Playwright");
    await control(dialog, "labels").fill('{"purpose":"playwright","revision":"2"}');
    await control(dialog, "interfaces").fill('[{"subnetId":"subnet-a"}]');
    await submit(dialog, "Save instance");

    expect(nicoApi.lastRequest("PATCH", `instance/${instance.id}`)?.body).toMatchObject({
      name: "alpha-worker-e2e-updated",
      description: "Updated through Playwright",
      labels: { purpose: "playwright", revision: "2" },
      interfaces: [{ subnetId: "subnet-a" }]
    });
    await expect(page.getByRole("heading", { name: "alpha-worker-e2e-updated" })).toBeVisible();

    await workflowAction(page, "reboot-instance").click();
    dialog = workflowDialog(page, "Reboot instance");
    const updatedBeforeReboot = instance.updated;
    const detailResponsesBeforeReboot = nicoApi.instanceDetailResponses.length;
    await submit(dialog, "Reboot instance");
    expect(nicoApi.lastRequest("PATCH", `instance/${instance.id}`)?.body).toEqual({
      triggerReboot: true,
      rebootWithCustomIpxe: false,
      applyUpdatesOnReboot: true
    });
    await expect.poll(() => nicoApi.state.statusHistory[instance.id].map((entry) => entry.status)).toContain("Rebooting");
    await expect.poll(() => nicoApi.state.instances.find((candidate) => candidate.id === instance.id)?.status).toBe("Ready");
    const rebootDetailResponses = nicoApi.instanceDetailResponses.slice(detailResponsesBeforeReboot);
    const staleReadyIndex = rebootDetailResponses.findIndex((response) => response.transition === "stale" && response.status === "Ready");
    expect(staleReadyIndex).toBeGreaterThanOrEqual(0);
    expect(rebootDetailResponses[staleReadyIndex]).toEqual(expect.objectContaining({ id: instance.id, status: "Ready" }));
    expect(rebootDetailResponses[staleReadyIndex].updated).not.toBe(updatedBeforeReboot);
    const rebootingIndex = rebootDetailResponses.findIndex((response, index) => index > staleReadyIndex && response.transition === "Rebooting");
    const terminalReadyIndex = rebootDetailResponses.findIndex((response, index) => index > rebootingIndex && response.transition === "Ready");
    expect(rebootingIndex).toBeGreaterThan(staleReadyIndex);
    expect(terminalReadyIndex).toBeGreaterThan(rebootingIndex);
    await expect(page.getByTestId("instance-status-history")).toContainText("Rebooting");

    await workflowAction(page, "delete-instance").click();
    dialog = workflowDialog(page, "Delete instance");
    await control(dialog, "healthCategory").selectOption("Network");
    await control(dialog, "healthSummary").fill("E2E teardown verification");
    await control(dialog, "healthDetails").fill("Created solely for the Playwright lifecycle test");
    await control(dialog, "isRepairTenant").check();
    const releaseDeletion = nicoApi.holdInstanceDeletion(instance.id);
    await submit(dialog, "Terminate instance");

    expect(nicoApi.lastRequest("DELETE", `instance/${instance.id}`)?.body).toEqual({
      machineHealthIssue: {
        category: "Network",
        summary: "E2E teardown verification",
        details: "Created solely for the Playwright lifecycle test"
      },
      isRepairTenant: true
    });
    await expect.poll(() => nicoApi.state.statusHistory[instance.id].map((entry) => entry.status)).toContain("Terminating");
    await expect(resource(page, "instance", instance.id)).toContainText("Terminating");
    releaseDeletion();
    await expect(resource(page, "instance", instance.id)).toHaveCount(0, { timeout: 7_500 });
    await expectTotal(page, "instance-total", 1);
  });

  test("projects advanced create and update forms to canonical instance request bodies", async ({ page, nicoApi }) => {
    nicoApi.state.sshKeyGroups[0].status = "Synced";
    const interfaces = [
      {
        vpcPrefixId: "vpc-prefix-primary-a",
        inlineRoutingProfile: { allowedAnycastPrefixes: ["198.51.100.0/24"] },
        isPhysical: true,
        device: "eth0",
        deviceInstance: 0
      },
      {
        vpcPrefixId: "vpc-prefix-secondary-a",
        ipAddress: "10.20.0.11",
        isPhysical: false,
        device: "eth1",
        deviceInstance: 1,
        virtualFunctionId: 2
      }
    ];
    const infinibandInterfaces = [
      {
        partitionId: "ib-partition-a",
        device: "MT2910 Family [ConnectX-7]",
        vendor: "NVIDIA",
        deviceInstance: 0,
        isPhysical: true
      }
    ];
    const nvLinkInterfaces = [
      { nvLinkLogicalPartitionId: "nvlink-logical-partition-a", deviceInstance: 0 }
    ];
    const dpuExtensionServiceDeployments = [
      { dpuExtensionServiceId: "dpu-extension-service-a", version: "V1-E2E-ADVANCED" }
    ];
    const ipxeScript = "\n#!ipxe\nchain https://boot.example/advanced-e2e.ipxe\n";
    const userData = "  #cloud-config\npackages:\n  - jq\n\n";

    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await workflowAction(page, "create-instance").click();
    let dialog = workflowDialog(page, "Create instance");

    await control(dialog, "name").fill("alpha-advanced-e2e");
    await control(dialog, "description").fill("Advanced request projection");
    await control(dialog, "tenantId").selectOption("tenant-a");
    await control(dialog, "siteId").selectOption("site-a");
    await expect(control(dialog, "machineId")).toBeEnabled();
    await expect(control(dialog, "networkSecurityGroupId")).toBeEnabled();
    await expect(control(dialog, "powerProfile")).toBeEnabled();
    await expect(control(dialog, "nvLinkInterfaces")).toBeEnabled();
    await control(dialog, "machineId").selectOption("machine-free");
    await control(dialog, "vpcId").selectOption("vpc-a");
    await control(dialog, "operatingSystemId").selectOption("os-a");
    await control(dialog, "ipxeScript").fill(ipxeScript);
    await control(dialog, "interfaces").fill(JSON.stringify(interfaces));
    await control(dialog, "secondaryVpcIds").fill('["vpc-secondary"]');
    await control(dialog, "networkSecurityGroupId").fill("network-security-group-a");
    await control(dialog, "powerProfile").fill("performance");
    await control(dialog, "infinibandInterfaces").fill(JSON.stringify(infinibandInterfaces));
    await control(dialog, "nvLinkInterfaces").fill(JSON.stringify(nvLinkInterfaces));
    await control(dialog, "dpuExtensionServiceDeployments").fill(JSON.stringify(dpuExtensionServiceDeployments));
    await dialog.locator('[name="selectedSSHKeyGroups"][value="ssh-key-group-a"]').check();
    await control(dialog, "labels").fill('{"purpose":"advanced-e2e","owner":"playwright"}');
    await control(dialog, "userData").fill(userData);
    await control(dialog, "phoneHomeEnabled").check();
    await submit(dialog, "Launch instance");

    const expectedCreate = {
      name: "alpha-advanced-e2e",
      tenantId: "tenant-a",
      vpcId: "vpc-a",
      machineId: "machine-free",
      description: "Advanced request projection",
      operatingSystemId: "os-a",
      ipxeScript,
      userData,
      networkSecurityGroupId: "network-security-group-a",
      powerProfile: "performance",
      alwaysBootWithCustomIpxe: false,
      phoneHomeEnabled: true,
      autoNetwork: false,
      interfaces,
      secondaryVpcIds: ["vpc-secondary"],
      infinibandInterfaces,
      nvLinkInterfaces,
      dpuExtensionServiceDeployments,
      sshKeyGroupIds: ["ssh-key-group-a"],
      labels: { purpose: "advanced-e2e", owner: "playwright" }
    };
    expect(nicoApi.lastRequest("POST", "instance")?.body).toEqual(expectedCreate);

    const instance = nicoApi.state.instances.find((candidate) => candidate.name === "alpha-advanced-e2e");
    expect(instance.interfaces[0]).toEqual(expect.objectContaining({
      id: expect.any(String),
      instanceId: instance.id,
      macAddress: expect.any(String),
      ipAddresses: expect.any(Array),
      status: "Ready"
    }));
    expect(instance.infinibandInterfaces[0]).toEqual(expect.objectContaining({
      id: expect.any(String),
      instanceId: instance.id,
      guid: expect.any(String),
      status: "Ready"
    }));
    expect(instance.nvLinkInterfaces[0]).toEqual(expect.objectContaining({
      id: expect.any(String),
      instanceId: instance.id,
      nvLinkDomainId: expect.any(String),
      gpuGuid: expect.any(String),
      status: "Ready"
    }));
    expect(instance.dpuExtensionServiceDeployments[0]).toEqual(expect.objectContaining({
      id: expect.any(String),
      dpuExtensionService: expect.objectContaining({ id: "dpu-extension-service-a" }),
      status: "Running"
    }));
    await expect.poll(() => nicoApi.state.instances.find((candidate) => candidate.id === instance.id)?.status).toBe("Ready");
    await expect(page.getByRole("heading", { name: "alpha-advanced-e2e" })).toBeVisible();

    await workflowAction(page, "edit-instance").click();
    dialog = workflowDialog(page, "Edit instance");
    const projectedEditArrays = {
      interfaces: JSON.parse(await control(dialog, "interfaces").inputValue()),
      infinibandInterfaces: JSON.parse(await control(dialog, "infinibandInterfaces").inputValue()),
      nvLinkInterfaces: JSON.parse(await control(dialog, "nvLinkInterfaces").inputValue()),
      dpuExtensionServiceDeployments: JSON.parse(await control(dialog, "dpuExtensionServiceDeployments").inputValue())
    };
    expect(projectedEditArrays).toEqual({
      interfaces,
      infinibandInterfaces,
      nvLinkInterfaces,
      dpuExtensionServiceDeployments
    });
    await expect(control(dialog, "autoNetwork")).toHaveValue("preserve");
    await expect(control(dialog, "alwaysBootWithCustomIpxe")).toHaveValue("preserve");
    await expect(control(dialog, "phoneHomeEnabled")).toHaveValue("preserve");

    await control(dialog, "name").fill("alpha-advanced-e2e-updated");
    await control(dialog, "clearIpxeScript").check();
    await control(dialog, "clearUserData").check();
    await control(dialog, "clearNetworkSecurityGroup").check();
    await control(dialog, "clearPowerProfile").check();
    await submit(dialog, "Save instance");

    const expectedUpdate = {
      name: "alpha-advanced-e2e-updated",
      description: "Advanced request projection",
      labels: { purpose: "advanced-e2e", owner: "playwright" },
      sshKeyGroupIds: ["ssh-key-group-a"],
      secondaryVpcIds: ["vpc-secondary"],
      interfaces,
      infinibandInterfaces,
      dpuExtensionServiceDeployments,
      nvLinkInterfaces,
      operatingSystemId: "os-a",
      ipxeScript: null,
      userData: null,
      networkSecurityGroupId: null,
      powerProfile: ""
    };
    expect(nicoApi.lastRequest("PATCH", `instance/${instance.id}`)?.body).toEqual(expectedUpdate);
    expect(instance).toEqual(expect.objectContaining({
      name: "alpha-advanced-e2e-updated",
      operatingSystemId: "os-a",
      ipxeScript: null,
      userData: null,
      networkSecurityGroupId: null,
      powerProfile: "",
      autoNetwork: false,
      alwaysBootWithCustomIpxe: false,
      phoneHomeEnabled: true
    }));
    await expect(page.getByRole("heading", { name: "alpha-advanced-e2e-updated" })).toBeVisible();
  });

  test("omits blank NVLink input so NICo can apply the VPC default partition", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await workflowAction(page, "create-instance").click();
    const dialog = workflowDialog(page, "Create instance");

    await control(dialog, "name").fill("alpha-default-nvlink-e2e");
    await control(dialog, "tenantId").selectOption("tenant-a");
    await control(dialog, "siteId").selectOption("site-a");
    await control(dialog, "instanceTypeId").selectOption("instance-type-a");
    await control(dialog, "vpcId").selectOption("vpc-secondary");
    await control(dialog, "operatingSystemId").selectOption("os-a");
    await control(dialog, "interfaces").fill('[{"vpcPrefixId":"vpc-prefix-primary-a","isPhysical":true,"device":"eth0","deviceInstance":0}]');
    await expect(control(dialog, "nvLinkInterfaces")).toBeEnabled();
    await submit(dialog, "Launch instance");

    const request = nicoApi.lastRequest("POST", "instance")?.body;
    expect(Object.prototype.hasOwnProperty.call(request, "nvLinkInterfaces")).toBe(false);
    const instance = nicoApi.state.instances.find((candidate) => candidate.name === "alpha-default-nvlink-e2e");
    expect(instance.nvLinkInterfaces).toHaveLength(1);
    expect(instance.nvLinkInterfaces[0].nvLinkLogicalPartitionId).toBe("nvlink-logical-partition-a");
    await expect.poll(() => nicoApi.state.instances.find((candidate) => candidate.id === instance.id)?.status).toBe("Ready");
  });

  test("allows an advertised NVLink subset that matches the VPC default", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await workflowAction(page, "create-instance").click();
    const dialog = workflowDialog(page, "Create instance");

    await control(dialog, "name").fill("alpha-nvlink-subset-e2e");
    await control(dialog, "tenantId").selectOption("tenant-a");
    await control(dialog, "siteId").selectOption("site-a");
    await control(dialog, "instanceTypeId").selectOption("instance-type-a");
    await control(dialog, "vpcId").selectOption("vpc-secondary");
    await control(dialog, "operatingSystemId").selectOption("os-a");
    await control(dialog, "interfaces").fill('[{"vpcPrefixId":"vpc-prefix-primary-a","isPhysical":true,"device":"eth0","deviceInstance":0}]');
    await control(dialog, "nvLinkInterfaces").fill('[{"nvLinkLogicalPartitionId":"nvlink-logical-partition-a","deviceInstance":3}]');
    await submit(dialog, "Launch instance");

    expect(nicoApi.lastRequest("POST", "instance")?.body.nvLinkInterfaces).toEqual([
      { nvLinkLogicalPartitionId: "nvlink-logical-partition-a", deviceInstance: 3 }
    ]);
    const instance = nicoApi.state.instances.find((candidate) => candidate.name === "alpha-nvlink-subset-e2e");
    expect(instance.nvLinkInterfaces[0].deviceInstance).toBe(3);
  });

  test("preserves executable iPXE and user-data bytes in PATCH requests", async ({ page, nicoApi }) => {
    const ipxeScript = "\n#!ipxe\nset source tenant-a\nchain https://boot.example/preserve.ipxe\n\n";
    const userData = "  #cloud-config\nwrite_files:\n  - path: /tmp/e2e\n    content: preserved\n";
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await resource(page, "instance", "instance-a").click();
    await workflowAction(page, "edit-instance").click();
    const dialog = workflowDialog(page, "Edit instance");
    await control(dialog, "ipxeScript").fill(ipxeScript);
    await control(dialog, "userData").fill(userData);
    await submit(dialog, "Save instance");

    const body = nicoApi.lastRequest("PATCH", "instance/instance-a")?.body;
    expect(body.ipxeScript).toBe(ipxeScript);
    expect(body.userData).toBe(userData);
    expect(nicoApi.state.instances.find((instance) => instance.id === "instance-a")?.ipxeScript).toBe(ipxeScript);
    expect(nicoApi.state.instances.find((instance) => instance.id === "instance-a")?.userData).toBe(userData);
  });

  test("requires the unhealthy override for a provider-authorized maintenance machine", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    const initialCreates = nicoApi.matchingRequests("POST", "instance").length;

    await workflowAction(page, "create-instance").click();
    const dialog = workflowDialog(page, "Create instance");
    await control(dialog, "name").fill("alpha-maintenance-override-e2e");
    await control(dialog, "tenantId").selectOption("tenant-a");
    await control(dialog, "siteId").selectOption("site-a");
    const unhealthyOption = control(dialog, "machineId").locator('option[value="machine-unhealthy"]');
    await expect(unhealthyOption).toHaveCount(1);
    await expect(unhealthyOption).toBeEnabled();
    await expect(unhealthyOption).toContainText(/override required/i);
    await control(dialog, "machineId").selectOption("machine-unhealthy");
    await control(dialog, "vpcId").selectOption("vpc-a");
    await control(dialog, "operatingSystemId").selectOption("os-a");
    await control(dialog, "subnetId").selectOption("subnet-a");
    await expect(control(dialog, "allowUnhealthyMachine")).toBeVisible();
    await expect(control(dialog, "allowUnhealthyMachine")).not.toBeChecked();
    await expect(control(dialog, "allowUnhealthyMachine")).toHaveAttribute("required", "");

    await dialog.getByRole("button", { name: "Launch instance", exact: true }).click();
    await expect(dialog).toBeVisible();
    expect(await control(dialog, "allowUnhealthyMachine").evaluate((checkbox) => checkbox.checkValidity())).toBe(false);
    expect(nicoApi.matchingRequests("POST", "instance")).toHaveLength(initialCreates);

    await control(dialog, "allowUnhealthyMachine").check();
    await submit(dialog, "Launch instance");
    expect(nicoApi.lastRequest("POST", "instance")?.body).toEqual({
      name: "alpha-maintenance-override-e2e",
      tenantId: "tenant-a",
      vpcId: "vpc-a",
      machineId: "machine-unhealthy",
      allowUnhealthyMachine: true,
      operatingSystemId: "os-a",
      alwaysBootWithCustomIpxe: false,
      phoneHomeEnabled: false,
      autoNetwork: false,
      interfaces: [{ subnetId: "subnet-a", isPhysical: true }],
      infinibandInterfaces: [],
      dpuExtensionServiceDeployments: [],
      sshKeyGroupIds: [],
      labels: {}
    });
    await expect(page.getByRole("heading", { name: "alpha-maintenance-override-e2e" })).toBeVisible();
  });

  test("keeps ordinary termination available when repair-tenant capability is disabled", async ({ page, nicoApi }) => {
    const account = nicoApi.state.tenantAccounts.find((candidate) => candidate.id === "account-a");
    account.siteCapabilities = [{ siteIds: [], targetedInstanceCreation: false }];
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await resource(page, "instance", "instance-a").click();
    await workflowAction(page, "delete-instance").click();
    const dialog = workflowDialog(page, "Delete instance");
    await expect(control(dialog, "isRepairTenant")).toHaveCount(0);
    await expect(dialog).toContainText(/Repair-tenant termination is unavailable/);

    const deletesBeforeCraftedSubmission = nicoApi.matchingRequests("DELETE", "instance/instance-a").length;
    await dialog.locator("form").evaluate((form) => {
      const input = document.createElement("input");
      input.type = "checkbox";
      input.name = "isRepairTenant";
      input.checked = true;
      input.dataset.craftedRepairTenant = "true";
      form.append(input);
    });
    await dialog.getByRole("button", { name: "Terminate instance", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText(/Repair tenant requires targeted instance creation/);
    expect(nicoApi.matchingRequests("DELETE", "instance/instance-a")).toHaveLength(deletesBeforeCraftedSubmission);
    await dialog.locator('[data-crafted-repair-tenant="true"]').evaluate((element) => element.remove());

    await submit(dialog, "Terminate instance");
    expect(nicoApi.lastRequest("DELETE", "instance/instance-a")?.body).toBeUndefined();
    await expect(resource(page, "instance", "instance-a")).toHaveCount(0);
  });

  test("stops deletion polling when a terminating instance reaches Error", async ({ page, nicoApi }) => {
    nicoApi.deletionErrors.add(nicoApi.transitionKey("instance", "instance-a"));
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await resource(page, "instance", "instance-a").click();
    await workflowAction(page, "delete-instance").click();
    await submit(workflowDialog(page, "Delete instance"), "Terminate instance");

    await expect(page.getByRole("status")).toContainText("Instance reached Error", { timeout: 7_500 });
    await expect(resource(page, "instance", "instance-a")).toBeVisible();
    await expect(resource(page, "instance", "instance-a")).toContainText("Error");
    await expect(workflowAction(page, "edit-instance")).toBeVisible();
    await expect(workflowAction(page, "delete-instance")).toBeVisible();
  });

  test("batch launch sends the canonical request and refreshes all created rows", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");

    await workflowAction(page, "batch-create-instances").click();
    const dialog = workflowDialog(page, "Create instance batch");
    await control(dialog, "namePrefix").fill("alpha-batch-e2e");
    await control(dialog, "count").fill("2");
    await control(dialog, "tenantId").selectOption("tenant-a");
    await control(dialog, "siteId").selectOption("site-a");
    await control(dialog, "instanceTypeId").selectOption("instance-type-a");
    await control(dialog, "vpcId").selectOption("vpc-a");
    await control(dialog, "operatingSystemId").selectOption("os-a");
    await control(dialog, "subnetId").selectOption("subnet-a");
    await submit(dialog, "Launch batch");

    expect(nicoApi.lastRequest("POST", "instance/batch")?.body).toMatchObject({
      namePrefix: "alpha-batch-e2e",
      count: 2,
      tenantId: "tenant-a",
      instanceTypeId: "instance-type-a",
      vpcId: "vpc-a",
      operatingSystemId: "os-a",
      topologyOptimized: true
    });
    const created = nicoApi.state.instances.filter((instance) => instance.name.startsWith("alpha-batch-e2e"));
    expect(created).toHaveLength(2);
    await expectTotal(page, "instance-total", 3);
    for (const instance of created) await verifyBatchInstance(page, instance, "Ready", 15_000);
  });

  test("rejects forbidden interface fields in the web form before sending a mutation", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    const initialCreates = nicoApi.matchingRequests("POST", "instance").length;

    await workflowAction(page, "create-instance").click();
    const dialog = workflowDialog(page, "Create instance");
    await control(dialog, "name").fill("invalid-interface-e2e");
    await control(dialog, "tenantId").selectOption("tenant-a");
    await control(dialog, "siteId").selectOption("site-a");
    await control(dialog, "instanceTypeId").selectOption("instance-type-a");
    await control(dialog, "vpcId").selectOption("vpc-a");
    await control(dialog, "operatingSystemId").selectOption("os-a");
    await control(dialog, "interfaces").fill('[{"subnetId":"subnet-a","ipAddress":"10.10.0.25"}]');
    await dialog.getByRole("button", { name: "Launch instance", exact: true }).click();

    await expect(dialog.getByRole("alert")).toContainText(/ipAddress.*vpcPrefixId/i);
    await expect(dialog).toBeVisible();
    expect(nicoApi.matchingRequests("POST", "instance")).toHaveLength(initialCreates);

    await control(dialog, "interfaces").fill('[{"subnetId":"subnet-a"}]');
    await control(dialog, "instanceTypeId").selectOption("");
    await control(dialog, "machineId").selectOption("machine-free");
    await control(dialog, "nvLinkInterfaces").fill('[{"nvLinkLogicalPartitionId":"nvlink-logical-partition-a","deviceInstance":2}]');
    await dialog.getByRole("button", { name: "Launch instance", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText(/advertised GPU range 0 through 1/i);
    expect(nicoApi.matchingRequests("POST", "instance")).toHaveLength(initialCreates);

    await control(dialog, "nvLinkInterfaces").fill("");
    await control(dialog, "infinibandInterfaces").fill('[{"partitionId":"ib-partition-a","device":"MT2910 Family [ConnectX-7]","vendor":"NVIDIA","deviceInstance":1,"isPhysical":true}]');
    await dialog.getByRole("button", { name: "Launch instance", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText(/inactive deviceInstance/i);
    expect(nicoApi.matchingRequests("POST", "instance")).toHaveLength(initialCreates);
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
  });

  test("status polling stops and reports an Error terminal state", async ({ page, nicoApi }) => {
    nicoApi.rebootTerminalStatus = "Error";
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await resource(page, "instance", "instance-a").click();

    await workflowAction(page, "reboot-instance").click();
    const dialog = workflowDialog(page, "Reboot instance");
    await submit(dialog, "Reboot instance");

    await expect.poll(() => nicoApi.state.instances.find((instance) => instance.id === "instance-a")?.status).toBe("Error");
    await expect(page.getByTestId("instance-status-history")).toContainText("Error");
    await expect(page.getByLabel("Resource detail").locator(".badge").first()).toHaveText("Error");
    const readsAtTerminal = nicoApi.matchingRequests("GET", "instance/instance-a").length;
    await page.waitForTimeout(200);
    expect(nicoApi.matchingRequests("GET", "instance/instance-a")).toHaveLength(readsAtTerminal);
  });

  for (const failureStatus of [404, 503]) {
    test(`does not reboot without a successful canonical status-history baseline after ${failureStatus}`, async ({ page, nicoApi }) => {
      nicoApi.state.statusHistory["instance-a"].push({
        status: "Rebooting",
        message: "A prior reboot from another invocation",
        created: "2026-08-28T16:59:30Z",
        updated: "2026-08-28T16:59:30Z"
      });
      // Opening the drawer and the forced pre-workflow reload both fail,
      // leaving no trustworthy baseline against which that older Rebooting
      // row can be classified as preexisting. A drawer may render a 404 as an
      // empty history, but the pre-mutation reload must reject it.
      nicoApi.statusHistoryFailures.set("instance-a", 2);
      nicoApi.statusHistoryFailureStatuses.set("instance-a", failureStatus);
      await openMockNICo(page, nicoApi, "tenant");
      await navigateTo(page, "instances");
      await resource(page, "instance", "instance-a").click();
      if (failureStatus === 404) await expect(page.getByTestId("instance-status-history")).toContainText("no status history");
      else await expect(page.getByTestId("instance-status-history")).toContainText("temporarily unavailable");
      const patchCount = nicoApi.matchingRequests("PATCH", "instance/instance-a").length;

      await workflowAction(page, "reboot-instance").click();

      await expect(workflowDialog(page, "Reboot instance")).toHaveCount(0);
      await expect(page.getByRole("status")).toContainText("Status history unavailable");
      expect(nicoApi.matchingRequests("PATCH", "instance/instance-a")).toHaveLength(patchCount);
    });
  }

  test("the intercepted API enforces canonical placement, boot, and interface dependencies", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    const results = await page.evaluate(async () => {
      const client = window.NICO_RUNTIME.nicoClient;
      const base = {
        name: "invalid-e2e-instance",
        tenantId: "tenant-a",
        vpcId: "vpc-a",
        operatingSystemId: "os-a",
        autoNetwork: false
      };
      const outcome = async (request) => {
        try {
          await request();
          return { status: 201, message: "" };
        } catch (error) {
          return { status: error.status || 0, message: error.body?.message || "" };
        }
      };
      const invalidRequests = [
        { ...base, instanceTypeId: "instance-type-a", machineId: "machine-free", interfaces: [{ subnetId: "subnet-a" }] },
        { ...base, operatingSystemId: "", ipxeScript: "", instanceTypeId: "instance-type-a", interfaces: [{ subnetId: "subnet-a" }] },
        { ...base, instanceTypeId: "instance-type-a", interfaces: [{ subnetId: "subnet-a", ipAddress: "10.10.0.25" }] },
        { ...base, instanceTypeId: "instance-type-a", interfaces: [{ subnetId: "subnet-a", vpcPrefixId: "prefix-a" }] },
        { ...base, instanceTypeId: "instance-type-a", interfaces: [{ vpcId: "vpc-a" }] },
        { ...base, instanceTypeId: "instance-type-a", interfaces: [{ vpcId: "vpc-a", ipFamilies: [] }] },
        { ...base, instanceTypeId: "instance-type-a", interfaces: [{ subnetId: "subnet-a", ipFamilies: ["IPv4"] }] }
      ];
      const invalid = await Promise.all(invalidRequests.map((body) => outcome(() => client.createInstance(body))));
      const batchFixedIp = await outcome(() => client.batchCreateInstances({
        namePrefix: "invalid-batch",
        count: 1,
        tenantId: "tenant-a",
        instanceTypeId: "instance-type-a",
        vpcId: "vpc-a",
        operatingSystemId: "os-a",
        autoNetwork: false,
        interfaces: [{ vpcPrefixId: "prefix-a", ipAddress: "10.10.0.25" }]
      }));
      const osWithIpxeOverride = await outcome(() => client.createInstance({
        ...base,
        name: "valid-os-with-ipxe-override",
        instanceTypeId: "instance-type-a",
        ipxeScript: "#!ipxe\nchain https://boot.example/e2e.ipxe",
        interfaces: [{ vpcId: "vpc-a", ipFamilies: ["IPv4"] }]
      }));
      return { invalid, batchFixedIp, osWithIpxeOverride };
    });

    expect(results.invalid).toEqual([
      { status: 400, message: "Exactly one of instanceTypeId or machineId is required" },
      { status: 400, message: "operatingSystemId or ipxeScript is required" },
      { status: 400, message: "ipAddress requires a vpcPrefixId-backed interface" },
      { status: 400, message: "Each interface requires exactly one of subnetId, vpcPrefixId, or vpcId" },
      { status: 400, message: "A vpcId-backed interface requires at least one ipFamily" },
      { status: 400, message: "A vpcId-backed interface requires at least one ipFamily" },
      { status: 400, message: "ipFamilies is accepted only on a vpcId-backed interface" }
    ]);
    expect(results.batchFixedIp).toEqual({ status: 400, message: "Batch instance interfaces do not accept ipAddress" });
    expect(results.osWithIpxeOverride).toEqual({ status: 201, message: "" });
    expect(nicoApi.state.instances).toHaveLength(3);
  });
});
