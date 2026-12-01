// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const { NicoApiClient, NicoApiError, NicoCollectionError, defaultMaxCollectionPages, parseServiceAccount, queryString } = require("../api/nico-client.js");

test("queryString repeats array parameters and omits empty values", () => {
  assert.equal(queryString({ status: ["Ready", "Pending"], pageSize: 100, query: "" }), "?status=Ready&status=Pending&pageSize=100");
  assert.equal(defaultMaxCollectionPages, 100);
});

test("Service Account parsing validates the mode discriminator and normalizes canonical IDs", () => {
  assert.deepEqual(parseServiceAccount({
    enabled: false,
    infrastructureProviderId: null,
    tenantId: null,
    ignoredExtension: "not part of the canonical model"
  }), {
    enabled: false,
    infrastructureProviderId: null,
    tenantId: null
  });
  assert.deepEqual(parseServiceAccount({ enabled: true }), {
    enabled: true,
    infrastructureProviderId: null,
    tenantId: null
  });
  assert.throws(() => parseServiceAccount({ enabled: "false", infrastructureProviderId: null, tenantId: null }), (error) => (
    error instanceof NicoApiError
      && error.status === 0
      && error.message === "NICo API returned an invalid Service Account payload"
  ));
  assert.throws(() => parseServiceAccount({ enabled: true, infrastructureProviderId: 42, tenantId: null }), NicoApiError);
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

test("expected-machine pagination uses stable IDs while preserving explicit ordering and duplicate failures", async (t) => {
  const rows = Array.from({ length: 201 }, (_, i) => ({
    id: `expected-${String(i).padStart(3, "0")}`, siteId: "site-a", created: "2026-09-23T22:04:47Z"
  }));
  for (const scenario of [
    { name: "default ordering resolves tied creation times", query: { siteId: "site-a" }, order: "BMC_MAC_ADDRESS_ASC" },
    { name: "explicit ordering is preserved", query: { siteId: "site-a", orderBy: "ID_DESC" }, order: "ID_DESC" },
    { name: "overlapping responses still fail", query: { siteId: "site-a" }, order: "BMC_MAC_ADDRESS_ASC", overlap: true }
  ]) await t.test(scenario.name, async () => {
    const requests = [];
    const queryBefore = { ...scenario.query };
    const client = new NicoApiClient({
      organization: "test-org",
      fetch: async (url) => {
        const query = new URL(url, "http://nico.test").searchParams;
        requests.push(Object.fromEntries(query));
        const pageNumber = Number(query.get("pageNumber"));
        const sorted = query.get("orderBy") === "ID_DESC" ? [...rows].reverse() : rows;
        // An unspecified sort can repeat tied rows; an erroneous server can
        // also return overlap despite a unique requested order.
        const offset = !query.get("orderBy") || scenario.overlap && pageNumber === 2 ? 0 : (pageNumber - 1) * 100;
        return new Response(JSON.stringify(sorted.slice(offset, offset + 100)), {
          headers: { "X-Pagination": JSON.stringify({ pageNumber, pageSize: 100, total: rows.length }) }
        });
      }
    });
    if (scenario.overlap) {
      await assert.rejects(client.listAll("expectedMachines", scenario.query), (error) => {
        assert.ok(error instanceof NicoCollectionError);
        assert.equal(error.pageNumber, 2);
        assert.match(error.message, /repeated item expected-000/);
        assert.equal(error.partialItems.length, 100);
        return true;
      });
    } else {
      const result = await client.listAll("expectedMachines", scenario.query);
      const expected = scenario.order === "ID_DESC" ? [...rows].reverse() : rows;
      assert.deepEqual(result, expected);
      assert.equal(new Set(result.map((r) => r.id)).size, 201);
      assert.deepEqual(requests.map((r) => r.pageNumber), ["1", "2", "3"]);
    }
    assert.ok(requests.every((r) => r.orderBy === scenario.order && r.siteId === "site-a"));
    assert.deepEqual(scenario.query, queryBefore);
  });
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
      if (url.endsWith("/service-account/current")) {
        return new Response('{"enabled":true,"infrastructureProviderId":"provider-1","tenantId":null}');
      }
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

test("dashboard can defer audit history while preserving live inventory", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      const path = new URL(url, "http://nico.test").pathname;
      calls.push(path);
      if (path.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":"provider-1"}');
      if (path.endsWith("/infrastructure-provider/current")) return new Response('{"id":"provider-1"}');
      if (path.endsWith("/machine")) return new Response('[{"id":"live-machine"}]');
      if (path.endsWith("/audit")) throw new Error("Audit must not block inventory");
      return new Response("[]");
    }
  });
  const resources = await client.loadDashboardResources({ includeActivity: false });
  assert.deepEqual(resources.machines, [{ id: "live-machine" }]);
  assert.deepEqual(resources.activity, []);
  assert.equal(resources.activityDeferred, true);
  assert.equal(calls.some((path) => path.endsWith("/audit")), false);
  assert.deepEqual(resources.loadWarnings, []);
});

test("dashboard preserves successful empty collections without fallback records", async () => {
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => url.endsWith("/service-account/current")
      ? new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}')
      : new Response("[]", { headers: { "X-Pagination": JSON.stringify({ pageNumber: 1, pageSize: 100, total: 0 }) } })
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(resources.machines, []);
  assert.deepEqual(resources.instances, []);
  assert.deepEqual(resources.loadWarnings, []);
});

