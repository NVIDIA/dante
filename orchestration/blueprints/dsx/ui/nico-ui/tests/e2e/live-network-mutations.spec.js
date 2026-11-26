// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { execFile } = require("node:child_process");
const { promisify } = require("node:util");
const { expect, test } = require("@playwright/test");
const {
  control,
  expectTotal,
  navigateTo,
  resource,
  submit,
  workflowAction,
  workflowDialog
} = require("./support/ui");

const requiredVariables = [
  "NICO_UI_E2E_SITE_ID",
  "NICO_UI_E2E_TENANT_ID",
  "NICO_UI_E2E_IP_BLOCK_ID",
  "NICO_UI_E2E_NAME_PREFIX"
];
const execFileAsync = promisify(execFile);

test.describe.configure({ mode: "serial", retries: 0 });

function requireLiveMutationEnvironment() {
  test.skip(process.env.NICO_UI_E2E_ALLOW_MUTATIONS !== "1", "Live mutation tests require NICO_UI_E2E_ALLOW_MUTATIONS=1");
  test.skip(!process.env.NICO_UI_E2E_BASE_URL, "Set NICO_UI_E2E_BASE_URL to the deployed /nico-ui/ URL");
  const missing = requiredVariables.filter((name) => !process.env[name]);
  test.skip(missing.length > 0, `Missing disposable live-test inputs: ${missing.join(", ")}`);
  const prefix = process.env.NICO_UI_E2E_NAME_PREFIX || "";
  if (!/^e2e-[a-z0-9][a-z0-9-]*$/.test(prefix)) {
    throw new Error("NICO_UI_E2E_NAME_PREFIX must begin with e2e- and contain only lowercase letters, numbers, and hyphens");
  }
}

function coreTargetCorrelationEnabled() {
  return process.env.NICO_UI_E2E_MICROK8S_CORE_DB === "1";
}

function requireUUID(value, label) {
  if (!/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(value || "")) {
    throw new Error(`${label} must be a canonical UUID before it can be used for the MicroK8s Core correlation query`);
  }
  return value;
}

async function coreTargetRow(kind, resourceId) {
  if (!coreTargetCorrelationEnabled()) return null;
  const id = requireUUID(resourceId, `${kind} resource ID`);
  const queries = {
    vpc: `SELECT row_to_json(target)::text FROM (
      SELECT id::text AS id, name, description, organization_id AS "organizationId",
        network_virtualization_type::text AS "networkVirtualizationType", labels, status,
        deleted IS NOT NULL AS deleted
      FROM vpcs WHERE id='${id}'::uuid
    ) target`,
    subnet: `SELECT row_to_json(target)::text FROM (
      SELECT segment.id::text AS id, segment.name, segment.vpc_id::text AS "vpcId",
        segment.controller_state->>'state' AS "controllerState", segment.controller_state_outcome AS "controllerStateOutcome",
        prefix.prefix::text AS prefix, prefix.gateway::text AS gateway,
        segment.deleted IS NOT NULL AS deleted
      FROM network_segments segment
      LEFT JOIN LATERAL (
        SELECT candidate.prefix, candidate.gateway FROM network_prefixes candidate
        WHERE candidate.segment_id=segment.id ORDER BY candidate.id LIMIT 1
      ) prefix ON true
      WHERE segment.id='${id}'::uuid
    ) target`,
    vpcPrefix: `SELECT row_to_json(target)::text FROM (
      SELECT id::text AS id, name, vpc_id::text AS "vpcId", prefix::text AS prefix,
        controller_state->>'state' AS "controllerState", controller_state_outcome AS "controllerStateOutcome",
        deleted IS NOT NULL AS deleted
      FROM network_vpc_prefixes WHERE id='${id}'::uuid
    ) target`
  };
  if (!queries[kind]) throw new Error(`Unsupported MicroK8s Core correlation kind: ${kind}`);

  const command = process.env.NICO_UI_E2E_MICROK8S_COMMAND || "microk8s";
  const namespace = process.env.NICO_UI_E2E_CORE_DB_NAMESPACE || "postgres";
  const pod = process.env.NICO_UI_E2E_CORE_DB_POD || "nico-pg-cluster-0";
  const container = process.env.NICO_UI_E2E_CORE_DB_CONTAINER || "postgres";
  const database = process.env.NICO_UI_E2E_CORE_DB_NAME || "nico_system_nico";
  const { stdout } = await execFileAsync(command, [
    "kubectl", "exec", "-n", namespace, pod, "-c", container, "--",
    "psql", "-U", "postgres", "-d", database, "-Atq", "-c", queries[kind]
  ], { timeout: 30_000, maxBuffer: 1024 * 1024 });
  const line = stdout.trim().split("\n").filter(Boolean).at(-1);
  return line ? JSON.parse(line) : null;
}

