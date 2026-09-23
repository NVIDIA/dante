// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect, test } = require("./fixtures/nico-api");
const {
  expectTotal,
  control,
  navigateTo,
  openMockNICo,
  resource,
  workflowAction,
  workflowDialog
} = require("./support/ui");

test.describe("role and tenancy boundaries", () => {
  test("Service Account fixture exposes canonical dual Provider and Tenant context", async ({ page, nicoApi }) => {
    nicoApi.setSession({
      role: "provider",
      organization: "combined-org",
      authorizationRoles: ["PROVIDER_ADMIN"],
      serviceAccountMode: true
    });

    expect(nicoApi.state.serviceAccount).toEqual({
      enabled: true,
      infrastructureProviderId: "provider-a",
      tenantId: "tenant-a"
    });
    expect(nicoApi.state.serviceAccount).not.toHaveProperty("roles");
    expect(nicoApi.state.tenantAccounts.find((account) => account.tenantId === "tenant-a"))
      .toMatchObject({ infrastructureProviderOrg: "combined-org", tenantOrg: "combined-org", status: "Ready" });

    await page.goto("./");
    await expect(page.getByLabel("Operator view")).toContainText("Provider admin");
    await expect(page.getByLabel("Operator view")).toContainText("Tenant admin");
  });

  test("provider viewers retain inventory access without mutation-looking controls", async ({ page, nicoApi }) => {
    nicoApi.developmentAuthEnabled = false;
    nicoApi.setSession({
      role: "provider",
      organization: "test-org",
      authorizationRoles: ["PROVIDER_VIEWER"],
      serviceAccountMode: false
    });
    await page.goto("./");
    await expect(page.locator("html")).toHaveAttribute("data-nico-data-mode", "live");
    await expect(page.getByTestId("operator-role")).toContainText("Provider viewer");

    await page.locator('.nav-item[data-view="onboarding"]').click();
    await expect(workflowAction(page, "create-expected-machine")).toHaveCount(0);
    await expect(workflowAction(page, "create-ip-block")).toHaveCount(0);
    await expect(workflowAction(page, "create-operating-system")).toHaveCount(0);
    await page.locator('.nav-item[data-view="configuration"]').click();
    await expect(workflowAction(page, "create-operating-system")).toHaveCount(0);

    await navigateTo(page, "tenants");
    await expect(resource(page, "tenant", "account-a")).toBeVisible();
    await expect(resource(page, "allocation", "allocation-a")).toBeVisible();
    await expect(resource(page, "instanceType", "instance-type-a")).toBeVisible();
    await expect(page.locator("[data-workflow-action]")).toHaveCount(0);
    await expect(page.locator("[data-demo-action]")).toHaveCount(0);

    const mutationStatuses = await page.evaluate(async () => {
      const client = window.NICO_RUNTIME.nicoClient;
      const probes = [
        () => client.createTenantAccount({ tenantOrg: "viewer-must-not-create" }),
        () => client.updateAllocation("allocation-a", { name: "viewer-must-not-update" }),
        () => client.deleteInstanceType("instance-type-a"),
        () => client.createInstanceTypeMachineAssociations("instance-type-a", { machineIds: ["machine-free"] }),
        () => client.createExpectedMachine({
          siteId: "site-a",
          bmcMacAddress: "02:00:00:00:00:81",
          chassisSerialNumber: "VIEWER-MUST-NOT-CREATE"
        }),
        () => client.createIPBlock({
          name: "viewer-must-not-create",
          siteId: "site-a",
          routingType: "DatacenterOnly",
          prefix: "10.81.0.0",
          prefixLength: 16,
          protocolVersion: "IPv4"
        }),
        () => client.createOperatingSystem({
          name: "viewer-must-not-create",
          ipxeScript: "#!ipxe"
        })
      ];
      return Promise.all(probes.map(async (probe) => {
        try {
          await probe();
          return 200;
        } catch (error) {
          return error.status || 0;
        }
      }));
    });
    expect(mutationStatuses).toEqual([403, 403, 403, 403, 403, 403, 403]);
    expect(nicoApi.state.tenantAccounts.some((account) => account.tenantOrg === "viewer-must-not-create")).toBe(false);
    expect(nicoApi.state.allocations.find((allocation) => allocation.id === "allocation-a")?.name).toBe("Alpha GPU reservation");
    expect(nicoApi.state.instanceTypes.some((instanceType) => instanceType.id === "instance-type-a")).toBe(true);
    expect(nicoApi.state.expectedMachines.some((machine) => machine.chassisSerialNumber === "VIEWER-MUST-NOT-CREATE")).toBe(false);
    expect(nicoApi.state.ipBlocks.some((block) => block.name === "viewer-must-not-create")).toBe(false);
    expect(nicoApi.state.operatingSystems.some((os) => os.name === "viewer-must-not-create")).toBe(false);

    await page.locator('.nav-item[data-view="machines"]').click();
    await resource(page, "machine", "machine-a").click();
    await expect(page.getByLabel("Resource detail")).toContainText("machine-a");
    await expect(page.getByLabel("Resource detail").locator("[data-workflow-action], [data-demo-action]")).toHaveCount(0);
  });

  test("provider operators see provider workflows while tenant-only instance inventory stays unavailable", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");

    await expect(page.getByTestId("operator-role")).toContainText("Provider admin");
    await expectTotal(page, "tenant-account-total", 2);
    await expectTotal(page, "allocation-total", 2);
    await expect(resource(page, "tenant", "account-secret")).toBeVisible();
    await expect(workflowAction(page, "create-tenant-account").first()).toBeVisible();
    await expect(workflowAction(page, "create-allocation")).toBeVisible();
    await expect(workflowAction(page, "create-instance-type")).toBeVisible();
    expect(nicoApi.lastRequest("GET", "instance/type")?.query).not.toHaveProperty("includeAllocationStats");

    await navigateTo(page, "instances");
    await expect(page.getByTestId("instance-view-gate")).toContainText("This session has no Tenant view.");
    await expect(page.getByRole("button", { name: "View tenant instances" })).toHaveCount(0);
    await expect(resource(page, "instance", "instance-a")).toHaveCount(0);
    await expect(resource(page, "instance", "instance-secret")).toHaveCount(0);
    await expect(workflowAction(page, "create-instance")).toHaveCount(0);

    const providerInstanceStatuses = await page.evaluate(async () => {
      const client = window.NICO_RUNTIME.nicoClient;
      const probes = [
        () => client.listInstances(),
        () => client.getInstance("instance-a"),
        () => client.createInstance({}),
        () => client.batchCreateInstances({}),
        () => client.updateInstance("instance-a", { name: "must-not-change" }),
        () => client.deleteInstance("instance-a")
      ];
      return Promise.all(probes.map(async (probe) => {
        try {
          await probe();
          return 200;
        } catch (error) {
          return error.status || 0;
        }
      }));
    });
    expect(providerInstanceStatuses).toEqual([403, 403, 403, 403, 403, 403]);
  });

  test("provider-only operators cannot register tenant raw iPXE operating systems", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "provider");
    await page.locator('.nav-item[data-view="onboarding"]').click();
    await expect(workflowAction(page, "create-operating-system")).toHaveCount(0);
    await page.locator('.nav-item[data-view="configuration"]').click();
    await expect(workflowAction(page, "create-operating-system")).toHaveCount(0);

    const status = await page.evaluate(async () => {
      try {
        await window.NICO_RUNTIME.nicoClient.createOperatingSystem({
          name: "provider-must-not-create",
          ipxeScript: "#!ipxe\ndhcp"
        });
        return 200;
      } catch (error) {
        return error.status || 0;
      }
    });

    expect(status).toBe(403);
    expect(nicoApi.state.operatingSystems.some((os) => os.name === "provider-must-not-create")).toBe(false);
  });

  test("Provider and dual-role Operating System reads exclude other tenants", async ({ page, nicoApi }) => {
    nicoApi.state.operatingSystems.push(
      { id: "os-own", name: "Tenant Alpha private OS", tenantId: "tenant-a", type: "iPXE", status: "Ready" },
      { id: "os-secret", name: "Secret Tenant private OS", tenantId: "tenant-secret", type: "iPXE", status: "Ready" }
    );
    nicoApi.setSession({
      role: "provider",
      organization: "test-org",
      authorizationRoles: ["PROVIDER_ADMIN"],
      serviceAccountMode: false
    });
    await page.goto("./");
    await expect(page.locator("html")).toHaveAttribute("data-nico-data-mode", "live");
    let result = await page.evaluate(async () => {
      const client = window.NICO_RUNTIME.nicoClient;
      const items = await client.listOperatingSystems();
      let secretStatus = 200;
      try { await client.getOperatingSystem("os-secret"); } catch (error) { secretStatus = error.status || 0; }
      return { ids: items.map((item) => item.id), secretStatus };
    });
    expect(result).toEqual({ ids: ["os-a"], secretStatus: 403 });

    nicoApi.setSession({
      role: "provider",
      organization: "test-org",
      authorizationRoles: ["PROVIDER_ADMIN", "TENANT_ADMIN"],
      serviceAccountMode: false
    });
    await page.reload();
    await expect(page.locator("html")).toHaveAttribute("data-nico-data-mode", "live");
    result = await page.evaluate(async () => {
      const client = window.NICO_RUNTIME.nicoClient;
      const items = await client.listOperatingSystems();
      let secretStatus = 200;
      try { await client.getOperatingSystem("os-secret"); } catch (error) { secretStatus = error.status || 0; }
      return { ids: items.map((item) => item.id).sort(), secretStatus };
    });
    expect(result).toEqual({ ids: ["os-a", "os-own"], secretStatus: 403 });

    await page.getByLabel("Operator view").selectOption("tenant");
    await page.locator('.nav-item[data-view="configuration"]').click();
    await expect(page.getByText("Tenant Alpha private OS", { exact: true })).toBeVisible();
    await expect(page.getByText("Secret Tenant private OS", { exact: true })).toHaveCount(0);
  });

  test("tenant onboarding denies provider IP Blocks and Expected Machines outside targeted site scope", async ({ page, nicoApi }) => {
    nicoApi.state.sites.push({
      id: "site-outside-tenant",
      name: "Provider-only Site",
      displayName: "Provider-only Site",
      status: "Registered",
      isOnline: true,
      capabilities: {},
      created: "2026-08-28T17:00:00Z",
      updated: "2026-08-28T17:00:00Z"
    });
    await openMockNICo(page, nicoApi, "tenant");
    await page.getByLabel("Inventory site scope").selectOption("site-disabled");
    await page.locator('.nav-item[data-view="onboarding"]').click();
    await expect(workflowAction(page, "create-expected-machine")).toHaveCount(0);
    await expect(workflowAction(page, "create-ip-block")).toHaveCount(0);

    const mutationStatuses = await page.evaluate(async () => {
      const client = window.NICO_RUNTIME.nicoClient;
      const probes = [
        () => client.createExpectedMachine({
          siteId: "site-disabled",
          bmcMacAddress: "02:00:00:00:00:82",
          chassisSerialNumber: "TARGETING-DISABLED"
        }),
        () => client.createExpectedMachine({
          siteId: "site-outside-tenant",
          bmcMacAddress: "02:00:00:00:00:83",
          chassisSerialNumber: "CROSS-SITE-DENIED"
        }),
        () => client.createIPBlock({
          name: "tenant-must-not-create",
          siteId: "site-a",
          routingType: "DatacenterOnly",
          prefix: "10.83.0.0",
          prefixLength: 16,
          protocolVersion: "IPv4"
        })
      ];
      return Promise.all(probes.map(async (probe) => {
        try {
          await probe();
          return 200;
        } catch (error) {
          return error.status || 0;
        }
      }));
    });

    expect(mutationStatuses).toEqual([403, 403, 403]);
    expect(nicoApi.state.expectedMachines.some((machine) => ["TARGETING-DISABLED", "CROSS-SITE-DENIED"].includes(machine.chassisSerialNumber))).toBe(false);
    expect(nicoApi.state.ipBlocks.some((block) => block.name === "tenant-must-not-create")).toBe(false);
  });

  test("tenant operators see only their resources and API-authorized lifecycle actions", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "tenants");

    await expect(page.getByTestId("operator-role")).toContainText("Tenant admin");
    await expectTotal(page, "tenant-account-total", 1);
    await expectTotal(page, "allocation-total", 1);
    await expect(resource(page, "tenant", "account-a")).toBeVisible();
    await expect(resource(page, "tenant", "account-secret")).toHaveCount(0);
    await expect(page.getByText("Secret Tenant", { exact: true })).toHaveCount(0);
    await expect(page.getByText("allocation-secret", { exact: false })).toHaveCount(0);
    await expect(workflowAction(page, "create-tenant-account")).toHaveCount(0);
    await expect(workflowAction(page, "create-allocation")).toHaveCount(0);
    await expect(workflowAction(page, "create-instance-type")).toHaveCount(0);
    await expect(page.getByText("Tenant-account total").locator("..")).toContainText("1");
    await expect(page.getByText("Instance total", { exact: true }).locator("..")).toContainText("1");
    const tenantIPBlockIds = await page.evaluate(async () => (await window.NICO_RUNTIME.nicoClient.listIPBlocks()).map((block) => block.id));
    expect(tenantIPBlockIds).toEqual(["ip-block-derived-tenant-a"]);

    await navigateTo(page, "instances");
    await expectTotal(page, "instance-total", 1);
    await expect(resource(page, "instance", "instance-a")).toBeVisible();
    await expect(resource(page, "instance", "instance-secret")).toHaveCount(0);
    await expect(page.getByText("secret-worker-01", { exact: true })).toHaveCount(0);
    await expect(workflowAction(page, "create-instance")).toBeVisible();
    await expect(workflowAction(page, "batch-create-instances")).toBeVisible();
    expect(nicoApi.lastRequest("GET", "instance/type")?.query).toMatchObject({ includeAllocationStats: "true" });

    await page.locator('.nav-item[data-view="machines"]').click();
    await expect(resource(page, "machine", "machine-a")).toBeVisible();
    await expect(resource(page, "machine", "machine-free")).toBeVisible();
    await expect(resource(page, "machine", "machine-secret")).toHaveCount(0);
    await expect(resource(page, "machine", "machine-restricted-free")).toHaveCount(0);
  });

  test("dual-role tenant view includes default-capability provider sites and targeted machines", async ({ page, nicoApi }) => {
    nicoApi.authorizationRoles = ["PROVIDER_ADMIN", "TENANT_ADMIN"];
    nicoApi.state.sites.find((site) => site.id === "site-a").infrastructureProviderId = "provider-a";
    nicoApi.state.instanceTypes.find((instanceType) => instanceType.id === "instance-type-a").infrastructureProviderId = "provider-a";
    nicoApi.state.tenantAccounts.find((account) => account.id === "account-a").siteCapabilities = [
      { siteIds: [], targetedInstanceCreation: true },
      { siteIds: ["site-disabled"], targetedInstanceCreation: false }
    ];
    nicoApi.state.instances.push({
      id: "instance-disabled-own",
      name: "disabled-site-owned-instance",
      tenantId: "tenant-a",
      siteId: "site-disabled",
      machineId: "machine-health-private",
      instanceTypeId: "instance-type-a",
      vpcId: "vpc-a",
      status: "Ready",
      interfaces: [],
      created: "2026-08-28T17:00:00Z",
      updated: "2026-08-28T17:00:00Z"
    });
    nicoApi.state.machines.push({
      id: "machine-health-private",
      controllerMachineId: "machine-health-private",
      siteId: "site-disabled",
      instanceId: "instance-disabled-own",
      tenantId: "tenant-a",
      instanceTypeId: "instance-type-a",
      isAssigned: true,
      isUsableByTenant: false,
      status: "Ready",
      serialNumber: "PROVIDER-ONLY-SERIAL",
      bmcIp: "192.0.2.201",
      health: {
        status: "Degraded",
        summary: "PROVIDER-ONLY-HEALTH",
        alertCount: 1,
        observedAt: "2026-08-28T17:00:00Z"
      }
    });
    nicoApi.state.sshKeyGroups.push({
      id: "ssh-key-group-secret",
      name: "SECRET TENANT KEYS",
      tenantId: "tenant-secret",
      status: "Ready",
      sshKeys: [{ id: "secret-key" }],
      siteAssociations: [{ siteId: "site-a" }]
    });
    nicoApi.state.sites.push({
      id: "site-default-targeted",
      infrastructureProviderId: "provider-a",
      name: "Default Targeted Site",
      displayName: "Default Targeted Site",
      status: "Registered",
      isOnline: true,
      capabilities: { imageBasedOperatingSystem: true },
      created: "2026-08-28T17:00:00Z",
      updated: "2026-08-28T17:00:00Z"
    });
    nicoApi.state.machines.push({
      id: "machine-default-targeted",
      controllerMachineId: "machine-default-targeted",
      siteId: "site-default-targeted",
      isAssigned: false,
      isUsableByTenant: true,
      status: "Ready",
      serialNumber: "DUAL-PROVIDER-SERIAL",
      bmcIp: "192.0.2.200",
      health: { status: "Healthy", observedAt: "2026-08-28T17:00:00Z" }
    });
    nicoApi.state.machines.push(
      {
        id: "machine-inconsistent-instance",
        controllerMachineId: "machine-inconsistent-instance",
        siteId: "site-default-targeted",
        instanceId: "instance-secret",
        isAssigned: false,
        isUsableByTenant: true,
        status: "Ready",
        health: { status: "Healthy", observedAt: "2026-08-28T17:00:00Z" }
      },
      {
        id: "machine-inconsistent-assigned",
        controllerMachineId: "machine-inconsistent-assigned",
        siteId: "site-default-targeted",
        isAssigned: true,
        isUsableByTenant: true,
        status: "Ready",
        health: { status: "Healthy", observedAt: "2026-08-28T17:00:00Z" }
      },
      {
        id: "machine-inconsistent-tenant",
        controllerMachineId: "machine-inconsistent-tenant",
        siteId: "site-default-targeted",
        instanceId: "instance-secret",
        tenantId: "tenant-a",
        isAssigned: true,
        isUsableByTenant: true,
        status: "Ready",
        health: { status: "Healthy", observedAt: "2026-08-28T17:00:00Z" }
      }
    );

    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "instances");
    await expect(page.getByTestId("instance-view-gate")).toBeVisible();
    await expect(resource(page, "instance", "instance-a")).toHaveCount(0);
    await expect(resource(page, "instance", "instance-secret")).toHaveCount(0);
    await expect(page.getByRole("heading", { name: "Lifecycle states" })).toHaveCount(0);
    await expect(page.getByLabel("Operator view")).toHaveValue("provider");

    await navigateTo(page, "tenants");
    await expect(page.getByRole("heading", { name: "Current tenant", exact: true })).toHaveCount(0);
    await resource(page, "instanceType", "instance-type-a").click();
    await expect(page.getByLabel("Resource detail")).toContainText("Visible matched machines");
    await expect(page.getByLabel("Resource detail")).toContainText("Provider-authorized machine inventory");
    await expect(page.getByLabel("Resource detail")).not.toContainText("Allocated to tenants");
    await page.getByRole("button", { name: "Close details" }).click();

    await page.getByLabel("Inventory site scope").selectOption("site-default-targeted");
    await page.locator('.nav-item[data-view="machines"]').click();
    await resource(page, "machine", "machine-default-targeted").click();
    await expect(page).toHaveURL(/#provider\/machines\/machine\/machine-default-targeted\?site=site-default-targeted$/);
    await expect(page.getByLabel("Resource detail")).toContainText("DUAL-PROVIDER-SERIAL");
    await page.getByLabel("Operator view").selectOption("tenant");
    await expect(page.getByLabel("Operator view")).toHaveValue("tenant");
    await expect(page).toHaveURL(/#tenant\/machines\?site=site-default-targeted$/);
    await expect(page.getByLabel("Resource detail")).toHaveAttribute("aria-hidden", "true");
    await expect(page.getByText("DUAL-PROVIDER-SERIAL", { exact: false })).toHaveCount(0);
    await page.getByLabel("Inventory site scope").selectOption("site-disabled");
    await expect(resource(page, "machine", "machine-health-private")).toBeVisible();
    await expect(resource(page, "machine", "machine-health-private")).toContainText("Unknown");
    await expect(page.getByText("PROVIDER-ONLY-HEALTH", { exact: false })).toHaveCount(0);
    await resource(page, "machine", "machine-health-private").click();
    await expect(page.getByLabel("Resource detail")).toContainText("Aggregate healthUnknown");
    await expect(page.getByLabel("Resource detail")).not.toContainText("PROVIDER-ONLY-HEALTH");
    await page.getByRole("button", { name: "Close details" }).click();
    await navigateTo(page, "overview");
    await expect(page.getByText("PROVIDER-ONLY-HEALTH", { exact: false })).toHaveCount(0);
    await expect(page.locator('.nav-item[data-view="operations"]')).toHaveCount(0);
    await expect(page.getByLabel("Inventory site scope").locator('option[value="site-default-targeted"]')).toHaveCount(1);
    await page.getByLabel("Inventory site scope").selectOption("site-default-targeted");

    await page.locator('.nav-item[data-view="machines"]').click();
    await expect(resource(page, "machine", "machine-default-targeted")).toBeVisible();
    await expect(resource(page, "machine", "machine-inconsistent-instance")).toHaveCount(0);
    await expect(resource(page, "machine", "machine-inconsistent-assigned")).toHaveCount(0);
    await expect(resource(page, "machine", "machine-inconsistent-tenant")).toHaveCount(0);
    await page.getByLabel("Inventory site scope").selectOption("site-a");
    await navigateTo(page, "tenants");
    await resource(page, "instanceType", "instance-type-a").click();
    await expect(page.getByLabel("Resource detail")).toContainText("Allocated to tenants");
    await expect(page.getByLabel("Resource detail")).not.toContainText("Visible matched machines");
    await page.locator('.nav-item[data-view="configuration"]').click();
    await expect(page.getByText("SECRET TENANT KEYS", { exact: true })).toHaveCount(0);
    await page.getByLabel("Inventory site scope").selectOption("site-default-targeted");
    await navigateTo(page, "instances");
    await workflowAction(page, "create-instance").click();
    const dialog = workflowDialog(page, "Create instance");
    await expect(control(dialog, "machineId").locator('option[value="machine-default-targeted"]')).toHaveCount(1);
  });

  test("site capability state removes targeted-machine input but keeps instance-type launch", async ({ page, nicoApi }) => {
    await openMockNICo(page, nicoApi, "tenant");
    await page.getByLabel("Inventory site scope").selectOption("site-disabled");
    await navigateTo(page, "instances");

    await workflowAction(page, "create-instance").click();
    const dialog = workflowDialog(page, "Create instance");
    await expect(dialog).toBeVisible();
    await expect(dialog.locator("[data-site-capability-note]")).toContainText("Targeted machines disabled");
    await expect(control(dialog, "instanceTypeId")).toBeVisible();
    const targetedMachine = control(dialog, "machineId");
    if (await targetedMachine.count()) await expect(targetedMachine).toBeDisabled();
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
  });

  test("a tenant accepts only its own pending invitation", async ({ page, nicoApi }) => {
    nicoApi.state.tenantAccounts.find((account) => account.id === "account-a").status = "Invited";
    await openMockNICo(page, nicoApi, "tenant");
    await navigateTo(page, "tenants");
    await resource(page, "tenant", "account-a").click();

    await expect(workflowAction(page, "accept-tenant-account")).toBeVisible();
    await workflowAction(page, "accept-tenant-account").click();
    const dialog = workflowDialog(page, "Accept tenant account invitation");
    await dialog.getByRole("button", { name: "Accept invitation", exact: true }).click();
    await expect(dialog).toBeHidden();

    expect(nicoApi.lastRequest("PATCH", "tenant/account/account-a")?.body).toEqual({});
    await expect(page.getByRole("heading", { name: "Tenant Alpha" })).toBeVisible();
    await expect(page.getByLabel("Resource detail")).toContainText("Ready");
    await expect(workflowAction(page, "accept-tenant-account")).toHaveCount(0);
  });

  test("an API 403 removes a role-claimed capability without exposing server detail", async ({ page, nicoApi }) => {
    nicoApi.denials.add("POST allocation");
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");

    await workflowAction(page, "create-allocation").click();
    const dialog = workflowDialog(page, "Create allocation");
    await control(dialog, "name").fill("must-be-denied");
    await control(dialog, "tenantId").selectOption("tenant-a");
    await control(dialog, "siteId").selectOption("site-a");
    await dialog.getByRole("button", { name: "Create allocation", exact: true }).click();
    const alert = dialog.getByRole("alert");
    await expect(alert).toContainText("HTTP 403");
    await expect(alert).not.toContainText("tenant-secret");
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();

    await navigateTo(page, "instances");
    await navigateTo(page, "tenants");
    await expect(workflowAction(page, "create-allocation")).toHaveCount(0);
    await expect(workflowAction(page, "create-tenant-account").first()).toBeVisible();
  });

  test("a denied delete removes only that exact action", async ({ page, nicoApi }) => {
    nicoApi.denials.add("DELETE allocation/allocation-a");
    await openMockNICo(page, nicoApi, "provider");
    await navigateTo(page, "tenants");
    await resource(page, "allocation", "allocation-a").click();

    await expect(workflowAction(page, "edit-allocation")).toBeVisible();
    await workflowAction(page, "delete-allocation").click();
    const dialog = workflowDialog(page, "Delete allocation");
    await dialog.getByRole("button", { name: "Delete allocation", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText("HTTP 403");
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();

    await expect(workflowAction(page, "delete-allocation")).toHaveCount(0);
    await expect(workflowAction(page, "edit-allocation")).toBeVisible();
    expect(nicoApi.state.allocations.find((allocation) => allocation.id === "allocation-a")?.name).toBe("Alpha GPU reservation");
  });

  test("cross-tenant detail endpoints return non-disclosing authorization failures", async ({ page, nicoApi }) => {
    nicoApi.state.expectedMachines.push({
      id: "expected-machine-restricted",
      name: "RESTRICTED EXPECTED MACHINE",
      siteId: "site-disabled",
      bmcMacAddress: "02:00:00:00:00:91",
      chassisSerialNumber: "RESTRICTED-CHASSIS",
      machineId: null,
      created: "2026-08-28T17:00:00Z",
      updated: "2026-08-28T17:00:00Z"
    });
    nicoApi.state.operatingSystems.push({
      id: "os-secret",
      name: "SECRET TENANT OS",
      tenantId: "tenant-secret",
      type: "iPXE",
      allowOverride: true,
      isActive: true,
      status: "Ready"
    });
    await openMockNICo(page, nicoApi, "tenant");

    await page.locator('.nav-item[data-view="configuration"]').click();
    await expect(page.getByText("SECRET TENANT OS", { exact: true })).toHaveCount(0);

    const results = await page.evaluate(async () => {
      const client = window.NICO_RUNTIME.nicoClient;
      const probes = [
        ["tenant/account/account-secret", () => client.getTenantAccount("account-secret")],
        ["allocation/allocation-secret", () => client.getAllocation("allocation-secret")],
        ["instance/instance-secret", () => client.getInstance("instance-secret")],
        ["expected-machine/expected-machine-restricted", () => client.getExpectedMachine("expected-machine-restricted")],
        ["operating-system/os-secret", () => client.getOperatingSystem("os-secret")],
        ["PATCH tenant/account/account-secret", () => client.updateTenantAccount("account-secret", {})],
        ["PATCH allocation/allocation-secret", () => client.updateAllocation("allocation-secret", { name: "must-not-change" })],
        ["PATCH instance/instance-secret", () => client.updateInstance("instance-secret", { name: "must-not-change" })]
      ];
      return Promise.all(probes.map(async ([path, probe]) => {
        try {
          return { path, status: 200, body: JSON.stringify(await probe()) };
        } catch (error) {
          return { path, status: error.status || 0, body: JSON.stringify(error.body || {}) };
        }
      }));
    });

    expect(results.map((result) => result.status)).toEqual([403, 403, 403, 403, 403, 403, 403, 403]);
    for (const result of results) {
      expect(result.body).not.toContain("Secret Tenant");
      expect(result.body).not.toContain("secret-worker-01");
      expect(result.body).not.toContain("RESTRICTED-CHASSIS");
      expect(result.body).not.toContain("SECRET TENANT OS");
    }
    expect(nicoApi.state.allocations.find((allocation) => allocation.id === "allocation-secret")?.name).toBe("Secret reservation");
    expect(nicoApi.state.instances.find((instance) => instance.id === "instance-secret")?.name).toBe("secret-worker-01");
  });
});


test("dual-role Instances explains Provider scope and offers a direct Tenant switch", async ({ page, nicoApi }) => {
  nicoApi.setSession({ role: "provider", organization: "combined-org", authorizationRoles: ["PROVIDER_ADMIN"], serviceAccountMode: true });
  nicoApi.instanceTerminalEnabled = true;
  await page.goto("./#instances");
  await expect(page.getByTestId("instance-view-gate")).toBeVisible();
  await expect(page.getByText("The API returned no instance records for this site.")).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "Lifecycle states" })).toHaveCount(0);
  await expect(page.locator('.nav-item[data-view="instances"]')).toHaveText("Instances");
  await page.getByRole("button", { name: "View tenant instances" }).click();
  await expect(page.getByLabel("Operator view")).toHaveValue("tenant");
  await expect(resource(page, "instance", "instance-a")).toBeVisible();
  await expect(resource(page, "instance", "instance-secret")).toHaveCount(0);
  await resource(page, "instance", "instance-a").click();
  await expect(page.getByRole("button", { name: "Open SSH terminal" })).toHaveCount(0);
});
