// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { test, expect } = require('./fixtures/hardware-api');
const { openMockNICo, navigateTo } = require('./support/ui');
const editor = (page) => page.locator('.hardware-editor');
const input = (page, name) => editor(page).locator(`[name="${name}"]`);
const action = (page, name) => page.locator(`[data-hw-action="${name}"]`);
async function reveal(locator) {
  await locator.waitFor({ state: 'attached' });
  const collapsed = locator.locator('xpath=ancestor::details[not(@open)]');
  while (await collapsed.count()) await collapsed.first().locator('summary').first().click();
  return locator;
}
async function fill(page, name, value) { await (await reveal(input(page, name))).fill(value); }
async function clickAction(page, name) { await (await reveal(action(page, name).first())).click(); }
async function closeDetail(page) {
  if (await page.locator('.hardware-detail').count()) await action(page, 'close-detail').click();
}
async function chooseTab(page, name) {
  await closeDetail(page);
  const group = name.startsWith('Expected') ? 'expected' : name.startsWith('Observed') ? 'observed' : 'operations';
  const groupButton = page.locator(`[data-hw-group="${group}"]`);
  if (await groupButton.getAttribute('aria-pressed') !== 'true') await groupButton.click();
  await page.getByRole('tab', { name, exact: true }).click();
}
async function open(page, nicoApi, tab = 'Expected racks', role = 'provider') {
  await openMockNICo(page, nicoApi, role);
  await navigateTo(page, 'hardware');
  await chooseTab(page, tab);
  await expect(page.getByRole('table', { name: tab, exact: true })).toBeVisible();
}
async function save(page, label = 'Save', confirm = false) {
  if (confirm) await input(page, 'confirm').check();
  await editor(page).getByRole('button', { name: label, exact: true }).click();
  await expect(editor(page)).toHaveCount(0);
}

test('pending tray discovery preserves paginated inventory without actionable synthetic IDs', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state.tray.push(...Array.from({ length: 201 }, (_, i) => ({
    id: '', siteId: 'site-a', rackId: 'A/12', type: 'Compute',
    name: `Expected host ${i}`, serialNumber: `HOST-${i}`, position: { slotId: i + 2 }
  })));
  await open(page, nicoApi, 'Observed trays');
  await expect(page.locator('.hardware-record-count')).toHaveText('202 records · 1 discovered · 201 awaiting discovery');
  const pending = page.locator('[data-hw-pending-discovery]');
  await expect(pending).toHaveCount(201);
  await expect(pending.last()).toContainText('HOST-200');
  await expect(pending.last()).toContainText('A/12');
  await expect(pending.last()).toContainText('Awaiting discovery');
  await expect(pending.locator('button, a, input, [data-hw-id], [data-hw-select]')).toHaveCount(0);
  await expect(page.locator('[data-hw-record=""]')).toHaveCount(0);
  await page.getByLabel('Select tray-a', { exact: true }).check();
  await clickAction(page, 'power-selected');
  await input(page, 'state').selectOption('on');
  await save(page, 'Start operation', true);
  expect(hardwareApi.last('PATCH', 'tray/power').body.filter.ids).toEqual(['tray-a']);
  hardwareApi.state.tray[201].id = 'newly-discovered-host';
  await clickAction(page, 'refresh');
  await expect(page.locator('.hardware-record-count')).toHaveText('202 records · 2 discovered · 200 awaiting discovery');
  await expect(page.locator('[data-hw-record="newly-discovered-host"] [data-hw-action="detail"]')).toBeVisible();
  expect(hardwareApi.requests.some((r) => r.path === 'tray' && r.query.pageNumber === '3')).toBe(true);
});

