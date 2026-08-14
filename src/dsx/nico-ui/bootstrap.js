// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(async function bootstrapNICoUI() {
  "use strict";

  const config = window.NICO_UI_CONFIG || {};

  function showFatalError(error) {
    const target = document.getElementById("main-content") || document.body;
    target.innerHTML = `<section class="page active"><div class="notice notice-warning"><strong>NICo UI could not load.</strong> ${String(error.message || error)}</div><p>No database fallback was attempted. Configure a valid NICo API endpoint and JWT, or explicitly select mock mode for local UI development.</p></section>`;
    console.error(error);
  }

  try {
    if (config.dataMode === "mock") {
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
    const rawNICoResources = await nicoClient.loadDashboardResources();
    const data = window.NICO_ADAPTERS.adaptNICoResources(rawNICoResources);

    if (config.kubernetesStatusEnabled) {
      try {
        const kubernetes = new window.NICO_KUBERNETES.KubernetesStatusClient({ basePath: config.kubernetesApiBasePath });
        data.kubernetesComponents = window.NICO_ADAPTERS.adaptKubernetesWorkloads(await kubernetes.loadWorkloads());
      } catch (error) {
        console.warn("Kubernetes workload status is unavailable", error);
      }
    }

    window.NICO_APP.initialize(data, config);
    window.NICO_RUNTIME = Object.freeze({ nicoClient });
  } catch (error) {
    showFatalError(error);
  }
})();
