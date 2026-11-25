// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { test } = require('node:test');
const assert = require('node:assert/strict');
const M = require('../adapters/hardware-models');
const { NicoApiClient } = require('../api/nico-client');

const provider = { activePerspective: 'provider', providerAdmin: true, currentProviderId: 'p1' };
const site = { id: 's1', infrastructureProviderId: 'p1', status: 'Registered', capabilities: { flow: true } };
test('hardware authorization uses exact site ownership, role, and capability', () => {
  assert.deepEqual(M.permissions(provider, site), { readExpected: true, writeExpected: true, createExpected: true, flow: true });
  assert.equal(M.permissions(provider, { ...site, infrastructureProviderId: 'p2' }).readExpected, false);
  assert.equal(M.permissions(provider, { ...site, capabilities: {} }).flow, false);
  assert.equal(M.permissions({ ...provider, providerAdmin: false, providerViewer: true }, site).writeExpected, false);
  assert.equal(M.permissions(provider, { ...site, status: 'Pending' }).createExpected, false);
  const tenant = { activePerspective: 'tenant', tenantAdmin: true };
  assert.equal(M.permissions(tenant, site, true).writeExpected, true);
  assert.equal(M.permissions(tenant, site, false).readExpected, false);
  assert.equal(M.permissions(tenant, site, true).flow, false);
});

test('expected rack identity remains distinct from record ID and is immutable', () => {
  assert.deepEqual(M.requestBody('expectedRacks', { rackId: 'A12', rackProfileId: 'gb300', name: 'Rack A' }, { siteId: 's1' }), { rackId: 'A12', rackProfileId: 'gb300', name: 'Rack A', siteId: 's1' });
  assert.throws(() => M.requestBody('expectedRacks', { rackId: 'B12' }, { update: true, original: { rackId: 'A12' } }), /cannot be changed/);
  assert.deepEqual(M.requestBody('expectedRacks', { labels: {} }, { update: true }), { labels: {} });
  assert.throws(() => M.requestBody('expectedRacks', { labels: null }, { update: true }), /null/);
  assert.throws(() => M.requestBody('expectedRacks', { status: 'Ready' }, { update: true }), /Unsupported fields/);
});

test('machine projection preserves explicit false, zero, empty arrays and unchanged-field omission', () => {
  const body = { slotId: 0, hostId: 0, isDpfEnabled: false, fallbackDPUSerialNumbers: [], hostLifecycleProfile: { disableLockdown: false } };
  assert.deepEqual(M.requestBody('expectedMachines', body, { update: true }), body);
  assert.throws(() => M.requestBody('expectedMachines', { siteId: 'other', name: 'n' }, { siteId: 's1', update: true }), /active site/);
  assert.throws(() => M.requestBody('expectedMachines', { slotId: 1.2 }, { update: true }), /integer/);
  assert.throws(() => M.requestBody('expectedMachines', { hostLifecycleProfile: {} }, { update: true }), /disableLockdown/);
});

test('switch and shelf request validation catches address and JSON shape failures', () => {
  assert.throws(() => M.requestBody('expectedSwitches', { nvosMacAddresses: ['02:00:00:00:00:AB', '02-00-00-00-00-ab'] }, { update: true }), /unique/);
  assert.throws(() => M.requestBody('expectedPowerShelves', { bmcIpAddress: '999.1.2.3' }, { update: true }), /IP/);
  assert.deepEqual(M.requestBody('expectedPowerShelves', { bmcIpAddress: '2001:db8::1' }, { update: true }), { bmcIpAddress: '2001:db8::1' });
  assert.throws(() => M.requestBody('expectedPowerShelves', { labels: { slot: 2 } }, { update: true }), /string values/);
});

test('batch updates reject cross-site, duplicate, and inconsistent field sets', () => {
  const options = { siteId: 's1', update: true, records: [{ id: 'a' }, { id: 'b' }] };
  assert.deepEqual(M.bulkBody('expectedMachines', [{ id: 'a', name: 'A' }, { id: 'b', name: 'B', bmcIpAddress: '1.2.3.4' }], options), [{ name: 'A', id: 'a' }, { name: 'B', bmcIpAddress: '1.2.3.4', id: 'b' }]);
  assert.throws(() => M.bulkBody('expectedMachines', [{ id: 'z', name: 'A' }], options), /active site/);
  assert.throws(() => M.bulkBody('expectedMachines', [{ id: 'a', name: 'A' }, { id: 'a', name: 'B' }], options), /unique/);
  assert.throws(() => M.bulkBody('expectedMachines', [{ id: 'a', name: 'A' }, { id: 'b', labels: {} }], options), /same fields/);
});