for (const invalid of [
  { name: 'missing serial and Core identity', row: { id: '', name: 'Unidentified tray' }, error: 'invalid identity' },
  { name: 'another site', row: { id: '', serialNumber: 'OTHER-SITE', siteId: 'site-b' }, error: 'outside the requested site' },
  { name: 'duplicate discovered Core identity', row: { id: 'tray-a', serialNumber: 'DUPLICATE' }, error: 'repeated item tray-a' }
]) test(`tray discovery keeps the ${invalid.name} guard`, async ({ page, nicoApi, hardwareApi }) => {
  await page.route('**/nico/tray?**', (route) => route.fulfill({ json: [hardwareApi.state.tray[0], invalid.row] }));
  await open(page, nicoApi, 'Observed trays');
  await expect(page.getByRole('alert')).toContainText(invalid.error);
  await expect(page.locator('[data-hw-pending-discovery]')).toHaveCount(0);
});

for (const spec of [
  { tab: 'Expected racks', path: 'expected-rack', fields: { rackId: 'NEW/1', rackProfileId: 'gb300' } },
  { tab: 'Expected machines', path: 'expected-machine', fields: { chassisSerialNumber: 'MC001', bmcMacAddress: '02:00:00:00:00:01' } },
  { tab: 'Expected switches', path: 'expected-switch', fields: { switchSerialNumber: 'SW001', bmcMacAddress: '02:00:00:00:00:02' } },
  { tab: 'Expected power shelves', path: 'expected-power-shelf', fields: { shelfSerialNumber: 'PS001', bmcMacAddress: '02:00:00:00:00:03' } }
]) test(`${spec.tab} create, canonical detail, patch and delete`, async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, spec.tab);
  await clickAction(page, 'create');
  for (const [key, value] of Object.entries({ ...spec.fields, name: 'New equipment' })) await fill(page, key, value);
  if (spec.path !== 'expected-rack') {
    await fill(page, 'defaultBmcPassword', 'private-bmc');
    await fill(page, 'slotId', '0');
  }
  await save(page);
  const request = hardwareApi.last('POST', spec.path);
  expect(request.body.siteId).toBe('site-a');
  const item = hardwareApi.state[spec.path].find((v) => v.name === 'New equipment');
  expect(hardwareApi.last('GET', `${spec.path}/${item.id}`)).toBeTruthy();
  const row = page.locator(`[data-hw-record="${item.id}"]`);
  await row.locator('[data-hw-action="detail"]').click();
  await expect(page.getByLabel('Hardware detail')).toContainText('New equipment');
  await expect(page.getByLabel('Hardware detail')).not.toContainText('private-bmc');
  await closeDetail(page);
  await row.locator('[data-hw-action="edit"]').click();
  if (spec.path === 'expected-rack') await expect(input(page, 'rackId')).toHaveCount(0);
  else await expect(input(page, 'defaultBmcPassword')).toHaveValue('');
  await fill(page, 'name', 'Renamed equipment');
  await fill(page, 'labels', '{}');
  await save(page);
  expect(hardwareApi.last('PATCH', `${spec.path}/${item.id}`).body).toEqual({ name: 'Renamed equipment', labels: {} });
  await row.locator('[data-hw-action="delete"]').click();
  await save(page, 'Delete', true);
  expect(hardwareApi.last('DELETE', `${spec.path}/${item.id}`)).toBeTruthy();
  await expect(row).toHaveCount(0);
});

test('batch machines and replace/delete-all racks use the documented body shapes', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Expected machines');
  await clickAction(page, 'batch-create');
  await fill(page, 'items', JSON.stringify([{ chassisSerialNumber: 'M1', bmcMacAddress: '02:00:00:00:00:01', name: 'One' }, { chassisSerialNumber: 'M2', bmcMacAddress: '02:00:00:00:00:02', name: 'Two' }]));
  await save(page, 'Save', true);
  expect(hardwareApi.last('POST', 'expected-machine/batch').body.every((r) => r.siteId === 'site-a')).toBe(true);
  await clickAction(page, 'batch-update');
  const updates = hardwareApi.state['expected-machine'].map((r) => ({ id: r.id, labels: { batch: 'yes' } }));
  await fill(page, 'items', JSON.stringify(updates));
  await save(page, 'Save', true);
  expect(hardwareApi.last('PATCH', 'expected-machine/batch').body).toEqual(updates);
  await chooseTab(page, 'Expected racks');
  await clickAction(page, 'replace-all');
  await fill(page, 'items', '[{"rackId":"R1","rackProfileId":"gb300"}]');
  await save(page, 'Save', true);
  expect(hardwareApi.last('PUT', 'expected-rack').body).toEqual({ siteId: 'site-a', expectedRacks: [{ siteId: 'site-a', rackId: 'R1', rackProfileId: 'gb300' }] });
  await clickAction(page, 'delete-all');
  await save(page, 'Delete all', true);
  expect(hardwareApi.last('DELETE', 'expected-rack/all').query).toEqual({ siteId: 'site-a' });
  expect(hardwareApi.state['expected-rack']).toHaveLength(0);
});

