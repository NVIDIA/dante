// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict');
const base=process.env.CURRICULUM_URL||(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1500,height:1100}}),errors=[],unexpected=[];
  page.on('pageerror',error=>errors.push(error.message));
  page.on('request',request=>{if(!request.url().startsWith(base))unexpected.push(request.method()+' '+request.url());});
  async function arrows(){return page.locator('.cloud-edge').evaluateAll(es=>es.map(el=>({from:el.dataset.from,to:el.dataset.to,path:el.getAttribute('d'),className:el.getAttribute('class'),style:el.getAttribute('style'),marker:el.getAttribute('marker-end'),markerStart:el.getAttribute('marker-start')})));}
  async function checkStableRelationships(id,model){
   await page.goto(base+'#'+id+'?layer=cloud');await page.locator('.cloud-node').first().waitFor();
   if(model)await page.locator('#cloud-network-model').selectOption(model);
   const initial=await page.locator('.lesson-visual-surface svg').getAttribute('data-focused-part'),fixed=await arrows(),parts=await page.locator('.cloud-node').evaluateAll(es=>es.map(el=>el.dataset.lessonPart));
   assert.equal(await page.locator('#cloud-resource').count(),0,id+' has no resource/component selector');
   assert.ok((await page.locator('.lesson-visual-surface svg').getAttribute('data-layout')).endsWith('-tree'),id+' always renders a tree');
   assert.ok(fixed.length>0,id+' shows its relationship map before interaction');
   if(['foundation','setup'].includes(id)){
    assert.deepEqual(fixed.map(edge=>edge.from+'>'+edge.to).sort(),['project>tenant','provider>account','account>tenant','account>site','project>ledger'].sort());
    assert.equal(await page.locator('.lesson-visual-surface svg').getAttribute('data-layout'),'platform-tree');
    const tree=await page.evaluate(()=>({
     boxes:Object.fromEntries([...document.querySelectorAll('.cloud-node')].map(node=>{const b=node.querySelector('rect').getBBox();return [node.dataset.lessonPart,{x:b.x,y:b.y,width:b.width,height:b.height}];})),
     dependencies:[...document.querySelectorAll('.cloud-dependency')].map(edge=>edge.dataset.from+'>'+edge.dataset.to),
    }));
    for(const [from,to]of [['provider','account'],['account','tenant'],['project','ledger']]){
     const a=tree.boxes[from],b=tree.boxes[to];assert.equal(a.x+a.width/2,b.x+b.width/2,'platform tree branches descend vertically');assert.ok(b.y-a.y-a.height>=44,'platform branches retain arrow space');
    }
    assert.ok(tree.boxes.site.x>tree.boxes.tenant.x&&tree.boxes.site.y===tree.boxes.tenant.y,'site branches beside the tenant');
    assert.ok(tree.boxes.project.x<tree.boxes.provider.x,'platform-owned resources are separate from the provider branch');
    assert.deepEqual(tree.dependencies,['project>tenant'],'the platform-to-tenant mapping is distinct from the resource branches');
   }
   if(['capacity','host'].includes(id)){
    assert.equal(await page.locator('.lesson-visual-surface svg').getAttribute('data-layout'),'capacity-tree');
    assert.deepEqual(fixed.map(edge=>edge.from+'>'+edge.to).sort(),['account>tenant','account>site','site>host','offering>association','association>host','offering>allocation','allocation>tenant','allocation>ipblock'].sort());
    const tree=await page.evaluate(()=>({
     boxes:Object.fromEntries([...document.querySelectorAll('.cloud-node')].map(node=>{const b=node.querySelector('rect').getBBox();return [node.dataset.lessonPart,{x:b.x,y:b.y,width:b.width,height:b.height}];})),
     dependencies:[...document.querySelectorAll('.cloud-dependency')].map(edge=>edge.dataset.from+'>'+edge.dataset.to).sort(),
    }));
    for(const [from,to]of [['offering','association'],['association','host'],['allocation','ipblock'],['account','site']]){
     const a=tree.boxes[from],b=tree.boxes[to];assert.equal(a.x+a.width/2,b.x+b.width/2,'capacity tree branches descend vertically');assert.ok(b.y-a.y-a.height>=44,'capacity branches retain arrow space');
    }
    assert.ok(tree.boxes.allocation.x>tree.boxes.association.x,'capacity grants branch beside host eligibility');
    assert.ok(tree.boxes.tenant.y>tree.boxes.allocation.y,'allocation grants flow down to the tenant');
    assert.deepEqual(tree.dependencies,['account>site','account>tenant','site>host'].sort(),'account/site context stays distinct from capacity grants');
   }
   if(id==='capstone'){
    assert.equal(await page.locator('.lesson-visual-surface svg').getAttribute('data-layout'),'capstone-tree');
    assert.deepEqual(parts,['project','ledger','adapter','runtime','dsx-services','integrations','managed-resources']);
    assert.deepEqual(fixed.map(edge=>edge.from+'>'+edge.to).sort(),['project>ledger','project>adapter','ledger>adapter','adapter>dsx-services','adapter>runtime','dsx-services>managed-resources','runtime>integrations'].sort());
    assert.deepEqual(fixed.filter(edge=>edge.markerStart).map(edge=>edge.from+'>'+edge.to).sort(),['ledger>adapter','adapter>dsx-services'].sort(),'ledger ownership and DSX requests/results are two-way interactions');
    assert.equal(await page.locator('[data-lesson-part="vpc"],[data-lesson-part="allocation"],[data-lesson-part="instance"],[data-lesson-part="os-definition"],[data-lesson-part="interface"]').count(),0,'capstone groups DSX resources instead of redrawing earlier objects');
   }
   if(id==='boot'){
    assert.equal(await page.locator('.lesson-visual-surface svg').getAttribute('data-layout'),'boot-tree');
    assert.deepEqual(fixed.map(edge=>edge.from+'>'+edge.to).sort(),['site>os-definition','template>os-definition','artifacts>os-definition','public-key>keys','os-definition>instance','bootstrap>instance','keys>instance','tenant>instance','interface>instance'].sort());
    const tree=await page.evaluate(()=>({
     boxes:Object.fromEntries([...document.querySelectorAll('.cloud-node')].map(node=>{const b=node.querySelector('rect').getBBox();return [node.dataset.lessonPart,{x:b.x,y:b.y,width:b.width,height:b.height}];})),
     dependencies:[...document.querySelectorAll('.cloud-dependency')].map(edge=>edge.dataset.from+'>'+edge.dataset.to).sort(),
    }));
    for(const [from,to]of [['template','os-definition'],['os-definition','instance'],['public-key','keys']]){
     const a=tree.boxes[from],b=tree.boxes[to];assert.equal(a.x+a.width/2,b.x+b.width/2,'OS and SSH branches descend vertically');assert.ok(b.y-a.y-a.height>=44,'boot branches retain arrow space');
    }
    assert.ok(tree.boxes.bootstrap.x<tree.boxes.instance.x&&tree.boxes.keys.x>tree.boxes.instance.x,'bootstrap and SSH inputs approach the instance from opposite sides');
    assert.deepEqual(tree.dependencies,['site>os-definition','tenant>instance','interface>instance'].sort(),'scope and network context is distinct from boot and access inputs');
   }
   {
    // Test perpendicular crossings too: disjoint branches must neither merge nor touch.
    const segments=fixed.map(edge=>{
     const tokens=edge.path.match(/[MLHV]|-?\d+(?:\.\d+)?/g),lines=[];let x=0,y=0,i=0;
     while(i<tokens.length){const c=tokens[i++];if(c==='M'){x=Number(tokens[i++]);y=Number(tokens[i++]);continue;}const nx=c==='V'?x:Number(tokens[i++]),ny=c==='H'?y:Number(tokens[i++]);if(nx!==x||ny!==y)lines.push({x1:x,y1:y,x2:nx,y2:ny});x=nx;y=ny;}
     return {...edge,lines};
    });
    const touches=[];
    for(let i=0;i<segments.length;i++)for(let j=i+1;j<segments.length;j++)for(const a of segments[i].lines)for(const b of segments[j].lines){
     const ah=a.y1===a.y2,bh=b.y1===b.y2;
     if(ah===bh)continue;
     const h=ah?a:b,v=ah?b:a;
     if(v.x1>=Math.min(h.x1,h.x2)-.01&&v.x1<=Math.max(h.x1,h.x2)+.01&&h.y1>=Math.min(v.y1,v.y2)-.01&&h.y1<=Math.max(v.y1,v.y2)+.01)touches.push(segments[i].from+'>'+segments[i].to+' crosses '+segments[j].from+'>'+segments[j].to);
    }
    assert.deepEqual(touches,[],id+' tree arrows do not cross or touch other arrows');
   }
   if(['network','switch'].includes(id)){
    assert.equal(await page.locator('.lesson-visual-surface svg').getAttribute('data-layout'),'network-tree');
    const tree=await page.evaluate(()=>({
     model:document.querySelector('#cloud-network-model').value,
     boxes:Object.fromEntries([...document.querySelectorAll('.cloud-node')].map(node=>{const box=node.querySelector('rect').getBBox();return [node.dataset.lessonPart,{x:box.x,y:box.y,width:box.width,height:box.height}];})),
     height:Number(document.querySelector('.lesson-visual-surface svg').dataset.treeHeight),
     dependencies:[...document.querySelectorAll('.cloud-dependency')].map(edge=>edge.dataset.from+'>'+edge.dataset.to).sort(),
    }));
    const trunk=tree.model==='FLAT'?['tenant','vpc','interface','addresses']:['tenant','vpc','prefix','interface','addresses'];
    for(let i=1;i<trunk.length;i++){
     const previous=tree.boxes[trunk[i-1]],next=tree.boxes[trunk[i]];
     assert.equal(previous.x+previous.width/2,next.x+next.width/2,'network attachment path has one vertical trunk');
     assert.ok(next.y>previous.y+previous.height,'network attachment path flows downward');
     assert.ok(fixed.some(edge=>edge.from===trunk[i-1]&&edge.to===trunk[i]),'each trunk node connects to its next attachment');
    }
    assert.ok(tree.boxes.security.x>tree.boxes.vpc.x&&tree.boxes.routing.x>tree.boxes.vpc.x,'policy branches sit to the right');
    assert.ok(tree.boxes.allocation.x<tree.boxes.vpc.x&&tree.boxes.ipblock.x<tree.boxes.vpc.x,'address capacity sits to the left');
    assert.deepEqual(tree.dependencies,(tree.model==='FLAT'?['allocation>tenant','interface>dns']:['allocation>tenant','interface>dns','ipblock>prefix']).sort());
    assert.ok(tree.height<=700,'the tree allows clear arrow lanes without excessive height');
   }
   for(const part of parts){await page.locator(`.cloud-node[data-lesson-part="${part}"]`).click();assert.deepEqual(await arrows(),fixed,id+' arrows stay fixed when selecting '+part);}
   await page.locator(`.cloud-node[data-lesson-part="${parts[0]}"]`).focus();await page.keyboard.press('Enter');
   assert.equal(await page.locator('.lesson-visual-surface svg').getAttribute('data-focused-part'),parts[0],id+' supports keyboard resource selection');
   assert.equal(await page.evaluate(()=>document.activeElement.dataset.lessonPart),parts[0],id+' keeps focus on the selected box');
   assert.deepEqual(await arrows(),fixed,id+' arrows stay fixed during keyboard selection');
   const crossings=await page.evaluate(()=>{
    const nodes=[...document.querySelectorAll('.cloud-node')].map(el=>({id:el.dataset.lessonPart,box:el.querySelector('rect').getBBox()}));
    return [...document.querySelectorAll('.cloud-edge')].flatMap(edge=>{
     const length=edge.getTotalLength(),blocked=new Set();
     for(let offset=0;offset<=length;offset+=3){const p=edge.getPointAtLength(offset);for(const node of nodes){const b=node.box;if(p.x>b.x-6&&p.x<b.x+b.width+6&&p.y>b.y-6&&p.y<b.y+b.height+6)blocked.add(node.id);}}
     return [...blocked].map(node=>edge.dataset.from+'>'+edge.dataset.to+' crosses '+node);
    });
   });
   assert.deepEqual(crossings,[],id+' arrows keep at least 6px clear of every box');
   const merged=await page.evaluate(()=>{
    const edges=[...document.querySelectorAll('.cloud-edge')].map(edge=>{
     const tokens=edge.getAttribute('d').match(/[MLHV]|-?\d+(?:\.\d+)?/g),segments=[];let x=0,y=0,i=0;
     while(i<tokens.length){const command=tokens[i++];if(command==='M'){x=Number(tokens[i++]);y=Number(tokens[i++]);continue;}const nx=command==='V'?x:Number(tokens[i++]),ny=command==='H'?y:Number(tokens[i++]);segments.push({x1:x,y1:y,x2:nx,y2:ny});x=nx;y=ny;}
     return {from:edge.dataset.from,to:edge.dataset.to,segments};
    }),result=[];
    for(let i=0;i<edges.length;i++)for(let j=i+1;j<edges.length;j++){
     const a=edges[i],b=edges[j];
     for(const s of a.segments)for(const t of b.segments){const horizontal=s.y1===s.y2&&t.y1===t.y2&&Math.abs(s.y1-t.y1)<.01,vertical=s.x1===s.x2&&t.x1===t.x2&&Math.abs(s.x1-t.x1)<.01;if(!horizontal&&!vertical)continue;const axis=horizontal?'x':'y',overlap=Math.min(Math.max(s[axis+'1'],s[axis+'2']),Math.max(t[axis+'1'],t[axis+'2']))-Math.max(Math.min(s[axis+'1'],s[axis+'2']),Math.min(t[axis+'1'],t[axis+'2']));if(overlap>1)result.push(a.from+'>'+a.to+' merges with '+b.from+'>'+b.to);}
    }
    return result;
   });
   assert.deepEqual(merged,[],id+' relationships do not share line segments');
   await page.locator(`.cloud-node[data-lesson-part="${initial}"]`).click();
  }
  const cloudSteps=['foundation','setup','capacity','host','network','switch','boot','capstone','dpu'];
  for(const id of cloudSteps)await checkStableRelationships(id);
  for(const id of ['network','switch','dpu','capstone'])for(const model of ['ETHERNET_VIRTUALIZER','FLAT','FNN'])await checkStableRelationships(id,model);
  await page.goto(base+'#foundation?layer=cloud');await page.locator('.lesson-studio').screenshot({path:'assets/preview-cloud-foundation.png'});
  await page.goto(base+'#capacity');
  const ids=await page.evaluate(()=>window.LESSONS.map(l=>l.id));
  assert.equal(ids.length,12);assert.deepEqual(ids.slice(6),['rack','foundation','capacity','network','boot','capstone']);
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'Allocation');
  assert.match(await page.locator('.cloud-selected-owner').innerText(),/DSX Services/);
  await page.locator('[data-lesson-part="offering"]').focus();await page.keyboard.press('Enter');
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'Instance Type');
  assert.equal(await page.evaluate(()=>document.activeElement.dataset.lessonPart),'offering');

  assert.equal(await page.locator('#crud-operation').inputValue(),'create-instance-type');
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'Instance Type');
  await page.goto(base+'#network?layer=cloud&part=vpc');
  await page.locator('#cloud-network-model').selectOption('ETHERNET_VIRTUALIZER');
  await page.locator('[data-lesson-part="prefix"]').click();
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'Subnet');

  assert.equal(await page.locator('#crud-operation').inputValue(),'create-subnet');
  let body=JSON.parse(await page.locator('#crud-body').inputValue());assert.ok(body.ipv4BlockId);assert.equal(body.vpcPrefixId,undefined);
  await page.locator('#crud-resource').selectOption('instance');await page.locator('#crud-operation').selectOption('create-instance');
  body=JSON.parse(await page.locator('#crud-body').inputValue());assert.ok(body.interfaces[0].subnetId);assert.equal(body.interfaces[0].vpcPrefixId,undefined);
  await page.locator('#cloud-network-model').selectOption('FLAT');
  assert.equal(await page.locator('[data-lesson-part="prefix"]').count(),0);
  await page.locator('[data-lesson-part="vpc"]').click();
  assert.equal(JSON.parse(await page.locator('#crud-body').inputValue()).networkVirtualizationType,'FLAT');
  await page.locator('#crud-resource').selectOption('instance');await page.locator('#crud-operation').selectOption('create-instance');
  assert.equal(JSON.parse(await page.locator('#crud-body').inputValue()).interfaces,undefined);
  assert.equal(JSON.parse(await page.locator('#crud-body').inputValue()).autoNetwork,true);
  await page.locator('#cloud-network-model').selectOption('FNN');
  await page.locator('[data-lesson-part="prefix"]').click();assert.equal(await page.locator('.lesson-selected-name').innerText(),'VPC Prefix');
  assert.equal(await page.locator('#crud-operation').inputValue(),'create-vpc-prefix');
  await page.locator('[data-lesson-part="addresses"]').click();
  assert.equal(await page.locator('#crud-operation').inputValue(),'get-all-interface');
  assert.match(await page.locator('.lesson-selected-description').innerText(),/interface/);
  await page.locator('#content h1').click();
  await page.locator('.lesson-studio').screenshot({path:'assets/preview-cloud-network.png'});
  await page.goto(base+'#dpu?host=2&part=dpu-oob');
  assert.equal(await page.locator('[data-diagram-view="hardware"]').getAttribute('aria-pressed'),'true');
  await page.locator('[data-diagram-view="cloud"]').click();
  await page.locator('[data-lesson-part="dpu"]').click();
  const host2=await page.evaluate(()=>window.DSX_DEPLOYMENT.hostIds[1]);assert.ok((await page.locator('#crud-url').innerText()).includes(host2));
  assert.equal(await page.locator('[data-diagram-view="cloud"]').getAttribute('aria-pressed'),'true');
  await page.locator('#cloud-network-model').selectOption('FLAT');
  await page.locator('[data-lesson-part="pfvf"]').click();
  assert.equal(await page.locator('[data-lesson-part="dpu"],[data-lesson-part="p0"],[data-lesson-part="p1"]').count(),0);
  assert.match(await page.locator('.lesson-network-slot').innerText(),/HostInband/);
  assert.doesNotMatch(await page.locator('.lesson-network-slot').innerText(),/192\.168\.49\.5/);
  await page.locator('#cloud-network-model').selectOption('FNN');
  await page.goto(base+'#boot');
  await page.locator('[data-lesson-part="os-definition"]').click();
  body=JSON.parse(await page.locator('#crud-body').inputValue());assert.ok(body.ipxeTemplateId);assert.ok(body.userData.startsWith('#cloud-config'));assert.equal(body.allowOverride,true);assert.equal(body.isCloudInit,undefined);
  await page.goto(base+'#capstone?layer=cloud&part=storage');
  assert.equal(await page.locator('.lesson-selected-name').innerText(),'External integrations','old storage links open the grouped integrations');
  assert.match(await page.locator('.cloud-selected-owner').innerText(),/External service/);
  assert.match(await page.locator('.lesson-selected-description').innerText(),/not a DSX volume API/);
  assert.equal(await page.locator('#crud-operation').inputValue(),'get-instance');
  await page.goto(base+'#capstone?part=adapter&view=api');
  const capstonePaths=await arrows();
  for(const model of ['FNN','ETHERNET_VIRTUALIZER','FLAT']){
   await page.locator('#cloud-network-model').selectOption(model);
   assert.deepEqual(await arrows(),capstonePaths,'capstone integration structure stays fixed across network models');
   assert.equal(await page.locator('#crud-operation').inputValue(),'create-instance');
   const request=JSON.parse(await page.locator('#crud-body').inputValue());
   if(model==='FLAT'){assert.equal(request.interfaces,undefined);assert.equal(request.autoNetwork,true);}else assert.ok(request.interfaces[0][model==='FNN'?'vpcPrefixId':'subnetId']);
  }
  for(const part of ['ledger','dsx-services','managed-resources','runtime','integrations']){
   await page.locator(`[data-lesson-part="${part}"]`).click();
   assert.equal(await page.locator('#crud-operation').inputValue(),'get-instance','conceptual groups link to instance context without inventing CRUD endpoints');
  }
  await page.goto(base+'#capstone?part=instance');assert.equal(await page.locator('.lesson-selected-name').innerText(),'Managed infrastructure','old instance links open grouped infrastructure');
  await page.goto(base+'#foundation?layer=cloud&part=project');assert.match(await page.locator('.cloud-selected-owner').innerText(),/Your platform/);
  await page.getByRole('button',{name:'Switch to dark background'}).click();
  for(const width of [1000,390,320]){
   await page.setViewportSize({width,height:1000});
   for(const id of cloudSteps){
    await page.goto(base+'#'+id+'?layer=cloud');await page.locator('.lesson-visual-surface svg').waitFor();
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),id+' fits '+width);
    {
     const clipped=await page.locator('.cloud-node').evaluateAll((nodes,checkOverlap)=>nodes.flatMap(node=>{
      const box=node.querySelector('rect').getBBox(),labels=[...node.querySelectorAll('.cloud-owner-text,.hw-label')].map(text=>({text:text.textContent,box:text.getBBox()})),issues=[];
      for(const {text,box:b}of labels)if(b.x<box.x||b.x+b.width>box.x+box.width||b.y<box.y||b.y+b.height>box.y+box.height)issues.push(node.dataset.lessonPart+': '+text);
      if(checkOverlap)for(let i=0;i<labels.length;i++)for(let j=i+1;j<labels.length;j++){
       const a=labels[i].box,b=labels[j].box;
       if(Math.min(a.x+a.width,b.x+b.width)-Math.max(a.x,b.x)>.5&&Math.min(a.y+a.height,b.y+b.height)-Math.max(a.y,b.y)>.5)issues.push(node.dataset.lessonPart+': overlapping '+labels[i].text+' / '+labels[j].text);
      }
      return issues;
     }),id==='capstone');
     assert.deepEqual(clipped,[],id+' labels stay inside their boxes at '+width+'px');
    }
   }
  }
  await page.screenshot({path:'assets/preview-cloud-mobile.png',fullPage:true});
  // Previous lessons retain operation identity when logical steps are inserted.
  await page.evaluate(()=>localStorage.setItem('dante-curriculum-v1',JSON.stringify({lessons:{network:{runs:[0,1,2,3],quiz:true},capstone:{runs:[0,1,2,3],quiz:true},host:{runs:[0,1,2,3],quiz:true}},events:[]})));
  await page.goto(base+'#network?view=api');await page.reload();await page.locator('[data-api-mode="guided"]').click();
  assert.ok(!(await page.locator('#lessons a[href="#network"]').getAttribute('class')).split(/\s+/).includes('done'),'new requests remain incomplete after migration');
  assert.equal(await page.locator('#lessons a[href="#host"]').getAttribute('class'),'done');
  // Current in-memory migration is persisted on the next recorded event.
  await page.locator('[data-step="0"]').click();await page.locator('#run').click();
  assert.match(await page.locator('#guided-http-status').innerText(),/Simulated · HTTP 20[0124]/);
  const migrated=await page.evaluate(()=>JSON.parse(localStorage.getItem('dante-curriculum-v1')).lessons);
  assert.deepEqual(migrated.network.runs,[0,2,3,4]);assert.deepEqual(migrated.capstone.runs,[0,1,2,3]);assert.equal(migrated.host.quiz,true);
  assert.deepEqual(errors,[]);assert.deepEqual(unexpected,[]);
  console.log('PASS: all nine Cloud Resources views use trees without resource dropdowns; every arrow stays clear of boxes and other arrows; direct and keyboard selection preserve geometry, model-aware requests and host context; desktop/mobile labels, legacy links and progress migration pass; no API requests.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1);});
