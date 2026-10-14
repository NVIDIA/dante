// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const assert = require("node:assert/strict");
const test = require("node:test");
const { values, rootPrefix } = require("../onboarding-defaults.js");

test("root networks avoid overlapping parent blocks and existing child ranges", () => {
  const blocks = [{ prefix: "10.60.0.0", prefixLength: 15 }, { prefix: "10.62.128.0", prefixLength: 24 }];
  assert.equal(rootPrefix(blocks), "10.63.0.0");
  assert.equal(rootPrefix([{ prefix: "10.0.0.0", prefixLength: 8 }]), "");
});

test("expected host identities skip existing MACs or serial numbers at this site", () => {
  const defaults = values("create-expected-machine", { siteId: "site-a", data: { expectedMachines: [
    { siteId: "site-a", bmcMacAddress: "02:00:00:01:00:04", name: "dsx-demo-host-1" },
    { siteId: "site-a", chassisSerialNumber: "020000020004" },
    { siteId: "site-b", bmcMacAddress: "02:00:00:03:00:04", name: "dsx-demo-host-2" }
  ] } });
  assert.equal(defaults.bmcMacAddress, "02:00:00:03:00:04");
  assert.equal(defaults.chassisSerialNumber, "020000030004");
  assert.deepEqual(JSON.parse(defaults.fallbackDPUSerialNumbers), ["MT020000030003"]);
  assert.equal(defaults.name, "dsx-demo-host-2");
});

test("address-space names avoid collisions across both subnet and prefix collections", () => {
  const defaults = values("create-address-space", { siteId: "site-a", data: {
    subnets: [{ siteId: "site-a", name: "DSX-DEMO-network-1" }],
    vpcPrefixes: [{ siteId: "site-a", name: "dsx-demo-network-2" }]
  } });
  assert.equal(defaults.name, "dsx-demo-network-3");
});