test("tenant dashboard requests canonical allocation statistics for instance types", async () => {
  let instanceTypeRequest;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":"provider-1","tenantId":"tenant-1"}');
      if (url.endsWith("/infrastructure-provider/current")) return new Response('{"id":"provider-1"}');
      if (url.endsWith("/tenant/current")) return new Response('{"id":"tenant-1"}');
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

test("provider-only dashboard omits tenant-only instance-type allocation statistics", async () => {
  let instanceTypeRequest;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":"provider-1","tenantId":null}');
      if (url.endsWith("/infrastructure-provider/current")) return new Response('{"id":"provider-1"}');
      if (url.endsWith("/tenant/current")) return new Response('{"message":"forbidden"}', { status: 403 });
      const requestURL = new URL(url, "http://nico.test");
      if (requestURL.pathname.endsWith("/instance/type")) instanceTypeRequest = requestURL;
      return new Response("[]", {
        headers: { "X-Pagination": JSON.stringify({ pageNumber: 1, pageSize: 100, total: 0 }) }
      });
    }
  });

  await client.loadDashboardResources();

  assert.equal(instanceTypeRequest.searchParams.has("includeAllocationStats"), false);
});

test("dashboard distinguishes a malformed successful payload from an empty collection", async () => {
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":"provider-1","tenantId":null}');
      if (url.endsWith("/infrastructure-provider/current")) return new Response('{"id":"provider-1"}');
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
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":"provider-1","tenantId":null}');
      if (url.endsWith("/infrastructure-provider/current")) return new Response('{"id":"provider-1"}');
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
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}');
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
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}');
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
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}');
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
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}');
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
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}');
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

test("dashboard paginates component-rich racks in small pages without reducing other collection pages", async () => {
  const racks = Array.from({ length: 82 }, (_, index) => ({ id: `rack-${index + 1}` }));
  const rackPages = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}');
      const requestURL = new URL(url, "http://nico.test");
      if (requestURL.pathname.endsWith("/site")) return new Response('[{"id":"site-a"}]');
      if (requestURL.pathname.endsWith("/rack")) {
        assert.equal(requestURL.searchParams.get("siteId"), "site-a");
        assert.equal(requestURL.searchParams.get("includeComponents"), "true");
        assert.equal(requestURL.searchParams.get("pageSize"), "5");
        const page = Number(requestURL.searchParams.get("pageNumber"));
        rackPages.push(page);
        return new Response(JSON.stringify(racks.slice((page - 1) * 5, page * 5)), {
          headers: { "X-Pagination": JSON.stringify({ pageNumber: page, pageSize: 5, total: racks.length }) }
        });
      }
      if (requestURL.pathname.endsWith("/machine") || requestURL.pathname.endsWith("/task/run")) {
        assert.equal(requestURL.searchParams.get("pageSize"), "100");
      }
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(rackPages, Array.from({ length: 17 }, (_, index) => index + 1));
  assert.deepEqual(resources.racks, racks.map((rack) => ({ ...rack, siteId: "site-a" })));
  assert.deepEqual(resources.loadWarnings, []);
});

test("site collection failures stay scoped while successful records retain queried-site provenance", async () => {
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}');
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
      if (url.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}');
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
    { resource: "trays", dependency: "sites", status: 503, message: "Only 1 returned or independently discovered site scope(s) could be queried because the site collection was unavailable or partial" },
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
        return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}', { status: 200 });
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

test("provider dashboard bootstraps through current role endpoints when Service Account mode is disabled", async () => {
  const calls = [];
  let roleRequestsCompleted = 0;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      const requestURL = new URL(url, "http://nico.test");
      const pathname = requestURL.pathname;
      calls.push(url);
      if (pathname.endsWith("/service-account/current")) {
        return new Response('{"enabled":false,"infrastructureProviderId":null,"tenantId":null}');
      }
      if (pathname.endsWith("/infrastructure-provider/current")) {
        roleRequestsCompleted += 1;
        return new Response('{"id":"provider-1","org":"test-org"}');
      }
      if (pathname.endsWith("/tenant/current")) {
        roleRequestsCompleted += 1;
        return new Response('{"message":"provider org has no tenant role"}', { status: 404 });
      }
      assert.equal(roleRequestsCompleted, 2, "collections must wait for both role bootstrap requests");
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(resources.serviceAccount, { enabled: false, infrastructureProviderId: null, tenantId: null });
  assert.deepEqual(resources.currentProvider, { id: "provider-1", org: "test-org" });
  assert.equal(resources.currentTenant, null);
  assert.deepEqual(resources.loadWarnings, []);
  assert.deepEqual(calls.slice(0, 3).map((url) => new URL(url, "http://nico.test").pathname), [
    "/proxy/nico-rest/v2/org/test-org/nico/service-account/current",
    "/proxy/nico-rest/v2/org/test-org/nico/infrastructure-provider/current",
    "/proxy/nico-rest/v2/org/test-org/nico/tenant/current"
  ]);
  const machineRequest = calls.find((url) => new URL(url, "http://nico.test").pathname.endsWith("/machine"));
  assert.equal(new URL(machineRequest, "http://nico.test").searchParams.get("includeMetadata"), "true");
});