async function waitForCoreTarget(page, kind, id, expected, evidence, phase) {
  if (!coreTargetCorrelationEnabled()) return null;
  let lastError = "";
  let observed = null;
  await expect.poll(async () => {
    try {
      observed = await coreTargetRow(kind, id);
      lastError = "";
      return observed;
    } catch (error) {
      lastError = error?.message || String(error);
      return null;
    }
  }, {
    message: `${kind}/${id} did not reconcile in the downstream NICo Core database${lastError ? `: ${lastError}` : ""}`,
    timeout: 420_000,
    intervals: [500, 1_000, 2_000, 5_000]
  }).toMatchObject(expected);
  evidence.push({ phase, kind, restResourceId: id, core: observed });
  await test.info().attach(`core-${phase}`, {
    body: JSON.stringify(observed, null, 2),
    contentType: "application/json"
  });
  return observed;
}

async function waitForCoreTargetGone(kind, id, evidence, phase) {
  if (!coreTargetCorrelationEnabled()) return;
  let observed = null;
  await expect.poll(async () => {
    observed = await coreTargetRow(kind, id);
    return observed === null || observed.deleted === true;
  }, {
    message: `${kind}/${id} remained active in the downstream NICo Core database after REST deletion`,
    timeout: 420_000,
    intervals: [500, 1_000, 2_000, 5_000]
  }).toBe(true);
  evidence.push({ phase, kind, restResourceId: id, core: observed, gone: observed === null });
}

function canonicalPrefix(address, prefixLength) {
  if (!address) return "";
  return String(address).includes("/") ? String(address) : `${address}/${prefixLength}`;
}

async function openLiveNICo(page) {
  const token = process.env.NICO_UI_E2E_TENANT_TOKEN || process.env.NICO_UI_E2E_TOKEN;
  if (token) {
    const storageKey = process.env.NICO_UI_E2E_TOKEN_STORAGE_KEY || "nico.jwt";
    await page.addInitScript(({ key, value }) => sessionStorage.setItem(key, value), { key: storageKey, value: token });
  }
  await page.goto("./");
  await expect(page.locator("html")).toHaveAttribute("data-nico-data-mode", "live", { timeout: 30_000 });
  await expect(page.getByRole("heading", { name: "Site overview" })).toBeVisible({ timeout: 30_000 });
  await expect(page.getByText("NICo UI could not load.")).toHaveCount(0);
  const perspective = page.getByLabel("Operator view");
  if (await perspective.count()) {
    await perspective.selectOption("tenant");
    await expect(perspective).toHaveValue("tenant");
  }
  await expect(page.getByTestId("operator-role")).toContainText("Tenant admin");
}

async function selectSite(page, siteId) {
  const selector = page.getByLabel("Inventory site scope");
  await expect(selector.locator(`option[value="${siteId}"]`)).toHaveCount(1);
  if (await selector.isEnabled()) await selector.selectOption(siteId);
  else await expect(selector).toHaveValue(siteId);
}

function waitForMutation(page, method, suffix) {
  return page.waitForResponse((response) => response.request().method() === method
    && new URL(response.url()).pathname.endsWith(`/nico/${suffix}`));
}

async function submitAndReadJSON(page, dialog, submitName, method, suffix) {
  const responsePromise = waitForMutation(page, method, suffix);
  await submit(dialog, submitName);
  const response = await responsePromise;
  expect(response.ok()).toBeTruthy();
  return response.json();
}

async function liveApiRequest(page, method, suffix) {
  const runtime = await page.evaluate(() => ({
    apiBase: new URL(window.NICO_UI_CONFIG?.nicoApiBasePath || "/proxy/nico-rest/", window.location.href).href,
    organization: window.NICO_UI_CONFIG?.organization || "",
    token: sessionStorage.getItem(window.NICO_UI_CONFIG?.bearerTokenStorageKey || "nico.jwt") || ""
  }));
  const base = runtime.apiBase.endsWith("/") ? runtime.apiBase : `${runtime.apiBase}/`;
  const url = new URL(`v2/org/${encodeURIComponent(runtime.organization)}/nico/${suffix}`, base);
  const authorization = runtime.token
    ? /^Bearer\s/i.test(runtime.token) ? runtime.token : `Bearer ${runtime.token}`
    : "";
  return page.request.fetch(url.href, {
    method,
    headers: authorization ? { Authorization: authorization } : undefined
  });
}

