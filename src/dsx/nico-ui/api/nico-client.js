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

  class NicoApiClient {
    constructor(options = {}) {
      this.basePath = options.basePath || "/proxy/nico-rest/";
      this.organization = options.organization || "";
      this.tokenProvider = options.tokenProvider || (() => "");
      this.fetch = options.fetch || globalThis.fetch?.bind(globalThis);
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

    async request(method, path, options = {}) {
      const headers = new Headers(options.headers || {});
      headers.set("Accept", "application/json");
      const token = await this.tokenProvider();
      if (token) headers.set("Authorization", token.startsWith("Bearer ") ? token : `Bearer ${token}`);
      let body;
      if (options.body !== undefined) {
        headers.set("Content-Type", "application/json");
        body = JSON.stringify(options.body);
      }
      const response = await this.fetch(`${path}${queryString(options.query)}`, { method, headers, body });
      const text = await response.text();
      let payload = null;
      if (text) {
        try { payload = JSON.parse(text); } catch { payload = text; }
      }
      if (!response.ok) {
        throw new NicoApiError(`NICo API ${method} ${path} returned ${response.status}`, response.status, payload);
      }
      return payload;
    }

    list(resource, query) {
      return this.request("GET", this.resourcePath(resource), { query });
    }

    create(resource, body) {
      return this.request("POST", this.resourcePath(resource), { body });
    }

    get(resource, id) {
      return this.request("GET", joinURL(this.resourcePath(resource), encodeURIComponent(id)));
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
      // NICo service-account mode initializes the provider and tenant context
      // for this organization through its current-service-account endpoint.
      // Tenant-scoped collection calls fail until this bootstrap completes.
      await this.initializeOrganization();
      const entries = await Promise.all(initialNames.map(async (name) => {
        try {
          return [name, await this.list(name, { pageSize: 100 })];
        } catch (error) {
          warnings.push({ resource: name, status: error.status || 0, message: error.body?.message || error.message });
          return [name, []];
        }
      }));
      const resources = { ...Object.fromEntries(entries), loadWarnings: warnings };
      const sites = Array.isArray(resources.sites) ? resources.sites : [];
      const siteScoped = await Promise.all(sites.map(async (site) => {
        const loadSiteResource = async (resource, query) => {
          try {
            return await this.list(resource, query);
          } catch (error) {
            warnings.push({ resource, siteId: site.id, status: error.status || 0, message: error.body?.message || error.message });
            return [];
          }
        };
        const [racks, taskRuns] = await Promise.all([
          loadSiteResource("racks", { siteId: site.id, includeComponents: true, pageSize: 100 }),
          loadSiteResource("taskRuns", { siteId: site.id, pageSize: 100 })
        ]);
        return { racks: Array.isArray(racks) ? racks : [], taskRuns: Array.isArray(taskRuns) ? taskRuns : [] };
      }));
      resources.racks = siteScoped.flatMap((entry) => entry.racks);
      resources.taskRuns = siteScoped.flatMap((entry) => entry.taskRuns);
      return resources;
    }
  }

  return Object.freeze({ NicoApiClient, NicoApiError, collectionPaths, joinURL, queryString });
});