test("tenant dashboard bootstraps through current role endpoints when Service Account mode is disabled", async () => {
  const calls = [];
  let roleRequestsCompleted = 0;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      const requestURL = new URL(url, "http://nico.test");
      const pathname = requestURL.pathname;
      calls.push(url);
      if (pathname.endsWith("/service-account/current")) {
        return new Response('{"enabled":false,"infrastructureProviderId":null,"tenantId":null}');
      }
      if (pathname.endsWith("/infrastructure-provider/current")) {
        roleRequestsCompleted += 1;
        return new Response('{"message":"tenant org has no provider role"}', { status: 403 });
      }
      if (pathname.endsWith("/tenant/current/stats")) return new Response('{"instances":0}');
      if (pathname.endsWith("/tenant/current")) {
        roleRequestsCompleted += 1;
        return new Response('{"id":"tenant-1","org":"test-org"}');
      }
      assert.equal(roleRequestsCompleted, 2, "collections must wait for both role bootstrap requests");
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(resources.serviceAccount, { enabled: false, infrastructureProviderId: null, tenantId: null });
  assert.equal(resources.currentProvider, null);
  assert.deepEqual(resources.currentTenant, { id: "tenant-1", org: "test-org" });
  assert.deepEqual(resources.tenantStats, { instances: 0 });
  assert.deepEqual(resources.loadWarnings, []);
  const instanceTypeRequest = calls.find((url) => new URL(url, "http://nico.test").pathname.endsWith("/instance/type"));
  assert.equal(new URL(instanceTypeRequest, "http://nico.test").searchParams.get("includeAllocationStats"), "true");
});

test("dashboard keeps 403 and 404 Service Account absence compatible with role bootstrap", async (t) => {
  for (const status of [403, 404]) {
    await t.test(String(status), async () => {
      const calls = [];
      const client = new NicoApiClient({
        organization: "test-org",
        fetch: async (url) => {
          const pathname = new URL(url, "http://nico.test").pathname;
          calls.push(pathname);
          if (pathname.endsWith("/service-account/current")) return new Response('{"message":"not configured"}', { status });
          if (pathname.endsWith("/infrastructure-provider/current")) return new Response('{"id":"provider-1"}');
          if (pathname.endsWith("/tenant/current")) return new Response('{"message":"not a tenant"}', { status: 403 });
          return new Response("[]");
        }
      });

      const resources = await client.loadDashboardResources();

      assert.equal(resources.serviceAccount, null);
      assert.deepEqual(resources.currentProvider, { id: "provider-1" });
      assert.deepEqual(resources.loadWarnings, []);
      assert.equal(calls.slice(0, 3).every((pathname) => pathname.endsWith("/current")), true);
    });
  }
});

test("dashboard fails closed when disabled Service Account role bootstrap returns 401 or 5xx", async (t) => {
  for (const [status, message] of [[401, "expired token"], [503, "role service unavailable"]]) {
    await t.test(String(status), async () => {
      const calls = [];
      const client = new NicoApiClient({
        organization: "test-org",
        fetch: async (url) => {
          const pathname = new URL(url, "http://nico.test").pathname;
          calls.push(pathname);
          if (pathname.endsWith("/service-account/current")) {
            return new Response('{"enabled":false,"infrastructureProviderId":null,"tenantId":null}');
          }
          if (pathname.endsWith("/infrastructure-provider/current")) return new Response('{"message":"not a provider"}', { status: 403 });
          if (pathname.endsWith("/tenant/current")) return new Response(JSON.stringify({ message }), { status });
          assert.fail(`unexpected collection request ${pathname}`);
        }
      });

      const resources = await client.loadDashboardResources();

      assert.equal(calls.length, 3);
      assert.deepEqual(resources.serviceAccount, { enabled: false, infrastructureProviderId: null, tenantId: null });
      assert.deepEqual(resources.machines, []);
      assert.deepEqual(resources.racks, []);
      assert.deepEqual(resources.taskRuns, []);
      assert.deepEqual(resources.loadWarnings[0], { resource: "currentTenant", status, message });
      assert.equal(resources.loadWarnings.some((warning) => warning.resource === "machines" && warning.dependency === "organizationContext"), true);
    });
  }
});

test("dashboard fails closed when Service Account mode is disabled without an authorized NICo role", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      const pathname = new URL(url, "http://nico.test").pathname;
      calls.push(pathname);
      if (pathname.endsWith("/service-account/current")) {
        return new Response('{"enabled":false,"infrastructureProviderId":null,"tenantId":null}');
      }
      if (pathname.endsWith("/infrastructure-provider/current")) return new Response('{"message":"not a provider"}', { status: 403 });
      if (pathname.endsWith("/tenant/current")) return new Response('{"message":"not a tenant"}', { status: 404 });
      assert.fail(`unexpected collection request ${pathname}`);
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(calls.length, 3);
  assert.deepEqual(resources.instances, []);
  assert.deepEqual(resources.loadWarnings[0], {
    resource: "organizationContext",
    status: 0,
    message: "NICo did not return a current Service Account, Infrastructure Provider, or Tenant context"
  });
  assert.deepEqual(resources.serviceAccount, { enabled: false, infrastructureProviderId: null, tenantId: null });
});

test("dashboard does not treat a malformed successful current-role response as role absence", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      const pathname = new URL(url, "http://nico.test").pathname;
      calls.push(pathname);
      if (pathname.endsWith("/service-account/current")) {
        return new Response('{"enabled":false,"infrastructureProviderId":null,"tenantId":null}');
      }
      if (pathname.endsWith("/infrastructure-provider/current")) return new Response("[]");
      if (pathname.endsWith("/tenant/current")) return new Response('{"id":"tenant-1"}');
      assert.fail(`unexpected collection request ${pathname}`);
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(calls.length, 3);
  assert.deepEqual(resources.instances, []);
  assert.deepEqual(resources.loadWarnings[0], {
    resource: "currentProvider",
    status: 0,
    message: "NICo API returned an invalid currentProvider payload"
  });
});

