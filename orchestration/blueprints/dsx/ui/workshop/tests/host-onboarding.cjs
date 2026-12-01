// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
// Read-only browser qualification on a prepared workshop rack.
'use strict';
const assert=require('node:assert/strict');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const base=process.env.CURRICULUM_URL||'http://127.0.0.1:19624/dsx-workshop/';
(async()=>{
 const browser=await chromium.launch();
 try{
  const page=await browser.newPage(),errors=[],writes=[];
  page.on('pageerror',error=>errors.push(error.message));
  await page.route('**/proxy/**',route=>{
   if(route.request().method()==='GET')return route.continue();
   writes.push(route.request().method());return route.abort();
  });
  const labels=['Declare expected host','Discover BMC','Inspect hardware','Track ingestion','Validate hardware'];
  for(const host of [1,2,3]){
   await page.goto(base+'#host?host='+host);
   await page.locator('#run').waitFor();
   const identity=await page.evaluate(host=>({machine:WorkshopApi.binding('machineId',{host}),expected:WorkshopApi.binding('expectedMachineId',{host}),address:WorkshopApi.hostBmcAddress({host})}),host);
   assert.ok(identity.address);
   const paths=['expected-machine/'+identity.expected,'site-explorer/endpoint','machine/'+identity.machine,'machine/'+identity.machine+'/status-history','machine/'+identity.machine+'/health-report'];
   assert.deepEqual(await page.locator('.host-onboarding-stage > text').allTextContents(),labels);
   for(const [i,label] of labels.entries()){
    const result=page.waitForResponse(res=>new URL(res.url()).pathname.endsWith('/nico/'+paths[i])&&res.request().method()==='GET');
    await page.locator(i?'#next-stage':'#run').click();
    assert.equal((await result).status(),200);
    await page.waitForFunction(()=>document.querySelector('#guided-http-status')?.textContent.includes('HTTP 200'));
    assert.equal(await page.locator('[data-step].active').innerText(),`✓ ${i+1}. ${label}`);
    assert.equal(await page.locator('.host-onboarding-stage[aria-pressed="true"] > text').textContent(),label);
    if(i===1)assert.ok((await page.locator('#validation').innerText()).includes(identity.address));
    if(i===3&&host===1){
     let count=0;const track=res=>{if(new URL(res.url()).pathname.endsWith('/status-history'))count++;};
     page.on('response',track);await page.locator('#watch-history').click();
     await page.waitForResponse(res=>new URL(res.url()).pathname.endsWith('/status-history'));
     await page.waitForResponse(res=>new URL(res.url()).pathname.endsWith('/status-history'));
     await page.locator('#watch-history').click();page.off('response',track);assert.ok(count>=2);
    }
   }
  }
  // A fresh undeclared host must show the declaration payload and wait for learner input.
  await page.route('**/nico/expected-machine?*',route=>route.fulfill({json:[]}));
  await page.reload();await page.locator('#body').waitFor();
  assert.match(await page.locator('.method').innerText(),/^POST/);
  assert.equal(JSON.parse(await page.locator('#body').inputValue()).isDpfEnabled,true);
  await page.locator('[data-step="1"]').click();await page.locator('[data-step="0"]').click();
  assert.deepEqual(writes,[]);assert.deepEqual(errors,[]);
  console.log('PASS: all five stages for three live hosts, timestamped responses, ingestion refresh, and fresh declaration preview.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exitCode=1;});
