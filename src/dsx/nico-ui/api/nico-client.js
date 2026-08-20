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
    vpcs: "vpc",
    subnets: "subnet",
    instanceTypes: "instance/type",
    instances: "instance",
    operatingSystems: "operating-system",
    machines: "machine",
    racks: "rack",
    taskRuns: "task/run",
    sshKeyGroups: "sshkeygroup",
    activity: "audit"
  });
  const defaultPageSize = 100;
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

  class NicoApiClient {
    constructor(options = {}) {
      this.basePath = options.basePath || "/proxy/nico-rest/";
      this.organization = options.organization || "";
      this.tokenProvider = options.tokenProvider || (() => "");
      this.fetch = options.fetch || globalThis.fetch?.bind(globalThis);
      this.maxCollectionPages = positiveInteger(options.maxCollectionPages, defaultMaxCollectionPages);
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

    initializeOrganization() {
      return this.request("GET", this.organizationPath("service-account/current"));
    }

    async requestWithMetadata(method, path, options = {}) {
      const headers = new Headers(options.headers || {});
      headers.set("Accept", "application/json");
      const token = await this.tokenProvider();
      if (token) headers.set("Authorization", token.startsWith("Bearer ") ? token : `Bearer ${token}`);
      let body;
      if (options.body !== undefined) {
        headers.set("Content-Type", "application/json");
        body = JSON.stringify(options.body);
      }
      const response = await this.fetch(`${path}${queryString(options.query)}`, { method, headers, body, signal: options.signal });
      const text = await response.text();
      let payload = null;
      if (text) {
        try { payload = JSON.parse(text); } catch { payload = text; }
      }
      if (!response.ok) {
        throw new NicoApiError(`NICo API ${method} ${path} returned ${response.status}`, response.status, payload);
      }
      return { payload, headers: response.headers };
    }

    async request(method, path, options = {}) {
      const result = await this.requestWithMetadata(method, path, options);
      return result.payload;
    }

    list(resource, query) {
      return this.request("GET", this.resourcePath(resource), { query });
    }

    async listAll(resource, query = {}) {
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
          result = await this.requestWithMetadata("GET", this.resourcePath(resource), {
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

    get(resource, id) {
      return this.request("GET", joinURL(this.resourcePath(resource), encodeURIComponent(id)));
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

    remove(resource, id) {
      return this.request("DELETE", joinURL(this.resourcePath(resource), encodeURIComponent(id)));
    }

    async loadDashboardResources() {
      const initialNames = ["sites", "tenantAccounts", "allocations", "vpcs", "subnets", "instanceTypes", "instances", "operatingSystems", "machines", "sshKeyGroups", "activity"];
      const warnings = [];
      const loadCollection = async (resource, query, scope = {}) => {
        try {
          return await this.listAll(resource, query);
        } catch (error) {
          const partialItems = collectionItems(error.partialItems);
          warnings.push({
            resource,
            ...scope,
            status: error.status || 0,
            message: error.body?.message || error.message,
            ...(partialItems.length ? { partialCount: partialItems.length, failedPage: error.pageNumber } : {})
          });
          return partialItems;
        }
      };
      // NICo service-account mode initializes the provider and tenant context
      // for this organization through its current-service-account endpoint.
      // Tenant-scoped collection calls fail until this bootstrap completes.
      try {
        await this.initializeOrganization();
      } catch (error) {
        const message = error.body?.message || error.message;
        warnings.push({ resource: "serviceAccount", status: error.status || 0, message });
        [...initialNames, "racks", "taskRuns"].forEach((resource) => warnings.push({
          resource,
          dependency: "serviceAccount",
          status: error.status || 0,
          message: "Collection was not attempted because NICo organization context could not be initialized"
        }));
        return {
          ...Object.fromEntries(initialNames.map((name) => [name, []])),
          racks: [],
          taskRuns: [],
          loadWarnings: warnings
        };
      }
      const entries = await Promise.all(initialNames.map(async (name) => [name, await loadCollection(name, {
        pageSize: defaultPageSize,
        ...(name === "instanceTypes" ? { includeAllocationStats: true } : {}),
        ...(name === "machines" ? { includeMetadata: true, orderBy: "ID_ASC" } : {})
      })]));
      const resources = { ...Object.fromEntries(entries), loadWarnings: warnings };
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
        ["racks", "taskRuns"].forEach((resource) => warnings.push({
          resource,
          dependency: "sites",
          status: siteCollectionWarning.status,
          message: scopeMessage
        }));
      }
      const siteScoped = await Promise.all(siteIds.map(async (siteId) => {
        const [racks, taskRuns] = await Promise.all([
          loadCollection("racks", { siteId, includeComponents: true, pageSize: defaultPageSize }, { siteId }),
          loadCollection("taskRuns", { siteId, pageSize: defaultPageSize }, { siteId })
        ]);
        const preserveSiteScope = (item) => item && typeof item === "object" && !item.siteId
          ? { ...item, siteId }
          : item;
        return { racks: racks.map(preserveSiteScope), taskRuns: taskRuns.map(preserveSiteScope) };
      }));
      resources.racks = siteScoped.flatMap((entry) => entry.racks);
      resources.taskRuns = siteScoped.flatMap((entry) => entry.taskRuns);
      return resources;
    }
  }

  return Object.freeze({ NicoApiClient, NicoApiError, NicoCollectionError, collectionPaths, defaultMaxCollectionPages, joinURL, queryString });
});
