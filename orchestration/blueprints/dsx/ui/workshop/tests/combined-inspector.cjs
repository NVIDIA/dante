// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1500,height:1000}}),errors=[],requests=[];
  page.on('pageerror',error=>errors.push(error.message));
  page.on('request',request=>{if(!request.url().startsWith(base)||['fetch','xhr'].includes(request.resourceType()))requests.push(request.url());});
  await page.goto(base+'#foundation');
  assert.equal(await page.getByRole('tab').count(),0,'the learning/API tab split is removed');
  assert.equal(await page.locator('.lesson-inspector .lesson-visual-explanation').count(),1);
  assert.equal(await page.locator('.lesson-inspector #panel').count(),1);
  assert.equal(await page.locator('#lesson-component-diagram .lesson-visual-explanation').count(),0);
  assert.ok(await page.locator('.lesson-selected-description').isVisible());assert.ok(await page.locator('#crud-operation').isVisible());
  assert.equal(await page.locator('.inspector-more').evaluate(el=>el.open),false);
  assert.equal(await page.locator('.inspector-guide[open]').count(),0);
  assert.ok(await page.locator('.lesson-diagram-api').isHidden(),'there is no redundant Open API button');
  const shape=()=>page.locator('.cloud-edge').evaluateAll(nodes=>nodes.map(node=>node.getAttribute('d'))),fixed=await shape();
  const before=await page.evaluate(()=>JSON.stringify(window.SimulatedApi.snapshot()));
  await page.locator('[data-lesson-part="site"]').click();
  assert.equal(await page.locator('#crud-operation').inputValue(),await page.evaluate(()=>window.CloudDiagrams.nodes.site.operation));
  assert.deepEqual(await shape(),fixed);
  assert.equal(await page.evaluate(()=>JSON.stringify(window.SimulatedApi.snapshot())),before,'selection only previews a request');
  // Keyboard activation changes the same explanation and request without changing views.
  await page.locator('[data-lesson-part="tenant"]').focus();await page.keyboard.press('Enter');
  assert.equal(await page.locator('#crud-operation').inputValue(),'get-current-tenant');
  assert.match(await page.locator('.lesson-selected-name').textContent(),/Tenant/);
  await page.locator('.inspector-more>summary').click();assert.equal(await page.locator('.inspector-more').evaluate(el=>el.open),true);
  await page.locator('.inspector-more>summary').click();assert.deepEqual(await shape(),fixed);
  await page.locator('#crud-resource').selectOption('machine');await page.locator('#crud-operation').selectOption('get-all-machine');await page.locator('#crud-run').click();
  await page.waitForFunction(()=>document.querySelector('#crud-http-status').textContent.startsWith('Simulated'));
  assert.equal(JSON.parse(await page.locator('#crud-response').textContent()).length,3);
  // References coexist with a guided draft; opening them does not replace the workbench.
  await page.goto(base+'#host?host=2');await page.locator('[data-lesson-part="host-inventory"]').click();
  const host2=await page.evaluate(()=>window.DSX_DEPLOYMENT.hostIds[1]);assert.ok((await page.locator('#crud-url').textContent()).includes(host2));
  await page.locator('[data-api-mode="guided"]').click();await page.locator('[data-step="1"]').click();
  const draft=JSON.stringify({draft:'preserved while expanding references'});await page.locator('#body').fill(draft);
  await page.locator('.inspector-more>summary').click();await page.locator('.inspector-more>summary').click();
  await page.locator('#step-reference .inspector-guide>summary').first().click();await page.locator('#step-reference .inspector-guide>summary').first().click();
  assert.equal(await page.locator('#body').inputValue(),draft);
  await page.setViewportSize({width:1480,height:980});assert.equal(await page.locator('#body').inputValue(),draft,'resize retains the draft');
  await page.locator('.lesson-visual>summary').click();assert.equal(await page.locator('.lesson-visual').evaluate(el=>el.open),false);
  assert.ok(await page.locator('#body').isVisible(),'collapsing the diagram leaves the combined panel available');
  await page.goto(base+'#foundation');await page.goto(base+'#host?host=2');
  assert.equal(await page.locator('.lesson-visual').evaluate(el=>el.open),false);assert.ok(await page.locator('#crud-operation').isVisible());await page.locator('.lesson-visual>summary').click();
  const steps=await page.evaluate(()=>window.LESSONS.map(item=>({id:item.id,day:item.day})));const ids=steps.map(item=>item.id);
  for(const viewport of [{width:1500,height:1000},{width:1280,height:800},{width:1000,height:900}]){
   await page.setViewportSize(viewport);
   for(const id of ids){
    await page.goto(base+'#'+id);assert.equal(await page.getByRole('tab').count(),0);
    assert.ok(await page.locator('.lesson-selected-description').isVisible(),id+' explains the selected component');
    assert.ok(await page.locator(id==='install'?'#install-command':steps.find(s=>s.id===id).day===2?'.day2-config':'#crud-operation').isVisible(),id+' exposes commands/requests immediately');
    const diagram=await page.locator('.lesson-diagram-column').boundingBox(),inspector=await page.locator('.lesson-inspector').boundingBox();
    assert.ok(Math.abs(diagram.y-inspector.y)<1,id+' panels align');assert.ok(inspector.x>=diagram.x+diagram.width,id+' inspector is on the right');assert.ok(inspector.y+inspector.height<=viewport.height-20,id+' fits vertically');
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),id+' fits horizontally');
   }
  }
  await page.goto(base+'#network?part=network-create-prefix&view=api');await page.locator('#cloud-network-model').selectOption('ETHERNET_VIRTUALIZER');
  assert.equal(await page.locator('#crud-operation').inputValue(),'create-subnet');assert.ok(JSON.parse(await page.locator('#crud-body').inputValue()).ipv4BlockId);
  await page.screenshot({path:'assets/preview-unified-inspector.png',fullPage:true});
  await page.getByRole('button',{name:'Switch to dark background'}).click();
  for(const width of [390,320]){
   await page.setViewportSize({width,height:844});await page.goto(base+'#foundation');
   const diagram=await page.locator('.lesson-diagram-column').boundingBox(),inspector=await page.locator('.lesson-inspector').boundingBox();assert.ok(inspector.y>=diagram.y+diagram.height-1);
   assert.ok(await page.locator('#crud-operation').isVisible());assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  }
  for(const view of ['learn','api','challenge','evidence']){await page.goto(base+'#host?host=2&view='+view);assert.equal(await page.getByRole('tab').count(),0);assert.ok(await page.locator('#crud-operation').isVisible());assert.match(await page.locator('.lesson-visual-context').textContent(),/Host 2/);}
  assert.equal(await page.locator('#progress-text').textContent(),await page.evaluate(()=>`0 / ${window.LESSONS.length} steps complete`));assert.deepEqual(errors,[]);assert.deepEqual(requests,[]);
  console.log('PASS: one combined learning/API panel across all course steps; automatic request selection, preview isolation, keyboard components, collapsed references, retained drafts and progress, host/model deep links, fixed diagrams and light/dark responsive layouts.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1);});
