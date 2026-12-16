// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1440,height:900}}),errors=[],requests=[];
  page.on('pageerror',error=>errors.push(error.message));
  page.on('request',request=>{if(!request.url().startsWith(base)||['fetch','xhr'].includes(request.resourceType()))requests.push(request.url());});
  const snapshot=()=>page.evaluate(()=>JSON.stringify({lab:window.SimulatedApi.snapshot(),progress:localStorage.getItem('dante-curriculum-v1')}));
  const open=()=>page.getByRole('button',{name:'Full screen',exact:true}).click();
  const close=()=>page.getByRole('button',{name:'Exit full screen',exact:true}).click();
  const assertDesktop=async()=>{
   const box=await page.locator('#workbench-dialog').boundingBox(),viewport=page.viewportSize();
   assert.deepEqual(box,{x:0,y:0,width:viewport.width,height:viewport.height},'modal fills the viewport');
   const icon=await page.locator('#workbench-restore svg').boundingBox();assert.equal(icon.width,18);assert.equal(icon.height,18);
   const result=await page.locator('.workbench-dialog .simulation-result').boundingBox();
   const request=await page.locator('.workbench-dialog .crud-request-content,.workbench-dialog #api-view>.split>.card').first().boundingBox();
   assert.ok(result.x>=request.x+request.width,'response is beside the request');
   assert.ok(Math.abs(result.y-request.y)<1,'request and response are top aligned');
   assert.ok(result.y+result.height<=viewport.height-12,'response pane fits the visible height');
   assert.ok(await page.locator('#workbench-dialog').evaluate(el=>el.scrollWidth<=el.clientWidth),'dialog has no horizontal overflow');
  };
  await page.goto(base+'#host?host=2');
  await page.locator('#crud-resource').selectOption('machine');await page.locator('#crud-operation').selectOption('get-all-machine');
  await page.locator('#crud-run').click();await page.waitForFunction(()=>document.querySelector('#crud-http-status').textContent.startsWith('Simulated'));
  const response=await page.locator('#crud-response').textContent(),status=await page.locator('#crud-http-status').textContent(),before=await snapshot();
  assert.equal(JSON.parse(response).length,18);
  await page.evaluate(()=>{window.originalWorkbench=document.querySelector('#panel');window.originalResponse=document.querySelector('#crud-response');document.querySelector('.inspector-scroll').scrollTop=180;});
  const originalScroll=await page.locator('.inspector-scroll').evaluate(el=>el.scrollTop);
  await open();await assertDesktop();
  assert.equal(await page.locator('#crud-response').textContent(),response);assert.equal(await page.locator('#crud-http-status').textContent(),status);
  assert.equal(await snapshot(),before,'expanding does not execute an API or change progress');
  assert.ok(await page.evaluate(()=>window.originalWorkbench===document.querySelector('#panel')&&window.originalResponse===document.querySelector('#crud-response')),'same mounted workbench and result');
  const result=page.locator('.workbench-dialog .simulation-result');
  assert.ok((await result.boundingBox()).height>650,'long response uses most of the screen');
  await result.hover();await page.mouse.wheel(0,500);await page.waitForFunction(()=>document.querySelector('.workbench-dialog .simulation-result').scrollTop>0);
  const outer=await page.locator('.workbench-fullscreen-content').evaluate(el=>el.scrollTop);assert.equal(outer,0,'wheel scrolls the response, not the outer workbench');
  await result.focus();await page.keyboard.press('End');await page.keyboard.press('PageDown');
  assert.ok(await result.evaluate(el=>el.scrollTop>0),'response is keyboard scrollable');
  await page.keyboard.press('Escape');assert.equal(await page.locator('#workbench-dialog').evaluate(el=>el.open),false);
  assert.equal(await page.locator('#crud-response').textContent(),response);assert.equal(await page.locator('.inspector-scroll').evaluate(el=>el.scrollTop),originalScroll);
  assert.equal(await page.evaluate(()=>document.activeElement.id),'workbench-expand');
  assert.ok(await page.evaluate(()=>!document.documentElement.classList.contains('workbench-is-fullscreen')));
  // An edited request, its parameters, headers and real simulated outcome survive both transitions.
  await page.goto(base+'#network');await page.locator('#crud-resource').selectOption('vpc');await page.locator('#crud-operation').selectOption('create-vpc');
  const edited=JSON.parse(await page.locator('#crud-body').inputValue());edited.name='fullscreen-network';const draft=JSON.stringify(edited,null,2);await page.locator('#crud-body').fill(draft);
  await page.locator('.crud-bindings>summary').click();await page.locator('#crud-base').fill('http://example.test/proxy');
  await page.evaluate(()=>window.originalDraft=document.querySelector('#crud-body'));
  const beforeDraft=await snapshot();await open();assert.equal(await page.locator('#crud-body').inputValue(),draft);assert.equal(await snapshot(),beforeDraft);
  assert.equal(await page.locator('#crud-base').inputValue(),'http://example.test/proxy');assert.ok(await page.evaluate(()=>document.querySelector('#crud-body')===window.originalDraft));
  await page.locator('#crud-run').click();await page.waitForFunction(()=>document.querySelector('#crud-http-status').textContent.startsWith('Simulated'));
  assert.equal(JSON.parse(await page.locator('#crud-response').textContent()).name,'fullscreen-network');
  const headers=await page.locator('#crud-response-headers').textContent();await close();
  assert.equal(await page.locator('#crud-body').inputValue(),draft);assert.equal(await page.locator('#crud-response-headers').textContent(),headers);
  assert.equal(JSON.parse(await page.locator('#crud-response').textContent()).name,'fullscreen-network');
  // Changing operations inside the dialog keeps the workbench usable and the returned ID bound.
  await open();await page.locator('#crud-operation').selectOption('get-vpc');await page.locator('#crud-run').click();await page.waitForFunction(()=>document.querySelector('#crud-http-status').textContent.startsWith('Simulated'));
  assert.equal(JSON.parse(await page.locator('#crud-response').textContent()).name,'fullscreen-network');
  await page.locator('[data-api-mode="guided"]').click();assert.ok(await page.locator('.workbench-dialog #body').isVisible());await assertDesktop();
  await page.locator('#run').click();assert.match(await page.locator('#guided-http-status').textContent(),/Simulated · HTTP 200/);
  const guidedResponse=await page.locator('#response').textContent();await close();assert.equal(await page.locator('#response').textContent(),guidedResponse);
  await page.locator('[data-step="1"]').click();await page.locator('#body').fill('{"draft":"keep this exact text"}');
  await open();await page.keyboard.press('Escape');assert.equal(await page.locator('#body').inputValue(),'{"draft":"keep this exact text"}');
  // Every API step exposes the feature, including small laptop viewports and both themes.
  const ids=await page.evaluate(()=>window.LESSONS.filter(l=>!l.commands&&!l.activities).map(l=>l.id));
  for(const id of ids){await page.goto(base+'#'+id);const unchanged=await snapshot();await open();await assertDesktop();await close();assert.equal(await snapshot(),unchanged,id+' expansion preserves state');}
  await page.goto(base+'#access-instances');assert.equal(await page.locator('#workbench-expand').count(),0);
  for(const theme of ['light','dark']){
   await page.goto(base+'#host');if(theme==='dark')await page.getByRole('button',{name:'Switch to dark background'}).click();
   for(const viewport of [{width:1920,height:1080},{width:1280,height:800},{width:820,height:700}]){
    await page.setViewportSize(viewport);await open();await assertDesktop();
    if(theme==='dark'&&viewport.width===1280)await page.screenshot({path:'/private/tmp/dsx-workbench-fullscreen-dark.png'});
    await close();
   }
   for(const viewport of [{width:390,height:844},{width:320,height:640}]){
    await page.setViewportSize(viewport);await open();
    const request=await page.locator('.workbench-dialog .crud-request-content').boundingBox(),response=await page.locator('.workbench-dialog .simulation-result').boundingBox();
    assert.ok(response.y>=request.y+request.height,'mobile stacks response under request');
    assert.ok(await page.locator('#workbench-dialog').evaluate(el=>el.scrollWidth<=el.clientWidth));
    await page.locator('#crud-response').scrollIntoViewIfNeeded();await close();assert.ok(await page.locator('#crud-operation').isVisible());
   }
  }
  // Routing while a modal is open restores page scrolling; repeated opens still work.
  await page.setViewportSize({width:1440,height:900});await page.goto(base+'#host');await open();await page.evaluate(()=>location.hash='overview');
  await page.waitForSelector('.overview-rack img');assert.equal(await page.locator('dialog[open]').count(),0);
  assert.ok(await page.evaluate(()=>!document.documentElement.classList.contains('workbench-is-fullscreen')));
  await page.goto(base+'#host');await open();await page.keyboard.press('Escape');
  assert.deepEqual(errors,[]);assert.deepEqual(requests,[]);
  console.log('PASS: full-screen API workbench across all 11 API steps; wider independent response scrolling, CRUD/guided execution, preserved drafts/results/parameters, Escape/focus/scroll restoration, light/dark desktop/mobile layouts, route cleanup and zero network API calls.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1);});
