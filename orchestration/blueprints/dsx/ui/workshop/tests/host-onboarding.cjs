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
  const labels=['Declare expected hosts','Discover BMC','Inspect hardware','Track ingestion','Validate hardware'];
  for(let host=1;host<=18;host++){
   await page.goto(base+'#host?part=host-expected&host='+host);
   await page.locator('#run').waitFor();
   await page.waitForFunction(host=>{
    const machine=window.WorkshopApi?.binding('machineId',{host});
    return machine && !machine.startsWith('REPLACE_WITH_');
   },host);
   const identity=await page.evaluate(host=>({machine:WorkshopApi.binding('machineId',{host}),expected:WorkshopApi.binding('expectedMachineId',{host}),address:WorkshopApi.hostBmcAddress({host})}),host);
   assert.ok(identity.address);
   const paths=['expected-machine','site-explorer/endpoint','machine/'+identity.machine,'machine/'+identity.machine+'/status-history','machine/'+identity.machine+'/health-report'];
   const count=await page.evaluate(()=>WorkshopApi.expectedMachineBatch().length);
   assert.equal(count,18);
   assert.deepEqual(await page.locator('.host-onboarding-stage > text').allTextContents(),['Check site and rack',...labels,'Optional reset: remove host declarations']);
   for(const [i,label] of labels.entries()){
    const result=page.waitForResponse(res=>new URL(res.url()).pathname.endsWith('/nico/'+paths[i])&&res.request().method()==='GET');
    await page.locator(i?'#next-stage':'#run').click();
    const response=await result;
    assert.equal(response.status(),200);
    if(i===1)assert.equal(new URL(response.url()).searchParams.get('pageSize'),'100');
    await page.waitForFunction(text=>document.querySelector('#guided-http-status')?.textContent.includes(text),i?'HTTP 200':`${count} of ${count} hosts declared`);
    assert.equal(await page.locator('[data-step].active').innerText(),`✓ ${i+1}. ${label}`);
    assert.equal(await page.locator('.host-onboarding-stage[aria-pressed="true"] > text').textContent(),label);
    if(i===1)assert.ok((await page.locator('#validation').innerText()).includes(identity.address));
    if(i===3&&host===1){
     let count=0;
     const refreshed=page.waitForResponse(res=>new URL(res.url()).pathname.endsWith('/status-history')&&++count===2);
     await page.locator('#watch-history').click();
     await refreshed;
     await page.locator('#watch-history').click();
    }
   }
   await page.locator('#next-stage').click();
   await page.getByRole('button',{name:'Confirm DELETE requests'}).waitFor();
   const ids=await page.getByRole('table',{name:'Expected machine IDs'}).locator('td code').allTextContents();
   assert.equal(ids.length,count);
   assert.ok(ids.includes(identity.expected));
   const requests=await page.locator('#undeclare-requests pre').textContent();
   assert.ok(requests.includes('/expected-machine/'+identity.expected));
   await page.getByRole('button',{name:'Skip to next lesson'}).click();
   await page.waitForURL('**/#dpu');
  }
  // A fresh undeclared host must show the declaration payload and wait for learner input.
  await page.route('**/nico/expected-machine?*',route=>route.fulfill({json:[]}));
  await page.goto(base+'#host?part=host-expected');
  await page.reload();
  await page.locator('#body').waitFor();
  assert.match(await page.locator('.method').innerText(),/^POST/);
  const payloads=JSON.parse(await page.locator('#body').inputValue());
  assert.equal(payloads.length,await page.evaluate(()=>DSX_WORKSHOP_CONFIG.fixtureInventory['expected-machine'].length));
  assert.ok(payloads.every(payload=>payload.isDpfEnabled));
  const useDefaults=await page.evaluate(()=>DSX_WORKSHOP_CONFIG.simulatorBMCDefaults===true);
  const username=page.getByLabel('BMC username',{exact:true}),password=page.getByLabel('BMC password',{exact:true});
  if(useDefaults){
   assert.equal(await username.count(),0);
   assert.equal(await password.count(),0);
  }else{
   await username.fill('demo-user');
   await password.fill('demo-password');
  }
  const visibility=page.getByRole('checkbox',{name:'Show BMC password'});
  await visibility.check();
  assert.ok(JSON.parse(await page.locator('#body').inputValue()).every(payload=>
   payload.defaultBmcUsername===(useDefaults?'root':'demo-user')&&payload.defaultBmcPassword===(useDefaults?'0penBmc':'demo-password')));
  await visibility.uncheck();
  assert.ok(JSON.parse(await page.locator('#body').inputValue()).every(payload=>payload.defaultBmcPassword==='[hidden]'));
  await page.locator('[data-step="2"]').click();await page.locator('[data-step="1"]').click();
  assert.deepEqual(writes,[]);assert.deepEqual(errors,[]);
  console.log('PASS: all six stages for all 18 NVL72 hosts, BMC discovery, ingestion refresh, DELETE preview, skip, and fresh declaration preview.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exitCode=1;});
