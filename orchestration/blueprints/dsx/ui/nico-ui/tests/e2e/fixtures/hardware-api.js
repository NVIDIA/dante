// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Independent REST fixture: request contracts here are explicit rather than
// generated from the UI's field metadata or request builders.
const { test: base, expect } = require('./nico-api');
const paths = ['expected-rack', 'expected-machine', 'expected-switch', 'expected-power-shelf', 'rack', 'tray', 'task/rule', 'task/run', 'task'];
const clone = (v) => JSON.parse(JSON.stringify(v));
class HardwareAPI {
  constructor(page) {
    this.page = page;
    this.requests = [];
    this.failures = new Map();
    this.delay = 0;
    this.sequence = 0;
    this.state = Object.fromEntries(paths.map((p) => [p, []]));
    this.state['expected-rack'] = [{ id: 'er-a', siteId: 'site-a', rackId: 'A/12', rackProfileId: 'gb300', name: 'Expected A12', labels: { 'location.room': 'A' } }];
    this.state['rack'] = [{ id: 'A/12', siteId: 'site-a', name: 'Rack A12', manufacturer: 'NVIDIA', nvLinkDomainIds: ['domain-a'], components: [{ id: 'tray-a', type: 'NVSwitch', serialNumber: 'SW001', powerState: 'on', operationStatus: 'Ready' }] }];
    this.state['tray'] = [{ id: 'tray-a', siteId: 'site-a', rackId: 'A/12', type: 'NVSwitch', name: 'Switch A', serialNumber: 'SW001', position: { slotId: 1, trayIdx: 0 }, firmwareVersion: '1.0', powerState: 'on', operationStatus: 'Ready', nvLinkDomainId: 'domain-a' }];
  }
  last(method, path) { return this.requests.filter((r) => r.method === method && r.path === path).at(-1); }
  async install() {
    await this.page.route('**/proxy/nico-rest/v2/org/test-org/nico/**', async (route) => {
      const url = new URL(route.request().url());
      const path = decodeURIComponent(url.pathname.split('/nico/')[1] || '');
      const base = paths.find((p) => path === p || path.startsWith(`${p}/`));
      if (!base && !path.startsWith('domain/nvlink/')) return route.fallback();
      const method = route.request().method();
      const body = route.request().postDataJSON();
      const query = Object.fromEntries(url.searchParams);
      this.requests.push({ path, method, body, query });
      const failure = this.failures.get(`${method} ${path}`);
      if (failure) return route.fulfill({ status: failure.status || 500, json: failure.body || { message: 'Hardware API unavailable' } });
      if (method === 'GET' && this.delay) await new Promise((resolve) => setTimeout(resolve, this.delay));
      const send = (data, status = 200, headers = {}) => route.fulfill({ status, ...(status === 204 ? {} : { json: data }), headers });
      if (path.endsWith('/validation')) return send({ totalDiffs: 1, missingCount: 0, unexpectedCount: 0, mismatchCount: 1, matchCount: 0, diffs: [{ type: 'Mismatch', id: 'tray-a', fieldDiffs: [{ fieldName: 'serialNumber', expectedValue: 'SW002', actualValue: 'SW001' }] }] });
      if (path.endsWith('/task') && base !== 'task') return send(this.state.task);
      if (path.endsWith('/target')) return send([{ id: 'target-a', taskId: 'task-a', phaseIndex: 0, status: 'Succeeded' }]);
      if (method === 'PATCH' && /\/(power|firmware)$/.test(path) || method === 'POST' && path.endsWith('/bringup')) {
        if (!body.siteId) return send({ message: 'siteId is required' }, 400);
        this.state.task = [{ id: 'task-a', status: 'Running', message: 'Hardware operation in progress' }];
        return send({ taskIds: ['task-a'] });
      }
      if (method === 'POST' && /\/(pause|resume|advance|cancel)$/.test(path)) {
        if (!body.siteId) return send({ message: 'siteId is required in body' }, 400);
        const parts = path.split('/');
        const item = this.state[base].find((r) => r.id === parts.at(-2));
        if (!item) return send({ message: 'Not found' }, 404);
        item.status = parts.at(-1) === 'cancel' ? (base === 'task' ? 'Terminated' : 'Cancelled') : parts.at(-1) === 'pause' ? 'Paused' : 'Running';
        item.statusReason = parts.at(-1) === 'pause' ? 'OperatorPaused' : 'None';
        return send(item);
      }
      if (path === 'expected-machine/batch') {
        if (!Array.isArray(body) || !body.length || body.length > 100) return send({ message: 'Batch requires array' }, 400);
        if (method === 'POST') {
          const items = body.map((v) => ({ ...v, id: `em-${++this.sequence}` }));
          this.state[base].push(...items);
          return send(items, 201);
        }
        if (method === 'PATCH') {
          const items = body.map((v) => Object.assign(this.state[base].find((r) => r.id === v.id), v));
          return send(items);
        }
      }
      if (path === 'expected-rack/all' && method === 'DELETE') {
        if (!query.siteId || body) return send({ message: 'siteId query required' }, 400);
        this.state[base] = this.state[base].filter((r) => r.siteId !== query.siteId);
        return send(null, 204);
      }
      if (path === 'expected-rack' && method === 'PUT') {
        if (!body.siteId || !Array.isArray(body.expectedRacks)) return send({ message: 'Invalid replacement body' }, 400);
        const items = body.expectedRacks.map((v) => ({ ...v, id: `er-${++this.sequence}` }));
        this.state[base] = [...this.state[base].filter((r) => r.siteId !== body.siteId), ...items];
        return send(items);
      }
      if (!base) return send({ message: 'Unknown endpoint' }, 404);
      if (path === base) {
        if (method === 'GET') {
          const items = this.state[base].filter((r) => !r.siteId || !query.siteId || r.siteId === query.siteId);
          const n = Number(query.pageNumber || 1), size = Number(query.pageSize || 100);
          return send(items.slice((n - 1) * size, n * size), 200, { 'X-Pagination': JSON.stringify({ pageNumber: n, pageSize: size, total: items.length }) });
        }
        if (method === 'POST') {
          if (base.startsWith('expected-') && !body.siteId) return send({ message: 'siteId required' }, 400);
          const item = { ...body, id: `created-${++this.sequence}` };
          if (base === 'task/run') {
            if (!body.operation?.firmware || body.operationType) return send({ message: 'Firmware run contract required' }, 400);
            Object.assign(item, { name: body.name, operationType: 'FirmwareControl', status: 'Paused', statusReason: 'PhaseGate', totalPhases: 2, created: '2026-09-15T00:00:00Z', updated: '2026-09-15T00:00:00Z' });
          }
          this.state[base].push(item);
          if (base === 'task/rule') delete item.siteId;
          return send(item, 201);
        }
      }
      const id = path.slice(base.length + 1);
      const item = this.state[base].find((r) => r.id === id);
      if (!item) return send({ message: 'Not found' }, 404);
      if (method === 'GET') return send(clone(item));
      if (method === 'PATCH') {
        if (base.startsWith('expected-') && Object.hasOwn(body, 'siteId')) return send({ message: 'Update must omit siteId' }, 400);
        if (base === 'expected-rack' && body.rackId && body.rackId !== item.rackId) return send({ message: 'rackId immutable' }, 400);
        Object.assign(item, body);
        return send(item);
      }
      if (method === 'DELETE') {
        if (base === 'task/rule' && !query.siteId) return send({ message: 'siteId query required' }, 400);
        this.state[base] = this.state[base].filter((r) => r.id !== id);
        return send(null, 204);
      }
      return send({ message: 'Method not supported' }, 405);
    });
  }
}
const test = base.extend({ hardwareApi: async ({ page, nicoApi }, use) => { nicoApi.state.sites.forEach((site) => { site.infrastructureProviderId = "provider-a"; }); const api = new HardwareAPI(page); await api.install(); await use(api); } });
module.exports = { test, expect };
