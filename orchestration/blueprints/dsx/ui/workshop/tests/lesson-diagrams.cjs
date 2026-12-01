// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{const browser=await chromium.launch({headless:true});try{
const page=await browser.newPage({viewport:{width:1440,height:1100}}),errors=[];page.on('pageerror',e=>errors.push(e.message));
await page.goto(base+'?theme=light#overview');await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();await page.getByRole('link',{name:'Explore Host 2 DPU Out Of Band (OOB) management port',exact:true}).click();
assert.equal(new URL(page.url()).hash,'#dpu?part=dpu-oob&host=2');assert.match(await page.locator('.lesson-visual-context').innerText(),/Host 2/);assert.equal(await page.locator('.lesson-selected-name').innerText(),'RJ45 Out Of Band (OOB)');
await page.locator('[data-lesson-part="p1"]').click();assert.equal(await page.locator('.lesson-selected-name').innerText(),'Port1 data port');assert.equal(await page.getByRole('tab').count(),0);assert.equal(await page.locator('.lesson-selected-name').innerText(),'Port1 data port');
await page.reload();assert.equal(await page.locator('.lesson-selected-name').innerText(),'RJ45 Out Of Band (OOB)');await page.screenshot({path:require('node:path').join(require('node:os').tmpdir(),'preview-lesson-dpu.png'),fullPage:true});
await page.goto(base+'#overview');await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();await page.getByRole('link',{name:'Explore Host 3 BMC',exact:true}).click();assert.equal(await page.locator('.lesson-selected-name').innerText(),'Host BMC');assert.match(await page.locator('.lesson-visual-context').innerText(),/Host 3/);await page.screenshot({path:require('node:path').join(require('node:os').tmpdir(),'preview-lesson-host.png'),fullPage:true});
const lessons=await page.evaluate(()=>window.LESSONS.map(({id,day,liveRack,title})=>({id,day,liveRack,title})));
for(const {id,liveRack,day} of lessons){
 await page.goto(base+'#'+id);
 if(liveRack){
  await page.locator('#live-rack').waitFor();
  continue;
 }
 assert.equal(await page.getByRole('button',{name:'Lesson workflow',exact:true}).getAttribute('aria-pressed'),'true',id);
 assert.ok(await page.locator('#lesson-component-diagram').isVisible(),id);
 assert.ok(!await page.locator('#live-rack').isVisible(),id);
 if(day===0) assert.equal(await page.locator('.cloud-explorer').count(),0,id);
}
const ids=lessons.filter(l=>l.day===0&&!l.liveRack).map(l=>l.id);
for(const id of ids){await page.goto(base+'#'+id);await page.locator('.lesson-visual-surface svg').waitFor();const parts=await page.locator('[data-lesson-part]').evaluateAll(es=>es.map(e=>e.dataset.lessonPart));for(const part of parts){await page.locator(`[data-lesson-part="${part}"]`).click();assert.equal(await page.locator(`[data-lesson-part="${part}"]`).getAttribute('aria-pressed'),'true');assert.ok((await page.locator('.lesson-selected-description').innerText()).length>20);assert.equal(await page.locator('.lesson-visual-surface svg').getAttribute('data-focused-part'),part);}
assert.equal(await page.getByRole('tab').count(),0);assert.ok(await page.locator('.lesson-inspector').isVisible());}
await page.goto(base+'#host?host=2&part=host-bmc');await page.locator('.lesson-visual > summary').click();assert.ok(!(await page.locator('.lesson-visual').evaluate(el=>el.open)));await page.locator('.lesson-visual > summary').click();await page.locator('.lesson-visual-surface svg').waitFor({state:'visible'});
await page.getByRole('button',{name:'Switch to dark background'}).click();
for(const width of [1000,390,320]){await page.setViewportSize({width,height:1050});for(const {id,title} of lessons){await page.goto(base+'#'+id);await page.getByRole('heading',{name:title,level:1,exact:true}).waitFor();assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),id+' fits '+width);}}
assert.deepEqual(errors,[]);console.log('PASS: workflow defaults across the course, Day 0 step diagrams and component controls, selected host/port deep links, refresh, related API navigation, collapse persistence, dark theme and 1000/390/320px layouts.');
}finally{await browser.close();}})().catch(e=>{console.error(e);process.exit(1)});
