// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const { parseHash, formatHash, resourceDefinitions, hardwareResources, perspectives, views } = require("../routes.js");

test("all resource kinds round-trip through canonical URLs with explicit perspective and site", () => {
  for (const perspective of perspectives) {
    for (const [kind, definition] of Object.entries(resourceDefinitions)) {
      const hash = formatHash({ perspective, kind, id: "resource-42", siteId: "site-a" });
      assert.equal(hash, `#${perspective}/${definition.view}/${kind}/resource-42?site=site-a`);
      assert.deepEqual(parseHash(hash), {
        perspective, view: definition.view, kind, id: "resource-42", siteId: "site-a", hardwareResource: "", valid: true, legacy: false
      });
    }
  }
});

test("page and hardware-tab routes retain explicit scope without inventing a detail target", () => {
  for (const perspective of perspectives) {
    for (const view of views) {
      assert.deepEqual(parseHash(formatHash({ perspective, view })), {
        perspective, view, kind: "", id: "", siteId: "", hardwareResource: "", valid: true, legacy: false
      });
    }
  }
  for (const hardwareResource of hardwareResources) {
    for (const id of ["", "equipment-42"]) {
      const hash = formatHash({ perspective: "provider", hardwareResource, id, siteId: "site-a" });
      assert.equal(hash, `#provider/hardware/${hardwareResource}${id ? `/${id}` : ""}?site=site-a`);
      assert.deepEqual(parseHash(hash), {
        perspective: "provider", view: "hardware", hardwareResource, kind: "", id, siteId: "site-a", valid: true, legacy: false
      });
    }
  }
});

test("IDs and site scopes round-trip URI reserved characters and Unicode exactly once", () => {
  const id = "部署 /?#&=+%:reserved%2Fid";
  const siteId = "site /?#&=+%部署";
  const hash = formatHash({ perspective: "tenant", kind: "instance", id, siteId });
  assert.equal(hash, `#tenant/instances/instance/${encodeURIComponent(id)}?site=${encodeURIComponent(siteId)}`);
  assert.equal(parseHash(hash).id, id);
  assert.equal(parseHash(hash).siteId, siteId);
  assert.equal(parseHash("#provider/sites?site=site+name").siteId, "site name");
  assert.equal(parseHash("#provider/sites?site=site%2Bname").siteId, "site+name");
});

test("legacy pages, machine links, collection links, and explicit kinds retain unspecified perspective", () => {
  for (const hash of ["", "#"]) {
    assert.deepEqual(parseHash(hash), {
      perspective: "", view: "overview", kind: "", id: "", siteId: "", hardwareResource: "", valid: true, legacy: true
    });
  }
  for (const view of views) {
    assert.deepEqual(parseHash(`#${view}`), {
      perspective: "", view, kind: "", id: "", siteId: "", hardwareResource: "", valid: true, legacy: true
    });
  }
  for (const [fragment, kind] of [["machines", "machine"], ["instances", "instance"], ["vpcs", "vpc"], ["tenants", "tenant"]]) {
    assert.deepEqual(parseHash(`#${fragment}/an%2Fid?site=a%2Fb`), {
      perspective: "", view: resourceDefinitions[kind].view, kind, id: "an/id", siteId: "a/b", hardwareResource: "", valid: true, legacy: true
    });
  }
  assert.equal(parseHash("#network/vpc/vpc-a").kind, "vpc");
  assert.equal(parseHash("#hardware/tasks/task-a?site=site-a").hardwareResource, "tasks");
});

test("retired racks pages and resource links resolve to canonical Hardware routes", () => {
  const id = "rack /?#&=+%部署";
  const siteId = "site /?#&=+%部署";
  for (const perspective of ["", ...perspectives]) {
    const prefix = perspective ? `${perspective}/` : "";
    const targets = [[`#${prefix}racks`, ""], [`#${prefix}racks/rack/${encodeURIComponent(id)}`, id]];
    if (!perspective) targets.push([`#racks/${encodeURIComponent(id)}`, id]);
    for (const [hash, resourceId] of targets) {
      const route = parseHash(`${hash}?site=${encodeURIComponent(siteId)}`);
      assert.deepEqual(route, {
        perspective, view: "hardware", kind: "", id: resourceId, siteId, hardwareResource: "racks", valid: true, legacy: true
      });
      const canonical = formatHash({ ...route, perspective: perspective || "tenant" });
      assert.equal(canonical, `#${perspective || "tenant"}/hardware/racks${resourceId ? `/${encodeURIComponent(resourceId)}` : ""}?site=${encodeURIComponent(siteId)}`);
      assert.deepEqual(parseHash(canonical), { ...route, perspective: perspective || "tenant", legacy: false });
    }
  }
  assert.equal(parseHash("#racks").siteId, "");
  assert.equal(parseHash("#racks/rack").id, "rack");
});