test("dashboard rejects a malformed successful Service Account response before role or collection calls", async () => {
  let calls = 0;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async () => {
      calls += 1;
      return new Response('{"enabled":"false","infrastructureProviderId":null,"tenantId":null}');
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(calls, 1);
  assert.deepEqual(resources.machines, []);
  assert.deepEqual(resources.loadWarnings[0], {
    resource: "serviceAccount",
    status: 0,
    message: "NICo API returned an invalid Service Account payload"
  });
  assert.equal(resources.loadWarnings.some((warning) => warning.resource === "machines" && warning.dependency === "serviceAccount"), true);
});

test("dashboard exposes provider role context and treats tenant 403 as an expected absence", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      calls.push(url);
      const pathname = new URL(url, "http://nico.test").pathname;
      if (pathname.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":"provider-1","tenantId":null,"ignoredExtension":"value"}');
      if (pathname.endsWith("/infrastructure-provider/current")) return new Response('{"id":"provider-1","org":"test-org"}');
      if (pathname.endsWith("/tenant/current")) return new Response('{"message":"provider org has no tenant role"}', { status: 403 });
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(resources.serviceAccount, { enabled: true, infrastructureProviderId: "provider-1", tenantId: null });
  assert.deepEqual(resources.currentProvider, { id: "provider-1", org: "test-org" });
  assert.equal(resources.currentTenant, null);
  assert.equal(resources.tenantStats, null);
  assert.equal(calls.some((url) => url.endsWith("/tenant/current/stats")), false);
  assert.deepEqual(resources.loadWarnings, []);
});

test("dashboard loads tenant stats independently and reports a stats-only failure", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      calls.push(url);
      const pathname = new URL(url, "http://nico.test").pathname;
      if (pathname.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":"tenant-1"}');
      if (pathname.endsWith("/infrastructure-provider/current")) return new Response('{"message":"tenant org has no provider role"}', { status: 403 });
      if (pathname.endsWith("/tenant/current/stats")) return new Response('{"message":"tenant stats unavailable"}', { status: 503 });
      if (pathname.endsWith("/tenant/current")) return new Response('{"id":"tenant-1","capabilities":{"targetedInstanceCreation":true}}');
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(resources.currentProvider, null);
  assert.deepEqual(resources.currentTenant, { id: "tenant-1", capabilities: { targetedInstanceCreation: true } });
  assert.equal(resources.tenantStats, null);
  assert.deepEqual(resources.loadWarnings, [{
    resource: "tenantStats",
    status: 503,
    message: "tenant stats unavailable"
  }]);
  const machineRequest = calls.find((url) => new URL(url, "http://nico.test").pathname.endsWith("/machine"));
  assert.ok(machineRequest);
  assert.equal(new URL(machineRequest, "http://nico.test").searchParams.has("includeMetadata"), false);
});

test("dashboard does not call the unsupported tenant routing-profile inventory route", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      calls.push(url);
      const requestURL = new URL(url, "http://nico.test");
      const pathname = requestURL.pathname;
      if (pathname.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":"tenant-1"}');
      if (pathname.endsWith("/infrastructure-provider/current")) return new Response('{"message":"forbidden"}', { status: 403 });
      if (pathname.endsWith("/tenant/current/routing-profile")) return new Response("not found", { status: 404 });
      if (pathname.endsWith("/tenant/current/stats")) return new Response("{}");
      if (pathname.endsWith("/tenant/current")) return new Response('{"id":"tenant-1"}');
      if (pathname.endsWith("/site")) {
        return new Response('[{"id":"site-a","status":"Registered","capabilities":{"nativeNetworking":true}},{"id":"site-b","status":"Registered","capabilities":{"nativeNetworking":true}}]');
      }
      if (pathname.endsWith("/allocation")) {
        return new Response('[{"id":"allocation-a","tenantId":"tenant-1","siteId":"site-a","status":"Registered"}]');
      }
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.equal(Object.hasOwn(resources, "routingProfilesBySite"), false);
  const profileCalls = calls.filter((url) => new URL(url, "http://nico.test").pathname.endsWith("/tenant/current/routing-profile"));
  assert.equal(profileCalls.length, 0);
  assert.equal(resources.loadWarnings.some((warning) => warning.resource === "routingProfiles"), false);
});

test("tenant account helpers use the canonical role-scoped endpoints", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test org",
    fetch: async (url, options) => {
      calls.push({ url, method: options.method, body: options.body });
      return new Response("{}");
    }
  });

  await client.getCurrentInfrastructureProvider();
  await client.getCurrentTenant();
  await client.getCurrentTenantStats();
  await client.listTenantAccounts({ tenantId: "tenant/1", includeRelation: "Tenant" });
  await client.createTenantAccount({ tenantOrg: "tenant-org" });
  await client.getTenantAccount("account/1", { includeRelation: "InfrastructureProvider" });
  await client.updateTenantAccount("account/1", { siteCapabilities: [
    { siteIds: [], targetedInstanceCreation: false },
    { siteIds: ["site-1"], targetedInstanceCreation: true }
  ] });
  await client.deleteTenantAccount("account/1");

  assert.deepEqual(calls, [
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/infrastructure-provider/current", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/tenant/current", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/tenant/current/stats", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/tenant/account?tenantId=tenant%2F1&includeRelation=Tenant", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/tenant/account", method: "POST", body: '{"tenantOrg":"tenant-org"}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/tenant/account/account%2F1?includeRelation=InfrastructureProvider", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/tenant/account/account%2F1", method: "PATCH", body: '{"siteCapabilities":[{"siteIds":[],"targetedInstanceCreation":false},{"siteIds":["site-1"],"targetedInstanceCreation":true}]}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/tenant/account/account%2F1", method: "DELETE", body: undefined }
  ]);
});

