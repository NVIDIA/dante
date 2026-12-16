// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
// Real browser acceptance. Writes require --execute and a private, site-bound input file.
'use strict';
const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto');
const {hostHealthy,dpuHealthStatus}=require('./native-health.cjs');
const {verifyDpfEvidence}=require('./dpf-readiness.cjs');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const base=new URL(process.env.CURRICULUM_URL||'http://127.0.0.1:8958/dsx-workshop/');
const inputPath=process.env.WORKSHOP_LIVE_INPUTS;
if(!inputPath)throw Error('Set WORKSHOP_LIVE_INPUTS to the private acceptance inputs.');
const inputs=JSON.parse(fs.readFileSync(inputPath,'utf8'));
const execute=process.argv.includes('--execute');
if(!inputs.siteId||!inputs.siteName||!inputs.runId)throw Error('Inputs require siteId, siteName and a unique runId.');
if((inputs.protectedSiteIds||[]).includes(inputs.siteId))throw Error('The selected workshop site is protected.');
const output=path.resolve(process.env.WORKSHOP_LIVE_REPORT||path.join(path.dirname(inputPath),'course-'+inputs.runId+'.json'));
const report=fs.existsSync(output)?JSON.parse(fs.readFileSync(output,'utf8')):{runId:inputs.runId,siteId:inputs.siteId,siteName:inputs.siteName,startedAt:new Date().toISOString(),execute,steps:[],mutations:{}};
if(report.siteId!==inputs.siteId||report.runId!==inputs.runId)throw Error('Report belongs to another site or run.');
function save(){
 const pending=output+'.'+process.pid+'.tmp';
 fs.writeFileSync(pending,JSON.stringify(report,null,2)+'\n',{mode:0o600});
 fs.renameSync(pending,output);
}
function redact(value){if(Array.isArray(value))return value.map(redact);if(value&&typeof value==='object')return Object.fromEntries(Object.entries(value).map(([k,v])=>[k,/password|token|secret|private.?key/i.test(k)?'[redacted]':redact(v)]));return value;}
(async()=>{
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1500,height:1100}});
  const resourceKeys={'instance/type':'instanceTypeId',allocation:'allocationId',vpc:'vpcId','vpc-prefix':'vpcPrefixId',subnet:'subnetId','operating-system':'operatingSystemId',sshkey:'sshKeyId',sshkeygroup:'sshKeyGroupId','network-security-group':'networkSecurityGroupId',instance:'instanceId'};
  const retained=Object.fromEntries(Object.entries(report.mutations).filter(([key,m])=>m.state==='accepted'&&m.id&&resourceKeys[m.resource]&&!key.startsWith('create-instance-type-machine-association:')).map(([,m])=>[resourceKeys[m.resource],m.id]));
  page.setDefaultTimeout(15000);
  const verifyOnly=process.argv.includes('--verify-terminal')&&!execute;
  const browserErrors=verifyOnly?[...(report.browserErrors||[])]:[],foreignRequests=verifyOnly?[...(report.foreignRequests||[])]:[];
  page.on('pageerror',error=>browserErrors.push(error.message));
  page.on('request',request=>{if(new URL(request.url()).origin!==base.origin)foreignRequests.push(request.method()+' '+request.url());});
  await page.goto(base.href);
  await page.evaluate(()=>window.WorkshopApi.ready);
  const scope=await page.evaluate(async()=>{
   const siteId=WorkshopApi.binding('siteId');
   const op='get-site';
   const prepared=WorkshopApi.prepare(op,{...CrudWorkbench.requestExample(op),params:CrudWorkbench.parameters(op),body:null,context:{}});
   const response=await WorkshopApi.request(op,prepared);
   if(response.status!==200||response.body?.id!==siteId)throw Error('Could not verify the selected site through NICo.');
   return {live:WorkshopApi.isLive(),siteId,tenantId:WorkshopApi.binding('tenantId'),siteName:response.body.name,errors:WorkshopApi.errors};
  });
  if(!scope.live||scope.siteId!==inputs.siteId||scope.siteName!==inputs.siteName)throw Error('Browser live site does not match the explicitly selected acceptance site.');
  const fixture=await page.evaluate(()=>DSX_WORKSHOP_CONFIG.fixtureInventory);
  const rack=fixture?.['expected-rack']?.[0]?.rackId;
  if(!rack||fixture['expected-rack'].length!==1)throw Error('Course acceptance requires one prepared workshop rack.');
  const expected=fixture['expected-machine'],hostCount=18,dpuCount=36;
  const dpuPairs=new Map((expected||[]).map(row=>[row.chassisSerialNumber,row.fallbackDPUSerialNumbers]));
  const serials=[...dpuPairs.values()].flat();
  if(expected?.length!==hostCount||dpuPairs.size!==hostCount||[...dpuPairs.keys()].some(serial=>!serial)||[...dpuPairs.values()].some(pair=>!Array.isArray(pair)||pair.length!==2)||
     !serials.every(serial=>typeof serial==='string'&&serial.trim())||new Set(serials).size!==dpuCount){
   throw Error('NVL72 acceptance requires 18 distinct compute trays and 36 distinct DPU serials, two per tray.');
  }
  const rackMembers=[['NVSwitch','expected-switch','switchSerialNumber',9],['PowerShelf','expected-power-shelf','shelfSerialNumber',8]];
  for(const [kind,key,field,count] of rackMembers){
   const serials=(fixture[key]||[]).map(row=>row[field]);
   if(serials.length!==count||!serials.every(Boolean)||new Set(serials).size!==count)throw Error('NVL72 requires '+count+' distinct '+kind+' serials.');
  }
  if(inputs.rackId&&inputs.rackId!==rack||report.rackId&&report.rackId!==rack)throw Error('Fixture rack differs from the selected run.');
  if(!report.rackId&&Object.keys(retained).length){
   // Earlier reports used a dedicated site. Establish ownership before restoring their IDs.
   if(!inputs.rackId||inputs.rackId!==rack)throw Error('Confirm the original fixture rack in the inputs before resuming this legacy report.');
  }
  report.rackId=rack;save();
  if(Object.keys(retained).length){
   // Recover the workshop's IP allocation independently of its compute allocation.
   // A shared site can return several tenant blocks after a browser restart.
   const allocations=new Set(Object.values(report.mutations).filter(m=>m.resource==='allocation'&&m.state==='accepted').map(m=>m.id));
   for(const step of report.steps.filter(s=>s.operation==='create-allocation')){
    if(!step.response?.id||!allocations.has(step.response.id))continue;
    const observed=step.terminalObservation?.body;
    const allocation=observed?.id===step.response.id?observed:step.response;
    if(allocation.siteId!==scope.siteId||allocation.tenantId!==scope.tenantId)continue;
    const constraints=allocation.allocationConstraints||[];
    if(constraints.length!==1||constraints[0].resourceType!=='IPBlock')continue;
    if(retained.ipAllocationId&&retained.ipAllocationId!==allocation.id)throw Error('Multiple owned IP allocations in this workshop report.');
    retained.ipAllocationId=allocation.id;
    if(constraints[0].derivedResourceId)retained.allocatedBlockId=constraints[0].derivedResourceId;
   }
   await page.evaluate(bindings=>localStorage.setItem('dante-workshop-resources:v1:'+WorkshopApi.storageScope(),JSON.stringify(bindings)),retained);
   await page.reload();await page.evaluate(()=>WorkshopApi.ready);
  }
  const lessons=await page.evaluate(()=>LESSONS.filter(l=>l.day===0||l.day===1).map(l=>({id:l.id,title:l.title,day:l.day,ops:l.ops.map(o=>o.id)})));
  const optionalOperations=new Set(['delete-expected-machine']);
  report.requiredOperations=[...new Set(lessons.flatMap(l=>l.ops))].filter(id=>!optionalOperations.has(id));
  for(const lesson of verifyOnly?[]:lessons){
   await page.goto(new URL('#'+lesson.id+'?view=api',base).href);
   await page.evaluate(()=>WorkshopApi.ready);
   for(const id of lesson.ops){
    if(inputs.onlyOperations&&!inputs.onlyOperations.includes(id))continue;
    if(optionalOperations.has(id)&&!inputs.onlyOperations?.includes(id))continue;
    await page.waitForSelector('#api-view',{state:'attached'});
    const bodies=inputs.operationBodies?.[id];
    const variants=Array.isArray(bodies)?bodies:Array(inputs.operationCounts?.[id]||1).fill(bodies);
    for(const [index,override]of variants.entries()){
     const row={lesson:lesson.id,day:lesson.day,operation:id,variant:index+1,startedAt:new Date().toISOString()};
     report.steps.push(row);save();
     try{
      await page.evaluate(({lesson,id,host})=>CrudWorkbench.mount(document.querySelector('#api-view'),lesson,{operation:id,host}),{lesson:lesson.id,id,host:index+1});
      if(id==='create-allocation'&&override?.allocationConstraints?.length===1)await page.locator('#crud-allocation-resource').selectOption(override.allocationConstraints[0].resourceType);
      await page.locator('#api-view details').evaluateAll(items=>items.forEach(item=>{if(item.querySelector('[data-crud-param]'))item.open=true;}));
      const op=await page.evaluate(id=>NICO_CONTRACT.operations[id],id);
      row.method=op.method;
      if(op.method!=='GET'&&!execute){row.outcome='not-run';row.reason='Writes require --execute.';continue;}
      const bindings=await page.evaluate(host=>Object.fromEntries(['org','siteId','tenantId','machineId','dpuMachineId','rackId','instanceTypeId','allocationId','vpcId','vpcPrefixId','subnetId','operatingSystemId','sshKeyId','sshKeyGroupId','networkSecurityGroupId','instanceId','ipBlockId','providerIpBlockId','ipxeTemplateId'].map(k=>[k,WorkshopApi.binding(k,{host})])),index+1);
      Object.assign(bindings,inputs.bindings||{});
      if(bindings.siteId!==inputs.siteId)throw Error('Inputs attempted to change the selected site.');
      function resolve(value){
       if(typeof value==='string'&&/^\$[A-Za-z]+$/.test(value))return bindings[value.slice(1)]||'REPLACE_WITH_'+value.slice(1);
       if(Array.isArray(value))return value.map(resolve);
       if(value&&typeof value==='object')return Object.fromEntries(Object.entries(value).map(([k,v])=>[k,resolve(v)]));
       return value;
      }
      for(const [key,value]of Object.entries({...bindings,...inputs.operationParams?.[id]})){
       const field=page.locator(`[data-crud-param="${key}"]`);
       if(await field.count()){
        const parameter=op.parameters?.find(p=>p.name===key);
        if(parameter?.in==='path'||parameter?.required||key==='siteId'||Object.hasOwn(inputs.operationParams?.[id]||{},key))await field.fill(String(resolve(value)));
       }
      }
      if(override!==undefined)await page.locator('#crud-body').fill(JSON.stringify(resolve(override),null,2));
      const bodyField=page.locator('#crud-body');
      const body=await bodyField.count()?JSON.parse(await bodyField.inputValue()):null;
      if(op.method==='POST'&&body?.name&&!op.resource.startsWith('expected-')){
       body.name='workshop-'+inputs.siteId+'-'+body.name.replace(/^workshop-[a-f0-9-]+-/,'');
       await bodyField.fill(JSON.stringify(body,null,2));
      }
      if(body?.siteId&&body.siteId!==inputs.siteId||body?.siteIds?.some(s=>s!==inputs.siteId))throw Error('Request body is outside the dedicated workshop site.');
      const expectedComponent=['create-expected-machine','create-expected-switch','create-expected-power-shelf'].includes(id);
      if((expectedComponent||body?.bmcMacAddress)&&!(inputs.allowedBmcMACs||[]).some(m=>m.toLowerCase()===body?.bmcMacAddress?.toLowerCase()))throw Error('Expected component requires a BMC MAC from the selected simulator fixture.');
      const params=await page.locator('[data-crud-param]').evaluateAll(fields=>fields.map(f=>({name:f.dataset.crudParam,in:f.dataset.crudIn,value:f.value})));
      if(params.some(p=>/REPLACE_WITH_|\{[^}]+\}/.test(p.value))||/REPLACE_WITH_/.test(JSON.stringify(body)))throw Error('Resolve request placeholders before submitting; no request was sent.');
      if(id==='power-control-rack'){
       const selected=params.find(p=>p.name==='id')?.value;
       if(!selected||!await page.evaluate(rack=>WorkshopApi.binding('rackLabel')===rack,rack)||selected!==await page.evaluate(()=>WorkshopApi.binding('rackId'))||body?.siteId!==inputs.siteId)throw Error('Rack power requires the rack returned by the selected site.');
      }
      if(id==='create-instance-type-machine-association'){
       const owned=await page.evaluate(()=>DSX_WORKSHOP_CONFIG.fixtureInventory['expected-machine'].map((_,i)=>WorkshopApi.binding('machineId',{host:i+1})));
       if(!body?.machineIds?.length||body.machineIds.some(id=>!owned.includes(id)))throw Error('Instance type association requires NICo machine IDs for the workshop fixture.');
      }
      const digest=crypto.createHash('sha256').update(JSON.stringify(body)).digest('hex');
      row.bodySHA256=digest;
      const mutationKey=id+':'+index+':'+digest;
      if(op.method!=='GET'){
       if(report.mutations[mutationKey]){
        const prior=report.mutations[mutationKey];
        if(prior.state==='accepted'){row.outcome='accepted';row.status=prior.status;row.reusedAcceptedSubmission=true;continue;}
        if(prior.state!=='rejected'||!inputs.recoverRejectedMutationKeys?.includes(mutationKey))throw Error('This mutation was already submitted. Inspect its recorded outcome before explicit recovery; it was not replayed.');
        report.recoveredRejections??=[];report.recoveredRejections.push({key:mutationKey,prior,at:new Date().toISOString()});
       }
       report.mutations[mutationKey]={state:'submitted',at:row.startedAt,resource:op.resource,name:body?.name};save();
      }
      await page.locator('#crud-run').click();
      await page.waitForFunction(()=>/Live.*HTTP \d+|Request failed|Invalid JSON/.test(document.querySelector('#crud-http-status')?.textContent||''),null,{timeout:op.method==='GET'?130000:75000});
      const result=await page.evaluate(()=>({status:document.querySelector('#crud-http-status').textContent,body:document.querySelector('#crud-response').textContent}));
      const status=Number(result.status.match(/HTTP (\d+)/)?.[1]||0);
      row.status=status;row.outcome=status>=200&&status<300?'accepted':'failed';
      try{row.response=redact(JSON.parse(result.body));}catch{row.response=result.body;}
      if(op.method!=='GET')Object.assign(report.mutations[mutationKey],{state:status>=200&&status<300?'accepted':status>=400&&status<500&&status!==408?'rejected':'uncertain',status,id:row.response?.id});
      const wait=inputs.waitAfter?.[id];
      if(row.outcome==='accepted'&&wait){
       const deadline=Date.now()+(wait.timeoutSeconds||180)*1000;
       while(true){
        const observed=await page.evaluate(async wait=>{const example=WorkshopApi.prepare(wait.operation,{...CrudWorkbench.requestExample(wait.operation),params:CrudWorkbench.parameters(wait.operation),body:null,context:{}});return WorkshopApi.request(wait.operation,example);},wait);
        row.terminalObservation={status:observed.status,body:redact(observed.body),at:new Date().toISOString()};save();
        if(observed.status===200&&(wait.statuses||['Ready']).includes(observed.body?.status))break;
        if(Date.now()>=deadline)throw Error('Accepted request did not reach the required terminal state before its deadline.');
        await page.waitForTimeout(2000);
       }
      }
     }catch(error){row.outcome='blocked';row.reason=error.message;}
     finally{row.finishedAt=new Date().toISOString();save();}
    }
   }
  }
  report.browserErrors=browserErrors;report.foreignRequests=foreignRequests;
  report.operations=Object.fromEntries(report.requiredOperations.map(id=>{const latest=new Map;for(const step of report.steps.filter(s=>s.operation===id))latest.set(step.lesson+':'+step.variant,step);const steps=[...latest.values()];return[id,steps.length&&steps.every(s=>s.outcome==='accepted')?'accepted':'incomplete'];}));
  report.finishedAt=new Date().toISOString();
  report.requestsAccepted=Object.values(report.operations).every(x=>x==='accepted')&&!browserErrors.length&&!foreignRequests.length;
  report.terminalVerification='pending';
  report.complete=false;
  if(report.requestsAccepted||process.argv.includes('--verify-terminal')){
   if(report.terminalChecks?.length){report.terminalHistory??=[];report.terminalHistory.push({checks:report.terminalChecks,failure:report.terminalFailure});}
   report.terminalChecks=[];
   delete report.dpfVerification;
   delete report.dpfEvidence;
   const read=async(id,context={},overrides={})=>{
    const result=await page.evaluate(async({id,context,overrides})=>{
     const request=WorkshopApi.prepare(id,{params:CrudWorkbench.parameters(id),body:null,context});
     for(const parameter of request.params){
      if(Object.hasOwn(overrides,parameter.name))parameter.value=overrides[parameter.name];
      else if(parameter.name==='pageSize')parameter.value='100';
     }
     return WorkshopApi.request(id,request);
    },{id,context,overrides});
    report.terminalChecks.push({operation:id,context,status:result.status,body:redact(result.body),at:new Date().toISOString()});save();
    if(result.status!==200)throw Error(id+' terminal read returned HTTP '+result.status);
    return result.body;
   };
   const requireState=(condition,message)=>{if(!condition)throw Error(message);};
   try{
    const site=await read('get-site');
    requireState(site.id===inputs.siteId&&site.name===inputs.siteName&&site.status==='Registered'&&site.isOnline===true,'Selected workshop site is not registered and online.');
    const expectedMACs=new Set(expected.map(m=>m.bmcMacAddress.toLowerCase()));
    const declarations=(await read('get-all-expected-machine')).filter(e=>e.siteId===inputs.siteId&&expectedMACs.has(e.bmcMacAddress?.toLowerCase()));
    requireState(declarations.length===hostCount&&declarations.every(e=>{
     const host=expected.find(f=>f.bmcMacAddress.toLowerCase()===e.bmcMacAddress.toLowerCase());
     const pair=e.fallbackDPUSerialNumbers;
     return e.machineId&&e.isDpfEnabled===true&&host?.chassisSerialNumber===e.chassisSerialNumber&&
      Array.isArray(pair)&&pair.length===2&&host.fallbackDPUSerialNumbers.every(serial=>pair.includes(serial));
    }),'Each Expected Machine must match the prepared chassis, BMC and DPU serials and explicitly enable DPF.');
    const hostIds=new Set(declarations.map(e=>e.machineId));
    const readHosts=async()=>(await read('get-all-machine')).filter(m=>m.siteId===inputs.siteId&&hostIds.has(m.id));
    const instance=await read('get-instance');
    let machines=await readHosts();
    requireState(machines.length===hostCount&&new Set(machines.map(m=>m.id)).size===hostCount&&declarations.every(e=>machines.some(m=>m.id===e.machineId&&m.serialNumber===e.chassisSerialNumber)),'Observed hosts must match the declared workshop machines.');
    requireState(instance.status==='Ready'&&machines.some(m=>m.id===instance.machineId),'Workshop instance is not Ready on an owned host.');
    // Instance and machine inventories arrive independently. Wait only for
    // this observed ownership transition; retain every GET as evidence.
    const machinesAssigned=()=>Array.isArray(machines)&&machines.length===hostCount&&new Set(machines.map(m=>m.id)).size===hostCount&&machines.every(m=>m.siteId===inputs.siteId)&&machines.some(m=>m.id===instance.machineId)&&machines.every(m=>m.id===instance.machineId?m.status==='InUse'&&(!m.instanceId||m.instanceId===instance.id):m.status==='Ready');
    const machineDeadline=Date.now()+180000;
    while(!machinesAssigned()){
     requireState(Date.now()<machineDeadline,'The assigned host must be InUse by the workshop instance, and all remaining hosts must be Ready.');
     await page.waitForTimeout(5000);
     machines=await readHosts();
    }
    requireState(machines.every(hostHealthy),'A discovered host has missing native health or active alerts.');
    const healthDeadline=Date.now()+120000;
    let dpus;
    while(true){
     dpus=(await read('get-all-dpu-machines')).filter(d=>d.siteId===inputs.siteId&&hostIds.has(d.hostMachineId));
     requireState(dpus.length===dpuCount&&new Set(dpus.map(d=>d.id)).size===dpuCount&&machines.every(m=>{
      const attached=dpus.filter(d=>d.hostMachineId===m.id).map(d=>d.dmiData?.productSerial);
      return attached.length===2&&dpuPairs.get(m.serialNumber).every(serial=>attached.includes(serial));
     }),'Both discovered DPU serials must match the equipment attached to each workshop host.');
     const health=dpus.map(dpu=>dpuHealthStatus(dpu));
     requireState(!health.includes('invalid'),'A discovered DPU has an invalid native health observation or active alerts.');
     if(!health.includes('stale'))break;
     requireState(Date.now()<healthDeadline,'A discovered DPU did not publish a fresh native health observation.');
     await page.waitForTimeout(5000);
    }
    requireState(Boolean(process.env.WORKSHOP_DPF_EVIDENCE),'Set WORKSHOP_DPF_EVIDENCE to fresh native NICo and DPF evidence; the REST intent flag alone does not prove DPF ingestion.');
    const dpfEvidence=JSON.parse(fs.readFileSync(process.env.WORKSHOP_DPF_EVIDENCE,'utf8'));
    report.dpfVerification=verifyDpfEvidence(dpfEvidence,inputs.siteId,machines,dpus);
    report.dpfEvidence=dpfEvidence;
    const rack=await read('get-rack',{}, {includeComponents:'true'}),validation=await read('validate-rack');
    for(const [kind,key,field,count] of rackMembers){
     const serials=(rack.components||[]).filter(row=>row.type===kind).map(row=>row.serialNumber);
     requireState(serials.length===count&&fixture[key].every(row=>serials.includes(row[field])),'Observed '+kind+' serials must match the NVL72 rack.');
    }
    const expectedMatches=hostCount+(fixture['expected-switch']?.length||0)+(fixture['expected-power-shelf']?.length||0);
    requireState(validation.totalDiffs===0&&validation.matchCount===expectedMatches&&Array.isArray(validation.diffs)&&validation.diffs.length===0,'Rack validation must match the prepared host, switch and power shelf inventory with zero differences.');
    requireState(rack.taskStats?.pendingTaskCount===0&&rack.taskStats?.activeTaskCount===0,'Rack power tasks have not finished.');
    const powerRequests=report.steps.filter(step=>step.operation==='power-control-rack'&&step.status>=200&&step.status<300&&!step.reusedAcceptedSubmission);
    requireState(powerRequests.length>0&&powerRequests.every(step=>Array.isArray(step.response?.taskIds)&&step.response.taskIds.length>0&&step.response.taskIds.every(id=>typeof id==='string'&&id.length>0)),'Each accepted rack power request must return task IDs.');
    const taskIds=new Set(powerRequests.flatMap(step=>step.response.taskIds));
    const powerDeadline=Date.now()+180000;
    while(true){
     const tasks=await read('get-rack-tasks',{}, {includeReport:'true',pageSize:'100'});
     requireState(Array.isArray(tasks),'The selected rack did not return a task list.');
     const owned=tasks.filter(task=>taskIds.has(task.id));
     requireState(!owned.some(task=>['Failed','Terminated'].includes(task.status)),'An exercise-owned rack power task failed or terminated.');
     if(new Set(owned.filter(task=>task.status==='Succeeded').map(task=>task.id)).size===taskIds.size)break;
     requireState(Date.now()<powerDeadline,'The selected rack did not report success for every submitted power task.');
     await page.waitForTimeout(5000);
    }
    const allocationIds=[...new Set(Object.values(report.mutations).filter(m=>m.resource==='allocation'&&m.state==='accepted'&&m.id).map(m=>m.id))];
    requireState(allocationIds.length===2,'The course requires separate owned compute and IP allocations.');
    const allocationTypes=[];
    for(const allocationId of allocationIds){
     const allocation=await read('get-allocation',{}, {allocationId});
     requireState(allocation.status==='Registered'&&allocation.siteId===inputs.siteId&&allocation.allocationConstraints?.length===1,'Each owned allocation must be Registered at this site with one constraint.');
     allocationTypes.push(allocation.allocationConstraints[0].resourceType);
    }
    requireState(allocationTypes.includes('InstanceType')&&allocationTypes.includes('IPBlock'),'Registered allocations must cover both compute and IP space.');
    for(const id of ['get-allocation','get-vpc','get-subnet','get-operating-system','get-ssh-key-group']){
     const resource=await read(id);
     const expectedStatus=id==='get-allocation'?'Registered':id==='get-ssh-key-group'?'Synced':'Ready';
     requireState(resource.status===expectedStatus,id+' resource is not '+expectedStatus+'.');
     if(id==='get-ssh-key-group')requireState(resource.siteAssociations?.some(a=>a.site?.id===inputs.siteId&&a.status==='Synced'),'Workshop SSH key group is not Synced to the selected site.');
     if(id==='get-operating-system'&&resource.type==='TemplatedIpxe'){
      // REST 956544eb omits templated OS associations from the detail GET;
      // its list GET carries the current associations for every OS type.
      const systems=await read('get-all-operating-system');
      const system=Array.isArray(systems)&&systems.find(os=>os.id===resource.id);
      requireState(system?.siteAssociations?.some(a=>a.site?.id===inputs.siteId&&a.status==='Synced'),'Workshop templated OS is not Synced to the selected site.');
     }
    }
    const interfaces=await read('get-all-interface');
    requireState(Array.isArray(interfaces)&&interfaces.length>0&&interfaces.every(i=>i.instanceId===instance.id&&i.status==='Ready'),'Workshop instance interfaces are not Ready.');
    report.terminalVerification='passed';
    delete report.terminalFailure;
    report.complete=report.requestsAccepted&&!browserErrors.length&&!foreignRequests.length;
   }catch(error){report.terminalVerification='failed';report.terminalFailure=error.message;}
   report.browserErrors=browserErrors;report.foreignRequests=foreignRequests;
  }
  save();console.log(JSON.stringify({report:output,required:report.requiredOperations.length,accepted:Object.values(report.operations).filter(x=>x==='accepted').length,complete:report.complete}));
  if(!report.complete)process.exitCode=1;
 }catch(error){report.fatal=error.message;save();throw error;}
 finally{await browser.close();}
})().catch(error=>{console.error(error.message);process.exitCode=1;});
