// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const context=await browser.newContext({viewport:{width:1480,height:1100},permissions:['clipboard-read','clipboard-write']});
  const page=await context.newPage(),errors=[],requests=[];
  page.on('pageerror',e=>errors.push(e.message));page.on('request',r=>{if(!r.url().startsWith(base))requests.push(r.method()+' '+r.url());});
  await page.goto(base+'#host?host=2&view=api');
  assert.equal(await page.locator('[data-api-mode="crud"]').getAttribute('aria-pressed'),'true');
  await page.locator('#crud-resource').selectOption('machine');
  await page.locator('#crud-operation').selectOption('get-dpu-machines');
  const host2=await page.evaluate(()=>window.DSX_DEPLOYMENT.hostIds[1]);
  assert.ok((await page.locator('#crud-url').innerText()).includes(host2));
  assert.match(await page.locator('#crud-observed-note').textContent(),/No captured response/);
  // Every generated operation must be selectable and have a fully bound path.
  const groups=await page.evaluate(()=>Object.keys(window.CrudWorkbench.resources).map(resource=>({resource,operations:Object.entries(window.NICO_CONTRACT.operations).filter(([,o])=>o.resource===resource).map(([id,o])=>({id,method:o.method,body:!!o.schema}))})));
  let total=0;
  for(const group of groups){
   await page.locator('#crud-resource').selectOption(group.resource);
   for(const operation of group.operations){
    await page.locator('#crud-operation').selectOption(operation.id);
    assert.match(await page.locator('#crud-curl').textContent(),new RegExp('--request '+operation.method));
    assert.ok(!(await page.locator('#crud-url').innerText()).includes('{'));
    assert.equal(await page.locator('#crud-body').count(),operation.body?1:0);
    total++;
   }
  }
  await page.locator('#crud-resource').selectOption('dpu');
  assert.equal(await page.locator('.crud-actions button:disabled').count(),3);
  await page.goto(base+'#setup?view=api');
  await page.locator('#crud-resource').selectOption('expected-rack');
  await page.locator('#crud-operation').selectOption('create-expected-rack');
  assert.equal(JSON.parse(await page.locator('#crud-body').inputValue()).rackProfileId,'stratumsim-three-host');
  await page.locator('#crud-response-contract>summary').click();
  await page.waitForFunction(()=>document.querySelector('#crud-response-schema').textContent.includes('rackProfileId'));
  assert.match(await page.locator('#crud-response-schema').innerText(),/properties/);
  await page.locator('#crud-copy').click();
  assert.match(await page.evaluate(()=>navigator.clipboard.readText()),/rackProfileId/);
  assert.match(await page.locator('#crud-observed-note').textContent(),/No live write/);
  await page.locator('#crud-body').fill('{');
  await page.locator('#crud-copy').click();assert.match(await page.locator('#crud-copy-status').innerText(),/Correct the JSON/);
  await page.locator('#crud-reset').click();
  await page.screenshot({path:'assets/preview-crud-rack.png',fullPage:true});
  await page.locator('#crud-resource').selectOption('machine');
  await page.locator('#crud-operation').selectOption('get-all-machine-health-report');
  assert.match(await page.locator('#crud-observed-note').textContent(),/403/);
  await page.locator('#crud-operation').selectOption('get-all-machine');
  assert.match(await page.locator('#crud-observed-note').textContent(),/Captured HTTP 200/);
  await page.locator('.crud-bindings>summary').click();
  await page.locator('input[data-crud-param="siteId"]').fill('different-site');
  assert.match(await page.locator('#crud-observed-note').textContent(),/No captured response/);
  assert.ok(await page.locator('#crud-observed').isHidden());
  await page.locator('#crud-reset').click();
  await page.getByRole('button',{name:'Switch to dark background'}).click();
  for(const width of [1000,390,320]){
   await page.setViewportSize({width,height:1000});
   for(const resource of ['expected-rack','operating-system','instance']){
    await page.locator('#crud-resource').selectOption(resource);
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),resource+' fits '+width);
   }
  }
  await page.screenshot({path:'assets/preview-crud-mobile.png',fullPage:true});
  assert.deepEqual(errors,[]);assert.deepEqual(requests,[]);
  console.log(`PASS: ${total} CRUD/action operations, readonly restrictions, host selection, clipboard, invalid JSON, snapshot matching/403, dark and 1000/390/320px layouts; no API requests or browser errors.`);
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