function resourceStatus(value) {
  return typeof value?.status === "string"
    ? value.status
    : value?.status?.name || value?.status?.status || "";
}

function terminalErrorDetail(body) {
  const history = Array.isArray(body?.statusHistory)
    ? body.statusHistory.slice(-5)
    : [];
  return {
    id: body?.id || "",
    status: resourceStatus(body),
    statusReason: body?.statusReason || body?.status?.reason || "",
    statusMessage: body?.statusMessage || body?.status?.message || body?.message || "",
    statusHistory: history
  };
}

async function assertLiveTenantContext(page, expectedTenantId) {
  const response = await liveApiRequest(page, "GET", "tenant/current");
  expect(response.ok(), `tenant/current returned HTTP ${response.status()}`).toBeTruthy();
  const tenant = await response.json();
  expect(tenant?.id, "Refusing live mutations because tenant/current does not match NICO_UI_E2E_TENANT_ID")
    .toBe(expectedTenantId);
}

async function assertLiveIpBlockPrerequisite(page, ipBlockId, siteId, tenantId) {
  const response = await liveApiRequest(page, "GET", `ipblock/${requireUUID(ipBlockId, "IP Block ID")}`);
  expect(response.ok(), `Refusing live mutations because the disposable IP Block returned HTTP ${response.status()}`)
    .toBeTruthy();
  const block = await response.json();
  expect({
    id: block?.id,
    siteId: block?.siteId,
    tenantId: block?.tenantId,
    protocolVersion: block?.protocolVersion,
    status: resourceStatus(block)
  }, "Refusing live mutations because the disposable IP Block is not a Ready IPv4 allocation for the selected tenant and site")
    .toEqual({ id: ipBlockId, siteId, tenantId, protocolVersion: "IPv4", status: "Ready" });
  expect(Number(block?.prefixLength), "The disposable IP Block must be large enough to allocate the test /29")
    .toBeLessThanOrEqual(29);
}

async function waitForLiveResource(page, suffix, expected = {}) {
  const deadline = Date.now() + 420_000;
  const intervals = [500, 1_000, 2_000, 5_000];
  let attempt = 0;
  let lastObserved = null;
  const wanted = { httpStatus: 200, status: "Ready", ...expected };

  while (Date.now() < deadline) {
    const response = await liveApiRequest(page, "GET", suffix);
    if (response.ok()) {
      const body = await response.json();
      const status = resourceStatus(body);
      if (status.toLowerCase() === "error") {
        throw new Error(`${suffix} reached terminal Error: ${JSON.stringify(terminalErrorDetail(body))}`);
      }
      lastObserved = {
        httpStatus: response.status(),
        status,
        ...Object.fromEntries(Object.keys(expected).filter((key) => key !== "httpStatus" && key !== "status")
          .map((key) => [key, body?.[key]]))
      };
      try {
        expect(lastObserved).toEqual(wanted);
        return body;
      } catch {
        // The resource is still reconciling or has not reflected the requested fields yet.
      }
    } else {
      lastObserved = { httpStatus: response.status() };
    }

    const delay = intervals[Math.min(attempt, intervals.length - 1)];
    attempt += 1;
    await new Promise((resolve) => setTimeout(resolve, delay));
  }

  throw new Error(`${suffix} did not reconcile to ${JSON.stringify(wanted)}; last observed ${JSON.stringify(lastObserved)}`);
}

async function waitForGone(page, suffix) {
  await expect.poll(async () => (await liveApiRequest(page, "GET", suffix)).status(), {
    message: `${suffix} remained visible after its accepted deletion`,
    timeout: 720_000,
    intervals: [500, 1_000, 2_000, 5_000]
  }).toBe(404);
}

async function deleteThroughUI(page, options) {
  const responsePromise = waitForMutation(page, "DELETE", options.path);
  await workflowAction(page, options.action).click();
  await submit(workflowDialog(page, options.dialog), options.submit);
  expect((await responsePromise).ok()).toBeTruthy();
  await waitForGone(page, options.path);
}

async function cleanupResource(page, suffix) {
  const current = await liveApiRequest(page, "GET", suffix);
  if (current.status() === 404) return;
  expect(current.ok()).toBeTruthy();
  const deletion = await liveApiRequest(page, "DELETE", suffix);
  expect([200, 202, 204, 404]).toContain(deletion.status());
  await waitForGone(page, suffix);
}

