// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function exposeRoutes(root, factory) {
  const routes = factory();
  if (typeof module === "object" && module.exports) module.exports = routes;
  if (root) root.NICO_ROUTES = routes;
})(typeof window !== "undefined" ? window : globalThis, function createRoutes() {
  "use strict";

  const perspectives = Object.freeze(["provider", "tenant", "read-only"]);
  const views = Object.freeze(["software-stack", "overview", "onboarding", "hardware", "platform", "sites", "machines", "tenants", "instances", "network", "configuration", "operations"]);
  const resourceDefinitions = Object.freeze(Object.fromEntries(Object.entries({
    task: { view: "operations", collection: "taskRuns" },
    repair: { view: "operations", collection: "repairs" },
    site: { view: "sites", collection: "sites" },
    machine: { view: "machines", collection: "machines" },
    tenant: { view: "tenants", collection: "tenantAccounts" },
    allocation: { view: "tenants", collection: "allocations" },
    instanceType: { view: "tenants", collection: "instanceTypes" },
    instance: { view: "instances", collection: "instances" },
    vpc: { view: "network", collection: "vpcs" },
    subnet: { view: "network", collection: "subnets" },
    vpcPrefix: { view: "network", collection: "vpcPrefixes" },
    infinibandPartition: { view: "network", collection: "infinibandPartitions" },
    nvLinkLogicalPartition: { view: "network", collection: "nvLinkLogicalPartitions" },
    component: { view: "platform", collection: "kubernetesComponents" },
    os: { view: "configuration", collection: "operatingSystems" },
    ssh: { view: "configuration", collection: "sshKeyGroups" },
    credential: { view: "configuration", collection: "credentials" }
  }).map(([kind, definition]) => [kind, Object.freeze(definition)])));
  const hardwareResources = Object.freeze(["expectedRacks", "expectedMachines", "expectedSwitches", "expectedPowerShelves", "racks", "trays", "tasks", "taskRules", "taskRuns"]);
  const legacyCollections = Object.freeze({
    ...Object.fromEntries(Object.entries(resourceDefinitions).map(([kind, definition]) => [definition.collection, kind])),
    tenants: "tenant"
  });
  const hasResource = (kind) => Object.prototype.hasOwnProperty.call(resourceDefinitions, kind);
  const safeText = (value) => typeof value === "string" && !/[\u0000-\u001f\u007f]/.test(value);
  const emptyRoute = () => ({ perspective: "", view: "overview", kind: "", id: "", siteId: "", hardwareResource: "", valid: false, legacy: false });

  function decoded(value, query = false) {
    const result = decodeURIComponent(query ? value.replaceAll("+", " ") : value);
    if (!safeText(result)) throw new Error("Invalid route text");
    return result;
  }

  // This module validates URL structure only. The app must still authorize
  // the requested perspective, site, and resource against the loaded identity.
  function parseHash(hash) {
    const route = emptyRoute();
    if (typeof hash !== "string") return route;
    try {
      const fragment = hash.startsWith("#") ? hash.slice(1) : hash;
      if (!fragment) return { ...route, valid: true, legacy: true };
      const separator = fragment.indexOf("?");
      const path = separator < 0 ? fragment : fragment.slice(0, separator);
      const query = separator < 0 ? "" : fragment.slice(separator + 1);
      if (!path) return route;
      const segments = path.split("/").map((segment) => decoded(segment));
      if (segments.some((segment) => !segment)) return route;
      let siteId = "";
      let siteSeen = false;
      for (const parameter of query.split("&").filter(Boolean)) {
        const equals = parameter.indexOf("=");
        const key = decoded(equals < 0 ? parameter : parameter.slice(0, equals), true);
        const value = decoded(equals < 0 ? "" : parameter.slice(equals + 1), true);
        if (key !== "site") continue;
        if (siteSeen || !value) return route;
        siteSeen = true;
        siteId = value;
      }
      let perspective = "";
      let legacy = true;
      if (perspectives.includes(segments[0])) {
        perspective = segments.shift();
        legacy = false;
      }
      const [viewOrCollection, target, id] = segments;
      let view = viewOrCollection;
      let kind = "";
      let resourceId = "";
      let hardwareResource = "";
      if (viewOrCollection === "racks") {
        if (segments.length !== 1 && !(legacy && segments.length === 2)
          && !(segments.length === 3 && target === "rack")) return route;
        view = "hardware";
        hardwareResource = "racks";
        resourceId = segments.length === 2 ? target : id || "";
        legacy = true;
      } else if (legacy && segments.length === 2 && Object.prototype.hasOwnProperty.call(legacyCollections, viewOrCollection)) {
        kind = legacyCollections[viewOrCollection];
        view = resourceDefinitions[kind].view;
        resourceId = target;
      } else {
        if (!views.includes(view) || segments.length > 3) return route;
        if (view === "hardware" && segments.length >= 2) {
          if (!hardwareResources.includes(target)) return route;
          hardwareResource = target;
          resourceId = id || "";
        } else if (segments.length > 1) {
          if (segments.length !== 3 || !hasResource(target) || resourceDefinitions[target].view !== view) return route;
          kind = target;
          resourceId = id;
        }
      }
      return { perspective, view, kind, id: resourceId, siteId, hardwareResource, valid: true, legacy };
    } catch {
      return route;
    }
  }

  function formatHash(options = {}) {
    if (!options || typeof options !== "object") return "";
    const { perspective, kind = "", id = "", siteId = "", hardwareResource = "" } = options;
    const view = options.view || (hardwareResource ? "hardware" : hasResource(kind) ? resourceDefinitions[kind].view : "overview");
    if (!perspectives.includes(perspective) || !views.includes(view)
      || ![kind, id, siteId, hardwareResource].every(safeText)) return "";
    const segments = [perspective, view];
    if (hardwareResource) {
      if (view !== "hardware" || kind || !hardwareResources.includes(hardwareResource)) return "";
      segments.push(hardwareResource);
      if (id) segments.push(id);
    } else if (kind) {
      if (!id || !hasResource(kind) || resourceDefinitions[kind].view !== view) return "";
      segments.push(kind, id);
    } else if (id) return "";
    try {
      return `#${segments.map(encodeURIComponent).join("/")}${siteId ? `?site=${encodeURIComponent(siteId)}` : ""}`;
    } catch {
      return "";
    }
  }

  return Object.freeze({ parseHash, formatHash, resourceDefinitions, hardwareResources, perspectives, views });
});
