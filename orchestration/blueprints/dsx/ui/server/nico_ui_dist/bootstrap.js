// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(async function bootstrapNICoUI() {
  "use strict";

  const config = window.NICO_UI_CONFIG || {};

  function jwtRoles(token) {
    const explicit = Array.isArray(config.authorizationRoles) ? config.authorizationRoles : [];
    if (explicit.length) return explicit;
    const encoded = String(token || "").replace(/^Bearer\s+/i, "").split(".")[1];
    if (!encoded) return [];
    try {
      const normalized = encoded.replaceAll("-", "+").replaceAll("_", "/");
      const payload = JSON.parse(atob(normalized.padEnd(Math.ceil(normalized.length / 4) * 4, "=")));
      const nestedResourceRoles = Object.values(payload.resource_access || {}).flatMap((entry) => Array.isArray(entry?.roles) ? entry.roles : []);
      const values = [payload.roles, payload.role, payload.realm_access?.roles, nestedResourceRoles].flatMap((value) => Array.isArray(value) ? value : typeof value === "string" ? [value] : []);
      return [...new Set(values.map((role) => String(role).toUpperCase()).filter((role) => /(?:PROVIDER_ADMIN|PROVIDER_VIEWER|TENANT_ADMIN)$/.test(role)))];
    } catch {
      return [];
    }
  }

  function escapeHTML(value) {
    return String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#039;");
  }

  function showFatalError(error) {
    document.documentElement.dataset.nicoDataMode = "error";
    const target = document.getElementById("main-content") || document.body;
    target.innerHTML = `<section class="page active"><div class="notice notice-warning"><strong>NICo UI could not load.</strong> ${escapeHTML(error.message || error)}</div><p>No database fallback was attempted. Configure a valid NICo API endpoint and JWT, or explicitly select mock mode for local UI development.</p></section>`;
    console.error(error);
  }

  function loadMockFixture() {
    return new Promise((resolve, reject) => {
      const script = document.createElement("script");
      script.src = "./mock-data.js";
      script.addEventListener("load", resolve, { once: true });
      script.addEventListener("error", () => reject(new Error("Explicit NICo mock fixture could not be loaded")), { once: true });
      document.head.appendChild(script);
    });
  }

  try {
    if (config.dataMode === "mock") {
      if (!window.NICO_MOCK_DATA) await loadMockFixture();
      window.NICO_APP.initialize(window.NICO_MOCK_DATA, config);
      return;
    }

    const tokenProvider = () => config.developmentAuthEnabled || config.serverAuthEnabled
      ? ""
      : sessionStorage.getItem(config.bearerTokenStorageKey || "nico.jwt") || "";
    const nicoClient = new window.NICO_API.NicoApiClient({
      basePath: config.nicoApiBasePath,
      organization: config.organization,
      tokenProvider
    });
    const resolveAuthorizationRoles = async (resources) => {
      if (resources.loadWarnings?.some((warning) => warning.status === 401)) return [];
      const roles = jwtRoles(await tokenProvider());
      if (!roles.length && (config.developmentAuthEnabled === true || config.serverAuthEnabled === true)) {
        roles.push(...window.NICO_APP.developmentAuthorizationRoles(config, resources));
      }
      return roles;
    };
    let rawNICoResources;
    try {
      rawNICoResources = await nicoClient.loadDashboardResources({ includeActivity: false, canReadHardware: async (resources) => (await resolveAuthorizationRoles(resources)).some((role) => String(role).toUpperCase().endsWith("PROVIDER_ADMIN")) });
    } catch (error) {
      const status = error.status || 0;
      const message = String(error.body?.message || error.message || error);
      const names = Object.keys(window.NICO_API.collectionPaths);
      rawNICoResources = {
        ...Object.fromEntries(names.map((name) => [name, []])),
        loadWarnings: [
          { resource: "nicoApi", status, message },
          ...names.map((resource) => ({
            resource,
            dependency: "nicoApi",
            status,
            message: "Collection was not completed because NICo initialization failed"
          }))
        ]
      };
    }
    const authorizationRoles = await resolveAuthorizationRoles(rawNICoResources);
    rawNICoResources.authorization = { roles: authorizationRoles };
    const data = window.NICO_ADAPTERS.adaptNICoResources(rawNICoResources);
    data.kubernetesComponents = [];
    data.kubernetesStatus = {
      enabled: Boolean(config.kubernetesStatusEnabled),
      loading: Boolean(config.kubernetesStatusEnabled),
      available: false,
      complete: false,
      podsAvailable: false,
      error: ""
    };

    async function finishKubernetesLoad(application) {
      if (!config.kubernetesStatusEnabled) return;
      const patch = { kubernetesComponents: [], kubernetesStatus: { enabled: true, available: false, complete: false, podsAvailable: false, error: "", loading: false } };
      const warnings = [];
      try {
        const result = await new window.NICO_KUBERNETES.KubernetesStatusClient({ basePath: config.kubernetesApiBasePath }).loadWorkloads();
        const failedKinds = new Set(result.warnings.map((warning) => warning.kind));
        const controllerKinds = ["Deployment", "StatefulSet", "DaemonSet", "Job"];
        patch.kubernetesStatus.podsAvailable = !failedKinds.has("Pod");
        patch.kubernetesComponents = window.NICO_ADAPTERS.adaptKubernetesWorkloads(
          result.workloads,
          Date.now(),
          { podsAvailable: patch.kubernetesStatus.podsAvailable }
        );
        patch.kubernetesStatus.available = controllerKinds.some((kind) => !failedKinds.has(kind));
        patch.kubernetesStatus.complete = result.warnings.length === 0;
        patch.kubernetesStatus.error = result.warnings.map((warning) => warning.message).join("; ");
        result.warnings.forEach((warning) => warnings.push({
          resource: "kubernetesComponents",
          subresource: warning.kind,
          status: warning.status,
          message: warning.message
        }));
      } catch (error) {
        patch.kubernetesStatus.error = String(error.message || error);
        warnings.push({
          resource: "kubernetesComponents",
          status: error.status || 0,
          message: patch.kubernetesStatus.error
        });
        console.warn("Kubernetes workload status is unavailable", error);
      }
      application?.updateBackgroundResources?.("kubernetesComponents", patch, warnings);
      return { ...patch, loadWarnings: warnings };
    }

    window.NICO_RUNTIME = Object.freeze({ nicoClient });
    let application;
    let auditPromise = null;
    let auditGeneration = 0;
    const auditContext = (resources, roles) => JSON.stringify([
      resources.activityDeferred === true, resources.currentProvider?.id, resources.currentTenant?.id,
      resources.serviceAccount?.infrastructureProviderId, resources.serviceAccount?.tenantId, [...roles].sort()
    ]);
    let currentAuditContext = auditContext(rawNICoResources, authorizationRoles);
    function loadAuditActivity() {
      if (auditPromise) return auditPromise;
      const generation = ++auditGeneration;
      application.updateBackgroundResources("activity", { activityLoading: true });
      auditPromise = (async () => {
        let activity = [];
        const warnings = [];
        try { activity = await nicoClient.listAll("activity"); }
        catch (error) {
          activity = Array.isArray(error.partialItems) ? error.partialItems : [];
          warnings.push({ resource: "activity", status: error.status || 0,
            message: error.status === 403 ? "Forbidden for the current API authorization context" : String(error.message || error),
            ...(activity.length ? { partialCount: activity.length } : {}) });
        }
        if (generation !== auditGeneration) return;
        const adapted = window.NICO_ADAPTERS.adaptNICoResources({ activity });
        application.updateBackgroundResources("activity", { activity: adapted.activity, activityLoading: false }, warnings);
      })().finally(() => { if (generation === auditGeneration) auditPromise = null; });
      return auditPromise;
    }
    application = window.NICO_APP.initialize(data, {
      ...config,
      nicoClient,
      authorizationRoles,
      reloadNICoResources: async () => {
        void finishKubernetesLoad(application);
        const refreshed = await nicoClient.loadDashboardResources({ includeActivity: false, canReadHardware: async (resources) => (await resolveAuthorizationRoles(resources)).some((role) => String(role).toUpperCase().endsWith("PROVIDER_ADMIN")) });
        const refreshedRoles = await resolveAuthorizationRoles(refreshed);
        const nextAuditContext = auditContext(refreshed, refreshedRoles);
        if (nextAuditContext !== currentAuditContext) {
          currentAuditContext = nextAuditContext;
          auditGeneration++;
          auditPromise = null;
          application.updateBackgroundResources("activity", { activity: [], activityLoading: refreshed.activityDeferred === true });
        }
        if (refreshed.activityDeferred) void loadAuditActivity();
        authorizationRoles.splice(0, authorizationRoles.length, ...refreshedRoles);
        refreshed.authorization = { roles: refreshedRoles };
        const next = window.NICO_ADAPTERS.adaptNICoResources(refreshed);
        next.kubernetesComponents = data.kubernetesComponents;
        next.kubernetesStatus = data.kubernetesStatus;
        next.loadWarnings.push(...data.loadWarnings.filter((warning) => warning.resource === "kubernetesComponents"));
        return next;
      },
      loadTaskRunDetail: async (id, siteId, options = {}) => {
        const detail = await nicoClient.getTaskRunDetail(id, siteId, options);
        if (!detail || typeof detail !== "object" || Array.isArray(detail)) return detail;
        return window.NICO_ADAPTERS.adaptTaskRun({ ...detail, siteId: detail?.siteId || siteId });
      }
    });
    if (rawNICoResources.activityDeferred) void loadAuditActivity();
    await finishKubernetesLoad(application);
  } catch (error) {
    showFatalError(error);
  }
})();
