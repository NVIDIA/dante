// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/';
(async()=>{
 const browser=await chromium.launch();
 try{
  const page=await browser.newPage(),errors=[];
  page.on('pageerror',error=>errors.push(error.message));
  await page.goto(base+'assets/guides/workshop-address-plan.html');
  const rows=await page.locator('#endpoints tr').allTextContents();
  const authored=await page.evaluate(()=>NVL72.hosts.flatMap(tray=>tray.dpus.map(dpu=>
   [tray.label,tray.bmc.ip,dpu.name,dpu.bmc.ip,dpu.host.ip,dpu['host-pf'].ip].join(''))));
  assert.equal(rows.length,36);
  assert.deepEqual(rows,authored);
  await page.goto(base+'#dpu?layer=hardware&host=18&part=dpu-oob');
  const key=page.locator('.lesson-network-key');
  await key.waitFor();
  assert.equal(await key.locator('button').count(),5);
  assert.match(await key.innerText(),/Read discovered BMC/);
  for(const part of ['p0','p1','pcie']){
   const button=key.locator('[data-network-select="'+part+'"]');
   await button.focus();await page.keyboard.press('Enter');
   assert.equal(await button.getAttribute('aria-pressed'),'true');
   assert.equal(await page.locator('.lesson-visual-surface svg').getAttribute('data-focused-part'),part);
  }
  for(const width of [1000,390,320]){
   await page.setViewportSize({width,height:1050});
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'DPU port key fits '+width);
  }
  assert.deepEqual(errors,[]);
  console.log('PASS: 36 BlueField address rows match equipment and the live DPU port key supports keyboard selection.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exitCode=1;});