test("allocation helpers preserve update and nested constraint request bodies", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url, options) => {
      calls.push({ url, method: options.method, body: options.body });
      return new Response("{}");
    }
  });
  const createBody = {
    name: "Training capacity",
    tenantId: "tenant-1",
    siteId: "site-1",
    allocationConstraints: [{
      resourceType: "InstanceType",
      resourceTypeId: "type-1",
      constraintType: "Reserved",
      constraintValue: 4
    }]
  };

  await client.listAllocations({ tenantId: "tenant-1" });
  await client.createAllocation(createBody);
  await client.getAllocation("allocation/1", { includeRelation: "Tenant" });
  await client.updateAllocation("allocation/1", { name: "Updated capacity", description: null });
  await client.updateAllocationConstraint("allocation/1", "constraint/1", { constraintValue: 8 });
  await client.deleteAllocation("allocation/1");

  assert.deepEqual(calls, [
    { url: "/proxy/nico-rest/v2/org/test-org/nico/allocation?tenantId=tenant-1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/allocation", method: "POST", body: JSON.stringify(createBody) },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/allocation/allocation%2F1?includeRelation=Tenant", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/allocation/allocation%2F1", method: "PATCH", body: '{"name":"Updated capacity","description":null}' },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/allocation/allocation%2F1/constraint/constraint%2F1", method: "PATCH", body: '{"constraintValue":8}' },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/allocation/allocation%2F1", method: "DELETE", body: undefined }
  ]);
});

test("IP block inventory uses the canonical paginated collection endpoint", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test org",
    fetch: async (url, options) => {
      calls.push({ url, method: options.method });
      return new Response("[]");
    }
  });

  await client.listIPBlocks({ siteId: "site/1", status: "Ready" });

  assert.deepEqual(calls, [{
    url: "/proxy/nico-rest/v2/org/test%20org/nico/ipblock?siteId=site%2F1&status=Ready",
    method: "GET"
  }]);
});

test("onboarding helpers use canonical Expected Machine, IP Block, and Operating System endpoints", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test org",
    fetch: async (url, options) => {
      calls.push({ url, method: options.method, body: options.body });
      return new Response(options.method === "GET" && !url.match(/\/(?:expected-machine|ipblock|operating-system)\/[^?]+/) ? "[]" : "{}");
    }
  });
  const expectedMachine = {
    siteId: "site-1",
    bmcMacAddress: "02:00:00:00:00:01",
    defaultBmcUsername: "admin",
    defaultBmcPassword: "temporary-secret",
    chassisSerialNumber: "CHASSIS-1"
  };
  const ipBlock = { name: "management", siteId: "site-1", prefix: "192.0.2.0", prefixLength: 24 };
  const operatingSystem = {
    name: "ubuntu-24-04",
    siteIds: ["site-1"],
    imageUrl: "https://images.example.test/ubuntu.raw",
    imageSha: "sha256-value",
    rootFsLabel: "cloudimg-rootfs"
  };

  await client.listExpectedMachines({ siteId: "site/1" });
  await client.createExpectedMachine(expectedMachine);
  await client.getExpectedMachine("expected/1", { includeRelation: ["Sku", "Machine"] });
  await client.createIPBlock(ipBlock);
  await client.getIPBlock("block/1", { includeRelation: "Site" });
  await client.listOperatingSystems({ siteId: "site/1" });
  await client.createOperatingSystem(operatingSystem);
  await client.getOperatingSystem("os/1", { includeRelation: "Tenant" });

  assert.deepEqual(calls, [
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/expected-machine?siteId=site%2F1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/expected-machine", method: "POST", body: JSON.stringify(expectedMachine) },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/expected-machine/expected%2F1?includeRelation=Sku&includeRelation=Machine", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/ipblock", method: "POST", body: JSON.stringify(ipBlock) },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/ipblock/block%2F1?includeRelation=Site", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/operating-system?siteId=site%2F1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/operating-system", method: "POST", body: JSON.stringify(operatingSystem) },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/operating-system/os%2F1?includeRelation=Tenant", method: "GET", body: undefined }
  ]);
});

test("dashboard loads every Expected Machine with stable ordering across bulk-created pages", async () => {
  const expectedMachineRequests = [];
  const expectedMachines = Array.from({ length: 350 }, (_, index) => ({
    id: `expected-${index + 1}`, siteId: "site-1", created: "2026-10-01T19:41:40.000Z"
  }));
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      const requestURL = new URL(url, "http://nico.test");
      if (requestURL.pathname.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}');
      if (requestURL.pathname.endsWith("/expected-machine")) {
        expectedMachineRequests.push(requestURL);
        const pageNumber = Number(requestURL.searchParams.get("pageNumber"));
        const pageSize = Number(requestURL.searchParams.get("pageSize"));
        const stable = requestURL.searchParams.get("orderBy") === "BMC_MAC_ADDRESS_ASC";
        const offset = (pageNumber - 1) * pageSize - (!stable && pageNumber === 4 ? 1 : 0);
        return new Response(JSON.stringify(expectedMachines.slice(offset, offset + pageSize)), {
          headers: { "X-Pagination": JSON.stringify({ pageNumber, pageSize, total: expectedMachines.length }) }
        });
      }
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(resources.expectedMachines, expectedMachines);
  assert.equal(resources.loadWarnings.some((warning) => warning.resource === "expectedMachines"), false);
  assert.deepEqual(expectedMachineRequests.map((url) => url.searchParams.get("pageNumber")), ["1", "2", "3", "4"]);
  for (const request of expectedMachineRequests) {
    assert.equal(request.pathname, "/proxy/nico-rest/v2/org/test-org/nico/expected-machine");
    assert.equal(request.searchParams.get("pageSize"), "100");
    assert.equal(request.searchParams.get("orderBy"), "BMC_MAC_ADDRESS_ASC");
  }
});

