// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const {
  initialize,
  collectionDisplayState,
  scopeLoadWarnings,
  taskProgress,
  structuredDetailError,
  developmentAuthorizationRoles,
  deriveOperatorContext,
  effectiveTargetedInstanceCreation,
  reconciledTotal,
  officialNICoDocumentationOrigin,
  officialNICoDocumentation,
  officialNICoDocumentationURL
} = require("../app.js");
require("../adapters/view-models.js");

function classList() {
  return {
    add() {},
    remove() {},
    toggle() {}
  };
}

test("official documentation destinations stay on the canonical HTTPS origin", () => {
  assert.equal(officialNICoDocumentationOrigin, "https://docs.nvidia.com/infra-controller");
  assert.ok(Object.isFrozen(officialNICoDocumentation));
  assert.ok(Object.keys(officialNICoDocumentation).length > 0);
  for (const [key, value] of Object.entries(officialNICoDocumentation)) {
    const url = new URL(value);
    assert.equal(url.origin, "https://docs.nvidia.com");
    assert.match(url.pathname, /^\/infra-controller\//, key);
    assert.equal(officialNICoDocumentationURL(key), value);
  }
  assert.equal(officialNICoDocumentationURL("not-a-documentation-key"), "");
  assert.equal(officialNICoDocumentationURL("toString"), "");
});

function element() {
  return {
    classList: classList(),
    dataset: {},
    hidden: false,
    innerHTML: "",
    scrollTop: 0,
    addEventListener() {},
    focus() {},
    insertAdjacentHTML() {},
    querySelectorAll() { return []; },
    setAttribute() {}
  };
}

function baseData(overrides = {}) {
  return {
    generatedAt: "2026-08-20T12:00:00Z",
    loadWarnings: [],
    sites: [{
      id: "site-a",
      name: "Site A",
      description: "Test site",
      status: "Registered",
      isOnline: true,
      location: { city: "Santa Clara", region: "CA", country: "US" },
      capabilities: {
        nativeNetworking: true,
        networkSecurityGroup: false,
        nvLinkPartition: true,
        flow: true,
        imageBasedOperatingSystem: false
      },
      machineStats: { total: 0, ready: 0, allocated: 0, provisioning: 0, attention: 0, unknownHealth: 0 },
      agentVersion: "1.0.0",
      lastSeenAt: null,
      updatedAt: null,
      infrastructureProviderId: "provider-a"
    }],
    tenantAccounts: [],
    allocations: [],
    vpcs: [],
    subnets: [],
    instanceTypes: [],
    instances: [],
    operatingSystems: [],
    machines: [],
    racks: [],
    taskRuns: [],
    sshKeyGroups: [],
    activity: [],
    repairs: [],
    credentials: [],
    kubernetesComponents: [],
    kubernetesStatus: {
      enabled: true,
      available: true,
      complete: true,
      podsAvailable: true,
      error: ""
    },
    ...overrides
  };
}

function capacityWorkflowData(overrides = {}) {
  const ownTenantId = "tenant-own";
  const foreignTenantId = "tenant-foreign-secret";
  return baseData({
    authorization: { roles: [] },
    currentProvider: { id: "provider-a", org: "provider-org" },
    currentTenant: null,
    tenantStats: { tenantAccount: { total: 2 }, instance: { total: 3 } },
    tenantAccounts: [
      {
        id: "account-own",
        tenantId: ownTenantId,
        tenantOrg: "tenant-own-org",
        displayName: "Authorized Tenant",
        infrastructureProviderId: "provider-a",
        status: "Ready",
        targetedInstanceCreation: {
          accountDefault: true,
          siteOverrides: [{ enabled: false, siteIds: ["site-a"] }]
        },
        siteCapabilities: ["site-a"],
        createdAt: "2026-08-19T12:00:00Z"
      },
      {
        id: "account-foreign-secret",
        tenantId: foreignTenantId,
        tenantOrg: "foreign-secret-org",
        displayName: "Foreign Secret Tenant",
        infrastructureProviderId: "provider-a",
        status: "Ready",
        targetedInstanceCreation: { accountDefault: true, siteOverrides: [] },
        siteCapabilities: ["site-a"],
        createdAt: "2026-08-19T12:00:00Z"
      }
    ],
    allocations: [
      {
        id: "allocation-own",
        name: "Authorized Allocation",
        description: "Own capacity",
        tenantId: ownTenantId,
        siteId: "site-a",
        status: "Registered",
        allocationConstraints: [{
          id: "constraint-own",
          resourceType: "InstanceType",
          resourceTypeId: "type-a",
          constraintType: "Reserved",
          constraintValue: 2
        }]
      },
      {
        id: "allocation-foreign-secret",
        name: "Foreign Secret Allocation",
        description: "Must never render to tenant",
        tenantId: foreignTenantId,
        siteId: "site-a",
        status: "Registered",
        allocationConstraints: [{
          id: "constraint-foreign-secret",
          resourceType: "InstanceType",
          resourceTypeId: "type-a",
          constraintType: "Reserved",
          constraintValue: 1
        }]
      }
    ],
    vpcs: [
      { id: "vpc-own", name: "Authorized VPC", tenantId: ownTenantId, siteId: "site-a", status: "Ready", routingProfile: "Default" },
      { id: "vpc-foreign-secret", name: "Foreign Secret VPC", tenantId: foreignTenantId, siteId: "site-a", status: "Ready", routingProfile: "Default" }
    ],
    instanceTypes: [{
      id: "type-a",
      siteId: "site-a",
      name: "GPU type",
      description: "Test type",
      status: "Ready",
      controllerMachineType: "x86_64",
      machineAssociations: [
        { id: "association-own", machineId: "machine-own" },
        { id: "association-foreign-secret", machineId: "machine-foreign-secret" }
      ],
      allocationStats: { source: "api", assigned: 3, total: 3, used: 3, unused: 0, unusedUsable: 0, maxAllocatable: 2 }
    }],
    machines: [
      {
        id: "machine-own",
        controllerMachineId: "controller-own",
        controllerMachineType: "x86_64",
        hwSkuDeviceType: "gpu",
        siteId: "site-a",
        instanceTypeId: "type-a",
        instanceId: "instance-own-a",
        tenantId: ownTenantId,
        allocationStatus: "Allocated",
        isUsableByTenant: true,
        status: "Ready",
        health: { status: "Healthy", source: "test", successes: [], alerts: [], alertCount: 0, summary: "" },
        placementInRack: { rackId: "rack-a", rackName: "Rack A", rackUnit: "U1" },
        metadata: { serialNumber: "serial-own", bmcIp: "192.0.2.1", powerState: "On" },
        associatedDpuMachineIds: [],
        lastSeenAt: null,
        updatedAt: null
      },
      {
        id: "machine-foreign-secret",
        controllerMachineId: "controller-foreign-secret",
        controllerMachineType: "x86_64",
        hwSkuDeviceType: "gpu",
        siteId: "site-a",
        instanceTypeId: "type-a",
        instanceId: "instance-foreign-secret",
        tenantId: foreignTenantId,
        allocationStatus: "Allocated",
        isUsableByTenant: true,
        status: "Ready",
        health: { status: "Healthy", source: "test", successes: [], alerts: [], alertCount: 0, summary: "" },
        placementInRack: { rackId: "rack-a", rackName: "Rack A", rackUnit: "U2" },
        metadata: { serialNumber: "serial-foreign-secret", bmcIp: "192.0.2.2", powerState: "On" },
        associatedDpuMachineIds: [],
        lastSeenAt: null,
        updatedAt: null
      }
    ],
    instances: [
      {
        id: "instance-own-a",
        name: "Authorized Instance A",
        description: "Own workload A",
        tenantId: ownTenantId,
        siteId: "site-a",
        instanceTypeId: "type-a",
        machineId: "machine-own",
        vpcId: "vpc-own",
        status: "Ready",
        interfaces: [{ address: "192.0.2.10" }],
        createdAt: "2026-08-20T10:00:00Z",
        updatedAt: "2026-08-20T11:00:00Z"
      },
      {
        id: "instance-own-b",
        name: "Authorized Instance B",
        description: "Own workload B",
        tenantId: ownTenantId,
        siteId: "site-a",
        instanceTypeId: "type-a",
        machineId: null,
        vpcId: "vpc-own",
        status: "Provisioning",
        interfaces: [],
        createdAt: "2026-08-20T10:00:00Z",
        updatedAt: "2026-08-20T11:00:00Z"
      },
      {
        id: "instance-foreign-secret",
        name: "Foreign Secret Instance",
        description: "Must never render to tenant",
        tenantId: foreignTenantId,
        siteId: "site-a",
        instanceTypeId: "type-a",
        machineId: "machine-foreign-secret",
        vpcId: "vpc-foreign-secret",
        status: "Ready",
        interfaces: [{ address: "198.51.100.99" }],
        createdAt: "2026-08-20T10:00:00Z",
        updatedAt: "2026-08-20T11:00:00Z"
      }
    ],
    ...overrides
  });
}

function mountApplication(data, hash = "#overview", runtime = { dataMode: "live" }) {
  const previousWindow = global.window;
  const previousDocument = global.document;
  const sidebar = element();
  const main = element();
  const environment = element();
  const globalSearch = element();
  const themeToggle = element();
  const backdrop = element();
  const drawer = element();
  const drawerClose = element();
  const modal = element();
  const body = element();
  const documentElement = element();

  global.window = {
    location: { hash },
    history: { pushState(_state, _title, hash) { global.window.location.hash = hash; }, replaceState(_state, _title, hash) { global.window.location.hash = hash; } },
    addEventListener() {}
  };
  global.document = {
    body,
    documentElement,
    addEventListener() {},
    getElementById(id) {
      return {
        "main-content": main,
        "theme-toggle": themeToggle,
        "drawer-backdrop": backdrop,
        "machine-drawer": drawer,
        "drawer-close-v2": drawerClose,
        "nico-modal-root": modal
      }[id] || null;
    },
    querySelector(selector) {
      return {
        ".sidebar": sidebar,
        ".environment-pill": environment,
        ".global-search input": globalSearch
      }[selector] || null;
    },
    querySelectorAll() { return []; }
  };

  const controller = initialize(data, runtime);
  return {
    sidebar,
    main,
    drawer,
    modal,
    controller,
    restore() {
      controller.stopRefresh();
      global.window = previousWindow;
      global.document = previousDocument;
    }
  };
}

function renderApplication(data, hash = "#overview", runtime = { dataMode: "live" }) {
  const mounted = mountApplication(data, hash, runtime);
  try {
    return { sidebar: mounted.sidebar.innerHTML, main: mounted.main.innerHTML };
  } finally {
    mounted.restore();
  }
}

function navigationBadge(sidebar, label) {
  const marker = `<span class="label">${label}</span><span class="nav-badge">`;
  const markerIndex = sidebar.indexOf(marker);
  assert.notEqual(markerIndex, -1, `navigation item ${label} was not rendered`);
  const valueStart = markerIndex + marker.length;
  return sidebar.slice(valueStart, sidebar.indexOf("</span>", valueStart));
}

test("background refresh preserves a canonical detail request preparing an edit dialog", async () => {
  const data = capacityWorkflowData();
  let resolveDetail;
  const mounted = mountApplication(data, "#tenants", {
    dataMode: "live",
    roles: ["PROVIDER_ADMIN"],
    nicoClient: {
      getInstanceType: () => new Promise((resolve) => { resolveDetail = resolve; })
    },
    reloadNICoResources: async () => capacityWorkflowData()
  });
  try {
    const preparing = mounted.controller.openWorkflowDialog("edit-instance-type", "type-a");
    await Promise.resolve();
    assert.equal(typeof resolveDetail, "function");
    await mounted.controller.refreshResources({ background: true });
    resolveDetail({ ...data.instanceTypes[0], name: "Canonical instance type" });
    await preparing;
    assert.match(mounted.modal.innerHTML, /Edit instance type/);
    assert.match(mounted.modal.innerHTML, /Canonical instance type/);
  } finally {
    mounted.restore();
  }
});

test("successful empty collections display an exact zero", () => {
  assert.deepEqual(collectionDisplayState([], "instances", 0, "site-a"), {
    state: "complete",
    label: "0"
  });
});

test("a first-page collection failure displays unavailable instead of zero", () => {
  const warnings = [{ resource: "racks", siteId: "site-a", status: 500 }];
  assert.deepEqual(collectionDisplayState(warnings, "racks", 0, "site-a"), {
    state: "unavailable",
    label: "—"
  });
});

test("a later-page collection failure displays the returned count as partial", () => {
  const warnings = [{ resource: "machines", status: 503, partialCount: 100, failedPage: 2 }];
  assert.deepEqual(collectionDisplayState(warnings, "machines", 100), {
    state: "partial",
    label: "100+"
  });
});

test("two rack and task failures per site remain globally and locally explicit", () => {
  const warnings = ["site-a", "site-b"].flatMap((siteId) => [
    { resource: "racks", siteId, status: 500 },
    { resource: "taskRuns", siteId, status: 500 }
  ]);

  assert.equal(warnings.length, 4);
  assert.equal(scopeLoadWarnings(warnings, "site-a").length, 2);
  assert.equal(scopeLoadWarnings(warnings, "site-b").length, 2);
  assert.equal(scopeLoadWarnings(warnings).length, 4);
});

test("overview render does not replace unavailable NICo collections with zero", () => {
  const loadWarnings = [
    { resource: "machines", status: 503, message: "Machine request failed" },
    { resource: "racks", siteId: "site-a", status: 500, message: "Rack request failed" },
    { resource: "taskRuns", siteId: "site-a", status: 500, message: "Task request failed" },
    { resource: "activity", status: 503, message: "Audit request failed" }
  ];
  const rendered = renderApplication(baseData({ loadWarnings }));

  assert.equal(navigationBadge(rendered.sidebar, "Kubernetes"), "0");
  assert.equal(navigationBadge(rendered.sidebar, "Infrastructure"), "—");
  assert.doesNotMatch(rendered.sidebar, /Racks & DPUs|data-view="racks"/);
  assert.doesNotMatch(rendered.sidebar, /data-view="operations"/);
  assert.doesNotMatch(rendered.main, /data-view="operations"/);
  assert.match(rendered.main, /Tenant count unavailable/);
  assert.match(rendered.main, /Activity sources partial or unavailable/);
  assert.match(rendered.main, /Machine health finding count unavailable/);
  assert.doesNotMatch(rendered.main, /Across 0 tenants/);
  assert.doesNotMatch(rendered.main, /0 live events/);
});

test("Kubernetes navigation renders unavailable when status collection failed", () => {
  const rendered = renderApplication(baseData({
    kubernetesStatus: {
      enabled: true,
      available: false,
      complete: false,
      podsAvailable: false,
      error: "status request failed"
    }
  }));

  assert.equal(navigationBadge(rendered.sidebar, "Kubernetes"), "—");
});

test("warning render separates failed requests from skipped dependent collections", () => {
  const rendered = renderApplication(baseData({
    loadWarnings: [
      { resource: "serviceAccount", status: 403, message: "Organization context failed" },
      { resource: "sites", dependency: "serviceAccount", message: "Not attempted" }
    ]
  }));

  assert.match(rendered.main, /1 failed request · 1 dependent collection not attempted/);
  assert.doesNotMatch(rendered.main, /2 unavailable requests/);
});

test("operator context derives provider and tenant perspectives only from authorized roles", () => {
  const data = capacityWorkflowData({
    currentTenant: { id: "tenant-own", org: "tenant-own-org", displayName: "Authorized Tenant" }
  });

  const provider = deriveOperatorContext(data, { roles: ["PROVIDER_ADMIN"] });
  assert.equal(provider.activePerspective, "provider");
  assert.equal(provider.providerAdmin, true);
  assert.equal(provider.tenantAdmin, false);
  assert.deepEqual(provider.availablePerspectives, ["provider"]);

  const tenant = deriveOperatorContext(data, { authorizationRoles: ["scope:TENANT_ADMIN"] });
  assert.equal(tenant.activePerspective, "tenant");
  assert.equal(tenant.providerAdmin, false);
  assert.equal(tenant.tenantAdmin, true);
  assert.equal(tenant.currentTenantId, "tenant-own");
  assert.deepEqual(tenant.availablePerspectives, ["tenant"]);

  const viewer = deriveOperatorContext(data, { roles: ["PROVIDER_VIEWER"] });
  assert.equal(viewer.activePerspective, "provider");
  assert.equal(viewer.providerAdmin, false);
  assert.equal(viewer.providerViewer, true);

  const unscoped = deriveOperatorContext({
    ...data,
    currentProvider: { id: "provider-a" }
  }, { dataMode: "live" });
  assert.equal(unscoped.activePerspective, "read-only");
  assert.equal(unscoped.providerAdmin, false);
  assert.equal(unscoped.tenantAdmin, false);
  assert.deepEqual(unscoped.availablePerspectives, []);
});

test("DANTE development auth exposes only its fixed provider-and-tenant admin contract", () => {
  const resources = { currentProvider: { id: "provider-a" }, currentTenant: { id: "tenant-a" } };
  assert.deepEqual(developmentAuthorizationRoles({ developmentAuthEnabled: false, organization: "test-org" }, resources), []);
  assert.deepEqual(developmentAuthorizationRoles({ developmentAuthEnabled: true, organization: "test-org" }, {}), []);
  assert.deepEqual(developmentAuthorizationRoles({ developmentAuthEnabled: true, organization: "test-org" }, {
    currentProvider: { id: "provider-a" }
  }), ["test-org:NICO_PROVIDER_ADMIN"]);
  const roles = developmentAuthorizationRoles({ developmentAuthEnabled: true, organization: "test-org" }, resources);
  assert.deepEqual(roles, ["test-org:NICO_PROVIDER_ADMIN", "test-org:NICO_TENANT_ADMIN"]);

  const context = deriveOperatorContext(capacityWorkflowData(), { authorizationRoles: roles });
  assert.equal(context.providerAdmin, true);
  assert.equal(context.tenantAdmin, true);
  assert.deepEqual(context.availablePerspectives, ["provider", "tenant"]);
});

test("live resource presence without authoritative roles remains read-only", () => {
  const mounted = mountApplication(capacityWorkflowData({
    currentProvider: { id: "provider-a" },
    currentTenant: { id: "tenant-own", org: "tenant-own-org", displayName: "Authorized Tenant" }
  }), "#tenants", { dataMode: "live", nicoClient: {} });

  try {
    assert.match(mounted.sidebar.innerHTML, /Read only/);
    assert.doesNotMatch(mounted.main.innerHTML, /data-workflow-action=/);
    mounted.controller.openDrawer("tenant", "account-own");
    assert.doesNotMatch(mounted.drawer.innerHTML, /data-workflow-action=/);
  } finally {
    mounted.restore();
  }
});

test("portable server identity requires successful canonical admin contexts", () => {
  const config = { serverAuthEnabled: true, organization: "portable-org" };
  assert.deepEqual(developmentAuthorizationRoles(config, {}), []);
  assert.deepEqual(developmentAuthorizationRoles(config, { currentTenant: { id: "tenant" } }), ["portable-org:NICO_TENANT_ADMIN"]);
  assert.deepEqual(developmentAuthorizationRoles(config, { currentProvider: { id: "provider" }, currentTenant: { id: "tenant" } }),
    ["portable-org:NICO_PROVIDER_ADMIN", "portable-org:NICO_TENANT_ADMIN"]);
});

test("targeted instance creation resolves the selected site override before the account default", () => {
  const account = {
    targetedInstanceCreation: {
      accountDefault: true,
      siteOverrides: [
        { enabled: false, siteIds: ["site-a", "site-a-secondary"] },
        { enabled: true, siteIds: ["site-b"] }
      ]
    }
  };

  assert.equal(effectiveTargetedInstanceCreation(account, "site-a"), false);
  assert.equal(effectiveTargetedInstanceCreation(account, "site-b"), true);
  assert.equal(effectiveTargetedInstanceCreation(account, "site-without-override"), true);
  assert.equal(effectiveTargetedInstanceCreation({ targetedInstanceCreation: { accountDefault: null, siteOverrides: [] } }, "site-a"), null);
  assert.equal(effectiveTargetedInstanceCreation(null, "site-a"), null);
});

test("provider admin renders tenant-account, allocation, instance-type, and association CRUD but not tenant instance mutations", async () => {
  const machineAssociations = capacityWorkflowData().instanceTypes[0].machineAssociations;
  const mounted = mountApplication(capacityWorkflowData(), "#tenants", {
    dataMode: "live",
    roles: ["PROVIDER_ADMIN"],
    nicoClient: {
      getInstanceTypeMachineAssociations: async () => machineAssociations
    }
  });

  try {
    assert.match(mounted.sidebar.innerHTML, /Provider admin/);
    assert.match(mounted.main.innerHTML, /data-workflow-action="create-tenant-account"/);
    assert.match(mounted.main.innerHTML, /data-workflow-action="create-allocation"/);
    assert.match(mounted.main.innerHTML, /data-workflow-action="create-instance-type"/);
    assert.doesNotMatch(mounted.main.innerHTML, /data-workflow-action="(?:create-instance|batch-create-instances)"/);

    mounted.controller.openDrawer("tenant", "account-own");
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="edit-tenant-account"/);
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="create-allocation"/);
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="delete-tenant-account"/);
    assert.doesNotMatch(mounted.drawer.innerHTML, /data-workflow-action="accept-tenant-account"/);

    mounted.controller.openDrawer("allocation", "allocation-own");
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="edit-allocation"/);
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="edit-allocation-constraint"/);
    assert.match(mounted.drawer.innerHTML, /data-secondary-id="constraint-own"/);
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="delete-allocation"/);

    await mounted.controller.openDrawer("instanceType", "type-a");
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="edit-instance-type"/);
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="associate-machines"/);
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="delete-instance-type"/);
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="delete-machine-association"/);
    assert.match(mounted.drawer.innerHTML, /data-workflow-action="delete-machine-association"[^>]*data-secondary-id="machine-own"/);

    mounted.controller.openDrawer("instance", "instance-own-a");
    assert.doesNotMatch(mounted.drawer.innerHTML, /data-workflow-action="(?:edit-instance|reboot-instance|delete-instance)"/);
  } finally {
    mounted.restore();
  }
});