async function liveResourcesForRun(page, endpoint, runName) {
  const query = new URLSearchParams({ query: runName, pageSize: "100" });
  const response = await liveApiRequest(page, "GET", `${endpoint}?${query}`);
  if (!response.ok()) throw new Error(`${endpoint} cleanup discovery returned HTTP ${response.status()}`);
  const body = await response.json();
  const resources = Array.isArray(body)
    ? body
    : [body?.items, body?.data, body?.results].find(Array.isArray);
  if (!Array.isArray(resources)) throw new Error(`${endpoint} cleanup discovery returned a non-collection response`);
  return resources.filter((candidate) => String(candidate?.name || "").startsWith(`${runName}-`));
}

test("@live @mutating persists VPC, Subnet, and VPC Prefix CRUD through deployed NICo", async ({ page }) => {
  requireLiveMutationEnvironment();
  test.setTimeout(2_400_000);

  const siteId = process.env.NICO_UI_E2E_SITE_ID;
  const tenantId = process.env.NICO_UI_E2E_TENANT_ID;
  const ipBlockId = process.env.NICO_UI_E2E_IP_BLOCK_ID;
  const runName = `${process.env.NICO_UI_E2E_NAME_PREFIX}-${Date.now().toString(36)}`;
  const vpcLabels = { "e2e-run": runName };
  let vpcId = "";
  let subnetId = "";
  let vpcPrefixId = "";
  let primaryError = null;
  const targetEvidence = [];

  await openLiveNICo(page);
  await assertLiveTenantContext(page, tenantId);
  await assertLiveIpBlockPrerequisite(page, ipBlockId, siteId, tenantId);
  await selectSite(page, siteId);
  await navigateTo(page, "network");
  await expect(page.getByRole("heading", { name: "Network", exact: true })).toBeVisible();
  await expect(page.getByText(/these NICo mutations do not return Task IDs/i)).toBeVisible();
  const initialVpcTotal = Number(await page.getByTestId("vpc-total").getAttribute("data-total"));
  const initialAddressTotal = Number(await page.getByTestId("address-space-total").getAttribute("data-total"));

  try {
    await workflowAction(page, "create-vpc").click();
    let dialog = workflowDialog(page, "Create VPC");
    await control(dialog, "name").fill(`${runName}-vpc`);
    await control(dialog, "description").fill("Live NICo browser workflow");
    await control(dialog, "siteId").selectOption(siteId);
    await control(dialog, "networkVirtualizationType").selectOption("ETHERNET_VIRTUALIZER");
    await control(dialog, "labels").fill(JSON.stringify(vpcLabels));
    const vpc = await submitAndReadJSON(page, dialog, "Create VPC", "POST", "vpc");
    vpcId = requireUUID(vpc?.id, "Created VPC ID");
    expect(vpc.tenantId, "Created VPC did not reconcile to the authenticated disposable tenant").toBe(tenantId);
    await waitForLiveResource(page, `vpc/${vpcId}`, {
      name: `${runName}-vpc`,
      description: "Live NICo browser workflow",
      tenantId,
      siteId,
      labels: vpcLabels,
      networkVirtualizationType: "ETHERNET_VIRTUALIZER"
    });
    await waitForCoreTarget(page, "vpc", vpcId, {
      id: vpcId,
      name: `${runName}-vpc`,
      description: "Live NICo browser workflow",
      networkVirtualizationType: "etv",
      labels: vpcLabels,
      deleted: false
    }, targetEvidence, "vpc-created");
    await expect(resource(page, "vpc", vpcId)).toContainText("Ready", { timeout: 30_000 });
    await expectTotal(page, "vpc-total", initialVpcTotal + 1);

    await workflowAction(page, "edit-vpc").click();
    dialog = workflowDialog(page, "Update VPC");
    await control(dialog, "name").fill(`${runName}-vpc-updated`);
    await control(dialog, "description").fill("Updated through the deployed NICo API");
    await submitAndReadJSON(page, dialog, "Save VPC", "PATCH", `vpc/${vpcId}`);
    await waitForLiveResource(page, `vpc/${vpcId}`, {
      name: `${runName}-vpc-updated`,
      description: "Updated through the deployed NICo API",
      tenantId,
      siteId,
      labels: vpcLabels,
      networkVirtualizationType: "ETHERNET_VIRTUALIZER"
    });
    await waitForCoreTarget(page, "vpc", vpcId, {
      id: vpcId,
      name: `${runName}-vpc-updated`,
      description: "Updated through the deployed NICo API",
      networkVirtualizationType: "etv",
      labels: vpcLabels,
      deleted: false
    }, targetEvidence, "vpc-updated");

    await navigateTo(page, "network");
    await workflowAction(page, "create-address-space").click();
    dialog = workflowDialog(page, "Create address space");
    await control(dialog, "vpcId").selectOption(vpcId);
    await control(dialog, "name").fill(`${runName}-subnet`);
    await control(dialog, "description").fill("Live classic subnet");
    await control(dialog, "prefixLength").fill("29");
    await expect(control(dialog, "ipv4BlockId").locator(`option[value="${ipBlockId}"]`)).toHaveCount(1);
    await control(dialog, "ipv4BlockId").selectOption(ipBlockId);
    const subnet = await submitAndReadJSON(page, dialog, "Create address space", "POST", "subnet");
    subnetId = requireUUID(subnet?.id, "Created Subnet ID");
    const readySubnet = await waitForLiveResource(page, `subnet/${subnetId}`, {
      name: `${runName}-subnet`,
      description: "Live classic subnet",
      vpcId,
      siteId,
      prefixLength: 29,
      ipv4BlockId: ipBlockId
    });
    await waitForCoreTarget(page, "subnet", subnetId, {
      id: subnetId,
      name: `${runName}-subnet`,
      vpcId,
      prefix: canonicalPrefix(readySubnet.ipv4Prefix || readySubnet.prefix, 29),
      controllerState: "ready",
      deleted: false
    }, targetEvidence, "subnet-created");
    await expect(resource(page, "subnet", subnetId)).toContainText("Ready", { timeout: 30_000 });
    await expect(page.getByTestId("instance-status-history")).toContainText("Ready");
    await expectTotal(page, "address-space-total", initialAddressTotal + 1);

    await workflowAction(page, "edit-subnet").click();
    dialog = workflowDialog(page, "Update subnet");
    await control(dialog, "name").fill(`${runName}-subnet-updated`);
    await control(dialog, "description").fill("Updated before FNN conversion");
    await submitAndReadJSON(page, dialog, "Save subnet", "PATCH", `subnet/${subnetId}`);
    const updatedSubnet = await waitForLiveResource(page, `subnet/${subnetId}`, {
      name: `${runName}-subnet-updated`,
      description: "Updated before FNN conversion",
      vpcId,
      siteId,
      prefixLength: 29,
      ipv4BlockId: ipBlockId
    });
    await waitForCoreTarget(page, "subnet", subnetId, {
      id: subnetId,
      vpcId,
      prefix: canonicalPrefix(updatedSubnet.ipv4Prefix || updatedSubnet.prefix, 29),
      controllerState: "ready",
      deleted: false
    }, targetEvidence, "subnet-updated");

    await deleteThroughUI(page, {
      action: "delete-subnet",
      dialog: "Delete subnet",
      submit: "Delete subnet",
      path: `subnet/${subnetId}`
    });
    await waitForCoreTargetGone("subnet", subnetId, targetEvidence, "subnet-deleted");
    subnetId = "";
    await expectTotal(page, "address-space-total", initialAddressTotal);

    await resource(page, "vpc", vpcId).click();
    await workflowAction(page, "convert-vpc-to-fnn").click();
    dialog = workflowDialog(page, "Convert VPC to FNN");
    await submitAndReadJSON(page, dialog, "Convert to FNN", "PATCH", `vpc/${vpcId}/virtualization`);
    await waitForLiveResource(page, `vpc/${vpcId}`, {
      name: `${runName}-vpc-updated`,
      description: "Updated through the deployed NICo API",
      tenantId,
      siteId,
      labels: vpcLabels,
      networkVirtualizationType: "FNN"
    });
    await waitForCoreTarget(page, "vpc", vpcId, {
      id: vpcId,
      name: `${runName}-vpc-updated`,
      description: "Updated through the deployed NICo API",
      networkVirtualizationType: "fnn",
      labels: vpcLabels,
      deleted: false
    }, targetEvidence, "vpc-converted-fnn");
    await expect(page.getByLabel("Resource detail")).toContainText("FNN");

    await navigateTo(page, "network");
    await workflowAction(page, "create-address-space").click();
    dialog = workflowDialog(page, "Create address space");
    await control(dialog, "vpcId").selectOption(vpcId);
    await control(dialog, "name").fill(`${runName}-prefix`);
    await control(dialog, "prefixLength").fill("29");
    await expect(control(dialog, "ipBlockId").locator(`option[value="${ipBlockId}"]`)).toHaveCount(1);
    await control(dialog, "ipBlockId").selectOption(ipBlockId);
    const prefix = await submitAndReadJSON(page, dialog, "Create address space", "POST", "vpc-prefix");
    vpcPrefixId = requireUUID(prefix?.id, "Created VPC Prefix ID");
    const readyPrefix = await waitForLiveResource(page, `vpc-prefix/${vpcPrefixId}`, {
      name: `${runName}-prefix`,
      vpcId,
      siteId,
      prefixLength: 29,
      ipBlockId
    });
    await waitForCoreTarget(page, "vpcPrefix", vpcPrefixId, {
      id: vpcPrefixId,
      name: `${runName}-prefix`,
      vpcId,
      prefix: canonicalPrefix(readyPrefix.prefix, 29),
      controllerState: "ready",
      deleted: false
    }, targetEvidence, "vpc-prefix-created");
    await expect(resource(page, "vpcPrefix", vpcPrefixId)).toContainText("Ready", { timeout: 30_000 });
    await expectTotal(page, "address-space-total", initialAddressTotal + 1);

    await workflowAction(page, "edit-vpc-prefix").click();
    dialog = workflowDialog(page, "Update FNN prefix");
    await control(dialog, "name").fill(`${runName}-prefix-updated`);
    await submitAndReadJSON(page, dialog, "Save FNN prefix", "PATCH", `vpc-prefix/${vpcPrefixId}`);
    const updatedPrefix = await waitForLiveResource(page, `vpc-prefix/${vpcPrefixId}`, {
      name: `${runName}-prefix-updated`,
      vpcId,
      siteId,
      prefixLength: 29,
      ipBlockId
    });
    await waitForCoreTarget(page, "vpcPrefix", vpcPrefixId, {
      id: vpcPrefixId,
      vpcId,
      prefix: canonicalPrefix(updatedPrefix.prefix, 29),
      controllerState: "ready",
      deleted: false
    }, targetEvidence, "vpc-prefix-updated");

    await deleteThroughUI(page, {
      action: "delete-vpc-prefix",
      dialog: "Delete FNN prefix",
      submit: "Delete FNN prefix",
      path: `vpc-prefix/${vpcPrefixId}`
    });
    await waitForCoreTargetGone("vpcPrefix", vpcPrefixId, targetEvidence, "vpc-prefix-deleted");
    vpcPrefixId = "";
    await expectTotal(page, "address-space-total", initialAddressTotal);

    await resource(page, "vpc", vpcId).click();
    await deleteThroughUI(page, {
      action: "delete-vpc",
      dialog: "Delete VPC",
      submit: "Delete VPC",
      path: `vpc/${vpcId}`
    });
    await waitForCoreTargetGone("vpc", vpcId, targetEvidence, "vpc-deleted");
    vpcId = "";
    await expectTotal(page, "vpc-total", initialVpcTotal);
  } catch (error) {
    primaryError = error;
  }

  const cleanupErrors = [];
  for (const { label, endpoint, knownId } of [
    { label: "VPC Prefix", endpoint: "vpc-prefix", knownId: vpcPrefixId },
    { label: "Subnet", endpoint: "subnet", knownId: subnetId },
    { label: "VPC", endpoint: "vpc", knownId: vpcId }
  ]) {
    const ids = new Set(knownId ? [knownId] : []);
    try {
      for (const candidate of await liveResourcesForRun(page, endpoint, runName)) {
        ids.add(requireUUID(candidate?.id, `${label} cleanup discovery ID`));
      }
    } catch (error) {
      cleanupErrors.push(`${label} discovery: ${error?.stack || String(error)}`);
    }
    for (const id of ids) {
      try {
        await cleanupResource(page, `${endpoint}/${id}`);
      } catch (error) {
        cleanupErrors.push(`${label} ${id}: ${error?.stack || String(error)}`);
      }
    }
  }

  if (targetEvidence.length) await test.info().attach("microk8s-core-target-correlation", {
    body: JSON.stringify(targetEvidence, null, 2),
    contentType: "application/json"
  });

  if (primaryError) {
    if (cleanupErrors.length) await test.info().attach("live-network-cleanup-errors", {
      body: cleanupErrors.join("\n\n"),
      contentType: "text/plain"
    });
    throw primaryError;
  }
  if (cleanupErrors.length) throw new Error(`Live network cleanup failed:\n${cleanupErrors.join("\n\n")}`);
});
