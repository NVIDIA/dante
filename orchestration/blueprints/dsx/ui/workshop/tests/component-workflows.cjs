// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
const flows={
 dpu:[['dpu-pairing','get-dpu-machines'],['dpu-discovery','get-all-dpu-machines'],['dpu-provisioning','get-dpu-machines'],['dpu-interfaces','get-dpu-machines'],['dpu-state','get-dpu-machines']],
 switch:[['switch-declare','create-expected-switch'],['switch-discover','get-all-site-explorer-endpoint'],['switch-match','get-all-expected-switch'],['switch-initialize','get-rack'],['switch-validate','validate-rack']],
 power:[['power-declare','create-expected-power-shelf'],['power-discover','get-all-site-explorer-endpoint'],['power-match','get-all-expected-power-shelf'],['power-initialize','get-rack'],['power-state','get-rack']],
 rack:[['validation-inventory','get-all-rack'],['validation-site','validate-racks'],['validation-detail','get-rack'],['validation-diffs','validate-rack'],['validation-tasks','get-rack-tasks']]
};
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1500,height:1100}}),errors=[],external=[];
  page.on('pageerror',error=>errors.push(error.message));
  page.on('request',request=>{if(!request.url().startsWith(base))external.push(request.url());});
  for(const [lesson,stages]of Object.entries(flows)){
   await page.goto(base+'#'+lesson+'?layer=hardware'+(lesson==='dpu'?'&host=2':''));
   assert.equal(await page.locator('.component-workflow-stage').count(),5);
   assert.equal(await page.locator('.lesson-focus-controls').count(),0,'the timeline replaces duplicate selection boxes');
   for(const [index,[part,operation]]of stages.entries()){

    const stage=page.locator(`[data-lesson-part="${part}"]`);
    await stage.click();
    assert.equal(await stage.getAttribute('aria-pressed'),'true');
    assert.equal(await stage.locator('[data-component-number]').getAttribute('data-component-number'),String(index+1));
    await stage.hover();assert.ok(await stage.locator('.component-number-svg text').isVisible());

    if(await page.locator('#crud-operation').count())assert.equal(await page.locator('#crud-operation').inputValue(),operation);
    else assert.ok((await page.locator('#panel details pre').textContent()).includes('Operation: '+operation));
    if(lesson==='dpu'){
     assert.equal(await page.evaluate(id=>window.NICO_CONTRACT.operations[id].method,operation),'GET');
     if(operation==='get-dpu-machines'){
      const host2=await page.evaluate(()=>window.WorkshopApi.binding('machineId',{host:2}));
      assert.ok((await page.locator('#crud-url,.endpoint').first().innerText()).includes(host2));
     }
    }
   }

   await page.locator('.component-workflow-stage').first().focus();await page.keyboard.press('Enter');
   assert.equal(await page.locator('.component-workflow-stage').first().getAttribute('aria-pressed'),'true');
   assert.equal(await page.evaluate(()=>document.activeElement.dataset.focusPart),stages[0][0]);
   assert.equal(await page.locator('#progress-text').innerText(),await page.evaluate(()=>`0 / ${window.LESSONS.length} steps complete`));
   if(lesson==='dpu')assert.match(await page.locator('.lesson-selected-description').innerText(),/no separate Expected DPU creation/);
   if(lesson==='switch')assert.match(await page.locator('.lesson-selected-description').innerText(),/does not configure the Ethernet/);
   await page.evaluate(()=>document.activeElement.blur());
   await page.locator('.lesson-studio').screenshot({path:`assets/preview-workflow-${lesson}.png`});
  }
  for(const theme of ['light','dark'])for(const width of [1500,390,320]){
   await page.setViewportSize({width,height:1100});
   await page.evaluate(value=>document.documentElement.dataset.theme=value,theme);
   for(const lesson of Object.keys(flows)){
    await page.goto(base+'#'+lesson+'?layer=hardware'+(lesson==='dpu'?'&host=2':''));
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),`${lesson} ${theme} ${width} fits the page`);
    const geometry=await page.evaluate(()=>{
     const svg=document.querySelector('.lesson-visual-surface svg'),stages=[...svg.querySelectorAll('.component-workflow-stage')];
     return {width:svg.viewBox.baseVal.width,labels:stages.map(stage=>{const box=stage.querySelector('.hw-label').getBBox();return box.x+box.width;}),gap:svg.querySelector('.component-workflow-hardware').getBoundingClientRect().top-stages.at(-1).getBoundingClientRect().bottom};
    });
    assert.ok(geometry.gap>12,`${lesson}: hardware stays separate from the timeline`);
    assert.ok(geometry.labels.every(right=>right<=geometry.width-4),`${lesson}: timeline labels fit at ${width}`);
   }
  }
  await page.evaluate(()=>document.activeElement.blur());
  await page.locator('.lesson-studio').screenshot({path:'assets/preview-workflow-mobile-dark.png'});
  assert.deepEqual(errors,[]);assert.deepEqual(external,[]);
  console.log('PASS: four clickable workflows, semantic API bindings, read-only DPU flow, Host 2 identity, keyboard selection, matching numbers, no duplicate selectors, separated hardware, light/dark and mobile layouts; no lab requests.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1)});
