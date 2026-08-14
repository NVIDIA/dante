// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function exposeKubernetesStatusClient(root, factory) {
  const exported = factory();
  if (typeof module === "object" && module.exports) module.exports = exported;
  if (root) root.NICO_KUBERNETES = exported;
})(typeof window !== "undefined" ? window : globalThis, function createKubernetesStatusClient() {
  "use strict";

  function joinURL(basePath, relativePath) {
    return `${String(basePath).replace(/\/+$/, "")}/${String(relativePath).replace(/^\/+/, "")}`;
  }

  class KubernetesStatusClient {
    constructor(options = {}) {
      this.basePath = options.basePath || "/proxy/nico-k8s/";
      this.fetch = options.fetch || globalThis.fetch?.bind(globalThis);
      if (!this.fetch) throw new Error("KubernetesStatusClient requires fetch");
    }

    async list(path) {
      const response = await this.fetch(joinURL(this.basePath, path), { headers: { Accept: "application/json" } });
      if (!response.ok) throw new Error(`Kubernetes API GET ${path} returned ${response.status}`);
      const document = await response.json();
      return Array.isArray(document.items) ? document.items : [];
    }

    async loadWorkloads() {
      const resources = await Promise.all([
        ["Deployment", await this.list("apis/apps/v1/deployments")],
        ["StatefulSet", await this.list("apis/apps/v1/statefulsets")],
        ["DaemonSet", await this.list("apis/apps/v1/daemonsets")],
        ["Job", await this.list("apis/batch/v1/jobs")],
        ["Pod", await this.list("api/v1/pods")]
      ]);
      return resources.flatMap(([kind, items]) => items.map((item) => ({ ...item, kind })));
    }
  }

  return Object.freeze({ KubernetesStatusClient, joinURL });
});
