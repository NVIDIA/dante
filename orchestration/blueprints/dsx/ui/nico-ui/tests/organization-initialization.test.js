// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const { NicoApiClient } = require("../api/nico-client.js");

const initializedContext = { enabled: true, infrastructureProviderId: "provider-1", tenantId: "tenant-1" };
const json = (value, status = 200) => new Response(JSON.stringify(value), { status });

test("refresh observes deleted and invited accounts without recreating or accepting them", async () => {
  let accounts = [];
  let initializerCalls = 0;
  let roleRevision = 1;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      const pathname = new URL(url, "http://nico.test").pathname;
      if (pathname.endsWith("/service-account/current")) {
        initializerCalls += 1;
        // Model the canonical endpoint's create-if-absent and acceptance effects.
        if (!accounts.length) accounts.push({ id: "account-1", status: "Ready" });
        accounts.forEach((account) => { account.status = "Ready"; });
        return json(initializedContext);
      }
      if (pathname.endsWith("/infrastructure-provider/current")) return json({ id: "provider-1", revision: roleRevision });
      if (pathname.endsWith("/tenant/current")) return json({ id: "tenant-1", revision: roleRevision });
      if (pathname.endsWith("/tenant/account")) return json(accounts);
      return json([]);
    }
  });

  const first = await client.loadDashboardResources();
  assert.deepEqual(first.tenantAccounts, [{ id: "account-1", status: "Ready" }]);
  accounts = [];
  roleRevision = 2;
  const deleted = await client.loadDashboardResources();
  assert.deepEqual(deleted.tenantAccounts, []);
  assert.equal(deleted.currentProvider.revision, 2);
  assert.equal(deleted.currentTenant.revision, 2);

  accounts = [{ id: "account-2", status: "Invited" }];
  const invited = await client.loadDashboardResources();
  assert.deepEqual(invited.tenantAccounts, [{ id: "account-2", status: "Invited" }]);
  assert.deepEqual(accounts, invited.tenantAccounts);
  accounts[0].status = "Ready";
  const accepted = await client.loadDashboardResources();
  assert.equal(accepted.tenantAccounts[0].status, "Ready");
  assert.equal(initializerCalls, 1);
});

test("concurrent dashboard refreshes share initialization and wait before reading resources", async () => {
  let completeInitialization;
  let startedInitialization;
  const started = new Promise((resolve) => { startedInitialization = resolve; });
  const pending = new Promise((resolve) => { completeInitialization = resolve; });
  let initializerCalls = 0;
  let collectionCalls = 0;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) {
        initializerCalls += 1;
        startedInitialization();
        return pending;
      }
      collectionCalls += 1;
      if (url.endsWith("/infrastructure-provider/current")) return json({ id: "provider-1" });
      if (url.endsWith("/tenant/current")) return json({ id: "tenant-1" });
      return json([]);
    }
  });
  const first = client.loadDashboardResources();
  const second = client.loadDashboardResources();
  await started;
  assert.equal(initializerCalls, 1);
  assert.equal(collectionCalls, 0);
  completeInitialization(json(initializedContext));
  const results = await Promise.all([first, second]);
  assert.equal(initializerCalls, 1);
  assert.ok(collectionCalls > 0);
  assert.deepEqual(results[0].loadWarnings, []);
  assert.deepEqual(results[1].loadWarnings, []);
});

test("failed or malformed initialization retries without caching unavailable context", async (t) => {
  for (const failure of [json({ message: "unavailable" }, 503), json({ message: "unauthorized" }, 401), json({ enabled: "invalid" })]) {
    await t.test(`response ${failure.status}`, async () => {
      let calls = 0;
      const client = new NicoApiClient({
        organization: "test-org",
        fetch: async () => ++calls === 1 ? failure : json(initializedContext)
      });
      await assert.rejects(client.initializeOrganization());
      assert.deepEqual(await client.initializeOrganization(), initializedContext);
      assert.deepEqual(await client.initializeOrganization(), initializedContext);
      assert.equal(calls, 2);
    });
  }
});

test("initialization changes with API path, organization, or authentication token", async () => {
  let token = "session-a";
  const calls = [];
  const client = new NicoApiClient({
    organization: "first-org",
    tokenProvider: () => token,
    fetch: async (url, options) => {
      calls.push({ url, authorization: options.headers.get("Authorization") });
      return json(initializedContext);
    }
  });
  await client.initializeOrganization();
  await client.initializeOrganization();
  client.basePath = "/second-proxy/";
  await client.initializeOrganization();
  client.organization = "second-org";
  await client.initializeOrganization();
  token = "session-b";
  await client.initializeOrganization();
  await client.initializeOrganization();
  assert.deepEqual(calls, [
    { url: "/proxy/nico-rest/v2/org/first-org/nico/service-account/current", authorization: "Bearer session-a" },
    { url: "/second-proxy/v2/org/first-org/nico/service-account/current", authorization: "Bearer session-a" },
    { url: "/second-proxy/v2/org/second-org/nico/service-account/current", authorization: "Bearer session-a" },
    { url: "/second-proxy/v2/org/second-org/nico/service-account/current", authorization: "Bearer session-b" }
  ]);
});

test("old initialization failure cannot evict a successful newer context", async () => {
  let rejectOld;
  let startedOld;
  const started = new Promise((resolve) => { startedOld = resolve; });
  const pending = new Promise((resolve, reject) => { rejectOld = reject; });
  let calls = 0;
  const client = new NicoApiClient({
    organization: "old-org",
    fetch: async () => {
      calls += 1;
      if (calls === 1) {
        startedOld();
        return pending;
      }
      return json(initializedContext);
    }
  });
  const old = client.initializeOrganization();
  const rejected = assert.rejects(old, /old request failed/);
  await started;
  client.organization = "new-org";
  await client.initializeOrganization();
  rejectOld(new Error("old request failed"));
  await rejected;
  await client.initializeOrganization();
  assert.equal(calls, 2);
});

test("cached initialization keeps authorization failures on live role and collection reads visible", async () => {
  let expired = false;
  let initializerCalls = 0;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) {
        initializerCalls += 1;
        return json(initializedContext);
      }
      if (expired) return json({ message: "session expired" }, 401);
      if (url.endsWith("/infrastructure-provider/current")) return json({ id: "provider-1" });
      if (url.endsWith("/tenant/current")) return json({ id: "tenant-1" });
      return json([]);
    }
  });
  await client.loadDashboardResources();
  expired = true;
  const resources = await client.loadDashboardResources();
  assert.equal(initializerCalls, 1);
  assert.equal(resources.currentProvider, null);
  assert.equal(resources.currentTenant, null);
  assert.ok(resources.loadWarnings.some((warning) => warning.resource === "currentProvider" && warning.status === 401));
  assert.ok(resources.loadWarnings.some((warning) => warning.resource === "tenantAccounts" && warning.status === 401));
});
