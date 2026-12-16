// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const mountHardwareFixture=require('./mount-hardware-fixture.cjs');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{const browser=await chromium.launch({headless:true});try{
const page=await browser.newPage({viewport:{width:1440,height:1100}}),errors=[];page.on('pageerror',e=>errors.push(e.message));
await page.goto(base+'?theme=light&v=hardware3');await mountHardwareFixture(page);await page.locator('.hw-rack svg').waitFor();
assert.equal(await page.locator('.hw-rack [data-host-chassis]').count(),18);
assert.equal(await page.locator('.hw-rack [data-hw-part="dpu"]').count(),18);
assert.equal(await page.locator('.hw-rack a a').count(),0,'no nested links');
for(const [label,lesson]of [['Explore rack topology','rack'],['Explore ToR Ethernet networking','network'],['Explore Host 1','host'],['Explore Host 18 OS','host'],['Explore Host 18 BlueField DPUs','dpu']]){
 await page.getByRole('link',{name:label,exact:true}).click();assert.equal(new URL(page.url()).hash.split('?')[0],'#'+lesson);await page.locator('#content h1').waitFor();await page.goto(base+'#overview');await mountHardwareFixture(page);await page.locator('.hw-rack svg').waitFor();
}

await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();assert.ok(await page.locator('dialog').evaluate(el=>el.open));assert.equal(await page.locator('dialog svg').count(),2);assert.match(await page.locator('dialog').innerText(),/B3220/);await page.locator('[data-detail-tray]').selectOption('18');assert.equal(await page.getByRole('link',{name:'Explore Host 18 BMC',exact:true}).count(),1);
await page.keyboard.press('Escape');assert.ok(!(await page.locator('dialog').evaluate(el=>el.open)));
await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();await page.getByRole('link',{name:'Explore BlueField 1GbE Out Of Band (OOB) management',exact:true}).click();assert.equal(new URL(page.url()).hash.split('?')[0],'#dpu');assert.equal(await page.locator('dialog[open]').count(),0);
await page.goto(base+'#overview');await mountHardwareFixture(page);await page.getByRole('link',{name:'Explore Host 18 OS',exact:true}).focus();await page.keyboard.press('Enter');assert.equal(new URL(page.url()).hash.split('?')[0],'#host');
await page.goto(base+'#overview');await mountHardwareFixture(page);await page.getByRole('button',{name:'Switch to dark background'}).click();assert.equal(await page.evaluate(()=>document.documentElement.dataset.theme),'dark');
for(const width of [1000,800,390,320]){await page.setViewportSize({width,height:1050});assert.ok(await page.locator('.hw-rack').isVisible());assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'page fit '+width);await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();assert.ok(await page.locator('dialog').evaluate(el=>el.scrollWidth<=el.clientWidth),'dialog fit '+width);await page.keyboard.press('Escape');}
assert.deepEqual(errors,[]);console.log('PASS: hardware inventory, rack/host/BMC/DPU/port links, keyboard activation, detail dialog, Escape/focus, light/dark modes and mobile fit.');
}finally{await browser.close();}})().catch(e=>{console.error(e);process.exit(1)});
