// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function expose(root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  if (root) root.NICO_HARDWARE_MODELS = api;
})(typeof window === "undefined" ? globalThis : window, function hardwareModels() {
  "use strict";
  const field = (name, label, type = "text", extra = {}) => ({ name, label, type, ...extra });
  const metadata = [field("name", "Name"), field("description", "Description"), field("labels", "Labels", "object", { hint: 'String values, for example {"location.room":"A"}. Use {} to clear.' })];
  const placement = [field("rackId", "Rack ID"), field("slotId", "Slot", "integer"), field("trayIdx", "Tray index", "integer"), field("hostId", "Host index", "integer")];
  const credentials = [field("defaultBmcUsername", "BMC username", "text", { max: 16, secret: true }), field("defaultBmcPassword", "BMC password", "password", { max: 20, secret: true })];
  const common = [field("bmcMacAddress", "BMC MAC address", "mac", { required: true }), ...credentials, field("bmcIpAddress", "BMC IP address", "ip"), ...placement, field("manufacturer", "Manufacturer"), field("model", "Model"), ...metadata];
  const schemas = Object.freeze({
    expectedRacks: { label: "Expected racks", singular: "expected rack", fields: [field("rackId", "Rack ID", "text", { required: true, immutable: true }), field("rackProfileId", "Rack profile ID", "text", { required: true, hint: "Use an existing site-configured profile ID. Nico REST does not expose a profile catalog." }), ...metadata] },
    expectedMachines: { label: "Expected machines", singular: "expected machine", fields: [field("chassisSerialNumber", "Chassis serial number", "text", { required: true, max: 32 }), ...common, field("fallbackDPUSerialNumbers", "Fallback DPU serial numbers", "strings"), field("skuId", "SKU ID", "uuid"), field("isDpfEnabled", "DPF enabled", "boolean"), field("hostLifecycleProfile", "Host lifecycle profile", "object", { hint: 'For example {"disableLockdown":false}.' })] },
    expectedSwitches: { label: "Expected switches", singular: "expected switch", fields: [field("switchSerialNumber", "Switch serial number", "text", { required: true, max: 32 }), ...common, field("nvOsUsername", "NVOS username", "text", { secret: true }), field("nvOsPassword", "NVOS password", "password", { secret: true }), field("nvosMacAddresses", "NVOS MAC addresses", "strings")] },
    expectedPowerShelves: { label: "Expected power shelves", singular: "expected power shelf", fields: [field("shelfSerialNumber", "Shelf serial number", "text", { required: true, max: 32 }), ...common] },
    taskRules: { label: "Task rules", singular: "task rule", fields: [field("name", "Name", "text", { required: true }), field("description", "Description"), field("operationType", "Operation type", "select", { required: true, immutable: true, choices: ["PowerControl", "FirmwareControl"] }), field("operationCode", "Operation code", "text", { required: true, immutable: true, hint: "Must match an operation supported by this site's Flow service." }), field("ruleDefinition", "Rule definition", "object", { required: true, hint: "Version and steps with componentType, stage, maxParallel, timeout, retry, preOperation, mainOperation, postOperation and delayAfter. Flow validates executable rules." })] }
  });
  const labels = Object.freeze({ ...Object.fromEntries(Object.entries(schemas).map(([key, s]) => [key, s.label])), racks: "Observed racks", trays: "Observed trays", tasks: "Tasks", taskRuns: "Task runs", domains: "NVLink domains" });
  const expected = Object.keys(schemas).filter((name) => name.startsWith("expected"));
  const mac = /^([0-9a-f]{2}[:-]){5}[0-9a-f]{2}$/i;
  const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
  const object = (v) => v !== null && typeof v === "object" && !Array.isArray(v);
  function scrub(value) {
    if (Array.isArray(value)) return value.map(scrub);
    if (!object(value)) return value;
    return Object.fromEntries(Object.entries(value).map(([key, v]) => [key, /password|username|token|authenticationData|credential|secret/i.test(key) ? "[redacted]" : scrub(v)]));
  }
  function requestBody(resource, input, { siteId, update = false, original = {}, batch = false } = {}) {
    const schema = schemas[resource];
    if (!schema || !object(input)) throw new Error("Expected a resource object");
    const permitted = new Set(schema.fields.map((f) => f.name).concat("siteId", "id"));
    const unknown = Object.keys(input).filter((key) => !permitted.has(key));
    if (unknown.length) throw new Error(`Unsupported fields: ${unknown.join(", ")}`);
    if (input.id !== undefined && !update) throw new Error("Record IDs are assigned by Nico; omit id when creating a record");
    if (input.siteId && input.siteId !== siteId) throw new Error("Every record must belong to the active site");
    const body = {};
    for (const f of schema.fields) {
      const value = input[f.name];
      if (update && f.immutable) {
        if (value !== undefined && value !== original[f.name]) throw new Error(`${f.label} cannot be changed`);
        continue;
      }
      if (value === undefined) {
        if (!update && f.required) throw new Error(`${f.label} is required`);
        continue;
      }
      if (value === null) throw new Error(`${f.label}: omit to preserve; null is not a clear operation`);
      if (JSON.stringify(value).includes('"[redacted]"')) throw new Error(`${f.label} contains redacted values; re-enter those values before submitting changes`);
      if (f.type === "integer") {
        if (!Number.isInteger(value) || value < 0 || value > 2147483647) throw new Error(`${f.label} must be a non-negative 32-bit integer`);
      } else if (f.type === "boolean") {
        if (typeof value !== "boolean") throw new Error(`${f.label} must be true or false`);
      } else if (f.type === "object") {
        if (!object(value)) throw new Error(`${f.label} must be a JSON object`);
      } else if (f.type === "strings") {
        if (!Array.isArray(value) || value.some((v) => typeof v !== "string" || !v.trim())) throw new Error(`${f.label} must be a JSON array of non-empty strings`);
      } else {
        if (typeof value !== "string") throw new Error(`${f.label} must be text`);
        if (!value.trim() && !f.secret && !(resource === "taskRules" && f.name === "description")) throw new Error(`${f.label} cannot be empty; omit to preserve`);
        if (f.max && value.length > f.max) throw new Error(`${f.label} is limited to ${f.max} characters`);
        if (f.type === "mac" && !mac.test(value)) throw new Error(`${f.label} must be a MAC address`);
        if (f.type === "uuid" && !uuid.test(value)) throw new Error(`${f.label} must be a UUID`);
        if (f.type === "select" && !f.choices.includes(value)) throw new Error(`${f.label} is not supported`);
        if (f.type === "ip") {
          const ipv4 = /^(\d{1,3}\.){3}\d{1,3}$/.test(value) && value.split(".").every((n) => Number(n) <= 255);
          let ipv6 = false;
          try { ipv6 = value.includes(":") && new URL(`http://[${value}]/`).hostname.startsWith("["); } catch { /* invalid address */ }
          if (!ipv4 && !ipv6) throw new Error(`${f.label} must be an IPv4 or IPv6 address`);
        }
      }
      if (f.name === "labels" && Object.values(value).some((v) => typeof v !== "string")) throw new Error("Labels must have string values");
      if (f.name === "nvosMacAddresses" && (value.some((v) => !mac.test(v)) || new Set(value.map((v) => v.toLowerCase().replaceAll("-", ":"))).size !== value.length)) throw new Error("NVOS MAC addresses must be valid and unique");
      if (f.name === "hostLifecycleProfile" && (Object.keys(value).some((k) => k !== "disableLockdown") || typeof value.disableLockdown !== "boolean")) throw new Error("Host lifecycle profile requires disableLockdown: true or false");
      body[f.name] = value;
    }
    if (update && !Object.keys(body).length) throw new Error("Change at least one mutable field");
    if (!update || resource === "taskRules") body.siteId = siteId;
    if (batch && update) {
      if (!input.id) throw new Error("Batch updates require each record ID");
      body.id = input.id;
    }
    return body;
  }
  function bulkBody(resource, items, options) {
    if (!Array.isArray(items)) throw new Error("Expected a JSON array of records");
    if (resource === "expectedMachines" && (!items.length || items.length > 100)) throw new Error("Machine batches require 1–100 records");
    const ids = new Set();
    const bodies = items.map((item) => {
      let original = {};
      if (options.update) {
        original = options.records?.find((record) => record.id === item.id);
        if (!original || ids.has(item.id)) throw new Error("Batch IDs must be unique records from the active site's loaded inventory");
        ids.add(item.id);
      }
      return requestBody(resource, item, { ...options, original, batch: true });
    });
    if (options.update) {
      const keys = (body) => Object.keys(body).filter((k) => !["id", "bmcIpAddress"].includes(k)).sort().join(",");
      if (bodies.some((body) => keys(body) !== keys(bodies[0]))) throw new Error("Machine batch updates must supply the same fields, except bmcIpAddress");
    }
    return bodies;
  }
  function permissions(context, site, targeted = false) {
    const owned = Boolean(site?.id && context.currentProviderId && site.infrastructureProviderId === context.currentProviderId);
    const provider = context.activePerspective === "provider" && owned;
    const tenant = Boolean(site?.id && context.activePerspective === "tenant" && context.tenantAdmin && targeted);
    return {
      readExpected: Boolean((provider && (context.providerAdmin || context.providerViewer)) || tenant),
      writeExpected: Boolean((provider && context.providerAdmin) || tenant),
      createExpected: Boolean(((provider && context.providerAdmin) || tenant) && site?.status === "Registered"),
      flow: Boolean(provider && context.providerAdmin && site?.capabilities?.flow === true)
    };
  }
  const terminal = (resource, status) => (resource === "tasks" ? ["Succeeded", "Failed", "Terminated"] : ["Completed", "CompletedWithFailures", "Failed", "Cancelled"]).includes(status);
  function verifyFields(actual, requested) {
    const normalize = (v) => Array.isArray(v) ? v.map(normalize) : object(v) ? Object.fromEntries(Object.entries(v).sort(([a], [b]) => a.localeCompare(b)).map(([k, value]) => [k, normalize(value)])) : v;
    const mismatches = Object.entries(requested).filter(([key, value]) => !/password|username|authenticationData/i.test(key)
      && JSON.stringify(normalize(actual?.[key])) !== JSON.stringify(normalize(value))).map(([key]) => key);
    if (mismatches.length) throw new Error(`Read-back differs from the submitted values: ${mismatches.join(", ")}. Refresh before retrying.`);
  }
  function taskActions(resource, item) {
    if (resource === "tasks") return ["Pending", "Running"].includes(item.status) ? ["cancel"] : [];
    if (resource !== "taskRuns") return [];
    if (item.status === "Paused") return [...(item.statusReason === "PhaseGate" ? ["advance"] : ["resume"]), "cancel"];
    if (["Pending", "Running"].includes(item.status)) return ["pause", "cancel"];
    return [];
  }
  return Object.freeze({ schemas, labels, expected, field, requestBody, bulkBody, permissions, scrub, object, terminal, taskActions, verifyFields });
});
