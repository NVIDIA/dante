// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { test: base, expect } = require("@playwright/test");

const API_PREFIX = "/proxy/nico-rest/v2/org/test-org/nico/";
const FIXED_TIME = "2026-08-28T17:00:00Z";
const REBOOT_ACCEPTED_TIME = "2026-08-28T17:00:01Z";
const REBOOTING_TIME = "2026-08-28T17:00:02Z";
const REBOOT_TERMINAL_TIME = "2026-08-28T17:00:03Z";

function clone(value) {
  return value === undefined ? undefined : JSON.parse(JSON.stringify(value));
}

function interfaceResponse(networkInterface = {}, instanceId = "instance-e2e", index = 0) {
  const response = clone(networkInterface);
  const requestedIpAddress = response.ipAddress;
  delete response.ipAddress;
  return {
    id: response.id || `interface-${instanceId}-${index + 1}`,
    instanceId: response.instanceId || instanceId,
    ...response,
    ...(requestedIpAddress ? { requestedIpAddress } : {}),
    macAddress: response.macAddress || `02:00:00:00:00:${String(index + 1).padStart(2, "0")}`,
    ipAddresses: Array.isArray(response.ipAddresses) ? response.ipAddresses : [`198.51.100.${index + 10}`],
    status: response.status || "Ready",
    created: response.created || FIXED_TIME,
    updated: response.updated || FIXED_TIME
  };
}

function infinibandResponse(networkInterface = {}, instanceId = "instance-e2e", index = 0) {
  return {
    id: `infiniband-${instanceId}-${index + 1}`,
    instanceId,
    ...clone(networkInterface),
    guid: `946dae03003394${String(index).padStart(2, "0")}`,
    status: "Ready",
    created: FIXED_TIME,
    updated: FIXED_TIME
  };
}

function nvLinkResponse(networkInterface = {}, instanceId = "instance-e2e", index = 0) {
  return {
    id: `nvlink-${instanceId}-${index + 1}`,
    instanceId,
    ...clone(networkInterface),
    nvLinkDomainId: `nvlink-domain-response-${index + 1}`,
    gpuGuid: `gpu-guid-response-${index + 1}`,
    status: "Ready",
    created: FIXED_TIME,
    updated: FIXED_TIME
  };
}

function dpuServiceResponse(deployment = {}, instanceId = "instance-e2e", index = 0) {
  const request = clone(deployment);
  const dpuExtensionServiceId = request.dpuExtensionServiceId;
  delete request.dpuExtensionServiceId;
  return {
    id: `dpu-deployment-${instanceId}-${index + 1}`,
    dpuExtensionService: {
      id: dpuExtensionServiceId,
      name: `Response-only DPU service ${index + 1}`,
      serviceType: "KubernetesPod",
      latestVersion: "response-only-latest",
      status: "Ready"
    },
    ...request,
    status: "Running",
    created: FIXED_TIME,
    updated: FIXED_TIME
  };
}

function enrichedMachineCapabilities(capabilities = []) {
  return clone(capabilities).map((capability) => capability.type === "CPU" ? {
    ...capability,
    cores: 18,
    threads: 36,
    hardwareRevision: "e2e-response-revision",
    responseOnlyInventoryId: "must-not-round-trip"
  } : capability);
}

