// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function expose(root) {
  "use strict";
  const M = root.NICO_HARDWARE_MODELS;
  const V = root.NICO_HARDWARE_VIEW;
  const esc = (v) => String(v ?? "").replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;").replaceAll("'", "&#039;");
  const json = (v) => esc(JSON.stringify(M.scrub(v), null, 2));
  const title = (s) => s.charAt(0).toUpperCase() + s.slice(1);
  const errorText = (e) => `${e.status ? `HTTP ${e.status}: ` : ""}${e.body?.message || e.message || "Request failed"}${e.body?.data ? ` · ${JSON.stringify(M.scrub(e.body.data))}` : ""}`;
  const button = (action, label, attrs = "", disabled = false) => `<button type="button" class="button button-secondary" data-hw-action="${action}" ${attrs} ${disabled ? "disabled" : ""}>${esc(label)}</button>`;
  const table = (headers, rows, label) => `<div class="table-wrap"><table aria-label="${esc(label)}"><thead><tr>${headers.map((h) => `<th>${esc(h)}</th>`).join("")}</tr></thead><tbody>${rows.join("") || `<tr><td colspan="${headers.length}">No records returned.</td></tr>`}</tbody></table></div>`;
  const raw = (v, label = "Response fields") => `<details><summary data-hw-focus="${esc(label)}">${esc(label)}</summary><pre class="hardware-json">${json(v)}</pre></details>`;

  function createController({ client, getContext, setBusy = () => {}, onRouteChange = () => {}, pollInterval = 3000, maxPolls = 60 }) {
    let host = null;
    let generation = 0;
    let scope = "";
    let resource = "expectedRacks";
    let records = [];
    let complete = false;
    let loading = false;
    let error = "";
    let message = "";
    let selected = new Set();
    let detail = null;
    let busy = false;
    let form = null;
    let receiptTimer = null;
    let detailTimer = null;
    let messageWarning = false;
    let returnFocus = null;
    let formReturnFocus = null;
    let inertElements = [];
    let receipt = null;
    let detailSequence = 0;
    let detailEpoch = 0;
    let backgroundRefresh = null;
    let inventoryLoad = null;
    let receiptRequest = null;
    let routeSequence = 0;
    const forbidden = new Set();
    const ctx = () => {
      const c = getContext();
      return { ...c, permissions: M.permissions(c.operator, c.site, c.targeted) };
    };
    const key = () => { const c = ctx(); return JSON.stringify([c.site?.id, c.operator, c.permissions]); };
    const active = (g) => host?.isConnected && generation === g && scope === key();
    const isExpected = () => M.expected.includes(resource);
    const canRead = () => client && (isExpected() ? ctx().permissions.readExpected : ctx().permissions.flow);
    const canWrite = (create = false) => Boolean(client && !forbidden.has(resource) && (isExpected() ? ctx().permissions[create ? "createExpected" : "writeExpected"] : ctx().permissions.flow));
    const itemId = (item) => String(item.id || "");
    const getRoute = () => ({ resource, id: detail?.resultsOnly ? "" : detail?.id || detail?.item?.id || "" });
    const notifyRoute = () => onRouteChange(getRoute());
    function unmount() {
      generation += 1;
      backgroundRefresh = null;
      inventoryLoad = null;
      receiptRequest = null;
      routeSequence += 1;
      clearTimeout(receiptTimer);
      clearTimeout(detailTimer);
      restoreBackground();
      host = null;
      form = null;
      detail = null;
      detailSequence += 1;
      detailEpoch += 1;
    }
    function mount(element) {
      if (host === element && host?.isConnected && scope === key()) return inventoryLoad;
      unmount();
      host = element;
      if (scope !== key()) {
        scope = key();
        receipt = null;
        forbidden.clear();
        message = "";
        selected.clear();
      }
      return load();
    }
    const inventoryQuery = () => ({ siteId: ctx().site.id, ...(resource === "racks" ? { includeComponents: true } : {}), ...(resource === "tasks" ? { includeReport: true } : {}) });
    function validateInventory(result, siteId) {
      if (result.some((r) => !M.object(r) || typeof r.id !== "string" || !r.id || (isExpected() ? r.siteId !== siteId : r.siteId && r.siteId !== siteId))) throw new Error("Inventory contains an invalid identity or a record outside the requested site");
      return result.map(M.scrub);
    }
    function load() {
      const pending = loadInventory();
      inventoryLoad = pending;
      return pending.finally(() => { if (inventoryLoad === pending) inventoryLoad = null; });
    }
    async function loadInventory() {
      const g = ++generation;
      backgroundRefresh = null;
      detailEpoch += 1;
      clearTimeout(receiptTimer);
      clearTimeout(detailTimer);
      records = [];
      complete = false;
      loading = Boolean(canRead());
      error = "";
      selected.clear();
      detail = null;
      form = null;
      paint();
      if (!canRead()) return;
      const query = inventoryQuery();
      try {
        const result = await client.listAll(resource, query);
        if (!active(g)) return;
        records = validateInventory(result, query.siteId);
        complete = true;
      } catch (e) {
        if (!active(g)) return;
        records = (e.partialItems || []).filter((r) => r?.id && (isExpected() ? r.siteId === query.siteId : !r.siteId || r.siteId === query.siteId)).map(M.scrub);
        error = `${errorText(e)}${e.pageNumber ? ` · Page ${e.pageNumber} unavailable; ${records.length} records retained.` : ""}`;
        if (e.status === 403) forbidden.add(resource);
      }
      if (active(g)) { loading = false; paint(); if (!busy && receipt?.ids.length) pollReceipt(); }
    }
    function refresh({ background = false } = {}) {
      if (!background) return load();
      if (backgroundRefresh) return backgroundRefresh;
      if (!host?.isConnected || scope !== key() || !canRead() || loading || busy) return Promise.resolve();
      const g = generation;
      const expectedResource = resource;
      const query = inventoryQuery();
      const current = () => active(g) && resource === expectedResource && !busy;
      const pending = (async () => {
        await Promise.all([
          (async () => {
            try {
              const result = await client.listAll(expectedResource, query);
              if (!current()) return;
              records = validateInventory(result, query.siteId);
              complete = true;
              error = "";
              selected = new Set([...selected].filter((id) => records.some((item) => item.id === id)));
            } catch (e) {
              if (!current()) return;
              // Keep the last observed rows visible when the next observation fails.
              complete = false;
              error = `Background refresh failed: ${errorText(e)}. Displaying the last observed inventory.`;
              if (e.status === 403) forbidden.add(expectedResource);
            }
          })(),
          refreshDetail(g, expectedResource),
          receipt && [receipt.resource, "tasks"].includes(resource) ? pollReceipt(0, true) : Promise.resolve()
        ]);
        if (current()) paint();
      })();
      backgroundRefresh = pending;
      return pending.finally(() => { if (backgroundRefresh === pending) backgroundRefresh = null; });
    }
    async function refreshDetail(g, expectedResource) {
      if (!detail || detail.loading) return;
      const currentDetail = detail;
      const epoch = detailEpoch;
      const id = detail.id || detail.item?.id;
      const current = () => active(g) && resource === expectedResource && epoch === detailEpoch && detail === currentDetail && !busy;
      if (id && !detail.resultsOnly) {
        try {
          const item = await fetchDetail(id);
          if (!current() || !item) return;
          detail.item = item;
          detail.error = "";
          detail.refreshError = "";
          syncReceipt(item);
        } catch (e) {
          if (!current()) return;
          if (e.status === 403 || e.status === 404) {
            detail.item = null;
            detail.error = e.status === 404 ? "This resource is no longer available." : errorText(e);
            if (e.status === 403) forbidden.add(expectedResource);
          } else detail.refreshError = `Detail refresh failed: ${errorText(e)}`;
          return;
        }
      }
      if (current() && detail.relatedRequest && !detail.relatedLoading) {
        try {
          const related = await fetchRelated(detail.relatedRequest);
          if (current()) Object.assign(detail, related);
        } catch (e) { if (current()) detail.relatedError = `Related resource refresh failed: ${errorText(e)}`; }
      }
    }
    function readFields(element, fields, original = {}, update = false) {
      const input = {};
      for (const f of fields) {
        if (update && f.immutable) continue;
        const control = element.elements.namedItem(f.name);
        if (!control) continue;
        const value = control.value;
        const previous = f.secret || original[f.name] == null ? "" : ["object", "strings"].includes(f.type) ? JSON.stringify(original[f.name], null, 2) : String(original[f.name]);
        if (update && value === previous) continue;
        if (value === "") {
          if (update && previous && !f.secret) throw new Error(`${f.label}: an empty field cannot clear this value. Use an explicit empty JSON object or array where supported.`);
          continue;
        }
        try {
          input[f.name] = ["object", "strings"].includes(f.type) ? JSON.parse(value) : f.type === "integer" ? Number(value) : f.type === "boolean" ? value === "true" : f.secret ? value : value.trim();
        } catch { throw new Error(`${f.label} must contain valid JSON`); }
      }
      return input;
    }
    function formMarkup() {
      if (!form) return "";
      return `<div class="hardware-layer hardware-form-layer"><section class="hardware-editor modal-card" role="dialog" aria-modal="true" aria-label="${esc(form.title)}" tabindex="-1"><header class="hardware-overlay-head"><div><p class="drawer-eyebrow">${esc(ctx().site.name)}</p><h2>${esc(form.title)}</h2></div>${button("close-form", "Close", 'aria-label="Close editor"', busy)}</header><form data-hw-form autocomplete="off"><div class="hardware-overlay-body">${V.rmsContext(form.rmsTopic)}<p class="hardware-help">${esc(form.help || "")}</p><div class="hardware-fields">${V.fields(form.fields, form.values, form.update, { grouped: form.grouped })}</div>${form.run ? `<details class="hardware-advanced"><summary>Advanced JSON settings</summary><p>Use these only to supply policies beyond the controls above. A JSON override replaces the corresponding controls.</p><div class="hardware-fields">${V.fields(form.advancedFields, {}, false)}</div></details>` : ""}${form.confirm ? `<label class="hardware-confirm"><input type="checkbox" name="confirm" required /> ${esc(form.confirm)}</label>` : ""}<div role="alert" data-hw-form-error tabindex="-1"></div></div><footer class="hardware-overlay-footer">${button("close-form", "Cancel", "", busy)}<button class="button ${form.danger ? "button-danger" : "button-primary"}" type="submit" ${busy ? "disabled" : ""}>${busy ? "Submitting…" : esc(form.submitLabel || "Save")}</button></footer></form></section></div>`;
    }
    function toolbar() {
      let primary = "";
      let more = "";
      if (M.schemas[resource] && canWrite(true) && complete) primary = button("create", `Create ${M.schemas[resource].singular}`).replace("button-secondary", "button-primary");
      if (resource === "expectedMachines" && complete && canWrite()) more += `${canWrite(true) ? button("batch-create", "Batch create") : ""}${button("batch-update", "Batch update")}`;
      if (resource === "expectedRacks" && complete && canWrite()) more += `${canWrite(true) ? button("replace-all", "Replace all racks") : ""}${button("delete-all", "Delete all racks")}`;
      let selection = "";
      if (["racks", "trays"].includes(resource) && canWrite()) {
        primary = button("validation-all", "Validate inventory", "", !complete);
        more += button("domain-power", "Domain power") + button("domain-firmware", "Domain firmware");
        if (selected.size) selection = `<div class="hardware-selection"><strong>${selected.size} selected</strong>${button("power-selected", "Power selected", "", !complete)}${button("firmware-selected", "Update selected firmware", "", !complete)}${resource === "racks" ? button("bringup-selected", "Bring up selected", "", !complete) : ""}${button("clear-selection", "Clear selection")}</div>`;
      }
      if (resource === "taskRuns" && canWrite() && complete) primary = button("run-create", "Create firmware run").replace("button-secondary", "button-primary");
      return `<div class="hardware-toolbar"><div class="hardware-actions">${primary}${button("refresh", "Refresh", "", busy || loading)}</div>${more ? `<details class="hardware-overflow"><summary data-hw-focus="more-actions">More actions</summary><div>${more}</div></details>` : ""}</div>${selection}`;
    }
    function detailMarkup() {
      if (!detail) return "";
      const item = detail.item || {};
      const attrs = `data-hw-id="${esc(itemId(item))}"`;
      let actions = M.schemas[resource] && canWrite() && item.id ? button("edit", "Edit", attrs) + button("delete", "Delete", attrs) : "";
      if (!detail.resultsOnly && ["racks", "trays"].includes(resource) && canWrite()) {
        actions = ["validation", "power", "firmware", ...(resource === "racks" ? ["bringup"] : []), "tasks"].map((a) => button(a, title(a), attrs)).join("");
      }
      if (["tasks", "taskRuns"].includes(resource) && canWrite()) actions = M.taskActions(resource, item).map((a) => button(`task-${a}`, title(a), attrs)).join("");
      if (resource === "taskRuns") actions += button("targets", "Inspect run targets", attrs);
      if (resource === "expectedRacks") actions += button("expected-children", "Equipment in this rack", attrs) + (ctx().permissions.flow ? button("observed-link", "Observed rack", `data-hw-id="${esc(item.rackId)}"`) : "");
      const expectedLink = resource === "racks" && !detail.resultsOnly ? `<p>Compare this rack with <button class="text-link" data-hw-action="expected-link" data-hw-id="${esc(itemId(item))}">expected inventory for ${esc(itemId(item))}</button>, then use Validation for Nico's expected-versus-observed findings.</p>` : "";
      const rms = !detail.resultsOnly && ["racks", "trays"].includes(resource) ? V.rmsContext("hardware") : "";
      const summary = detail.resultsOnly ? "" : V.summary(item, resource);
      const counts = item.stats?.cumulativePhase;
      const progress = counts ? `<p aria-label="Run progress">${esc(counts.selectedTargets ?? "—")} selected targets · ${["completed", "failed", "terminated", "skipped"].map((k) => `${esc(counts.outcomeCounts?.[k] ?? "—")} ${k}`).join(" · ")}</p>` : "";
      const components = item.components || [];
      const componentRows = components.map((v) => `<tr><td>${button("tray-link", v.id, `data-hw-id="${esc(v.id)}"`)}</td><td>${esc(v.type)}</td><td>${esc(v.serialNumber || "—")}</td><td>${esc(v.powerState || "—")}</td><td>${esc(v.operationStatus || "—")}</td></tr>`);
      return `<div class="hardware-layer"><section class="hardware-detail" role="dialog" aria-modal="true" aria-label="Hardware detail" tabindex="-1"><header class="hardware-overlay-head"><div><p class="drawer-eyebrow">${esc(M.labels[resource])}</p><h2>${esc(item.name || itemId(item) || detail.id || "Hardware detail")}</h2></div>${button("close-detail", "Close detail")}</header><div class="hardware-overlay-body">${detail.loading ? '<p role="status">Loading detail…</p>' : detail.error ? `<p class="notice notice-warning" role="alert">${esc(detail.error)}</p>` : `${detail.refreshError ? `<p class="notice notice-warning" role="alert">${esc(detail.refreshError)}</p>` : ""}${rms}<div class="hardware-actions">${actions}</div>${expectedLink}${summary}${progress}${components.length ? table(["Tray", "Type", "Serial", "Power", "Operation"], componentRows, "Rack components") : ""}${relatedMarkup(item.report, "Execution report")}${detail.related ? relatedMarkup(detail.related, detail.relatedLabel) : ""}${detail.relatedError ? `<p role="alert">${esc(detail.relatedError)}</p>` : ""}${raw(item)}${detail.related ? raw(detail.related, detail.relatedLabel || "Related results") : ""}`}</div></section></div>`;
    }

    function relatedMarkup(result, label) {
      if (!result) return "";
      if (Array.isArray(result.diffs)) return `<h3>Validation</h3><p>${["matchCount", "missingCount", "unexpectedCount", "mismatchCount"].map((k) => `${esc({matchCount:"Matched",missingCount:"Missing",unexpectedCount:"Unexpected",mismatchCount:"Mismatched"}[k])}: ${esc(result[k] ?? "Not returned")}`).join(" · ")}</p>${table(["Difference", "Component", "Field", "Expected", "Observed"], result.diffs.flatMap((diff) => (diff.fieldDiffs?.length ? diff.fieldDiffs : [{}]).map((f) => `<tr><td>${esc(diff.type)}</td><td>${esc(diff.id || diff.macAddress || "—")}</td><td>${esc(f.fieldName === "serialNumber" ? "Serial number" : f.fieldName || "—")}</td><td>${esc(f.expectedValue ?? diff.expected?.serialNumber ?? "—")}</td><td>${esc(f.actualValue ?? diff.actual?.serialNumber ?? "—")}</td></tr>`)), "Inventory differences")}`;
      if (Array.isArray(result.stages)) return table(["Stage", "State", "Component", "Step state", "Error"], result.stages.flatMap((stage) => (stage.steps?.length ? stage.steps : [{}]).map((step) => `<tr><td>${esc(stage.number)}</td><td>${esc(stage.status)}</td><td>${esc(step.componentType || "—")}</td><td>${esc(step.status || "—")}</td><td>${esc(step.error || stage.error || result.error || "")}</td></tr>`)), "Execution report");
      if (Array.isArray(result)) return table(["ID", "Type / state", "Task / rack", "Slot / phase", "Details"], result.map((r) => `<tr><td>${esc(r.id)}</td><td>${esc(r.status || r.kind || r.type || "—")}</td><td>${esc(r.taskId || r.rackId || "—")}</td><td>${esc(r.slotId ?? r.phaseIndex ?? "—")}</td><td>${esc(r.message || r.chassisSerialNumber || r.switchSerialNumber || r.shelfSerialNumber || "")}</td></tr>`), label || "Related results");
      return "";
    }
    function receiptMarkup() {
      if (!receipt || ![receipt.resource, "tasks"].includes(resource)) return "";
      const done = receipt.ids.length && receipt.ids.every((id) => M.terminal("tasks", receipt.items[id]?.status));
      const failed = receipt.ids.some((id) => ["Failed", "Terminated"].includes(receipt.items[id]?.status));
      const state = !receipt.ids.length ? "Unverified" : done ? failed ? "Finished with issues" : "Completed" : "In progress";
      return `<section class="panel hardware-receipt ${failed || !receipt.ids.length || Object.keys(receipt.errors).length ? "hardware-receipt-warning" : !done ? "hardware-receipt-info" : ""}" aria-label="Operation progress"><div class="panel-head"><div><h2>${esc(receipt.title || "Operation progress")}</h2><p>${esc(receipt.targets || "")} · ${V.status(state)}</p></div>${button("poll", "Refresh progress", "", busy)}</div><div class="panel-body"><p>${esc(done ? "All returned tasks have reached a terminal state." : receipt.note || "Tracking the returned tasks.")}</p>${receipt.checkedAt ? `<p class="hardware-updated">Last checked ${esc(new Date(receipt.checkedAt).toLocaleTimeString())}</p>` : ""}${table(["Task", "State", "Details"], receipt.ids.map((id) => {
        const item = receipt.items[id];
        return `<tr><td>${button("receipt-task", id, `data-hw-id="${esc(id)}"`)}</td><td>${V.status(item?.status || "Awaiting observation")}</td><td>${esc(receipt.errors[id] || item?.message || "")}</td></tr>`;
      }), "Submitted tasks")}${receipt.response ? raw(receipt.response, "Submission response") : ""}</div></section>`;
    }
    function focusKey(element) {
      if (!element || !host?.contains(element)) return null;
      const context = element.closest(".hardware-detail") ? ".hardware-detail " : element.closest(".hardware-editor") ? ".hardware-editor " : "";
      for (const attr of ["data-hw-focus", "data-hw-tab", "data-hw-group", "data-hw-select", "name", "data-hw-action"]) {
        if (element.hasAttribute(attr)) return `${context}[${attr}="${CSS.escape(element.getAttribute(attr))}"]${element.hasAttribute("data-hw-id") ? `[data-hw-id="${CSS.escape(element.getAttribute("data-hw-id"))}"]` : ""}`;
      }
      return null;
    }
    function restoreBackground() {
      inertElements.forEach(([element, value]) => { element.inert = value; });
      inertElements = [];
    }
    function manageOverlay() {
      restoreBackground();
      const overlay = host?.querySelector(form ? ".hardware-editor" : ".hardware-detail");
      if (!overlay) return;
      let child = overlay.closest(".hardware-layer");
      while (child?.parentElement) {
        for (const sibling of child.parentElement.children) if (sibling !== child && !["SCRIPT", "STYLE"].includes(sibling.tagName)) {
          inertElements.push([sibling, sibling.inert]); sibling.inert = true;
        }
        child = child.parentElement;
        if (child === document.body) break;
      }
      overlay.addEventListener("keydown", (event) => {
        if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); if (!busy) act(form ? "close-form" : "close-detail"); }
        if (event.key !== "Tab") return;
        const controls = [...overlay.querySelectorAll('button, input, select, textarea, summary, a[href], [tabindex="0"]')].filter((e) => !e.disabled && e.getClientRects().length);
        if (!controls.length) { event.preventDefault(); overlay.focus(); return; }
        const first = controls[0], last = controls.at(-1);
        if (event.shiftKey && (document.activeElement === first || document.activeElement === overlay)) { event.preventDefault(); last.focus(); }
        else if (!event.shiftKey && (document.activeElement === last || document.activeElement === overlay)) { event.preventDefault(); first.focus(); }
      });
    }
    function focusOverlay() {
      const overlay = host?.querySelector(form ? ".hardware-editor" : ".hardware-detail");
      (form ? overlay?.querySelector('input:not([type="checkbox"]), select, textarea') || overlay : overlay)?.focus({ preventScroll: true });
    }
    function paint() {
      if (!host?.isConnected) return;
      // Draft editors remain mounted while background observations finish.
      if (form && host.querySelector("[data-hw-form]")) return;
      const focus = focusKey(document.activeElement);
      const oldBody = host.querySelector(".hardware-detail .hardware-overlay-body");
      const scrollTop = oldBody?.scrollTop || 0;
      const moreOpen = host.querySelector(".hardware-overflow")?.open;
      const rmsExpanded = [...host.querySelectorAll("[data-hw-rms][open]")].map((e) => focusKey(e.querySelector("summary")));
      const expanded = [...host.querySelectorAll(".hardware-detail details[open]")].map((e) => e.querySelector("summary")?.textContent);
      restoreBackground();
      host.innerHTML = `<div class="hardware-workspace"><div class="page-head"><div><h1 class="page-title">Hardware</h1><p class="page-description">Plan inventory, inspect discovered equipment, and manage operations.</p></div></div>${V.navigation(resource)}<div id="hw-panel" role="tabpanel" aria-labelledby="hw-tab-${esc(resource)}">${message ? `<div class="notice ${messageWarning ? "notice-warning" : ""}" role="status">${esc(message)}</div>` : ""}${!canRead() ? `<div class="notice notice-warning">${!client ? "Connect to Nico REST to manage hardware." : isExpected() ? "Select a provider-owned site or a site where this tenant has targeted instance creation access." : "Observed hardware and Flow operations require Provider Admin access to a site with Flow enabled."}</div>` : `${toolbar()}${error ? `<div class="notice notice-warning" role="alert">${esc(error)}</div>` : ""}${V.inventory(resource, records, { canWrite: canWrite(), canSelect: ["racks", "trays"].includes(resource) && canWrite(), selected, loading, complete })}${receiptMarkup()}`}</div></div>${detailMarkup()}${formMarkup()}`;
      host.querySelectorAll("[data-hw-group]").forEach((b) => b.addEventListener("click", () => switchTab({ expected: "expectedRacks", observed: "racks", operations: "tasks" }[b.dataset.hwGroup])));
      host.querySelectorAll("[data-hw-tab]").forEach((b) => {
        b.addEventListener("click", () => switchTab(b.dataset.hwTab));
        b.addEventListener("keydown", (event) => {
          if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
          event.preventDefault();
          const tabs = [...host.querySelectorAll("[data-hw-tab]")], i = tabs.indexOf(b);
          const next = event.key === "Home" ? tabs[0] : event.key === "End" ? tabs.at(-1) : tabs[(i + (event.key === "ArrowRight" ? 1 : tabs.length - 1)) % tabs.length];
          switchTab(next.dataset.hwTab);
        });
      });
      host.querySelectorAll("[data-hw-select]").forEach((b) => b.addEventListener("change", () => {
        if (b.checked) selected.add(b.dataset.hwSelect); else selected.delete(b.dataset.hwSelect);
        paint();
      }));
      host.querySelectorAll("[data-hw-action]").forEach((b) => b.addEventListener("click", () => {
        if (!busy) {
          if (!detail && !form) returnFocus = focusKey(b);
          if (!form) formReturnFocus = focusKey(b);
          act(b.dataset.hwAction, b.dataset.hwId).catch((e) => { if (detail) detail.relatedError = errorText(e); else error = errorText(e); paint(); });
        }
      }));
      host.querySelector("[data-hw-form]")?.addEventListener("submit", submitForm);
      if (moreOpen && host.querySelector(".hardware-overflow")) host.querySelector(".hardware-overflow").open = true;
      rmsExpanded.forEach((selector) => { const disclosure = selector && host.querySelector(selector)?.closest("details"); if (disclosure) disclosure.open = true; });
      host.querySelectorAll("[data-hw-rms]").forEach((disclosure) => disclosure.addEventListener("keydown", (event) => {
        if (event.key === "Escape" && disclosure.open) { event.preventDefault(); event.stopPropagation(); disclosure.open = false; disclosure.querySelector("summary").focus(); }
      }));
      manageOverlay();
      const body = host.querySelector(".hardware-detail .hardware-overlay-body");
      if (body) body.scrollTop = scrollTop;
      host.querySelectorAll(".hardware-detail details").forEach((e) => { if (expanded.includes(e.querySelector("summary")?.textContent)) e.open = true; });
      if (focus) host.querySelector(focus)?.focus({ preventScroll: true });
      const overlay = host.querySelector(form ? ".hardware-editor" : ".hardware-detail");
      if (overlay && !overlay.contains(document.activeElement)) focusOverlay();
    }
    async function switchTab(name) {
      if (busy || form || detail) return;
      resource = name; message = ""; messageWarning = false;
      if (host.querySelector(".hardware-overflow")) host.querySelector(".hardware-overflow").open = false;
      const pending = load();
      notifyRoute();
      host.querySelector(`[data-hw-tab="${CSS.escape(name)}"]`)?.focus({ preventScroll: true });
      await pending;
    }
    async function fetchDetail(id) {
      const g = generation;
      const sequence = ++detailSequence;
      const expectedResource = resource;
      const siteId = ctx().site.id;
      const expected = isExpected();
      const item = await client.get(expectedResource, id, { ...(expected ? {} : { siteId }), ...(expectedResource === "racks" ? { includeComponents: true } : {}), ...(expectedResource === "taskRuns" ? { includeStats: true } : {}) });
      if (!active(g) || sequence !== detailSequence || resource !== expectedResource) return null;
      if (!M.object(item) || item.id !== id || (expected ? item.siteId !== siteId : item.siteId && item.siteId !== siteId)) throw new Error("Detail identity or site does not match the selected record");
      return M.scrub(item);
    }
    async function showDetail(id, { notify = true } = {}) {
      const g = generation;
      const epoch = ++detailEpoch;
      form = null;
      detail = { id, loading: true };
      if (notify) notifyRoute();
      paint();
      focusOverlay();
      try {
        const item = await fetchDetail(id);
        if (!active(g) || epoch !== detailEpoch || !item) return;
        detail = { id, item };
      } catch (e) {
        if (!active(g) || epoch !== detailEpoch) return;
        detail = { id, error: errorText(e) };
        if (e.status === 403) forbidden.add(resource);
      }
      if (active(g) && epoch === detailEpoch) {
        syncReceipt(detail.item);
        paint();
        if (!host.contains(document.activeElement) || document.activeElement === document.body) focusOverlay();
      }
    }
    async function navigateRoute({ resource: target = "expectedRacks", id = "" } = {}) {
      if (busy || !host?.isConnected || !Object.hasOwn(M.labels, target) || target === "domains" || typeof id !== "string") return false;
      const initialLoad = scope !== key() ? mount(host) : inventoryLoad;
      const sequence = ++routeSequence;
      const changed = resource !== target;
      resource = target;
      if (changed) await load();
      else if (initialLoad) await initialLoad;
      if (sequence !== routeSequence || !host?.isConnected || scope !== key() || resource !== target) return false;
      form = null;
      clearTimeout(detailTimer);
      if (!canRead()) { detail = null; paint(); return false; }
      if (id) {
        await showDetail(id, { notify: false });
        if (sequence !== routeSequence) return false;
        if (["tasks", "taskRuns"].includes(resource)) pollDetail(id, resource);
      } else {
        detailEpoch += 1;
        detailSequence += 1;
        detail = null;
        paint();
      }
      return true;
    }
    async function fetchRelated({ action, id, rackId }) {
      const siteId = ctx().site.id;
      if (action === "expected-children") {
        const errors = [];
        const groups = await Promise.all(M.expected.filter((r) => r !== "expectedRacks").map(async (kind) => {
          let items;
          try { items = await client.listAll(kind, { siteId }); }
          catch (e) { items = e.partialItems || []; errors.push(`${M.labels[kind]}: ${errorText(e)}`); }
          return items.filter((r) => r.siteId === siteId && r.rackId === rackId).map((r) => ({ ...M.scrub(r), kind: M.labels[kind] }));
        }));
        return { related: groups.flat(), relatedLabel: "Expected equipment", relatedError: errors.join("; ") };
      }
      const result = action === "targets" ? await client.listTaskRunTargets(id, siteId) : action === "tasks" ? await client.listHardwareTasks(resource, id, siteId) : await client.validateHardware(resource, action === "validation-all" ? "" : id, { siteId });
      return { related: M.scrub(result), relatedLabel: action === "targets" ? "Run targets" : action === "tasks" ? "Associated tasks" : "Validation findings", relatedError: "" };
    }
    function editForm(action, item = {}) {
      const update = action === "edit";
      const schema = M.schemas[resource];
      let request;
      form = { title: `${update ? "Edit" : "Create"} ${schema.singular}`, fields: schema.fields, values: item, update, grouped: isExpected(), success: `${title(schema.singular)} ${update ? "updated" : "created"}.`, help: isExpected() ? "Register the equipment you expect at this site. Required fields are marked with an asterisk." : "Define the execution steps for a supported hardware operation.", execute: (values) => {
        const body = M.requestBody(resource, values, { siteId: ctx().site.id, update, original: item });
        request = M.scrub(body);
        return update ? client.update(resource, item.id, body) : client.create(resource, body);
      }, verify: async (result) => {
        const id = item.id || result?.id;
        if (!id) throw new Error("Mutation returned no record ID for verification");
        const actual = await fetchDetail(id);
        if (!actual) throw new Error("Read-back was interrupted");
        const compared = { ...request };
        if (resource === "taskRules") delete compared.siteId;
        M.verifyFields(actual, compared);
        return actual;
      } };
    }
    function bulkForm(action) {
      const update = action === "batch-update";
      const replace = action === "replace-all";
      let submitted;
      form = { danger: replace, success: replace ? "Expected racks replaced." : "Machine batch saved.", title: replace ? "Replace all expected racks" : update ? "Batch update expected machines" : "Batch create expected machines", fields: [M.field("items", "Records JSON", "strings", { required: true })], values: {}, help: replace ? "This replaces the active site's entire expected-rack inventory. Include every rack to retain. An empty array removes every expected rack." : "Provide an array of request objects. Updates require record IDs from this site's inventory and the same fields in every row, except bmcIpAddress. Maximum 100 machines.", confirm: replace ? `Replace the entire expected-rack inventory at ${ctx().site.name}.` : "Apply this batch to the active site.", execute: (v) => {
        const bodies = M.bulkBody(resource, v.items, { siteId: ctx().site.id, update, records });
        submitted = M.scrub(bodies);
        return replace ? client.replaceExpectedRacks(ctx().site.id, bodies) : client.batchExpectedMachines(bodies, update);
      }, verifyCollection: (result) => {
        if (!Array.isArray(result) || result.length !== submitted.length) throw new Error("The batch response did not account for every submitted record");
        if (replace && records.length !== submitted.length) throw new Error("Rack replacement has not converged to the requested inventory");
        submitted.forEach((body, i) => {
          const returned = result[i];
          const actual = records.find((r) => update ? r.id === body.id : replace ? r.rackId === body.rackId : r.id === returned?.id);
          if (!actual) throw new Error("A submitted record is missing from refreshed inventory");
          M.verifyFields(actual, body);
        });
      } };
    }
    const operationFields = (operation, domain, tray) => [
      ...(operation === "power" ? [M.field("state", "Power action", "select", { required: true, choices: ["on", "off", "cycle", "forceoff", "forcecycle"] })] : []),
      ...(operation === "firmware" ? [M.field("version", "Firmware version"), ...(!domain ? [M.field("authenticationData", "Firmware download authentication", "object", { secret: true, hint: "" })] : []), ...(tray ? [M.field("targets", "Firmware targets", "strings", { hint: 'Optional JSON array, for example ["bmc"]. Selecting targets requires a version.' })] : [])] : []),
      ...(operation === "bringup" ? [M.field("description", "Description")] : []),
      M.field("ruleId", "Task rule ID", "uuid"), M.field("overrideReadinessCheck", "Override readiness check", "boolean")
    ];
    function operationForm(operation, ids, domain = false, batch = false) {
      const targetResource = domain ? "domains" : resource;
      const siteId = ctx().site.id;
      const domainIds = [...new Set(records.flatMap((r) => [...(r.nvLinkDomainIds || []), r.nvLinkDomainId].filter(Boolean)))];
      form = { rmsTopic: ["power", "firmware"].includes(operation) ? operation : null, title: `${title(operation)} ${domain ? "NVLink domains" : M.labels[resource].toLowerCase()}`, fields: [...(domain ? [M.field("domainIds", "Domain IDs", "strings", { required: true, hint: domainIds.length ? `Observed IDs: ${domainIds.join(", ")}` : "No domain IDs returned in the loaded inventory." })] : []), ...operationFields(operation, domain, resource === "trays")], help: domain ? "Targets are explicit NVLink domain IDs from observed inventory." : `Targets: ${ids.join(", ")}. Nico performs the operation asynchronously.`, confirm: "I have reviewed the targets and the impact of this hardware operation.", submitLabel: "Start operation", execute: (values) => {
        const body = { ...values, siteId };
        if (operation === "power" && !["on", "off", "cycle", "forceoff", "forcecycle"].includes(body.state)) throw new Error("Select a valid power action");
        if (body.targets && (!Array.isArray(body.targets) || body.targets.some((v) => typeof v !== "string" || !v.trim()) || (body.targets.length && !body.version))) throw new Error("Firmware targets require a version and a string array");
        if (body.authenticationData && (!M.object(body.authenticationData) || ((body.authenticationData.shared != null) === (body.authenticationData.perComponent != null)))) throw new Error("Authentication requires exactly one of shared or perComponent");
        if (domain) {
          if (!Array.isArray(body.domainIds) || !body.domainIds.length || body.domainIds.some((id) => !domainIds.includes(id)) || new Set(body.domainIds).size !== body.domainIds.length) throw new Error("Choose unique domain IDs from the loaded inventory");
        } else if (batch) {
          if (!ids.length) throw new Error("Select explicit targets");
          // Rack filters use names, whereas individual rack routes use external IDs.
          if (resource === "racks") {
            const targets = ids.map((id) => records.find((r) => r.id === id));
            if (targets.some((r) => !r?.name || records.filter((x) => x.name === r.name).length !== 1)) throw new Error("Batch rack operations require unique, non-empty rack names; use an individual rack action instead");
            body.filter = { names: targets.map((r) => r.name) };
          } else body.filter = { ids };
        }
        return client.hardwareOperation(targetResource, domain || batch ? "" : ids[0], operation, body);
      }, tasks: true, targets: domain ? "Selected NVLink domains" : ids.map((id) => records.find((r) => r.id === id)?.name || id).join(", "), success: `${title(operation)} operation submitted.` };
    }
    function runForm() {
      form = {
        title: "Create firmware run", run: true, rmsTopic: "firmware", success: "Firmware run created.", submitLabel: "Create run",
        fields: [M.field("name", "Name", "text", { required: true }), M.field("version", "Firmware version", "text", { required: true }), M.field("description", "Description"), M.field("percentage", "Candidate racks (%)", "integer", { required: true, min: 1, maxValue: 100, hint: "100 includes all candidate racks at this site." }), M.field("seed", "Cohort seed", "text", { hint: "Keep the seed to select the same cohort." }), M.field("maxConcurrentTargets", "Concurrent targets", "integer", { required: true, min: 1 }), M.field("phaseCount", "Number of phases", "integer", { required: true, min: 1 }), M.field("autoAdvance", "Advance phases automatically", "boolean", { hint: "When disabled, each phase pauses for review and approval.", choices: ["false", "true"] })],
        advancedFields: [M.field("selector", "Rack selector override", "object", { hint: "Optional percentage selector JSON." }), M.field("options", "Execution options override", "object", { hint: "Replaces concurrency and phase controls. Include maxConcurrentTargets." }), M.field("ruleId", "Task rule ID", "uuid"), M.field("subTargets", "Firmware sub-targets", "strings"), M.field("overrideReadinessCheck", "Override readiness check", "boolean"), M.field("excludeRunIds", "Exclude prior run IDs", "strings")],
        values: { percentage: 100, seed: "canary", maxConcurrentTargets: 1, phaseCount: 2, autoAdvance: false },
        help: "Choose a firmware version, the share of candidate racks, and a rollout pace. Each phase waits for approval unless automatic advancement is enabled.",
        confirm: "I have reviewed the site-wide candidate scope and firmware rollout policy.",
        execute: (v) => {
          const positive = (n) => Number.isInteger(n) && n > 0;
          if (!positive(v.percentage) || v.percentage > 100) throw new Error("Candidate racks must be a percentage from 1 to 100");
          if (!positive(v.maxConcurrentTargets) || !positive(v.phaseCount)) throw new Error("Concurrency and phase count must be positive integers");
          const selector = v.selector || (v.percentage < 100 ? { percentage: { percent: v.percentage, ...(v.seed ? { seed: v.seed } : {}) } } : undefined);
          const options = v.options || { maxConcurrentTargets: v.maxConcurrentTargets, phasePolicy: { equal: { phaseCount: v.phaseCount }, autoAdvance: Boolean(v.autoAdvance) } };
          if (!M.object(options) || !positive(options.maxConcurrentTargets)) throw new Error("Execution options require maxConcurrentTargets greater than zero");
          if (!v.version || !v.name) throw new Error("Name and firmware version are required");
          if (selector && (!M.object(selector.percentage) || Object.keys(selector).some((k) => k !== "percentage") || !positive(selector.percentage.percent) || selector.percentage.percent > 100)) throw new Error("Rack selector must specify percentage.percent from 1 to 100");
          return client.create("taskRuns", { siteId: ctx().site.id, name: v.name, description: v.description, selector, options, operation: { firmware: { version: v.version, ruleId: v.ruleId, subTargets: v.subTargets, overrideReadinessCheck: v.overrideReadinessCheck }, excludeRunIds: v.excludeRunIds } });
        }
      };
    }
    async function act(action, id) {
      if (action === "refresh") { await load(); return; }
      if (action === "close-form") { form = null; paint(); if (detail?.item && ["tasks", "taskRuns"].includes(resource)) pollDetail(detail.item.id, resource); (host.querySelector(formReturnFocus || "[data-hw-tab][aria-selected=true]") || host.querySelector(".hardware-detail"))?.focus({ preventScroll: true }); return; }
      if (action === "close-detail") { detailEpoch += 1; detailSequence += 1; detail = null; clearTimeout(detailTimer); notifyRoute(); paint(); (host.querySelector(returnFocus || "[data-hw-tab][aria-selected=true]") || host.querySelector("[data-hw-tab][aria-selected=true]"))?.focus({ preventScroll: true }); return; }
      if (action === "clear-selection") { selected.clear(); paint(); return; }
      if (action === "poll") { await pollReceipt(); return; }
      if (action === "receipt-task") { resource = "tasks"; await load(); await showDetail(id); return; }
      if (!canRead()) return;
      if (["observed-link", "tray-link"].includes(action)) { resource = action === "observed-link" ? "racks" : "trays"; await load(); if (canRead()) await showDetail(id); return; }
      if (action === "detail") { await showDetail(id); if (["tasks", "taskRuns"].includes(resource)) pollDetail(id, resource); return; }
      if (action === "expected-link") { resource = "expectedRacks"; await load(); const match = records.find((r) => r.rackId === id); if (match) await showDetail(match.id); else { message = `No expected rack with rackId ${id} was returned.`; notifyRoute(); paint(); } return; }
      if (["validation", "validation-all", "tasks", "targets", "expected-children"].includes(action)) {
        if (action === "expected-children" && !detail?.item) return;
        const g = generation;
        const epoch = ++detailEpoch;
        const request = { action, id, ...(action === "expected-children" ? { rackId: detail.item.rackId } : {}) };
        detail = { ...detail, resultsOnly: action === "validation-all" || detail?.resultsOnly, item: detail?.item || { id: "Inventory validation" }, relatedRequest: request, relatedLoading: true };
        try {
          const related = await fetchRelated(request);
          if (!active(g) || epoch !== detailEpoch) return;
          Object.assign(detail, related);
        } catch (e) { if (active(g) && epoch === detailEpoch) detail.relatedError = errorText(e); }
        if (active(g) && epoch === detailEpoch) { detail.relatedLoading = false; paint(); }
        return;
      }
      const create = ["create", "batch-create", "replace-all"].includes(action);
      if (!canWrite(create)) throw new Error("This operation is unavailable for the active site and authorization context");
      if (["edit", "delete"].includes(action)) {
        clearTimeout(detailTimer); detailSequence += 1;
        const item = await fetchDetail(id);
        if (!item) return;
        if (action === "edit") editForm(action, item);
        else form = { danger: true, success: `${title(M.schemas[resource].singular)} deleted.`, title: `Delete ${M.schemas[resource].singular}`, fields: [], help: `Record: ${item.name || id} (${id}). ${isExpected() ? "This removes expected inventory; it does not power off or decommission discovered hardware." : "Nico validates whether this rule can be removed."}`, confirm: "Delete this record.", submitLabel: "Delete", execute: () => resource === "taskRules" ? client.deleteTaskRule(id, ctx().site.id) : client.remove(resource, id), verify: async () => {
          try { await fetchDetail(id); } catch (e) { if (e.status === 404) return; throw e; }
          throw new Error("Record is still present after deletion; refresh to recheck");
        } };
      } else if (action === "create") editForm(action);
      else if (["batch-create", "batch-update", "replace-all"].includes(action)) bulkForm(action);
      else if (action === "delete-all") form = { danger: true, success: "Expected racks deleted.", title: "Delete all expected racks", fields: [], help: `Remove all ${records.length} expected rack records at ${ctx().site.name}. Discovered hardware remains separate.`, confirm: "Delete every expected rack in the active site.", submitLabel: "Delete all", execute: () => client.deleteAllExpectedRacks(ctx().site.id), verifyCollection: () => { if (records.length) throw new Error("Expected racks are still present after deletion"); } };
      else if (action === "run-create") runForm();
      else if (action.startsWith("task-")) {
        clearTimeout(detailTimer); detailSequence += 1;
        const item = await fetchDetail(id);
        const operation = action.slice(5);
        if (!item) return;
        if (!M.taskActions(resource, item).includes(operation)) {
          detail = { ...detail, item, relatedError: "The task state changed. Available actions have been refreshed." };
          syncReceipt(item); paint(); pollDetail(id, resource); return;
        }
        form = { submitLabel: { cancel: resource === "tasks" ? "Cancel task" : "Cancel run", pause: "Pause run", resume: "Resume run", advance: "Advance phase" }[operation], danger: operation === "cancel", success: `${resource === "tasks" ? "Task" : "Run"} ${operation === "cancel" ? "cancellation" : operation} requested.`, title: `${title(operation)} ${resource === "tasks" ? "task" : "task run"}`, fields: resource === "taskRuns" && operation === "cancel" ? [M.field("reason", "Cancellation reason")] : resource === "taskRuns" && operation === "advance" ? [M.field("expectedPhaseIndex", "Expected next phase index", "integer")] : [], help: `${id}: ${item.status}${item.statusReason ? ` (${item.statusReason})` : ""}. Nico will validate the current state.`, confirm: `Apply ${operation} to this task${resource === "taskRuns" ? " run" : ""}.`, execute: (v) => client.taskAction(resource, id, operation, { ...v, siteId: ctx().site.id }), followId: id };
      } else {
        const domain = action.startsWith("domain-");
        const batch = action.endsWith("-selected");
        const operation = action.replace(/^domain-/, "").replace(/-selected$/, "");
        if (!["power", "firmware", "bringup"].includes(operation)) return;
        operationForm(operation, batch ? [...selected] : [id], domain, batch);
      }
      paint();
      focusOverlay();
    }
    async function submitForm(event) {
      event.preventDefault();
      if (busy || !form) return;
      const element = event.currentTarget;
      const current = form;
      const g = generation;
      const submittedScope = scope;
      let accepted = false;
      let privateValues = [];
      try {
        if (!canWrite(current.title.startsWith("Create") || current.title.startsWith("Replace"))) throw new Error("Authorization or site capability is unavailable");
        const values = readFields(element, [...current.fields, ...(current.advancedFields || [])], current.values, current.update);
        const leaves = (v) => M.object(v) || Array.isArray(v) ? Object.values(v).flatMap(leaves) : typeof v === "string" && v ? [v] : [];
        const findSecrets = (v) => M.object(v) || Array.isArray(v) ? Object.entries(v).flatMap(([k, value]) => /password|username|token|authenticationData|credential|secret/i.test(k) ? leaves(value) : findSecrets(value)) : [];
        privateValues = findSecrets(values);
        if (current.confirm && !element.elements.namedItem("confirm").checked) throw new Error("Review and confirm the operation");
        busy = true;
        setBusy(true);
        element.querySelectorAll("button, input, select, textarea").forEach((el) => { el.disabled = true; });
        const result = await current.execute(values);
        accepted = true;
        // Remove credentials from the form immediately after submission succeeds.
        element.reset();
        if (!active(g)) return;
        form = null;
        message = "Saving changes…";
        messageWarning = false;
        if (current.tasks) {
          const ids = Array.isArray(result?.taskIds) ? result.taskIds.filter((v) => typeof v === "string" && v) : [];
          receipt = { title: current.title, targets: current.targets, resource, ids, items: {}, errors: {}, response: M.scrub(result), note: ids.length ? "Request accepted. Track each returned task below." : "Request accepted, but no task IDs were returned. Hardware completion is unverified; inspect inventory before submitting again." };
        }
        if (current.verify) await current.verify(result);
        await load();
        if (complete && current.verifyCollection) current.verifyCollection(result);
        messageWarning = Boolean(error);
        message = error ? "Changes submitted; inventory refresh is incomplete. Refresh to verify." : current.success || "Changes saved.";
        if (current.tasks) await pollReceipt();
        if (current.run && result?.id) { await showDetail(result.id); pollDetail(result.id, resource); }
        if (current.followId) { await showDetail(current.followId); pollDetail(current.followId, resource); }
      } catch (e) {
        if (scope !== submittedScope || !host?.isConnected) return;
        if (!active(g) && !accepted) return;
        if (e.status === 403) forbidden.add(resource);
        if (accepted) {
          form = null;
          messageWarning = true;
          message = "Request accepted, but verification failed. Refresh before submitting again.";
          error = errorText(e);
        } else {
          // Error responses may echo submitted credentials. Redact every secret
          // field's actual value in addition to redacting named response keys.
          let text = errorText(e);
          privateValues.forEach((value) => { text = text.replaceAll(value, "[redacted]"); });
          current.fields.filter((f) => f.secret).forEach((f) => { const value = element.elements.namedItem(f.name)?.value; if (value) text = text.replaceAll(value, "[redacted]"); });
          element.querySelector("[data-hw-form-error]").textContent = text;
          element.querySelector("[data-hw-form-error]").focus();
        }
      } finally {
        busy = false;
        setBusy(false);
        if (form && host?.contains(element)) element.querySelectorAll("button, input, select, textarea").forEach((el) => { el.disabled = false; });
        else if (host?.isConnected) { paint(); if (scope === submittedScope) notifyRoute(); if (detail) focusOverlay(); else (host.querySelector(returnFocus || "[data-hw-tab][aria-selected=true]") || host.querySelector("[data-hw-tab][aria-selected=true]"))?.focus({ preventScroll: true }); }
      }
    }
    function pollReceipt(attempt = 0, includeTerminal = false) {
      if (receiptRequest) return receiptRequest;
      const pending = refreshReceipt(attempt, includeTerminal);
      receiptRequest = pending;
      return pending.finally(() => { if (receiptRequest === pending) receiptRequest = null; });
    }
    async function refreshReceipt(attempt, includeTerminal) {
      clearTimeout(receiptTimer);
      if (!receipt?.ids.length || !canRead()) return;
      const g = generation;
      const current = receipt;
      await Promise.all(current.ids.filter((id) => includeTerminal || !M.terminal("tasks", current.items[id]?.status)).map(async (id) => {
        try {
          const item = await client.get("tasks", id, { siteId: ctx().site.id });
          if (!active(g) || receipt !== current) return;
          if (!M.object(item) || item.id !== id || (item.siteId && item.siteId !== ctx().site.id)) throw new Error("Task response identity or site mismatch");
          current.items[id] = M.scrub(item);
          current.checkedAt = Date.now();
          if (resource === "tasks") { records = records.map((r) => r.id === id ? M.scrub(item) : r); if (detail?.item?.id === id && !form) detail.item = { ...detail.item, ...M.scrub(item) }; }
          delete current.errors[id];
        } catch (e) { if (active(g) && receipt === current) current.errors[id] = errorText(e); }
      }));
      if (!active(g)) return;
      if (attempt >= maxPolls) current.note = "Automatic observation paused. Use Refresh progress to continue; completion is not assumed.";
      if (!form && !busy) paint();
      if (attempt < maxPolls && !Object.keys(current.errors).length && current.ids.some((id) => !M.terminal("tasks", current.items[id]?.status))) receiptTimer = setTimeout(() => pollReceipt(attempt + 1), pollInterval);
    }
    function syncReceipt(item) {
      if (resource !== "tasks" || !item || !receipt?.ids.includes(item.id)) return;
      receipt.items[item.id] = M.scrub(item);
      receipt.checkedAt = Date.now();
      delete receipt.errors[item.id];
    }
    function pollDetail(id, expectedResource, attempt = 0) {
      clearTimeout(detailTimer);
      if (!detail?.item || M.terminal(expectedResource, detail.item.status) || detail.item.status === "Paused" || attempt >= maxPolls) return;
      const g = generation;
      detailTimer = setTimeout(async () => {
        if (!active(g) || resource !== expectedResource || detail?.item?.id !== id) return;
        if (!form && !busy && !backgroundRefresh) {
          try {
            const item = await fetchDetail(id);
            if (!active(g) || !item || form || detail?.item?.id !== id) return;
            detail.item = item;
            syncReceipt(item);
            paint();
          } catch (e) {
            if (active(g) && detail?.item?.id === id) { detail.relatedError = `Status refresh failed: ${errorText(e)}`; paint(); }
          }
        }
        if (active(g)) pollDetail(id, expectedResource, attempt + 1);
      }, pollInterval);
    }
    return Object.freeze({ mount, unmount, refresh, getRoute, navigateRoute, isBusy: () => busy, selectTab: (name) => { if (!busy && Object.hasOwn(M.labels, name) && name !== "domains") resource = name; } });
  }
  root.NICO_HARDWARE = Object.freeze({ createController });
})(typeof window === "undefined" ? globalThis : window);
