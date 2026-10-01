// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Real browser interactions with a stub host; never submits a real conversation.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { execFileSync } = require('node:child_process');
const { chromium } = require('playwright');

(async () => {
  const output = path.resolve(process.argv[2]);
  fs.mkdirSync(output, { recursive: true });
  const plugin = path.resolve(__dirname, '..');
  const fragmentPath = path.join(output, 'picker.html');
  const registryPath = path.join(output, 'connections.json');
  fs.writeFileSync(registryPath, JSON.stringify({ version: 1, default: 'other-lab',
    connections: { 'fixture-lab': {}, 'other-lab': {} } }));
  execFileSync('python3', [path.join(plugin, 'scripts/dsx_demo.py'), '--output', fragmentPath,
    '--connection', 'fixture-lab', '--site', 'fixture-site'],
    { env: { ...process.env, NICO_CONNECTIONS_FILE: registryPath } });
  const fragment = fs.readFileSync(fragmentPath, 'utf8');
  const catalog = JSON.parse(fragment.match(/data-catalog>(.*?)<\/script>/s)[1]);
  const browser = await chromium.launch({ executablePath: process.argv[3], headless: true, args: ['--no-sandbox'] });
  try {
    const page = await browser.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    async function mount(bridge = true, html = fragment) {
      await page.goto('about:blank');
      if (bridge) await page.evaluate(() => {
        window.calls = [];
        window.openai = { sendFollowUpMessage: async request => { window.calls.push(request); } };
      });
      await page.setContent('<style>body{font:16px system-ui;margin:16px}.viz-row{display:flex;flex-wrap:wrap;gap:8px}.btn{font:inherit;padding:8px 12px;white-space:normal}h3{font-size:16px}button[aria-pressed=true]{outline:2px solid currentColor}</style>' + html);
    }
    await mount();
    assert.equal(await page.evaluate(() => window.calls.length), 0);
    assert.equal(await page.locator('[data-connection]').inputValue(), 'fixture-lab');
    assert.equal(await page.locator('[data-connection] option').count(), 2);
    for (const q of catalog.questions) {
      await page.locator(`[data-choice="${q.id}"]`).click();
      assert.equal(await page.locator('[data-preview]').innerText(), q.question);
      // The REST button must work before the question has been submitted.
      assert.equal(await page.locator('[data-followup]:visible').count(), 1);
      assert.equal(await page.locator('[data-followup]').innerText(), 'Show me the REST API calls');
      const before = await page.evaluate(() => window.calls.length);
      await page.locator('[data-followup]').click();
      await page.waitForFunction(n => window.calls.length === n + 1, before);
      let sent = await page.evaluate(() => window.calls.at(-1));
      assert.equal(sent.prompt, q.followups[0].prompt);
      assert.ok(sent.prompt.startsWith(q.prompt + '\n\n'));
      assert.ok(sent.prompt.slice(q.prompt.length).includes('curl'));
      await page.locator('[data-send]').click();
      await page.waitForFunction(n => window.calls.length === n + 2, before);
      sent = await page.evaluate(() => window.calls.at(-1));
      assert.ok(sent.prompt.endsWith('\n\n' + q.question));
      assert.ok(sent.prompt.includes('Use saved connection fixture-lab.'));
      assert.ok(sent.prompt.includes('NICo site scope: fixture-site.'));
    }
    assert.equal(await page.evaluate(() => window.calls.length), 20);
    await page.locator('[data-connection]').selectOption('other-lab');
    assert.equal(await page.evaluate(() => window.calls.length), 20);
    assert.equal(await page.locator('[data-preview]').innerText(), catalog.questions.at(-1).question);
    await page.locator('[data-followup]').click();
    let sent = await page.evaluate(() => window.calls.at(-1));
    assert.ok(sent.prompt.includes('Use saved connection other-lab.'));
    assert.ok(!sent.prompt.includes('fixture-site'));
    await page.locator(`[data-choice="${catalog.questions[0].id}"]`).click();
    await page.locator('[data-send]').click();
    sent = await page.evaluate(() => window.calls.at(-1));
    assert.ok(sent.prompt.includes('Use saved connection other-lab.'));
    await page.locator('[data-view="onboarding"]').click();
    assert.ok(await page.locator('[data-connection]').isVisible());
    assert.ok(await page.locator('[data-followup]').isHidden());
    for (const id of ['start', 'resume', 'undo']) {
      await page.locator(`[data-choice="${id}"]`).click();
      await page.locator('[data-send]').click();
      const sent = await page.evaluate(() => window.calls.at(-1));
      assert.ok(sent.prompt.includes('$nico-onboarding'));
      assert.ok(sent.prompt.includes('Use saved connection other-lab.'));
      assert.ok(!sent.prompt.includes('fixture-site'));
      assert.ok(sent.prompt.includes('does not authorize new infrastructure changes'));
    }
    await page.locator('[data-connection]').selectOption('fixture-lab');
    assert.ok((await page.locator('[data-request]').textContent()).includes('fixture-site'));
    await page.locator('[data-view="questions"]').click();
    await page.evaluate(() => {
      window.openai.sendFollowUpMessage = request => {
        window.calls.push(request);
        return new Promise(resolve => { window.finishSend = resolve; });
      };
    });
    const before = await page.evaluate(() => window.calls.length);
    await page.locator('[data-send]').evaluate(button => { button.click(); button.click(); });
    assert.equal(await page.evaluate(() => window.calls.length), before + 1);
    assert.ok(await page.locator('[data-send]').isDisabled());
    assert.ok(await page.locator('[data-followup]').isDisabled());
    assert.ok(await page.locator('[data-connection]').isDisabled());
    await page.evaluate(() => window.finishSend());
    await page.evaluate(() => { window.openai.sendFollowUpMessage = async () => { throw new Error('Cancelled'); }; });
    await page.locator('[data-send]').click();
    assert.ok((await page.locator('[data-status]').innerText()).includes('not completed'));
    assert.ok(await page.locator('[data-send]').isEnabled());
    await mount(false);
    assert.ok(await page.locator('[data-send]').isDisabled());
    assert.ok(await page.locator('[data-followup]').isDisabled());
    assert.ok((await page.locator('[data-status]').innerText()).includes('Copy the full request'));
    await mount();
    for (const width of [320, 360, 736]) {
      await page.setViewportSize({ width, height: 900 });
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      await page.screenshot({ path: path.join(output, `picker-${width}.png`), fullPage: true });
    }
    // No default requires a local choice; an empty registry never fabricates one.
    for (const names of [['fixture-lab', 'other-lab'], []]) {
      fs.writeFileSync(registryPath, JSON.stringify({ version: 1, default: null,
        connections: Object.fromEntries(names.map(name => [name, {}])) }));
      execFileSync('python3', [path.join(plugin, 'scripts/dsx_demo.py'), '--output', fragmentPath],
        { env: { ...process.env, NICO_CONNECTIONS_FILE: registryPath } });
      await mount(true, fs.readFileSync(fragmentPath, 'utf8'));
      assert.equal(await page.locator('[data-connection]').inputValue(), '');
      assert.ok(await page.locator('[data-send]').isDisabled());
      assert.ok(await page.locator('[data-followup]').isDisabled());
      if (names.length) {
        await page.locator('[data-connection]').selectOption('other-lab');
        assert.ok(await page.locator('[data-send]').isEnabled());
        assert.equal(await page.evaluate(() => window.calls.length), 0);
        await page.locator('[data-send]').click();
        assert.ok((await page.evaluate(() => window.calls.at(-1))).prompt.includes('Use saved connection other-lab.'));
      } else {
        assert.ok(await page.locator('[data-connection]').isDisabled());
        assert.ok((await page.locator('[data-status]').innerText()).includes('No saved connections'));
      }
    }
    assert.deepEqual(errors, []);
    console.log('PASS: connection selection/switching, 10 questions and REST follow-ups, onboarding, duplicate click, cancellation, missing bridge, empty/ambiguous registry, responsive layout.');
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
