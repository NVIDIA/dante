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
  assert.deepEqual(await client.loadWorkloads(), []);
  assert.equal(calls.length, 5);
  assert.ok(calls.every((url) => url.startsWith("/proxy/nico-k8s/")));
});
