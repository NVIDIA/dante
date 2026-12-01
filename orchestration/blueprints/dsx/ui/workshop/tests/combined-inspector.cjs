// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert = require('node:assert/strict');
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const base = process.env.CURRICULUM_URL || 'http://127.0.0.1:8765/dsx-workshop/';

(async () => {
  const browser = await chromium.launch({headless:true});
  try {
    const page = await browser.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.goto(base);
    const lessons = await page.evaluate(() => LESSONS.map(l => ({
      id:l.id, activities:l.activities?.length,
      requests:l.ops.map(op => ({id:op.id, method:NICO_CONTRACT.operations[op.id].method, body:Boolean(op.body)}))
    })));
    for (const lesson of lessons) {
      await page.goto(base + '#' + lesson.id);
      if (lesson.id === 'access-instances') { await page.locator('#live-rack').waitFor(); continue; }
      const panel = page.locator('#panel');
      await panel.waitFor();
      assert.ok(await page.locator('.lesson-selected-description').isVisible(), lesson.id);
      assert.ok(await page.getByRole('link', {name:/Explore OpenAPI/}).isVisible());
      assert.equal(await page.locator('[data-api-mode],.inspector-more,#crud-operation,.crud-status,.simulation-heading').count(), 0);
      assert.doesNotMatch(await panel.innerText(), /Component details & references|Lab connection details|Requests use the deployed lab/);
      if (lesson.id === 'switch') {
        const diagram = await page.locator('#lesson-component-diagram').textContent();
        const routerId = await page.evaluate(() => window.DSX_WORKSHOP_CONFIG.mirageRouterId);
        assert.ok(!diagram.includes('cp-uplink'));
        if (routerId) assert.ok(diagram.includes('Configured loopback '+routerId+'/32'));
        else assert.ok(!diagram.includes('Configured loopback'));
      }
      if (lesson.activities) {
        const stage = '[data-day2-stage]';
        await page.locator(stage).last().click();
        assert.ok(await panel.locator('.day2-config').isVisible());
        continue;
      }
      const timeline=page.locator('.host-onboarding-stage,.component-workflow-stage');
      const count=await timeline.count()||lesson.requests.length;
      assert.equal(await panel.locator('[data-step]').count(),count);
      for(let i=0;i<count;i++){
        await panel.locator('[data-step="'+i+'"]').click();
        assert.equal(await panel.locator('[data-step].active').getAttribute('data-step'),String(i));
        if(await timeline.count())assert.equal(await timeline.nth(i).getAttribute('aria-pressed'),'true',lesson.id+' stage '+i);
        assert.match(await panel.locator('.endpoint').innerText(),/\/v2\/org\//);
      }
    }
    await page.goto(base+'#host');
    const component = page.locator('svg [data-focus-part="host-bmc"]').first();
    await component.click();
    assert.match(await page.locator('.lesson-selected-title').innerText(), /BMC/i);
    await page.goto(base+'#boot');
    await page.locator('[data-step="1"]').click();
    const editor = page.locator('#body');
    await editor.fill('{"draft":true}');
    await page.locator('[data-step="0"]').click();
    await page.locator('[data-step="1"]').click();
    await page.locator('#workbench-expand').click();
    assert.equal(await editor.inputValue(), '{"draft":true}');
    await page.keyboard.press('Escape');
    assert.equal(await editor.inputValue(), '{"draft":true}');
    await page.goto(base+'#capstone');
    await page.locator('#build-plan').click();
    assert.equal(JSON.parse(await page.locator('#plan-output').innerText()).kind,'design-scaffold');
    await page.setViewportSize({width:390,height:844});
    await page.goto(base+'#host');
    assert.ok(await page.locator('#run').isVisible());
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    assert.deepEqual(errors, []);
    console.log('PASS: focused sequences across '+lessons.length+' lessons, component selection, drafts, fullscreen, capstone and mobile.');
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode=1; });
