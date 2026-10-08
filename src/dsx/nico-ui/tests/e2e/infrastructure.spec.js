// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { test, expect } = require('./fixtures/hardware-api');
const { openMockNICo, navigateTo } = require('./support/ui');

test('summary buttons show machine capabilities and matched firmware, including expected machines', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state.tray.push({ id: 'compute-tray', siteId: 'site-a', serialNumber: 'E2E-MACHINE-FREE', powerState: 'on', firmwareVersion: '24.7' });
  hardwareApi.state['expected-machine'] = [{ id: 'em-pending', siteId: 'site-a', name: 'Next host', chassisSerialNumber: 'NEW-SERIAL' }];
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'machines');
  const table = page.getByRole('table', { name: 'Machine inventory', exact: true });
  await expect(table.getByRole('columnheader', { name: 'Summary', exact: true })).toBeVisible();
  await table.getByRole('button', { name: 'View summary for machine-free', exact: true }).click();
  const summary = page.locator('#machine-drawer .resource-summary');
  await expect(summary).toContainText('24.7');
  await expect(summary).toContainText('H100');
  await expect(summary).toContainText('3.0GHz');
  await expect(summary).toContainText('E2E-MACHINE-FREE');
  await expect(summary.getByRole('table')).toHaveCount(0);
  await page.getByRole('button', { name: 'Close details', exact: true }).click();
  await table.getByRole('button', { name: 'View summary for Next host', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Hardware detail', exact: true }).locator('.resource-summary')).toContainText('Not reported in registration');
  expect(hardwareApi.requests.every((request) => request.method === 'GET')).toBe(true);
});

test('rack and tray summaries show detail firmware, survive refresh, and support keyboard navigation', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state.rack[0].components[0].firmwareVersion = '24.11.3';
  hardwareApi.state.rack[0].description = { profile: 'GB200-NVL72', cooling: 'liquid' };
  // The detail endpoint can report more than the collection response.
  await page.route('**/nico/tray/tray-a?*', (route) => route.fulfill({ json: { ...hardwareApi.state.tray[0], firmwareVersion: '25.02.8' } }));
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'machines');
  await page.getByRole('navigation', { name: 'Infrastructure workspace' }).getByRole('link', { name: 'Racks & equipment', exact: true }).click();
  const button = page.getByRole('button', { name: 'View summary for Rack A12', exact: true });
  await button.focus();
  await button.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Hardware detail', exact: true });
  await expect(dialog.getByRole('region', { name: 'Component firmware' })).toContainText('24.11.3');
  await expect(dialog.locator('.resource-summary')).toContainText('GB200-NVL72');
  await expect(dialog.locator('.resource-summary')).not.toContainText('[object Object]');
  await expect(dialog.getByRole('region', { name: 'Firmware & state', exact: true })).toContainText('Not reported');
  await expect(dialog.getByRole('table')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(button).toBeFocused();
  await page.getByRole('tab', { name: 'Observed trays', exact: true }).click();
  await page.getByRole('button', { name: 'View summary for Switch A', exact: true }).click();
  await expect(dialog.locator('.resource-summary')).toContainText('25.02.8');
  await page.reload();
  await expect(dialog.locator('.resource-summary')).toContainText('25.02.8');
  await dialog.locator('summary').filter({ hasText: 'Response fields' }).click();
  await expect(dialog.locator('.hardware-json')).toContainText('25.02.8');
  expect(hardwareApi.requests.every((request) => request.method === 'GET')).toBe(true);
});

test('Infrastructure unifies expected and discovered hosts, telemetry, and hardware navigation', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state['expected-machine'] = [
    { id: 'em-known', siteId: 'site-a', name: 'My discovered host', chassisSerialNumber: 'E2E-MACHINE-FREE', machineId: null },
    { id: 'em-pending', siteId: 'site-a', name: 'My next host', chassisSerialNumber: 'NEW-SERIAL', machineId: null }
  ];
  hardwareApi.state.tray.push({ id: 'compute-tray', siteId: 'site-a', serialNumber: 'E2E-MACHINE-FREE', powerState: 'on', firmwareVersion: '24.7', name: 'Compute tray' });
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'machines');
  const table = page.getByRole('table', { name: 'Machine inventory', exact: true });
  await expect(page.locator('.sidebar [data-view="hardware"]')).toHaveCount(0);
  await expect(table.getByRole('row').filter({ hasText: 'My discovered host' })).toHaveCount(1);
  await expect(table.getByRole('row').filter({ hasText: 'My discovered host' })).toContainText('24.7');
  await expect(table.getByRole('row').filter({ hasText: 'My next host' })).toContainText('Awaiting hardware report');
  await expect(page.getByRole('region', { name: 'Rack hardware overview' })).toContainText('2 on');
  await page.getByLabel('Filter machine status').selectOption('Expected');
  await expect(table.getByRole('row')).toHaveCount(2);
  await table.getByRole('link', { name: /My next host/ }).click();
  await expect(page.getByRole('dialog', { name: 'Hardware detail', exact: true })).toContainText('NEW-SERIAL');
  await page.getByRole('button', { name: 'Close detail', exact: true }).click();
  await page.locator('[data-hw-group="observed"]').click();
  await expect(page.getByRole('heading', { name: 'Infrastructure', exact: true })).toBeVisible();
  await expect(page.locator('.nav-item[data-view="machines"]')).toHaveClass(/active/);
  await page.getByRole('navigation', { name: 'Infrastructure workspace' }).getByRole('link', { name: 'Machines', exact: true }).click();
  await expect(table).toBeVisible();
  expect(hardwareApi.requests.every((request) => request.method === 'GET')).toBe(true);
});

test('missing machine and equipment responses do not masquerade as waiting discovery or healthy hardware', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state['expected-machine'] = [{ id: 'em-pending', siteId: 'site-a', name: 'Pending host', chassisSerialNumber: 'NEW-SERIAL' }];
  hardwareApi.failures.set('GET tray', { status: 503 });
  await page.route('**/nico/machine?*', (route) => route.fulfill({ status: 503, json: { message: 'Machine inventory unavailable' } }));
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'machines');
  await expect(page.getByRole('table', { name: 'Machine inventory' })).toContainText('Discovery not verified');
  const hardware = page.getByRole('region', { name: 'Rack hardware overview' });
  await expect(hardware).toContainText('Unavailable');
  await expect(hardware).not.toContainText('0 equipment issues');
});

test('tenant Infrastructure does not expose provider tray telemetry', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state.tray[0].firmwareVersion = 'provider-secret-firmware';
  hardwareApi.state['expected-machine'] = [{ id: 'em-known', siteId: 'site-a', name: 'My authorized host', chassisSerialNumber: 'E2E-MACHINE-FREE', machineId: null }];
  await openMockNICo(page, nicoApi, 'tenant');
  await navigateTo(page, 'machines');
  await expect(page.getByRole('region', { name: 'Rack hardware overview' })).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText('provider-secret-firmware');
  await expect(page.getByRole('table', { name: 'Machine inventory' }).getByRole('row').filter({ hasText: 'My authorized host' })).toHaveCount(1);
  await expect(page.locator('[data-expected-machine]')).toHaveCount(0);
  await page.getByRole('button', { name: 'View summary for My authorized host', exact: true }).click();
  await expect(page.locator('#machine-drawer .resource-summary')).not.toContainText('provider-secret-firmware');
  await expect(page.locator('#machine-drawer .resource-summary')).not.toContainText('E2E-MACHINE-FREE');
  expect(hardwareApi.requests.some((request) => request.path === 'tray')).toBe(false);
});
