// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1540,height:1100}}),errors=[],apiRequests=[];
  page.on('pageerror',e=>errors.push(e.message));
  // Fail even same-origin attempts at lab APIs, not just cross-origin traffic.
  await page.route('**/*',route=>{const request=route.request();if(request.resourceType()==='fetch'||request.resourceType()==='xhr'||!request.url().startsWith(base)){apiRequests.push(request.method()+' '+request.url());return route.abort();}return route.continue();});
  await page.goto(base+'#host?view=api');
  const before=await page.evaluate(()=>JSON.stringify(window.SimulatedApi.snapshot()));
  const groups=await page.evaluate(()=>Object.keys(window.CrudWorkbench.resources).map(resource=>({resource,operations:Object.entries(window.NICO_CONTRACT.operations).filter(([,op])=>op.resource===resource).map(([id,op])=>({id,method:op.method}))})));
  let count=0;
  for(const {resource,operations}of groups){
   await page.locator('#crud-resource').selectOption(resource);
   for(const {id}of operations){
    await page.locator('#crud-operation').selectOption(id);
    assert.match(await page.locator('#crud-http-status').textContent(),/Preview · HTTP 20[0124]/,id);
    const snapshot=await page.evaluate(()=>JSON.stringify(window.SimulatedApi.snapshot()));assert.equal(snapshot,before,'Selecting '+id+' must not change the lab');
    // Restore seed for each independent default operation, then exercise its button.
    await page.evaluate(()=>window.SimulatedApi.reset());
    await page.locator('#crud-run').click();
    await page.waitForFunction(()=>document.querySelector('#crud-http-status').textContent.startsWith('Simulated'));
    assert.match(await page.locator('#crud-http-status').textContent(),/Simulated · HTTP 20[0124]/,id);
    await page.evaluate(()=>window.SimulatedApi.reset());count++;
   }
  }
  await page.locator('#crud-resource').selectOption('vpc');await page.locator('#crud-operation').selectOption('create-vpc');
  const body=JSON.parse(await page.locator('#crud-body').inputValue());body.name='my-browser-vpc';await page.locator('#crud-body').fill(JSON.stringify(body,null,2));
  await page.locator('#crud-run').click();await page.waitForFunction(()=>document.querySelector('#crud-http-status').textContent.startsWith('Simulated'));
  const created=JSON.parse(await page.locator('#crud-response').textContent());assert.equal(created.name,'my-browser-vpc');assert.equal(created.status,'Pending');
  await page.locator('#crud-operation').selectOption('get-vpc');assert.ok((await page.locator('#crud-url').textContent()).includes(created.id));await page.locator('#crud-run').click();await page.waitForFunction(()=>document.querySelector('#crud-http-status').textContent.startsWith('Simulated'));assert.equal(JSON.parse(await page.locator('#crud-response').textContent()).status,'Ready');
  await page.reload();await page.locator('#crud-resource').selectOption('vpc');await page.locator('#crud-operation').selectOption('get-vpc');assert.ok((await page.locator('#crud-url').textContent()).includes(created.id),'State survives reload');
  await page.locator('#crud-resource').selectOption('vpc');await page.locator('#crud-operation').selectOption('get-all-vpc');assert.ok(JSON.parse(await page.locator('#crud-response').textContent()).some(v=>v.id===created.id));
  await page.locator('#crud-operation').selectOption('create-vpc');await page.locator('#crud-body').fill('{');await page.locator('#crud-run').click();assert.match(await page.locator('#crud-http-status').textContent(),/Invalid JSON/);
  await page.locator('#crud-reset').click();
  for(const theme of ['light','dark']){
   if(theme==='dark')await page.getByRole('button',{name:'Switch to dark background'}).click();
   for(const width of [1540,1000,390,320]){await page.setViewportSize({width,height:1100});assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),theme+' '+width+' fits');}
  }
  await page.locator('.crud-status>summary').click();const progress=await page.locator('#progress-text').textContent();await page.locator('#simulation-reset').click();assert.equal(await page.locator('#progress-text').textContent(),progress);assert.equal(await page.evaluate(()=>window.SimulatedApi.snapshot().rows.vpc.length),3);
  await page.setViewportSize({width:1540,height:1100});await page.screenshot({path:'/private/tmp/dsx-sim-workbench-dark.png',fullPage:true});
  assert.deepEqual(errors,[]);assert.deepEqual(apiRequests,[]);
  console.log(`PASS: ${count} selectable and executable API examples, HTTP bodies/status, non-mutating previews, created-ID reuse, reload persistence, invalid JSON, light/dark layouts, and zero API network requests.`);
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1);});
