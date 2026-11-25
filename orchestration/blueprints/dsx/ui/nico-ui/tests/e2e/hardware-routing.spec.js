// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { test, expect } = require('./fixtures/hardware-api');
const { openMockNICo, navigateTo } = require('./support/ui');

const detail = (page) => page.getByRole('dialog', { name: 'Hardware detail', exact: true });

test('provider hardware deep links survive reload and encode resource IDs independently of route segments', async ({ page, nicoApi, hardwareApi }) => {
  nicoApi.setRole('provider');
  const id = 'machine /?#special';
  hardwareApi.state['expected-machine'] = [{ id, siteId: 'site-a', name: 'Linked expected machine', chassisSerialNumber: 'LINK001' }];
  const hash = `#provider/hardware/expectedMachines/${encodeURIComponent(id)}?site=site-a`;
  await page.goto(`./${hash}`);
  await expect(detail(page)).toContainText('Linked expected machine');
  expect(hardwareApi.last('GET', `expected-machine/${id}`)).toBeTruthy();
  await page.reload();
  await expect(detail(page)).toContainText('Linked expected machine');
  await expect.poll(() => page.evaluate(() => location.hash)).toBe(hash);
  await detail(page).locator('[data-hw-action="close-detail"]').click();
  await expect(page).toHaveURL(/#provider\/hardware\/expectedMachines\?site=site-a$/);
});

test('hardware detail, collection tabs, and browser history share the same route', async ({ page, nicoApi, hardwareApi }) => {
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'hardware');
  await page.locator('[data-hw-group="observed"]').click();
  await expect(page).toHaveURL(/#provider\/hardware\/racks\?site=site-a$/);
  await page.locator('[data-hw-action="detail"]').click();
  await expect(detail(page)).toContainText('Rack A12');
  await expect(page).toHaveURL(/#provider\/hardware\/racks\/A%2F12\?site=site-a$/);
  await detail(page).locator('[data-hw-action="close-detail"]').click();
  await expect(detail(page)).toHaveCount(0);
  await page.goBack();
  await expect(detail(page)).toContainText('Rack A12');
  await page.goForward();
  await expect(detail(page)).toHaveCount(0);
  await expect(page.getByRole('tab', { name: 'Observed racks', exact: true })).toHaveAttribute('aria-selected', 'true');
});

test('legacy rack page and detail links open the canonical Hardware routes', async ({ page, nicoApi, hardwareApi }) => {
  nicoApi.setRole('provider');
  await page.goto('./#provider/racks?site=site-a');
  await expect(page.getByRole('table', { name: 'Observed racks', exact: true })).toContainText('Rack A12');
  await expect(page.getByRole('tab', { name: 'Observed racks', exact: true })).toHaveAttribute('aria-selected', 'true');
  await expect(page).toHaveURL(/#provider\/hardware\/racks\?site=site-a$/);
  await expect(page.getByLabel('Inventory site scope')).toHaveValue('site-a');
  await page.goto('./#provider/racks/rack/A%2F12?site=site-a');
  await expect(detail(page)).toContainText('Rack A12');
  await expect(page).toHaveURL(/#provider\/hardware\/racks\/A%2F12\?site=site-a$/);
  expect(hardwareApi.last('GET', 'rack/A/12').query.siteId).toBe('site-a');
  await page.reload();
  await expect(detail(page)).toContainText('Rack A12');
  await detail(page).locator('[data-hw-action="close-detail"]').click();
  await expect(page).toHaveURL(/#provider\/hardware\/racks\?site=site-a$/);
});

test('tenant deep links reach permitted expected equipment without reading provider hardware', async ({ page, nicoApi, hardwareApi }) => {
  nicoApi.setRole('tenant');
  await page.goto('./#tenant/hardware/expectedRacks/er-a?site=site-a');
  await expect(detail(page)).toContainText('Expected A12');
  await expect(detail(page).locator('[data-hw-action="edit"]')).toBeVisible();
  const rackReads = hardwareApi.requests.filter((request) => request.path === 'rack').length;
  for (const hash of [
    '#tenant/hardware/racks/A%2F12?site=site-a',
    '#tenant/racks?site=site-a',
    '#tenant/racks/rack/A%2F12?site=site-a'
  ]) {
    await page.evaluate((target) => { location.hash = target; }, hash);
    await expect(page.locator('#hardware-content')).toContainText('Provider Admin');
    await expect(page).toHaveURL(new RegExp(`#tenant/hardware/racks${hash.includes('A%2F12') ? '/A%2F12' : ''}\\?site=site-a$`));
    await expect(detail(page)).toHaveCount(0);
    expect(hardwareApi.requests.filter((request) => request.path === 'rack')).toHaveLength(rackReads);
    expect(hardwareApi.last('GET', 'rack/A/12')).toBeUndefined();
  }
});

test('hardware links keep the requested site and show missing resources without selecting another record', async ({ page, nicoApi, hardwareApi }) => {
  nicoApi.setRole('provider');
  hardwareApi.state['expected-rack'].push({ id: 'er-disabled', siteId: 'site-disabled', name: 'Second site rack', rackId: 'B/1', rackProfileId: 'gb300' });
  await page.goto('./#provider/hardware/expectedRacks/er-disabled?site=site-disabled');
  await expect(detail(page)).toContainText('Second site rack');
  await expect(page.getByLabel('Inventory site scope')).toHaveValue('site-disabled');
  expect(hardwareApi.last('GET', 'expected-rack').query.siteId).toBe('site-disabled');
  await page.goto('./#provider/hardware/expectedRacks/no-longer-present?site=site-disabled');
  await expect(detail(page)).toContainText('404');
  await expect(page).toHaveURL(/expectedRacks\/no-longer-present\?site=site-disabled$/);
  await expect(detail(page).locator('[data-hw-action="edit"]')).toHaveCount(0);
});

test('global polling refreshes operation receipts after the fast polling loop finishes', async ({ page, nicoApi, hardwareApi }) => {
  await page.clock.install();
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'hardware');
  await page.locator('[data-hw-group="observed"]').click();
  await page.locator('[data-hw-action="detail"]').click();
  await detail(page).locator('[data-hw-action="power"]').click();
  const editor = page.locator('.hardware-editor');
  await editor.locator('[name="state"]').selectOption('on');
  await editor.locator('[name="confirm"]').check();
  await editor.getByRole('button', { name: 'Start operation', exact: true }).click();
  await expect(editor).toHaveCount(0);
  const receipt = page.getByLabel('Operation progress');
  hardwareApi.state.task[0].status = 'Succeeded';
  hardwareApi.state.task[0].message = 'Completed hardware operation';
  await page.locator('[data-hw-action="poll"]').click();
  await expect(receipt).toContainText('Completed hardware operation');
  hardwareApi.state.task[0].message = 'Final report updated externally';
  await page.clock.fastForward(15001);
  await expect(receipt).toContainText('Final report updated externally');
});