test('rack and tray actions show validation and track returned task IDs', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Observed racks');
  await action(page, 'detail').first().click();
  await expect(page.getByLabel('Hardware detail')).toContainText('A/12');
  await clickAction(page, 'validation');
  await page.getByText('Validation findings', { exact: true }).click();
  await expect(page.getByRole('table', { name: 'Inventory differences' })).toContainText('SW002');
  await clickAction(page, 'power');
  await input(page, 'state').selectOption('on');
  await save(page, 'Start operation', true);
  expect(hardwareApi.last('PATCH', 'rack/A/12/power').body).toEqual({ siteId: 'site-a', state: 'on' });
  await expect(page.getByLabel('Operation progress')).toContainText('Running');
  hardwareApi.state.task[0].status = 'Failed';
  hardwareApi.state.task[0].message = 'Power sequence failed at switch';
  await clickAction(page, 'poll');
  await expect(page.getByLabel('Operation progress')).toContainText('Power sequence failed at switch');
  await chooseTab(page, 'Observed trays');
  await page.getByLabel('Select tray-a', { exact: true }).check();
  await clickAction(page, 'firmware-selected');
  await fill(page, 'version', '2.0');
  await fill(page, 'targets', '["bmc"]');
  await save(page, 'Start operation', true);
  expect(hardwareApi.last('PATCH', 'tray/firmware').body).toEqual({ siteId: 'site-a', version: '2.0', targets: ['bmc'], filter: { ids: ['tray-a'] } });
});

test('rack batch uses unique names, and domains use explicit observed IDs', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Observed racks');
  await page.getByLabel('Select A/12', { exact: true }).check();
  await clickAction(page, 'bringup-selected');
  await save(page, 'Start operation', true);
  expect(hardwareApi.last('POST', 'rack/bringup').body).toEqual({ siteId: 'site-a', filter: { names: ['Rack A12'] } });
  await clickAction(page, 'domain-firmware');
  await fill(page, 'domainIds', '["domain-a"]');
  await fill(page, 'version', '3.0');
  await save(page, 'Start operation', true);
  expect(hardwareApi.last('PATCH', 'domain/nvlink/firmware').body).toEqual({ siteId: 'site-a', domainIds: ['domain-a'], version: '3.0' });
});

test('firmware run creation and phase advancement, targets, pause/resume/cancel', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Task runs');
  await clickAction(page, 'run-create');
  await fill(page, 'name', 'Canary');
  await fill(page, 'version', '2.0');
  await fill(page, 'percentage', '10');
  await fill(page, 'seed', 'test');
  await save(page, 'Create run', true);
  const req = hardwareApi.last('POST', 'task/run');
  expect(req.body.operation).toEqual({ firmware: { version: '2.0' } });
  expect(req.body.options.phasePolicy.equal).toEqual({ phaseCount: 2 });
  expect(req.body.selector).toEqual({ percentage: { percent: 10, seed: 'test' } });
  const run = hardwareApi.state['task/run'][0];
  await expect(action(page, 'task-advance')).toBeVisible();
  await clickAction(page, 'targets');
  expect(hardwareApi.last('GET', `task/run/${run.id}/target`).query.phaseScope).toBe('currentAndCompletedPhases');
  await clickAction(page, 'task-advance');
  await fill(page, 'expectedPhaseIndex', '1');
  await save(page, 'Advance phase', true);
  expect(hardwareApi.last('POST', `task/run/${run.id}/advance`).body).toEqual({ siteId: 'site-a', expectedPhaseIndex: 1 });
  await clickAction(page, 'task-pause');
  await save(page, 'Pause run', true);
  await clickAction(page, 'task-resume');
  await save(page, 'Resume run', true);
  await clickAction(page, 'task-cancel');
  await fill(page, 'reason', 'Maintenance ended');
  await save(page, 'Cancel run', true);
  expect(hardwareApi.last('POST', `task/run/${run.id}/cancel`).body).toEqual({ siteId: 'site-a', reason: 'Maintenance ended' });
});

