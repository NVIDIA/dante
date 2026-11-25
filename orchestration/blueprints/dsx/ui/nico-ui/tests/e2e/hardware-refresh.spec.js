// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { test, expect } = require('./fixtures/hardware-api');
const { openMockNICo, navigateTo } = require('./support/ui');

async function openHardware(page, nicoApi) {
  await page.clock.install();
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'hardware');
  await expect(page.getByRole('table', { name: 'Expected racks', exact: true })).toBeVisible();
}

test('hardware inventory follows external changes while an unfinished editor stays mounted', async ({ page, nicoApi, hardwareApi }) => {
  await openHardware(page, nicoApi);
  await page.locator('[data-hw-action="create"]').click();
  const name = page.locator('.hardware-editor [name="name"]');
  await name.fill('Unsubmitted rack');
  await name.focus();
  await name.evaluate((element) => { element.dataset.draftIdentity = 'keep-editor'; });
  hardwareApi.state['expected-rack'] = [{ id: 'er-new', siteId: 'site-a', rackId: 'B/24', rackProfileId: 'gb300', name: 'Externally created rack' }];
  const before = hardwareApi.requests.filter((request) => request.path === 'expected-rack').length;
  await page.clock.fastForward(15001);
  await expect.poll(() => hardwareApi.requests.filter((request) => request.path === 'expected-rack').length).toBeGreaterThan(before);
  await expect(name).toHaveValue('Unsubmitted rack');
  await expect(name).toHaveAttribute('data-draft-identity', 'keep-editor');
  await expect(name).toBeFocused();
  await page.locator('.hardware-editor [data-hw-action="close-form"]').first().click();
  await expect(page.locator('[data-hw-record="er-new"]')).toContainText('Externally created rack');
  await expect(page.locator('[data-hw-record="er-a"]')).toHaveCount(0);
});

test('hardware detail and related equipment refresh without closing the selected resource', async ({ page, nicoApi, hardwareApi }) => {
  await openHardware(page, nicoApi);
  await page.locator('[data-hw-action="detail"]').click();
  const detail = page.getByRole('dialog', { name: 'Hardware detail', exact: true });
  await detail.locator('[data-hw-action="expected-children"]').click();
  await expect(detail.getByRole('table', { name: 'Expected equipment' })).toBeVisible();
  hardwareApi.state['expected-rack'][0].name = 'Externally renamed rack';
  hardwareApi.state['expected-machine'].push({ id: 'machine-new', siteId: 'site-a', rackId: 'A/12', name: 'New machine', chassisSerialNumber: 'EXTERNAL001' });
  const response = detail.locator('summary').filter({ hasText: 'Response fields' });
  await response.click();
  await response.focus();
  await page.clock.fastForward(15001);
  await expect(detail.getByRole('heading', { name: 'Externally renamed rack' })).toBeVisible();
  await expect(detail.getByRole('table', { name: 'Expected equipment' })).toContainText('EXTERNAL001');
  await expect(response).toBeFocused();
  await expect(response.locator('..')).toHaveAttribute('open', '');
});

test('hardware polling keeps selected surviving records and removes deleted selections', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state.rack.push({ id: 'rack-b', siteId: 'site-a', name: 'Rack B' });
  await openHardware(page, nicoApi);
  await page.locator('[data-hw-group="observed"]').click();
  const surviving = page.getByLabel('Select A/12', { exact: true });
  await surviving.check();
  await page.getByLabel('Select rack-b', { exact: true }).check();
  hardwareApi.state.rack = [{ ...hardwareApi.state.rack[0], name: 'Rack A12 updated' }];
  await page.clock.fastForward(15001);
  await expect(page.locator('[data-hw-record="A/12"]')).toContainText('Rack A12 updated');
  await expect(surviving).toBeChecked();
  await expect(page.locator('[data-hw-record="rack-b"]')).toHaveCount(0);
  await expect(page.locator('.hardware-selection')).toContainText('1 selected');
});

test('a failed hardware refresh retains prior rows and recovers on the next observation', async ({ page, nicoApi, hardwareApi }) => {
  await openHardware(page, nicoApi);
  hardwareApi.failures.set('GET expected-rack', { status: 503 });
  await page.clock.fastForward(15001);
  await expect(page.locator('#hardware-content [role="alert"]')).toContainText('Background refresh failed');
  await expect(page.locator('[data-hw-record="er-a"]')).toContainText('Expected A12');
  hardwareApi.failures.delete('GET expected-rack');
  hardwareApi.state['expected-rack'][0].name = 'Recovered inventory';
  await page.clock.fastForward(15001);
  await expect(page.locator('[data-hw-record="er-a"]')).toContainText('Recovered inventory');
  await expect(page.locator('#hardware-content [role="alert"]')).toHaveCount(0);
});

test('an externally deleted hardware detail stays addressable and reports the missing resource', async ({ page, nicoApi, hardwareApi }) => {
  await openHardware(page, nicoApi);
  await page.locator('[data-hw-action="detail"]').click();
  const detail = page.getByRole('dialog', { name: 'Hardware detail', exact: true });
  await expect(detail).toContainText('Expected A12');
  hardwareApi.state['expected-rack'] = [];
  await page.clock.fastForward(15001);
  await expect(detail).toContainText('This resource is no longer available');
  await expect(detail.locator('[data-hw-action="edit"]')).toHaveCount(0);
  await detail.locator('[data-hw-action="close-detail"]').click();
  await expect(page.locator('[data-hw-record]')).toHaveCount(0);
});
