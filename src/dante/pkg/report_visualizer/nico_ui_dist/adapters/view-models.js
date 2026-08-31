// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function exposeNICoViewModelAdapters(root, factory) {
  const exported = factory();
  if (typeof module === "object" && module.exports) module.exports = exported;
  if (root) root.NICO_ADAPTERS = exported;
})(typeof window !== "undefined" ? window : globalThis, function createNICoViewModelAdapters() {
  "use strict";

  const asArray = (value) => Array.isArray(value) ? value : Array.isArray(value?.items) ? value.items : [];
  const statusName = (value, fallback = "Unknown") => typeof value === "string" ? value : value?.status || value?.state || fallback;
  const identifier = (value) => value?.id?.id || value?.id || value?.uuid || "";
  const createdAt = (value) => value?.created || value?.createdAt || value?.metadata?.creationTimestamp || null;
  const optionalNumber = (...values) => {
    const value = values.find((candidate) => candidate !== undefined && candidate !== null);
    if (value === undefined) return null;
    const number = Number(value);
    return Number.isFinite(number) ? number : null;
  };
  const optionalBoolean = (value, ...keys) => {
    const key = keys.find((candidate) => Object.prototype.hasOwnProperty.call(value || {}, candidate));
    return key === undefined ? null : Boolean(value[key]);
  };
  const hasOwn = (value, key) => Object.prototype.hasOwnProperty.call(value || {}, key);
  const stringArray = (value) => asArray(value).filter((item) => typeof item === "string");

  function adaptDeprecations(value) {
    return asArray(value).map((deprecation) => ({
      attribute: deprecation?.attribute || "",
      replacedBy: deprecation?.replacedBy || "",
      takeActionBy: deprecation?.takeActionBy || null,
      notice: deprecation?.notice || ""
    }));
  }

  function adaptStatusDetail(detail) {
    return {
      status: statusName(detail?.status),
      message: detail?.message ?? "",
      createdAt: createdAt(detail),
      updatedAt: detail?.updated || detail?.updatedAt || null
    };
  }

  function adaptStatusHistory(value) {
    return asArray(value).map(adaptStatusDetail);
  }

  function adaptCurrentTenant(tenant) {
    if (!tenant || typeof tenant !== "object" || Array.isArray(tenant)) return null;
    const capabilities = tenant.capabilities || {};
    const targetedInstanceCreation = optionalBoolean(capabilities, "targetedInstanceCreation");
    return {
      id: identifier(tenant),
      org: tenant.org || "",
      displayName: tenant.orgDisplayName || tenant.displayName || tenant.org || identifier(tenant),
      targetedInstanceCreation,
      capabilities: {
        targetedInstanceCreation
      },
      deprecations: adaptDeprecations(tenant.deprecations),
      createdAt: createdAt(tenant),
      updatedAt: tenant.updated || tenant.updatedAt || null
    };
  }

  function adaptCurrentProvider(provider) {
    if (!provider || typeof provider !== "object" || Array.isArray(provider)) return null;
    return {
      id: identifier(provider),
      org: provider.org || "",
      displayName: provider.orgDisplayName || provider.displayName || provider.org || identifier(provider),
      createdAt: createdAt(provider),
      updatedAt: provider.updated || provider.updatedAt || null
    };
  }

  function adaptServiceAccount(serviceAccount) {
    if (!serviceAccount || typeof serviceAccount !== "object" || Array.isArray(serviceAccount)) return null;
    return {
      enabled: optionalBoolean(serviceAccount, "enabled"),
      infrastructureProviderId: serviceAccount.infrastructureProviderId || "",
      tenantId: serviceAccount.tenantId || "",
      ...(hasOwn(serviceAccount, "roles") ? {
        roles: typeof serviceAccount.roles === "string"
          ? serviceAccount.roles.split(/[\s,]+/).filter(Boolean)
          : stringArray(serviceAccount.roles)
      } : {})
    };
  }

  function adaptAuthorization(authorization) {
    if (!authorization || typeof authorization !== "object" || Array.isArray(authorization)) return null;
    return Object.fromEntries(Object.entries(authorization).map(([key, value]) => {
      if (Array.isArray(value)) return [key, [...value]];
      if (value && typeof value === "object") return [key, { ...value }];
      return [key, value];
    }));
  }

  function adaptCountGroup(value, fields) {
    if (!value || typeof value !== "object" || Array.isArray(value)) return null;
    return Object.fromEntries(fields.map((field) => [field, optionalNumber(value[field])]));
  }

  function adaptTenantStats(stats) {
    if (!stats || typeof stats !== "object" || Array.isArray(stats)) return null;
    return {
      instance: adaptCountGroup(stats.instance, ["total", "pending", "provisioning", "configuring", "ready", "rebooting", "repairing", "terminating", "error", "updating", "unknown"]),
      vpc: adaptCountGroup(stats.vpc, ["total", "pending", "provisioning", "ready", "deleting", "error"]),
      subnet: adaptCountGroup(stats.subnet, ["total", "pending", "provisioning", "ready", "deleting", "error"]),
      tenantAccount: adaptCountGroup(stats.tenantAccount, ["total", "pending", "invited", "ready", "error"])
    };
  }

  function adaptMachineInstanceTypes(value, defaultInstanceTypeId = "") {
    return asArray(value).map((association) => ({
      id: identifier(association),
      instanceTypeId: association?.instanceTypeId || defaultInstanceTypeId,
      machineId: association?.machineId || "",
      deprecations: adaptDeprecations(association?.deprecations),
      createdAt: createdAt(association),
      updatedAt: association?.updated || association?.updatedAt || null
    }));
  }

  function adaptAllocationConstraint(constraint, defaultAllocationId = "") {
    const resourceType = constraint?.resourceType || "";
    const resourceTypeId = constraint?.resourceTypeId || "";
    const instanceType = constraint?.instanceType;
    const ipBlock = constraint?.ipBlock;
    return {
      id: identifier(constraint),
      allocationId: constraint?.allocationId || defaultAllocationId,
      resourceType,
      resourceTypeId,
      constraintType: constraint?.constraintType || "",
      constraintValue: optionalNumber(constraint?.constraintValue),
      derivedResourceId: constraint?.derivedResourceId ?? null,
      instanceType: instanceType && typeof instanceType === "object" ? {
        id: identifier(instanceType) || (resourceType === "InstanceType" ? resourceTypeId : ""),
        name: instanceType.name || "",
        infrastructureProviderId: instanceType.infrastructureProviderId || "",
        siteId: instanceType.siteId || "",
        status: statusName(instanceType.status)
      } : null,
      ipBlock: ipBlock && typeof ipBlock === "object" ? {
        id: identifier(ipBlock) || (resourceType === "IPBlock" ? resourceTypeId : ""),
        name: ipBlock.name || "",
        routingType: ipBlock.routingType || "",
        prefix: ipBlock.prefix || "",
        prefixLength: optionalNumber(ipBlock.prefixLength),
        status: statusName(ipBlock.status)
      } : null,
      deprecations: adaptDeprecations(constraint?.deprecations),
      createdAt: createdAt(constraint),
      updatedAt: constraint?.updated || constraint?.updatedAt || null
    };
  }

  function adaptAllocation(allocation, options = {}) {
    const id = identifier(allocation);
    const constraints = asArray(allocation?.allocationConstraints).map((constraint) => adaptAllocationConstraint(constraint, id));
    const instanceTypeConstraints = constraints.filter((constraint) => constraint.resourceType === "InstanceType" && constraint.constraintValue !== null);
    const instancesAvailable = options.instances !== undefined;
    const relatedInstances = asArray(options.instances).filter((instance) => {
      if (allocation?.tenantId && instance?.tenantId !== allocation.tenantId) return false;
      if (allocation?.siteId && instance?.siteId !== allocation.siteId) return false;
      const allocatedInstanceTypeIds = constraints
        .filter((constraint) => constraint.resourceType === "InstanceType")
        .map((constraint) => constraint.resourceTypeId)
        .filter(Boolean);
      return allocatedInstanceTypeIds.includes(instance?.instanceTypeId);
    }).map(identifier).filter(Boolean);
    return {
      id,
      name: allocation?.name || id,
      description: allocation?.description ?? "",
      infrastructureProviderId: allocation?.infrastructureProviderId || "",
      tenantId: allocation?.tenantId || "",
      siteId: allocation?.siteId || "",
      status: statusName(allocation?.status),
      statusHistory: adaptStatusHistory(allocation?.statusHistory),
      allocationConstraints: constraints,
      constraintCount: constraints.length,
      instanceTypeCapacity: instanceTypeConstraints.length
        ? instanceTypeConstraints.reduce((sum, constraint) => sum + constraint.constraintValue, 0)
        : null,
      relatedInstanceIds: relatedInstances,
      loadedInstanceCount: instancesAvailable ? relatedInstances.length : null,
      instanceCollectionComplete: instancesAvailable && !asArray(options.loadWarnings).some((warning) => warning.resource === "instances"),
      deprecations: adaptDeprecations(allocation?.deprecations),
      createdAt: createdAt(allocation),
      updatedAt: allocation?.updated || allocation?.updatedAt || null
    };
  }

  function adaptIPBlock(ipBlock) {
    return {
      id: identifier(ipBlock),
      name: ipBlock?.name || identifier(ipBlock),
      description: ipBlock?.description ?? "",
      siteId: ipBlock?.siteId || identifier(ipBlock?.site),
      infrastructureProviderId: ipBlock?.infrastructureProviderId || "",
      tenantId: ipBlock?.tenantId || "",
      tenantIdKnown: Boolean(ipBlock && Object.prototype.hasOwnProperty.call(ipBlock, "tenantId")),
      isRoot: Boolean(ipBlock && Object.prototype.hasOwnProperty.call(ipBlock, "tenantId") && ipBlock.tenantId === null),
      routingType: ipBlock?.routingType || "",
      prefix: ipBlock?.prefix || "",
      prefixLength: optionalNumber(ipBlock?.prefixLength),
      protocolVersion: ipBlock?.protocolVersion || "",
      status: statusName(ipBlock?.status),
      statusHistory: adaptStatusHistory(ipBlock?.statusHistory),
      usageStats: ipBlock?.usageStats && typeof ipBlock.usageStats === "object"
        ? { ...ipBlock.usageStats } : null,
      createdAt: createdAt(ipBlock),
      updatedAt: ipBlock?.updated || ipBlock?.updatedAt || null
    };
  }

  function adaptTenantAccount(account, options = {}) {
    const capabilityEntries = asArray(account?.siteCapabilities).filter((capability) => capability && typeof capability === "object");
    const legacySites = asArray(account?.sites);
    const siteIds = [...new Set([
      ...capabilityEntries.flatMap((capability) => asArray(capability.siteIds)),
      ...legacySites.map((site) => identifier(site) || (typeof site === "string" ? site : ""))
    ].filter(Boolean))];
    const accountDefault = capabilityEntries.find((capability) => asArray(capability.siteIds).length === 0)?.targetedInstanceCreation;
    const accountTenantId = account?.tenantId || account?.tenant?.id || "";
    const accountProviderId = account?.infrastructureProviderId || "";
    const allocationsAvailable = options.allocations !== undefined;
    const matchedAllocationCount = asArray(options.allocations).filter((allocation) => allocation?.tenantId
      && allocation.tenantId === accountTenantId
      && (!accountProviderId || !allocation.infrastructureProviderId || allocation.infrastructureProviderId === accountProviderId)).length;
    const apiAllocationCount = optionalNumber(account?.allocationCount);
    const normalizedCapabilityEntries = capabilityEntries.map((capability) => ({
      siteIds: stringArray(capability.siteIds),
      targetedInstanceCreation: optionalBoolean(capability, "targetedInstanceCreation")
    }));
    return {
      id: identifier(account),
      infrastructureProviderId: accountProviderId,
      infrastructureProviderOrg: account?.infrastructureProviderOrg || "",
      tenantId: accountTenantId,
      tenantOrg: account?.tenantOrg || account?.tenant?.org || "",
      displayName: account?.tenant?.orgDisplayName || account?.tenant?.displayName || account?.tenant?.org || account?.tenantOrg || account?.displayName || account?.accountNumber || identifier(account),
      tenantContact: account?.tenantContact && typeof account.tenantContact === "object" ? {
        id: identifier(account.tenantContact),
        email: account.tenantContact.email || "",
        firstName: account.tenantContact.firstName || "",
        lastName: account.tenantContact.lastName || "",
        createdAt: createdAt(account.tenantContact),
        updatedAt: account.tenantContact.updated || account.tenantContact.updatedAt || null
      } : null,
      status: statusName(account?.status),
      statusHistory: adaptStatusHistory(account?.statusHistory),
      allocationCount: apiAllocationCount ?? (allocationsAvailable && !asArray(options.loadWarnings).some((warning) => warning.resource === "allocations") ? matchedAllocationCount : null),
      loadedAllocationCount: allocationsAvailable ? matchedAllocationCount : null,
      allocationCollectionComplete: allocationsAvailable && !asArray(options.loadWarnings).some((warning) => warning.resource === "allocations"),
      siteCapabilitiesAvailable: Object.prototype.hasOwnProperty.call(account || {}, "siteCapabilities"),
      siteCapabilities: siteIds,
      siteCapabilityEntries: normalizedCapabilityEntries,
      targetedInstanceCreation: {
        accountDefault: typeof accountDefault === "boolean" ? accountDefault : null,
        siteOverrides: normalizedCapabilityEntries
          .filter((capability) => capability.siteIds.length)
          .map((capability) => ({ siteIds: capability.siteIds, enabled: capability.targetedInstanceCreation }))
      },
      deprecations: adaptDeprecations(account?.deprecations),
      createdAt: createdAt(account),
      updatedAt: account?.updated || account?.updatedAt || null
    };
  }

  function associatedSiteIds(value) {
    return asArray(value?.siteAssociations || value?.sites)
      .map((association) => identifier(association?.site || association))
      .filter(Boolean);
  }

  function queryParam(value, name) {
    let params = value;
    if (typeof params === "string") {
      try {
        params = JSON.parse(params);
      } catch {
        params = Object.fromEntries(new URLSearchParams(params));
      }
    }
    const candidate = params?.[name] ?? params?.[name.replace(/[A-Z]/g, (letter) => `_${letter.toLowerCase()}`)];
    return Array.isArray(candidate) ? candidate[0] || "" : candidate || "";
  }

  function machineHealth(machine) {
    const health = machine.health || {};
    const alerts = asArray(health.alerts);
    const successes = asArray(health.successes);
    const overall = String(health.overall || health.status || "").trim().toLowerCase();
    let status = "Unknown";
    if (alerts.length || ["unhealthy", "notready", "not ready", "degraded", "error", "failed"].includes(overall)) {
      status = "Degraded";
    } else if (["healthy", "ready"].includes(overall) || successes.length) {
      status = "Healthy";
    }
    return {
      status,
      alertCount: alerts.length,
      summary: alerts[0]?.message || alerts[0]?.id || "",
      source: typeof health.source === "string" ? health.source : null,
      observedAt: health.observedAt || health.observed_at || null,
      successes: successes.map((success) => ({
        id: success?.id || "",
        target: success?.target ?? null
      })),
      alerts: alerts.map((alert) => ({
        id: alert?.id || "",
        target: alert?.target ?? null,
        inAlertSince: alert?.inAlertSince || null,
        message: alert?.message || "",
        tenantMessage: alert?.tenantMessage ?? null,
        classifications: asArray(alert?.classifications)
      }))
    };
  }

  function taskPhaseStats(phase) {
    if (!phase || typeof phase !== "object") return null;
    const outcomes = phase.outcomeCounts || {};
    return {
      phaseIndex: optionalNumber(phase.phaseIndex),
      selectedTargets: optionalNumber(phase.selectedTargets),
      outcomeCounts: {
        completed: optionalNumber(outcomes.completed),
        failed: optionalNumber(outcomes.failed),
        terminated: optionalNumber(outcomes.terminated),
        skipped: optionalNumber(outcomes.skipped)
      }
    };
  }

  function taskRunStats(stats) {
    if (!stats || typeof stats !== "object") return null;
    const currentPhase = taskPhaseStats(stats.currentPhase);
    const cumulativePhase = taskPhaseStats(stats.cumulativePhase);
    if (!currentPhase && !cumulativePhase) return null;
    return { currentPhase, cumulativePhase };
  }

  function adaptTaskRun(run) {
    const targets = Array.isArray(run?.targets) ? run.targets : null;
    const stats = taskRunStats(run?.stats);
    const cumulative = stats?.cumulativePhase;
    return {
      ...run,
      id: identifier(run),
      siteId: run?.siteId || identifier(run?.site),
      name: run?.name || "",
      description: run?.description || "",
      operationType: run?.operationType || "",
      operationCode: run?.operationCode || run?.operationType || run?.name || "Operation",
      status: statusName(run?.status),
      statusReason: run?.statusReason || "",
      statusMessage: run?.statusMessage || "",
      totalPhases: optionalNumber(run?.totalPhases),
      stats,
      targetCount: optionalNumber(run?.targetCount, cumulative?.selectedTargets, targets?.length),
      completedCount: optionalNumber(run?.completedCount, cumulative?.outcomeCounts.completed, targets?.filter((target) => /completed/i.test(statusName(target.status))).length),
      failedCount: optionalNumber(run?.failedCount, cumulative?.outcomeCounts.failed, targets?.filter((target) => /failed/i.test(statusName(target.status))).length),
      terminatedCount: optionalNumber(run?.terminatedCount, cumulative?.outcomeCounts.terminated, targets?.filter((target) => /terminated|cancelled/i.test(statusName(target.status))).length),
      skippedCount: optionalNumber(run?.skippedCount, cumulative?.outcomeCounts.skipped, targets?.filter((target) => /skipped/i.test(statusName(target.status))).length),
      startedAt: run?.startedAt || run?.started || null,
      finishedAt: run?.finishedAt || run?.finished || null,
      createdAt: createdAt(run),
      updatedAt: run?.updated || run?.updatedAt || null,
      requestedBy: run?.requestedBy || run?.createdBy || ""
    };
  }

  function adaptNetworkInterface(networkInterface) {
    const ipAddresses = stringArray(networkInterface?.ipAddresses);
    const explicitAddress = networkInterface?.ipAddress || networkInterface?.address || "";
    if (explicitAddress && !ipAddresses.includes(explicitAddress)) ipAddresses.unshift(explicitAddress);
    return {
      id: identifier(networkInterface),
      instanceId: networkInterface?.instanceId || "",
      subnetId: networkInterface?.subnetId || identifier(networkInterface?.subnet),
      vpcId: networkInterface?.vpcId || "",
      vpcPrefixId: networkInterface?.vpcPrefixId || "",
      ipFamilies: stringArray(networkInterface?.ipFamilies),
      requestedIpAddress: networkInterface?.requestedIpAddress ?? networkInterface?.ipAddress ?? null,
      inlineRoutingProfile: networkInterface?.inlineRoutingProfile && typeof networkInterface.inlineRoutingProfile === "object"
        ? { ...networkInterface.inlineRoutingProfile } : null,
      isPhysical: optionalBoolean(networkInterface, "isPhysical"),
      virtualFunctionId: networkInterface?.virtualFunctionId ?? null,
      device: networkInterface?.device ?? null,
      deviceInstance: optionalNumber(networkInterface?.deviceInstance),
      macAddress: networkInterface?.macAddress ?? null,
      ipAddresses,
      ipAddress: explicitAddress || ipAddresses[0] || null,
      address: ipAddresses[0] || "Not returned",
      status: statusName(networkInterface?.status),
      createdAt: createdAt(networkInterface),
      updatedAt: networkInterface?.updated || networkInterface?.updatedAt || null
    };
  }

  function adaptInfiniBandInterface(networkInterface) {
    return {
      id: identifier(networkInterface),
      instanceId: networkInterface?.instanceId || "",
      partitionId: networkInterface?.partitionId || "",
      device: networkInterface?.device || "",
      vendor: networkInterface?.vendor ?? null,
      deviceInstance: optionalNumber(networkInterface?.deviceInstance),
      isPhysical: optionalBoolean(networkInterface, "isPhysical"),
      virtualFunctionId: networkInterface?.virtualFunctionId ?? null,
      guid: networkInterface?.guid || "",
      status: statusName(networkInterface?.status),
      createdAt: createdAt(networkInterface),
      updatedAt: networkInterface?.updated || networkInterface?.updatedAt || null
    };
  }

  function adaptNVLinkInterface(networkInterface) {
    return {
      id: identifier(networkInterface),
      instanceId: networkInterface?.instanceId || "",
      nvLinkLogicalPartitionId: networkInterface?.nvLinkLogicalPartitionId || "",
      nvLinkDomainId: networkInterface?.nvLinkDomainId || "",
      deviceInstance: optionalNumber(networkInterface?.deviceInstance),
      status: statusName(networkInterface?.status),
      createdAt: createdAt(networkInterface),
      updatedAt: networkInterface?.updated || networkInterface?.updatedAt || null
    };
  }

  function adaptDpuExtensionServiceDeployment(deployment) {
    const service = deployment?.dpuExtensionService || {};
    return {
      id: identifier(deployment),
      dpuExtensionServiceId: deployment?.dpuExtensionServiceId || identifier(service),
      name: service.name || deployment?.name || "",
      serviceType: service.serviceType || deployment?.serviceType || "",
      latestVersion: service.latestVersion || "",
      version: deployment?.version || "",
      serviceStatus: statusName(service.status),
      status: statusName(deployment?.status),
      createdAt: createdAt(deployment),
      updatedAt: deployment?.updated || deployment?.updatedAt || null
    };
  }

  function adaptInstance(instance, options = {}) {
    const id = identifier(instance);
    const status = statusName(instance?.status);
    const normalizedStatus = status.trim().toLowerCase();
    const historySource = options.statusHistory === undefined ? instance?.statusHistory : options.statusHistory;
    const statusHistory = adaptStatusHistory(historySource);
    const relatedAllocationIds = asArray(options.allocations).filter((allocation) => {
      if (allocation?.tenantId && instance?.tenantId !== allocation.tenantId) return false;
      if (allocation?.siteId && instance?.siteId !== allocation.siteId) return false;
      const allocatedInstanceTypeIds = asArray(allocation?.allocationConstraints)
        .filter((constraint) => constraint?.resourceType === "InstanceType")
        .map((constraint) => constraint?.resourceTypeId)
        .filter(Boolean);
      return allocatedInstanceTypeIds.includes(instance?.instanceTypeId);
    }).map(identifier).filter(Boolean);
    const interfaces = asArray(instance?.interfaces).map(adaptNetworkInterface);
    const infinibandInterfaces = asArray(instance?.infinibandInterfaces).map(adaptInfiniBandInterface);
    const nvLinkInterfaces = asArray(instance?.nvLinkInterfaces).map(adaptNVLinkInterface);
    const dpuExtensionServiceDeployments = asArray(instance?.dpuExtensionServiceDeployments).map(adaptDpuExtensionServiceDeployment);
    const sshKeyGroups = asArray(instance?.sshKeyGroups).map((group) => ({
      id: identifier(group),
      name: group?.name || identifier(group),
      description: group?.description || "",
      version: group?.version || "",
      status: statusName(group?.status),
      createdAt: createdAt(group),
      updatedAt: group?.updated || group?.updatedAt || null
    }));
    const sshKeyGroupIds = [...new Set([
      ...stringArray(instance?.sshKeyGroupIds),
      ...sshKeyGroups.map((group) => group.id)
    ].filter(Boolean))];
    const propagation = instance?.networkSecurityGroupPropagationDetails;
    return {
      id,
      name: instance?.name || id,
      description: instance?.description ?? "",
      tenantId: instance?.tenantId || "",
      infrastructureProviderId: instance?.infrastructureProviderId || "",
      siteId: instance?.siteId || "",
      machineId: instance?.machineId || identifier(instance?.machine) || null,
      instanceTypeId: instance?.instanceTypeId || "",
      vpcId: instance?.vpcId || "",
      secondaryVpcIds: stringArray(instance?.secondaryVpcIds),
      operatingSystemId: instance?.operatingSystemId || "",
      networkSecurityGroupId: instance?.networkSecurityGroupId ?? null,
      networkSecurityGroupInherited: optionalBoolean(instance, "networkSecurityGroupInherited"),
      networkSecurityGroupPropagationDetails: propagation && typeof propagation === "object" ? {
        objectId: propagation.objectId || "",
        detailedStatus: propagation.detailedStatus || "",
        status: statusName(propagation.status),
        details: propagation.details || "",
        unpropagatedInstanceIds: stringArray(propagation.unpropagatedInstanceIds),
        relatedInstanceIds: stringArray(propagation.relatedInstanceIds)
      } : null,
      controllerInstanceId: instance?.controllerInstanceId ?? null,
      powerProfile: instance?.powerProfile ?? null,
      ipxeScript: instance?.ipxeScript ?? null,
      alwaysBootWithCustomIpxe: optionalBoolean(instance, "alwaysBootWithCustomIpxe"),
      phoneHomeEnabled: optionalBoolean(instance, "phoneHomeEnabled"),
      userData: instance?.userData ?? null,
      labels: instance?.labels && typeof instance.labels === "object" && !Array.isArray(instance.labels) ? { ...instance.labels } : {},
      isUpdatePending: optionalBoolean(instance, "isUpdatePending"),
      autoNetwork: optionalBoolean(instance, "autoNetwork"),
      serialConsoleUrl: instance?.serialConsoleUrl ?? null,
      interfaces,
      infinibandInterfaces,
      nvLinkInterfaces,
      dpuExtensionServiceDeployments,
      sshKeyGroupIds,
      sshKeyGroups,
      status,
      statusHistory,
      lifecycle: {
        isReady: normalizedStatus === "ready",
        isError: normalizedStatus === "error",
        isTerminating: normalizedStatus === "terminating",
        isSettled: ["ready", "error"].includes(normalizedStatus),
        shouldPoll: !["ready", "error"].includes(normalizedStatus),
        latest: statusHistory.find((detail) => detail.status.toLowerCase() === normalizedStatus) || statusHistory[0] || null
      },
      statusHistoryAvailable: historySource !== undefined,
      relatedAllocationIds,
      allocationRelationshipsAvailable: options.allocations !== undefined,
      deprecations: adaptDeprecations(instance?.deprecations),
      createdAt: createdAt(instance),
      updatedAt: instance?.updated || instance?.updatedAt || null
    };
  }

  function adaptInstanceType(instanceType, options = {}) {
    const id = identifier(instanceType);
    const machinesAvailable = options.machines !== undefined;
    const typeMachines = asArray(options.machines).filter((machine) => machine?.instanceTypeId === id);
    const allocated = typeMachines.filter((machine) => machine?.allocationStatus === "Allocated").length;
    const apiAllocationStats = instanceType?.allocationStats;
    const canonicalAllocationFields = ["assigned", "total", "used", "unused", "unusedUsable", "maxAllocatable"];
    const hasApiAllocationStats = apiAllocationStats && typeof apiAllocationStats === "object"
      && canonicalAllocationFields.some((field) => hasOwn(apiAllocationStats, field));
    const hasEmbeddedAssociations = hasOwn(instanceType, "machineInstanceTypes") || hasOwn(instanceType, "machineAssociations");
    const hasExplicitAssociations = options.machineAssociations !== undefined;
    const associationSource = hasExplicitAssociations
      ? options.machineAssociations
      : instanceType?.machineInstanceTypes || instanceType?.machineAssociations;
    const machineInstanceTypes = adaptMachineInstanceTypes(associationSource, id);
    return {
      id,
      siteId: instanceType?.siteId || "",
      infrastructureProviderId: instanceType?.infrastructureProviderId || "",
      name: instanceType?.displayName || instanceType?.name || id,
      description: instanceType?.description ?? "",
      controllerMachineType: instanceType?.controllerMachineType ?? null,
      labels: instanceType?.labels && typeof instanceType.labels === "object" && !Array.isArray(instanceType.labels) ? { ...instanceType.labels } : {},
      machineCapabilities: asArray(instanceType?.machineCapabilities).map((capability) => ({
        ...capability,
        inactiveDevices: asArray(capability?.inactiveDevices)
          .map(Number)
          .filter((device) => Number.isInteger(device) && device >= 0)
      })),
      status: statusName(instanceType?.status),
      statusHistory: adaptStatusHistory(instanceType?.statusHistory),
      allocationStats: hasApiAllocationStats ? {
        source: "api",
        assigned: optionalNumber(apiAllocationStats.assigned),
        total: optionalNumber(apiAllocationStats.total),
        used: optionalNumber(apiAllocationStats.used),
        unused: optionalNumber(apiAllocationStats.unused),
        unusedUsable: optionalNumber(apiAllocationStats.unusedUsable),
        maxAllocatable: optionalNumber(apiAllocationStats.maxAllocatable)
      } : {
        source: "machine-derived",
        matchedMachines: typeMachines.length,
        allocatedMachines: allocated,
        unallocatedMachines: typeMachines.length - allocated,
        collectionComplete: machinesAvailable && !asArray(options.loadWarnings).some((warning) => warning.resource === "machines")
      },
      machineAssociationsVisible: hasEmbeddedAssociations || hasExplicitAssociations,
      machineInstanceTypes,
      machineAssociations: machineInstanceTypes,
      machineIds: machineInstanceTypes.map((association) => association.machineId).filter(Boolean),
      machineCount: hasEmbeddedAssociations || hasExplicitAssociations ? machineInstanceTypes.length : null,
      deprecations: adaptDeprecations(instanceType?.deprecations),
      createdAt: createdAt(instanceType),
      updatedAt: instanceType?.updated || instanceType?.updatedAt || null
    };
  }

  function adaptNICoResources(raw, generatedAt = new Date().toISOString()) {
    const machines = asArray(raw.machines);
    const instances = asArray(raw.instances);
    const racks = asArray(raw.racks);
    const sites = asArray(raw.sites);

    const adaptedMachines = machines.map((machine) => {
      const id = identifier(machine);
      const controllerMachineId = machine.controllerMachineId || id;
      const instance = instances.find((candidate) => candidate.machineId === id || candidate.machine?.id === id);
      const instanceId = machine.instanceId || (instance ? identifier(instance) : null);
      const tenantId = machine.tenantId || instance?.tenantId || null;
      const allocated = Boolean(instanceId || tenantId || machine.isAssigned);
      const operationalStatus = statusName(machine.status, "");
      const machineSiteId = machine.siteId || identifier(machine.site);
      const rackId = machine.rackId || machine.placement?.rackId || machine.labels?.RackIdentifier || machine.labels?.rack || "";
      const rack = racks.find((candidate) => {
        const candidateSiteId = candidate.siteId || identifier(candidate.site);
        if (machineSiteId && candidateSiteId && machineSiteId !== candidateSiteId) return false;
        return identifier(candidate) === rackId || candidate.externalId === rackId || candidate.name === rackId
          || asArray(candidate.components).some((component) => [component.externalId, component.componentId, identifier(component)].includes(controllerMachineId));
      });
      const rackComponent = asArray(rack?.components).find((component) => [component.externalId, component.componentId, identifier(component)].includes(controllerMachineId));
      const placement = machine.placementInRack || machine.placement || {};
      const slotNumber = placement.slotNumber ?? machine.slotNumber ?? rackComponent?.slotId;
      const trayIndex = placement.trayIndex ?? machine.trayIndex ?? rackComponent?.trayIdx;
      const rackUnit = slotNumber !== undefined && slotNumber !== null
        ? `U${slotNumber}${trayIndex !== undefined && trayIndex !== null ? ` · Tray ${trayIndex}` : ""}`
        : trayIndex !== undefined && trayIndex !== null ? `Tray ${trayIndex}` : "—";
      return {
        id,
        controllerMachineId,
        controllerMachineType: machine.controllerMachineType ?? null,
        hwSkuDeviceType: machine.hwSkuDeviceType ?? null,
        siteId: machineSiteId,
        instanceTypeId: machine.instanceTypeId || machine.machineInstanceTypes?.[0]?.instanceTypeId || "",
        instanceId,
        tenantId,
        allocationStatus: allocated ? "Allocated" : "Unallocated",
        isUsableByTenant: typeof machine.isUsableByTenant === "boolean" ? machine.isUsableByTenant : null,
        status: operationalStatus || "Unknown",
        health: machineHealth(machine),
        placementInRack: {
          rackId: rack ? identifier(rack) : rackId,
          rackName: rack?.name || rackId || "Unplaced",
          rackUnit
        },
        metadata: {
          serialNumber: machine.serialNumber || machine.metadata?.serialNumber || "—",
          bmcIp: machine.bmcIp || machine.bmc?.ipAddress || machine.metadata?.bmcIp || machine.metadata?.bmcInfo?.ip || "—",
          powerState: machine.powerStatus || machine.metadata?.powerState || "Unknown"
        },
        associatedDpuMachineIds: asArray(machine.dpuMachineIds || machine.associatedDpuMachineIds),
        lastSeenAt: machine.health?.observedAt || machine.health?.observed_at || machine.lastSeenAt || null,
        updatedAt: machine.updated || machine.updatedAt || null
      };
    });

    const adaptedSites = sites.map((site) => {
      const id = identifier(site);
      const siteMachines = adaptedMachines.filter((machine) => machine.siteId === id);
      const capabilities = site.capabilities || site.config || {};
      return {
        id,
        infrastructureProviderId: site.infrastructureProviderId || "",
        name: site.displayName || site.name || id,
        description: site.description || "",
        status: statusName(site.status),
        isOnline: typeof site.isOnline === "boolean" ? site.isOnline : null,
        location: {
          city: site.location?.city || "—",
          region: site.location?.region || site.location?.state || "—",
          country: site.location?.country || "—"
        },
        capabilities: {
          nativeNetworking: optionalBoolean(capabilities, "nativeNetworking"),
          networkSecurityGroup: optionalBoolean(capabilities, "networkSecurityGroup"),
          nvLinkPartition: optionalBoolean(capabilities, "nvLinkPartition"),
          flow: optionalBoolean(capabilities, "flow"),
          imageBasedOperatingSystem: optionalBoolean(capabilities, "imageBasedOperatingSystem"),
          vpcSlaac: optionalBoolean(capabilities, "vpcSlaac"),
          dpsPowerManagement: optionalBoolean(capabilities, "dpsPowerManagement")
        },
        machineStats: {
          total: siteMachines.length,
          ready: siteMachines.filter((machine) => machine.status === "Ready").length,
          allocated: siteMachines.filter((machine) => machine.allocationStatus === "Allocated").length,
          provisioning: siteMachines.filter((machine) => /pending|provision/i.test(machine.status)).length,
          attention: siteMachines.filter((machine) => machine.health.status === "Degraded").length,
          unknownHealth: siteMachines.filter((machine) => machine.health.status === "Unknown").length
        },
        agentVersion: site.siteAgentVersion || site.agentVersion || "—",
        lastSeenAt: site.lastSeenAt || null,
        updatedAt: site.updated || site.updatedAt || null
      };
    });

    const adaptedRacks = racks.map((rack) => {
      const id = identifier(rack);
      const siteId = rack.siteId || identifier(rack.site);
      const rackMachines = adaptedMachines.filter((machine) => (!siteId || !machine.siteId || machine.siteId === siteId)
        && (machine.placementInRack.rackId === id || machine.placementInRack.rackName === rack.name));
      const allocated = rackMachines.filter((machine) => machine.allocationStatus === "Allocated").length;
      return {
        id,
        siteId,
        name: rack.name || rack.externalId || id,
        status: statusName(rack.status, "Unknown"),
        nodeCount: rackMachines.length,
        componentCount: asArray(rack.components).length,
        utilization: rackMachines.length ? Math.round((allocated / rackMachines.length) * 100) : 0,
        attention: rackMachines.filter((machine) => machine.health.status === "Degraded").length,
        unknownHealth: rackMachines.filter((machine) => machine.health.status === "Unknown").length
      };
    });

    const adaptedInstances = instances.map((instance) => adaptInstance(instance, { allocations: raw.allocations }));
    const adaptedAllocations = asArray(raw.allocations).map((allocation) => adaptAllocation(allocation, {
      instances,
      loadWarnings: raw.loadWarnings
    }));
    const instanceTypes = asArray(raw.instanceTypes).map((instanceType) => adaptInstanceType(instanceType, {
      machines: adaptedMachines,
      loadWarnings: raw.loadWarnings
    }));

    const tenantAccounts = asArray(raw.tenantAccounts).map((account) => adaptTenantAccount(account, {
      allocations: adaptedAllocations,
      loadWarnings: raw.loadWarnings
    }));

    const currentTenant = adaptCurrentTenant(raw.currentTenant);
    const currentProvider = adaptCurrentProvider(raw.currentProvider);
    const serviceAccount = adaptServiceAccount(raw.serviceAccount);
    const tenantStats = adaptTenantStats(raw.tenantStats ?? raw.currentTenantStats);

    return {
      generatedAt,
      loadWarnings: asArray(raw.loadWarnings),
      serviceAccount,
      currentProvider,
      currentTenant,
      tenantStats,
      authorization: adaptAuthorization(raw.authorization),
      context: {
        ...(raw.context && typeof raw.context === "object" && !Array.isArray(raw.context) ? raw.context : {}),
        serviceAccount,
        providerId: currentProvider?.id || serviceAccount?.infrastructureProviderId || "",
        infrastructureProviderId: currentProvider?.id || serviceAccount?.infrastructureProviderId || "",
        tenantId: currentTenant?.id || serviceAccount?.tenantId || "",
        hasProviderContext: Boolean(currentProvider),
        hasTenantContext: Boolean(currentTenant)
      },
      sites: adaptedSites,
      racks: adaptedRacks,
      instanceTypes,
      machines: adaptedMachines,
      tenantAccounts,
      allocations: adaptedAllocations,
      ipBlocks: asArray(raw.ipBlocks).map(adaptIPBlock),
      vpcs: asArray(raw.vpcs),
      subnets: asArray(raw.subnets).map((subnet) => ({ ...subnet, prefix: subnet.prefix || subnet.ipv4Prefix || "—" })),
      instances: adaptedInstances,
      taskRuns: asArray(raw.taskRuns).map(adaptTaskRun),
      kubernetesComponents: [],
      repairs: adaptedMachines.filter((machine) => machine.health.status === "Degraded" || machine.health.alertCount > 0).map((machine) => ({
        id: `health-${machine.id}`,
        machineId: machine.id,
        siteId: machine.siteId,
        instanceId: machine.instanceId,
        summary: machine.health.summary,
        healthStatus: machine.health.status,
        alertCount: machine.health.alertCount,
        observedAt: machine.lastSeenAt
      })),
      operatingSystems: asArray(raw.operatingSystems).map((os) => ({
        id: identifier(os),
        infrastructureProviderId: os.infrastructureProviderId || "",
        tenantId: os.tenantId || "",
        siteIds: associatedSiteIds(os),
        name: os.name || identifier(os),
        description: os.description || "",
        type: os.type || "Not returned",
        allowOverride: optionalBoolean(os, "allowOverride"),
        status: statusName(os.status),
        isActive: typeof os.isActive === "boolean" ? os.isActive : null,
        siteCount: associatedSiteIds(os).length,
        ipxeTemplateId: os.ipxeTemplateId || os.ipxeTemplate?.id || "—",
        createdAt: createdAt(os),
        updatedAt: os.updated || os.updatedAt || null
      })),
      sshKeyGroups: asArray(raw.sshKeyGroups).map((group) => ({
        ...group,
        id: identifier(group),
        siteIds: associatedSiteIds(group),
        name: group.name || identifier(group),
        status: statusName(group.status),
        keyCount: asArray(group.sshKeys).length,
        siteCount: associatedSiteIds(group).length
      })),
      credentials: [],
      activity: asArray(raw.activity).map((event) => ({
        id: identifier(event),
        siteId: event.siteId || identifier(event.site) || queryParam(event.queryParams, "siteId"),
        kind: Number(event.statusCode) >= 400 ? "warning" : "success",
        title: `${event.method || "API"} ${event.endpoint || "NICo operation"}`,
        detail: event.statusMessage || `${event.statusCode || ""}`,
        occurredAt: event.timestamp || createdAt(event)
      }))
    };
  }

  function workloadPlane(namespace) {
    if (namespace === "nico-system") return "NICo Core";
    if (["nico-rest", "flow"].includes(namespace)) return "REST & Workflow";
    if (namespace === "temporal") return "Temporal";
    if (["postgres", "vault", "cert-manager", "external-secrets"].includes(namespace)) return "Data & Security";
    if (["metallb-system", "kube-system", "local-path-storage"].includes(namespace)) return "Cluster Networking";
    if (namespace.includes("dpf")) return "DOCA Platform";
    return "Kubernetes";
  }

  function selectorMatches(selector, labels = {}) {
    const matchLabels = selector?.matchLabels || {};
    const expressions = asArray(selector?.matchExpressions);
    if (!Object.keys(matchLabels).length && !expressions.length) return false;
    if (!Object.entries(matchLabels).every(([key, value]) => labels[key] === value)) return false;
    return expressions.every((expression) => {
      const present = Object.prototype.hasOwnProperty.call(labels, expression.key);
      const values = asArray(expression.values);
      if (expression.operator === "In") return present && values.includes(labels[expression.key]);
      if (expression.operator === "NotIn") return !present || !values.includes(labels[expression.key]);
      if (expression.operator === "Exists") return present;
      if (expression.operator === "DoesNotExist") return !present;
      return false;
    });
  }

  const workloadKey = (resource) => `${resource.metadata?.namespace || "default"}\u0000${resource.kind}\u0000${resource.metadata?.name || ""}`;

  function adaptKubernetesWorkloads(workloads, now = Date.now(), options = {}) {
    const podsAvailable = options.podsAvailable !== false;
    const pods = workloads.filter((resource) => resource.kind === "Pod");
    const controllers = workloads.filter((resource) => resource.kind !== "Pod");
    const podsByController = new Map(controllers.map((resource) => [workloadKey(resource), []]));
    pods.forEach((pod) => {
      const namespace = pod.metadata?.namespace || "default";
      const owner = asArray(pod.metadata?.ownerReferences).find((reference) => reference.controller) || asArray(pod.metadata?.ownerReferences)[0];
      const direct = owner ? controllers.filter((resource) => {
        if ((resource.metadata?.namespace || "default") !== namespace) return false;
        if (resource.kind !== owner.kind || resource.metadata?.name !== owner.name) return false;
        return !owner.uid || !resource.metadata?.uid || owner.uid === resource.metadata.uid;
      }) : [];
      const candidates = direct.length ? direct : controllers.filter((resource) => (resource.metadata?.namespace || "default") === namespace
        && selectorMatches(resource.spec?.selector, pod.metadata?.labels));
      if (candidates.length === 1) podsByController.get(workloadKey(candidates[0])).push(pod);
    });

    return controllers.map((resource) => {
      const metadata = resource.metadata || {};
      const status = resource.status || {};
      const namespace = metadata.namespace || "default";
      const matchingPods = podsByController.get(workloadKey(resource));
      const desired = Number(resource.kind === "DaemonSet" ? status.desiredNumberScheduled : resource.kind === "Job" ? resource.spec?.completions ?? 1 : resource.spec?.replicas ?? 0) || 0;
      const ready = Number(resource.kind === "DaemonSet" ? status.numberReady : resource.kind === "Job" ? status.succeeded ?? 0 : status.readyReplicas ?? 0) || 0;
      const failed = Number(resource.kind === "Job" ? status.failed ?? 0 : 0) || 0;
      const progressing = !failed && ready < desired;
      const creation = metadata.creationTimestamp ? new Date(metadata.creationTimestamp) : null;
      const ageSeconds = creation && !Number.isNaN(creation.getTime()) ? Math.max(0, Math.floor((now - creation.getTime()) / 1000)) : null;
      const age = ageSeconds === null ? "—" : ageSeconds >= 86400 ? `${Math.floor(ageSeconds / 86400)}d` : ageSeconds >= 3600 ? `${Math.floor(ageSeconds / 3600)}h` : `${Math.floor(ageSeconds / 60)}m`;
      return {
        id: `${namespace}-${resource.kind.toLowerCase()}-${metadata.name}`,
        name: metadata.name || "unknown",
        plane: workloadPlane(namespace),
        namespace,
        kind: resource.kind,
        ready,
        desired,
        state: failed ? "Degraded" : resource.kind === "Job" && ready >= desired ? "Completed" : progressing ? "Progressing" : "Healthy",
        restarts: podsAvailable
          ? matchingPods.reduce((sum, pod) => sum + asArray(pod.status?.containerStatuses).reduce((podSum, container) => podSum + (Number(container.restartCount) || 0), 0), 0)
          : null,
        version: metadata.labels?.["app.kubernetes.io/version"] || metadata.labels?.version || "—",
        age,
        lastEvent: failed ? `${failed} failed execution(s)` : `${ready} of ${desired} ready`
      };
    });
  }

  return Object.freeze({
    adaptNICoResources,
    adaptCurrentTenant,
    adaptTenantStats,
    adaptTenantAccount,
    adaptAllocation,
    adaptIPBlock,
    adaptInstanceType,
    adaptMachineInstanceTypes,
    adaptInstance,
    adaptStatusHistory,
    adaptTaskRun,
    adaptKubernetesWorkloads,
    workloadPlane
  });
});
