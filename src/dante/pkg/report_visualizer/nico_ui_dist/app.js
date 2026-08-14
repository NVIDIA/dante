// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function exposeNICoApplication() {
  "use strict";

  window.NICO_V2 = true;

  function initializeNICoApplication(data, runtime = {}) {
    if (!data) {
      throw new Error("NICo UI data did not load");
    }

  const state = {
    view: "overview",
    machineQuery: "",
    machineStatus: "all",
    componentQuery: "",
    componentState: "all",
    componentNamespace: "all"
  };

  const unavailableSite = {
    id: "",
    name: "No NICo site available",
    description: "Create a tenant and site through the NICo APIs to populate this view.",
    status: "Unavailable",
    location: { city: "—", region: "—", country: "—" },
    capabilities: { infiniband: false, nvLink: false, dpf: false },
    machineStats: { total: 0, ready: 0, allocated: 0, provisioning: 0, attention: 0 },
    agentVersion: "—",
    lastSeenAt: data.generatedAt
  };

  const byId = (collection, id) => data[collection].find((item) => item.id === id);
  const tenantName = (id) => byId("tenantAccounts", `ta-${String(id).replace(/^tenant-/, "")}`)?.displayName || "Unallocated";
  const instanceTypeName = (id) => byId("instanceTypes", id)?.name || "Unassigned";
  const vpcName = (id) => byId("vpcs", id)?.name || "—";
  const osName = (id) => byId("operatingSystems", id)?.name || "No managed OS";
  const icon = (id, className = "icon icon-sm") => `<svg class="${className}" aria-hidden="true"><use href="#${id}"/></svg>`;

  function escapeHTML(value) {
    return String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#039;");
  }

  function relativeTime(value) {
    const seconds = Math.max(0, Math.round((new Date(data.generatedAt) - new Date(value)) / 1000));
    if (seconds < 60) return `${seconds}s ago`;
    if (seconds < 3600) return `${Math.round(seconds / 60)}m ago`;
    if (seconds < 86400) return `${Math.round(seconds / 3600)}h ago`;
    return `${Math.round(seconds / 86400)}d ago`;
  }

  function badgeClass(status) {
    const normalized = String(status).toLowerCase();
    if (["ready", "registered", "completed", "bootcompleted", "healthy", "current"].includes(normalized)) return "success";
    if (["pending", "registering", "provisioning", "running", "updating", "validating", "repairing"].includes(normalized)) return "warning";
    if (["error", "failed", "degraded", "awaitingrelease", "expiressoon"].includes(normalized)) return "danger";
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
          <button class="button button-ghost" data-demo-action="Refresh demo data">${icon("i-refresh")}Refresh</button>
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

  function table(headers, rows, label) {
    return `<div class="table-wrap"><table aria-label="${escapeHTML(label)}">
      <thead><tr>${headers.map((header) => `<th>${escapeHTML(header)}</th>`).join("")}</tr></thead>
      <tbody>${rows.map((row) => `<tr ${row.attrs || ""}>${row.cells.map((cell) => `<td>${cell}</td>`).join("")}</tr>`).join("")}</tbody>
    </table></div>`;
  }

  function resourceTitle(primary, secondary) {
    return `<div class="table-primary">${escapeHTML(primary)}</div>${secondary ? `<div class="table-secondary mono">${escapeHTML(secondary)}</div>` : ""}`;
  }

  function renderNavigation() {
    const activeSite = data.sites[0] || unavailableSite;
    const nav = [
      ["Operate", [
        ["overview", "i-grid", "Overview", ""],
        ["platform", "i-settings", "Kubernetes", data.kubernetesComponents.filter((component) => ["Degraded", "Progressing"].includes(component.state)).length],
        ["sites", "i-network", "Sites", data.sites.length],
        ["instances", "i-terminal", "Instances", data.instances.length],
        ["operations", "i-activity", "Operations", data.taskRuns.filter((run) => ["Running", "Failed"].includes(run.status)).length]
      ]],
      ["Manage", [
        ["machines", "i-server", "Infrastructure", activeSite.machineStats.total],
        ["racks", "i-rack", "Racks & DPUs", data.racks.length],
        ["tenants", "i-users", "Tenants & capacity", data.tenantAccounts.length],
        ["network", "i-network", "Network", data.vpcs.length]
      ]],
      ["Configure", [
        ["configuration", "i-settings", "Configuration", ""]
      ]]
    ];

    document.querySelector(".sidebar").innerHTML = `
      <div class="site-card">
        <div class="site-label">Active site</div>
        <div class="site-select-row">${icon("i-network", "icon")}<select class="site-select" aria-label="Active site" ${data.sites.length ? "" : "disabled"}>
          ${data.sites.length ? data.sites.map((site) => `<option value="${escapeHTML(site.id)}">${escapeHTML(site.name)} · ${escapeHTML(site.location.city)}</option>`).join("") : `<option>No site available</option>`}
        </select></div>
        <div class="site-meta"><span class="live-dot"></span>${escapeHTML(activeSite.status)} · synced ${relativeTime(activeSite.lastSeenAt)}</div>
      </div>
      ${nav.map(([section, items]) => `
        <div class="nav-section-label">${section}</div>
        ${items.map(([view, iconId, label, count]) => `<button class="nav-item ${state.view === view ? "active" : ""}" data-view="${view}">
          ${icon(iconId, "icon")}<span class="label">${label}</span>${count !== "" ? `<span class="nav-badge">${count}</span>` : ""}
        </button>`).join("")}`).join("")}
      <div class="sidebar-footer">NICo REST API v1.8.0<br/>Static OpenAPI-aligned demo</div>`;
  }

  function renderOverview() {
    const site = data.sites[0] || unavailableSite;
    const activeRuns = data.taskRuns.filter((run) => run.status === "Running").length;
    const attention = data.machines.filter((machine) => machine.health.status !== "Healthy").length;
    const activity = data.activity.map((event) => `<li class="activity-item">
      <span class="activity-icon ${event.kind === "warning" ? "warning" : ""}">${icon(event.kind === "warning" ? "i-alert" : "i-check")}</span>
      <div><div class="activity-title">${escapeHTML(event.title)}</div><div class="activity-meta">${escapeHTML(event.detail)}</div></div>
      <span class="activity-time">${relativeTime(event.occurredAt)}</span>
    </li>`).join("");

    const rackPattern = ["used", "used", "available", "used", "used", "used", "warning", "used", "used", "available", "used", "used"];
    const racks = data.racks.map((rack) => `<button class="rack" data-view="racks" aria-label="Open ${escapeHTML(rack.name)}">
      <div class="rack-label"><span>${escapeHTML(rack.name)}</span><span>${rack.nodeCount} nodes</span></div>
      <div class="rack-stack">${rackPattern.map((unit, index) => `<span class="rack-unit ${rack.attention && index === 2 ? "error" : unit}"></span>`).join("")}</div>
      <div class="rack-caption">${rack.utilization}% utilized</div>
    </button>`).join("");

    const loadNotice = data.loadWarnings.length
      ? `<div class="notice notice-warning">${icon("i-alert")}<span><strong>Some NICo resources are unavailable.</strong> ${data.loadWarnings.length} API collection request(s) failed; available API data and Kubernetes status are still shown.</span><span class="notice-time">Live API mode</span></div>`
      : `<div class="notice">${icon("i-check")}<span><strong>NICo API collections loaded successfully.</strong> The dashboard is showing live control-plane data.</span><span class="notice-time">Updated ${relativeTime(site.lastSeenAt)}</span></div>`;
    return `${pageHeader("Site overview", `Operational readiness, capacity, and lifecycle activity for <strong>${escapeHTML(site.name)}</strong>.`, "Register hardware")}
      ${loadNotice}
      <div class="lifecycle-strip">
        <article class="lifecycle-stage"><div class="lifecycle-stage-top"><span class="stage-label">Day 0 · Readiness</span>${statusBadge("Healthy")}</div><div class="stage-title">Discover and validate</div><div class="stage-detail">128 machines inventoried · 3 require attention</div></article>
        <article class="lifecycle-stage"><div class="lifecycle-stage-top"><span class="stage-label">Day 1 · Provision</span>${statusBadge("Active")}</div><div class="stage-title">Allocate and isolate</div><div class="stage-detail">71 allocated · 8 provisioning across 12 tenants</div></article>
        <article class="lifecycle-stage"><div class="lifecycle-stage-top"><span class="stage-label">Day 2 · Operate</span>${statusBadge(activeRuns ? "Running" : "Healthy")}</div><div class="stage-title">Monitor and remediate</div><div class="stage-detail">${activeRuns} active task run · ${data.repairs.length} repair cases</div></article>
      </div>
      <div class="metric-grid">
        ${metric("Total machines", site.machineStats.total, "Across 6 managed racks", "", "i-server")}
        ${metric("Available", site.machineStats.ready, "35.9% of fleet", "success", "i-check")}
        ${metric("Allocated", site.machineStats.allocated, "Across 12 tenant organizations", "", "i-users")}
        ${metric("Provisioning", site.machineStats.provisioning, "Lifecycle work in progress", "warning", "i-refresh")}
        ${metric("Needs attention", site.machineStats.attention, `${attention} represented in demo data`, "danger", "i-alert")}
      </div>
      <div class="overview-grid">
        ${panel("Fleet readiness", "128 machines across 6 racks", `<div class="rack-map">${racks}</div><div class="health-legend"><span class="legend-item"><span class="legend-dot"></span>Allocated</span><span class="legend-item"><span class="legend-dot available"></span>Available</span><span class="legend-item"><span class="legend-dot warning"></span>Provisioning</span><span class="legend-item"><span class="legend-dot error"></span>Attention</span></div>`, `<button class="text-link" data-view="machines">View machines</button>`)}
        ${panel("Recent activity", "", `<ul class="activity-list">${activity}</ul>`, `<button class="text-link" data-view="operations">View operations</button>`)}
      </div>`;
  }

  function renderSites() {
    const siteCards = data.sites.map((site) => `<button class="resource-card" data-detail-kind="site" data-detail-id="${site.id}">
      <div class="resource-card-top"><h2>${escapeHTML(site.name)}</h2>${statusBadge(site.status)}</div>
      <p>${escapeHTML(site.description)} · ${escapeHTML(site.location.city)}, ${escapeHTML(site.location.region)}</p>
      <div class="summary-list">
        <div class="summary-row"><span>Machines</span><strong>${site.machineStats.total}</strong></div>
        <div class="summary-row"><span>Available / allocated</span><strong>${site.machineStats.ready} / ${site.machineStats.allocated}</strong></div>
        <div class="summary-row"><span>Site agent</span><strong>v${escapeHTML(site.agentVersion)}</strong></div>
      </div>
    </button>`).join("");

    const checklist = [
      ["Site identity and service VIPs", "Complete", "UUID, DNS, API, DHCP and PXE endpoints"],
      ["BMC and UEFI credentials", "Complete", "Site-wide credentials are current"],
      ["Expected inventory", "Complete", "Racks, hosts, switches and power shelves loaded"],
      ["Hardware discovery", "Running", "124 of 128 hosts fully reconciled"],
      ["Validation and firmware baseline", "Attention", "3 machines require operator review"],
      ["DPU, attestation and network readiness", "Running", "Final rack validation in progress"]
    ].map(([title, status, detail], index) => `<div class="workflow-item ${status === "Complete" ? "" : "is-pending"}"><span class="workflow-number">${index + 1}</span><div><div class="workflow-title">${escapeHTML(title)}</div><div class="workflow-detail">${escapeHTML(detail)}</div></div>${statusBadge(status)}</div>`).join("");

    return `${pageHeader("Sites", "Bring sites from initial registration through discovered, validated, tenant-ready infrastructure.", "Onboard site")}
      <div class="content-grid">
        <div class="resource-grid">${siteCards}</div>
        ${panel("sjc-01 readiness", "Day 0 workflow", `<div class="panel-body workflow-list">${checklist}</div>`, `<button class="text-link" data-demo-action="Review readiness blockers">Review blockers</button>`)}
      </div>
      <div class="action-note"><strong>Workflow order:</strong> configure identity and credentials, load expected inventory, discover hardware, enforce firmware, provision DPUs, attest hosts, and verify network/IP readiness.</div>`;
  }

  function filteredMachines() {
    const query = state.machineQuery.trim().toLowerCase();
    return data.machines.filter((machine) => {
      const statusMatch = state.machineStatus === "all" || machine.status === state.machineStatus;
      const text = [machine.controllerMachineId, machine.id, machine.metadata.serialNumber, machine.metadata.bmcIp, instanceTypeName(machine.instanceTypeId), tenantName(machine.tenantId), machine.placementInRack.rackName].join(" ").toLowerCase();
      return statusMatch && (!query || text.includes(query));
    });
  }

  function renderMachines() {
    const machines = filteredMachines();
    const rows = machines.map((machine) => ({
      attrs: `data-detail-kind="machine" data-detail-id="${machine.id}"`,
      cells: [
        resourceTitle(machine.controllerMachineId, machine.metadata.serialNumber),
        statusBadge(machine.status),
        resourceTitle(instanceTypeName(machine.instanceTypeId), machine.health.status),
        resourceTitle(tenantName(machine.tenantId), machine.instanceId || "Unallocated"),
        `${escapeHTML(machine.placementInRack.rackName)} / ${escapeHTML(machine.placementInRack.rackUnit)}`,
        `<span class="mono">${escapeHTML(machine.metadata.bmcIp)}</span>`,
        relativeTime(machine.lastSeenAt)
      ]
    }));

    const toolbar = `<div class="table-toolbar"><div class="filter-row"><label class="input-wrap">${icon("i-search")}<input id="machine-search-v2" class="input" value="${escapeHTML(state.machineQuery)}" placeholder="Filter machines" /></label><select id="machine-status-v2" class="select" aria-label="Filter machine status"><option value="all">All statuses</option>${["Ready", "Allocated", "Provisioning", "Error"].map((status) => `<option ${state.machineStatus === status ? "selected" : ""}>${status}</option>`).join("")}</select></div><button class="button" data-demo-action="Configure table columns">${icon("i-settings")}Columns</button></div>`;

    return `${pageHeader("Infrastructure", "Search and inspect physical machines, health, placement, tenant attachment, DPU readiness, firmware, and attestation.", "Register hardware")}
      <div class="metric-grid">
        ${metric("Represented records", data.machines.length, "Static demo sample", "", "i-server")}
        ${metric("Ready", data.machines.filter((m) => m.status === "Ready").length, "Available for allocation", "success", "i-check")}
        ${metric("Allocated", data.machines.filter((m) => m.status === "Allocated").length, "Serving tenant workloads", "", "i-users")}
        ${metric("In lifecycle", data.machines.filter((m) => m.status === "Provisioning").length, "Provisioning or validation", "warning", "i-refresh")}
        ${metric("Degraded", data.machines.filter((m) => m.health.status !== "Healthy").length, "Requires investigation", "danger", "i-alert")}
      </div>
      ${panel("Machine inventory", `${machines.length} matching demo records`, `${toolbar}${table(["Machine", "State", "Type / health", "Tenant / instance", "Rack / unit", "BMC IP", "Last seen"], rows, "Machine inventory")}`, `<button class="text-link" data-view="racks">Open rack view</button>`)}`;
  }

  function renderRacks() {
    const rows = data.racks.map((rack) => ({
      attrs: `data-detail-kind="rack" data-detail-id="${rack.id}"`,
      cells: [resourceTitle(rack.name, rack.id), statusBadge(rack.status), `${rack.nodeCount}`, `${rack.utilization}%`, `${rack.attention}`, rack.status === "Ready" ? "Baseline compliant" : "Review active task run"]
    }));
    const dpuCount = data.machines.reduce((sum, machine) => sum + machine.associatedDpuMachineIds.length, 0);
    return `${pageHeader("Racks & DPUs", "Operate rack-scale hardware, monitor DPU readiness, and stage validation, power, and firmware workflows.", "Start rack operation")}
      <div class="metric-grid">
        ${metric("Managed racks", data.racks.length, "GB200 and HGX inventory", "", "i-rack")}
        ${metric("Represented DPUs", dpuCount, "From sample machine payloads", "success", "i-network")}
        ${metric("Ready racks", data.racks.filter((r) => r.status === "Ready").length, "Available for tenant workloads", "success", "i-check")}
        ${metric("Validating", data.racks.filter((r) => r.status === "Validating").length, "Task run in progress", "warning", "i-refresh")}
        ${metric("Attention", data.racks.reduce((sum, r) => sum + r.attention, 0), "Rack-level findings", "danger", "i-alert")}
      </div>
      ${panel("Rack inventory", "Health and utilization", table(["Rack", "State", "Nodes", "Utilization", "Findings", "Readiness"], rows, "Rack inventory"), `<button class="text-link" data-view="operations">View task runs</button>`)}
      <div class="action-note"><strong>Guardrail:</strong> power, firmware, bring-up, and validation actions should launch a task run with explicit targets, progress, and failure details rather than acting silently.</div>`;
  }

  function renderTenants() {
    const accountRows = data.tenantAccounts.map((account) => {
      const allocations = data.allocations.filter((allocation) => allocation.tenantId === account.tenantId);
      const instances = data.instances.filter((instance) => instance.tenantId === account.tenantId);
      return {
        attrs: `data-detail-kind="tenant" data-detail-id="${account.id}"`,
        cells: [resourceTitle(account.displayName, account.tenantOrg), statusBadge(account.status), `${allocations.length}`, `${instances.length}`, account.siteCapabilities.join(", "), relativeTime(account.createdAt)]
      };
    });
    const allocationRows = data.allocations.map((allocation) => {
      const constraint = allocation.allocationConstraints[0];
      const resource = constraint.resourceType === "InstanceType" ? instanceTypeName(constraint.resourceTypeId) : "Tenant IP block";
      return { attrs: `data-detail-kind="allocation" data-detail-id="${allocation.id}"`, cells: [resourceTitle(allocation.name, allocation.id), tenantName(allocation.tenantId), statusBadge(allocation.status), constraint.resourceType, resource, `${constraint.constraintValue}`] };
    });
    const capacity = data.instanceTypes.map((type) => {
      const used = type.allocationStats.allocated;
      const percent = Math.round((used / type.allocationStats.total) * 100);
      return `<div class="capacity-bar"><span class="capacity-name">${escapeHTML(type.name)}</span><div class="progress-track"><div class="progress-fill" style="width:${percent}%"></div></div><span class="capacity-value">${used} / ${type.allocationStats.total}</span></div>`;
    }).join("");

    return `${pageHeader("Tenants & capacity", "Establish provider-to-tenant relationships and grant site-scoped compute and network capacity.", "Onboard tenant")}
      <div class="content-grid">
        ${panel("Tenant accounts", `${data.tenantAccounts.length} demo organizations`, table(["Tenant", "State", "Allocations", "Instances", "Sites", "Created"], accountRows, "Tenant accounts"), `<button class="text-link" data-demo-action="Create tenant account invitation">Invite tenant</button>`)}
        ${panel("Compute capacity", "Allocated by instance type", `<div class="panel-body">${capacity}</div>`, `<button class="text-link" data-demo-action="Review instance types">Instance types</button>`)}
      </div>
      ${panel("Allocations", "Provider-managed reservations", table(["Allocation", "Tenant", "State", "Resource type", "Resource", "Reserved"], allocationRows, "Allocations"), `<button class="text-link" data-demo-action="Create allocation">Create allocation</button>`)}
      <div class="action-note"><strong>Required order:</strong> establish the tenant account, discover available site resources, create compute and network allocations, then verify each allocation reaches <span class="mono">Registered</span>.</div>`;
  }

  function renderInstances() {
    const rows = data.instances.map((instance) => ({
      attrs: `data-detail-kind="instance" data-detail-id="${instance.id}"`,
      cells: [resourceTitle(instance.name, instance.id), statusBadge(instance.status), tenantName(instance.tenantId), instanceTypeName(instance.instanceTypeId), vpcName(instance.vpcId), osName(instance.operatingSystemId), resourceTitle(byId("machines", instance.machineId)?.controllerMachineId || "Pending", instance.interfaces[0]?.address)]
    }));
    const states = ["Pending", "Ready", "BootCompleted", "Configuring", "Rebooting", "Error"];
    const stateCounts = states.map((status) => `<div class="summary-row"><span>${status}</span><strong>${data.instances.filter((instance) => instance.status === status).length}</strong></div>`).join("");
    return `${pageHeader("Instances", "Provision tenant bare-metal workloads and track OS, network, security, and lifecycle convergence.", "Launch instance")}
      <div class="content-grid">
        ${panel("Active instances", `${data.instances.length} represented records`, table(["Instance", "State", "Tenant", "Instance type", "VPC", "Operating system", "Machine / IP"], rows, "Instance inventory"), `<button class="text-link" data-demo-action="Batch launch instances">Batch launch</button>`)}
        ${panel("Lifecycle states", "Demo sample", `<div class="panel-body summary-list" style="margin-top:0">${stateCounts}</div>`)}
      </div>
      <div class="lifecycle-strip">
        <article class="lifecycle-stage"><span class="stage-label">1 · Capacity</span><div class="stage-title">Select allocation</div><div class="stage-detail">Choose a site-valid instance type or an explicitly targeted machine.</div></article>
        <article class="lifecycle-stage"><span class="stage-label">2 · Networking</span><div class="stage-title">Attach VPC and interfaces</div><div class="stage-detail">Resolve prefixes, Ethernet, InfiniBand, NVLink, and security policy.</div></article>
        <article class="lifecycle-stage"><span class="stage-label">3 · Provision</span><div class="stage-title">Boot and converge</div><div class="stage-detail">Install the OS, apply isolation and wait for Ready or BootCompleted.</div></article>
      </div>`;
  }

  function renderNetwork() {
    const vpcCards = data.vpcs.map((vpc) => {
      const subnets = data.subnets.filter((subnet) => subnet.vpcId === vpc.id);
      const instances = data.instances.filter((instance) => instance.vpcId === vpc.id);
      return `<button class="resource-card" data-detail-kind="vpc" data-detail-id="${vpc.id}"><div class="resource-card-top"><h2>${escapeHTML(vpc.name)}</h2>${statusBadge(vpc.status)}</div><p>${escapeHTML(tenantName(vpc.tenantId))} · ${escapeHTML(vpc.routingProfile)} routing</p><div class="summary-list"><div class="summary-row"><span>Subnets</span><strong>${subnets.length}</strong></div><div class="summary-row"><span>Instances</span><strong>${instances.length}</strong></div><div class="summary-row"><span>NVLink partition</span><strong>${vpc.nvLinkLogicalPartitionId ? "Attached" : "None"}</strong></div></div></button>`;
    }).join("");
    const subnetRows = data.subnets.map((subnet) => ({ attrs: `data-detail-kind="subnet" data-detail-id="${subnet.id}"`, cells: [resourceTitle(subnet.name, subnet.id), vpcName(subnet.vpcId), `<span class="mono">${escapeHTML(subnet.prefix)}</span>`, statusBadge(subnet.status), `${data.instances.filter((instance) => instance.interfaces.some((iface) => iface.subnetId === subnet.id)).length}`] }));
    return `${pageHeader("Network", "Build tenant connectivity from allocated IP space through VPCs, prefixes, interfaces, security, and managed fabrics.", "Create VPC")}
      <div class="resource-grid" style="margin-bottom:18px">${vpcCards}</div>
      <div class="content-grid">
        ${panel("Subnets and prefixes", "VPC-scoped address space", table(["Subnet", "VPC", "Prefix", "State", "Instances"], subnetRows, "Subnets and prefixes"), `<button class="text-link" data-demo-action="Create subnet">Create subnet</button>`)}
        ${panel("Fabric services", "Tenant isolation planes", `<div class="panel-body summary-list" style="margin-top:0"><div class="summary-row"><span>Ethernet / HBN</span><strong>3 VPCs converged</strong></div><div class="summary-row"><span>InfiniBand partitions</span><strong>4 registered</strong></div><div class="summary-row"><span>NVLink logical partitions</span><strong>2 attached</strong></div><div class="summary-row"><span>Security groups</span><strong>3 propagated</strong></div><div class="summary-row"><span>VPC peerings</span><strong>1 active</strong></div></div>`)}
      </div>`;
  }

  function renderOperations() {
    const taskRows = data.taskRuns.map((run) => {
      const progress = run.targetCount ? Math.round(((run.completedCount + run.failedCount) / run.targetCount) * 100) : 0;
      return { attrs: `data-detail-kind="task" data-detail-id="${run.id}"`, cells: [resourceTitle(run.operationCode, run.id), statusBadge(run.status), `${run.completedCount} / ${run.targetCount}`, `<div class="progress-track" aria-label="${progress}% complete"><div class="progress-fill" style="width:${progress}%"></div></div>`, run.requestedBy, relativeTime(run.startedAt)] };
    });
    const repairRows = data.repairs.map((repair) => ({ attrs: `data-detail-kind="repair" data-detail-id="${repair.id}"`, cells: [resourceTitle(repair.summary, repair.id), repair.category, statusBadge(repair.status), resourceTitle(byId("machines", repair.machineId)?.controllerMachineId || repair.machineId, repair.instanceId), repair.owner, relativeTime(repair.openedAt)] }));
    return `${pageHeader("Operations", "Monitor task runs, validations, firmware, credential rotations, repair cases, and operator activity.", "Start operation")}
      <div class="content-grid equal">
        ${panel("Task runs", "Policy-gated asynchronous work", table(["Operation", "State", "Targets", "Progress", "Requested by", "Started"], taskRows, "Task runs"), `<button class="text-link" data-demo-action="Create task run">New task run</button>`)}
        ${panel("Repair queue", "Tenant release and break-fix", table(["Issue", "Category", "State", "Machine / instance", "Owner", "Opened"], repairRows, "Repair queue"), `<button class="text-link" data-demo-action="Open repair case">Open repair case</button>`)}
      </div>
      ${panel("Audit activity", "Recent state changes", `<ul class="activity-list">${data.activity.map((event) => `<li class="activity-item"><span class="activity-icon ${event.kind === "warning" ? "warning" : ""}">${icon(event.kind === "warning" ? "i-alert" : "i-check")}</span><div><div class="activity-title">${escapeHTML(event.title)}</div><div class="activity-meta">${escapeHTML(event.detail)}</div></div><span class="activity-time">${relativeTime(event.occurredAt)}</span></li>`).join("")}</ul>`, `<button class="text-link" data-demo-action="Export audit events">Export</button>`)}`;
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
      return `<article class="resource-card">
        <div class="resource-card-top"><h3>${escapeHTML(plane)}</h3>${unhealthy ? `<span class="badge danger">${unhealthy} attention</span>` : statusBadge("Healthy")}</div>
        <p>${members.length} Kubernetes resources represented</p>
        <div class="summary-list">
          <div class="summary-row"><span>Healthy / complete</span><strong>${ready}</strong></div>
          <div class="summary-row"><span>Needs attention</span><strong>${unhealthy}</strong></div>
          <div class="summary-row"><span>Disabled</span><strong>${disabled}</strong></div>
        </div>
      </article>`;
    }).join("");

    const rows = components.map((component) => ({
      attrs: `data-detail-kind="component" data-detail-id="${component.id}"`,
      cells: [
        resourceTitle(component.name, component.plane),
        `<span class="mono">${escapeHTML(component.namespace)}</span>`,
        component.kind,
        component.state === "Disabled" ? "—" : component.kind === "Job" ? "Complete" : `${component.ready} / ${component.desired}`,
        statusBadge(component.state),
        component.restarts ? `<span class="text-destructive">${component.restarts}</span>` : "0",
        resourceTitle(component.version, component.age),
        escapeHTML(component.lastEvent)
      ]
    }));

    const toolbar = `<div class="table-toolbar"><div class="filter-row">
      <label class="input-wrap">${icon("i-search")}<input id="component-search" class="input" value="${escapeHTML(state.componentQuery)}" placeholder="Filter components" /></label>
      <select id="component-state" class="select" aria-label="Filter component state"><option value="all">All states</option>${["Healthy", "Progressing", "Degraded", "Completed", "Disabled"].map((value) => `<option ${state.componentState === value ? "selected" : ""}>${value}</option>`).join("")}</select>
      <select id="component-namespace" class="select" aria-label="Filter namespace"><option value="all">All namespaces</option>${namespaces.map((namespace) => `<option ${state.componentNamespace === namespace ? "selected" : ""}>${escapeHTML(namespace)}</option>`).join("")}</select>
    </div><button class="button" data-demo-action="Run full NICo health check">${icon("i-activity")}Run health check</button></div>`;

    return `${pageHeader("Kubernetes components", "Manage and inspect the Kubernetes workloads, operators, data services, networking, and lifecycle jobs that make up the NICo platform.", "Run health check", "i-activity")}
      <div class="notice ${attention.length ? "notice-warning" : ""}">${icon(attention.length ? "i-alert" : "i-check")}<span><strong>${attention.length ? `${attention.length} components need attention.` : "All enabled components are healthy."}</strong> This demo shows one degraded Core service and one progressing REST worker.</span><span class="notice-time">Mock cluster · ${namespaces.length} namespaces</span></div>
      <div class="metric-grid">
        ${metric("Enabled resources", enabled.length, `${data.kubernetesComponents.length - enabled.length} optional resources disabled`, "", "i-grid")}
        ${metric("Healthy / complete", healthy.length, "Ready workloads and finished jobs", "success", "i-check")}
        ${metric("Needs attention", attention.length, "Degraded or progressing", "danger", "i-alert")}
        ${metric("Pod restarts", enabled.reduce((sum, component) => sum + component.restarts, 0), "Across represented workloads", "warning", "i-refresh")}
        ${metric("Namespaces", namespaces.length, "Core, REST, data, network, DPF", "", "i-network")}
      </div>
      <div class="resource-grid platform-plane-grid" style="margin-bottom:18px">${planeCards}</div>
      ${panel("Component inventory", `${components.length} matching resources`, `${toolbar}${table(["Component / plane", "Namespace", "Kind", "Ready", "State", "Restarts", "Version / age", "Last observation"], rows, "NICo Kubernetes component inventory")}`, `<button class="text-link" data-demo-action="Export Kubernetes state">Export state</button>`)}
      <div class="action-note"><strong>State model:</strong> readiness comes from Deployment, StatefulSet, DaemonSet, Job, and DPUCluster status. Service reachability, certificates, secrets, Vault seal state, database availability, and DNS checks should be layered on top of workload readiness.</div>`;
  }

  function renderConfiguration() {
    const osRows = data.operatingSystems.map((os) => ({ attrs: `data-detail-kind="os" data-detail-id="${os.id}"`, cells: [resourceTitle(os.name, os.id), statusBadge(os.status), os.siteCount, `<span class="mono">${escapeHTML(os.ipxeTemplateId)}</span>`] }));
    const keyRows = data.sshKeyGroups.map((group) => ({ attrs: `data-detail-kind="ssh" data-detail-id="${group.id}"`, cells: [resourceTitle(group.name, group.id), statusBadge(group.status), group.keyCount, group.siteCount] }));
    const credentialRows = data.credentials.map((credential) => ({ attrs: `data-detail-kind="credential" data-detail-id="${credential.id}"`, cells: [resourceTitle(credential.kind, credential.id), credential.scope, statusBadge(credential.status), relativeTime(credential.rotatedAt)] }));
    return `${pageHeader("Configuration", "Manage the reusable artifacts and trust settings required by infrastructure and tenant workflows.", "Add configuration")}
      <div class="section-stack">
        ${panel("Operating systems and iPXE", "Boot artifacts", table(["Operating system", "State", "Sites", "iPXE template"], osRows, "Operating systems"), `<button class="text-link" data-demo-action="Register operating system">Register OS</button>`)}
        <div class="content-grid equal">
          ${panel("SSH key groups", "Tenant console access", table(["Key group", "State", "Keys", "Sites"], keyRows, "SSH key groups"), `<button class="text-link" data-demo-action="Create SSH key group">Create group</button>`)}
          ${panel("Credentials and identity", "Site trust material", table(["Credential", "Scope", "State", "Last rotated"], credentialRows, "Credentials"), `<button class="text-link" data-demo-action="Rotate credential">Rotate</button>`)}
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

  function renderCurrentView() {
    renderNavigation();
    const renderer = renderers[state.view] || renderOverview;
    document.getElementById("main-content").innerHTML = `<section class="page active">${renderer()}</section>`;
    bindPageEvents();
  }

  function navigate(view) {
    if (!renderers[view]) return;
    state.view = view;
    if (window.location.hash !== `#${view}`) window.location.hash = view;
    renderCurrentView();
    document.getElementById("main-content").scrollTop = 0;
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
          ["Runtime state", [["Ready", component.state === "Disabled" ? "Not installed" : `${component.ready} / ${component.desired}`], ["Restarts", component.restarts], ["Age", component.age], ["Health", component.state]]],
          ["Last observation", [["Result", component.lastEvent], ["Source", "NICo health-check and Kubernetes status"], ["Environment", "Mock cluster"], ["Mutation", "Disabled in demo mode"]]]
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
          ["Identity & placement", [["Machine ID", machine.id], ["Serial number", machine.metadata.serialNumber], ["Instance type", instanceTypeName(machine.instanceTypeId)], ["Rack / unit", `${machine.placementInRack.rackName} / ${machine.placementInRack.rackUnit}`], ["BMC IP", machine.metadata.bmcIp], ["Power", machine.metadata.powerState]]],
          ["Tenant attachment", [["Tenant", tenantName(machine.tenantId)], ["Instance", machine.instanceId || "Unallocated"], ["DPUs", machine.associatedDpuMachineIds.length], ["Last seen", relativeTime(machine.lastSeenAt)]]],
          ["Health & trust", [["Aggregate health", machine.health.status], ["Active alerts", machine.health.alertCount], ["Measured boot", "Trusted"], ["Firmware baseline", "Compliant"]]]
        ]
      };
    }
    if (kind === "instance") {
      const instance = byId("instances", id);
      const machine = byId("machines", instance.machineId);
      return { eyebrow: "Instance details", title: instance.name, status: instance.status, actions: ["Update", "Reboot", "Terminate"], sections: [
        ["Ownership & capacity", [["Instance ID", instance.id], ["Tenant", tenantName(instance.tenantId)], ["Instance type", instanceTypeName(instance.instanceTypeId)], ["Machine", machine?.controllerMachineId || "Pending"]]],
        ["Network & OS", [["VPC", vpcName(instance.vpcId)], ["Address", instance.interfaces[0]?.address || "Pending"], ["Operating system", osName(instance.operatingSystemId)], ["Created", relativeTime(instance.createdAt)]]],
        ["Lifecycle", [["Current state", instance.status], ["Provisioning", instance.status === "Error" ? "Action required" : "Converged or progressing"], ["Phone home", instance.status === "BootCompleted" ? "Received" : "Waiting or disabled"], ["Security policy", "Applied"]]]
      ] };
    }
    if (kind === "site") {
      const site = byId("sites", id);
      return { eyebrow: "Site details", title: site.name, status: site.status, actions: ["Review readiness", "Edit configuration"], sections: [
        ["Identity", [["Site ID", site.id], ["Provider", site.infrastructureProviderId], ["Location", `${site.location.city}, ${site.location.region}`], ["Site agent", `v${site.agentVersion}`]]],
        ["Capabilities", [["DPF", site.capabilities.dpf ? "Enabled" : "Disabled"], ["InfiniBand", site.capabilities.infiniband ? "Enabled" : "Disabled"], ["NVLink", site.capabilities.nvLink ? "Enabled" : "Disabled"], ["Last seen", relativeTime(site.lastSeenAt)]]]
      ] };
    }
    if (kind === "tenant") {
      const tenant = byId("tenantAccounts", id);
      return { eyebrow: "Tenant account", title: tenant.displayName, status: tenant.status, actions: ["Create allocation", "Review access"], sections: [
        ["Relationship", [["Tenant organization", tenant.tenantOrg], ["Tenant ID", tenant.tenantId], ["Account ID", tenant.id], ["Sites", tenant.siteCapabilities.join(", ")]]],
        ["Usage", [["Allocations", data.allocations.filter((a) => a.tenantId === tenant.tenantId).length], ["Instances", data.instances.filter((i) => i.tenantId === tenant.tenantId).length], ["VPCs", data.vpcs.filter((v) => v.tenantId === tenant.tenantId).length], ["Created", relativeTime(tenant.createdAt)]]]
      ] };
    }
    if (kind === "task") {
      const run = byId("taskRuns", id);
      return { eyebrow: "Task run", title: run.operationCode, status: run.status, actions: run.status === "Running" ? ["Pause", "Cancel"] : ["View report", "Retry"], sections: [
        ["Execution", [["Run ID", run.id], ["Targets", run.targetCount], ["Completed", run.completedCount], ["Failed", run.failedCount]]],
        ["Control", [["Requested by", run.requestedBy], ["Started", relativeTime(run.startedAt)], ["Policy", "Default safety policy"], ["Ordering", "Site controlled"]]]
      ] };
    }

    const collections = { rack: "racks", allocation: "allocations", vpc: "vpcs", subnet: "subnets", repair: "repairs", os: "operatingSystems", ssh: "sshKeyGroups", credential: "credentials" };
    const item = byId(collections[kind], id);
    const title = item.name || item.summary || item.kind || item.id;
    const fields = Object.entries(item).filter(([, value]) => typeof value !== "object").slice(0, 10).map(([key, value]) => [key.replace(/([A-Z])/g, " $1"), value]);
    return { eyebrow: `${kind} details`, title, status: item.status || "Registered", actions: ["Edit", "View API payload"], sections: [["Properties", fields]] };
  }

  function openDrawer(kind, id) {
    const details = detailsFor(kind, id);
    const sections = details.sections.map(([title, fields]) => `<section class="detail-section"><h3>${escapeHTML(title)}</h3><dl class="kv-grid">${fields.map(([label, value]) => `<div class="kv"><dt>${escapeHTML(label)}</dt><dd class="${String(value).includes("-") && String(value).length > 16 ? "mono" : ""}">${escapeHTML(value ?? "—")}</dd></div>`).join("")}</dl></section>`).join("");
    const drawer = document.getElementById("machine-drawer");
    drawer.innerHTML = `<div class="drawer-head"><div><div class="drawer-eyebrow">${escapeHTML(details.eyebrow)}</div><h2 class="drawer-title">${escapeHTML(details.title)}</h2></div><button class="close-button" id="drawer-close-v2" aria-label="Close details">${icon("i-close", "icon")}</button></div><div class="drawer-body"><div class="detail-status">${statusBadge(details.status)}<div class="detail-actions">${details.actions.map((action) => `<button class="button" data-demo-action="${escapeHTML(action)}">${escapeHTML(action)}</button>`).join("")}</div></div>${sections}</div>`;
    document.body.classList.add("drawer-open");
    drawer.setAttribute("aria-hidden", "false");
    document.getElementById("drawer-close-v2").addEventListener("click", closeDrawer);
    bindDemoActions(drawer);
  }

  function closeDrawer() {
    document.body.classList.remove("drawer-open");
    document.getElementById("machine-drawer").setAttribute("aria-hidden", "true");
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
    document.querySelectorAll("[data-detail-kind]").forEach((element) => element.addEventListener("click", () => openDrawer(element.dataset.detailKind, element.dataset.detailId)));
    bindDemoActions();

    const machineSearch = document.getElementById("machine-search-v2");
    const machineStatus = document.getElementById("machine-status-v2");
    if (machineSearch) machineSearch.addEventListener("input", (event) => { state.machineQuery = event.target.value; renderCurrentView(); document.getElementById("machine-search-v2")?.focus(); });
    if (machineStatus) machineStatus.addEventListener("change", (event) => { state.machineStatus = event.target.value; renderCurrentView(); });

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
    globalSearch.placeholder = "Find machines, instances, tenants, or IDs";
    globalSearch.addEventListener("keydown", (event) => {
      if (event.key !== "Enter") return;
      const query = event.target.value.trim().toLowerCase();
      const machine = data.machines.find((item) => [item.id, item.controllerMachineId, item.metadata.serialNumber].some((value) => value.toLowerCase().includes(query)));
      const instance = data.instances.find((item) => [item.id, item.name].some((value) => value.toLowerCase().includes(query)));
      const tenant = data.tenantAccounts.find((item) => [item.id, item.tenantOrg, item.displayName].some((value) => value.toLowerCase().includes(query)));
      if (machine) { navigate("machines"); openDrawer("machine", machine.id); }
      else if (instance) { navigate("instances"); openDrawer("instance", instance.id); }
      else if (tenant) { navigate("tenants"); openDrawer("tenant", tenant.id); }
      else showToast("No matching demo record");
    });

    document.getElementById("theme-toggle").addEventListener("click", () => {
      document.documentElement.classList.toggle("nv-dark");
      document.documentElement.classList.toggle("nv-light");
    });
    document.getElementById("drawer-backdrop").addEventListener("click", closeDrawer);
    document.addEventListener("keydown", (event) => { if (event.key === "Escape") closeDrawer(); });
    window.addEventListener("hashchange", () => {
      const requested = window.location.hash.slice(1);
      if (renderers[requested] && requested !== state.view) { state.view = requested; renderCurrentView(); }
    });

    const initialView = window.location.hash.slice(1);
    if (renderers[initialView]) state.view = initialView;
    document.body.insertAdjacentHTML("beforeend", `<div class="toast" id="nico-toast" role="status" aria-live="polite" hidden></div>`);
    renderCurrentView();
  }

    initializeShell();
    document.documentElement.dataset.nicoDataMode = runtime.dataMode || "live";
  }

  window.NICO_APP = Object.freeze({ initialize: initializeNICoApplication });
})();
