// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict'),{spawnSync}=require('node:child_process');
const path=require('node:path');
const artifacts=path.join(__dirname,'artifacts');
const base=process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/';
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const context=await browser.newContext({viewport:{width:1500,height:1050},permissions:['clipboard-read','clipboard-write']});
  const page=await context.newPage(),errors=[],unexpected=[];
  page.on('pageerror',error=>errors.push(error.message));
  page.on('request',request=>{const url=new URL(request.url()),origin=new URL(base).origin;const initializationRead=request.method()==='GET'&&url.origin===origin&&url.pathname.startsWith('/proxy/nico-rest/');if(!request.url().startsWith(base)&&!initializationRead)unexpected.push(request.url());});
  await page.goto(base+'#overview');
  const order=await page.evaluate(()=>window.LESSONS.filter(item=>item.day<=1).map(({id,day})=>[id,day]));
  assert.deepEqual(order,[['install',0],['setup',0],['host',0],['dpu',0],['switch',0],['power',0],['rack',0],['foundation',1],['capacity',1],['network',1],['boot',1],['capstone',1]]);
  assert.equal(await page.locator('.lesson-day-group[data-day="0"] .lesson-day-links>a').first().getAttribute('href'),'#install');
  assert.equal(await page.locator('.lesson-day-group[data-day="1"] .lesson-day-links>a').first().getAttribute('href'),'#foundation');
  assert.equal(await page.locator('.lesson-day-group[data-day="1"] .lesson-day-links>a').last().getAttribute('href'),'#capstone');
  assert.equal(await page.locator('.lesson-day-group[data-day="2"]').count(),1);
  assert.deepEqual(await page.locator('.lesson-day-group[data-day="0"] .lesson-day-heading small, .lesson-day-group[data-day="1"] .lesson-day-heading small').allTextContents(),['Discovery, Validation & Ingestion','Isolation, Lockdown & Provisioning']);
  await page.getByRole('link',{name:'Begin the workshop.',exact:true}).click();
  await page.locator('h1').filter({hasText:'Install the Simulation Lab'}).waitFor();
  assert.equal(new URL(page.url()).hash,'#install');
  assert.equal(await page.locator('#previous').isDisabled(),true);
  assert.equal(await page.locator('.lesson-visual-surface [data-lesson-part]').count(),5);
  const parts=await page.evaluate(()=>window.LESSONS.find(item=>item.id==='install').commands.map(item=>item.id));
  assert.equal(await page.locator('#crud-operation').count(),0);
  // The expanded illustration shares selection with the compact diagram and runbook.
  await page.locator('.install-overview-open').click();
  const overview=page.getByRole('dialog',{name:'AI Factory installation workflow',includeHidden:true});
  assert.equal(await overview.evaluate(node=>node.open),true);
  const diagram='assets/dsx-developer-workflow.png';
  assert.deepEqual(await overview.locator('pattern image').evaluateAll(images=>images.map(image=>image.getAttribute('href'))),[diagram,diagram,diagram]);
  assert.equal(await overview.getByRole('link',{name:'View full developer workflow diagram'}).getAttribute('href'),diagram);
  assert.deepEqual(await overview.locator('[data-component-number]').evaluateAll(nodes=>nodes.map(node=>Number(node.dataset.componentNumber))),[1,2,3,4,5]);
  for(const part of parts){
   await overview.locator(`[data-lesson-part="${part}"]`).click();
   assert.equal(await page.locator('.lesson-visual-surface>svg').getAttribute('data-focused-part'),part);
   assert.equal(await overview.locator(`[data-lesson-part="${part}"]`).getAttribute('aria-pressed'),'true');
  }
  await overview.locator(`[data-lesson-part="${parts[1]}"]`).focus();await page.keyboard.press('Enter');
  await overview.getByRole('button',{name:'Open selected commands'}).click();
  assert.equal(await overview.evaluate(node=>node.open),false);
  assert.match(await page.locator('#install-command').innerText(),/just container-blueprint dsx/);
  assert.equal(await page.locator('.install-overview-surface [data-lesson-part]').count(),0,'closed overview removes duplicate controls');
  await page.locator('.install-overview-open').click();await overview.getByRole('button',{name:'Close installation workflow'}).click();
  await page.locator('.install-overview-open').click();await page.keyboard.press('Escape');
  assert.equal(await overview.evaluate(node=>node.open),false);
  assert.equal(await page.locator('.install-overview-open').evaluate(node=>node===document.activeElement),true,'Escape returns focus');


  assert.equal(await page.getByRole('tab').count(),0);
  await page.locator('.install-inputs>summary').click();
  const target="training-node'with space$(must_stay_literal)";
  await page.locator('[data-install-input="target"]').fill(target);
  await page.locator('[data-install-input="port"]').fill('8877');
  for(let index=0;index<parts.length;index++){
   await page.locator(`[data-install-stage="${index}"]`).click();
   assert.equal(await page.locator('.lesson-visual-surface svg').getAttribute('data-focused-part'),parts[index]);
   const command=await page.locator('#install-command').innerText();
   const syntax=spawnSync('/bin/bash',['-n'],{input:command,encoding:'utf8'});
   assert.equal(syntax.status,0,'command template parses without executing it: '+syntax.stderr);
   if(index===1){assert.match(command,/just container-blueprint dsx/);assert.match(command,/just load-blueprint dsx/);assert.match(command,/--help/);}
   if(index===2){assert.match(command,/workshop-equipment.yaml/);assert.match(command,/workshop\.yaml/);assert.match(command,/existing_core_service/);assert.match(command,/site_id/);assert.match(command,/test ! -e/);assert.match(command,/WORKSHOP_3_1_1_NVIDIA/);assert.doesNotMatch(command,/--full-stack|--force /);}
   if(index===3){assert.match(command,/DSX_LAB_PORT='8877'/);assert.match(command,/--workflow workshop-start\n/);assert.match(command,/Day 0 Expected device declarations/);assert.doesNotMatch(command,/deploy-and-destroy|destroy-nico-microk8s/);assert.match(command,/readonly/);}
   if(index===4){assert.match(command,/http:\/\/127\.0\.0\.1:8877/);assert.match(command,/reports/);}
   await page.locator('#install-copy').click();
   assert.equal(await page.evaluate(()=>navigator.clipboard.readText()),command);
   await page.locator('#install-checked').click();
   assert.equal(await page.locator('#install-checked').getAttribute('aria-pressed'),'true');
  }
  // Reset is a reviewed terminal command, with the same configured scope and port.
  await page.locator('.install-replay>summary').click();
  const reset=await page.locator('#install-reset-command').innerText();
  assert.doesNotMatch(reset,/reset-nico-simulator-site|--workflow reset-workshop/);
  assert.match(reset,/IDs created by this workshop run/);
  assert.match(reset,/reverse dependency order/);
  assert.doesNotMatch(reset,/DANTE_GLOBAL_BLOCKONEXIT|destroy-nico-microk8s|--force /);
  assert.equal(spawnSync('/bin/bash',['-n'],{input:reset,encoding:'utf8'}).status,0);
  await page.locator('#install-reset-copy').click();
  assert.equal(await page.evaluate(()=>navigator.clipboard.readText()),reset);
  await page.locator('#install-replay-run').click();
  assert.match(await page.locator('#install-command').innerText(),/--workflow workshop-start/);
  assert.equal(await page.locator('#progress-text').innerText(),'1 / 17 steps complete','copying reset and opening replay do not change progress');
  await page.locator('[data-install-stage="4"]').click();
  assert.equal(await page.getByRole('tab').count(),0);
  assert.equal(await page.locator('#progress-text').innerText(),'1 / 17 steps complete','checked installation commands complete the step without an assessment');
  assert.equal(await page.locator('#progress-text').innerText(),'1 / 17 steps complete');
  await page.reload();await page.waitForFunction(()=>document.querySelector('#progress-text')?.textContent==='1 / 17 steps complete');assert.equal(await page.locator('#progress-text').innerText(),'1 / 17 steps complete');
  await page.goto(base+'#install?part=install-workspace&view=api');
  assert.match(await page.locator('#install-command').innerText(),/workshop-equipment.yaml/);
  await page.locator('#install-checked').click();assert.equal(await page.locator('#progress-text').innerText(),'0 / 17 steps complete');
  // The original platform step keeps its stable ID and completed operation records.
  await page.evaluate(()=>{const key=window.WorkshopApi?.isLive()?'dante-curriculum-live-v2:'+window.WorkshopApi.storageScope():'dante-curriculum-v1',saved=JSON.parse(localStorage.getItem(key));const original=window.LESSONS.find(item=>item.id==='foundation');saved.lessons.foundation={runs:original.ops.map((_,index)=>index),quiz:true,operationIds:original.ops.map(item=>item.id)};localStorage.setItem(key,JSON.stringify(saved));});
  await page.reload();await page.locator('.lesson-day-group[data-day="1"] a[href="#foundation"]').waitFor();
  assert.match(await page.locator('.lesson-day-group[data-day="1"] a[href="#foundation"]').getAttribute('class'),/done/);
  assert.equal(await page.locator('#progress-text').innerText(),'1 / 17 steps complete');
  await page.goto(base+'#install');
  await page.locator('.lesson-visual>summary').click();

  assert.equal(await page.locator('.lesson-visual').evaluate(node=>node.open),false);
  assert.ok(await page.locator('#install-command').isVisible());
  await page.locator('.lesson-visual>summary').click();
  await page.locator(`[data-lesson-part="${parts[1]}"]`).focus();await page.keyboard.press('Enter');
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'Build the DSX Simulation Lab image');

  await page.screenshot({path:path.join(artifacts,'preview-install-learn.png'),fullPage:true});

  await page.screenshot({path:path.join(artifacts,'preview-install-runbook.png'),fullPage:true});
  await page.getByRole('button',{name:'Switch to dark background'}).click();
  for(const width of [1000,390,320]){
   await page.setViewportSize({width,height:1000});
   for(const part of parts){await page.locator(`.lesson-visual-surface [data-lesson-part="${part}"]`).click();assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'installation fits '+width);}
   await page.locator('.install-overview-open').click();
   assert.ok(await overview.evaluate(node=>node.scrollWidth<=node.clientWidth),'expanded workflow fits '+width);
   await overview.locator(`[data-lesson-part="${parts[4]}"]`).click();
   assert.equal(await overview.locator(`[data-lesson-part="${parts[4]}"]`).getAttribute('aria-pressed'),'true');
   await page.keyboard.press('Escape');
   await page.locator('[data-install-stage="4"]').click();
   await page.locator('.install-replay>summary').click();
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'expanded reset instructions fit '+width);
   assert.ok(await page.locator('#install-reset-copy').isVisible());
   await page.locator('.install-replay>summary').click();
  }
  await page.locator('.lesson-studio').screenshot({path:path.join(artifacts,'preview-install-mobile.png')});
  assert.deepEqual(errors,[]);assert.deepEqual(unexpected,[]);
  console.log('PASS: illustrated five-stage workflow, local product imagery, expanded selection/command links and Escape/focus, Day 0/Day 1 order, configured commands/quoting, reset/replay commands and clipboard, shell syntax, completion/undo, retained progress and expanded dark/mobile layout; no terminal commands or API mutations executed; live initialization reads allowed.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1)});
