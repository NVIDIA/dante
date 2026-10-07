// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function expose(root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  if (root) root.NICO_INFRASTRUCTURE = api;
})(typeof window === "undefined" ? globalThis : window, function infrastructureModels() {
  "use strict";
  const meaningful = (value) => value && !["—", "Unknown", "Not returned", "Not reported"].includes(value);
  const sameSite = (a, b) => Boolean(a.siteId && a.siteId === b.siteId);

  // A unique serial reconciles discovery while the API's expected-machine link
  // catches up. Never merge ambiguous serials, different sites, or conflicting IDs.
  function machineInventory(machines = [], expected = [], trays = []) {
    const candidates = expected.map((record) => machines.filter((machine) => sameSite(record, machine)
      && (record.machineId ? [machine.id, machine.controllerMachineId].includes(record.machineId)
        : meaningful(record.chassisSerialNumber) && record.chassisSerialNumber === machine.metadata?.serialNumber)));
    const matches = new Map();
    expected.forEach((record, index) => {
      const [machine] = candidates[index];
      if (candidates[index].length === 1 && candidates.filter((items) => items.includes(machine)).length === 1) matches.set(machine.id, record);
    });
    const linked = new Set(matches.values());
    const observed = machines.map((machine) => {
      const registration = matches.get(machine.id);
      const equipment = trays.filter((tray) => sameSite(tray, machine)
        && (tray.machineId ? [machine.id, machine.controllerMachineId].includes(tray.machineId)
          : meaningful(tray.serialNumber) && tray.serialNumber === machine.metadata?.serialNumber));
      const tray = equipment.length === 1 ? equipment[0] : null;
      return { ...machine, registration, expectedOnly: false,
        displayName: registration?.name || machine.hostname || machine.controllerMachineId,
        hardwareRecord: tray,
        metadata: { ...machine.metadata,
          powerState: meaningful(machine.metadata?.powerState) ? machine.metadata.powerState : tray?.powerState || "Not reported",
          firmwareVersion: machine.metadata?.firmwareVersion || tray?.firmwareVersion || "Not reported"
        }
      };
    });
    const pending = expected.filter((record) => !linked.has(record)).map((record) => ({
      id: record.id, siteId: record.siteId, controllerMachineId: record.name || record.id,
      displayName: record.name || record.id, registration: record, expectedOnly: true,
      status: "Expected", allocationStatus: "Not discovered", instanceTypeId: "", tenantId: null, instanceId: null,
      controllerMachineType: [record.manufacturer, record.model].filter(Boolean).join(" "),
      health: { status: "Not reported", alertCount: 0 },
      placementInRack: { rackId: record.rackId || "", rackName: record.rackId || "Unplaced",
        rackUnit: record.slotId == null ? "—" : `U${record.slotId}${record.trayIdx == null ? "" : ` · Tray ${record.trayIdx}`}` },
      metadata: { serialNumber: record.chassisSerialNumber || "—", bmcIp: record.bmcIpAddress || record.bmcMacAddress || "—", powerState: "Not reported", firmwareVersion: "Not reported" },
      lastSeenAt: null
    }));
    return [...pending, ...observed];
  }
  return Object.freeze({ machineInventory });
});
