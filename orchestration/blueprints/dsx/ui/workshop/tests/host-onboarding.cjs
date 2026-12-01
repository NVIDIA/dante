// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1100}}),errors=[],unexpected=[];
  page.on('pageerror',error=>errors.push(error.message));
  page.on('request',request=>{if(!request.url().startsWith(base))unexpected.push(request.url());});
  await page.goto(base+'#overview');
  await page.getByRole('link',{name:'Explore Host 2',exact:true}).click();
  assert.equal(await page.locator('#content h1').innerText(),'Ingest Compute Hosts');
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'Host chassis');
  assert.equal(await page.locator('.host-onboarding-stage').count(),6);
  assert.equal(await page.locator('.host-onboarding [data-focus-part="dpu"],.host-onboarding [data-focus-part="dpu-oob"],.host-onboarding [data-focus-part="p0"],.host-onboarding [data-focus-part="p1"],.host-onboarding [data-focus-part="pcie"]').count(),0);
  assert.equal(await page.locator('.inspector-more').evaluate(el=>el.open),false);await page.locator('.inspector-more>summary').click();
  assert.match(await page.locator('.host-dpu-handoff').innerText(),/Pairing and DPU initialization/);
  assert.equal(await page.locator('#progress-text').innerText(),'0 / 12 steps complete');
  const requests=[['host-expected','create-expected-machine'],['host-discover','get-all-site-explorer-endpoint'],['host-inventory','get-machine'],['host-ingest','get-machine-status-history'],['host-validate','get-all-machine-health-report'],['host-ready','get-machine']];
  const host2=await page.evaluate(()=>window.DSX_DEPLOYMENT.hostIds[1]);
  for(const [part,operation]of requests){

   await page.locator(`[data-lesson-part="${part}"]`).click();
   assert.equal(await page.locator('.host-onboarding svg').getAttribute('data-focused-part'),part);
   assert.equal(await page.locator(`[data-lesson-part="${part}"]`).getAttribute('aria-pressed'),'true');
   assert.ok((await page.locator('.host-onboarding-checks').innerText()).length>80);

   assert.equal(await page.getByRole('tab').count(),0);
   assert.equal(await page.locator('#crud-operation').inputValue(),operation);
   if(['get-machine','get-machine-status-history','get-all-machine-health-report'].includes(operation))assert.ok((await page.locator('#crud-url').innerText()).includes(host2),operation+' retains Host 2');
   if(part==='host-validate'){
    assert.match(await page.locator('.host-onboarding-checks').innerText(),/HTTP 403/);
    assert.match(await page.locator('#crud-observed-note').textContent(),/No captured response for these parameters/);
   }
  }
  assert.equal(await page.locator('#progress-text').innerText(),'0 / 12 steps complete','exploring stages does not claim completed ingestion');
  await page.goto(base+'#host?host=1&part=host-validate');assert.match(await page.locator('#crud-observed-note').textContent(),/403/);
  await page.goto(base+'#host?host=2');
  await page.locator('[data-lesson-part="host-discover"]').focus();await page.keyboard.press('Enter');
  assert.equal(await page.evaluate(()=>document.activeElement.dataset.lessonPart),'host-discover');
  await page.locator('.inspector-more>summary').click();await page.locator('[data-ingestion-related="host-bmc"]').click();
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'Host BMC');
  assert.doesNotMatch(await page.locator('.lesson-selected-definitions').innerText(),/BlueField|DPU OS|QSFP/);

  await page.locator('.lesson-studio').screenshot({path:'assets/preview-host-onboarding.png'});
  await page.goto(base+'#host?host=3&part=host-os');
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'Discovery OS (Scout)');
  assert.match(await page.locator('.lesson-selected-description').innerText(),/separate from the ARM64 Linux OS/);
  await page.locator('.host-onboarding [data-dpu-handoff]').click();
  const url=new URL(page.url()),params=new URLSearchParams(url.hash.split('?')[1]);
  assert.equal(url.hash.split('?')[0],'#dpu');assert.equal(params.get('host'),'3');
  await page.locator('#content h1').filter({hasText:'Inspect BlueField DPUs & Network Interfaces'}).waitFor();
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'BlueField card');
  assert.ok(await page.locator('[data-lesson-part="p0"]').isVisible());
  assert.ok(await page.locator('[data-lesson-part="dpu-oob"]').isVisible());
  await page.goto(base+'#host?host=2&part=host-ingest');
  await page.locator('.host-onboarding > summary').click();

  assert.equal(await page.locator('.host-onboarding').evaluate(el=>el.open),false);
  await page.locator('.host-onboarding > summary').click();
  await page.getByRole('button',{name:'Switch to dark background'}).click();
  for(const width of [1000,390,320]){
   await page.setViewportSize({width,height:1000});
   for(const [part]of requests){

   await page.locator(`[data-lesson-part="${part}"]`).click();
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),part+' fits '+width);
    const missing=await page.evaluate(()=>{
     const drawn=new Set(Array.from(document.querySelectorAll('.host-onboarding svg [data-component-number]'),node=>node.dataset.componentNumber));
     return Array.from(document.querySelectorAll('.lesson-studio .component-number'),node=>node.textContent.trim()).filter(number=>!drawn.has(number));
    });
    assert.deepEqual(missing,[],part+' descriptions match drawn callouts');
   }
  }
  await page.locator('.lesson-studio').screenshot({path:'assets/preview-host-onboarding-mobile.png'});
  assert.deepEqual(errors,[]);assert.deepEqual(unexpected,[]);
  console.log('PASS: six host-ingestion stages, correct requests and Host 2 IDs, retained 403, keyboard/related-component controls, Scout context, Host 3 DPU handoff, unchanged progress, collapse persistence, numbered descriptions and dark/mobile layouts; no infrastructure requests.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1)});
