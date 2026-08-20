// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function exposeNICoApplication() {
  "use strict";

  const browserWindow = typeof window === "undefined" ? null : window;

  function scopeLoadWarnings(loadWarnings, siteId = "") {
    const warnings = Array.isArray(loadWarnings) ? loadWarnings : [];
    if (!siteId) return warnings;
    return warnings.filter((warning) => !warning.siteId || warning.siteId === siteId);
  }

  function collectionDisplayState(loadWarnings, resource, count, siteId = "") {
    const returnedCount = Number.isFinite(Number(count)) ? Math.max(0, Number(count)) : 0;
    const failed = scopeLoadWarnings(loadWarnings, siteId)
      .some((warning) => warning.resource === resource);
    if (!failed) return Object.freeze({ state: "complete", label: String(returnedCount) });
    if (returnedCount > 0) return Object.freeze({ state: "partial", label: `${returnedCount}+` });
    return Object.freeze({ state: "unavailable", label: "—" });
  }

  function operationNavigationCount(taskRuns, loadWarnings = [], siteId = "") {
    return collectionDisplayState(loadWarnings, "taskRuns", Array.isArray(taskRuns) ? taskRuns.length : 0, siteId);
  }

  function taskProgress(run = {}) {
    const values = [run.targetCount, run.completedCount, run.failedCount, run.terminatedCount, run.skippedCount];
    if (values.some((value) => value === null || value === undefined || !Number.isFinite(Number(value)))) return null;
    const [targetCount, completedCount, failedCount, terminatedCount, skippedCount] = values.map(Number);
    const processedCount = completedCount + failedCount + terminatedCount + skippedCount;
    const percent = targetCount > 0
      ? Math.max(0, Math.min(100, Math.round((processedCount / targetCount) * 100)))
      : 0;
    return Object.freeze({ targetCount, processedCount, completedCount, failedCount, terminatedCount, skippedCount, percent });
  }

  function hasCompleteTaskDetail(run = {}) {
    return Boolean(run.stats?.currentPhase && run.stats?.cumulativePhase && taskProgress(run));
  }

  function structuredTaskDetailError(error) {
    const status = Number(error?.status);
    return Object.freeze({
      status: Number.isFinite(status) && status > 0 ? status : 0,
      message: String(error?.body?.message || error?.message || "Task detail request failed")
    });
  }

  if (browserWindow) browserWindow.NICO_V2 = true;

  function initializeNICoApplication(data, runtime = {}) {
    if (!data) {
      throw new Error("NICo UI data did not load");
    }

  const sourceLabel = runtime.dataMode === "mock" ? "mock" : "live";
  const allSitesScope = "__all_returned_site_scopes__";
  const siteCollectionUnavailable = (data.loadWarnings || []).some((warning) => warning.resource === "sites");
  const knownSiteIds = new Set(data.sites.map((site) => site.id));
  const referencedSiteIds = new Set(Object.values(data)
    .filter(Array.isArray)
    .flatMap((items) => items.flatMap((item) => [item?.siteId, ...(item?.siteIds || [])]))
    .filter(Boolean));
  const unknownSiteIds = [...referencedSiteIds].filter((siteId) => !knownSiteIds.has(siteId));
  const aggregateScopeAvailable = !data.sites.length || siteCollectionUnavailable || unknownSiteIds.length > 0;

  const state = {
    view: "overview",
    activeSiteId: data.sites[0]?.id || allSitesScope,
    machineQuery: "",
    machineStatus: "all",
    machinePage: 1,
    machinePageSize: 25,
    machineColumns: new Set(["machine", "status", "typeHealth", "tenantInstance", "placement", "bmc", "lastSeen"]),
    componentQuery: "",
    componentState: "all",
    componentNamespace: "all"
  };
  let taskDetailState = { key: "", status: "idle", detail: null, error: null, promise: null };
  let taskDetailRequest = null;
  let taskDetailGeneration = 0;
  let activeDrawer = null;
  const unavailableSite = {
    id: "",
    name: "All returned site scopes",
    description: siteCollectionUnavailable
      ? "The site collection is unavailable or partial; records with site provenance are shown as an explicit aggregate."
      : "No site record was returned; any independently returned resources are shown as an explicit aggregate.",
    status: siteCollectionUnavailable ? "Site collection unavailable or partial" : "No site returned",
    isOnline: null,
    location: { city: "—", region: "—", country: "—" },
    capabilities: {
      nativeNetworking: null,
      networkSecurityGroup: null,
      nvLinkPartition: null,
      flow: null,
      imageBasedOperatingSystem: null
    },
    machineStats: { total: 0, ready: 0, allocated: 0, provisioning: 0, attention: 0, unknownHealth: 0 },
    agentVersion: "—",
    lastSeenAt: null,
    updatedAt: null
  };

  const byId = (collection, id) => data[collection].find((item) => item.id === id);
  const tenantName = (id) => {
    if (!id) return "Unallocated";
    return data.tenantAccounts.find((account) => account.tenantId === id || account.id === id)?.displayName || id;
  };
  const tenantCapabilitySummary = (account) => {
    const capability = account.targetedInstanceCreation;
    if (capability && capability.accountDefault !== null) {
      return `Account default ${capability.accountDefault ? "enabled" : "disabled"} · ${plural(capability.siteOverrides.length, "site override")}`;
    }
    return account.siteCapabilities.length ? account.siteCapabilities.join(", ") : "Not returned";
  };
  const instanceTypeName = (id) => id ? byId("instanceTypes", id)?.name || id : "Unassigned";
  const vpcName = (id) => id ? byId("vpcs", id)?.name || id : "—";
  const osName = (id) => id ? byId("operatingSystems", id)?.name || id : "No managed OS";
  const icon = (id, className = "icon icon-sm") => `<svg class="${className}" aria-hidden="true"><use href="#${id}"/></svg>`;
  const activeSite = () => state.activeSiteId === allSitesScope ? unavailableSite : byId("sites", state.activeSiteId) || unavailableSite;
  const itemSiteIds = (item) => [...new Set([item?.siteId, ...(item?.siteIds || [])].filter(Boolean))];
  const hasKnownSite = (item) => itemSiteIds(item).length > 0;
  const scoped = (collection, includeUnscoped = false) => {
    const items = data[collection] || [];
    if (!state.activeSiteId || state.activeSiteId === allSitesScope) return items;
    return items.filter((item) => itemSiteIds(item).includes(state.activeSiteId) || (includeUnscoped && !hasKnownSite(item)));
  };
  const plural = (count, singular, pluralForm = `${singular}s`) => `${count} ${count === 1 ? singular : pluralForm}`;
  const normalizedStatus = (value) => String(value || "").trim().toLowerCase();
  const hasStatus = (value, choices) => choices.includes(normalizedStatus(value));
  const capabilityLabel = (value) => value === true ? "Enabled" : value === false ? "Disabled" : "Not returned";
  const isMachineAvailable = (machine) => machine.allocationStatus !== "Allocated"
    && machine.isUsableByTenant !== false
    && hasStatus(machine.status, ["ready", "registered", "available"]);
  const kubernetesStatus = data.kubernetesStatus || {
    enabled: runtime.dataMode === "mock" || data.kubernetesComponents.length > 0,
    available: runtime.dataMode === "mock" || data.kubernetesComponents.length > 0,
    complete: true,
    podsAvailable: true,
    error: ""
  };

  function escapeHTML(value) {
    return String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#039;");
  }

  function relativeTime(value) {
    if (!value || Number.isNaN(new Date(value).getTime())) return "Not returned";
    const seconds = Math.max(0, Math.round((new Date(data.generatedAt) - new Date(value)) / 1000));
    if (seconds < 60) return `${seconds}s ago`;
    if (seconds < 3600) return `${Math.round(seconds / 60)}m ago`;
    if (seconds < 86400) return `${Math.round(seconds / 3600)}h ago`;
    return `${Math.round(seconds / 86400)}d ago`;
  }

  function badgeClass(status) {
    const normalized = String(status).toLowerCase();
    if (["ready", "registered", "completed", "bootcompleted", "healthy", "current"].includes(normalized)) return "success";
    if (["pending", "paused", "registering", "provisioning", "running", "updating", "validating", "repairing"].includes(normalized)) return "warning";
    if (["error", "failed", "completedwithfailures", "degraded", "unavailable", "awaitingrelease", "expiressoon"].includes(normalized)) return "danger";
    if (["unknown", "notready", "not ready"].includes(normalized)) return "warning";
    if (["allocated", "configuring", "rebooting"].includes(normalized)) return "info";
    return "";
  }

  function statusBadge(status) {
    return `<span class="badge ${badgeClass(status)}">${escapeHTML(status)}</span>`;
  }

  function pageHeader(title, description, actionLabel, actionIcon = "i-plus") {
    return `
      <div class="breadcrumb"><span>NICo</span>${icon("i-chevron")}<span>${escapeHTML(title)}</span></div>
      <div class="page-head">
        <div><h1 class="page-title">${escapeHTML(title)}</h1><p class="page-description">${description}</p></div>
        <div class="page-actions">
          <button class="button button-ghost" data-refresh>${icon("i-refresh")}Refresh</button>
          ${actionLabel ? `<button class="button button-primary" data-demo-action="${escapeHTML(actionLabel)}">${icon(actionIcon)}${escapeHTML(actionLabel)}</button>` : ""}
        </div>
      </div>`;
  }

  function metric(label, value, foot, kind = "", iconId = "i-grid") {
    return `<article class="metric-card">
      <div class="metric-top"><span>${escapeHTML(label)}</span><span class="metric-icon ${kind}">${icon(iconId, "icon")}</span></div>
      <div class="metric-value">${escapeHTML(value)}</div><div class="metric-foot">${foot}</div>
    </article>`;
  }

  function panel(title, subtitle, body, action = "") {
    return `<section class="panel">
      <div class="panel-head"><h2 class="panel-title">${escapeHTML(title)}${subtitle ? `<span class="panel-subtitle">${escapeHTML(subtitle)}</span>` : ""}</h2>${action}</div>
      ${body}
    </section>`;
  }

  function table(headers, rows, label, emptyMessage = `No ${sourceLabel} records match the current scope and filters.`) {
    return `<div class="table-wrap"><table aria-label="${escapeHTML(label)}">
      <thead><tr>${headers.map((header) => `<th>${escapeHTML(header)}</th>`).join("")}</tr></thead>
      <tbody>${rows.length
        ? rows.map((row) => `<tr ${row.attrs || ""}>${row.cells.map((cell) => `<td>${cell}</td>`).join("")}</tr>`).join("")
        : `<tr class="empty-row"><td colspan="${headers.length}">${escapeHTML(emptyMessage)}</td></tr>`}</tbody>
    </table></div>`;
  }

  function resourceTitle(primary, secondary) {
    return `<div class="table-primary">${escapeHTML(primary)}</div>${secondary ? `<div class="table-secondary mono">${escapeHTML(secondary)}</div>` : ""}`;
  }

  function detailAttributes(kind, id) {
    return `data-detail-kind="${escapeHTML(kind)}" data-detail-id="${escapeHTML(id)}"`;
  }

  const resourceLabels = Object.freeze({
    nicoApi: "NICo API",
    serviceAccount: "NICo organization context",
    sites: "Sites",
    tenantAccounts: "Tenant accounts",
    allocations: "Allocations",
    vpcs: "VPCs",
    subnets: "Subnets",
    instanceTypes: "Instance types",
    instances: "Instances",
    operatingSystems: "Operating systems",
    machines: "Machines",
    racks: "Racks",
    taskRuns: "Task runs",
    sshKeyGroups: "SSH key groups",
    activity: "Audit activity",
    kubernetesComponents: "Kubernetes workloads"
  });

  function visibleLoadWarnings() {
    const siteId = state.activeSiteId === allSitesScope ? "" : state.activeSiteId;
    return scopeLoadWarnings(data.loadWarnings, siteId);
  }

  function displayState(resource, count, siteId = state.activeSiteId === allSitesScope ? "" : state.activeSiteId) {
    return collectionDisplayState(data.loadWarnings, resource, count, siteId);
  }

  function displayCount(resource, count, siteId) {
    return displayState(resource, count, siteId).label;
  }

  function emptyCollectionMessage(resource, emptyMessage, unavailableMessage, siteId) {
    const status = displayState(resource, 0, siteId).state;
    return status === "unavailable" ? unavailableMessage : emptyMessage;
  }

  function collectionSummary(collection, completeSummary) {
    if (collection.state === "unavailable") return "Collection unavailable";
    if (collection.state === "partial") return `${collection.label} records returned · partial collection`;
    return completeSummary || `${collection.label} records returned`;
  }

  function warningCountSummary(warnings) {
    const skipped = warnings.filter((warning) => warning.dependency).length;
    const failed = warnings.length - skipped;
    return [
      failed ? plural(failed, "failed request") : "",
      skipped ? plural(skipped, "dependent collection not attempted", "dependent collections not attempted") : ""
    ].filter(Boolean).join(" · ") || "No failed requests";
  }

  function renderLoadWarning() {
    const warnings = visibleLoadWarnings();
    if (!warnings.length) return "";
    const allWarnings = data.loadWarnings || [];
    const scopeSummary = allWarnings.length > warnings.length
      ? `${warningCountSummary(warnings)} for this site · ${warningCountSummary(allWarnings)} overall.`
      : `${warningCountSummary(warnings)} for the selected scope.`;
    const details = warnings.map((warning) => {
      const site = warning.siteId ? byId("sites", warning.siteId) : null;
      const scope = site ? ` for ${site.name}` : warning.siteId ? ` for site ${warning.siteId}` : "";
      const subresource = warning.subresource ? ` (${warning.subresource})` : "";
      const status = warning.status ? `HTTP ${warning.status}` : "request failed";
      const partial = warning.partialCount ? ` ${warning.partialCount} records from completed pages are shown; page ${warning.failedPage} is unavailable.` : "";
      return `<li><strong>${escapeHTML(resourceLabels[warning.resource] || warning.resource)}${escapeHTML(subresource)}${escapeHTML(scope)}</strong> — ${escapeHTML(status)}: ${escapeHTML(warning.message || "No error detail was returned")}${escapeHTML(partial)}</li>`;
    }).join("");
    return `<div class="notice notice-warning collection-warning">${icon("i-alert")}<div><strong>Partial health or inventory data for the selected scope.</strong><div>${escapeHTML(scopeSummary)} Available ${sourceLabel} collections remain visible; unavailable collections were not replaced with zero.</div><ul>${details}</ul></div></div>`;
  }

  function renderNavigation() {
    const selectedSite = activeSite();
    const siteMachines = scoped("machines");
    const siteRacks = scoped("racks");
    const siteInstances = scoped("instances");
    const siteRuns = scoped("taskRuns");
    const warningSiteId = state.activeSiteId === allSitesScope ? "" : state.activeSiteId;
    const kubernetesAttention = data.kubernetesComponents.filter((component) => ["Degraded", "Progressing"].includes(component.state)).length;
    const kubernetesNavigationCount = kubernetesStatus.available ? String(kubernetesAttention) : "—";
    const siteConnection = selectedSite.isOnline === true ? "Online" : selectedSite.isOnline === false ? "Offline" : "connection not returned";
    const siteObservation = selectedSite.lastSeenAt
      ? `last seen ${relativeTime(selectedSite.lastSeenAt)}`
      : selectedSite.updatedAt ? `record updated ${relativeTime(selectedSite.updatedAt)}` : "observation not returned";
    const nav = [
      ["Operate", [
        ["overview", "i-grid", "Overview", ""],
        ["platform", "i-settings", "Kubernetes", kubernetesNavigationCount],
        ["sites", "i-network", "Sites", displayCount("sites", data.sites.length, "")],
        ["instances", "i-terminal", "Instances", displayCount("instances", siteInstances.length)],
        ["operations", "i-activity", "Operations", operationNavigationCount(siteRuns, data.loadWarnings, warningSiteId).label]
      ]],
      ["Manage", [
        ["machines", "i-server", "Infrastructure", displayCount("machines", siteMachines.length)],
        ["racks", "i-rack", "Racks & DPUs", displayCount("racks", siteRacks.length)],
        ["tenants", "i-users", "Tenants & capacity", displayCount("tenantAccounts", data.tenantAccounts.length, "")],
        ["network", "i-network", "Network", displayCount("vpcs", scoped("vpcs").length)]
      ]],
      ["Configure", [
        ["configuration", "i-settings", "Configuration", ""]
      ]]
    ];

    document.querySelector(".sidebar").innerHTML = `
      <div class="site-card">
        <div class="site-label">${state.activeSiteId === allSitesScope ? "Inventory scope" : "Active site"}</div>
        <div class="site-select-row">${icon("i-network", "icon")}<select class="site-select" aria-label="Inventory site scope" ${data.sites.length + (aggregateScopeAvailable ? 1 : 0) > 1 ? "" : "disabled"}>
          ${aggregateScopeAvailable ? `<option value="${allSitesScope}" ${state.activeSiteId === allSitesScope ? "selected" : ""}>All returned site scopes${unknownSiteIds.length ? ` · ${unknownSiteIds.length} unknown` : ""}</option>` : ""}
          ${data.sites.map((site) => `<option value="${escapeHTML(site.id)}" ${site.id === selectedSite.id ? "selected" : ""}>${escapeHTML(site.name)} · ${escapeHTML(site.location.city)}</option>`).join("")}
        </select></div>
        <div class="site-meta">${selectedSite.isOnline === true ? '<span class="live-dot"></span>' : ""}${escapeHTML(selectedSite.status)}${selectedSite.id ? ` · ${escapeHTML(siteConnection)} · ${escapeHTML(siteObservation)}` : " · aggregated, not a site"}</div>
      </div>
      ${nav.map(([section, items]) => `
        <div class="nav-section-label">${section}</div>
        ${items.map(([view, iconId, label, count]) => `<button class="nav-item ${state.view === view ? "active" : ""}" data-view="${view}">
          ${icon(iconId, "icon")}<span class="label">${label}</span>${count !== "" ? `<span class="nav-badge">${count}</span>` : ""}
        </button>`).join("")}`).join("")}
      <div class="sidebar-footer">NICo REST API<br/>${runtime.dataMode === "mock" ? "Explicit mock-data mode" : "Live read-only inventory"}</div>`;
  }

  function renderOverview() {
    const site = activeSite();
    const machines = scoped("machines");
    const racksForSite = scoped("racks");
    const taskRuns = scoped("taskRuns");
    const auditEvents = scoped("activity");
    const allocated = machines.filter((machine) => machine.allocationStatus === "Allocated");
    const provisioning = machines.filter((machine) => hasStatus(machine.status, ["pending", "provisioning", "configuring", "rebooting"]));
    const degradedHealth = machines.filter((machine) => machine.health.status === "Degraded");
    const unknownHealth = machines.filter((machine) => machine.health.status === "Unknown");
    const attention = machines.filter((machine) => machine.health.status !== "Healthy" || hasStatus(machine.status, ["error", "failed", "degraded", "notready", "not ready", "unavailable"]));
    const available = machines.filter(isMachineAvailable);
    const tenantCount = new Set(allocated.map((machine) => machine.tenantId).filter(Boolean)).size;
    const activeRuns = taskRuns.filter((run) => hasStatus(run.status, ["running", "pending"]));
    const pausedRuns = taskRuns.filter((run) => hasStatus(run.status, ["paused"]));
    const failedRuns = taskRuns.filter((run) => hasStatus(run.status, ["failed", "completedwithfailures", "error"]));
    const unknownRuns = taskRuns.filter((run) => hasStatus(run.status, ["unknown"]));
    const enabledComponents = data.kubernetesComponents.filter((component) => component.state !== "Disabled");
    const unhealthyComponents = enabledComponents.filter((component) => ["Degraded", "Progressing"].includes(component.state));
    const healthyComponents = enabledComponents.filter((component) => ["Healthy", "Completed"].includes(component.state));
    const restartsAvailable = kubernetesStatus.podsAvailable !== false && enabledComponents.every((component) => component.restarts !== null);
    const restartCount = restartsAvailable ? enabledComponents.reduce((sum, component) => sum + component.restarts, 0) : null;
    const warnings = visibleLoadWarnings();
    const nicoWarnings = warnings.filter((warning) => warning.resource !== "kubernetesComponents");
    const allNICoWarnings = (data.loadWarnings || []).filter((warning) => warning.resource !== "kubernetesComponents");
    const machineCollection = displayState("machines", machines.length);
    const rackCollection = displayState("racks", racksForSite.length);
    const taskRunCollection = displayState("taskRuns", taskRuns.length);
    const activityCollection = displayState("activity", auditEvents.length);
    const tenantCollection = displayState("machines", tenantCount);
    const repairCollection = displayState("machines", scoped("repairs").length);
    const taskRunsUnavailable = taskRunCollection.state === "unavailable";
    const activitySourcesIncomplete = taskRunCollection.state !== "complete" || activityCollection.state !== "complete";
    const nicoWarningDetail = nicoWarnings.length
      ? allNICoWarnings.length > nicoWarnings.length
        ? `${warningCountSummary(nicoWarnings)} for this site · ${warningCountSummary(allNICoWarnings)} overall`
        : warningCountSummary(nicoWarnings)
      : "All requested collections responded successfully";

    const recentEvents = [
      ...auditEvents.map((event) => ({ ...event, occurredAt: event.occurredAt })),
      ...taskRuns.map((run) => {
        const progress = taskProgress(run);
        const outcomes = progress
          ? [`${progress.completedCount} completed`, `${progress.failedCount} failed`, `${progress.terminatedCount} terminated`, `${progress.skippedCount} skipped`].join(" · ")
          : "";
        return {
          id: `task-${run.id}`,
          kind: /fail|error|paused|cancelled|unknown/i.test(run.status) ? "warning" : "success",
          title: `${run.operationCode} · ${run.status}`,
          detail: progress
            ? `${progress.processedCount} of ${progress.targetCount} targets processed · ${outcomes}`
            : "Target progress requires the task-run detail response",
          occurredAt: run.startedAt || run.createdAt
        };
      })
    ].filter((event) => event.occurredAt).sort((left, right) => new Date(right.occurredAt) - new Date(left.occurredAt)).slice(0, 8);
    const activity = recentEvents.length
      ? recentEvents.map((event) => `<li class="activity-item">
          <span class="activity-icon ${event.kind === "warning" ? "warning" : ""}">${icon(event.kind === "warning" ? "i-alert" : "i-check")}</span>
          <div><div class="activity-title">${escapeHTML(event.title)}</div><div class="activity-meta">${escapeHTML(event.detail)}</div></div>
          <span class="activity-time">${relativeTime(event.occurredAt)}</span>
        </li>`).join("")
      : `<li class="empty-state">${activitySourcesIncomplete
        ? "Task-run or audit activity is partial or unavailable for this site."
        : "The API returned no audit events or task runs for this site."}</li>`;
    const recentActivitySummary = activitySourcesIncomplete
      ? recentEvents.length
        ? `${plural(recentEvents.length, "recent returned event")} · activity sources partial`
        : "Activity sources partial or unavailable"
      : plural(recentEvents.length, `${sourceLabel} event`);
    const tenantDetail = tenantCollection.state === "complete"
      ? `Across ${plural(tenantCount, "tenant")}`
      : tenantCollection.state === "partial"
        ? `Across ${tenantCollection.label} tenants in partial inventory`
        : "Tenant count unavailable";
    const repairDetail = repairCollection.state === "complete"
      ? plural(scoped("repairs").length, "machine with health findings", "machines with health findings")
      : repairCollection.state === "partial"
        ? `${repairCollection.label} machines with health findings in partial inventory`
        : "Machine health finding count unavailable";

    const racks = racksForSite.length
      ? racksForSite.map((rack) => {
          return `<button class="rack" data-view="racks" aria-label="Open ${escapeHTML(rack.name)}">
            <div class="rack-label"><span>${escapeHTML(rack.name)}</span><span>${plural(rack.nodeCount, "machine")}</span></div>
            <div class="progress-track" aria-label="${rack.utilization}% of joined machines allocated"><div class="progress-fill" style="width:${Math.max(0, Math.min(100, rack.utilization || 0))}%"></div></div>
            <div class="rack-caption">${rack.utilization}% allocated · ${plural(rack.attention, "health finding")} · ${rack.unknownHealth || 0} unknown</div>
          </button>`;
        }).join("")
      : `<div class="empty-state">${rackCollection.state === "unavailable"
        ? "Rack inventory is unavailable for this site."
        : "The API returned no rack records for this site."}</div>`;

    const apiHealth = nicoWarnings.length ? "Degraded" : "Healthy";
    const kubernetesHealth = !kubernetesStatus.enabled
      ? "Disabled"
      : !kubernetesStatus.available
        ? "Unavailable"
        : !kubernetesStatus.complete || unhealthyComponents.length
          ? "Degraded"
          : !enabledComponents.length ? "No data" : "Healthy";
    const kubernetesDetail = !kubernetesStatus.enabled
      ? "Kubernetes status collection is disabled"
      : !kubernetesStatus.available
        ? "Kubernetes workload status could not be collected"
        : !enabledComponents.length
          ? `No workload resources returned${kubernetesStatus.complete ? "" : " · partial collection"}`
          : `${healthyComponents.length} healthy or complete · ${unhealthyComponents.length} need attention · ${restartCount === null ? "restart counts not returned" : `${restartCount} restarts`}${kubernetesStatus.complete ? "" : " · partial collection"}`;
    const operationsHealth = taskRunsUnavailable ? "Unavailable" : taskRunCollection.state === "partial" ? "Degraded" : !taskRuns.length ? "Idle" : failedRuns.length || unknownRuns.length ? "Degraded" : pausedRuns.length ? "Paused" : activeRuns.length ? "Running" : "Healthy";
    const operationsDetail = taskRunsUnavailable
      ? "Task-run collection unavailable"
      : taskRunCollection.state === "partial" ? `${taskRunCollection.label} task runs returned · later pages unavailable`
        : !taskRuns.length ? "API returned no task runs" : `${activeRuns.length} active · ${pausedRuns.length} paused · ${failedRuns.length} failed · ${unknownRuns.length} unknown`;
    return `${pageHeader("Site overview", `Operational health, capacity, allocation, and activity for <strong>${escapeHTML(site.name)}</strong>.`, "Register hardware")}
      <div class="lifecycle-strip">
        <article class="lifecycle-stage"><div class="lifecycle-stage-top"><span class="stage-label">NICo API</span>${statusBadge(apiHealth)}</div><div class="stage-title">Business-resource collections</div><div class="stage-detail">${nicoWarningDetail}</div></article>
        <article class="lifecycle-stage"><div class="lifecycle-stage-top"><span class="stage-label">Kubernetes</span>${statusBadge(kubernetesHealth)}</div><div class="stage-title">Platform service health</div><div class="stage-detail">${escapeHTML(kubernetesDetail)}</div></article>
        <article class="lifecycle-stage"><div class="lifecycle-stage-top"><span class="stage-label">Recent operations</span>${statusBadge(operationsHealth)}</div><div class="stage-title">Task and health activity</div><div class="stage-detail">${operationsDetail} · ${repairDetail}</div></article>
      </div>
      <div class="metric-grid">
        ${metric("Total machines", machineCollection.label, `${rackCollection.label} racks returned`, "", "i-server")}
        ${metric("Available", displayCount("machines", available.length), machines.length ? `${Math.round(available.length * 100 / machines.length)}% of returned fleet` : "No complete machine count", "success", "i-check")}
        ${metric("Allocated", displayCount("machines", allocated.length), tenantDetail, "", "i-users")}
        ${metric("Provisioning", displayCount("machines", provisioning.length), "Lifecycle work in progress", "warning", "i-refresh")}
        ${metric("Needs attention", displayCount("machines", attention.length), `${displayCount("machines", degradedHealth.length)} degraded · ${displayCount("machines", unknownHealth.length)} health unknown`, "danger", "i-alert")}
      </div>
      <div class="overview-grid">
        ${panel("Fleet health", `${machineCollection.label} returned machines · ${rackCollection.label} returned racks`, `<div class="rack-map">${racks}</div><div class="health-legend"><span class="legend-item"><span class="legend-dot"></span>Allocated</span><span class="legend-item"><span class="legend-dot available"></span>Not allocated</span><span class="legend-item"><span class="legend-dot error"></span>Attention</span></div>`, `<button class="text-link" data-view="machines">View machines</button>`)}
        ${panel("Recent activity", recentActivitySummary, `<ul class="activity-list">${activity}</ul>`, `<button class="text-link" data-view="operations">View operations</button>`)}
      </div>`;
  }

  function renderSites() {
    const selectedSite = activeSite();
    const siteCards = data.sites.map((site) => {
      const machineCollection = collectionDisplayState(data.loadWarnings, "machines", site.machineStats.total, site.id);
      return `<button class="resource-card" ${detailAttributes("site", site.id)}>
        <div class="resource-card-top"><h2>${escapeHTML(site.name)}</h2>${statusBadge(site.status)}</div>
        <p>${escapeHTML(site.description)} · ${escapeHTML(site.location.city)}, ${escapeHTML(site.location.region)}</p>
        <div class="summary-list">
          <div class="summary-row"><span>Machines returned</span><strong>${machineCollection.label}</strong></div>
          <div class="summary-row"><span>Ready / allocated</span><strong>${collectionDisplayState(data.loadWarnings, "machines", site.machineStats.ready, site.id).label} / ${collectionDisplayState(data.loadWarnings, "machines", site.machineStats.allocated, site.id).label}</strong></div>
          <div class="summary-row"><span>Connection</span><strong>${site.isOnline === true ? "Online" : site.isOnline === false ? "Offline" : "Not returned"}</strong></div>
          <div class="summary-row"><span>Site agent</span><strong>${site.agentVersion === "—" ? "Not returned" : `v${escapeHTML(site.agentVersion)}`}</strong></div>
        </div>
      </button>`;
    }).join("");
    const siteMachines = scoped("machines");
    const siteRacks = scoped("racks");
    const siteRuns = scoped("taskRuns");
    const summary = `<div class="panel-body summary-list" style="margin-top:0">
      <div class="summary-row"><span>Site ID</span><strong class="mono">${escapeHTML(selectedSite.id || "—")}</strong></div>
      <div class="summary-row"><span>Machines returned</span><strong>${displayCount("machines", siteMachines.length)}</strong></div>
      <div class="summary-row"><span>Racks returned</span><strong>${displayCount("racks", siteRacks.length)}</strong></div>
      <div class="summary-row"><span>Allocated machines</span><strong>${displayCount("machines", siteMachines.filter((machine) => machine.allocationStatus === "Allocated").length)}</strong></div>
      <div class="summary-row"><span>Health findings</span><strong>${displayCount("machines", siteMachines.filter((machine) => machine.health.status === "Degraded").length)}</strong></div>
      <div class="summary-row"><span>Health unknown</span><strong>${displayCount("machines", siteMachines.filter((machine) => machine.health.status === "Unknown").length)}</strong></div>
      <div class="summary-row"><span>Task runs returned</span><strong>${displayCount("taskRuns", siteRuns.length)}</strong></div>
      <div class="summary-row"><span>Connection</span><strong>${selectedSite.isOnline === true ? "Online" : selectedSite.isOnline === false ? "Offline" : "Not returned"}</strong></div>
      <div class="summary-row"><span>Native networking</span><strong>${capabilityLabel(selectedSite.capabilities.nativeNetworking)}</strong></div>
      <div class="summary-row"><span>Network security groups</span><strong>${capabilityLabel(selectedSite.capabilities.networkSecurityGroup)}</strong></div>
      <div class="summary-row"><span>NVLink partitions</span><strong>${capabilityLabel(selectedSite.capabilities.nvLinkPartition)}</strong></div>
      <div class="summary-row"><span>Flow</span><strong>${capabilityLabel(selectedSite.capabilities.flow)}</strong></div>
      <div class="summary-row"><span>Image-based operating systems</span><strong>${capabilityLabel(selectedSite.capabilities.imageBasedOperatingSystem)}</strong></div>
      <div class="summary-row"><span>Site agent</span><strong>${escapeHTML(selectedSite.agentVersion)}</strong></div>
    </div>`;

    return `${pageHeader("Sites", "Bring sites from initial registration through discovered, validated, tenant-ready infrastructure.", "Onboard site")}
      <div class="content-grid">
        <div class="resource-grid">${siteCards || `<div class="empty-state">${emptyCollectionMessage("sites", `The API returned no ${sourceLabel} site records.`, "The site collection is unavailable.", "")}</div>`}</div>
        ${panel(selectedSite.name, "Selected site inventory", summary, `<button class="text-link" data-view="overview">Open overview</button>`)}
      </div>
      <div class="action-note"><strong>Scope:</strong> choose the active site in the sidebar to reconcile its machine, rack, allocation, and task-run counts.</div>`;
  }

  function filteredMachines() {
    const query = state.machineQuery.trim().toLowerCase();
    return scoped("machines").filter((machine) => {
      const statusMatch = state.machineStatus === "all" || machine.status === state.machineStatus;
      const text = [machine.controllerMachineId, machine.controllerMachineType, machine.hwSkuDeviceType, machine.id, machine.instanceId, machine.tenantId, machine.metadata.serialNumber, machine.metadata.bmcIp, instanceTypeName(machine.instanceTypeId), tenantName(machine.tenantId), machine.placementInRack.rackName].join(" ").toLowerCase();
      return statusMatch && (!query || text.includes(query));
    });
  }

  function renderMachines() {
    const siteMachines = scoped("machines");
    const machineCollection = displayState("machines", siteMachines.length);
    const degradedHealth = siteMachines.filter((machine) => machine.health.status === "Degraded");
    const unknownHealth = siteMachines.filter((machine) => machine.health.status === "Unknown");
    const matchingMachines = filteredMachines();
    const pageCount = Math.max(1, Math.ceil(matchingMachines.length / state.machinePageSize));
    state.machinePage = Math.min(Math.max(1, state.machinePage), pageCount);
    const pageStart = (state.machinePage - 1) * state.machinePageSize;
    const machines = matchingMachines.slice(pageStart, pageStart + state.machinePageSize);
    const columnDefinitions = [
      { id: "machine", label: "Machine", render: (machine) => `<a class="machine-deep-link" href="#machines/${encodeURIComponent(machine.id)}">${resourceTitle(machine.controllerMachineId, machine.metadata.serialNumber)}</a>` },
      { id: "status", label: "Lifecycle / allocation", render: (machine) => `<div class="table-primary">${statusBadge(machine.status)}</div><div class="table-secondary">${statusBadge(machine.allocationStatus)}</div>` },
      { id: "typeHealth", label: "Hardware / health", render: (machine) => {
        const hardwareType = [machine.hwSkuDeviceType, machine.controllerMachineType].filter(Boolean).join(" · ") || "Not returned";
        return resourceTitle(hardwareType, `${instanceTypeName(machine.instanceTypeId)} · ${machine.health.status}`);
      } },
      { id: "tenantInstance", label: "Tenant / instance", render: (machine) => resourceTitle(tenantName(machine.tenantId), machine.instanceId || (machine.allocationStatus === "Allocated" ? "Assigned · ID unavailable" : "Unallocated")) },
      { id: "placement", label: "Rack / unit", render: (machine) => `${escapeHTML(machine.placementInRack.rackName)} / ${escapeHTML(machine.placementInRack.rackUnit)}` },
      { id: "bmc", label: "BMC IP", render: (machine) => `<span class="mono">${escapeHTML(machine.metadata.bmcIp)}</span>` },
      { id: "lastSeen", label: "Health observed", render: (machine) => relativeTime(machine.lastSeenAt) }
    ];
    const visibleColumns = columnDefinitions.filter((column) => state.machineColumns.has(column.id));
    const rows = machines.map((machine) => ({
      attrs: detailAttributes("machine", machine.id),
      cells: visibleColumns.map((column) => column.render(machine))
    }));

    const statuses = [...new Set(siteMachines.map((machine) => machine.status).filter(Boolean))].sort();
    const columnControl = `<details class="column-control"><summary class="button">${icon("i-settings")}Columns</summary><div class="column-menu">${columnDefinitions.map((column) => `<label><input type="checkbox" data-machine-column="${column.id}" ${state.machineColumns.has(column.id) ? "checked" : ""}/> ${escapeHTML(column.label)}</label>`).join("")}</div></details>`;
    const toolbar = `<div class="table-toolbar"><div class="filter-row"><label class="input-wrap">${icon("i-search")}<input id="machine-search-v2" class="input" value="${escapeHTML(state.machineQuery)}" placeholder="Filter machines, tenants, instances, racks, or IDs" /></label><select id="machine-status-v2" class="select" aria-label="Filter machine status"><option value="all">All statuses</option>${statuses.map((status) => `<option value="${escapeHTML(status)}" ${state.machineStatus === status ? "selected" : ""}>${escapeHTML(status)}</option>`).join("")}</select></div>${columnControl}</div>`;
    const pageNumbers = [...new Set([1, state.machinePage - 1, state.machinePage, state.machinePage + 1, pageCount].filter((page) => page >= 1 && page <= pageCount))].sort((left, right) => left - right);
    let previousPage = 0;
    const pageButtons = pageNumbers.map((page) => {
      const gap = previousPage && page - previousPage > 1 ? `<span aria-hidden="true">…</span>` : "";
      previousPage = page;
      return `${gap}<button class="page-button ${page === state.machinePage ? "active" : ""}" data-machine-page="${page}" aria-label="Machine page ${page}" ${page === state.machinePage ? "aria-current=\"page\"" : ""}>${page}</button>`;
    }).join("");
    const firstShown = matchingMachines.length ? pageStart + 1 : 0;
    const lastShown = Math.min(pageStart + machines.length, matchingMachines.length);
    const footer = `<div class="table-footer"><span>Showing ${firstShown}–${lastShown} of ${matchingMachines.length} matching returned machines (${machineCollection.label} site records returned)</span><div class="pagination"><label>Rows <select id="machine-page-size" class="select" aria-label="Machines per page">${[25, 50, 100].map((size) => `<option value="${size}" ${size === state.machinePageSize ? "selected" : ""}>${size}</option>`).join("")}</select></label><button class="page-button" data-machine-page="${state.machinePage - 1}" aria-label="Previous machine page" ${state.machinePage === 1 ? "disabled" : ""}>‹</button>${pageButtons}<button class="page-button" data-machine-page="${state.machinePage + 1}" aria-label="Next machine page" ${state.machinePage === pageCount ? "disabled" : ""}>›</button></div></div>`;

    return `${pageHeader("Infrastructure", "Search and inspect physical machines, health, placement, tenant attachment, DPU readiness, firmware, and attestation.", "Register hardware")}
      <div class="metric-grid">
        ${metric("Machines", machineCollection.label, `Selected site: ${escapeHTML(activeSite().name)}`, "", "i-server")}
        ${metric("Available", displayCount("machines", siteMachines.filter(isMachineAvailable).length), "Usable and ready without an assignment", "success", "i-check")}
        ${metric("Allocated", displayCount("machines", siteMachines.filter((machine) => machine.allocationStatus === "Allocated").length), "Machine assignment present", "", "i-users")}
        ${metric("In lifecycle", displayCount("machines", siteMachines.filter((machine) => hasStatus(machine.status, ["pending", "provisioning", "configuring", "rebooting"])).length), "Provisioning or transition", "warning", "i-refresh")}
        ${metric("Needs attention", displayCount("machines", siteMachines.filter((machine) => machine.health.status !== "Healthy" || hasStatus(machine.status, ["error", "failed", "degraded", "notready", "not ready", "unavailable"])).length), `${displayCount("machines", degradedHealth.length)} degraded · ${displayCount("machines", unknownHealth.length)} health unknown`, "danger", "i-alert")}
      </div>
      ${panel("Machine inventory", `${matchingMachines.length} matching · ${machineCollection.label} ${sourceLabel} site records returned`, `${toolbar}${table(visibleColumns.map((column) => column.label), rows, "Machine inventory", machineCollection.state === "unavailable" ? "Machine inventory is unavailable for this site." : `No ${sourceLabel} machine records match the current scope and filters.`)}${footer}`, `<button class="text-link" data-view="racks">Open rack view</button>`)}`;
  }

  function renderRacks() {
    const racks = scoped("racks");
    const machines = scoped("machines");
    const rackCollection = displayState("racks", racks.length);
    const racksWithLifecycleStatus = racks.filter((rack) => rack.status && rack.status !== "Unknown");
    const rackLifecycleStatusComplete = racksWithLifecycleStatus.length === racks.length;
    const rackLifecycleValue = (status) => rackLifecycleStatusComplete
      ? displayCount("racks", racks.filter((rack) => rack.status === status).length)
      : "—";
    const rackLifecycleDetail = rackLifecycleStatusComplete
      ? "Rack lifecycle state returned by the rack API"
      : racksWithLifecycleStatus.length
        ? `${racksWithLifecycleStatus.length} of ${racks.length} rack lifecycle states returned`
        : "Rack lifecycle status not returned by the rack API";
    const rows = racks.map((rack) => ({
      attrs: detailAttributes("rack", rack.id),
      cells: [resourceTitle(rack.name, rack.id), statusBadge(rack.status), `${rack.nodeCount}`, `${rack.componentCount ?? "Not returned"}`, `${rack.utilization}%`, `${rack.attention}`, `${rack.unknownHealth || 0}`]
    }));
    const dpuCount = machines.reduce((sum, machine) => sum + machine.associatedDpuMachineIds.length, 0);
    return `${pageHeader("Racks & DPUs", "Operate rack-scale hardware, monitor DPU readiness, and stage validation, power, and firmware workflows.", "Start rack operation")}
      <div class="metric-grid">
        ${metric("Managed racks", rackCollection.label, `Selected site: ${escapeHTML(activeSite().name)}`, "", "i-rack")}
        ${metric("Associated DPUs", displayCount("machines", dpuCount), `From ${sourceLabel} machine relationships`, "success", "i-network")}
        ${metric("Ready racks", rackLifecycleValue("Ready"), rackLifecycleDetail, "success", "i-check")}
        ${metric("Validating", rackLifecycleValue("Validating"), rackLifecycleDetail, "warning", "i-refresh")}
        ${metric("Attention", displayCount("racks", racks.reduce((sum, rack) => sum + rack.attention, 0)), `${displayCount("racks", racks.reduce((sum, rack) => sum + (rack.unknownHealth || 0), 0))} machine health states unknown`, "danger", "i-alert")}
      </div>
      ${panel("Rack inventory", rackCollection.state === "partial" ? `${rackCollection.label} records returned · partial collection` : "Health and allocation", table(["Rack", "State", "Machines", "Components", "Allocated", "Health findings", "Health unknown"], rows, "Rack inventory", emptyCollectionMessage("racks", "The API returned no rack records for this site.", "Rack inventory is unavailable for this site.")), `<button class="text-link" data-view="operations">View task runs</button>`)}
      <div class="action-note"><strong>Guardrail:</strong> power, firmware, bring-up, and validation actions should launch a task run with explicit targets, progress, and failure details rather than acting silently.</div>`;
  }

  function renderTenants() {
    const siteAllocations = scoped("allocations");
    const siteInstances = scoped("instances");
    const siteInstanceTypes = scoped("instanceTypes");
    const tenantAccountCollection = displayState("tenantAccounts", data.tenantAccounts.length, "");
    const allocationCollection = displayState("allocations", siteAllocations.length);
    const accountRows = data.tenantAccounts.map((account) => {
      const allocations = siteAllocations.filter((allocation) => allocation.tenantId === account.tenantId);
      const instances = siteInstances.filter((instance) => instance.tenantId === account.tenantId);
      return {
        attrs: detailAttributes("tenant", account.id),
        cells: [resourceTitle(account.displayName, account.tenantOrg), statusBadge(account.status), displayCount("allocations", allocations.length), displayCount("instances", instances.length), escapeHTML(tenantCapabilitySummary(account)), relativeTime(account.createdAt)]
      };
    });
    const allocationRows = siteAllocations.map((allocation) => {
      const constraint = (allocation.allocationConstraints || [])[0] || {};
      const resource = constraint.resourceType === "InstanceType" ? instanceTypeName(constraint.resourceTypeId) : constraint.resourceTypeId || "—";
      return { attrs: detailAttributes("allocation", allocation.id), cells: [resourceTitle(allocation.name, allocation.id), escapeHTML(tenantName(allocation.tenantId)), statusBadge(allocation.status), escapeHTML(constraint.resourceType || "—"), escapeHTML(resource), escapeHTML(constraint.constraintValue ?? "—")] };
    });
    const capacityStat = (value) => Number.isFinite(value) ? escapeHTML(value) : "Not returned";
    const capacity = siteInstanceTypes.map((type) => {
      const stats = type.allocationStats || { source: "machine-derived", matchedMachines: 0, allocatedMachines: 0, unallocatedMachines: 0, collectionComplete: false };
      if (stats.source === "api") {
        const hasRatio = Number.isFinite(stats.total) && Number.isFinite(stats.assigned) && stats.assigned > 0;
        const percent = hasRatio ? Math.max(0, Math.min(100, Math.round((stats.total / stats.assigned) * 100))) : 0;
        return `<div class="capacity-bar">
          <span class="capacity-name">${escapeHTML(type.name)}<span class="capacity-source">NICo API <span class="mono">allocationStats</span></span></span>
          <div class="progress-track${hasRatio ? "" : " capacity-progress-unavailable"}" aria-label="${hasRatio ? `${percent}% of assigned machines allocated to tenants` : "Allocated-to-assigned ratio not returned"}">${hasRatio ? `<div class="progress-fill" style="width:${percent}%"></div>` : ""}</div>
          <span class="capacity-value">Allocated to tenants ${capacityStat(stats.total)} / assigned to type ${capacityStat(stats.assigned)}</span>
          <span class="capacity-detail">In use: ${capacityStat(stats.used)} · unused: ${capacityStat(stats.unused)} · unused and Ready: ${capacityStat(stats.unusedUsable)} · maximum allocatable to one tenant: ${capacityStat(stats.maxAllocatable)}</span>
        </div>`;
      }
      const hasRatio = Number.isFinite(stats.allocatedMachines) && Number.isFinite(stats.matchedMachines) && stats.matchedMachines > 0;
      const percent = hasRatio ? Math.max(0, Math.min(100, Math.round((stats.allocatedMachines / stats.matchedMachines) * 100))) : 0;
      return `<div class="capacity-bar">
        <span class="capacity-name">${escapeHTML(type.name)}<span class="capacity-source">Machine-derived fallback · API <span class="mono">allocationStats</span> absent</span></span>
        <div class="progress-track${hasRatio ? "" : " capacity-progress-unavailable"}" aria-label="${hasRatio ? `${percent}% of matched machines allocated to tenants` : "No matched machines returned"}">${hasRatio ? `<div class="progress-fill" style="width:${percent}%"></div>` : ""}</div>
        <span class="capacity-value">Allocated to tenants ${capacityStat(stats.allocatedMachines)} / assigned to type ${capacityStat(stats.matchedMachines)}</span>
        <span class="capacity-detail">Returned-machine counts, not API capacity · unallocated machines: ${capacityStat(stats.unallocatedMachines)} · machine collection ${stats.collectionComplete ? "complete" : "partial or unavailable"}</span>
      </div>`;
    }).join("") || `<div class="empty-state">${emptyCollectionMessage("instanceTypes", "The API returned no instance types for this site.", "Instance-type capacity is unavailable for this site.")}</div>`;

    return `${pageHeader("Tenants & capacity", "Establish provider-to-tenant relationships and grant site-scoped compute and network capacity.", "Onboard tenant")}
      <div class="content-grid">
        ${panel("Tenant accounts", collectionSummary(tenantAccountCollection, `${tenantAccountCollection.label} provider-visible organizations returned`), table(["Tenant", "State", "Site allocations", "Site instances", "Targeted creation", "Created"], accountRows, "Tenant accounts", emptyCollectionMessage("tenantAccounts", "The API returned no tenant accounts.", "Tenant-account inventory is unavailable.", "")), `<button class="text-link" data-demo-action="Create tenant account invitation">Invite tenant</button>`)}
        ${panel("Instance-type capacity", "API fields by name; returned-machine assignment counts only when API stats are absent", `<div class="panel-body">${capacity}</div>`, `<button class="text-link" data-demo-action="Review instance types">Instance types</button>`)}
      </div>
      ${panel("Allocations", collectionSummary(allocationCollection, `${allocationCollection.label} provider-managed reservations returned`), table(["Allocation", "Tenant", "State", "Resource type", "Resource", "Reserved"], allocationRows, "Allocations", emptyCollectionMessage("allocations", "The API returned no allocations for this site.", "Allocation inventory is unavailable for this site.")), `<button class="text-link" data-demo-action="Create allocation">Create allocation</button>`)}
      <div class="action-note"><strong>Required order:</strong> establish the tenant account, discover available site resources, create compute and network allocations, then verify each allocation reaches <span class="mono">Registered</span>.</div>`;
  }

  function renderInstances() {
    const instances = scoped("instances");
    const instanceCollection = displayState("instances", instances.length);
    const rows = instances.map((instance) => {
      const machine = byId("machines", instance.machineId);
      return {
        attrs: detailAttributes("instance", instance.id),
        cells: [resourceTitle(instance.name, instance.id), statusBadge(instance.status), escapeHTML(tenantName(instance.tenantId)), escapeHTML(instanceTypeName(instance.instanceTypeId)), escapeHTML(vpcName(instance.vpcId)), escapeHTML(osName(instance.operatingSystemId)), resourceTitle(machine?.controllerMachineId || instance.machineId || "Not returned", instance.interfaces[0]?.address || "Not returned")]
      };
    });
    const canonicalStates = ["Pending", "Provisioning", "Ready", "BootCompleted", "Configuring", "Rebooting", "Error"];
    const returnedStates = [...new Set(instances.map((instance) => instance.status).filter(Boolean))];
    const states = [...canonicalStates, ...returnedStates.filter((status) => !canonicalStates.includes(status))];
    const stateCounts = states.map((status) => `<div class="summary-row"><span>${status}</span><strong>${displayCount("instances", instances.filter((instance) => instance.status === status).length)}</strong></div>`).join("");
    return `${pageHeader("Instances", "Provision tenant bare-metal workloads and track OS, network, security, and lifecycle convergence.", "Launch instance")}
      <div class="content-grid">
        ${panel("Active instances", collectionSummary(instanceCollection, `${instanceCollection.label} ${sourceLabel} records returned for ${escapeHTML(activeSite().name)}`), table(["Instance", "State", "Tenant", "Instance type", "VPC", "Operating system", "Machine / IP"], rows, "Instance inventory", emptyCollectionMessage("instances", "The API returned no instance records for this site.", "Instance inventory is unavailable for this site.")), `<button class="text-link" data-demo-action="Batch launch instances">Batch launch</button>`)}
        ${panel("Lifecycle states", "Selected site", `<div class="panel-body summary-list" style="margin-top:0">${stateCounts}</div>`)}
      </div>
      <div class="lifecycle-strip">
        <article class="lifecycle-stage"><span class="stage-label">1 · Capacity</span><div class="stage-title">Select allocation</div><div class="stage-detail">Choose a site-valid instance type or an explicitly targeted machine.</div></article>
        <article class="lifecycle-stage"><span class="stage-label">2 · Networking</span><div class="stage-title">Attach VPC and interfaces</div><div class="stage-detail">Resolve prefixes, Ethernet, InfiniBand, NVLink, and security policy.</div></article>
        <article class="lifecycle-stage"><span class="stage-label">3 · Provision</span><div class="stage-title">Boot and converge</div><div class="stage-detail">Install the OS, apply isolation and wait for Ready or BootCompleted.</div></article>
      </div>`;
  }

  function renderNetwork() {
    const vpcs = scoped("vpcs");
    const siteSubnets = scoped("subnets");
    const siteInstances = scoped("instances");
    const vpcCollection = displayState("vpcs", vpcs.length);
    const subnetCollection = displayState("subnets", siteSubnets.length);
    const vpcCards = vpcs.map((vpc) => {
      const subnets = siteSubnets.filter((subnet) => subnet.vpcId === vpc.id);
      const instances = siteInstances.filter((instance) => instance.vpcId === vpc.id);
      return `<button class="resource-card" ${detailAttributes("vpc", vpc.id)}><div class="resource-card-top"><h2>${escapeHTML(vpc.name)}</h2>${statusBadge(vpc.status)}</div><p>${escapeHTML(tenantName(vpc.tenantId))} · ${escapeHTML(vpc.routingProfile)} routing</p><div class="summary-list"><div class="summary-row"><span>Subnets</span><strong>${displayCount("subnets", subnets.length)}</strong></div><div class="summary-row"><span>Instances</span><strong>${displayCount("instances", instances.length)}</strong></div><div class="summary-row"><span>NVLink partition</span><strong>${vpc.nvLinkLogicalPartitionId ? "Attached" : "None"}</strong></div></div></button>`;
    }).join("");
    const subnetRows = siteSubnets.map((subnet) => ({ attrs: detailAttributes("subnet", subnet.id), cells: [resourceTitle(subnet.name, subnet.id), escapeHTML(vpcName(subnet.vpcId)), `<span class="mono">${escapeHTML(subnet.prefix)}</span>`, statusBadge(subnet.status), displayCount("instances", siteInstances.filter((instance) => instance.interfaces.some((iface) => iface.subnetId === subnet.id)).length)] }));
    return `${pageHeader("Network", "Build tenant connectivity from allocated IP space through VPCs, prefixes, interfaces, security, and managed fabrics.", "Create VPC")}
      <div class="resource-grid" style="margin-bottom:18px">${vpcCards || `<div class="empty-state">${emptyCollectionMessage("vpcs", "The API returned no VPC records for this site.", "VPC inventory is unavailable for this site.")}</div>`}</div>
      <div class="content-grid">
        ${panel("Subnets and prefixes", subnetCollection.state === "partial" ? `${subnetCollection.label} records returned · partial collection` : "VPC-scoped address space", table(["Subnet", "VPC", "Prefix", "State", "Instances"], subnetRows, "Subnets and prefixes", emptyCollectionMessage("subnets", "The API returned no subnet records for this site.", "Subnet inventory is unavailable for this site.")), `<button class="text-link" data-demo-action="Create subnet">Create subnet</button>`)}
        ${panel("Network inventory", "Selected site", `<div class="panel-body summary-list" style="margin-top:0"><div class="summary-row"><span>VPCs returned</span><strong>${vpcCollection.label}</strong></div><div class="summary-row"><span>Subnets returned</span><strong>${subnetCollection.label}</strong></div><div class="summary-row"><span>Attached instances</span><strong>${displayCount("instances", siteInstances.filter((instance) => instance.vpcId).length)}</strong></div><div class="summary-row"><span>NVLink partitions referenced</span><strong>${displayCount("vpcs", vpcs.filter((vpc) => vpc.nvLinkLogicalPartitionId).length)}</strong></div><div class="summary-row"><span>Security groups referenced</span><strong>${displayCount("vpcs", vpcs.filter((vpc) => vpc.networkSecurityGroupId).length)}</strong></div></div>`)}
      </div>`;
  }

  function renderOperations() {
    const taskRuns = scoped("taskRuns");
    const repairs = scoped("repairs");
    const activity = scoped("activity");
    const machines = scoped("machines");
    const taskRunCollection = displayState("taskRuns", taskRuns.length);
    const activityCollection = displayState("activity", activity.length);
    const machineCollection = displayState("machines", machines.length);
    const taskRows = taskRuns.map((run) => {
      const progress = taskProgress(run);
      const progressCell = progress === null
        ? '<span class="empty-value">Open task for detail stats</span>'
        : `<div class="progress-track" aria-label="${progress.percent}% processed"><div class="progress-fill" style="width:${progress.percent}%"></div></div>`;
      return { attrs: detailAttributes("task", run.id), cells: [resourceTitle(run.operationCode, run.id), statusBadge(run.status), progress ? `${progress.processedCount} / ${progress.targetCount}` : '<span class="empty-value">Detail required</span>', progressCell, escapeHTML(run.requestedBy || "Not returned"), relativeTime(run.startedAt)] };
    });
    const repairRows = repairs.map((repair) => ({ attrs: detailAttributes("repair", repair.id), cells: [resourceTitle(repair.summary || "No alert detail returned", repair.id), resourceTitle(byId("machines", repair.machineId)?.controllerMachineId || repair.machineId, repair.instanceId), statusBadge(repair.healthStatus || repair.status || "Unknown"), escapeHTML(repair.alertCount ?? "Not returned"), relativeTime(repair.observedAt || repair.openedAt)] }));
    const healthFindingsEmptyMessage = machineCollection.state === "unavailable"
      ? "Machine health findings are unavailable because machine inventory is unavailable."
      : machineCollection.state === "partial"
        ? "No health findings were present among returned machines; machine inventory is partial."
        : "No health findings were derived from returned machines.";
    const machineHealthCollectionSummary = machineCollection.state === "unavailable"
      ? "Machine inventory unavailable"
      : machineCollection.state === "partial"
        ? `${machineCollection.label} machine records returned · partial inventory`
        : `Derived from ${sourceLabel} machine health`;
    return `${pageHeader("Operations", "Monitor task runs, validations, firmware, credential rotations, repair cases, and operator activity.", "Start operation")}
      <div class="content-grid equal">
        ${panel("Task runs", taskRunCollection.state === "unavailable" ? "Collection unavailable" : `${taskRunCollection.label} records returned${taskRunCollection.state === "partial" ? " · partial collection" : ""}`, table(["Operation", "State", "Targets", "Progress", "Requested by", "Started"], taskRows, "Task runs", emptyCollectionMessage("taskRuns", "The API returned no task runs for this site.", "Task-run inventory is unavailable for this site.")), `<button class="text-link" data-demo-action="Create task run">New task run</button>`)}
        ${panel("Machine health findings", machineHealthCollectionSummary, table(["Finding", "Machine / instance", "Health", "Alerts", "Observed"], repairRows, "Machine health findings", healthFindingsEmptyMessage), `<button class="text-link" data-view="machines">View machines</button>`)}
      </div>
      ${panel("Audit activity", activityCollection.state === "unavailable" ? "Collection unavailable" : `${activityCollection.label} records returned${activityCollection.state === "partial" ? " · partial collection" : ""}`, `<ul class="activity-list">${activity.length ? activity.map((event) => `<li class="activity-item"><span class="activity-icon ${event.kind === "warning" ? "warning" : ""}">${icon(event.kind === "warning" ? "i-alert" : "i-check")}</span><div><div class="activity-title">${escapeHTML(event.title)}</div><div class="activity-meta">${escapeHTML(event.detail)}</div></div><span class="activity-time">${relativeTime(event.occurredAt)}</span></li>`).join("") : `<li class="empty-state">${activityCollection.state === "unavailable" ? "Audit activity is unavailable for this site." : "The API returned no audit records for this site."}</li>`}</ul>`, `<button class="text-link" data-demo-action="Export audit events">Export</button>`)}`;
  }

  function filteredComponents() {
    const query = state.componentQuery.trim().toLowerCase();
    return data.kubernetesComponents.filter((component) => {
      const stateMatch = state.componentState === "all" || component.state === state.componentState;
      const namespaceMatch = state.componentNamespace === "all" || component.namespace === state.componentNamespace;
      const text = [component.name, component.plane, component.namespace, component.kind, component.version, component.lastEvent].join(" ").toLowerCase();
      return stateMatch && namespaceMatch && (!query || text.includes(query));
    });
  }

  function renderPlatform() {
    const components = filteredComponents();
    const enabled = data.kubernetesComponents.filter((component) => component.state !== "Disabled");
    const healthy = enabled.filter((component) => ["Healthy", "Completed"].includes(component.state));
    const attention = enabled.filter((component) => ["Degraded", "Progressing"].includes(component.state));
    const namespaces = [...new Set(data.kubernetesComponents.map((component) => component.namespace))].sort();
    const planes = [...new Set(data.kubernetesComponents.map((component) => component.plane))];

    const planeCards = planes.map((plane) => {
      const members = data.kubernetesComponents.filter((component) => component.plane === plane);
      const unhealthy = members.filter((component) => ["Degraded", "Progressing"].includes(component.state)).length;
      const disabled = members.filter((component) => component.state === "Disabled").length;
      const ready = members.filter((component) => ["Healthy", "Completed"].includes(component.state)).length;
      const planeState = unhealthy
        ? `<span class="badge danger">${unhealthy} attention</span>`
        : ready ? statusBadge("Healthy") : disabled ? statusBadge("Disabled") : statusBadge("No data");
      return `<article class="resource-card">
        <div class="resource-card-top"><h3>${escapeHTML(plane)}</h3>${planeState}</div>
        <p>${members.length} Kubernetes resources represented</p>
        <div class="summary-list">
          <div class="summary-row"><span>Healthy / complete</span><strong>${ready}</strong></div>
          <div class="summary-row"><span>Needs attention</span><strong>${unhealthy}</strong></div>
          <div class="summary-row"><span>Disabled</span><strong>${disabled}</strong></div>
        </div>
      </article>`;
    }).join("");

    const rows = components.map((component) => ({
      attrs: detailAttributes("component", component.id),
      cells: [
        resourceTitle(component.name, component.plane),
        `<span class="mono">${escapeHTML(component.namespace)}</span>`,
        escapeHTML(component.kind),
        component.state === "Disabled" ? "—" : component.kind === "Job" ? "Complete" : `${component.ready} / ${component.desired}`,
        statusBadge(component.state),
        component.restarts === null ? "Not returned" : component.restarts ? `<span class="text-destructive">${component.restarts}</span>` : "0",
        resourceTitle(component.version, component.age),
        escapeHTML(component.lastEvent)
      ]
    }));

    const toolbar = `<div class="table-toolbar"><div class="filter-row">
      <label class="input-wrap">${icon("i-search")}<input id="component-search" class="input" value="${escapeHTML(state.componentQuery)}" placeholder="Filter components" /></label>
      <select id="component-state" class="select" aria-label="Filter component state"><option value="all">All states</option>${["Healthy", "Progressing", "Degraded", "Completed", "Disabled"].map((value) => `<option ${state.componentState === value ? "selected" : ""}>${value}</option>`).join("")}</select>
      <select id="component-namespace" class="select" aria-label="Filter namespace"><option value="all">All namespaces</option>${namespaces.map((namespace) => `<option ${state.componentNamespace === namespace ? "selected" : ""}>${escapeHTML(namespace)}</option>`).join("")}</select>
    </div><button class="button" data-refresh>${icon("i-refresh")}Refresh status</button></div>`;

    const platformSummary = !kubernetesStatus.enabled
      ? { warning: true, title: "Kubernetes status collection is disabled.", detail: "Enable the read-only Kubernetes status proxy to assess platform service health.", source: runtime.dataMode === "mock" ? "Mock fixture" : "Live collection disabled" }
      : !kubernetesStatus.available
        ? { warning: true, title: "Kubernetes workload status is unavailable.", detail: kubernetesStatus.error || "The read-only Kubernetes status request failed.", source: "Live collection unavailable" }
        : !kubernetesStatus.complete
          ? { warning: true, title: "Kubernetes workload status is partial.", detail: `${healthy.length} of ${enabled.length} returned workload resources are healthy or complete. ${kubernetesStatus.error}`, source: `${runtime.dataMode === "mock" ? "Mock fixture" : "Live cluster"} · partial collection` }
          : !enabled.length
            ? { warning: true, title: "No enabled workload resources were returned.", detail: "The Kubernetes collections succeeded but did not establish platform health.", source: `${runtime.dataMode === "mock" ? "Mock fixture" : "Live cluster"} · successful empty collection` }
            : { warning: attention.length > 0, title: attention.length ? `${attention.length} components need attention.` : "All enabled components are healthy or complete.", detail: `${healthy.length} of ${enabled.length} enabled workload resources are healthy or complete.`, source: `${runtime.dataMode === "mock" ? "Mock fixture" : "Live cluster"} · ${namespaces.length} namespaces` };
    const countValue = (value) => kubernetesStatus.available ? value : "—";
    const platformRestartCount = kubernetesStatus.podsAvailable === false || enabled.some((component) => component.restarts === null)
      ? null
      : enabled.reduce((sum, component) => sum + component.restarts, 0);

    return `${pageHeader("Kubernetes components", "Manage and inspect the Kubernetes workloads, operators, data services, networking, and lifecycle jobs that make up the NICo platform.", "")}
      <div class="notice ${platformSummary.warning ? "notice-warning" : ""}">${icon(platformSummary.warning ? "i-alert" : "i-check")}<span><strong>${escapeHTML(platformSummary.title)}</strong> ${escapeHTML(platformSummary.detail)}</span><span class="notice-time">${escapeHTML(platformSummary.source)}</span></div>
      <div class="metric-grid">
        ${metric("Enabled resources", countValue(enabled.length), kubernetesStatus.available ? `${data.kubernetesComponents.length - enabled.length} optional resources disabled` : "Status not available", "", "i-grid")}
        ${metric("Healthy / complete", countValue(healthy.length), "Ready workloads and finished jobs", "success", "i-check")}
        ${metric("Needs attention", countValue(attention.length), "Degraded or progressing", "danger", "i-alert")}
        ${metric("Pod restarts", countValue(platformRestartCount === null ? "—" : platformRestartCount), platformRestartCount === null ? "Pod collection not returned" : "Across represented workloads", "warning", "i-refresh")}
        ${metric("Namespaces", countValue(namespaces.length), "Core, REST, data, network, DPF", "", "i-network")}
      </div>
      <div class="resource-grid platform-plane-grid" style="margin-bottom:18px">${planeCards || '<div class="empty-state">No Kubernetes workload records are available.</div>'}</div>
      ${panel("Component inventory", `${components.length} matching resources`, `${toolbar}${table(["Component / plane", "Namespace", "Kind", "Ready", "State", "Restarts", "Version / age", "Last observation"], rows, "NICo Kubernetes component inventory")}`, `<button class="text-link" data-demo-action="Export Kubernetes state">Export state</button>`)}
      <div class="action-note"><strong>State model:</strong> readiness comes from Deployment, StatefulSet, DaemonSet, and Job status, with Pod data used for restart counts. Service reachability, certificates, secrets, Vault seal state, database availability, and DNS checks should be layered on top of workload readiness.</div>`;
  }

  function renderConfiguration() {
    const operatingSystems = scoped("operatingSystems");
    const sshKeyGroups = scoped("sshKeyGroups");
    const operatingSystemCollection = displayState("operatingSystems", operatingSystems.length);
    const sshKeyGroupCollection = displayState("sshKeyGroups", sshKeyGroups.length);
    const osRows = operatingSystems.map((os) => ({ attrs: detailAttributes("os", os.id), cells: [resourceTitle(os.name, os.id), statusBadge(os.status), escapeHTML(os.siteCount), `<span class="mono">${escapeHTML(os.ipxeTemplateId)}</span>`] }));
    const keyRows = sshKeyGroups.map((group) => ({ attrs: detailAttributes("ssh", group.id), cells: [resourceTitle(group.name, group.id), statusBadge(group.status), escapeHTML(group.keyCount), escapeHTML(group.siteCount)] }));
    return `${pageHeader("Configuration", "Manage the reusable artifacts and trust settings required by infrastructure and tenant workflows.", "Add configuration")}
      <div class="section-stack">
        ${panel("Operating systems and iPXE", collectionSummary(operatingSystemCollection), table(["Operating system", "State", "Sites", "iPXE template"], osRows, "Operating systems", emptyCollectionMessage("operatingSystems", "The API returned no operating-system records for this site.", "Operating-system inventory is unavailable for this site.")), `<button class="text-link" data-demo-action="Register operating system">Register OS</button>`)}
        <div class="content-grid equal">
          ${panel("SSH key groups", collectionSummary(sshKeyGroupCollection), table(["Key group", "State", "Keys", "Sites"], keyRows, "SSH key groups", emptyCollectionMessage("sshKeyGroups", "The API returned no SSH key-group records for this site.", "SSH key-group inventory is unavailable for this site.")), `<button class="text-link" data-demo-action="Create SSH key group">Create group</button>`)}
          ${panel("Credentials and identity", "Inventory unsupported by the NICo REST contract", '<div class="empty-state"><strong>Credential inventory is not exposed by this API.</strong><br/>NICo supports credential mutations and per-site rotation convergence status, but it does not provide a credential-list endpoint. No empty inventory or rotation action is inferred here.</div>')}
        </div>
      </div>`;
  }

  const renderers = {
    overview: renderOverview,
    platform: renderPlatform,
    sites: renderSites,
    machines: renderMachines,
    racks: renderRacks,
    tenants: renderTenants,
    instances: renderInstances,
    network: renderNetwork,
    operations: renderOperations,
    configuration: renderConfiguration
  };

  function routeFromHash() {
    const [view, encodedID] = window.location.hash.slice(1).split("/");
    let machineId = "";
    if (view === "machines" && encodedID) {
      try {
        machineId = decodeURIComponent(encodedID);
      } catch {
        machineId = "";
      }
    }
    return {
      view: renderers[view] ? view : "overview",
      machineId
    };
  }

  function renderCurrentView() {
    const route = routeFromHash();
    const routedMachine = route.machineId ? byId("machines", route.machineId) : null;
    if (routedMachine?.siteId) {
      state.activeSiteId = data.sites.some((site) => site.id === routedMachine.siteId) ? routedMachine.siteId : allSitesScope;
    }
    renderNavigation();
    const renderer = renderers[state.view] || renderOverview;
    document.getElementById("main-content").innerHTML = `<section class="page active">${renderLoadWarning()}${renderer()}</section>`;
    bindPageEvents();
    if (route.view === "machines" && routedMachine && scoped("machines").includes(routedMachine)) {
      openDrawer("machine", route.machineId, { updateRoute: false });
    } else {
      closeDrawer({ updateRoute: false });
    }
  }

  function navigate(view) {
    if (!renderers[view]) return;
    state.view = view;
    if (window.location.hash !== `#${view}`) window.history.pushState(null, "", `#${view}`);
    renderCurrentView();
    document.getElementById("main-content").scrollTop = 0;
  }

  const taskDetailKey = (run) => `${run.siteId || ""}\u0000${run.id}`;

  function cancelTaskDetailRequest() {
    if (!taskDetailRequest) return;
    taskDetailGeneration += 1;
    taskDetailRequest.controller?.abort();
    taskDetailRequest.cancel();
    taskDetailRequest = null;
    if (taskDetailState.status === "loading") taskDetailState = { ...taskDetailState, status: "idle", promise: null };
  }

  function requestTaskDetail(run) {
    if (!run || hasCompleteTaskDetail(run) || typeof runtime.loadTaskRunDetail !== "function") return null;
    const key = taskDetailKey(run);
    if (!run.siteId) {
      taskDetailState = {
        key,
        status: "error",
        detail: null,
        error: { status: 0, message: "Task detail cannot be requested because the task run has no site ID" },
        promise: null
      };
      return null;
    }
    if (taskDetailState.key === key && taskDetailState.status !== "idle") return taskDetailState.promise;

    cancelTaskDetailRequest();
    const generation = ++taskDetailGeneration;
    const controller = typeof AbortController === "function" ? new AbortController() : null;
    const configuredTimeout = Number(runtime.taskDetailTimeoutMs);
    const timeoutMs = Number.isFinite(configuredTimeout) && configuredTimeout > 0 ? configuredTimeout : 15000;
    let timedOut = false;
    let timeoutId;
    const timeout = new Promise((unused, reject) => {
      timeoutId = setTimeout(() => {
        timedOut = true;
        controller?.abort();
        reject(new Error(`Task detail request timed out after ${timeoutMs}ms`));
      }, timeoutMs);
    });
    let cancel;
    const cancellation = new Promise((resolve) => { cancel = resolve; });
    const request = Promise.resolve().then(() => runtime.loadTaskRunDetail(run.id, run.siteId, { signal: controller?.signal }));
    const promise = Promise.race([request, timeout, cancellation])
      .then((detail) => {
        if (generation !== taskDetailGeneration) return;
        if (!detail || typeof detail !== "object" || Array.isArray(detail)) {
          throw new Error("NICo API returned an invalid task detail payload");
        }
        if (detail.id !== run.id) throw new Error("NICo API returned task detail for a different task run");
        if (detail.siteId && detail.siteId !== run.siteId) throw new Error("NICo API returned task detail for a different site");
        taskDetailState = { key, status: "loaded", detail, error: null, promise: null };
      })
      .catch((error) => {
        if (generation !== taskDetailGeneration) return;
        taskDetailState = {
          key,
          status: "error",
          detail: null,
          error: timedOut ? { status: 0, message: `Task detail request timed out after ${timeoutMs}ms` } : structuredTaskDetailError(error),
          promise: null
        };
      })
      .then(() => {
        if (generation === taskDetailGeneration && activeDrawer?.kind === "task" && activeDrawer.id === run.id) renderDrawer("task", run.id);
      })
      .finally(() => {
        clearTimeout(timeoutId);
        if (generation === taskDetailGeneration) taskDetailRequest = null;
      });
    taskDetailState = { key, status: "loading", detail: null, error: null, promise };
    taskDetailRequest = { controller, timeoutId, generation, cancel };
    return promise;
  }

  function detailsFor(kind, id) {
    if (kind === "component") {
      const component = byId("kubernetesComponents", id);
      const workloadActions = ["Deployment", "StatefulSet", "DaemonSet"].includes(component.kind)
        ? ["View pods", "View logs", "Restart rollout"]
        : component.state === "Disabled" ? ["Review values", "Enable component"] : ["View conditions", "View YAML"];
      return {
        eyebrow: "Kubernetes component",
        title: component.name,
        status: component.state,
        actions: workloadActions,
        sections: [
          ["Resource", [["Plane", component.plane], ["Namespace", component.namespace], ["Kind", component.kind], ["Version", component.version]]],
          ["Runtime state", [["Ready", component.state === "Disabled" ? "Not installed" : `${component.ready} / ${component.desired}`], ["Restarts", component.restarts === null ? "Not returned" : component.restarts], ["Age", component.age], ["Health", component.state]]],
          ["Last observation", [["Result", component.lastEvent], ["Source", "Read-only Kubernetes status API"], ["Environment", runtime.dataMode === "mock" ? "Explicit mock mode" : "Live cluster"]]]
        ]
      };
    }
    if (kind === "machine") {
      const machine = byId("machines", id);
      return {
        eyebrow: "Machine details",
        title: machine.controllerMachineId,
        status: machine.status,
        actions: ["Console", "Power", "Release for repair"],
        sections: [
          ["Identity & placement", [["Machine ID", machine.id], ["Serial number", machine.metadata.serialNumber], ["Controller machine type", machine.controllerMachineType || "Not returned"], ["Hardware SKU device type", machine.hwSkuDeviceType || "Not returned"], ["Instance type", instanceTypeName(machine.instanceTypeId)], ["Rack / unit", `${machine.placementInRack.rackName} / ${machine.placementInRack.rackUnit}`], ["BMC IP", machine.metadata.bmcIp], ["Power", machine.metadata.powerState]]],
          ["Tenant attachment", [["Tenant", tenantName(machine.tenantId)], ["Instance", machine.instanceId || (machine.allocationStatus === "Allocated" ? "Assigned · ID unavailable" : "Unallocated")], ["DPUs", machine.associatedDpuMachineIds.length], ["Health observed", relativeTime(machine.lastSeenAt)], ["Record updated", relativeTime(machine.updatedAt)]]],
          ["Health", [["Aggregate health", machine.health.status], ["Source", machine.health.source || "Not returned"], ["Observed", relativeTime(machine.health.observedAt)], ["Successful checks", machine.health.successes?.length ?? "Not returned"], ["Active alerts", machine.health.alertCount], ["Summary", machine.health.summary || "No alert detail returned"]]]
        ]
      };
    }
    if (kind === "instance") {
      const instance = byId("instances", id);
      const machine = byId("machines", instance.machineId);
      return { eyebrow: "Instance details", title: instance.name, status: instance.status, actions: ["Update", "Reboot", "Terminate"], sections: [
        ["Ownership & capacity", [["Instance ID", instance.id], ["Tenant", tenantName(instance.tenantId)], ["Instance type", instanceTypeName(instance.instanceTypeId)], ["Machine", machine?.controllerMachineId || instance.machineId || "Not returned"]]],
        ["Network & OS", [["VPC", vpcName(instance.vpcId)], ["Address", instance.interfaces[0]?.address || "Not returned"], ["Operating system", osName(instance.operatingSystemId)], ["Created", relativeTime(instance.createdAt)]]],
        ["Lifecycle", [["Current state", instance.status]]]
      ] };
    }
    if (kind === "site") {
      const site = byId("sites", id);
      return { eyebrow: "Site details", title: site.name, status: site.status, actions: ["Review readiness", "Edit configuration"], sections: [
        ["Identity", [["Site ID", site.id], ["Provider", site.infrastructureProviderId], ["Location", `${site.location.city}, ${site.location.region}`], ["Site agent", `v${site.agentVersion}`]]],
        ["Capabilities", [["Connection", site.isOnline === true ? "Online" : site.isOnline === false ? "Offline" : "Not returned"], ["Native networking", capabilityLabel(site.capabilities.nativeNetworking)], ["Network security groups", capabilityLabel(site.capabilities.networkSecurityGroup)], ["NVLink partition", capabilityLabel(site.capabilities.nvLinkPartition)], ["Flow", capabilityLabel(site.capabilities.flow)], ["Image-based operating systems", capabilityLabel(site.capabilities.imageBasedOperatingSystem)], ["Last seen", relativeTime(site.lastSeenAt)], ["Record updated", relativeTime(site.updatedAt)]]]
      ] };
    }
    if (kind === "tenant") {
      const tenant = byId("tenantAccounts", id);
      return { eyebrow: "Tenant account", title: tenant.displayName, status: tenant.status, actions: ["Create allocation", "Review access"], sections: [
        ["Relationship", [["Tenant organization", tenant.tenantOrg], ["Tenant ID", tenant.tenantId], ["Account ID", tenant.id], ["Targeted creation", tenantCapabilitySummary(tenant)], ["Site IDs", tenant.siteCapabilities.join(", ") || "Not returned"]]],
        ["Selected-site usage", [["Allocations", displayCount("allocations", scoped("allocations").filter((allocation) => allocation.tenantId === tenant.tenantId).length)], ["Instances", displayCount("instances", scoped("instances").filter((instance) => instance.tenantId === tenant.tenantId).length)], ["VPCs", displayCount("vpcs", scoped("vpcs").filter((vpc) => vpc.tenantId === tenant.tenantId).length)], ["Created", relativeTime(tenant.createdAt)]]]
      ] };
    }
    if (kind === "task") {
      const run = byId("taskRuns", id);
      const detailState = hasCompleteTaskDetail(run)
        ? { status: "loaded", detail: run }
        : taskDetailState.key === taskDetailKey(run) ? taskDetailState : null;
      const detailRun = detailState?.detail ? { ...run, ...detailState.detail } : run;
      if (detailState?.detail) {
        ["id", "siteId", "operationCode", "operationType", "status", "statusReason", "statusMessage", "totalPhases", "startedAt", "finishedAt", "requestedBy", "stats"].forEach((field) => {
          if (detailState.detail[field] === undefined || detailState.detail[field] === null || detailState.detail[field] === "") detailRun[field] = run[field];
        });
        if (detailState.detail.status === "Unknown" && run.status) detailRun.status = run.status;
        if (detailState.detail.operationCode === "Operation" && run.operationCode) detailRun.operationCode = run.operationCode;
      }
      const progress = taskProgress(detailRun);
      let statsFields;
      if (progress) {
        statsFields = [["Selected targets", progress.targetCount], ["Processed targets", progress.processedCount], ["Completed", progress.completedCount], ["Failed", progress.failedCount], ["Terminated", progress.terminatedCount], ["Skipped", progress.skippedCount], ["Current phase index", detailRun.stats?.currentPhase?.phaseIndex ?? "Not returned"]];
      } else if (detailState?.status === "loading") {
        statsFields = [["Detail statistics", "Loading from the task-run detail API"]];
      } else if (detailState?.status === "error") {
        statsFields = [["Detail statistics", "Unavailable"], ["Request status", detailState.error.status ? `HTTP ${detailState.error.status}` : "Request failed"], ["Reason", detailState.error.message]];
      } else if (detailState?.status === "loaded") {
        statsFields = [["Detail statistics", "The detail response did not include stats"]];
      } else {
        statsFields = [["Detail statistics", typeof runtime.loadTaskRunDetail === "function" ? "Open this task to request detail stats" : "Not collected in this data mode"]];
      }
      return { eyebrow: "Task run", title: detailRun.operationCode, status: detailRun.status, actions: detailRun.status === "Running" ? ["Pause", "Cancel"] : ["View report", "Retry"], sections: [
        ["Execution", [["Run ID", detailRun.id], ["Operation type", detailRun.operationType || "Not returned"], ["Total phases", detailRun.totalPhases ?? "Not returned"], ...statsFields]],
        ["Lifecycle", [["Status reason", detailRun.statusReason || "Not returned"], ["Status message", detailRun.statusMessage || "Not returned"], ["Requested by", detailRun.requestedBy || "Not returned"], ["Started", relativeTime(detailRun.startedAt)], ["Finished", relativeTime(detailRun.finishedAt)]]]
      ] };
    }

    if (kind === "os") {
      const os = byId("operatingSystems", id);
      return { eyebrow: "Operating system", title: os.name, status: os.status, actions: ["Review associations"], sections: [
        ["Safe summary", [["Operating system ID", os.id], ["Description", os.description || "Not returned"], ["Type", os.type], ["Active", os.isActive === null ? "Not returned" : os.isActive ? "Yes" : "No"], ["iPXE template", os.ipxeTemplateId]]],
        ["Scope", [["Site IDs", os.siteIds.join(", ") || "Not returned"], ["Created", relativeTime(os.createdAt)], ["Record updated", relativeTime(os.updatedAt)]]]
      ] };
    }

    const collections = { rack: "racks", allocation: "allocations", vpc: "vpcs", subnet: "subnets", repair: "repairs", ssh: "sshKeyGroups", credential: "credentials" };
    const item = byId(collections[kind], id);
    const title = item.name || item.summary || item.kind || item.id;
    const safeFields = ["id", "name", "summary", "kind", "status", "siteId", "tenantId", "machineId", "instanceId", "prefix", "nodeCount", "componentCount", "utilization", "healthStatus", "alertCount", "keyCount", "siteCount"];
    const fields = safeFields.filter((key) => Object.prototype.hasOwnProperty.call(item, key)).map((key) => [key.replace(/([A-Z])/g, " $1"), item[key]]);
    return { eyebrow: `${kind} details`, title, status: item.status || "Unknown", actions: ["Review"], sections: [["Safe summary", fields]] };
  }

  function renderDrawer(kind, id) {
    const details = detailsFor(kind, id);
    if (!details) return;
    const sections = details.sections.map(([title, fields]) => `<section class="detail-section"><h3>${escapeHTML(title)}</h3><dl class="kv-grid">${fields.map(([label, value]) => `<div class="kv"><dt>${escapeHTML(label)}</dt><dd class="${String(value).includes("-") && String(value).length > 16 ? "mono" : ""}">${escapeHTML(value ?? "—")}</dd></div>`).join("")}</dl></section>`).join("");
    const drawer = document.getElementById("machine-drawer");
    drawer.innerHTML = `<div class="drawer-head"><div><div class="drawer-eyebrow">${escapeHTML(details.eyebrow)}</div><h2 class="drawer-title">${escapeHTML(details.title)}</h2></div><button class="close-button" id="drawer-close-v2" aria-label="Close details">${icon("i-close", "icon")}</button></div><div class="drawer-body"><div class="detail-status">${statusBadge(details.status)}<div class="detail-actions">${details.actions.map((action) => `<button class="button" data-demo-action="${escapeHTML(action)}">${escapeHTML(action)}</button>`).join("")}</div></div>${sections}</div>`;
    document.body.classList.add("drawer-open");
    drawer.setAttribute("aria-hidden", "false");
    document.getElementById("drawer-close-v2").addEventListener("click", closeDrawer);
    bindDemoActions(drawer);
  }

  function openDrawer(kind, id, options = {}) {
    const updateRoute = options.updateRoute !== false;
    if (kind === "machine" && updateRoute) {
      const target = `#machines/${encodeURIComponent(id)}`;
      if (window.location.hash !== target) {
        window.location.hash = target;
        return null;
      }
    }
    if (activeDrawer && (activeDrawer.kind !== kind || activeDrawer.id !== id)) cancelTaskDetailRequest();
    activeDrawer = { kind, id };
    const detailRequest = kind === "task" ? requestTaskDetail(byId("taskRuns", id)) : null;
    renderDrawer(kind, id);
    return detailRequest;
  }

  function closeDrawer(options = {}) {
    cancelTaskDetailRequest();
    activeDrawer = null;
    document.body.classList.remove("drawer-open");
    document.getElementById("machine-drawer").setAttribute("aria-hidden", "true");
    if (options.updateRoute !== false && window.location.hash.startsWith("#machines/")) {
      window.location.hash = "machines";
    }
  }

  let toastTimer;
  function showToast(action) {
    const toast = document.getElementById("nico-toast");
    const explanation = runtime.dataMode === "mock"
      ? "Mock mode: the action is represented but no infrastructure is changed."
      : "Live read-only incubation mode: no mutation was sent. Hardware mutations must be implemented through the NICo API client.";
    toast.innerHTML = `<strong>${escapeHTML(action)}</strong><br/><span class="empty-value">${escapeHTML(explanation)}</span>`;
    toast.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { toast.hidden = true; }, 3200);
  }

  function bindDemoActions(root = document) {
    root.querySelectorAll("[data-demo-action]").forEach((button) => button.addEventListener("click", () => showToast(button.dataset.demoAction)));
  }

  function bindPageEvents() {
    document.querySelectorAll("[data-view]").forEach((element) => element.addEventListener("click", () => navigate(element.dataset.view)));
    document.querySelectorAll("[data-detail-kind]").forEach((element) => element.addEventListener("click", (event) => {
      if (event.target.closest("a")) return;
      openDrawer(element.dataset.detailKind, element.dataset.detailId);
    }));
    document.querySelectorAll("[data-refresh]").forEach((element) => element.addEventListener("click", () => window.location.reload()));
    bindDemoActions();

    const siteSelect = document.querySelector(".site-select");
    if (siteSelect) siteSelect.addEventListener("change", (event) => {
      if (window.location.hash.startsWith("#machines/")) {
        window.history.replaceState(null, "", "#machines");
      }
      state.activeSiteId = event.target.value;
      state.machinePage = 1;
      state.machineStatus = "all";
      renderCurrentView();
    });

    const machineSearch = document.getElementById("machine-search-v2");
    const machineStatus = document.getElementById("machine-status-v2");
    const machinePageSize = document.getElementById("machine-page-size");
    if (machineSearch) machineSearch.addEventListener("input", (event) => { state.machineQuery = event.target.value; state.machinePage = 1; renderCurrentView(); document.getElementById("machine-search-v2")?.focus(); });
    if (machineStatus) machineStatus.addEventListener("change", (event) => { state.machineStatus = event.target.value; state.machinePage = 1; renderCurrentView(); });
    if (machinePageSize) machinePageSize.addEventListener("change", (event) => { state.machinePageSize = Number(event.target.value); state.machinePage = 1; renderCurrentView(); });
    document.querySelectorAll("[data-machine-page]").forEach((button) => button.addEventListener("click", () => {
      state.machinePage = Number(button.dataset.machinePage);
      renderCurrentView();
    }));
    document.querySelectorAll("[data-machine-column]").forEach((checkbox) => checkbox.addEventListener("change", (event) => {
      const column = event.target.dataset.machineColumn;
      if (event.target.checked) state.machineColumns.add(column);
      else if (state.machineColumns.size > 1) state.machineColumns.delete(column);
      else event.target.checked = true;
      renderCurrentView();
    }));

    const componentSearch = document.getElementById("component-search");
    const componentState = document.getElementById("component-state");
    const componentNamespace = document.getElementById("component-namespace");
    if (componentSearch) componentSearch.addEventListener("input", (event) => { state.componentQuery = event.target.value; renderCurrentView(); document.getElementById("component-search")?.focus(); });
    if (componentState) componentState.addEventListener("change", (event) => { state.componentState = event.target.value; renderCurrentView(); });
    if (componentNamespace) componentNamespace.addEventListener("change", (event) => { state.componentNamespace = event.target.value; renderCurrentView(); });
  }

  function initializeShell() {
    const environment = document.querySelector(".environment-pill");
    const isMock = runtime.dataMode === "mock";
	const usesDevelopmentAuth = !isMock && runtime.developmentAuthEnabled === true;
	const environmentLabel = isMock ? "Mock data" : usesDevelopmentAuth ? "NICo API · DANTE dev identity" : "NICo API · Live";
    environment.innerHTML = `<span class="live-dot"></span><span>${environmentLabel}</span>`;
    if (isMock) environment.classList.add("mock-banner");

    const globalSearch = document.querySelector(".global-search input");
    globalSearch.placeholder = "Find machines, instances, sites, tenants, or IDs";
    globalSearch.addEventListener("keydown", (event) => {
      if (event.key !== "Enter") return;
      const query = event.target.value.trim().toLowerCase();
      if (!query) {
        showToast("Enter a machine, instance, site, tenant, or identifier");
        return;
      }
      const matches = (values) => values.some((value) => String(value || "").toLowerCase().includes(query));
      const machine = data.machines.find((item) => matches([item.id, item.controllerMachineId, item.metadata.serialNumber]));
      const instance = data.instances.find((item) => matches([item.id, item.name]));
      const site = data.sites.find((item) => matches([item.id, item.name]));
      const tenant = data.tenantAccounts.find((item) => matches([item.id, item.tenantOrg, item.displayName]));
      if (machine) {
        if (machine.siteId) state.activeSiteId = data.sites.some((candidate) => candidate.id === machine.siteId) ? machine.siteId : allSitesScope;
        openDrawer("machine", machine.id);
      } else if (instance) {
        if (instance.siteId) state.activeSiteId = data.sites.some((candidate) => candidate.id === instance.siteId) ? instance.siteId : allSitesScope;
        navigate("instances");
        openDrawer("instance", instance.id);
      }
      else if (site) { state.activeSiteId = site.id; navigate("sites"); openDrawer("site", site.id); }
      else if (tenant) { navigate("tenants"); openDrawer("tenant", tenant.id); }
      else showToast(`No matching ${sourceLabel} record`);
    });

    document.getElementById("theme-toggle").addEventListener("click", () => {
      document.documentElement.classList.toggle("nv-dark");
      document.documentElement.classList.toggle("nv-light");
    });
    document.getElementById("drawer-backdrop").addEventListener("click", closeDrawer);
    document.addEventListener("keydown", (event) => { if (event.key === "Escape") closeDrawer(); });
    window.addEventListener("hashchange", () => {
      const route = routeFromHash();
      state.view = route.view;
      renderCurrentView();
    });

    state.view = routeFromHash().view;
    document.body.insertAdjacentHTML("beforeend", `<div class="toast" id="nico-toast" role="status" aria-live="polite" hidden></div>`);
    renderCurrentView();
  }

    initializeShell();
    document.documentElement.dataset.nicoDataMode = runtime.dataMode || "live";
    return Object.freeze({ openDrawer, closeDrawer });
  }

  const application = Object.freeze({
    initialize: initializeNICoApplication,
    collectionDisplayState,
    operationNavigationCount,
    scopeLoadWarnings,
    taskProgress,
    hasCompleteTaskDetail,
    structuredTaskDetailError
  });
  if (browserWindow) browserWindow.NICO_APP = application;
  if (typeof module !== "undefined" && module.exports) module.exports = application;
})();
