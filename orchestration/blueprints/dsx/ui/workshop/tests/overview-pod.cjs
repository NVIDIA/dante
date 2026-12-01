// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const assert=require('node:assert/strict');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const base=process.env.CURRICULUM_URL||'http://127.0.0.1:8795/dsx-workshop/';
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1100}}),errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  await page.goto(base+'?theme=light#overview');
  await page.locator('.pod-expansion-lines line').first().waitFor();
  assert.equal(await page.locator('.hw-rack [data-host-chassis]').count(),3);
  assert.equal(await page.locator('[data-pod-course-rack]').count(),1);
  assert.equal(await page.locator('.hw-rack [data-component-number]').count(),0);
  assert.equal(await page.locator('.overview-rack>.bmc-primer:visible').count(),0);
  assert.equal(await page.locator('.overview-rack>.hw-caption:visible').count(),0);
  assert.equal(await page.locator('[data-pod-course-rack] [data-management-host]').count(),1);
  assert.match(await page.locator('.hw-rack [data-hw-part="services"]').textContent(),/DSX OS Services.*Ethernet NIC/);
  await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();
  assert.equal(await page.locator('.hw-detail-rack [data-management-host]').count(),1);
  assert.equal(await page.locator('.hw-detail-rack [data-tor-port]').count(),0);
  await page.keyboard.press('Escape');
  await page.locator('.hw-rack a[data-hw-part="services"]').click();
  assert.equal(new URL(page.url()).hash,'#setup?part=services');
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'DSX OS Services');
  await page.goto(base+'#overview');
  // Both magnification lines end on the selected miniature, after resize as well.
  for(const width of [1720,1440,1200]){
   await page.setViewportSize({width,height:1100});
   await page.waitForFunction(()=>{
    const root=document.querySelector('.overview-pod-layout'),box=root.getBoundingClientRect(),mini=root.querySelector('[data-pod-course-rack] svg').getBoundingClientRect(),frame=root.querySelector('.hw-rack [data-rack-frame]').getBoundingClientRect(),lines=[...root.querySelectorAll('.pod-expansion-lines line')];
    return lines.length===2&&lines.every((l,i)=>Math.abs(+l.getAttribute('x1')-(frame.right-box.left))<1&&Math.abs(+l.getAttribute('x2')-(mini.left-box.left))<1&&Math.abs(+l.getAttribute('y1')-((i?frame.bottom:frame.top)-box.top))<1&&Math.abs(+l.getAttribute('y2')-((i?mini.bottom:mini.top)-box.top))<1);
   });
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),`desktop fits ${width}`);
   const layout=await page.evaluate(()=>{
    const rack=document.querySelector('.overview-rack').getBoundingClientRect(),intro=document.querySelector('.overview-intro').getBoundingClientRect(),pod=document.querySelector('.overview-pod').getBoundingClientRect();
    return {rackOnLeft:rack.right<intro.left&&rack.right<pod.left,introAbovePod:intro.bottom<=pod.top+1,sameRightColumn:Math.abs(intro.left-pod.left)<1};
   });
   assert.ok(layout.rackOnLeft,'rack stays in the left column');
   assert.ok(layout.introAbovePod,'introduction stays above the Pod');
   assert.ok(layout.sameRightColumn,'introduction and Pod share the right column');

  }
  await page.locator('[data-pod-course-rack]').focus();await page.keyboard.press('Enter');
  assert.equal(new URL(page.url()).hash,'#rack?part=rack');
  await page.goto(base+'#overview');
  await page.getByRole('link',{name:'Explore Host 2 BlueField DPU',exact:true}).click();
  assert.match(new URL(page.url()).hash,/^#dpu\?.*host=2/);
  await page.goto(base+'#overview');
  await page.getByRole('link',{name:'Begin the workshop.',exact:true}).click();
  assert.equal(new URL(page.url()).hash,'#access-instances');
  for(const theme of ['light','dark'])for(const width of [1024,800,390,320]){
   await page.setViewportSize({width,height:1100});await page.goto(base+`?theme=${theme}#overview`);
   await page.locator('.hw-rack svg').waitFor();
   assert.equal(await page.locator('.pod-expansion-lines:visible').count(),0,'stacked view omits misleading expansion lines');
   assert.equal(await page.locator('.hw-rack [data-management-host]').count(),1);
   assert.equal(await page.locator('.hw-rack [data-tor-port]').count(),0);
   assert.ok(await page.locator('.overview-rack').isVisible());
   assert.ok(await page.locator('[data-pod-course-rack]').isVisible());
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),`${theme} fits ${width}`);
  }
  assert.deepEqual(errors,[]);
  console.log('PASS: Pod-to-rack expansion anchors survive resize; component/keyboard/Begin links work; clean Overview and stacked light/dark layouts fit 320–1720px.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
