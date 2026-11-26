// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { test, expect } = require('./fixtures/hardware-api');
const { openMockNICo, navigateTo } = require('./support/ui');

test('hardware keeps unrelated failures in an accessible disclosure and preserves other views', async ({ page, nicoApi, hardwareApi }) => {
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'hardware');
  await expect(page.getByRole('table', { name: 'Expected racks', exact: true })).toBeVisible();
  const issues = page.locator('.other-service-issues');
  const summary = issues.locator('summary');
  await expect(summary).toHaveText(/Other service issues \([1-9]\d*\)/);
  await expect(page.locator('.collection-warning')).toHaveCount(0);
  await expect(issues.locator('li').filter({ hasText: 'VPCs' })).not.toBeVisible();
  await summary.focus();
  await page.keyboard.press('Enter');
  await expect(issues.locator('li').filter({ hasText: 'VPCs' })).toBeVisible();
  await expect(issues).toContainText('HTTP 403: Forbidden for the current API authorization context');
  expect(hardwareApi.requests.some((request) => request.path === 'expected-rack')).toBe(true);

  await navigateTo(page, 'network');
  await expect(page.locator('.other-service-issues')).toHaveCount(0);
  await expect(page.locator('.collection-warning')).toContainText('VPCs');
  await expect(page.locator('.collection-warning')).toContainText('HTTP 403');
});

test('hardware keeps tenant access failures prominent while network failures are collapsed', async ({ page, nicoApi, hardwareApi }) => {
  nicoApi.denials.add('GET tenant/account');
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'hardware');
  const relevant = page.locator('.collection-warning');
  await expect(relevant).toBeVisible();
  await expect(relevant).toContainText('Tenant accounts');
  await expect(relevant).toContainText('HTTP 403');
  await expect(relevant).not.toContainText('VPCs');
  const issues = page.locator('.other-service-issues');
  await expect(issues).not.toContainText('Tenant accounts');
  await expect(issues.locator('summary')).toBeVisible();
  expect(hardwareApi.state['expected-rack']).toHaveLength(1);
});

test('hardware keeps site-discovery failures prominent', async ({ page, nicoApi, hardwareApi }) => {
  nicoApi.denials.add('GET site');
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'hardware');
  const relevant = page.locator('.collection-warning');
  await expect(relevant).toBeVisible();
  await expect(relevant).toContainText('Sites');
  await expect(relevant).toContainText('HTTP 403');
  await expect(page.locator('.other-service-issues')).not.toContainText('Sites');
  expect(hardwareApi.requests.some((request) => request.path === 'expected-rack')).toBe(false);
});
