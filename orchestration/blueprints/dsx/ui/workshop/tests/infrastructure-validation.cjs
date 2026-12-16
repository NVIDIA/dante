// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const fs=require('node:fs'),vm=require('node:vm'),assert=require('node:assert/strict');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
const context={window:{}};for(const file of ['assets/contract.js','assets/nvl72-inventory.js','curriculum.js'])vm.runInNewContext(fs.readFileSync(file,'utf8'),context);
const lessons=context.window.LESSONS,lesson=lessons.find(item=>item.id==='rack'),expected=['get-all-rack','validate-racks','get-rack','validate-rack','get-rack-tasks'];
assert.equal(lessons.length,13);assert.equal(lesson.title,'Validate Infrastructure Inventory');assert.equal(lesson.day,0);
assert.deepEqual(Array.from(lesson.ops,item=>item.id),expected);
const earlier=new Set(lessons.slice(0,lessons.indexOf(lesson)).flatMap(item=>Array.from(item.ops,operation=>operation.id)));
for(const id of expected){assert.equal(earlier.has(id),false,id+' is new in the guided course');assert.equal(context.window.NICO_CONTRACT.operations[id].method,'GET');}
(async()=>{
 const browser=await chromium.launch({headless:true}),page=await browser.newPage({viewport:{width:1500,height:1050}}),errors=[],external=[];
 try{
  page.on('pageerror',error=>errors.push(error.message));page.on('request',request=>{if(!request.url().startsWith(base))external.push(request.url());});
  await page.addInitScript(()=>localStorage.setItem('dante-curriculum-v1',JSON.stringify({lessons:{
   rack:{runs:[0,1,2,3],quiz:true,operationIds:['get-all-rack','get-all-expected-rack','create-expected-rack','validate-rack']},
   host:{runs:[0,1,2,3],quiz:false,operationIds:['get-all-site-explorer-endpoint','create-expected-machine','get-all-machine','get-all-machine-health-report']}
  },events:[]})));
  await page.goto(base+'#rack');
  assert.equal(await page.locator('h1').innerText(),lesson.title);
  assert.match(await page.locator('.lesson-visual>summary').innerText(),/Validation workflow/);
  assert.equal(await page.locator('.connector-reference').count(),0,'Validation does not repeat hardware port definitions');
  assert.equal(await page.locator('#lessons a[href="#rack"]').innerText(),'07\n'+lesson.title);
  assert.equal(await page.locator('#percent').innerText(),'8%','Earlier host progress survives; old rack completion does not certify the new validation step');

  await page.locator('[data-api-mode="guided"]').click();
  const retained=await page.locator('.api-steps button').evaluateAll(nodes=>nodes.flatMap((node,index)=>node.textContent.startsWith('✓')?[index]:[]));
  assert.deepEqual(retained,[0,3],'Only unchanged get-all-rack and validate-rack checks carry over');
  const parts=await page.locator('[data-lesson-part]').evaluateAll(nodes=>nodes.map(node=>node.dataset.lessonPart));assert.equal(parts.length,5);
  for(const [index,part]of parts.entries()){
   await page.locator(`[data-lesson-part="${part}"]`).click();
   assert.match(await page.locator('.method').innerText(),new RegExp('GET'));
   assert.ok((await page.locator('#panel details pre').textContent()).includes('Operation: '+expected[index]));
   assert.equal(await page.locator('#body').getAttribute('readonly'),'');
   await page.locator('#run').click();assert.match(await page.locator('#guided-http-status').innerText(),/Simulated · HTTP 20[0124]/);
  }
  assert.equal(await page.getByRole('tab').count(),0);
  assert.equal(await page.locator('#try-fault,.quiz-option').count(),0);
  assert.equal(await page.locator('#progress-text').innerText(),'2 / 17 steps complete');
  assert.equal((await page.evaluate(()=>JSON.parse(localStorage.getItem('dante-curriculum-v1')).lessons.host)).quiz,false);
  await page.locator('#next').click();assert.equal(new URL(page.url()).hash,'#foundation');
  await page.locator('#previous').click();assert.equal(new URL(page.url()).hash,'#rack');
  const download=await page.evaluate(()=>window.AI_SKILLS.rack);assert.equal(download.name,'dsx-validate-infrastructure');
  await page.screenshot({path:'assets/preview-infrastructure-validation.png',fullPage:true});
  assert.deepEqual(errors,[]);assert.deepEqual(external,[]);
  console.log('PASS: retained Day 0 validation step, five distinct read-only API calls, diagram/request mapping, semantic progress migration, completion without knowledge checks and navigation; no lab requests.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1)});
