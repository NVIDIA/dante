// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
// Read-only acceptance against an instructor-configured live workshop.
'use strict';
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||'http://127.0.0.1:8958/dsx-workshop/';
const bindings=JSON.parse(fs.readFileSync(process.env.WORKSHOP_LIVE_READ_BINDINGS,'utf8'));
(async()=>{const browser=await chromium.launch({headless:true});try{
 const page=await browser.newPage(),requests=[],errors=[],reads=[];
 page.on('pageerror',e=>errors.push(e.message));
 page.on('request',r=>{if(r.url().includes('/proxy/'))requests.push({url:r.url(),method:r.method()});});
 await page.addInitScript(()=>{
  sessionStorage.setItem('dante-workshop-transport','simulation');
 });
 // Preview edited static assets through the existing proxy before rebuilding DSX.
 if(process.env.WORKSHOP_SOURCE_PREVIEW==='1')await page.route(base+'**',async route=>{
  const name=new URL(route.request().url()).pathname.slice(new URL(base).pathname.length)||'index.html';
  if(name==='config.js')return route.continue();
  const file=path.resolve(__dirname,'..',name);
  if(!file.startsWith(path.resolve(__dirname,'..')+path.sep)||!fs.existsSync(file))return route.continue();
  return route.fulfill({path:file});
 });
 await page.goto(base);await page.evaluate(()=>WorkshopApi.ready);
 assert.equal(await page.evaluate(()=>WorkshopApi.isLive()),true);
 const scope=await page.evaluate(()=>({org:WorkshopApi.binding('org'),siteId:WorkshopApi.binding('siteId'),
  rackId:WorkshopApi.binding('rackId'),tenantId:WorkshopApi.binding('tenantId'),key:WorkshopApi.storageScope()}));
 for(const field of ['org','siteId','rackId','tenantId'])assert.equal(scope[field],bindings[field],field+' differs from the live workshop');
 await page.evaluate(({key,bindings})=>localStorage.setItem('dante-workshop-resources:v1:'+key,JSON.stringify(bindings)),{key:scope.key,bindings});
 await page.reload();await page.evaluate(()=>WorkshopApi.ready);
 for(const field of ['instanceId','vpcId'])assert.equal(await page.evaluate(name=>WorkshopApi.binding(name),field),bindings[field]);
 assert.equal(await page.evaluate(()=>typeof window.SimulatedApi),'undefined');
 assert.deepEqual(await page.evaluate(()=>WorkshopApi.errors),[]);
 const lessons=await page.evaluate(()=>LESSONS.map(l=>({id:l.id,day:l.day,count:l.activities?.length||0})));
 assert.deepEqual([...new Set(lessons.map(l=>l.day))],[0,1]);
 for(const l of lessons){
  await page.goto(base+'#'+l.id);
  assert.equal(await page.locator('#workshop-transport').count(),0);
  assert.equal(await page.locator('#simulation-reset:visible').count(),0);
  assert.equal(await page.getByRole('button',{name:/Simulate request|Simulate read|Reset simulated lab/}).count(),0);
 }
 // A failed live read must remain an error, never a fabricated successful result.
 await page.goto(base+'#capacity?part=platform-provider');
 await page.locator('#run').waitFor();
 await page.locator('#run').click();
 await page.waitForFunction(()=>document.querySelector('#guided-http-status')?.textContent.includes('HTTP 200'));
 reads.push({lesson:'capacity',operation:'get-current-infrastructure-provider',status:200});
 await page.route('**/proxy/**',route=>route.abort('failed'));
 await page.locator('#run').click();
 await page.waitForFunction(()=>document.querySelector('#guided-http-status')?.textContent==='Request failed');
 assert.ok(requests.every(r=>r.method==='GET'));
 assert.deepEqual(errors,[]);
 const report={lessons:lessons.length,reads,legacySimulationPreferenceIgnored:true,simulatorLoaded:false,failedReadSurfaced:true,errors};
 if(process.env.WORKSHOP_LIVE_READ_REPORT)fs.writeFileSync(process.env.WORKSHOP_LIVE_READ_REPORT,JSON.stringify(report,null,2));
 console.log(`PASS: live-only course; ${lessons.length} lessons, no simulator or mode selector, network failures remain errors.`);
}finally{await browser.close();}})().catch(e=>{console.error(e);process.exit(1);});
