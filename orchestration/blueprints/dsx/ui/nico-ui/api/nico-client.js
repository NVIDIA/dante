// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function exposeNICoAPIClient(root, factory) {
  const exported = factory();
  if (typeof module === "object" && module.exports) module.exports = exported;
  if (root) root.NICO_API = exported;
})(typeof window !== "undefined" ? window : globalThis, function createNICoAPIClient() {
  "use strict";

  const collectionPaths = Object.freeze({
    sites: "site",
    tenantAccounts: "tenant/account",
    allocations: "allocation",
    ipBlocks: "ipblock",
    vpcs: "vpc",
    subnets: "subnet",
    vpcPrefixes: "vpc-prefix",
    networkSecurityGroups: "network-security-group",
    infinibandPartitions: "infiniband-partition",
    nvLinkLogicalPartitions: "nvlink-logical-partition",
    instanceTypes: "instance/type",
    instances: "instance",
    operatingSystems: "operating-system",
    expectedMachines: "expected-machine",
    machines: "machine",
    racks: "rack",
    expectedRacks: "expected-rack",
    expectedSwitches: "expected-switch",
    expectedPowerShelves: "expected-power-shelf",
    trays: "tray",
    tasks: "task",
    taskRules: "task/rule",
    taskRuns: "task/run",
    sshKeyGroups: "sshkeygroup",
    activity: "audit"
  });
  const defaultPageSize = 100;
  // Component-rich racks can exceed the upstream response-size limit at 100 records.
  const rackComponentPageSize = 5;
  const defaultMaxCollectionPages = 100;

  const collectionItems = (payload) => Array.isArray(payload)
    ? payload
    : Array.isArray(payload?.items) ? payload.items : [];
  const isCollectionPayload = (payload) => Array.isArray(payload) || Array.isArray(payload?.items);
  const siteIdentifier = (value) => value?.id?.id || value?.id || (typeof value === "string" ? value : "");

  function itemSiteIds(item) {
    if (!item || typeof item !== "object") return [];
    let queryParams = item.queryParams;
    if (typeof queryParams === "string") {
      try { queryParams = JSON.parse(queryParams); } catch { queryParams = Object.fromEntries(new URLSearchParams(queryParams)); }
    }
    const querySiteIds = queryParams?.siteId ?? queryParams?.site_id ?? [];
    const direct = [item.siteId, siteIdentifier(item.site), ...(Array.isArray(item.siteIds) ? item.siteIds : []), ...(Array.isArray(querySiteIds) ? querySiteIds : [querySiteIds])];
    const associations = collectionItems(item.siteAssociations)
      .map((association) => association?.siteId || siteIdentifier(association?.site) || siteIdentifier(association));
    const capabilities = collectionItems(item.siteCapabilities)
      .flatMap((capability) => Array.isArray(capability?.siteIds) ? capability.siteIds : []);
    return [...new Set([...direct, ...associations, ...capabilities].filter(Boolean))];
  }

  function paginationMetadata(headers) {
    const encoded = headers?.get?.("X-Pagination");
    if (!encoded) return null;
    try {
      const metadata = JSON.parse(encoded);
      return metadata && typeof metadata === "object" ? metadata : null;
    } catch {
      return null;
    }
  }

  function positiveInteger(value, fallback) {
    const parsed = Number(value);
    return Number.isInteger(parsed) && parsed > 0 ? parsed : fallback;
  }

  function joinURL(basePath, relativePath) {
    return `${String(basePath).replace(/\/+$/, "")}/${String(relativePath).replace(/^\/+/, "")}`;
  }

  function queryString(parameters = {}) {
    const query = new URLSearchParams();
    Object.entries(parameters).forEach(([name, value]) => {
      if (value === undefined || value === null || value === "") return;
      const values = Array.isArray(value) ? value : [value];
      values.forEach((item) => query.append(name, String(item)));
    });
    const encoded = query.toString();
    return encoded ? `?${encoded}` : "";
  }

  class NicoApiError extends Error {
    constructor(message, status, body) {
      super(message);
      this.name = "NicoApiError";
      this.status = status;
      this.body = body;
    }
  }

  class NicoCollectionError extends NicoApiError {
    constructor(resource, pageNumber, partialItems, cause) {
      super(cause.message, cause.status || 0, cause.body);
      this.name = "NicoCollectionError";
      this.resource = resource;
      this.pageNumber = pageNumber;
      this.partialItems = partialItems;
      this.cause = cause;
    }
  }

  function parseServiceAccount(payload) {
    const isObject = Boolean(payload && typeof payload === "object" && !Array.isArray(payload));
    const validIdentifier = (value) => value === null || (typeof value === "string" && value.length > 0);
    if (!isObject
      || typeof payload.enabled !== "boolean"
      || (payload.infrastructureProviderId !== undefined && !validIdentifier(payload.infrastructureProviderId))
      || (payload.tenantId !== undefined && !validIdentifier(payload.tenantId))) {
      throw new NicoApiError("NICo API returned an invalid Service Account payload", 0, { invalidPayload: payload });
    }
    return {
      enabled: payload.enabled,
      infrastructureProviderId: payload.infrastructureProviderId ?? null,
      tenantId: payload.tenantId ?? null
    };
  }

  class NicoApiClient {
    constructor(options = {}) {
      this.basePath = options.basePath || "/proxy/nico-rest/";
      this.organization = options.organization || "";
      this.tokenProvider = options.tokenProvider || (() => "");
      this.fetch = options.fetch || globalThis.fetch?.bind(globalThis);
      this.maxCollectionPages = positiveInteger(options.maxCollectionPages, defaultMaxCollectionPages);
      this.readTimeoutMs = positiveInteger(options.readTimeoutMs, 30000);
      if (!this.fetch) throw new Error("NicoApiClient requires fetch");
      if (!this.organization) throw new Error("NicoApiClient requires an organization");
    }

    resourcePath(resource) {
      const path = collectionPaths[resource];
      if (!path) throw new Error(`unsupported NICo resource ${resource}`);
      return joinURL(this.basePath, `v2/org/${encodeURIComponent(this.organization)}/nico/${path}`);
    }

    organizationPath(path) {
      return joinURL(this.basePath, `v2/org/${encodeURIComponent(this.organization)}/nico/${path}`);
    }

    async initializeOrganization(options = {}) {
      const token = await this.tokenProvider();
      const key = JSON.stringify([this.basePath, this.organization, token]);
      if (this.organizationInitialization?.key === key) return this.organizationInitialization.promise;

      const initialization = { key };
      initialization.promise = this.requestWithMetadataAndToken(
        "GET", this.organizationPath("service-account/current"), options, token
      ).then(({ payload }) => parseServiceAccount(payload)).catch((error) => {
        if (this.organizationInitialization === initialization) this.organizationInitialization = null;
        throw error;
      });
      this.organizationInitialization = initialization;
      return initialization.promise;
    }

    getCurrentInfrastructureProvider(options = {}) {
      return this.request("GET", this.organizationPath("infrastructure-provider/current"), options);
    }

    getCurrentTenant(options = {}) {
      return this.request("GET", this.organizationPath("tenant/current"), options);
    }

    getCurrentTenantStats(options = {}) {
      return this.request("GET", this.organizationPath("tenant/current/stats"), options);
    }

    async requestWithMetadataAndToken(method, path, options, token) {
      const headers = new Headers(options.headers || {});
      headers.set("Accept", "application/json");
      if (token) headers.set("Authorization", token.startsWith("Bearer ") ? token : `Bearer ${token}`);
      let body;
      if (options.body !== undefined) {
        headers.set("Content-Type", "application/json");
        body = JSON.stringify(options.body);
      }
      // Explicit watches own their cancellation signal and lifetime. Bound the
      // otherwise unbounded inventory reads used during dashboard startup.
      const controller = method === "GET" && !options.signal ? new AbortController() : null;
      let timedOut = false;
      const timer = controller ? setTimeout(() => {
        timedOut = true;
        controller.abort();
      }, this.readTimeoutMs) : null;
      try {
        const response = await this.fetch(`${path}${queryString(options.query)}`, { method, headers, body, signal: controller?.signal || options.signal });
        const text = await response.text();
        let payload = null;
        if (text) {
          try { payload = JSON.parse(text); } catch { payload = text; }
        }
        if (!response.ok) {
          throw new NicoApiError(`NICo API ${method} ${path} returned ${response.status}`, response.status, payload);
        }
        return { payload, headers: response.headers };
      } catch (error) {
        if (timedOut) {
          throw new NicoApiError(`NICo API GET ${path} timed out after ${this.readTimeoutMs} ms`, 408, null);
        }
        throw error;
      } finally {
        if (timer !== null) clearTimeout(timer);
      }
    }

    async requestWithMetadata(method, path, options = {}) {
      const token = await this.tokenProvider();
      return this.requestWithMetadataAndToken(method, path, options, token);
    }

    async request(method, path, options = {}) {
      const result = await this.requestWithMetadata(method, path, options);
      return result.payload;
    }

    list(resource, query) {
      return this.request("GET", this.resourcePath(resource), { query });
    }

    async listAll(resource, query = {}) {
      // Bulk-created expected machines can share timestamps. The API's default
      // ordering can then overlap page boundaries; use hardware identity order.
      if (resource === "expectedMachines" && !query.orderBy) query = { ...query, orderBy: "BMC_MAC_ADDRESS_ASC" };
      return this.listAllAtPath(this.resourcePath(resource), query, resource);
    }

    async listAllAtPath(path, query = {}, resource = "collection") {
      const pageSize = positiveInteger(query.pageSize, defaultPageSize);
      let pageNumber = positiveInteger(query.pageNumber, 1);
      const items = [];
      const pageSignatures = new Set();
      const seenItemIds = new Set();
      let completedPages = 0;

      while (true) {
        if (completedPages >= this.maxCollectionPages) {
          const message = `NICo API pagination exceeded the ${this.maxCollectionPages}-page safety limit for ${resource} after ${items.length} records`;
          throw new NicoCollectionError(resource, pageNumber, items, new NicoApiError(message, 0, {
            message,
            maxPages: this.maxCollectionPages,
            completedPages
          }));
        }
        let result;
        try {
          result = await this.requestWithMetadata("GET", path, {
            query: { ...query, pageSize, pageNumber }
          });
        } catch (error) {
          throw new NicoCollectionError(resource, pageNumber, items, error);
        }

        if (!isCollectionPayload(result.payload)) {
          const message = `NICo API returned an invalid collection payload for ${resource} page ${pageNumber}`;
          throw new NicoCollectionError(resource, pageNumber, items, new NicoApiError(message, 0, { invalidPayload: result.payload }));
        }
        const pageItems = collectionItems(result.payload);
        const pagination = paginationMetadata(result.headers);
        if (pagination) {
          const reportedPage = Number(pagination.pageNumber);
          if (Number.isInteger(reportedPage) && reportedPage > 0 && reportedPage !== pageNumber) {
            const message = `NICo API returned page ${reportedPage} while page ${pageNumber} was requested`;
            throw new NicoCollectionError(resource, pageNumber, items, new NicoApiError(message, 0, { message }));
          }
        }
        const pageIdentifiers = pageItems.map((item) => item?.id?.id || item?.id || item?.uuid || "");
        const currentPageItemIds = new Set();
        const repeatedItemId = pageIdentifiers.find((id) => {
          if (!id) return false;
          if (seenItemIds.has(id) || currentPageItemIds.has(id)) return true;
          currentPageItemIds.add(id);
          return false;
        });
        if (repeatedItemId) {
          const message = `NICo API repeated item ${repeatedItemId} while loading ${resource} page ${pageNumber}`;
          throw new NicoCollectionError(resource, pageNumber, items, new NicoApiError(message, 0, { message }));
        }
        if (pageItems.length) {
          const signature = pageIdentifiers.every(Boolean)
            ? pageIdentifiers.join("\u0000")
            : JSON.stringify(pageItems);
          if (pageSignatures.has(signature)) {
            const message = `NICo API repeated a completed result page while page ${pageNumber} was requested`;
            throw new NicoCollectionError(resource, pageNumber, items, new NicoApiError(message, 0, { message }));
          }
          pageSignatures.add(signature);
        }
        pageIdentifiers.filter(Boolean).forEach((id) => seenItemIds.add(id));

        items.push(...pageItems);
        completedPages += 1;
        if (pagination && Number.isFinite(Number(pagination.total))) {
          const total = Math.max(0, Number(pagination.total));
          const effectivePageSize = positiveInteger(pagination.pageSize, pageSize);
          const currentPage = positiveInteger(pagination.pageNumber, pageNumber);
          const totalPages = Math.ceil(total / effectivePageSize);
          if (items.length >= total) break;
          if (pageItems.length === 0 || currentPage >= totalPages) {
            const message = `NICo API pagination ended after ${items.length} of ${total} reported ${resource} records`;
            throw new NicoCollectionError(resource, pageNumber, items, new NicoApiError(message, 0, { message }));
          }
        } else if (pageItems.length === 0) {
          break;
        } else if (pageItems.length < pageSize) {
          break;
        }
        pageNumber += 1;
      }

      return items;
    }

    create(resource, body) {
      return this.request("POST", this.resourcePath(resource), { body });
    }

    get(resource, id, query, options = {}) {
      return this.request("GET", joinURL(this.resourcePath(resource), encodeURIComponent(id)), { query, signal: options.signal });
    }

    getTaskRunDetail(id, siteId, options = {}) {
      if (!id) throw new Error("getTaskRunDetail requires a task run ID");
      if (!siteId) throw new Error("getTaskRunDetail requires a site ID");
      return this.request("GET", joinURL(this.resourcePath("taskRuns"), encodeURIComponent(id)), {
        query: { siteId, includeStats: true },
        signal: options.signal
      }).then((payload) => {
        if (!payload || typeof payload !== "object" || Array.isArray(payload)) {
          throw new NicoApiError("NICo API returned an invalid task detail payload", 0, { invalidPayload: payload });
        }
        const requiredFields = ["id", "name", "operationType", "status", "statusReason", "totalPhases", "created", "updated"];
        const missingFields = requiredFields.filter((field) => !Object.prototype.hasOwnProperty.call(payload, field));
        if (missingFields.length || payload.id !== id) {
          throw new NicoApiError("NICo API returned an invalid task detail payload", 0, {
            message: missingFields.length
              ? `Task detail omitted required field(s): ${missingFields.join(", ")}`
              : "Task detail ID did not match the requested task run",
            invalidPayload: payload
          });
        }
        return payload;
      });
    }

    update(resource, id, body, method = "PATCH") {
      if (!["PATCH", "PUT"].includes(method)) throw new Error(`unsupported update method ${method}`);
      return this.request(method, joinURL(this.resourcePath(resource), encodeURIComponent(id)), { body });
    }

    remove(resource, id, body) {
      return this.request("DELETE", joinURL(this.resourcePath(resource), encodeURIComponent(id)), { body });
    }

    listTenantAccounts(query) {
      return this.list("tenantAccounts", query);
    }

    batchExpectedMachines(body, update = false) {
      return this.request(update ? "PATCH" : "POST", `${this.resourcePath("expectedMachines")}/batch`, { body });
    }

    replaceExpectedRacks(siteId, expectedRacks) {
      return this.request("PUT", this.resourcePath("expectedRacks"), { body: { siteId, expectedRacks } });
    }

    deleteAllExpectedRacks(siteId) {
      return this.request("DELETE", `${this.resourcePath("expectedRacks")}/all`, { query: { siteId } });
    }

    hardwareOperation(resource, id, operation, body) {
      const operations = { racks: ["power", "firmware", "bringup"], trays: ["power", "firmware"], domains: ["power", "firmware"] };
      if (!operations[resource]?.includes(operation)) throw new Error("Unsupported hardware operation");
      const base = resource === "domains" ? this.organizationPath("domain/nvlink") : this.resourcePath(resource);
      const path = id ? `${base}/${encodeURIComponent(id)}/${operation}` : `${base}/${operation}`;
      return this.request(operation === "bringup" ? "POST" : "PATCH", path, { body });
    }

    validateHardware(resource, id, query) {
      if (!["racks", "trays"].includes(resource)) throw new Error("Unsupported validation resource");
      return this.request("GET", `${this.resourcePath(resource)}${id ? `/${encodeURIComponent(id)}` : ""}/validation`, { query });
    }

    listHardwareTasks(resource, id, siteId) {
      if (!["racks", "trays"].includes(resource)) throw new Error("Unsupported task scope");
      return this.listAllAtPath(`${this.resourcePath(resource)}/${encodeURIComponent(id)}/task`, { siteId, includeReport: true }, "tasks");
    }

    taskAction(resource, id, action, body) {
      const allowed = resource === "tasks" ? ["cancel"] : resource === "taskRuns" ? ["pause", "resume", "advance", "cancel"] : [];
      if (!allowed.includes(action)) throw new Error("Unsupported task action");
      return this.request("POST", `${this.resourcePath(resource)}/${encodeURIComponent(id)}/${action}`, { body });
    }

    listTaskRunTargets(id, siteId) {
      return this.listAllAtPath(`${this.resourcePath("taskRuns")}/${encodeURIComponent(id)}/target`, {
        siteId, phaseScope: "currentAndCompletedPhases"
      }, "taskRunTargets");
    }

    deleteTaskRule(id, siteId) {
      return this.request("DELETE", `${this.resourcePath("taskRules")}/${encodeURIComponent(id)}`, { query: { siteId } });
    }

    createTenantAccount(body) {
      return this.create("tenantAccounts", body);
    }

    getTenantAccount(accountId, query) {
      return this.get("tenantAccounts", accountId, query);
    }

    updateTenantAccount(accountId, body) {
      return this.update("tenantAccounts", accountId, body);
    }

    deleteTenantAccount(accountId) {
      return this.remove("tenantAccounts", accountId);
    }

    listAllocations(query) {
      return this.list("allocations", query);
    }

    listIPBlocks(query) {
      return this.list("ipBlocks", query);
    }

    createIPBlock(body) {
      return this.create("ipBlocks", body);
    }

    getIPBlock(ipBlockId, query) {
      return this.get("ipBlocks", ipBlockId, query);
    }

    listVPCs(query) {
      return this.list("vpcs", query);
    }

    createVPC(body) {
      return this.create("vpcs", body);
    }

    getVPC(vpcId, query) {
      return this.get("vpcs", vpcId, query);
    }

    updateVPC(vpcId, body) {
      return this.update("vpcs", vpcId, body);
    }

    updateVPCVirtualization(vpcId, body) {
      const vpcPath = joinURL(this.resourcePath("vpcs"), encodeURIComponent(vpcId));
      return this.request("PATCH", joinURL(vpcPath, "virtualization"), { body });
    }

    deleteVPC(vpcId) {
      return this.remove("vpcs", vpcId);
    }

    listSubnets(query) {
      return this.list("subnets", query);
    }

    createSubnet(body) {
      return this.create("subnets", body);
    }

    getSubnet(subnetId, query) {
      return this.get("subnets", subnetId, query);
    }

    updateSubnet(subnetId, body) {
      return this.update("subnets", subnetId, body);
    }

    deleteSubnet(subnetId) {
      return this.remove("subnets", subnetId);
    }

    listVPCPrefixes(query) {
      return this.list("vpcPrefixes", query);
    }

    listNetworkSecurityGroups(query) {
      return this.list("networkSecurityGroups", query);
    }

    createVPCPrefix(body) {
      return this.create("vpcPrefixes", body);
    }

    getVPCPrefix(vpcPrefixId, query) {
      return this.get("vpcPrefixes", vpcPrefixId, query);
    }

    updateVPCPrefix(vpcPrefixId, body) {
      return this.update("vpcPrefixes", vpcPrefixId, body);
    }

    deleteVPCPrefix(vpcPrefixId) {
      return this.remove("vpcPrefixes", vpcPrefixId);
    }

    listInfiniBandPartitions(query) {
      return this.list("infinibandPartitions", query);
    }

    createInfiniBandPartition(body) {
      return this.create("infinibandPartitions", body);
    }

    getInfiniBandPartition(infiniBandPartitionId, query) {
      return this.get("infinibandPartitions", infiniBandPartitionId, query);
    }

    updateInfiniBandPartition(infiniBandPartitionId, body) {
      return this.update("infinibandPartitions", infiniBandPartitionId, body);
    }

    deleteInfiniBandPartition(infiniBandPartitionId) {
      return this.remove("infinibandPartitions", infiniBandPartitionId);
    }

    listNVLinkLogicalPartitions(query) {
      return this.list("nvLinkLogicalPartitions", query);
    }

    createNVLinkLogicalPartition(body) {
      return this.create("nvLinkLogicalPartitions", body);
    }

    getNVLinkLogicalPartition(nvLinkLogicalPartitionId, query) {
      return this.get("nvLinkLogicalPartitions", nvLinkLogicalPartitionId, query);
    }

    updateNVLinkLogicalPartition(nvLinkLogicalPartitionId, body) {
      return this.update("nvLinkLogicalPartitions", nvLinkLogicalPartitionId, body);
    }

    deleteNVLinkLogicalPartition(nvLinkLogicalPartitionId) {
      return this.remove("nvLinkLogicalPartitions", nvLinkLogicalPartitionId);
    }

    createAllocation(body) {
      return this.create("allocations", body);
    }

    getAllocation(allocationId, query) {
      return this.get("allocations", allocationId, query);
    }

    updateAllocation(allocationId, body) {
      return this.update("allocations", allocationId, body);
    }

    updateAllocationConstraint(allocationId, allocationConstraintId, body) {
      const allocationPath = joinURL(this.resourcePath("allocations"), encodeURIComponent(allocationId));
      const constraintPath = joinURL(joinURL(allocationPath, "constraint"), encodeURIComponent(allocationConstraintId));
      return this.request("PATCH", constraintPath, { body });
    }

    deleteAllocation(allocationId) {
      return this.remove("allocations", allocationId);
    }

    listInstanceTypes(query) {
      return this.list("instanceTypes", query);
    }

    createInstanceType(body) {
      return this.create("instanceTypes", body);
    }

    getInstanceType(instanceTypeId, query) {
      return this.get("instanceTypes", instanceTypeId, query);
    }

    listExpectedMachines(query) {
      return this.list("expectedMachines", query);
    }

    createExpectedMachine(body) {
      return this.create("expectedMachines", body);
    }

    getExpectedMachine(expectedMachineId, query, options = {}) {
      return this.get("expectedMachines", expectedMachineId, query, options);
    }

    getMachine(machineId, query, options = {}) {
      return this.get("machines", machineId, query, options);
    }

    updateInstanceType(instanceTypeId, body) {
      return this.update("instanceTypes", instanceTypeId, body);
    }

    deleteInstanceType(instanceTypeId) {
      return this.remove("instanceTypes", instanceTypeId);
    }

    instanceTypeMachinePath(instanceTypeId, machineAssociationId) {
      const instanceTypePath = joinURL(this.resourcePath("instanceTypes"), encodeURIComponent(instanceTypeId));
      const machinePath = joinURL(instanceTypePath, "machine");
      return machineAssociationId === undefined
        ? machinePath
        : joinURL(machinePath, encodeURIComponent(machineAssociationId));
    }

    getInstanceTypeMachineAssociations(instanceTypeId, query) {
      return this.listAllAtPath(this.instanceTypeMachinePath(instanceTypeId), query, "instanceTypeMachineAssociations");
    }

    createInstanceTypeMachineAssociations(instanceTypeId, body) {
      return this.request("POST", this.instanceTypeMachinePath(instanceTypeId), { body });
    }

    deleteInstanceTypeMachineAssociation(instanceTypeId, machineAssociationId) {
      return this.request("DELETE", this.instanceTypeMachinePath(instanceTypeId, machineAssociationId));
    }

    listInstances(query) {
      return this.list("instances", query);
    }

    createInstance(body) {
      return this.create("instances", body);
    }

    batchCreateInstances(body) {
      return this.request("POST", joinURL(this.resourcePath("instances"), "batch"), { body });
    }

    getInstance(instanceId, query) {
      return this.get("instances", instanceId, query);
    }

    updateInstance(instanceId, body) {
      return this.update("instances", instanceId, body);
    }

    deleteInstance(instanceId, body) {
      return this.remove("instances", instanceId, body);
    }

    getInstanceStatusHistory(instanceId, query) {
      const instancePath = joinURL(this.resourcePath("instances"), encodeURIComponent(instanceId));
      return this.listAllAtPath(joinURL(instancePath, "status-history"), query, "instanceStatusHistory");
    }

    getInstanceInfiniBandInterfaces(instanceId, query) {
      const instancePath = joinURL(this.resourcePath("instances"), encodeURIComponent(instanceId));
      return this.listAllAtPath(joinURL(instancePath, "infiniband-interface"), query, "instanceInfiniBandInterfaces");
    }

    getInstanceNVLinkInterfaces(instanceId, query) {
      const instancePath = joinURL(this.resourcePath("instances"), encodeURIComponent(instanceId));
      return this.listAllAtPath(joinURL(instancePath, "nvlink-interface"), query, "instanceNVLinkInterfaces");
    }

    listOperatingSystems(query) {
      return this.list("operatingSystems", query);
    }

    createOperatingSystem(body) {
      return this.create("operatingSystems", body);
    }

    getOperatingSystem(operatingSystemId, query) {
      return this.get("operatingSystems", operatingSystemId, query);
    }

    async loadDashboardResources({ canReadHardware = () => false, includeActivity = true } = {}) {
      const initialNames = ["sites", "tenantAccounts", "allocations", "ipBlocks", "vpcs", "subnets", "vpcPrefixes", "networkSecurityGroups", "infinibandPartitions", "nvLinkLogicalPartitions", "instanceTypes", "instances", "operatingSystems", "expectedMachines", "machines", "sshKeyGroups", "activity"];
      const warnings = [];
      const isRoleAbsence = (error) => error?.status === 403 || error?.status === 404;
      const unavailableDashboard = (resource, error, dependency = resource, context = {}) => {
        const status = error?.status || 0;
        const message = status === 403 ? "Forbidden for the current API authorization context" : error?.body?.message || error?.message;
        warnings.push({ resource, status, message });
        [...initialNames, "racks", "trays", "taskRuns"].forEach((name) => warnings.push({
          resource: name,
          dependency,
          status,
          message: "Collection was not attempted because NICo organization context could not be initialized"
        }));
        return {
          ...Object.fromEntries(initialNames.map((name) => [name, []])),
          racks: [],
          trays: [],
          taskRuns: [],
          serviceAccount: context.serviceAccount || null,
          currentProvider: null,
          currentTenant: null,
          tenantStats: null,
          loadWarnings: warnings
        };
      };
      const loadCollection = async (resource, query, scope = {}) => {
        try {
          return await this.listAll(resource, query);
        } catch (error) {
          const partialItems = collectionItems(error.partialItems);
          warnings.push({
            resource,
            ...scope,
            status: error.status || 0,
            message: error.status === 403 ? "Forbidden for the current API authorization context" : error.body?.message || error.message,
            ...(partialItems.length ? { partialCount: partialItems.length, failedPage: error.pageNumber } : {})
          });
          return partialItems;
        }
      };
      // The canonical Service Account response declares the caller's mode.
      // Provider and Tenant callers receive enabled=false (or, on compatible
      // deployments, 403/404), so resolve their current role before issuing
      // any collection request.
      let serviceAccount = null;
      let serviceAccountAbsence = null;
      try {
        serviceAccount = await this.initializeOrganization();
      } catch (error) {
        if (!isRoleAbsence(error)) return unavailableDashboard("serviceAccount", error);
        serviceAccountAbsence = error;
      }
      const loadRoleContext = async (resource, loader, forbiddenIsAbsence = false) => {
        try {
          return await loader();
        } catch (error) {
          // A current-org role endpoint returns 403 or 404 when the caller
          // belongs to the other NICo role. That is capability context, not a
          // load fault.
          if (!isRoleAbsence(error) || !forbiddenIsAbsence) warnings.push({
            resource,
            status: error.status || 0,
            message: error.status === 403 ? "Forbidden for the current API authorization context" : error.body?.message || error.message
          });
          return null;
        }
      };
      let currentProvider;
      let currentTenant;
      if (serviceAccountAbsence || serviceAccount.enabled === false) {
        const isRoleContext = (value) => Boolean(value && typeof value === "object" && !Array.isArray(value)
          && typeof value.id === "string" && value.id.length > 0);
        const resolveBootstrapRole = async (resource, loader) => {
          try {
            const value = await loader();
            if (!isRoleContext(value)) {
              const message = `NICo API returned an invalid ${resource} payload`;
              return { resource, value: null, error: new NicoApiError(message, 0, { message, invalidPayload: value }) };
            }
            return { resource, value, error: null };
          } catch (error) {
            return { resource, value: null, error };
          }
        };
        const roleResults = await Promise.all([
          resolveBootstrapRole("currentProvider", () => this.getCurrentInfrastructureProvider()),
          resolveBootstrapRole("currentTenant", () => this.getCurrentTenant())
        ]);
        const bootstrapFault = roleResults.find((result) => result.error && !isRoleAbsence(result.error));
        if (bootstrapFault) return unavailableDashboard(bootstrapFault.resource, bootstrapFault.error, "organizationContext", { serviceAccount });

        currentProvider = roleResults[0].value;
        currentTenant = roleResults[1].value;
        if (!currentProvider && !currentTenant) {
          const message = "NICo did not return a current Service Account, Infrastructure Provider, or Tenant context";
          return unavailableDashboard("organizationContext", new NicoApiError(message, serviceAccountAbsence?.status || 0, { message }), "organizationContext", { serviceAccount });
        }
      } else {
        [currentProvider, currentTenant] = await Promise.all([
          loadRoleContext("currentProvider", () => this.getCurrentInfrastructureProvider(), true),
          loadRoleContext("currentTenant", () => this.getCurrentTenant(), true)
        ]);
      }
      const tenantStatsPromise = currentTenant
        ? loadRoleContext("tenantStats", () => this.getCurrentTenantStats())
        : Promise.resolve(null);
      const currentProviderPromise = Promise.resolve(currentProvider);
      const currentTenantPromise = Promise.resolve(currentTenant);
      const entriesPromise = Promise.all(initialNames.map(async (name) => {
        if (name === "activity" && !includeActivity) return [name, []];
        // Machine metadata is provider-only. Tenant callers must omit this
        // query flag or NICo rejects the otherwise authorized inventory call.
        const providerContext = name === "machines" ? await currentProviderPromise : null;
        const hasProviderContext = Boolean(providerContext && typeof providerContext === "object" && !Array.isArray(providerContext));
        // Allocation statistics are tenant-only. Provider callers can list
        // Instance Types, but NICo rejects this query flag for that role.
        const tenantContext = name === "instanceTypes" ? await currentTenantPromise : null;
        const hasTenantContext = Boolean(tenantContext && typeof tenantContext === "object"
          && !Array.isArray(tenantContext) && tenantContext.id);
        return [name, await loadCollection(name, {
          pageSize: defaultPageSize,
          ...(name === "instanceTypes" && hasTenantContext ? { includeAllocationStats: true } : {}),
          ...(name === "nvLinkLogicalPartitions" ? { includeStats: true, includeInterfaces: true, includeVpcs: true } : {}),
          ...(name === "machines" ? { ...(hasProviderContext ? { includeMetadata: true } : {}), orderBy: "ID_ASC" } : {})
        })];
      }));
      const entries = await entriesPromise;
      const tenantStats = await tenantStatsPromise;
      const resources = {
        ...Object.fromEntries(entries),
        activityDeferred: !includeActivity,
        serviceAccount,
        currentProvider,
        currentTenant,
        tenantStats,
        loadWarnings: warnings
      };
      const sites = Array.isArray(resources.sites) ? resources.sites : [];
      const siteCollectionWarning = warnings.find((warning) => warning.resource === "sites");
      const returnedSiteIds = sites.map(siteIdentifier).filter(Boolean);
      const discoveredSiteIds = Object.entries(resources)
        .filter(([name, items]) => name !== "loadWarnings" && Array.isArray(items))
        .flatMap(([, items]) => items.flatMap(itemSiteIds));
      const siteIds = [...new Set([...returnedSiteIds, ...discoveredSiteIds])];
      if (siteCollectionWarning) {
        const scopeMessage = siteIds.length
          ? `Only ${siteIds.length} returned or independently discovered site scope(s) could be queried because the site collection was unavailable or partial`
          : "Collection was not attempted because the site collection failed and no site IDs were available from other resources";
        ["racks", "trays", "taskRuns"].forEach((resource) => warnings.push({
          resource,
          dependency: "sites",
          status: siteCollectionWarning.status,
          message: scopeMessage
        }));
      }
      const hardwareAccess = await canReadHardware(resources);
      const siteScoped = await Promise.all(siteIds.map(async (siteId) => {
        const site = sites.find((item) => siteIdentifier(item) === siteId);
        const canReadTrays = Boolean(hardwareAccess && currentProvider?.id && site?.infrastructureProviderId === currentProvider.id && site?.capabilities?.flow === true);
        const [racks, taskRuns, trays] = await Promise.all([
          loadCollection("racks", { siteId, includeComponents: true, pageSize: rackComponentPageSize }, { siteId }),
          loadCollection("taskRuns", { siteId, pageSize: defaultPageSize }, { siteId }),
          canReadTrays ? loadCollection("trays", { siteId, pageSize: defaultPageSize }, { siteId }) : Promise.resolve([])
        ]);
        const preserveSiteScope = (item) => item && typeof item === "object" && !item.siteId
          ? { ...item, siteId }
          : item;
        return { racks: racks.map(preserveSiteScope), taskRuns: taskRuns.map(preserveSiteScope), trays: trays.map(preserveSiteScope) };
      }));
      resources.racks = siteScoped.flatMap((entry) => entry.racks);
      resources.trays = siteScoped.flatMap((entry) => entry.trays);
      resources.taskRuns = siteScoped.flatMap((entry) => entry.taskRuns);
      return resources;
    }
  }

  return Object.freeze({ NicoApiClient, NicoApiError, NicoCollectionError, collectionPaths, defaultMaxCollectionPages, joinURL, parseServiceAccount, queryString });
});
