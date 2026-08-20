// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const { NicoApiClient, NicoApiError, NicoCollectionError, defaultMaxCollectionPages, queryString } = require("../api/nico-client.js");

test("queryString repeats array parameters and omits empty values", () => {
  assert.equal(queryString({ status: ["Ready", "Pending"], pageSize: 100, query: "" }), "?status=Ready&status=Pending&pageSize=100");
  assert.equal(defaultMaxCollectionPages, 100);
});

test("listAll bounds endless unique pages and preserves every completed page", async () => {
  const requestedPages = [];
  const client = new NicoApiClient({
    organization: "test-org",
    maxCollectionPages: 2,
    fetch: async (url) => {
      const pageNumber = Number(new URL(url, "http://nico.test").searchParams.get("pageNumber"));
      requestedPages.push(pageNumber);
      return new Response(JSON.stringify([
        { id: `machine-${pageNumber}-a` },
        { id: `machine-${pageNumber}-b` }
      ]), { status: 200, headers: { "Content-Type": "application/json" } });
    }
  });

  await assert.rejects(() => client.listAll("machines", { pageSize: 2 }), (error) => {
    assert.equal(error instanceof NicoCollectionError, true);
    assert.equal(error.resource, "machines");
    assert.equal(error.pageNumber, 3);
    assert.deepEqual(error.partialItems.map((item) => item.id), [
      "machine-1-a",
      "machine-1-b",
      "machine-2-a",
      "machine-2-b"
    ]);
    assert.deepEqual(error.body, {
      message: "NICo API pagination exceeded the 2-page safety limit for machines after 4 records",
      maxPages: 2,
      completedPages: 2
    });
    return true;
  });
  assert.deepEqual(requestedPages, [1, 2]);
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

test("client requests site-scoped task detail statistics without listing targets", async () => {
  const calls = [];
  const controller = new AbortController();
  const client = new NicoApiClient({
    organization: "test org",
    fetch: async (url, options) => {
      calls.push({ url, options });
      return new Response(JSON.stringify({
        id: "run/a",
        name: "Task run",
        operationType: "FirmwareControl",
        status: "Running",
        statusReason: "None",
        totalPhases: 1,
        created: "2026-08-20T00:00:00Z",
        updated: "2026-08-20T00:01:00Z"
      }), { status: 200, headers: { "Content-Type": "application/json" } });
    }
  });

  await client.getTaskRunDetail("run/a", "site b", { signal: controller.signal });

  assert.equal(calls[0].url, "/proxy/nico-rest/v2/org/test%20org/nico/task/run/run%2Fa?siteId=site+b&includeStats=true");
  assert.equal(calls[0].options.method, "GET");
  assert.equal(calls[0].options.signal, controller.signal);
  assert.throws(() => client.getTaskRunDetail("run/a", ""), /requires a site ID/);
});

test("client rejects a malformed successful task detail payload", async () => {
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async () => new Response("[]", { status: 200, headers: { "Content-Type": "application/json" } })
  });

  await assert.rejects(() => client.getTaskRunDetail("run-a", "site-a"), (error) => (
    error instanceof NicoApiError
      && error.status === 0
      && Array.isArray(error.body.invalidPayload)
  ));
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

test("dashboard preserves successful empty collections without fallback records", async () => {
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => url.endsWith("/service-account/current")
      ? new Response('{"enabled":true}')
      : new Response("[]", { headers: { "X-Pagination": JSON.stringify({ pageNumber: 1, pageSize: 100, total: 0 }) } })
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(resources.machines, []);
  assert.deepEqual(resources.instances, []);
  assert.deepEqual(resources.loadWarnings, []);
});

test("dashboard requests canonical allocation statistics for instance types", async () => {
  let instanceTypeRequest;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response("{}");
      const requestURL = new URL(url, "http://nico.test");
      if (requestURL.pathname.endsWith("/instance/type")) instanceTypeRequest = requestURL;
      return new Response("[]", {
        headers: { "X-Pagination": JSON.stringify({ pageNumber: 1, pageSize: 100, total: 0 }) }
      });
    }
  });

  await client.loadDashboardResources();

  assert.equal(instanceTypeRequest.searchParams.get("includeAllocationStats"), "true");
});

test("dashboard distinguishes a malformed successful payload from an empty collection", async () => {
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response("{}");
      const requestURL = new URL(url, "http://nico.test");
      return requestURL.pathname.endsWith("/vpc")
        ? new Response('{"message":"proxy returned the wrong shape"}', { status: 200 })
        : new Response("[]", { status: 200 });
    }
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(resources.vpcs, []);
  assert.deepEqual(resources.loadWarnings, [{
    resource: "vpcs",
    status: 0,
    message: "NICo API returned an invalid collection payload for vpcs page 1"
  }]);
});