test("tenant admin renders only own invitation and instance CRUD actions", () => {
  const data = capacityWorkflowData({
    currentTenant: { id: "tenant-own", org: "tenant-own-org", displayName: "Authorized Tenant", targetedInstanceCreation: false },
    tenantStats: { tenantAccount: { total: 1 }, instance: { total: 2 } }
  });
  data.tenantAccounts[0].status = "Invited";
  const tenantRuntime = { dataMode: "live", roles: ["TENANT_ADMIN"], nicoClient: {} };
  const tenants = mountApplication(data, "#tenants", tenantRuntime);

  try {
    assert.match(tenants.sidebar.innerHTML, /Tenant admin/);
    assert.doesNotMatch(tenants.main.innerHTML, /data-workflow-action="(?:create-tenant-account|create-allocation|create-instance-type)"/);
    tenants.controller.openDrawer("tenant", "account-own");
    assert.match(tenants.drawer.innerHTML, /data-workflow-action="accept-tenant-account"/);
    assert.doesNotMatch(tenants.drawer.innerHTML, /data-workflow-action="(?:edit-tenant-account|create-allocation|delete-tenant-account)"/);
  } finally {
    tenants.restore();
  }

  const instances = mountApplication(data, "#instances", tenantRuntime);
  try {
    assert.match(instances.main.innerHTML, /data-workflow-action="create-instance"/);
    assert.match(instances.main.innerHTML, /data-workflow-action="batch-create-instances"/);
    instances.controller.openDrawer("instance", "instance-own-a");
    assert.match(instances.drawer.innerHTML, /data-workflow-action="edit-instance"/);
    assert.match(instances.drawer.innerHTML, /data-workflow-action="reboot-instance"/);
    assert.match(instances.drawer.innerHTML, /data-workflow-action="delete-instance"/);
  } finally {
    instances.restore();
  }
});