test('task rule CRUD preserves immutable operation fields and uses delete query scope', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Task rules');
  await clickAction(page, 'create');
  await fill(page, 'name', 'Slow power on');
  await input(page, 'operationType').selectOption('PowerControl');
  await fill(page, 'operationCode', 'on');
  await fill(page, 'ruleDefinition', '{"version":"v1","steps":[]}');
  await save(page);
  const rule = hardwareApi.state['task/rule'][0];
  await clickAction(page, 'edit');
  await expect(input(page, 'operationType')).toHaveCount(0);
  await fill(page, 'name', 'Power on');
  await save(page);
  expect(hardwareApi.last('PATCH', `task/rule/${rule.id}`).body).toEqual({ name: 'Power on', siteId: 'site-a' });
  await clickAction(page, 'delete');
  await save(page, 'Delete', true);
  expect(hardwareApi.last('DELETE', `task/rule/${rule.id}`).query).toEqual({ siteId: 'site-a' });
});

test('pagination loads all expected records and failures remain unavailable', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state['expected-rack'] = Array.from({ length: 101 }, (_, i) => ({ id: `er-${i}`, siteId: 'site-a', rackId: `R${i}`, rackProfileId: 'gb300' }));
  await open(page, nicoApi);
  await expect(page.locator('[data-hw-record]')).toHaveCount(101);
  expect(hardwareApi.requests.some((r) => r.path === 'expected-rack' && r.query.pageNumber === '2')).toBe(true);
  hardwareApi.failures.set('GET expected-rack', { status: 503 });
  await clickAction(page, 'refresh');
  await expect(page.locator('#hardware-content')).toContainText('Inventory unavailable');
  await expect(action(page, 'create')).toHaveCount(0);
  await expect(page.locator('#hardware-content [role="alert"]')).toContainText('503');
});

test('mutation errors retain the form, redact credentials and latch forbidden writes', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Expected switches');
  hardwareApi.failures.set('POST expected-switch', { status: 403, body: { message: 'Rejected password private-bmc', data: { defaultBmcPassword: 'private-bmc' } } });
  await clickAction(page, 'create');
  await fill(page, 'switchSerialNumber', 'SW1');
  await fill(page, 'bmcMacAddress', '02:00:00:00:00:01');
  await fill(page, 'defaultBmcPassword', 'private-bmc');
  await editor(page).getByRole('button', { name: 'Save', exact: true }).click();
  await expect(editor(page).getByRole('alert')).toContainText('403');
  await expect(editor(page).getByRole('alert')).not.toContainText('private-bmc');
  await clickAction(page, 'close-form');
  await expect(action(page, 'create')).toHaveCount(0);
});

test('provider viewers can inspect expected inventory but cannot mutate or call Flow', async ({ page, nicoApi, hardwareApi }) => {
  nicoApi.developmentAuthEnabled = false;
  nicoApi.setSession({
    role: 'provider',
    organization: 'test-org',
    authorizationRoles: ['PROVIDER_VIEWER'],
    serviceAccountMode: false
  });
  await page.goto('./');
  await expect(page.locator('html')).toHaveAttribute('data-nico-data-mode', 'live');
  await navigateTo(page, 'hardware');
  await expect(page.getByRole('table', { name: 'Expected racks', exact: true })).toBeVisible();
  await expect(action(page, 'create')).toHaveCount(0);
  await expect(action(page, 'edit')).toHaveCount(0);
  await chooseTab(page, 'Observed trays');
  await expect(page.locator('#hardware-content')).toContainText('Provider Admin');
  expect(hardwareApi.last('GET', 'tray')).toBeUndefined();
});

