// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1100}}),errors=[];
  page.on('pageerror',error=>errors.push(error.message));
  await page.goto(base+'#overview');await page.locator('#hardware-explorer svg').waitFor();
  assert.equal(await page.locator('.lesson-network-addresses,.lesson-network-key').count(),0);
  assert.doesNotMatch(await page.locator('#hardware-explorer').innerText(),/192\.168\.50|10\.125/);
  for(const number of [1,2,3]){
   await page.goto(base+`#host?host=${number}&part=host-bmc`);
   const panel=page.locator('.lesson-network-addresses');await panel.waitFor();await panel.locator(':scope>summary').click();
   assert.match(await panel.innerText(),/192\.168\.50\.0\/24/);assert.match(await panel.innerText(),/DHCP-assigned/);
   assert.doesNotMatch(await panel.innerText(),/192\.168\.50\.(11|12|13)/);
   await page.locator('[data-focus-part="host-discovery-os"]').click();
   assert.match(await panel.innerText(),new RegExp('192\\.168\\.49\\.'+(number+4)+'\\/24'));
   assert.equal(await page.locator('#crud-operation').inputValue(),'get-machine-status-history');
  }
  await page.locator('.lesson-visual-surface').screenshot({path:'/private/tmp/dsx-host-networks.png'});
  await page.goto(base+'#dpu?host=2&part=dpu-oob');
  const key=page.locator('.lesson-network-key'),panel=page.locator('.lesson-network-addresses');
  await key.waitFor();await panel.locator(':scope>summary').click();assert.equal(await key.locator('button').count(),5);
  assert.match(await panel.innerText(),/DPU OS/);assert.match(await panel.innerText(),/DPU BMC/);
  const before=await page.locator('#progress-text').innerText();
  for(const part of ['p0','p1']){
   await key.locator(`[data-network-select="${part}"]`).click();
   assert.equal(await page.locator('.lesson-visual-surface svg').getAttribute('data-focused-part'),part);
   assert.equal(await key.locator(`[data-network-select="${part}"]`).getAttribute('aria-pressed'),'true');
   await panel.locator(':scope>summary').click();assert.match(await panel.innerText(),/no fixed IPv4/);assert.match(await panel.innerText(),/10\.120\.0\.240–10\.120\.0\.249/);
   assert.equal(await page.locator('#crud-operation').inputValue(),'get-dpu-machines');
  }
  await key.locator('[data-network-select="pcie"]').focus();await page.keyboard.press('Enter');
  assert.equal(await page.evaluate(()=>document.activeElement.dataset.networkSelect),'pcie');
  await panel.locator(':scope>summary').click();assert.match(await panel.innerText(),/192\.168\.49\.6\/24/);assert.match(await panel.innerText(),/No IP subnet/);
  assert.equal(await page.locator('#progress-text').innerText(),before,'address selection never marks API work complete');
  await page.locator('.lab-network-source>summary').click();
  const links=await panel.locator('a').evaluateAll(es=>es.map(e=>e.href));
  assert.ok(links.every(url=>url.includes('/blob/4e48d322018c7d59f8a0aebbdb6b225b7bac5dd5/')));
  await page.locator('.lesson-visual-surface').screenshot({path:'/private/tmp/dsx-dpu-networks.png'});
  await page.goto(base+'#setup?part=ethernet');await page.locator('.lesson-network-addresses').waitFor();await panel.locator(':scope>summary').click();
  assert.match(await panel.innerText(),/10\.120\.0\.1\/32/);assert.match(await panel.innerText(),/10\.125\.0\.1\/30/);assert.match(await panel.innerText(),/10\.125\.0\.2\/30/);
  await page.locator('.lesson-visual-surface').screenshot({path:'/private/tmp/dsx-rack-networks.png'});
  await page.goto(base+'#switch?part=nvlink');await page.locator('.lesson-visual-surface svg').waitFor();assert.equal(await page.locator('.lesson-network-addresses').count(),0,'no invented NVLink management address');
  await page.goto(base+'#dpu?layer=cloud&host=3&part=p1');await panel.waitFor();await panel.locator(':scope>summary').click();assert.match(await panel.innerText(),/no fixed IPv4/);
  await page.getByRole('button',{name:'Switch to dark background'}).click();
  for(const width of [1000,390,320]){
   await page.setViewportSize({width,height:1050});
   for(const hash of ['#setup?part=ethernet','#host?host=3&part=host-bmc','#dpu?host=2&part=dpu-oob','#switch?part=ethernet','#dpu?layer=cloud&host=3&part=p0']){
    await page.goto(base+hash);await page.locator('.lesson-visual-surface svg').waitFor();
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),hash+' fits '+width);
   }
  }
  await page.goto(base+'#dpu?host=2&part=dpu-oob');await key.waitFor();await key.screenshot({path:'/private/tmp/dsx-network-key-mobile-dark.png'});
  assert.deepEqual(errors,[]);
  console.log('PASS: source-backed ranges, DHCP distinction, three host reservations, ToR roles, clickable/keyboard port labels, matching APIs, unchanged overview/progress, cloud port context, light/dark and responsive layouts.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1)});