test("tenant rendering and detail lookup do not expose cross-tenant identifiers or actions", () => {
  const data = capacityWorkflowData({
    currentTenant: { id: "tenant-own", org: "tenant-own-org", displayName: "Authorized Tenant", targetedInstanceCreation: false },
    tenantStats: { tenantAccount: { total: 1 }, instance: { total: 2 } }
  });
  const runtime = { dataMode: "live", roles: ["TENANT_ADMIN"], nicoClient: {} };

  for (const hash of ["#tenants", "#instances", "#machines", "#network"]) {
    const rendered = renderApplication(data, hash, runtime);
    assert.doesNotMatch(rendered.main, /foreign-secret/i, `${hash} leaked a foreign identifier`);
    assert.doesNotMatch(rendered.main, /Foreign Secret/, `${hash} leaked a foreign display value`);
    assert.doesNotMatch(rendered.main, /198\.51\.100\.99/, `${hash} leaked a foreign address`);
  }

  const mounted = mountApplication(data, "#instances", runtime);
  try {
    mounted.controller.openDrawer("tenant", "account-foreign-secret");
    assert.equal(mounted.drawer.innerHTML, "");
    mounted.controller.openDrawer("allocation", "allocation-foreign-secret");
    assert.equal(mounted.drawer.innerHTML, "");
    mounted.controller.openDrawer("instance", "instance-foreign-secret");
    assert.equal(mounted.drawer.innerHTML, "");
    mounted.controller.openDrawer("machine", "machine-foreign-secret", { updateRoute: false });
    assert.equal(mounted.drawer.innerHTML, "");
    mounted.controller.openDrawer("instanceType", "type-a");
    assert.doesNotMatch(mounted.drawer.innerHTML, /foreign-secret/i);
  } finally {
    mounted.restore();
  }
});

