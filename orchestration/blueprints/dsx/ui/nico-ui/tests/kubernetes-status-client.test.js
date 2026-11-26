// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const { KubernetesStatusClient } = require("../api/kubernetes-status-client.js");

test("Kubernetes client uses only the separately configured API path", async () => {
  const calls = [];
  const client = new KubernetesStatusClient({
    basePath: "/proxy/nico-k8s/",
    fetch: async (url) => {
      calls.push(url);
      return new Response('{"items":[]}', { status: 200 });
    }
  });
  assert.deepEqual(await client.loadWorkloads(), { workloads: [], warnings: [], succeeded: 5, total: 5 });
  assert.equal(calls.length, 5);
  assert.ok(calls.every((url) => url.startsWith("/proxy/nico-k8s/")));
});

test("Kubernetes client preserves successful workload kinds and identifies each failed collection", async () => {
  const client = new KubernetesStatusClient({
    basePath: "/proxy/nico-k8s/",
    fetch: async (url) => url.endsWith("/daemonsets")
      ? new Response('{"message":"unavailable"}', { status: 503 })
      : new Response(JSON.stringify({ items: [{ metadata: { name: url.split("/").at(-1) } }] }), { status: 200 })
  });

  const result = await client.loadWorkloads();

  assert.equal(result.succeeded, 4);
  assert.equal(result.workloads.length, 4);
  assert.deepEqual(result.warnings, [{
    kind: "DaemonSet",
    path: "apis/apps/v1/daemonsets",
    status: 503,
    message: "Kubernetes API GET apis/apps/v1/daemonsets returned 503"
  }]);
});
