// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function exposeBulkOnboarding(root) {
  "use strict";
  const defaults = typeof module !== "undefined" && module.exports ? require("./onboarding-defaults") : root.NICO_ONBOARDING_DEFAULTS;
  const requiredCollections = ["sites", "machines", "tenantAccounts", "instanceTypes", "allocations", "ipBlocks", "vpcs", "subnets", "vpcPrefixes", "operatingSystems", "instances"];
  const ready = (item) => item?.status === "Ready";
  const free = (machine) => ["Ready", "Reset"].includes(machine.status) && !machine.instanceId && !machine.tenantId
    && machine.allocationStatus !== "Allocated" && !machine.isAssigned && machine.isUsableByTenant !== false
    && machine.health?.status !== "Degraded" && !(machine.health?.alertCount > 0)
    && (machine.isUsableByTenant === true || machine.health?.status === "Healthy");
  const constraint = (allocation, type, id) => allocation.allocationConstraints?.find((entry) => entry.resourceType === type && entry.resourceTypeId === id);
  const capabilityFields = ["type", "name", "frequency", "capacity", "vendor", "count", "inactiveDevices", "deviceType"];

  function assertInventory(data) {
    const missing = requiredCollections.find((collection) => !Array.isArray(data[collection])
      || data.loadWarnings?.some((warning) => warning.resource === collection));
    if (missing) throw new Error(`Refresh complete ${missing} inventory before preparing resources.`);
  }

  function preflight(data, context, siteId) {
    if (!context.providerAdmin || !context.tenantAdmin || !context.currentProviderId || !context.currentTenantId || !context.currentTenantOrg) {
      throw new Error("Bulk setup requires Provider admin and Tenant admin access for the current organization. Individual steps remain available below.");
    }
    assertInventory(data);
    const site = data.sites.find((item) => item.id === siteId);
    if (!site || site.status !== "Registered" || site.isOnline === false || site.infrastructureProviderId !== context.currentProviderId) {
      throw new Error("Select an online, Registered site owned by the current provider.");
    }
    const machines = data.machines.filter((item) => item.siteId === siteId && free(item));
    // Prefer hardware already associated with a type reserved for this tenant.
    const machine = machines.find((item) => data.allocations.some((allocation) => allocation.siteId === siteId
      && allocation.tenantId === context.currentTenantId && allocation.status === "Registered"
      && constraint(allocation, "InstanceType", item.instanceTypeId))) || machines[0];
    return { site, machine };
  }

  // The journal contains IDs, names and progress only. Never retain boot scripts,
  // credentials or request bodies. An uncertain write is reconciled, never replayed.
  async function run({ client, data: initialData, context, siteId, refresh, journal, save, onProgress = () => {}, describeError = (error) => error.message, intervalMs = 1500, maxAttempts = 80, timeoutMs = 120000 }) {
    let data = initialData;
    let submittedBody = null;
    const persist = () => { save(journal); onProgress(journal); };
    const reload = async () => { data = await refresh(); assertInventory(data); };
    const atSite = (item) => item.siteId === siteId;
    const owned = (item) => atSite(item) && item.tenantId === context.currentTenantId;
    const providerOwned = (item) => atSite(item) && (!item.infrastructureProviderId || item.infrastructureProviderId === context.currentProviderId);
    const announce = (key, label, state, item) => {
      journal.steps[key] = { ...journal.steps[key], label, state, ...(item?.id ? { id: item.id, name: item.name || item.id } : {}) };
      persist();
    };
    const wait = async (key, label, find, done, observe) => {
      const deadline = Date.now() + timeoutMs;
      for (let attempt = 0; attempt < maxAttempts && Date.now() < deadline; attempt += 1) {
        let item = find();
        if (item && /^(Error|Failed|Deleting|Terminating)$/i.test(item.status)) throw new Error(`${label}: ${item.name || item.id} is ${item.status}. Resolve it before retrying.`);
        if (item && done(item)) return item;
        announce(key, label, !item && journal.steps[key]?.pending ? "Checking earlier request" : "Waiting", item);
        if (observe && item?.id) await observe(item.id);
        await new Promise((resolve) => setTimeout(resolve, intervalMs));
        await reload();
      }
      throw new Error(`${label} has not converged yet. Progress is saved; retry to check the same resources.`);
    };
    const ensure = async (key, label, collection, eligible, body, create, done = ready, observe = (id) => client.get(collection, id)) => {
      const saved = journal.steps[key];
      let item = saved?.id ? data[collection].find((entry) => entry.id === saved.id) : null;
      if (item && !eligible(item)) throw new Error(`${label}: the saved resource no longer matches this setup. Review it before continuing.`);
      if (!saved?.id) {
        const matches = data[collection].filter((entry) => eligible(entry) && (!saved?.pending || !saved.name || entry.name === saved.name));
        if (saved?.pending && matches.length > 1) throw new Error(`${label}: multiple resources match the unfinished request. Review them before continuing.`);
        item = matches.find(done) || matches[0];
      }
      if (!item && !saved?.pending && !saved?.id) {
        journal.steps[key] = { label, state: "Creating", pending: true, name: body.name || "" };
        persist(); // Durable before the first possible side effect.
        try {
          submittedBody = body;
          const response = await create(body);
          if (!response?.id || typeof response.id !== "string") throw new Error(`${label}: creation returned no resource ID; refresh and retry to reconcile it.`);
          journal.steps[key].id = response.id;
          journal.steps[key].created = true;
          persist();
        } catch (error) {
          if ([400, 401, 403, 404, 409, 422].includes(error.status)) {
            journal.steps[key].pending = false;
            journal.steps[key].rejectedStatus = error.status;
            persist();
          }
          throw error;
        }
      } else if (item) {
        journal.steps[key] = { ...saved, label, id: item.id, name: item.name || item.id };
        persist();
      }
      const find = () => {
        const record = journal.steps[key];
        const candidate = data[collection].find((entry) => record.id ? entry.id === record.id : eligible(entry) && (!record.name || entry.name === record.name));
        if (candidate && !eligible(candidate)) throw new Error(`${label}: returned resource has unexpected ownership or dependencies.`);
        return candidate;
      };
      if (journal.steps[key].id) await observe(journal.steps[key].id);
      await reload();
      item = await wait(key, label, find, done, observe);
      journal.steps[key].pending = false;
      announce(key, label, journal.steps[key].created ? "Created" : "Reused", item);
      return item;
    };
    const name = (workflow) => defaults.values(workflow, { data, siteId, tenantOrg: context.currentTenantOrg }).name;
    let activeStep = "hardware";
    try {
      journal.steps ||= {};
      journal.complete = false;
      // Older builds recorded a definite allocation conflict as an uncertain
      // request. Preserve genuinely ambiguous writes, but unlock this rejected one.
      if (!journal.steps.network?.id && journal.steps.network?.pending
        && /^NICo API POST \S*\/allocation returned 409$/.test(journal.error || "")) {
        journal.steps.network.pending = false;
        journal.steps.network.rejectedStatus = 409;
      }
      delete journal.error;
      delete journal.waitingForCapacity;
      await reload();
      const checked = preflight(data, context, siteId);
      const site = checked.site;
      announce("site", "Registered site", "Reused", site);
      const allocationScope = (item) => owned(item) && (!item.infrastructureProviderId || item.infrastructureProviderId === context.currentProviderId);
      activeStep = "root";
      const virtualization = site.capabilities?.nativeNetworking === true ? "FNN" : "ETHERNET_VIRTUALIZER";
      const maximumPrefix = virtualization === "FNN" ? 31 : 30;
      const validPrefixSize = (block) => Number.isInteger(block.prefixLength) && block.prefixLength >= 1 && block.prefixLength <= maximumPrefix;
      const rootScope = (item) => providerOwned(item) && item.isRoot === true && item.protocolVersion === "IPv4" && validPrefixSize(item);
      const vpcScope = (item) => owned(item) && item.networkVirtualizationType === virtualization;
      const addressCollection = virtualization === "FNN" ? "vpcPrefixes" : "subnets";
      const addressBlockField = virtualization === "FNN" ? "ipBlockId" : "ipv4BlockId";
      const usableAddress = (item) => owned(item) && ready(item)
        && (item.usageStats?.availableIPs == null || Number(item.usageStats.availableIPs) > 0);
      const existingChain = (blockId) => {
        for (const vpc of data.vpcs.filter((item) => vpcScope(item) && ready(item))) {
          const address = data[addressCollection].find((item) => usableAddress(item) && item.vpcId === vpc.id && item[addressBlockField] === blockId);
          if (address) return { vpc, address };
        }
        return null;
      };
      const networks = data.allocations.filter((item) => allocationScope(item) && item.status === "Registered")
        .flatMap((allocation) => (allocation.allocationConstraints || []).filter((entry) => entry.resourceType === "IPBlock").map((entry) => {
          const root = data.ipBlocks.find((block) => block.id === entry.resourceTypeId && rootScope(block) && ready(block));
          const block = data.ipBlocks.find((block) => block.id === entry.derivedResourceId && owned(block)
            && block.protocolVersion === "IPv4" && validPrefixSize(block) && ready(block));
          return root && block ? { allocation, root, block, chain: existingChain(block.id) } : null;
        })).filter(Boolean);
      const completeNetwork = networks.find((item) => item.chain);
      const priorNetwork = completeNetwork || networks[0];
      const earlierNetwork = journal.steps.network;
      // A retry can overwrite the original conflict message in an old journal.
      // Never infer rejection or repeat that request. A complete existing chain
      // can satisfy this setup independently; retain the unknown request separately.
      if (completeNetwork && earlierNetwork?.pending && !earlierNetwork.id && earlierNetwork.name
        && !data.allocations.some((item) => allocationScope(item) && item.name === earlierNetwork.name)
        && !journal.steps.root?.created && !journal.steps.root?.pending
        && !journal.steps.vpc?.id && !journal.steps.vpc?.pending
        && !journal.steps.address?.id && !journal.steps.address?.pending && !journal.steps.tenantBlock?.id) {
        journal.unresolvedRequests ||= [];
        if (!journal.unresolvedRequests.some((request) => request.step === "network" && request.name === earlierNetwork.name && request.rootId === journal.steps.root?.id)) {
          journal.unresolvedRequests.push({ step: "network", name: earlierNetwork.name, rootId: journal.steps.root?.id || "", state: "Outcome unknown" });
        }
        journal.steps.root = { id: completeNetwork.root.id };
        journal.steps.network = { id: completeNetwork.allocation.id, label: "Network allocation", state: "Reused" };
        persist();
      }
      // Reconsider a reused root only before any network write was accepted or
      // became ambiguous. Prefer a complete existing chain over reserving more IPs.
      const canChooseRoot = !journal.steps.root?.id || (!journal.steps.root.created && !journal.steps.root.pending
        && !journal.steps.network?.id && !journal.steps.network?.pending && !journal.steps.vpc?.id
        && !journal.steps.address?.id && !journal.steps.tenantBlock?.id);
      if (canChooseRoot && priorNetwork) journal.steps.root = { id: priorNetwork.root.id };
      const rootDefaults = defaults.values("create-ip-block", { data, siteId });
      const rootBlock = await ensure("root", "Provider IP Block", "ipBlocks", rootScope,
        { ...rootDefaults, siteId }, (body) => {
          if (!body.prefix) throw new Error("No unused demo IPv4 prefix is available; create a provider block manually.");
          return client.createIPBlock(body);
        });
      const accountScope = (account) => account.infrastructureProviderId === context.currentProviderId
        && account.tenantOrg === context.currentTenantOrg && (!account.tenantId || account.tenantId === context.currentTenantId);
      activeStep = "account";
      const account = await ensure("account", "Tenant relationship", "tenantAccounts", accountScope,
        { tenantOrg: context.currentTenantOrg }, (body) => client.createTenantAccount(body), (item) => item.status === "Invited" || ready(item) && item.tenantId === context.currentTenantId);
      if (account.status !== "Ready") {
        announce("account", "Tenant relationship", "Accepting invitation", account);
        await client.updateTenantAccount(account.id, {});
        await reload();
        await wait("account", "Tenant relationship", () => data.tenantAccounts.find((item) => item.id === account.id && accountScope(item)),
          (item) => ready(item) && item.tenantId === context.currentTenantId, (id) => client.getTenantAccount(id));
        announce("account", "Tenant relationship", "Ready", account);
      }
      activeStep = "network";
      const network = await ensure("network", "Network allocation", "allocations", (item) => allocationScope(item) && Boolean(constraint(item, "IPBlock", rootBlock.id)) && Number(constraint(item, "IPBlock", rootBlock.id).constraintValue) <= maximumPrefix,
        { name: name("create-network-allocation"), tenantId: context.currentTenantId, siteId, allocationConstraints: [{ resourceType: "IPBlock", resourceTypeId: rootBlock.id, constraintType: "Reserved", constraintValue: Math.max(24, rootBlock.prefixLength) }] },
        (body) => client.createAllocation(body), (item) => item.status === "Registered" && Boolean(constraint(item, "IPBlock", rootBlock.id)?.derivedResourceId));
      activeStep = "tenantBlock";
      const blockId = constraint(network, "IPBlock", rootBlock.id).derivedResourceId;
      const block = await wait("tenantBlock", "Tenant IP Block", () => data.ipBlocks.find((item) => item.id === blockId && owned(item) && item.protocolVersion === "IPv4"), ready, (id) => client.getIPBlock(id));
      if (!validPrefixSize(block)) throw new Error(`The tenant IP Block cannot provide an IPv4 address space for ${virtualization}. Select a block of /${maximumPrefix} or larger.`);
      announce("tenantBlock", "Tenant IP Block", "Ready", block);
      activeStep = "vpc";
      const existing = existingChain(block.id);
      if (existing && !journal.steps.vpc?.id && !journal.steps.vpc?.pending) journal.steps.vpc = { id: existing.vpc.id };
      const vpc = await ensure("vpc", "VPC", "vpcs", (item) => owned(item) && item.networkVirtualizationType === virtualization,
        { name: name("create-vpc"), siteId, labels: {}, networkVirtualizationType: virtualization }, (body) => client.createVPC(body));
      activeStep = "address";
      const fnn = vpc.networkVirtualizationType === "FNN";
      const collection = fnn ? "vpcPrefixes" : "subnets";
      const blockField = fnn ? "ipBlockId" : "ipv4BlockId";
      if (existing?.vpc.id === vpc.id && !journal.steps.address?.id && !journal.steps.address?.pending) journal.steps.address = { id: existing.address.id };
      const address = await ensure("address", fnn ? "VPC Prefix" : "Subnet", collection, (item) => owned(item) && item.vpcId === vpc.id && item[blockField] === block.id,
        { name: name("create-address-space"), vpcId: vpc.id, [blockField]: block.id, prefixLength: Math.max(28, block.prefixLength) },
        (body) => fnn ? client.createVPCPrefix(body) : client.createSubnet(body));
      if (address.usageStats?.availableIPs != null && Number(address.usageStats.availableIPs) < 1) throw new Error("The selected address space has no available IPs. Release an instance or add address space before launching.");
      activeStep = "os";
      const osDefaults = defaults.values("create-operating-system", { data, siteId });
      delete osDefaults.userData;
      const os = await ensure("os", "Operating System", "operatingSystems", (item) => item.tenantId === context.currentTenantId && item.isActive !== false
        && (!item.siteIds?.length || item.siteIds.includes(siteId))
        && (item.type !== "Image" || site.capabilities?.imageBasedOperatingSystem === true)
        && (item.type === "iPXE" && (!item.ipxeTemplateId || item.ipxeTemplateId === "—") || item.siteAssociations?.some((association) => association.siteId === siteId && ready(association))),
      { ...osDefaults, allowOverride: true }, (body) => client.createOperatingSystem(body));
      // Networking, tenant access and the OS do not depend on idle hardware.
      // Use observed hardware only to describe a type; never associate an InUse host.
      const machine = data.machines.find((item) => item.id === journal.steps.hardware?.id && atSite(item) && free(item))
        || preflight(data, context, siteId).machine;
      const template = machine || data.machines.find((item) => atSite(item) && item.instanceTypeId)
        || data.machines.find((item) => atSite(item) && item.machineCapabilitiesAvailable);
      const waitForCapacity = (message) => {
        journal.waitingForCapacity = message;
        announce("capacity", "Available instance capacity", "Waiting for capacity");
        return null;
      };
      activeStep = "type";
      const knownTypes = data.instanceTypes.filter(providerOwned);
      const reservedType = knownTypes.find((item) => data.allocations.some((allocation) => allocationScope(allocation)
        && allocation.status === "Registered" && constraint(allocation, "InstanceType", item.id)));
      const machineType = template?.instanceTypeId || journal.steps.type?.id
        || (!template?.machineCapabilitiesAvailable && (reservedType?.id || (knownTypes.length === 1 ? knownTypes[0].id : null)));
      // Discovery can return an empty deviceType; writes accept omission, not a blank enum.
      const capabilities = (template?.machineCapabilities || []).map((item) => Object.fromEntries(capabilityFields
        .filter((key) => item[key] != null && !(key === "deviceType" && typeof item[key] === "string" && !item[key].trim()))
        .map((key) => [key, item[key]])));
      if (!machineType && !template?.machineCapabilitiesAvailable) {
        announce("type", "Instance Type", "Needs hardware details");
        return waitForCapacity("Networking and Operating System resources are prepared. Create an Instance Type below or wait for hardware capabilities to be discovered, then check capacity again.");
      }
      if (machineType && !journal.steps.type?.id) journal.steps.type = { id: machineType };
      const type = await ensure("type", "Instance Type", "instanceTypes", (item) => providerOwned(item)
        && (machineType ? item.id === machineType : item.machineCapabilities?.length === capabilities.length
          && capabilities.every((required) => item.machineCapabilities.some((available) => Object.entries(required).every(([key, value]) => JSON.stringify(available[key]) === JSON.stringify(value))))),
      { name: name("create-instance-type"), siteId, labels: {}, machineCapabilities: capabilities }, (body) => client.createInstanceType(body));
      if (!machine) {
        announce("association", "Machine association", "Waiting for free hardware");
        return waitForCapacity("Tenant, network, Operating System and Instance Type resources are prepared. No free, tenant-usable Ready or Reset machine is available for association and compute capacity. Existing instances are unchanged. Check capacity again when hardware is available.");
      }
      announce("hardware", "Discovered hardware", "Reused", machine);
      activeStep = "association";
      const currentMachine = data.machines.find((item) => item.id === machine.id && atSite(item));
      if (!currentMachine || !free(currentMachine)) throw new Error("The selected machine is no longer free. Refresh and retry.");
      if (currentMachine.instanceTypeId && currentMachine.instanceTypeId !== type.id) throw new Error("The selected machine belongs to a different Instance Type.");
      if (journal.steps.association?.pending && (journal.steps.association.id !== machine.id || journal.steps.association.typeId !== type.id)) throw new Error("An earlier machine association is still unresolved. Check its recorded machine before continuing.");
      if (!currentMachine.instanceTypeId && !journal.steps.association?.pending) {
        journal.steps.association = { label: "Machine association", state: "Associating", pending: true, id: machine.id, typeId: type.id };
        persist();
        try { await client.createInstanceTypeMachineAssociations(type.id, { machineIds: [machine.id] }); }
        catch (error) {
          if ([400, 401, 403, 404, 422].includes(error.status)) { journal.steps.association.pending = false; persist(); }
          throw error;
        }
        await reload();
      }
      await wait("association", "Machine association", () => data.machines.find((item) => item.id === machine.id && atSite(item)),
        (item) => free(item) && item.instanceTypeId === type.id, (id) => client.getMachine(id));
      announce("association", "Machine association", "Ready", machine);
      journal.steps.association.pending = false;
      const compute = (item) => allocationScope(item) && Number(constraint(item, "InstanceType", type.id)?.constraintValue) > 0;
      activeStep = "compute";
      const allocated = data.allocations.filter((item) => compute(item) && item.status === "Registered")
        .reduce((sum, item) => sum + Number(constraint(item, "InstanceType", type.id).constraintValue), 0);
      const used = data.instances.filter((item) => owned(item) && item.instanceTypeId === type.id).length;
      if (allocated > 0 && allocated <= used) throw new Error("This tenant's compute allocation is full. Release an instance or increase its allocation before retrying.");
      await ensure("compute", "Compute allocation", "allocations", compute,
        { name: name("create-compute-allocation"), tenantId: context.currentTenantId, siteId, allocationConstraints: [{ resourceType: "InstanceType", resourceTypeId: type.id, constraintType: "Reserved", constraintValue: 1 }] },
        (body) => client.createAllocation(body), (item) => item.status === "Registered");
      activeStep = "capacity";
      await wait("capacity", "Available instance capacity", () => data.instanceTypes.find((item) => item.id === type.id && providerOwned(item)), (item) => {
        const available = item.allocationStats?.maxAllocatable ?? item.allocationStats?.unusedUsable ?? item.allocationStats?.unused;
        return ready(item) && (available == null || Number(available) > 0)
          && data.machines.some((candidate) => atSite(candidate) && candidate.instanceTypeId === item.id && free(candidate) && candidate.isUsableByTenant !== false);
      }, (id) => client.getInstanceType(id, { includeAllocationStats: true }));
      announce("capacity", "Available instance capacity", "Ready", type);
      journal.selection = { instanceTypes: type.id, vpcs: vpc.id, [collection]: address.id, operatingSystems: os.id };
      journal.complete = true;
      persist();
      return journal.selection;
    } catch (error) {
      journal.error = `${error.status ? `HTTP ${error.status}: ` : ""}${describeError(error, submittedBody) || "Setup failed. Refresh and retry."}`;
      if (journal.steps?.[activeStep]) journal.steps[activeStep].state = "Needs attention";
      persist();
      throw error;
    }
  }
  const api = Object.freeze({ preflight, run });
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  if (root) root.NICO_ONBOARDING_BULK = api;
})(typeof window !== "undefined" ? window : globalThis);
