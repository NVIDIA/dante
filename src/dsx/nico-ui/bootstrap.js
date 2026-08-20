// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(async function bootstrapNICoUI() {
  "use strict";

  const config = window.NICO_UI_CONFIG || {};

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

    const tokenProvider = () => config.developmentAuthEnabled
      ? ""
      : sessionStorage.getItem(config.bearerTokenStorageKey || "nico.jwt") || "";
    const nicoClient = new window.NICO_API.NicoApiClient({
      basePath: config.nicoApiBasePath,
      organization: config.organization,
      tokenProvider
    });
    const kubernetesResultPromise = config.kubernetesStatusEnabled
      ? new window.NICO_KUBERNETES.KubernetesStatusClient({ basePath: config.kubernetesApiBasePath })
        .loadWorkloads()
        .then((result) => ({ result }), (error) => ({ error }))
      : Promise.resolve(null);
    let rawNICoResources;
    try {
      rawNICoResources = await nicoClient.loadDashboardResources();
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
    const data = window.NICO_ADAPTERS.adaptNICoResources(rawNICoResources);
    data.kubernetesStatus = {
      enabled: Boolean(config.kubernetesStatusEnabled),
      available: false,
      complete: false,
      podsAvailable: false,
      error: ""
    };

    if (config.kubernetesStatusEnabled) {
      try {
        const outcome = await kubernetesResultPromise;
        if (outcome.error) throw outcome.error;
        const { result } = outcome;
        const failedKinds = new Set(result.warnings.map((warning) => warning.kind));
        const controllerKinds = ["Deployment", "StatefulSet", "DaemonSet", "Job"];
        data.kubernetesStatus.podsAvailable = !failedKinds.has("Pod");
        data.kubernetesComponents = window.NICO_ADAPTERS.adaptKubernetesWorkloads(
          result.workloads,
          Date.now(),
          { podsAvailable: data.kubernetesStatus.podsAvailable }
        );
        data.kubernetesStatus.available = controllerKinds.some((kind) => !failedKinds.has(kind));
        data.kubernetesStatus.complete = result.warnings.length === 0;
        data.kubernetesStatus.error = result.warnings.map((warning) => warning.message).join("; ");
        result.warnings.forEach((warning) => data.loadWarnings.push({
          resource: "kubernetesComponents",
          subresource: warning.kind,
          status: warning.status,
          message: warning.message
        }));
      } catch (error) {
        data.kubernetesStatus.error = String(error.message || error);
        data.loadWarnings.push({
          resource: "kubernetesComponents",
          status: error.status || 0,
          message: data.kubernetesStatus.error
        });
        console.warn("Kubernetes workload status is unavailable", error);
      }
    }

    window.NICO_RUNTIME = Object.freeze({ nicoClient });
    window.NICO_APP.initialize(data, {
      ...config,
      loadTaskRunDetail: async (id, siteId, options = {}) => {
        const detail = await nicoClient.getTaskRunDetail(id, siteId, options);
        if (!detail || typeof detail !== "object" || Array.isArray(detail)) return detail;
        return window.NICO_ADAPTERS.adaptTaskRun({ ...detail, siteId: detail?.siteId || siteId });
      }
    });
  } catch (error) {
    showFatalError(error);
  }
})();