test('privileged tenants manage expected equipment only at enabled sites', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Expected racks', 'tenant');
  await expect(action(page, 'create')).toBeVisible();
  await chooseTab(page, 'Observed trays');
  await expect(page.locator('#hardware-content')).toContainText('Provider Admin');
  expect(hardwareApi.last('GET', 'tray')).toBeUndefined();
  await chooseTab(page, 'Expected racks');
  const prior = hardwareApi.requests.filter((r) => r.path === 'expected-rack').length;
  await page.getByLabel('Inventory site scope').selectOption('site-disabled');
  await expect(page.locator('#hardware-content')).toContainText('targeted instance creation access');
  expect(hardwareApi.requests.filter((r) => r.path === 'expected-rack')).toHaveLength(prior);
});

test('later-page failure retains partial records and prevents bulk replacement', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state['expected-rack'] = Array.from({ length: 101 }, (_, i) => ({ id: `er-${i}`, siteId: 'site-a', rackId: `R${i}`, rackProfileId: 'gb300' }));
  await page.route('**/nico/expected-rack?**', (route) => new URL(route.request().url()).searchParams.get('pageNumber') === '2'
    ? route.fulfill({ status: 503, json: { message: 'Page two offline' } }) : route.fallback());
  await open(page, nicoApi);
  await expect(page.locator('[data-hw-record]')).toHaveCount(100);
  await expect(page.locator('#hardware-content')).toContainText('100+ records · partial');
  await expect(page.locator('#hardware-content')).toContainText('Page 2 unavailable');
  await expect(action(page, 'replace-all')).toHaveCount(0);
});

test('rejects a successful list response containing cross-site equipment', async ({ page, nicoApi, hardwareApi }) => {
  void hardwareApi;
  await page.route('**/nico/expected-rack?**', (route) => route.fulfill({ json: [{ id: 'private-rack', siteId: 'other-site', rackId: 'PRIVATE', rackProfileId: 'private' }] }));
  await open(page, nicoApi);
  await expect(page.locator('#hardware-content')).toContainText('outside the requested site');
  await expect(page.locator('#hardware-content')).not.toContainText('PRIVATE');
  await expect(action(page, 'create')).toHaveCount(0);
});

test('switching sites invalidates late reads and closes credential editors', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Expected switches');
  await clickAction(page, 'create');
  await fill(page, 'defaultBmcPassword', 'temporary-secret');
  await editor(page).getByRole('button', { name: 'Cancel', exact: true }).click();
  await page.getByLabel('Inventory site scope').selectOption('site-disabled');
  await expect(editor(page)).toHaveCount(0);
  await expect(page.locator('input[type="password"]')).toHaveCount(0);
  await expect(page.getByRole('table', { name: 'Expected switches', exact: true })).toBeVisible();
  hardwareApi.delay = 400;
  await page.getByLabel('Inventory site scope').selectOption('site-a');
  await page.getByLabel('Inventory site scope').selectOption('site-disabled');
  await expect(page.getByRole('table', { name: 'Expected switches', exact: true })).toBeVisible();
  await expect(page.locator('#hardware-content')).not.toContainText('temporary-secret');
  expect(hardwareApi.last('GET', 'expected-switch').query.siteId).toBe('site-disabled');
});

test('a false-success patch reports failed read-back without retrying the write', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi);
  await page.route('**/nico/expected-rack/er-a', (route) => route.request().method() === 'PATCH'
    ? route.fulfill({ json: { ...hardwareApi.state['expected-rack'][0], name: 'Ignored edit' } }) : route.fallback());
  await clickAction(page, 'edit');
  await fill(page, 'name', 'Requested new name');
  await save(page);
  await expect(page.locator('#hardware-content')).toContainText('verification failed');
  await expect(page.locator('#hardware-content')).toContainText('Read-back differs');
  await expect(editor(page)).toHaveCount(0);
});

