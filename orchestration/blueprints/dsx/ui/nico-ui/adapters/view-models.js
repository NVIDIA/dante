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
  const prefixCIDR = (address, prefixLength) => {
    if (address === undefined || address === null || address === "") return null;
    const normalized = String(address);
    if (normalized.includes("/") || prefixLength === undefined || prefixLength === null) return normalized;
    return `${normalized}/${prefixLength}`;
  };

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

  function adaptExpectedMachine(expectedMachine) {
    const value = expectedMachine && typeof expectedMachine === "object" && !Array.isArray(expectedMachine)
      ? expectedMachine : {};
    const id = identifier(value);
    return {
      id,
      name: value.name || id,
      description: value.description ?? "",
      siteId: value.siteId || identifier(value.site),
      bmcMacAddress: value.bmcMacAddress || "",
      bmcIpAddress: value.bmcIpAddress ?? null,
      chassisSerialNumber: value.chassisSerialNumber || "",
      fallbackDPUSerialNumbers: stringArray(value.fallbackDPUSerialNumbers),
      rackId: value.rackId || null,
      skuId: value.skuId || identifier(value.sku) || null,
      machineId: value.machineId || identifier(value.machine) || null,
      manufacturer: value.manufacturer ?? null,
      model: value.model ?? null,
      slotId: optionalNumber(value.slotId),
      trayIdx: optionalNumber(value.trayIdx),
      hostId: optionalNumber(value.hostId),
      isDpfEnabled: optionalBoolean(value, "isDpfEnabled"),
      labels: value.labels && typeof value.labels === "object" && !Array.isArray(value.labels)
        ? { ...value.labels } : {},
      ...(hasOwn(value, "status") ? { status: statusName(value.status) } : {}),
      ...(hasOwn(value, "statusHistory") ? { statusHistory: adaptStatusHistory(value.statusHistory) } : {}),
      createdAt: createdAt(value),
      updatedAt: value.updated || value.updatedAt || null
    };
  }

  function adaptNetworkSecurityGroup(group) {
    const value = group && typeof group === "object" && !Array.isArray(group) ? group : {};
    return {
      ...value,
      id: identifier(value),
      name: value.name || identifier(value),
      siteId: hasOwn(value, "siteId") ? value.siteId : identifier(value.site) || undefined,
      tenantId: hasOwn(value, "tenantId") ? value.tenantId : identifier(value.tenant) || undefined,
      status: statusName(value.status),
      statusHistory: adaptStatusHistory(value.statusHistory),
      createdAt: createdAt(value),
      updatedAt: value.updated || value.updatedAt || null
    };
  }

  const uniqueIdentifiers = (values) => [...new Set(values.filter(Boolean))];

  function collectionComplete(options, resource) {
    return options !== undefined
      && !asArray(options.loadWarnings).some((warning) => warning?.resource === resource);
  }

  function reconciliationLifecycle(status) {
    const normalizedStatus = String(status || "").trim().toLowerCase();
    const isReady = normalizedStatus === "ready";
    const isError = normalizedStatus === "error";
    return {
      isReady,
      isError,
      isDeleting: normalizedStatus === "deleting",
      isSettled: isReady || isError,
      shouldPoll: !isReady && !isError
    };
  }

  function relatedVPCInstanceIds(vpcId, instances, subnetIds = [], vpcPrefixIds = []) {
    const subnetSet = new Set(subnetIds);
    const prefixSet = new Set(vpcPrefixIds);
    return uniqueIdentifiers(asArray(instances).filter((instance) => (
      instance?.vpcId === vpcId
      || asArray(instance?.secondaryVpcIds).includes(vpcId)
      || asArray(instance?.interfaces).some((networkInterface) => (
        networkInterface?.vpcId === vpcId
        || subnetSet.has(networkInterface?.subnetId)
        || prefixSet.has(networkInterface?.vpcPrefixId)
      ))
    )).map(identifier));
  }

  function adaptVPC(vpc, options = {}) {
    const value = vpc && typeof vpc === "object" && !Array.isArray(vpc) ? vpc : {};
    const id = identifier(value);
    const status = statusName(value.status);
    const subnetsAvailable = options.subnets !== undefined;
    const prefixesAvailable = options.vpcPrefixes !== undefined;
    const instancesAvailable = options.instances !== undefined;
    const relatedSubnetIds = uniqueIdentifiers(asArray(options.subnets)
      .filter((subnet) => subnet?.vpcId === id)
      .map(identifier));
    const relatedVpcPrefixIds = uniqueIdentifiers(asArray(options.vpcPrefixes)
      .filter((prefix) => prefix?.vpcId === id)
      .map(identifier));
    const relatedInstanceIds = relatedVPCInstanceIds(id, options.instances, relatedSubnetIds, relatedVpcPrefixIds);
    return {
      ...value,
      id,
      name: value.name || id,
      siteId: hasOwn(value, "siteId") ? value.siteId : identifier(value.site) || undefined,
      ...(hasOwn(value, "labels") ? {
        labels: value.labels && typeof value.labels === "object" && !Array.isArray(value.labels)
          ? { ...value.labels }
          : value.labels
      } : {}),
      ...(hasOwn(value, "networkSecurityGroupPropagationDetails") && value.networkSecurityGroupPropagationDetails && typeof value.networkSecurityGroupPropagationDetails === "object" ? {
        networkSecurityGroupPropagationDetails: { ...value.networkSecurityGroupPropagationDetails }
      } : {}),
      status,
      statusHistory: adaptStatusHistory(value.statusHistory),
      statusHistoryAvailable: hasOwn(value, "statusHistory"),
      lifecycle: reconciliationLifecycle(status),
      relatedSubnetIds,
      subnetCount: subnetsAvailable ? relatedSubnetIds.length : null,
      subnetCollectionComplete: subnetsAvailable && collectionComplete(options, "subnets"),
      relatedVpcPrefixIds,
      vpcPrefixCount: prefixesAvailable ? relatedVpcPrefixIds.length : null,
      vpcPrefixCollectionComplete: prefixesAvailable && collectionComplete(options, "vpcPrefixes"),
      relatedInstanceIds,
      instanceCount: instancesAvailable ? relatedInstanceIds.length : null,
      instanceCollectionComplete: instancesAvailable && collectionComplete(options, "instances"),
      deprecations: adaptDeprecations(value.deprecations),
      createdAt: createdAt(value),
      updatedAt: value.updated || value.updatedAt || null
    };
  }

  function adaptSubnet(subnet, options = {}) {
    const value = subnet && typeof subnet === "object" && !Array.isArray(subnet) ? subnet : {};
    const id = identifier(value);
    const status = statusName(value.status);
    const instancesAvailable = options.instances !== undefined;
    const vpc = asArray(options.vpcs).find((candidate) => identifier(candidate) === value.vpcId);
    const relatedInterfaces = asArray(options.instances).flatMap((instance) => asArray(instance?.interfaces)
      .filter((networkInterface) => networkInterface?.subnetId === id)
      .map((networkInterface) => ({ instanceId: identifier(instance), interfaceId: identifier(networkInterface) })));
    const relatedInstanceIds = uniqueIdentifiers(relatedInterfaces.map((association) => association.instanceId));
    const relatedInterfaceIds = uniqueIdentifiers(relatedInterfaces.map((association) => association.interfaceId));
    return {
      ...value,
      id,
      name: value.name || id,
      siteId: hasOwn(value, "siteId") ? value.siteId : identifier(value.site) || vpc?.siteId || undefined,
      tenantId: hasOwn(value, "tenantId") ? value.tenantId : vpc?.tenantId,
      prefix: prefixCIDR(hasOwn(value, "prefix") ? value.prefix : value.ipv4Prefix ?? value.ipv6Prefix, value.prefixLength),
      status,
      statusHistory: adaptStatusHistory(value.statusHistory),
      statusHistoryAvailable: hasOwn(value, "statusHistory"),
      lifecycle: reconciliationLifecycle(status),
      relatedInterfaceIds,
      interfaceCount: instancesAvailable ? relatedInterfaces.length : null,
      relatedInstanceIds,
      instanceCount: instancesAvailable ? relatedInstanceIds.length : null,
      instanceCollectionComplete: instancesAvailable && collectionComplete(options, "instances"),
      deprecations: adaptDeprecations(value.deprecations),
      createdAt: createdAt(value),
      updatedAt: value.updated || value.updatedAt || null
    };
  }

  function adaptVPCPrefix(vpcPrefix, options = {}) {
    const value = vpcPrefix && typeof vpcPrefix === "object" && !Array.isArray(vpcPrefix) ? vpcPrefix : {};
    const id = identifier(value);
    const status = statusName(value.status);
    const instancesAvailable = options.instances !== undefined;
    const vpc = asArray(options.vpcs).find((candidate) => identifier(candidate) === value.vpcId);
    const relatedInterfaces = asArray(options.instances).flatMap((instance) => asArray(instance?.interfaces)
      .filter((networkInterface) => networkInterface?.vpcPrefixId === id)
      .map((networkInterface) => ({ instanceId: identifier(instance), interfaceId: identifier(networkInterface) })));
    const relatedInstanceIds = uniqueIdentifiers(relatedInterfaces.map((association) => association.instanceId));
    const relatedInterfaceIds = uniqueIdentifiers(relatedInterfaces.map((association) => association.interfaceId));
    return {
      ...value,
      id,
      name: value.name || id,
      siteId: hasOwn(value, "siteId") ? value.siteId : identifier(value.site) || vpc?.siteId || undefined,
      tenantId: hasOwn(value, "tenantId") ? value.tenantId : vpc?.tenantId,
      prefix: prefixCIDR(value.prefix, value.prefixLength),
      ...(hasOwn(value, "usageStats") && value.usageStats && typeof value.usageStats === "object" ? {
        usageStats: { ...value.usageStats }
      } : {}),
      status,
      statusHistory: adaptStatusHistory(value.statusHistory),
      statusHistoryAvailable: hasOwn(value, "statusHistory"),
      lifecycle: reconciliationLifecycle(status),
      relatedInterfaceIds,
      interfaceCount: instancesAvailable ? relatedInterfaces.length : null,
      relatedInstanceIds,
      instanceCount: instancesAvailable ? relatedInstanceIds.length : null,
      instanceCollectionComplete: instancesAvailable && collectionComplete(options, "instances"),
      deprecations: adaptDeprecations(value.deprecations),
      createdAt: createdAt(value),
      updatedAt: value.updated || value.updatedAt || null
    };
  }

  function adaptInfiniBandPartition(partition, options = {}) {
    const value = partition && typeof partition === "object" && !Array.isArray(partition) ? partition : {};
    const id = identifier(value);
    const status = statusName(value.status);
    const instancesAvailable = options.instances !== undefined;
    const relatedInterfaces = asArray(options.instances).flatMap((instance) => asArray(instance?.infinibandInterfaces)
      .filter((networkInterface) => networkInterface?.partitionId === id)
      .map((networkInterface) => ({ instanceId: identifier(instance), interfaceId: identifier(networkInterface) })));
    const relatedInstanceIds = uniqueIdentifiers(relatedInterfaces.map((association) => association.instanceId));
    const relatedInterfaceIds = uniqueIdentifiers(relatedInterfaces.map((association) => association.interfaceId));
    return {
      ...value,
      id,
      name: value.name || id,
      siteId: hasOwn(value, "siteId") ? value.siteId : identifier(value.site) || undefined,
      ...(hasOwn(value, "labels") ? {
        labels: value.labels && typeof value.labels === "object" && !Array.isArray(value.labels)
          ? { ...value.labels }
          : value.labels
      } : {}),
      status,
      statusHistory: adaptStatusHistory(value.statusHistory),
      statusHistoryAvailable: hasOwn(value, "statusHistory"),
      lifecycle: reconciliationLifecycle(status),
      relatedInterfaceIds,
      interfaceCount: instancesAvailable ? relatedInterfaces.length : null,
      relatedInstanceIds,
      instanceCount: instancesAvailable ? relatedInstanceIds.length : null,
      instanceCollectionComplete: instancesAvailable && collectionComplete(options, "instances"),
      deprecations: adaptDeprecations(value.deprecations),
      createdAt: createdAt(value),
      updatedAt: value.updated || value.updatedAt || null
    };
  }

  function adaptNVLinkLogicalPartition(partition, options = {}) {
    const value = partition && typeof partition === "object" && !Array.isArray(partition) ? partition : {};
    const preservedAssociations = options.associationPartition && typeof options.associationPartition === "object"
      && !Array.isArray(options.associationPartition) ? options.associationPartition : null;
    const id = identifier(value);
    const status = statusName(value.status);
    const embeddedInterfacesAvailable = hasOwn(value, "nvLinkInterfaces") || hasOwn(preservedAssociations, "nvLinkInterfaces");
    const embeddedVpcsAvailable = hasOwn(value, "vpcs") || hasOwn(preservedAssociations, "vpcs");
    const embeddedInterfacesComplete = embeddedInterfacesAvailable && (options.embeddedAssociationsComplete === true
      || preservedAssociations?.instanceCollectionComplete === true);
    const embeddedVpcsComplete = embeddedVpcsAvailable && (options.embeddedAssociationsComplete === true
      || preservedAssociations?.vpcCollectionComplete === true);
    const embeddedInterfaceValues = [
      ...asArray(preservedAssociations?.nvLinkInterfaces),
      ...asArray(value.nvLinkInterfaces)
    ];
    const embeddedVpcValues = [
      ...asArray(preservedAssociations?.vpcs),
      ...asArray(value.vpcs)
    ];
    const instancesAvailable = embeddedInterfacesAvailable || options.instances !== undefined;
    const vpcsAvailable = embeddedVpcsAvailable || options.vpcs !== undefined;
    const instanceInterfaces = asArray(options.instances).flatMap((instance) => asArray(instance?.nvLinkInterfaces)
      .filter((networkInterface) => networkInterface?.nvLinkLogicalPartitionId === id)
      .map((networkInterface) => ({
        instanceId: identifier(instance),
        interfaceId: identifier(networkInterface),
        domainId: networkInterface?.nvLinkDomainId || ""
      })));
    const embeddedInterfaces = embeddedInterfaceValues
      .filter((networkInterface) => !networkInterface?.nvLinkLogicalPartitionId || networkInterface.nvLinkLogicalPartitionId === id)
      .map((networkInterface) => ({
        instanceId: networkInterface?.instanceId || identifier(networkInterface?.instance),
        interfaceId: identifier(networkInterface),
        domainId: networkInterface?.nvLinkDomainId || ""
      }));
    const interfaceAssociations = new Map();
    [...instanceInterfaces, ...embeddedInterfaces].forEach((association, index) => {
      const key = association.interfaceId || `${association.instanceId}\u0000${index}`;
      const previous = interfaceAssociations.get(key) || {};
      interfaceAssociations.set(key, {
        ...previous,
        ...association,
        domainId: association.domainId || previous.domainId || ""
      });
    });
    const relatedInterfaces = [...interfaceAssociations.values()];
    const explicitInstanceIds = uniqueIdentifiers(relatedInterfaces.map((association) => association.instanceId));
    const relatedVpcIds = uniqueIdentifiers([
      ...asArray(options.vpcs).filter((vpc) => vpc?.nvLinkLogicalPartitionId === id).map(identifier),
      ...embeddedVpcValues.map(identifier)
    ]);
    const relatedVpcIdSet = new Set(relatedVpcIds);
    const defaultVpcInstanceIds = uniqueIdentifiers(asArray(options.instances)
      .filter((instance) => relatedVpcIdSet.has(instance?.vpcId))
      .map(identifier));
    const relatedInstanceIds = uniqueIdentifiers([...explicitInstanceIds, ...defaultVpcInstanceIds]);
    return {
      ...value,
      id,
      name: value.name || id,
      siteId: hasOwn(value, "siteId") ? value.siteId : identifier(value.site) || undefined,
      ...(hasOwn(value, "nvLinkLogicalPartitionStats") && value.nvLinkLogicalPartitionStats && typeof value.nvLinkLogicalPartitionStats === "object" ? {
        nvLinkLogicalPartitionStats: { ...value.nvLinkLogicalPartitionStats }
      } : {}),
      ...(hasOwn(value, "stats") && value.stats && typeof value.stats === "object" ? { stats: { ...value.stats } } : {}),
      status,
      statusHistory: adaptStatusHistory(value.statusHistory),
      statusHistoryAvailable: hasOwn(value, "statusHistory"),
      lifecycle: reconciliationLifecycle(status),
      ...(embeddedInterfacesAvailable ? {
        nvLinkInterfaces: [...new Map(embeddedInterfaceValues.map((networkInterface, index) => [
          identifier(networkInterface) || `interface-${index}`,
          { ...networkInterface }
        ])).values()]
      } : {}),
      ...(embeddedVpcsAvailable ? {
        vpcs: [...new Map(embeddedVpcValues.map((vpc, index) => [identifier(vpc) || `vpc-${index}`, { ...vpc }])).values()]
      } : {}),
      relatedInterfaceIds: uniqueIdentifiers(relatedInterfaces.map((association) => association.interfaceId)),
      interfaceCount: instancesAvailable ? relatedInterfaces.length : null,
      relatedNVLinkDomainIds: uniqueIdentifiers(relatedInterfaces.map((association) => association.domainId)),
      explicitInstanceIds,
      defaultVpcInstanceIds,
      relatedInstanceIds,
      instanceCount: instancesAvailable ? relatedInstanceIds.length : null,
      instanceCollectionComplete: embeddedInterfacesComplete
        || (options.instances !== undefined && collectionComplete(options, "instances")),
      relatedVpcIds,
      vpcCount: vpcsAvailable ? relatedVpcIds.length : null,
      vpcCollectionComplete: embeddedVpcsComplete
        || (options.vpcs !== undefined && collectionComplete(options, "vpcs")),
      deprecations: adaptDeprecations(value.deprecations),
      createdAt: createdAt(value),
      updatedAt: value.updated || value.updatedAt || null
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
      .map((association) => association?.siteId || identifier(association?.site || association))
      .filter(Boolean);
  }

  function adaptOperatingSystemSiteAssociation(association) {
    const value = association && typeof association === "object" && !Array.isArray(association)
      ? association : {};
    return {
      siteId: value.siteId || identifier(value.site) || identifier(value),
      siteName: value.site?.name || value.site?.displayName || "",
      status: statusName(value.status),
      version: value.version ?? null,
      createdAt: createdAt(value),
      updatedAt: value.updated || value.updatedAt || null
    };
  }

  function adaptOperatingSystem(operatingSystem) {
    const value = operatingSystem && typeof operatingSystem === "object" && !Array.isArray(operatingSystem)
      ? operatingSystem : {};
    const siteAssociations = asArray(value.siteAssociations).map(adaptOperatingSystemSiteAssociation);
    const siteIds = uniqueIdentifiers([
      ...stringArray(value.siteIds),
      ...associatedSiteIds(value),
      ...siteAssociations.map((association) => association.siteId)
    ]);
    return {
      id: identifier(value),
      infrastructureProviderId: value.infrastructureProviderId || "",
      tenantId: value.tenantId || "",
      siteIds,
      name: value.name || identifier(value),
      description: value.description ?? "",
      type: value.type || "Not returned",
      ipxeTemplateId: value.ipxeTemplateId || value.ipxeTemplate?.id || "—",
      isCloudInit: optionalBoolean(value, "isCloudInit"),
      phoneHomeEnabled: optionalBoolean(value, "phoneHomeEnabled"),
      allowOverride: optionalBoolean(value, "allowOverride"),
      enableBlockStorage: optionalBoolean(value, "enableBlockStorage"),
      status: statusName(value.status),
      statusHistory: adaptStatusHistory(value.statusHistory),
      isActive: optionalBoolean(value, "isActive"),
      deactivationNote: value.deactivationNote ?? null,
      siteAssociations,
      siteCount: siteIds.length,
      createdAt: createdAt(value),
      updatedAt: value.updated || value.updatedAt || null
    };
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
    // Native NICo aggregate reports are healthy when their alert list is empty.
    // An absent or incomplete report must remain unknown.
    // NICo REST can serialize empty slices in an aggregate host report as null.
    const aggregate = health.source === "aggregate-host-health";
    const nativeReport = typeof health.source === "string" && health.source.trim()
      && (Array.isArray(health.alerts) || (aggregate && health.alerts === null))
      && (Array.isArray(health.successes) || (aggregate && health.successes === null));
    let status = "Unknown";
    if (alerts.length || ["unhealthy", "notready", "not ready", "degraded", "error", "failed"].includes(overall)) {
      status = "Degraded";
    } else if (["healthy", "ready"].includes(overall) || successes.length || (!overall && nativeReport)) {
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
      gpuGuid: networkInterface?.gpuGuid ?? null,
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
      machineCapabilitiesAvailable: hasOwn(instanceType, "machineCapabilities"),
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
        hostname: machine.hostname || "",
        controllerMachineType: machine.controllerMachineType ?? null,
        hwSkuDeviceType: machine.hwSkuDeviceType ?? null,
        siteId: machineSiteId,
        instanceTypeId: machine.instanceTypeId || machine.machineInstanceTypes?.[0]?.instanceTypeId || "",
        instanceId,
        tenantId,
        allocationStatus: allocated ? "Allocated" : "Unallocated",
        isUsableByTenant: typeof machine.isUsableByTenant === "boolean" ? machine.isUsableByTenant : null,
        machineCapabilitiesAvailable: hasOwn(machine, "machineCapabilities"),
        machineCapabilities: asArray(machine.machineCapabilities).map((capability) => ({
          ...capability,
          inactiveDevices: asArray(capability?.inactiveDevices)
            .map(Number)
            .filter((device) => Number.isInteger(device) && device >= 0)
        })),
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
          powerState: machine.powerState || machine.powerStatus || machine.metadata?.powerState || "Unknown",
          firmwareVersion: machine.firmwareVersion || machine.metadata?.firmwareVersion || null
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
        tenantAssociated: hasOwn(site, "isSerialConsoleSSHKeysEnabled"),
        isSerialConsoleSSHKeysEnabled: optionalBoolean(site, "isSerialConsoleSSHKeysEnabled"),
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
        status: statusName(rack.operationStatus || rack.status, "Unknown"),
        nodeCount: rackMachines.length,
        componentCount: asArray(rack.components).length,
        powerState: rack.powerState || null,
        operationStatus: rack.operationStatus || null,
        firmwareVersion: rack.firmwareVersion || null,
        utilization: rackMachines.length ? Math.round((allocated / rackMachines.length) * 100) : 0,
        attention: rackMachines.filter((machine) => machine.health.status === "Degraded").length,
        unknownHealth: rackMachines.filter((machine) => machine.health.status === "Unknown").length
      };
    });

    const adaptedInstances = instances.map((instance) => adaptInstance(instance, { allocations: raw.allocations }));
    const associationInstances = hasOwn(raw, "instances") ? adaptedInstances : undefined;
    const adaptedVPCs = asArray(raw.vpcs).map((vpc) => adaptVPC(vpc, {
      subnets: hasOwn(raw, "subnets") ? raw.subnets : undefined,
      vpcPrefixes: hasOwn(raw, "vpcPrefixes") ? raw.vpcPrefixes : undefined,
      instances: associationInstances,
      loadWarnings: raw.loadWarnings
    }));
    const associationVPCs = hasOwn(raw, "vpcs") ? adaptedVPCs : undefined;
    const adaptedSubnets = asArray(raw.subnets).map((subnet) => adaptSubnet(subnet, {
      vpcs: associationVPCs,
      instances: associationInstances,
      loadWarnings: raw.loadWarnings
    }));
    const adaptedVPCPrefixes = asArray(raw.vpcPrefixes).map((vpcPrefix) => adaptVPCPrefix(vpcPrefix, {
      vpcs: associationVPCs,
      instances: associationInstances,
      loadWarnings: raw.loadWarnings
    }));
    const adaptedInfiniBandPartitions = asArray(raw.infinibandPartitions).map((partition) => adaptInfiniBandPartition(partition, {
      instances: associationInstances,
      loadWarnings: raw.loadWarnings
    }));
    const adaptedNVLinkLogicalPartitions = asArray(raw.nvLinkLogicalPartitions).map((partition) => adaptNVLinkLogicalPartition(partition, {
      vpcs: associationVPCs,
      instances: associationInstances,
      // The collection handler uses TotalLimit for these embedded associations;
      // detail requests use the API's default page and may be capped.
      embeddedAssociationsComplete: true,
      loadWarnings: raw.loadWarnings
    }));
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
      activityDeferred: raw.activityDeferred === true,
      activityLoading: raw.activityDeferred === true,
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
      trays: asArray(raw.trays).map((tray) => ({
        id: identifier(tray), siteId: tray.siteId || identifier(tray.site),
        name: tray.name || identifier(tray), rackId: tray.rackId || tray.position?.rackId || "",
        machineId: tray.machineId || null, serialNumber: tray.serialNumber || "",
        type: tray.type || "", firmwareVersion: tray.firmwareVersion || null,
        powerState: tray.powerState || null, operationStatus: tray.operationStatus || tray.status || null
      })),
      instanceTypes,
      expectedMachines: asArray(raw.expectedMachines).map(adaptExpectedMachine),
      machines: adaptedMachines,
      tenantAccounts,
      allocations: adaptedAllocations,
      ipBlocks: asArray(raw.ipBlocks).map(adaptIPBlock),
      networkSecurityGroups: asArray(raw.networkSecurityGroups).map(adaptNetworkSecurityGroup),
      vpcs: adaptedVPCs,
      subnets: adaptedSubnets,
      vpcPrefixes: adaptedVPCPrefixes,
      infinibandPartitions: adaptedInfiniBandPartitions,
      nvLinkLogicalPartitions: adaptedNVLinkLogicalPartitions,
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
      operatingSystems: asArray(raw.operatingSystems).map(adaptOperatingSystem),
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
    adaptExpectedMachine,
    adaptOperatingSystem,
    adaptNetworkSecurityGroup,
    adaptVPC,
    adaptSubnet,
    adaptVPCPrefix,
    adaptInfiniBandPartition,
    adaptNVLinkLogicalPartition,
    adaptInstanceType,
    adaptMachineInstanceTypes,
    adaptInstance,
    adaptInfiniBandInterface,
    adaptNVLinkInterface,
    adaptStatusHistory,
    adaptTaskRun,
    adaptKubernetesWorkloads,
    workloadPlane
  });
});
