// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const assert = require("node:assert/strict");
const test = require("node:test");
const mock = require("./mock-plugin.js");

function fixtureDocument() {
  return {
    schemaVersion: 1,
    source: { operationCount: 2 },
    fixtures: {
      "get-site": {
        operationId: "get-site",
        method: "GET",
        path: "/sites/{siteId}",
        status: 200,
        statusText: "OK",
        headers: { "Content-Type": "application/json", "X-DANTE-Mock": "true" },
        contentType: "application/json",
        body: { id: "baseline", name: "Demo Site" },
      },
      "PATCH /sites/{siteId}": {
        method: "PATCH",
        path: "/sites/{siteId}",
        status: 202,
        statusText: "Accepted",
        headers: { "Content-Type": "application/json", "X-DANTE-Mock": "true" },
        contentType: "application/json",
        body: { id: "baseline", name: "Demo Site", status: "Pending" },
      },
    },
    byMethodPath: {
      "GET /sites/{siteId}": "get-site",
      "PATCH /sites/{siteId}": "PATCH /sites/{siteId}",
    },
  };
}

function fakeSystem() {
  const calls = [];
  return {
    calls,
    specActions: {
      setRequest: (...args) => calls.push(["request", ...args]),
      setMutatedRequest: (...args) => calls.push(["mutated", ...args]),
      setResponse: (...args) => calls.push(["response", ...args]),
    },
    oas3Selectors: {
      requestBodyValue: () => ({ "application/json": { value: { name: "Updated Site" } } }),
    },
  };
}

test("selects operationId first and method/path as fallback", () => {
  const document = fixtureDocument();
  assert.equal(mock.selectFixture(document, "get-site", "DELETE", "/wrong").status, 200);
  assert.equal(mock.selectFixture(document, "", "patch", "/sites/{siteId}").status, 202);
});

test("executeRequest wrapper returns Swagger response without calling the original action or fetch", async () => {
  const document = fixtureDocument();
  const system = fakeSystem();
  let originalCalled = false;
  let fetchCalled = false;
  const originalFetch = global.fetch;
  global.fetch = () => {
    fetchCalled = true;
    throw new Error("network must not be used");
  };
  try {
    const plugin = mock.createSwaggerPlugin(document)();
    const wrapped = plugin.statePlugins.spec.wrapActions.executeRequest(
      () => {
        originalCalled = true;
      },
      system,
    );
    const response = await wrapped({
      pathName: "/sites/{siteId}",
      method: "get",
      operation: {
        toJS: () => ({
          operationId: "get-site",
          parameters: [{ in: "path", name: "siteId" }],
        }),
      },
      parameters: { siteId: "site-123" },
    });

    assert.equal(originalCalled, false);
    assert.equal(fetchCalled, false);
    assert.equal(response.status, 200);
    assert.equal(response.headers["X-DANTE-Mock"], "true");
    assert.equal(response.obj.id, "site-123");
    assert.match(response.url, /^mock:\/\/nico\/sites\/site-123$/);
    assert.equal(system.calls.filter(([name]) => name === "response").length, 1);
  } finally {
    global.fetch = originalFetch;
  }
});

test("write operations echo request fields and remain deterministic", async () => {
  const document = fixtureDocument();
  const args = {
    pathName: "/sites/{siteId}",
    method: "patch",
    operation: {
      toJS: () => ({ parameters: [{ in: "path", name: "siteId" }] }),
    },
    parameters: { siteId: "site-456" },
  };
  const first = await mock.executeMock(fakeSystem(), document, args);
  const second = await mock.executeMock(fakeSystem(), document, args);
  assert.deepEqual(first, second);
  assert.equal(first.status, 202);
  assert.equal(first.obj.id, "site-456");
  assert.equal(first.obj.name, "Updated Site");
});

test("resource identifiers are echoed when an organization path parameter is also present", async () => {
  const personalized = mock.personalizeFixture(
    fixtureDocument().fixtures["get-site"],
    {
      pathName: "/v2/org/{org}/nico/site/{siteId}",
      method: "get",
      operation: {
        parameters: [
          { in: "path", name: "org" },
          { in: "path", name: "siteId" },
        ],
      },
      parameters: { org: "demo-org", siteId: "site-789" },
    },
    {},
  );
  assert.equal(personalized.fixture.body.id, "site-789");
});

test("request interceptor permits only the local specification and blocks a real NICo endpoint", async () => {
  const interceptor = mock.createBlockedRequestInterceptor(
    "http://127.0.0.1:8888/proxy/nico-openapi/",
  );
  const local = await interceptor({ url: "./spec.yaml", headers: {} });
  assert.equal(local.headers.Authorization, "Bearer mock-token");
  await assert.rejects(
    interceptor({ url: "https://nico-rest-api.nico.svc.cluster.local/v2/org/demo/nico/site" }),
    /Mock Mode blocked network request/,
  );
  await assert.rejects(
    interceptor({ url: "http://127.0.0.1:8888/proxy/nico-rest/v2/org/demo/nico/site" }),
    /Mock Mode blocked network request/,
  );
});

test("curated fixture overrides replace bodies without mutating the baseline", () => {
  const baseline = fixtureDocument();
  const merged = mock.mergeFixtureDocuments(baseline, {
    fixtures: { "get-site": { body: { id: "curated", name: "Curated Site" } } },
  });
  assert.equal(merged.fixtures["get-site"].body.id, "curated");
  assert.equal(baseline.fixtures["get-site"].body.id, "baseline");
});
