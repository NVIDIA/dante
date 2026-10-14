// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const test = require("node:test");
const assert = require("node:assert/strict");
const { machineInventory } = require("../adapters/infrastructure-models.js");
const machine = { id: "discovered", controllerMachineId: "discovered", siteId: "site-a", status: "Initializing", metadata: { serialNumber: "SERIAL-A" } };
const expected = { id: "registration", name: "host-1", siteId: "site-a", chassisSerialNumber: "SERIAL-A", machineId: null };
const { resourceSummary } = require("../hardware-view.js");

test("rack summaries expose component firmware without inventing a rack-wide version", () => {
  const html = resourceSummary({ id: "rack-a", components: [
    { id: "tray-a", firmwareVersion: "24.07", position: { slotId: 0, trayIdx: 0 } },
    { id: "tray-b", firmwareVersion: "25.01" }
  ] }, "racks");
  assert.match(html, /Firmware version<\/dt><dd><span class="hardware-muted">Not reported/);
  assert.match(html, /24\.07/);
  assert.match(html, /25\.01/);
  assert.match(html, /Slot 0 · Tray 0/);
  assert.doesNotMatch(html, /<table|\[object Object\]/);
});

test("nested response values remain readable, escaped, and credential-redacted", () => {
  const html = resourceSummary({ id: "<rack>", description: { cooling: "liquid", bmcPassword: "private-value" },
    location: { row: 0 }, labels: { enabled: false }, firmwareVersion: '<script>alert(1)</script>' }, "racks");
  assert.match(html, /&lt;rack&gt;/);
  assert.match(html, /&lt;script&gt;/);
  assert.match(html, /liquid/);
  assert.match(html, /<dd>0<\/dd>/);
  assert.match(html, /<dd>No<\/dd>/);
  assert.doesNotMatch(html, /private-value|<script>|\[object Object\]/);
});

test("expected summaries do not claim discovery or observed firmware", () => {
  const html = resourceSummary(expected, "expectedMachines");
  assert.match(html, /Expected hardware/);
  assert.match(html, /Not reported in registration/);
  assert.doesNotMatch(html, /Awaiting hardware report/);
});

test("a registered machine stays visible before discovery and becomes one named row after discovery", () => {
  const before = machineInventory([], [expected]);
  assert.equal(before[0].status, "Expected");
  assert.equal(before[0].health.status, "Not reported");
  const after = machineInventory([machine], [expected]);
  assert.equal(after.length, 1);
  assert.equal(after[0].id, "discovered");
  assert.equal(after[0].displayName, "host-1");
  assert.equal(after[0].status, "Initializing");
  assert.equal(after[0].registration.id, "registration");
});

test("an authoritative machine link wins over changed serial metadata", () => {
  const rows = machineInventory([machine], [{ ...expected, machineId: machine.id, chassisSerialNumber: "CHANGED" }]);
  assert.equal(rows.length, 1);
  assert.equal(machineInventory([machine], [{ ...expected, machineId: "another-machine" }]).length, 2);
});

test("matching never merges cross-site or ambiguous inventory", () => {
  assert.equal(machineInventory([machine], [{ ...expected, siteId: "site-b" }]).length, 2);
  assert.equal(machineInventory([machine, { ...machine, id: "duplicate" }], [expected]).length, 3);
  assert.equal(machineInventory([machine], [expected, { ...expected, id: "duplicate" }]).length, 3);
  assert.equal(machineInventory([{ ...machine, siteId: "" }], [{ ...expected, siteId: "" }]).length, 2);
});

test("equipment telemetry requires a unique match at the same site", () => {
  const tray = { id: "tray-a", siteId: "site-a", serialNumber: "SERIAL-A", powerState: "on", firmwareVersion: "2.4" };
  const [row] = machineInventory([machine], [expected], [tray]);
  assert.equal(row.metadata.powerState, "on");
  assert.equal(row.metadata.firmwareVersion, "2.4");
  for (const trays of [[{ ...tray, siteId: "site-b" }], [tray, { ...tray, id: "duplicate" }]]) {
    assert.equal(machineInventory([machine], [expected], trays)[0].metadata.powerState, "Not reported");
  }
  assert.equal(machineInventory([{ ...machine, metadata: { ...machine.metadata, powerState: "off" } }], [], [tray])[0].metadata.powerState, "off");
});