test("network and fabric helpers use canonical CRUD endpoints and preserve request bodies", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test org",
    fetch: async (url, options) => {
      calls.push({ url, method: options.method, body: options.body });
      return new Response(options.method === "GET" && !url.match(/\/(?:vpc|subnet|vpc-prefix|infiniband-partition|nvlink-logical-partition)\/[^?]+/) ? "[]" : "{}");
    }
  });

  await client.listNetworkSecurityGroups({ siteId: "site/1", status: "Ready" });
  await client.listVPCs({ siteId: "site/1" });
  await client.createVPC({ name: "training", siteId: "site-1" });
  await client.getVPC("vpc/1", { includeRelation: "Site" });
  await client.updateVPC("vpc/1", { description: null, labels: { env: "prod" } });
  await client.updateVPCVirtualization("vpc/1", { networkVirtualizationType: "FNN" });
  await client.deleteVPC("vpc/1");

  await client.listSubnets({ vpcId: "vpc/1" });
  await client.createSubnet({ name: "compute", vpcId: "vpc-1", prefixLength: 24, ipv4BlockId: "block-4", ipv6BlockId: null });
  await client.getSubnet("subnet/1");
  await client.updateSubnet("subnet/1", { name: "compute-a", description: null });
  await client.deleteSubnet("subnet/1");

  await client.listVPCPrefixes({ vpcId: "vpc/1" });
  await client.createVPCPrefix({ name: "fnn-prefix", vpcId: "vpc-1", ipBlockId: "block-1", prefixLength: 24 });
  await client.getVPCPrefix("prefix/1");
  await client.updateVPCPrefix("prefix/1", { name: "fnn-prefix-a" });
  await client.deleteVPCPrefix("prefix/1");

  await client.listInfiniBandPartitions({ siteId: "site/1" });
  await client.createInfiniBandPartition({ name: "training-ib", siteId: "site-1", labels: { tier: "training" } });
  await client.getInfiniBandPartition("partition/1");
  await client.updateInfiniBandPartition("partition/1", { description: null });
  await client.deleteInfiniBandPartition("partition/1");

  await client.listNVLinkLogicalPartitions({ siteId: "site/1", includeStats: true });
  await client.createNVLinkLogicalPartition({ name: "training-nvlink", siteId: "site-1" });
  await client.getNVLinkLogicalPartition("logical/1");
  await client.updateNVLinkLogicalPartition("logical/1", { description: null });
  await client.deleteNVLinkLogicalPartition("logical/1");

  assert.deepEqual(calls, [
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/network-security-group?siteId=site%2F1&status=Ready", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc?siteId=site%2F1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc", method: "POST", body: '{"name":"training","siteId":"site-1"}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc/vpc%2F1?includeRelation=Site", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc/vpc%2F1", method: "PATCH", body: '{"description":null,"labels":{"env":"prod"}}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc/vpc%2F1/virtualization", method: "PATCH", body: '{"networkVirtualizationType":"FNN"}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc/vpc%2F1", method: "DELETE", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/subnet?vpcId=vpc%2F1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/subnet", method: "POST", body: '{"name":"compute","vpcId":"vpc-1","prefixLength":24,"ipv4BlockId":"block-4","ipv6BlockId":null}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/subnet/subnet%2F1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/subnet/subnet%2F1", method: "PATCH", body: '{"name":"compute-a","description":null}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/subnet/subnet%2F1", method: "DELETE", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc-prefix?vpcId=vpc%2F1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc-prefix", method: "POST", body: '{"name":"fnn-prefix","vpcId":"vpc-1","ipBlockId":"block-1","prefixLength":24}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc-prefix/prefix%2F1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc-prefix/prefix%2F1", method: "PATCH", body: '{"name":"fnn-prefix-a"}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/vpc-prefix/prefix%2F1", method: "DELETE", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/infiniband-partition?siteId=site%2F1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/infiniband-partition", method: "POST", body: '{"name":"training-ib","siteId":"site-1","labels":{"tier":"training"}}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/infiniband-partition/partition%2F1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/infiniband-partition/partition%2F1", method: "PATCH", body: '{"description":null}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/infiniband-partition/partition%2F1", method: "DELETE", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/nvlink-logical-partition?siteId=site%2F1&includeStats=true", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/nvlink-logical-partition", method: "POST", body: '{"name":"training-nvlink","siteId":"site-1"}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/nvlink-logical-partition/logical%2F1", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/nvlink-logical-partition/logical%2F1", method: "PATCH", body: '{"description":null}' },
    { url: "/proxy/nico-rest/v2/org/test%20org/nico/nvlink-logical-partition/logical%2F1", method: "DELETE", body: undefined }
  ]);
});