test("instance inventory remains available when TenantStats totals are unavailable", () => {
  assert.deepEqual(reconciledTotal(0, null), { state: "unavailable", returned: 0, apiTotal: null });
  assert.deepEqual(reconciledTotal(0, undefined), { state: "unavailable", returned: 0, apiTotal: null });

  const data = capacityWorkflowData({
    currentTenant: { id: "tenant-own", org: "tenant-own-org", displayName: "Authorized Tenant", targetedInstanceCreation: false },
    tenantStats: { tenantAccount: { total: 1 }, instance: { total: null } }
  });
  const rendered = renderApplication(data, "#instances", {
    dataMode: "live",
    roles: ["TENANT_ADMIN"],
    nicoClient: {}
  }).main;

  assert.match(rendered, /data-testid="instance-total" data-total="2"/);
  assert.match(rendered, /Authorized Instance A/);
  assert.match(rendered, /Authorized Instance B/);
});

test("authorized allocation and instance totals reconcile across list, summary, and detail views", () => {
  const data = capacityWorkflowData({
    currentTenant: { id: "tenant-own", org: "tenant-own-org", displayName: "Authorized Tenant", targetedInstanceCreation: false },
    tenantStats: { tenantAccount: { total: 1 }, instance: { total: 2 } }
  });
  const runtime = { dataMode: "live", roles: ["TENANT_ADMIN"], nicoClient: {} };

  const tenants = mountApplication(data, "#tenants", runtime);
  try {
    assert.match(tenants.main.innerHTML, /data-testid="tenant-account-total" data-total="1"/);
    assert.match(tenants.main.innerHTML, /data-testid="allocation-total" data-total="1"/);
    assert.match(tenants.main.innerHTML, /<span>Instance total<\/span><strong>2<\/strong>/);
    tenants.controller.openDrawer("tenant", "account-own");
    assert.match(tenants.drawer.innerHTML, /<dt>Allocations<\/dt><dd[^>]*>1<\/dd>/);
    assert.match(tenants.drawer.innerHTML, /<dt>Instances<\/dt><dd[^>]*>2<\/dd>/);

    tenants.controller.openDrawer("allocation", "allocation-own");
    assert.match(tenants.drawer.innerHTML, /<dt>Matching type instances<\/dt><dd[^>]*>2<\/dd>/);
    assert.match(tenants.drawer.innerHTML, /Matching type instance: Authorized Instance A/);
    assert.match(tenants.drawer.innerHTML, /Matching type instance: Authorized Instance B/);
  } finally {
    tenants.restore();
  }

  const instances = mountApplication(data, "#instances", runtime);
  try {
    assert.match(instances.main.innerHTML, /data-testid="instance-total" data-total="2"/);
    instances.controller.openDrawer("instance", "instance-own-a");
    assert.match(instances.drawer.innerHTML, /Matching allocation constraint: Authorized Allocation/);
    assert.match(instances.drawer.innerHTML, /<dt>Instance ID<\/dt><dd[^>]*>instance-own-a<\/dd>/);
  } finally {
    instances.restore();
  }
});

