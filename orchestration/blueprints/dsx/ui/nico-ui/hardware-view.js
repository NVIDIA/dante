// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function expose(root, factory) {
  const api = factory(root.NICO_HARDWARE_MODELS || (typeof require === "function" ? require("./adapters/hardware-models.js") : null));
  if (typeof module === "object" && module.exports) module.exports = api;
  root.NICO_HARDWARE_VIEW = api;
})(typeof window === "undefined" ? globalThis : window, function hardwareView(M) {
  "use strict";
  const esc = (value) => String(value ?? "").replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;").replaceAll("'", "&#039;");
  const present = (value) => value !== undefined && value !== null && value !== "";
  const humanize = (value) => String(value).replace(/([a-z])([A-Z])/g, "$1 $2").replaceAll("_", " ");
  const groups = Object.freeze({
    expected: { label: "Registrations", resources: { expectedRacks: "Racks", expectedMachines: "Machines", expectedSwitches: "Switches", expectedPowerShelves: "Power shelves" } },
    observed: { label: "Racks & equipment", resources: { racks: "Racks", trays: "Trays" } },
    operations: { label: "Operations", resources: { tasks: "Tasks", taskRuns: "Firmware runs", taskRules: "Rules" } }
  });
  const rmsDocs = Object.freeze({
    inventory: ["RMS inventory", "https://docs.nvidia.com/rms/documentation/operations/inventory/"],
    power: ["RMS power control", "https://docs.nvidia.com/rms/documentation/operations/power-control/"],
    firmware: ["RMS firmware updates", "https://docs.nvidia.com/rms/documentation/operations/firmware/"],
    setup: ["NICo backend configuration", "https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/component-manager-rms-backends"],
    rollout: ["NICo firmware workflow", "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/firmware-updates/rack-and-tray-firmware-updates"]
  });
  function docsLink(key, context, label = rmsDocs[key][0]) {
    return `<a class="hardware-docs-link" href="${esc(rmsDocs[key][1])}" target="_blank" rel="noopener noreferrer" data-hw-focus="rms-${esc(context)}-${key}" aria-label="${esc(label)} (opens in a new tab)">${esc(label)} <span aria-hidden="true">↗</span></a>`;
  }
  function rmsContext(topic) {
    const topics = {
      inventory: { help: "These are NICo's observed racks and trays. Power and firmware can use Rack Management Service (RMS), depending on the site's backend configuration.", links: ["inventory", "setup"] },
      hardware: { help: "NICo can manage this hardware through Rack Management Service (RMS), depending on the site's backend configuration.", links: ["inventory", "power", "firmware", "setup"] },
      power: { help: "NICo can route this power operation through Rack Management Service (RMS), depending on the site's backend configuration.", links: ["power", "setup"] },
      firmware: { help: "NICo can route firmware updates through Rack Management Service (RMS), depending on the site's backend configuration.", links: ["firmware", "rollout", "setup"] }
    };
    const content = topics[topic];
    if (!content) return "";
    return `<details class="hardware-rms-context" data-hw-rms="${esc(topic)}"><summary data-hw-focus="rms-${esc(topic)}"><span class="hardware-rms-icon" aria-hidden="true">i</span>RMS integration</summary><div class="hardware-rms-help"><p>${esc(content.help)} NICo REST does not report the selected backend.</p><div class="hardware-docs-links" aria-label="RMS documentation">${content.links.map((key) => docsLink(key, topic)).join("")}</div></div></details>`;
  }
  function navigation(resource, { machineHref = "#machines", resourceHref = null } = {}) {
    const selectedGroup = Object.keys(groups).find((key) => resource in groups[key].resources) || "expected";
    const sections = [["observed", groups.observed], ["operations", groups.operations], ["expected", groups.expected]];
    const sectionLinks = sections.map(([key, group]) => resourceHref
      ? `<a href="${esc(resourceHref(Object.keys(group.resources)[0]))}">${esc(group.label)}</a>`
      : `<button type="button" data-hw-group="${key}" aria-pressed="${Boolean(resource && key === selectedGroup)}">${esc(group.label)}</button>`).join("");
    return `<nav class="hardware-navigation" aria-label="Infrastructure workspace"><div class="hardware-groups" aria-label="Infrastructure sections"><a href="${esc(machineHref)}"${resource ? "" : ' aria-current="page"'}>Machines</a>${sectionLinks}</div>${resource ? `<div class="hardware-tabs" role="tablist" aria-label="${esc(groups[selectedGroup].label)}">${Object.entries(groups[selectedGroup].resources).map(([key, label]) => `<button type="button" role="tab" id="hw-tab-${key}" aria-controls="hw-panel" aria-label="${esc(M.labels[key])}" aria-selected="${key === resource}" tabindex="${key === resource ? "0" : "-1"}" data-hw-tab="${key}">${esc(label)}</button>`).join("")}</div>` : ""}</nav>`;
  }
  function status(value) {
    if (!present(value)) return '<span class="hardware-muted">—</span>';
    const tone = /^(Succeeded|Completed|Ready|Registered|On|Healthy|Match)$/i.test(value) ? "success"
      : /^(Failed|Error|Terminated|Unhealthy|Mismatch|Finished with issues)$/i.test(value) ? "danger"
        : /^(Paused|Pending|Queued|CompletedWithFailures|Unexpected|Missing|Unverified)$/i.test(value) ? "warning"
          : /^(Running|InProgress|In progress|Updating|Provisioning)$/i.test(value) ? "info" : "neutral";
    return `<span class="hardware-status hardware-status-${tone}"><span aria-hidden="true"></span>${esc(humanize(value))}</span>`;
  }
  function timestamp(value) {
    if (!present(value)) return "—";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return esc(value);
    return `<time datetime="${esc(date.toISOString())}" title="${esc(date.toISOString())}">${esc(new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" }).format(date))}</time>`;
  }
  function placement(item) {
    const slot = item.slotId ?? item.position?.slotId;
    const tray = item.trayIdx ?? item.position?.trayIdx;
    const host = item.hostId ?? item.position?.hostId;
    return [present(slot) ? `Slot ${slot}` : "", present(tray) ? `Tray ${tray}` : "", present(host) ? `Host ${host}` : ""].filter(Boolean).join(" · ");
  }
  function text(value) { return present(value) ? esc(value) : '<span class="hardware-muted">—</span>'; }
  function primary(item, resource) {
    const serial = item.chassisSerialNumber || item.switchSerialNumber || item.shelfSerialNumber || item.serialNumber;
    const label = item.name || (resource === "expectedRacks" ? item.rackId : "") || serial || item.id;
    if (resource === "trays" && !item.id) return text(label);
    return `<button type="button" class="hardware-record-link" data-hw-action="detail" data-hw-id="${esc(item.id)}">${esc(label)}</button>${item.name || serial || resource === "expectedRacks" ? `<div class="table-secondary mono">${esc(item.id)}</div>` : ""}`;
  }
  const location = (item) => `${text(item.rackId || item.position?.rackId)}${placement(item) ? `<div class="table-secondary">${esc(placement(item))}</div>` : ""}`;
  const serial = (item) => text(item.chassisSerialNumber || item.switchSerialNumber || item.shelfSerialNumber || item.serialNumber);
  const bmc = (item) => `${text(item.bmcMacAddress)}${item.bmcIpAddress ? `<div class="table-secondary mono">${esc(item.bmcIpAddress)}</div>` : ""}`;
  const hardware = (item) => [item.manufacturer, item.model].filter(Boolean).map(esc).join(" ") || '<span class="hardware-muted">—</span>';
  const columns = Object.freeze({
    expectedRacks: [["Rack ID", (item) => text(item.rackId)], ["Rack profile", (item) => text(item.rackProfileId)], ["Description", (item) => text(item.description)]],
    expectedMachines: [["Serial number", serial], ["BMC", bmc], ["Placement", location], ["Hardware", hardware]],
    expectedSwitches: [["Serial number", serial], ["BMC", bmc], ["Placement", location], ["Hardware", hardware]],
    expectedPowerShelves: [["Serial number", serial], ["BMC", bmc], ["Placement", location], ["Hardware", hardware]],
    racks: [["Manufacturer", (item) => text(item.manufacturer)], ["Components", (item) => text(Array.isArray(item.components) ? item.components.length : undefined)], ["Power", (item) => status(item.powerState)], ["Status", (item) => status(item.operationStatus || item.status)]],
    trays: [["Type / serial number", (item) => `${text(item.type)}${item.serialNumber ? `<div class="table-secondary mono">${esc(item.serialNumber)}</div>` : ""}`], ["Placement", location], ["Firmware", (item) => text(item.firmwareVersion)], ["Power", (item) => status(item.powerState)], ["Status", (item) => status(item.id ? item.operationStatus || item.status : "Awaiting discovery")]],
    tasks: [["Operation", (item) => text(item.operationType || item.operationCode || item.type)], ["Status", (item) => status(item.status)], ["Details", (item) => text(item.message)], ["Updated", (item) => timestamp(item.updated || item.updatedAt || item.created || item.createdAt)]],
    taskRuns: [["Status", (item) => status(item.status)], ["Phase", (item) => present(item.currentPhaseIndex) ? `${Number(item.currentPhaseIndex) + 1}${item.totalPhases ? ` of ${esc(item.totalPhases)}` : ""}` : text(item.totalPhases ? `${item.totalPhases} phases` : undefined)], ["Reason", (item) => text(item.statusReason && item.statusReason !== "None" ? humanize(item.statusReason) : undefined)], ["Created", (item) => timestamp(item.created || item.createdAt)]],
    taskRules: [["Operation type", (item) => text(item.operationType ? humanize(item.operationType) : undefined)], ["Operation code", (item) => text(item.operationCode)], ["Description", (item) => text(item.description)]]
  });
  function inventory(resource, records, { canWrite = false, canSelect = false, selected = new Set(), loading = false, complete = false } = {}) {
    const fields = [...(columns[resource] || [])];
    if (["racks", "trays", "expectedRacks", "expectedMachines"].includes(resource)) fields.push(["Summary", (item) => !item.id ? "—" : `<button type="button" class="button resource-summary-button" data-hw-action="summary" data-hw-focus="resource-summary" data-hw-id="${esc(item.id)}" aria-label="View summary for ${esc(item.name || item.id)}">View summary <span aria-hidden="true">→</span></button>`]);
    const editable = canWrite && Boolean(M.schemas[resource]);
    const headers = [...(canSelect ? ['<th class="hardware-select-column" scope="col"><span class="hardware-sr-only">Select</span></th>'] : []), '<th scope="col">Name</th>', ...fields.map(([label]) => `<th scope="col">${esc(label)}</th>`), ...(editable ? ['<th class="hardware-row-actions" scope="col"><span class="hardware-sr-only">Actions</span></th>'] : [])];
    const rows = records.map((item) => `<tr ${resource === "trays" && !item.id ? 'data-hw-pending-discovery="true"' : `data-hw-record="${esc(item.id)}"`}${item.id && selected.has(item.id) ? ' class="hardware-row-selected"' : ""}>${canSelect ? `<td>${item.id ? `<input type="checkbox" data-hw-select="${esc(item.id)}" aria-label="Select ${esc(item.id)}" ${selected.has(item.id) ? "checked" : ""}/>` : ""}</td>` : ""}<td>${primary(item, resource)}</td>${fields.map(([, render]) => `<td>${render(item)}</td>`).join("")}${editable ? `<td class="hardware-row-actions"><button type="button" class="hardware-row-action" data-hw-action="edit" data-hw-id="${esc(item.id)}" aria-label="Edit ${esc(item.name || item.id)}">Edit</button><button type="button" class="hardware-row-action hardware-row-action-danger" data-hw-action="delete" data-hw-id="${esc(item.id)}" aria-label="Delete ${esc(item.name || item.id)}">Delete</button></td>` : ""}</tr>`).join("");
    const pending = resource === "trays" ? records.filter((item) => !item.id).length : 0;
    const discovery = resource === "trays" && records.length ? ` · ${records.length - pending} discovered · ${pending} awaiting discovery` : "";
    const count = loading ? "Loading…" : complete ? `${records.length} ${records.length === 1 ? "record" : "records"}${discovery}` : records.length ? `${records.length}+ records · partial${discovery}` : "Inventory unavailable";
    const empty = loading ? "Loading inventory…" : complete ? `No ${M.labels[resource].toLowerCase()} in this site` : "Inventory could not be loaded";
    const hint = !loading && complete ? editable ? `Use the create action above to register ${resource === "taskRules" ? "a rule" : "equipment"} for this site.` : "Refresh to check for new records." : "";
    return `<section class="panel hardware-inventory" aria-busy="${loading}"><div class="panel-head"><div class="hardware-inventory-title"><h2>${esc(resource === "taskRuns" ? "Firmware runs" : M.labels[resource])}</h2><span class="hardware-record-count">${count}</span></div>${["racks", "trays"].includes(resource) ? rmsContext("inventory") : ""}</div><div class="table-wrap"><table aria-label="${esc(M.labels[resource])}"><thead><tr>${headers.join("")}</tr></thead><tbody>${rows || `<tr><td colspan="${headers.length}"><div class="hardware-empty"${loading ? ' role="status"' : ""}><strong>${esc(empty)}</strong>${hint ? `<p>${esc(hint)}</p>` : ""}</div></td></tr>`}</tbody></table></div></section>`;
  }
  function control(field, values, update) {
    const value = field.secret ? "" : values[field.name];
    const display = field.secret || value == null || value === "[redacted]" ? "" : ["object", "strings"].includes(field.type) ? JSON.stringify(value, null, 2) : String(value);
    const required = !update && field.required;
    const wide = ["object", "strings"].includes(field.type) || field.name === "description";
    const id = `hw-field-${field.name}`;
    const hint = field.secret ? update ? "Leave blank to keep the saved credential. It is never shown here." : "Optional. Credentials are never prefilled or included in response previews." : field.hint;
    const attributes = `id="${esc(id)}" name="${esc(field.name)}"${required ? " required" : ""}${hint ? ` aria-describedby="${esc(id)}-hint"` : ""}`;
    let input;
    if (["object", "strings"].includes(field.type)) input = `<textarea class="form-textarea mono" ${attributes} rows="5" spellcheck="false">${esc(display)}</textarea>`;
    else if (["select", "boolean"].includes(field.type)) input = `<select class="form-select" ${attributes}><option value="">${update ? "Preserve current value" : required ? "Select an option" : "Use default"}</option>${(field.choices || ["true", "false"]).map((choice) => `<option value="${esc(choice)}" ${String(choice) === display ? "selected" : ""}>${esc(field.type === "boolean" ? choice === "true" ? "Enabled" : "Disabled" : humanize(choice))}</option>`).join("")}</select>`;
    else input = `<input class="form-input" ${attributes} value="${esc(display)}" type="${field.type === "integer" ? "number" : field.type === "password" ? "password" : "text"}"${field.type === "integer" ? ` min="${field.min ?? 0}" max="${field.maxValue ?? field.max ?? 2147483647}" step="1"` : field.max ? ` maxlength="${field.max}"` : ""}${field.secret ? ' autocomplete="new-password"' : ""} />`;
    if (field.name === "rackProfileId") return `<div class="hardware-field"><label for="${esc(id)}">${esc(field.label)}${required ? '<span class="hardware-required" aria-hidden="true"> *</span>' : ""}</label>${input}<small id="${esc(id)}-hint">${esc(hint)} For RMS-backed operations, this profile supplies the hardware family and vendor. ${docsLink("setup", "profile", "RMS setup")}</small></div>`;
    return `<label class="hardware-field${wide ? " hardware-field-wide" : ""}" for="${esc(id)}"><span>${esc(field.label)}${required ? '<span class="hardware-required" aria-hidden="true"> *</span>' : ""}</span>${input}${hint ? `<small id="${esc(id)}-hint">${esc(hint)}</small>` : ""}</label>`;
  }
  function fields(schemaFields, values = {}, update = false, { grouped = false } = {}) {
    const visible = schemaFields.filter((field) => !(update && field.immutable));
    if (!grouped) return visible.map((field) => control(field, values, update)).join("");
    const category = (field) => {
      if (field.secret) return "Credentials";
      if (["rackId", "slotId", "trayIdx", "hostId"].includes(field.name) && !field.immutable) return "Placement";
      if (["labels", "fallbackDPUSerialNumbers", "skuId", "isDpfEnabled", "hostLifecycleProfile", "nvosMacAddresses"].includes(field.name)) return "Advanced";
      return "Identity";
    };
    return ["Identity", "Placement", "Credentials", "Advanced"].map((group) => {
      const items = visible.filter((field) => category(field) === group);
      if (!items.length) return "";
      const body = `<div class="hardware-fields">${items.map((field) => control(field, values, update)).join("")}</div>`;
      if (["Credentials", "Advanced"].includes(group)) return `<details class="hardware-field-group hardware-field-disclosure"><summary>${group}<span>${group === "Credentials" ? "Optional access credentials" : "Labels and additional settings"}</span></summary>${body}</details>`;
      return `<fieldset class="hardware-field-group"><legend>${group}</legend>${body}</fieldset>`;
    }).join("");
  }
  const summaryLabels = Object.freeze({
    id: "Record ID", rackId: "Rack ID", rackProfileId: "Rack profile", siteId: "Site ID", name: "Name", description: "Description", chassisSerialNumber: "Chassis serial number", switchSerialNumber: "Switch serial number", shelfSerialNumber: "Shelf serial number", serialNumber: "Serial number", bmcMacAddress: "BMC MAC address", bmcIpAddress: "BMC IP address", manufacturer: "Manufacturer", model: "Model", type: "Type", firmwareVersion: "Firmware version", powerState: "Power", operationStatus: "Hardware status", status: "Status", statusReason: "Status reason", operationType: "Operation type", operationCode: "Operation code", message: "Message", currentPhaseIndex: "Current phase", totalPhases: "Total phases", nvLinkDomainId: "NVLink domain", nvLinkDomainIds: "NVLink domains", skuId: "SKU ID", isDpfEnabled: "DPF enabled", created: "Created", createdAt: "Created", updated: "Updated", updatedAt: "Updated", startedAt: "Started", completedAt: "Completed"
  });
  function summary(item, resource) {
    const order = ["status", "operationStatus", "powerState", "statusReason", "id", "name", "description", "rackId", "rackProfileId", "type", "chassisSerialNumber", "switchSerialNumber", "shelfSerialNumber", "serialNumber", "bmcMacAddress", "bmcIpAddress", "manufacturer", "model", "firmwareVersion", "operationType", "operationCode", "message", "currentPhaseIndex", "totalPhases", "nvLinkDomainId", "nvLinkDomainIds", "skuId", "isDpfEnabled", "created", "createdAt", "updated", "updatedAt", "startedAt", "completedAt"];
    const pairs = order.filter((key) => present(item[key]) && !(Array.isArray(item[key]) && !item[key].length) && !(key === "statusReason" && item[key] === "None")).map((key) => {
      const value = item[key];
      const rendered = ["status", "powerState", "operationStatus"].includes(key) ? status(value) : /^(created|updated|started|completed)(At)?$/.test(key) ? timestamp(value) : key === "currentPhaseIndex" ? text(Number(value) + 1) : Array.isArray(value) ? value.map(esc).join(", ") : typeof value === "boolean" ? value ? "Yes" : "No" : esc(["statusReason", "operationType"].includes(key) ? humanize(value) : value);
      return `<dt>${esc(summaryLabels[key])}</dt><dd${["id", "rackId", "bmcMacAddress", "bmcIpAddress"].includes(key) ? ' class="mono"' : ""}>${rendered}${key === "rackProfileId" ? ` <span class="hardware-profile-docs">${docsLink("setup", "profile-detail", "RMS setup")}</span>` : ""}</dd>`;
    });
    if (placement(item)) pairs.push(`<dt>Placement</dt><dd>${esc(placement(item))}</dd>`);
    if (item.labels && Object.keys(item.labels).length) pairs.push(`<dt>Labels</dt><dd class="hardware-labels">${Object.entries(item.labels).map(([key, value]) => `<span>${esc(key)}: ${esc(value)}</span>`).join("")}</dd>`);
    return `<dl class="hardware-properties" aria-label="${esc(M.labels[resource] || "Hardware")} properties">${pairs.join("")}</dl>`;
  }
  // Definition lists keep nested response data readable without another table.
  function summaryValue(value) {
    if (!present(value) || value === "—") return '<span class="hardware-muted">Not reported</span>';
    if (Array.isArray(value)) return value.length ? `<ul class="resource-summary-values">${value.map((entry) => `<li>${summaryValue(entry)}</li>`).join("")}</ul>` : '<span class="hardware-muted">None returned</span>';
    if (typeof value === "object") return `<dl class="resource-summary-nested">${Object.entries(value).map(([key, entry]) => `<div><dt>${esc(humanize(key))}</dt><dd>${summaryValue(entry)}</dd></div>`).join("")}</dl>`;
    return esc(typeof value === "boolean" ? value ? "Yes" : "No" : value);
  }
  function summarySection(label, pairs, className = "") {
    return `<section class="resource-summary-section ${className}" aria-label="${esc(label)}"><h3>${esc(label)}</h3><dl class="resource-summary-fields">${pairs.map(([key, value]) => `<div${/firmware/i.test(key) ? ' class="resource-summary-firmware"' : ""}><dt>${esc(key)}</dt><dd>${summaryValue(value)}</dd></div>`).join("")}</dl></section>`;
  }
  function resourceSummary(record, resource, context = {}) {
    const item = M.scrub(record);
    const machine = resource === "machines";
    const expected = resource.startsWith("expected");
    const firmware = machine ? item.metadata?.firmwareVersion : item.firmwareVersion;
    const power = machine ? item.metadata?.powerState : item.powerState;
    const components = Array.isArray(item.components) ? item.components : [];
    const telemetry = expected ? [["Inventory", "Expected hardware"], ["Firmware version", "Not reported in registration"], ...(resource === "expectedMachines" ? [["Linked machine", item.machineId || "Not reported in registration"]] : [])] : [
      ["Firmware version", firmware], ["Power", power],
      ["Status", item.operationStatus || item.status], ...(resource === "racks" && components.some((component) => present(component.firmwareVersion)) ? [["Component firmware versions", [...new Set(components.map((component) => component.firmwareVersion).filter(present))]]] : []), ...(machine ? [["Health", item.health?.status]] : [])
    ];
    const identity = [["Name", item.displayName || item.name || item.hostname], [machine ? "Machine ID" : "Record ID", item.id],
      ["Site", context.siteName || item.siteId], ["Serial number", machine ? item.metadata?.serialNumber : item.chassisSerialNumber || item.serialNumber],
      ["Manufacturer", item.manufacturer], ["Model", item.model], ["Type", item.type || item.controllerMachineType],
      ["Hardware SKU", item.hwSkuDeviceType || item.skuId], ["Description", item.description]];
    const location = machine ? [["Rack", item.placementInRack?.rackName], ["Position", item.placementInRack?.rackUnit], ["BMC IP", item.metadata?.bmcIp]]
      : [["Rack ID", item.rackId || item.position?.rackId], ["Rack profile", item.rackProfileId], ["Position", placement(item)],
        ["Location", item.location], ["BMC IP", item.bmcIpAddress], ["BMC MAC", item.bmcMacAddress],
        ["NVLink domains", item.nvLinkDomainIds || item.nvLinkDomainId], ["Labels", item.labels]];
    const reported = (pairs) => pairs.filter(([, value]) => present(value));
    const section = (label, pairs) => pairs.length ? summarySection(label, pairs) : "";
    const inventory = components.length ? `<section class="resource-summary-components" aria-label="Component firmware"><h3>Component firmware <span>${components.length} components</span></h3>${components.map((component) => `<article class="resource-summary-component"><header><strong>${esc(component.name || component.id || "Component")}</strong>${status(component.operationStatus || component.status)}</header>${summarySection(component.type || "Component", [
      ["Firmware version", component.firmwareVersion], ["Serial number", component.serialNumber], ["Power", component.powerState],
      ...reported([["Model", component.model], ["Position", placement(component)]])
    ])}${component.id ? `<button type="button" class="text-link" data-hw-action="tray-link" data-hw-id="${esc(component.id)}">View tray summary →</button>` : ""}</article>`).join("")}</section>` : "";
    const capabilities = machine && item.machineCapabilities?.length ? section("Hardware capabilities", item.machineCapabilities.map((capability) => [capability.type || "Device", Object.fromEntries(reported([
      ["name", capability.name], ["count", capability.count], ["capacity", capability.capacity], ["frequency", capability.frequency], ["vendor", capability.vendor], ["deviceType", capability.deviceType]
    ]))])) : "";
    const observations = reported([["Created", item.created || item.createdAt], ["Updated", item.updated || item.updatedAt], ["Health observed", item.lastSeenAt]]);
    return `<div class="resource-summary" aria-label="Resource summary"><p class="resource-summary-caption">${esc(context.sourceLabel || "Reported by NICo")}${context.siteName ? ` · ${esc(context.siteName)}` : ""}</p>${summarySection(expected ? "Registration" : "Firmware & state", telemetry, "resource-summary-highlight")}${machine && item.hardwareRecord ? '<p class="resource-summary-caption">Missing machine power and firmware are supplemented by the uniquely matched tray at this site.</p>' : ""}${section("Identity", reported(identity))}${section("Placement & connectivity", reported(location))}${item.rackProfileId ? `<p class="resource-summary-caption">${docsLink("setup", "profile-detail", "RMS setup")}</p>` : ""}${capabilities}${inventory}${section("Observation", observations)}</div>`;
  }
  return Object.freeze({ navigation, inventory, fields, summary, resourceSummary, status, rmsContext });
});
