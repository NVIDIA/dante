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
          imageBasedOperatingSystem: optionalBoolean(capabilities, "imageBasedOperatingSystem")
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

    const adaptedInstances = instances.map((instance) => ({
      id: identifier(instance),
      name: instance.name || identifier(instance),
      tenantId: instance.tenantId || "",
      siteId: instance.siteId || "",
      machineId: instance.machineId || instance.machine?.id || null,
      instanceTypeId: instance.instanceTypeId || "",
      vpcId: instance.vpcId || "",
      operatingSystemId: instance.operatingSystemId || "",
      status: statusName(instance.status),
      interfaces: asArray(instance.interfaces).map((networkInterface) => ({
        subnetId: networkInterface.subnetId || networkInterface.subnet?.id || "",
        address: networkInterface.ipAddress || networkInterface.address || asArray(networkInterface.ipAddresses)[0] || "Not returned"
      })),
      createdAt: createdAt(instance)
    }));

    const instanceTypes = asArray(raw.instanceTypes).map((instanceType) => {
      const id = identifier(instanceType);
      const typeMachines = adaptedMachines.filter((machine) => machine.instanceTypeId === id);
      const allocated = typeMachines.filter((machine) => machine.allocationStatus === "Allocated").length;
      const apiAllocationStats = instanceType.allocationStats;
      const canonicalAllocationFields = ["assigned", "total", "used", "unused", "unusedUsable", "maxAllocatable"];
      const hasApiAllocationStats = apiAllocationStats && typeof apiAllocationStats === "object"
        && canonicalAllocationFields.some((field) => Object.prototype.hasOwnProperty.call(apiAllocationStats, field));
      return {
        id,
        siteId: instanceType.siteId || "",
        name: instanceType.displayName || instanceType.name || id,
        status: statusName(instanceType.status),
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
          collectionComplete: !asArray(raw.loadWarnings).some((warning) => warning.resource === "machines")
        }
      };
    });

    const tenantAccounts = asArray(raw.tenantAccounts).map((account) => {
      const capabilityEntries = asArray(account.siteCapabilities);
      const legacySites = asArray(account.sites);
      const siteIds = [...new Set([
        ...capabilityEntries.flatMap((capability) => asArray(capability.siteIds)),
        ...legacySites.map((site) => identifier(site) || (typeof site === "string" ? site : ""))
      ].filter(Boolean))];
      const accountDefault = capabilityEntries.find((capability) => asArray(capability.siteIds).length === 0)?.targetedInstanceCreation;
      return {
        id: identifier(account),
        tenantId: account.tenantId || account.tenant?.id || "",
        tenantOrg: account.tenantOrg || account.tenant?.org || "",
        displayName: account.tenant?.orgDisplayName || account.tenant?.displayName || account.tenant?.org || account.tenantOrg || account.displayName || account.accountNumber || identifier(account),
        status: statusName(account.status),
        siteCapabilities: siteIds,
        targetedInstanceCreation: {
          accountDefault: typeof accountDefault === "boolean" ? accountDefault : null,
          siteOverrides: capabilityEntries
            .filter((capability) => asArray(capability.siteIds).length)
            .map((capability) => ({ siteIds: asArray(capability.siteIds), enabled: Boolean(capability.targetedInstanceCreation) }))
        },
        createdAt: createdAt(account)
      };
    });

    return {
      generatedAt,
      loadWarnings: asArray(raw.loadWarnings),
      sites: adaptedSites,
      racks: adaptedRacks,
      instanceTypes,
      machines: adaptedMachines,
      tenantAccounts,
      allocations: asArray(raw.allocations),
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
        siteIds: associatedSiteIds(os),
        name: os.name || identifier(os),
        description: os.description || "",
        type: os.type || "Not returned",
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

  return Object.freeze({ adaptNICoResources, adaptTaskRun, adaptKubernetesWorkloads, workloadPlane });
});
