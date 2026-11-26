// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const bootstrapSource = fs.readFileSync(path.join(__dirname, "../bootstrap.js"), "utf8");

async function bootstrap({ config = {}, nicoResponses = [], kubernetesResponses = [] } = {}) {
  const calls = { nico: 0, kubernetes: 0 };
  const initializations = [];
  const errors = [];
  let token = "";
  const nextResponse = async (responses, kind) => {
    const response = responses[calls[kind]++];
    if (response instanceof Error) throw response;
    return response;
  };
  const window = {
    NICO_UI_CONFIG: { kubernetesStatusEnabled: true, ...config },
    NICO_API: {
      collectionPaths: { sites: "site", instances: "instance" },
      NicoApiClient: class {
        loadDashboardResources() { return nextResponse(nicoResponses, "nico"); }
      }
    },
    NICO_KUBERNETES: {
      KubernetesStatusClient: class {
        loadWorkloads() { return nextResponse(kubernetesResponses, "kubernetes"); }
      }
    },
    NICO_ADAPTERS: {
      adaptNICoResources: (raw) => ({ ...raw, loadWarnings: [...(raw.loadWarnings || [])] }),
      adaptKubernetesWorkloads: (workloads, _now, options) => workloads.map((workload) => ({ ...workload, ...options }))
    },
    NICO_APP: {
      initialize: (data, options) => {
        initializations.push({ data, options });
        return { updateBackgroundResources(resource, patch, warnings = []) {
          Object.assign(data, patch);
          data.loadWarnings = [...data.loadWarnings.filter((warning) => warning.resource !== resource), ...warnings];
        } };
      },
      developmentAuthorizationRoles: (_config, resources) => resources.testRoles || []
    }
  };
  const document = { documentElement: { dataset: {} }, body: {}, getElementById: () => null };
  await vm.runInNewContext(bootstrapSource, {
    window,
    document,
    sessionStorage: { getItem: () => token },
    atob,
    console: { warn() {}, error: (error) => errors.push(error) }
  });
  assert.deepEqual(errors, [], "bootstrap should not fail fatally");
  assert.equal(initializations.length, 1);
  return {
    ...initializations[0],
    calls,
    setRoles: (roles) => { token = `header.${Buffer.from(JSON.stringify({ roles })).toString("base64url")}.signature`; }
  };
}

test("each reload refreshes NICo collections, Kubernetes workloads, and authorization roles", async () => {
  const app = await bootstrap({
    nicoResponses: [
      { sites: [{ id: "old-site" }], instances: [{ id: "old-instance" }] },
      { sites: [{ id: "new-site" }], instances: [{ id: "new-instance" }] }
    ],
    kubernetesResponses: [
      { workloads: [{ id: "old-workload" }], warnings: [] },
      { workloads: [{ id: "new-workload" }], warnings: [] }
    ]
  });
  assert.equal(app.data.kubernetesComponents[0].id, "old-workload");
  assert.equal(app.data.kubernetesStatus.complete, true);
  const sharedRoles = app.options.authorizationRoles;
  app.setRoles(["PROVIDER_VIEWER"]);

  const refreshed = await app.options.reloadNICoResources();

  assert.deepEqual(app.calls, { nico: 2, kubernetes: 2 });
  assert.equal(refreshed.sites[0].id, "new-site");
  assert.equal(refreshed.instances[0].id, "new-instance");
  assert.equal(refreshed.kubernetesComponents[0].id, "new-workload");
  assert.equal(refreshed.kubernetesComponents[0].podsAvailable, true);
  assert.deepEqual(Array.from(refreshed.authorization.roles), ["PROVIDER_VIEWER"]);
  assert.strictEqual(app.options.authorizationRoles, sharedRoles);
  assert.deepEqual(Array.from(sharedRoles), ["PROVIDER_VIEWER"]);
});