test('secrets are redacted recursively without mutating API responses', () => {
  const data = { id: 'a', defaultBmcPassword: 'secret', children: [{ nvOsPassword: 'other' }], authenticationData: { shared: 'token' } };
  assert.equal(JSON.stringify(M.scrub(data)).includes('secret'), false);
  assert.equal(JSON.stringify(M.scrub(data)).includes('token'), false);
  assert.equal(data.defaultBmcPassword, 'secret');
});

test('task controls preserve the API distinction between a phase gate and a safety pause', () => {
  assert.deepEqual(M.taskActions('taskRuns', { status: 'Paused', statusReason: 'PhaseGate' }), ['advance', 'cancel']);
  assert.deepEqual(M.taskActions('taskRuns', { status: 'Paused', statusReason: 'SafetyGate' }), ['resume', 'cancel']);
  assert.deepEqual(M.taskActions('tasks', { status: 'Succeeded' }), []);
  assert.equal(M.terminal('taskRuns', 'CompletedWithFailures'), true);
  assert.equal(M.terminal('tasks', 'Unknown'), false);
});

test('hardware clients use canonical methods, scoped query/body fields, and encoded IDs', async () => {
  const requests = [];
  const client = new NicoApiClient({ organization: 'test', fetch: async (url, init) => {
    requests.push({ url, method: init.method, body: init.body && JSON.parse(init.body) });
    return new Response('[]', { status: 200 });
  } });
  await client.batchExpectedMachines([{ siteId: 's1' }]);
  await client.batchExpectedMachines([{ id: 'a', name: 'A' }], true);
  await client.replaceExpectedRacks('s1', []);
  await client.deleteAllExpectedRacks('s1');
  await client.hardwareOperation('racks', 'A/12', 'power', { siteId: 's1', state: 'on' });
  await client.hardwareOperation('trays', '', 'firmware', { siteId: 's1', filter: { ids: ['tray-a'] } });
  await client.hardwareOperation('domains', 'd1', 'firmware', { siteId: 's1' });
  await client.validateHardware('racks', '', { siteId: 's1' });
  await client.deleteTaskRule('rule1', 's1');
  await client.taskAction('taskRuns', 'run1', 'advance', { siteId: 's1', expectedPhaseIndex: 2 });
  await client.listTaskRunTargets('run1', 's1');
  assert.deepEqual(requests.map((r) => [r.method, r.url.split('/nico/')[1]]), [
    ['POST', 'expected-machine/batch'], ['PATCH', 'expected-machine/batch'], ['PUT', 'expected-rack'], ['DELETE', 'expected-rack/all?siteId=s1'],
    ['PATCH', 'rack/A%2F12/power'], ['PATCH', 'tray/firmware'], ['PATCH', 'domain/nvlink/d1/firmware'], ['GET', 'rack/validation?siteId=s1'], ['DELETE', 'task/rule/rule1?siteId=s1'], ['POST', 'task/run/run1/advance'], ['GET', 'task/run/run1/target?siteId=s1&phaseScope=currentAndCompletedPhases&pageSize=100&pageNumber=1']
  ]);
  assert.deepEqual(requests[2].body, { siteId: 's1', expectedRacks: [] });
  assert.throws(() => client.hardwareOperation('trays', 't', 'bringup', {}), /Unsupported/);
  assert.throws(() => client.taskAction('tasks', 't', 'resume', {}), /Unsupported/);
});

test('read-back checks submitted fields and ignores write-only credentials', () => {
  M.verifyFields({ name: 'Rack', labels: { b: '2', a: '1' } }, { name: 'Rack', labels: { a: '1', b: '2' }, defaultBmcPassword: '[redacted]' });
  assert.throws(() => M.verifyFields({ name: 'Old' }, { name: 'New' }), /Read-back differs/);
  assert.throws(() => M.verifyFields({ isDpfEnabled: true }, { isDpfEnabled: false }), /isDpfEnabled/);
});
