// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const mountHardwareFixture=require('./mount-hardware-fixture.cjs');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{const browser=await chromium.launch({headless:true});try{
 const page=await browser.newPage({viewport:{width:1500,height:1100}}),errors=[];page.on('pageerror',e=>errors.push(e.message));
 await page.goto(base+'?theme=light#dpu?host=2&part=dpu-os');
 const image=page.locator('.lesson-visual-surface svg');await image.waitFor();
 assert.equal(await image.locator('[data-card-rendering="detailed"]').count(),1);
 assert.equal(await image.locator('a a').count(),0);
 for(const part of ['dpu','dpu-os','dpu-bmc','dpu-oob','p0','p1','pcie']){
  const target=image.locator(`[data-focus-part="${part}"]`);await target.click();
  assert.equal(await image.getAttribute('data-focused-part'),part);assert.ok(await target.locator('[data-component-number]').count());
  assert.ok(await page.locator('.lesson-selected-title .component-number').isVisible());
  assert.match(await page.locator('.lesson-visual-context').innerText(),/Host 2/);
  assert.match(await page.locator('#api-view .endpoint').innerText(),/\/machine\/[^/]+\/dpu/);
  await target.hover();assert.ok(await target.locator('.component-number-svg text').isVisible());
 }
 await image.locator('[data-focus-part="p0"]').focus();await page.keyboard.press('Enter');assert.equal(await image.getAttribute('data-focused-part'),'p0');
 await page.evaluate(()=>document.activeElement.blur());
 await image.locator('.bf-card').screenshot({path:'/private/tmp/dsx-bluefield-card-light.png'});
 await page.getByRole('button',{name:'Switch to dark background'}).click();
 await image.locator('.bf-card').screenshot({path:'/private/tmp/dsx-bluefield-card-dark.png'});
 for(const width of [1000,390,320]){
  await page.setViewportSize({width,height:1100});await page.goto(base+'#dpu?host=3&part=dpu-bmc');await image.waitFor();
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  const fit=await image.evaluate(svg=>{const bounds=svg.viewBox.baseVal;return [...svg.querySelectorAll('.bf-card text')].every(t=>{const b=t.getBBox();return b.x>=0&&b.x+b.width<=bounds.width;});});assert.ok(fit,'on-card labels fit '+width);
 }
 await page.setViewportSize({width:1500,height:1100});await page.goto(base+'#overview');await mountHardwareFixture(page);
 assert.equal(await page.locator('.hw-rack .bf-card').count(),0,'overview stays simple');
 await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();assert.equal(await page.locator('dialog .bf-card').count(),1);
 assert.ok(await page.locator('dialog').evaluate(el=>el.scrollWidth<=el.clientWidth));
 const broken=await page.locator('dialog svg').evaluateAll(svgs=>svgs.flatMap(svg=>[...svg.querySelectorAll('[fill]')].filter(el=>{const m=el.getAttribute('fill').match(/^url\(#(.+)\)$/);return m&&!svg.querySelector('[id="'+m[1]+'"]');})));assert.equal(broken.length,0);
 assert.deepEqual(errors,[]);console.log('PASS: realistic card, all seven numbered click targets, Host 2/3 and API bindings, hover numbers, keyboard selection, both themes, mobile label fit, simplified overview and enlarged dialog.');
}finally{await browser.close();}})().catch(e=>{console.error(e);process.exit(1)});