test('expected rack links expose associated equipment and observed tray details', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state['expected-switch'] = [{ id: 'es-a', siteId: 'site-a', rackId: 'A/12', switchSerialNumber: 'SW001', bmcMacAddress: '02:00:00:00:00:01' }];
  await open(page, nicoApi);
  await clickAction(page, 'detail');
  await clickAction(page, 'expected-children');
  await expect(page.getByRole('table', { name: 'Expected equipment', exact: true })).toContainText('SW001');
  await clickAction(page, 'observed-link');
  await expect(page.getByRole('region', { name: 'Component firmware', exact: true })).toBeVisible();
  await clickAction(page, 'tray-link');
  await expect(page.getByLabel('Hardware detail')).toContainText('Switch A');
  await expect(page.getByLabel('Hardware detail')).toContainText('Firmware version');
});

test('task cancellation tracks the authoritative terminal state', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state.task = [{ id: 'task-a', status: 'Running', message: 'Power sequence', report: { version: 1, stages: [{ number: 1, status: 'running', steps: [{ componentType: 'NVSwitch', status: 'running' }] }] } }];
  await open(page, nicoApi, 'Tasks');
  await clickAction(page, 'detail');
  await expect(page.getByRole('table', { name: 'Execution report', exact: true })).toContainText('NVSwitch');
  await clickAction(page, 'task-cancel');
  await save(page, 'Cancel task', true);
  expect(hardwareApi.last('POST', 'task/task-a/cancel').body).toEqual({ siteId: 'site-a' });
  await expect(page.getByLabel('Hardware detail')).toContainText('Terminated');
  await expect(action(page, 'task-cancel')).toHaveCount(0);
});

test('Infrastructure links into the hardware workspace without separate Operations or rack pages', async ({ page, nicoApi, hardwareApi }) => {
  void hardwareApi;
  await open(page, nicoApi);
  await expect(page.getByRole('complementary', { name: 'NICo navigation' }).getByRole('button', { name: 'Racks & DPUs' })).toHaveCount(0);
  await expect(page.locator('.nav-item[data-view="operations"]')).toHaveCount(0);
  await navigateTo(page, 'machines');
  await page.getByRole('navigation', { name: 'Infrastructure workspace' }).getByRole('link', { name: 'Racks & equipment', exact: true }).click();
  await expect(page.getByRole('tab', { name: 'Observed racks', exact: true })).toHaveAttribute('aria-selected', 'true');
  await expect(page).toHaveURL(/#provider\/hardware\/racks\?site=site-a$/);
});

test('background task polling preserves an in-progress editor', async ({ page, nicoApi, hardwareApi }) => {
  void hardwareApi;
  await open(page, nicoApi, 'Observed racks');
  await page.clock.install();
  await action(page, 'detail').first().click();
  await clickAction(page, 'power');
  await input(page, 'state').selectOption('on');
  await save(page, 'Start operation', true);
  await expect(page.getByLabel('Operation progress')).toContainText('Running');
  await clickAction(page, 'domain-firmware');
  await fill(page, 'version', 'version-being-edited');
  await page.clock.fastForward(4000);
  await expect(input(page, 'version')).toHaveValue('version-being-edited');
  await expect(input(page, 'version')).toBeFocused();
});


test('editors provide readable JSON controls and ordinary input padding', async ({ page, nicoApi, hardwareApi }) => {
  void hardwareApi;
  await open(page, nicoApi, 'Expected switches');
  await clickAction(page, 'create');
  await fill(page, 'labels', '{"room":"A","rack":"12","purpose":"training"}');
  const geometry = await input(page, 'labels').evaluate((element) => ({ height: element.getBoundingClientRect().height, padding: parseFloat(getComputedStyle(element).paddingLeft) }));
  expect(geometry.height).toBeGreaterThanOrEqual(120);
  expect(geometry.padding).toBeLessThan(24);
  const normalPadding = await input(page, 'name').evaluate((element) => parseFloat(getComputedStyle(element).paddingLeft));
  expect(normalPadding).toBeLessThan(24);
  const dialog = await editor(page).boundingBox();
  expect(dialog.y).toBeGreaterThanOrEqual(0);
  expect(dialog.y + dialog.height).toBeLessThanOrEqual(page.viewportSize().height);
});

test('hardware dialogs contain keyboard focus and Escape returns it to the opener', async ({ page, nicoApi, hardwareApi }) => {
  void hardwareApi;
  await open(page, nicoApi);
  await clickAction(page, 'create');
  const saveButton = editor(page).getByRole('button', { name: 'Save', exact: true });
  const closeButton = editor(page).getByRole('button', { name: 'Close editor', exact: true });
  await saveButton.focus();
  await page.keyboard.press('Tab');
  await expect(closeButton).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(saveButton).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(editor(page)).toHaveCount(0);
  await expect(action(page, 'create')).toBeFocused();

  const opener = action(page, 'detail').first();
  await opener.click();
  await expect(page.getByRole('dialog', { name: 'Hardware detail', exact: true })).toContainText('Expected A12');
  await page.keyboard.press('Escape');
  await expect(page.locator('.hardware-detail')).toHaveCount(0);
  await expect(opener).toBeFocused();
});

test('keyboard tab navigation keeps focus after asynchronous inventory refresh', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi);
  hardwareApi.delay = 150;
  await page.getByRole('tab', { name: 'Expected racks', exact: true }).focus();
  await page.keyboard.press('ArrowRight');
  const next = page.getByRole('tab', { name: 'Expected machines', exact: true });
  await expect(next).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByRole('table', { name: 'Expected machines', exact: true })).toBeVisible();
  await expect(next).toBeFocused();
  await expect(page.getByRole('tabpanel')).toHaveAttribute('aria-labelledby', await next.getAttribute('id'));
  await page.keyboard.press('Home');
  await expect(page.getByRole('tab', { name: 'Expected racks', exact: true })).toBeFocused();
});