test("invalid fragments cannot produce a resource target or unintended perspective", () => {
  const invalid = [
    "#operations", "#provider/operations", "#provider/operations/task/run-a",
    "#operations/repair/finding-a", "#taskRuns/run-a", "#repairs/finding-a",
    "#?site=site-a", "#unknown", "#admin/instances/instance/a", "#provider", "#provider/unknown",
    "#provider/instances/instance", "#provider/instances/instance/", "#provider/instances/instance/a/extra",
    "#provider/instances/vpc/a", "#provider/network/toString/a", "#provider/network/__proto__/a",
    "#provider/hardware/noSuchCollection/a", "#provider/hardware/domains/a", "#provider/hardware/tasks/",
    "#racks/", "#racks/rack/", "#racks/machine/a", "#racks/rack/a/extra",
    "#provider/racks/a", "#tenant/racks/rack", "#read-only/racks/machine/a", "#provider/racks/rack/a/extra",
    "#racks/%00", "#racks/rack/%", "#tenant/racks?site=a&site=b",
    "#machines/", "#machines/a/extra", "#instances/%", "#machines/%GG", "#machines/%E0%A4%A",
    "#provider/sites?site=%", "#provider/sites?site=a&site=b", "#provider/sites?site=", "#provider/sites?site",
    "#provider/sites?site=%00", "#machines/%0A", "#provider//machines/machine/a", "#provider/machines/machine/a?unknown=%GG"
  ];
  for (const hash of invalid) {
    assert.deepEqual(parseHash(hash), {
      perspective: "", view: "overview", kind: "", id: "", siteId: "", hardwareResource: "", valid: false, legacy: false
    }, hash);
  }
  assert.equal(parseHash(null).valid, false);
  assert.equal(parseHash("#provider/sites?tracking=ignored&site=site-a&another=value").siteId, "site-a");
});

test("formatter rejects invalid field combinations and malformed Unicode safely", () => {
  const invalid = [
    { perspective: "provider", view: "operations" },
    { perspective: "provider", kind: "task", id: "run-a" },
    { perspective: "provider", kind: "repair", id: "finding-a" },
    {}, { perspective: "admin" }, { perspective: "provider", view: "unknown" },
    { perspective: "provider", view: "network", kind: "instance", id: "a" },
    { perspective: "provider", kind: "instance" }, { perspective: "provider", id: "a" },
    { perspective: "provider", kind: "toString", id: "a" }, { perspective: "provider", kind: "__proto__", id: "a" },
    { perspective: "provider", hardwareResource: "tasks", kind: "task", id: "a" },
    { perspective: "provider", hardwareResource: "tasks", view: "machines" },
    { perspective: "provider", hardwareResource: "domains" }, { perspective: "provider", siteId: 42 },
    { perspective: "provider", view: "racks" }, { perspective: "provider", kind: "rack", id: "a" },
    { perspective: "provider", view: "racks", hardwareResource: "racks" },
    { perspective: "provider", kind: "machine", id: "\ud800" }, { perspective: "provider", siteId: "\u0000" }
  ];
  for (const route of invalid) assert.equal(formatHash(route), "", JSON.stringify(route));
  assert.equal(formatHash(null), "");
});

test("route metadata is immutable and describes every detail drawer collection", () => {
  assert.ok(Object.isFrozen(resourceDefinitions));
  assert.ok(Object.isFrozen(hardwareResources));
  assert.ok(!views.includes("racks"));
  assert.equal(resourceDefinitions.rack, undefined);
  assert.equal(resourceDefinitions.task, undefined);
  assert.equal(resourceDefinitions.repair, undefined);
  assert.ok(!views.includes("operations"));
  assert.equal(resourceDefinitions.component.collection, "kubernetesComponents");
  assert.equal(resourceDefinitions.tenant.collection, "tenantAccounts");
  for (const definition of Object.values(resourceDefinitions)) {
    assert.ok(Object.isFrozen(definition));
    assert.ok(views.includes(definition.view));
    assert.ok(definition.collection);
  }
});
