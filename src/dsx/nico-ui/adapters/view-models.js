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

  function machineHealth(machine) {
    const health = machine.health || {};
    const alerts = asArray(health.alerts);
    const overall = health.overall || health.status || statusName(machine.status);
    return {
      status: /healthy|ready/i.test(overall) && alerts.length === 0 ? "Healthy" : "Degraded",
      alertCount: alerts.length,
      summary: alerts[0]?.message || alerts[0]?.id || ""
    };
  }

  function adaptNICoResources(raw, generatedAt = new Date().toISOString()) {
    const machines = asArray(raw.machines);
    const instances = asArray(raw.instances);
    const racks = asArray(raw.racks);
    const sites = asArray(raw.sites);

    const adaptedMachines = machines.map((machine) => {
      const id = identifier(machine);
      const instance = instances.find((candidate) => candidate.machineId === id || candidate.machine?.id === id);
      const rackId = machine.rackId || machine.placement?.rackId || machine.labels?.RackIdentifier || machine.labels?.rack || "";
      const rack = racks.find((candidate) => identifier(candidate) === rackId || candidate.externalId === rackId || candidate.name === rackId);
      return {
        id,
        controllerMachineId: machine.controllerMachineId || id,
        siteId: machine.siteId || machine.site?.id || "",
        instanceTypeId: machine.instanceTypeId || machine.machineInstanceTypes?.[0]?.instanceTypeId || "",
        instanceId: instance ? identifier(instance) : null,
        tenantId: instance?.tenantId || null,
        status: statusName(machine.status, machine.isAssigned ? "Allocated" : "Ready"),
        health: machineHealth(machine),
        placementInRack: {
          rackId: rack ? identifier(rack) : rackId,
          rackName: rack?.name || rackId || "Unplaced",
          rackUnit: machine.slotNumber ? `U${machine.slotNumber}` : machine.trayIndex !== undefined ? `Tray ${machine.trayIndex}` : "—"
        },
        metadata: {
          serialNumber: machine.serialNumber || machine.metadata?.serialNumber || "—",
          bmcIp: machine.bmcIp || machine.bmc?.ipAddress || machine.metadata?.bmcIp || "—",
          powerState: machine.powerStatus || machine.metadata?.powerState || "Unknown"
        },
        associatedDpuMachineIds: asArray(machine.dpuMachineIds || machine.associatedDpuMachineIds),
        lastSeenAt: machine.lastSeenAt || machine.updated || generatedAt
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
        location: {
          city: site.location?.city || "—",
          region: site.location?.region || site.location?.state || "—",
          country: site.location?.country || "—"
        },
        capabilities: {
          infiniband: Boolean(capabilities.infiniband || capabilities.infinibandPartition),
          nvLink: Boolean(capabilities.nvLink || capabilities.nvlinkPartition || capabilities.nv_link_partition),
          dpf: Boolean(capabilities.dpf || capabilities.flow)
        },
        machineStats: {
          total: siteMachines.length,
          ready: siteMachines.filter((machine) => machine.status === "Ready").length,
          allocated: siteMachines.filter((machine) => machine.instanceId).length,
          provisioning: siteMachines.filter((machine) => /pending|provision/i.test(machine.status)).length,
          attention: siteMachines.filter((machine) => machine.health.status !== "Healthy").length
        },
        agentVersion: site.siteAgentVersion || site.agentVersion || "—",
        lastSeenAt: site.lastSeenAt || site.updated || generatedAt
      };
    });

    const adaptedRacks = racks.map((rack) => {
      const id = identifier(rack);
      const rackMachines = adaptedMachines.filter((machine) => machine.placementInRack.rackId === id || machine.placementInRack.rackName === rack.name);
      const allocated = rackMachines.filter((machine) => machine.instanceId).length;
      return {
        id,
        siteId: rack.siteId || sites[0]?.id || "",
        name: rack.name || rack.externalId || id,
        status: statusName(rack.status, "Ready"),
        nodeCount: rackMachines.length || asArray(rack.components).length,
        utilization: rackMachines.length ? Math.round((allocated / rackMachines.length) * 100) : 0,
        attention: rackMachines.filter((machine) => machine.health.status !== "Healthy").length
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
        address: networkInterface.ipAddress || networkInterface.address || asArray(networkInterface.ipAddresses)[0] || "Pending"
      })),
      createdAt: createdAt(instance) || generatedAt
    }));

    const instanceTypes = asArray(raw.instanceTypes).map((instanceType) => {
      const id = identifier(instanceType);
      const typeMachines = adaptedMachines.filter((machine) => machine.instanceTypeId === id);
      const allocated = typeMachines.filter((machine) => machine.instanceId).length;
      return {
        id,
        siteId: instanceType.siteId || "",
        name: instanceType.displayName || instanceType.name || id,
        status: statusName(instanceType.status),
        allocationStats: { total: typeMachines.length, allocated, available: typeMachines.length - allocated }
      };
    });

    const tenantAccounts = asArray(raw.tenantAccounts).map((account) => ({
      id: identifier(account),
      tenantId: account.tenantId || account.tenant?.id || "",
      tenantOrg: account.tenantOrg || account.tenant?.org || "",
      displayName: account.tenant?.displayName || account.displayName || account.accountNumber || identifier(account),
      status: statusName(account.status),
      siteCapabilities: asArray(account.sites || account.siteCapabilities).map((site) => site.name || site.id || site),
      createdAt: createdAt(account) || generatedAt
    }));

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
      taskRuns: asArray(raw.taskRuns).map((run) => ({
        ...run,
        id: identifier(run),
        operationCode: run.operationCode || run.operationType || run.name || "Operation",
        status: statusName(run.status),
        targetCount: run.targetCount ?? asArray(run.targets).length,
        completedCount: run.completedCount ?? asArray(run.targets).filter((target) => /completed/i.test(statusName(target.status))).length,
        failedCount: run.failedCount ?? asArray(run.targets).filter((target) => /failed/i.test(statusName(target.status))).length,
        startedAt: run.startedAt || createdAt(run) || generatedAt,
        requestedBy: run.requestedBy || run.createdBy || "NICo operator"
      })),
      kubernetesComponents: [],
      repairs: adaptedMachines.filter((machine) => machine.health.status !== "Healthy").map((machine) => ({
        id: `health-${machine.id}`,
        machineId: machine.id,
        instanceId: machine.instanceId,
        category: "Hardware",
        summary: machine.health.summary || "Machine health requires attention",
        status: "Open",
        owner: machine.tenantId || "platform-ops",
        openedAt: machine.lastSeenAt
      })),
      operatingSystems: asArray(raw.operatingSystems).map((os) => ({
        ...os,
        id: identifier(os),
        name: os.name || identifier(os),
        status: statusName(os.status),
        siteCount: asArray(os.sites).length,
        ipxeTemplateId: os.ipxeTemplateId || os.ipxeTemplate?.id || "—"
      })),
      sshKeyGroups: asArray(raw.sshKeyGroups).map((group) => ({
        ...group,
        id: identifier(group),
        name: group.name || identifier(group),
        status: statusName(group.status),
        keyCount: asArray(group.sshKeys).length,
        siteCount: asArray(group.sites).length
      })),
      credentials: [],
      activity: asArray(raw.activity).map((event) => ({
        id: identifier(event),
        kind: Number(event.statusCode) >= 400 ? "warning" : "success",
        title: `${event.method || "API"} ${event.endpoint || "NICo operation"}`,
        detail: event.statusMessage || `${event.statusCode || ""}`,
        occurredAt: event.timestamp || createdAt(event) || generatedAt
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

  function adaptKubernetesWorkloads(workloads, now = Date.now()) {
    const pods = workloads.filter((resource) => resource.kind === "Pod");
    return workloads.filter((resource) => resource.kind !== "Pod").map((resource) => {
      const metadata = resource.metadata || {};
      const status = resource.status || {};
      const namespace = metadata.namespace || "default";
      const matchingPods = pods.filter((pod) => pod.metadata?.namespace === namespace && pod.metadata?.name?.startsWith(metadata.name));
      const desired = resource.kind === "DaemonSet" ? status.desiredNumberScheduled : resource.kind === "Job" ? resource.spec?.completions || 1 : resource.spec?.replicas || 0;
      const ready = resource.kind === "DaemonSet" ? status.numberReady : resource.kind === "Job" ? status.succeeded || 0 : status.readyReplicas || 0;
      const failed = resource.kind === "Job" ? status.failed || 0 : 0;
      const progressing = !failed && ready < desired;
      const creation = new Date(metadata.creationTimestamp || now);
      const ageSeconds = Math.max(0, Math.floor((now - creation.getTime()) / 1000));
      const age = ageSeconds >= 86400 ? `${Math.floor(ageSeconds / 86400)}d` : ageSeconds >= 3600 ? `${Math.floor(ageSeconds / 3600)}h` : `${Math.floor(ageSeconds / 60)}m`;
      return {
        id: `${namespace}-${resource.kind.toLowerCase()}-${metadata.name}`,
        name: metadata.name || "unknown",
        plane: workloadPlane(namespace),
        namespace,
        kind: resource.kind,
        ready,
        desired,
        state: failed ? "Degraded" : resource.kind === "Job" && ready >= desired ? "Completed" : progressing ? "Progressing" : "Healthy",
        restarts: matchingPods.reduce((sum, pod) => sum + asArray(pod.status?.containerStatuses).reduce((podSum, container) => podSum + (container.restartCount || 0), 0), 0),
        version: metadata.labels?.["app.kubernetes.io/version"] || metadata.labels?.version || "—",
        age,
        lastEvent: failed ? `${failed} failed execution(s)` : `${ready} of ${desired} ready`
      };
    });
  }

  return Object.freeze({ adaptNICoResources, adaptKubernetesWorkloads, workloadPlane });
});