test('cancelled tasks update the operation receipt and unrelated tabs omit it', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Observed racks');
  await action(page, 'detail').first().click();
  await clickAction(page, 'power');
  await input(page, 'state').selectOption('on');
  await save(page, 'Start operation', true);
  await expect(page.getByLabel('Operation progress')).toContainText('Running');
  await clickAction(page, 'receipt-task');
  await expect(page.getByRole('dialog', { name: 'Hardware detail', exact: true })).toContainText('Running');
  await clickAction(page, 'task-cancel');
  await save(page, 'Cancel task', true);
  await expect(page.getByRole('dialog', { name: 'Hardware detail', exact: true })).toContainText('Terminated');
  await closeDetail(page);
  await expect(page.getByLabel('Operation progress')).toContainText('Terminated');
  await expect(page.getByLabel('Operation progress')).not.toContainText('Running');
  await expect(page.getByLabel('Operation progress')).toContainText('Last checked');
  expect(hardwareApi.state.task[0].status).toBe('Terminated');
  await chooseTab(page, 'Task rules');
  await expect(page.getByLabel('Operation progress')).toHaveCount(0);
  await chooseTab(page, 'Task runs');
  await expect(page.getByLabel('Operation progress')).toHaveCount(0);
});

test('bulk destruction stays in overflow and confirms the affected site and count in red', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi);
  await expect(action(page, 'delete-all')).not.toBeVisible();
  await expect(action(page, 'replace-all')).not.toBeVisible();
  await clickAction(page, 'delete-all');
  await expect(editor(page)).toContainText(`all ${hardwareApi.state['expected-rack'].length} expected rack records`);
  await expect(editor(page)).toContainText('E2E Site Alpha');
  const confirm = editor(page).getByRole('button', { name: 'Delete all', exact: true });
  await expect(confirm).toHaveClass(/button-danger/);
  const color = await confirm.evaluate((element) => getComputedStyle(element).backgroundColor);
  const [red, green, blue] = color.match(/[\d.]+/g).map(Number);
  expect(red).toBeGreaterThan(green);
  expect(red).toBeGreaterThan(blue);
  await editor(page).getByRole('button', { name: 'Cancel', exact: true }).click();
  expect(hardwareApi.last('DELETE', 'expected-rack/all')).toBeUndefined();
});