test("task progress counts every canonical terminal outcome", () => {
  assert.deepEqual(taskProgress({
    targetCount: 10,
    completedCount: 6,
    failedCount: 1,
    terminatedCount: 1,
    skippedCount: 2
  }), {
    targetCount: 10,
    processedCount: 10,
    completedCount: 6,
    failedCount: 1,
    terminatedCount: 1,
    skippedCount: 2,
    percent: 100
  });
  assert.equal(taskProgress({ targetCount: 10, completedCount: 6, failedCount: 1 }), null);
});

test("overview preserves paused task status and reports all outcome categories", () => {
  const rendered = renderApplication(baseData({
    taskRuns: [{
      id: "run-paused",
      siteId: "site-a",
      operationCode: "firmware_update",
      status: "Paused",
      targetCount: 4,
      completedCount: 1,
      failedCount: 1,
      terminatedCount: 1,
      skippedCount: 1,
      startedAt: "2026-08-20T11:30:00Z"
    }]
  }));

  assert.match(rendered.main, /<span class="badge warning">Paused<\/span>/);
  assert.match(rendered.main, /0 active · 1 paused · 0 failed · 0 unknown/);
  assert.match(rendered.main, /4 of 4 targets processed · 1 completed · 1 failed · 1 terminated · 1 skipped/);
});

