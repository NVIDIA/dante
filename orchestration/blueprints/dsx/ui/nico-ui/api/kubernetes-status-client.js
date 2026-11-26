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
      if (!response.ok) {
        const error = new Error(`Kubernetes API GET ${path} returned ${response.status}`);
        error.status = response.status;
        throw error;
      }
      const document = await response.json();
      return Array.isArray(document.items) ? document.items : [];
    }

    async loadWorkloads() {
      const collections = [
        ["Deployment", "apis/apps/v1/deployments"],
        ["StatefulSet", "apis/apps/v1/statefulsets"],
        ["DaemonSet", "apis/apps/v1/daemonsets"],
        ["Job", "apis/batch/v1/jobs"],
        ["Pod", "api/v1/pods"]
      ];
      const results = await Promise.allSettled(collections.map(([, path]) => this.list(path)));
      const warnings = [];
      const workloads = [];
      results.forEach((result, index) => {
        const [kind, path] = collections[index];
        if (result.status === "fulfilled") {
          workloads.push(...result.value.map((item) => ({ ...item, kind })));
          return;
        }
        warnings.push({
          kind,
          path,
          status: result.reason?.status || 0,
          message: String(result.reason?.message || result.reason)
        });
      });
      return { workloads, warnings, succeeded: collections.length - warnings.length, total: collections.length };
    }
  }

  return Object.freeze({ KubernetesStatusClient, joinURL });
});
