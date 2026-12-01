// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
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
   assert.ok(await page.locator('.hw-chassis-face,.bf-card').count());
  }
  await page.goto(base+'?theme=light#overview');await page.locator('.hw-rack svg').waitFor();await materials();
  assert.equal(await page.locator('.hw-rack [data-component-number]').count(),0);
  assert.equal(await page.locator('.hw-rack [data-host-chassis]').count(),3);
  assert.equal(await page.locator('.lesson-ip-assignment').count(),0);
  await page.locator('.hw-rack').screenshot({path:'/private/tmp/dsx-gold-overview-light.png'});
  await page.getByRole('button',{name:'Inspect BlueField interfaces'}).click();await materials();await page.keyboard.press('Escape');
  for(const [hash,words]of [
   ['#host?host=2&part=host-bmc',/DHCP lease.*192\.168\.50\.0\/24/s],
   ['#host?host=3&part=host-discovery-os',/reserves 192\.168\.49\.7\/24/],
   ['#dpu?host=2&part=dpu-oob',/own MAC and DHCP lease/],
   ['#dpu?host=2&part=p0',/HBN.*IPv6 link-local/s],
   ['#setup?part=ethernet',/\/32 means one address.*10\.125\.0\.1\/30/s],
   ['#network?layer=cloud&part=addresses',/ipAddresses and macAddress/],
   ['#capacity?part=ipblock',/provider owns a source IP Block/i]
  ]){
   await page.goto(base+hash);await page.locator('.lesson-ip-assignment').waitFor();assert.match(await page.locator('.lesson-ip-assignment').innerText(),words);
   assert.equal(await page.locator('.inspector-more .lesson-ip-assignment').count(),0,'assignment explanation is visible above the workbench');
  }
  for(const theme of ['light','dark']){
   await page.evaluate(t=>document.documentElement.dataset.theme=t,theme);
   for(const id of ['setup','host','dpu','switch','power','rack']){
    await page.goto(base+'#'+id+'?layer=hardware');await page.locator('.lesson-visual-surface svg').waitFor();await materials();
    const badLabels=await page.locator('svg .on-gold').evaluateAll(es=>es.filter(e=>getComputedStyle(e).fill!=='rgb(40, 33, 19)').map(e=>e.textContent));assert.deepEqual(badLabels,[]);
   }
   await page.goto(base+'#setup?part=ethernet');await page.locator('.lesson-visual-surface').screenshot({path:`/private/tmp/dsx-gold-rack-${theme}.png`});
   await page.goto(base+'#host?host=2&part=host-bmc');await page.locator('.lesson-visual-surface').screenshot({path:`/private/tmp/dsx-gold-host-${theme}.png`});
   await page.locator('.lesson-ip-assignment').screenshot({path:`/private/tmp/dsx-ip-explanation-${theme}.png`});
  }
  for(const width of [390,320]){
   await page.setViewportSize({width,height:1000});
   for(const id of ['overview','host?part=host-bmc','dpu?part=dpu-oob','setup?part=ethernet']){await page.goto(base+'#'+id);await page.locator('#content svg').first().waitFor();assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),id+' fits '+width);}
  }
  assert.deepEqual(errors,[]);
  console.log('PASS: gold materials resolve per SVG, three clickable hosts, unnumbered overview, always-visible assignment explanations, exact host reservation context, physical-only styling, readable labels in both themes, and mobile fit.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