function createInitialState() {
  return {
    serviceAccount: {
      id: "service-account-provider",
      organization: "test-org",
      roles: ["PROVIDER_ADMIN"]
    },
    provider: {
      id: "provider-a",
      org: "test-org",
      orgDisplayName: "E2E Infrastructure Provider"
    },
    currentTenant: {
      id: "tenant-a",
      org: "tenant-a",
      orgDisplayName: "Tenant Alpha",
      status: "Ready",
      capabilities: { targetedInstanceCreation: true }
    },
    tenantStats: {
      instance: { pending: 0, provisioning: 0, ready: 1, error: 0, terminating: 0, total: 1 },
      tenantAccount: { invited: 0, pending: 0, ready: 1, error: 0, total: 1 },
      vpc: { pending: 0, provisioning: 0, ready: 2, error: 0, deleting: 0, total: 2 },
      subnet: { pending: 0, provisioning: 0, ready: 1, error: 0, deleting: 0, total: 1 }
    },
    sites: [
      {
        id: "site-a",
        name: "E2E Site Alpha",
        displayName: "E2E Site Alpha",
        status: "Registered",
        isOnline: true,
        capabilities: {
          nativeNetworking: true,
          networkSecurityGroup: true,
          nvLinkPartition: true,
          flow: true,
          imageBasedOperatingSystem: true,
          targetedInstanceCreation: true,
          dpsPowerManagement: true
        },
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "site-disabled",
        name: "E2E Site Restricted",
        displayName: "E2E Site Restricted",
        status: "Registered",
        isOnline: true,
        capabilities: {
          nativeNetworking: false,
          networkSecurityGroup: false,
          nvLinkPartition: false,
          flow: false,
          imageBasedOperatingSystem: true,
          targetedInstanceCreation: false
        },
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    tenantAccounts: [
      {
        id: "account-a",
        infrastructureProviderId: "provider-a",
        infrastructureProviderOrg: "test-org",
        tenantId: "tenant-a",
        tenantOrg: "tenant-a",
        tenant: { id: "tenant-a", org: "tenant-a", orgDisplayName: "Tenant Alpha" },
        status: "Ready",
        siteCapabilities: [
          { siteIds: [], targetedInstanceCreation: false },
          { siteIds: ["site-a"], targetedInstanceCreation: true },
          { siteIds: ["site-disabled"], targetedInstanceCreation: false }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "account-secret",
        infrastructureProviderId: "provider-a",
        infrastructureProviderOrg: "test-org",
        tenantId: "tenant-secret",
        tenantOrg: "tenant-secret",
        tenant: { id: "tenant-secret", org: "tenant-secret", orgDisplayName: "Secret Tenant" },
        status: "Ready",
        siteCapabilities: [
          { siteIds: [], targetedInstanceCreation: false },
          { siteIds: ["site-a"], targetedInstanceCreation: true }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    allocations: [
      {
        id: "allocation-a",
        name: "Alpha GPU reservation",
        description: "Initial deterministic reservation",
        tenantId: "tenant-a",
        siteId: "site-a",
        status: "Registered",
        allocationConstraints: [
          {
            id: "constraint-a",
            allocationId: "allocation-a",
            resourceType: "InstanceType",
            resourceTypeId: "instance-type-a",
            constraintType: "Reserved",
            constraintValue: 2,
            created: FIXED_TIME,
            updated: FIXED_TIME
          }
        ],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "allocation-secret",
        name: "Secret reservation",
        tenantId: "tenant-secret",
        siteId: "site-a",
        status: "Registered",
        allocationConstraints: [],
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    ipBlocks: [
      {
        id: "ip-block-site-a",
        name: "Site Alpha public pool",
        description: "Provider-owned allocation source",
        siteId: "site-a",
        infrastructureProviderId: "provider-a",
        tenantId: null,
        routingType: "Public",
        prefix: "198.51.100.0",
        prefixLength: 24,
        protocolVersion: "IPv4",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "ip-block-site-disabled",
        name: "Restricted site private pool",
        siteId: "site-disabled",
        infrastructureProviderId: "provider-a",
        tenantId: null,
        routingType: "DatacenterOnly",
        prefix: "203.0.113.0",
        prefixLength: 24,
        protocolVersion: "IPv4",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "ip-block-derived-tenant-a",
        name: "Derived tenant allocation",
        siteId: "site-a",
        infrastructureProviderId: "provider-a",
        tenantId: "tenant-a",
        routingType: "Public",
        prefix: "198.51.100.0",
        prefixLength: 28,
        protocolVersion: "IPv4",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "ip-block-pending-site-a",
        name: "Pending provider pool",
        siteId: "site-a",
        infrastructureProviderId: "provider-a",
        tenantId: null,
        routingType: "Public",
        prefix: "192.0.2.0",
        prefixLength: 24,
        protocolVersion: "IPv4",
        status: "Pending",
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "ip-block-unknown-scope",
        name: "Unknown ownership pool",
        siteId: "site-a",
        infrastructureProviderId: "provider-a",
        routingType: "Public",
        prefix: "192.0.3.0",
        prefixLength: 24,
        protocolVersion: "IPv4",
        status: "Ready",
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    instanceTypes: [
      {
        id: "instance-type-a",
        name: "e2e.gpu.small",
        description: "Deterministic GPU shape",
        siteId: "site-a",
        status: "Ready",
        allocationStats: {
          assigned: 2,
          total: 2,
          used: 1,
          unused: 1,
          unusedUsable: 1,
          maxAllocatable: 1
        },
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    machineAssociations: [
      {
        instanceTypeId: "instance-type-a",
        machineId: "machine-a",
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    instances: [
      {
        id: "instance-a",
        name: "alpha-worker-01",
        description: "Existing tenant workload",
        tenantId: "tenant-a",
        siteId: "site-a",
        machineId: "machine-a",
        instanceTypeId: "instance-type-a",
        vpcId: "vpc-a",
        operatingSystemId: "os-a",
        status: "Ready",
        labels: { environment: "e2e" },
        interfaces: [{ subnetId: "subnet-a", ipAddresses: ["10.10.0.10"] }],
        created: FIXED_TIME,
        updated: FIXED_TIME
      },
      {
        id: "instance-secret",
        name: "secret-worker-01",
        tenantId: "tenant-secret",
        siteId: "site-a",
        machineId: "machine-secret",
        instanceTypeId: "instance-type-a",
        vpcId: "vpc-secret",
        operatingSystemId: "os-a",
        status: "Ready",
        interfaces: [{ subnetId: "subnet-secret", ipAddresses: ["10.99.0.10"] }],
        created: FIXED_TIME,
        updated: FIXED_TIME
      }
    ],
    vpcs: [
      {
        id: "vpc-a",
        name: "Tenant Alpha VPC",
        tenantId: "tenant-a",
        siteId: "site-a",
        status: "Ready",
        routingProfile: "Private"
      },
      {
        id: "vpc-secondary",
        name: "Tenant Alpha secondary VPC",
        tenantId: "tenant-a",
        siteId: "site-a",
        status: "Ready",
        routingProfile: "Private"
      },
      {
        id: "vpc-secret",
        name: "Secret VPC",
        tenantId: "tenant-secret",
        siteId: "site-a",
        status: "Ready",
        routingProfile: "Private"
      }
    ],
    subnets: [
      {
        id: "subnet-a",
        name: "Tenant Alpha subnet",
        siteId: "site-a",
        vpcId: "vpc-a",
        ipv4Prefix: "10.10.0.0/24",
        status: "Ready"
      },
      {
        id: "subnet-secret",
        name: "Secret subnet",
        siteId: "site-a",
        vpcId: "vpc-secret",
        ipv4Prefix: "10.99.0.0/24",
        status: "Ready"
      }
    ],
    operatingSystems: [
      {
        id: "os-a",
        name: "Ubuntu 24.04 E2E",
        type: "Image",
        allowOverride: true,
        isActive: true,
        status: "Ready",
        siteAssociations: [{ siteId: "site-a" }]
      }
    ],
    machines: [
      {
        id: "machine-a",
        controllerMachineId: "machine-a",
        siteId: "site-a",
        rackId: "rack-a",
        instanceTypeId: "instance-type-a",
        instanceId: "instance-a",
        tenantId: "tenant-a",
        isAssigned: true,
        isUsableByTenant: true,
        status: "Ready",
        serialNumber: "E2E-MACHINE-A",
        bmcIp: "192.0.2.10",
        health: { status: "Healthy", observedAt: FIXED_TIME }
      },
      {
        id: "machine-free",
        controllerMachineId: "machine-free",
        siteId: "site-a",
        rackId: "rack-a",
        isAssigned: false,
        isUsableByTenant: true,
        status: "Ready",
        serialNumber: "E2E-MACHINE-FREE",
        bmcIp: "192.0.2.11",
        machineCapabilities: [{ type: "CPU", name: "E2E CPU", frequency: "3.0GHz", count: 2 }],
        health: { status: "Healthy", observedAt: FIXED_TIME }
      },
      {
        id: "machine-reset",
        controllerMachineId: "machine-reset",
        siteId: "site-a",
        rackId: "rack-a",
        isAssigned: false,
        isUsableByTenant: true,
        status: "Reset",
        serialNumber: "E2E-MACHINE-RESET",
        bmcIp: "192.0.2.14",
        machineCapabilities: [{ type: "CPU", name: "E2E CPU", frequency: "3.0GHz", count: 2 }],
        health: { status: "Healthy", observedAt: FIXED_TIME }
      },
      {
        id: "machine-unhealthy",
        controllerMachineId: "machine-unhealthy",
        siteId: "site-a",
        rackId: "rack-a",
        isAssigned: false,
        isUsableByTenant: false,
        status: "Maintenance",
        serialNumber: "E2E-MACHINE-UNHEALTHY",
        bmcIp: "192.0.2.13",
        health: {
          status: "Degraded",
          summary: "Provider-authorized maintenance exception",
          alertCount: 1,
          observedAt: FIXED_TIME
        }
      },
      {
        id: "machine-restricted-free",
        controllerMachineId: "machine-restricted-free",
        siteId: "site-disabled",
        rackId: "rack-disabled",
        isAssigned: false,
        isUsableByTenant: true,
        status: "Ready",
        serialNumber: "E2E-MACHINE-RESTRICTED",
        bmcIp: "192.0.2.12",
        health: { status: "Healthy", observedAt: FIXED_TIME }
      },
      {
        id: "machine-secret",
        controllerMachineId: "machine-secret",
        siteId: "site-a",
        rackId: "rack-a",
        instanceTypeId: "instance-type-a",
        instanceId: "instance-secret",
        tenantId: "tenant-secret",
        isAssigned: true,
        isUsableByTenant: true,
        status: "Ready",
        serialNumber: "E2E-MACHINE-SECRET",
        bmcIp: "192.0.2.99",
        health: { status: "Healthy", observedAt: FIXED_TIME }
      }
    ],
    racks: [
      {
        id: "rack-a",
        siteId: "site-a",
        name: "E2E-RACK-A",
        status: "Ready",
        components: [
          { id: "component-a", externalId: "machine-a", slotId: 1 },
          { id: "component-free", externalId: "machine-free", slotId: 2 },
          { id: "component-reset", externalId: "machine-reset", slotId: 4 },
          { id: "component-unhealthy", externalId: "machine-unhealthy", slotId: 3 }
        ]
      }
    ],
    statusHistory: {
      "instance-a": [
        { status: "Pending", message: "Request accepted", created: "2026-08-28T16:58:00Z", updated: "2026-08-28T16:58:00Z" },
        { status: "Ready", message: "Provisioning complete", created: "2026-08-28T16:59:00Z", updated: "2026-08-28T16:59:00Z" }
      ]
    },
    statusSequences: {},
    taskRuns: [],
    sshKeyGroups: [
      {
        id: "ssh-key-group-a",
        name: "Tenant Alpha operators",
        tenantId: "tenant-a",
        status: "Ready",
        sshKeys: [{ id: "ssh-key-a" }],
        siteAssociations: [{ siteId: "site-a" }]
      }
    ],
    activity: []
  };
}

class NicoMockApi {
  constructor(page) {
    this.page = page;
    this.role = "provider";
    this.state = createInitialState();
    this.requests = [];
    this.denials = new Set();
    this.rebootTerminalStatus = "Ready";
    this.instanceTypeUpdateTransitions = ["Registering", "Ready"];
    this.instanceDetailResponses = [];
    this.statusHistoryFailures = new Map();
    this.statusHistoryFailureStatuses = new Map();
    this.authorizationRoles = null;
    this.developmentAuthEnabled = true;
    this.nextId = 1;
    this.resourceTransitions = new Map();
    this.pendingDeletions = new Map();
    this.deletionErrors = new Set();
    this.pendingAssociationDeletions = new Set();
  }

  transitionKey(kind, id) {
    return `${kind}\u0000${id}`;
  }

  advanceTransition(kind, item) {
    const key = this.transitionKey(kind, item.id);
    const states = this.resourceTransitions.get(key);
    if (!states?.length) return clone(item);
    const response = clone(item);
    item.status = states.shift();
    item.updated = FIXED_TIME;
    if (!states.length) this.resourceTransitions.delete(key);
    return response;
  }

  deletingResource(kind, id, collection) {
    const key = this.transitionKey(kind, id);
    if (!this.pendingDeletions.has(key)) return null;
    const item = collection.find((candidate) => candidate.id === id);
    if (!item) {
      this.pendingDeletions.delete(key);
      return this.notFound();
    }
    const response = clone(item);
    if (this.deletionErrors.has(key)) {
      item.status = "Error";
      item.updated = FIXED_TIME;
      this.deletionErrors.delete(key);
      this.pendingDeletions.delete(key);
      return { body: response };
    }
    collection.splice(collection.indexOf(item), 1);
    this.pendingDeletions.delete(key);
    return { body: response };
  }

  async install() {
    await this.page.route("**/config.js", async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "text/javascript; charset=utf-8",
        body: `window.NICO_UI_CONFIG = Object.freeze(${JSON.stringify({
          dataMode: "live",
          organization: "test-org",
          nicoApiBasePath: "/proxy/nico-rest/",
          kubernetesApiBasePath: "/proxy/nico-k8s/",
          kubernetesStatusEnabled: false,
          developmentAuthEnabled: this.developmentAuthEnabled,
          bearerTokenStorageKey: "nico.jwt",
          ...(Array.isArray(this.authorizationRoles) ? { authorizationRoles: this.authorizationRoles } : {}),
          instancePollIntervalMs: 50,
          instancePollMaxAttempts: 20
        })});`
      });
    });
    await this.page.route("**/proxy/nico-rest/**", (route) => this.handle(route));
  }

  setRole(role) {
    if (!["provider", "tenant"].includes(role)) throw new Error(`unsupported E2E role ${role}`);
    this.role = role;
    this.state.serviceAccount = {
      id: `service-account-${role}`,
      organization: "test-org",
      roles: role === "provider" ? ["PROVIDER_ADMIN"] : ["TENANT_ADMIN"]
    };
  }

  effectiveRoles() {
    return new Set([
      ...(this.state.serviceAccount?.roles || []),
      ...(this.authorizationRoles || [])
    ]);
  }

  isProviderAdmin() {
    return this.effectiveRoles().has("PROVIDER_ADMIN");
  }

  isProviderReader() {
    const roles = this.effectiveRoles();
    return roles.has("PROVIDER_ADMIN") || roles.has("PROVIDER_VIEWER");
  }

  isTenantAdmin() {
    return this.effectiveRoles().has("TENANT_ADMIN");
  }

  matchingRequests(method, path) {
    return this.requests.filter((request) => request.method === method && request.path === path);
  }

  lastRequest(method, path) {
    return this.matchingRequests(method, path).at(-1);
  }

  async handle(route) {
    const request = route.request();
    const url = new URL(request.url());
    const prefixIndex = url.pathname.indexOf(API_PREFIX);
    if (prefixIndex < 0) return route.fallback();

    const path = decodeURIComponent(url.pathname.slice(prefixIndex + API_PREFIX.length)).replace(/\/+$/, "");
    const method = request.method();
    let body;
    if (request.postData()) {
      try { body = request.postDataJSON(); } catch { body = request.postData(); }
    }
    this.requests.push({ method, path, query: Object.fromEntries(url.searchParams), body: clone(body) });

    try {
      if (this.denials.has(`${method} ${path}`)) {
        const denied = this.forbidden();
        return this.fulfill(route, denied.status, denied.body);
      }
      const response = this.dispatch(method, path, body);
      return this.fulfill(route, response.status || 200, response.body, response.headers);
    } catch (error) {
      return this.fulfill(route, 500, { message: error.message });
    }
  }

  dispatch(method, path, body) {
    if (method === "GET" && path === "service-account/current") {
      return { body: this.state.serviceAccount };
    }
    if (method === "GET" && ["provider/current", "infrastructure-provider/current"].includes(path)) {
      return this.isProviderReader()
        ? { body: this.state.provider } : this.forbidden();
    }
    if (method === "GET" && path === "tenant/current") {
      return this.isTenantAdmin()
        ? { body: this.state.currentTenant } : this.forbidden();
    }
    if (method === "GET" && path === "tenant/current/stats") {
      return this.isTenantAdmin()
        ? { body: this.reconcileTenantStats() } : this.forbidden();
    }

    if (path === "tenant/account") return this.tenantAccountCollection(method, body);
    if (path.startsWith("tenant/account/")) return this.tenantAccountResource(method, path.slice("tenant/account/".length), body);
    if (path === "allocation") return this.allocationCollection(method, body);
    if (path.startsWith("allocation/")) return this.allocationResource(method, path.slice("allocation/".length), body);
    if (path === "instance/type") return this.instanceTypeCollection(method, body);
    if (path.startsWith("instance/type/")) return this.instanceTypeResource(method, path.slice("instance/type/".length), body);
    if (path === "instance/batch") return this.batchInstanceCollection(method, body);
    if (path === "instance") return this.instanceCollection(method, body);
    if (path.startsWith("instance/")) return this.instanceResource(method, path.slice("instance/".length), body);
    if (path.startsWith("machine/")) return this.machineResource(method, path.slice("machine/".length));

    const collections = {
      site: "sites",
      ipblock: "ipBlocks",
      vpc: "vpcs",
      subnet: "subnets",
      "operating-system": "operatingSystems",
      machine: "machines",
      rack: "racks",
      "task/run": "taskRuns",
      sshkeygroup: "sshKeyGroups",
      audit: "activity"
    };
    if (method === "GET" && collections[path]) {
      return { body: this.visibleCollection(collections[path]) };
    }
    return { status: 404, body: { message: "Resource not found" } };
  }

  machineResource(method, id) {
    if (method !== "GET") return this.methodNotAllowed();
    const machine = this.state.machines.find((candidate) => candidate.id === id);
    if (!machine) return this.notFound();
    if (this.isProviderReader()) return { body: machine };
    const visible = this.visibleCollection("machines").some((candidate) => candidate.id === id);
    return visible ? { body: machine } : this.forbidden();
  }

  tenantAccountCollection(method, body) {
    if (method === "GET") return { body: this.visibleCollection("tenantAccounts") };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isProviderAdmin()) return this.forbidden();
    const account = {
      id: `account-e2e-${this.nextId++}`,
      infrastructureProviderId: "provider-a",
      infrastructureProviderOrg: "test-org",
      tenantId: null,
      tenantOrg: body?.tenantOrg || "",
      status: "Pending",
      siteCapabilities: [{ siteIds: [], targetedInstanceCreation: false }],
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.state.tenantAccounts.push(account);
    this.resourceTransitions.set(this.transitionKey("tenant", account.id), ["Invited"]);
    return { status: 201, body: account };
  }

  tenantAccountResource(method, id, body) {
    const deleting = method === "GET" ? this.deletingResource("tenant", id, this.state.tenantAccounts) : null;
    if (deleting) return deleting;
    const index = this.state.tenantAccounts.findIndex((account) => account.id === id);
    if (index < 0) return this.notFound();
    const account = this.state.tenantAccounts[index];
    if (!this.isProviderReader() && this.isTenantAdmin() && account.tenantId !== "tenant-a") return this.forbidden();
    if (method === "GET") return { body: this.advanceTransition("tenant", account) };
    if (method === "PATCH") {
      const keys = Object.keys(body || {});
      const tenantAccept = this.isTenantAdmin() && account.id === "account-a" && keys.length === 0;
      const providerUpdate = this.isProviderAdmin() && keys.every((key) => key === "siteCapabilities");
      if (!tenantAccept && !providerUpdate) return this.forbidden();
      if (providerUpdate && body?.siteCapabilities
        && !body.siteCapabilities.some((capability) => Array.isArray(capability?.siteIds) && capability.siteIds.length === 0)) {
        return { status: 400, body: { message: "siteCapabilities requires an account-default entry" } };
      }
      if (providerUpdate && body?.siteCapabilities) {
        const associatedSiteIds = new Set([
          ...(account.siteCapabilities || []).flatMap((capability) => capability.siteIds || []),
          ...this.state.allocations.filter((allocation) => allocation.tenantId === account.tenantId).map((allocation) => allocation.siteId),
          ...this.state.vpcs.filter((vpc) => vpc.tenantId === account.tenantId).map((vpc) => vpc.siteId),
          ...this.state.instances.filter((instance) => instance.tenantId === account.tenantId).map((instance) => instance.siteId)
        ].filter(Boolean));
        const unassociated = body.siteCapabilities.flatMap((capability) => capability.siteIds || [])
          .find((siteId) => !associatedSiteIds.has(siteId));
        if (unassociated) return { status: 400, body: { message: "Site is not associated with the Tenant" } };
      }
      const accepted = tenantAccept;
      this.state.tenantAccounts[index] = {
        ...account,
        ...clone(body || {}),
        ...(accepted ? { status: "Ready" } : {}),
        updated: FIXED_TIME
      };
      return { body: this.state.tenantAccounts[index] };
    }
    if (method === "DELETE") {
      if (!this.isProviderAdmin()) return this.forbidden();
      this.pendingDeletions.set(this.transitionKey("tenant", id), true);
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  allocationCollection(method, body) {
    if (method === "GET") return { body: this.visibleCollection("allocations") };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isProviderAdmin()) return this.forbidden();
    if (!body?.name || !body?.tenantId || !body?.siteId || (body.allocationConstraints !== undefined && !Array.isArray(body.allocationConstraints))) {
      return { status: 400, body: { message: "Allocation requires name, tenantId, siteId, and an optional constraint array" } };
    }
    const invalidConstraint = (body.allocationConstraints || []).some((constraint) => {
      const commonInvalid = constraint?.constraintType !== "Reserved"
        || !Number.isInteger(constraint?.constraintValue)
        || constraint.constraintValue < 0;
      if (commonInvalid) return true;
      if (constraint.resourceType === "InstanceType") {
        return !this.state.instanceTypes.some((instanceType) => instanceType.id === constraint.resourceTypeId
          && instanceType.siteId === body.siteId && instanceType.status === "Ready");
      }
      if (constraint.resourceType === "IPBlock") {
        return !this.state.ipBlocks.some((ipBlock) => ipBlock.id === constraint.resourceTypeId
          && ipBlock.siteId === body.siteId
          && Object.prototype.hasOwnProperty.call(ipBlock, "tenantId")
          && ipBlock.tenantId === null
          && ipBlock.status === "Ready");
      }
      return true;
    });
    if (invalidConstraint) return { status: 400, body: { message: "Allocation constraint resource is not eligible for this site" } };
    const allocationId = `allocation-e2e-${this.nextId++}`;
    const allocation = {
      id: allocationId,
      ...clone(body || {}),
      allocationConstraints: (body?.allocationConstraints || []).map((constraint, index) => ({
        id: `constraint-e2e-${this.nextId++}-${index}`,
        allocationId,
        ...clone(constraint),
        created: FIXED_TIME,
        updated: FIXED_TIME
      })),
      status: "Pending",
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.state.allocations.push(allocation);
    this.resourceTransitions.set(this.transitionKey("allocation", allocation.id), ["Registered"]);
    return { status: 201, body: allocation };
  }

  allocationResource(method, suffix, body) {
    const [id, nested, constraintId] = suffix.split("/");
    const deleting = method === "GET" && !nested ? this.deletingResource("allocation", id, this.state.allocations) : null;
    if (deleting) return deleting;
    const index = this.state.allocations.findIndex((allocation) => allocation.id === id);
    if (index < 0) return this.notFound();
    const allocation = this.state.allocations[index];
    if (!this.isProviderReader() && this.isTenantAdmin() && allocation.tenantId !== "tenant-a") return this.forbidden();
    if (nested === "constraint") {
      if (!this.isProviderAdmin() || method !== "PATCH") return this.forbidden();
      const constraint = allocation.allocationConstraints.find((candidate) => candidate.id === constraintId);
      if (!constraint) return this.notFound();
      Object.assign(constraint, clone(body || {}), { updated: FIXED_TIME });
      return { body: constraint };
    }
    if (method === "GET") return { body: this.advanceTransition("allocation", allocation) };
    if (!this.isProviderAdmin()) return this.forbidden();
    if (method === "PATCH") {
      this.state.allocations[index] = { ...allocation, ...clone(body || {}), id, status: "Pending", updated: FIXED_TIME };
      this.resourceTransitions.set(this.transitionKey("allocation", id), ["Registered"]);
      return { body: this.state.allocations[index] };
    }
    if (method === "DELETE") {
      this.state.allocations[index].status = "Deleting";
      this.pendingDeletions.set(this.transitionKey("allocation", id), true);
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  instanceTypeCollection(method, body) {
    if (method === "GET") return { body: this.state.instanceTypes };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isProviderAdmin()) return this.forbidden();
    const instanceType = {
      id: `instance-type-e2e-${this.nextId++}`,
      ...clone(body || {}),
      machineCapabilities: enrichedMachineCapabilities(body?.machineCapabilities),
      status: "Pending",
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.state.instanceTypes.push(instanceType);
    this.resourceTransitions.set(this.transitionKey("instanceType", instanceType.id), ["Registering", "Ready"]);
    return { status: 201, body: instanceType };
  }

  instanceTypeResource(method, suffix, body) {
    const [id, nested, machineId] = suffix.split("/");
    if (nested === "machine" && !this.isProviderAdmin()) return this.forbidden();
    const deleting = method === "GET" && !nested ? this.deletingResource("instanceType", id, this.state.instanceTypes) : null;
    if (deleting) return deleting;
    const index = this.state.instanceTypes.findIndex((instanceType) => instanceType.id === id);
    if (index < 0) return this.notFound();
    if (nested === "machine") {
      if (method === "GET") {
        const associations = this.state.machineAssociations.filter((association) => association.instanceTypeId === id);
        const pendingMachineIds = [...this.pendingAssociationDeletions]
          .filter((key) => key.startsWith(`${id}\u0000`))
          .map((key) => key.slice(id.length + 1));
        pendingMachineIds.forEach((pendingMachineId) => {
          const associationIndex = this.state.machineAssociations.findIndex((association) => association.instanceTypeId === id && association.machineId === pendingMachineId);
          if (associationIndex >= 0) this.state.machineAssociations.splice(associationIndex, 1);
          this.pendingAssociationDeletions.delete(`${id}\u0000${pendingMachineId}`);
        });
        return { body: associations };
      }
      if (method === "POST") {
        const machineIds = body?.machineIds || [];
        if (!Array.isArray(machineIds) || !machineIds.length || new Set(machineIds).size !== machineIds.length) {
          return { status: 400, body: { message: "machineIds must contain one or more unique Machine IDs" } };
        }
        const invalidMachine = machineIds.some((machineId) => {
          const machine = this.state.machines.find((candidate) => candidate.id === machineId);
          return !machine || machine.siteId !== this.state.instanceTypes[index].siteId
            || !["Ready", "Reset"].includes(machine.status) || machine.instanceTypeId;
        });
        if (invalidMachine) {
          return { status: 400, body: { message: "Machine must be Ready or Reset, unassociated, and at the Instance Type site" } };
        }
        const requiredCapabilities = this.state.instanceTypes[index].machineCapabilities || [];
        const incompatibleMachine = machineIds.some((machineId) => {
          const machine = this.state.machines.find((candidate) => candidate.id === machineId);
          return requiredCapabilities.some((required) => !(machine?.machineCapabilities || []).some((available) => {
            const identityFields = ["type", "name", "frequency", "capacity", "vendor", "deviceType"];
            const identityMatches = identityFields.every((field) => required[field] === undefined || required[field] === available[field]);
            const countMatches = required.count === undefined || Number(available.count) >= Number(required.count);
            return identityMatches && countMatches;
          }));
        });
        if (incompatibleMachine) return { status: 400, body: { message: "Machine does not satisfy the Instance Type capabilities" } };
        const associations = machineIds.map((machineId) => {
          const association = {
            instanceTypeId: id,
            machineId,
            created: FIXED_TIME,
            updated: FIXED_TIME
          };
          this.state.machineAssociations.push(association);
          const machine = this.state.machines.find((candidate) => candidate.id === machineId);
          if (machine) machine.instanceTypeId = id;
          return association;
        });
        return { status: 201, body: associations };
      }
      if (method === "DELETE") {
        const associationIndex = this.state.machineAssociations.findIndex((association) => association.instanceTypeId === id
          && association.machineId === machineId);
        if (associationIndex < 0) return this.notFound();
        const association = this.state.machineAssociations[associationIndex];
        const machine = this.state.machines.find((candidate) => candidate.id === association.machineId);
        if (machine?.instanceTypeId === id) delete machine.instanceTypeId;
        this.pendingAssociationDeletions.add(`${id}\u0000${machineId}`);
        return { status: 202, body: { message: "Deletion request was accepted" } };
      }
      return this.methodNotAllowed();
    }
    if (method === "GET") return { body: this.advanceTransition("instanceType", this.state.instanceTypes[index]) };
    if (!this.isProviderAdmin()) return this.forbidden();
    if (method === "PATCH") {
      this.state.instanceTypes[index] = { ...this.state.instanceTypes[index], ...clone(body || {}), id, status: "Pending", updated: FIXED_TIME };
      this.resourceTransitions.set(this.transitionKey("instanceType", id), [...this.instanceTypeUpdateTransitions]);
      return { body: this.state.instanceTypes[index] };
    }
    if (method === "DELETE") {
      this.state.instanceTypes[index].status = "Deleting";
      this.pendingDeletions.set(this.transitionKey("instanceType", id), true);
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  batchInstanceCollection(method, body) {
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.isTenantAdmin()) return this.forbidden();
    if (!this.canMutateTenant(body?.tenantId)) return this.forbidden();
    const validationError = this.validateInstancePayload(body, { batch: true });
    if (validationError) return validationError;
    const instances = [];
    for (let index = 1; index <= Number(body?.count || 0); index += 1) {
      instances.push(this.createInstance({
        ...body,
        name: `${body.namePrefix}-${String(index).padStart(2, "0")}`
      }));
    }
    return { status: 201, body: instances };
  }

  instanceCollection(method, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    if (method === "GET") return { body: this.visibleCollection("instances") };
    if (method !== "POST") return this.methodNotAllowed();
    if (!this.canMutateTenant(body?.tenantId)) return this.forbidden();
    const validationError = this.validateInstancePayload(body);
    if (validationError) return validationError;
    return { status: 201, body: this.createInstance(body) };
  }

  createInstance(body) {
    const vpc = this.state.vpcs.find((candidate) => candidate.id === body?.vpcId);
    const instanceId = `instance-e2e-${this.nextId++}`;
    const instance = {
      id: instanceId,
      ...clone(body || {}),
      siteId: body?.siteId || vpc?.siteId || "site-a",
      status: "Pending",
      interfaces: (body?.interfaces || []).map((networkInterface, index) => interfaceResponse(networkInterface, instanceId, index)),
      infinibandInterfaces: (body?.infinibandInterfaces || []).map((networkInterface, index) => infinibandResponse(networkInterface, instanceId, index)),
      nvLinkInterfaces: (body?.nvLinkInterfaces || []).map((networkInterface, index) => nvLinkResponse(networkInterface, instanceId, index)),
      dpuExtensionServiceDeployments: (body?.dpuExtensionServiceDeployments || []).map((deployment, index) => dpuServiceResponse(deployment, instanceId, index)),
      created: FIXED_TIME,
      updated: FIXED_TIME
    };
    this.state.instances.push(instance);
    this.state.statusHistory[instance.id] = [
      { status: "Pending", message: "Request accepted", created: FIXED_TIME, updated: FIXED_TIME }
    ];
    this.state.statusSequences[instance.id] = ["Provisioning", "Ready"];
    return instance;
  }

  instanceResource(method, suffix, body) {
    if (!this.isTenantAdmin()) return this.forbidden();
    const [id, nested] = suffix.split("/");
    const index = this.state.instances.findIndex((instance) => instance.id === id);
    if (index < 0) return this.notFound();
    const instance = this.state.instances[index];
    if (instance.tenantId !== "tenant-a") return this.forbidden();
    if (nested === "status-history") {
      if (method !== "GET") return this.methodNotAllowed();
      const failuresRemaining = Number(this.statusHistoryFailures.get(id) || 0);
      if (failuresRemaining > 0) {
        this.statusHistoryFailures.set(id, failuresRemaining - 1);
        const status = Number(this.statusHistoryFailureStatuses.get(id) || 503);
        return { status, body: { message: status === 404 ? "Status history was not found" : "Status history is temporarily unavailable" } };
      }
      return { body: this.state.statusHistory[id] || [] };
    }
    if (method === "GET") {
      const nextStatus = this.state.statusSequences[id]?.shift();
      if (nextStatus === "__deleted__") {
        this.state.instances.splice(index, 1);
        delete this.state.statusSequences[id];
        return this.notFound();
      }
      if (nextStatus === "__stale__") {
        this.instanceDetailResponses.push({ id, status: instance.status, updated: instance.updated, transition: "stale" });
        return { body: instance };
      }
      if (nextStatus) {
        instance.status = nextStatus;
        instance.updated = nextStatus === "Rebooting" ? REBOOTING_TIME
          : this.state.statusHistory[id]?.some((entry) => entry.status === "Rebooting") ? REBOOT_TERMINAL_TIME
            : FIXED_TIME;
        this.state.statusHistory[id] ||= [];
        this.state.statusHistory[id].push({ status: nextStatus, message: `Instance entered ${nextStatus}`, created: FIXED_TIME, updated: FIXED_TIME });
      }
      this.instanceDetailResponses.push({ id, status: instance.status, updated: instance.updated, transition: nextStatus || "unchanged" });
      return { body: instance };
    }
    if (!this.canMutateTenant(instance.tenantId)) return this.forbidden();
    if (method === "PATCH") {
      const validationError = this.validateInstancePayload(body, { update: true });
      if (validationError) return validationError;
      const update = clone(body || {});
      if (body?.interfaces) update.interfaces = body.interfaces.map((networkInterface, childIndex) => interfaceResponse(networkInterface, id, childIndex));
      if (body?.infinibandInterfaces) update.infinibandInterfaces = body.infinibandInterfaces.map((networkInterface, childIndex) => infinibandResponse(networkInterface, id, childIndex));
      if (body?.nvLinkInterfaces) update.nvLinkInterfaces = body.nvLinkInterfaces.map((networkInterface, childIndex) => nvLinkResponse(networkInterface, id, childIndex));
      if (body?.dpuExtensionServiceDeployments) update.dpuExtensionServiceDeployments = body.dpuExtensionServiceDeployments.map((deployment, childIndex) => dpuServiceResponse(deployment, id, childIndex));
      const statusBeforeUpdate = instance.status;
      Object.assign(instance, update, { updated: FIXED_TIME });
      if (body?.reboot === true || body?.triggerReboot === true || /reboot/i.test(String(body?.action || body?.operation || body?.status || ""))) {
        instance.status = statusBeforeUpdate;
        instance.updated = REBOOT_ACCEPTED_TIME;
        this.state.statusSequences[id] = ["__stale__", "Rebooting", this.rebootTerminalStatus];
      }
      return { body: instance };
    }
    if (method === "DELETE") {
      this.state.statusHistory[id] ||= [];
      this.state.statusHistory[id].push({ status: instance.status, message: "Deletion accepted; termination has not started yet", created: FIXED_TIME, updated: FIXED_TIME });
      this.state.statusSequences[id] = this.deletionErrors.has(this.transitionKey("instance", id))
        ? ["__stale__", "Terminating", "Error"]
        : ["__stale__", "Terminating", "__deleted__"];
      return { status: 202, body: { message: "Deletion request was accepted" } };
    }
    return this.methodNotAllowed();
  }

  visibleCollection(name) {
    const collection = this.state[name] || [];
    const dualRoleUnion = this.authorizationRoles?.includes("PROVIDER_ADMIN")
      && this.authorizationRoles?.includes("TENANT_ADMIN");
    if (dualRoleUnion || this.isProviderReader() || name === "sites" || name === "instanceTypes" || name === "operatingSystems") {
      return clone(collection);
    }
    if (name === "tenantAccounts") return clone(collection.filter((item) => item.tenantId === "tenant-a"));
    if (["allocations", "instances", "vpcs"].includes(name)) return clone(collection.filter((item) => item.tenantId === "tenant-a"));
    if (name === "ipBlocks") return clone(collection.filter((item) => item.tenantId === "tenant-a"));
    if (name === "subnets") {
      const allowedVpcs = new Set(this.state.vpcs.filter((vpc) => vpc.tenantId === "tenant-a").map((vpc) => vpc.id));
      return clone(collection.filter((item) => allowedVpcs.has(item.vpcId)));
    }
    if (name === "machines") {
      const activeInstanceIds = new Set(this.state.instances
        .filter((instance) => instance.tenantId === "tenant-a")
        .map((instance) => instance.id));
      const account = this.state.tenantAccounts.find((candidate) => candidate.tenantId === "tenant-a");
      const defaultCapability = account?.siteCapabilities?.find((capability) => !(capability.siteIds || []).length)?.targetedInstanceCreation;
      const targetedAt = (siteId) => {
        if (account?.status !== "Ready") return false;
        const override = account?.siteCapabilities?.find((capability) => (capability.siteIds || []).includes(siteId));
        return (override?.targetedInstanceCreation ?? defaultCapability) === true;
      };
      return clone(collection.filter((machine) => activeInstanceIds.has(machine.instanceId)
        || (!machine.instanceId && !machine.tenantId && targetedAt(machine.siteId))));
    }
    return clone(collection);
  }

  reconcileTenantStats() {
    const instances = this.state.instances.filter((instance) => instance.tenantId === "tenant-a");
    const accounts = this.state.tenantAccounts.filter((account) => account.tenantId === "tenant-a");
    return {
      ...this.state.tenantStats,
      instance: {
        ...this.state.tenantStats.instance,
        pending: instances.filter((instance) => instance.status === "Pending").length,
        provisioning: instances.filter((instance) => instance.status === "Provisioning").length,
        ready: instances.filter((instance) => instance.status === "Ready").length,
        error: instances.filter((instance) => instance.status === "Error").length,
        terminating: instances.filter((instance) => instance.status === "Terminating").length,
        total: instances.length
      },
      tenantAccount: {
        ...this.state.tenantStats.tenantAccount,
        invited: accounts.filter((account) => account.status === "Invited").length,
        pending: accounts.filter((account) => account.status === "Pending").length,
        ready: accounts.filter((account) => account.status === "Ready").length,
        error: accounts.filter((account) => account.status === "Error").length,
        total: accounts.length
      }
    };
  }

  canMutateTenant(tenantId) {
    return this.isTenantAdmin() && tenantId === "tenant-a";
  }

  validateInstancePayload(body = {}, options = {}) {
    const invalid = (message) => ({ status: 400, body: { message } });
    if (!options.update) {
      if (options.batch) {
        if (!body.instanceTypeId || body.machineId) return invalid("Batch instances require instanceTypeId and do not accept machineId");
      } else if (Boolean(body.instanceTypeId) === Boolean(body.machineId)) {
        return invalid("Exactly one of instanceTypeId or machineId is required");
      }
      if (body.machineId) {
        const machine = this.state.machines.find((candidate) => candidate.id === body.machineId);
        if (!machine || machine.instanceId || machine.tenantId) return invalid("Targeted machine is not available");
        if (machine.isUsableByTenant === false && body.allowUnhealthyMachine !== true) {
          return invalid("Allow unhealthy targeted machine is required for this machine");
        }
      }
      if (!body.operatingSystemId && !body.ipxeScript) return invalid("operatingSystemId or ipxeScript is required");
    }
    if (body.autoNetwork === true && ((body.interfaces || []).length || (body.secondaryVpcIds || []).length)) {
      return invalid("autoNetwork cannot be combined with interfaces or secondaryVpcIds");
    }
    if (!options.update && body.autoNetwork !== true && !(body.interfaces || []).length) {
      return invalid("Explicit networking requires at least one interface");
    }
    for (const networkInterface of body.interfaces || []) {
      const backingCount = [networkInterface.subnetId, networkInterface.vpcPrefixId, networkInterface.vpcId].filter(Boolean).length;
      if (backingCount !== 1) return invalid("Each interface requires exactly one of subnetId, vpcPrefixId, or vpcId");
      if (options.batch && networkInterface.ipAddress) return invalid("Batch instance interfaces do not accept ipAddress");
      if (networkInterface.ipAddress && !networkInterface.vpcPrefixId) {
        return invalid("ipAddress requires a vpcPrefixId-backed interface");
      }
      if (networkInterface.vpcId && (!Array.isArray(networkInterface.ipFamilies) || !networkInterface.ipFamilies.length)) {
        return invalid("A vpcId-backed interface requires at least one ipFamily");
      }
      if (!networkInterface.vpcId && networkInterface.ipFamilies !== undefined) {
        return invalid("ipFamilies is accepted only on a vpcId-backed interface");
      }
    }
    return null;
  }

  forbidden() {
    return { status: 403, body: { message: "You are not authorized to access this resource" } };
  }

  notFound() {
    return { status: 404, body: { message: "Resource not found" } };
  }

  methodNotAllowed() {
    return { status: 405, body: { message: "Method not allowed" } };
  }

  async fulfill(route, status, body, headers = {}) {
    const pagination = Array.isArray(body)
      ? { "X-Pagination": JSON.stringify({ pageNumber: 1, pageSize: 100, total: body.length }) }
      : {};
    return route.fulfill({
      status,
      contentType: "application/json; charset=utf-8",
      headers: { ...pagination, ...headers },
      body: body === undefined ? "" : JSON.stringify(body)
    });
  }
}

const test = base.extend({
  nicoApi: async ({ page }, use) => {
    const nicoApi = new NicoMockApi(page);
    await nicoApi.install();
    await use(nicoApi);
  }
});

module.exports = { API_PREFIX, NicoMockApi, expect, test };
