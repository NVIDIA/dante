// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const mountHardwareFixture=require('./mount-hardware-fixture.cjs');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1500,height:1100}}),errors=[];page.on('pageerror',e=>errors.push(e.message));
  async function materials(){
   const invalid=await page.locator('svg').evaluateAll(images=>images.flatMap(svg=>[...svg.querySelectorAll('[fill]')].filter(el=>{const match=el.getAttribute('fill').match(/^url\(#(.+)\)$/);return match&&!svg.querySelector('[id="'+match[1]+'"]');}).map(el=>el.getAttribute('fill'))));
   assert.deepEqual(invalid,[],'each material resolves inside its SVG');
   assert.ok(await page.locator('.hw-chassis-face,.bf-card,.course-rack-front').count());
  }
  await page.goto(base+'?theme=light#overview');await mountHardwareFixture(page);await page.locator('.hw-rack svg').waitFor();await materials();
  assert.equal(await page.locator('.hw-rack [data-component-number]').count(),0);
  assert.equal(await page.locator('.hw-rack [data-host-chassis]').count(),18);
  assert.equal(await page.locator('.lesson-ip-assignment').count(),0);
  await page.locator('.hw-rack').screenshot({path:'/private/tmp/dsx-gold-overview-light.png'});
  await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();await materials();await page.keyboard.press('Escape');
  await page.goto(base+'#dpu?host=2&part=dpu-oob');
  const portKey=page.getByRole('button',{name:'Inspect DPU OS · Out Of Band network range'});
  await portKey.waitFor();
  await portKey.click();
  assert.match(await page.locator('.lesson-selected-name').innerText(),/Out Of Band/);
  await page.mouse.move(0,0);
  for(const theme of ['light','dark']){
   await page.evaluate(t=>document.documentElement.dataset.theme=t,theme);
   for(const id of ['setup','host','dpu','switch','power','rack']){
    await page.goto(base+'#'+id+'?layer=hardware');await page.locator('.lesson-visual-surface svg').waitFor();await materials();
    // ResizeObserver can replace the SVG. Read labels and styles in one browser evaluation.
    const badLabels=await page.evaluate(()=>[...document.querySelectorAll('.lesson-visual-surface svg .on-gold')].filter(label=>{
     const ink=label.closest('.course-rack-front')?'rgb(41, 43, 35)':'rgb(40, 33, 19)';
     return getComputedStyle(label).fill!==ink;
    }).map(label=>label.textContent));
    assert.deepEqual(badLabels,[],id+' '+theme);

   }
   await page.goto(base+'#setup?part=ethernet');await page.locator('.lesson-visual-surface').screenshot({path:`/private/tmp/dsx-gold-rack-${theme}.png`});
   await page.goto(base+'#host?host=2&part=host-bmc');await page.locator('.lesson-visual-surface').screenshot({path:`/private/tmp/dsx-gold-host-${theme}.png`});
  }
  for(const width of [390,320]){
   await page.setViewportSize({width,height:1000});
   for(const id of ['overview','host?part=host-bmc','dpu?part=dpu-oob','setup?part=ethernet']){await page.goto(base+'#'+id);await page.locator('#content svg').first().waitFor();assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),id+' fits '+width);}
  }
  assert.deepEqual(errors,[]);
  console.log('PASS: gold materials resolve per SVG, 18 clickable hosts, unnumbered overview, selectable DPU management port, physical-only styling, readable labels in both themes, and mobile fit.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
