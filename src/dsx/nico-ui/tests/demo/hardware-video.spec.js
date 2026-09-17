// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const fs = require('node:fs');
const path = require('node:path');
const { test, expect } = require('../e2e/fixtures/hardware-api');
const { openMockNICo, navigateTo } = require('../e2e/support/ui');
const artifactPath = path.resolve(__dirname, '../../artifacts/nico-hardware-demo.webm');
const editor = (page) => page.locator('.hardware-editor');
const input = (page, name) => editor(page).locator(`[name="${name}"]`);
const action = (page, name) => page.locator(`[data-hw-action="${name}"]`);
const beat = (page, ms = 1200) => page.waitForTimeout(ms);
async function reveal(locator) {
  await locator.waitFor({ state: 'attached' });
  const collapsed = locator.locator('xpath=ancestor::details[not(@open)]');
  while (await collapsed.count()) await collapsed.first().locator('summary').first().click();
  return locator;
}
async function closeDetail(page) {
  if (await page.locator('.hardware-detail').count()) await action(page, 'close-detail').click();
}
async function chapter(page, text) {
  await page.evaluate((caption) => {
    let banner = document.getElementById('hardware-demo-caption');
    if (!banner) {
      banner = document.createElement('div');
      banner.id = 'hardware-demo-caption';
      banner.style.cssText = 'position:fixed;bottom:86px;left:12px;width:212px;box-sizing:border-box;z-index:10000;background:#101720f5;border-left:3px solid #76b900;border-radius:6px;padding:12px;color:#f4f7fb;font:600 13px/1.6 system-ui;pointer-events:none';
      document.body.append(banner);
      const disclosure = document.createElement('div');
      disclosure.style.cssText = 'position:fixed;bottom:16px;left:12px;width:212px;box-sizing:border-box;z-index:10000;padding:10px 12px;border:1px solid #415323;border-radius:6px;background:#141d0ff5;color:#c5dcab;font:500 11px/1.5 system-ui;pointer-events:none';
      disclosure.textContent = 'DEMO · Simulated NICo REST responses. No live hardware operations.';
      document.body.append(disclosure);
    }
    banner.replaceChildren();
    const title = document.createElement('div');
    title.textContent = caption;
    banner.append(title);
  }, text);
  await beat(page, 1800);
}
async function tab(page, name) {
  await closeDetail(page);
  const group = name.startsWith('Expected') ? 'expected' : name.startsWith('Observed') ? 'observed' : 'operations';
  const groupButton = page.locator(`[data-hw-group="${group}"]`);
  if (await groupButton.getAttribute('aria-pressed') !== 'true') await groupButton.click();
  await page.getByRole('tab', { name, exact: true }).click();
  await expect(page.getByRole('table', { name, exact: true })).toBeVisible();
  await beat(page);
}
async function fill(page, fields) {
  for (const [name, value] of Object.entries(fields)) {
    await (await reveal(input(page, name))).fill(value);
    await beat(page, 350);
  }
}
async function save(page, label = 'Save', confirm = false) {
  if (confirm) { await input(page, 'confirm').check(); await beat(page); }
  await editor(page).getByRole('button', { name: label, exact: true }).click();
  await expect(editor(page)).toHaveCount(0);
  await beat(page, 1600);
}