test('closing a loading detail prevents its late response from reopening the drawer', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi);
  hardwareApi.delay = 300;
  const response = page.waitForResponse((result) => new URL(result.url()).pathname.endsWith('/expected-rack/er-a'));
  await action(page, 'detail').first().click();
  await expect(page.getByRole('dialog', { name: 'Hardware detail', exact: true })).toContainText('Loading detail');
  await closeDetail(page);
  await (await response).finished();
  // Let the fetch continuation and rendering opportunity finish before asserting
  // that a late response has not restored the dismissed dialog.
  await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
  await expect(page.locator('.hardware-detail')).toHaveCount(0);
  await expect(action(page, 'detail').first()).toBeFocused();
});

test('site validation results never offer single-rack operations', async ({ page, nicoApi, hardwareApi }) => {
  await open(page, nicoApi, 'Observed racks');
  await clickAction(page, 'validation-all');
  const detail = page.getByRole('dialog', { name: 'Hardware detail', exact: true });
  await expect(detail.getByRole('table', { name: 'Inventory differences' })).toBeVisible();
  for (const name of ['power', 'firmware', 'bringup', 'tasks', 'expected-link']) await expect(detail.locator(`[data-hw-action="${name}"]`)).toHaveCount(0);
  expect(hardwareApi.last('GET', 'rack/validation')).toBeTruthy();
});

test('editing from a drawer restores focus to that drawer before returning to inventory', async ({ page, nicoApi, hardwareApi }) => {
  void hardwareApi;
  await open(page, nicoApi);
  await action(page, 'detail').first().click();
  const drawer = page.getByRole('dialog', { name: 'Hardware detail', exact: true });
  const edit = drawer.locator('[data-hw-action="edit"]');
  await edit.click();
  await fill(page, 'name', 'Unsaved draft');
  await page.keyboard.press('Escape');
  await expect(editor(page)).toHaveCount(0);
  await expect(edit).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(drawer).toHaveCount(0);
  await expect(action(page, 'detail').first()).toBeFocused();
});

test('a task that finishes before cancellation updates the open drawer', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state.task = [{ id: 'task-a', status: 'Running' }];
  await open(page, nicoApi, 'Tasks');
  await action(page, 'detail').click();
  await expect(action(page, 'task-cancel')).toBeVisible();
  hardwareApi.state.task[0].status = 'Succeeded';
  await clickAction(page, 'task-cancel');
  const drawer = page.getByRole('dialog', { name: 'Hardware detail', exact: true });
  await expect(drawer).toContainText('Succeeded');
  await expect(drawer).toContainText('Available actions have been refreshed');
  await expect(editor(page)).toHaveCount(0);
  await expect(action(page, 'task-cancel')).toHaveCount(0);
  expect(hardwareApi.last('POST', 'task/task-a/cancel')).toBeUndefined();
});

test('background updates preserve focus on expanded task response fields', async ({ page, nicoApi, hardwareApi }) => {
  hardwareApi.state.task = [{ id: 'task-a', status: 'Running' }];
  await open(page, nicoApi, 'Tasks');
  await page.clock.install();
  await action(page, 'detail').click();
  const summary = page.getByRole('dialog', { name: 'Hardware detail', exact: true }).locator('summary').filter({ hasText: 'Response fields' });
  await summary.click();
  await summary.focus();
  hardwareApi.state.task[0].status = 'Succeeded';
  await page.clock.fastForward(3100);
  await expect(page.getByRole('dialog', { name: 'Hardware detail', exact: true })).toContainText('Succeeded');
  await expect(summary).toBeFocused();
  await expect(summary.locator('..')).toHaveAttribute('open', '');
});

test('accepted operations without task IDs are explicitly unverified', async ({ page, nicoApi, hardwareApi }) => {
  void hardwareApi;
  await open(page, nicoApi, 'Observed racks');
  await page.route('**/nico/rack/**/power', (route) => route.fulfill({ json: {} }));
  await action(page, 'detail').click();
  await clickAction(page, 'power');
  await input(page, 'state').selectOption('on');
  await save(page, 'Start operation', true);
  await expect(page.getByLabel('Operation progress')).toContainText('Unverified');
  await expect(page.getByLabel('Operation progress')).not.toContainText('In progress');
  await expect(page.getByLabel('Operation progress').locator('.hardware-status')).toHaveClass(/hardware-status-warning/);
});