test("reload preserves partial Kubernetes results and clears unavailable stale workloads", async () => {
  const unavailable = Object.assign(new Error("Kubernetes connection failed"), { status: 503 });
  const app = await bootstrap({
    nicoResponses: [{ sites: [] }, { sites: [] }, { sites: [] }],
    kubernetesResponses: [
      { workloads: [{ id: "old-workload" }], warnings: [] },
      { workloads: [{ id: "new-deployment" }], warnings: [{ kind: "Pod", status: 403, message: "Pods forbidden" }] },
      unavailable
    ]
  });

  const partial = await app.options.reloadNICoResources();
  assert.equal(partial.kubernetesComponents[0].id, "new-deployment");
  assert.equal(partial.kubernetesComponents[0].podsAvailable, false);
  assert.equal(partial.kubernetesStatus.available, true);
  assert.equal(partial.kubernetesStatus.complete, false);
  assert.equal(partial.loadWarnings[0].subresource, "Pod");

  const failed = await app.options.reloadNICoResources();
  assert.equal(failed.kubernetesComponents.length, 0);
  assert.equal(failed.kubernetesStatus.available, false);
  assert.equal(failed.kubernetesStatus.complete, false);
  assert.equal(failed.kubernetesStatus.podsAvailable, false);
  assert.equal(failed.kubernetesStatus.error, unavailable.message);
  assert.equal(failed.loadWarnings[0].status, 503);
});

test("NICo initialization failure retains Kubernetes data while reload failure rejects until recovery", async () => {
  const unavailable = Object.assign(new Error("NICo connection failed"), { status: 503 });
  const app = await bootstrap({
    config: { developmentAuthEnabled: true },
    nicoResponses: [unavailable, unavailable, { sites: [{ id: "recovered-site" }], testRoles: ["TENANT_ADMIN"] }],
    kubernetesResponses: [1, 2, 3].map((sequence) => ({ workloads: [{ id: `workload-${sequence}` }], warnings: [] }))
  });
  assert.equal(app.data.loadWarnings[0].resource, "nicoApi");
  assert.equal(app.data.kubernetesComponents[0].id, "workload-1");

  assert.equal(app.data.loadWarnings.length, 3);
  assert.equal(app.data.loadWarnings[1].dependency, "nicoApi");
  assert.equal(app.data.sites.length, 0);
  await assert.rejects(app.options.reloadNICoResources(), (error) => error === unavailable);

  const recovered = await app.options.reloadNICoResources();
  assert.equal(recovered.loadWarnings.length, 0);
  assert.equal(recovered.sites[0].id, "recovered-site");
  assert.equal(recovered.kubernetesComponents[0].id, "workload-3");
  assert.deepEqual(Array.from(app.options.authorizationRoles), ["TENANT_ADMIN"]);
});

test("disabled Kubernetes status is not requested during initialization or reload", async () => {
  const app = await bootstrap({ config: { kubernetesStatusEnabled: false }, nicoResponses: [{ sites: [] }, { sites: [] }] });
  const refreshed = await app.options.reloadNICoResources();
  assert.deepEqual(app.calls, { nico: 2, kubernetes: 0 });
  assert.equal(refreshed.kubernetesComponents.length, 0);
  assert.equal(refreshed.kubernetesStatus.enabled, false);
});

test("portable server identity refreshes its observed authorization without browser JWTs", async () => {
  const app = await bootstrap({ config: { serverAuthEnabled: true, kubernetesStatusEnabled: false },
    nicoResponses: [{ testRoles: ["PROVIDER_ADMIN", "TENANT_ADMIN"] }, { testRoles: ["TENANT_ADMIN"] }] });
  assert.deepEqual(Array.from(app.options.authorizationRoles), ["PROVIDER_ADMIN", "TENANT_ADMIN"]);
  app.setRoles(["PROVIDER_VIEWER"]); // Stale browser credentials must be ignored in server auth mode.
  await app.options.reloadNICoResources();
  assert.deepEqual(Array.from(app.options.authorizationRoles), ["TENANT_ADMIN"]);
});