test("site, machine, and allocation rendering uses canonical NICo meanings", () => {
  const machine = {
    id: "machine-a",
    controllerMachineId: "controller-a",
    controllerMachineType: "x86_64",
    hwSkuDeviceType: "gpu",
    siteId: "site-a",
    instanceTypeId: "type-a",
    instanceId: null,
    tenantId: null,
    allocationStatus: "Unallocated",
    isUsableByTenant: true,
    status: "Ready",
    health: { status: "Healthy", source: "aggregate-host-health", observedAt: null, successes: [], alerts: [], alertCount: 0, summary: "" },
    placementInRack: { rackId: "rack-a", rackName: "Rack A", rackUnit: "U1 · Tray 0" },
    metadata: { serialNumber: "serial-a", bmcIp: "192.0.2.1", powerState: "On" },
    associatedDpuMachineIds: [],
    lastSeenAt: null,
    updatedAt: null
  };
  const instanceType = {
    id: "type-a",
    siteId: "site-a",
    name: "GPU type",
    status: "Ready",
    allocationStats: { source: "api", assigned: 30, total: 10, used: 3, unused: 7, unusedUsable: 6, maxAllocatable: 20 }
  };
  const data = baseData({ machines: [machine], instanceTypes: [instanceType] });

  const sites = renderApplication(data, "#sites").main;
  assert.match(sites, /Native networking/);
  assert.match(sites, /Network security groups/);
  assert.match(sites, /NVLink partitions/);
  assert.match(sites, /Image-based operating systems/);
  assert.doesNotMatch(sites, /InfiniBand/);

  const machines = renderApplication(data, "#machines").main;
  assert.match(machines, /gpu · x86_64/);
  assert.match(machines, /GPU type · Healthy/);

  const providerCapacity = renderApplication(data, "#tenants").main;
  assert.match(providerCapacity, /Provider-authorized machine inventory/);
  assert.match(providerCapacity, /Allocated to tenants 0 \/ assigned to type 1/);
  assert.doesNotMatch(providerCapacity, /maximum allocatable to one tenant: 20/);

  const tenantCapacity = renderApplication({ ...data, currentTenant: { id: "tenant-a", org: "tenant-a" } }, "#tenants", {
    dataMode: "live",
    authorizationRoles: ["TENANT_ADMIN"],
    operatorPerspective: "tenant"
  }).main;
  assert.match(tenantCapacity, /Allocated to tenants 10 \/ assigned to type 30/);
  assert.match(tenantCapacity, /maximum allocatable to one tenant: 20/);
});

