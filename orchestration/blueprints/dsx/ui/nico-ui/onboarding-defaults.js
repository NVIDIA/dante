// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function exposeOnboardingDefaults() {
  "use strict";

  const resources = Object.freeze({
    "create-ip-block": ["ipBlocks", "overlay"],
    "create-expected-machine": ["expectedMachines", "host"],
    "create-instance-type": ["instanceTypes", "compute"],
    "create-compute-allocation": ["allocations", "compute-allocation"],
    "create-network-allocation": ["allocations", "network-allocation"],
    "create-vpc": ["vpcs", "vpc"],
    "create-address-space": ["subnets", "network"],
    "create-operating-system": ["operatingSystems", "local-disk"],
    "create-instance": ["instances", "worker"]
  });

  function nextName(stem, items) {
    const names = new Set(items.map((item) => String(item.name || "").toLowerCase()));
    let number = 1;
    while (names.has(`dsx-demo-${stem}-${number}`)) number += 1;
    return `dsx-demo-${stem}-${number}`;
  }

  function rootPrefix(blocks) {
    const number = (prefix) => prefix.split(".").reduce((value, octet) => value * 256 + Number(octet), 0);
    const ranges = blocks.filter((block) => /^\d+\.\d+\.\d+\.\d+$/.test(block.prefix || "")
      && Number.isInteger(block.prefixLength) && block.prefixLength >= 0 && block.prefixLength <= 32)
      .map((block) => {
        const size = 2 ** (32 - block.prefixLength);
        const start = Math.floor(number(block.prefix) / size) * size;
        return [start, start + size - 1];
      });
    for (let offset = 0; offset < 256; offset += 1) {
      const prefix = `10.${(60 + offset) % 256}.0.0`;
      const start = number(prefix);
      if (!ranges.some(([first, last]) => start <= last && start + 65535 >= first)) return prefix;
    }
    return "";
  }

  function expectedHost(items) {
    // Match the identities in the NICo local VM lab's provision.sh.
    let number = 1;
    let mac, serial;
    do {
      mac = `02:00:00:${number.toString(16).padStart(2, "0")}:00:04`;
      serial = `020000${String(number).padStart(2, "0")}0004`;
      number += 1;
    } while (number <= 256 && items.some((item) => item.bmcMacAddress?.toLowerCase() === mac || item.chassisSerialNumber === serial));
    if (number > 256) return {};
    return { bmcMacAddress: mac, chassisSerialNumber: serial,
      fallbackDPUSerialNumbers: JSON.stringify([`MT${serial.slice(0, -1)}3`]),
      defaultBmcUsername: "root", defaultBmcPassword: "factory_password" };
  }

  function values(workflow, { data, siteId, tenantOrg }) {
    const siteItems = (collection) => (data[collection] || []).filter((item) => !item.siteId || item.siteId === siteId);
    const resource = resources[workflow];
    const result = resource ? {
      name: nextName(resource[1], workflow === "create-address-space"
        ? [...siteItems("subnets"), ...siteItems("vpcPrefixes")] : siteItems(resource[0]))
    } : {};
    if (workflow === "create-tenant-account") result.tenantOrg = tenantOrg;
    if (workflow === "create-ip-block") Object.assign(result, {
      prefix: rootPrefix(siteItems("ipBlocks")), prefixLength: 16, routingType: "DatacenterOnly", protocolVersion: "IPv4"
    });
    if (workflow === "create-expected-machine") Object.assign(result, expectedHost(siteItems("expectedMachines")));
    if (workflow === "create-operating-system") Object.assign(result, {
      description: "Boot the demo host's installed operating system",
      // The local VM lab uses this to return from iPXE to its existing disk.
      ipxeScript: "#!ipxe\nexit", userData: "", phoneHomeEnabled: false
    });
    return result;
  }

  const api = Object.freeze({ resources, values, nextName, rootPrefix });
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  if (typeof window !== "undefined") window.NICO_ONBOARDING_DEFAULTS = api;
})();
