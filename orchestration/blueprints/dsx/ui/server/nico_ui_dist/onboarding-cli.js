// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function (root) {
  "use strict";
  const quote = (value) => "'" + String(value).replaceAll("'", "'\"'\"'") + "'";
  const esc = (value) => String(value ?? "").replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;").replaceAll("'", "&#039;");
  const ready = (row) => ["ready", "registered", "reset"].includes(String(row?.status).toLowerCase());
  const definitions = {
    site: ["Verify the registered Site", "site", "sites"],
    "ip-block": ["Check the Site network", "ip-block", "ipBlocks"],
    "expected-machine": ["Declare an Expected Machine", "expected-machine", "expectedMachines"],
    "machine-discovery": ["Check Machine discovery", "machine", "machines"],
    "tenant-account": ["Invite or accept the Tenant", "tenant-account", "tenantAccounts"],
    "instance-type": ["Create an Instance Type", "instance-type", "instanceTypes"],
    "machine-association": ["Associate Machines", "instance-type", "instanceTypes"],
    "compute-allocation": ["Reserve compute capacity", "allocation", "allocations"],
    "network-allocation": ["Reserve network capacity", "allocation", "allocations"],
    "infiniband": ["Create an InfiniBand partition", "infiniband-partition", "infinibandPartitions"],
    "nvlink": ["Create an NVLink partition", "nvlink-logical-partition", "nvLinkLogicalPartitions"],
    vpc: ["Create a VPC", "vpc", "vpcs"],
    "address-space": ["Create VPC address space", "vpc-prefix", "vpcPrefixes"],
    "operating-system": ["Register an Operating System", "operating-system", "operatingSystems"],
    instance: ["Launch an Instance", "instance", "instances"],
    ssh: ["SSH into an Instance", "instance", "instances"]
  };
  const readOnly = new Set(["site", "ip-block", "machine-discovery"]);
  function inventory(ctx, name) {
    return (ctx.data[name] || []).filter((r) => (!r.siteId || r.siteId === ctx.site.id)
      && (!r.siteIds?.length || r.siteIds.includes(ctx.site.id))
      && (!r.tenantId || !ctx.tenantId || r.tenantId === ctx.tenantId));
  }
  function existing(ctx, step) {
    if (step === "site") return ctx.site.id ? [ctx.site] : [];
    if (step === "address-space") return [
      ...inventory(ctx, "vpcPrefixes").map((r) => ({ ...r, cliResource: "vpc-prefix" })),
      ...inventory(ctx, "subnets").map((r) => ({ ...r, cliResource: "subnet" }))
    ];
    const rows = inventory(ctx, definitions[step][2]);
    if (step === "ip-block") return rows.filter((r) => r.isRoot || !r.tenantId);
    if (step.endsWith("-allocation")) return rows.filter((r) => r.allocationConstraints?.some((c) => c.resourceType === (step === "compute-allocation" ? "InstanceType" : "IPBlock")));
    return rows;
  }
  function uniqueName(ctx, collection, stem) {
    const names = new Set(inventory(ctx, collection).map((r) => r.name));
    let name = stem, i = 2; while (names.has(name)) name = `${stem}-${i++}`; return name;
  }
  function defaults(ctx, step) {
    const first = (collection, predicate = ready) => inventory(ctx, collection).find(predicate);
    const siteId = ctx.site.id || "", tenantId = ctx.tenantId || "";
    const allocatedType = inventory(ctx, "allocations").filter(ready).flatMap((a) => a.allocationConstraints || []).find((c) => c.resourceType === "InstanceType")?.resourceTypeId;
    const type = first("instanceTypes", (r) => ready(r) && r.id === allocatedType) || first("instanceTypes"), vpc = first("vpcs"), os = first("operatingSystems");
    const rootBlock = first("ipBlocks", (r) => ready(r) && (r.isRoot || !r.tenantId));
    const block = first("ipBlocks", (r) => ready(r) && r.tenantId === tenantId);
    const name = (c, stem) => uniqueName(ctx, c, stem);
    switch (step) {
      case "expected-machine": return { name: name("expectedMachines", "managed-host"), siteId, bmcIpAddress: "", bmcMacAddress: "", chassisSerialNumber: "", defaultBmcUsername: "", defaultBmcPassword: "", ...(ctx.preparedMachine || {}), siteId };
      case "tenant-account": return { tenantOrg: ctx.tenantOrg || ctx.organization };
      case "instance-type": return { name: name("instanceTypes", "vm-cpu"), siteId, machineCapabilities: [], labels: {} };
      case "machine-association": return { machineIds: inventory(ctx, "machines").filter((m) => ready(m) && !m.instanceTypeId).slice(0, 1).map((m) => m.id) };
      case "compute-allocation": case "network-allocation": {
        const network = step === "network-allocation";
        return { name: name("allocations", network ? "onboarding-network" : "onboarding-compute"), siteId, tenantId,
          allocationConstraints: [{ resourceType: network ? "IPBlock" : "InstanceType", resourceTypeId: (network ? rootBlock : type)?.id || "", constraintType: "Reserved", constraintValue: network ? Math.min(30, Number(rootBlock?.prefixLength || 24) + 2) : 1 }] };
      }
      case "vpc": return { name: name("vpcs", "onboarding-vpc"), siteId, networkVirtualizationType: ctx.site.capabilities?.nativeNetworking ? "FNN" : "ETHERNET_VIRTUALIZER", ...(ctx.site.capabilities?.nativeNetworking && ctx.canTargetMachine ? { routingProfile: "internal" } : {}) };
      case "address-space": return { name: name("vpcPrefixes", "onboarding-prefix"), vpcId: vpc?.id || "", prefixLength: Math.min(vpc?.networkVirtualizationType === "FNN" ? 31 : 30, Number(block?.prefixLength || 26) + 1), [vpc?.networkVirtualizationType === "FNN" ? "ipBlockId" : "ipv4BlockId"]: block?.id || "" };
      case "operating-system": return { name: name("operatingSystems", ctx.preparedOS?.name || "rocky-onboarding"), type: "iPXE", ipxeScript: "", userData: "", isCloudInit: true, phoneHomeEnabled: false, allowOverride: true, ...(ctx.preparedOS || {}), name: name("operatingSystems", ctx.preparedOS?.name || "rocky-onboarding") };
      case "instance": {
        const prefix = inventory(ctx, vpc?.networkVirtualizationType === "FNN" ? "vpcPrefixes" : "subnets").find((r) => r.vpcId === vpc?.id && ready(r));
        return { name: name("instances", "rocky-onboarding"), siteId, instanceTypeId: type?.id || "", vpcId: vpc?.id || "", operatingSystemId: os?.id || "", interfaces: prefix ? [{ [vpc?.networkVirtualizationType === "FNN" ? "vpcPrefixId" : "subnetId"]: prefix.id, isPhysical: true }] : [], autoNetwork: false, phoneHomeEnabled: false };
      }
      case "infiniband": return { name: name("infinibandPartitions", "onboarding-ib"), siteId };
      case "nvlink": return { name: name("nvLinkLogicalPartitions", "onboarding-nvlink"), siteId };
      default: return {};
    }
  }
  function buildPlan(ctx, step, mode, id, body) {
    const def = definitions[step]; if (!def) throw Error("Unknown onboarding step");
    if (!ctx.site.id) throw Error("Select a Site before preparing this command.");
    let resource = def[1], args, note = "";
    if (mode === "verify") {
      if (step === "ip-block") { args = [resource, "list", "--site-id", ctx.site.id, "--all"]; note = "NICo creates provider blocks from Site fabric prefixes. This command checks the current result."; }
      else if (step === "machine-discovery" && !id) args = [resource, "list", "--site-id", ctx.site.id, "--all"];
      else if (step === "machine-association") { if (!id) throw Error("Select an Instance Type."); args = [resource, "machine-association", "get", id]; }
      else {
        if (!id) throw Error("No resource is available to verify yet.");
        resource = existing(ctx, step).find((r) => r.id === id)?.cliResource || resource;
        args = [resource, "get", id];
      }
      if (step === "site") note = "The Site agent registers the Site. This command verifies it without creating another Site.";
      if (step === "machine-discovery") note = "Scout and NICo perform discovery. Run this command again to check progress; it does not change machine state.";
      return { args, body: null, note, title: def[0] };
    }
    if (readOnly.has(step)) throw Error("This step is performed by the controller; use its verification command.");
    if (!body || Array.isArray(body) || typeof body !== "object") throw Error("Inputs must be a JSON object.");
    const required = (keys) => { for (const key of keys) if (body[key] === "" || body[key] === null || body[key] === undefined) throw Error(`Fill in ${key} before copying this command.`); };
    if (mode === "accept") { if (step !== "tenant-account" || !id) throw Error("Select a Tenant Account invitation."); return { args: [resource, "update", "--data-file", "-", id], body, note: "Run as the invited tenant organization to accept this invitation.", title: def[0] }; }
    if (step === "expected-machine") {
      required(["siteId", "bmcMacAddress", "chassisSerialNumber"]);
      if (inventory(ctx, "expectedMachines").some((r) => r.chassisSerialNumber === body.chassisSerialNumber || r.bmcMacAddress?.toLowerCase() === String(body.bmcMacAddress).toLowerCase())) throw Error("This machine is already declared. Verify it, or enter the identity of a new machine.");
    } else if (step === "tenant-account") required(["tenantOrg"]);
    else if (step === "machine-association") {
      if (!id) throw Error("Select an Instance Type.");
      if (!Array.isArray(body.machineIds) || !body.machineIds.length) throw Error("Select at least one available Machine.");
      if (body.machineIds.some((mid) => !inventory(ctx, "machines").some((m) => m.id === mid && ready(m) && !m.instanceTypeId))) throw Error("Only unassociated Ready or Reset Machines can be assigned.");
      return { args: [resource, "machine-association", "create", "--data-file", "-", id], body, title: def[0] };
    } else required(["name"]);
    if (body.siteId && body.siteId !== ctx.site.id) throw Error("Inputs must use the selected Site.");
    if (step.endsWith("-allocation")) {
      required(["siteId", "tenantId"]);
      if (body.tenantId !== ctx.tenantId) throw Error("Select the current tenant.");
      const c = body.allocationConstraints?.[0]; if (!c?.resourceTypeId || !Number.isInteger(c.constraintValue) || c.constraintValue < 1) throw Error("Select a capacity source and positive reservation.");
    }
    if (step === "address-space") {
      required(["vpcId", "prefixLength"]);
      const vpc = inventory(ctx, "vpcs").find((r) => r.id === body.vpcId && ready(r)); if (!vpc) throw Error("Select a Ready VPC.");
      resource = vpc.networkVirtualizationType === "FNN" ? "vpc-prefix" : "subnet";
      required([resource === "vpc-prefix" ? "ipBlockId" : "ipv4BlockId"]);
      const block = inventory(ctx, "ipBlocks").find((r) => r.id === (body.ipBlockId || body.ipv4BlockId) && r.tenantId === ctx.tenantId && ready(r));
      if (!block || !Number.isInteger(body.prefixLength) || body.prefixLength < block.prefixLength || body.prefixLength > (resource === "vpc-prefix" ? 31 : 30)) throw Error("Choose a tenant block and a prefix length within its available range.");
    }
    if (step === "operating-system") required(["ipxeScript"]);
    if (step === "nvlink" && !ctx.site.capabilities?.nvLinkPartition) throw Error("This Site does not advertise NVLink partition support.");
    if (step === "instance") {
      required(["siteId", "vpcId", "operatingSystemId"]);
      if (Boolean(body.instanceTypeId) === Boolean(body.machineId)) throw Error("Choose exactly one capacity source: an Instance Type or a Machine.");
      if (body.machineId && !ctx.canTargetMachine) throw Error("Targeted instance creation is not enabled for this tenant at this Site.");
      if (!body.autoNetwork && !body.interfaces?.length) throw Error("Choose a VPC with Ready address space before launching.");
      const vpc = inventory(ctx, "vpcs").find((r) => r.id === body.vpcId);
      if (body.interfaces?.some((i) => !inventory(ctx, i.vpcPrefixId ? "vpcPrefixes" : "subnets").some((p) => p.id === (i.vpcPrefixId || i.subnetId) && p.vpcId === vpc?.id))) throw Error("Every interface must use address space from the selected VPC.");
    }
    return { args: [resource, "create", "--data-file", "-"], body, title: def[0], note: "This creates a resource when you run it in your terminal. Refresh onboarding afterward to observe NICo's result." };
  }
  function command(plan) {
    const cli = `nicocli --config "$HOME/.nico/config.dante.yaml" ${plan.args.map(quote).join(" ")}`;
    return plan.body === null ? cli : `printf '%s\\n' ${quote(JSON.stringify(plan.body, null, 2))} | \\\n  ${cli}`;
  }
  function config(ctx) {
    return JSON.stringify({ api: { base: new URL(ctx.runtime.nicoApiBasePath || "/proxy/nico-rest/", ctx.origin).href.replace(/\/$/, ""), org: ctx.organization, name: "nico" }, auth: ctx.runtime.developmentAuthEnabled ? { token: "dante-development-proxy" } : {} }, null, 2) + "\n";
  }
  function setupCommand(ctx, build) {
    const target = '"$HOME/.local/bin/nicocli"', path = '"$HOME/.nico/config.dante.yaml"';
    return `(\nset -eu\numask 077\nmkdir -p "$HOME/.local/bin" "$HOME/.nico"\n# Preserve an existing CLI configuration.\nif [ -e ${path} ]; then\n  echo 'config.dante.yaml already exists; inspect it before replacing it.' >&2\n  exit 1\nfi\ncurl --fail --location --output "$HOME/.local/bin/nicocli.download" ${quote(new URL(build.url, ctx.origin).href)}\nprintf '%s\\n' ${quote(build.sha256 + '  ')}"$HOME/.local/bin/nicocli.download" | ${build.platform.startsWith("darwin") ? "shasum -a 256 -c -" : "sha256sum -c -"}\nchmod 755 "$HOME/.local/bin/nicocli.download"\nmv "$HOME/.local/bin/nicocli.download" ${target}\nprintf '%s\\n' ${quote(config(ctx).trimEnd())} > ${path}\nexport PATH="$HOME/.local/bin:$PATH"\nnicocli --version\nnicocli --config ${path} site get ${quote(ctx.site.id)}\n) && export PATH="$HOME/.local/bin:$PATH"`;
  }
  function download(name, text, type = "text/plain") {
    const url = URL.createObjectURL(new Blob([text], { type })); const a = document.createElement("a"); a.href = url; a.download = name; a.click(); setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  async function copy(text, status) {
    try {
      if (navigator.clipboard?.writeText) await navigator.clipboard.writeText(text);
      else { const field = document.createElement("textarea"); field.value = text; field.style.position = "fixed"; field.style.opacity = "0"; document.body.append(field); field.select(); const ok = document.execCommand("copy"); field.remove(); if (!ok) throw Error("Clipboard unavailable"); }
      status.textContent = "Copied. Paste into your terminal.";
    } catch { status.textContent = "Clipboard is unavailable here. Select the command or download the script."; }
  }
  const labels = { type: "Boot type", isCloudInit: "Use cloud-init", phoneHomeEnabled: "Enable phone home", allowOverride: "Allow instance overrides", autoNetwork: "Automatic networking", networkVirtualizationType: "Network virtualization", routingProfile: "Routing profile", labels: "Labels", siteId: "Site", tenantId: "Tenant", tenantOrg: "Tenant organization", instanceTypeId: "Instance Type", machineId: "Machine", vpcId: "VPC", operatingSystemId: "Operating System", ipBlockId: "Tenant IP block", ipv4BlockId: "Tenant IPv4 block", prefixLength: "Prefix length", bmcIpAddress: "BMC address", bmcMacAddress: "BMC MAC", chassisSerialNumber: "Chassis serial", defaultBmcUsername: "BMC username", defaultBmcPassword: "BMC password", ipxeScript: "iPXE script", userData: "Cloud-init", machineIds: "Machines", allocationConstraints: "Capacity reservation", interfaces: "Network interfaces", machineCapabilities: "Machine capabilities", name: "Name", description: "Description" };
  function options(ctx, key) {
    const collections = { siteId: "sites", tenantId: "tenants", instanceTypeId: "instanceTypes", machineId: "machines", machineIds: "machines", vpcId: "vpcs", operatingSystemId: "operatingSystems", ipBlockId: "ipBlocks", ipv4BlockId: "ipBlocks" };
    if (key === "tenantId") return [{ id: ctx.tenantId, name: ctx.tenantOrg || ctx.tenantId }];
    if (!collections[key]) return null;
    return inventory(ctx, collections[key]).filter((r) => key === "siteId" ? r.id === ctx.site.id : key === "machineIds" ? ready(r) && !r.instanceTypeId : key === "machineId" ? ready(r) && !r.instanceId : ["ipBlockId", "ipv4BlockId"].includes(key) ? ready(r) && r.tenantId === ctx.tenantId : ready(r));
  }
  function field(ctx, key, value) {
    const choices = options(ctx, key), title = labels[key] || key.replace(/([A-Z])/g, " $1");
    let input;
    if (key === "machineIds") {
      return `<fieldset class="cli-machine-options"><legend>Machines</legend>${choices.length ? choices.map((m) => {
        const name = inventory(ctx, "expectedMachines").find((e) => e.machineId === m.id)?.name || m.name || "Available Machine";
        return `<label class="cli-machine-option"><input type="checkbox" name="machineIds" value="${esc(m.id)}" ${value.includes(m.id) ? "checked" : ""}><span><strong>${esc(name)}</strong><small>${esc(m.id)}</small></span></label>`;
      }).join("") : '<p class="cli-read-note">No unassociated Ready Machines are available at this Site.</p>'}</fieldset>`;
    }
    if (choices) {
      const multiple = Array.isArray(value), selected = new Set(multiple ? value : [value]);
      input = `<select name="${esc(key)}" ${multiple ? 'multiple size="4"' : ""}><option value="" ${value ? "" : "selected"}>Select ${esc(title.toLowerCase())}</option>${choices.map((r) => `<option value="${esc(r.id)}" ${selected.has(r.id) ? "selected" : ""}>${esc(r.name || r.id)}${r.name ? ` · ${esc(r.id)}` : ""}</option>`).join("")}</select>`;
    } else if (typeof value === "boolean") input = `<select name="${esc(key)}"><option value="true" ${value ? "selected" : ""}>Yes</option><option value="false" ${!value ? "selected" : ""}>No</option></select>`;
    else if (typeof value === "object" || ["ipxeScript", "userData"].includes(key)) input = `<textarea name="${esc(key)}" rows="${["ipxeScript", "userData"].includes(key) ? 6 : 4}" spellcheck="false">${esc(typeof value === "object" ? JSON.stringify(value, null, 2) : value)}</textarea>`;
    else input = `<input name="${esc(key)}" type="${typeof value === "number" ? "number" : key === "defaultBmcPassword" ? "password" : "text"}" value="${esc(value)}" autocomplete="off">`;
    return `<label class="cli-field"><span>${esc(title)}</span>${input}</label>`;
  }
  function modal(title) {
    document.getElementById("nico-cli-dialog")?.remove();
    const root = document.createElement("div"); root.id = "nico-cli-dialog";
    root.innerHTML = `<div class="modal-backdrop"><section class="modal-card cli-card" role="dialog" aria-modal="true" aria-labelledby="cli-title"><div class="modal-head"><div><div class="drawer-eyebrow">Run in your terminal</div><h2 id="cli-title">${esc(title)}</h2></div><button class="close-button" aria-label="Close CLI dialog">×</button></div><div class="cli-content"></div></section></div>`;
    const prior = document.activeElement;
    const close = () => { root.remove(); prior?.focus(); };
    root.querySelector(".close-button").onclick = close;
    root.addEventListener("keydown", (e) => {
      if (e.key === "Escape") close();
      if (e.key === "Tab") { const all = [...root.querySelectorAll('button:not(:disabled),input,textarea,select,a[href]')].filter((x) => x.offsetParent !== null); const first = all[0], last = all.at(-1); if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last?.focus(); } else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first?.focus(); } }
    });
    document.body.append(root); root.querySelector(".close-button").focus(); return root;
  }
  async function open(ctx, step) {
    if (step === "setup") return openSetup(ctx);
    if (step === "ssh") return openSSH(ctx);
    const root = modal(definitions[step]?.[0] || "Onboarding command"), content = root.querySelector(".cli-content");
    content.innerHTML = '<p role="status">Preparing inputs from current NICo inventory…</p>';
    let preparedError = "";
    if (step === "expected-machine" || step === "operating-system") {
      const url = step === "expected-machine" ? ctx.runtime.preparedMachineURL : ctx.runtime.preparedOSURL;
      if (url) try { const r = await fetch(url, { cache: "no-store" }); if (!r.ok) throw Error("Prepared inputs are unavailable"); ctx = { ...ctx, [step === "expected-machine" ? "preparedMachine" : "preparedOS"]: await r.json() }; } catch { preparedError = "Prepared inputs could not be loaded. Fill the missing fields to create a command."; }
    }
    if (!root.isConnected) return;
    const rows = existing(ctx, step); let mode = rows.length || readOnly.has(step) ? "verify" : "create", id = rows[0]?.id || "", body = defaults(ctx, step);
    const invited = step === "tenant-account" && rows.some((r) => String(r.status).toLowerCase() === "invited");
    if (invited) { mode = "accept"; id = rows.find((r) => String(r.status).toLowerCase() === "invited").id; body = {}; }
    let current = "";
    function render() {
      root.querySelector(".cli-card").dataset.mode = mode;
      root.querySelector(".cli-footer")?.remove();
      content.innerHTML = `<p class="cli-intro">Inputs come from <strong>${esc(ctx.site.name)}</strong> · ${esc(ctx.organization)}. Edit them below, then run the command in your terminal.</p><div class="cli-controls"><label class="cli-field"><span>Action</span><select data-cli-mode><option value="verify" ${mode === "verify" ? "selected" : ""}>Verify existing resource</option>${readOnly.has(step) ? "" : `<option value="create" ${mode === "create" ? "selected" : ""}>${step === "machine-association" ? "Associate available Machines" : "Create new resource"}</option>`}${invited ? `<option value="accept" ${mode === "accept" ? "selected" : ""}>Accept invitation</option>` : ""}</select></label>${mode !== "create" || step === "machine-association" ? `<label class="cli-field"><span>${step === "machine-association" ? "Instance Type" : "Resource"}</span><select data-cli-resource>${rows.length ? rows.map((r) => `<option value="${esc(r.id)}" ${r.id === id ? "selected" : ""}>${esc(r.name || r.tenantOrg || r.id)} · ${esc(r.status || "")}</option>`).join("") : '<option value="">No resource returned yet</option>'}</select></label>` : ""}</div><div class="cli-columns"><form class="cli-inputs">${mode === "verify" ? '<p class="cli-read-note">This command reads the selected resource. It does not create a duplicate or change its state.</p>' : `<h3 class="cli-section-title">Inputs</h3>${preparedError ? `<p class="inline-alert">${esc(preparedError)}</p>` : ""}${Object.entries(body).map(([k, v]) => field(ctx, k, v)).join("")}${step === "instance" ? '<p class="cli-read-note">Capacity uses the selected Instance Type. NICo chooses a Machine from that pool.</p>' : ""}`}</form><div class="cli-preview"><div class="cli-preview-head"><strong>CLI command</strong><span>nicocli · REST API</span></div><pre data-cli-command tabindex="0"></pre><p class="cli-note" data-cli-note></p><p class="inline-alert" role="alert" hidden></p></div></div>`;
      content.insertAdjacentHTML("afterend", `<footer class="cli-footer"><button class="button button-small" data-cli-setup>CLI download &amp; setup</button><div class="cli-actions"><button class="button button-primary" data-cli-copy>Copy command</button><button class="button" data-cli-script>Download script</button>${mode !== "verify" ? '<button class="button" data-cli-inputs>Download inputs</button>' : ""}</div><p class="cli-status" role="status"></p></footer>`);
      content.querySelector("[data-cli-mode]").onchange = (e) => { mode = e.target.value; body = mode === "accept" ? {} : defaults(ctx, step); render(); content.scrollTop = 0; };
      const select = content.querySelector("[data-cli-resource]"); if (select) select.onchange = (e) => { id = e.target.value; update(); };
      const form = content.querySelector("form"); form.onsubmit = (e) => e.preventDefault();
      form.oninput = update; form.onchange = (e) => {
        if (e.target.name === "vpcId" && ["address-space", "instance"].includes(step)) {
          readForm(); const vpc = inventory(ctx, "vpcs").find((r) => r.id === body.vpcId);
          if (step === "address-space") { const block = body.ipBlockId || body.ipv4BlockId || ""; delete body.ipBlockId; delete body.ipv4BlockId; body[vpc?.networkVirtualizationType === "FNN" ? "ipBlockId" : "ipv4BlockId"] = block; }
          else { const p = inventory(ctx, vpc?.networkVirtualizationType === "FNN" ? "vpcPrefixes" : "subnets").find((r) => r.vpcId === vpc?.id && ready(r)); body.interfaces = p ? [{ [vpc?.networkVirtualizationType === "FNN" ? "vpcPrefixId" : "subnetId"]: p.id, isPhysical: true }] : []; }
          render();
        } else update();
      };
      root.querySelector("[data-cli-copy]").onclick = () => copy(current, root.querySelector(".cli-status"));
      root.querySelector("[data-cli-script]").onclick = () => download(`${step}.sh`, `#!/bin/sh\nset -eu\n${current}\n`);
      const inputs = root.querySelector("[data-cli-inputs]"); if (inputs) inputs.onclick = () => download(`${step}.json`, JSON.stringify(body, null, 2) + "\n", "application/json");
      root.querySelector("[data-cli-setup]").onclick = () => openSetup(ctx);
      update();
    }
    function readForm() {
      if (mode === "verify") return;
      for (const [key, value] of Object.entries(body)) {
        if (key === "machineIds") { body[key] = [...content.querySelectorAll('[name="machineIds"]:checked')].map((el) => el.value); continue; }
        const el = content.querySelector(`[name="${key}"]`); if (!el) continue;
        body[key] = el.multiple ? [...el.selectedOptions].map((o) => o.value).filter(Boolean) : typeof value === "boolean" ? el.value === "true" : typeof value === "number" ? (el.value === "" ? NaN : Number(el.value)) : typeof value === "object" ? JSON.parse(el.value) : el.value;
      }
    }
    function update() {
      const error = content.querySelector('[role="alert"]'), pre = content.querySelector("[data-cli-command]");
      try { readForm(); const plan = buildPlan(ctx, step, mode, id, body); current = command(plan); pre.textContent = current; content.querySelector("[data-cli-note]").textContent = plan.note || ""; error.hidden = true; root.querySelectorAll("[data-cli-copy],[data-cli-script],[data-cli-inputs]").forEach((b) => { b.disabled = false; }); }
      catch (e) { current = ""; pre.textContent = "Complete the inputs to prepare a runnable command."; error.textContent = e.message; error.hidden = false; root.querySelectorAll("[data-cli-copy],[data-cli-script],[data-cli-inputs]").forEach((b) => { b.disabled = true; }); }
    }
    render();
  }
  async function openSetup(ctx) {
    const root = modal("CLI download & setup"), content = root.querySelector(".cli-content");
    content.innerHTML = '<p role="status">Loading available CLI builds…</p>';
    let builds = [];
    try { const r = await fetch((ctx.runtime.onboardingCLIURL || "./cli/") + "downloads", { cache: "no-store" }); if (r.ok) builds = await r.json(); } catch { /* Show an explicit unavailable state below. */ }
    if (!root.isConnected) return;
    const names = { "darwin-arm64": "macOS · Apple silicon", "darwin-amd64": "macOS · Intel", "linux-arm64": "Linux · ARM64 / Spark", "linux-amd64": "Linux · x86-64" };
    content.innerHTML = `<p class="cli-intro">Install nicocli and connect it to <strong>${esc(ctx.site.name)}</strong>. The config uses ${esc(ctx.organization)} at <span class="mono">${esc(new URL(ctx.runtime.nicoApiBasePath || "/proxy/nico-rest/", ctx.origin).href)}</span>.</p>${!ctx.runtime.developmentAuthEnabled ? '<p class="inline-alert">This environment requires your own authentication. Download the config, configure your approved token or login method, then verify the connection.</p>' : '<p class="cli-read-note">This lab uses DANTE’s existing development login. No separate login is needed.</p>'}<div class="cli-setup-options"><label class="cli-field"><span>Your computer</span><select data-cli-platform>${builds.map((b) => `<option value="${esc(b.platform)}">${esc(names[b.platform] || b.platform)}</option>`).join("")}</select></label><div class="cli-actions"><a class="button" data-cli-binary download>Download CLI</a><button class="button" data-cli-config>Download config</button></div></div><p class="cli-read-note">The setup command downloads the selected binary, checks its SHA-256, and writes a private config. It preserves an existing config. Keep <span class="mono">~/.local/bin</span> on your PATH in new terminals.</p><div class="cli-preview"><div class="cli-preview-head"><strong>Download, configure, and verify</strong></div><pre data-cli-command tabindex="0"></pre></div>`;
    content.insertAdjacentHTML("afterend", `<footer class="cli-footer cli-footer-setup"><div class="cli-actions"><button class="button button-primary" data-cli-copy>Copy setup command</button><button class="button" data-cli-script>Download setup script</button></div><p class="cli-status" role="status"></p></footer>`);
    const select = content.querySelector("select"), pre = content.querySelector("pre"), link = content.querySelector("a");
    let script = "";
    function update() { const build = builds.find((b) => b.platform === select.value); if (!build) { pre.textContent = "No CLI builds are configured on this DANTE deployment. Ask the operator to configure cli_download_directory."; link.removeAttribute("href"); root.querySelectorAll("[data-cli-copy],[data-cli-script]").forEach((b) => { b.disabled = true; }); return; } link.href = build.url; script = setupCommand(ctx, build); pre.textContent = script; }
    select.onchange = update;
    content.querySelector("[data-cli-config]").onclick = () => download("config.dante.yaml", config(ctx), "application/yaml");
    root.querySelector("[data-cli-copy]").onclick = () => copy(script, root.querySelector(".cli-status"));
    root.querySelector("[data-cli-script]").onclick = () => download("setup-nicocli.sh", `#!/bin/sh\n${script}\n`);
    update();
  }
  function sshAddresses(instance) {
    return [...new Set((instance?.interfaces || []).flatMap((i) => i.ipAddresses || (i.ipAddress ? [i.ipAddress] : [])))];
  }
  function sshCommand(ctx, instance, address, user) {
    if (!instance || !ready(instance)) throw Error("Wait for a Ready Instance before connecting.");
    if (!sshAddresses(instance).includes(address)) throw Error("Select an address returned for this Instance.");
    if (!/^[a-z_][a-z0-9_-]*[$]?$/i.test(user)) throw Error("Enter a valid guest username.");
    if (!/^[0-9a-f:.]+$/i.test(address)) throw Error("NICo has not returned a usable IP address.");
    return `ssh ${quote(user + "@" + address)}`;
  }
  function openSSH(ctx) {
    const root = modal("SSH into an Instance"), content = root.querySelector(".cli-content");
    root.querySelector(".cli-card").dataset.mode = "verify";
    const instances = inventory(ctx, "instances").filter(ready);
    content.innerHTML = `<p class="cli-intro">Finish onboarding by signing in to your Instance. Choose the Instance and copy its connection command.</p><div class="cli-controls"><label class="cli-field"><span>Instance</span><select data-ssh-instance>${instances.length ? instances.map((i) => `<option value="${esc(i.id)}">${esc(i.name || i.id)}</option>`).join("") : '<option value="">Waiting for a Ready Instance</option>'}</select></label><label class="cli-field"><span>Guest username</span><input data-ssh-user value="${esc(ctx.runtime.instanceSSHUser || "rocky")}" autocomplete="off"></label><label class="cli-field"><span>Instance address</span><select data-ssh-address></select></label><div class="cli-field"><span>Connection</span><div class="cli-connection-route">Direct SSH</div></div></div><div class="cli-preview"><div class="cli-preview-head"><strong>SSH command</strong><span>Final onboarding step</span></div><pre data-cli-command tabindex="0"></pre><p class="cli-note">Example command. Use your own SSH key and a terminal with network access to this Instance. The guest username depends on the OS image.</p><p class="inline-alert" role="alert" hidden></p></div>`;
    content.insertAdjacentHTML("afterend", '<footer class="cli-footer cli-footer-setup"><div class="cli-actions"><button class="button button-primary" data-cli-copy>Copy SSH command</button><button class="button" data-cli-script>Download SSH script</button></div><p class="cli-status" role="status"></p></footer>');
    const selector = content.querySelector("[data-ssh-instance]"), addresses = content.querySelector("[data-ssh-address]"), username = content.querySelector("[data-ssh-user]"); let current = "";
    function updateAddresses() { const instance = instances.find((i) => i.id === selector.value); addresses.innerHTML = sshAddresses(instance).map((address) => `<option value="${esc(address)}">${esc(address)}</option>`).join("") || '<option value="">Address not assigned yet</option>'; update(); }
    function update() {
      const error = content.querySelector('[role="alert"]');
      try { current = sshCommand(ctx, instances.find((i) => i.id === selector.value), addresses.value, username.value); content.querySelector("pre").textContent = current; error.hidden = true; root.querySelectorAll("[data-cli-copy],[data-cli-script]").forEach((b) => { b.disabled = false; }); }
      catch(e) { current = ""; content.querySelector("pre").textContent = "The connection command will appear when the Instance and address are ready."; error.textContent = e.message; error.hidden = false; root.querySelectorAll("[data-cli-copy],[data-cli-script]").forEach((b) => { b.disabled = true; }); }
    }
    selector.onchange = updateAddresses; addresses.onchange = update; username.oninput = update;
    root.querySelector("[data-cli-copy]").onclick = () => copy(current, root.querySelector(".cli-status"));
    root.querySelector("[data-cli-script]").onclick = () => download("ssh-instance.sh", `#!/bin/sh\n${current}\n`);
    updateAddresses();
  }
  const api = { definitions, defaults, existing, buildPlan, command, config, setupCommand, quote, sshCommand, sshAddresses, open };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.NICO_CLI = api;
})(typeof window !== "undefined" ? window : globalThis);
