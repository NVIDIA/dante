// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { test, expect } = require('./fixtures/hardware-api');
const { openMockNICo, navigateTo } = require('./support/ui');

const setupUrl = 'https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/component-manager-rms-backends';
const docsUrl = (operation) => `https://docs.nvidia.com/rms/documentation/operations/${operation}/`;
const action = (scope, name) => scope.locator(`[data-hw-action="${name}"]`);
const editor = (page) => page.locator('.hardware-editor');
const detail = (page) => page.locator('.hardware-detail');

async function chooseTab(page, name) {
  if (await detail(page).count()) await action(detail(page), 'close-detail').click();
  const group = name.startsWith('Expected') ? 'expected' : name.startsWith('Observed') ? 'observed' : 'operations';
  const groupButton = page.locator(`[data-hw-group="${group}"]`);
  if (await groupButton.getAttribute('aria-pressed') !== 'true') await groupButton.click();
  await page.getByRole('tab', { name, exact: true }).click();
  await expect(page.getByRole('table', { name, exact: true })).toBeVisible();
}

async function open(page, nicoApi, tab = 'Observed racks') {
  await openMockNICo(page, nicoApi);
  await navigateTo(page, 'hardware');
  await chooseTab(page, tab);
}

async function clickAction(page, name) {
  const button = action(page, name).first();
  const disclosure = button.locator('xpath=ancestor::details[not(@open)]');
  if (await disclosure.count()) await disclosure.first().locator('summary').first().click();
  await button.click();
}

async function expectExternalLink(help, href) {
  const link = help.locator(`a[href="${href}"]`);
  await expect(link).toBeVisible();
  await expect(link).toHaveAttribute('target', '_blank');
  await expect(link).toHaveAttribute('rel', /\bnoopener\b/);
  await expect(link).toHaveAttribute('rel', /\bnoreferrer\b/);
  return link;
}

async function openHelp(scope, context, operation) {
  const help = scope.locator(`details.hardware-rms-context[data-hw-rms="${context}"]`);
  await expect(help).toHaveCount(1);
  const summary = help.locator('summary');
  await expect(summary).toContainText('RMS integration');
  await summary.focus();
  if (!(await help.evaluate((element) => element.open))) await summary.press('Enter');
  await expect(help).toHaveJSProperty('open', true);
  await expect(help).toContainText(/NICo REST does not report (?:the )?selected backend/i);
  await expectExternalLink(help, setupUrl);
  await expectExternalLink(help, docsUrl(operation));
  return help;
}

test('observed inventory RMS help opens by keyboard and survives selecting hardware', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi);
  for (const [tab, id] of [['Observed racks', 'A/12'], ['Observed trays', 'tray-a']]) {
    await chooseTab(page, tab);
    const help = await openHelp(page.locator('.hardware-inventory'), 'inventory', 'inventory');
    const checkbox = page.getByRole('checkbox', { name: `Select ${id}`, exact: true });
    await checkbox.check();
    await expect(help).toHaveJSProperty('open', true);
    await expect(checkbox).toBeFocused();
    await expectExternalLink(help, docsUrl('inventory'));
  }
  expect(hardwareApi.requests.every((request) => request.method === 'GET')).toBe(true);
});

test('observed detail and single hardware actions link to the relevant RMS operation', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi);
  await action(page, 'detail').first().click();
  await openHelp(detail(page), 'hardware', 'inventory');
  for (const [operation, document] of [['power', 'power-control'], ['firmware', 'firmware']]) {
    await action(detail(page), operation).click();
    await openHelp(editor(page), operation, document);
    await action(editor(page), 'close-form').first().click();
    await expect(action(detail(page), operation)).toBeFocused();
  }
  expect(hardwareApi.requests.every((request) => request.method === 'GET')).toBe(true);
});

test('batch, domain, and firmware-run dialogs retain operation-specific RMS help', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi);
  await page.getByRole('checkbox', { name: 'Select A/12', exact: true }).check();
  for (const [name, context, document] of [
    ['power-selected', 'power', 'power-control'],
    ['firmware-selected', 'firmware', 'firmware'],
    ['domain-power', 'power', 'power-control'],
    ['domain-firmware', 'firmware', 'firmware']
  ]) {
    await clickAction(page, name);
    await openHelp(editor(page), context, document);
    await action(editor(page), 'close-form').first().click();
  }
  await chooseTab(page, 'Task runs');
  await action(page, 'run-create').click();
  await openHelp(editor(page), 'firmware', 'firmware');
  expect(hardwareApi.requests.every((request) => request.method === 'GET')).toBe(true);
});

test('RMS documentation links participate in modal keyboard navigation', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi);
  await action(page, 'detail').first().click();
  await action(detail(page), 'power').click();
  const dialog = editor(page);
  const help = await openHelp(dialog, 'power', 'power-control');
  await help.locator('summary').focus();
  const links = help.locator('a[href]');
  for (let index = 0; index < await links.count(); index += 1) {
    await page.keyboard.press('Tab');
    await expect(links.nth(index)).toBeFocused();
  }
  const close = dialog.getByRole('button', { name: 'Close editor', exact: true });
  const submit = dialog.getByRole('button', { name: 'Start operation', exact: true });
  await close.focus();
  await page.keyboard.press('Shift+Tab');
  await expect(submit).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(close).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(action(detail(page), 'power')).toBeFocused();
  expect(hardwareApi.requests.every((request) => request.method === 'GET')).toBe(true);
});

test('RMS help avoids unrelated screens while rack profiles explain conditional setup', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Expected racks');
  for (const tab of ['Expected racks', 'Expected machines', 'Expected switches', 'Expected power shelves', 'Tasks', 'Task runs', 'Task rules']) {
    await chooseTab(page, tab);
    await expect(page.locator('.hardware-rms-context')).toHaveCount(0);
  }
  await chooseTab(page, 'Expected racks');
  await action(page, 'detail').first().click();
  await expectExternalLink(detail(page), setupUrl);
  await expect(detail(page).locator('.hardware-rms-context')).toHaveCount(0);
  await action(detail(page), 'close-detail').click();
  await action(page, 'create').click();
  const profileField = editor(page).locator('.hardware-field').filter({ has: page.locator('[name="rackProfileId"]') });
  await expect(profileField).toContainText(/RMS/);
  await expect(profileField).toContainText(/(?:if|when|RMS-backed|sites using)/i);
  const setup = profileField.getByRole('link', { name: 'RMS setup (opens in a new tab)', exact: true });
  await expect(setup).toHaveAttribute('href', setupUrl);
  await expect(editor(page).locator('.hardware-rms-context')).toHaveCount(0);
  await action(editor(page), 'close-form').first().click();
  await chooseTab(page, 'Observed racks');
  await action(page, 'detail').first().click();
  await action(detail(page), 'bringup').click();
  await expect(editor(page).locator('.hardware-rms-context')).toHaveCount(0);
  await action(editor(page), 'close-form').first().click();
  await action(detail(page), 'close-detail').click();
  await action(page, 'validation-all').click();
  await expect(detail(page)).toBeVisible();
  await expect(detail(page).locator('.hardware-rms-context')).toHaveCount(0);
  expect(hardwareApi.requests.every((request) => request.method === 'GET')).toBe(true);
});
