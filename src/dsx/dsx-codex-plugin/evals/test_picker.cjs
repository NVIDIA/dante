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
  execFileSync('python3', [path.join(plugin, 'scripts/dsx_demo.py'), '--output', fragmentPath,
    '--connection', 'fixture-lab', '--site', 'fixture-site']);
  const fragment = fs.readFileSync(fragmentPath, 'utf8');
  const catalog = JSON.parse(fs.readFileSync(path.join(plugin, 'skills/dsx-demo/assets/questions.json'), 'utf8'));
  const browser = await chromium.launch({ executablePath: process.argv[3], headless: true, args: ['--no-sandbox'] });
  try {
    const page = await browser.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    async function mount(bridge = true) {
      await page.goto('about:blank');
      if (bridge) await page.evaluate(() => {
        window.calls = [];
        window.openai = { sendFollowUpMessage: async request => { window.calls.push(request); } };
      });
      await page.setContent('<style>body{font:16px system-ui;margin:16px}.viz-row{display:flex;flex-wrap:wrap;gap:8px}.btn{font:inherit;padding:8px 12px;white-space:normal}h3{font-size:16px}button[aria-pressed=true]{outline:2px solid currentColor}</style>' + fragment);
    }
    await mount();
    assert.equal(await page.evaluate(() => window.calls.length), 0);
    for (const q of catalog.questions) {
      await page.locator(`[data-choice="${q.id}"]`).click();
      assert.equal(await page.locator('[data-preview]').innerText(), q.question);
      const before = await page.evaluate(() => window.calls.length);
      await page.locator('[data-send]').click();
      await page.waitForFunction(n => window.calls.length === n + 1, before);
      let sent = await page.evaluate(() => window.calls.at(-1));
      assert.ok(sent.prompt.endsWith('\n\n' + q.question));
      assert.ok(sent.prompt.includes('Use saved connection fixture-lab.'));
      assert.ok(sent.prompt.includes('NICo site scope: fixture-site.'));
      for (let i = 0; i < (q.followups || []).length; i++) {
        await page.locator(`[data-choice="${q.id}-followup-${i + 1}"]`).click();
        await page.locator('[data-send]').click();
        sent = await page.evaluate(() => window.calls.at(-1));
        assert.ok(sent.prompt.endsWith('\n\n' + q.followups[i]));
      }
    }
    assert.equal(await page.evaluate(() => window.calls.length), 13);
    await page.locator('[data-view="onboarding"]').click();
    for (const id of ['start', 'resume']) {
      await page.locator(`[data-choice="${id}"]`).click();
      await page.locator('[data-send]').click();
      const sent = await page.evaluate(() => window.calls.at(-1));
      assert.ok(sent.prompt.includes('$nico-onboarding'));
      assert.ok(sent.prompt.includes('fixture-site'));
      assert.ok(sent.prompt.includes('does not authorize new infrastructure changes'));
    }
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
    await page.evaluate(() => window.finishSend());
    await page.evaluate(() => { window.openai.sendFollowUpMessage = async () => { throw new Error('Cancelled'); }; });
    await page.locator('[data-send]').click();
    assert.ok((await page.locator('[data-status]').innerText()).includes('not completed'));
    assert.ok(await page.locator('[data-send]').isEnabled());
    await mount(false);
    assert.ok(await page.locator('[data-send]').isDisabled());
    assert.ok((await page.locator('[data-status]').innerText()).includes('Copy the full request'));
    await mount();
    for (const width of [360, 736]) {
      await page.setViewportSize({ width, height: 900 });
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      await page.screenshot({ path: path.join(output, `picker-${width}.png`), fullPage: true });
    }
    assert.deepEqual(errors, []);
    console.log('PASS: 10 questions, 3 follow-ups, onboarding start/resume, duplicate click, cancellation, missing bridge, responsive layout.');
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