test("instance inventory displays Provisioning and returned extension states", () => {
  const rendered = renderApplication(baseData({
    instances: [
      { id: "instance-a", name: "Instance A", siteId: "site-a", status: "Provisioning", interfaces: [] },
      { id: "instance-b", name: "Instance B", siteId: "site-a", status: "Decommissioning", interfaces: [] }
    ]
  }), "#instances").main;

  assert.match(rendered, /data-resource-id="instance-a"[^]*?<span class="badge warning">Provisioning<\/span>/);
  assert.match(rendered, /data-resource-id="instance-b"[^]*?<span class="badge ">Decommissioning<\/span>/);
});

test("legacy rack detail links retain the inventory site when the URL omits scope", () => {
  const data = baseData();
  data.sites.push({ ...data.sites[0], id: "site-b", name: "Site B" });
  data.racks = [{ id: "rack/b", siteId: "site-b", name: "Rack B" }];
  const mounted = mountApplication(data, "#racks/rack%2Fb", { dataMode: "live", roles: ["PROVIDER_ADMIN"] });
  try {
    assert.equal(global.window.location.hash, "#provider/hardware/racks/rack%2Fb?site=site-b");
    assert.match(mounted.sidebar.innerHTML, /<option value="site-b" selected>/);
    assert.match(mounted.main.innerHTML, /id="hardware-content"/);
  } finally {
    mounted.restore();
  }
});

test("configuration explicitly reports that credential inventory is unsupported", () => {
  const rendered = renderApplication(baseData(), "#configuration").main;

  assert.match(rendered, /Credential inventory is not exposed by this API/);
  assert.match(rendered, /does not provide a credential-list endpoint/);
  assert.doesNotMatch(rendered, /aria-label="Credentials"/);
  assert.doesNotMatch(rendered, /Rotate credential/);
});

test("resource detail errors retain safe structured fields", () => {
  const error = new Error("fallback");
  error.status = 500;
  error.body = { message: "task flow failed" };
  assert.deepEqual(structuredDetailError(error), { status: 500, message: "task flow failed" });
});
