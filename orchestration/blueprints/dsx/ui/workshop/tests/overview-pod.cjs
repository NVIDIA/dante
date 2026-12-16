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
  for(const [width,theme] of [[1440,'light'],[1200,'dark'],[800,'light'],[390,'dark'],[320,'light']]){
   await page.setViewportSize({width,height:1100});
   await page.goto(base+`?theme=${theme}#overview`);
   const diagram=page.locator('.overview-rack img');
   await diagram.evaluate(img=>img.decode());
   assert.deepEqual(await diagram.evaluate(img=>[img.naturalWidth,img.naturalHeight]),[724,964]);
   const racks=page.locator('.overview-pod .pod-rack');
   assert.equal(await racks.count(),8);
   assert.equal(await page.locator('.overview-rack-title').innerText(),'NVIDIA GB200/GB300 NVL72 Rack');
   const connectors=page.locator('.pod-expansion-lines line');
   assert.equal(await connectors.count(),2);
   assert.equal(await connectors.first().isVisible(),width>1050);
   if(width>1050){
    const mini=await racks.first().locator('svg').boundingBox(),rack=await diagram.boundingBox();
    const endpoints=await connectors.evaluateAll(lines=>lines.map(line=>{
     const b=line.ownerSVGElement.getBoundingClientRect();
     return ['x1','y1','x2','y2'].map((k,i)=>Number(line.getAttribute(k))+(i%2?b.y:b.x));
    }));
    for(const [i,[x1,y1,x2,y2]] of endpoints.entries()){
     assert.ok(Math.abs(x1-mini.x-mini.width*.06)<1 && Math.abs(y1-mini.y-mini.height*[7,282][i]/290)<1);
     assert.ok(Math.abs(x2-rack.x-rack.width*692/724)<1 && Math.abs(y2-rack.y-rack.height*[242,934][i]/964)<1);
    }
   }
   const shapes=await racks.locator('svg').evaluateAll(items=>items.map(svg=>svg.outerHTML.replace(/rack-\d+/g,'rack')));
   assert.equal(new Set(shapes).size,1,'all Pod racks use the same artwork');
   const diagrams=page.locator('.overview-rack, .overview-pod');
   assert.equal(await diagrams.locator('a,button,[tabindex],[role="button"]').count(),0);
   assert.doesNotMatch((await diagrams.allTextContents()).join(' '),/container cutaway|side wall cut away|rack 01, expanded|inspect bluefield interfaces/i);
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),`page fits ${width}px`);
   if(width>1050)assert.ok((await diagram.boundingBox()).x<(await racks.first().boundingBox()).x);
  }
  await page.getByRole('link',{name:'Begin the workshop.',exact:true}).click();
  assert.equal(new URL(page.url()).hash,'#access-instances');
  assert.deepEqual(errors,[]);
  console.log('PASS: static overview, matching racks, responsive layout and workshop entry.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
