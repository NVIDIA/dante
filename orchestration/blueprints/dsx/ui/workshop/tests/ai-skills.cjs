// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict'),fs=require('node:fs/promises'),os=require('node:os'),path=require('node:path');
(async()=>{
 const browser=await chromium.launch({headless:true});let page=await browser.newPage({viewport:{width:1500,height:1000}});const errors=[],external=[];
 const temp=await fs.mkdtemp(path.join(os.tmpdir(),'dsx-skill-downloads-'));
 try{
  function watch(){page.on('pageerror',error=>errors.push(error.message));page.on('request',request=>{const url=new URL(request.url()),base=new URL(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');const rackRead=request.method()==='GET'&&(url.pathname==='/api/workshop/containers'||url.pathname.startsWith('/proxy/nico-rest/'));if(url.origin!==base.origin||(!url.pathname.startsWith(base.pathname)&&!rackRead))external.push(request.url());});}
  watch();
  await page.goto(((process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/')+'#access-instances'));
  const lessons=await page.evaluate(()=>window.LESSONS.map(l=>({id:l.id,title:l.title})));
  const progress=await page.locator('#percent').innerText();
  for(const lesson of lessons){
   // Fresh browser contexts avoid Chromium throttling a burst of >10 automatic downloads.
   await page.close();page=await browser.newPage({viewport:{width:1500,height:1000}});watch();
   await page.goto(((process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/')+'#')+lesson.id);
   const info=await page.evaluate(id=>window.AI_SKILLS[id],lesson.id),button=page.getByRole('link',{name:'Download AI skill for '+lesson.title,exact:true});
   await button.waitFor({state:'visible'});
   assert.equal(await button.getAttribute('href'),info.path);
   const downloadPromise=page.waitForEvent('download');await button.click();const download=await downloadPromise;
   assert.equal(download.suggestedFilename(),path.basename(info.path));
   const target=path.join(temp,download.suggestedFilename());await download.saveAs(target);
   const saved=await fs.readFile(target),source=await fs.readFile(info.path);assert.ok(saved.equals(source));assert.equal(saved.length,info.bytes);
   assert.equal(await page.locator('#percent').innerText(),progress,'Download does not mark the step complete');
  }
  for(const width of [1500,1000,390,320]){
   await page.setViewportSize({width,height:1000});
   for(const id of ['access-instances','dpu','foundation','capstone']){
    await page.goto(((process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/')+'#')+id);
    await page.locator('.skill-download').waitFor();
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),`${id}: overflow at ${width}`);
   }
  }
  await page.setViewportSize({width:1500,height:1000});await page.goto(((process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/')+'#access-instances'));
  await page.screenshot({path:'assets/preview-ai-skills.png',fullPage:true});
  await page.locator('#theme-toggle').click();assert.ok(await page.locator('.skill-download').isVisible());
  assert.deepEqual(errors,[]);assert.deepEqual(external,[]);
  console.log('PASS: all course AI skill buttons download the correct ZIP; progress unchanged; responsive layouts, dark theme and no external requests.');
 }finally{await browser.close();await fs.rm(temp,{recursive:true,force:true});}
})().catch(error=>{console.error(error);process.exit(1)});