test("dashboard loading retrieves every machine page", async () => {
  const allMachines = Array.from({ length: 288 }, (_, index) => ({ id: `machine-${index + 1}` }));
  const machinePages = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response("{}");
      const requestURL = new URL(url, "http://nico.test");
      if (requestURL.pathname.endsWith("/machine")) {
        const pageNumber = Number(requestURL.searchParams.get("pageNumber"));
        const pageSize = Number(requestURL.searchParams.get("pageSize"));
        assert.equal(requestURL.searchParams.get("includeMetadata"), "true");
        assert.equal(requestURL.searchParams.get("orderBy"), "ID_ASC");
        const page = allMachines.slice((pageNumber - 1) * pageSize, pageNumber * pageSize);
        machinePages.push(pageNumber);
        return new Response(JSON.stringify(page), {
          headers: { "X-Pagination": JSON.stringify({ pageNumber, pageSize, total: allMachines.length }) }
        });
      }
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(resources.machines.length, 288);
  assert.equal(resources.machines[0].id, "machine-1");
  assert.equal(resources.machines.at(-1).id, "machine-288");
  assert.deepEqual(machinePages, [1, 2, 3]);
  assert.deepEqual(resources.loadWarnings, []);
});

test("dashboard rejects a non-advancing repeated page and preserves completed machine pages", async () => {
  const firstPage = Array.from({ length: 100 }, (_, index) => ({ id: `machine-${index + 1}` }));
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response("{}");
      const requestURL = new URL(url, "http://nico.test");
      if (!requestURL.pathname.endsWith("/machine")) return new Response("[]");
      return new Response(JSON.stringify(firstPage), {
        headers: { "X-Pagination": JSON.stringify({ pageNumber: 1, pageSize: 100, total: 288 }) }
      });
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(resources.machines.length, 100);
  assert.deepEqual(resources.loadWarnings, [{
    resource: "machines",
    status: 0,
    message: "NICo API returned page 1 while page 2 was requested",
    partialCount: 100,
    failedPage: 2
  }]);
});

test("dashboard rejects overlapping machine pages instead of counting duplicates", async () => {
  const allMachines = Array.from({ length: 288 }, (_, index) => ({ id: `machine-${index + 1}` }));
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response("{}");
      const requestURL = new URL(url, "http://nico.test");
      if (!requestURL.pathname.endsWith("/machine")) return new Response("[]");
      const pageNumber = Number(requestURL.searchParams.get("pageNumber"));
      const page = pageNumber === 1 ? allMachines.slice(0, 100) : allMachines.slice(90, 190);
      return new Response(JSON.stringify(page), {
        headers: { "X-Pagination": JSON.stringify({ pageNumber, pageSize: 100, total: allMachines.length }) }
      });
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(resources.machines.length, 100);
  assert.deepEqual(resources.loadWarnings, [{
    resource: "machines",
    status: 0,
    message: "NICo API repeated item machine-91 while loading machines page 2",
    partialCount: 100,
    failedPage: 2
  }]);
});

test("dashboard rejects duplicate machine IDs within one page", async () => {
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response("{}");
      const requestURL = new URL(url, "http://nico.test");
      if (!requestURL.pathname.endsWith("/machine")) return new Response("[]");
      return new Response(JSON.stringify([{ id: "machine-1" }, { id: "machine-1" }]), {
        headers: { "X-Pagination": JSON.stringify({ pageNumber: 1, pageSize: 100, total: 2 }) }
      });
    }
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(resources.machines, []);
  assert.deepEqual(resources.loadWarnings, [{
    resource: "machines",
    status: 0,
    message: "NICo API repeated item machine-1 while loading machines page 1"
  }]);
});

test("dashboard reports an early empty machine page instead of silently truncating", async () => {
  const firstPage = Array.from({ length: 100 }, (_, index) => ({ id: `machine-${index + 1}` }));
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response("{}");
      const requestURL = new URL(url, "http://nico.test");
      if (!requestURL.pathname.endsWith("/machine")) return new Response("[]");
      const pageNumber = Number(requestURL.searchParams.get("pageNumber"));
      return new Response(JSON.stringify(pageNumber === 1 ? firstPage : []), {
        headers: { "X-Pagination": JSON.stringify({ pageNumber, pageSize: 100, total: 288 }) }
      });
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(resources.machines.length, 100);
  assert.deepEqual(resources.loadWarnings, [{
    resource: "machines",
    status: 0,
    message: "NICo API pagination ended after 100 of 288 reported machines records",
    partialCount: 100,
    failedPage: 2
  }]);
});