test("dashboard loads network-prefix and fabric collections with isolated warnings", async () => {
  let nvLinkRequest;
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      const requestURL = new URL(url, "http://nico.test");
      if (requestURL.pathname.endsWith("/service-account/current")) return new Response('{"enabled":true,"infrastructureProviderId":null,"tenantId":null}');
      if (requestURL.pathname.endsWith("/vpc-prefix")) return new Response('[{"id":"prefix-a"}]');
      if (requestURL.pathname.endsWith("/infiniband-partition")) {
        return new Response('{"message":"fabric controller unavailable"}', { status: 503 });
      }
      if (requestURL.pathname.endsWith("/nvlink-logical-partition")) {
        nvLinkRequest = requestURL;
        return new Response('[{"id":"nvlink-a"}]');
      }
      return new Response("[]");
    }
  });

  const resources = await client.loadDashboardResources();

  assert.deepEqual(resources.vpcPrefixes, [{ id: "prefix-a" }]);
  assert.deepEqual(resources.infinibandPartitions, []);
  assert.deepEqual(resources.nvLinkLogicalPartitions, [{ id: "nvlink-a" }]);
  assert.equal(nvLinkRequest.searchParams.get("includeStats"), "true");
  assert.equal(nvLinkRequest.searchParams.get("includeInterfaces"), "true");
  assert.equal(nvLinkRequest.searchParams.get("includeVpcs"), "true");
  assert.deepEqual(resources.loadWarnings, [{
    resource: "infinibandPartitions",
    status: 503,
    message: "fabric controller unavailable"
  }]);
});

test("instance type helpers support CRUD and machine associations", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url, options) => {
      calls.push({ url, method: options.method, body: options.body });
      return new Response(options.method === "GET" && /\/machine(?:\?|$)/.test(url) ? "[]" : "{}");
    }
  });

  await client.listInstanceTypes({ includeAllocationStats: true });
  await client.createInstanceType({ name: "gpu.large", siteId: "site-1" });
  await client.getInstanceType("type/1", { includeMachineAssociation: true });
  await client.updateInstanceType("type/1", { description: "Updated type", labels: { tier: "gpu" } });
  await client.getInstanceTypeMachineAssociations("type/1", { pageNumber: 2, pageSize: 20 });
  await client.createInstanceTypeMachineAssociations("type/1", { machineIds: ["machine-1", "machine-2"] });
  await client.deleteInstanceTypeMachineAssociation("type/1", "machine/1");
  await client.deleteInstanceType("type/1");

  assert.deepEqual(calls, [
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/type?includeAllocationStats=true", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/type", method: "POST", body: '{"name":"gpu.large","siteId":"site-1"}' },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/type/type%2F1?includeMachineAssociation=true", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/type/type%2F1", method: "PATCH", body: '{"description":"Updated type","labels":{"tier":"gpu"}}' },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/type/type%2F1/machine?pageNumber=2&pageSize=20", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/type/type%2F1/machine", method: "POST", body: '{"machineIds":["machine-1","machine-2"]}' },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/type/type%2F1/machine/machine%2F1", method: "DELETE", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/type/type%2F1", method: "DELETE", body: undefined }
  ]);
});

test("instance helpers support single, batch, lifecycle, and optional delete payloads", async () => {
  const calls = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url, options) => {
      calls.push({ url, method: options.method, body: options.body });
      return new Response(options.method === "GET" && url.includes("/status-history?") ? "[]" : "{}");
    }
  });

  await client.listInstances({ tenantId: "tenant-1", status: ["Ready", "Error"] });
  await client.createInstance({ name: "worker-1", tenantId: "tenant-1", vpcId: "vpc-1", instanceTypeId: "type-1" });
  await client.batchCreateInstances({ namePrefix: "worker", count: 2, tenantId: "tenant-1", instanceTypeId: "type-1", vpcId: "vpc-1" });
  await client.getInstance("instance/1", { includeRelation: ["Tenant", "Machine"] });
  await client.updateInstance("instance/1", { triggerReboot: true, applyUpdatesOnReboot: true });
  await client.getInstanceStatusHistory("instance/1", { pageNumber: 1, pageSize: 50, orderBy: "CREATED_DESC" });
  await client.deleteInstance("instance/1", { isRepairTenant: false });
  await client.deleteInstance("instance/2");

  assert.deepEqual(calls, [
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance?tenantId=tenant-1&status=Ready&status=Error", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance", method: "POST", body: '{"name":"worker-1","tenantId":"tenant-1","vpcId":"vpc-1","instanceTypeId":"type-1"}' },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/batch", method: "POST", body: '{"namePrefix":"worker","count":2,"tenantId":"tenant-1","instanceTypeId":"type-1","vpcId":"vpc-1"}' },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/instance%2F1?includeRelation=Tenant&includeRelation=Machine", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/instance%2F1", method: "PATCH", body: '{"triggerReboot":true,"applyUpdatesOnReboot":true}' },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/instance%2F1/status-history?pageNumber=1&pageSize=50&orderBy=CREATED_DESC", method: "GET", body: undefined },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/instance%2F1", method: "DELETE", body: '{"isRepairTenant":false}' },
    { url: "/proxy/nico-rest/v2/org/test-org/nico/instance/instance%2F2", method: "DELETE", body: undefined }
  ]);
});

