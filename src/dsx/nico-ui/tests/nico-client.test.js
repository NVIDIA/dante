// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const { NicoApiClient, NicoApiError, queryString } = require("../api/nico-client.js");

test("queryString repeats array parameters and omits empty values", () => {
  assert.equal(queryString({ status: ["Ready", "Pending"], pageSize: 100, query: "" }), "?status=Ready&status=Pending&pageSize=100");
});

test("client routes hardware inventory through the versioned NICo API", async () => {
  const calls = [];
  const client = new NicoApiClient({
    basePath: "/proxy/nico-rest/",
    organization: "test org",
    tokenProvider: () => "token-value",
    fetch: async (url, options) => {
      calls.push({ url, options });
      return new Response("[]", { status: 200, headers: { "Content-Type": "application/json" } });
    }
  });
  await client.list("machines", { siteId: "site-1" });
  assert.equal(calls[0].url, "/proxy/nico-rest/v2/org/test%20org/nico/machine?siteId=site-1");
  assert.equal(calls[0].options.headers.get("Authorization"), "Bearer token-value");
});

test("client never falls back when NICo returns an error", async () => {
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async () => new Response('{"message":"forbidden"}', { status: 403 })
  });
  await assert.rejects(() => client.list("sites"), (error) => error instanceof NicoApiError && error.status === 403);
});

test("dashboard loading isolates failed live collections without using fallback data", async () => {
	const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
		fetch: async (url) => {
			calls.push(url);
			return url.includes("/subnet?")
				? new Response('{"message":"tenant is not configured"}', { status: 400 })
				: new Response("[]", { status: 200 });
		}
  });
  const resources = await client.loadDashboardResources();
	assert.equal(calls[0], "/proxy/nico-rest/v2/org/test-org/nico/service-account/current");
  assert.deepEqual(resources.subnets, []);
  assert.deepEqual(resources.sites, []);
  assert.deepEqual(resources.loadWarnings, [{ resource: "subnets", status: 400, message: "tenant is not configured" }]);
});

test("dashboard waits for service-account initialization before collections", async () => {
	let initialized = false;
	const client = new NicoApiClient({
		organization: "test-org",
		fetch: async (url) => {
			if (url.endsWith("/service-account/current")) {
				initialized = true;
				return new Response('{"enabled":true}', { status: 200 });
			}
			assert.equal(initialized, true);
			return new Response("[]", { status: 200 });
		}
	});

	await client.loadDashboardResources();
});

test("CRUD methods preserve the NICo resource boundary", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url, options) => {
      calls.push([url, options.method, options.body]);
      return new Response("{}", { status: 200 });
    }
  });
  await client.create("machines", { name: "host-1" });
  await client.update("machines", "host/1", { isInMaintenance: true });
  await client.remove("machines", "host/1");
  assert.deepEqual(calls.map((call) => call.slice(0, 2)), [
    ["/proxy/nico-rest/v2/org/test-org/nico/machine", "POST"],
    ["/proxy/nico-rest/v2/org/test-org/nico/machine/host%2F1", "PATCH"],
    ["/proxy/nico-rest/v2/org/test-org/nico/machine/host%2F1", "DELETE"]
  ]);
});