test("dashboard loading preserves completed pages when a later page fails", async () => {
  const firstPage = Array.from({ length: 100 }, (_, index) => ({ id: `machine-${index + 1}` }));
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response("{}");
      const requestURL = new URL(url, "http://nico.test");
      if (!requestURL.pathname.endsWith("/machine")) return new Response("[]");
      if (requestURL.searchParams.get("pageNumber") === "2") {
        return new Response('{"message":"machine page unavailable"}', { status: 503 });
      }
      return new Response(JSON.stringify(firstPage), {
        headers: { "X-Pagination": JSON.stringify({ pageNumber: 1, pageSize: 100, total: 288 }) }
      });
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(resources.machines.length, 100);
  assert.deepEqual(resources.loadWarnings, [{
    resource: "machines",
    status: 503,
    message: "machine page unavailable",
    partialCount: 100,
    failedPage: 2
  }]);
});

test("site collection failures stay scoped while successful records retain queried-site provenance", async () => {
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response("{}");
      const requestURL = new URL(url, "http://nico.test");
      if (requestURL.pathname.endsWith("/site")) {
        return new Response(JSON.stringify([{ id: "site-a" }, { id: "site-b" }]));
      }
      if (requestURL.pathname.endsWith("/rack")) {
        return requestURL.searchParams.get("siteId") === "site-a"
          ? new Response('{"message":"rack flow failed"}', { status: 500 })
          : new Response('[{"id":"rack-b","siteId":null}]');
      }
      if (requestURL.pathname.endsWith("/task/run")) {
        return requestURL.searchParams.get("siteId") === "site-b"
          ? new Response('{"message":"task flow failed"}', { status: 500 })
          : new Response('[{"id":"task-a"}]');
      }
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(resources.racks, [{ id: "rack-b", siteId: "site-b" }]);
  assert.deepEqual(resources.taskRuns, [{ id: "task-a", siteId: "site-a" }]);
  assert.deepEqual(resources.loadWarnings.map(({ resource, siteId, status, message }) => ({ resource, siteId, status, message })), [
    { resource: "racks", siteId: "site-a", status: 500, message: "rack flow failed" },
    { resource: "taskRuns", siteId: "site-b", status: 500, message: "task flow failed" }
  ]);
});

test("site failures identify dependent collections and retain independently discovered scopes", async () => {
  const scopedCalls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response("{}");
      const requestURL = new URL(url, "http://nico.test");
      if (requestURL.pathname.endsWith("/site")) {
        return new Response('{"message":"site page unavailable"}', { status: 503 });
      }
      if (requestURL.pathname.endsWith("/machine")) {
        return new Response('[{"id":"machine-a","siteId":"site-a"}]');
      }
      if (requestURL.pathname.endsWith("/rack") || requestURL.pathname.endsWith("/task/run")) {
        scopedCalls.push([requestURL.pathname.split("/").slice(-2).join("/"), requestURL.searchParams.get("siteId")]);
      }
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(scopedCalls.map((call) => call[1]), ["site-a", "site-a"]);
  assert.deepEqual(resources.loadWarnings.map(({ resource, dependency, status, message }) => ({ resource, dependency, status, message })), [
    { resource: "sites", dependency: undefined, status: 503, message: "site page unavailable" },
    { resource: "racks", dependency: "sites", status: 503, message: "Only 1 returned or independently discovered site scope(s) could be queried because the site collection was unavailable or partial" },
    { resource: "taskRuns", dependency: "sites", status: 503, message: "Only 1 returned or independently discovered site scope(s) could be queried because the site collection was unavailable or partial" }
  ]);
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

test("dashboard preserves an explicit unavailable model when organization initialization fails", async () => {
  let calls = 0;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async () => {
      calls += 1;
      return new Response('{"message":"organization context unavailable"}', { status: 503 });
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(calls, 1);
  assert.deepEqual(resources.machines, []);
  assert.deepEqual(resources.racks, []);
  assert.deepEqual(resources.taskRuns, []);
  assert.deepEqual(resources.loadWarnings[0], {
    resource: "serviceAccount",
    status: 503,
    message: "organization context unavailable"
  });
  assert.equal(resources.loadWarnings.some((warning) => warning.resource === "machines" && warning.dependency === "serviceAccount"), true);
  assert.equal(resources.loadWarnings.some((warning) => warning.resource === "racks" && warning.dependency === "serviceAccount"), true);
  assert.equal(resources.loadWarnings.some((warning) => warning.resource === "taskRuns" && warning.dependency === "serviceAccount"), true);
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
