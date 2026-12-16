// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
'use strict';
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict'),fs=require('node:fs');
const base=process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/';
(async()=>{const browser=await chromium.launch({headless:true});try{
 const page=await browser.newPage({viewport:{width:1500,height:1050}}),errors=[],external=[],apiRequests=[];
 page.on('pageerror',e=>errors.push(e.message));page.on('request',r=>{if(new URL(r.url()).origin!==new URL(base).origin)external.push(r.url());if(r.url().includes('/proxy/'))apiRequests.push(r.method());});
 await page.context().grantPermissions(['clipboard-read','clipboard-write']);
 await page.goto(base+'#overview');await page.evaluate(()=>WorkshopApi.ready);await page.locator('#lessons a[href="#capstone"]').waitFor();const original=await page.evaluate(()=>typeof window.SimulatedApi);
 const lessons=await page.evaluate(()=>window.LESSONS.filter(l=>l.day===2).map(l=>({id:l.id,count:l.activities.length})));
 if(!lessons.length){
  assert.equal(await page.locator('#lessons [data-day="2"]').count(),0);
  await page.goto(base+'#tenant-reachability');
  await page.getByRole('heading',{name:'AI Factory Workshop',exact:true}).waitFor();
  assert.equal(await page.locator('.day2-stage').count(),0);
  console.log('PASS: archived topology lessons are hidden.');return;
 }
 assert.equal(lessons.length,5);assert.equal(await page.locator('#lessons [data-day="2"] a').count(),5);
 assert.match(await page.locator('[data-day="2"] h3').innerText(),/Operate & Extend/);
 for(const [i,l] of lessons.entries()){
  await page.goto(base+'#'+l.id);await page.locator('.day2-stage').first().waitFor();
  assert.equal(await page.locator('.day2-stage').count(),4);assert.equal(await page.locator('#agent-launch a[download]').count(),1);
  assert.equal(await page.locator('.day2-rack-context').evaluate(d=>d.open),false);
  const paths=await page.locator('.day2-links').innerHTML();
  for(let index=0;index<l.count;index++){
   await page.locator(`[data-day2-stage="${index}"]`).click();assert.equal((await page.locator('.lesson-selected-title .component-number').innerText()).trim(),String(index+1));
   assert.equal(await page.locator('.day2-links').innerHTML(),paths,'selection preserves paths');
   assert.equal(await page.locator('.linux-routing-map').getAttribute('data-route-scene'),l.id==='tenant-reachability'&&index!==2?'east-west':'customer-network');
   const flow=['routed-management','service-routes'].includes(l.id)?'discovery':l.id==='admin-fabric'?'provisioning':'tenant';
   assert.equal(await page.locator('.linux-routing-map').getAttribute('data-network-flow'),flow);
   assert.match(await page.locator('.linux-routing-map').innerText(),/Existing ToR|NVL72/);
   if(i===0&&index===0){const commandText=await page.locator('.day2-config').innerText();await page.locator('#day2-copy').click();assert.equal(await page.evaluate(()=>navigator.clipboard.readText()),commandText);assert.equal(await page.locator('#day2-copy').innerText(),'Copied');}
   if(await page.locator('#day2-read').count()){
    await page.locator('.day2-api>summary').click();assert.equal(await page.locator('#day2-read').innerText(),'Send live request');assert.equal(await page.locator('.day2-read-status').innerText(),'Not sent');
   }
   if(l.id==='topology-change'&&index===1){assert.match(await page.locator('.version-gated').innerText(),/unavailable/);assert.equal(await page.locator('#day2-read').count(),0);assert.match(await page.locator('.day2-config').innerText(),/release-inactive-vni/);}
   assert.equal(await page.locator('#day2-reviewed,#day2-export,.day2-review-note').count(),0);
   if(index<l.count-1){await page.locator('#day2-next').click();assert.equal((await page.locator('.lesson-selected-title .component-number').innerText()).trim(),String(index+2));}
  }
  assert.equal(await page.locator('#progress-text').innerText(),'0 / 17 steps complete');
  await page.locator('.day2-rack-context>summary').click();
  await page.locator('[data-topology-node="tor"]').click();assert.equal((await page.locator('.lesson-selected-title .component-number').innerText()).trim(),'6');assert.equal(await page.locator('.day2-links').innerHTML(),paths);
  await page.locator('[data-topology-node="host2"]').focus();await page.keyboard.press('Enter');assert.match(await page.locator('.lesson-selected-title').innerText(),/Host 2/);
  assert.match(await page.locator('[data-topology-node="services"]').textContent(),/Ethernet NIC to rack ToR/);
  assert.equal(await page.locator('[data-topology-node^="host"]').count(),3);
  assert.equal(await page.locator('#day2-backend').count(),0);
  assert.match(await page.locator('.day2-capability').innerText(),/customer-provided network|Newer API/);
  assert.doesNotMatch(await page.locator('#content').innerText(),/vmctl|stratum\s*sim/i);
  assert.equal(await page.locator('.day2-advanced').evaluate(d=>d.open),false);
  assert.equal(await page.locator('.day2-linux-setup').isVisible(),false,'Linux setup is advanced only');
  assert.doesNotMatch(await page.locator('.day2-config').innerText(),/generated\/|project\.py|GNS3/i,'main actions have no external kit prerequisites');
  assert.doesNotMatch(await page.locator('.linux-routing-map').innerText(),/GNS3|Linux gateway/);
  const mainText=await page.locator('#content').innerText();
  assert.doesNotMatch(mainText,/Start the prepared|Start.*GNS3|Download.*network kit/);
  assert.equal(await page.locator('.day2-workbench a[download]').count(),0,'no external appliance download');
  await page.locator('.day2-advanced>summary').click();
  await page.locator('.day2-linux-setup>summary').click();assert.match(await page.locator('.day2-linux-setup').innerText(),/ip netns add|iproute2/);
  const linuxDownloadPromise=page.waitForEvent('download');await page.locator('#day2-linux-download').click();const linuxDownload=await linuxDownloadPromise;const linuxText=fs.readFileSync(await linuxDownload.path(),'utf8');assert.match(linuxText,/ip_forward=1/);assert.doesNotMatch(linuxText,/vmctl|stratum/i);
  await page.locator('.day2-linux-setup>summary').click();
  await page.locator('.day2-advanced>summary').click();
  if(l.id==='tenant-reachability'){
   const exercise=page.locator('.day2-east-west a');
   assert.equal(await exercise.getAttribute('href'),'assets/guides/east-west.html');
   const guide=await browser.newPage();await guide.goto(base+await exercise.getAttribute('href'));
   assert.match(await guide.locator('h1').innerText(),/Connect two hosts/);
   assert.match(await guide.locator('main').innerText(),/workshop-ew-block/);
   for(const width of [1500,390]){await guide.setViewportSize({width,height:1050});assert.ok(await guide.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'exercise guide fits viewport');}
   await guide.close();
   const matrix=await page.locator('.day2-matrix').innerText();
   assert.match(matrix,/same VPC\s+Allow only with matching VPC attachments and NSG rules/);
   assert.match(matrix,/Same tenant, different VPCs\s+Deny unless explicitly peered or routed/);
   await page.locator('#day2-policy').selectOption('external');assert.match(await page.locator('.day2-matrix tbody tr').last().innerText(),/Allow only/);
   const before=await page.evaluate(()=>typeof window.SimulatedApi);
   await page.locator('#day2-policy').selectOption('services');assert.match(await page.locator('.day2-matrix tbody tr').last().innerText(),/Deny/);
   assert.equal(await page.evaluate(()=>typeof window.SimulatedApi),before);
  }
  await page.locator('#workbench-expand').click();assert.equal(await page.locator('#workbench-dialog').evaluate(d=>d.open),true);assert.equal(await page.locator('#workbench-dialog .day2-workbench').count(),1);await page.keyboard.press('Escape');assert.equal(await page.locator('.inspector-scroll .day2-workbench').count(),1);
  for(const width of [1500,1000,390]){
   await page.setViewportSize({width,height:1050});assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),`${l.id} ${width} no horizontal overflow`);
   const b=await page.locator('.day2-surface svg').boundingBox();assert.ok(b.width>200);
  }
  await page.setViewportSize({width:1500,height:1050});
 }
 await page.reload();await page.evaluate(()=>WorkshopApi.ready);await page.locator('.day2-stage').first().waitFor();assert.equal(await page.locator('#progress-text').innerText(),'0 / 17 steps complete');
 await page.locator('#theme-toggle').click();await page.goto(base+'#admin-fabric');await page.screenshot({path:'/private/tmp/dsx-day2-authoring/day2-dark.png',fullPage:true});
 await page.locator('#theme-toggle').click();await page.goto(base+'#routed-management');await page.screenshot({path:'/private/tmp/dsx-day2-authoring/day2-light.png',fullPage:true});
 await page.setViewportSize({width:390,height:844});await page.goto(base+'#tenant-reachability');await page.screenshot({path:'/private/tmp/dsx-day2-authoring/day2-mobile.png',fullPage:true});
 assert.equal(await page.evaluate(()=>typeof window.SimulatedApi),original,'navigation/GET/policy changes leave lab state unchanged');
 assert.deepEqual(errors,[]);assert.deepEqual(external,[]);assert.ok(apiRequests.every(method=>method==='GET'));console.log('PASS: five Day 2 steps, 20 workflow actions, customer-network topology walkthrough and optional advanced references, live read controls, release gates, fixed diagram paths, management Ethernet NIC, command maps, simplified navigation, unchanged progress, full screen and responsive themes; no mutation requests.');
}finally{await browser.close();}})().catch(e=>{console.error(e);process.exit(1)});
