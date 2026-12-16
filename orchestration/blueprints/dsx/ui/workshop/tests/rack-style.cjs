// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const mountHardwareFixture=require('./mount-hardware-fixture.cjs');
const assert=require('node:assert/strict');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const base=process.env.CURRICULUM_URL||'http://127.0.0.1:8797/dsx-workshop/';
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1500,height:1100}}),errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  await page.goto(base+'?theme=light#overview');await mountHardwareFixture(page);await page.locator('.hw-rack .course-rack-front').first().waitFor();
  assert.equal(await page.locator('.hw-rack [data-host-chassis]').count(),18);
  assert.equal(await page.locator('.hw-rack [data-hw-part="host-connectx"]').count(),18);
  assert.equal(await page.locator('.hw-rack [data-hw-part="host-gpu"]').count(),18);
  assert.equal(await page.locator('.hw-rack [data-hw-part="nvlink"]').count(),1);
  assert.equal(await page.locator('.hw-rack [data-component-number]').count(),0);
  await page.getByRole('link',{name:'Explore Host 2 ConnectX NIC',exact:true}).click();
  await page.locator('.host-onboarding svg').waitFor();
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'ConnectX NIC & fabric port');
  assert.match(await page.locator('#api-view .method').innerText(),/^GET · Retrieve a Machine$/i);
  const url=await page.locator('#api-view .endpoint').innerText();
  await page.locator('[data-lesson-part="host-gpu"]').click();
  assert.match(await page.locator('#api-view .method').innerText(),/^GET · Retrieve a Machine$/i);
  assert.equal(await page.locator('#api-view .endpoint').innerText(),url,'same selected host inventory request');
  assert.match(await page.locator('.lesson-selected-description').innerText(),/not imply a specific GPU count/);
  await page.locator('[data-lesson-part="host-inventory"]').focus();await page.keyboard.press('Enter');
  assert.match(await page.locator('#api-view .method').innerText(),/^GET · Retrieve a Machine$/i);
  assert.equal(await page.locator('.host-onboarding [data-focus-part="dpu"]').count(),0,'host ingestion keeps DPU internals in the next step');
  await page.goto(base+'#switch?layer=hardware');await page.locator('[data-nvlink-tray]').waitFor();
  assert.ok(await page.locator('[data-nvlink-tray] [data-focus-part="bmc"]').count());
  await page.locator('[data-lesson-part="nvlink"]').click();
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'NVLink switch tray');
  for(const theme of ['light','dark'])for(const width of [1500,1000,390,320]){
   await page.setViewportSize({width,height:1100});
   for(const id of ['overview','host?host=18&part=host-connectx','switch','power','rack']){
    await page.goto(base+`?theme=${theme}#${id}${id.includes('?')?'&':'?'}layer=hardware`);await page.locator('#content svg').first().waitFor();
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),`${id} fits ${theme} ${width}`);
    const bad=await page.locator('svg').evaluateAll(svgs=>svgs.flatMap(svg=>[...svg.querySelectorAll('[fill]')].filter(e=>{const m=e.getAttribute('fill').match(/^url\(#(.+)\)$/);return m&&!svg.querySelector('[id="'+m[1]+'"]');}).map(e=>e.getAttribute('fill'))));
    assert.deepEqual(bad,[],id+' resolves metal gradients');
    if(id==='rack'){
     const rack=page.locator('.lesson-visual-surface svg').first();
     assert.equal(await rack.locator('[data-management-host]').count(),1);
     assert.equal(await rack.locator('[data-host-chassis]').count(),18);
     assert.equal(await rack.locator('path[data-tor-port]').count(),0);
     assert.equal(await rack.locator('.course-rack-front').count(),1);
    }
    if(id!=='overview'){
     const missing=await page.evaluate(()=>{const drawn=new Map([...document.querySelectorAll('.lesson-visual-surface svg [data-component-number]')].map(e=>[e.dataset.componentPart,e.dataset.componentNumber]));return [...document.querySelectorAll('.lesson-studio .component-number')].filter(e=>drawn.get(e.dataset.componentPart)!==e.textContent.trim()).map(e=>e.dataset.componentPart);});
     assert.deepEqual(missing,[],id+' matches component descriptions');
    }
   }
  }
  assert.deepEqual(errors,[]);
  console.log('PASS: NVL72 rack, separate ConnectX/GPU/BlueField targets, existing host API bindings, keyboard selection, internal switch BMC, matching callouts, metal gradients and light/dark layouts at 320–1500px.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
