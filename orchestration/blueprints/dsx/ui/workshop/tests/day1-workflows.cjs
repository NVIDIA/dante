// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
const flows={
 foundation:[['platform-provider','get-current-infrastructure-provider'],['platform-tenant','get-current-tenant'],['platform-machines','get-all-machine'],['platform-racks','get-all-rack']],
 capacity:[['capacity-account','get-all-tenant-account'],['capacity-hosts','get-all-machine'],['capacity-type','create-instance-type'],['capacity-associate','create-instance-type-machine-association'],['capacity-allocate','create-allocation'],['capacity-read','get-allocation'],['capacity-addresses','get-all-ipblock']],
 network:[['network-addresses','get-all-ipblock'],['network-policy','create-network-security-group'],['network-vpc','create-vpc'],['network-vpc-state','get-vpc'],['network-create-prefix','create-subnet'],['network-read-prefix','get-subnet']],
 boot:[['boot-templates','get-all-ipxe-template'],['boot-create-os','create-operating-system'],['boot-read-os','get-operating-system'],['boot-public-key','create-ssh-key'],['boot-key-group','create-ssh-key-group'],['boot-read-group','get-ssh-key-group']],
};
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1500,height:1100}}),errors=[],external=[];
  page.setDefaultTimeout(10000);
  page.on('pageerror',error=>errors.push(error.message));
  page.on('request',request=>{if(!request.url().startsWith(base))external.push(request.method()+' '+request.url());});
  const edges=()=>page.locator('.cloud-edge').evaluateAll(items=>items.map(item=>item.outerHTML));
  for(const [lesson,actions]of Object.entries(flows)){
   await page.goto(base+'#'+lesson);
   const fixed=await edges();
   for(const [index,[part,operation]]of actions.entries()){

    const action=page.locator(`.component-workflow-stage[data-lesson-part="${part}"]`);
    await action.click();
    assert.equal(await action.getAttribute('aria-pressed'),'true');
    assert.equal(await action.locator('[data-component-number]').getAttribute('data-component-number'),String(index+1));
    assert.equal(await page.locator('.lesson-selected-title .component-number').innerText(),String(index+1));
    assert.equal(await page.locator('.cloud-selected-owner').innerText(),`Workflow stage ${index+1} / ${actions.length}`);
    assert.ok((await page.locator('.lesson-selected-description').innerText()).length>80);
    assert.ok(await page.locator('.cloud-node.component-workflow-related').count()>0,'the action identifies resources in its tree');
    await action.hover();assert.ok(await action.locator('.component-number-svg text').isVisible());

    assert.equal(await page.locator('#crud-operation').inputValue(),operation);
    assert.deepEqual(await edges(),fixed,'selecting actions and opening requests keeps the tree fixed');
    assert.equal(await page.locator('#progress-text').innerText(),await page.evaluate(()=>`0 / ${window.LESSONS.length} steps complete`));
   }
   // Native link activation retains focus after redrawing the timeline.
   const first=page.locator('.component-workflow-stage').first();
   await first.focus();await page.keyboard.press('Enter');
   assert.equal(await page.evaluate(()=>document.activeElement.dataset.lessonPart),actions[0][0]);
   assert.equal(await page.locator('#crud-operation').inputValue(),actions[0][1]);
   // Resource selection still drives the same inspector after timeline use.

   await page.locator('.inspector-more>summary').click();await page.locator('.cloud-relations [data-cloud-related]').first().click();
   assert.match(await page.locator('.cloud-selected-owner').innerText(),/^Owner/);
   const lastPart=actions.at(-1)[0];
   await page.goto(base+`#${lesson}?layer=cloud&part=${lastPart}&view=api`);
   assert.equal(await page.locator('#crud-operation').inputValue(),actions.at(-1)[1],'timeline deep links open their request');

   await page.locator('.component-workflow-stage').first().click();
   await page.evaluate(()=>document.activeElement.blur());
   await page.locator('.lesson-studio').screenshot({path:`assets/preview-workflow-day1-${lesson}.png`});
  }
  await page.goto(base+'#network?view=api&part=network-create-prefix');
  assert.equal(await page.locator('#cloud-network-model').inputValue(),'ETHERNET_VIRTUALIZER');
  assert.equal(await page.locator('#crud-operation').inputValue(),'create-subnet');
  const networkEdges=await edges();
  await page.locator('#cloud-network-model').selectOption('ETHERNET_VIRTUALIZER');
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'Create subnet');
  assert.equal(await page.locator('#crud-operation').inputValue(),'create-subnet');
  assert.ok(JSON.parse(await page.locator('#crud-body').inputValue()).ipv4BlockId);
  await page.locator('[data-lesson-part="network-read-prefix"]').click();
  assert.equal(await page.locator('#crud-operation').inputValue(),'get-subnet');
  await page.locator('#cloud-network-model').selectOption('FLAT');
  assert.equal(await page.locator('.component-workflow-stage').count(),4);
  assert.equal(await page.locator('[data-lesson-part="prefix"],[data-lesson-part="network-create-prefix"],[data-lesson-part="network-read-prefix"]').count(),0);
  await page.locator('[data-lesson-part="network-vpc-state"]').click();
  assert.equal(await page.locator('#crud-operation').inputValue(),'get-vpc');
  assert.match(await page.locator('.lesson-selected-description').innerText(),/autoNetwork: true/);
  assert.match(await page.locator('.lesson-selected-description').innerText(),/HostInband/);
  await page.locator('[data-lesson-part="network-vpc"]').click();
  assert.equal(JSON.parse(await page.locator('#crud-body').inputValue()).networkVirtualizationType,'FLAT');
  await page.locator('#cloud-network-model').selectOption('FNN');
  assert.equal(await page.locator('.component-workflow-stage').count(),6);
  await page.locator('[data-lesson-part="network-create-prefix"]').click();
  assert.equal(await page.locator('#crud-operation').inputValue(),'create-vpc-prefix');
  await page.locator('#cloud-network-model').selectOption('ETHERNET_VIRTUALIZER');
  assert.deepEqual(await edges(),networkEdges);
  for(const theme of ['light','dark'])for(const width of [1500,1000,390,320]){
   await page.setViewportSize({width,height:1100});
   await page.evaluate(value=>document.documentElement.dataset.theme=value,theme);
   for(const lesson of Object.keys(flows)){
    await page.goto(base+'#'+lesson);
    const geometry=await page.evaluate(()=>{
     const svg=document.querySelector('.lesson-visual-surface svg'),actions=[...svg.querySelectorAll('.component-workflow-stage')];
     return {overflow:document.documentElement.scrollWidth>innerWidth,width:svg.viewBox.baseVal.width,labels:actions.map(action=>{const b=action.querySelector('.hw-label').getBBox();return b.x+b.width;}),gap:svg.querySelector('.cloud-resource-tree').getBoundingClientRect().top-actions.at(-1).getBoundingClientRect().bottom,numbers:[...svg.querySelectorAll('[data-component-number]')].map(el=>Number(el.dataset.componentNumber)),badges:[...document.querySelectorAll('.lesson-inspector .component-number')].map(el=>({part:el.dataset.componentPart,number:el.textContent.trim()})),drawn:Object.fromEntries([...svg.querySelectorAll('[data-component-number]')].map(el=>[el.dataset.componentPart,el.dataset.componentNumber]))};
    });
    assert.equal(geometry.overflow,false,`${lesson} ${theme} fits ${width}px`);
    assert.ok(geometry.gap>12,'the resource tree is separate from the timeline');
    assert.ok(geometry.labels.every(right=>right<=geometry.width-4),'action labels fit the diagram');
    assert.deepEqual(geometry.numbers,geometry.numbers.map((_,index)=>index+1),'numbering restarts at 1 and stays consecutive');
    for(const badge of geometry.badges)assert.equal(geometry.drawn[badge.part],badge.number,'inspector numbers match drawn parts');
   }
  }
  await page.locator('.component-workflow-stage').first().click();
  await page.evaluate(()=>document.activeElement.blur());
  await page.locator('.lesson-studio').screenshot({path:'assets/preview-workflow-day1-mobile-dark.png'});
  // The four preparation timelines leave the other cloud views intact.
  for(const lesson of ['setup','host','dpu','switch','capstone']){
   await page.goto(base+'#'+lesson+'?layer=cloud');
   assert.equal(await page.locator('.component-workflow-stage').count(),0);
  }
  assert.deepEqual(errors,[]);assert.deepEqual(external,[]);
  console.log('PASS: all four Day 1 timelines, matching requests, local numbering, related resources, fixed trees, deep links, keyboard focus, network-model alternatives, light/dark desktop/mobile layouts and unchanged progress; no API requests.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1)});
