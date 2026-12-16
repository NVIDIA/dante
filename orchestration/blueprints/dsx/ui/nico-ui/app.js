// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function exposeNICoApplication() {
  "use strict";

  const browserWindow = typeof window === "undefined" ? null : window;
  const onboardingDefaults = browserWindow ? browserWindow.NICO_ONBOARDING_DEFAULTS : require("./onboarding-defaults.js");
  const routes = browserWindow ? browserWindow.NICO_ROUTES : require("./routes.js");
  const infrastructureModels = browserWindow ? browserWindow.NICO_INFRASTRUCTURE : require("./adapters/infrastructure-models.js");
  const hardwareModels = browserWindow ? browserWindow.NICO_HARDWARE_MODELS : require("./adapters/hardware-models.js");
  const hardwareView = browserWindow ? browserWindow.NICO_HARDWARE_VIEW : require("./hardware-view.js");
  const officialNICoDocumentationOrigin = "https://docs.nvidia.com/infra-controller";
  const officialNICoDocumentation = Object.freeze({
    home: `${officialNICoDocumentationOrigin}/documentation/home`,
    quickStart: `${officialNICoDocumentationOrigin}/documentation/getting-started/quick-start-guide`,
    quickStartPods: `${officialNICoDocumentationOrigin}/documentation/getting-started/quick-start-guide#check-that-all-pods-are-running`,
    apiGettingStarted: `${officialNICoDocumentationOrigin}/rest-api-reference/getting-started`,
    resourceOverview: `${officialNICoDocumentationOrigin}/rest-api-reference/resource-overview`,
    exampleWorkflows: `${officialNICoDocumentationOrigin}/rest-api-reference/example-rest-api-workflows`,
    authentication: `${officialNICoDocumentationOrigin}/rest-api-reference/authentication-and-authorization`,
    ingestingHosts: `${officialNICoDocumentationOrigin}/documentation/provisioning-day-0/ingesting-hosts-rest-api`,
    tenantManagement: `${officialNICoDocumentationOrigin}/documentation/configuration-day-1/tenant-management`,
    monitoringAndHealth: `${officialNICoDocumentationOrigin}/documentation/operations-day-2/monitoring-and-health`,
    rackAdministration: `${officialNICoDocumentationOrigin}/documentation/operations-day-2/rack-level-administration`,
    siteApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/site`,
    machineApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/machine`,
    rackApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/rack`,
    taskRunApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/task-run`,
    tenantAccountApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/tenant-account`,
    allocationApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/allocation`,
    ipBlockApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/ip-block`,
    expectedMachineApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/expected-machine`,
    instanceTypeApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/instance-type`,
    instanceApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/instance`,
    vpcApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/vpc`,
    vpcPrefixApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/vpc-prefix`,
    subnetApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/subnet`,
    infiniBandPartitionApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/infini-band-partition`,
    nvLinkLogicalPartitionApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/nv-link-logical-partition`,
    operatingSystemApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/operating-system`,
    networkSecurityGroupApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/network-security-group`,
    sshKeyGroupApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/ssh-key-group`,
    auditApi: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/audit`,
    siteVerification: `${officialNICoDocumentationOrigin}/documentation/getting-started/quick-start-guide#6-verify-your-site`,
    siteIPBlocks: `${officialNICoDocumentationOrigin}/rest-api-reference/getting-started#creating-site-level-ip-blocks`,
    createIPBlock: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/ip-block/create-ipblock`,
    expectedMachineIngestion: `${officialNICoDocumentationOrigin}/documentation/provisioning-day-0/ingesting-hosts-rest-api#registering-expected-machines`,
    createExpectedMachine: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/expected-machine/create-expected-machine`,
    machineIngestionLifecycle: `${officialNICoDocumentationOrigin}/documentation/provisioning-day-0/ingesting-hosts-rest-api#what-happens-after-approval-ingestion-to-ready`,
    tenantAccountEstablish: `${officialNICoDocumentationOrigin}/documentation/configuration-day-1/tenant-management#establishing-a-tenant-account`,
    createTenantAccount: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/tenant-account/create-tenant-account`,
    acceptTenantAccount: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/tenant-account/update-tenant-account`,
    instanceTypesGuide: `${officialNICoDocumentationOrigin}/documentation/configuration-day-1/tenant-management#instance-types`,
    createInstanceType: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/instance-type/create-instance-type`,
    assignInstanceTypes: `${officialNICoDocumentationOrigin}/rest-api-reference/example-rest-api-workflows#assigning-instance-types-to-machines`,
    createMachineAssociation: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/instance-type/create-instance-type-machine-association`,
    computeAllocationGuide: `${officialNICoDocumentationOrigin}/documentation/configuration-day-1/tenant-management#creating-a-compute-allocation`,
    networkAllocationGuide: `${officialNICoDocumentationOrigin}/documentation/configuration-day-1/tenant-management#creating-a-network-allocation`,
    createAllocation: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/allocation/create-allocation`,
    infiniBandPartitionGuide: `${officialNICoDocumentationOrigin}/documentation/configuration-day-1/infini-band/infini-band-partitioning#tenant-per-partition`,
    createInfiniBandPartition: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/infini-band-partition/create-infiniband-partition`,
    nvLinkPartitionGuide: `${officialNICoDocumentationOrigin}/documentation/operations-day-2/nv-link-partitioning#creating-a-nvlink-logical-partition`,
    createNVLinkLogicalPartition: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/nv-link-logical-partition/create-nvlink-logical-partition`,
    vpcCreationGuide: `${officialNICoDocumentationOrigin}/documentation/configuration-day-1/tenant-management#vpc-creation`,
    createVPC: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/vpc/create-vpc`,
    addressSpacesGuide: `${officialNICoDocumentationOrigin}/rest-api-reference/example-rest-api-workflows#managing-subnets-and-vpc-prefixes`,
    createVPCPrefix: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/vpc-prefix/create-vpc-prefix`,
    createSubnet: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/subnet/create-subnet`,
    operatingSystemsWorkflow: `${officialNICoDocumentationOrigin}/rest-api-reference/example-rest-api-workflows#managing-operating-systems`,
    createOperatingSystem: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/operating-system/create-operating-system`,
    launchInstanceGuide: `${officialNICoDocumentationOrigin}/documentation/configuration-day-1/tenant-management#launching-an-instance`,
    createInstance: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/instance/create-instance`,
    instanceRunningGuide: `${officialNICoDocumentationOrigin}/documentation/configuration-day-1/tenant-management#verifying-an-instance-is-running`,
    instanceStatusHistory: `${officialNICoDocumentationOrigin}/rest-api-reference/api-reference/instance/get-instance-status-history`
  });

  function officialNICoDocumentationURL(key) {
    return Object.prototype.hasOwnProperty.call(officialNICoDocumentation, key)
      ? officialNICoDocumentation[key] : "";
  }

  function scopeLoadWarnings(loadWarnings, siteId = "") {
    const warnings = Array.isArray(loadWarnings) ? loadWarnings : [];
    if (!siteId) return warnings;
    return warnings.filter((warning) => !warning.siteId || warning.siteId === siteId);
  }

  function collectionDisplayState(loadWarnings, resource, count, siteId = "") {
    const returnedCount = Number.isFinite(Number(count)) ? Math.max(0, Number(count)) : 0;
    const failed = scopeLoadWarnings(loadWarnings, siteId)
      .some((warning) => warning.resource === resource);
    if (!failed) return Object.freeze({ state: "complete", label: String(returnedCount) });
    if (returnedCount > 0) return Object.freeze({ state: "partial", label: `${returnedCount}+` });
    return Object.freeze({ state: "unavailable", label: "—" });
  }

  function operationNavigationCount(taskRuns, loadWarnings = [], siteId = "") {
    return collectionDisplayState(loadWarnings, "taskRuns", Array.isArray(taskRuns) ? taskRuns.length : 0, siteId);
  }

  function taskProgress(run = {}) {
    const values = [run.targetCount, run.completedCount, run.failedCount, run.terminatedCount, run.skippedCount];
    if (values.some((value) => value === null || value === undefined || !Number.isFinite(Number(value)))) return null;
    const [targetCount, completedCount, failedCount, terminatedCount, skippedCount] = values.map(Number);
    const processedCount = completedCount + failedCount + terminatedCount + skippedCount;
    const percent = targetCount > 0
      ? Math.max(0, Math.min(100, Math.round((processedCount / targetCount) * 100)))
      : 0;
    return Object.freeze({ targetCount, processedCount, completedCount, failedCount, terminatedCount, skippedCount, percent });
  }

  function hasCompleteTaskDetail(run = {}) {
    return Boolean(run.stats?.currentPhase && run.stats?.cumulativePhase && taskProgress(run));
  }

  function structuredDetailError(error) {
    const status = Number(error?.status);
    return Object.freeze({
      status: Number.isFinite(status) && status > 0 ? status : 0,
      message: status === 403
        ? "The current API identity is not authorized for this resource scope"
        : String(error?.body?.message || error?.message || "Resource detail request failed")
    });
  }

  const roleNames = Object.freeze({
    providerAdmin: "PROVIDER_ADMIN",
    providerViewer: "PROVIDER_VIEWER",
    tenantAdmin: "TENANT_ADMIN"
  });
  const vpcRoutingProfiles = Object.freeze(["internal", "external", "privileged-internal"]);

  function asStringArray(value) {
    if (Array.isArray(value)) return value.flatMap(asStringArray);
    if (typeof value === "string") return value.split(/[\s,]+/).filter(Boolean);
    return [];
  }

  function authorizationRoles(data = {}, runtime = {}) {
    const candidates = [
      runtime.authorizationRoles,
      runtime.roles,
      data.authorization?.roles,
      data.context?.roles,
      data.serviceAccount?.roles
    ];
    return [...new Set(candidates.flatMap(asStringArray).map((role) => role.toUpperCase()))];
  }

  function developmentAuthorizationRoles(runtime = {}, resources = {}) {
    if (runtime.developmentAuthEnabled !== true && runtime.serverAuthEnabled !== true) return [];
    const prefix = String(runtime.organization || "").trim();
    const canonicalContextReturned = (value) => Boolean(value && typeof value === "object"
      && !Array.isArray(value) && String(value.id || "").trim());
    return [
      canonicalContextReturned(resources.currentProvider) ? "NICO_PROVIDER_ADMIN" : "",
      canonicalContextReturned(resources.currentTenant) ? "NICO_TENANT_ADMIN" : ""
    ].filter(Boolean).map((role) => `${prefix ? `${prefix}:` : ""}${role}`);
  }

  function deriveOperatorContext(data = {}, runtime = {}, perspective = "") {
    const roles = authorizationRoles(data, runtime);
    const hasRole = (suffix) => roles.some((role) => role.endsWith(suffix));
    const providerAdmin = hasRole(roleNames.providerAdmin);
    const providerViewer = hasRole(roleNames.providerViewer);
    const tenantAdmin = hasRole(roleNames.tenantAdmin);
    const availablePerspectives = [providerAdmin || providerViewer ? "provider" : "", tenantAdmin ? "tenant" : ""].filter(Boolean);
    const activePerspective = availablePerspectives.includes(perspective)
      ? perspective
      : availablePerspectives.includes(runtime.operatorPerspective)
        ? runtime.operatorPerspective
        : availablePerspectives[0] || "read-only";
    return Object.freeze({
      roles,
      providerAdmin,
      providerViewer,
      tenantAdmin,
      activePerspective,
      availablePerspectives,
      currentTenantId: data.currentTenant?.id || data.context?.tenantId || data.serviceAccount?.tenantId || "",
      currentTenantOrg: data.currentTenant?.org || "",
      currentProviderId: data.currentProvider?.id || data.context?.infrastructureProviderId || data.serviceAccount?.infrastructureProviderId || ""
    });
  }

  function effectiveTargetedInstanceCreation(account, siteId) {
    const capability = account?.targetedInstanceCreation;
    if (!capability) return null;
    const override = (capability.siteOverrides || []).find((entry) => (entry.siteIds || []).includes(siteId));
    if (override) return Boolean(override.enabled);
    return typeof capability.accountDefault === "boolean" ? capability.accountDefault : null;
  }

  function reconciledTotal(returnedCount, apiTotal, collectionComplete = true) {
    const returned = Number(returnedCount);
    if (apiTotal === null || apiTotal === undefined || apiTotal === "") return Object.freeze({ state: "unavailable", returned, apiTotal: null });
    const canonical = Number(apiTotal);
    if (!Number.isFinite(canonical)) return Object.freeze({ state: "unavailable", returned, apiTotal: null });
    if (!collectionComplete) return Object.freeze({ state: "partial", returned, apiTotal: canonical });
    return Object.freeze({ state: returned === canonical ? "reconciled" : "mismatch", returned, apiTotal: canonical });
  }

  if (browserWindow) browserWindow.NICO_V2 = true;

  // Quote both the local SSH invocation and its remote shell command. Inventory
  // names are arguments, never shell syntax; never fall back to a guest hostname.
  function buildInstanceSSHCommand(instance, machines, accessBySite) {
    const access = accessBySite?.[instance?.siteId];
    if (!access || ![undefined, "ssh", "local"].includes(access.mode)) return "";
    if (access.mode !== "local" && (typeof access.host !== "string" || !access.host || /^-|[\s\0]/.test(access.host))) return "";
    const machine = machines.find((item) => item.id === instance.machineId && item.siteId === instance.siteId && !item.expectedOnly);
    const name = machine?.registration?.name;
    if (typeof name !== "string" || !name.trim() || /^-|[\r\n\0]/.test(name)) return "";
    if (machines.filter((item) => item.siteId === instance.siteId && item.registration?.name === name).length !== 1) return "";
    const helper = access.vmCommand || "vm";
    const jump = access.proxyJump || "";
    if (typeof helper !== "string" || typeof jump !== "string" || /[\r\n\0]/.test(helper + jump)) return "";
    const word = (value) => /^[A-Za-z0-9_@%+=:,./-]+$/.test(value) ? value : `'${value.replaceAll("'", "'\"'\"'")}'`;
    const remote = [helper, "shell", name].map(word).join(" ");
    if (access.mode === "local") return remote;
    return ["ssh", "-t", ...(jump ? ["-J", jump] : []), access.host, remote].map(word).join(" ");
  }

  function initializeNICoApplication(data, runtime = {}) {
    if (!data) {
      throw new Error("NICo UI data did not load");
    }

  const sourceLabel = runtime.dataMode === "mock" ? "mock" : "live";
  const allSitesScope = "__all_returned_site_scopes__";
  let siteCollectionUnavailable = (data.loadWarnings || []).some((warning) => warning.resource === "sites");
  const knownSiteIds = new Set(data.sites.map((site) => site.id));
  const referencedSiteIds = new Set(Object.values(data)
    .filter(Array.isArray)
    .flatMap((items) => items.flatMap((item) => [item?.siteId, ...(item?.siteIds || [])]))
    .filter(Boolean));
  let unknownSiteIds = [...referencedSiteIds].filter((siteId) => !knownSiteIds.has(siteId));
  let aggregateScopeAvailable = !data.sites.length || siteCollectionUnavailable || unknownSiteIds.length > 0;

  const state = {
    view: "overview",
    activeSiteId: data.sites[0]?.id || allSitesScope,
    operatorPerspective: deriveOperatorContext(data, runtime).activePerspective,
    machineQuery: "",
    machineStatus: "all",
    machinePage: 1,
    machinePageSize: 25,
    machineColumns: new Set(["machine", "status", "typeHealth", "powerFirmware", "placement", "tenantInstance", "bmc"]),
    componentQuery: "",
    componentState: "all",
    componentNamespace: "all"
  };
  let taskDetailState = { key: "", status: "idle", detail: null, error: null, promise: null };
  let taskDetailRequest = null;
  let taskDetailGeneration = 0;
  let activeDrawer = null;
  let mutationBusy = false;
  let refreshPromise = null;
  let refreshTimer = null;
  let refreshStopped = false;
  let appliedHash = "";
  const instancePollGenerations = new Map();
  const deniedMutations = new Set();
  const instanceHistory = new Map();
  const instanceHistoryGenerations = new Map();
  const instanceTypeAssociations = new Map();
  const instanceTypeAssociationGenerations = new Map();
  const relatedMachineDetails = new Map();
  const relatedMachineGenerations = new Map();
  const resourceDetailStates = new Map();
  const resourceDetailGenerations = new Map();
  const canonicalDetailKinds = new Set(["tenant", "allocation", "instanceType", "instance", "vpc", "subnet", "vpcPrefix", "infinibandPartition", "nvLinkLogicalPartition"]);
  const discoveryWatches = new Map();
  const providerPollGenerations = new Map();
  const associationPollGenerations = new Map();
  let convergenceGeneration = 0;
  const resourceDeletionTombstones = new Set();
  const unavailableSite = {
    id: "",
    name: "All returned site scopes",
    description: siteCollectionUnavailable
      ? "The site collection is unavailable or partial; records with site provenance are shown as an explicit aggregate."
      : "No site record was returned; any independently returned resources are shown as an explicit aggregate.",
    status: siteCollectionUnavailable ? "Site collection unavailable or partial" : "No site returned",
    isOnline: null,
    location: { city: "—", region: "—", country: "—" },
    capabilities: {
      nativeNetworking: null,
      networkSecurityGroup: null,
      nvLinkPartition: null,
      flow: null,
      imageBasedOperatingSystem: null,
      vpcSlaac: null,
      dpsPowerManagement: null
    },
    machineStats: { total: 0, ready: 0, allocated: 0, provisioning: 0, attention: 0, unknownHealth: 0 },
    agentVersion: "—",
    lastSeenAt: null,
    updatedAt: null
  };

  const operatorContext = () => deriveOperatorContext(data, runtime, state.operatorPerspective);
  const tenantScopedCollections = new Set(["sites", "trays", "racks", "taskRuns", "activity", "tenantAccounts", "allocations", "ipBlocks", "networkSecurityGroups", "instances", "instanceTypes", "vpcs", "subnets", "vpcPrefixes", "infinibandPartitions", "nvLinkLogicalPartitions", "expectedMachines", "machines", "repairs", "operatingSystems", "sshKeyGroups"]);
  const tenantRelatedSiteIds = (tenantId) => {
    const accounts = (data.tenantAccounts || []).filter((account) => account.tenantId === tenantId);
    const defaultTargetedSites = (data.sites || []).filter((site) => accounts.some((account) => account.status === "Ready"
      && account.infrastructureProviderId
      && site.infrastructureProviderId === account.infrastructureProviderId
      && effectiveTargetedInstanceCreation(account, site.id) === true));
    return new Set([
      ...accounts.flatMap((account) => account.siteCapabilities || []),
      ...defaultTargetedSites.map((site) => site.id),
      ...(data.allocations || []).filter((allocation) => allocation.tenantId === tenantId).map((allocation) => allocation.siteId),
      ...(data.instances || []).filter((instance) => instance.tenantId === tenantId).map((instance) => instance.siteId),
      ...(data.vpcs || []).filter((vpc) => vpc.tenantId === tenantId).map((vpc) => vpc.siteId),
      ...(data.machines || []).filter((machine) => machine.tenantId === tenantId).map((machine) => machine.siteId),
      ...(data.sites || []).filter((site) => site.tenantAssociated === true).map((site) => site.id)
    ].filter(Boolean));
  };
  const tenantRelatedInstanceTypeIds = (tenantId) => new Set([
    ...(data.instances || []).filter((instance) => instance.tenantId === tenantId).map((instance) => instance.instanceTypeId),
    ...(data.allocations || []).filter((allocation) => allocation.tenantId === tenantId)
      .flatMap((allocation) => allocation.allocationConstraints || [])
      .filter((constraint) => constraint.resourceType === "InstanceType")
      .map((constraint) => constraint.resourceTypeId)
  ].filter(Boolean));
  const belongsToCurrentTenant = (collection, item) => {
    const context = operatorContext();
    if (!tenantScopedCollections.has(collection)) return true;
    const dualRole = context.availablePerspectives.includes("provider") && context.availablePerspectives.includes("tenant");
    if (context.activePerspective === "provider") {
      if (["instances", "vpcs", "subnets", "vpcPrefixes", "infinibandPartitions", "nvLinkLogicalPartitions", "sshKeyGroups"].includes(collection)) return false;
      if (!dualRole) return true;
      const providerId = context.currentProviderId;
      if (!providerId) return false;
      const providerOwnsSite = (siteId) => Boolean(siteId && (data.sites || [])
        .some((site) => site.id === siteId && site.infrastructureProviderId === providerId));
      if (collection === "sites") return item.infrastructureProviderId === providerId;
      if (collection === "tenantAccounts") return item.infrastructureProviderId === providerId;
      if (collection === "allocations" || collection === "ipBlocks" || collection === "instanceTypes" || collection === "racks"
        || collection === "trays" || collection === "expectedMachines" || collection === "taskRuns" || collection === "activity") {
        return item.infrastructureProviderId === providerId || providerOwnsSite(item.siteId);
      }
      if (collection === "machines") return providerOwnsSite(item.siteId);
      if (collection === "repairs") {
        const machine = (data.machines || []).find((candidate) => candidate.id === item.machineId);
        return providerOwnsSite(machine?.siteId || item.siteId);
      }
      if (collection === "operatingSystems") {
        if (item.tenantId) return false;
        return item.infrastructureProviderId === providerId || (item.siteIds || []).some(providerOwnsSite);
      }
      return true;
    }
    if (context.activePerspective !== "tenant") return true;
    const tenantId = context.currentTenantId;
    if (!tenantId) return false;
    if (collection === "tenantAccounts") {
      return item.tenantId === tenantId || (context.currentTenantOrg && item.tenantOrg === context.currentTenantOrg);
    }
    if (["allocations", "networkSecurityGroups", "instances", "vpcs", "infinibandPartitions", "nvLinkLogicalPartitions"].includes(collection)) return item.tenantId === tenantId;
    if (collection === "ipBlocks") return item.tenantId === tenantId;
    if (collection === "subnets") {
      const vpc = (data.vpcs || []).find((candidate) => candidate.id === item.vpcId);
      return vpc?.tenantId === tenantId;
    }
    if (collection === "vpcPrefixes") {
      const vpc = (data.vpcs || []).find((candidate) => candidate.id === item.vpcId);
      return item.tenantId ? item.tenantId === tenantId : vpc?.tenantId === tenantId;
    }
    if (collection === "sites") return !dualRole || tenantRelatedSiteIds(tenantId).has(item.id);
    if (collection === "trays") return false;
    if (["racks", "taskRuns", "activity"].includes(collection)) return !dualRole;
    if (collection === "instanceTypes") return !dualRole || tenantRelatedInstanceTypeIds(tenantId).has(item.id);
    if (collection === "sshKeyGroups") {
      if (!dualRole) return true;
      return item.tenantId === tenantId;
    }
    if (collection === "operatingSystems") {
      if (item.tenantId) return item.tenantId === tenantId;
      if (!dualRole) return true;
      const allowedSites = tenantRelatedSiteIds(tenantId);
      return (item.siteIds || []).some((siteId) => allowedSites.has(siteId));
    }
    if (collection === "expectedMachines") return canTargetMachineAtSite(item.siteId);
    if (collection === "machines") {
      const attachedInstance = item.instanceId
        ? (data.instances || []).find((instance) => instance.id === item.instanceId)
        : null;
      const ownAttachment = (item.tenantId === tenantId || attachedInstance?.tenantId === tenantId)
        && (!item.tenantId || item.tenantId === tenantId)
        && (!item.instanceId || attachedInstance?.tenantId === tenantId);
      if (ownAttachment) return true;
      return !item.tenantId && !item.instanceId
        && hasStatus(item.allocationStatus, ["unallocated"])
        && canTargetMachineAtSite(item.siteId);
    }
    if (collection === "repairs") {
      const machine = visibleItems("machines").find((candidate) => candidate.id === item.machineId);
      return Boolean(machine) && canTargetMachineAtSite(machine.siteId || item.siteId);
    }
    return item.tenantId === tenantId;
  };
  const redactMachineForPerspective = (item) => {
    if (!item || operatorContext().activePerspective !== "tenant") return item;
    const privilegedHealth = canTargetMachineAtSite(item.siteId);
    return {
      ...item,
      metadata: { serialNumber: "Not returned", bmcIp: "Not returned", powerState: item.metadata?.powerState || "Not returned" },
      health: privilegedHealth ? item.health : {
        status: "Unknown",
        source: "",
        observedAt: null,
        successes: [],
        alerts: [],
        alertCount: 0,
        summary: ""
      }
    };
  };
  const collectionResourceKind = {
    tenantAccounts: "tenant",
    allocations: "allocation",
    instanceTypes: "instanceType",
    instances: "instance",
    vpcs: "vpc",
    subnets: "subnet",
    vpcPrefixes: "vpcPrefix",
    infinibandPartitions: "infinibandPartition",
    nvLinkLogicalPartitions: "nvLinkLogicalPartition"
  };
  const visibleItems = (collection) => (data[collection] || [])
    .filter((item) => !resourceDeletionTombstones.has(resourceDetailKey(collectionResourceKind[collection], item.id)))
    .filter((item) => belongsToCurrentTenant(collection, item))
    .map((item) => collection === "machines" ? redactMachineForPerspective(item) : item);
  const byId = (collection, id) => visibleItems(collection).find((item) => item.id === id);
  const tenantName = (id) => {
    if (!id) return "Unallocated";
    return visibleItems("tenantAccounts").find((account) => account.tenantId === id || account.id === id)?.displayName || id;
  };
  const tenantCapabilitySummary = (account) => {
    const capability = account.targetedInstanceCreation;
    if (capability && capability.accountDefault !== null) {
      return `Account default ${capability.accountDefault ? "enabled" : "disabled"} · ${plural(capability.siteOverrides.length, "site override")}`;
    }
    return (account.siteCapabilities || []).length ? account.siteCapabilities.join(", ") : "Not returned";
  };
  const instanceTypeName = (id) => id ? byId("instanceTypes", id)?.name || id : "Unassigned";
  const vpcName = (id) => id ? byId("vpcs", id)?.name || id : "—";
  const infinibandPartitionName = (id) => id ? byId("infinibandPartitions", id)?.name || id : "—";
  const nvLinkPartitionName = (id) => id ? byId("nvLinkLogicalPartitions", id)?.name || id : "—";
  const osName = (id) => id ? byId("operatingSystems", id)?.name || id : "Not returned";
  const instanceOsName = (instance) => instance.operatingSystemId ? osName(instance.operatingSystemId) : instance.ipxeScript?.trim() ? "Custom iPXE" : "Not returned";
  const icon = (id, className = "icon icon-sm") => `<svg class="${className}" aria-hidden="true"><use href="#${id}"/></svg>`;
  const activeSite = () => state.activeSiteId === allSitesScope ? unavailableSite : byId("sites", state.activeSiteId) || unavailableSite;
  const itemSiteIds = (item) => [...new Set([item?.siteId, ...(item?.siteIds || [])].filter(Boolean))];
  const hasKnownSite = (item) => itemSiteIds(item).length > 0;
  const scoped = (collection, includeUnscoped = false) => {
    const items = visibleItems(collection);
    if (!state.activeSiteId || state.activeSiteId === allSitesScope) return items;
    return items.filter((item) => itemSiteIds(item).includes(state.activeSiteId)
      || ((includeUnscoped || (collection === "operatingSystems" && item.type === "iPXE")) && !hasKnownSite(item)));
  };
  const plural = (count, singular, pluralForm = `${singular}s`) => `${count} ${count === 1 ? singular : pluralForm}`;
  const normalizedStatus = (value) => String(value || "").trim().toLowerCase();
  const hasStatus = (value, choices) => choices.includes(normalizedStatus(value));
  const capabilityLabel = (value) => value === true ? "Enabled" : value === false ? "Disabled" : "Not returned";
  const mutationClient = runtime.nicoClient || runtime.client || null;
  const mutationKey = (resource, action) => `${resource}.${action}`;
  const canMutate = (resource, action, item = null) => {
    if (!mutationClient || deniedMutations.has(mutationKey(resource, action))) return false;
    if (mutationBusy && action !== "read") return false;
    const resourceCollections = {
      expectedMachine: "expectedMachines",
      ipBlock: "ipBlocks",
      operatingSystem: "operatingSystems",
      tenantAccount: "tenantAccounts",
      allocation: "allocations",
      instanceType: "instanceTypes",
      machineAssociation: "instanceTypes",
      instance: "instances",
      vpc: "vpcs",
      subnet: "subnets",
      vpcPrefix: "vpcPrefixes",
      infinibandPartition: "infinibandPartitions",
      nvLinkLogicalPartition: "nvLinkLogicalPartitions"
    };
    const itemRequired = action !== "read" && (action !== "create" || resource === "machineAssociation");
    if (itemRequired && (!item?.id || byId(resourceCollections[resource], item.id)?.id !== item.id)) return false;
    if (item?.id && action !== "read") {
      const providerKinds = {
        tenantAccount: "tenant",
        allocation: "allocation",
        instanceType: "instanceType",
        machineAssociation: "instanceType",
        vpc: "vpc",
        subnet: "subnet",
        vpcPrefix: "vpcPrefix",
        infinibandPartition: "infinibandPartition",
        nvLinkLogicalPartition: "nvLinkLogicalPartition"
      };
      const providerKind = providerKinds[resource];
      const providerBusy = providerKind && providerPollGenerations.has(resourceDetailKey(providerKind, item.id));
      const instanceBusy = resource === "instance" && instancePollGenerations.has(item.id);
      const associationBusy = ["instanceType", "machineAssociation"].includes(resource)
        && associationPollGenerations.has(item.id);
      if (providerBusy || instanceBusy || associationBusy) return false;
    }
    const context = operatorContext();
    if (resource === "expectedMachine") {
      if (action !== "create") return false;
      return canCreateExpectedMachineAtSite(item?.siteId || activeSite().id);
    }
    if (resource === "ipBlock") {
      return action === "create" && context.activePerspective === "provider" && context.providerAdmin;
    }
    if (resource === "operatingSystem") {
      return action === "create" && context.activePerspective === "tenant" && context.tenantAdmin;
    }
    if (resource === "tenantAccount") {
      if (action === "accept") return context.activePerspective === "tenant" && context.tenantAdmin
        && hasStatus(item?.status, ["invited"]) && belongsToCurrentTenant("tenantAccounts", item);
      if (action === "create") return context.activePerspective === "provider" && context.providerAdmin;
      if (action === "delete") return context.activePerspective === "provider" && context.providerAdmin;
      return context.activePerspective === "provider" && context.providerAdmin
        && hasStatus(item.status, ["invited", "ready", "error"]);
    }
    if (resource === "allocation") {
      if (action === "create") return context.activePerspective === "provider" && context.providerAdmin;
      if (action === "delete") return context.activePerspective === "provider" && context.providerAdmin;
      return context.activePerspective === "provider" && context.providerAdmin
        && hasStatus(item.status, ["registered"]);
    }
    if (resource === "instanceType") {
      if (action === "create") return context.activePerspective === "provider" && context.providerAdmin;
      if (action === "delete") return context.activePerspective === "provider" && context.providerAdmin;
      return context.activePerspective === "provider" && context.providerAdmin
        && hasStatus(item.status, ["ready"]);
    }
    if (resource === "machineAssociation") {
      if (action === "read") return context.activePerspective === "provider" && context.providerAdmin;
      if (action === "delete") return context.activePerspective === "provider" && context.providerAdmin;
      return context.activePerspective === "provider" && context.providerAdmin
        && hasStatus(item.status, ["ready"]);
    }
    if (resource === "instance") {
      return context.activePerspective === "tenant" && context.tenantAdmin
        && (action === "create" || (belongsToCurrentTenant("instances", item)
          && !hasStatus(item.status, ["terminating", "terminated"])));
    }
    const tenantCollections = {
      vpc: "vpcs",
      subnet: "subnets",
      vpcPrefix: "vpcPrefixes",
      infinibandPartition: "infinibandPartitions",
      nvLinkLogicalPartition: "nvLinkLogicalPartitions"
    };
    if (tenantCollections[resource]) {
      if (context.activePerspective !== "tenant" || !context.tenantAdmin) return false;
      if (action === "create") {
        if (["vpc", "infinibandPartition"].includes(resource)) return tenantAllocationSiteOptions().length > 0;
        if (resource === "nvLinkLogicalPartition") {
          return tenantAssociatedSiteOptions().some((option) => byId("sites", option.value)?.capabilities?.nvLinkPartition === true);
        }
        return true;
      }
      if (!item || !belongsToCurrentTenant(tenantCollections[resource], item)) return false;
      if (action === "delete") return !hasStatus(item.status, ["deleting"]);
      if (action === "convert" && resource === "vpc") {
        return tenantAssociatedSiteIds().has(item.siteId) && hasStatus(item.status, ["ready", "error"]);
      }
      if (action === "update" && ["vpc", "infinibandPartition"].includes(resource)
        && !tenantAllocationSiteIds().has(item.siteId)) return false;
      return hasStatus(item.status, ["ready", "error"]);
    }
    return false;
  };
  const currentTenantAccountForSite = (siteId) => {
    const context = operatorContext();
    const site = byId("sites", siteId);
    return visibleItems("tenantAccounts").find((account) => account.tenantId === context.currentTenantId
      && (!site?.infrastructureProviderId || !account.infrastructureProviderId || account.infrastructureProviderId === site.infrastructureProviderId));
  };
  const canTargetMachineAtSite = (siteId) => {
    const account = currentTenantAccountForSite(siteId);
    return account?.status === "Ready" && effectiveTargetedInstanceCreation(account, siteId) === true;
  };
  const canCreateExpectedMachineAtSite = (siteId) => {
    const context = operatorContext();
    if (context.activePerspective === "provider") return context.providerAdmin;
    return context.activePerspective === "tenant" && context.tenantAdmin
      && Boolean(siteId) && canTargetMachineAtSite(siteId);
  };
  const hardware = browserWindow?.NICO_HARDWARE?.createController({
    client: mutationClient,
    getContext: () => ({ operator: operatorContext(), site: activeSite(), targeted: canTargetMachineAtSite(activeSite().id) }),
    setBusy: (value) => { mutationBusy = value; },
    pollInterval: runtime.hardwarePollIntervalMs || 3000,
    getMachineHref: () => routes.formatHash(pageRoute("machines")),
    onRouteChange: ({ resource, id }) => {
      if (state.view !== "hardware") return;
      writeRoute({ ...pageRoute("hardware"), hardwareResource: resource, id });
    }
  });
  const workflowButton = (label, workflow, options = {}) => `<button class="${options.className || "button"}" data-workflow-action="${escapeHTML(workflow)}"${options.id ? ` data-resource-id="${escapeHTML(options.id)}"` : ""}${options.secondaryId ? ` data-secondary-id="${escapeHTML(options.secondaryId)}"` : ""}${options.iconOnly ? ` aria-label="${escapeHTML(label)}" title="${escapeHTML(label)}"` : ""}>${options.icon ? icon(options.icon) : ""}${options.iconOnly ? "" : escapeHTML(label)}</button>`;
  const isMachineTargetCandidate = (machine) => machine.allocationStatus !== "Allocated" && !machine.instanceId
    && hasStatus(machine.status, ["ready", "maintenance"]);
  const machineRequiresUnhealthyOverride = (machine) => machine?.isUsableByTenant !== true
    || machine?.health?.status !== "Healthy"
    || Number(machine?.health?.alertCount || 0) > 0;
  const targetedMachineOption = (machine) => ({
    value: machine.id,
    label: `${machine.displayName || machine.hostname || machine.controllerMachineId || machine.id} · ${instanceTypeName(machine.instanceTypeId)} · ${machine.status}/${machine.health.status}${machineRequiresUnhealthyOverride(machine) ? " · override required" : ""}`
  });
  const isMachineAvailable = (machine) => machine.allocationStatus !== "Allocated"
    && machine.isUsableByTenant !== false
    && hasStatus(machine.status, ["ready", "registered", "available"]);
  const instanceTypeCapacityStats = (instanceType) => {
    const tenantPerspective = operatorContext().activePerspective === "tenant";
    if (tenantPerspective && instanceType?.allocationStats?.source === "api") return instanceType.allocationStats;
    const machines = visibleItems("machines").filter((machine) => machine.instanceTypeId === instanceType?.id);
    const allocatedMachines = machines.filter((machine) => machine.allocationStatus === "Allocated").length;
    return {
      source: tenantPerspective ? "tenant-visible-machines" : "provider-visible-machines",
      matchedMachines: machines.length,
      allocatedMachines,
      unallocatedMachines: machines.length - allocatedMachines,
      collectionComplete: !(data.loadWarnings || []).some((warning) => warning.resource === "machines")
    };
  };
  const mutationAggregatesConverged = (kind) => {
    const collectionComplete = (resource) => !(data.loadWarnings || []).some((warning) => warning.resource === resource);
    if (kind === "instance" && collectionComplete("instances")) {
      const apiTotal = data.tenantStats?.instance?.total;
      if (apiTotal !== null && apiTotal !== undefined && Number(apiTotal) !== visibleItems("instances").length) return false;
    }
    if (kind === "vpc" && collectionComplete("vpcs")) {
      const apiTotal = data.tenantStats?.vpc?.total;
      if (apiTotal !== null && apiTotal !== undefined && Number(apiTotal) !== visibleItems("vpcs").length) return false;
    }
    if (kind === "subnet" && collectionComplete("subnets")) {
      const apiTotal = data.tenantStats?.subnet?.total;
      if (apiTotal !== null && apiTotal !== undefined && Number(apiTotal) !== visibleItems("subnets").length) return false;
    }
    if (kind === "tenant" && operatorContext().activePerspective === "tenant" && collectionComplete("tenantAccounts")) {
      const apiTotal = data.tenantStats?.tenantAccount?.total;
      if (apiTotal !== null && apiTotal !== undefined && Number(apiTotal) !== visibleItems("tenantAccounts").length) return false;
    }
    if (kind === "allocation" && collectionComplete("allocations")) {
      const allocations = visibleItems("allocations");
      for (const account of visibleItems("tenantAccounts")) {
        if (account.allocationCount === null || account.allocationCount === undefined) continue;
        const loaded = allocations.filter((allocation) => allocation.tenantId === account.tenantId
          && (!account.infrastructureProviderId || !allocation.infrastructureProviderId
            || allocation.infrastructureProviderId === account.infrastructureProviderId)).length;
        if (loaded !== Number(account.allocationCount)) return false;
      }
    }
    return true;
  };
  let kubernetesStatus = data.kubernetesStatus || {
    enabled: runtime.dataMode === "mock" || data.kubernetesComponents.length > 0,
    available: runtime.dataMode === "mock" || data.kubernetesComponents.length > 0,
    complete: true,
    podsAvailable: true,
    error: ""
  };

  function escapeHTML(value) {
    return String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#039;");
  }

  function relativeTime(value) {
    if (!value || Number.isNaN(new Date(value).getTime())) return "Not returned";
    const seconds = Math.max(0, Math.round((new Date(data.generatedAt) - new Date(value)) / 1000));
    if (seconds < 60) return `${seconds}s ago`;
    if (seconds < 3600) return `${Math.round(seconds / 60)}m ago`;
    if (seconds < 86400) return `${Math.round(seconds / 3600)}h ago`;
    return `${Math.round(seconds / 86400)}d ago`;
  }

  function badgeClass(status) {
    const normalized = String(status).toLowerCase();
    if (["ready", "registered", "completed", "healthy", "current"].includes(normalized)) return "success";
    if (["pending", "paused", "registering", "provisioning", "running", "updating", "validating", "repairing"].includes(normalized)) return "warning";
    if (["error", "failed", "completedwithfailures", "degraded", "unavailable", "awaitingrelease", "expiressoon"].includes(normalized)) return "danger";
    if (["unknown", "notready", "not ready"].includes(normalized)) return "warning";
    if (["allocated", "configuring", "rebooting"].includes(normalized)) return "info";
    return "";
  }

  function statusBadge(status) {
    return `<span class="badge ${badgeClass(status)}">${escapeHTML(status)}</span>`;
  }

  const pageDocumentation = Object.freeze({
    onboarding: [["apiGettingStarted", "REST onboarding"], ["ingestingHosts", "Day 0 host guide"]],
    overview: [["resourceOverview", "Resource model"]],
    platform: [["quickStartPods", "Platform checks"]],
    sites: [["siteApi", "Site API"]],
    machines: [["machineApi", "Machine API"], ["ingestingHosts", "Host ingestion"]],
    tenants: [["tenantManagement", "Tenant lifecycle"]],
    instances: [["instanceApi", "Instance API"]],
    network: [["exampleWorkflows", "Network workflows"]],
    configuration: [["resourceOverview", "Resource reference"]]
  });
  const drawerDocumentation = Object.freeze({
    component: [["quickStartPods", "Platform checks"]],
    site: [["siteApi", "Site API"]],
    machine: [["machineApi", "Machine API"]],
    tenant: [["tenantAccountApi", "Tenant Account API"]],
    allocation: [["allocationApi", "Allocation API"]],
    instanceType: [["instanceTypeApi", "Instance Type API"]],
    instance: [["instanceApi", "Instance API"]],
    vpc: [["vpcApi", "VPC API"]],
    subnet: [["subnetApi", "Subnet API"]],
    vpcPrefix: [["vpcPrefixApi", "VPC Prefix API"]],
    infinibandPartition: [["infiniBandPartitionApi", "InfiniBand Partition API"]],
    nvLinkLogicalPartition: [["nvLinkLogicalPartitionApi", "NVLink Partition API"]],
    os: [["operatingSystemApi", "Operating System API"]],
    ssh: [["sshKeyGroupApi", "SSH Key Group API"]],
    credential: [["authentication", "Authentication guide"]]
  });
  const mutationDocumentation = Object.freeze({
    expectedMachine: [["expectedMachineApi", "Expected Machine API"]],
    ipBlock: [["ipBlockApi", "IP Block API"]],
    operatingSystem: [["operatingSystemApi", "Operating System API"]],
    tenantAccount: [["tenantAccountApi", "Tenant Account API"]],
    allocation: [["allocationApi", "Allocation API"]],
    machineAssociation: [["instanceTypeApi", "Machine association API"]],
    instanceType: [["instanceTypeApi", "Instance Type API"]],
    instance: [["instanceApi", "Instance API"]],
    vpcPrefix: [["vpcPrefixApi", "VPC Prefix API"]],
    infinibandPartition: [["infiniBandPartitionApi", "InfiniBand Partition API"]],
    nvLinkLogicalPartition: [["nvLinkLogicalPartitionApi", "NVLink Partition API"]],
    subnet: [["subnetApi", "Subnet API"]],
    vpc: [["vpcApi", "VPC API"]]
  });
  const workflowDocumentation = Object.freeze({
    "create-ip-block": [["createIPBlock", "Create IP Block API"]],
    "create-expected-machine": [["createExpectedMachine", "Create Expected Machine API"]],
    "create-tenant-account": [["createTenantAccount", "Create Tenant Account API"]],
    "accept-tenant-account": [["acceptTenantAccount", "Accept Tenant Account API"]],
    "create-instance-type": [["createInstanceType", "Create Instance Type API"]],
    "associate-machines": [["createMachineAssociation", "Machine association API"]],
    "create-allocation": [["createAllocation", "Create Allocation API"]],
    "create-compute-allocation": [["createAllocation", "Create Allocation API"]],
    "create-network-allocation": [["createAllocation", "Create Allocation API"]],
    "create-vpc": [["createVPC", "Create VPC API"]],
    "create-address-space": [["createVPCPrefix", "Create VPC Prefix API"], ["createSubnet", "Create Subnet API"]],
    "create-infiniband-partition": [["createInfiniBandPartition", "Create InfiniBand Partition API"]],
    "create-nvlink-logical-partition": [["createNVLinkLogicalPartition", "Create NVLink Partition API"]],
    "create-operating-system": [["createOperatingSystem", "Create Operating System API"]],
    "create-instance": [["createInstance", "Create Instance API"]]
  });

  function documentationLink(key, label, className = "") {
    const href = officialNICoDocumentationURL(key);
    if (!href) return "";
    const classes = ["documentation-link", className].filter(Boolean).join(" ");
    return `<a class="${escapeHTML(classes)}" href="${escapeHTML(href)}" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer" data-doc-link data-doc-key="${escapeHTML(key)}" aria-label="${escapeHTML(`${label}, official NICo documentation (opens in a new tab)`)}"><span>${escapeHTML(label)}</span><span class="documentation-link-external" aria-hidden="true">↗</span></a>`;
  }

  function documentationLinks(entries, className = "") {
    const links = (entries || []).map(([key, label]) => documentationLink(key, label)).filter(Boolean).join("");
    return links ? `<div class="documentation-links${className ? ` ${escapeHTML(className)}` : ""}">${links}</div>` : "";
  }

  function documentationForWorkflow(workflow, resource) {
    return workflowDocumentation[workflow] || mutationDocumentation[resource] || [];
  }

  function pageHeader(title, description, actionLabel, actionIcon = "i-plus", actionWorkflow = "") {
    const showAction = actionLabel && (actionWorkflow || runtime.dataMode === "mock");
    return `
      <div class="breadcrumb"><span>NICo</span>${icon("i-chevron")}<span>${escapeHTML(title)}</span></div>
      <div class="page-head">
        <div><h1 class="page-title">${escapeHTML(title)}</h1><p class="page-description">${description}</p></div>
        <div class="page-actions">
          <button class="button button-ghost" data-refresh>${icon("i-refresh")}Refresh</button>
          ${documentationLinks(pageDocumentation[state.view] || [], "documentation-links-page")}
          ${showAction ? `<button class="button button-primary" ${actionWorkflow ? `data-workflow-action="${escapeHTML(actionWorkflow)}"` : `data-demo-action="${escapeHTML(actionLabel)}"`}>${icon(actionIcon)}${escapeHTML(actionLabel)}</button>` : ""}
        </div>
      </div>`;
  }

  function metric(label, value, foot, kind = "", iconId = "i-grid") {
    return `<article class="metric-card">
      <div class="metric-top"><span>${escapeHTML(label)}</span><span class="metric-icon ${kind}">${icon(iconId, "icon")}</span></div>
      <div class="metric-value">${escapeHTML(value)}</div><div class="metric-foot">${foot}</div>
    </article>`;
  }

  function panel(title, subtitle, body, action = "") {
    const visibleAction = runtime.dataMode !== "mock" && action.includes("data-demo-action") ? "" : action;
    return `<section class="panel">
      <div class="panel-head"><h2 class="panel-title">${escapeHTML(title)}${subtitle ? `<span class="panel-subtitle">${escapeHTML(subtitle)}</span>` : ""}</h2>${visibleAction}</div>
      ${body}
    </section>`;
  }

  function table(headers, rows, label, emptyMessage = `No ${sourceLabel} records match the current scope and filters.`) {
    return `<div class="table-wrap"><table aria-label="${escapeHTML(label)}">
      <thead><tr>${headers.map((header) => `<th>${escapeHTML(header)}</th>`).join("")}</tr></thead>
      <tbody>${rows.length
        ? rows.map((row) => `<tr ${row.attrs || ""}>${row.cells.map((cell) => `<td>${cell}</td>`).join("")}</tr>`).join("")
        : `<tr class="empty-row"><td colspan="${headers.length}">${escapeHTML(emptyMessage)}</td></tr>`}</tbody>
    </table></div>`;
  }

  function resourceTitle(primary, secondary, title = "") {
    return `<div class="table-primary"${title ? ` title="${escapeHTML(title)}"` : ""}>${escapeHTML(primary)}</div>${secondary ? `<div class="table-secondary mono">${escapeHTML(secondary)}</div>` : ""}`;
  }

  function detailAttributes(kind, id) {
    return `data-detail-kind="${escapeHTML(kind)}" data-detail-id="${escapeHTML(id)}" data-resource-kind="${escapeHTML(kind)}" data-resource-id="${escapeHTML(id)}" tabindex="0"`;
  }

  const resourceLabels = Object.freeze({
    nicoApi: "NICo API",
    serviceAccount: "NICo organization context",
    currentProvider: "Provider authorization context",
    currentTenant: "Tenant authorization context",
    sites: "Sites",
    tenantAccounts: "Tenant accounts",
    allocations: "Allocations",
    ipBlocks: "IP blocks",
    networkSecurityGroups: "Network security groups",
    vpcs: "VPCs",
    subnets: "Subnets",
    vpcPrefixes: "VPC prefixes",
    infinibandPartitions: "InfiniBand partitions",
    nvLinkLogicalPartitions: "NVLink logical partitions",
    instanceTypes: "Instance types",
    instances: "Instances",
    operatingSystems: "Operating systems",
    expectedMachines: "Expected machines",
    machines: "Machines",
    racks: "Racks",
    taskRuns: "Task runs",
    sshKeyGroups: "SSH key groups",
    activity: "Audit activity",
    kubernetesComponents: "Kubernetes workloads"
  });

  function visibleLoadWarnings() {
    const siteId = state.activeSiteId === allSitesScope ? "" : state.activeSiteId;
    const visibleSiteIds = new Set(visibleItems("sites").map((site) => site.id));
    return scopeLoadWarnings(data.loadWarnings, siteId)
      .filter((warning) => operatorContext().activePerspective !== "tenant" || !warning.siteId || visibleSiteIds.has(warning.siteId));
  }

  function displayState(resource, count, siteId = state.activeSiteId === allSitesScope ? "" : state.activeSiteId) {
    if ((resource === "activity" && data.activityLoading) || (resource === "kubernetesComponents" && data.kubernetesStatus?.loading)) return { state: "loading", label: "Loading" };
    return collectionDisplayState(data.loadWarnings, resource, count, siteId);
  }

  function displayCount(resource, count, siteId) {
    return displayState(resource, count, siteId).label;
  }

  function emptyCollectionMessage(resource, emptyMessage, unavailableMessage, siteId) {
    const status = displayState(resource, 0, siteId).state;
    return status === "unavailable" ? unavailableMessage : emptyMessage;
  }

  function collectionSummary(collection, completeSummary) {
    if (collection.state === "unavailable") return "Collection unavailable";
    if (collection.state === "partial") return `${collection.label} records returned · partial collection`;
    return completeSummary || `${collection.label} records returned`;
  }

  function warningCountSummary(warnings) {
    const skipped = warnings.filter((warning) => warning.dependency).length;
    const failed = warnings.length - skipped;
    return [
      failed ? plural(failed, "failed request") : "",
      skipped ? plural(skipped, "dependent collection not attempted", "dependent collections not attempted") : ""
    ].filter(Boolean).join(" · ") || "No failed requests";
  }

  function loadWarningDetails(warnings) {
    return warnings.map((warning) => {
      const site = warning.siteId ? byId("sites", warning.siteId) : null;
      const scope = site ? ` for ${site.name}` : warning.siteId ? ` for site ${warning.siteId}` : "";
      const subresource = warning.subresource ? ` (${warning.subresource})` : "";
      const status = warning.status ? `HTTP ${warning.status}` : "request failed";
      const partial = warning.partialCount ? ` ${warning.partialCount} records from completed pages are shown; page ${warning.failedPage} is unavailable.` : "";
      return `<li><strong>${escapeHTML(resourceLabels[warning.resource] || warning.resource)}${escapeHTML(subresource)}${escapeHTML(scope)}</strong> — ${escapeHTML(status)}: ${escapeHTML(warning.message || "No error detail was returned")}${escapeHTML(partial)}</li>`;
    }).join("");
  }

  function renderLoadWarningNotice(warnings, allWarnings) {
    if (!warnings.length) return "";
    const scopeSummary = allWarnings.length > warnings.length
      ? `${warningCountSummary(warnings)} for this site · ${warningCountSummary(allWarnings)} overall.`
      : `${warningCountSummary(warnings)} for the selected scope.`;
    return `<div class="notice notice-warning collection-warning">${icon("i-alert")}<div><strong>Partial health or inventory data for the selected scope.</strong><div>${escapeHTML(scopeSummary)} Available ${sourceLabel} collections remain visible; unavailable collections were not replaced with zero.</div><ul>${loadWarningDetails(warnings)}</ul></div></div>`;
  }

  function renderLoadWarning() {
    const warnings = visibleLoadWarnings();
    if (state.view !== "hardware") return renderLoadWarningNotice(warnings, data.loadWarnings || []);

    // These collections do not supply the hardware workspace. Keep failures in
    // site discovery, authorization, and hardware inventory visible by default,
    // including newly introduced resources until their relevance is known.
    const otherResources = new Set([
      "allocations", "ipBlocks", "networkSecurityGroups", "vpcs", "subnets", "vpcPrefixes",
      "infinibandPartitions", "nvLinkLogicalPartitions", "instanceTypes", "instances",
      "operatingSystems", "sshKeyGroups", "activity", "kubernetesComponents", "tenantStats"
    ]);
    const relevant = warnings.filter((warning) => !otherResources.has(warning.resource));
    const other = warnings.filter((warning) => otherResources.has(warning.resource));
    const disclosure = other.length
      ? `<details class="other-service-issues"><summary>Other service issues (${other.length})</summary><div><p>Other collections have loading issues. Available records remain visible.</p><ul>${loadWarningDetails(other)}</ul></div></details>`
      : "";
    return `${renderLoadWarningNotice(relevant, relevant)}${disclosure}`;
  }

  function renderNavigation() {
    const selectedSite = activeSite();
    const context = operatorContext();
    const sites = visibleItems("sites");
    const showAggregateScope = aggregateScopeAvailable || sites.length === 0 || state.activeSiteId === allSitesScope;
    const siteMachines = scoped("machines");
    const siteInstances = scoped("instances");
    const siteRuns = scoped("taskRuns");
    const warningSiteId = selectedSiteId();
    const kubernetesAttention = data.kubernetesComponents.filter((component) => ["Degraded", "Progressing"].includes(component.state)).length;
    const kubernetesNavigationCount = kubernetesStatus.available ? String(kubernetesAttention) : "—";
    const siteConnection = selectedSite.isOnline === true ? "Online" : selectedSite.isOnline === false ? "Offline" : "connection not returned";
    const siteObservation = selectedSite.lastSeenAt
      ? `last seen ${relativeTime(selectedSite.lastSeenAt)}`
      : selectedSite.updatedAt ? `record updated ${relativeTime(selectedSite.updatedAt)}` : "observation not returned";
    const nav = [
      ["Explore", [["software-stack", "i-grid", "Software stack", ""]]],
      ["Operate", [
        ["onboarding", "i-activity", "Guided onboarding", ""],
        ["overview", "i-grid", "Overview", ""],
        ["platform", "i-settings", "Kubernetes", kubernetesNavigationCount],
        ["sites", "i-network", "Sites", displayCount("sites", sites.length, "")],
        ["instances", "i-terminal", "Instances", context.activePerspective === "provider" ? "" : displayCount("instances", siteInstances.length)],
        ["operations", "i-activity", "Operations", operationNavigationCount(siteRuns, data.loadWarnings, warningSiteId).label]
      ]],
      ["Manage", [
        ["machines", "i-server", "Infrastructure", infrastructureCount(infrastructureMachines().length)],
        ["tenants", "i-users", "Tenants", displayCount("tenantAccounts", visibleItems("tenantAccounts").length, "")],
        ["network", "i-network", "Network", displayCount("vpcs", scoped("vpcs").length)]
      ]],
      ["Configure", [
        ["configuration", "i-settings", "Configuration", ""]
      ]]
    ];

    document.querySelector(".sidebar").innerHTML = `
      <div class="site-card">
        <div class="operator-context" data-testid="operator-role">
          <span class="site-label">Operator view</span>
          ${context.availablePerspectives.length > 1
            ? `<select class="operator-perspective" aria-label="Operator view"${mutationBusy ? " disabled" : ""}>${context.availablePerspectives.map((perspective) => `<option value="${perspective}" ${context.activePerspective === perspective ? "selected" : ""}>${perspective === "provider" ? (context.providerAdmin ? "Provider admin" : "Provider viewer") : "Tenant admin"}</option>`).join("")}</select>`
            : `<strong>${context.activePerspective === "provider" ? (context.providerAdmin ? "Provider admin" : "Provider viewer") : context.activePerspective === "tenant" ? "Tenant admin" : "Read only"}</strong>`}
        </div>
        <label class="site-label" for="inventory-site-scope">${state.activeSiteId === allSitesScope ? "Inventory scope" : "Active site"}</label>
        <div class="site-select-row"><select id="inventory-site-scope" class="site-select" aria-label="Inventory site scope" ${sites.length + (showAggregateScope ? 1 : 0) > 1 ? "" : "disabled"}>
          ${showAggregateScope ? `<option value="${allSitesScope}" ${state.activeSiteId === allSitesScope ? "selected" : ""}>All returned site scopes${unknownSiteIds.length && context.activePerspective !== "tenant" ? ` · ${unknownSiteIds.length} unknown` : ""}</option>` : ""}
          ${sites.map((site) => `<option value="${escapeHTML(site.id)}" ${site.id === selectedSite.id ? "selected" : ""}>${escapeHTML(site.name)}${site.location.city && site.location.city !== "—" ? ` · ${escapeHTML(site.location.city)}` : ""}</option>`).join("")}
        </select></div>
        <div class="site-meta"><span class="site-status-dot${selectedSite.isOnline === true ? " is-online" : ""}" aria-hidden="true"></span><div><div>${escapeHTML(selectedSite.status)}${selectedSite.id ? ` · ${escapeHTML(siteConnection)}` : " · aggregated, not a site"}</div>${selectedSite.id ? `<div class="site-updated">${escapeHTML(siteObservation.replace(/^record updated /, "Updated "))}</div>` : ""}</div></div>
      </div>
      ${nav.map(([section, items]) => `
        <div class="nav-section-label">${section}</div>
        ${items.map(([view, iconId, label, count]) => `<button class="nav-item ${(state.view === view || view === "machines" && state.view === "hardware") ? "active" : ""}" data-view="${view}">
          ${icon(iconId, "icon")}<span class="label">${label}</span>${count !== "" ? `<span class="nav-badge">${count}</span>` : ""}
        </button>`).join("")}`).join("")}
      <div class="sidebar-footer">NICo REST API<br/>${runtime.dataMode === "mock" ? "Explicit mock-data mode" : mutationClient ? "Live authorized workflows" : "Live read-only inventory"}</div>`;
  }

  let bulkRunning = false;
  const bulkJournals = new Map();
  function bulkKey() {
    const context = operatorContext();
    return `nico-onboarding-bulk-v1:${JSON.stringify([mutationClient?.basePath, mutationClient?.organization, context.currentProviderId, context.currentTenantId, selectedSiteId()])}`;
  }
  function bulkJournal() {
    const key = bulkKey();
    if (!bulkJournals.has(key)) {
      const saved = browserWindow.localStorage.getItem(key);
      const journal = saved ? JSON.parse(saved) : { steps: {} };
      if (!journal.steps || typeof journal.steps !== "object" || Array.isArray(journal.steps)) throw new Error("Saved setup progress could not be read. Review existing resources before clearing browser storage.");
      bulkJournals.set(key, journal);
    }
    return bulkJournals.get(key);
  }
  function bulkBlocker() {
    if (!mutationClient || runtime.dataMode === "mock") return "Connect to a live NICo API to prepare resources.";
    if (mutationBusy || hardware?.isBusy() || providerPollGenerations.size || instancePollGenerations.size || associationPollGenerations.size) return "Wait for the current NICo operation to finish.";
    try {
      bulkJournal();
      globalThis.NICO_ONBOARDING_BULK.preflight(data, operatorContext(), selectedSiteId());
      return "";
    } catch (error) { return error.message; }
  }
  function renderBulkOnboarding() {
    const blocker = bulkBlocker();
    let journal;
    try { journal = bulkJournal(); } catch { journal = { steps: {} }; }
    const steps = Object.values(journal.steps).filter((step) => step.label);
    const paused = !bulkRunning && !journal.complete && !journal.error && !journal.waitingForCapacity && steps.length > 0;
    const stepState = (step) => paused && ["Waiting", "Checking earlier request", "Creating", "Associating", "Accepting invitation", "Pending"].includes(step.state)
      ? "Paused" : step.state || "Pending";
    return `<section class="onboarding-bulk" aria-labelledby="bulk-onboarding-title" aria-busy="${bulkRunning}">
      <div class="onboarding-bulk-heading"><div><h2 id="bulk-onboarding-title">Prepare instance resources</h2>
        <p>Create missing prerequisites for one instance at this site and reuse compatible resources for <strong>${escapeHTML(operatorContext().currentTenantOrg || "the current tenant")}</strong>.</p></div>
        <button class="button button-primary" data-bulk-onboarding ${blocker ? 'disabled aria-describedby="bulk-onboarding-blocker"' : ""}>${bulkRunning ? "Preparing resources…" : journal.error ? "Retry setup" : journal.waitingForCapacity ? "Check capacity" : journal.complete ? "Check prerequisites" : paused ? "Resume setup" : "Create prerequisites"}</button></div>
      <p>Includes the tenant relationship, Instance Type, machine association, compute and network allocations, IP Blocks, VPC, address space, and Operating System. New resources use the demo defaults below; the default OS boots the host’s installed disk. The final instance launch remains a separate step.</p>
      ${blocker && !bulkRunning ? `<p class="notice notice-warning" id="bulk-onboarding-blocker"><strong>Setup unavailable.</strong> ${escapeHTML(blocker)}</p>` : ""}
      ${bulkRunning ? `<p class="form-note" role="status">${steps.length ? "Preparing resources and checking their status…" : "Checking current site resources…"}</p>` : ""}
      ${journal.waitingForCapacity && !bulkRunning ? `<p class="notice notice-warning" role="status" data-bulk-capacity>${escapeHTML(journal.waitingForCapacity)}</p>` : ""}
      ${paused ? `<p class="form-note" data-bulk-paused>Setup is paused. Resume setup will check saved progress and continue; no requests are running.</p>` : ""}
      ${steps.length ? `<ol class="onboarding-bulk-progress" aria-label="Resource setup progress">${steps.map((step) => `<li><span>${escapeHTML(step.label)}${step.name ? `<small>${escapeHTML(step.name)}</small>` : ""}</span><strong>${escapeHTML(stepState(step))}</strong></li>`).join("")}</ol>` : ""}
      ${journal.unresolvedRequests?.length ? `<p class="form-note" data-bulk-recovery-note>Using existing ready resources. The outcome of the earlier request (${journal.unresolvedRequests.map((request) => escapeHTML(request.name)).join(", ")}) remains unconfirmed; it has not been submitted again.</p>` : ""}
      <div aria-live="polite">${journal.error ? `<p class="form-error" role="alert">${escapeHTML(journal.error)} Accepted resources are preserved.</p>` : ""}
      ${journal.complete && !bulkRunning ? `<p>Prerequisites prepared. Launch an instance with these resources; every field is still editable.</p><button class="button button-primary" data-bulk-launch ${blocker ? "disabled" : ""}>Launch prepared instance</button>` : ""}</div>
    </section>`;
  }
  async function runBulkOnboarding() {
    const blocker = bulkBlocker();
    if (blocker) { showToast("Setup unavailable", blocker); return; }
    const key = bulkKey();
    const journal = bulkJournal();
    const context = operatorContext();
    const siteId = selectedSiteId();
    const execute = async (lock) => {
      if (lock === null) { showToast("Setup already running", "Another tab is preparing these resources."); return; }
      // Reload the journal after acquiring the cross-tab lock.
      bulkJournals.delete(key);
      Object.assign(journal, bulkJournal());
      bulkJournals.set(key, journal);
      bulkRunning = true;
      mutationBusy = true;
      renderCurrentView({ preserveDrawer: true });
      try {
        await globalThis.NICO_ONBOARDING_BULK.run({
          client: mutationClient, data, context, siteId, journal,
          describeError: mutationErrorMessage,
          refresh: () => refreshResources({ fresh: true }),
          save: (value) => browserWindow.localStorage.setItem(key, JSON.stringify(value)),
          onProgress: () => { if (state.view === "onboarding") renderCurrentView({ preserveDrawer: true }); },
          intervalMs: runtime.instancePollIntervalMs || 1500,
          maxAttempts: runtime.instancePollMaxAttempts || 80
        });
      } catch (error) {
        journal.error ||= error.message;
        showToast("Setup needs attention", journal.error);
      } finally {
        bulkRunning = false;
        mutationBusy = false;
        renderCurrentView({ preserveDrawer: true });
      }
    };
    try {
      if (browserWindow.navigator?.locks) await browserWindow.navigator.locks.request(key, { ifAvailable: true }, execute);
      else await execute(undefined);
    } catch (error) { showToast("Setup unavailable", error.message); }
  }
  async function launchBulkInstance() {
    if (bulkBlocker()) return;
    const journal = bulkJournal();
    if (!journal.complete || !journal.selection) return;
    onboardingCreated.clear();
    Object.entries(journal.selection).forEach(([collection, id]) => onboardingCreated.set(collection, id));
    state.operatorPerspective = "tenant";
    writeRoute(pageRoute());
    applyRoute();
    await openWorkflowDialog("create-instance");
  }

  function sshKeyGroupPicker(siteId) {
    const groups = visibleItems("sshKeyGroups").filter((g) => itemSiteIds(g).includes(siteId) && hasStatus(g.status, ["ready", "synced"]));
    return `<fieldset class="form-field form-field-wide" data-ssh-key-picker><legend>SSH key groups</legend>${groups.length ? groups.map((g) => `<label class="form-check"><input type="checkbox" name="selectedSSHKeyGroups" value="${escapeHTML(g.id)}"><span>${escapeHTML(g.name)}</span></label>`).join("") : '<p class="form-note">No synced SSH key groups at this site. Register a public key and site-associated key group before launch, or supply your own guest access through cloud-init.</p>'}</fieldset>`;
  }

  function renderOnboarding() {
    const context = operatorContext();
    const site = activeSite();
    const siteId = site.id;
    const hasProviderPerspective = context.availablePerspectives.includes("provider");
    const providerSiteItems = (collection) => (hasProviderPerspective ? (data[collection] || []) : scoped(collection))
      .filter((item) => !siteId || itemSiteIds(item).includes(siteId));
    const expectedMachines = providerSiteItems("expectedMachines");
    const rootIPBlocks = providerSiteItems("ipBlocks").filter((block) => block.isRoot === true);
    const readyRootIPBlocks = rootIPBlocks.filter((block) => hasStatus(block.status, ["ready"]));
    const siteMachines = providerSiteItems("machines");
    const accounts = visibleItems("tenantAccounts");
    const currentTenantId = context.currentTenantId;
    const currentTenantOrg = context.currentTenantOrg;
    const currentAccounts = accounts.filter((account) => account.tenantId === currentTenantId
      || (currentTenantOrg && account.tenantOrg === currentTenantOrg));
    const readyAccount = currentAccounts.find((account) => hasStatus(account.status, ["ready"]));
    const invitation = currentAccounts.find((account) => hasStatus(account.status, ["invited"]));
    const tenantId = readyAccount?.tenantId || currentTenantId;
    const siteInstanceTypes = providerSiteItems("instanceTypes").filter((type) => hasStatus(type.status, ["ready"]));
    const associationTypes = siteInstanceTypes.filter((type) => canMutate("machineAssociation", "create", type));
    const associationType = associationTypes[0];
    const associatedMachines = siteMachines.filter((machine) => machine.instanceTypeId);
    const tenantSiteItems = (collection) => (context.tenantAdmin ? (data[collection] || []) : scoped(collection))
      .filter((item) => item.tenantId === tenantId && (!siteId || itemSiteIds(item).includes(siteId)));
    const tenantAllocations = tenantSiteItems("allocations");
    const registeredAllocations = tenantAllocations.filter((allocation) => hasStatus(allocation.status, ["registered"]));
    const computeAllocations = registeredAllocations.filter((allocation) => (allocation.allocationConstraints || [])
      .some((constraint) => constraint.resourceType === "InstanceType"));
    const networkAllocations = registeredAllocations.filter((allocation) => (allocation.allocationConstraints || [])
      .some((constraint) => constraint.resourceType === "IPBlock"));
    const tenantIPBlocks = tenantSiteItems("ipBlocks").filter((block) => hasStatus(block.status, ["ready"]));
    const operatingSystems = (context.tenantAdmin ? data.operatingSystems : visibleItems("operatingSystems")).filter((os) => os.tenantId === tenantId
      && (!os.siteIds?.length || os.siteIds.includes(siteId)));
    const vpcs = tenantSiteItems("vpcs");
    const addressSpaces = [
      ...tenantSiteItems("subnets").map((item) => ({ ...item, onboardingKind: "Subnet" })),
      ...tenantSiteItems("vpcPrefixes").map((item) => ({ ...item, onboardingKind: "VPC Prefix" }))
    ];
    const instances = tenantSiteItems("instances");
    const linkedExpectedMachines = expectedMachines.filter((expected) => expected.machineId);
    const readyLinkedMachineIds = new Set(siteMachines
      .filter((machine) => hasStatus(machine.status, ["ready", "reset"]))
      .map((machine) => machine.id));
    const discoveredReadyMachines = linkedExpectedMachines
      .filter((expected) => readyLinkedMachineIds.has(expected.machineId));
    const requiredProgress = [
      Boolean(siteId && hasStatus(site.status, ["registered"])),
      readyRootIPBlocks.length > 0,
      expectedMachines.length > 0,
      discoveredReadyMachines.length > 0,
      Boolean(readyAccount),
      siteInstanceTypes.length > 0,
      associatedMachines.length > 0,
      computeAllocations.length > 0,
      networkAllocations.length > 0 && tenantIPBlocks.length > 0,
      vpcs.some((vpc) => hasStatus(vpc.status, ["ready"])),
      addressSpaces.some((address) => hasStatus(address.status, ["ready"])),
      operatingSystems.some((os) => hasStatus(os.status, ["ready"])),
      instances.some((instance) => hasStatus(instance.status, ["ready"]))
    ];
    const completed = requiredProgress.filter(Boolean).length;
    const percentage = Math.round((completed / requiredProgress.length) * 100);
    const action = (label, workflow, resource, item = null, options = {}) => canMutate(resource, "create", item)
      ? workflowButton(label, workflow, { id: item?.id || "", className: "button button-small button-primary", ...options })
      : "";
    const acceptAction = invitation && canMutate("tenantAccount", "accept", invitation)
      ? workflowButton("Accept invitation", "accept-tenant-account", { id: invitation.id, className: "button button-small button-primary" })
      : "";
    const step = (number, id, title, detail, done, stepAction = "", meta = "", optional = false, docs = []) => `
      <article class="onboarding-step${done ? " complete" : ""}" data-onboarding-step="${escapeHTML(id)}">
        <div class="onboarding-step-index">${escapeHTML(number)}</div>
        <div class="onboarding-step-copy">
          <div class="onboarding-step-heading"><h3>${escapeHTML(title)}</h3>${statusBadge(done ? "Completed" : (id === "ssh" ? instances.some((instance) => hasStatus(instance.status, ["ready"])) : stepAction) ? "Ready" : "Waiting")}</div>
          <p>${detail}</p>
          ${meta ? `<div class="onboarding-step-meta">${meta}</div>` : ""}
          ${documentationLinks(docs, "onboarding-step-docs")}
        </div>
        <div class="onboarding-step-action">${stepAction}<button type="button" class="button button-small" data-onboarding-cli="${escapeHTML(id)}">${id === "ssh" ? "SSH command" : "CLI command"}</button></div>
      </article>`;
    const providerHint = context.activePerspective === "provider" ? "" : '<span class="onboarding-role-hint">Continue in Provider admin view</span>';
    const tenantHint = context.activePerspective === "tenant" ? "" : '<span class="onboarding-role-hint">Continue in Tenant admin view</span>';
    const addressKinds = [...new Set(addressSpaces.map((address) => address.onboardingKind))].join(" + ") || "None returned";

    return `${pageHeader("Guided onboarding", "Create an AI factory in NICo's dependency order, from a registered Site and expected hardware through tenant capacity, networking, and a running bare-metal Instance.", "")}
      <section class="onboarding-hero" aria-label="Onboarding progress">
        <div>
          <div class="drawer-eyebrow">End-to-end infrastructure lifecycle</div>
          <h2>${escapeHTML(site.name || "Select a registered site")}</h2>
          <p>Each create form opens with editable booth-demo defaults. Review the values and create; later steps select resources from your current site and tenant.</p>
        </div>
        <div class="onboarding-progress">
          <strong>${completed} / ${requiredProgress.length}</strong><span>provisioning checks complete</span>
          <div class="progress-track" aria-label="${percentage}% complete"><div class="progress-fill" style="width:${percentage}%"></div></div>
        </div>
      </section>
      ${renderBulkOnboarding()}
      <section class="cli-setup-card" aria-label="CLI setup"><div><span class="stage-label">Before you begin</span><h2>Set up the NICo CLI</h2><p>Download nicocli and a ready-to-use environment config. Every step below has a prefilled terminal command.</p></div><button type="button" class="button button-primary" data-onboarding-cli="setup">CLI download &amp; setup</button></section>
      <div class="onboarding-role-legend">
        <span>${statusBadge(context.activePerspective === "provider" ? "Provider admin" : "Tenant admin")}</span>
        <span>Site and Machine are controller-owned lifecycle objects: select the registered Site, then declare expected hardware and wait for discovery.</span>
      </div>
      <div class="onboarding-phases">
        <section class="onboarding-phase" data-onboarding-phase="foundation">
          <div class="onboarding-phase-head"><div><span class="stage-label">Phase 1 · Provider foundation</span><h2>Register capacity sources</h2><p>Prepare the provider overlay and turn a hardware manifest into a discovered Machine.</p></div>${providerHint}</div>
          <div class="onboarding-step-list">
            ${step("1", "site", "Use the registered Site", "The Site agent registers this scope during deployment; onboarding must not create a second Site for the same agent.", Boolean(siteId && hasStatus(site.status, ["registered"])), "", `<strong>${escapeHTML(site.status || "Not returned")}</strong> · ${site.isOnline === true ? "online" : "connection not returned"}`, false, [["siteVerification", "Site verification"], ["siteApi", "Site API"]])}
            ${step("2", "ip-block", "Prepare the Site network", "NICo can create provider IP Blocks from the Site fabric prefixes. Use a Ready root block for tenant network Allocation, or create a provider root block for this Site.", readyRootIPBlocks.length > 0, action("Create IP Block", "create-ip-block", "ipBlock"), `${plural(readyRootIPBlocks.length, "Ready root block")} returned`, false, [["siteIPBlocks", "IP Block guide"], ["createIPBlock", "Create API"]])}
            ${step("3", "expected-machine", "Declare an Expected Machine", "Send BMC identity and one-time credentials, approve measured boot out of band, then let NICo discover and link the physical Machine.", expectedMachines.length > 0, action("Add expected machine", "create-expected-machine", "expectedMachine"), `${plural(expectedMachines.length, "manifest")} · ${plural(linkedExpectedMachines.length, "linked Machine")}`, false, [["expectedMachineIngestion", "Host ingestion guide"], ["createExpectedMachine", "Create API"]])}
            ${step("4", "machine-discovery", "Verify Machine discovery", "The Machine is created by discovery—not by a direct UI create call—and must reach Ready or Reset before Instance Type association.", discoveredReadyMachines.length > 0, "", `${plural(discoveredReadyMachines.length, "discovered Ready / Reset Machine")}`, false, [["machineIngestionLifecycle", "Discovery lifecycle"], ["machineApi", "Machine API"]])}
            ${renderDiscoveryWatch()}
          </div>
        </section>
        <section class="onboarding-phase" data-onboarding-phase="capacity">
          <div class="onboarding-phase-head"><div><span class="stage-label">Phase 2 · Provider → tenant handoff</span><h2>Grant compute and network capacity</h2><p>Establish the relationship first, describe eligible hardware, then reserve each capacity source separately.</p></div><span class="onboarding-role-hint">Provider creates · Tenant accepts</span></div>
          <div class="onboarding-step-list">
            ${step("5", "tenant-account", "Invite and accept the Tenant Account", "A Provider admin creates the invitation. The matching Tenant admin changes perspective and accepts it before allocations are granted.", Boolean(readyAccount), acceptAction || action("Invite tenant", "create-tenant-account", "tenantAccount"), readyAccount ? `<strong>${escapeHTML(readyAccount.tenantOrg)}</strong> · Ready` : invitation ? `<strong>${escapeHTML(invitation.tenantOrg)}</strong> · Invited` : "No matching relationship returned", false, [["tenantAccountEstablish", "Tenant Account guide"], ["tenantAccountApi", "Tenant Account API"]])}
            ${step("6", "instance-type", "Create an Instance Type", "Describe the Site-local machine shape and the GPU or fabric capabilities that tenant workloads may request.", siteInstanceTypes.length > 0, action("Create instance type", "create-instance-type", "instanceType"), `${plural(siteInstanceTypes.length, "Ready type")}`, false, [["instanceTypesGuide", "Instance Types guide"], ["instanceTypeApi", "Instance Type API"]])}
            ${step("7", "machine-association", "Associate Ready Machines", "Bind discovered, unassigned Machines to the Instance Type. This is an explicit REST lifecycle operation.", associatedMachines.length > 0, associationType ? action("Associate machines", "associate-machines", "machineAssociation", associationType, { secondaryId: associationTypes.length > 1 ? "choose-instance-type" : "" }) : "", `${plural(associatedMachines.length, "associated Machine")}`, false, [["assignInstanceTypes", "Association guide"], ["createMachineAssociation", "Association API"]])}
            ${step("8", "compute-allocation", "Create the compute Allocation", "Reserve Instance Type units for the accepted tenant and wait for the Allocation to reach Registered.", computeAllocations.length > 0, action("Create compute allocation", "create-compute-allocation", "allocation"), `${plural(computeAllocations.length, "registered reservation")}`, false, [["computeAllocationGuide", "Compute allocation guide"], ["createAllocation", "Create API"]])}
            ${step("9", "network-allocation", "Create the network Allocation", "Reserve a child prefix from the root IP Block. Registration produces the tenant IP Block used by VPC address space.", networkAllocations.length > 0 && tenantIPBlocks.length > 0, action("Create network allocation", "create-network-allocation", "allocation"), `${plural(networkAllocations.length, "registered reservation")} · ${plural(tenantIPBlocks.length, "tenant block")}`, false, [["networkAllocationGuide", "Network allocation guide"], ["createAllocation", "Create API"]])}
          </div>
        </section>
        <section class="onboarding-phase" data-onboarding-phase="workload">
          <div class="onboarding-phase-head"><div><span class="stage-label">Phase 3 · Tenant workload</span><h2>Build and boot the tenant environment</h2><p>Create the VPC, add address space, register the boot definition, then launch the Instance.</p></div>${tenantHint}</div>
          <div class="onboarding-step-list">
            ${step("10", "vpc", "Create the VPC", "Select FNN for native networking or Ethernet virtualizer for classic Subnets. NICo validates Site capability and Registered allocation state.", vpcs.some((vpc) => hasStatus(vpc.status, ["ready"])), action("Create VPC", "create-vpc", "vpc"), `${plural(vpcs.length, "VPC")}`, false, [["vpcCreationGuide", "VPC guide"], ["createVPC", "Create API"]])}
            ${step("11", "address-space", "Create VPC address space", "Use a VPC Prefix for FNN or an IPv4 Subnet for Ethernet virtualizer, backed by the derived tenant IP Block.", addressSpaces.some((address) => hasStatus(address.status, ["ready"])), action("Create address space", "create-address-space", "subnet"), `${plural(addressSpaces.length, "address space")} · ${escapeHTML(addressKinds)}`, false, [["addressSpacesGuide", "Address-space guide"], ["createVPCPrefix", "VPC Prefix API"], ["createSubnet", "Subnet API"]])}
            ${step("12", "operating-system", "Register an Operating System", "Create a raw iPXE boot definition with optional cloud-init user data. Boot content and authentication material are never retained in browser presentation state.", operatingSystems.some((os) => hasStatus(os.status, ["ready"])), action("Register OS", "create-operating-system", "operatingSystem"), `${plural(operatingSystems.length, "boot definition")}`, false, [["operatingSystemsWorkflow", "Operating System guide"], ["createOperatingSystem", "Create API"]])}
            ${step("13", "instance", "Launch the Instance", "Choose exactly one capacity source, the VPC and interface, and the Operating System. Wait for top-level Ready; when phone-home is enabled, verify the separate BootCompleted status-history event.", instances.some((instance) => hasStatus(instance.status, ["ready"])), action("Launch instance", "create-instance", "instance"), `${plural(instances.length, "Instance")}`, false, [["launchInstanceGuide", "Launch guide"], ["createInstance", "Create API"], ["instanceStatusHistory", "Status history API"]])}
            ${step("14", "ssh", "SSH into an Instance", "Finish onboarding by connecting to your Instance from your terminal. A successful login verifies that the guest OS and your SSH access work.", false, "", `${plural(instances.filter((instance) => hasStatus(instance.status, ["ready"])).length, "Ready Instance")} · Connection is verified in your terminal`)}
          </div>
        </section>
      </div>
      <div class="notice"><strong>Credential boundary:</strong>&nbsp;Expected Machine BMC credentials are write-only. The REST response and adapted browser state exclude them. Measured-boot approval and Site registration remain deployment/operator prerequisites outside this resource-create walkthrough.</div>`;
  }

  function renderOverview() {
    const site = activeSite();
    const machines = scoped("machines");
    const racksForSite = scoped("racks");
    const taskRuns = scoped("taskRuns");
    const auditEvents = scoped("activity");
    const allocated = machines.filter((machine) => machine.allocationStatus === "Allocated");
    const provisioning = machines.filter((machine) => hasStatus(machine.status, ["initializing", "pending", "provisioning", "configuring", "rebooting", "reset"]));
    const degradedHealth = machines.filter((machine) => machine.health.status === "Degraded");
    const unknownHealth = machines.filter((machine) => machine.health.status === "Unknown");
    const attention = machines.filter((machine) => machine.health.status !== "Healthy" || hasStatus(machine.status, ["error", "failed", "degraded", "notready", "not ready", "unavailable"]));
    const available = machines.filter(isMachineAvailable);
    const tenantCount = new Set(allocated.map((machine) => machine.tenantId).filter(Boolean)).size;
    const activeRuns = taskRuns.filter((run) => hasStatus(run.status, ["running", "pending"]));
    const pausedRuns = taskRuns.filter((run) => hasStatus(run.status, ["paused"]));
    const failedRuns = taskRuns.filter((run) => hasStatus(run.status, ["failed", "completedwithfailures", "error"]));
    const unknownRuns = taskRuns.filter((run) => hasStatus(run.status, ["unknown"]));
    const enabledComponents = data.kubernetesComponents.filter((component) => component.state !== "Disabled");
    const unhealthyComponents = enabledComponents.filter((component) => ["Degraded", "Progressing"].includes(component.state));
    const healthyComponents = enabledComponents.filter((component) => ["Healthy", "Completed"].includes(component.state));
    const restartsAvailable = kubernetesStatus.podsAvailable !== false && enabledComponents.every((component) => component.restarts !== null);
    const restartCount = restartsAvailable ? enabledComponents.reduce((sum, component) => sum + component.restarts, 0) : null;
    const warnings = visibleLoadWarnings();
    const nicoWarnings = warnings.filter((warning) => warning.resource !== "kubernetesComponents");
    const allNICoWarnings = (data.loadWarnings || []).filter((warning) => warning.resource !== "kubernetesComponents");
    const machineCollection = displayState("machines", machines.length);
    const rackCollection = displayState("racks", racksForSite.length);
    const taskRunCollection = displayState("taskRuns", taskRuns.length);
    const activityCollection = displayState("activity", auditEvents.length);
    const tenantCollection = displayState("machines", tenantCount);
    const repairCollection = displayState("machines", scoped("repairs").length);
    const taskRunsUnavailable = taskRunCollection.state === "unavailable";
    const activitySourcesIncomplete = taskRunCollection.state !== "complete" || activityCollection.state !== "complete";
    const nicoWarningDetail = nicoWarnings.length
      ? allNICoWarnings.length > nicoWarnings.length
        ? `${warningCountSummary(nicoWarnings)} for this site · ${warningCountSummary(allNICoWarnings)} overall`
        : warningCountSummary(nicoWarnings)
      : "All requested collections responded successfully";

    const recentEvents = [
      ...auditEvents.map((event) => ({ ...event, occurredAt: event.occurredAt })),
      ...taskRuns.map((run) => {
        const progress = taskProgress(run);
        const outcomes = progress
          ? [`${progress.completedCount} completed`, `${progress.failedCount} failed`, `${progress.terminatedCount} terminated`, `${progress.skippedCount} skipped`].join(" · ")
          : "";
        return {
          id: `task-${run.id}`,
          kind: /fail|error|paused|cancelled|unknown/i.test(run.status) ? "warning" : "success",
          title: `${run.operationCode} · ${run.status}`,
          detail: progress
            ? `${progress.processedCount} of ${progress.targetCount} targets processed · ${outcomes}`
            : "Target progress requires the task-run detail response",
          occurredAt: run.startedAt || run.createdAt
        };
      })
    ].filter((event) => event.occurredAt).sort((left, right) => new Date(right.occurredAt) - new Date(left.occurredAt)).slice(0, 8);
    const activity = recentEvents.length
      ? recentEvents.map((event) => `<li class="activity-item">
          <span class="activity-icon ${event.kind === "warning" ? "warning" : ""}">${icon(event.kind === "warning" ? "i-alert" : "i-check")}</span>
          <div><div class="activity-title">${escapeHTML(event.title)}</div><div class="activity-meta">${escapeHTML(event.detail)}</div></div>
          <span class="activity-time">${relativeTime(event.occurredAt)}</span>
        </li>`).join("")
      : `<li class="empty-state">${data.activityLoading ? "Loading audit activity…" : activitySourcesIncomplete
        ? "Task-run or audit activity is partial or unavailable for this site."
        : "The API returned no audit events or task runs for this site."}</li>`;
    const recentActivitySummary = data.activityLoading ? "Audit activity loading in the background" : activitySourcesIncomplete
      ? recentEvents.length
        ? `${plural(recentEvents.length, "recent returned event")} · activity sources partial`
        : "Activity sources partial or unavailable"
      : plural(recentEvents.length, `${sourceLabel} event`);
    const tenantDetail = tenantCollection.state === "complete"
      ? `Across ${plural(tenantCount, "tenant")}`
      : tenantCollection.state === "partial"
        ? `Across ${tenantCollection.label} tenants in partial inventory`
        : "Tenant count unavailable";
    const repairDetail = repairCollection.state === "complete"
      ? plural(scoped("repairs").length, "machine with health findings", "machines with health findings")
      : repairCollection.state === "partial"
        ? `${repairCollection.label} machines with health findings in partial inventory`
        : "Machine health finding count unavailable";

    const racks = racksForSite.length
      ? racksForSite.map((rack) => {
          return `<button class="rack" data-view="hardware" data-hardware-tab="racks" aria-label="Open ${escapeHTML(rack.name)}">
            <div class="rack-label"><span>${escapeHTML(rack.name)}</span><span>${plural(rack.nodeCount, "machine")}</span></div>
            <div class="progress-track" aria-label="${rack.utilization}% of joined machines allocated"><div class="progress-fill" style="width:${Math.max(0, Math.min(100, rack.utilization || 0))}%"></div></div>
            <div class="rack-caption">${rack.utilization}% allocated · ${plural(rack.attention, "health finding")} · ${rack.unknownHealth || 0} unknown</div>
          </button>`;
        }).join("")
      : `<div class="empty-state">${rackCollection.state === "unavailable"
        ? "Rack inventory is unavailable for this site."
        : "The API returned no rack records for this site."}</div>`;

    const apiHealth = nicoWarnings.length ? "Degraded" : "Healthy";
    const kubernetesHealth = kubernetesStatus.loading ? "Loading" : !kubernetesStatus.enabled
      ? "Disabled"
      : !kubernetesStatus.available
        ? "Unavailable"
        : !kubernetesStatus.complete || unhealthyComponents.length
          ? "Degraded"
          : !enabledComponents.length ? "No data" : "Healthy";
    const kubernetesDetail = kubernetesStatus.loading ? "Loading workload status in the background" : !kubernetesStatus.enabled
      ? "Kubernetes status collection is disabled"
      : !kubernetesStatus.available
        ? "Kubernetes workload status could not be collected"
        : !enabledComponents.length
          ? `No workload resources returned${kubernetesStatus.complete ? "" : " · partial collection"}`
          : `${healthyComponents.length} healthy or complete · ${unhealthyComponents.length} need attention · ${restartCount === null ? "restart counts not returned" : `${restartCount} restarts`}${kubernetesStatus.complete ? "" : " · partial collection"}`;
    const operationsHealth = taskRunsUnavailable ? "Unavailable" : taskRunCollection.state === "partial" ? "Degraded" : !taskRuns.length ? "Idle" : failedRuns.length || unknownRuns.length ? "Degraded" : pausedRuns.length ? "Paused" : activeRuns.length ? "Running" : "Healthy";
    const operationsDetail = taskRunsUnavailable
      ? "Task-run collection unavailable"
      : taskRunCollection.state === "partial" ? `${taskRunCollection.label} task runs returned · later pages unavailable`
        : !taskRuns.length ? "API returned no task runs" : `${activeRuns.length} active · ${pausedRuns.length} paused · ${failedRuns.length} failed · ${unknownRuns.length} unknown`;
    const hardwareAction = canMutate("expectedMachine", "create");
    return `${pageHeader("Site overview", `Operational health, capacity, allocation, and activity for <strong>${escapeHTML(site.name)}</strong>.`, hardwareAction ? "Add expected machine" : "", "i-plus", hardwareAction ? "create-expected-machine" : "")}
      <div class="lifecycle-strip">
        <article class="lifecycle-stage"><div class="lifecycle-stage-top"><span class="stage-label">NICo API</span>${statusBadge(apiHealth)}</div><div class="stage-title">Business-resource collections</div><div class="stage-detail">${nicoWarningDetail}</div></article>
        <article class="lifecycle-stage"><div class="lifecycle-stage-top"><span class="stage-label">Kubernetes</span>${statusBadge(kubernetesHealth)}</div><div class="stage-title">Platform service health</div><div class="stage-detail">${escapeHTML(kubernetesDetail)}</div></article>
        <article class="lifecycle-stage"><div class="lifecycle-stage-top"><span class="stage-label">Recent operations</span>${statusBadge(operationsHealth)}</div><div class="stage-title">Task and health activity</div><div class="stage-detail">${operationsDetail} · ${repairDetail}</div></article>
      </div>
      <div class="metric-grid">
        ${metric("Total machines", machineCollection.label, `${rackCollection.label} racks returned`, "", "i-server")}
        ${metric("Available", displayCount("machines", available.length), machines.length ? `${Math.round(available.length * 100 / machines.length)}% of returned fleet` : "No complete machine count", "success", "i-check")}
        ${metric("Allocated", displayCount("machines", allocated.length), tenantDetail, "", "i-users")}
        ${metric("Provisioning", displayCount("machines", provisioning.length), "Lifecycle work in progress", "warning", "i-refresh")}
        ${metric("Needs attention", displayCount("machines", attention.length), `${displayCount("machines", degradedHealth.length)} degraded · ${displayCount("machines", unknownHealth.length)} health unknown`, "danger", "i-alert")}
      </div>
      <div class="overview-grid">
        ${panel("Fleet health", `${machineCollection.label} returned machines · ${rackCollection.label} returned racks`, `<div class="rack-map">${racks}</div><div class="health-legend"><span class="legend-item"><span class="legend-dot"></span>Allocated</span><span class="legend-item"><span class="legend-dot available"></span>Not allocated</span><span class="legend-item"><span class="legend-dot error"></span>Attention</span></div>`, `<button class="text-link" data-view="machines">View machines</button>`)}
        ${panel("Recent activity", recentActivitySummary, `<ul class="activity-list">${activity}</ul>`)}
      </div>`;
  }

  function renderSites() {
    const selectedSite = activeSite();
    const siteCards = visibleItems("sites").map((site) => {
      const siteMachines = visibleItems("machines").filter((machine) => machine.siteId === site.id);
      const machineStats = {
        total: siteMachines.length,
        ready: siteMachines.filter((machine) => hasStatus(machine.status, ["ready"])).length,
        allocated: siteMachines.filter((machine) => machine.allocationStatus === "Allocated").length
      };
      const machineCollection = collectionDisplayState(data.loadWarnings, "machines", machineStats.total, site.id);
      return `<button class="resource-card" ${detailAttributes("site", site.id)}>
        <div class="resource-card-top"><h2>${escapeHTML(site.name)}</h2>${statusBadge(site.status)}</div>
        <p>${escapeHTML(site.description)} · ${escapeHTML(site.location.city)}, ${escapeHTML(site.location.region)}</p>
        <div class="summary-list">
          <div class="summary-row"><span>Machines returned</span><strong>${machineCollection.label}</strong></div>
          <div class="summary-row"><span>Ready / allocated</span><strong>${collectionDisplayState(data.loadWarnings, "machines", machineStats.ready, site.id).label} / ${collectionDisplayState(data.loadWarnings, "machines", machineStats.allocated, site.id).label}</strong></div>
          <div class="summary-row"><span>Connection</span><strong>${site.isOnline === true ? "Online" : site.isOnline === false ? "Offline" : "Not returned"}</strong></div>
          <div class="summary-row"><span>Site agent</span><strong>${site.agentVersion === "—" ? "Not returned" : `v${escapeHTML(site.agentVersion)}`}</strong></div>
        </div>
      </button>`;
    }).join("");
    const siteMachines = scoped("machines");
    const siteRacks = scoped("racks");
    const siteRuns = scoped("taskRuns");
    const summary = `<div class="panel-body summary-list" style="margin-top:0">
      <div class="summary-row"><span>Site ID</span><strong class="mono">${escapeHTML(selectedSite.id || "—")}</strong></div>
      <div class="summary-row"><span>Machines returned</span><strong>${displayCount("machines", siteMachines.length)}</strong></div>
      <div class="summary-row"><span>Racks returned</span><strong>${displayCount("racks", siteRacks.length)}</strong></div>
      <div class="summary-row"><span>Allocated machines</span><strong>${displayCount("machines", siteMachines.filter((machine) => machine.allocationStatus === "Allocated").length)}</strong></div>
      <div class="summary-row"><span>Health findings</span><strong>${displayCount("machines", siteMachines.filter((machine) => machine.health.status === "Degraded").length)}</strong></div>
      <div class="summary-row"><span>Health unknown</span><strong>${displayCount("machines", siteMachines.filter((machine) => machine.health.status === "Unknown").length)}</strong></div>
      <div class="summary-row"><span>Task runs returned</span><strong>${displayCount("taskRuns", siteRuns.length)}</strong></div>
      <div class="summary-row"><span>Connection</span><strong>${selectedSite.isOnline === true ? "Online" : selectedSite.isOnline === false ? "Offline" : "Not returned"}</strong></div>
      <div class="summary-row"><span>Native networking</span><strong>${capabilityLabel(selectedSite.capabilities.nativeNetworking)}</strong></div>
      <div class="summary-row"><span>Network security groups</span><strong>${capabilityLabel(selectedSite.capabilities.networkSecurityGroup)}</strong></div>
      <div class="summary-row"><span>NVLink partitions</span><strong>${capabilityLabel(selectedSite.capabilities.nvLinkPartition)}</strong></div>
      <div class="summary-row"><span>Flow</span><strong>${capabilityLabel(selectedSite.capabilities.flow)}</strong></div>
      <div class="summary-row"><span>Image-based operating systems</span><strong>${capabilityLabel(selectedSite.capabilities.imageBasedOperatingSystem)}</strong></div>
      <div class="summary-row"><span>Site agent</span><strong>${escapeHTML(selectedSite.agentVersion)}</strong></div>
    </div>`;

    return `${pageHeader("Sites", "Inspect Sites registered by deployment and the Site agent; the onboarding UI does not create a second Site for an existing agent.", "")}
      <div class="content-grid">
        <div class="resource-grid">${siteCards || `<div class="empty-state">${emptyCollectionMessage("sites", `The API returned no ${sourceLabel} site records.`, "The site collection is unavailable.", "")}</div>`}</div>
        ${panel(selectedSite.name, "Selected site inventory", summary, `<button class="text-link" data-view="overview">Open overview</button>`)}
      </div>
      <div class="action-note"><strong>Scope:</strong> choose the active site in the sidebar to reconcile its machine, rack, allocation, and task-run counts.</div>`;
  }

  function infrastructureHardwareHref(resource, id = "", siteId = activeSite().id) {
    return routes.formatHash({ ...pageRoute("hardware"), hardwareResource: resource, id, siteId: siteId || "all" });
  }

  function infrastructureMachines() {
    // Reconcile only authorized rows, before presentation redaction removes the
    // serial needed for the join. Reapply that redaction to every observed row.
    const machines = scoped("machines").map((visible) => data.machines.find((item) => item.id === visible.id && item.siteId === visible.siteId) || visible);
    return infrastructureModels.machineInventory(machines, scoped("expectedMachines"),
      hardwarePermissions().flow ? scoped("trays") : []).map((row) => row.expectedOnly ? row : redactMachineForPerspective(row));
  }

  function hardwarePermissions() {
    return hardwareModels.permissions(operatorContext(), activeSite(), canTargetMachineAtSite(activeSite().id));
  }

  function infrastructureCount(count) {
    const incomplete = ["machines", "expectedMachines"].some((name) => displayState(name, scoped(name).length).state !== "complete");
    return incomplete ? count ? `${count}+` : "—" : String(count);
  }

  function infrastructureHeader() {
    const create = canMutate("expectedMachine", "create");
    return pageHeader("Infrastructure", "Machines, rack hardware, and operations for this site — from registration to running workloads.",
      create ? "Add expected machine" : "", "i-plus", create ? "create-expected-machine" : "");
  }

  function renderInfrastructureHardware() {
    if (!hardwarePermissions().flow) return "";
    const racks = scoped("racks"), trays = scoped("trays"), runs = scoped("taskRuns");
    const reportedPower = trays.filter((tray) => tray.powerState);
    const reportedFirmware = trays.filter((tray) => tray.firmwareVersion);
    const telemetryUnavailable = displayState("trays", trays.length).state === "unavailable";
    const issues = trays.filter((tray) => /failed|error|unhealthy|degraded/i.test(tray.operationStatus || ""));
    const activeRuns = runs.filter((run) => /pending|running|paused/i.test(run.status));
    const link = (resource, label) => `<a class="text-link" href="${escapeHTML(infrastructureHardwareHref(resource))}">${escapeHTML(label)} →</a>`;
    const item = (label, value, note, resource) => `<div class="infrastructure-hardware-stat"><span>${escapeHTML(label)}</span><strong>${escapeHTML(value)}</strong><small>${escapeHTML(note)}</small>${link(resource, "View " + (resource === "taskRuns" ? "firmware runs" : resource))}</div>`;
    const powerText = telemetryUnavailable ? "Unavailable" : reportedPower.length ? `${reportedPower.filter((tray) => /^on$/i.test(tray.powerState)).length} on · ${reportedPower.filter((tray) => /^off$/i.test(tray.powerState)).length} off` : "Not reported";
    return `<section class="panel infrastructure-hardware" aria-label="Rack hardware overview"><div class="panel-head"><h2 class="panel-title">Rack hardware <span class="panel-subtitle">Power, firmware, and equipment state</span></h2>${hardwareView.rmsContext("inventory")}</div><div class="infrastructure-hardware-grid">
      ${item("Inventory", `${displayCount("racks", racks.length)} racks · ${displayCount("trays", trays.length)} trays`, "Inspect components and validate inventory", "racks")}
      ${item("Power", powerText, telemetryUnavailable ? "Equipment inventory could not be loaded" : `${reportedPower.length} of ${trays.length} returned trays report power`, "trays")}
      ${item("Firmware & health", telemetryUnavailable ? "Unavailable" : reportedFirmware.length ? `${reportedFirmware.length} trays report firmware` : "Not reported", telemetryUnavailable ? "Equipment inventory could not be loaded" : `${issues.length} equipment issues in returned records`, "trays")}
      ${item("Firmware runs", displayCount("taskRuns", activeRuns.length), "Pending, running, or paused", "taskRuns")}
    </div></section>`;
  }

  function filteredMachines() {
    const query = state.machineQuery.trim().toLowerCase();
    return infrastructureMachines().filter((machine) => {
      const statusMatch = state.machineStatus === "all" || machine.status === state.machineStatus;
      const text = [machine.displayName, machine.registration?.id, machine.controllerMachineId, machine.controllerMachineType, machine.hwSkuDeviceType, machine.id, machine.instanceId, machine.tenantId, machine.metadata.serialNumber, machine.metadata.bmcIp, instanceTypeName(machine.instanceTypeId), tenantName(machine.tenantId), machine.placementInRack.rackName].join(" ").toLowerCase();
      return statusMatch && (!query || text.includes(query));
    });
  }

  function renderMachines() {
    const siteMachines = scoped("machines");
    const inventory = infrastructureMachines();
    const pending = inventory.filter((machine) => machine.expectedOnly);
    const machineCollection = displayState("machines", siteMachines.length);
    const degradedHealth = siteMachines.filter((machine) => machine.health.status === "Degraded");
    const unknownHealth = siteMachines.filter((machine) => machine.health.status === "Unknown");
    const matchingMachines = filteredMachines();
    const pageCount = Math.max(1, Math.ceil(matchingMachines.length / state.machinePageSize));
    state.machinePage = Math.min(Math.max(1, state.machinePage), pageCount);
    const pageStart = (state.machinePage - 1) * state.machinePageSize;
    const machines = matchingMachines.slice(pageStart, pageStart + state.machinePageSize);
    const columnDefinitions = [
      { id: "machine", label: "Machine", render: (machine) => `<a class="machine-deep-link" href="${escapeHTML(machine.expectedOnly ? infrastructureHardwareHref("expectedMachines", machine.id, machine.siteId) : routes.formatHash(resourceRoute("machine", machine.id)))}">${resourceTitle(machine.displayName || machine.controllerMachineId, machine.metadata.serialNumber)}</a>${machine.registration && !machine.expectedOnly ? `<a class="table-secondary infrastructure-registration" href="${escapeHTML(infrastructureHardwareHref("expectedMachines", machine.registration.id, machine.siteId))}">Registration</a>` : ""}` },
      { id: "status", label: "Lifecycle / allocation", render: (machine) => `<div class="table-primary">${statusBadge(machine.status)}</div><div class="table-secondary">${machine.expectedOnly ? (machineCollection.state === "complete" ? "Awaiting hardware report" : "Discovery not verified") : statusBadge(machine.allocationStatus)}</div>` },
      { id: "typeHealth", label: "Hardware / health", render: (machine) => {
        const hardwareType = [machine.hwSkuDeviceType, machine.controllerMachineType].filter(Boolean).join(" · ") || "Not returned";
        return resourceTitle(hardwareType, `${instanceTypeName(machine.instanceTypeId)} · ${machine.health.status}`);
      } },
      { id: "tenantInstance", label: "Tenant / instance", render: (machine) => resourceTitle(tenantName(machine.tenantId), machine.instanceId || (machine.allocationStatus === "Allocated" ? "Assigned · ID unavailable" : "Unallocated")) },
      { id: "powerFirmware", label: "Power / firmware", render: (machine) => `${resourceTitle(machine.metadata.powerState || "Not reported", machine.metadata.firmwareVersion || "Not reported")}${machine.hardwareRecord ? `<a class="table-secondary" href="${escapeHTML(infrastructureHardwareHref("trays", machine.hardwareRecord.id, machine.siteId))}">Equipment details</a>` : ""}` },
      { id: "placement", label: "Rack / unit", render: (machine) => `${escapeHTML(machine.placementInRack.rackName)} / ${escapeHTML(machine.placementInRack.rackUnit)}` },
      { id: "bmc", label: "BMC", render: (machine) => `<span class="mono">${escapeHTML(machine.metadata.bmcIp)}</span>` },
      { id: "lastSeen", label: "Health observed", render: (machine) => relativeTime(machine.lastSeenAt) }
    ];
    const visibleColumns = columnDefinitions.filter((column) => state.machineColumns.has(column.id));
    const rows = machines.map((machine) => ({
      attrs: machine.expectedOnly ? `data-expected-machine="${escapeHTML(machine.id)}"` : detailAttributes("machine", machine.id),
      cells: [...visibleColumns.map((column) => column.render(machine)), `<button type="button" class="button resource-summary-button" data-summary-href="${escapeHTML(machine.expectedOnly ? infrastructureHardwareHref("expectedMachines", machine.id, machine.siteId) : routes.formatHash(resourceRoute("machine", machine.id)))}" aria-label="View summary for ${escapeHTML(machine.displayName || machine.controllerMachineId)}">View summary <span aria-hidden="true">→</span></button>`]
    }));

    const statuses = [...new Set(inventory.map((machine) => machine.status).filter(Boolean))].sort();
    const columnControl = `<details class="column-control"><summary class="button">${icon("i-settings")}Columns</summary><div class="column-menu">${columnDefinitions.map((column) => `<label><input type="checkbox" data-machine-column="${column.id}" ${state.machineColumns.has(column.id) ? "checked" : ""}/> ${escapeHTML(column.label)}</label>`).join("")}</div></details>`;
    const toolbar = `<div class="table-toolbar"><div class="filter-row"><label class="input-wrap">${icon("i-search")}<input id="machine-search-v2" class="input" value="${escapeHTML(state.machineQuery)}" placeholder="Filter machines, tenants, instances, racks, or IDs" /></label><select id="machine-status-v2" class="select" aria-label="Filter machine status"><option value="all">All statuses</option>${statuses.map((status) => `<option value="${escapeHTML(status)}" ${state.machineStatus === status ? "selected" : ""}>${escapeHTML(status)}</option>`).join("")}</select></div>${columnControl}</div>`;
    const pageNumbers = [...new Set([1, state.machinePage - 1, state.machinePage, state.machinePage + 1, pageCount].filter((page) => page >= 1 && page <= pageCount))].sort((left, right) => left - right);
    let previousPage = 0;
    const pageButtons = pageNumbers.map((page) => {
      const gap = previousPage && page - previousPage > 1 ? `<span aria-hidden="true">…</span>` : "";
      previousPage = page;
      return `${gap}<button class="page-button ${page === state.machinePage ? "active" : ""}" data-machine-page="${page}" aria-label="Machine page ${page}" ${page === state.machinePage ? "aria-current=\"page\"" : ""}>${page}</button>`;
    }).join("");
    const firstShown = matchingMachines.length ? pageStart + 1 : 0;
    const lastShown = Math.min(pageStart + machines.length, matchingMachines.length);
    const footer = `<div class="table-footer"><span>Showing ${firstShown}–${lastShown} of ${matchingMachines.length} matching returned machines (${machineCollection.label} discovered records returned)</span><div class="pagination"><label>Rows <select id="machine-page-size" class="select" aria-label="Machines per page">${[25, 50, 100].map((size) => `<option value="${size}" ${size === state.machinePageSize ? "selected" : ""}>${size}</option>`).join("")}</select></label><button class="page-button" data-machine-page="${state.machinePage - 1}" aria-label="Previous machine page" ${state.machinePage === 1 ? "disabled" : ""}>‹</button>${pageButtons}<button class="page-button" data-machine-page="${state.machinePage + 1}" aria-label="Next machine page" ${state.machinePage === pageCount ? "disabled" : ""}>›</button></div></div>`;

    return `${infrastructureHeader()}
      ${hardwareView.navigation("", { machineHref: routes.formatHash(pageRoute("machines")), resourceHref: infrastructureHardwareHref })}
      <div class="metric-grid">
        ${metric("Machines", infrastructureCount(inventory.length), `${machineCollection.label} discovered · ${pending.length} expected only`, "", "i-server")}
        ${metric("Available", displayCount("machines", siteMachines.filter(isMachineAvailable).length), "Usable and ready without an assignment", "success", "i-check")}
        ${metric("Allocated", displayCount("machines", siteMachines.filter((machine) => machine.allocationStatus === "Allocated").length), "Machine assignment present", "", "i-users")}
        ${metric("In lifecycle", displayCount("machines", siteMachines.filter((machine) => hasStatus(machine.status, ["initializing", "pending", "provisioning", "configuring", "rebooting"])).length), "Provisioning or transition", "warning", "i-refresh")}
        ${metric("Needs attention", displayCount("machines", siteMachines.filter((machine) => machine.health.status !== "Healthy" || hasStatus(machine.status, ["error", "failed", "degraded", "notready", "not ready", "unavailable"])).length), `${displayCount("machines", degradedHealth.length)} degraded · ${displayCount("machines", unknownHealth.length)} health unknown`, "danger", "i-alert")}
      </div>
      ${panel("Machine inventory", `${matchingMachines.length} matching · ${pending.length} expected only · ${machineCollection.label} discovered`, `${toolbar}${table([...visibleColumns.map((column) => column.label), "Summary"], rows, "Machine inventory", machineCollection.state === "unavailable" ? "Machine inventory is unavailable for this site." : `No machines match the current scope and filters.`)}${footer}`, `<a class="text-link" href="${escapeHTML(infrastructureHardwareHref("expectedMachines"))}">Manage registrations</a>`)}
      ${renderInfrastructureHardware()}`;
  }

  function renderTenants() {
    const siteAllocations = scoped("allocations");
    const allAuthorizedAllocations = visibleItems("allocations");
    const siteInstances = scoped("instances");
    const siteInstanceTypes = scoped("instanceTypes");
    const accounts = visibleItems("tenantAccounts");
    const context = operatorContext();
    const tenantAccountCollection = displayState("tenantAccounts", accounts.length, "");
    const allocationCollection = displayState("allocations", siteAllocations.length);
    const allocationCollectionComplete = displayState("allocations", allAuthorizedAllocations.length, "").state === "complete";
    const accountApiAllocationTotal = accounts.length && accounts.every((account) => Number.isFinite(account.allocationCount))
      ? accounts.reduce((sum, account) => sum + account.allocationCount, 0) : null;
    const allocationReconciliation = reconciledTotal(allAuthorizedAllocations.length, accountApiAllocationTotal, allocationCollectionComplete);
    const reconciliationLabel = (result) => result.state === "reconciled" ? `${result.apiTotal} · reconciled`
      : result.state === "mismatch" ? `${result.returned} loaded / ${result.apiTotal} API`
        : result.state === "partial" ? `${result.returned}+ loaded / ${result.apiTotal} API`
          : `${result.returned} loaded · API total unavailable`;
    const accountRows = accounts.map((account) => {
      const allocations = siteAllocations.filter((allocation) => allocation.tenantId === account.tenantId);
      const instances = siteInstances.filter((instance) => instance.tenantId === account.tenantId);
      const accountReconciliation = reconciledTotal(account.loadedAllocationCount, account.allocationCount, account.allocationCollectionComplete);
      return {
        attrs: detailAttributes("tenant", account.id),
        cells: [resourceTitle(account.displayName, account.tenantOrg), statusBadge(account.status), escapeHTML(reconciliationLabel(accountReconciliation)), displayCount("allocations", allocations.length), displayCount("instances", instances.length), escapeHTML(tenantCapabilitySummary(account)), relativeTime(account.createdAt)]
      };
    });
    const allocationRows = siteAllocations.map((allocation) => {
      const constraint = (allocation.allocationConstraints || [])[0] || {};
      const resource = constraint.resourceType === "InstanceType" ? instanceTypeName(constraint.resourceTypeId) : constraint.resourceTypeId || "—";
      return { attrs: detailAttributes("allocation", allocation.id), cells: [resourceTitle(allocation.name, allocation.id), escapeHTML(tenantName(allocation.tenantId)), statusBadge(allocation.status), escapeHTML(constraint.resourceType || "—"), escapeHTML(resource), escapeHTML(constraint.constraintValue ?? "—")] };
    });
    const capacityStat = (value) => Number.isFinite(value) ? escapeHTML(value) : "Not returned";
    const capacity = siteInstanceTypes.map((type) => {
      const stats = instanceTypeCapacityStats(type) || { source: "machine-derived", matchedMachines: 0, allocatedMachines: 0, unallocatedMachines: 0, collectionComplete: false };
      if (stats.source === "api") {
        const hasRatio = Number.isFinite(stats.total) && Number.isFinite(stats.assigned) && stats.assigned > 0;
        const percent = hasRatio ? Math.max(0, Math.min(100, Math.round((stats.total / stats.assigned) * 100))) : 0;
        return `<div class="capacity-bar capacity-resource" ${detailAttributes("instanceType", type.id)}>
          <span class="capacity-name">${escapeHTML(type.name)}<span class="capacity-source">NICo API <span class="mono">allocationStats</span></span></span>
          <div class="progress-track${hasRatio ? "" : " capacity-progress-unavailable"}" aria-label="${hasRatio ? `${percent}% of assigned machines allocated to tenants` : "Allocated-to-assigned ratio not returned"}">${hasRatio ? `<div class="progress-fill" style="width:${percent}%"></div>` : ""}</div>
          <span class="capacity-value">Allocated to tenants ${capacityStat(stats.total)} / assigned to type ${capacityStat(stats.assigned)}</span>
          <span class="capacity-detail">In use: ${capacityStat(stats.used)} · unused: ${capacityStat(stats.unused)} · unused and Ready: ${capacityStat(stats.unusedUsable)} · maximum allocatable to one tenant: ${capacityStat(stats.maxAllocatable)}</span>
        </div>`;
      }
      const hasRatio = Number.isFinite(stats.allocatedMachines) && Number.isFinite(stats.matchedMachines) && stats.matchedMachines > 0;
      const percent = hasRatio ? Math.max(0, Math.min(100, Math.round((stats.allocatedMachines / stats.matchedMachines) * 100))) : 0;
      return `<div class="capacity-bar capacity-resource" ${detailAttributes("instanceType", type.id)}>
        <span class="capacity-name">${escapeHTML(type.name)}<span class="capacity-source">${stats.source === "tenant-visible-machines"
          ? "Tenant-authorized machine inventory"
          : stats.source === "provider-visible-machines"
            ? "Provider-authorized machine inventory"
            : 'Machine-derived fallback · API <span class="mono">allocationStats</span> absent'}</span></span>
        <div class="progress-track${hasRatio ? "" : " capacity-progress-unavailable"}" aria-label="${hasRatio ? `${percent}% of matched machines allocated to tenants` : "No matched machines returned"}">${hasRatio ? `<div class="progress-fill" style="width:${percent}%"></div>` : ""}</div>
        <span class="capacity-value">Allocated to tenants ${capacityStat(stats.allocatedMachines)} / assigned to type ${capacityStat(stats.matchedMachines)}</span>
        <span class="capacity-detail">Returned-machine counts, not API capacity · unallocated machines: ${capacityStat(stats.unallocatedMachines)} · machine collection ${stats.collectionComplete ? "complete" : "partial or unavailable"}</span>
      </div>`;
    }).join("") || `<div class="empty-state">${emptyCollectionMessage("instanceTypes", "The API returned no instance types for this site.", "Instance-type capacity is unavailable for this site.")}</div>`;

    const accountAction = canMutate("tenantAccount", "create")
      ? workflowButton("Invite tenant", "create-tenant-account", { className: "text-link" }) : "";
    const allocationAction = canMutate("allocation", "create")
      ? workflowButton("Create allocation", "create-allocation", { className: "text-link" }) : "";
    const instanceTypeAction = canMutate("instanceType", "create")
      ? workflowButton("Create instance type", "create-instance-type", { className: "text-link" }) : "";
    const tenantStats = data.tenantStats || {};
    const currentTenant = data.currentTenant;
    const tenantContext = context.activePerspective === "tenant" && currentTenant
      ? panel("Current tenant", "Canonical tenant and aggregate API statistics", `<div class="panel-body summary-list" style="margin-top:0">
          <div class="summary-row"><span>Organization</span><strong>${escapeHTML(currentTenant.displayName || currentTenant.org || currentTenant.id)}</strong></div>
          <div class="summary-row"><span>Tenant ID</span><strong class="mono">${escapeHTML(currentTenant.id)}</strong></div>
          <div class="summary-row"><span>Tenant-account total</span><strong>${escapeHTML(tenantStats.tenantAccount?.total ?? tenantAccountCollection.label)}</strong></div>
          <div class="summary-row"><span>Instance total</span><strong>${escapeHTML(tenantStats.instance?.total ?? displayCount("instances", visibleItems("instances").length, ""))}</strong></div>
          <div class="summary-row"><span>Targeted instance creation</span><strong>${capabilityLabel(currentTenant.targetedInstanceCreation)}</strong></div>
        </div>`) : "";
    const primaryAction = canMutate("tenantAccount", "create") ? ["Onboard tenant", "create-tenant-account"]
      : canMutate("instanceType", "create") ? ["Create instance type", "create-instance-type"] : ["", ""];
    return `${pageHeader("Tenants & capacity", context.activePerspective === "tenant"
      ? "Review your provider relationships, site capabilities, granted capacity, and consumption without exposing another tenant."
      : "Establish provider-to-tenant relationships and grant site-scoped compute and network capacity.", primaryAction[0], "i-plus", primaryAction[1])}
      ${tenantContext}
      <div class="notice" data-testid="allocation-reconciliation"><strong>Authorized allocation reconciliation:</strong>&nbsp;${escapeHTML(reconciliationLabel(allocationReconciliation))}. Account API totals are compared with the complete authorized allocation collection across sites.</div>
      <div class="section-stack">
        ${panel("Tenant accounts", collectionSummary(tenantAccountCollection, `${tenantAccountCollection.label} authorized organizations returned`), `<div data-testid="tenant-account-total" data-total="${accounts.length}">${table(["Tenant", "State", "All-site allocations", "Site allocations", "Site instances", "Targeted creation", "Created"], accountRows, "Tenant accounts", emptyCollectionMessage("tenantAccounts", "The API returned no tenant accounts.", "Tenant-account inventory is unavailable.", ""))}</div>`, accountAction)}
        ${panel("Instance-type capacity", "API fields by name; returned-machine assignment counts only when API stats are absent", `<div class="panel-body">${capacity}</div>`, instanceTypeAction)}
        ${panel("Allocations", collectionSummary(allocationCollection, `${allocationCollection.label} authorized reservations returned`), `<div data-testid="allocation-total" data-total="${siteAllocations.length}">${table(["Allocation", "Tenant", "State", "Resource type", "Resource", "Reserved"], allocationRows, "Allocations", emptyCollectionMessage("allocations", "The API returned no allocations for this site.", "Allocation inventory is unavailable for this site."))}</div>`, allocationAction)}
      </div>
      <div class="action-note"><strong>Required order:</strong> establish the tenant account, discover available site resources, create compute and network allocations, then verify each allocation reaches <span class="mono">Registered</span>.</div>`;
  }

  function instanceSSHCommand(instance) {
    const context = operatorContext();
    if (runtime.dataMode !== "live" || !instance || context.activePerspective !== "tenant"
      || !context.currentTenantId || instance.tenantId !== context.currentTenantId
      || !hasStatus(instance.status, ["ready"]) || !instance.siteId) return "";
    return buildInstanceSSHCommand(instance, infrastructureMachines(), runtime.sshAccess);
  }

  function instanceTerminalAvailable(instance) {
    return runtime.terminalEnabled === true && runtime.serverAuthEnabled === true
      && Boolean(window.NICO_TERMINAL) && Boolean(instanceSSHCommand(instance));
  }

  function instanceShellLabel(instance) {
    return runtime.sshAccess?.[instance.siteId]?.mode === "local" ? "shell" : "SSH";
  }

  async function copyInstanceSSHCommand(instance, trigger) {
    const command = instanceSSHCommand(instance);
    const label = instanceShellLabel(instance);
    if (!command) return;
    try {
      await navigator.clipboard.writeText(command);
      showToast(`${label === "shell" ? "Shell" : label} command copied`, `Paste into your terminal to connect to ${instance.name || instance.id}.`);
    } catch {
      if (!trigger.isConnected) return;
      const dialog = document.createElement("dialog");
      dialog.className = "modal-card ssh-command-dialog";
      dialog.setAttribute("aria-labelledby", "ssh-command-title");
      dialog.innerHTML = `<div class="modal-head"><h2 id="ssh-command-title">${label === "shell" ? "Shell" : label} · ${escapeHTML(instance.name || instance.id)}</h2></div><div class="modal-body"><p>Copy this command and run it in your terminal.</p><label class="form-field"><span>${label === "shell" ? "Shell" : label} command</span><textarea class="form-textarea mono" rows="3" readonly>${escapeHTML(command)}</textarea></label></div><div class="modal-actions"><button type="button" class="button">Close</button></div>`;
      document.body.append(dialog);
      dialog.querySelector("button").addEventListener("click", () => dialog.close());
      dialog.addEventListener("close", () => { dialog.remove(); trigger.focus(); });
      dialog.showModal();
      dialog.querySelector("textarea").focus();
      dialog.querySelector("textarea").select();
    }
  }

  function renderInstances() {
    const context = operatorContext();
    if (context.activePerspective === "provider") {
      const canSwitch = context.availablePerspectives.includes("tenant");
      return `${pageHeader("Instances", "Open and manage workloads from your Tenant view.")}
        <section class="panel instance-view-gate" aria-labelledby="instance-view-title" data-testid="instance-view-gate">
          <div class="instance-view-copy"><span class="drawer-eyebrow">${context.providerAdmin ? "Provider admin" : "Provider viewer"} view</span>
            <h2 id="instance-view-title">Instances belong to your Tenant view</h2>
            <p>Provider view shows infrastructure and capacity. Tenant instances and their counts are hidden in this view.</p>
            <p>${canSwitch ? "Switch to Tenant admin to see your instances and their connection details." : "This session has no Tenant view. Sign in with access to the tenant that owns the instance."}</p>
          </div>
          ${canSwitch ? '<button class="button button-primary" data-switch-operator-view="tenant">View tenant instances</button>' : ""}
        </section>`;
    }
    const machines = new Map(infrastructureMachines().filter((machine) => !machine.expectedOnly).map((machine) => [machine.id, machine]));
    const instances = scoped("instances");
    const instanceCollection = displayState("instances", instances.length);
    const showActions = instances.some((instance) => canMutate("instance", "delete", instance) || instanceSSHCommand(instance));
    const rows = instances.map((instance) => {
      const machine = machines.get(instance.machineId) || byId("machines", instance.machineId);
      return {
        attrs: detailAttributes("instance", instance.id),
        cells: [resourceTitle(instance.name, instance.id), statusBadge(instance.status), escapeHTML(tenantName(instance.tenantId)), escapeHTML(instanceTypeName(instance.instanceTypeId)), escapeHTML(vpcName(instance.vpcId)), escapeHTML(instanceOsName(instance)), resourceTitle(machine?.displayName || machine?.hostname || machine?.controllerMachineId || instance.machineId || "Not returned", instance.interfaces[0]?.address || "Not returned", machine?.controllerMachineId || instance.machineId), ...(showActions ? [`<div class="instance-row-actions">${instanceTerminalAvailable(instance) ? `<button class="button button-small" data-instance-terminal="${escapeHTML(instance.id)}" aria-label="${escapeHTML(`Open terminal for ${instance.name || instance.id}`)}">${icon("i-terminal")}Terminal</button>` : ""}${instanceSSHCommand(instance) ? `<button class="button button-small" data-instance-ssh-copy="${escapeHTML(instance.id)}" aria-label="${escapeHTML(`Copy ${instanceShellLabel(instance)} command for ${instance.name || instance.id}`)}">${icon("i-terminal")}Copy ${instanceShellLabel(instance)}</button>` : ""}${canMutate("instance", "delete", instance) ? workflowButton(`Delete ${instance.name || instance.id}`, "release-instance", { id: instance.id, icon: "i-trash", iconOnly: true, className: "button button-icon-danger" }) : ""}</div>`] : [])]
      };
    });
    const launchAllowed = canMutate("instance", "create");
    const batchAction = launchAllowed ? workflowButton("Batch launch", "batch-create-instances", { className: "text-link" }) : "";
    const terminalAction = instances.some(instanceTerminalAvailable) ? `<button class="button button-small" data-instance-terminals-all>${icon("i-terminal")}Open all terminals</button>` : "";
    const inventoryActions = `<div class="page-actions">${terminalAction}${batchAction}</div>`;
    return `${pageHeader("Instances", "Provision tenant bare-metal workloads and track OS, network, security, and lifecycle convergence.", launchAllowed ? "Launch instance" : "", "i-plus", launchAllowed ? "create-instance" : "")}
      ${panel("Active instances", collectionSummary(instanceCollection, `${instanceCollection.label} ${sourceLabel} records returned for ${escapeHTML(activeSite().name)}`), `<div class="${showActions ? "instance-inventory-actions" : ""}" data-testid="instance-total" data-total="${instances.length}">${table(["Instance", "State", "Tenant", "Instance type", "VPC", "Operating system", "Machine / IP", ...(showActions ? ["Actions"] : [])], rows, "Instance inventory", emptyCollectionMessage("instances", "The API returned no instance records for this site.", "Instance inventory is unavailable for this site."))}</div>`, inventoryActions)}`;
  }

  function renderNetwork() {
    const vpcs = scoped("vpcs");
    const siteSubnets = scoped("subnets");
    const siteVpcPrefixes = scoped("vpcPrefixes");
    const infinibandPartitions = scoped("infinibandPartitions");
    const nvLinkPartitions = scoped("nvLinkLogicalPartitions");
    const siteInstances = scoped("instances");
    const vpcCollection = displayState("vpcs", vpcs.length);
    const subnetCollection = displayState("subnets", siteSubnets.length);
    const vpcPrefixCollection = displayState("vpcPrefixes", siteVpcPrefixes.length);
    const infinibandCollection = displayState("infinibandPartitions", infinibandPartitions.length);
    const nvLinkCollection = displayState("nvLinkLogicalPartitions", nvLinkPartitions.length);
    const vpcCards = vpcs.map((vpc) => {
      const subnets = siteSubnets.filter((subnet) => subnet.vpcId === vpc.id);
      const prefixes = siteVpcPrefixes.filter((prefix) => prefix.vpcId === vpc.id);
      const instances = siteInstances.filter((instance) => instance.vpcId === vpc.id || (instance.secondaryVpcIds || []).includes(vpc.id));
      const virtualization = vpc.networkVirtualizationType || "Site default";
      return `<button class="resource-card" ${detailAttributes("vpc", vpc.id)}><div class="resource-card-top"><h2>${escapeHTML(vpc.name)}</h2>${statusBadge(vpc.status)}</div><p>${escapeHTML(tenantName(vpc.tenantId))} · ${escapeHTML(virtualization)}</p><div class="summary-list"><div class="summary-row"><span>Address spaces</span><strong>${subnets.length + prefixes.length}</strong></div><div class="summary-row"><span>Instances</span><strong>${displayCount("instances", instances.length)}</strong></div><div class="summary-row"><span>NVLink default</span><strong>${escapeHTML(vpc.nvLinkLogicalPartitionId ? nvLinkPartitionName(vpc.nvLinkLogicalPartitionId) : "None")}</strong></div></div></button>`;
    }).join("");
    const addressRows = [
      ...siteSubnets.map((subnet) => ({
        attrs: detailAttributes("subnet", subnet.id),
        cells: [resourceTitle(subnet.name, subnet.id), "Subnet", escapeHTML(vpcName(subnet.vpcId)), `<span class="mono">${escapeHTML(subnet.prefix)}</span>`, statusBadge(subnet.status), displayCount("instances", siteInstances.filter((instance) => instance.interfaces.some((iface) => iface.subnetId === subnet.id)).length)]
      })),
      ...siteVpcPrefixes.map((prefix) => ({
        attrs: detailAttributes("vpcPrefix", prefix.id),
        cells: [resourceTitle(prefix.name, prefix.id), "FNN prefix", escapeHTML(vpcName(prefix.vpcId)), `<span class="mono">${escapeHTML(prefix.prefix)}</span>`, statusBadge(prefix.status), displayCount("instances", siteInstances.filter((instance) => instance.interfaces.some((iface) => iface.vpcPrefixId === prefix.id)).length)]
      }))
    ];
    const addressUnavailable = subnetCollection.state === "unavailable" && vpcPrefixCollection.state === "unavailable";
    const addressSummary = `${subnetCollection.label} subnets · ${vpcPrefixCollection.label} FNN prefixes`;
    const addressAction = canMutate("subnet", "create")
      ? workflowButton("Create address space", "create-address-space", { className: "text-link" }) : "";
    const infinibandRows = infinibandPartitions.map((partition) => ({
      attrs: detailAttributes("infinibandPartition", partition.id),
      cells: [resourceTitle(partition.name, partition.id), statusBadge(partition.status), escapeHTML(tenantName(partition.tenantId)), partition.interfaceCount ?? "Not returned", partition.instanceCount ?? "Not returned", `<span class="mono">${escapeHTML(partition.partitionKey || "Not assigned")}</span>`]
    }));
    const nvLinkRows = nvLinkPartitions.map((partition) => {
      const apiStats = partition.nvLinkLogicalPartitionStats || partition.stats;
      return {
        attrs: detailAttributes("nvLinkLogicalPartition", partition.id),
        cells: [resourceTitle(partition.name, partition.id), statusBadge(partition.status), escapeHTML(tenantName(partition.tenantId)), apiStats?.totalGpus ?? partition.totalGpus ?? "Not returned", apiStats?.totalDistinctInstances ?? partition.totalDistinctInstances ?? partition.instanceCount ?? "Not returned", partition.vpcCount ?? "Not returned", partition.relatedNVLinkDomainIds?.length ? partition.relatedNVLinkDomainIds.map((domain) => `<span class="mono">${escapeHTML(domain)}</span>`).join("<br/>") : "Not returned"]
      };
    });
    const infinibandAction = canMutate("infinibandPartition", "create")
      ? workflowButton("Create InfiniBand partition", "create-infiniband-partition", { className: "text-link" }) : "";
    const nvLinkAction = canMutate("nvLinkLogicalPartition", "create")
      ? workflowButton("Create NVLink partition", "create-nvlink-logical-partition", { className: "text-link" }) : "";
    const createVpcAllowed = canMutate("vpc", "create");
    return `${pageHeader("Network", "Build tenant connectivity from allocated IP space through VPCs, prefixes, interfaces, security, and managed fabrics.", createVpcAllowed ? "Create VPC" : "", "i-plus", createVpcAllowed ? "create-vpc" : "")}
      <div data-testid="vpc-total" data-total="${vpcs.length}" class="resource-grid" style="margin-bottom:18px">${vpcCards || `<div class="empty-state">${emptyCollectionMessage("vpcs", "The API returned no VPC records for this site.", "VPC inventory is unavailable for this site.")}</div>`}</div>
      <div class="content-grid">
        ${panel("Address spaces", addressUnavailable ? "Collections unavailable" : addressSummary, `<div data-testid="address-space-total" data-total="${addressRows.length}">${table(["Address space", "Kind", "VPC", "Prefix", "State", "Instances"], addressRows, "Address spaces", addressUnavailable ? "Subnet and VPC-prefix inventory is unavailable for this site." : "The API returned no subnet or VPC-prefix records for this site.")}</div>`, addressAction)}
        ${panel("Topology validation", "Checked again by NICo on submission", `<div class="panel-body summary-list" style="margin-top:0"><div class="summary-row"><span>VPCs returned</span><strong>${vpcCollection.label}</strong></div><div class="summary-row"><span>Classic subnets</span><strong>${subnetCollection.label}</strong></div><div class="summary-row"><span>FNN prefixes</span><strong>${vpcPrefixCollection.label}</strong></div><div class="summary-row"><span>Attached instances</span><strong>${displayCount("instances", siteInstances.filter((instance) => instance.vpcId).length)}</strong></div><div class="summary-row"><span>Validation source</span><strong>Loaded topology + NICo API</strong></div></div>`)}
      </div>
      <div class="content-grid" style="margin-top:18px">
        ${panel("InfiniBand partitions", collectionSummary(infinibandCollection), `<div data-testid="infiniband-partition-total" data-total="${infinibandPartitions.length}">${table(["Partition", "State", "Tenant", "Interfaces", "Instances", "Partition key"], infinibandRows, "InfiniBand partitions", emptyCollectionMessage("infinibandPartitions", "The API returned no InfiniBand partitions for this site.", "InfiniBand partition inventory is unavailable for this site."))}</div>`, infinibandAction)}
        ${panel("NVLink logical partitions", collectionSummary(nvLinkCollection), `<div data-testid="nvlink-partition-total" data-total="${nvLinkPartitions.length}">${table(["Partition", "State", "Tenant", "GPUs", "Instances", "VPC defaults", "Observed domains"], nvLinkRows, "NVLink logical partitions", emptyCollectionMessage("nvLinkLogicalPartitions", "The API returned no NVLink logical partitions for this site.", "NVLink logical partition inventory is unavailable for this site."))}</div>`, nvLinkAction)}
      </div>
      <div class="notice"><strong>Lifecycle tracking:</strong> these NICo mutations do not return Task IDs. The UI polls each canonical resource until <span class="mono">Ready</span>, <span class="mono">Error</span>, or deletion is confirmed by <span class="mono">404</span>.</div>`;
  }

  function renderOperations() {
    const taskRuns = scoped("taskRuns");
    const repairs = scoped("repairs");
    const activity = scoped("activity");
    const machines = scoped("machines");
    const taskRunCollection = displayState("taskRuns", taskRuns.length);
    const activityCollection = displayState("activity", activity.length);
    const machineCollection = displayState("machines", machines.length);
    const taskRows = taskRuns.map((run) => {
      const progress = taskProgress(run);
      const progressCell = progress === null
        ? '<span class="empty-value">Open task for detail stats</span>'
        : `<div class="progress-track" aria-label="${progress.percent}% processed"><div class="progress-fill" style="width:${progress.percent}%"></div></div>`;
      return { attrs: detailAttributes("task", run.id), cells: [resourceTitle(run.operationCode, run.id), statusBadge(run.status), progress ? `${progress.processedCount} / ${progress.targetCount}` : '<span class="empty-value">Detail required</span>', progressCell, escapeHTML(run.requestedBy || "Not returned"), relativeTime(run.startedAt)] };
    });
    const repairRows = repairs.map((repair) => ({ attrs: detailAttributes("repair", repair.id), cells: [resourceTitle(repair.summary || "No alert detail returned", repair.id), resourceTitle(byId("machines", repair.machineId)?.controllerMachineId || repair.machineId, repair.instanceId), statusBadge(repair.healthStatus || repair.status || "Unknown"), escapeHTML(repair.alertCount ?? "Not returned"), relativeTime(repair.observedAt || repair.openedAt)] }));
    const healthFindingsEmptyMessage = machineCollection.state === "unavailable"
      ? "Machine health findings are unavailable because machine inventory is unavailable."
      : machineCollection.state === "partial"
        ? "No health findings were present among returned machines; machine inventory is partial."
        : "No health findings were derived from returned machines.";
    const machineHealthCollectionSummary = machineCollection.state === "unavailable"
      ? "Machine inventory unavailable"
      : machineCollection.state === "partial"
        ? `${machineCollection.label} machine records returned · partial inventory`
        : `Derived from ${sourceLabel} machine health`;
    return `${pageHeader("Operations", "Monitor task runs, validations, firmware, credential rotations, repair cases, and operator activity.", "Start operation")}
      <div class="content-grid equal">
        ${panel("Task runs", taskRunCollection.state === "unavailable" ? "Collection unavailable" : `${taskRunCollection.label} records returned${taskRunCollection.state === "partial" ? " · partial collection" : ""}`, table(["Operation", "State", "Targets", "Progress", "Requested by", "Started"], taskRows, "Task runs", emptyCollectionMessage("taskRuns", "The API returned no task runs for this site.", "Task-run inventory is unavailable for this site.")), `<button class="text-link" data-view="hardware" data-hardware-tab="taskRuns">Manage task runs</button>`)}
        ${panel("Machine health findings", machineHealthCollectionSummary, table(["Finding", "Machine / instance", "Health", "Alerts", "Observed"], repairRows, "Machine health findings", healthFindingsEmptyMessage), `<button class="text-link" data-view="machines">View machines</button>`)}
      </div>
      ${panel("Audit activity", data.activityLoading ? "Loading audit activity…" : activityCollection.state === "unavailable" ? "Collection unavailable" : `${activityCollection.label} records returned${activityCollection.state === "partial" ? " · partial collection" : ""}`, `<ul class="activity-list">${activity.length ? activity.map((event) => `<li class="activity-item"><span class="activity-icon ${event.kind === "warning" ? "warning" : ""}">${icon(event.kind === "warning" ? "i-alert" : "i-check")}</span><div><div class="activity-title">${escapeHTML(event.title)}</div><div class="activity-meta">${escapeHTML(event.detail)}</div></div><span class="activity-time">${relativeTime(event.occurredAt)}</span></li>`).join("") : `<li class="empty-state">${data.activityLoading ? "Loading audit activity…" : activityCollection.state === "unavailable" ? "Audit activity is unavailable for this site." : "The API returned no audit records for this site."}</li>`}</ul>`, `<button class="text-link" data-demo-action="Export audit events">Export</button>`)}`;
  }

  function filteredComponents() {
    const query = state.componentQuery.trim().toLowerCase();
    return data.kubernetesComponents.filter((component) => {
      const stateMatch = state.componentState === "all" || component.state === state.componentState;
      const namespaceMatch = state.componentNamespace === "all" || component.namespace === state.componentNamespace;
      const text = [component.name, component.plane, component.namespace, component.kind, component.version, component.lastEvent].join(" ").toLowerCase();
      return stateMatch && namespaceMatch && (!query || text.includes(query));
    });
  }

  function renderPlatform() {
    const components = filteredComponents();
    const enabled = data.kubernetesComponents.filter((component) => component.state !== "Disabled");
    const healthy = enabled.filter((component) => ["Healthy", "Completed"].includes(component.state));
    const attention = enabled.filter((component) => ["Degraded", "Progressing"].includes(component.state));
    const namespaces = [...new Set(data.kubernetesComponents.map((component) => component.namespace))].sort();
    const planes = [...new Set(data.kubernetesComponents.map((component) => component.plane))];

    const planeCards = planes.map((plane) => {
      const members = data.kubernetesComponents.filter((component) => component.plane === plane);
      const unhealthy = members.filter((component) => ["Degraded", "Progressing"].includes(component.state)).length;
      const disabled = members.filter((component) => component.state === "Disabled").length;
      const ready = members.filter((component) => ["Healthy", "Completed"].includes(component.state)).length;
      const planeState = unhealthy
        ? `<span class="badge danger">${unhealthy} attention</span>`
        : ready ? statusBadge("Healthy") : disabled ? statusBadge("Disabled") : statusBadge("No data");
      return `<article class="resource-card">
        <div class="resource-card-top"><h3>${escapeHTML(plane)}</h3>${planeState}</div>
        <p>${members.length} Kubernetes resources represented</p>
        <div class="summary-list">
          <div class="summary-row"><span>Healthy / complete</span><strong>${ready}</strong></div>
          <div class="summary-row"><span>Needs attention</span><strong>${unhealthy}</strong></div>
          <div class="summary-row"><span>Disabled</span><strong>${disabled}</strong></div>
        </div>
      </article>`;
    }).join("");

    const rows = components.map((component) => ({
      attrs: detailAttributes("component", component.id),
      cells: [
        resourceTitle(component.name, component.plane),
        `<span class="mono">${escapeHTML(component.namespace)}</span>`,
        escapeHTML(component.kind),
        component.state === "Disabled" ? "—" : component.kind === "Job" ? "Complete" : `${component.ready} / ${component.desired}`,
        statusBadge(component.state),
        resourceTitle(component.version, component.age),
        escapeHTML(component.lastEvent)
      ]
    }));

    const toolbar = `<div class="table-toolbar"><div class="filter-row">
      <label class="input-wrap">${icon("i-search")}<input id="component-search" class="input" value="${escapeHTML(state.componentQuery)}" placeholder="Filter components" /></label>
      <select id="component-state" class="select" aria-label="Filter component state"><option value="all">All states</option>${["Healthy", "Progressing", "Degraded", "Completed", "Disabled"].map((value) => `<option ${state.componentState === value ? "selected" : ""}>${value}</option>`).join("")}</select>
      <select id="component-namespace" class="select" aria-label="Filter namespace"><option value="all">All namespaces</option>${namespaces.map((namespace) => `<option ${state.componentNamespace === namespace ? "selected" : ""}>${escapeHTML(namespace)}</option>`).join("")}</select>
    </div><button class="button" data-refresh>${icon("i-refresh")}Refresh status</button></div>`;

    const platformSummary = kubernetesStatus.loading
      ? { warning: false, title: "Loading Kubernetes workload status…", detail: "You can continue using the other pages while this finishes.", source: "Loading" }
      : !kubernetesStatus.enabled
      ? { warning: true, title: "Kubernetes status collection is disabled.", detail: "Enable the read-only Kubernetes status proxy to assess platform service health.", source: runtime.dataMode === "mock" ? "Mock fixture" : "Live collection disabled" }
      : !kubernetesStatus.available
        ? { warning: true, title: "Kubernetes workload status is unavailable.", detail: kubernetesStatus.error || "The read-only Kubernetes status request failed.", source: "Live collection unavailable" }
        : !kubernetesStatus.complete
          ? { warning: true, title: "Kubernetes workload status is partial.", detail: `${healthy.length} of ${enabled.length} returned workload resources are healthy or complete. ${kubernetesStatus.error}`, source: `${runtime.dataMode === "mock" ? "Mock fixture" : "Live cluster"} · partial collection` }
          : !enabled.length
            ? { warning: true, title: "No enabled workload resources were returned.", detail: "The Kubernetes collections succeeded but did not establish platform health.", source: `${runtime.dataMode === "mock" ? "Mock fixture" : "Live cluster"} · successful empty collection` }
            : { warning: attention.length > 0, title: attention.length ? `${attention.length} components need attention.` : "All enabled components are healthy or complete.", detail: `${healthy.length} of ${enabled.length} enabled workload resources are healthy or complete.`, source: `${runtime.dataMode === "mock" ? "Mock fixture" : "Live cluster"} · ${namespaces.length} namespaces` };
    const countValue = (value) => kubernetesStatus.available ? value : "—";
    const platformRestartCount = kubernetesStatus.podsAvailable === false || enabled.some((component) => component.restarts === null)
      ? null
      : enabled.reduce((sum, component) => sum + component.restarts, 0);

    return `${pageHeader("Kubernetes components", "Manage and inspect the Kubernetes workloads, operators, data services, networking, and lifecycle jobs that make up the NICo platform.", "")}
      <div class="notice ${platformSummary.warning ? "notice-warning" : ""}">${icon(platformSummary.warning ? "i-alert" : "i-check")}<span><strong>${escapeHTML(platformSummary.title)}</strong> ${escapeHTML(platformSummary.detail)}</span><span class="notice-time">${escapeHTML(platformSummary.source)}</span></div>
      <div class="metric-grid">
        ${metric("Enabled resources", countValue(enabled.length), kubernetesStatus.available ? `${data.kubernetesComponents.length - enabled.length} optional resources disabled` : "Status not available", "", "i-grid")}
        ${metric("Healthy / complete", countValue(healthy.length), "Ready workloads and finished jobs", "success", "i-check")}
        ${metric("Needs attention", countValue(attention.length), "Degraded or progressing", "danger", "i-alert")}
        ${metric("Pod restarts", countValue(platformRestartCount === null ? "—" : platformRestartCount), platformRestartCount === null ? "Pod collection not returned" : "Across represented workloads", "warning", "i-refresh")}
        ${metric("Namespaces", countValue(namespaces.length), "Core, REST, data, network, DPF", "", "i-network")}
      </div>
      <div class="resource-grid platform-plane-grid" style="margin-bottom:18px">${planeCards || '<div class="empty-state">No Kubernetes workload records are available.</div>'}</div>
      ${panel("Component inventory", `${components.length} matching resources`, `${toolbar}${table(["Component / plane", "Namespace", "Kind", "Ready", "State", "Version / age", "Last observation"], rows, "NICo Kubernetes component inventory")}`, `<button class="text-link" data-demo-action="Export Kubernetes state">Export state</button>`)}
      <div class="action-note"><strong>State model:</strong> readiness comes from Deployment, StatefulSet, DaemonSet, and Job status, with Pod data used for restart counts. Service reachability, certificates, secrets, Vault seal state, database availability, and DNS checks should be layered on top of workload readiness.</div>`;
  }

  function renderConfiguration() {
    const operatingSystems = scoped("operatingSystems");
    const sshKeyGroups = scoped("sshKeyGroups");
    const operatingSystemCollection = displayState("operatingSystems", operatingSystems.length);
    const sshKeyGroupCollection = displayState("sshKeyGroups", sshKeyGroups.length);
    const osRows = operatingSystems.map((os) => ({ attrs: detailAttributes("os", os.id), cells: [resourceTitle(os.name, os.id), statusBadge(os.status), escapeHTML(os.siteCount), `<span class="mono">${escapeHTML(os.ipxeTemplateId)}</span>`] }));
    const keyRows = sshKeyGroups.map((group) => ({ attrs: detailAttributes("ssh", group.id), cells: [resourceTitle(group.name, group.id), statusBadge(group.status), escapeHTML(group.keyCount), escapeHTML(group.siteCount)] }));
    return `${pageHeader("Configuration", "Manage the reusable artifacts and trust settings required by infrastructure and tenant workflows.", "Add configuration")}
      <div class="section-stack">
        ${panel("Operating systems and iPXE", collectionSummary(operatingSystemCollection), table(["Operating system", "State", "Sites", "iPXE template"], osRows, "Operating systems", emptyCollectionMessage("operatingSystems", "The API returned no operating-system records for this site.", "Operating-system inventory is unavailable for this site.")), canMutate("operatingSystem", "create") ? workflowButton("Register OS", "create-operating-system", { className: "text-link" }) : "")}
        <div class="content-grid equal">
          ${panel("SSH key groups", collectionSummary(sshKeyGroupCollection), table(["Key group", "State", "Keys", "Sites"], keyRows, "SSH key groups", emptyCollectionMessage("sshKeyGroups", "The API returned no SSH key-group records for this site.", "SSH key-group inventory is unavailable for this site.")), `<button class="text-link" data-demo-action="Create SSH key group">Create group</button>`)}
          ${panel("Credentials and identity", "Inventory unsupported by the NICo REST contract", '<div class="empty-state"><strong>Credential inventory is not exposed by this API.</strong><br/>NICo supports credential mutations and per-site rotation convergence status, but it does not provide a credential-list endpoint. No empty inventory or rotation action is inferred here.</div>')}
        </div>
      </div>`;
  }

  const renderers = {
    "software-stack": () => `${pageHeader("Software stack", "Explore compute services, infrastructure control, and the simulation behind the demo.")}<div id="software-stack-content">${window.NICO_SOFTWARE_STACK.render()}</div>`,
    onboarding: renderOnboarding,
    hardware: () => `${infrastructureHeader()}<div id="hardware-content"></div>`,
    overview: renderOverview,
    platform: renderPlatform,
    sites: renderSites,
    machines: renderMachines,
    tenants: renderTenants,
    instances: renderInstances,
    network: renderNetwork,
    operations: renderOperations,
    configuration: renderConfiguration
  };

  function routeFromHash() {
    return routes.parseHash(window.location.hash);
  }

  function pageRoute(view = state.view) {
    return {
      perspective: operatorContext().activePerspective,
      view,
      siteId: state.activeSiteId === allSitesScope ? "all" : state.activeSiteId,
      ...(view === "hardware" ? { hardwareResource: hardware?.getRoute().resource || "expectedRacks" } : {})
    };
  }

  function visibleRelatedMachine(id) {
    const item = relatedMachineDetails.get(id)?.item;
    return item && belongsToCurrentTenant("machines", item) ? item : null;
  }

  function resourceForRoute(kind, id) {
    const definition = routes.resourceDefinitions[kind];
    return definition ? byId(definition.collection, id)
      || (kind === "machine" ? visibleRelatedMachine(id) : null) : null;
  }

  function resourceRoute(kind, id) {
    const definition = routes.resourceDefinitions[kind];
    if (!definition) return null;
    const item = resourceForRoute(kind, id);
    return {
      ...pageRoute(definition.view), kind, id,
      siteId: kind === "site" ? id : item?.siteId || pageRoute().siteId
    };
  }

  function writeRoute(route, replace = false) {
    const hash = routes.formatHash(route);
    if (hash && window.location.hash !== hash) window.history[replace ? "replaceState" : "pushState"](null, "", hash);
    appliedHash = window.location.hash;
  }

  function clearPerspectiveState() {
    closeDrawer({ updateRoute: false });
    clearResourceDetailStates();
    for (const [cache, generations] of [[relatedMachineDetails, relatedMachineGenerations], [instanceTypeAssociations, instanceTypeAssociationGenerations], [instanceHistory, instanceHistoryGenerations]]) {
      generations.forEach((generation, key) => generations.set(key, generation + 1));
      cache.clear();
    }
    providerPollGenerations.clear();
    instancePollGenerations.clear();
    associationPollGenerations.clear();
    state.machinePage = 1;
  }

  function applyRoute() {
    const route = routeFromHash();
    const legacyRackRoute = route.legacy && route.view === "hardware" && route.hardwareResource === "racks";
    state.view = route.view;
    if (route.perspective && (operatorContext().availablePerspectives.includes(route.perspective)
      || route.perspective === "read-only" && operatorContext().activePerspective === "read-only")
      && route.perspective !== state.operatorPerspective) {
      closeWorkflowDialog();
      clearPerspectiveState();
      state.operatorPerspective = route.perspective;
    }
    if (route.siteId) state.activeSiteId = route.siteId === "all" ? allSitesScope : route.siteId;
    else {
      const item = legacyRackRoute ? byId("racks", route.id) : resourceForRoute(route.kind, route.id);
      const siteId = route.kind === "site" ? item?.id : item?.siteId;
      if (siteId) state.activeSiteId = siteId;
      if (legacyRackRoute && siteId) route.siteId = siteId;
    }
    if (legacyRackRoute && !routeProblem(route)) {
      writeRoute({ ...route, perspective: operatorContext().activePerspective }, true);
    }
    appliedHash = window.location.hash;
    return renderCurrentView();
  }

  function routeProblem(route) {
    if (!route.valid) return "This resource link is invalid. Choose a page from the navigation.";
    const context = operatorContext();
    if (route.perspective && route.perspective !== context.activePerspective) {
      return `The ${route.perspective} perspective in this link is unavailable to the current API identity.`;
    }
    const item = resourceForRoute(route.kind, route.id);
    const itemSiteId = route.kind === "site" ? item?.id : item?.siteId;
    if (route.siteId && route.siteId !== "all") {
      if (item?.siteIds?.length && !item.siteIds.includes(route.siteId)) return "The resource is unavailable in the site specified by this link.";
      if (itemSiteId && itemSiteId !== route.siteId) return "The resource is unavailable in the site specified by this link.";
      if (!byId("sites", route.siteId) && itemSiteId !== route.siteId) return "The site specified by this link is unavailable to the current API identity.";
    }
    if (route.kind && !item) return "This resource is unavailable. It may have been deleted, could not be loaded, or is outside the current API identity's scope.";
    return "";
  }

  function hydrateRoutedMachine(route) {
    if (!route.valid || route.kind !== "machine" || !route.id
      || route.perspective && route.perspective !== operatorContext().activePerspective
      || byId("machines", route.id) || relatedMachineDetails.has(route.id)) return null;
    const instance = visibleItems("instances").find((item) => item.machineId === route.id
      && (!route.siteId || route.siteId === "all" || item.siteId === route.siteId));
    if (!instance) return null;
    const hash = window.location.hash;
    const pending = requestInstanceMachine(instance);
    if (pending) void pending.then(() => {
      if (window.location.hash === hash && !refreshStopped) renderCurrentView({ background: true });
    });
    return pending;
  }

  function renderCurrentView(options = {}) {
    const main = document.getElementById("main-content");
    const route = routeFromHash();
    hydrateRoutedMachine(route);
    const problem = routeProblem(route);
    if (!problem && route.siteId) state.activeSiteId = route.siteId === "all" ? allSitesScope : route.siteId;
    const authorizedSites = visibleItems("sites");
    if (state.activeSiteId !== allSitesScope && !authorizedSites.some((site) => site.id === state.activeSiteId)) {
      state.activeSiteId = route.siteId ? allSitesScope : authorizedSites[0]?.id || allSitesScope;
    }
    const hardwareHost = document.getElementById("hardware-content");
    if (!problem && options.background && state.view === "hardware" && hardwareHost) {
      renderNavigation();
      bindNavigationEvents();
      const remount = hardware?.mount(hardwareHost);
      const hash = window.location.hash;
      if (remount && route.hardwareResource) void remount.then(() => {
        if (window.location.hash === hash && !refreshStopped) return hardware.navigateRoute({ resource: route.hardwareResource, id: route.id });
      });
      return;
    }
    if (!problem && options.background && state.view === "software-stack" && document.getElementById("software-stack-content")) {
      renderNavigation();
      bindNavigationEvents();
      return;
    }
    const focused = document.activeElement;
    const focusState = options.background && focused?.id
      ? { id: focused.id, start: focused.selectionStart, end: focused.selectionEnd, direction: focused.selectionDirection } : null;
    const scrollTop = main.scrollTop;
    hardware?.unmount();
    window.NICO_SOFTWARE_STACK?.unmount();
    const preservedDrawer = options.preserveDrawer ? activeDrawer : null;
    renderNavigation();
    const renderer = renderers[state.view] || renderOverview;
    const notice = problem ? `<div class="notice notice-warning" role="status" data-testid="route-unavailable">${escapeHTML(problem)}</div>` : "";
    // A scoped link must never silently fall back to broader inventory.
    main.innerHTML = `<section class="page active">${notice}${problem ? "" : (state.view === "software-stack" ? "" : renderLoadWarning()) + renderer()}</section>`;
    bindPageEvents();
    syncDiscoveryWatches();
    if (!problem && state.view === "software-stack") window.NICO_SOFTWARE_STACK.mount(document.getElementById("software-stack-content"));
    if (!problem && state.view === "hardware") {
      hardware?.mount(document.getElementById("hardware-content"));
      if (route.hardwareResource) void hardware?.navigateRoute({ resource: route.hardwareResource, id: route.id });
    }
    let detailRequest = null;
    if (!problem && route.kind && route.id) {
      detailRequest = openDrawer(route.kind, route.id, { updateRoute: false });
    } else if (!problem && preservedDrawer && detailsFor(preservedDrawer.kind, preservedDrawer.id)) {
      activeDrawer = preservedDrawer;
      renderDrawer(preservedDrawer.kind, preservedDrawer.id);
    } else {
      closeDrawer({ updateRoute: false });
    }
    if (options.background) {
      main.scrollTop = scrollTop;
      const replacement = focusState && document.getElementById(focusState.id);
      replacement?.focus({ preventScroll: true });
      if (typeof focusState?.start === "number") replacement?.setSelectionRange?.(focusState.start, focusState.end, focusState.direction);
    }
    return detailRequest;
  }

  function navigate(view) {
    if (bulkRunning || hardware?.isBusy()) return;
    if (!Object.prototype.hasOwnProperty.call(renderers, view)) return;
    writeRoute(pageRoute(view));
    applyRoute();
    document.getElementById("main-content").scrollTop = 0;
  }

  const taskDetailKey = (run) => `${run.siteId || ""}\u0000${run.id}`;

  function cancelTaskDetailRequest() {
    if (!taskDetailRequest) return;
    taskDetailGeneration += 1;
    taskDetailRequest.controller?.abort();
    taskDetailRequest.cancel();
    taskDetailRequest = null;
    if (taskDetailState.status === "loading") taskDetailState = { ...taskDetailState, status: "idle", promise: null };
  }

  function requestTaskDetail(run) {
    if (!run || hasCompleteTaskDetail(run) || typeof runtime.loadTaskRunDetail !== "function") return null;
    const key = taskDetailKey(run);
    if (!run.siteId) {
      taskDetailState = {
        key,
        status: "error",
        detail: null,
        error: { status: 0, message: "Task detail cannot be requested because the task run has no site ID" },
        promise: null
      };
      return null;
    }
    if (taskDetailState.key === key && taskDetailState.status !== "idle") return taskDetailState.promise;

    cancelTaskDetailRequest();
    const generation = ++taskDetailGeneration;
    const controller = typeof AbortController === "function" ? new AbortController() : null;
    const configuredTimeout = Number(runtime.taskDetailTimeoutMs);
    const timeoutMs = Number.isFinite(configuredTimeout) && configuredTimeout > 0 ? configuredTimeout : 15000;
    let timedOut = false;
    let timeoutId;
    const timeout = new Promise((unused, reject) => {
      timeoutId = setTimeout(() => {
        timedOut = true;
        controller?.abort();
        reject(new Error(`Task detail request timed out after ${timeoutMs}ms`));
      }, timeoutMs);
    });
    let cancel;
    const cancellation = new Promise((resolve) => { cancel = resolve; });
    const request = Promise.resolve().then(() => runtime.loadTaskRunDetail(run.id, run.siteId, { signal: controller?.signal }));
    const promise = Promise.race([request, timeout, cancellation])
      .then((detail) => {
        if (generation !== taskDetailGeneration) return;
        if (!detail || typeof detail !== "object" || Array.isArray(detail)) {
          throw new Error("NICo API returned an invalid task detail payload");
        }
        if (detail.id !== run.id) throw new Error("NICo API returned task detail for a different task run");
        if (detail.siteId && detail.siteId !== run.siteId) throw new Error("NICo API returned task detail for a different site");
        taskDetailState = { key, status: "loaded", detail, error: null, promise: null };
      })
      .catch((error) => {
        if (generation !== taskDetailGeneration) return;
        taskDetailState = {
          key,
          status: "error",
          detail: null,
          error: timedOut ? { status: 0, message: `Task detail request timed out after ${timeoutMs}ms` } : structuredDetailError(error),
          promise: null
        };
      })
      .then(() => {
        if (generation === taskDetailGeneration && activeDrawer?.kind === "task" && activeDrawer.id === run.id) renderDrawer("task", run.id);
      })
      .finally(() => {
        clearTimeout(timeoutId);
        if (generation === taskDetailGeneration) taskDetailRequest = null;
      });
    taskDetailState = { key, status: "loading", detail: null, error: null, promise };
    taskDetailRequest = { controller, timeoutId, generation, cancel };
    return promise;
  }

  function requestInstanceHistory(id, options = {}) {
    const existing = instanceHistory.get(id);
    if (!mutationClient?.getInstanceStatusHistory) return null;
    if (!options.force && existing && ["loading", "loaded"].includes(existing.status)) return existing.promise || null;
    const generation = (instanceHistoryGenerations.get(id) || 0) + 1;
    instanceHistoryGenerations.set(id, generation);
    const stateValue = { status: "loading", items: existing?.items || [], error: null, promise: null };
    const promise = mutationClient.getInstanceStatusHistory(id)
      .then((items) => {
        if (generation !== instanceHistoryGenerations.get(id)) return;
        const adapted = globalThis.NICO_ADAPTERS?.adaptStatusHistory
          ? globalThis.NICO_ADAPTERS.adaptStatusHistory(items) : (Array.isArray(items) ? items : items?.items || []);
        instanceHistory.set(id, { status: "loaded", items: adapted, error: null, promise: null });
      })
      .catch((error) => {
        if (generation !== instanceHistoryGenerations.get(id)) return;
        if (error?.status === 404 && options.requireCanonicalResponse !== true) instanceHistory.set(id, { status: "loaded", items: [], error: null, promise: null });
        else instanceHistory.set(id, { status: "error", items: stateValue.items, error: structuredDetailError(error), promise: null });
      })
      .then(() => {
        if (generation === instanceHistoryGenerations.get(id) && activeDrawer?.kind === "instance" && activeDrawer.id === id) renderDrawer("instance", id);
      });
    stateValue.promise = promise;
    instanceHistory.set(id, stateValue);
    return promise;
  }

  function adaptRelatedMachine(raw, instance) {
    const alerts = Array.isArray(raw?.health?.alerts) ? raw.health.alerts : [];
    const successes = Array.isArray(raw?.health?.successes) ? raw.health.successes : [];
    const healthStatus = alerts.length ? "Degraded" : successes.length ? "Healthy" : "Unknown";
    return {
      id: raw?.id || instance?.machineId || "",
      controllerMachineId: raw?.controllerMachineId || raw?.id || instance?.machineId || "",
      hostname: raw?.hostname || "",
      controllerMachineType: raw?.controllerMachineType ?? null,
      hwSkuDeviceType: raw?.hwSkuDeviceType ?? null,
      siteId: raw?.siteId || instance?.siteId || "",
      instanceTypeId: raw?.instanceTypeId || instance?.instanceTypeId || "",
      instanceId: raw?.instanceId || instance?.id || null,
      tenantId: raw?.tenantId || instance?.tenantId || null,
      allocationStatus: "Allocated",
      isUsableByTenant: typeof raw?.isUsableByTenant === "boolean" ? raw.isUsableByTenant : null,
      status: typeof raw?.status === "string" ? raw.status : raw?.status?.status || "Unknown",
      health: {
        status: healthStatus,
        source: raw?.health?.source || "",
        observedAt: raw?.health?.observedAt || null,
        successes,
        alerts,
        alertCount: alerts.length,
        summary: alerts.map((alert) => alert?.message || alert?.id).filter(Boolean).join("; ")
      },
      placementInRack: { rackId: raw?.rackId || "", rackName: raw?.rackId || "Unplaced", rackUnit: "—" },
      metadata: {
        serialNumber: raw?.serialNumber || "Not returned",
        bmcIp: raw?.bmcIp || raw?.bmc?.ipAddress || "Not returned",
        powerState: raw?.powerStatus || "Not returned"
      },
      associatedDpuMachineIds: Array.isArray(raw?.dpuMachineIds) ? raw.dpuMachineIds : [],
      lastSeenAt: raw?.health?.observedAt || null,
      updatedAt: raw?.updated || null
    };
  }

  function requestInstanceMachine(instance, options = {}) {
    const machineId = instance?.machineId;
    if (!machineId || byId("machines", machineId) || !mutationClient?.getMachine) return null;
    const existing = relatedMachineDetails.get(machineId);
    if (!options.force && existing && ["loading", "loaded"].includes(existing.status)) return existing.promise || null;
    const generation = (relatedMachineGenerations.get(machineId) || 0) + 1;
    relatedMachineGenerations.set(machineId, generation);
    const stateValue = { status: "loading", item: existing?.item || null, error: null, promise: null };
    const promise = mutationClient.getMachine(machineId)
      .then((raw) => {
        if (generation !== relatedMachineGenerations.get(machineId)) return;
        if (!raw || Array.isArray(raw) || raw.id !== machineId) throw new Error("NICo returned an invalid related Machine detail");
        if (!raw.instanceId || raw.instanceId !== instance.id) throw new Error("NICo returned a Machine without the exact requested Instance attachment");
        if (!raw.tenantId || raw.tenantId !== instance.tenantId) throw new Error("NICo returned a Machine without the exact requested Tenant attachment");
        if (instance.siteId && raw.siteId !== instance.siteId) throw new Error("NICo returned a Machine from a different Site");
        relatedMachineDetails.set(machineId, { status: "loaded", item: adaptRelatedMachine(raw, instance), error: null, promise: null });
      })
      .catch((error) => {
        if (generation === relatedMachineGenerations.get(machineId)) relatedMachineDetails.set(machineId, { status: "error", item: null, error: structuredDetailError(error), promise: null });
      })
      .then(() => {
        if (generation === relatedMachineGenerations.get(machineId) && ((activeDrawer?.kind === "instance" && activeDrawer.id === instance.id) || (activeDrawer?.kind === "machine" && activeDrawer.id === machineId))) {
          renderDrawer(activeDrawer.kind, activeDrawer.id);
        }
      });
    stateValue.promise = promise;
    relatedMachineDetails.set(machineId, stateValue);
    return promise;
  }

  function adaptInstanceTypeAssociations(raw, instanceTypeId, label = "machine association") {
    const associations = globalThis.NICO_ADAPTERS?.adaptMachineInstanceTypes
      ? globalThis.NICO_ADAPTERS.adaptMachineInstanceTypes(raw, instanceTypeId)
      : Array.isArray(raw) ? raw : raw?.items || [];
    if (associations.some((association) => !association?.machineId || association.instanceTypeId !== instanceTypeId)) {
      const error = new Error(`NICo returned a malformed or cross-type ${label}`);
      error.invalidPayload = true;
      throw error;
    }
    return associations;
  }

  function requestInstanceTypeAssociations(id, options = {}) {
    const existing = instanceTypeAssociations.get(id);
    if (!canMutate("machineAssociation", "read") || !mutationClient?.getInstanceTypeMachineAssociations) return null;
    if (!options.force && existing && ["loading", "loaded"].includes(existing.status)) return existing.promise || null;
    const generation = (instanceTypeAssociationGenerations.get(id) || 0) + 1;
    instanceTypeAssociationGenerations.set(id, generation);
    const stateValue = { status: "loading", items: existing?.items || [], error: null, promise: null };
    const promise = mutationClient.getInstanceTypeMachineAssociations(id)
      .then((items) => {
        if (generation !== instanceTypeAssociationGenerations.get(id)) return;
        const adapted = adaptInstanceTypeAssociations(items, id);
        instanceTypeAssociations.set(id, { status: "loaded", items: adapted, error: null, promise: null });
      })
      .catch((error) => {
        if (generation === instanceTypeAssociationGenerations.get(id)) instanceTypeAssociations.set(id, { status: "error", items: stateValue.items, error: structuredDetailError(error), promise: null });
      })
      .then(() => {
        if (generation === instanceTypeAssociationGenerations.get(id) && activeDrawer?.kind === "instanceType" && activeDrawer.id === id) renderDrawer("instanceType", id);
      });
    stateValue.promise = promise;
    instanceTypeAssociations.set(id, stateValue);
    return promise;
  }

  const resourceDetailKey = (kind, id) => `${kind}\u0000${id}`;

  function clearResourceDetailStates() {
    resourceDetailStates.forEach((_, key) => {
      resourceDetailGenerations.set(key, (resourceDetailGenerations.get(key) || 0) + 1);
    });
    resourceDetailStates.clear();
  }

  function deleteResourceDetailState(key) {
    resourceDetailGenerations.set(key, (resourceDetailGenerations.get(key) || 0) + 1);
    resourceDetailStates.delete(key);
  }

  function replaceAdaptedResource(kind, raw, expectedId = "") {
    const definitions = {
      expectedMachine: {
        collection: "expectedMachines",
        adapter: "adaptExpectedMachine"
      },
      ipBlock: {
        collection: "ipBlocks",
        adapter: "adaptIPBlock"
      },
      operatingSystem: {
        collection: "operatingSystems",
        adapter: "adaptOperatingSystem"
      },
      tenant: {
        collection: "tenantAccounts",
        adapter: "adaptTenantAccount",
        options: { allocations: data.allocations, loadWarnings: data.loadWarnings }
      },
      allocation: {
        collection: "allocations",
        adapter: "adaptAllocation",
        options: { instances: data.instances, loadWarnings: data.loadWarnings }
      },
      instanceType: {
        collection: "instanceTypes",
        adapter: "adaptInstanceType",
        options: {
          machines: operatorContext().activePerspective === "tenant" ? visibleItems("machines") : data.machines,
          loadWarnings: data.loadWarnings
        }
      },
      vpc: {
        collection: "vpcs",
        adapter: "adaptVPC",
        options: { instances: data.instances, subnets: data.subnets, vpcPrefixes: data.vpcPrefixes, loadWarnings: data.loadWarnings }
      },
      subnet: {
        collection: "subnets",
        adapter: "adaptSubnet",
        options: { instances: data.instances, vpcs: data.vpcs, loadWarnings: data.loadWarnings }
      },
      vpcPrefix: {
        collection: "vpcPrefixes",
        adapter: "adaptVPCPrefix",
        options: { instances: data.instances, vpcs: data.vpcs, loadWarnings: data.loadWarnings }
      },
      infinibandPartition: {
        collection: "infinibandPartitions",
        adapter: "adaptInfiniBandPartition",
        options: { instances: data.instances, loadWarnings: data.loadWarnings }
      },
      nvLinkLogicalPartition: {
        collection: "nvLinkLogicalPartitions",
        adapter: "adaptNVLinkLogicalPartition",
        options: { instances: data.instances, vpcs: data.vpcs, loadWarnings: data.loadWarnings }
      }
    };
    if (kind === "instance") {
      const adapter = globalThis.NICO_ADAPTERS?.adaptInstance;
      const adapted = adapter ? adapter(raw) : raw;
      if (!adapted?.id || (expectedId && adapted.id !== expectedId)) return null;
      const index = data.instances.findIndex((item) => item.id === adapted.id);
      if (index >= 0) data.instances.splice(index, 1, adapted);
      else data.instances.push(adapted);
      return adapted;
    }
    const definition = definitions[kind];
    if (!definition) return null;
    const previous = byId(definition.collection, expectedId);
    const adapter = globalThis.NICO_ADAPTERS?.[definition.adapter];
    const adapterOptions = kind === "nvLinkLogicalPartition" && previous
      ? { ...definition.options, associationPartition: previous }
      : definition.options;
    const adapted = adapter ? adapter(raw, adapterOptions) : raw;
    if (!adapted?.id || (expectedId && adapted.id !== expectedId)) return null;
    if (kind === "instanceType" && operatorContext().activePerspective === "provider"
      && !Object.prototype.hasOwnProperty.call(raw, "allocationStats") && previous?.allocationStats?.source === "api") {
      adapted.allocationStats = previous.allocationStats;
    }
    const collection = data[definition.collection];
    const index = collection.findIndex((item) => item.id === adapted.id);
    if (index >= 0) collection.splice(index, 1, adapted);
    else collection.push(adapted);
    return adapted;
  }

  function requestResourceDetail(kind, id, options = {}) {
    const key = resourceDetailKey(kind, id);
    const existing = resourceDetailStates.get(key);
    if (!options.force && existing && ["loading", "loaded"].includes(existing.status)) {
      return existing.promise || Promise.resolve(existing.item);
    }
    const loaders = {
      tenant: mutationClient?.getTenantAccount ? () => mutationClient.getTenantAccount(id) : null,
      allocation: mutationClient?.getAllocation ? () => mutationClient.getAllocation(id) : null,
      instanceType: mutationClient?.getInstanceType ? () => mutationClient.getInstanceType(id, operatorContext().activePerspective === "tenant" ? { includeAllocationStats: true } : undefined) : null,
      instance: mutationClient?.getInstance ? async () => {
        const detail = await mutationClient.getInstance(id);
        const [infinibandInterfaces, nvLinkInterfaces] = await Promise.all([
          mutationClient.getInstanceInfiniBandInterfaces ? mutationClient.getInstanceInfiniBandInterfaces(id) : detail?.infinibandInterfaces,
          mutationClient.getInstanceNVLinkInterfaces ? mutationClient.getInstanceNVLinkInterfaces(id) : detail?.nvLinkInterfaces
        ]);
        return {
          ...detail,
          ...(Array.isArray(infinibandInterfaces) ? { infinibandInterfaces } : {}),
          ...(Array.isArray(nvLinkInterfaces) ? { nvLinkInterfaces } : {})
        };
      } : null,
      vpc: mutationClient?.getVPC ? () => mutationClient.getVPC(id) : null,
      subnet: mutationClient?.getSubnet ? () => mutationClient.getSubnet(id, { includeUsageStats: true }) : null,
      vpcPrefix: mutationClient?.getVPCPrefix ? () => mutationClient.getVPCPrefix(id, { includeUsageStats: true }) : null,
      infinibandPartition: mutationClient?.getInfiniBandPartition ? () => mutationClient.getInfiniBandPartition(id) : null,
      nvLinkLogicalPartition: mutationClient?.getNVLinkLogicalPartition ? () => mutationClient.getNVLinkLogicalPartition(id, { includeStats: true, includeInterfaces: true, includeVpcs: true }) : null
    };
    const loader = loaders[kind];
    if (!loader || !id) return null;
    const generation = (resourceDetailGenerations.get(key) || 0) + 1;
    resourceDetailGenerations.set(key, generation);
    const stateValue = { status: "loading", item: existing?.item || null, error: null, promise: null, generation };
    const promise = Promise.resolve().then(loader)
      .then((raw) => {
        if (resourceDetailGenerations.get(key) !== generation || resourceDetailStates.get(key)?.generation !== generation) return null;
        if (!raw || typeof raw !== "object" || Array.isArray(raw)) throw new Error("NICo returned an invalid resource detail payload");
        const adapted = replaceAdaptedResource(kind, raw, id);
        if (!adapted?.id || adapted.id !== id) throw new Error("NICo returned detail for a different resource");
        resourceDetailStates.set(key, { status: "loaded", item: adapted, error: null, promise: null, generation });
        return adapted;
      })
      .catch((error) => {
        if (resourceDetailGenerations.get(key) === generation && resourceDetailStates.get(key)?.generation === generation) {
          resourceDetailStates.set(key, { status: "error", item: null, error: structuredDetailError(error), promise: null, generation });
        }
        return null;
      })
      .then((adapted) => {
        if (resourceDetailGenerations.get(key) === generation && resourceDetailStates.get(key)?.generation === generation && activeDrawer?.kind === kind && activeDrawer.id === id) {
          renderDrawer(kind, id);
        }
        return adapted;
      });
    stateValue.promise = promise;
    resourceDetailStates.set(key, stateValue);
    return promise;
  }

  function detailsFor(kind, id) {
    if (kind === "component") {
      const component = byId("kubernetesComponents", id);
      if (!component) return null;
      const workloadActions = ["Deployment", "StatefulSet", "DaemonSet"].includes(component.kind)
        ? ["View pods", "View logs", "Restart rollout"]
        : component.state === "Disabled" ? ["Review values", "Enable component"] : ["View conditions", "View YAML"];
      return {
        eyebrow: "Kubernetes component",
        title: component.name,
        status: component.state,
        actions: workloadActions,
        sections: [
          ["Resource", [["Plane", component.plane], ["Namespace", component.namespace], ["Kind", component.kind], ["Version", component.version]]],
          ["Runtime state", [["Ready", component.state === "Disabled" ? "Not installed" : `${component.ready} / ${component.desired}`], ["Restarts", component.restarts === null ? "Not returned" : component.restarts], ["Age", component.age], ["Health", component.state]]],
          ["Last observation", [["Result", component.lastEvent], ["Source", "Read-only Kubernetes status API"], ["Environment", runtime.dataMode === "mock" ? "Explicit mock mode" : "Live cluster"]]]
        ]
      };
    }
    if (kind === "machine") {
      const machine = redactMachineForPerspective(infrastructureMachines().find((item) => !item.expectedOnly && item.id === id) || byId("machines", id) || visibleRelatedMachine(id));
      if (!machine) return null;
      return {
        eyebrow: "Machine details",
        title: machine.displayName || machine.hostname || machine.controllerMachineId,
        status: machine.status,
        summary: hardwareView.resourceSummary(machine, "machines", { siteName: byId("sites", machine.siteId)?.name || machine.siteId, sourceLabel: runtime.dataMode === "mock" ? "Demo fixture" : "Reported by NICo" }),
        actions: operatorContext().activePerspective === "provider" ? ["Console", "Power", "Release for repair"] : [],
        sections: [
          ["Tenant attachment", [["Instance type", instanceTypeName(machine.instanceTypeId)], ["Tenant", tenantName(machine.tenantId)], ["Instance", machine.instanceId || (machine.allocationStatus === "Allocated" ? "Assigned · ID unavailable" : "Unallocated")], ["DPUs", machine.associatedDpuMachineIds.length]]],
          ["Health", [["Aggregate health", machine.health.status], ["Source", machine.health.source || "Not returned"], ["Observed", relativeTime(machine.health.observedAt)], ["Successful checks", machine.health.successes?.length ?? "Not returned"], ["Active alerts", machine.health.alertCount], ["Summary", machine.health.summary || "No alert detail returned"]]]
        ]
      };
    }
    if (kind === "instance") {
      const instance = byId("instances", id);
      if (!instance) return null;
      const machine = infrastructureMachines().find((item) => !item.expectedOnly && item.id === instance.machineId) || byId("machines", instance.machineId) || visibleRelatedMachine(instance.machineId);
      const allocations = scoped("allocations").filter((allocation) => allocation.tenantId === instance.tenantId
        && (!allocation.siteId || !instance.siteId || allocation.siteId === instance.siteId)
        && (allocation.allocationConstraints || []).some((constraint) => constraint.resourceType === "InstanceType" && constraint.resourceTypeId === instance.instanceTypeId));
      const historyState = instanceHistory.get(instance.id) || { status: "idle", items: instance.statusHistory || [] };
      const actions = [];
      if (canMutate("instance", "update", instance)) actions.push(
        { label: "Update", workflow: "edit-instance", id: instance.id },
        { label: "Reboot", workflow: "reboot-instance", id: instance.id }
      );
      if (canMutate("instance", "delete", instance)) actions.push(
        { label: "Terminate", workflow: "delete-instance", id: instance.id, danger: true }
      );

      const links = [
        machine ? { label: "Open machine", kind: "machine", id: machine.id } : null,
        ...allocations.map((allocation) => ({ label: `Matching allocation constraint: ${allocation.name}`, kind: "allocation", id: allocation.id })),
        ...(instance.infinibandInterfaces || []).map((networkInterface) => ({ label: `InfiniBand: ${infinibandPartitionName(networkInterface.partitionId)}`, kind: "infinibandPartition", id: networkInterface.partitionId })),
        ...(instance.nvLinkInterfaces || []).map((networkInterface) => ({ label: `NVLink: ${nvLinkPartitionName(networkInterface.nvLinkLogicalPartitionId)}`, kind: "nvLinkLogicalPartition", id: networkInterface.nvLinkLogicalPartitionId }))
      ].filter(Boolean);
      return { eyebrow: "Instance details", title: instance.name, status: instance.status, actions, links, history: historyState, sections: [
        ["Ownership & capacity", [["Instance ID", instance.id], ["Tenant", tenantName(instance.tenantId)], ["Instance type", instanceTypeName(instance.instanceTypeId)], ["Machine", machine?.displayName || machine?.hostname || machine?.controllerMachineId || instance.machineId || "Not returned"]]],
        ["Network & OS", [["VPC", vpcName(instance.vpcId)], ["Address", instance.interfaces?.[0]?.address || "Not returned"], ["Ethernet interfaces", instance.interfaces?.length ?? "Not returned"], ["InfiniBand interfaces", instance.infinibandInterfaces?.length ?? "Not returned"], ["NVLink interfaces", instance.nvLinkInterfaces?.length ?? "Not returned"], ["Operating system", instanceOsName(instance)], ["Created", relativeTime(instance.createdAt)]]],
        ["Lifecycle", [["Current state", instance.status], ["Updated", relativeTime(instance.updatedAt)], ["Status observations", historyState.items?.length ?? 0]]]
      ] };
    }
    if (kind === "vpc") {
      const vpc = byId("vpcs", id);
      if (!vpc) return null;
      const subnets = visibleItems("subnets").filter((item) => item.vpcId === id);
      const prefixes = visibleItems("vpcPrefixes").filter((item) => item.vpcId === id);
      const instances = visibleItems("instances").filter((instance) => instance.vpcId === id || (instance.secondaryVpcIds || []).includes(id));
      const topologyComplete = !["subnets", "vpcPrefixes", "instances"].some((resource) => (data.loadWarnings || [])
        .some((warning) => warning.resource === resource && (!warning.siteId || warning.siteId === vpc.siteId)));
      const blockers = [...subnets.map((item) => `Subnet ${item.name}`), ...prefixes.map((item) => `VPC prefix ${item.name}`), ...instances.map((item) => `Instance ${item.name}`)];
      if (!topologyComplete) blockers.push("Topology collections are incomplete");
      const actions = [];
      if (canMutate("vpc", "update", vpc)) actions.push({ label: "Update", workflow: "edit-vpc", id });
      const site = byId("sites", vpc.siteId);
      if (canMutate("vpc", "convert", vpc) && vpc.networkVirtualizationType !== "FNN"
        && site?.capabilities?.nativeNetworking === true && topologyComplete && !subnets.length && !prefixes.length && !instances.length) {
        actions.push({ label: "Convert to FNN", workflow: "convert-vpc-to-fnn", id });
      }
      if (canMutate("vpc", "delete", vpc)) actions.push({ label: "Delete", workflow: "delete-vpc", id, danger: true });
      return {
        eyebrow: "VPC details",
        title: vpc.name,
        status: vpc.status,
        actions,
        history: { status: "loaded", items: vpc.statusHistory || [] },
        links: [
          ...subnets.map((item) => ({ label: `Subnet: ${item.name}`, kind: "subnet", id: item.id })),
          ...prefixes.map((item) => ({ label: `FNN prefix: ${item.name}`, kind: "vpcPrefix", id: item.id })),
          ...instances.map((item) => ({ label: `Instance: ${item.name}`, kind: "instance", id: item.id })),
          vpc.nvLinkLogicalPartitionId ? { label: `NVLink default: ${nvLinkPartitionName(vpc.nvLinkLogicalPartitionId)}`, kind: "nvLinkLogicalPartition", id: vpc.nvLinkLogicalPartitionId } : null
        ].filter(Boolean),
        sections: [
          ["Identity & ownership", [["VPC ID", vpc.id], ["Tenant", tenantName(vpc.tenantId)], ["Site", byId("sites", vpc.siteId)?.name || vpc.siteId], ["Description", vpc.description || "Not returned"]]],
          ["Virtualization", [["Type", vpc.networkVirtualizationType || "Site default"], ["Routing profile", vpc.routingProfile || "Not configured"], ["Requested VNI", vpc.requestedVni ?? "Not returned"], ["Active VNI", vpc.vni ?? "Not assigned"]]],
          ["Topology", [["Subnets", subnets.length], ["FNN prefixes", prefixes.length], ["Instances", instances.length], ["Mutation blockers", blockers.join("; ") || "None in complete loaded topology"]]],
          ["Policy & fabric", [["Network security group", vpc.networkSecurityGroupId || "None"], ["NVLink logical partition", vpc.nvLinkLogicalPartitionId ? nvLinkPartitionName(vpc.nvLinkLogicalPartitionId) : "None"], ["Labels", Object.keys(vpc.labels || {}).length ? JSON.stringify(vpc.labels) : "None"]]]
        ]
      };
    }
    if (kind === "subnet" || kind === "vpcPrefix") {
      const collection = kind === "subnet" ? "subnets" : "vpcPrefixes";
      const resource = byId(collection, id);
      if (!resource) return null;
      const instances = visibleItems("instances").filter((instance) => (instance.interfaces || []).some((networkInterface) => kind === "subnet"
        ? networkInterface.subnetId === id : networkInterface.vpcPrefixId === id));
      const actions = [];
      if (canMutate(kind, "update", resource)) actions.push({ label: "Update", workflow: kind === "subnet" ? "edit-subnet" : "edit-vpc-prefix", id });
      if (canMutate(kind, "delete", resource)) actions.push({ label: "Delete", workflow: kind === "subnet" ? "delete-subnet" : "delete-vpc-prefix", id, danger: true });
      return {
        eyebrow: kind === "subnet" ? "Subnet details" : "FNN prefix details",
        title: resource.name,
        status: resource.status,
        actions,
        history: { status: "loaded", items: resource.statusHistory || [] },
        links: [
          { label: `VPC: ${vpcName(resource.vpcId)}`, kind: "vpc", id: resource.vpcId },
          ...instances.map((instance) => ({ label: `Instance: ${instance.name}`, kind: "instance", id: instance.id }))
        ].filter((link) => link.id),
        sections: [
          ["Address space", [["ID", resource.id], ["Kind", kind === "subnet" ? "Classic subnet" : "FNN VPC prefix"], ["VPC", vpcName(resource.vpcId)], ["Site", byId("sites", resource.siteId)?.name || resource.siteId], ["Prefix", resource.prefix || "Not assigned"], ["Prefix length", resource.prefixLength ?? "Not returned"], ["Routing type", resource.routingType || "Not returned"]]],
          ["Backing allocation", kind === "subnet" ? [["IPv4 block", resource.ipv4BlockId || "None"], ["IPv6 block", resource.ipv6BlockId || "None"], ["IPv4 gateway", resource.ipv4Gateway || "Not assigned"], ["IPv6 gateway", resource.ipv6Gateway || "Not assigned"]] : [["IP block", resource.ipBlockId || "Not returned"]]],
          ["Topology & usage", [["Attached instances", instances.length], ["Available IPs", resource.usageStats?.availableIPs ?? "Not returned"], ["Acquired IPs", resource.usageStats?.acquiredIPs ?? "Not returned"], ["Mutation blockers", instances.length ? instances.map((instance) => `Instance ${instance.name}`).join("; ") : "None in loaded topology"]]]
        ]
      };
    }
    if (kind === "infinibandPartition") {
      const partition = byId("infinibandPartitions", id);
      if (!partition) return null;
      const instanceIds = partition.relatedInstanceIds || [];
      const actions = [];
      if (canMutate("infinibandPartition", "update", partition)) actions.push({ label: "Update", workflow: "edit-infiniband-partition", id });
      if (canMutate("infinibandPartition", "delete", partition)) actions.push({ label: "Delete", workflow: "delete-infiniband-partition", id, danger: true });
      return {
        eyebrow: "InfiniBand partition",
        title: partition.name,
        status: partition.status,
        actions,
        history: { status: "loaded", items: partition.statusHistory || [] },
        links: instanceIds.map((instanceId) => ({ label: `Instance: ${byId("instances", instanceId)?.name || instanceId}`, kind: "instance", id: instanceId })),
        sections: [
          ["Scope", [["Partition ID", partition.id], ["Site", byId("sites", partition.siteId)?.name || partition.siteId], ["Tenant", tenantName(partition.tenantId)], ["Description", partition.description || "Not returned"]]],
          ["Fabric configuration", [["Controller partition", partition.controllerIBPartitionId || "Not assigned"], ["Partition key", partition.partitionKey || "Not assigned"], ["Partition name", partition.partitionName || "Not assigned"], ["Service level", partition.serviceLevel ?? "Not returned"], ["Rate limit", partition.rateLimit ?? "Not returned"], ["MTU", partition.mtu ?? "Not returned"], ["SHARP", partition.enableSharp === null || partition.enableSharp === undefined ? "Not returned" : partition.enableSharp ? "Enabled" : "Disabled"]]],
          ["Associations", [["Interfaces", partition.interfaceCount ?? "Not returned"], ["Instances", instanceIds.length], ["Mutation blockers", instanceIds.length ? `${instanceIds.length} attached instance(s)` : "None in loaded topology"]]]
        ]
      };
    }
    if (kind === "nvLinkLogicalPartition") {
      const partition = byId("nvLinkLogicalPartitions", id);
      if (!partition) return null;
      const instanceIds = partition.relatedInstanceIds || [];
      const vpcIds = partition.relatedVpcIds || [];
      const domainIds = partition.relatedNVLinkDomainIds || [];
      const apiStats = partition.nvLinkLogicalPartitionStats || partition.stats;
      const actions = [];
      if (canMutate("nvLinkLogicalPartition", "update", partition)) actions.push({ label: "Update", workflow: "edit-nvlink-logical-partition", id });
      if (canMutate("nvLinkLogicalPartition", "delete", partition)) actions.push({ label: "Delete", workflow: "delete-nvlink-logical-partition", id, danger: true });
      return {
        eyebrow: "NVLink logical partition",
        title: partition.name,
        status: partition.status,
        actions,
        history: { status: "loaded", items: partition.statusHistory || [] },
        links: [
          ...vpcIds.map((vpcId) => ({ label: `VPC default: ${vpcName(vpcId)}`, kind: "vpc", id: vpcId })),
          ...instanceIds.map((instanceId) => ({ label: `Instance: ${byId("instances", instanceId)?.name || instanceId}`, kind: "instance", id: instanceId }))
        ],
        sections: [
          ["Scope", [["Partition ID", partition.id], ["Site", byId("sites", partition.siteId)?.name || partition.siteId], ["Tenant", tenantName(partition.tenantId)], ["Description", partition.description || "Not returned"]]],
          ["Topology", [["GPUs", apiStats?.totalGpus ?? partition.totalGpus ?? "Not returned"], ["Distinct instances", apiStats?.totalDistinctInstances ?? partition.totalDistinctInstances ?? instanceIds.length], ["Loaded instance associations", instanceIds.length], ["VPC defaults", vpcIds.length], ["Observed NVLink domains", domainIds.join(", ") || "Not returned"], ["Mutation blockers", instanceIds.length || vpcIds.length ? `${instanceIds.length} instance and ${vpcIds.length} VPC association(s)` : "None in loaded topology"]]]
        ]
      };
    }
    if (kind === "site") {
      const site = byId("sites", id);
      if (!site) return null;
      return { eyebrow: "Site details", title: site.name, status: site.status, actions: ["Review readiness", "Edit configuration"], sections: [
        ["Identity", [["Site ID", site.id], ["Provider", site.infrastructureProviderId], ["Location", `${site.location.city}, ${site.location.region}`], ["Site agent", `v${site.agentVersion}`]]],
        ["Capabilities", [["Connection", site.isOnline === true ? "Online" : site.isOnline === false ? "Offline" : "Not returned"], ["Native networking", capabilityLabel(site.capabilities.nativeNetworking)], ["Network security groups", capabilityLabel(site.capabilities.networkSecurityGroup)], ["NVLink partition", capabilityLabel(site.capabilities.nvLinkPartition)], ["Flow", capabilityLabel(site.capabilities.flow)], ["Image-based operating systems", capabilityLabel(site.capabilities.imageBasedOperatingSystem)], ["VPC SLAAC", capabilityLabel(site.capabilities.vpcSlaac)], ["DPS power management", capabilityLabel(site.capabilities.dpsPowerManagement)], ["Last seen", relativeTime(site.lastSeenAt)], ["Record updated", relativeTime(site.updatedAt)]]]
      ] };
    }
    if (kind === "tenant") {
      const tenant = byId("tenantAccounts", id);
      if (!tenant) return null;
      const capabilityDetails = (tenant.siteCapabilityEntries || []).flatMap((entry) => {
        const value = capabilityLabel(entry.targetedInstanceCreation);
        if (!(entry.siteIds || []).length) return [["Account default", value]];
        return entry.siteIds.map((siteId) => [`${byId("sites", siteId)?.name || "Site"} (${siteId})`, value]);
      });
      const actions = [];
      if (canMutate("tenantAccount", "update", tenant)) actions.push({ label: "Edit capabilities", workflow: "edit-tenant-account", id: tenant.id });
      if (canMutate("tenantAccount", "accept", tenant)) actions.push({ label: "Accept invitation", workflow: "accept-tenant-account", id: tenant.id });
      if (canMutate("allocation", "create")) actions.push({ label: "Create allocation", workflow: "create-allocation", id: tenant.id });
      if (canMutate("tenantAccount", "delete", tenant)) actions.push({ label: "Delete", workflow: "delete-tenant-account", id: tenant.id, danger: true });
      const allocationTotals = reconciledTotal(tenant.loadedAllocationCount, tenant.allocationCount, tenant.allocationCollectionComplete);
      const allocationReconciliation = allocationTotals.state === "reconciled" ? "Reconciled"
        : allocationTotals.state === "mismatch" ? "Mismatch"
          : allocationTotals.state === "partial" ? "Partial collection" : "API total unavailable";
      return { eyebrow: "Tenant account", title: tenant.displayName, status: tenant.status, actions, sections: [
        ["Relationship", [["Tenant organization", tenant.tenantOrg], ["Tenant ID", tenant.tenantId], ["Provider", tenant.infrastructureProviderOrg || tenant.infrastructureProviderId || "Not returned"], ["Account ID", tenant.id], ["Targeted creation", tenantCapabilitySummary(tenant)], ["Site IDs", (tenant.siteCapabilities || []).join(", ") || "Account default only"]]],
        ["Targeted instance creation by site", capabilityDetails.length ? capabilityDetails : [["Capability entries", "Not returned"]]],
        ["All-site allocation totals", [["API allocation total", tenant.allocationCount ?? "Not returned"], ["Loaded authorized allocations", tenant.loadedAllocationCount ?? "Not returned"], ["Reconciliation", allocationReconciliation]]],
        ["Selected-site usage", [["Allocations", displayCount("allocations", scoped("allocations").filter((allocation) => allocation.tenantId === tenant.tenantId).length)], ["Instances", displayCount("instances", scoped("instances").filter((instance) => instance.tenantId === tenant.tenantId).length)], ["VPCs", displayCount("vpcs", scoped("vpcs").filter((vpc) => vpc.tenantId === tenant.tenantId).length)], ["Created", relativeTime(tenant.createdAt)]]]
      ] };
    }
    if (kind === "instanceType") {
      const instanceType = byId("instanceTypes", id);
      if (!instanceType) return null;
      const cached = instanceTypeAssociations.get(id);
      const associationReadAuthorized = canMutate("machineAssociation", "read");
      const associations = associationReadAuthorized ? cached?.items || [] : [];
      const associationCount = associationReadAuthorized && cached?.status === "loaded"
        ? associations.length : "Not returned";
      const capacityStats = instanceTypeCapacityStats(instanceType) || {};
      const capacityFields = capacityStats.source === "api" ? [
        ["Associated machines", associationCount],
        ["Assigned", capacityStats.assigned ?? "Not returned"],
        ["Allocated to tenants", capacityStats.total ?? "Not returned"],
        ["Used", capacityStats.used ?? "Not returned"],
        ["Unused usable", capacityStats.unusedUsable ?? "Not returned"]
      ] : [
        ["Associated machines", associationCount],
        ["Visible matched machines", capacityStats.matchedMachines ?? "Not returned"],
        ["Visible allocated machines", capacityStats.allocatedMachines ?? "Not returned"],
        ["Visible unallocated machines", capacityStats.unallocatedMachines ?? "Not returned"],
        ["Source", capacityStats.source === "tenant-visible-machines"
          ? "Tenant-authorized machine inventory"
          : capacityStats.source === "provider-visible-machines"
            ? "Provider-authorized machine inventory"
            : "Machine-derived fallback"]
      ];
      const actions = [];
      if (canMutate("instanceType", "update", instanceType)) actions.push(
        { label: "Update", workflow: "edit-instance-type", id }
      );
      if (canMutate("machineAssociation", "create", instanceType)) actions.push(
        { label: "Associate machines", workflow: "associate-machines", id }
      );
      if (canMutate("instanceType", "delete", instanceType)) actions.push(
        { label: "Delete", workflow: "delete-instance-type", id, danger: true }
      );
      return {
        eyebrow: "Instance type",
        title: instanceType.name,
        status: instanceType.status,
        actions,
        associations: associationReadAuthorized
          ? { status: cached?.status || "loading", items: associations, error: cached?.error || null }
          : null,
        links: associations.filter((association) => association.machineId).map((association) => ({ label: `Machine: ${association.machineId}`, kind: "machine", id: association.machineId })),
        sections: [
          ["Definition", [["Instance type ID", instanceType.id], ["Site", instanceType.siteId], ["Description", instanceType.description || "Not returned"], ["Controller machine type", instanceType.controllerMachineType || "Not returned"]]],
          ["Capacity", capacityFields]
        ]
      };
    }
    if (kind === "allocation") {
      const allocation = byId("allocations", id);
      if (!allocation) return null;
      const constraints = allocation.allocationConstraints || [];
      const matchingInstances = scoped("instances").filter((instance) => instance.tenantId === allocation.tenantId
        && (!allocation.siteId || allocation.siteId === instance.siteId)
        && constraints.some((constraint) => constraint.resourceType === "InstanceType" && constraint.resourceTypeId === instance.instanceTypeId));
      const actions = [];
      if (canMutate("allocation", "update", allocation)) actions.push(
        { label: "Update", workflow: "edit-allocation", id },
        ...constraints.map((constraint) => ({ label: `Update ${constraint.resourceType}`, workflow: "edit-allocation-constraint", id, secondaryId: constraint.id }))
      );
      if (canMutate("allocation", "delete", allocation)) actions.push(
        { label: "Delete", workflow: "delete-allocation", id, danger: true }
      );
      return {
        eyebrow: "Allocation details",
        title: allocation.name,
        status: allocation.status,
        actions,
        links: [
          { label: `Tenant: ${tenantName(allocation.tenantId)}`, kind: "tenant", id: visibleItems("tenantAccounts").find((account) => account.tenantId === allocation.tenantId)?.id },
          ...constraints.filter((constraint) => constraint.resourceType === "InstanceType").map((constraint) => ({ label: `Instance type: ${instanceTypeName(constraint.resourceTypeId)}`, kind: "instanceType", id: constraint.resourceTypeId })),
          ...matchingInstances.map((instance) => ({ label: `Matching type instance: ${instance.name}`, kind: "instance", id: instance.id }))
        ].filter((link) => link.id),
        sections: [
          ["Reservation", [["Allocation ID", allocation.id], ["Tenant", tenantName(allocation.tenantId)], ["Site", allocation.siteId], ["Description", allocation.description || "Not returned"], ["Matching type instances", displayCount("instances", matchingInstances.length)]]],
          ["Constraints", constraints.length ? constraints.flatMap((constraint, index) => [[`Constraint ${index + 1}`, `${constraint.constraintValue} ${constraint.constraintType} · ${constraint.resourceType} · ${constraint.resourceTypeId}`]]) : [["Constraints", "None"]]]
        ]
      };
    }
    if (kind === "task") {
      const run = byId("taskRuns", id);
      if (!run) return null;
      const detailState = hasCompleteTaskDetail(run)
        ? { status: "loaded", detail: run }
        : taskDetailState.key === taskDetailKey(run) ? taskDetailState : null;
      const detailRun = detailState?.detail ? { ...run, ...detailState.detail } : run;
      if (detailState?.detail) {
        ["id", "siteId", "operationCode", "operationType", "status", "statusReason", "statusMessage", "totalPhases", "startedAt", "finishedAt", "requestedBy", "stats"].forEach((field) => {
          if (detailState.detail[field] === undefined || detailState.detail[field] === null || detailState.detail[field] === "") detailRun[field] = run[field];
        });
        if (detailState.detail.status === "Unknown" && run.status) detailRun.status = run.status;
        if (detailState.detail.operationCode === "Operation" && run.operationCode) detailRun.operationCode = run.operationCode;
      }
      const progress = taskProgress(detailRun);
      let statsFields;
      if (progress) {
        statsFields = [["Selected targets", progress.targetCount], ["Processed targets", progress.processedCount], ["Completed", progress.completedCount], ["Failed", progress.failedCount], ["Terminated", progress.terminatedCount], ["Skipped", progress.skippedCount], ["Current phase index", detailRun.stats?.currentPhase?.phaseIndex ?? "Not returned"]];
      } else if (detailState?.status === "loading") {
        statsFields = [["Detail statistics", "Loading from the task-run detail API"]];
      } else if (detailState?.status === "error") {
        statsFields = [["Detail statistics", "Unavailable"], ["Request status", detailState.error.status ? `HTTP ${detailState.error.status}` : "Request failed"], ["Reason", detailState.error.message]];
      } else if (detailState?.status === "loaded") {
        statsFields = [["Detail statistics", "The detail response did not include stats"]];
      } else {
        statsFields = [["Detail statistics", typeof runtime.loadTaskRunDetail === "function" ? "Open this task to request detail stats" : "Not collected in this data mode"]];
      }
      return { eyebrow: "Task run", title: detailRun.operationCode, status: detailRun.status, actions: detailRun.status === "Running" ? ["Pause", "Cancel"] : ["View report", "Retry"], sections: [
        ["Execution", [["Run ID", detailRun.id], ["Operation type", detailRun.operationType || "Not returned"], ["Total phases", detailRun.totalPhases ?? "Not returned"], ...statsFields]],
        ["Lifecycle", [["Status reason", detailRun.statusReason || "Not returned"], ["Status message", detailRun.statusMessage || "Not returned"], ["Requested by", detailRun.requestedBy || "Not returned"], ["Started", relativeTime(detailRun.startedAt)], ["Finished", relativeTime(detailRun.finishedAt)]]]
      ] };
    }

    if (kind === "os") {
      const os = byId("operatingSystems", id);
      if (!os) return null;
      return { eyebrow: "Operating system", title: os.name, status: os.status, actions: ["Review associations"], sections: [
        ["Safe summary", [["Operating system ID", os.id], ["Description", os.description || "Not returned"], ["Type", os.type], ["Active", os.isActive === null ? "Not returned" : os.isActive ? "Yes" : "No"], ["iPXE template", os.ipxeTemplateId]]],
        ["Scope", [["Site IDs", os.siteIds.join(", ") || "Not returned"], ["Created", relativeTime(os.createdAt)], ["Record updated", relativeTime(os.updatedAt)]]]
      ] };
    }

    const collections = { repair: "repairs", vpc: "vpcs", subnet: "subnets", ssh: "sshKeyGroups", credential: "credentials" };
    const item = byId(collections[kind], id);
    if (!item) return null;
    const title = item.name || item.summary || item.kind || item.id;
    const safeFields = ["id", "name", "summary", "kind", "status", "siteId", "tenantId", "machineId", "instanceId", "prefix", "nodeCount", "componentCount", "utilization", "healthStatus", "alertCount", "keyCount", "siteCount"];
    const fields = safeFields.filter((key) => Object.prototype.hasOwnProperty.call(item, key)).map((key) => [key.replace(/([A-Z])/g, " $1"), item[key]]);
    return { eyebrow: `${kind} details`, title, status: item.status || "Unknown", actions: ["Review"], sections: [["Safe summary", fields]] };
  }

  function renderDrawer(kind, id) {
    const details = detailsFor(kind, id);
    if (!details) return;
    const canonicalDetailState = canonicalDetailKinds.has(kind) ? resourceDetailStates.get(resourceDetailKey(kind, id)) : null;
    const canonicalDetailNotice = canonicalDetailState?.status === "loading"
      ? '<div class="empty-state" data-testid="canonical-detail-state">Loading canonical NICo detail…</div>'
      : canonicalDetailState?.status === "error"
        ? `<div class="inline-alert" role="alert" data-testid="canonical-detail-state"><strong>Canonical detail unavailable.</strong> ${canonicalDetailState.error?.status ? `HTTP ${escapeHTML(canonicalDetailState.error.status)} · ` : ""}${escapeHTML(canonicalDetailState.error?.message || "NICo detail request failed")}</div>`
        : "";
    const sections = details.sections.map(([title, fields]) => `<section class="detail-section"><h3>${escapeHTML(title)}</h3><dl class="kv-grid">${fields.map(([label, value]) => `<div class="kv"><dt>${escapeHTML(label)}</dt><dd class="${String(value).includes("-") && String(value).length > 16 ? "mono" : ""}">${escapeHTML(value ?? "—")}</dd></div>`).join("")}</dl></section>`).join("");
    const actionButtons = (details.actions || []).map((action) => typeof action === "string"
      ? runtime.dataMode === "mock" ? `<button class="button" data-demo-action="${escapeHTML(action)}">${escapeHTML(action)}</button>` : ""
      : workflowButton(action.label, action.workflow, { id: action.id, secondaryId: action.secondaryId, className: `button${action.danger ? " button-danger" : ""}` })).join("");
    const docs = documentationLinks(drawerDocumentation[kind] || [], "documentation-links-drawer");
    const links = details.links?.length ? `<section class="detail-section"><h3>Related resources</h3><div class="related-links">${details.links.map((link) => `<button class="text-link" data-related-kind="${escapeHTML(link.kind)}" data-related-id="${escapeHTML(link.id)}">${escapeHTML(link.label)}</button>`).join("")}</div></section>` : "";
    const history = details.history ? `<section class="detail-section" data-testid="instance-status-history"><h3>Status history</h3>${details.history.status === "loading" ? '<div class="empty-state">Loading status history…</div>' : details.history.error ? `<div class="inline-alert" role="alert">${escapeHTML(details.history.error.message || details.history.error)}</div>` : details.history.items?.length ? `<ol class="status-history">${details.history.items.map((entry) => `<li><div>${statusBadge(entry.status)}</div><strong>${escapeHTML(entry.message || "No message returned")}</strong><span>${relativeTime(entry.createdAt || entry.created)}</span></li>`).join("")}</ol>` : '<div class="empty-state">The API returned no status history.</div>'}</section>` : "";
    const associations = details.associations ? `<section class="detail-section"><h3>Machine associations</h3>${details.associations.status === "loading" ? '<div class="empty-state">Loading machine associations…</div>' : details.associations.error ? `<div class="inline-alert" role="alert">${escapeHTML(details.associations.error.message || details.associations.error)}</div>` : details.associations.items?.length ? `<ul class="association-list">${details.associations.items.map((association) => { const machineId = association.machineId || ""; return machineId ? `<li><button class="text-link" data-related-kind="machine" data-related-id="${escapeHTML(machineId)}">${escapeHTML(machineId)}</button>${canMutate("machineAssociation", "delete", byId("instanceTypes", id)) ? workflowButton("Remove", "delete-machine-association", { id, secondaryId: machineId, className: "button button-small button-danger" }) : ""}</li>` : '<li><span class="empty-value">Malformed association: machineId was not returned</span></li>'; }).join("")}</ul>` : '<div class="empty-state">No machines are associated.</div>'}</section>` : "";
    const drawer = document.getElementById("machine-drawer");
    const drawerScrollTop = drawer.querySelector?.(".drawer-body")?.scrollTop || 0;
    drawer.innerHTML = `<div class="drawer-head"><div><div class="drawer-eyebrow">${escapeHTML(details.eyebrow)}</div><h2 class="drawer-title">${escapeHTML(details.title)}</h2></div><button class="close-button" id="drawer-close-v2" aria-label="Close details">${icon("i-close", "icon")}</button></div><div class="drawer-body">${canonicalDetailNotice}<div class="detail-status">${statusBadge(details.status)}<div class="detail-actions">${actionButtons}</div></div><p><a class="text-link" href="${escapeHTML(routes.formatHash(resourceRoute(kind, id)))}" aria-label="Link to this resource">Link to this resource</a></p>${details.summary || ""}${docs}${sections}${links}${history}${associations}</div>`;
    const drawerBody = drawer.querySelector?.(".drawer-body");
    if (drawerBody) drawerBody.scrollTop = drawerScrollTop;
    document.body.classList.add("drawer-open");
    drawer.setAttribute("aria-hidden", "false");
    document.getElementById("drawer-close-v2").addEventListener("click", closeDrawer);
    bindDemoActions(drawer);
    bindWorkflowActions(drawer);
    bindRelatedLinks(drawer);
  }

  function openDrawer(kind, id, options = {}) {
    if (options.updateRoute !== false) {
      const route = resourceRoute(kind, id);
      if (!route) return null;
      writeRoute(route);
      return applyRoute();
    }
    if (activeDrawer && (activeDrawer.kind !== kind || activeDrawer.id !== id)) cancelTaskDetailRequest();
    activeDrawer = { kind, id };
    const canonicalDetail = canonicalDetailKinds.has(kind)
      ? requestResourceDetail(kind, id) : null;
    const detailRequest = kind === "task" ? requestTaskDetail(byId("taskRuns", id)) : kind === "instance" ? Promise.all([
        canonicalDetail,
        requestInstanceHistory(id),
        canonicalDetail ? canonicalDetail.then(() => requestInstanceMachine(byId("instances", id))) : requestInstanceMachine(byId("instances", id))
      ].filter(Boolean))
        : kind === "instanceType" ? Promise.all([canonicalDetail, requestInstanceTypeAssociations(id)].filter(Boolean))
          : canonicalDetail;
    renderDrawer(kind, id);
    return detailRequest;
  }

  function closeDrawer(options = {}) {
    cancelTaskDetailRequest();
    activeDrawer = null;
    document.body.classList.remove("drawer-open");
    const drawer = document.getElementById("machine-drawer");
    drawer.setAttribute("aria-hidden", "true");
    drawer.innerHTML = "";
    if (options.updateRoute !== false && routeFromHash().kind) {
      writeRoute(pageRoute(), true);
    }
  }

  function closeDeletedResource(kind, id) {
    const route = routeFromHash();
    if (route.kind === kind && route.id === id) closeDrawer();
    else if (activeDrawer?.kind === kind && activeDrawer.id === id) closeDrawer({ updateRoute: false });
  }

  // Remember only resource IDs; credentials and boot content stay in the open form.
  const onboardingCreated = new Map();
  const onboardingMachineByType = new Map();
  const onboardingSourceMachines = new WeakMap();
  const onboardingForms = new WeakMap();
  const isOnboardingForm = (form) => onboardingForms.has(form);
  const onboardingChoice = (form, collection, options, current = "") => {
    if (!isOnboardingForm(form)) return current;
    if (options.some((option) => option.value === current)) return current;
    const created = onboardingCreated.get(collection);
    return options.find((option) => option.value === created)?.value
      || [...options].reverse().find((option) => byId(collection, option.value)?.name?.startsWith("dsx-demo-"))?.value
      || options[0]?.value || "";
  };
  function setOnboardingValue(form, name, value) {
    const edited = onboardingForms.get(form);
    const field = form.elements?.namedItem(name);
    if (!edited || edited.has(name) || !field || field.disabled) return;
    if (field.type === "checkbox") field.checked = Boolean(value);
    else field.value = value ?? "";
  }
  function prepareOnboardingForm(form, workflow, id) {
    // Single-instance launch uses the same editable defaults from every entry point.
    if ((state.view !== "onboarding" && workflow !== "create-instance") || (!onboardingDefaults.resources[workflow]
      && !["create-tenant-account", "associate-machines"].includes(workflow))) return;
    if (workflow === "create-expected-machine" && runtime.preparedMachineURL) return;
    const edited = new Set();
    onboardingForms.set(form, edited);
    const siteId = form.elements.namedItem("siteId")?.value || selectedSiteId();
    Object.entries(onboardingDefaults.values(workflow, {
      data, siteId, tenantOrg: operatorContext().currentTenantOrg || runtime.organization
    })).forEach(([name, value]) => setOnboardingValue(form, name, value));
    const select = (name, collection) => {
      const field = form.elements.namedItem(name);
      if (!field) return;
      const options = [...field.options].filter((option) => option.value);
      field.value = onboardingChoice(form, collection, options);
    };
    if (workflow === "associate-machines") {
      const targetId = form.elements.namedItem("associationInstanceTypeId")?.value;
      const choices = [...form.querySelectorAll('input[name="machineIds"]')];
      const sourceId = onboardingMachineByType.get(targetId) || onboardingCreated.get("machines");
      const selected = choices.find((choice) => choice.value === sourceId) || choices[0];
      if (targetId && selected) selected.checked = true;
    }
    if (workflow === "create-address-space" || workflow === "create-instance") select("vpcId", "vpcs");
    if (workflow === "create-instance") select("subnetId", "subnets");
    if (workflow === "create-instance-type") {
      const suggestMachine = () => {
        const machine = visibleItems("machines").find((item) => item.siteId === form.elements.namedItem("siteId").value
          && hasStatus(item.status, ["ready", "reset"]) && !item.instanceTypeId);
        setOnboardingValue(form, "machineCapabilities", prettyJSON((machine?.machineCapabilities || []).map((capability) => projectMachineCapabilityRequest(capability)), []));
        if (machine) onboardingSourceMachines.set(form, machine.id);
        else onboardingSourceMachines.delete(form);
      };
      suggestMachine();
      form.elements.namedItem("siteId").addEventListener("change", suggestMachine);
    }
    const rememberEdit = (event) => { if (event.target?.name) edited.add(event.target.name); };
    form.addEventListener("input", rememberEdit);
    form.addEventListener("change", rememberEdit);
  }

  let toastTimer;
  function showToast(action, detail = "") {
    const toast = document.getElementById("nico-toast");
    if (!toast) return;
    const explanation = detail || (runtime.dataMode === "mock"
      ? "Mock mode: the action is represented but no infrastructure is changed."
      : "This action is not available for the current API authorization context.");
    toast.innerHTML = `<strong>${escapeHTML(action)}</strong><br/><span class="empty-value">${escapeHTML(explanation)}</span>`;
    toast.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { toast.hidden = true; }, 3200);
  }

  const inputField = (label, name, value = "", options = {}) => `<label class="form-field${options.wide ? " form-field-wide" : ""}"${options.hidden ? " hidden" : ""}><span>${escapeHTML(label)}${options.required ? " *" : ""}</span><input class="form-input" name="${escapeHTML(name)}" type="${options.type || "text"}" value="${escapeHTML(value ?? "")}"${options.required ? " required" : ""}${options.min !== undefined ? ` min="${escapeHTML(options.min)}"` : ""}${options.max !== undefined ? ` max="${escapeHTML(options.max)}"` : ""}${options.minLength ? ` minlength="${escapeHTML(options.minLength)}"` : ""}${options.maxLength ? ` maxlength="${escapeHTML(options.maxLength)}"` : ""}${options.pattern ? ` pattern="${escapeHTML(options.pattern)}"` : ""}${options.placeholder ? ` placeholder="${escapeHTML(options.placeholder)}"` : ""}${options.autocomplete ? ` autocomplete="${escapeHTML(options.autocomplete)}"` : ""}${options.readonly ? " readonly" : ""}${options.disabled ? " disabled" : ""}/>${options.help ? `<small>${escapeHTML(options.help)}</small>` : ""}</label>`;
  const textareaField = (label, name, value = "", options = {}) => `<label class="form-field form-field-wide"${options.hidden ? " hidden" : ""}><span>${escapeHTML(label)}${options.required ? " *" : ""}</span><textarea class="form-textarea${options.mono ? " mono" : ""}" name="${escapeHTML(name)}" rows="${options.rows || 4}"${options.required ? " required" : ""}${options.placeholder ? ` placeholder="${escapeHTML(options.placeholder)}"` : ""}${options.disabled ? " disabled" : ""}>${escapeHTML(value ?? "")}</textarea>${options.help ? `<small>${escapeHTML(options.help)}</small>` : ""}</label>`;
  const selectField = (label, name, options, selected = "", settings = {}) => {
    const selectedValues = new Set((Array.isArray(selected) ? selected : [selected]).map((value) => String(value)));
    return `<label class="form-field${settings.wide ? " form-field-wide" : ""}"${settings.hidden ? " hidden" : ""}><span>${escapeHTML(label)}${settings.required ? " *" : ""}</span><select class="form-select" name="${escapeHTML(name)}"${settings.required ? " required" : ""}${settings.disabled ? " disabled" : ""}${settings.multiple ? " multiple" : ""}${settings.size ? ` size="${escapeHTML(settings.size)}"` : ""}>${settings.emptyLabel !== undefined ? `<option value="">${escapeHTML(settings.emptyLabel)}</option>` : ""}${options.map((option) => { const value = typeof option === "object" ? option.value : option; const labelValue = typeof option === "object" ? option.label : option; return `<option value="${escapeHTML(value)}" ${selectedValues.has(String(value)) ? "selected" : ""}>${escapeHTML(labelValue)}</option>`; }).join("")}</select>${settings.help ? `<small>${escapeHTML(settings.help)}</small>` : ""}</label>`;
  };
  const checkboxField = (label, name, checked = false, help = "", options = {}) => `<label class="form-check form-field-wide"><input type="checkbox" name="${escapeHTML(name)}" ${checked ? "checked" : ""} ${options.disabled ? "disabled" : ""}/><span>${escapeHTML(label)}${help ? `<small>${escapeHTML(help)}</small>` : ""}</span></label>`;
  const prettyJSON = (value, fallback) => JSON.stringify(value === undefined || value === null ? fallback : value, null, 2);
  const requestFields = (value) => Object.fromEntries(Object.entries(value).filter(([, entry]) => entry !== undefined && entry !== null && entry !== ""));
  const projectInterfaceRequest = (networkInterface = {}) => {
    const projected = requestFields({
      subnetId: networkInterface.subnetId,
      vpcPrefixId: networkInterface.vpcPrefixId,
      vpcId: networkInterface.vpcId,
      ipFamilies: networkInterface.vpcId && networkInterface.ipFamilies?.length ? [...networkInterface.ipFamilies] : undefined,
      ipAddress: networkInterface.vpcPrefixId
        ? Object.prototype.hasOwnProperty.call(networkInterface, "requestedIpAddress") ? networkInterface.requestedIpAddress : networkInterface.ipAddress
        : undefined,
      inlineRoutingProfile: networkInterface.inlineRoutingProfile,
      isPhysical: typeof networkInterface.isPhysical === "boolean" ? networkInterface.isPhysical : undefined,
      device: networkInterface.device,
      deviceInstance: Number.isFinite(networkInterface.deviceInstance) ? networkInterface.deviceInstance : undefined,
      virtualFunctionId: networkInterface.virtualFunctionId
    });
    if (networkInterface.isPhysical === false && Object.prototype.hasOwnProperty.call(networkInterface, "virtualFunctionId")) {
      projected.virtualFunctionId = networkInterface.virtualFunctionId;
    }
    return projected;
  };
  const projectInfiniBandRequest = (networkInterface = {}) => {
    const projected = requestFields({
      partitionId: networkInterface.partitionId,
      device: networkInterface.device,
      vendor: networkInterface.vendor,
      deviceInstance: Number.isFinite(networkInterface.deviceInstance) ? networkInterface.deviceInstance : undefined,
      isPhysical: typeof networkInterface.isPhysical === "boolean" ? networkInterface.isPhysical : undefined,
      virtualFunctionId: networkInterface.virtualFunctionId
    });
    if (networkInterface.isPhysical === false && Object.prototype.hasOwnProperty.call(networkInterface, "virtualFunctionId")) {
      projected.virtualFunctionId = networkInterface.virtualFunctionId;
    }
    return projected;
  };
  const projectNVLinkRequest = (networkInterface = {}) => requestFields({
    nvLinkLogicalPartitionId: networkInterface.nvLinkLogicalPartitionId,
    deviceInstance: Number.isFinite(networkInterface.deviceInstance) ? networkInterface.deviceInstance : undefined
  });
  const requestKeysFitExisting = (requested, existing, keyFor) => {
    const remaining = new Map();
    existing.forEach((item) => {
      const key = keyFor(item);
      remaining.set(key, (remaining.get(key) || 0) + 1);
    });
    return requested.every((item) => {
      const key = keyFor(item);
      const count = remaining.get(key) || 0;
      if (!count) return false;
      remaining.set(key, count - 1);
      return true;
    });
  };
  const requestKeysAreExistingSubset = (requested, existing, keyFor) => requested.length < existing.length
    && requestKeysFitExisting(requested, existing, keyFor);
  const requestKeyMultisetsMatch = (left, right, keyFor) => left.length === right.length
    && requestKeysFitExisting(left, right, keyFor);
  const infiniBandRequestKey = (networkInterface = {}) => `${networkInterface.partitionId || ""}\u0000${networkInterface.device || ""}\u0000${networkInterface.deviceInstance}`;
  const nvLinkRequestKey = (networkInterface = {}) => `${networkInterface.nvLinkLogicalPartitionId || ""}\u0000${networkInterface.deviceInstance}`;
  const desiredFabricInterfaces = (interfaces = []) => interfaces.filter((networkInterface) => !hasStatus(networkInterface?.status, ["deleting"]));
  const projectDpuServiceRequest = (deployment = {}) => requestFields({
    dpuExtensionServiceId: deployment.dpuExtensionServiceId,
    version: deployment.version
  });
  const projectMachineCapabilityRequest = (capability = {}, options = {}) => {
    const fields = ["type", "name", "frequency", "capacity", "vendor", "count", "inactiveDevices", "deviceType"];
    if (options.update) fields.push("cores", "threads", "hardwareRevision");
    return Object.fromEntries(fields
      .filter((field) => Object.prototype.hasOwnProperty.call(capability, field) && capability[field] !== undefined)
      // Blank discovery values are not valid deviceType enums in create or update requests.
      .filter((field) => !(field === "deviceType" && typeof capability[field] === "string" && !capability[field].trim()))
      .map((field) => [field, Array.isArray(capability[field]) ? [...capability[field]] : capability[field]]));
  };
  const machineCapabilityRequests = (form, options = {}) => parseJSONField(form, "machineCapabilities", "array", [])
    .map((capability) => projectMachineCapabilityRequest(capability, options));
  const normalizeInterfaceRequests = (interfaces, options = {}) => interfaces.map((networkInterface, index) => {
    const backings = [networkInterface?.subnetId, networkInterface?.vpcPrefixId, networkInterface?.vpcId].filter(Boolean);
    if (backings.length !== 1) throw new Error(`Interface ${index + 1} must specify exactly one of subnetId, vpcPrefixId, or vpcId`);
    if (networkInterface.vpcId && !Array.isArray(networkInterface.ipFamilies)) throw new Error(`Interface ${index + 1} requires ipFamilies when vpcId is used`);
    if (networkInterface.vpcId && !networkInterface.ipFamilies.length) throw new Error(`Interface ${index + 1} requires at least one ipFamily when vpcId is used`);
    if (!networkInterface.vpcId && Array.isArray(networkInterface.ipFamilies) && networkInterface.ipFamilies.length) throw new Error(`Interface ${index + 1} can use ipFamilies only with vpcId`);
    const hasRequestedIpField = Object.prototype.hasOwnProperty.call(networkInterface, "requestedIpAddress");
    const requestedIpAddress = hasRequestedIpField ? networkInterface.requestedIpAddress : networkInterface.ipAddress;
    const hasRequestedIp = requestedIpAddress !== undefined && requestedIpAddress !== null && requestedIpAddress !== "";
    if (hasRequestedIp && !networkInterface.vpcPrefixId) throw new Error(`Interface ${index + 1} can use ipAddress only with vpcPrefixId`);
    if (options.batch && hasRequestedIp) throw new Error(`Batch interface ${index + 1} cannot request an explicit ipAddress`);
    if (networkInterface.subnetId && networkInterface.inlineRoutingProfile) throw new Error(`Interface ${index + 1} cannot use inlineRoutingProfile with subnetId`);
    if (networkInterface.isPhysical === false && !Object.prototype.hasOwnProperty.call(networkInterface, "virtualFunctionId")) throw new Error(`Interface ${index + 1} requires virtualFunctionId when isPhysical is false`);
    const projected = projectInterfaceRequest(networkInterface);
    return projected;
  });

  function validateNetworkConfiguration(payload, options = {}) {
    const interfaces = payload.interfaces || [];
    const secondaryVpcIds = payload.secondaryVpcIds || [];
    const infinibandInterfaces = payload.infinibandInterfaces || [];
    const nvLinkInterfaces = payload.nvLinkInterfaces || [];
    const vpc = byId("vpcs", payload.vpcId || options.primaryVpcId);
    const instanceSiteId = payload.siteId || vpc?.siteId || options.instance?.siteId || "";
    const placementCapabilityInventory = (predicate) => {
      const instanceType = byId("instanceTypes", payload.instanceTypeId || options.instance?.instanceTypeId);
      const machine = byId("machines", payload.machineId || options.instance?.machineId);
      if (payload.machineId) {
        return {
          known: machine?.machineCapabilitiesAvailable === true,
          capabilities: (machine?.machineCapabilities || []).filter(predicate)
        };
      }
      const instanceTypeCapabilities = (instanceType?.machineCapabilities || []).filter(predicate);
      if (instanceTypeCapabilities.length) return { known: true, capabilities: instanceTypeCapabilities };
      if (machine?.machineCapabilitiesAvailable === true) {
        return { known: true, capabilities: (machine.machineCapabilities || []).filter(predicate) };
      }
      return { known: false, capabilities: [] };
    };
    const infiniBandInventory = placementCapabilityInventory((capability) => String(capability?.type || "").toLowerCase() === "infiniband");
    const nvLinkInventory = placementCapabilityInventory((capability) => String(capability?.type || "").toLowerCase() === "gpu"
      && String(capability?.deviceType || "").toLowerCase() === "nvlink");

    const infinibandAssignments = new Set();
    infinibandInterfaces.forEach((networkInterface, index) => {
      const partition = byId("infinibandPartitions", networkInterface?.partitionId);
      if (!partition || partition.siteId !== instanceSiteId || !hasStatus(partition.status, ["ready"])) {
        throw new Error(`InfiniBand interface ${index + 1} requires a known Ready tenant partition at the Instance site`);
      }
      if (!String(networkInterface.device || "").trim()) throw new Error(`InfiniBand interface ${index + 1} requires device`);
      if (!Number.isInteger(networkInterface.deviceInstance) || networkInterface.deviceInstance < 0) {
        throw new Error(`InfiniBand interface ${index + 1} deviceInstance must be a non-negative integer`);
      }
      if (networkInterface.isPhysical !== true) {
        throw new Error(`InfiniBand interface ${index + 1} must set isPhysical to true; virtual functions are not supported`);
      }
      if (Object.prototype.hasOwnProperty.call(networkInterface, "virtualFunctionId")) {
        throw new Error(`InfiniBand interface ${index + 1} cannot specify virtualFunctionId`);
      }
      const assignment = `${networkInterface.device}\u0000${networkInterface.deviceInstance}`;
      if (infinibandAssignments.has(assignment)) throw new Error("InfiniBand device assignments must be unique");
      infinibandAssignments.add(assignment);
      if (infiniBandInventory.known) {
        const capability = infiniBandInventory.capabilities.find((candidate) => candidate.name === networkInterface.device);
        if (!capability) throw new Error(`InfiniBand interface ${index + 1} device is not advertised by the selected Machine or Instance Type`);
        const advertisedVendors = new Set(infiniBandInventory.capabilities.map((candidate) => candidate.vendor).filter(Boolean));
        if (networkInterface.vendor && !advertisedVendors.has(networkInterface.vendor)) {
          throw new Error(`InfiniBand interface ${index + 1} vendor is not advertised by the selected Machine or Instance Type`);
        }
        const count = Number(capability.count);
        if (Number.isInteger(count) && networkInterface.deviceInstance >= count) {
          throw new Error(`InfiniBand interface ${index + 1} deviceInstance exceeds the advertised device count of ${count}`);
        }
        if ((capability.inactiveDevices || []).includes(networkInterface.deviceInstance)) {
          throw new Error(`InfiniBand interface ${index + 1} selects an inactive deviceInstance`);
        }
      }
    });

    const nvLinkDeviceInstances = new Set();
    nvLinkInterfaces.forEach((networkInterface, index) => {
      const partition = byId("nvLinkLogicalPartitions", networkInterface?.nvLinkLogicalPartitionId);
      if (!partition || partition.siteId !== instanceSiteId || !hasStatus(partition.status, ["ready"])) {
        throw new Error(`NVLink interface ${index + 1} requires a known Ready tenant logical partition at the Instance site`);
      }
      if (!Number.isInteger(networkInterface.deviceInstance) || networkInterface.deviceInstance < 0 || networkInterface.deviceInstance > 3) {
        throw new Error(`NVLink interface ${index + 1} deviceInstance must be an integer from 0 through 3`);
      }
      if (nvLinkDeviceInstances.has(networkInterface.deviceInstance)) throw new Error("NVLink deviceInstance assignments must be unique");
      nvLinkDeviceInstances.add(networkInterface.deviceInstance);
    });
    if (nvLinkInterfaces.length && nvLinkInventory.known) {
      const counts = nvLinkInventory.capabilities.map((capability) => Number(capability.count))
        .filter((count) => Number.isInteger(count) && count >= 0);
      if (!nvLinkInventory.capabilities.length) {
        throw new Error("The selected Machine does not advertise an NVLink GPU capability");
      }
      if (counts.length) {
        const availableCount = Math.min(...counts);
        if (nvLinkInterfaces.length > availableCount
          || nvLinkInterfaces.some((networkInterface) => networkInterface.deviceInstance >= availableCount)) {
          throw new Error(`NVLink deviceInstance must be within the advertised GPU range 0 through ${Math.max(0, availableCount - 1)}`);
        }
      }
    }
    if (nvLinkInterfaces.length && vpc?.nvLinkLogicalPartitionId
      && nvLinkInterfaces.some((networkInterface) => networkInterface.nvLinkLogicalPartitionId !== vpc.nvLinkLogicalPartitionId)) {
      throw new Error("Explicit NVLink interfaces must use the selected VPC's default NVLink logical partition");
    }

    if (new Set(secondaryVpcIds).size !== secondaryVpcIds.length) throw new Error("Secondary VPC IDs must be unique");
    if (secondaryVpcIds.includes(payload.vpcId || options.primaryVpcId)) throw new Error("Secondary VPC IDs cannot include the primary VPC");
    if (payload.autoNetwork) {
      if (interfaces.length || secondaryVpcIds.length) throw new Error("Auto network cannot be combined with Interfaces, a Subnet, or Secondary VPC IDs");
      if (vpc?.networkVirtualizationType && vpc.networkVirtualizationType !== "FLAT") throw new Error("Auto network requires a FLAT VPC");
      return;
    }
    if (options.requireInterfaces && !interfaces.length) throw new Error("Select a Subnet, provide Interfaces JSON, or enable Auto network");
    const backingKinds = new Set(interfaces.map((networkInterface) => networkInterface.subnetId ? "subnet" : "vpc"));
    if (backingKinds.size > 1) throw new Error("Interfaces must be all Subnet-backed or all VPC-backed");
    if (vpc?.networkVirtualizationType === "FNN" && backingKinds.has("subnet")) throw new Error("FNN VPCs require VPC-backed Interfaces");
    if (vpc?.networkVirtualizationType === "ETHERNET_VIRTUALIZER" && backingKinds.has("vpc")) throw new Error("Ethernet virtualizer VPCs require Subnet-backed Interfaces");
    if (secondaryVpcIds.length && backingKinds.has("subnet")) throw new Error("Secondary VPC IDs require VPC-backed Interfaces");
    if (interfaces.filter((networkInterface) => networkInterface.isPhysical === true).length > 1) throw new Error("Only one network interface can be physical");
  }
  const registeredSiteBlocker = (siteId) => {
    const site = byId("sites", siteId);
    if (!site) return "Site registration state is unavailable; refresh the Site inventory before continuing.";
    return hasStatus(site.status, ["registered"])
      ? ""
      : `NICo requires Site ${site.name || site.id} to be Registered; its current state is ${site.status || "not returned"}.`;
  };
  const firstBlocker = (...reasons) => reasons.find(Boolean) || "";
  const siteOptions = () => visibleItems("sites").filter((site) => hasStatus(site.status, ["registered"])).map((site) => ({ value: site.id, label: `${site.name} · ${site.location?.city || site.id}` }));
  const expectedMachineSiteOptions = () => {
    const context = operatorContext();
    const options = siteOptions();
    if (context.activePerspective === "provider" && context.providerAdmin) return options;
    if (context.activePerspective === "tenant" && context.tenantAdmin) {
      return options.filter((option) => canTargetMachineAtSite(option.value));
    }
    return [];
  };
  const tenantAllocationSiteIds = () => {
    const tenantId = operatorContext().currentTenantId;
    return new Set(visibleItems("allocations")
      .filter((allocation) => allocation.tenantId === tenantId && hasStatus(allocation.status, ["registered"]))
      .map((allocation) => allocation.siteId)
      .filter(Boolean));
  };
  const tenantAssociatedSiteIds = () => {
    const tenantId = operatorContext().currentTenantId;
    const siteIds = tenantAllocationSiteIds();
    ["ipBlocks", "instances", "vpcs", "infinibandPartitions", "nvLinkLogicalPartitions"].forEach((collection) => {
      visibleItems(collection).filter((item) => item.tenantId === tenantId && item.siteId).forEach((item) => siteIds.add(item.siteId));
    });
    visibleItems("tenantAccounts")
      .filter((account) => account.tenantId === tenantId)
      .flatMap((account) => account.siteCapabilities || [])
      .forEach((siteId) => siteIds.add(siteId));
    visibleItems("sites").filter((site) => site.tenantAssociated === true).forEach((site) => siteIds.add(site.id));
    return siteIds;
  };
  const tenantAllocationSiteOptions = () => {
    const eligible = tenantAllocationSiteIds();
    return siteOptions().filter((option) => eligible.has(option.value));
  };
  const tenantAssociatedSiteOptions = () => {
    const eligible = tenantAssociatedSiteIds();
    return siteOptions().filter((option) => eligible.has(option.value));
  };
  const accountOptions = () => visibleItems("tenantAccounts").filter((account) => account.tenantId && hasStatus(account.status, ["ready"])).map((account) => ({ value: account.tenantId, label: `${account.displayName} · ${account.tenantOrg}` }));
  const instanceTypeOptions = (siteId = "") => {
    const context = operatorContext();
    const allocatedTypeIds = context.activePerspective === "tenant" ? new Set(visibleItems("allocations")
      .filter((allocation) => allocation.tenantId === context.currentTenantId
        && (!siteId || allocation.siteId === siteId)
        && hasStatus(allocation.status, ["registered"]))
      .flatMap((allocation) => allocation.allocationConstraints || [])
      .filter((constraint) => constraint.resourceType === "InstanceType" && Number(constraint.constraintValue) > 0)
      .map((constraint) => constraint.resourceTypeId)) : null;
    return visibleItems("instanceTypes")
      .filter((type) => (!siteId || type.siteId === siteId)
        && hasStatus(type.status, ["ready"])
        && (!allocatedTypeIds || allocatedTypeIds.has(type.id)))
      .map((type) => ({ value: type.id, label: type.name }));
  };
  const vpcOptions = (siteId = "") => visibleItems("vpcs").filter((vpc) => (!siteId || vpc.siteId === siteId) && hasStatus(vpc.status, ["ready"])).map((vpc) => ({ value: vpc.id, label: `${vpc.name} · ${vpc.networkVirtualizationType || "type not returned"}` }));
  const routingProfileOptions = () => [
    { value: "", label: "Use site default" },
    ...vpcRoutingProfiles.map((profile) => ({ value: profile, label: profile }))
  ];
  const addressSpaceVpcOptions = (siteId = "") => vpcOptions(siteId).filter((option) => {
    const vpc = byId("vpcs", option.value);
    return !vpc?.networkVirtualizationType || ["ETHERNET_VIRTUALIZER", "FNN"].includes(vpc.networkVirtualizationType);
  });
  const nvLinkPartitionOptions = (siteId = "", preserveId = "") => {
    const options = visibleItems("nvLinkLogicalPartitions")
      .filter((partition) => partition.id === preserveId || ((!siteId || partition.siteId === siteId) && hasStatus(partition.status, ["ready"])))
      .map((partition) => ({ value: partition.id, label: `${partition.name} · ${partition.id}` }));
    if (preserveId && !options.some((option) => option.value === preserveId)) {
      options.unshift({ value: preserveId, label: `Current partition · ${preserveId}` });
    }
    return options;
  };
  const networkSecurityGroupOptions = (siteId = "", preserveId = "") => {
    const options = visibleItems("networkSecurityGroups")
      .filter((group) => group.id === preserveId || ((!siteId || group.siteId === siteId) && hasStatus(group.status, ["ready"])))
      .map((group) => ({ value: group.id, label: `${group.name} · ${group.id}` }));
    if (preserveId && !options.some((option) => option.value === preserveId)) {
      options.unshift({ value: preserveId, label: `Current network security group · ${preserveId}` });
    }
    return options;
  };
  const tenantIPBlockOptions = (siteId = "", protocolVersion = "", preserveId = "") => {
    const tenantId = operatorContext().currentTenantId;
    const normalizedProtocol = protocolVersion.toLowerCase();
    const options = visibleItems("ipBlocks")
      .filter((block) => block.id === preserveId || ((!siteId || block.siteId === siteId)
        && block.tenantId === tenantId
        && hasStatus(block.status, ["ready"])
        && (!normalizedProtocol || String(block.protocolVersion || "").toLowerCase() === normalizedProtocol)))
      .map((block) => ({
        value: block.id,
        label: `${block.name} · ${block.prefix || "prefix unavailable"}${block.prefixLength === null || block.prefixLength === undefined ? "" : `/${block.prefixLength}`} · ${block.id}`
      }));
    if (preserveId && !options.some((option) => option.value === preserveId)) options.unshift({ value: preserveId, label: `Current IP block · ${preserveId}` });
    return options.sort((left, right) => left.label.localeCompare(right.label));
  };
  const collectionCompleteAtSite = (resource, siteId) => !(data.loadWarnings || []).some((warning) => warning.resource === resource
    && (!warning.siteId || !siteId || warning.siteId === siteId));
  const vpcTopology = (vpc) => {
    if (!vpc) return { subnets: [], prefixes: [], instances: [], complete: false };
    return {
      subnets: visibleItems("subnets").filter((item) => item.vpcId === vpc.id),
      prefixes: visibleItems("vpcPrefixes").filter((item) => item.vpcId === vpc.id),
      instances: visibleItems("instances").filter((instance) => instance.vpcId === vpc.id || (instance.secondaryVpcIds || []).includes(vpc.id)),
      complete: ["subnets", "vpcPrefixes", "instances"].every((resource) => collectionCompleteAtSite(resource, vpc.siteId))
    };
  };
  const vpcNVLinkConsumers = (vpc) => visibleItems("instances")
    .filter((candidate) => candidate.vpcId === vpc?.id && (candidate.nvLinkInterfaces || []).length);
  const vpcDefaultNVLinkChangeBlocker = (vpc) => {
    if (!vpc) return "";
    if (!collectionCompleteAtSite("instances", vpc.siteId)) {
      return "Instance topology is incomplete, so the default NVLink partition cannot be changed safely.";
    }
    const consumers = vpcNVLinkConsumers(vpc);
    return consumers.length
      ? `${consumers.length} primary-VPC Instance(s) already have NVLink interfaces; current NICo requires those associations to be removed before changing the default.`
      : "";
  };
  const addressSpaceInstances = (kind, id) => visibleItems("instances").filter((instance) => (instance.interfaces || []).some((networkInterface) => kind === "subnet"
    ? networkInterface.subnetId === id : networkInterface.vpcPrefixId === id));
  const operatingSystemOptions = (siteId = "", preserveId = "") => {
    const site = byId("sites", siteId);
    return visibleItems("operatingSystems")
      .filter((os) => (os.id === preserveId || (hasStatus(os.status, ["ready"]) && os.isActive !== false))
        && (!siteId || !(os.siteIds || []).length || os.siteIds.includes(siteId))
        && (os.id === preserveId || os.type !== "Image" || site?.capabilities?.imageBasedOperatingSystem === true))
      .map((os) => ({ value: os.id, label: `${os.name} · ${os.type}` }));
  };
  const subnetOptions = (vpcId = "") => visibleItems("subnets").filter((subnet) => (!vpcId || subnet.vpcId === vpcId) && hasStatus(subnet.status, ["ready"])).map((subnet) => ({ value: subnet.id, label: `${subnet.name} · ${subnet.prefix}` }));
  const allocationResourceOptions = (resourceType, siteId = "") => {
    if (resourceType === "InstanceType") {
      return visibleItems("instanceTypes")
        .filter((type) => (!siteId || type.siteId === siteId) && hasStatus(type.status, ["ready"]))
        .map((type) => ({ value: type.id, label: `${type.name} · ${type.id}` }))
        .sort((left, right) => left.label.localeCompare(right.label));
    }
    if (resourceType === "IPBlock") {
      return visibleItems("ipBlocks")
        .filter((ipBlock) => (!siteId || ipBlock.siteId === siteId)
          && ipBlock.isRoot === true
          && hasStatus(ipBlock.status, ["ready"]))
        .map((ipBlock) => {
          const prefix = ipBlock.prefix && ipBlock.prefixLength !== null
            ? `${ipBlock.prefix}/${ipBlock.prefixLength}` : ipBlock.prefix || "prefix unavailable";
          return { value: ipBlock.id, label: `${ipBlock.name} · ${prefix} · ${ipBlock.routingType || "routing not returned"} · ${ipBlock.id}` };
        })
        .sort((left, right) => left.label.localeCompare(right.label));
    }
    return [];
  };
  const allocationResourceLabel = (constraint) => {
    if (constraint?.resourceType === "InstanceType") {
      const type = byId("instanceTypes", constraint.resourceTypeId);
      const embedded = constraint.instanceType;
      const name = type?.name || embedded?.name || "Instance type";
      return `Instance type · ${name} · ${constraint.resourceTypeId || embedded?.id || "Not returned"}`;
    }
    if (constraint?.resourceType === "IPBlock") {
      const ipBlock = visibleItems("ipBlocks").find((candidate) => candidate.id === constraint.resourceTypeId);
      const embedded = constraint.ipBlock;
      const name = ipBlock?.name || embedded?.name || "IP block";
      const prefixValue = ipBlock?.prefix || embedded?.prefix || "";
      const prefixLength = ipBlock?.prefixLength ?? embedded?.prefixLength;
      const prefix = prefixValue && prefixLength !== null && prefixLength !== undefined
        ? `${prefixValue}/${prefixLength}` : prefixValue;
      return `IP block · ${name}${prefix ? ` · ${prefix}` : ""} · ${constraint.resourceTypeId || "Not returned"}`;
    }
    return `${constraint?.resourceType || "Resource"} · ${constraint?.resourceTypeId || "Not returned"}`;
  };
  const machineAssociationOptions = (instanceType) => {
    if (!instanceType?.id || !instanceType?.siteId || instanceTypeAssociations.get(instanceType.id)?.status !== "loaded") return [];
    const associatedMachineIds = new Set((instanceTypeAssociations.get(instanceType.id).items || [])
      .map((association) => association.machineId).filter(Boolean));
    return visibleItems("machines")
      .filter((machine) => machine.id
        && machine.siteId === instanceType.siteId
        && hasStatus(machine.status, ["ready", "reset"])
        && !machine.instanceTypeId
        && !associatedMachineIds.has(machine.id))
      .map((machine) => ({
        value: machine.id,
        label: `${machine.controllerMachineId || machine.id} · ${machine.id} · ${machine.status} · ${machine.placementInRack?.rackName || "Unplaced"} ${machine.placementInRack?.rackUnit || ""}`.trim()
      }))
      .sort((left, right) => left.label.localeCompare(right.label));
  };
  const machineAssociationInventoryNote = (instanceType, options) => {
    if (!instanceType?.siteId) return "The Instance Type site was not returned, so Machine association is unavailable.";
    const warning = (data.loadWarnings || []).find((entry) => entry.resource === "machines"
      && (!entry.siteId || entry.siteId === instanceType.siteId));
    if (warning) return options.length
      ? "Only the returned partial Machine inventory is selectable; arbitrary IDs are not accepted."
      : "Machine inventory is unavailable for this site; arbitrary IDs are not accepted.";
    return options.length
      ? "Only known Ready or Reset, unassociated Machines at this site are selectable."
      : "No known Ready or Reset unassociated Machines are available at this site.";
  };
  const machineAssociationTypeOptions = (siteId) => visibleItems("instanceTypes")
    .filter((type) => type.siteId === siteId && canMutate("machineAssociation", "create", type))
    .map((type) => ({ value: type.id, label: type.name || type.id }))
    .sort((left, right) => left.label.localeCompare(right.label));

  function machineAssociationChoices(instanceType) {
    if (!instanceType) return '<p class="form-note" role="status">Choose an instance type to load its eligible machines.</p>';
    const options = machineAssociationOptions(instanceType);
    const note = machineAssociationInventoryNote(instanceType, options);
    return `${machineAssociationPicker(instanceType, options)}${!options.length || note.includes("partial") ? `<div class="form-note">${escapeHTML(note)}</div>` : ""}`;
  }

  function machineAssociationPicker(instanceType, options) {
    const site = byId("sites", instanceType?.siteId);
    return `<div class="machine-picker form-field-wide" data-machine-picker>
      <div class="machine-picker-context"><span class="discovery-eyebrow">Associate with instance type</span><strong>${escapeHTML(instanceType?.name || instanceType?.id || "Not selected")}</strong><span>${escapeHTML(site?.name || instanceType?.siteId || "Site unavailable")}</span></div>
      <label class="machine-picker-search">${icon("i-search", "icon")}<input type="search" data-machine-search aria-label="Search eligible machines" placeholder="Search name, serial, IP or machine ID" autocomplete="off"${options.length ? "" : " disabled"}></label>
      <div class="machine-picker-toolbar"><span data-machine-selection-summary role="status">0 selected · ${options.length} available</span><div>${options.length > 1 ? '<button type="button" class="button button-small" data-machine-select-visible>Select shown</button>' : ""}<button type="button" class="button button-small" data-machine-clear disabled>Clear selection</button></div></div>
      <fieldset class="machine-picker-list"><legend class="sr-only">Eligible machines</legend>${options.map((option) => {
        const machine = byId("machines", option.value);
        const expected = visibleItems("expectedMachines").find((item) => item.machineId === machine.id && item.siteId === machine.siteId);
        const serial = [machine.metadata?.serialNumber, expected?.chassisSerialNumber].find((value) => value && value !== "—");
        const name = expected?.name || machine.name || (serial ? `Host ${serial}` : "Machine");
        const ip = [machine.metadata?.bmcIp, expected?.bmcIpAddress].find((value) => value && value !== "—");
        const placement = [machine.placementInRack?.rackName, machine.placementInRack?.rackUnit].filter((value) => value && value !== "—" && value !== "Unplaced").join(" ");
        const search = [name, serial, ip, placement, machine.id, machine.controllerMachineId, machine.status].filter(Boolean).join(" ").toLowerCase();
        return `<label class="machine-picker-row" data-machine-choice data-machine-search-text="${escapeHTML(search)}"><input type="checkbox" name="machineIds" value="${escapeHTML(machine.id)}" aria-label="Select ${escapeHTML(name)} (${escapeHTML(machine.id)})"><span class="machine-picker-copy"><span class="machine-picker-name">${escapeHTML(name)}</span><span class="machine-picker-meta">${escapeHTML([serial ? `Serial ${serial}` : "Serial not reported", ip, placement].filter(Boolean).join(" · "))}</span><span class="machine-picker-id mono" title="${escapeHTML(machine.id)}">${escapeHTML(machine.id)}</span></span>${statusBadge(machine.status)}</label>`;
      }).join("")}</fieldset>
      <div class="machine-picker-empty" data-machine-no-results${options.length ? " hidden" : ""}>${options.length ? "No machines match your search. Try a name, serial number or machine ID." : "No eligible machines are available."}</div>
      <p class="machine-picker-hint">Choose Ready or Reset machines at this site. NICo checks that they meet this instance type's requirements.</p>
    </div>`;
  }

  const allocationConstraintRow = (fixedType = "") => `<div class="allocation-constraint-row form-field-wide" data-allocation-constraint-row${fixedType ? ` data-fixed-resource-type="${escapeHTML(fixedType)}"` : ""}>
    ${selectField("Resource type", "resourceType", [{ value: "InstanceType", label: "Instance type" }, { value: "IPBlock", label: "IP block" }], fixedType, { emptyLabel: "Select a resource type", required: Boolean(fixedType), disabled: Boolean(fixedType) })}
    ${selectField("Resource", "resourceTypeId", [], "", { emptyLabel: "Select a resource type first", disabled: true, help: "Only Ready resources from the selected authorized site are offered." })}
    ${selectField("Constraint type", "constraintType", ["Reserved"], "Reserved", { disabled: true })}
    ${inputField(fixedType === "IPBlock" ? "Allocated prefix length" : fixedType === "InstanceType" ? "Reserved machine count" : "Constraint value", "constraintValue", "", { type: "number", min: fixedType ? 1 : 0, disabled: true })}
    ${fixedType ? "" : '<button type="button" class="button secondary allocation-constraint-remove" data-remove-allocation-constraint aria-label="Remove allocation constraint">Remove</button>'}
    <div class="form-note form-field-wide" data-allocation-constraint-note>Select a resource type to choose from known NICo inventory.</div>
  </div>`;
  const selectedSiteId = () => activeSite().id || visibleItems("sites")[0]?.id || "";

  function workflowDefinition(workflow, id = "", secondaryId = "") {
    const account = byId("tenantAccounts", id);
    const allocation = byId("allocations", id);
    const instanceType = byId("instanceTypes", id);
    const instance = byId("instances", id);
    const vpc = byId("vpcs", id);
    const subnet = byId("subnets", id);
    const vpcPrefix = byId("vpcPrefixes", id);
    const infinibandPartition = byId("infinibandPartitions", id);
    const nvLinkLogicalPartition = byId("nvLinkLogicalPartitions", id);
    const siteId = instance?.siteId || instanceType?.siteId || allocation?.siteId || vpc?.siteId || subnet?.siteId
      || vpcPrefix?.siteId || infinibandPartition?.siteId || nvLinkLogicalPartition?.siteId || selectedSiteId();
    const tenantId = account?.tenantId || instance?.tenantId || allocation?.tenantId || operatorContext().currentTenantId || accountOptions()[0]?.value || "";
    const context = operatorContext();
    const launchTenantOptions = context.activePerspective === "tenant" && context.currentTenantId
      ? [{ value: context.currentTenantId, label: data.currentTenant?.displayName || context.currentTenantOrg || context.currentTenantId }]
      : accountOptions();
    const vpcs = vpcOptions(siteId);
    const selectedVpcId = instance?.vpcId || vpcs[0]?.value || "";
    const constraint = allocation?.allocationConstraints?.find((candidate) => candidate.id === secondaryId) || allocation?.allocationConstraints?.[0];
    const accountAssociatedSiteIds = new Set([
      ...(account?.siteCapabilities || []),
      ...visibleItems("allocations").filter((item) => item.tenantId === account?.tenantId).map((item) => item.siteId),
      ...visibleItems("vpcs").filter((item) => item.tenantId === account?.tenantId).map((item) => item.siteId),
      ...visibleItems("instances").filter((item) => item.tenantId === account?.tenantId).map((item) => item.siteId)
    ].filter(Boolean));
    const capabilityRows = visibleItems("sites").filter((site) => accountAssociatedSiteIds.has(site.id)).map((site) => {
      const override = account?.targetedInstanceCreation?.siteOverrides?.find((entry) => (entry.siteIds || []).includes(site.id));
      return selectField(site.name, `siteCapability.${site.id}`, [
        { value: "inherit", label: "Inherit account default" },
        { value: "true", label: "Enabled" },
        { value: "false", label: "Disabled" }
      ], override ? String(Boolean(override.enabled)) : "inherit", { wide: true });
    }).join("");
    const selectedSite = byId("sites", siteId);
    const siteCapabilityNote = (selectedId) => {
      const site = byId("sites", selectedId);
      if (!site) return '<div class="form-note" data-site-capability-note><strong>Site capabilities:</strong> Select an authorized site.</div>';
      return `<div class="form-note" data-site-capability-note><strong>Site capabilities for ${escapeHTML(site.name)}:</strong> Targeted machines ${canTargetMachineAtSite(site.id) ? "enabled" : "disabled"}; image operating systems ${capabilityLabel(site.capabilities?.imageBasedOperatingSystem)}; NVLink ${capabilityLabel(site.capabilities?.nvLinkPartition)}; network security groups ${capabilityLabel(site.capabilities?.networkSecurityGroup)}; DPS power management ${capabilityLabel(site.capabilities?.dpsPowerManagement)}.</div>`;
    };
    const commonCreateInstanceFields = (batch = false) => `${inputField(batch ? "Name prefix" : "Name", batch ? "namePrefix" : "name", "", { required: true, minLength: 2 })}
      ${batch ? inputField("Count", "count", 2, { type: "number", required: true, min: 2, max: 18 }) : ""}
      ${inputField("Description", "description", "")}
      ${selectField("Tenant", "tenantId", launchTenantOptions, tenantId, { required: true })}
      ${selectField("Site", "siteId", siteOptions(), siteId, { required: true, help: "Used to constrain the visible capacity inputs; NICo derives the instance site from the selected VPC and capacity." })}
      ${selectField("Instance type", "instanceTypeId", instanceTypeOptions(siteId), "", { required: batch, emptyLabel: batch ? undefined : "Select an instance type or targeted machine" })}
      ${!batch ? selectField("Machine", "machineId", visibleItems("machines").filter((machine) => machine.siteId === siteId && isMachineTargetCandidate(machine)).map(targetedMachineOption), "", { emptyLabel: "Use instance type allocation", help: "Available only when TargetedInstanceCreation is effective for this Tenant Account and site. Options marked override required need the explicit exception below.", hidden: !canTargetMachineAtSite(siteId), disabled: !canTargetMachineAtSite(siteId) }) : ""}
      ${selectField("VPC", "vpcId", vpcs, selectedVpcId, { required: true })}
      ${selectField("Operating system", "operatingSystemId", operatingSystemOptions(siteId), "", { emptyLabel: "Use custom iPXE only" })}
      ${textareaField("iPXE script", "ipxeScript", "", { rows: 3, mono: true, help: "Required when no operating system is selected." })}
      ${selectField("Subnet", "subnetId", subnetOptions(selectedVpcId), subnetOptions(selectedVpcId)[0]?.value || "", { emptyLabel: "Use Interfaces JSON or auto network" })}
      ${checkboxField("Auto network", "autoNetwork", false, "Mutually exclusive with explicit interfaces.")}
      ${textareaField("Interfaces JSON", "interfaces", "", { rows: 3, mono: true, help: "Optional array; overrides the subnet selection." })}
      ${textareaField("Secondary VPC IDs JSON", "secondaryVpcIds", "[]", { rows: 2, mono: true })}
      ${inputField("Network security group ID", "networkSecurityGroupId", "", { hidden: selectedSite?.capabilities?.networkSecurityGroup !== true, disabled: selectedSite?.capabilities?.networkSecurityGroup !== true })}
      ${inputField("Power profile", "powerProfile", "", { hidden: selectedSite?.capabilities?.dpsPowerManagement !== true, disabled: selectedSite?.capabilities?.dpsPowerManagement !== true })}
      ${textareaField("InfiniBand interfaces JSON", "infinibandInterfaces", "", { rows: 3, mono: true })}
      ${textareaField("NVLink interfaces JSON", "nvLinkInterfaces", "", { rows: 3, mono: true, hidden: selectedSite?.capabilities?.nvLinkPartition !== true, disabled: selectedSite?.capabilities?.nvLinkPartition !== true, help: "Optional GPU subset. With a VPC default partition, every entry must use that partition; leave blank for NICo to attach every NVLink GPU." })}
      ${textareaField("DPU service deployments JSON", "dpuExtensionServiceDeployments", "", { rows: 3, mono: true })}
      ${sshKeyGroupPicker(siteId)}
      ${textareaField("Labels JSON", "labels", "{}", { rows: 3, mono: true })}
      ${textareaField("User data", "userData", "", { rows: 3, mono: true })}
      ${checkboxField("Always boot with custom iPXE", "alwaysBootWithCustomIpxe")}
      ${checkboxField("Enable phone home", "phoneHomeEnabled")}
      ${batch ? checkboxField("Topology optimized", "topologyOptimized", true) : `<div data-target-unhealthy-field hidden>${checkboxField("Allow unhealthy targeted machine", "allowUnhealthyMachine", false, "Applies only to explicit Machine placement; NICo remains the authorization authority.")}</div>`}
      ${siteCapabilityNote(siteId)}`;

    const editableInterfaces = instance?.autoNetwork === true ? [] : (instance?.interfaces || []).map(projectInterfaceRequest);
    const editableInfiniBand = desiredFabricInterfaces(instance?.infinibandInterfaces || []).map(projectInfiniBandRequest);
    const editableNVLink = desiredFabricInterfaces(instance?.nvLinkInterfaces || []).map(projectNVLinkRequest);
    const editableDpuServices = (instance?.dpuExtensionServiceDeployments || []).map(projectDpuServiceRequest);
    const instanceVpc = byId("vpcs", instance?.vpcId);
    const nvLinkUpdateBlockedByDefault = Boolean(instanceVpc?.nvLinkLogicalPartitionId && editableNVLink.length);
    const nvLinkUpdateAllowed = selectedSite?.capabilities?.nvLinkPartition === true && !nvLinkUpdateBlockedByDefault;
    const fabricDetachLimitationNote = editableInfiniBand.length || editableNVLink.length
      ? '<div class="form-note form-field-wide"><strong>Detach limitation:</strong> current NICo does not remove existing InfiniBand or NVLink rows from an empty replacement array. This UI blocks that false-success path; VPC-default NVLink rows remain read-only until server-side detach is fixed.</div>'
      : "";
    const topology = vpcTopology(vpc);
    const topologyDependencies = [...topology.subnets, ...topology.prefixes, ...topology.instances];
    const vpcTopologyBlocker = !topology.complete
      ? "VPC topology is incomplete; refresh successful Subnet, VPC Prefix, and Instance collections before this operation."
      : topologyDependencies.length
        ? `Remove ${topology.subnets.length} subnet(s), ${topology.prefixes.length} FNN prefix(es), and ${topology.instances.length} instance association(s) first.`
        : "";
    const vpcDefaultNVLinkLockReason = vpcDefaultNVLinkChangeBlocker(vpc);
    const vpcDefaultNVLinkCapabilityReason = vpc?.nvLinkLogicalPartitionId
      && selectedSite?.capabilities?.nvLinkPartition !== true
      ? "This site no longer advertises NVLink partition support, so NICo will reject changing or clearing the VPC default."
      : "";
    const vpcDefaultNVLinkEditBlocker = firstBlocker(vpcDefaultNVLinkCapabilityReason, vpcDefaultNVLinkLockReason);
    const addressResource = subnet || vpcPrefix;
    const addressKind = subnet ? "subnet" : "vpcPrefix";
    const addressInstances = addressResource ? addressSpaceInstances(addressKind, addressResource.id) : [];
    const addressDeleteBlocker = addressResource && !collectionCompleteAtSite("instances", addressResource.siteId)
      ? "Instance topology is incomplete; refresh it before deleting this address space."
      : addressInstances.length ? `Detach ${addressInstances.length} instance interface(s) before deleting this address space.` : "";
    const infinibandInstanceIds = infinibandPartition?.relatedInstanceIds || [];
    const infinibandDeleteBlocker = infinibandPartition && !collectionCompleteAtSite("instances", infinibandPartition.siteId)
      ? "Instance topology is incomplete; refresh it before deleting this InfiniBand partition."
      : infinibandInstanceIds.length ? `Detach ${infinibandInstanceIds.length} instance association(s) before deleting this InfiniBand partition.` : "";
    const nvLinkInstanceIds = nvLinkLogicalPartition?.relatedInstanceIds || [];
    const nvLinkVpcIds = nvLinkLogicalPartition?.relatedVpcIds || [];
    const nvLinkDeleteBlocker = nvLinkLogicalPartition && (!["instances", "vpcs"].every((resource) => collectionCompleteAtSite(resource, nvLinkLogicalPartition.siteId)))
      ? "VPC or Instance topology is incomplete; refresh it before deleting this NVLink partition."
      : nvLinkInstanceIds.length || nvLinkVpcIds.length ? `Detach ${nvLinkInstanceIds.length} instance and ${nvLinkVpcIds.length} VPC association(s) before deleting this NVLink partition.` : "";
    const allocationCreateFields = (fixedType = "") => `${inputField("Name", "name", "", { required: true, minLength: 2 })}${inputField("Description", "description")}${selectField("Tenant", "tenantId", accountOptions(), tenantId, { required: true })}${selectField("Site", "siteId", siteOptions(), siteId, { required: true })}<fieldset class="form-fieldset form-field-wide" data-allocation-constraints><legend>${fixedType ? `Required ${fixedType === "IPBlock" ? "network" : "compute"} constraint` : "Optional allocation constraints"}</legend><div class="allocation-constraint-list" data-allocation-constraint-list>${fixedType ? allocationConstraintRow(fixedType) : ""}</div>${fixedType ? "" : '<button type="button" class="button secondary" data-add-allocation-constraint>Add constraint</button>'}<div class="form-note form-field-wide" data-allocation-resource-note>${fixedType ? `This guided action is locked to one ${fixedType === "IPBlock" ? "root IP Block" : "Instance Type"} reservation.` : "Constraints use only known resources returned by NICo for the selected site."}</div></fieldset>`;

    const definitions = {
      "create-expected-machine": { title: "Add expected machine", resource: "expectedMachine", action: "create", submit: "Add expected machine", fields: `${runtime.preparedMachineURL ? '<div class="form-field-wide"><button type="button" class="button" data-use-prepared-machine>Reload prepared machine</button><p class="form-note">Your prepared machine is filled in automatically. Review the fields before adding it.</p></div><details class="form-field-wide"><summary>Use another file</summary>' : ""}<label class="form-field form-field-wide"><span>Load prepared machine</span><input type="file" accept=".json,application/json" data-prepared-machine><small>Select a prepared JSON file, review the filled fields, then add the machine. Loading a file does not register it.</small></label>${runtime.preparedMachineURL ? "</details>" : ""}<div class="form-note form-field-wide" role="status" data-prepared-machine-status></div>${inputField("Name", "name", "", { minLength: 1 })}${selectField("Site", "siteId", expectedMachineSiteOptions(), expectedMachineSiteOptions().some((option) => option.value === siteId) ? siteId : expectedMachineSiteOptions()[0]?.value || "", { required: true })}${inputField("BMC MAC address", "bmcMacAddress", "", { required: true, pattern: "([0-9A-Fa-f]{2}(:|-)){5}([0-9A-Fa-f]{2})", placeholder: "C4:5A:B1:C8:38:0D" })}${inputField("BMC IP address", "bmcIpAddress", "", { placeholder: "192.0.2.25" })}${inputField("Chassis serial number", "chassisSerialNumber", "", { required: true, minLength: 1, maxLength: 32 })}${inputField("BMC username", "defaultBmcUsername", "", { maxLength: 16, autocomplete: "off" })}${inputField("BMC password", "defaultBmcPassword", "", { type: "password", maxLength: 20, autocomplete: "new-password" })}${inputField("Rack ID", "rackId")}${inputField("SKU ID", "skuId")}${inputField("Manufacturer", "manufacturer")}${inputField("Model", "model")}${textareaField("Fallback DPU serial numbers JSON", "fallbackDPUSerialNumbers", "[]", { rows: 3, mono: true })}${textareaField("Labels JSON", "labels", "{}", { rows: 3, mono: true })}${checkboxField("DPF enabled", "isDpfEnabled", true, "Eligible for DPF-based provisioning.")}${checkboxField("Disable host lockdown", "disableLockdown", false, "Optional per-host lifecycle exception.")}<div class="form-note form-field-wide"><strong>Write-only credentials:</strong> the username and password are submitted only in this create request. NICo does not return them, and the UI does not retain them after submission.</div>` },
      "create-ip-block": { title: "Create provider root IP Block", resource: "ipBlock", action: "create", submit: "Create IP Block", fields: `${inputField("Name", "name", "", { required: true, minLength: 2 })}${inputField("Description", "description")}${selectField("Site", "siteId", siteOptions(), siteId, { required: true })}${selectField("Routing type", "routingType", [{ value: "DatacenterOnly", label: "Datacenter only" }, { value: "Public", label: "Public" }], "DatacenterOnly", { required: true })}${inputField("Network prefix", "prefix", "", { required: true, placeholder: "10.60.0.0" })}${inputField("Prefix length", "prefixLength", "", { type: "number", required: true, min: 1, max: 128 })}${selectField("Protocol version", "protocolVersion", ["IPv4", "IPv6"], "IPv4", { required: true })}<div class="form-note form-field-wide">Provider root blocks belong to the Site. A later network Allocation derives a tenant-owned block from this prefix.</div>` },
      "create-operating-system": { title: "Register raw iPXE operating system", resource: "operatingSystem", action: "create", submit: "Register OS", fields: `${inputField("Name", "name", "", { required: true, minLength: 2 })}${inputField("Description", "description")}${textareaField("iPXE script", "ipxeScript", "", { rows: 6, mono: true, required: true, placeholder: "#!ipxe\ndhcp\nchain https://boot.example.com/ubuntu.ipxe", help: "Required. Supply a reachable production boot target; raw iPXE is tenant-scoped and does not require a Site association." })}${textareaField("Default user data", "userData", "#cloud-config\npackages:\n  - nvidia-container-toolkit", { rows: 5, mono: true })}${checkboxField("Enable phone home", "phoneHomeEnabled", true, "A successful phone home is reported as a BootCompleted status-history event while the Instance remains Ready.")}${checkboxField("Allow Instance user-data override", "allowOverride", true)}<div class="form-note form-field-wide">This guided path uses the raw iPXE boot model. Templated iPXE and image-based operating systems have additional Site-specific requirements.</div>` },
      "create-tenant-account": { title: "Create tenant account", resource: "tenantAccount", action: "create", submit: "Create invitation", fields: inputField("Tenant organization", "tenantOrg", "", { required: true, pattern: "[A-Za-z0-9_-]+", minLength: 1, wide: true }) },
      "edit-tenant-account": { title: "Edit tenant account", resource: "tenantAccount", action: "update", submit: "Replace capabilities", item: account, fields: `${checkboxField("Targeted instance creation account default", "defaultTargeted", account?.targetedInstanceCreation?.accountDefault === true, "PATCH uses replace semantics for every site override.")}${capabilityRows}` },
      "accept-tenant-account": { title: "Accept tenant account invitation", resource: "tenantAccount", action: "accept", submit: "Accept invitation", item: account, fields: `${inputField("Tenant contact ID", "tenantContactId", runtime.currentUserId || "", { wide: true, help: "Optional when NICo can infer the requesting user." })}<div class="form-note">Accept only invitations belonging to the current Tenant. The API verifies the requesting user and Tenant Account.</div>` },
      "delete-tenant-account": { title: "Delete tenant account", resource: "tenantAccount", action: "delete", submit: "Delete tenant account", danger: true, item: account, fields: `<p>Delete the relationship with <strong>${escapeHTML(account?.displayName || id)}</strong>? Existing allocations must permit deletion.</p>` },
      "create-allocation": { title: "Create allocation", resource: "allocation", action: "create", submit: "Create allocation", fields: allocationCreateFields() },
      "create-compute-allocation": { title: "Create compute allocation", resource: "allocation", action: "create", submit: "Create compute allocation", fields: allocationCreateFields("InstanceType") },
      "create-network-allocation": { title: "Create network allocation", resource: "allocation", action: "create", submit: "Create network allocation", fields: allocationCreateFields("IPBlock") },
      "edit-allocation": { title: "Edit allocation", resource: "allocation", action: "update", submit: "Save allocation", item: allocation, fields: `${inputField("Name", "name", allocation?.name, { required: true, minLength: 2 })}${inputField("Description", "description", allocation?.description || "")}` },
      "edit-allocation-constraint": { title: "Edit allocation constraint", resource: "allocation", action: "update", submit: "Update constraint", item: allocation, secondaryId: constraint?.id || secondaryId, fields: `${inputField("Resource", "resource", allocationResourceLabel(constraint), { readonly: true, wide: true })}${inputField(constraint?.resourceType === "IPBlock" ? "Allocated prefix length" : "Reserved machine count", "constraintValue", constraint?.constraintValue ?? "", { type: "number", required: true, min: 0 })}` },
      "delete-allocation": { title: "Delete allocation", resource: "allocation", action: "delete", submit: "Delete allocation", danger: true, item: allocation, fields: `<p>Delete <strong>${escapeHTML(allocation?.name || id)}</strong>? NICo will validate that dependent resources permit deletion.</p>` },
      "create-instance-type": { title: "Create instance type", resource: "instanceType", action: "create", submit: "Create instance type", fields: `${inputField("Name", "name", "", { required: true, minLength: 2 })}${inputField("Description", "description")}${selectField("Site", "siteId", siteOptions(), siteId, { required: true })}${inputField("Controller machine type", "controllerMachineType")}${textareaField("Labels JSON", "labels", "{}", { rows: 3, mono: true })}${textareaField("Machine capabilities JSON", "machineCapabilities", "[]", { rows: 5, mono: true, help: "Create fields are limited to type, name, frequency, capacity, vendor, count, inactiveDevices, and deviceType." })}` },
      "edit-instance-type": { title: "Edit instance type", resource: "instanceType", action: "update", submit: "Save instance type", item: instanceType, fields: `${inputField("Name", "name", instanceType?.name, { required: true, minLength: 2 })}${inputField("Description", "description", instanceType?.description || "")}${textareaField("Labels JSON", "labels", prettyJSON(instanceType?.labels, {}), { rows: 3, mono: true })}${textareaField("Machine capabilities JSON", "machineCapabilities", prettyJSON(instanceType?.machineCapabilities, []), { rows: 5, mono: true, help: "PATCH fields are schema-projected; response IDs, status, and unknown fields are not sent." })}` },
      "associate-machines": { title: "Associate machines", resource: "machineAssociation", action: "create", submit: "Associate machines", item: instanceType, fields: `${selectField("Instance type", "associationInstanceTypeId", machineAssociationTypeOptions(instanceType?.siteId), secondaryId === "choose-instance-type" ? "" : id, { required: true, wide: true, emptyLabel: "Choose an instance type", help: "Choose the target for this batch. Changing it clears your machine selection." })}<div class="form-field-wide" data-association-choices>${machineAssociationChoices(secondaryId === "choose-instance-type" ? null : instanceType)}</div>` },
      "delete-machine-association": { title: "Delete machine association", resource: "machineAssociation", action: "delete", submit: "Remove association", danger: true, item: instanceType, secondaryId, fields: `<p>Remove machine <strong class="mono">${escapeHTML(secondaryId)}</strong> from <strong>${escapeHTML(instanceType?.name || id)}</strong>?</p>` },
      "delete-instance-type": { title: "Delete instance type", resource: "instanceType", action: "delete", submit: "Delete instance type", danger: true, item: instanceType, fields: `<p>Delete <strong>${escapeHTML(instanceType?.name || id)}</strong>? Associated or allocated machines can prevent deletion.</p>` },
      "create-vpc": { title: "Create VPC", resource: "vpc", action: "create", submit: "Create VPC", fields: `${inputField("Name", "name", "", { required: true, minLength: 2 })}${inputField("Description", "description")}${selectField("Site", "siteId", tenantAllocationSiteOptions(), siteId, { required: true, help: "NICo requires a Registered allocation for this tenant at the selected site." })}${selectField("Network virtualization", "networkVirtualizationType", [{ value: "", label: "Use site default" }, { value: "ETHERNET_VIRTUALIZER", label: "Ethernet virtualizer" }, { value: "FNN", label: "FNN native networking" }, { value: "FLAT", label: "Flat underlay" }], "")}${selectField("Routing profile", "routingProfile", routingProfileOptions(siteId), "", { help: "FNN only. Choices are the enum accepted by the deployed REST API; omission uses the site's default." })}${textareaField("Routing profile overrides JSON", "routingProfileOverrides", "", { rows: 4, mono: true, help: "Optional FNN-only object. Omit to inherit the named profile." })}${inputField("Requested VNI", "vni", "", { type: "number", min: 0, max: 65535 })}${selectField("Network security group", "networkSecurityGroupId", networkSecurityGroupOptions(siteId), "", { emptyLabel: "No network security group", hidden: selectedSite?.capabilities?.networkSecurityGroup !== true, disabled: selectedSite?.capabilities?.networkSecurityGroup !== true, help: "Only known Ready groups for this tenant and site are selectable." })}${selectField("Default NVLink logical partition", "nvLinkLogicalPartitionId", nvLinkPartitionOptions(siteId), "", { emptyLabel: "No default partition", hidden: selectedSite?.capabilities?.nvLinkPartition !== true, disabled: selectedSite?.capabilities?.nvLinkPartition !== true })}${textareaField("Labels JSON", "labels", "{}", { rows: 3, mono: true })}${siteCapabilityNote(siteId)}` },
      "edit-vpc": { title: "Update VPC", resource: "vpc", action: "update", submit: "Save VPC", item: vpc, fields: `${inputField("Name", "name", vpc?.name, { required: true, minLength: 2 })}${inputField("Description", "description", vpc?.description || "")}${selectField("Network security group", "networkSecurityGroupId", networkSecurityGroupOptions(vpc?.siteId, vpc?.networkSecurityGroupId), vpc?.networkSecurityGroupId || "", { emptyLabel: "No network security group", hidden: selectedSite?.capabilities?.networkSecurityGroup !== true, disabled: selectedSite?.capabilities?.networkSecurityGroup !== true, help: "Only known Ready groups for this tenant and site are selectable; use Clear to detach the current group." })}${checkboxField("Clear network security group", "clearNetworkSecurityGroup")}${selectField("Default NVLink logical partition", "nvLinkLogicalPartitionId", nvLinkPartitionOptions(vpc?.siteId, vpc?.nvLinkLogicalPartitionId), vpc?.nvLinkLogicalPartitionId || "", { emptyLabel: "Detach default partition", hidden: selectedSite?.capabilities?.nvLinkPartition !== true, disabled: selectedSite?.capabilities?.nvLinkPartition !== true || Boolean(vpcDefaultNVLinkEditBlocker), help: vpcDefaultNVLinkEditBlocker || "Only known Ready partitions at this VPC's site are selectable." })}${checkboxField("Clear default NVLink logical partition", "clearNVLinkLogicalPartition", false, vpcDefaultNVLinkEditBlocker, { disabled: Boolean(vpcDefaultNVLinkEditBlocker) || !vpc?.nvLinkLogicalPartitionId })}${textareaField("Routing profile overrides JSON", "routingProfileOverrides", vpc?.routingProfileOverrides ? prettyJSON(vpc.routingProfileOverrides, {}) : "", { rows: 4, mono: true, help: "Optional. An empty object restores inheritance; blank preserves an absent definition." })}${textareaField("Labels JSON", "labels", prettyJSON(vpc?.labels, {}), { rows: 3, mono: true })}<div class="form-note"><strong>Immutable here:</strong> site, VNI, and virtualization type. Eligible non-FNN VPCs expose the separate FNN conversion workflow.</div>` },
      "convert-vpc-to-fnn": { title: "Convert VPC to FNN", resource: "vpc", action: "convert", submit: "Convert to FNN", item: vpc, blockedReason: firstBlocker(vpc?.networkVirtualizationType === "FNN" ? "This VPC already uses FNN." : "", byId("sites", vpc?.siteId)?.capabilities?.nativeNetworking !== true ? "Native networking is not enabled for this VPC's site." : "", registeredSiteBlocker(vpc?.siteId), vpcTopologyBlocker), fields: `<p>Convert <strong>${escapeHTML(vpc?.name || id)}</strong> to FNN native networking?</p><div class="form-note">NICo permits one-way conversion from a non-FNN VPC to <span class="mono">FNN</span>, and only while the VPC has no Subnets or Instances.</div>` },
      "delete-vpc": { title: "Delete VPC", resource: "vpc", action: "delete", submit: "Delete VPC", danger: true, item: vpc, blockedReason: firstBlocker(registeredSiteBlocker(vpc?.siteId), vpcTopologyBlocker), fields: `<p>Delete <strong>${escapeHTML(vpc?.name || id)}</strong>?</p><div class="form-note">Deletion is asynchronous and remains visible until NICo returns 404.</div>` },
      "create-address-space": { title: "Create address space", resource: "subnet", action: "create", submit: "Create address space", blockedReason: registeredSiteBlocker(siteId), fields: `${selectField("VPC", "vpcId", addressSpaceVpcOptions(siteId), addressSpaceVpcOptions(siteId)[0]?.value || "", { required: true, help: "The VPC type selects the canonical Subnet or FNN VPC Prefix endpoint." })}${inputField("Name", "name", "", { required: true, minLength: 2 })}${inputField("Description", "description")}${inputField("Prefix length", "prefixLength", "", { type: "number", required: true, min: 8, max: 31 })}${selectField("IPv4 allocation", "ipv4BlockId", tenantIPBlockOptions(siteId, "IPv4"), "", { emptyLabel: "Select a tenant IPv4 block", help: "Required for Ethernet virtualizer Subnets. NICo does not currently support IPv6 Subnet creation." })}${selectField("IP allocation", "ipBlockId", tenantIPBlockOptions(siteId), "", { emptyLabel: "Select a tenant IP block", hidden: true, disabled: true, help: "FNN VPC prefix only." })}<div class="form-note" data-address-space-note>Select a VPC to validate its virtualization type and available tenant IP allocations.</div>` },
      "edit-subnet": { title: "Update subnet", resource: "subnet", action: "update", submit: "Save subnet", item: subnet, fields: `${inputField("Name", "name", subnet?.name, { required: true, minLength: 2 })}${inputField("Description", "description", subnet?.description || "")}<div class="form-note">VPC, IP block allocations, and prefix length are immutable.</div>` },
      "delete-subnet": { title: "Delete subnet", resource: "subnet", action: "delete", submit: "Delete subnet", danger: true, item: subnet, blockedReason: firstBlocker(registeredSiteBlocker(subnet?.siteId), addressDeleteBlocker), fields: `<p>Delete <strong>${escapeHTML(subnet?.name || id)}</strong>?</p><div class="form-note">Deletion is complete only after NICo no longer returns the Subnet.</div>` },
      "edit-vpc-prefix": { title: "Update FNN prefix", resource: "vpcPrefix", action: "update", submit: "Save FNN prefix", item: vpcPrefix, fields: `${inputField("Name", "name", vpcPrefix?.name, { required: true, minLength: 2 })}<div class="form-note">The backing VPC, IP block, and prefix length are immutable.</div>` },
      "delete-vpc-prefix": { title: "Delete FNN prefix", resource: "vpcPrefix", action: "delete", submit: "Delete FNN prefix", danger: true, item: vpcPrefix, blockedReason: firstBlocker(registeredSiteBlocker(vpcPrefix?.siteId), addressDeleteBlocker), fields: `<p>Delete <strong>${escapeHTML(vpcPrefix?.name || id)}</strong>?</p><div class="form-note">Deletion is complete only after NICo no longer returns the VPC Prefix.</div>` },
      "create-infiniband-partition": { title: "Create InfiniBand partition", resource: "infinibandPartition", action: "create", submit: "Create partition", fields: `${inputField("Name", "name", "", { required: true, minLength: 2 })}${inputField("Description", "description")}${selectField("Site", "siteId", tenantAllocationSiteOptions(), siteId, { required: true, help: "NICo requires a Registered allocation for this tenant at the selected site." })}${textareaField("Labels JSON", "labels", "{}", { rows: 3, mono: true })}<div class="form-note">NICo assigns the partition key, service level, rate, MTU, and SHARP configuration through its fabric controller.</div>` },
      "edit-infiniband-partition": { title: "Update InfiniBand partition", resource: "infinibandPartition", action: "update", submit: "Save partition", item: infinibandPartition, fields: `${inputField("Name", "name", infinibandPartition?.name, { required: true, minLength: 2 })}${inputField("Description", "description", infinibandPartition?.description || "")}${textareaField("Labels JSON", "labels", prettyJSON(infinibandPartition?.labels, {}), { rows: 3, mono: true })}` },
      "delete-infiniband-partition": { title: "Delete InfiniBand partition", resource: "infinibandPartition", action: "delete", submit: "Delete partition", danger: true, item: infinibandPartition, blockedReason: infinibandDeleteBlocker, fields: `<p>Delete <strong>${escapeHTML(infinibandPartition?.name || id)}</strong>?</p><div class="form-note">Detach every Instance InfiniBand interface first.</div>` },
      "create-nvlink-logical-partition": { title: "Create NVLink logical partition", resource: "nvLinkLogicalPartition", action: "create", submit: "Create partition", fields: `${inputField("Name", "name", "", { required: true, minLength: 2 })}${inputField("Description", "description")}${selectField("Site", "siteId", tenantAssociatedSiteOptions().filter((option) => byId("sites", option.value)?.capabilities?.nvLinkPartition === true), siteId, { required: true, help: "Only known tenant-associated sites that explicitly advertise NVLink partition support are selectable." })}` },
      "edit-nvlink-logical-partition": { title: "Update NVLink logical partition", resource: "nvLinkLogicalPartition", action: "update", submit: "Save partition", item: nvLinkLogicalPartition, fields: `${inputField("Name", "name", nvLinkLogicalPartition?.name, { required: true, minLength: 2 })}${inputField("Description", "description", nvLinkLogicalPartition?.description || "")}` },
      "delete-nvlink-logical-partition": { title: "Delete NVLink logical partition", resource: "nvLinkLogicalPartition", action: "delete", submit: "Delete partition", danger: true, item: nvLinkLogicalPartition, blockedReason: nvLinkDeleteBlocker, fields: `<p>Delete <strong>${escapeHTML(nvLinkLogicalPartition?.name || id)}</strong>?</p><div class="form-note">Detach every Instance GPU interface and VPC default first.</div>` },
      "create-instance": { title: "Create instance", resource: "instance", action: "create", submit: "Launch instance", fields: commonCreateInstanceFields(false) },
      "batch-create-instances": { title: "Create instance batch", resource: "instance", action: "create", submit: "Launch batch", fields: commonCreateInstanceFields(true) },
      "edit-instance": { title: "Edit instance", resource: "instance", action: "update", submit: "Save instance", item: instance, fields: `${inputField("Name", "name", instance?.name, { required: true, minLength: 2 })}${inputField("Description", "description", instance?.description || "")}${selectField("Operating system", "operatingSystemId", operatingSystemOptions(siteId, instance?.operatingSystemId), instance?.operatingSystemId || "", { emptyLabel: "No managed operating system" })}${checkboxField("Clear managed operating system", "clearOperatingSystem")}${textareaField("iPXE script", "ipxeScript", instance?.ipxeScript || "", { rows: 3, mono: true })}${checkboxField("Clear iPXE script", "clearIpxeScript")}${textareaField("User data", "userData", instance?.userData || "", { rows: 3, mono: true })}${checkboxField("Clear user data", "clearUserData")}${inputField("Network security group ID", "networkSecurityGroupId", instance?.networkSecurityGroupId || "", { hidden: selectedSite?.capabilities?.networkSecurityGroup !== true, disabled: selectedSite?.capabilities?.networkSecurityGroup !== true, help: "Omit to preserve the current group." })}${checkboxField("Clear network security group", "clearNetworkSecurityGroup")}${inputField("Power profile", "powerProfile", instance?.powerProfile || "", { hidden: selectedSite?.capabilities?.dpsPowerManagement !== true, disabled: selectedSite?.capabilities?.dpsPowerManagement !== true })}${checkboxField("Clear power profile", "clearPowerProfile")}${textareaField("SSH key group IDs JSON", "sshKeyGroupIds", prettyJSON(instance?.sshKeyGroupIds, []), { rows: 2, mono: true })}${textareaField("Labels JSON", "labels", prettyJSON(instance?.labels, {}), { rows: 3, mono: true })}${textareaField("Secondary VPC IDs JSON", "secondaryVpcIds", prettyJSON(instance?.secondaryVpcIds, []), { rows: 2, mono: true })}${textareaField("Interfaces JSON", "interfaces", prettyJSON(editableInterfaces, []), { rows: 4, mono: true })}${textareaField("InfiniBand interfaces JSON", "infinibandInterfaces", prettyJSON(editableInfiniBand, []), { rows: 4, mono: true })}${textareaField("NVLink interfaces JSON", "nvLinkInterfaces", prettyJSON(editableNVLink, []), { rows: 4, mono: true, hidden: !nvLinkUpdateAllowed, disabled: !nvLinkUpdateAllowed, help: nvLinkUpdateBlockedByDefault ? "NICo does not allow NVLink replacement while this default-partition VPC already has NVLink interface rows." : instanceVpc?.nvLinkLogicalPartitionId ? "A matching subset may be attached because this Instance has no current NVLink rows." : "The supplied array replaces current NVLink interfaces." })}${textareaField("DPU service deployments JSON", "dpuExtensionServiceDeployments", prettyJSON(editableDpuServices, []), { rows: 4, mono: true })}${selectField("Auto network", "autoNetwork", [{ value: "preserve", label: "Preserve" }, { value: "true", label: "Enable" }, { value: "false", label: "Disable" }], "preserve")}${selectField("Always boot with custom iPXE", "alwaysBootWithCustomIpxe", [{ value: "preserve", label: "Preserve" }, { value: "true", label: "Enable" }, { value: "false", label: "Disable" }], "preserve")}${selectField("Phone home", "phoneHomeEnabled", [{ value: "preserve", label: "Preserve" }, { value: "true", label: "Enable" }, { value: "false", label: "Disable" }], "preserve")}${checkboxField("Trigger reboot", "triggerReboot")}${checkboxField("Reboot with custom iPXE", "rebootWithCustomIpxe")}${checkboxField("Apply pending updates on reboot", "applyUpdatesOnReboot")}<div class="form-note"><strong>Replace semantics:</strong> labels, keys, interfaces, InfiniBand, and supported NVLink/DPU service arrays replace their current values. Response-only IDs, status, MAC, GUID, and assigned IP fields are excluded.</div>` },
      "reboot-instance": { title: "Reboot instance", resource: "instance", action: "update", submit: "Reboot instance", item: instance, fields: `${checkboxField("Reboot with custom iPXE", "rebootWithCustomIpxe")}${checkboxField("Apply pending updates on reboot", "applyUpdatesOnReboot", true)}<p>NICo will report lifecycle progression through <span class="mono">Rebooting</span> and back to <span class="mono">Ready</span> or <span class="mono">Error</span>.</p>` },
      "release-instance": { title: "Delete instance", resource: "instance", action: "delete", submit: "Delete instance", danger: true, item: instance, fields: `<div class="form-field-wide"><p>Delete <strong>${escapeHTML(instance?.name || id)}</strong> and release its machine for another onboarding run?</p><p>This ends the workload. The guest’s disk contents may be erased during cleanup.</p><div class="form-note">Keeps the tenant relationship, compute and network allocations, VPC and address space, OS definition, fabric resources, and machine/type associations.</div><p>Deletion is asynchronous. Wait for the instance to disappear and its machine to become unallocated and <strong>Ready</strong> or <strong>Reset</strong> before launching again.</p></div>` },
      "delete-instance": { title: "Delete instance", resource: "instance", action: "delete", submit: "Terminate instance", danger: true, item: instance, fields: `${selectField("Machine health category", "healthCategory", ["Hardware", "Network", "Performance", "Storage", "Software", "Other"], "", { emptyLabel: "No health issue" })}${inputField("Machine health summary", "healthSummary", "")}${textareaField("Machine health details", "healthDetails", "", { rows: 3 })}${canTargetMachineAtSite(instance?.siteId) ? checkboxField("Repair tenant", "isRepairTenant") : '<div class="form-note">Repair-tenant termination is unavailable because targeted instance creation is not effective for this Tenant Account and site.</div>'}<p>Deletion is asynchronous. The inventory will track <span class="mono">Terminating</span> until NICo removes the instance.</p>` }
    };
    const definition = definitions[workflow] || null;
    if (definition && workflow === "edit-instance" && fabricDetachLimitationNote) {
      definition.fields += fabricDetachLimitationNote;
    }
    return definition;
  }

  function ensureModalRoot() {
    let root = document.getElementById("nico-modal-root");
    if (!root && document.body?.insertAdjacentHTML) {
      document.body.insertAdjacentHTML("beforeend", '<div id="nico-modal-root"></div>');
      root = document.getElementById("nico-modal-root");
    }
    return root;
  }

  let workflowDialogGeneration = 0;

  function closeWorkflowDialog() {
    workflowDialogGeneration += 1;
    const root = document.getElementById("nico-modal-root");
    if (root) root.innerHTML = "";
  }

  function renderWorkflowModal(workflow, definition, loading = false) {
    const root = ensureModalRoot();
    if (!root) return null;
    const workflowDocs = documentationLinks(documentationForWorkflow(workflow, definition.resource), "documentation-links-modal");
    const content = loading
      ? `<div class="modal-body workflow-loading" role="status" aria-live="polite"><span class="workflow-spinner" aria-hidden="true"></span><strong>Loading launch options…</strong><p>Finding available machines, operating systems, and networks.</p></div><div class="modal-actions"><button type="button" class="button" data-modal-close>Cancel</button><button type="button" class="button button-primary" disabled>${escapeHTML(definition.submit)}</button></div>`
      : `<form class="workflow-form"><div class="modal-body"><div class="form-grid">${definition.fields}</div><div class="inline-alert" role="alert"${definition.blockedReason ? "" : " hidden"}>${escapeHTML(definition.blockedReason || "")}</div></div><div class="modal-actions"><button type="button" class="button" data-modal-close>Cancel</button><button type="submit" class="button ${definition.danger ? "button-danger" : "button-primary"}"${definition.blockedReason ? " disabled" : ""}>${escapeHTML(definition.submit)}</button></div></form>`;
    root.innerHTML = `<div class="modal-backdrop" data-modal-close><section class="modal-card" role="dialog" aria-modal="true" aria-labelledby="nico-dialog-title" aria-busy="${loading}" data-workflow="${escapeHTML(workflow)}"><div class="modal-head"><div><div class="drawer-eyebrow">Authorized NICo workflow</div><h2 id="nico-dialog-title">${escapeHTML(definition.title)}</h2>${workflowDocs}</div><button type="button" class="close-button" data-modal-close aria-label="Close dialog">${icon("i-close", "icon")}</button></div>${content}</section></div>`;
    root.querySelectorAll?.("[data-modal-close]").forEach((element) => element.addEventListener("click", (event) => {
      if (event.currentTarget === event.target || event.currentTarget.matches?.("button")) closeWorkflowDialog();
    }));
    if (loading) root.querySelector?.('[aria-label="Close dialog"]')?.focus();
    return root;
  }

  function replaceSelectOptions(select, options, settings = {}) {
    if (!select) return "";
    const preferred = String(settings.preferred ?? select.value ?? "");
    const selected = options.some((option) => String(option.value) === preferred)
      ? preferred
      : settings.selectFirst ? String(options[0]?.value || "") : "";
    const emptyOption = settings.emptyLabel !== undefined
      ? `<option value="">${escapeHTML(settings.emptyLabel)}</option>` : "";
    select.innerHTML = `${emptyOption}${options.map((option) => `<option value="${escapeHTML(option.value)}">${escapeHTML(option.label)}</option>`).join("")}`;
    select.value = selected;
    return selected;
  }

  function bindPreparedExpectedMachine(form) {
    const picker = form.querySelector("[data-prepared-machine]");
    const builtin = form.querySelector("[data-use-prepared-machine]");
    const status = form.querySelector("[data-prepared-machine-status]");
    const alert = form.querySelector('[role="alert"]');
    const submit = form.querySelector('[type="submit"]');
    const textFields = ["name", "siteId", "bmcMacAddress", "bmcIpAddress", "chassisSerialNumber",
      "defaultBmcUsername", "defaultBmcPassword", "rackId", "skuId", "manufacturer", "model"];
    const allowed = new Set([...textFields, "isDpfEnabled", "fallbackDPUSerialNumbers", "labels", "hostLifecycleProfile"]);
    const load = async (readFile) => {
      picker.disabled = true;
      if (builtin) builtin.disabled = true;
      submit.disabled = true;
      alert.hidden = true;
      status.textContent = "Loading prepared machine…";
      try {
        const file = await readFile();
        if (file.size > 65536) throw new Error("Prepared machine files must be 64 KiB or smaller.");
        let prepared;
        try { prepared = JSON.parse(await file.text()); }
        catch { throw new Error("Select a valid prepared machine JSON file."); }
        if (!prepared || typeof prepared !== "object" || Array.isArray(prepared)) {
          throw new Error("The file must contain one Expected Machine object.");
        }
        if (Object.keys(prepared).some((key) => !allowed.has(key))) {
          throw new Error("The file contains unsupported fields. Use an Expected Machine create request.");
        }
        if (textFields.some((key) => prepared[key] !== undefined && typeof prepared[key] !== "string")) {
          throw new Error("Machine identity and credential fields must be strings.");
        }
        if (!prepared.bmcMacAddress?.trim() || !prepared.chassisSerialNumber?.trim()) {
          throw new Error("BMC MAC address and chassis serial number are required in the file.");
        }
        if (typeof prepared.isDpfEnabled !== "boolean") {
          throw new Error("Set isDpfEnabled to true or false in the prepared file.");
        }
        const siteId = prepared.siteId || form.elements.namedItem("siteId").value;
        if (!expectedMachineSiteOptions().some((site) => site.value === siteId)
          || !canCreateExpectedMachineAtSite(siteId)) {
          throw new Error("The prepared machine Site is not available for Expected Machine creation.");
        }
        const serials = prepared.fallbackDPUSerialNumbers ?? [];
        const labels = prepared.labels ?? {};
        const profile = prepared.hostLifecycleProfile ?? {};
        if (!Array.isArray(serials) || serials.some((serial) => typeof serial !== "string" || !serial.trim())) {
          throw new Error("Fallback DPU serial numbers must be an array of nonempty strings.");
        }
        if (!labels || typeof labels !== "object" || Array.isArray(labels)
          || Object.values(labels).some((value) => typeof value !== "string")) {
          throw new Error("Labels must be an object with string values.");
        }
        if (!profile || typeof profile !== "object" || Array.isArray(profile)
          || Object.keys(profile).some((key) => key !== "disableLockdown")
          || (profile.disableLockdown !== undefined && typeof profile.disableLockdown !== "boolean")) {
          throw new Error("Host lifecycle profile supports a boolean disableLockdown field.");
        }
        // Validate detached controls before changing any visible fields. Never retain
        // the document or credentials in application state or browser storage.
        const values = Object.fromEntries(textFields.map((key) => [key, prepared[key] ?? ""]));
        values.siteId = siteId;
        for (const [key, value] of Object.entries(values)) {
          const candidate = form.elements.namedItem(key).cloneNode(true);
          candidate.value = value;
          if (!candidate.checkValidity() || (candidate.maxLength >= 0 && value.length > candidate.maxLength)) {
            throw new Error("A prepared field does not meet the form requirements. Check identity formats and field lengths.");
          }
        }
        if (!form.isConnected) return;
        Object.entries(values).forEach(([key, value]) => { form.elements.namedItem(key).value = value; });
        form.elements.namedItem("isDpfEnabled").checked = prepared.isDpfEnabled;
        form.elements.namedItem("disableLockdown").checked = profile.disableLockdown === true;
        form.elements.namedItem("fallbackDPUSerialNumbers").value = JSON.stringify(serials, null, 2);
        form.elements.namedItem("labels").value = JSON.stringify(labels, null, 2);
        status.textContent = "Prepared machine loaded. Review the fields, then select Add expected machine.";
      } catch (error) {
        status.textContent = "";
        alert.textContent = error.message;
        alert.hidden = false;
      } finally {
        picker.value = "";
        picker.disabled = false;
        if (builtin) builtin.disabled = false;
        submit.disabled = false;
      }
    };
    picker.addEventListener("change", () => {
      const file = picker.files?.[0];
      if (file) load(() => file);
    });
    if (builtin) {
      const loadBuiltin = () => load(async () => {
        const controller = new AbortController();
        const timeout = setTimeout(() => controller.abort(), 15000);
        try {
          const response = await fetch(runtime.preparedMachineURL, { cache: "no-store", signal: controller.signal });
          if (!response.ok) throw new Error("Prepared machine unavailable");
          return await response.blob();
        } catch {
          throw new Error("The prepared machine could not be loaded. Retry or use another file.");
        } finally { clearTimeout(timeout); }
      });
      builtin.addEventListener("click", loadBuiltin);
      loadBuiltin();
    }
  }

  function bindInstanceCreationDependencies(form, batch) {
    const field = (name) => form.elements?.namedItem(name);
    const fieldLabel = (name) => field(name)?.closest?.("label");
    const toggleCapabilityField = (name, enabled) => {
      const control = field(name);
      const label = fieldLabel(name);
      if (!control || !label) return;
      label.hidden = !enabled;
      control.disabled = !enabled;
      if (!enabled && "value" in control) control.value = "";
    };
    const updateUnhealthyMachineField = () => {
      const wrapper = form.querySelector?.("[data-target-unhealthy-field]");
      const checkbox = field("allowUnhealthyMachine");
      const selectedMachine = byId("machines", field("machineId")?.value);
      const hasMachine = Boolean(selectedMachine);
      const overrideRequired = hasMachine && machineRequiresUnhealthyOverride(selectedMachine);
      if (wrapper) wrapper.hidden = !hasMachine;
      if (wrapper?.dataset) wrapper.dataset.overrideRequired = String(Boolean(overrideRequired));
      if (checkbox) {
        checkbox.required = Boolean(overrideRequired);
        if (!hasMachine) checkbox.checked = false;
      }
    };
    const updateVpcDependencies = () => {
      const selectedVpc = byId("vpcs", field("vpcId")?.value);
      replaceSelectOptions(field("subnetId"), subnetOptions(selectedVpc?.id), {
        emptyLabel: "Use Interfaces JSON or auto network",
        selectFirst: true,
        preferred: onboardingChoice(form, "subnets", subnetOptions(selectedVpc?.id), field("subnetId")?.value)
      });
      const site = byId("sites", field("siteId")?.value);
      toggleCapabilityField("nvLinkInterfaces", site?.capabilities?.nvLinkPartition === true);
      updateOnboardingInterfaces();
    };
    const updateOnboardingInterfaces = () => {
      if (!isOnboardingForm(form)) return;
      const vpc = byId("vpcs", field("vpcId")?.value);
      const prefixes = visibleItems("vpcPrefixes").filter((item) => item.vpcId === vpc?.id && hasStatus(item.status, ["ready"]));
      const prefixId = onboardingChoice(form, "vpcPrefixes", prefixes.map((item) => ({ value: item.id })));
      setOnboardingValue(form, "interfaces", vpc?.networkVirtualizationType === "FNN" && prefixId
        ? prettyJSON([{ vpcPrefixId: prefixId, isPhysical: true }], []) : "");
      setOnboardingValue(form, "autoNetwork", vpc?.networkVirtualizationType === "FLAT");
      const type = byId("instanceTypes", field("instanceTypeId")?.value);
      const machine = byId("machines", field("machineId")?.value);
      const capability = (machine?.machineCapabilities || type?.machineCapabilities || []).find((item) => item.type === "InfiniBand" && item.name && Number(item.count) > 0);
      const partitions = visibleItems("infinibandPartitions").filter((item) => item.siteId === vpc?.siteId && hasStatus(item.status, ["ready"]));
      const partitionId = onboardingChoice(form, "infinibandPartitions", partitions.map((item) => ({ value: item.id })));
      setOnboardingValue(form, "infinibandInterfaces", capability && partitionId ? prettyJSON([{
        partitionId, device: capability.name, ...(capability.vendor ? { vendor: capability.vendor } : {}), deviceInstance: 0, isPhysical: true
      }], []) : "");
    };
    const updateSiteDependencies = () => {
      const siteId = field("siteId")?.value || "";
      const site = byId("sites", siteId);
      const types = instanceTypeOptions(siteId);
      const availableTypes = types.filter((option) => {
        const stats = instanceTypeCapacityStats(byId("instanceTypes", option.value));
        const available = stats.maxAllocatable ?? stats.unusedUsable ?? stats.unused;
        return stats.source !== "api" || available == null || Number(available) > 0;
      });
      const targeted = !batch && canTargetMachineAtSite(siteId);
      const machines = targeted ? visibleItems("machines")
        .filter((machine) => machine.siteId === siteId && isMachineTargetCandidate(machine)) : [];
      const retainedMachine = machines.find((machine) => machine.id === field("machineId")?.value);
      const retainedType = types.find((option) => option.value === field("instanceTypeId")?.value);
      replaceSelectOptions(field("instanceTypeId"), types, {
        emptyLabel: batch ? "Select an authorized instance type" : "Select an instance type or targeted machine",
        selectFirst: batch,
        preferred: retainedMachine ? "" : retainedType?.value || onboardingChoice(form, "instanceTypes", availableTypes)
      });
      replaceSelectOptions(field("operatingSystemId"), operatingSystemOptions(siteId), {
        emptyLabel: "Use custom iPXE only",
        preferred: onboardingChoice(form, "operatingSystems", operatingSystemOptions(siteId), field("operatingSystemId")?.value)
      });
      replaceSelectOptions(field("operatingSystemId"), operatingSystemOptions(siteId), { emptyLabel: "Use custom iPXE only" });
      const keyPicker = form.querySelector("[data-ssh-key-picker]");
      if (keyPicker) keyPicker.outerHTML = sshKeyGroupPicker(siteId);
      replaceSelectOptions(field("vpcId"), vpcOptions(siteId), { emptyLabel: "Select an authorized VPC", selectFirst: true });

      if (!batch) {
        const namedMachines = new Map(infrastructureMachines().filter((machine) => !machine.expectedOnly).map((machine) => [machine.id, machine]));
        const suggestedMachine = isOnboardingForm(form) && !field("instanceTypeId")?.value
          ? machines.find((machine) => hasStatus(machine.status, ["ready"]) && !machineRequiresUnhealthyOverride(machine)) : null;
        replaceSelectOptions(field("machineId"), machines.map((machine) => targetedMachineOption(namedMachines.get(machine.id) || machine)), {
          emptyLabel: "Use instance type allocation",
          preferred: retainedMachine?.id || suggestedMachine?.id || ""
        });
        toggleCapabilityField("machineId", targeted);
        updateUnhealthyMachineField();
      }
      updateVpcDependencies();

      toggleCapabilityField("networkSecurityGroupId", site?.capabilities?.networkSecurityGroup === true);
      toggleCapabilityField("powerProfile", site?.capabilities?.dpsPowerManagement === true);
      const note = form.querySelector?.("[data-site-capability-note]");
      if (note) note.innerHTML = site
        ? `<strong>Site capabilities for ${escapeHTML(site.name)}:</strong> Targeted machines ${canTargetMachineAtSite(site.id) ? "enabled" : "disabled"}; image operating systems ${capabilityLabel(site.capabilities?.imageBasedOperatingSystem)}; NVLink ${capabilityLabel(site.capabilities?.nvLinkPartition)}; network security groups ${capabilityLabel(site.capabilities?.networkSecurityGroup)}; DPS power management ${capabilityLabel(site.capabilities?.dpsPowerManagement)}.`
        : "<strong>Site capabilities:</strong> Select an authorized site.";
    };

    field("siteId")?.addEventListener?.("change", updateSiteDependencies);
    field("vpcId")?.addEventListener?.("change", updateVpcDependencies);
    if (!batch) {
      field("instanceTypeId")?.addEventListener?.("change", () => {
        if (field("instanceTypeId")?.value && field("machineId")) field("machineId").value = "";
        updateUnhealthyMachineField();
        updateOnboardingInterfaces();
      });
      field("machineId")?.addEventListener?.("change", () => {
        if (field("machineId")?.value && field("instanceTypeId")) field("instanceTypeId").value = "";
        updateUnhealthyMachineField();
        updateOnboardingInterfaces();
      });
    }
    updateSiteDependencies();
  }

  function onboardingPrefixLength(block, target, maximum) {
    const parent = Number(block?.prefixLength);
    return block && Number.isInteger(parent) && parent < maximum
      ? Math.min(maximum, Math.max(target, parent + 1)) : "";
  }

  function bindAllocationCreationDependencies(form) {
    const list = form.querySelector?.("[data-allocation-constraint-list]");
    const add = form.querySelector?.("[data-add-allocation-constraint]");
    const note = form.querySelector?.("[data-allocation-resource-note]");
    const rows = () => [...(list?.querySelectorAll?.("[data-allocation-constraint-row]") || [])];
    const updateSummary = () => {
      if (!note) return;
      const count = rows().length;
      note.textContent = count
        ? `${count} constraint row${count === 1 ? "" : "s"}. Every resource is selected from authorized NICo inventory; arbitrary IDs are not accepted.`
        : "No constraints will be created. Add a constraint to reserve an Instance Type or root IP Block.";
    };
    const updateRow = (row, settings = {}) => {
      const resourceType = row.querySelector?.('[name="resourceType"]');
      const resource = row.querySelector?.('[name="resourceTypeId"]');
      const constraintType = row.querySelector?.('[name="constraintType"]');
      const constraintValue = row.querySelector?.('[name="constraintValue"]');
      const rowNote = row.querySelector?.("[data-allocation-constraint-note]");
      const type = resourceType?.value || "";
      const siteId = form.elements?.namedItem("siteId")?.value || "";
      if (settings.resetValue && constraintValue) constraintValue.value = "";
      const options = allocationResourceOptions(type, siteId);
      const collection = type === "IPBlock" ? "ipBlocks" : type === "InstanceType" ? "instanceTypes" : "";
      const unavailable = collection && (data.loadWarnings || []).some((warning) => warning.resource === collection && (!warning.siteId || warning.siteId === siteId));
      replaceSelectOptions(resource, options, {
        emptyLabel: !type ? "Select a resource type first"
          : unavailable && !options.length ? `${type === "IPBlock" ? "IP block" : "Instance Type"} inventory unavailable`
            : options.length ? "Select a known resource" : "No eligible resources at this site",
        preferred: onboardingChoice(form, collection, options, resource?.value)
      });
      if (resource) {
        resource.disabled = !type || !options.length;
        resource.required = Boolean(type && options.length);
      }
      if (constraintType) constraintType.disabled = !type || !options.length;
      if (constraintValue) {
        constraintValue.disabled = !type || !options.length;
        constraintValue.required = Boolean(type && options.length);
        if (!type) constraintValue.value = "";
        if (isOnboardingForm(form) && !constraintValue.value) {
          const block = byId("ipBlocks", resource?.value);
          constraintValue.value = type === "InstanceType" ? "1"
            : onboardingPrefixLength(block, 24, block?.protocolVersion === "IPv6" ? 128 : 32);
        }
      }
      if (rowNote) {
        rowNote.textContent = !type
          ? "Select a resource type to choose from known NICo inventory."
          : unavailable
            ? `${options.length ? "Only the returned partial inventory is selectable" : "The inventory is unavailable"}; arbitrary IDs are not accepted by this form.`
            : options.length
              ? `${options.length} eligible ${type === "IPBlock" ? "root IP block" : "Instance Type"}${options.length === 1 ? "" : "s"} returned for this site.`
              : `No Ready ${type === "IPBlock" ? "root IP blocks" : "Instance Types"} were returned for this site.`;
      }
    };
    const bindRow = (row) => {
      row.querySelector?.('[name="resourceType"]')?.addEventListener?.("change", () => updateRow(row, { resetValue: true }));
      row.querySelector?.('[name="resourceTypeId"]')?.addEventListener?.("change", () => {
        const value = row.querySelector?.('[name="constraintValue"]');
        if (value) value.value = "";
        if (isOnboardingForm(form)) updateRow(row);
      });
      row.querySelector?.("[data-remove-allocation-constraint]")?.addEventListener?.("click", () => {
        row.remove();
        updateSummary();
      });
      updateRow(row);
    };
    const addRow = () => {
      list?.insertAdjacentHTML?.("beforeend", allocationConstraintRow());
      const row = rows().at(-1);
      if (row) bindRow(row);
      updateSummary();
    };
    add?.addEventListener?.("click", addRow);
    form.elements?.namedItem("siteId")?.addEventListener?.("change", () => rows().forEach((row) => updateRow(row, { resetValue: true })));
    if (!rows().length) addRow();
    else rows().forEach(bindRow);
    updateSummary();
  }

  function allocationConstraintRequests(form) {
    const siteId = formValue(form, "siteId");
    return [...(form.querySelectorAll?.("[data-allocation-constraint-row]") || [])].flatMap((row, index) => {
      const resourceType = row.querySelector?.('[name="resourceType"]')?.value || "";
      const resourceTypeId = row.querySelector?.('[name="resourceTypeId"]')?.value || "";
      const constraintType = row.querySelector?.('[name="constraintType"]')?.value || "";
      const rawConstraintValue = row.querySelector?.('[name="constraintValue"]')?.value?.trim?.() || "";
      if (!resourceType && !resourceTypeId && !rawConstraintValue) return [];
      const constraintValue = Number(rawConstraintValue);
      const knownResource = allocationResourceOptions(resourceType, siteId)
        .some((option) => option.value === resourceTypeId);
      if (!["InstanceType", "IPBlock"].includes(resourceType)
        || !knownResource
        || constraintType !== "Reserved"
        || !rawConstraintValue
        || !Number.isInteger(constraintValue)
        || constraintValue < 0) {
        throw new Error(`Constraint ${index + 1} requires a known authorized resource and a non-negative integer Reserved value`);
      }
      return [{ resourceType, resourceTypeId, constraintType, constraintValue }];
    });
  }

  function bindMachineAssociationType(form, siteId) {
    const target = form.elements.namedItem("associationInstanceTypeId");
    const choices = form.querySelector("[data-association-choices]");
    const submit = form.querySelector('[type="submit"]');
    let generation = 0;
    const changeTarget = async () => {
      const current = ++generation;
      const id = target.value;
      form.dataset.associationReady = "";
      submit.disabled = true;
      const alert = form.querySelector('[role="alert"]');
      alert.hidden = true;
      if (!machineAssociationTypeOptions(siteId).some((option) => option.value === id)) {
        choices.innerHTML = machineAssociationChoices(null);
        return;
      }
      choices.innerHTML = '<p class="form-note" role="status">Loading eligible machines for this instance type…</p>';
      await requestInstanceTypeAssociations(id, { force: true });
      if (!form.isConnected || current !== generation) return;
      if (instanceTypeAssociations.get(id)?.status !== "loaded") {
        choices.innerHTML = '<p class="form-note" role="status">Machine associations could not be loaded. Select the instance type again to retry.</p>';
        return;
      }
      if (!machineAssociationTypeOptions(siteId).some((option) => option.value === id)) {
        choices.innerHTML = '<p class="form-note" role="status">This instance type is no longer available for association.</p>';
        return;
      }
      choices.innerHTML = machineAssociationChoices(byId("instanceTypes", id));
      form.dataset.associationReady = id;
      bindMachineAssociationSelection(form);
    };
    target.addEventListener("change", changeTarget);
    if (target.value && instanceTypeAssociations.get(target.value)?.status === "loaded") {
      form.dataset.associationReady = target.value;
      bindMachineAssociationSelection(form);
    } else submit.disabled = true;
  }

  function bindMachineAssociationSelection(form) {
    const choices = [...form.querySelectorAll("[data-machine-choice]")];
    const search = form.querySelector("[data-machine-search]");
    const summary = form.querySelector("[data-machine-selection-summary]");
    const clear = form.querySelector("[data-machine-clear]");
    const selectVisible = form.querySelector("[data-machine-select-visible]");
    const submit = form.querySelector('[type="submit"]');
    const update = () => {
      const selected = choices.filter((row) => row.querySelector("input").checked);
      const visible = choices.filter((row) => !row.hidden);
      const hiddenSelected = selected.filter((row) => row.hidden).length;
      summary.textContent = `${selected.length} selected · ${visible.length} of ${choices.length} shown${hiddenSelected ? ` · ${hiddenSelected} selected outside this search` : ""}`;
      clear.disabled = selected.length === 0;
      if (selectVisible) selectVisible.disabled = !visible.some((row) => !row.querySelector("input").checked);
      submit.disabled = selected.length === 0;
      form.querySelector("[data-machine-no-results]").hidden = visible.length > 0;
    };
    choices.forEach((row) => row.querySelector("input").addEventListener("change", update));
    search.addEventListener("keydown", (event) => {
      if (event.key === "Enter") event.preventDefault();
    });
    search.addEventListener("input", () => {
      const query = search.value.trim().toLowerCase();
      choices.forEach((row) => { row.hidden = !row.dataset.machineSearchText.includes(query); });
      update();
    });
    clear.addEventListener("click", () => {
      choices.forEach((row) => { row.querySelector("input").checked = false; });
      update();
    });
    selectVisible?.addEventListener("click", () => {
      choices.filter((row) => !row.hidden).forEach((row) => { row.querySelector("input").checked = true; });
      update();
    });
    update();
  }

  function bindVPCCreationDependencies(form) {
    const field = (name) => form.elements?.namedItem(name);
    const toggleField = (name, enabled, options = {}) => {
      const control = field(name);
      const label = control?.closest?.("label");
      if (!control || !label) return;
      label.hidden = !enabled;
      control.disabled = !enabled;
      if (!enabled && options.clear !== false) control.value = "";
    };
    const update = () => {
      const siteId = field("siteId")?.value || "";
      const site = byId("sites", siteId);
      const requestedType = field("networkVirtualizationType")?.value || "";
      const effectiveType = requestedType || (site?.capabilities?.nativeNetworking === true ? "FNN" : "ETHERNET_VIRTUALIZER");
      const fnn = effectiveType === "FNN";
      const routingProfileAuthorized = canTargetMachineAtSite(siteId);
      replaceSelectOptions(field("routingProfile"), routingProfileOptions(siteId));
      toggleField("routingProfile", fnn);
      if (field("routingProfile")) field("routingProfile").disabled = !fnn || !routingProfileAuthorized;
      toggleField("routingProfileOverrides", fnn);
      if (field("routingProfileOverrides")) field("routingProfileOverrides").disabled = !fnn || !routingProfileAuthorized;
      const networkSecurityGroupEnabled = site?.capabilities?.networkSecurityGroup === true;
      toggleField("networkSecurityGroupId", networkSecurityGroupEnabled);
      replaceSelectOptions(field("networkSecurityGroupId"), networkSecurityGroupEnabled ? networkSecurityGroupOptions(siteId) : [], {
        emptyLabel: networkSecurityGroupEnabled ? "No network security group" : "Network security groups unsupported at this site"
      });
      const nvLinkEnabled = site?.capabilities?.nvLinkPartition === true;
      toggleField("nvLinkLogicalPartitionId", nvLinkEnabled);
      replaceSelectOptions(field("nvLinkLogicalPartitionId"), nvLinkEnabled ? nvLinkPartitionOptions(siteId) : [], {
        emptyLabel: nvLinkEnabled ? "No default partition" : "NVLink unsupported at this site",
        preferred: onboardingChoice(form, "nvLinkLogicalPartitions", nvLinkEnabled ? nvLinkPartitionOptions(siteId) : [], field("nvLinkLogicalPartitionId")?.value)
      });
      const note = form.querySelector?.("[data-site-capability-note]");
      if (note) note.innerHTML = site
        ? `<strong>Site capabilities for ${escapeHTML(site.name)}:</strong> native networking ${capabilityLabel(site.capabilities?.nativeNetworking)}; NVLink ${capabilityLabel(site.capabilities?.nvLinkPartition)}; network security groups ${capabilityLabel(site.capabilities?.networkSecurityGroup)}; explicit routing profiles ${routingProfileAuthorized ? "authorized" : "require targeted instance creation"}.`
        : "<strong>Site capabilities:</strong> Select an authorized site.";
    };
    field("siteId")?.addEventListener?.("change", update);
    field("networkVirtualizationType")?.addEventListener?.("change", update);
    update();
  }

  function bindAddressSpaceCreationDependencies(form) {
    const field = (name) => form.elements?.namedItem(name);
    const toggleField = (name, enabled, required = false) => {
      const control = field(name);
      const label = control?.closest?.("label");
      if (!control || !label) return;
      label.hidden = !enabled;
      control.disabled = !enabled;
      control.required = Boolean(enabled && required);
      if (!enabled) control.value = "";
    };
    const updatePrefix = () => {
      const fnn = byId("vpcs", field("vpcId")?.value)?.networkVirtualizationType === "FNN";
      const block = byId("ipBlocks", field(fnn ? "ipBlockId" : "ipv4BlockId")?.value);
      setOnboardingValue(form, "prefixLength", onboardingPrefixLength(block, 28, fnn ? 31 : 30));
    };
    const update = () => {
      const vpc = byId("vpcs", field("vpcId")?.value);
      const siteId = vpc?.siteId || "";
      const classic = Boolean(vpc && (!vpc.networkVirtualizationType || vpc.networkVirtualizationType === "ETHERNET_VIRTUALIZER"));
      const fnn = vpc?.networkVirtualizationType === "FNN";
      replaceSelectOptions(field("ipv4BlockId"), classic ? tenantIPBlockOptions(siteId, "IPv4") : [], {
        emptyLabel: classic ? "Select a tenant IPv4 block" : "Ethernet virtualizer VPC required",
        preferred: onboardingChoice(form, "ipBlocks", classic ? tenantIPBlockOptions(siteId, "IPv4") : [], field("ipv4BlockId")?.value)
      });
      replaceSelectOptions(field("ipBlockId"), fnn ? tenantIPBlockOptions(siteId) : [], {
        emptyLabel: fnn ? "Select a tenant IP block" : "FNN VPC required",
        selectFirst: fnn,
        preferred: onboardingChoice(form, "ipBlocks", fnn ? tenantIPBlockOptions(siteId) : [], field("ipBlockId")?.value)
      });
      toggleField("ipv4BlockId", classic);
      toggleField("ipBlockId", fnn, fnn);
      const prefixLength = field("prefixLength");
      if (prefixLength) {
        prefixLength.min = "8";
        prefixLength.max = fnn ? "31" : "30";
      }
      updatePrefix();
      const description = field("description");
      if (description) {
        const label = description.closest?.("label");
        if (label) label.hidden = fnn;
        description.disabled = fnn;
        if (fnn) description.value = "";
      }
      const note = form.querySelector?.("[data-address-space-note]");
      if (note) note.textContent = !vpc
        ? "Select a Ready VPC to choose its canonical address-space endpoint."
        : classic
          ? "This Ethernet virtualizer VPC creates a Subnet from one required tenant IPv4 allocation; NICo does not currently support IPv6 Subnets."
          : fnn
            ? "This native-networking VPC creates a VPC Prefix from one known tenant IP allocation."
            : "FLAT VPCs do not support Subnet or VPC Prefix creation.";
    };
    field("vpcId")?.addEventListener?.("change", update);
    field("ipBlockId")?.addEventListener?.("change", updatePrefix);
    field("ipv4BlockId")?.addEventListener?.("change", updatePrefix);
    update();
  }

  async function openWorkflowDialog(workflow, id = "", secondaryId = "") {
    const generation = ++workflowDialogGeneration;
    const detailKinds = {
      "edit-tenant-account": "tenant",
      "edit-allocation": "allocation",
      "edit-allocation-constraint": "allocation",
      "edit-instance-type": "instanceType",
      "edit-instance": "instance",
      "release-instance": "instance",
      "edit-vpc": "vpc",
      "convert-vpc-to-fnn": "vpc",
      "delete-vpc": "vpc",
      "edit-subnet": "subnet",
      "delete-subnet": "subnet",
      "edit-vpc-prefix": "vpcPrefix",
      "delete-vpc-prefix": "vpcPrefix",
      "edit-infiniband-partition": "infinibandPartition",
      "delete-infiniband-partition": "infinibandPartition",
      "edit-nvlink-logical-partition": "nvLinkLogicalPartition",
      "delete-nvlink-logical-partition": "nvLinkLogicalPartition"
    };
    const detailKind = detailKinds[workflow];
    if (detailKind && id) {
      const detail = await requestResourceDetail(detailKind, id, { force: true });
      if (!detail) {
        showToast("Resource detail unavailable", "NICo did not return the canonical detail required to edit this resource safely.");
        return;
      }
      if (workflow === "edit-tenant-account" && detail.siteCapabilitiesAvailable !== true) {
        showToast("Capability detail unavailable", "NICo did not return the complete site-capability state required for a replace-style update.");
        return;
      }
    }
    if (["edit-instance", "reboot-instance"].includes(workflow) && id) {
      // Capture a current history baseline before a workflow can request a
      // reboot. A later Ready response is only terminal after this invocation
      // has observed a new Rebooting status (or the PATCH response did).
      await requestInstanceHistory(id, { force: true, requireCanonicalResponse: true });
      if (instanceHistory.get(id)?.status !== "loaded") {
        showToast("Status history unavailable", "NICo did not return the canonical lifecycle baseline required to edit or reboot this Instance safely.");
        return;
      }
    }
    if (workflow === "associate-machines" && id && secondaryId !== "choose-instance-type") {
      const targetType = byId("instanceTypes", id);
      if (!targetType?.siteId) {
        showToast("Machine association unavailable", "NICo did not return the Instance Type site required to select Machines safely.");
        return;
      }
      await requestInstanceTypeAssociations(id, { force: true });
      if (instanceTypeAssociations.get(id)?.status !== "loaded") {
        showToast("Machine associations unavailable", "NICo did not return the canonical association inventory required to select Machines safely.");
        return;
      }
    }
    if (workflow === "create-instance") {
      const preview = workflowDefinition(workflow, id, secondaryId);
      if (!preview || !canMutate(preview.resource, preview.action, preview.item)) {
        showToast("Action unavailable", "The current API role, tenant scope, or site capability does not permit this workflow.");
        return;
      }
      if (!renderWorkflowModal(workflow, preview, true)) return;
    }
    if ((state.view === "onboarding" && workflow.startsWith("create-")) || workflow === "create-instance") {
      await refreshResources().catch(() => null);
    }
    // A dismissed dialog or a newer action owns the modal now.
    if (generation !== workflowDialogGeneration) return;
    const definition = workflowDefinition(workflow, id, secondaryId);
    if (!definition || !canMutate(definition.resource, definition.action, definition.item)) {
      if (workflow === "create-instance") closeWorkflowDialog();
      showToast("Action unavailable", "The current API role, tenant scope, or site capability does not permit this workflow.");
      return;
    }
    const root = renderWorkflowModal(workflow, definition);
    if (!root) return;
    const form = root.querySelector?.("form");
    if (form) prepareOnboardingForm(form, workflow, id);
    if (isOnboardingForm(form)) {
      const note = workflow === "create-expected-machine"
        ? "Defaults follow the NICo local VM lab host identities and factory credentials. The matching host must exist for discovery."
        : workflow === "create-operating-system"
          ? "The demo boots the host's installed OS by exiting iPXE. Replace the script to install another OS. Phone home is off for this path."
          : "Demo values are prefilled and editable. Dependent resources come from the current site and tenant.";
      form.querySelector(".form-grid")?.insertAdjacentHTML("afterbegin", `<div class="form-note form-field-wide" data-onboarding-defaults>${escapeHTML(note)}</div>`);
    }
    if (form && ["create-instance", "batch-create-instances"].includes(workflow)) {
      bindInstanceCreationDependencies(form, workflow === "batch-create-instances");
    }
    if (form && ["create-allocation", "create-compute-allocation", "create-network-allocation"].includes(workflow)) bindAllocationCreationDependencies(form);
    if (form && workflow === "create-expected-machine") bindPreparedExpectedMachine(form);
    if (form && workflow === "associate-machines") bindMachineAssociationType(form, definition.item.siteId);
    if (form && workflow === "create-vpc") bindVPCCreationDependencies(form);
    if (form && workflow === "create-address-space") bindAddressSpaceCreationDependencies(form);
    form?.addEventListener("submit", (event) => {
      event.preventDefault();
      submitWorkflow(workflow, id, definition.secondaryId || secondaryId, form);
    });
    form?.querySelector?.("input:not([type=hidden]), select, textarea")?.focus();
  }

  function formValue(form, name) {
    return new FormData(form).get(name)?.toString() || "";
  }

  function formValues(form, name) {
    return [...new Set(new FormData(form).getAll(name)
      .map((value) => value.toString().trim()).filter(Boolean))];
  }

  function checked(form, name) {
    return Boolean(form.elements?.namedItem(name)?.checked);
  }

  function parseJSONField(form, name, expected, fallback) {
    const raw = formValue(form, name).trim();
    if (!raw) return fallback;
    let value;
    try { value = JSON.parse(raw); } catch { throw new Error(`${name} must contain valid JSON`); }
    if (expected === "array" && !Array.isArray(value)) throw new Error(`${name} must be a JSON array`);
    if (expected === "object" && (!value || Array.isArray(value) || typeof value !== "object")) throw new Error(`${name} must be a JSON object`);
    return value;
  }

  function optionalText(body, form, name, options = {}) {
    const raw = formValue(form, name);
    const value = options.preserveWhitespace ? raw : raw.trim();
    if (raw.trim() || options.includeEmpty) body[name] = value;
  }

  function createInstancePayload(form, batch = false) {
    const payload = {
      [batch ? "namePrefix" : "name"]: formValue(form, batch ? "namePrefix" : "name").trim(),
      tenantId: formValue(form, "tenantId"),
      vpcId: formValue(form, "vpcId")
    };
    if (batch) {
      payload.count = Number(formValue(form, "count"));
      if (!Number.isInteger(payload.count) || payload.count < 2 || payload.count > 18) throw new Error("Batch Count must be an integer from 2 through 18");
      payload.instanceTypeId = formValue(form, "instanceTypeId");
      payload.topologyOptimized = checked(form, "topologyOptimized");
    } else {
      const instanceTypeId = formValue(form, "instanceTypeId");
      const machineId = formValue(form, "machineId");
      const targetMachine = machineId
        ? visibleItems("machines").find((machine) => machine.id === machineId && machine.siteId === formValue(form, "siteId"))
        : null;
      if (instanceTypeId && machineId) throw new Error("Choose either an Instance type or a Machine, not both");
      if (!instanceTypeId && !machineId) throw new Error("Choose an Instance type or an authorized targeted Machine");
      if (machineId && !canTargetMachineAtSite(formValue(form, "siteId"))) throw new Error("Targeted machine creation is disabled for this Tenant Account and site");
      if (machineId && (!targetMachine || !isMachineTargetCandidate(targetMachine))) throw new Error("The targeted Machine is not authorized and available for this site");
      if (targetMachine && machineRequiresUnhealthyOverride(targetMachine) && !checked(form, "allowUnhealthyMachine")) {
        throw new Error("Allow unhealthy targeted machine is required for the selected Machine");
      }
      if (checked(form, "allowUnhealthyMachine") && !machineId) throw new Error("Allow unhealthy targeted machine requires explicit Machine placement");
      if (instanceTypeId) payload.instanceTypeId = instanceTypeId;
      if (machineId) payload.machineId = machineId;
      if (checked(form, "allowUnhealthyMachine")) payload.allowUnhealthyMachine = true;
    }
    optionalText(payload, form, "description");
    optionalText(payload, form, "operatingSystemId");
    optionalText(payload, form, "ipxeScript", { preserveWhitespace: true });
    optionalText(payload, form, "userData", { preserveWhitespace: true });
    optionalText(payload, form, "networkSecurityGroupId");
    optionalText(payload, form, "powerProfile");
    if (!payload.operatingSystemId && !payload.ipxeScript) throw new Error("Select an Operating system or provide an iPXE script");
    payload.sshKeyGroupIds = formValues(form, "selectedSSHKeyGroups");
    payload.alwaysBootWithCustomIpxe = checked(form, "alwaysBootWithCustomIpxe");
    payload.phoneHomeEnabled = checked(form, "phoneHomeEnabled");
    payload.autoNetwork = checked(form, "autoNetwork");
    const explicitInterfaces = parseJSONField(form, "interfaces", "array", null);
    const subnetId = formValue(form, "subnetId");
    payload.interfaces = normalizeInterfaceRequests(explicitInterfaces || (subnetId ? [{ subnetId, isPhysical: true }] : []), { batch });
    ["secondaryVpcIds", "infinibandInterfaces", "nvLinkInterfaces", "dpuExtensionServiceDeployments", "sshKeyGroupIds"].forEach((name) => {
      const control = form.elements?.namedItem(name);
      if (control && !control.disabled && (name !== "nvLinkInterfaces" || formValue(form, name).trim())) {
        const values = parseJSONField(form, name, "array", []);
        if (name !== "secondaryVpcIds" || values.length) payload[name] = values;
      }
    });
    payload.infinibandInterfaces = (payload.infinibandInterfaces || []).map(projectInfiniBandRequest);
    if (Object.prototype.hasOwnProperty.call(payload, "nvLinkInterfaces")) {
      payload.nvLinkInterfaces = payload.nvLinkInterfaces.map(projectNVLinkRequest);
    }
    payload.dpuExtensionServiceDeployments = (payload.dpuExtensionServiceDeployments || []).map(projectDpuServiceRequest);
    validateNetworkConfiguration(payload, { requireInterfaces: true });
    const operatingSystem = byId("operatingSystems", payload.operatingSystemId);
    if (payload.userData && operatingSystem?.allowOverride !== true) throw new Error("User data requires a selected operating system with allowOverride enabled");
    if (payload.alwaysBootWithCustomIpxe && (!operatingSystem || !/ipxe/i.test(operatingSystem.type))) throw new Error("Always boot with custom iPXE requires a selected iPXE operating system");
    payload.labels = parseJSONField(form, "labels", "object", {});
    return payload;
  }

  function mutationResourceForWorkflow(workflow) {
    if (workflow.includes("expected-machine")) return "expectedMachine";
    if (workflow.includes("ip-block")) return "ipBlock";
    if (workflow.includes("operating-system")) return "operatingSystem";
    if (workflow.includes("tenant-account")) return "tenantAccount";
    if (workflow.includes("allocation")) return "allocation";
    if (workflow.includes("machine")) return "machineAssociation";
    if (workflow.includes("instance-type")) return "instanceType";
    if (workflow.includes("instance")) return "instance";
    if (workflow.includes("vpc-prefix")) return "vpcPrefix";
    if (workflow.includes("infiniband-partition")) return "infinibandPartition";
    if (workflow.includes("nvlink-logical-partition")) return "nvLinkLogicalPartition";
    if (workflow.includes("address-space") || workflow.includes("subnet")) return "subnet";
    if (workflow.includes("vpc")) return "vpc";
    return "unknown";
  }

  function mutationActionForWorkflow(workflow) {
    if (workflow.startsWith("create") || workflow.startsWith("associate") || workflow.startsWith("batch")) return "create";
    if (workflow.startsWith("delete") || workflow === "release-instance") return "delete";
    if (workflow.startsWith("accept")) return "accept";
    return "update";
  }

  function mutationErrorMessage(error, submittedRequestBody = null) {
    if (Number(error?.status) === 403) return "The current API identity is not authorized for this action or resource scope";
    const body = error?.body;
    const sensitiveKey = /(?:password|username|token|secret|credential|authorization|api[_-]?key|ipxe[_-]?script|user[_-]?data|image[_-]?url|artifact[_-]?url)/i;
    const submittedSecrets = [];
    const collectSubmittedSecrets = (value, key = "", depth = 0) => {
      if (depth > 6 || value === undefined || value === null) return;
      if (typeof value !== "object") {
        if (sensitiveKey.test(key) && String(value).length > 0) submittedSecrets.push(String(value));
        return;
      }
      const entries = Array.isArray(value) ? value.map((entry) => [key, entry]) : Object.entries(value);
      entries.forEach(([name, entry]) => collectSubmittedSecrets(entry, name, depth + 1));
    };
    collectSubmittedSecrets(submittedRequestBody);
    const redact = (value) => submittedSecrets.reduce((text, secret) => text.split(secret).join("[redacted]"), String(value))
      .replace(/Bearer\s+[A-Za-z0-9._~+/=-]+/gi, "Bearer [redacted]");
    if (typeof body === "string") return redact(body).slice(0, 2000);
    const fieldDetails = [];
    const collectFieldDetails = (value, path = "", depth = 0) => {
      if (fieldDetails.length >= 12 || depth > 4 || value === undefined || value === null) return;
      if (typeof value !== "object") {
        const rendered = String(value).trim();
        if (rendered) fieldDetails.push(`${path || "validation"}: ${rendered}`);
        return;
      }
      const entries = Array.isArray(value) ? value.map((entry, index) => [String(index + 1), entry]) : Object.entries(value);
      entries.slice(0, 12 - fieldDetails.length).forEach(([name, entry]) => {
        const childPath = path ? `${path}.${name}` : name;
        if (sensitiveKey.test(name)) {
          fieldDetails.push(`${childPath}: [redacted]`);
          return;
        }
        collectFieldDetails(entry, childPath, depth + 1);
      });
    };
    collectFieldDetails(body?.data);
    const errors = Array.isArray(body?.errors) ? body.errors.map((entry) => (
      typeof entry === "string" ? entry : entry?.message || entry?.detail || entry?.error
    )).filter(Boolean).join("; ") : "";
    const detail = body?.message || body?.detail || body?.error || errors || error?.message || "NICo rejected the request";
    const fieldSummary = fieldDetails.join("; ");
    return redact(`${String(detail)}${fieldSummary ? ` — ${fieldSummary}` : ""}`).slice(0, 2000);
  }

  function validateMutationResponse(workflow, id, secondaryId, response, form, submittedRequestBody) {
    const requireObject = (label) => {
      if (!response || typeof response !== "object" || Array.isArray(response) || !response.id) {
        throw new Error(`NICo returned an invalid ${label} mutation response`);
      }
      return response;
    };
    if (["delete-tenant-account", "delete-allocation", "delete-instance-type", "delete-machine-association", "delete-instance", "release-instance", "delete-vpc", "delete-subnet", "delete-vpc-prefix", "delete-infiniband-partition", "delete-nvlink-logical-partition"].includes(workflow)) return;
    if (workflow === "associate-machines") {
      if (!Array.isArray(response)) throw new Error("NICo returned an invalid Machine association response");
      const requested = formValues(form, "machineIds").sort();
      const returned = response.map((association) => association?.machineId).filter(Boolean).sort();
      if (response.some((association) => !association?.machineId
        || (association.instanceTypeId && association.instanceTypeId !== id)) || !sameValue(returned, requested)) {
        throw new Error("NICo returned Machine associations for a different Instance Type or Machine set");
      }
      return;
    }
    if (workflow === "batch-create-instances") {
      const expectedCount = Number(submittedRequestBody?.count);
      const ids = new Set();
      if (!Array.isArray(response) || response.length !== expectedCount || response.some((instance) => {
        if (!instance?.id || ids.has(instance.id)) return true;
        ids.add(instance.id);
        return instance.tenantId !== submittedRequestBody.tenantId
          || instance.vpcId !== submittedRequestBody.vpcId
          || instance.instanceTypeId !== submittedRequestBody.instanceTypeId
          || !String(instance.name || "").startsWith(submittedRequestBody.namePrefix);
      })) throw new Error("NICo returned an invalid or cross-tenant Batch Instance response");
      return;
    }
    const object = requireObject(workflow.replaceAll("-", " "));
    if (workflow === "edit-allocation-constraint") {
      if (object.id !== secondaryId || (object.allocationId && object.allocationId !== id)) {
        throw new Error("NICo returned an Allocation Constraint response for a different resource");
      }
      return;
    }
    const createWorkflow = workflow.startsWith("create-");
    if (!createWorkflow && object.id !== id) throw new Error("NICo returned a mutation response for a different resource");
    if (workflow === "create-tenant-account" && object.tenantOrg !== formValue(form, "tenantOrg").trim()) {
      throw new Error("NICo returned a Tenant Account response for a different organization");
    }
    if (workflow === "create-expected-machine" && object.siteId !== formValue(form, "siteId")) {
      throw new Error("NICo returned an Expected Machine response outside the requested Site");
    }
    if (workflow === "create-ip-block" && object.siteId !== formValue(form, "siteId")) {
      throw new Error("NICo returned an IP Block response outside the requested Site");
    }
    if (workflow === "create-operating-system" && object.name !== formValue(form, "name").trim()) {
      throw new Error("NICo returned an Operating System response for a different definition");
    }
    if (["create-allocation", "create-compute-allocation", "create-network-allocation"].includes(workflow)
      && (object.tenantId !== formValue(form, "tenantId") || object.siteId !== formValue(form, "siteId"))) {
      throw new Error("NICo returned an Allocation response outside the requested Tenant or Site");
    }
    if (workflow === "create-instance-type" && object.siteId !== formValue(form, "siteId")) {
      throw new Error("NICo returned an Instance Type response for a different Site");
    }
    if (workflow === "create-instance" && (object.tenantId !== submittedRequestBody?.tenantId || object.vpcId !== submittedRequestBody?.vpcId)) {
      throw new Error("NICo returned an Instance response outside the requested Tenant or VPC");
    }
    if (workflow === "create-vpc" && object.siteId !== submittedRequestBody?.siteId) {
      throw new Error("NICo returned a VPC response outside the requested Site");
    }
    if (workflow === "create-address-space" && object.vpcId !== submittedRequestBody?.vpcId) {
      throw new Error("NICo returned an address-space response for a different VPC");
    }
    if (["create-infiniband-partition", "create-nvlink-logical-partition"].includes(workflow)
      && object.siteId !== submittedRequestBody?.siteId) {
      throw new Error("NICo returned a fabric partition response outside the requested Site");
    }
  }

  async function submitWorkflow(workflow, id, secondaryId, form) {
    if (mutationBusy) return;
    const alert = form.querySelector?.('[role="alert"]');
    const submit = form.querySelector?.('[type="submit"]');
    if (alert) alert.hidden = true;
    const expectedMachineCredentials = workflow === "create-expected-machine"
      ? Object.fromEntries(["defaultBmcUsername", "defaultBmcPassword"].map((name) => {
          const value = formValue(form, name).trim();
          const field = form.elements?.namedItem(name);
          if (field) field.value = "";
          return [name, value];
        }))
      : null;
    if (workflow === "associate-machines") {
      id = formValue(form, "associationInstanceTypeId");
      if (!id || form.dataset.associationReady !== id) {
        if (alert) {
          alert.textContent = "Choose an instance type and wait for its eligible machines to load.";
          alert.hidden = false;
        }
        return;
      }
    }
    const currentDefinition = workflowDefinition(workflow, id, secondaryId);
    if (!currentDefinition || !canMutate(currentDefinition.resource, currentDefinition.action, currentDefinition.item)) {
      if (alert) {
        alert.textContent = "The current API role, tenant scope, site capability, or resource state no longer permits this workflow";
        alert.hidden = false;
      }
      return;
    }
    if (currentDefinition.blockedReason) {
      if (alert) {
        alert.textContent = currentDefinition.blockedReason;
        alert.hidden = false;
      }
      return;
    }
    mutationBusy = true;
    if (workflow === "associate-machines") form.elements.namedItem("associationInstanceTypeId").disabled = true;
    const perspective = document.querySelector(".operator-perspective");
    if (perspective) perspective.disabled = true;
    if (submit) submit.disabled = true;
    // The accepted response closes this dialog before refresh and convergence
    // tracking finish installing. Disable the action controls already rendered
    // behind it so a fast follow-up click waits for the canonical post-mutation
    // render instead of being discarded while the resource is provider-busy.
    document.querySelectorAll?.("[data-workflow-action]").forEach((button) => {
      button.disabled = true;
      button.setAttribute("aria-disabled", "true");
    });
    let response;
    let submittedRequestBody;
    try {
      if (workflow === "create-expected-machine") {
        const expectedSiteId = formValue(form, "siteId");
        if (!canCreateExpectedMachineAtSite(expectedSiteId)) {
          throw new Error("Targeted Expected Machine creation is not enabled for the selected Site");
        }
        const body = {
          siteId: expectedSiteId,
          bmcMacAddress: formValue(form, "bmcMacAddress").trim(),
          chassisSerialNumber: formValue(form, "chassisSerialNumber").trim(),
          isDpfEnabled: checked(form, "isDpfEnabled"),
          fallbackDPUSerialNumbers: parseJSONField(form, "fallbackDPUSerialNumbers", "array", []),
          labels: parseJSONField(form, "labels", "object", {})
        };
        ["name", "bmcIpAddress", "rackId", "skuId", "manufacturer", "model"]
          .forEach((name) => optionalText(body, form, name));
        Object.entries(expectedMachineCredentials || {}).forEach(([name, value]) => {
          if (value) body[name] = value;
        });
        if (checked(form, "disableLockdown")) body.hostLifecycleProfile = { disableLockdown: true };
        submittedRequestBody = body;
        response = await mutationClient.createExpectedMachine(body);
      } else if (workflow === "create-ip-block") {
        const protocolVersion = formValue(form, "protocolVersion");
        const prefix = formValue(form, "prefix").trim();
        const prefixLength = Number(formValue(form, "prefixLength"));
        const ipv4Parts = prefix.split(".");
        const isIPv4 = ipv4Parts.length === 4 && ipv4Parts.every((part) => /^\d{1,3}$/.test(part) && Number(part) >= 0 && Number(part) <= 255);
        if (protocolVersion === "IPv4" && !isIPv4) throw new Error("IPv4 blocks require a valid IPv4 network prefix");
        if (protocolVersion === "IPv6" && !prefix.includes(":")) throw new Error("IPv6 blocks require a valid IPv6 network prefix");
        const maximum = protocolVersion === "IPv4" ? 32 : 128;
        if (!Number.isInteger(prefixLength) || prefixLength < 1 || prefixLength > maximum) {
          throw new Error(`${protocolVersion} prefix length must be an integer from 1 through ${maximum}`);
        }
        const body = {
          name: formValue(form, "name").trim(),
          siteId: formValue(form, "siteId"),
          routingType: formValue(form, "routingType"),
          prefix,
          prefixLength,
          protocolVersion
        };
        optionalText(body, form, "description");
        submittedRequestBody = body;
        response = await mutationClient.createIPBlock(body);
      } else if (workflow === "create-operating-system") {
        const body = {
          name: formValue(form, "name").trim(),
          ipxeScript: formValue(form, "ipxeScript"),
          phoneHomeEnabled: checked(form, "phoneHomeEnabled"),
          allowOverride: checked(form, "allowOverride")
        };
        optionalText(body, form, "description");
        optionalText(body, form, "userData", { preserveWhitespace: true });
        submittedRequestBody = body;
        response = await mutationClient.createOperatingSystem(body);
      } else if (workflow === "create-tenant-account") response = await mutationClient.createTenantAccount({ tenantOrg: formValue(form, "tenantOrg").trim() });
      else if (workflow === "edit-tenant-account") {
        if (byId("tenantAccounts", id)?.siteCapabilitiesAvailable === false) throw new Error("Complete Tenant Account site-capability detail is required before replacement");
        const siteCapabilities = [{ siteIds: [], targetedInstanceCreation: checked(form, "defaultTargeted") }];
        const representedSiteIds = new Set();
        form.querySelectorAll?.("[name^='siteCapability.']").forEach((select) => {
          const siteId = select.name.slice("siteCapability.".length);
          representedSiteIds.add(siteId);
          if (select.value !== "inherit") siteCapabilities.push({ siteIds: [siteId], targetedInstanceCreation: select.value === "true" });
        });
        // Capability PATCH uses replace semantics. Preserve overrides that are
        // not represented by the current (possibly partial) Site collection.
        (byId("tenantAccounts", id)?.siteCapabilityEntries || []).forEach((entry) => {
          const unseenSiteIds = (entry.siteIds || []).filter((siteId) => !representedSiteIds.has(siteId));
          if (unseenSiteIds.length && typeof entry.targetedInstanceCreation === "boolean") {
            siteCapabilities.push({ siteIds: unseenSiteIds, targetedInstanceCreation: entry.targetedInstanceCreation });
          }
        });
        response = await mutationClient.updateTenantAccount(id, { siteCapabilities });
      } else if (workflow === "accept-tenant-account") {
        const tenantContactId = formValue(form, "tenantContactId").trim();
        response = await mutationClient.updateTenantAccount(id, tenantContactId ? { tenantContactId } : {});
      } else if (workflow === "delete-tenant-account") response = await mutationClient.deleteTenantAccount(id);
      else if (["create-allocation", "create-compute-allocation", "create-network-allocation"].includes(workflow)) {
        const body = { name: formValue(form, "name").trim(), tenantId: formValue(form, "tenantId"), siteId: formValue(form, "siteId") };
        optionalText(body, form, "description");
        const allocationConstraints = allocationConstraintRequests(form);
        const requiredType = workflow === "create-compute-allocation" ? "InstanceType"
          : workflow === "create-network-allocation" ? "IPBlock" : "";
        if (requiredType && (allocationConstraints.length !== 1
          || allocationConstraints[0].resourceType !== requiredType
          || allocationConstraints[0].constraintValue < 1)) {
          throw new Error(`This guided action requires exactly one positive ${requiredType === "IPBlock" ? "root IP Block" : "Instance Type"} reservation`);
        }
        if (allocationConstraints.length) body.allocationConstraints = allocationConstraints;
        submittedRequestBody = body;
        response = await mutationClient.createAllocation(body);
      } else if (workflow === "edit-allocation") {
        response = await mutationClient.updateAllocation(id, { name: formValue(form, "name").trim(), description: formValue(form, "description").trim() || null });
      } else if (workflow === "edit-allocation-constraint") {
        response = await mutationClient.updateAllocationConstraint(id, secondaryId, { constraintValue: Number(formValue(form, "constraintValue")) });
      } else if (workflow === "delete-allocation") response = await mutationClient.deleteAllocation(id);
      else if (workflow === "create-instance-type") {
        const body = { name: formValue(form, "name").trim(), siteId: formValue(form, "siteId"), labels: parseJSONField(form, "labels", "object", {}), machineCapabilities: machineCapabilityRequests(form) };
        optionalText(body, form, "description");
        optionalText(body, form, "controllerMachineType");
        response = await mutationClient.createInstanceType(body);
      } else if (workflow === "edit-instance-type") {
        response = await mutationClient.updateInstanceType(id, { name: formValue(form, "name").trim(), description: formValue(form, "description").trim() || null, labels: parseJSONField(form, "labels", "object", {}), machineCapabilities: machineCapabilityRequests(form, { update: true }) });
      } else if (workflow === "associate-machines") {
        const machineIds = formValues(form, "machineIds");
        const knownMachineIds = new Set(machineAssociationOptions(byId("instanceTypes", id)).map((option) => option.value));
        if (!machineIds.length || machineIds.some((machineId) => !knownMachineIds.has(machineId))) throw new Error("Select at least one known eligible Machine");
        response = await mutationClient.createInstanceTypeMachineAssociations(id, { machineIds });
      } else if (workflow === "delete-machine-association") response = await mutationClient.deleteInstanceTypeMachineAssociation(id, secondaryId);
      else if (workflow === "delete-instance-type") response = await mutationClient.deleteInstanceType(id);
      else if (workflow === "create-vpc") {
        const siteId = formValue(form, "siteId");
        const site = byId("sites", siteId);
        const networkVirtualizationType = formValue(form, "networkVirtualizationType");
        const effectiveType = networkVirtualizationType || (site?.capabilities?.nativeNetworking === true ? "FNN" : "ETHERNET_VIRTUALIZER");
        if (!site || !tenantAllocationSiteOptions().some((option) => option.value === siteId)) throw new Error("Select a Registered site with a known tenant allocation");
        if (site.isOnline === false) throw new Error("The selected site is offline; NICo cannot reconcile a new VPC");
        if (effectiveType === "FNN" && site.capabilities?.nativeNetworking !== true) throw new Error("FNN requires a site that advertises native networking");
        const body = { name: formValue(form, "name").trim(), siteId, labels: parseJSONField(form, "labels", "object", {}) };
        optionalText(body, form, "description");
        if (networkVirtualizationType) body.networkVirtualizationType = networkVirtualizationType;
        const routingProfile = formValue(form, "routingProfile");
        if (routingProfile) {
          if (effectiveType !== "FNN") throw new Error("Routing profile is available only for FNN VPCs");
          if (!canTargetMachineAtSite(siteId)) throw new Error("Explicit routing profiles require targeted instance creation at this site");
          if (!vpcRoutingProfiles.includes(routingProfile)) throw new Error("Select a routing profile supported by the NICo REST contract");
          body.routingProfile = routingProfile;
        }
        const routingProfileOverrides = formValue(form, "routingProfileOverrides").trim();
        if (routingProfileOverrides) {
          if (effectiveType !== "FNN") throw new Error("Routing profile overrides are available only for FNN VPCs");
          if (!canTargetMachineAtSite(siteId)) throw new Error("Routing profile overrides require targeted instance creation at this site");
          body.routingProfileOverrides = parseJSONField(form, "routingProfileOverrides", "object", {});
        }
        const rawVni = formValue(form, "vni").trim();
        if (rawVni) {
          const vni = Number(rawVni);
          if (!Number.isInteger(vni) || vni < 0 || vni > 65535) throw new Error("Requested VNI must be an integer from 0 through 65535");
          body.vni = vni;
        }
        const networkSecurityGroupId = formValue(form, "networkSecurityGroupId").trim();
        if (networkSecurityGroupId) {
          if (site.capabilities?.networkSecurityGroup !== true) throw new Error("The selected site does not advertise network security group support");
          if (!networkSecurityGroupOptions(siteId).some((option) => option.value === networkSecurityGroupId)) {
            throw new Error("Select a known Ready network security group for this tenant and site");
          }
          body.networkSecurityGroupId = networkSecurityGroupId;
        }
        const nvLinkLogicalPartitionId = formValue(form, "nvLinkLogicalPartitionId");
        if (nvLinkLogicalPartitionId) {
          const partition = byId("nvLinkLogicalPartitions", nvLinkLogicalPartitionId);
          if (site.capabilities?.nvLinkPartition !== true || partition?.siteId !== siteId || !hasStatus(partition?.status, ["ready"])) {
            throw new Error("Select a known Ready NVLink logical partition at this site");
          }
          body.nvLinkLogicalPartitionId = nvLinkLogicalPartitionId;
        }
        submittedRequestBody = body;
        response = await mutationClient.createVPC(body);
      } else if (workflow === "edit-vpc") {
        const currentVpc = byId("vpcs", id);
        const site = byId("sites", currentVpc?.siteId);
        const body = {
          name: formValue(form, "name").trim(),
          description: formValue(form, "description").trim(),
          labels: parseJSONField(form, "labels", "object", {})
        };
        const networkSecurityGroupControl = form.elements?.namedItem("networkSecurityGroupId");
        if (checked(form, "clearNetworkSecurityGroup") && currentVpc?.networkSecurityGroupId) body.networkSecurityGroupId = "";
        else if (networkSecurityGroupControl && !networkSecurityGroupControl.disabled
          && formValue(form, "networkSecurityGroupId").trim() !== (currentVpc?.networkSecurityGroupId || "")) {
          const networkSecurityGroupId = formValue(form, "networkSecurityGroupId").trim();
          if (networkSecurityGroupId) {
            if (site?.capabilities?.networkSecurityGroup !== true
              || !networkSecurityGroupOptions(currentVpc?.siteId, currentVpc?.networkSecurityGroupId)
                .some((option) => option.value === networkSecurityGroupId)) {
              throw new Error("Select a known Ready network security group for this tenant and site");
            }
            body.networkSecurityGroupId = networkSecurityGroupId;
          }
        }
        const nvLinkControl = form.elements?.namedItem("nvLinkLogicalPartitionId");
        const clearNVLinkLogicalPartition = checked(form, "clearNVLinkLogicalPartition");
        const requestedNVLinkChange = clearNVLinkLogicalPartition || (nvLinkControl && !nvLinkControl.disabled
          && formValue(form, "nvLinkLogicalPartitionId") !== (currentVpc?.nvLinkLogicalPartitionId || ""));
        if (requestedNVLinkChange) {
          if (site?.capabilities?.nvLinkPartition !== true) {
            throw new Error("This site does not advertise NVLink partition support, so NICo will reject changing or clearing the VPC default");
          }
          const blocker = vpcDefaultNVLinkChangeBlocker(currentVpc);
          if (blocker) throw new Error(blocker);
        }
        if (clearNVLinkLogicalPartition && currentVpc?.nvLinkLogicalPartitionId) body.nvLinkLogicalPartitionId = "";
        else if (nvLinkControl && !nvLinkControl.disabled) {
          const partitionId = formValue(form, "nvLinkLogicalPartitionId");
          if (partitionId) {
            const partition = byId("nvLinkLogicalPartitions", partitionId);
            if (site?.capabilities?.nvLinkPartition !== true || partition?.siteId !== currentVpc?.siteId || !hasStatus(partition?.status, ["ready"])) {
              throw new Error("Select a known Ready NVLink logical partition at this VPC's site");
            }
          }
          if (partitionId !== (currentVpc?.nvLinkLogicalPartitionId || "")) body.nvLinkLogicalPartitionId = partitionId;
        }
        if (formValue(form, "routingProfileOverrides").trim()) {
          const overrides = parseJSONField(form, "routingProfileOverrides", "object", {});
          if (!sameValue(overrides, currentVpc?.routingProfileOverrides || {})) {
            if (currentVpc?.networkVirtualizationType !== "FNN") throw new Error("Routing profile overrides are available only for FNN VPCs");
            if (!canTargetMachineAtSite(currentVpc.siteId)) throw new Error("Routing profile overrides require targeted instance creation at this site");
            body.routingProfileOverrides = overrides;
          }
        }
        submittedRequestBody = body;
        response = await mutationClient.updateVPC(id, body);
      } else if (workflow === "convert-vpc-to-fnn") {
        submittedRequestBody = { networkVirtualizationType: "FNN" };
        response = await mutationClient.updateVPCVirtualization(id, submittedRequestBody);
      } else if (workflow === "delete-vpc") response = await mutationClient.deleteVPC(id);
      else if (workflow === "create-address-space") {
        const vpcId = formValue(form, "vpcId");
        const targetVpc = byId("vpcs", vpcId);
        if (!targetVpc || !hasStatus(targetVpc.status, ["ready"]) || !belongsToCurrentTenant("vpcs", targetVpc)) {
          throw new Error("Select a known Ready VPC in the active tenant context");
        }
        const registrationBlocker = registeredSiteBlocker(targetVpc.siteId);
        if (registrationBlocker) throw new Error(registrationBlocker);
        const targetVirtualizationType = targetVpc.networkVirtualizationType || "ETHERNET_VIRTUALIZER";
        if (!["ETHERNET_VIRTUALIZER", "FNN"].includes(targetVirtualizationType)) {
          throw new Error("Address spaces require an Ethernet virtualizer or FNN VPC");
        }
        const prefixLength = Number(formValue(form, "prefixLength"));
        if (!Number.isInteger(prefixLength)) throw new Error("Prefix length must be an integer");
        const body = { name: formValue(form, "name").trim(), vpcId, prefixLength };
        const eligibleBlock = (blockId, protocolVersion = "") => tenantIPBlockOptions(targetVpc.siteId, protocolVersion).some((option) => option.value === blockId);
        const validatePrefixAgainstBlock = (blockId, maximum) => {
          const block = byId("ipBlocks", blockId);
          if (Number.isFinite(block?.prefixLength) && prefixLength < block.prefixLength) throw new Error(`Prefix length must be at least the selected block's /${block.prefixLength}`);
          if (prefixLength > maximum) throw new Error(`Prefix length must be between 8 and ${maximum}`);
        };
        if (targetVirtualizationType === "FNN") {
          const ipBlockId = formValue(form, "ipBlockId");
          if (!ipBlockId || !eligibleBlock(ipBlockId)) throw new Error("Select a known Ready tenant IP block at this VPC's site");
          if (prefixLength < 8 || prefixLength > 31) throw new Error("FNN prefix length must be an integer from 8 through 31");
          validatePrefixAgainstBlock(ipBlockId, 31);
          body.ipBlockId = ipBlockId;
          submittedRequestBody = body;
          response = await mutationClient.createVPCPrefix(body);
        } else {
          const ipv4BlockId = formValue(form, "ipv4BlockId");
          if (!ipv4BlockId || !eligibleBlock(ipv4BlockId, "IPv4")) throw new Error("Select a known Ready tenant IPv4 block at this VPC's site");
          if (prefixLength < 8 || prefixLength > 30) throw new Error("Subnet prefix length must be an integer from 8 through 30");
          validatePrefixAgainstBlock(ipv4BlockId, 30);
          body.ipv4BlockId = ipv4BlockId;
          optionalText(body, form, "description");
          submittedRequestBody = body;
          response = await mutationClient.createSubnet(body);
        }
      } else if (workflow === "edit-subnet") {
        submittedRequestBody = { name: formValue(form, "name").trim(), description: formValue(form, "description").trim() };
        response = await mutationClient.updateSubnet(id, submittedRequestBody);
      } else if (workflow === "delete-subnet") response = await mutationClient.deleteSubnet(id);
      else if (workflow === "edit-vpc-prefix") {
        submittedRequestBody = { name: formValue(form, "name").trim() };
        response = await mutationClient.updateVPCPrefix(id, submittedRequestBody);
      } else if (workflow === "delete-vpc-prefix") response = await mutationClient.deleteVPCPrefix(id);
      else if (workflow === "create-infiniband-partition") {
        const body = { name: formValue(form, "name").trim(), siteId: formValue(form, "siteId"), labels: parseJSONField(form, "labels", "object", {}) };
        optionalText(body, form, "description");
        if (!tenantAllocationSiteOptions().some((option) => option.value === body.siteId) || byId("sites", body.siteId)?.isOnline === false) {
          throw new Error("Select an online Registered site with a known tenant allocation");
        }
        submittedRequestBody = body;
        response = await mutationClient.createInfiniBandPartition(body);
      } else if (workflow === "edit-infiniband-partition") {
        submittedRequestBody = { name: formValue(form, "name").trim(), description: formValue(form, "description").trim(), labels: parseJSONField(form, "labels", "object", {}) };
        response = await mutationClient.updateInfiniBandPartition(id, submittedRequestBody);
      } else if (workflow === "delete-infiniband-partition") response = await mutationClient.deleteInfiniBandPartition(id);
      else if (workflow === "create-nvlink-logical-partition") {
        const body = { name: formValue(form, "name").trim(), siteId: formValue(form, "siteId") };
        optionalText(body, form, "description");
        const site = byId("sites", body.siteId);
        if (!site || site.isOnline === false || site.capabilities?.nvLinkPartition !== true || !tenantAssociatedSiteOptions().some((option) => option.value === body.siteId)) {
          throw new Error("Select a known tenant-associated, online Registered site that advertises NVLink partition support");
        }
        submittedRequestBody = body;
        response = await mutationClient.createNVLinkLogicalPartition(body);
      } else if (workflow === "edit-nvlink-logical-partition") {
        submittedRequestBody = { name: formValue(form, "name").trim(), description: formValue(form, "description").trim() };
        response = await mutationClient.updateNVLinkLogicalPartition(id, submittedRequestBody);
      } else if (workflow === "delete-nvlink-logical-partition") response = await mutationClient.deleteNVLinkLogicalPartition(id);
      else if (workflow === "create-instance") {
        submittedRequestBody = createInstancePayload(form, false);
        response = await mutationClient.createInstance(submittedRequestBody);
      } else if (workflow === "batch-create-instances") {
        submittedRequestBody = createInstancePayload(form, true);
        response = await mutationClient.batchCreateInstances(submittedRequestBody);
      }
      else if (workflow === "edit-instance") {
        const currentInstance = byId("instances", id);
        const body = {
          name: formValue(form, "name").trim(),
          description: formValue(form, "description").trim() || null,
          labels: parseJSONField(form, "labels", "object", {}),
          sshKeyGroupIds: parseJSONField(form, "sshKeyGroupIds", "array", []),
          secondaryVpcIds: parseJSONField(form, "secondaryVpcIds", "array", []),
          interfaces: normalizeInterfaceRequests(parseJSONField(form, "interfaces", "array", [])),
          infinibandInterfaces: parseJSONField(form, "infinibandInterfaces", "array", []).map(projectInfiniBandRequest),
          dpuExtensionServiceDeployments: parseJSONField(form, "dpuExtensionServiceDeployments", "array", []).map(projectDpuServiceRequest)
        };
        const currentInfiniBandRequests = desiredFabricInterfaces(currentInstance?.infinibandInterfaces || []).map(projectInfiniBandRequest);
        if (!body.secondaryVpcIds.length && !currentInstance?.secondaryVpcIds?.length) delete body.secondaryVpcIds;
        if (currentInfiniBandRequests.length && !body.infinibandInterfaces.length) {
          throw new Error("Current NICo does not remove existing InfiniBand interfaces from an empty replacement array");
        }
        if (requestKeysAreExistingSubset(body.infinibandInterfaces, currentInfiniBandRequests, infiniBandRequestKey)) {
          throw new Error("Current NICo ignores an InfiniBand replacement that only omits existing rows; include a new assignment or preserve every current row");
        }
        if (requestKeyMultisetsMatch(body.infinibandInterfaces, currentInfiniBandRequests, infiniBandRequestKey)
          && body.infinibandInterfaces.some((networkInterface) => {
            const current = currentInfiniBandRequests.find((candidate) => infiniBandRequestKey(candidate) === infiniBandRequestKey(networkInterface));
            return (networkInterface.vendor || "") !== (current?.vendor || "");
          })) {
          throw new Error("Current NICo ignores an InfiniBand vendor-only replacement unless an interface identity also changes");
        }
        const nvLinkControl = form.elements?.namedItem("nvLinkInterfaces");
        if (nvLinkControl && !nvLinkControl.disabled) {
          body.nvLinkInterfaces = parseJSONField(form, "nvLinkInterfaces", "array", []).map(projectNVLinkRequest);
          const currentNVLinkRequests = desiredFabricInterfaces(currentInstance?.nvLinkInterfaces || []).map(projectNVLinkRequest);
          if (currentNVLinkRequests.length && !body.nvLinkInterfaces.length) {
            throw new Error("Current NICo does not remove existing NVLink interfaces from an empty replacement array");
          }
          if (requestKeysAreExistingSubset(body.nvLinkInterfaces, currentNVLinkRequests, nvLinkRequestKey)) {
            throw new Error("Current NICo ignores an NVLink replacement that only omits existing rows; include a new assignment or preserve every current row");
          }
        }
        const clearable = [
          ["operatingSystemId", "clearOperatingSystem", null],
          ["ipxeScript", "clearIpxeScript", null],
          ["userData", "clearUserData", null],
          ["networkSecurityGroupId", "clearNetworkSecurityGroup", null],
          ["powerProfile", "clearPowerProfile", ""]
        ];
        clearable.forEach(([name, clearName, clearValue]) => {
          if (checked(form, clearName)) body[name] = clearValue;
          else optionalText(body, form, name, { preserveWhitespace: ["ipxeScript", "userData"].includes(name) });
        });
        const autoNetwork = formValue(form, "autoNetwork");
        if (autoNetwork !== "preserve") body.autoNetwork = autoNetwork === "true";
        ["alwaysBootWithCustomIpxe", "phoneHomeEnabled"].forEach((name) => {
          const selection = formValue(form, name);
          if (selection !== "preserve") body[name] = selection === "true";
        });
        if (checked(form, "triggerReboot")) {
          body.triggerReboot = true;
          body.rebootWithCustomIpxe = checked(form, "rebootWithCustomIpxe");
          body.applyUpdatesOnReboot = checked(form, "applyUpdatesOnReboot");
        } else if (checked(form, "rebootWithCustomIpxe") || checked(form, "applyUpdatesOnReboot")) {
          throw new Error("Reboot options require Trigger reboot");
        }
        const effectiveAutoNetwork = body.autoNetwork ?? currentInstance?.autoNetwork === true;
        validateNetworkConfiguration({ ...body, autoNetwork: effectiveAutoNetwork, vpcId: currentInstance?.vpcId }, {
          instance: currentInstance,
          primaryVpcId: currentInstance?.vpcId,
          requireInterfaces: !effectiveAutoNetwork
        });
        const effectiveOperatingSystemId = Object.prototype.hasOwnProperty.call(body, "operatingSystemId") ? body.operatingSystemId : currentInstance?.operatingSystemId;
        const effectiveIpxeScript = Object.prototype.hasOwnProperty.call(body, "ipxeScript") ? body.ipxeScript : currentInstance?.ipxeScript;
        const effectiveUserData = Object.prototype.hasOwnProperty.call(body, "userData") ? body.userData : currentInstance?.userData;
        if (!effectiveOperatingSystemId && !effectiveIpxeScript) throw new Error("Keep an Operating system or iPXE script configured");
        const operatingSystem = byId("operatingSystems", effectiveOperatingSystemId);
        if (effectiveUserData && operatingSystem?.allowOverride !== true) throw new Error("User data requires a selected operating system with allowOverride enabled");
        const effectiveAlwaysIpxe = body.alwaysBootWithCustomIpxe ?? currentInstance?.alwaysBootWithCustomIpxe;
        if (effectiveAlwaysIpxe && (!operatingSystem || !/ipxe/i.test(operatingSystem.type))) throw new Error("Always boot with custom iPXE requires a selected iPXE operating system");
        submittedRequestBody = body;
        response = await mutationClient.updateInstance(id, body);
      } else if (workflow === "reboot-instance") {
        submittedRequestBody = { triggerReboot: true, rebootWithCustomIpxe: checked(form, "rebootWithCustomIpxe"), applyUpdatesOnReboot: checked(form, "applyUpdatesOnReboot") };
        response = await mutationClient.updateInstance(id, submittedRequestBody);
      } else if (workflow === "release-instance") {
        response = await mutationClient.deleteInstance(id);
      } else if (workflow === "delete-instance") {
        const body = {};
        const summary = formValue(form, "healthSummary").trim();
        if (summary) body.machineHealthIssue = { category: formValue(form, "healthCategory") || "Other", summary, details: formValue(form, "healthDetails").trim() };
        if (checked(form, "isRepairTenant")) {
          if (!canTargetMachineAtSite(byId("instances", id)?.siteId)) {
            throw new Error("Repair tenant requires targeted instance creation for this Tenant Account and site");
          }
          body.isRepairTenant = true;
        }
        response = await mutationClient.deleteInstance(id, Object.keys(body).length ? body : undefined);
      } else throw new Error(`Unsupported workflow ${workflow}`);

      validateMutationResponse(workflow, id, secondaryId, response, form, submittedRequestBody);
      if (isOnboardingForm(form) && response?.id) {
        const collection = workflow === "create-address-space"
          ? (byId("vpcs", formValue(form, "vpcId"))?.networkVirtualizationType === "FNN" ? "vpcPrefixes" : "subnets")
          : onboardingDefaults.resources[workflow]?.[0];
        if (collection) onboardingCreated.set(collection, response.id);
        if (workflow === "create-instance-type" && onboardingSourceMachines.has(form)) {
          onboardingMachineByType.set(response.id, onboardingSourceMachines.get(form));
        }
      }
      const convergence = buildWorkflowConvergence(workflow, id, secondaryId, response, form, submittedRequestBody);
      if (state.view === "onboarding" && convergence) convergence.openOnFirstSeen = false;
      closeWorkflowDialog();
      clearResourceDetailStates();
      showToast("Request accepted", `${workflow.replaceAll("-", " ")} was accepted by NICo; refreshing canonical API state.`);
      await refreshResources({ fresh: true }).catch(() => null);
      if (["associate-machines", "delete-machine-association"].includes(workflow)) await requestInstanceTypeAssociations(id, { force: true });
      if (convergence?.instance) convergence.targets.forEach((target) => startInstancePolling(target.id, target));
      else if (convergence?.expectedMachine) startExpectedMachineDiscoveryPolling(convergence);
      else if (convergence?.association) startAssociationPolling(convergence);
      else if (convergence) startProviderResourcePolling(convergence);
      closeWorkflowDialog();
      const instanceWorkflows = new Set(["create-instance", "batch-create-instances", "edit-instance", "reboot-instance", "delete-instance", "release-instance"]);
      const returnedInstances = instanceWorkflows.has(workflow)
        ? Array.isArray(response) ? response : response?.id ? [response] : []
        : [];
      const trackedIds = ["delete-instance", "release-instance", "edit-instance", "reboot-instance"].includes(workflow)
        ? [id] : returnedInstances.map((instance) => instance.id).filter(Boolean);
      if (trackedIds.length) {
        navigate("instances");
        if (byId("instances", trackedIds[0])) openDrawer("instance", trackedIds[0]);
        if (!convergence?.instance) trackedIds.forEach((trackedId) => startInstancePolling(trackedId, { deleting: ["delete-instance", "release-instance"].includes(workflow) }));
      } else if (state.view !== "onboarding" && workflow.includes("tenant-account") && response?.id && byId("tenantAccounts", response.id)) openDrawer("tenant", response.id);
      else if (state.view !== "onboarding" && workflow.includes("allocation") && response?.id && byId("allocations", response.id)) openDrawer("allocation", response.id);
      else if (state.view !== "onboarding" && workflow.includes("instance-type") && response?.id && byId("instanceTypes", response.id)) openDrawer("instanceType", response.id);
    } catch (error) {
      if (Number(error?.status) === 403) deniedMutations.add(mutationKey(mutationResourceForWorkflow(workflow), mutationActionForWorkflow(workflow)));
      if (alert) {
        alert.textContent = `${Number(error?.status) ? `HTTP ${error.status}: ` : ""}${mutationErrorMessage(error, submittedRequestBody)}`;
        alert.hidden = false;
      }
    } finally {
      mutationBusy = false;
      if (workflow === "associate-machines") form.elements.namedItem("associationInstanceTypeId").disabled = false;
      if (submit) submit.disabled = false;
      // Re-render capability controls even while a failed dialog remains open.
      // In particular, a 403 removes only the exact denied action immediately.
      renderCurrentView({ preserveDrawer: true });
    }
  }

  function updateBackgroundResources(resource, patch, warnings = []) {
    const keys = resource === "activity" ? ["activity", "activityLoading"]
      : resource === "kubernetesComponents" ? ["kubernetesComponents", "kubernetesStatus"] : [];
    if (!keys.length) return;
    keys.forEach((key) => {
      if (!Object.prototype.hasOwnProperty.call(patch, key)) return;
      // Rendering helpers share this status object, so update it in place.
      data[key] = key === "kubernetesStatus" ? Object.assign(kubernetesStatus, patch[key]) : patch[key];
    });
    data.loadWarnings = [...(data.loadWarnings || []).filter((warning) => warning.resource !== resource), ...warnings];
    // Don't replace onboarding, editors or hardware views when unrelated data arrives.
    if (state.view === "overview" || (resource === "activity" && state.view === "operations")
      || (resource === "kubernetesComponents" && state.view === "platform")) renderCurrentView({ preserveDrawer: true });
  }

  async function refreshResources(options = {}) {
    if (hardware?.isBusy() || (options.background && mutationBusy)) return null;
    if (refreshPromise) {
      if (!options.fresh) return refreshPromise;
      // A collection read started before a mutation cannot confirm its result.
      await refreshPromise.catch(() => null);
      return refreshResources({ ...options, fresh: false });
    }
    const loader = runtime.reloadNICoResources || (mutationClient?.loadDashboardResources ? async () => {
      const raw = await mutationClient.loadDashboardResources();
      return globalThis.NICO_ADAPTERS?.adaptNICoResources ? globalThis.NICO_ADAPTERS.adaptNICoResources(raw) : raw;
    } : null);
    if (!loader) {
      if (!options.background && browserWindow?.location?.reload) browserWindow.location.reload();
      return null;
    }
    refreshPromise = Promise.resolve().then(loader).then(async (next) => {
      if (refreshStopped || (options.background && mutationBusy)) return null;
      const kubernetesComponents = data.kubernetesComponents;
      const kubernetesState = data.kubernetesStatus;
      const activity = data.activity;
      const activityLoading = data.activityLoading;
      const backgroundWarnings = (data.loadWarnings || []).filter((warning) => warning.resource === "activity" || warning.resource === "kubernetesComponents");
      Object.assign(data, next || {});
      if (next?.activityDeferred) {
        data.activity = activity;
        data.activityLoading = activityLoading;
        data.loadWarnings = [...(data.loadWarnings || []).filter((warning) => warning.resource !== "activity" && warning.resource !== "kubernetesComponents"), ...backgroundWarnings];
      }
      if (!next?.kubernetesComponents?.length && kubernetesComponents?.length) data.kubernetesComponents = kubernetesComponents;
      if (!next?.kubernetesStatus && kubernetesState) data.kubernetesStatus = kubernetesState;

      if (next?.kubernetesStatus) kubernetesStatus = next.kubernetesStatus;
      siteCollectionUnavailable = (data.loadWarnings || []).some((warning) => warning.resource === "sites");
      const siteIds = new Set(data.sites.map((site) => site.id));
      unknownSiteIds = [...new Set(Object.values(data).filter(Array.isArray)
        .flatMap((items) => items.flatMap((item) => [item?.siteId, ...(item?.siteIds || [])]))
        .filter((id) => id && !siteIds.has(id)))];
      aggregateScopeAvailable = !data.sites.length || siteCollectionUnavailable || unknownSiteIds.length > 0;
      // Dialog preparation and convergence can await these requests while a
      // collection refresh finishes. Retire cached observations without
      // invalidating requests that are still needed by those callers.
      for (const [cache, generations] of [[resourceDetailStates, resourceDetailGenerations], [instanceHistory, instanceHistoryGenerations], [instanceTypeAssociations, instanceTypeAssociationGenerations], [relatedMachineDetails, relatedMachineGenerations]]) {
        cache.forEach((entry, key) => {
          if (entry.status === "loading") return;
          generations.set(key, (generations.get(key) || 0) + 1);
          cache.delete(key);
        });
      }
      if (state.activeSiteId !== allSitesScope && !visibleItems("sites").some((site) => site.id === state.activeSiteId)) state.activeSiteId = visibleItems("sites")[0]?.id || allSitesScope;
      renderCurrentView({ preserveDrawer: true, background: true });
      await Promise.all([
        state.view === "hardware" ? hardware?.refresh({ background: true }) : null,
        activeDrawer ? openDrawer(activeDrawer.kind, activeDrawer.id, { updateRoute: false }) : null
      ]);
      return data;
    }).catch((error) => {
      showToast("Refresh failed", mutationErrorMessage(error));
      throw error;
    }).finally(() => { refreshPromise = null; });
    return refreshPromise;
  }

  function scheduleRefresh() {
    clearTimeout(refreshTimer);
    if (refreshStopped || !browserWindow || runtime.dataMode === "mock"
      || !(runtime.reloadNICoResources || mutationClient?.loadDashboardResources)) return;
    const configured = Number(runtime.refreshIntervalMs);
    const interval = Number.isFinite(configured) && configured > 0 ? configured : 15000;
    refreshTimer = setTimeout(async () => {
      try { await refreshResources({ background: true }); } catch { /* Retry on the next interval. */ }
      scheduleRefresh();
    }, interval);
  }

  function stopRefresh() {
    refreshStopped = true;
    clearTimeout(refreshTimer);
    hardware?.unmount();
  }

  function replaceAdaptedInstance(raw, expectedId = "") {
    const adapted = globalThis.NICO_ADAPTERS?.adaptInstance ? globalThis.NICO_ADAPTERS.adaptInstance(raw) : raw;
    if (!adapted?.id || (expectedId && adapted.id !== expectedId)) return null;
    const index = data.instances.findIndex((item) => item.id === adapted.id);
    if (index >= 0) data.instances.splice(index, 1, adapted);
    else data.instances.push(adapted);
    return adapted;
  }

  function startInstancePolling(id, options = {}) {
    if (!mutationClient?.getInstance) return;
    const generation = ++convergenceGeneration;
    instancePollGenerations.set(id, generation);
    resourceDeletionTombstones.delete(resourceDetailKey("instance", id));
    const intervalMs = Math.max(50, Number(runtime.instancePollIntervalMs) || 3000);
    // The simulator's stock controller can publish an instance deletion nine minutes after accepting it.
    const maxAttempts = Math.max(1, Number(runtime.instancePollMaxAttempts) || (options.deleting ? 240 : 150));
    let attempt = 0;
    let observedTransition = options.transitionObserved === true;
    const poll = async () => {
      if (generation !== instancePollGenerations.get(id)) return;
      attempt += 1;
      try {
        const raw = await mutationClient.getInstance(id);
        if (generation !== instancePollGenerations.get(id)) return;
        const instance = replaceAdaptedInstance(raw, id);
        if (!instance) {
          const error = new Error("NICo returned Instance detail for a different resource");
          error.invalidPayload = true;
          throw error;
        }
        await requestInstanceHistory(id, { force: true });
        if (generation !== instancePollGenerations.get(id)) return;
        if (options.transitionStates?.length) {
          const currentCounts = statusHistoryCounts(instanceHistory.get(id)?.items || []);
          observedTransition ||= options.transitionStates.some((status) => {
            const normalized = normalizedStatus(status);
            return [...currentCounts.entries()].some(([key, count]) => key.startsWith(`${normalized}\u0000`)
              && count > Number(options.baselineHistoryCounts?.[key] || 0));
          });
        }
        renderCurrentView({ preserveDrawer: true });
        if (options.openOnFirstSeen && (activeDrawer?.kind !== "instance" || activeDrawer.id !== id)) {
          options.openOnFirstSeen = false;
          openDrawer("instance", id, { updateRoute: false });
        }
        if (!options.transitionStates?.length && !hasStatus(instance.status, ["ready", "error"])) observedTransition = true;
        const expectedState = !options.expected || options.expected(instance, raw);
        if (hasStatus(instance.status, ["error"])) {
          const errorIsPostRequest = !hasStatus(options.baselineStatus, ["error"]) || options.errorObserved || observedTransition;
          if (errorIsPostRequest) {
            instancePollGenerations.delete(id);
            renderCurrentView({ preserveDrawer: true });
            showToast("Instance reached Error", `${instance.name || id} did not converge successfully.`);
            return;
          }
        }
        const transitionSatisfied = !options.requireTransition || observedTransition;
        if (!options.deleting && hasStatus(instance.status, ["ready"]) && expectedState && transitionSatisfied) {
          deleteResourceDetailState(resourceDetailKey("instance", id));
          let refreshed = false;
          await refreshResources().then(() => { refreshed = true; }).catch(() => null);
          if (generation !== instancePollGenerations.get(id)) return;
          const broadCandidate = byId("instances", id);
          const broadConverged = refreshed && hasStatus(broadCandidate?.status, ["ready"])
            && (!options.expected || options.expected(broadCandidate, broadCandidate))
            && mutationAggregatesConverged("instance");
          const finalRaw = await mutationClient.getInstance(id);
          if (generation !== instancePollGenerations.get(id)) return;
          const reconciled = replaceAdaptedInstance(finalRaw, id);
          if (!reconciled) {
            const error = new Error("NICo returned final Instance detail for a different resource");
            error.invalidPayload = true;
            throw error;
          }
          await requestInstanceHistory(id, { force: true });
          if (generation !== instancePollGenerations.get(id)) return;
          const finalExpected = !options.expected || options.expected(reconciled, finalRaw);
          const finalErrorIsPostRequest = !hasStatus(options.baselineStatus, ["error"]) || options.errorObserved || observedTransition;
          if (hasStatus(reconciled.status, ["error"]) && finalErrorIsPostRequest) {
            instancePollGenerations.delete(id);
            renderCurrentView({ preserveDrawer: true });
            showToast("Instance reached Error", `${reconciled.name || id} did not converge successfully.`);
            return;
          }
          if (broadConverged && hasStatus(reconciled.status, ["ready"]) && finalExpected) {
            instancePollGenerations.delete(id);
            renderCurrentView({ preserveDrawer: true });
            showToast(`Instance ${reconciled.status || "updated"}`, `${reconciled.name || id} reached ${reconciled.status || "a terminal state"}.`);
            return;
          }
          renderCurrentView({ preserveDrawer: true });
        }
      } catch (error) {
        if (generation !== instancePollGenerations.get(id)) return;
        if (options.deleting && error?.status === 404) {
          resourceDeletionTombstones.add(resourceDetailKey("instance", id));
          data.instances = data.instances.filter((instance) => instance.id !== id);
          instanceHistory.delete(id);
          instanceHistoryGenerations.delete(id);
          closeDeletedResource("instance", id);
          renderCurrentView({ preserveDrawer: true });
          let refreshed = false;
          await refreshResources().then(() => { refreshed = true; }).catch(() => null);
          if (generation !== instancePollGenerations.get(id)) return;
          const broadGone = refreshed && !data.instances.some((instance) => instance.id === id);
          data.instances = data.instances.filter((instance) => instance.id !== id);
          if (broadGone && mutationAggregatesConverged("instance")) {
            instancePollGenerations.delete(id);
            renderCurrentView({ preserveDrawer: true });
            showToast("Instance terminated", `${id} is no longer returned by NICo.`);
            return;
          }
          renderCurrentView({ preserveDrawer: true });
        }
        const status = Number(error?.status) || 0;
        const retryable = !error?.invalidPayload && (status === 0 || status === 404 || status === 408 || status === 409 || status === 429 || status >= 500);
        if (retryable && attempt < maxAttempts && generation === instancePollGenerations.get(id)) {
          setTimeout(poll, intervalMs);
          return;
        }
        instancePollGenerations.delete(id);
        renderCurrentView({ preserveDrawer: true });
        showToast("Instance tracking failed", mutationErrorMessage(error));
        return;
      }
      if (attempt < maxAttempts) setTimeout(poll, intervalMs);
      else {
        instancePollGenerations.delete(id);
        renderCurrentView({ preserveDrawer: true });
        showToast("Instance still converging", `${id} did not reach Ready or Error within the UI polling window.`);
      }
    };
    setTimeout(poll, intervalMs);
  }

  const stableValue = (value) => {
    if (Array.isArray(value)) return value.map(stableValue);
    if (value && typeof value === "object") return Object.fromEntries(Object.keys(value).sort().map((key) => [key, stableValue(value[key])]));
    return value;
  };
  const sameValue = (left, right) => JSON.stringify(stableValue(left)) === JSON.stringify(stableValue(right));
  const withoutNullishObjectFields = (value) => {
    if (Array.isArray(value)) return value.map(withoutNullishObjectFields);
    if (value && typeof value === "object") {
      return Object.fromEntries(Object.entries(value)
        .filter(([, child]) => child !== null && child !== undefined)
        .map(([key, child]) => [key, withoutNullishObjectFields(child)]));
    }
    return value;
  };
  const normalizedVPCRequestExpectation = (request = {}) => Object.fromEntries(Object.entries(request).map(([key, value]) => (
    ["networkSecurityGroupId", "nvLinkLogicalPartitionId", "powerResourceGroup"].includes(key) && value === ""
      ? [key, null]
      : [key, value]
  )));
  const submittedSubset = (actual, expected) => {
    if (Array.isArray(expected)) {
      if (!Array.isArray(actual) || actual.length !== expected.length) return false;
      const matched = new Set();
      return expected.every((expectedEntry) => {
        const index = actual.findIndex((actualEntry, candidateIndex) => !matched.has(candidateIndex)
          && submittedSubset(actualEntry, expectedEntry));
        if (index < 0) return false;
        matched.add(index);
        return true;
      });
    }
    if (expected && typeof expected === "object") {
      return Boolean(actual && typeof actual === "object" && !Array.isArray(actual))
        && Object.entries(expected).every(([key, value]) => submittedSubset(actual[key], value));
    }
    return actual === expected;
  };
  const submittedSubsetWithExactFields = (actual, expected, exactFields = [], fieldNormalizers = {}) => submittedSubset(actual, expected)
    && exactFields.filter((field) => Object.prototype.hasOwnProperty.call(expected || {}, field))
      .every((field) => {
        const normalize = fieldNormalizers[field] || ((value) => value);
        return sameValue(normalize(actual?.[field]), normalize(expected[field]));
      });
  const instanceRequestArrayProjectors = {
    interfaces: projectInterfaceRequest,
    infinibandInterfaces: projectInfiniBandRequest,
    nvLinkInterfaces: projectNVLinkRequest,
    dpuExtensionServiceDeployments: projectDpuServiceRequest
  };
  const instanceMatchesRequest = (instance, request = {}, options = {}) => {
    if (options.expectedName && instance.name !== options.expectedName) return false;
    const ignored = new Set([
      "triggerReboot", "rebootWithCustomIpxe", "applyUpdatesOnReboot", "allowUnhealthyMachine",
      "namePrefix", "count", "topologyOptimized"
    ]);
    return Object.entries(request).every(([key, expected]) => {
      if (ignored.has(key)) return true;
      if (instanceRequestArrayProjectors[key]) {
        const rows = ["infinibandInterfaces", "nvLinkInterfaces"].includes(key)
          ? desiredFabricInterfaces(instance[key] || [])
          : (instance[key] || []);
        const actual = rows.map(instanceRequestArrayProjectors[key]);
        return submittedSubset(actual, expected || []);
      }
      if (["sshKeyGroupIds", "secondaryVpcIds"].includes(key)) {
        return sameValue([...(instance[key] || [])].sort(), [...(expected || [])].sort());
      }
      if (key === "labels") return sameValue(instance.labels || {}, expected || {});
      const actual = instance[key];
      if (expected === null) return actual === null || actual === "" || actual === undefined;
      if (key === "powerProfile" && expected === "") return actual === null || actual === "" || actual === undefined;
      return sameValue(actual, expected);
    });
  };
  const normalizedCapabilities = (entries) => {
    const normalized = [];
    const seenSites = new Set();
    let defaultSeen = false;
    for (const entry of entries || []) {
      const siteIds = [...new Set(entry.siteIds || [])];
      if (!siteIds.length) {
        if (defaultSeen) return null;
        defaultSeen = true;
        normalized.push({ siteId: "", targetedInstanceCreation: entry.targetedInstanceCreation });
        continue;
      }
      for (const siteId of siteIds) {
        if (seenSites.has(siteId)) return null;
        seenSites.add(siteId);
        normalized.push({ siteId, targetedInstanceCreation: entry.targetedInstanceCreation });
      }
    }
    if (!defaultSeen) return null;
    return normalized.sort((left, right) => left.siteId.localeCompare(right.siteId));
  };
  const normalizedConstraints = (constraints) => (constraints || []).map((constraint) => ({
    resourceType: constraint.resourceType,
    resourceTypeId: constraint.resourceTypeId,
    constraintType: constraint.constraintType,
    constraintValue: Number(constraint.constraintValue)
  })).sort((left, right) => `${left.resourceType}:${left.resourceTypeId}`.localeCompare(`${right.resourceType}:${right.resourceTypeId}`));
  const statusHistoryKey = (entry) => [
    normalizedStatus(entry?.status),
    entry?.createdAt || entry?.created || "",
    entry?.updatedAt || entry?.updated || "",
    entry?.message || ""
  ].join("\u0000");
  const statusHistoryCounts = (entries) => (entries || []).reduce((counts, entry) => {
    const key = statusHistoryKey(entry);
    counts.set(key, (counts.get(key) || 0) + 1);
    return counts;
  }, new Map());
  const serializedStatusHistoryCounts = (entries) => Object.fromEntries(statusHistoryCounts(entries));

  function discoveryWatchCandidates() {
    return state.view === "onboarding" && mutationClient?.getExpectedMachine && mutationClient?.getMachine
      ? scoped("expectedMachines") : [];
  }

  function stopDiscoveryWatch(watch, status = "Paused") {
    watch.running = false;
    watch.status = status;
    clearTimeout(watch.timer);
    watch.controller?.abort();
  }

  function syncDiscoveryWatches() {
    const candidates = discoveryWatchCandidates();
    const ids = new Set(candidates.map((item) => item.id));
    discoveryWatches.forEach((watch, id) => {
      if (!ids.has(id) || watch.perspective !== state.operatorPerspective) {
        stopDiscoveryWatch(watch);
        discoveryWatches.delete(id);
      }
    });
    candidates.forEach((item) => {
      if (!discoveryWatches.has(item.id)) startExpectedMachineDiscoveryPolling({ id: item.id, expectedSiteId: item.siteId });
    });
  }

  function discoveryWaitingReason(watch) {
    if (!watch?.checkedAt) return { title: "Checking discovery", detail: "Reading the latest state from NICo." };
    if (!watch.machineId) return { title: "Waiting for a Machine link", detail: "NICo has the declaration and is discovering the host's identity." };
    if (watch.status === "Verified") return { title: "Discovery verified", detail: "The linked Machine is ready for the next onboarding step. OS boot is verified separately." };
    if (watch.lifecycle === "HostInitializing/WaitingForDiscovery") return {
      title: "Waiting for host discovery",
      detail: "NICo is waiting for a fresh hardware report from the host's discovery agent (Scout). The host must boot the discovery image and report back before initialization can continue."
    };
    if (watch.lifecycle?.startsWith("HostInitializing/Discovered")) return {
      title: "Waiting for reboot confirmation",
      detail: "Hardware discovery is complete. NICo is waiting for Scout to confirm that the host reboot finished before marking it Ready."
    };
    const controllerStep = watch.lifecycle?.split("/").pop()?.split("{")[0].trim().replace(/([a-z])([A-Z])/g, "$1 $2");
    return { title: watch.machineStatus === "Error" ? "Discovery needs attention" : controllerStep ? `Controller step: ${controllerStep}` : `Machine ${String(watch.machineStatus || "initializing").toLowerCase()}`,
      detail: watch.stateMessage || "NICo has not returned a more specific reason for this state yet." };
  }

  function renderDiscoveryWatch() {
    const candidates = discoveryWatchCandidates();
    return `<section class="discovery-watch" aria-label="Live machine discovery" data-discovery-watch>
      <header class="discovery-watch-header"><h3>Discovery activity</h3><span class="discovery-watch-cadence">Checks every 3 seconds</span></header>
      ${candidates.length ? candidates.map((expected) => {
        const watch = discoveryWatches.get(expected.id);
        const label = watch?.status || "Connecting";
        const reason = discoveryWaitingReason(watch);
        const linked = Boolean(watch?.machineId || expected.machineId);
        const verified = watch?.status === "Verified";
        const tone = watch?.error || watch?.aboveSLA ? "attention" : verified ? "verified" : "active";
        return `<article class="discovery-watch-item" data-discovery-id="${escapeHTML(expected.id)}" data-discovery-tone="${tone}">
          <header class="discovery-machine-header"><div><span class="discovery-eyebrow">Expected machine</span><h4>${escapeHTML(expected.name || expected.chassisSerialNumber || expected.id)}</h4></div>
            <div class="discovery-machine-controls"><span class="discovery-connection${watch?.running ? " is-live" : ""}">${escapeHTML(label)}</span><button type="button" class="button button-small" data-discovery-toggle="${escapeHTML(expected.id)}"${watch ? "" : " disabled"}>${watch?.running ? "Pause watch" : verified ? "Check again" : watch ? "Resume watch" : "Connecting"}</button></div></header>
          <ol class="discovery-stages" aria-label="Discovery progress"><li class="is-done">${icon("i-check", "icon")}<span>Declared</span></li><li class="${linked ? "is-done" : "is-current"}">${icon(linked ? "i-check" : "i-search", "icon")}<span>Machine linked</span></li><li class="${verified ? "is-done" : linked ? "is-current" : ""}">${icon(verified ? "i-check" : "i-refresh", "icon")}<span>Ready for use</span></li></ol>
          <div class="discovery-reason" role="status"><div class="discovery-reason-icon">${icon(verified ? "i-check" : "i-refresh", "icon")}</div><div><span class="discovery-eyebrow">${verified ? "Confirmed by NICo" : "Waiting on"}</span><h5>${escapeHTML(reason.title)}</h5><p>${escapeHTML(reason.detail)}</p>${watch?.aboveSLA ? '<p class="discovery-sla-warning">The controller reports that this state has exceeded its expected time window.</p>' : ""}</div></div>
          ${watch?.error ? `<div class="inline-alert" role="alert">${escapeHTML(watch.error)}</div>` : ""}
          <dl class="discovery-watch-metrics"><div><dt>NICo state</dt><dd>${escapeHTML(watch?.machineStatus || "Checking")}</dd></div><div><dt>Health probes</dt><dd>${escapeHTML(watch?.healthStatus || "Not reported")}</dd></div><div><dt>Last successful check</dt><dd data-discovery-checked="${escapeHTML(expected.id)}">${watch?.checkedAt ? escapeHTML(new Date(watch.checkedAt).toLocaleTimeString()) : "Pending"}</dd></div></dl>
          ${watch?.alerts?.length ? `<ul class="discovery-health-alerts">${watch.alerts.map((alert) => `<li>${escapeHTML(alert)}</li>`).join("")}</ul>` : ""}
          <details class="discovery-technical" data-discovery-details="${escapeHTML(expected.id)}"${watch?.detailsOpen ? " open" : ""}><summary>Technical details &amp; recent changes</summary>
            <dl class="discovery-watch-facts"><dt>Expected Machine ID</dt><dd class="mono">${escapeHTML(expected.id)}</dd><dt>Linked Machine ID</dt><dd class="mono">${escapeHTML(watch?.machineId || expected.machineId || "Not linked yet")}</dd><dt>Controller state</dt><dd class="mono">${escapeHTML(watch?.lifecycle || "Not returned")}</dd><dt>Latest controller message</dt><dd>${escapeHTML(watch?.stateMessage || "Not returned")}</dd><dt>Checks attempted</dt><dd data-discovery-attempts="${escapeHTML(expected.id)}">${watch?.attempt || 0}</dd></dl>
            ${watch?.history?.length ? `<ol class="discovery-watch-history" aria-label="Observed discovery changes">${watch.history.map((entry) => `<li><time>${escapeHTML(new Date(entry.at).toLocaleTimeString())}</time><span>${escapeHTML(entry.message)}</span></li>`).join("")}</ol>` : ""}
          </details>
        </article>`;
      }).join("") : '<div class="discovery-empty">Add an Expected Machine above. Its discovery progress will appear here automatically.</div>'}
    </section>`;
  }

  function startExpectedMachineDiscoveryPolling(spec) {
    if (!spec?.id || !discoveryWatchCandidates().some((item) => item.id === spec.id && item.siteId === spec.expectedSiteId)) return;
    const previous = discoveryWatches.get(spec.id);
    if (previous?.running) return;
    const watch = { running: true, status: "Watching", attempt: 0, history: previous?.history || [], detailsOpen: previous?.detailsOpen || false, perspective: state.operatorPerspective };
    discoveryWatches.set(spec.id, watch);
    const intervalMs = Math.max(50, Number(runtime.providerPollIntervalMs) || Number(runtime.instancePollIntervalMs) || 3000);
    const maxAttempts = Math.max(1, Number(runtime.providerPollMaxAttempts) || 240);
    const current = () => watch.running && discoveryWatches.get(spec.id) === watch
      && watch.perspective === state.operatorPerspective
      && discoveryWatchCandidates().some((item) => item.id === spec.id && item.siteId === spec.expectedSiteId);
    const record = (message) => {
      if (watch.history[0]?.message !== message) watch.history.unshift({ at: Date.now(), message });
      watch.history = watch.history.slice(0, 12);
    };
    const poll = async () => {
      if (!current()) return;
      const previousObservation = JSON.stringify([watch.status, watch.message, watch.error, watch.lifecycle, watch.stateMessage, watch.healthStatus, watch.aboveSLA]);
      watch.attempt++;
      watch.controller = new AbortController();
      const timeout = setTimeout(() => watch.controller.abort(), 15000);
      try {
        const rawExpected = await mutationClient.getExpectedMachine(spec.id, undefined, { signal: watch.controller.signal });
        if (!current()) return;
        if (!rawExpected || rawExpected.id !== spec.id || rawExpected.siteId !== spec.expectedSiteId) {
          throw Object.assign(new Error("NICo returned Expected Machine discovery outside the requested resource or Site"), { invalidPayload: true });
        }
        const expected = replaceAdaptedResource("expectedMachine", rawExpected, spec.id);
        if (watch.machineId !== expected.machineId) {
          watch.machineStatus = "Not observed";
          watch.healthStatus = "Not observed";
        }
        watch.machineId = expected.machineId;
        let message = "Waiting for NICo to link a discovered Machine.";
        let verified = false;
        if (expected.machineId) {
          const rawMachine = await mutationClient.getMachine(expected.machineId, operatorContext().currentProviderId ? { includeMetadata: true } : undefined, { signal: watch.controller.signal });
          if (!current()) return;
          if (!rawMachine || rawMachine.id !== expected.machineId || rawMachine.siteId !== spec.expectedSiteId) {
            throw Object.assign(new Error("NICo returned an invalid, mismatched, or wrong-Site discovered Machine"), { invalidPayload: true });
          }
          const machine = globalThis.NICO_ADAPTERS.adaptNICoResources({ machines: [rawMachine], instances: data.instances, racks: data.racks, sites: data.sites }).machines[0];
          const index = data.machines.findIndex((item) => item.id === machine.id);
          if (index < 0) data.machines.push(machine);
          else data.machines.splice(index, 1, machine);
          watch.machineStatus = machine.status;
          watch.healthStatus = machine.health?.status || "Unknown";
          watch.lifecycle = typeof rawMachine.metadata?.lifecycleState?.value === "string" ? rawMachine.metadata.lifecycleState.value : "";
          watch.aboveSLA = rawMachine.metadata?.lifecycleState?.isAboveSLA === true;
          const latest = (Array.isArray(rawMachine.statusHistory) ? rawMachine.statusHistory : [])
            .filter((item) => typeof item?.message === "string" && normalizedStatus(item.status) === normalizedStatus(rawMachine.status))
            .sort((a, b) => (Date.parse(b.created || b.updated) || 0) - (Date.parse(a.created || a.updated) || 0))[0];
          watch.stateMessage = latest?.message || "";
          const alerts = (machine.health?.alerts || []).map((alert) => alert.message).filter(Boolean).slice(0, 3);
          watch.alerts = alerts;
          message = `Machine linked · ${machine.status}${alerts.length ? ` · ${alerts.join("; ")}` : ""}`;
          verified = hasStatus(machine.status, ["ready", "reset"]);
        }
        watch.checkedAt = Date.now();
        watch.error = "";
        watch.message = message;
        watch.status = verified ? "Verified" : hasStatus(watch.machineStatus, ["error", "failed"]) ? "Machine error" : "Watching";
        record(watch.lifecycle ? `${message} · ${watch.lifecycle}` : message);
        if (verified) {
          stopDiscoveryWatch(watch, "Verified");
          showToast("Machine discovered", `${watch.machineId} reached ${watch.machineStatus}.`);
        }
      } catch (error) {
        if (!current()) return;
        const status = Number(error?.status) || 0;
        const retryable = !error?.invalidPayload && (status === 0 || status === 404 || status === 408 || status === 409 || status === 429 || status >= 500);
        watch.error = error?.invalidPayload ? error.message
          : `API check failed${status ? ` (HTTP ${status})` : " or timed out"}. ${retryable ? "Retrying; the last successful observation may be stale." : "Watch stopped. Check access before resuming."}`;
        watch.status = retryable ? "Retrying" : "Stopped";
        record(watch.error);
        if (!retryable) {
          stopDiscoveryWatch(watch, "Stopped");
          showToast("Machine discovery tracking failed", watch.error);
        }
      } finally { clearTimeout(timeout); }
      if (discoveryWatches.get(spec.id) !== watch) return;
      if (watch.running && watch.attempt >= maxAttempts) {
        stopDiscoveryWatch(watch, "Paused");
        watch.error = "The watch reached its polling limit. Resume to keep checking; discovery is not yet verified.";
      }
      const observation = JSON.stringify([watch.status, watch.message, watch.error, watch.lifecycle, watch.stateMessage, watch.healthStatus, watch.aboveSLA]);
      if (observation !== previousObservation) renderCurrentView({ preserveDrawer: true });
      else {
        document.querySelectorAll("[data-discovery-checked]").forEach((element) => {
          if (element.dataset.discoveryChecked === spec.id && watch.checkedAt) element.textContent = new Date(watch.checkedAt).toLocaleTimeString();
        });
        document.querySelectorAll("[data-discovery-attempts]").forEach((element) => {
          if (element.dataset.discoveryAttempts === spec.id) element.textContent = String(watch.attempt);
        });
      }
      if (current()) watch.timer = setTimeout(poll, intervalMs);
    };
    // Schedule after the current render, so opening a page never recursively renders.
    watch.timer = setTimeout(poll, 0);
  }

  function startProviderResourcePolling(spec) {
    if (!spec?.kind || !spec.id) return;
    const key = resourceDetailKey(spec.kind, spec.id);
    const generation = ++convergenceGeneration;
    providerPollGenerations.set(key, generation);
    resourceDeletionTombstones.delete(key);
    const intervalMs = Math.max(50, Number(runtime.providerPollIntervalMs) || Number(runtime.instancePollIntervalMs) || 3000);
    // Core can intentionally drain Network Segment addresses for five minutes,
    // followed by the REST inventory publication interval. Keep the default
    // provider window long enough to observe the resulting terminal 404.
    const maxAttempts = Math.max(1, Number(runtime.providerPollMaxAttempts) || Number(runtime.instancePollMaxAttempts) || 240);
    const definitions = {
      ipBlock: { getter: mutationClient?.getIPBlock?.bind(mutationClient), collection: "ipBlocks", label: "IP Block" },
      operatingSystem: { getter: mutationClient?.getOperatingSystem?.bind(mutationClient), collection: "operatingSystems", label: "Operating System" },
      tenant: { getter: mutationClient?.getTenantAccount?.bind(mutationClient), collection: "tenantAccounts", label: "Tenant Account" },
      allocation: { getter: mutationClient?.getAllocation?.bind(mutationClient), collection: "allocations", label: "Allocation" },
      instanceType: { getter: mutationClient?.getInstanceType?.bind(mutationClient), collection: "instanceTypes", label: "Instance Type" },
      vpc: { getter: mutationClient?.getVPC?.bind(mutationClient), collection: "vpcs", label: "VPC" },
      subnet: { getter: mutationClient?.getSubnet ? (resourceId) => mutationClient.getSubnet(resourceId, { includeUsageStats: true }) : null, collection: "subnets", label: "Subnet" },
      vpcPrefix: { getter: mutationClient?.getVPCPrefix ? (resourceId) => mutationClient.getVPCPrefix(resourceId, { includeUsageStats: true }) : null, collection: "vpcPrefixes", label: "VPC Prefix" },
      infinibandPartition: { getter: mutationClient?.getInfiniBandPartition?.bind(mutationClient), collection: "infinibandPartitions", label: "InfiniBand Partition" },
      nvLinkLogicalPartition: { getter: mutationClient?.getNVLinkLogicalPartition ? (resourceId) => mutationClient.getNVLinkLogicalPartition(resourceId, { includeStats: true, includeInterfaces: true, includeVpcs: true }) : null, collection: "nvLinkLogicalPartitions", label: "NVLink Logical Partition" }
    };
    const definition = definitions[spec.kind];
    if (!definition?.getter) return;
    let attempt = 0;
    let observedTransition = Boolean(spec.baselineStatus && spec.responseStatus
      && normalizedStatus(spec.responseStatus) !== normalizedStatus(spec.baselineStatus));
    const finishDelete = async () => {
      resourceDeletionTombstones.add(key);
      data[definition.collection] = data[definition.collection].filter((item) => item.id !== spec.id);
      deleteResourceDetailState(key);
      closeDeletedResource(spec.kind, spec.id);
      renderCurrentView({ preserveDrawer: true });
      let refreshed = false;
      await refreshResources().then(() => { refreshed = true; }).catch(() => null);
      if (generation !== providerPollGenerations.get(key)) return true;
      const broadGone = refreshed && !data[definition.collection].some((item) => item.id === spec.id);
      data[definition.collection] = data[definition.collection].filter((item) => item.id !== spec.id);
      if (!broadGone || !mutationAggregatesConverged(spec.kind)) {
        renderCurrentView({ preserveDrawer: true });
        return false;
      }
      providerPollGenerations.delete(key);
      renderCurrentView({ preserveDrawer: true });
      showToast(`${definition.label} deleted`, `${spec.id} is no longer returned by NICo.`);
      return true;
    };
    const poll = async () => {
      if (generation !== providerPollGenerations.get(key)) return;
      attempt += 1;
      try {
        const raw = await definition.getter(spec.id);
        if (generation !== providerPollGenerations.get(key)) return;
        if (!raw || typeof raw !== "object" || Array.isArray(raw)) {
          const error = new Error("NICo returned an invalid convergence detail payload");
          error.invalidPayload = true;
          throw error;
        }
        const adapted = replaceAdaptedResource(spec.kind, raw, spec.id);
        if (!adapted) {
          const error = new Error("NICo returned convergence detail for a different resource");
          error.invalidPayload = true;
          throw error;
        }
        renderCurrentView({ preserveDrawer: true });
        if (spec.openOnFirstSeen && (activeDrawer?.kind !== spec.kind || activeDrawer.id !== spec.id)) {
          spec.openOnFirstSeen = false;
          openDrawer(spec.kind, spec.id, { updateRoute: false });
        }
        if (spec.baselineStatus && normalizedStatus(adapted.status) !== normalizedStatus(spec.baselineStatus)) observedTransition = true;
        if (hasStatus(adapted.status, ["error"])) {
          const errorIsPostRequest = !hasStatus(spec.baselineStatus, ["error"]) || spec.errorObserved || observedTransition;
          if (errorIsPostRequest) {
            providerPollGenerations.delete(key);
            renderCurrentView({ preserveDrawer: true });
            showToast(`${definition.label} reached Error`, `${adapted.name || adapted.displayName || spec.id} did not converge successfully.`);
            return;
          }
        }
        const stableStatus = (spec.successStates || []).some((status) => normalizedStatus(status) === normalizedStatus(adapted.status));
        if (!spec.deleting && stableStatus && (!spec.expected || spec.expected(adapted, raw))) {
          // The detail response above is already canonical for this resource.
          // Do not invalidate every detail request here: an operator may start
          // the next action while this background convergence pass refreshes
          // collection aggregates, and cancelling that request would silently
          // swallow the action before its dialog can open.
          let refreshed = false;
          await refreshResources().then(() => { refreshed = true; }).catch(() => null);
          if (generation !== providerPollGenerations.get(key)) return;
          const broadCandidate = byId(definition.collection, spec.id);
          const broadStable = broadCandidate && (spec.successStates || [])
            .some((status) => normalizedStatus(status) === normalizedStatus(broadCandidate.status));
          const broadConverged = refreshed && broadStable && (!spec.expected || spec.expected(broadCandidate, broadCandidate))
            && mutationAggregatesConverged(spec.kind);
          const finalRaw = await definition.getter(spec.id);
          if (generation !== providerPollGenerations.get(key)) return;
          if (!finalRaw || typeof finalRaw !== "object" || Array.isArray(finalRaw)) {
            const error = new Error("NICo returned an invalid final convergence detail payload");
            error.invalidPayload = true;
            throw error;
          }
          const reconciled = replaceAdaptedResource(spec.kind, finalRaw, spec.id);
          if (!reconciled) {
            const error = new Error("NICo returned final convergence detail for a different resource");
            error.invalidPayload = true;
            throw error;
          }
          if (spec.baselineStatus && normalizedStatus(reconciled.status) !== normalizedStatus(spec.baselineStatus)) observedTransition = true;
          const finalErrorIsPostRequest = !hasStatus(spec.baselineStatus, ["error"]) || spec.errorObserved || observedTransition;
          if (hasStatus(reconciled.status, ["error"]) && finalErrorIsPostRequest) {
            providerPollGenerations.delete(key);
            renderCurrentView({ preserveDrawer: true });
            showToast(`${definition.label} reached Error`, `${reconciled.name || reconciled.displayName || spec.id} did not converge successfully.`);
            return;
          }
          const finalStable = (spec.successStates || []).some((status) => normalizedStatus(status) === normalizedStatus(reconciled.status));
          if (broadConverged && finalStable && (!spec.expected || spec.expected(reconciled, finalRaw))) {
            providerPollGenerations.delete(key);
            renderCurrentView({ preserveDrawer: true });
            showToast(`${definition.label} converged`, `${reconciled.name || reconciled.displayName || spec.id} reached ${reconciled.status}.`);
            return;
          }
          renderCurrentView({ preserveDrawer: true });
        }
      } catch (error) {
        if (generation !== providerPollGenerations.get(key)) return;
        if (spec.deleting && Number(error?.status) === 404) {
          if (await finishDelete()) return;
        }
        const status = Number(error?.status) || 0;
        const retryable = !error?.invalidPayload && (status === 0 || status === 404 || status === 408 || status === 409 || status === 429 || status >= 500);
        if (!retryable) {
          providerPollGenerations.delete(key);
          renderCurrentView({ preserveDrawer: true });
          showToast(`${definition.label} tracking failed`, mutationErrorMessage(error));
          return;
        }
      }
      if (attempt < maxAttempts && generation === providerPollGenerations.get(key)) setTimeout(poll, intervalMs);
      else if (generation === providerPollGenerations.get(key)) {
        providerPollGenerations.delete(key);
        renderCurrentView({ preserveDrawer: true });
        showToast(`${definition.label} still converging`, `${spec.id} did not settle within the UI polling window.`);
      }
    };
    void poll();
  }

  function startAssociationPolling(spec) {
    if (!spec?.instanceTypeId || !spec.machineIds?.length || !mutationClient?.getInstanceTypeMachineAssociations) return;
    const key = spec.instanceTypeId;
    const generation = ++convergenceGeneration;
    associationPollGenerations.set(key, generation);
    const intervalMs = Math.max(50, Number(runtime.providerPollIntervalMs) || Number(runtime.instancePollIntervalMs) || 3000);
    const maxAttempts = Math.max(1, Number(runtime.providerPollMaxAttempts) || Number(runtime.instancePollMaxAttempts) || 100);
    let attempt = 0;
    const poll = async () => {
      if (generation !== associationPollGenerations.get(key)) return;
      attempt += 1;
      try {
        const raw = await mutationClient.getInstanceTypeMachineAssociations(spec.instanceTypeId);
        if (generation !== associationPollGenerations.get(key)) return;
        const associations = adaptInstanceTypeAssociations(raw, spec.instanceTypeId);
        instanceTypeAssociations.set(spec.instanceTypeId, { status: "loaded", items: associations, error: null, promise: null });
        const returnedMachineIds = new Set(associations.map((association) => association.machineId).filter(Boolean));
        const converged = spec.deleting
          ? spec.machineIds.every((machineId) => !returnedMachineIds.has(machineId))
          : spec.machineIds.every((machineId) => returnedMachineIds.has(machineId));
        if (activeDrawer?.kind === "instanceType" && activeDrawer.id === spec.instanceTypeId) renderDrawer("instanceType", spec.instanceTypeId);
        if (converged) {
          let refreshed = false;
          await refreshResources().then(() => { refreshed = true; }).catch(() => null);
          if (generation !== associationPollGenerations.get(key)) return;
          const finalRaw = await mutationClient.getInstanceTypeMachineAssociations(spec.instanceTypeId);
          if (generation !== associationPollGenerations.get(key)) return;
          const finalAssociations = adaptInstanceTypeAssociations(finalRaw, spec.instanceTypeId, "final machine association");
          const finalMachineIds = new Set(finalAssociations.map((association) => association.machineId));
          const finalConverged = spec.deleting
            ? spec.machineIds.every((machineId) => !finalMachineIds.has(machineId))
            : spec.machineIds.every((machineId) => finalMachineIds.has(machineId));
          instanceTypeAssociations.set(spec.instanceTypeId, { status: "loaded", items: finalAssociations, error: null, promise: null });
          if (refreshed && finalConverged) {
            associationPollGenerations.delete(key);
            if (activeDrawer?.kind === "instanceType" && activeDrawer.id === spec.instanceTypeId) renderDrawer("instanceType", spec.instanceTypeId);
            showToast(`Machine association ${spec.deleting ? "removed" : "created"}`, spec.machineIds.join(", "));
            return;
          }
          if (activeDrawer?.kind === "instanceType" && activeDrawer.id === spec.instanceTypeId) renderDrawer("instanceType", spec.instanceTypeId);
        }
      } catch (error) {
        if (generation !== associationPollGenerations.get(key)) return;
        const status = Number(error?.status) || 0;
        const retryable = !error?.invalidPayload && (status === 0 || status === 404 || status === 408 || status === 409 || status === 429 || status >= 500);
        if (!retryable) {
          associationPollGenerations.delete(key);
          if (activeDrawer?.kind === "instanceType" && activeDrawer.id === spec.instanceTypeId) renderDrawer("instanceType", spec.instanceTypeId);
          showToast("Machine association tracking failed", mutationErrorMessage(error));
          return;
        }
      }
      if (attempt < maxAttempts && generation === associationPollGenerations.get(key)) setTimeout(poll, intervalMs);
      else if (generation === associationPollGenerations.get(key)) {
        associationPollGenerations.delete(key);
        if (activeDrawer?.kind === "instanceType" && activeDrawer.id === spec.instanceTypeId) renderDrawer("instanceType", spec.instanceTypeId);
        showToast("Machine association still converging", `${spec.instanceTypeId} did not settle within the UI polling window.`);
      }
    };
    void poll();
  }

  function buildWorkflowConvergence(workflow, id, secondaryId, response, form, submittedRequestBody) {
    const responseId = ["create-ip-block", "create-operating-system", "create-tenant-account", "create-allocation", "create-compute-allocation", "create-network-allocation", "create-instance-type", "create-vpc", "create-address-space", "create-infiniband-partition", "create-nvlink-logical-partition"].includes(workflow)
      && !Array.isArray(response) && response?.id ? response.id : id;
    const responseStatus = typeof response?.status === "string"
      ? response.status : response?.status?.status || response?.status?.state || "";
    const providerBarrier = (collection) => ({
      baselineStatus: byId(collection, id)?.status,
      responseStatus,
      errorObserved: hasStatus(responseStatus, ["error"])
    });
    if (workflow === "create-expected-machine") return {
      expectedMachine: true,
      id: response?.id,
      expectedSiteId: formValue(form, "siteId")
    };
    if (workflow === "create-ip-block") return {
      kind: "ipBlock", id: responseId, successStates: ["Ready"],
      expected: (block) => block.siteId === formValue(form, "siteId")
        && block.name === formValue(form, "name").trim()
        && block.prefix === formValue(form, "prefix").trim()
        && Number(block.prefixLength) === Number(formValue(form, "prefixLength"))
    };
    if (workflow === "create-operating-system") return {
      kind: "operatingSystem", id: responseId, successStates: ["Ready"],
      expected: (operatingSystem) => operatingSystem.name === formValue(form, "name").trim()
    };
    if (workflow === "create-tenant-account") return {
      kind: "tenant", id: responseId, successStates: ["Invited"], openOnFirstSeen: true,
      expected: (account) => account.tenantOrg === formValue(form, "tenantOrg").trim()
    };
    if (workflow === "edit-tenant-account") {
      const expected = [{ siteIds: [], targetedInstanceCreation: checked(form, "defaultTargeted") }];
      const represented = new Set();
      form.querySelectorAll?.("[name^='siteCapability.']").forEach((select) => {
        const siteId = select.name.slice("siteCapability.".length);
        represented.add(siteId);
        if (select.value !== "inherit") expected.push({ siteIds: [siteId], targetedInstanceCreation: select.value === "true" });
      });
      (byId("tenantAccounts", id)?.siteCapabilityEntries || []).forEach((entry) => {
        const unseen = (entry.siteIds || []).filter((siteId) => !represented.has(siteId));
        if (unseen.length && typeof entry.targetedInstanceCreation === "boolean") expected.push({ siteIds: unseen, targetedInstanceCreation: entry.targetedInstanceCreation });
      });
      return { kind: "tenant", id, successStates: ["Invited", "Ready"], ...providerBarrier("tenantAccounts"), expected: (account) => sameValue(normalizedCapabilities(account.siteCapabilityEntries), normalizedCapabilities(expected)) };
    }
    if (workflow === "accept-tenant-account") return { kind: "tenant", id, successStates: ["Ready"], ...providerBarrier("tenantAccounts") };
    if (workflow === "delete-tenant-account") return { kind: "tenant", id, deleting: true, ...providerBarrier("tenantAccounts") };
    if (["create-allocation", "create-compute-allocation", "create-network-allocation", "edit-allocation", "edit-allocation-constraint", "delete-allocation"].includes(workflow)) {
      if (workflow === "delete-allocation") return { kind: "allocation", id, deleting: true, ...providerBarrier("allocations") };
      const submittedConstraints = [];
      if (["create-allocation", "create-compute-allocation", "create-network-allocation"].includes(workflow)) {
        submittedConstraints.push(...(submittedRequestBody?.allocationConstraints || []));
      }
      const expected = workflow === "edit-allocation-constraint"
        ? (allocation) => allocation.allocationConstraints?.some((constraint) => constraint.id === secondaryId && Number(constraint.constraintValue) === Number(formValue(form, "constraintValue")))
        : workflow === "edit-allocation"
          ? (allocation) => allocation.name === formValue(form, "name").trim() && (allocation.description || "") === formValue(form, "description").trim()
          : (allocation) => allocation.name === formValue(form, "name").trim()
              && allocation.tenantId === formValue(form, "tenantId")
              && allocation.siteId === formValue(form, "siteId")
              && sameValue(normalizedConstraints(allocation.allocationConstraints), normalizedConstraints(submittedConstraints));
      const create = ["create-allocation", "create-compute-allocation", "create-network-allocation"].includes(workflow);
      return { kind: "allocation", id: responseId, successStates: ["Registered"], expected, openOnFirstSeen: create, ...(create ? {} : providerBarrier("allocations")) };
    }
    if (["create-instance-type", "edit-instance-type", "delete-instance-type"].includes(workflow)) {
      if (workflow === "delete-instance-type") return { kind: "instanceType", id, deleting: true, ...providerBarrier("instanceTypes") };
      const expectedName = formValue(form, "name").trim();
      const expectedDescription = formValue(form, "description").trim();
      const expectedLabels = parseJSONField(form, "labels", "object", {});
      const expectedCapabilities = machineCapabilityRequests(form, { update: workflow === "edit-instance-type" });
      return {
        kind: "instanceType", id: responseId, successStates: ["Ready"], openOnFirstSeen: workflow === "create-instance-type",
        ...(workflow === "create-instance-type" ? {} : providerBarrier("instanceTypes")),
        expected: (instanceType) => instanceType.name === expectedName
          && (instanceType.description || "") === expectedDescription
          && sameValue(instanceType.labels, expectedLabels)
          // NICo enriches MachineCapability response objects. Match the
          // replace-style list cardinality and every submitted field while
          // allowing response-only hardware facts and arbitrary list order.
          && submittedSubset(instanceType.machineCapabilities || [], expectedCapabilities)
      };
    }
    if (["create-vpc", "edit-vpc", "convert-vpc-to-fnn", "delete-vpc"].includes(workflow)) {
      if (workflow === "delete-vpc") return { kind: "vpc", id, deleting: true, ...providerBarrier("vpcs") };
      const expected = workflow === "convert-vpc-to-fnn"
        ? (candidate) => candidate.networkVirtualizationType === "FNN"
        : (candidate) => submittedSubsetWithExactFields(
          candidate,
          normalizedVPCRequestExpectation(submittedRequestBody),
          ["labels", "routingProfileOverrides"],
          { routingProfileOverrides: withoutNullishObjectFields }
        );
      return {
        kind: "vpc",
        id: responseId,
        successStates: ["Ready"],
        expected,
        openOnFirstSeen: workflow === "create-vpc",
        ...(workflow === "create-vpc" ? {} : providerBarrier("vpcs"))
      };
    }
    if (workflow === "create-address-space") {
      const prefix = Object.prototype.hasOwnProperty.call(submittedRequestBody || {}, "ipBlockId");
      return {
        kind: prefix ? "vpcPrefix" : "subnet",
        id: responseId,
        successStates: ["Ready"],
        expected: (candidate) => submittedSubset(candidate, submittedRequestBody || {}),
        openOnFirstSeen: true
      };
    }
    if (["edit-subnet", "delete-subnet"].includes(workflow)) {
      if (workflow === "delete-subnet") return { kind: "subnet", id, deleting: true, ...providerBarrier("subnets") };
      return { kind: "subnet", id, successStates: ["Ready"], expected: (candidate) => submittedSubset(candidate, submittedRequestBody || {}), ...providerBarrier("subnets") };
    }
    if (["edit-vpc-prefix", "delete-vpc-prefix"].includes(workflow)) {
      if (workflow === "delete-vpc-prefix") return { kind: "vpcPrefix", id, deleting: true, ...providerBarrier("vpcPrefixes") };
      return { kind: "vpcPrefix", id, successStates: ["Ready"], expected: (candidate) => submittedSubset(candidate, submittedRequestBody || {}), ...providerBarrier("vpcPrefixes") };
    }
    if (["create-infiniband-partition", "edit-infiniband-partition", "delete-infiniband-partition"].includes(workflow)) {
      if (workflow === "delete-infiniband-partition") return { kind: "infinibandPartition", id, deleting: true, ...providerBarrier("infinibandPartitions") };
      return {
        kind: "infinibandPartition", id: responseId, successStates: ["Ready"],
        expected: (candidate) => submittedSubsetWithExactFields(candidate, submittedRequestBody || {}, ["labels"]),
        openOnFirstSeen: workflow === "create-infiniband-partition",
        ...(workflow === "create-infiniband-partition" ? {} : providerBarrier("infinibandPartitions"))
      };
    }
    if (["create-nvlink-logical-partition", "edit-nvlink-logical-partition", "delete-nvlink-logical-partition"].includes(workflow)) {
      if (workflow === "delete-nvlink-logical-partition") return { kind: "nvLinkLogicalPartition", id, deleting: true, ...providerBarrier("nvLinkLogicalPartitions") };
      return {
        kind: "nvLinkLogicalPartition", id: responseId, successStates: ["Ready"],
        expected: (candidate) => submittedSubset(candidate, submittedRequestBody || {}),
        openOnFirstSeen: workflow === "create-nvlink-logical-partition",
        ...(workflow === "create-nvlink-logical-partition" ? {} : providerBarrier("nvLinkLogicalPartitions"))
      };
    }
    if (["create-instance", "batch-create-instances", "edit-instance", "reboot-instance", "delete-instance", "release-instance"].includes(workflow)) {
      if (["delete-instance", "release-instance"].includes(workflow)) return {
        instance: true,
        targets: [{ id, deleting: true, baselineStatus: byId("instances", id)?.status, errorObserved: hasStatus(responseStatus, ["error"]) }]
      };
      if (workflow === "batch-create-instances") return {
        instance: true,
        targets: (Array.isArray(response) ? response : []).filter((instance) => instance?.id).map((instance) => ({
          id: instance.id,
          expected: (adapted) => instanceMatchesRequest(adapted, submittedRequestBody, { expectedName: instance.name })
        }))
      };
      if (workflow === "create-instance") return {
        instance: true,
        targets: response?.id ? [{ id: response.id, openOnFirstSeen: true, expected: (instance) => instanceMatchesRequest(instance, submittedRequestBody) }] : []
      };
      const baseline = byId("instances", id);
      const baselineHistoryCounts = serializedStatusHistoryCounts(instanceHistory.get(id)?.items || baseline?.statusHistory || []);
      const rebootTransition = {
        requireTransition: true,
        transitionStates: ["Rebooting"],
        transitionObserved: hasStatus(responseStatus, ["rebooting"]),
        errorObserved: hasStatus(responseStatus, ["error"]),
        baselineStatus: baseline?.status,
        baselineHistoryCounts
      };
      if (workflow === "reboot-instance") return {
        instance: true,
        targets: [{ id, ...rebootTransition }]
      };
      return {
        instance: true,
        targets: [{
          id,
          baselineStatus: baseline?.status,
          errorObserved: hasStatus(responseStatus, ["error"]),
          ...(checked(form, "triggerReboot") ? rebootTransition : {}),
          expected: (instance) => instanceMatchesRequest(instance, submittedRequestBody)
        }]
      };
    }
    if (workflow === "associate-machines") return {
      association: true,
      instanceTypeId: id,
      machineIds: formValues(form, "machineIds")
    };
    if (workflow === "delete-machine-association") return { association: true, deleting: true, instanceTypeId: id, machineIds: [secondaryId] };
    return null;
  }

  function bindWorkflowActions(root = document) {
    root.querySelectorAll?.("[data-onboarding-cli]").forEach((button) => button.addEventListener("click", (event) => {
      event.stopPropagation();
      const context = operatorContext();
      window.NICO_CLI?.open({ data, site: activeSite(), organization: runtime.organization || context.currentTenantOrg,
        tenantId: context.currentTenantId, tenantOrg: context.currentTenantOrg,
        canTargetMachine: canTargetMachineAtSite(activeSite().id), runtime, origin: window.location.origin }, button.dataset.onboardingCli);
    }));
    root.querySelectorAll?.("[data-workflow-action]").forEach((button) => button.addEventListener("click", (event) => {
      event.stopPropagation();
      openWorkflowDialog(button.dataset.workflowAction, button.dataset.resourceId || "", button.dataset.secondaryId || "");
    }));
  }

  function bindRelatedLinks(root = document) {
    root.querySelectorAll?.("[data-related-kind]").forEach((button) => button.addEventListener("click", (event) => {
      event.stopPropagation();
      const kind = button.dataset.relatedKind;
      const id = button.dataset.relatedId;
      openDrawer(kind, id);
    }));
  }

  function bindDemoActions(root = document) {
    root.querySelectorAll("[data-demo-action]").forEach((button) => button.addEventListener("click", () => showToast(button.dataset.demoAction)));
  }

  function bindPageEvents() {
    document.querySelectorAll("[data-summary-href]").forEach((button) => button.addEventListener("click", (event) => {
      event.stopPropagation();
      window.location.hash = button.dataset.summaryHref;
    }));
    document.querySelector("[data-instance-terminals-all]")?.addEventListener("click", () => {
      window.NICO_TERMINAL.openAll(scoped("instances").filter(instanceTerminalAvailable), runtime);
    });
    document.querySelectorAll("[data-instance-terminal]").forEach((button) => button.addEventListener("click", (event) => {
      event.stopPropagation();
      const instance = byId("instances", button.dataset.instanceTerminal);
      if (instanceTerminalAvailable(instance)) window.NICO_TERMINAL.open(instance, runtime);
    }));
    document.querySelector("[data-bulk-onboarding]")?.addEventListener("click", () => { void runBulkOnboarding(); });
    document.querySelector("[data-bulk-launch]")?.addEventListener("click", () => { void launchBulkInstance(); });
    document.querySelectorAll("[data-instance-ssh-copy]").forEach((button) => button.addEventListener("click", (event) => {
      event.stopPropagation();
      void copyInstanceSSHCommand(byId("instances", button.dataset.instanceSshCopy), button);
    }));
    document.querySelectorAll("[data-detail-kind]").forEach((element) => {
      const activate = (event) => {
        if (event.type === "keydown" && !["Enter", " "].includes(event.key)) return;
        const interactiveTarget = event.target.closest?.("a, button, input, select, textarea");
        if (interactiveTarget && interactiveTarget !== element) return;
        if (event.type === "keydown") event.preventDefault();
        openDrawer(element.dataset.detailKind, element.dataset.detailId);
      };
      element.addEventListener("click", activate);
      element.addEventListener("keydown", activate);
    });
    document.querySelectorAll("[data-refresh]").forEach((element) => element.addEventListener("click", () => { void refreshResources({ fresh: true }).catch(() => {}); }));
    document.querySelectorAll("[data-discovery-details]").forEach((details) => details.addEventListener("toggle", () => {
      const watch = discoveryWatches.get(details.dataset.discoveryDetails);
      if (watch && details.isConnected) watch.detailsOpen = details.open;
    }));
    document.querySelectorAll("[data-discovery-toggle]").forEach((button) => button.addEventListener("click", () => {
      const id = button.dataset.discoveryToggle;
      const watch = discoveryWatches.get(id);
      const expected = discoveryWatchCandidates().find((item) => item.id === id);
      if (!expected) return;
      if (watch?.running) stopDiscoveryWatch(watch);
      else startExpectedMachineDiscoveryPolling({ id, expectedSiteId: expected.siteId });
      renderCurrentView({ preserveDrawer: true });
    }));
    bindDemoActions();
    bindWorkflowActions();
    bindRelatedLinks();

    bindNavigationEvents();
    bindFilterEvents();
  }

  function bindNavigationEvents() {
    document.querySelectorAll("[data-view]").forEach((element) => element.addEventListener("click", () => {
      if (element.dataset.hardwareTab) hardware?.selectTab(element.dataset.hardwareTab);
      navigate(element.dataset.view);
    }));
    const perspectiveSelect = document.querySelector(".operator-perspective");
    if (perspectiveSelect) perspectiveSelect.addEventListener("change", (event) => {
      if (mutationBusy) {
        event.target.value = state.operatorPerspective;
        showToast("Perspective change unavailable", "Wait for the current NICo request to finish before changing operator view.");
        return;
      }
      closeWorkflowDialog();
      clearPerspectiveState();
      state.operatorPerspective = event.target.value;
      const sites = visibleItems("sites");
      if (state.activeSiteId !== allSitesScope && !sites.some((site) => site.id === state.activeSiteId)) {
        state.activeSiteId = sites[0]?.id || allSitesScope;
      }
      state.machinePage = 1;
      writeRoute(pageRoute());
      applyRoute();
      if (state.view === "onboarding") void refreshResources({ fresh: true }).catch(() => null);
    });

    document.querySelectorAll("[data-switch-operator-view]").forEach((button) => button.addEventListener("click", () => {
      const perspective = button.dataset.switchOperatorView;
      if (!perspectiveSelect || !operatorContext().availablePerspectives.includes(perspective)) return;
      perspectiveSelect.value = perspective;
      perspectiveSelect.dispatchEvent(new Event("change", { bubbles: true }));
    }));

    const siteSelect = document.querySelector(".site-select");
    if (siteSelect) siteSelect.addEventListener("change", (event) => {
      if (mutationBusy || hardware?.isBusy()) {
        event.target.value = state.activeSiteId;
        return;
      }
      state.activeSiteId = event.target.value;
      state.machinePage = 1;
      state.machineStatus = "all";
      writeRoute(pageRoute());
      applyRoute();
    });

  }

  function bindFilterEvents() {
    const machineSearch = document.getElementById("machine-search-v2");
    const machineStatus = document.getElementById("machine-status-v2");
    const machinePageSize = document.getElementById("machine-page-size");
    // Filtering replaces the field; preserve its caret and selection just as
    // an inventory refresh does, so subsequent input stays at the edit position.
    if (machineSearch) machineSearch.addEventListener("input", (event) => { state.machineQuery = event.target.value; state.machinePage = 1; renderCurrentView({ background: true }); });
    if (machineStatus) machineStatus.addEventListener("change", (event) => { state.machineStatus = event.target.value; state.machinePage = 1; renderCurrentView(); });
    if (machinePageSize) machinePageSize.addEventListener("change", (event) => { state.machinePageSize = Number(event.target.value); state.machinePage = 1; renderCurrentView(); });
    document.querySelectorAll("[data-machine-page]").forEach((button) => button.addEventListener("click", () => {
      state.machinePage = Number(button.dataset.machinePage);
      renderCurrentView();
    }));
    document.querySelectorAll("[data-machine-column]").forEach((checkbox) => checkbox.addEventListener("change", (event) => {
      const column = event.target.dataset.machineColumn;
      if (event.target.checked) state.machineColumns.add(column);
      else if (state.machineColumns.size > 1) state.machineColumns.delete(column);
      else event.target.checked = true;
      renderCurrentView();
    }));

    const componentSearch = document.getElementById("component-search");
    const componentState = document.getElementById("component-state");
    const componentNamespace = document.getElementById("component-namespace");
    if (componentSearch) componentSearch.addEventListener("input", (event) => { state.componentQuery = event.target.value; renderCurrentView({ background: true }); });
    if (componentState) componentState.addEventListener("change", (event) => { state.componentState = event.target.value; renderCurrentView(); });
    if (componentNamespace) componentNamespace.addEventListener("change", (event) => { state.componentNamespace = event.target.value; renderCurrentView(); });
  }

  function initializeShell() {
    const environment = document.querySelector(".environment-pill");
    const isMock = runtime.dataMode === "mock";
    const usesDevelopmentAuth = !isMock && runtime.developmentAuthEnabled === true;
    const environmentLabel = isMock ? "Mock data" : runtime.serverAuthEnabled === true ? "NICo API · Demo identity" : usesDevelopmentAuth ? "NICo API · DANTE dev identity" : "NICo API · Live";
    environment.innerHTML = `<span class="live-dot"></span><span>${environmentLabel}</span>`;
    if (isMock) environment.classList.add("mock-banner");

    const globalSearch = document.querySelector(".global-search input");
    globalSearch.placeholder = "Find machines, instances, sites, tenants, or IDs";
    globalSearch.addEventListener("keydown", (event) => {
      if (hardware?.isBusy()) return;
      if (event.key !== "Enter") return;
      const query = event.target.value.trim().toLowerCase();
      if (!query) {
        showToast("Enter a machine, instance, site, tenant, or identifier");
        return;
      }
      const matches = (values) => values.some((value) => String(value || "").toLowerCase().includes(query));
      const machine = visibleItems("machines").find((item) => matches([item.id, item.controllerMachineId, item.metadata.serialNumber]));
      const instance = visibleItems("instances").find((item) => matches([item.id, item.name]));
      const site = visibleItems("sites").find((item) => matches([item.id, item.name]));
      const tenant = visibleItems("tenantAccounts").find((item) => matches([item.id, item.tenantOrg, item.displayName]));
      if (machine) {
        if (machine.siteId) state.activeSiteId = data.sites.some((candidate) => candidate.id === machine.siteId) ? machine.siteId : allSitesScope;
        openDrawer("machine", machine.id);
      } else if (instance) {
        if (instance.siteId) state.activeSiteId = data.sites.some((candidate) => candidate.id === instance.siteId) ? instance.siteId : allSitesScope;
        navigate("instances");
        openDrawer("instance", instance.id);
      }
      else if (site) { state.activeSiteId = site.id; navigate("sites"); openDrawer("site", site.id); }
      else if (tenant) { navigate("tenants"); openDrawer("tenant", tenant.id); }
      else showToast(`No matching ${sourceLabel} record`);
    });

    document.getElementById("theme-toggle").addEventListener("click", () => {
      document.documentElement.classList.toggle("nv-dark");
      document.documentElement.classList.toggle("nv-light");
    });
    document.getElementById("drawer-backdrop").addEventListener("click", closeDrawer);
    document.addEventListener("keydown", (event) => {
      if (event.key !== "Escape") return;
      const dialog = document.querySelector('#nico-modal-root [role="dialog"]');
      if (dialog) closeWorkflowDialog();
      else closeDrawer();
    });
    const followBrowserRoute = () => {
      if (window.location.hash === appliedHash) return;
      if (mutationBusy || hardware?.isBusy()) {
        window.history.replaceState(null, "", appliedHash);
        return;
      }
      closeWorkflowDialog();
      applyRoute();
    };
    window.addEventListener("hashchange", followBrowserRoute);
    window.addEventListener("popstate", followBrowserRoute);

    document.body.insertAdjacentHTML("beforeend", `<div class="toast" id="nico-toast" role="status" aria-live="polite" hidden></div><div id="nico-modal-root"></div>`);
    applyRoute();

  }

    initializeShell();
    document.documentElement.dataset.nicoDataMode = runtime.dataMode || "live";
    scheduleRefresh();
    browserWindow?.addEventListener("pagehide", stopRefresh);
    browserWindow?.addEventListener("pageshow", () => { refreshStopped = false; scheduleRefresh(); });
    return Object.freeze({ openDrawer, closeDrawer, openWorkflowDialog, refreshResources, stopRefresh, updateBackgroundResources });
  }

  const application = Object.freeze({
    buildInstanceSSHCommand,
    initialize: initializeNICoApplication,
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
  });
  if (browserWindow) browserWindow.NICO_APP = application;
  if (typeof module !== "undefined" && module.exports) module.exports = application;
})();