test("nested association and status-history helpers retrieve every canonical page", async () => {
  const associationItems = Array.from({ length: 105 }, (_, index) => ({ id: `association-${index}`, machineId: `machine-${index}` }));
  const historyItems = Array.from({ length: 205 }, (_, index) => ({ status: index === 204 ? "Ready" : "Provisioning", created: `2026-08-28T00:${String(index % 60).padStart(2, "0")}:00Z` }));
  const requested = [];
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: async (url) => {
      const requestURL = new URL(url, "http://nico.test");
      const pageNumber = Number(requestURL.searchParams.get("pageNumber"));
      const pageSize = Number(requestURL.searchParams.get("pageSize"));
      const source = requestURL.pathname.endsWith("/status-history") ? historyItems : associationItems;
      requested.push([requestURL.pathname, pageNumber]);
      return new Response(JSON.stringify(source.slice((pageNumber - 1) * pageSize, pageNumber * pageSize)), {
        headers: { "X-Pagination": JSON.stringify({ pageNumber, pageSize, total: source.length }) }
      });
    }
  });

  assert.equal((await client.getInstanceTypeMachineAssociations("type-1")).length, 105);
  assert.equal((await client.getInstanceStatusHistory("instance-1")).length, 205);
  assert.deepEqual(requested.map((entry) => entry[1]), [1, 2, 1, 2, 3]);
});

test("nested instance fabric helpers retrieve every canonical interface page", async () => {
  const infinibandInterfaces = Array.from({ length: 101 }, (_, index) => ({
    id: `ib-${index + 1}`,
    partitionId: "ib-partition-a"
  }));
  const nvLinkInterfaces = Array.from({ length: 201 }, (_, index) => ({
    id: `nvlink-${index + 1}`,
    nvLinkLogicalPartitionId: "nvlink-partition-a"
  }));
  const requested = [];
  const client = new NicoApiClient({
    organization: "test org",
    fetch: async (url) => {
      const requestURL = new URL(url, "http://nico.test");
      const pageNumber = Number(requestURL.searchParams.get("pageNumber"));
      const pageSize = Number(requestURL.searchParams.get("pageSize"));
      const source = requestURL.pathname.endsWith("/infiniband-interface") ? infinibandInterfaces : nvLinkInterfaces;
      requested.push([requestURL.pathname, pageNumber]);
      return new Response(JSON.stringify(source.slice((pageNumber - 1) * pageSize, pageNumber * pageSize)), {
        headers: { "X-Pagination": JSON.stringify({ pageNumber, pageSize, total: source.length }) }
      });
    }
  });

  assert.equal((await client.getInstanceInfiniBandInterfaces("instance/1")).length, 101);
  assert.equal((await client.getInstanceNVLinkInterfaces("instance/1")).length, 201);
  assert.deepEqual(requested, [
    ["/proxy/nico-rest/v2/org/test%20org/nico/instance/instance%2F1/infiniband-interface", 1],
    ["/proxy/nico-rest/v2/org/test%20org/nico/instance/instance%2F1/infiniband-interface", 2],
    ["/proxy/nico-rest/v2/org/test%20org/nico/instance/instance%2F1/nvlink-interface", 1],
    ["/proxy/nico-rest/v2/org/test%20org/nico/instance/instance%2F1/nvlink-interface", 2],
    ["/proxy/nico-rest/v2/org/test%20org/nico/instance/instance%2F1/nvlink-interface", 3]
  ]);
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

test("discovery detail requests can be aborted when a watch stops", async () => {
  const calls = [];
  const controller = new AbortController();
  const client = new NicoApiClient({
    organization: "test-org",
    fetch: (url, options) => new Promise((resolve, reject) => {
      calls.push({ url, options });
      options.signal.addEventListener("abort", () => reject(new Error("aborted")), { once: true });
    })
  });
  const results = Promise.allSettled([
    client.getExpectedMachine("expected/a", undefined, { signal: controller.signal }),
    client.getMachine("machine/a", undefined, { signal: controller.signal })
  ]);
  await new Promise(setImmediate);
  controller.abort();
  assert.equal(calls.length, 2);
  assert.ok(calls[0].url.endsWith("/expected-machine/expected%2Fa"));
  assert.ok(calls[1].url.endsWith("/machine/machine%2Fa"));
  for (const call of calls) assert.equal(call.options.signal, controller.signal);
  for (const result of await results) {
    assert.equal(result.status, "rejected");
    assert.equal(result.reason.message, "aborted");
  }
});

test("a stalled inventory read times out and retains partial collection results", { timeout: 2000 }, async () => {
  const client = new NicoApiClient({ organization: "test-org", readTimeoutMs: 15,
    fetch: async (url, options) => {
      if (new URL(url, "http://nico.test").searchParams.get("pageNumber") === "1") {
        return new Response(JSON.stringify([{ id: "known-machine" }]));
      }
      return new Promise((resolve, reject) => options.signal.addEventListener("abort", () => reject(options.signal.reason), { once: true }));
    }
  });
  await assert.rejects(client.listAll("machines", { pageSize: 1 }), (error) => {
    assert.ok(error instanceof NicoCollectionError);
    assert.equal(error.status, 408);
    assert.deepEqual(error.partialItems, [{ id: "known-machine" }]);
    assert.match(error.message, /timed out/);
    return true;
  });
});

test("read timeouts preserve caller cancellation and do not change mutation signals", async () => {
  const caller = new AbortController();
  const client = new NicoApiClient({ organization: "test-org", readTimeoutMs: 1000,
    fetch: async (url, options) => {
      if (options.method === "POST") {
        assert.equal(options.signal, caller.signal);
        return new Response("{}");
      }
      return new Promise((resolve, reject) => {
        const cancelled = () => reject(options.signal.reason);
        if (options.signal.aborted) cancelled();
        else options.signal.addEventListener("abort", cancelled, { once: true });
      });
    }
  });
  const read = client.request("GET", "/read", { signal: caller.signal });
  caller.abort(new Error("caller cancelled"));
  await assert.rejects(read, /caller cancelled/);
  await client.request("POST", "/write", { signal: caller.signal });
});
