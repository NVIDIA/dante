// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{const browser=await chromium.launch({headless:true});try{
const page=await browser.newPage({viewport:{width:1440,height:1100}}),errors=[];page.on('pageerror',e=>errors.push(e.message));
await page.goto(base+'?theme=light&v=hardware3');await page.locator('.hw-rack svg').waitFor();
assert.equal(await page.locator('.hw-rack text').filter({hasText:/^HOST [123]/}).count(),3);
assert.equal(await page.locator('.hw-rack text').filter({hasText:/^Host BMC$/}).count(),3);
assert.equal(await page.locator('.hw-rack text').filter({hasText:/^DPU BMC$/}).count(),3);
assert.equal(await page.locator('.hw-rack a a').count(),0,'no nested links');
for(const [label,lesson]of [['Explore rack topology','rack'],['Explore ToR Ethernet networking','network'],['Explore Host 1','host'],['Explore Host 2 BMC','host'],['Explore Host 3 BlueField DPU','dpu'],['Explore Host 1 DPU Out Of Band (OOB) management port','dpu'],['Explore Host 2 BlueField Port0 data port','network']]){
 await page.getByRole('link',{name:label,exact:true}).click();assert.equal(new URL(page.url()).hash.split('?')[0],'#'+lesson);await page.locator('#content h1').waitFor();await page.goto(base+'#overview');await page.locator('.hw-rack svg').waitFor();
}
await page.screenshot({path:'assets/preview-desktop.png',fullPage:true});
await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();assert.ok(await page.locator('dialog').evaluate(el=>el.open));assert.equal(await page.locator('dialog svg').count(),2);assert.match(await page.locator('dialog').innerText(),/B3220/);await page.screenshot({path:'assets/preview-hardware-detail.png',fullPage:true});
await page.keyboard.press('Escape');assert.ok(!(await page.locator('dialog').evaluate(el=>el.open)));
await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();await page.getByRole('link',{name:'Explore BlueField 1GbE Out Of Band (OOB) management',exact:true}).click();assert.equal(new URL(page.url()).hash.split('?')[0],'#dpu');assert.equal(await page.locator('dialog[open]').count(),0);
await page.goto(base+'#overview');await page.getByRole('link',{name:'Explore Host 1 Out Of Band (OOB) management port',exact:true}).focus();await page.keyboard.press('Enter');assert.equal(new URL(page.url()).hash.split('?')[0],'#host');
await page.goto(base+'#overview');await page.getByRole('button',{name:'Switch to dark background'}).click();assert.equal(await page.evaluate(()=>document.documentElement.dataset.theme),'dark');await page.screenshot({path:'assets/preview-hardware-dark.png',fullPage:true});
for(const width of [1000,800,390,320]){await page.setViewportSize({width,height:1050});assert.ok(await page.locator('.hw-rack').isVisible());assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'page fit '+width);await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();assert.ok(await page.locator('dialog').evaluate(el=>el.scrollWidth<=el.clientWidth),'dialog fit '+width);await page.keyboard.press('Escape');}
assert.deepEqual(errors,[]);console.log('PASS: hardware inventory, rack/host/BMC/DPU/port links, keyboard activation, detail dialog, Escape/focus, light/dark modes and mobile fit.');
}finally{await browser.close();}})().catch(e=>{console.error(e);process.exit(1)});
