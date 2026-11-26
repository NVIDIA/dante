// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const M = require('../adapters/hardware-models');
const V = require('../hardware-view');

function setup(client, onRouteChange = () => {}) {
  const sandbox = {
    NICO_HARDWARE_MODELS: M,
    NICO_HARDWARE_VIEW: V,
    document: { activeElement: null, body: {} },
    CSS: { escape: (value) => value },
    setTimeout,
    clearTimeout
  };
  vm.runInNewContext(fs.readFileSync(require.resolve('../hardware.js'), 'utf8'), sandbox);
  const host = { isConnected: true, innerHTML: '', querySelector: () => null, querySelectorAll: () => [], contains: () => false };
  const context = {
    operator: { activePerspective: 'provider', providerAdmin: true, currentProviderId: 'provider-a' },
    site: { id: 'site-a', name: 'Site A', status: 'Registered', infrastructureProviderId: 'provider-a', capabilities: { flow: true } }
  };
  const controller = sandbox.NICO_HARDWARE.createController({ client, getContext: () => context, onRouteChange });
  return { controller, host, context };
}

const rack = (name, siteId = 'site-a') => ({ id: `rack-${name}`, siteId, rackId: name, name });

test('hardware background refreshes do not overlap or reset the mounted inventory', async () => {
  let calls = 0;
  let finish;
  const { controller, host } = setup({ listAll: () => ++calls === 1 ? Promise.resolve([rack('original')]) : new Promise((resolve) => { finish = resolve; }) });
  await controller.mount(host);
  const first = controller.refresh({ background: true });
  const second = controller.refresh({ background: true });
  await controller.mount(host);
  assert.equal(calls, 2);
  assert.match(host.innerHTML, /rack-original/);
  finish([rack('replacement')]);
  await Promise.all([first, second]);
  assert.match(host.innerHTML, /rack-replacement/);
  assert.doesNotMatch(host.innerHTML, /rack-original/);
  controller.unmount();
});

test('a hardware response from a previous site cannot replace the new site inventory', async () => {
  let finish;
  let calls = 0;
  const { controller, host, context } = setup({ listAll: async (resource, query) => {
    calls += 1;
    if (calls === 2) return new Promise((resolve) => { finish = resolve; });
    return [rack(query.siteId === 'site-a' ? 'first-site' : 'second-site', query.siteId)];
  } });
  await controller.mount(host);
  const stale = controller.refresh({ background: true });
  context.site = { ...context.site, id: 'site-b', name: 'Site B' };
  await controller.mount(host);
  finish([rack('stale-first-site')]);
  await stale;
  assert.match(host.innerHTML, /rack-second-site/);
  assert.doesNotMatch(host.innerHTML, /stale-first-site|rack-first-site/);
  controller.unmount();
});

test('hardware rejects inventory outside the requested site and retains the last safe rows', async () => {
  let rows = [rack('safe')];
  const { controller, host } = setup({ listAll: async () => rows });
  await controller.mount(host);
  rows = [rack('outside-scope', 'site-b')];
  await controller.refresh({ background: true });
  assert.match(host.innerHTML, /rack-safe/);
  assert.match(host.innerHTML, /outside the requested site/);
  assert.doesNotMatch(host.innerHTML, /rack-outside-scope/);
  rows = [rack('recovered')];
  await controller.refresh({ background: true });
  assert.match(host.innerHTML, /rack-recovered/);
  assert.doesNotMatch(host.innerHTML, /Background refresh failed/);
  controller.unmount();
});

test('hardware routes await initial inventory and fetch an encoded identity without emitting navigation', async () => {
  const events = [];
  let finish;
  const calls = [];
  const { controller, host } = setup({
    listAll: () => new Promise((resolve) => { finish = resolve; }),
    get: async (resource, id, query) => { calls.push({ resource, id, query }); return { id, siteId: 'site-a', name: 'Linked rack' }; }
  }, (route) => events.push(route));
  const mounted = controller.mount(host);
  const routed = controller.navigateRoute({ resource: 'expectedRacks', id: 'A/12 #special' });
  assert.equal(calls.length, 0);
  finish([]);
  await mounted;
  assert.equal(await routed, true);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].id, 'A/12 #special');
  assert.equal(controller.getRoute().id, 'A/12 #special');
  assert.match(host.innerHTML, /Linked rack/);
  assert.equal(events.length, 0);
  await controller.navigateRoute({ resource: 'expectedRacks' });
  assert.equal(controller.getRoute().id, '');
  assert.equal(events.length, 0);
  controller.unmount();
});

test('hardware routes reject unknown kinds and unavailable tenant Flow access without requests', async () => {
  const calls = [];
  const { controller, host, context } = setup({ listAll: async (resource) => { calls.push(resource); return []; }, get: async () => { throw new Error('Unexpected detail fetch'); } });
  await controller.mount(host);
  assert.equal(await controller.navigateRoute({ resource: '__proto__', id: 'x' }), false);
  assert.equal(await controller.navigateRoute({ resource: 'domains', id: 'x' }), false);
  context.operator = { activePerspective: 'tenant', tenantAdmin: true };
  context.targeted = true;
  await controller.mount(host);
  const count = calls.length;
  assert.equal(await controller.navigateRoute({ resource: 'racks', id: 'A/12' }), false);
  assert.equal(calls.length, count);
  assert.match(host.innerHTML, /Provider Admin/);
  controller.unmount();
});

test('superseded hardware deep-link responses never replace the most recent detail', async () => {
  let finish;
  const { controller, host } = setup({
    listAll: async () => [],
    get: async (resource, id) => id === 'old' ? new Promise((resolve) => { finish = resolve; }) : { id, siteId: 'site-a', name: 'Newest detail' }
  });
  await controller.mount(host);
  const first = controller.navigateRoute({ resource: 'expectedRacks', id: 'old' });
  assert.equal(await controller.navigateRoute({ resource: 'expectedRacks', id: 'new' }), true);
  finish({ id: 'old', siteId: 'site-a', name: 'Obsolete detail' });
  assert.equal(await first, false);
  assert.equal(controller.getRoute().id, 'new');
  assert.match(host.innerHTML, /Newest detail/);
  assert.doesNotMatch(host.innerHTML, /Obsolete detail/);
  controller.unmount();
});

test('a missing hardware deep link retains its requested identity for recovery', async () => {
  const { controller, host } = setup({ listAll: async () => [], get: async () => { const error = new Error('Not found'); error.status = 404; throw error; } });
  await controller.mount(host);
  assert.equal(await controller.navigateRoute({ resource: 'expectedMachines', id: 'deleted-machine' }), true);
  assert.equal(controller.getRoute().id, 'deleted-machine');
  assert.match(host.innerHTML, /HTTP 404/);
  controller.unmount();
});
