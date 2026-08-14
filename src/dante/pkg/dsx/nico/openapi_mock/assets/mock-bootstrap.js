// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function bootstrapNICoMock() {
  "use strict";

  async function loadJSON(path) {
    const response = await window.fetch(path, {
      credentials: "same-origin",
      cache: "no-store",
      headers: { Accept: "application/json" },
    });
    if (!response.ok) {
      throw new Error(`Unable to load ${path}: HTTP ${response.status}`);
    }
    return response.json();
  }

  window.addEventListener("load", async () => {
    const banner = document.getElementById("mock-mode-banner");
    const status = document.getElementById("mock-mode-status");
    try {
      const [baseline, overrides] = await Promise.all([
        loadJSON("./mock-fixtures.json"),
        loadJSON("./mock-overrides.json"),
      ]);
      const fixtures = window.DanteNicoMock.mergeFixtureDocuments(baseline, overrides);
      const operationCount = Object.keys(fixtures.fixtures).length;
      if (operationCount !== fixtures.source.operationCount) {
        throw new Error(
          `Fixture coverage mismatch: expected ${fixtures.source.operationCount}, loaded ${operationCount}`,
        );
      }

      window.ui = SwaggerUIBundle({
        url: "./spec.yaml",
        dom_id: "#swagger-ui",
        deepLinking: true,
        displayRequestDuration: true,
        persistAuthorization: false,
        validatorUrl: null,
        requestInterceptor: window.DanteNicoMock.createBlockedRequestInterceptor(window.location.href),
        presets: [SwaggerUIBundle.presets.apis, SwaggerUIStandalonePreset],
        plugins: [
          SwaggerUIBundle.plugins.DownloadUrl,
          window.DanteNicoMock.createSwaggerPlugin(fixtures),
        ],
        layout: "StandaloneLayout",
      });
      status.textContent = `${operationCount} operations covered; responses are stateless and deterministic.`;
    } catch (error) {
      banner.classList.add("mock-mode-error");
      status.textContent = `Mock initialization failed: ${error.message}`;
      throw error;
    }
  });
})();