test('records hardware inventory and operations exposed by NICo REST', async ({ page, nicoApi, hardwareApi }) => {
  test.setTimeout(240_000);
  await openMockNICo(page, nicoApi, 'provider');
  await navigateTo(page, 'hardware');
  await tab(page, 'Expected racks');
  await chapter(page, 'NICo hardware workspace · Expected inventory, observed hardware, and operations');

  await chapter(page, '1 / 6 · Create, inspect, update, and delete expected inventory');
  await action(page, 'create').click();
  await fill(page, { rackId: 'DEMO/02', rackProfileId: 'gb300', name: 'Training rack', labels: '{"purpose":"demo"}' });
  await save(page);
  const rack = hardwareApi.state['expected-rack'].find((v) => v.name === 'Training rack');
  const row = page.locator(`[data-hw-record="${rack.id}"]`);
  await row.locator('[data-hw-action="detail"]').click();
  await beat(page, 1800);
  await closeDetail(page);
  await row.locator('[data-hw-action="edit"]').click();
  await fill(page, { name: 'Training rack · revised' });
  await save(page);
  await row.locator('[data-hw-action="delete"]').click();
  await save(page, 'Delete', true);
  await expect(row).toHaveCount(0);

  for (const spec of [
    { tab: 'Expected machines', fields: { chassisSerialNumber: 'MC001', bmcMacAddress: '02:00:00:00:00:01', name: 'Compute tray' } },
    { tab: 'Expected switches', fields: { switchSerialNumber: 'SW002', bmcMacAddress: '02:00:00:00:00:02', name: 'NVLink switch' } },
    { tab: 'Expected power shelves', fields: { shelfSerialNumber: 'PS001', bmcMacAddress: '02:00:00:00:00:03', name: 'Power shelf' } }
  ]) {
    await tab(page, spec.tab);
    await action(page, 'create').click();
    await fill(page, { ...spec.fields, rackId: 'A/12', slotId: '1' });
    await save(page);
  }

  await chapter(page, '2 / 6 · Follow expected equipment to observed racks and trays');
  await tab(page, 'Expected racks');
  await action(page, 'detail').click();
  await action(page, 'expected-children').click();
  await page.getByRole('table', { name: 'Expected equipment' }).scrollIntoViewIfNeeded();
  await beat(page, 2400);
  await action(page, 'observed-link').click();
  await page.getByRole('table', { name: 'Rack components' }).scrollIntoViewIfNeeded();
  await beat(page, 2000);
  await action(page, 'tray-link').click();
  await beat(page, 1800);
  await action(page, 'validation').click();
  await page.getByText('Validation findings', { exact: true }).click();
  await page.getByRole('table', { name: 'Inventory differences' }).scrollIntoViewIfNeeded();
  await expect(page.getByRole('table', { name: 'Inventory differences' })).toContainText('SW002');
  await chapter(page, 'Validation identifies the expected SW002 serial versus the observed SW001');

  await chapter(page, '3 / 6 · Confirm a hardware operation and track its returned task');
  await action(page, 'power').click();
  await input(page, 'state').selectOption('on');
  await save(page, 'Start operation', true);
  await page.getByLabel('Operation progress').scrollIntoViewIfNeeded();
  await expect(page.getByLabel('Operation progress')).toContainText('Running');
  await beat(page, 2200);
  hardwareApi.state.task[0].status = 'Succeeded';
  hardwareApi.state.task[0].message = 'Simulated power sequence completed';
  await action(page, 'poll').click();
  await expect(page.getByLabel('Operation progress')).toContainText('Succeeded');
  await beat(page, 2200);

  await chapter(page, '4 / 6 · Apply a firmware operation to selected trays');
  await tab(page, 'Observed trays');
  await page.getByLabel('Select tray-a', { exact: true }).check();
  await action(page, 'firmware-selected').click();
  await fill(page, { version: '2.0', targets: '["bmc"]' });
  await save(page, 'Start operation', true);
  await tab(page, 'Tasks');
  await action(page, 'detail').click();
  await beat(page, 1600);
  await action(page, 'task-cancel').click();
  await save(page, 'Cancel task', true);
  await expect(page.getByLabel('Hardware detail')).toContainText('Terminated');

  await chapter(page, '5 / 6 · Stage firmware with task runs and explicit phase controls');
  await tab(page, 'Task runs');
  await action(page, 'run-create').click();
  await fill(page, { name: 'Canary firmware rollout', version: '2.0', percentage: '10', seed: 'demo' });
  await save(page, 'Create run', true);
  await action(page, 'targets').click();
  await beat(page, 1600);
  await action(page, 'task-advance').click();
  await fill(page, { expectedPhaseIndex: '1' });
  await save(page, 'Advance phase', true);
  for (const command of ['task-pause', 'task-resume', 'task-cancel']) {
    await action(page, command).click();
    if (command === 'task-cancel') await fill(page, { reason: 'Demonstration complete' });
    await save(page, { 'task-pause': 'Pause run', 'task-resume': 'Resume run', 'task-cancel': 'Cancel run' }[command], true);
  }

  await chapter(page, '6 / 6 · Manage operation task rules through NICo REST');
  await tab(page, 'Task rules');
  await action(page, 'create').click();
  await fill(page, { name: 'Demo power rule' });
  await input(page, 'operationType').selectOption('PowerControl');
  await fill(page, { operationCode: 'on', ruleDefinition: '{"version":"v1","steps":[]}' });
  await save(page);
  await action(page, 'edit').click();
  await fill(page, { name: 'Demo power rule · revised' });
  await save(page);
  await action(page, 'delete').click();
  await save(page, 'Delete', true);
  await tab(page, 'Expected racks');
  await chapter(page, 'Complete · Inventory CRUD → validation → hardware operations → tasks, runs, and rules');
  await beat(page, 3000);

  // Publish only successful recordings, after Chromium has finalized the video.
  const video = page.video();
  expect(video).toBeTruthy();
  await page.close();
  fs.mkdirSync(path.dirname(artifactPath), { recursive: true });
  await video.saveAs(artifactPath);
});
