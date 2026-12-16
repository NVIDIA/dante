// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
'use strict';
(()=>{
 const conf=window.DSX_WORKSHOP_CONFIG||{},C=window.NICO_CONTRACT,D=window.WORKSHOP_EXAMPLE;
 // Browser simulation is retained separately, but never selected by the course.
 // Ignore legacy configuration and stored transport preferences.
 const live=()=>true,ids={org:conf.organization||'REPLACE_WITH_ORG'},errors=[];
 const missing=name=>'REPLACE_WITH_'+name.replace(/([a-z])([A-Z])/g,'$1_$2').toUpperCase();
 function base(){const u=new URL(conf.apiBaseUrl||'/proxy/nico-rest',location.origin);if(u.origin!==location.origin)throw Error('Workshop APIs must use the same-origin DSX Simulation Lab proxy.');return u.href.replace(/\/$/,'');}
 const rackMembers={
  expectedSwitchId:{resource:'expected-switch',serial:'switchSerialNumber'},
  expectedPowerShelfId:{resource:'expected-power-shelf',serial:'shelfSerialNumber'}
 };
 function binding(name,context={}){
  const member=rackMembers[name];
  if(member&&conf.fixtureInventory?.[member.resource]){
   const selected=conf.fixtureInventory[member.resource][(Number(context.device)||1)-1];
   if(!selected||conf.fixtureError)return missing(name);
   const rows=ids[member.resource]||[];
   const matches=rows.filter(row=>row[member.serial]===selected[member.serial]&&
    row.bmcMacAddress?.toLowerCase()===selected.bmcMacAddress?.toLowerCase()&&
    row.rackId===(selected.rackId||rackKey()));
   return unique(matches)?.id||missing(name);
  }
  const index=Math.max(0,(Number(context.host)||1)-1);
  if(name==='dpuMachineId')return ids.hostDpus?.[index]?.[(Number(context.dpu)||1)-1]||missing(name);
  const collections={machineId:'hostIds',expectedMachineId:'expectedMachineIds'};
  return collections[name]?ids[collections[name]]?.[index]||missing(name):ids[name]||missing(name);
 }
 function remap(value,context={}){
  if(value==='REPLACE_WITH_TENANT_CIDR')return ids.tenantIPv4CIDR||value;
  if(Array.isArray(value))return value.map(v=>remap(v,context));
  if(value&&typeof value==='object')return Object.fromEntries(Object.entries(value).map(([k,v])=>{
   const scalar={siteId:'siteId',tenantId:'tenantId',vpcId:'vpcId',vpcPrefixId:'vpcPrefixId',subnetId:'subnetId',ipBlockId:'ipBlockId',ipv4BlockId:'ipv4BlockId',instanceTypeId:'instanceTypeId',operatingSystemId:'operatingSystemId',networkSecurityGroupId:'networkSecurityGroupId',ipxeTemplateId:'ipxeTemplateId',rackId:'rackLabel'};
   const plural={siteIds:'siteId',sshKeyIds:'sshKeyId',sshKeyGroupIds:'sshKeyGroupId'};
   if(scalar[k])return[k,binding(scalar[k])];
   if(k==='machineIds'&&Array.isArray(v))return[k,v.map((old,i)=>{
    const slot=window.NVL72.hosts.findIndex(h=>h.id===old);
    return binding('machineId',{host:slot>=0?slot+1:(Number(context.host)||1)+i});
   })];
   if(plural[k]&&Array.isArray(v))return[k,v.map(()=>binding(plural[k]))];
   if(k==='resourceTypeId')return[k,binding(value.resourceType==='IPBlock'?'providerIpBlockId':'instanceTypeId')];
   return[k,remap(v,context)];
  }));
  const pairs=[[D?.site?.id,ids.siteId||missing('siteId')],[D?.tenantId,ids.tenantId||missing('tenantId')],[D?.accountId,ids.accountId||missing('accountId')],[D?.ipBlockId,ids.ipBlockId||missing('ipBlockId')],[D?.ipxeTemplateId,ids.ipxeTemplateId||missing('ipxeTemplateId')]];
  for(const [index,tray] of (window.NVL72?.hosts||[]).entries()){
   pairs.push([tray.id,binding('machineId',{host:index+1})],[tray.expectedId,binding('expectedMachineId',{host:index+1})]);
   tray.dpus.forEach((dpu,slot)=>pairs.push([dpu.id,binding('dpuMachineId',{host:index+1,dpu:slot+1})]));
  }
  const aliases={site:'siteId',tenant:'tenantId',machine:'machineId',rack:'rackLabel',type:'instanceTypeId',os:'operatingSystemId',instance:'instanceId',vpc:'vpcId',block:'ipBlockId',network:'vpcPrefixId',allocation:'allocationId',security:'networkSecurityGroupId',key:'sshKeyId',keyGroup:'sshKeyGroupId'};
  for(const [key,name]of Object.entries(aliases))if(window.LAB_IDS?.[key])pairs.push([window.LAB_IDS[key],binding(name)]);
  return pairs.find(([old])=>old!==undefined&&value===old)?.[1]??value;
 }
 function prepare(id,example){
  const prepared={...example,params:example.params.map(p=>({...p,value:p.in==='path'?binding(p.name==='id'&&C.operations[id].resource==='rack'?'rackId':p.name==='id'&&C.operations[id].resource==='expected-rack'?'expectedRackId':p.name,example.context):p.required?(/Id$|ID$/.test(p.name)?binding(p.name,example.context):p.value):p.name==='siteId'&&ids.siteId?ids.siteId:p.name==='pageSize'&&inventoryPaths.has(C.operations[id].resource)?'100':''})),body:remap(example.body,example.context)};
  if(id.startsWith('create-expected-')){
   const kind=id.slice('create-'.length),index=kind==='expected-machine'?Math.max(0,(Number(example.context?.host)||1)-1):Math.max(0,(Number(example.context?.device)||1)-1);
   const fixture=conf.fixtureInventory?.[kind]?.[index];
   if(fixture)prepared.body={...fixture,siteId:binding('siteId'),...(kind==='expected-rack'?{}:{defaultBmcUsername:missing('labBmcUsername'),defaultBmcPassword:missing('labBmcPassword')})};
  }
  // Old fixture exports must not silently restore the retired non-DPF path.
  if(id==='create-expected-machine'&&prepared.body)prepared.body.isDpfEnabled=true;
  // Preserve authored NVOS identities when loading older prepared fixtures.
  if(id==='create-expected-switch'&&prepared.body?.nvosMacAddresses&&!prepared.body.nvosInterfaces){
   prepared.body.nvosInterfaces=prepared.body.nvosMacAddresses.map((macAddress,index)=>({macAddress,isPrimary:index===0}));
   delete prepared.body.nvosMacAddresses;
  }
  if(id==='create-instance-type'&&prepared.body){
   const machine=ids.machines?.find(m=>m.id===binding('machineId',example.context));
   const capabilities=machine?.machineCapabilities||machine?.capabilities;
   if(Array.isArray(capabilities)&&capabilities.length){
    prepared.body.name='workshop-arm64-compute';
    prepared.body.machineCapabilities=capabilities.map(c=>Object.fromEntries(['type','name','frequency','capacity','count'].filter(k=>c[k]!==undefined&&c[k]!==null).map(k=>[k,c[k]])));
   }
  }
  if(id==='create-instance'&&typeof prepared.body?.userData==='string'&&ids.sshPublicKey){
   prepared.body.userData=prepared.body.userData.replace('REPLACE_WITH_TENANT_SSH_PUBLIC_KEY',()=>JSON.stringify(ids.sshPublicKey));
  }
  if(['create-operating-system','create-ssh-key','create-ssh-key-group'].includes(id)&&prepared.body?.name&&ids.siteId){
   const prefix='workshop-'+ids.siteId+'-';
   if(!prepared.body.name.startsWith(prefix))prepared.body.name=prefix+prepared.body.name;
  }
  return prepared;
 }
 const fixtureRack=()=>{const racks=conf.fixtureInventory?.['expected-rack'];return racks?.length===1?racks[0]:undefined;};
 const rackKey=()=>fixtureRack()?.rackId||fixtureRack()?.name;
 const storageScope=()=>ids.org+':'+(ids.siteId||'unresolved:'+(conf.siteName||''))+(rackKey()?':rack:'+encodeURIComponent(rackKey()):'');
 const stateKey=()=> 'dante-workshop-resources:v1:'+storageScope();
 const unique=rows=>rows.length===1?rows[0]:undefined;
 const savedKeys=['instanceTypeId','allocationId','vpcId','vpcPrefixId','subnetId','operatingSystemId','sshKeyId','sshPublicKey','sshKeyGroupId','networkSecurityGroupId','instanceId','ipAllocationId','allocatedBlockId'];
 function persist(){try{localStorage.setItem(stateKey(),JSON.stringify(Object.fromEntries(savedKeys.filter(k=>ids[k]).map(k=>[k,ids[k]]))));}catch{}}
 function restore(){try{const saved=JSON.parse(localStorage.getItem(stateKey())||'{}');for(const k of savedKeys)if(typeof saved[k]==='string'&&saved[k])ids[k]=saved[k];}catch{}}
 const inventoryPaths=new Set(['machine','dpu','expected-machine','rack','expected-rack','ipblock','expected-switch','expected-power-shelf']);
 function captureInventory(resource,rows){
  if(!Array.isArray(rows))return;
  const scoped=rows.filter(row=>row?.id&&(!row.siteId||row.siteId===ids.siteId));
  if(resource==='machine'||resource==='expected-machine'||resource==='dpu'){
   if(resource==='machine')ids.machines=scoped;
   else if(resource==='dpu')ids.dpus=scoped;
   else ids.expectedMachines=scoped;
   const expected=ids.expectedMachines||[];
   const authored=conf.fixtureInventory?.['expected-machine']||[];
   const expectedFor=host=>expected.find(row=>row.machineId===host.id);
   const ordered=[...(ids.machines||[])].sort((a,b)=>a.id.localeCompare(b.id));
   const declared=authored.map(f=>unique(expected.filter(e=>{
    if(f.bmcMacAddress&&f.bmcMacAddress.toLowerCase()!==e.bmcMacAddress?.toLowerCase())return false;
    if(f.chassisSerialNumber&&f.chassisSerialNumber!==e.chassisSerialNumber)return false;
    return f.bmcMacAddress||f.chassisSerialNumber||(f.name&&f.name===e.name);
   })));
   const hosts=authored.length?authored.map((f,i)=>{
    const association=declared[i]?.machineId;
    if(association)return unique(ordered.filter(h=>h.id===association&&(!f.chassisSerialNumber||!h.serialNumber||h.serialNumber===f.chassisSerialNumber)));
    if(f.bmcMacAddress||f.chassisSerialNumber)return undefined;
    return unique(ordered.filter(h=>f.name&&h.name===f.name));
   }):conf.fixtureError||rackKey()?[]:ordered;
   ids.hostIds=hosts.map(row=>row?.id);
   ids.hostDpus=hosts.map((host,index)=>{
    const serials=authored[index]?.fallbackDPUSerialNumbers;
    if(!host||!serials?.length)return host?.associatedDpuMachineIds||[];
    const attached=(ids.dpus||[]).filter(dpu=>dpu.hostMachineId===host.id);
    return serials.map(serial=>unique(attached.filter(dpu=>dpu.dmiData?.productSerial===serial))?.id);
   });
   ids.expectedMachineIds=hosts.map((row,i)=>declared[i]?.id||(row&&expectedFor(row)?.id));
  }else if(resource==='expected-switch'||resource==='expected-power-shelf'){
   ids[resource]=scoped;
  }else if(resource==='rack'||resource==='expected-rack'){
   const target=rackKey();
   const matches=target?scoped.filter(r=>r.rackId?r.rackId===target:r.id===target||r.name===target):scoped;
   const row=conf.fixtureError||(!target&&conf.fixtureInventory?.['expected-rack']?.length)?undefined:unique(matches);
   ids[resource==='rack'?'rackId':'expectedRackId']=row?.id;
   ids.rackLabel=target||row?.rackId||row?.name||row?.id;
  }else if(resource==='ipblock'){
   ids.blocks=scoped;
   const provider=scoped.filter(b=>!b.tenantId),tenant=scoped.filter(b=>ids.tenantId&&b.tenantId===ids.tenantId);
   ids.providerIpBlockId=provider.length===1?provider[0].id:undefined;
   const allocated=ids.ipAllocationId?tenant.filter(b=>b.id===ids.allocatedBlockId):tenant;
   ids.ipBlockId=unique(allocated)?.id;
   const ipv4=unique(allocated.filter(b=>b.protocolVersion==='IPv4'));
   ids.ipv4BlockId=ipv4?.id;
   ids.tenantIPv4CIDR=ipv4?.siteId===ids.siteId&&ipv4.status==='Ready'&&ipv4.prefix&&Number.isInteger(ipv4.prefixLength)
    ?ipv4.prefix+'/'+ipv4.prefixLength:undefined;
  }
 }
 async function read(url,options={}){
  for(let attempt=0;attempt<2;attempt++){
   try{
    const response=await fetch(url,{...options,credentials:'same-origin',redirect:'error',signal:AbortSignal.timeout(60000)});
    const text=await response.text();
    if(attempt===0&&[502,503,504].includes(response.status))continue;
    return {response,text};
   }catch(error){
    if(attempt===1||!['TimeoutError','AbortError'].includes(error.name))throw error;
   }
  }
 }
 async function request(id,request){
  if(id==='create-expected-machine'&&request.body?.isDpfEnabled!==true||id==='update-expected-machine'&&Object.hasOwn(request.body||{},'isDpfEnabled')&&request.body.isDpfEnabled!==true)throw Error('The workshop requires isDpfEnabled: true. Non-DPF host provisioning is disabled.');
  if(conf.services?.nico?.enabled===false)throw Error('The NICo proxy is disabled in this workspace.');
  const op=C.operations[id],url=new URL(window.CrudWorkbench.requestUrl(id,request.params,request.base||base()));
  const root=base();
  if(url.origin!==location.origin||!url.href.startsWith(root+'/'))throw Error('Use the configured same-origin NICo proxy base URL.');
  if(/REPLACE_WITH_|\{[^}]+\}/.test(decodeURIComponent(url.href))||/REPLACE_WITH_/.test(JSON.stringify(request.body)))throw Error('Fill in the request parameters and body with current resource IDs before sending.');
  const controller=new AbortController(),timer=setTimeout(()=>controller.abort(),60000);
  try{
   const options={method:op.method,credentials:'same-origin',redirect:'error',headers:{Accept:'application/json'}};
   if(request.body!=null&&op.method!=='GET'){options.headers['Content-Type']='application/json';options.body=JSON.stringify(request.body);}
   let response,text;
   if(op.method==='GET')({response,text}=await read(url.href,options));
   else{response=await fetch(url.href,{...options,signal:controller.signal});text=await response.text();}
   let body=null;try{body=text?JSON.parse(text):null;}catch{body=text;}
   const selectedSite=ids.siteId&&url.searchParams.get('siteId')===ids.siteId;
   const fullList=selectedSite&&[...url.searchParams.keys()].every(k=>['siteId','pageSize','includeRelation','includeComponents','includeMetadata'].includes(k));
   if(response.ok&&(id==='get-all-'+op.resource||id==='get-all-dpu-machines')&&inventoryPaths.has(op.resource)&&fullList){
    const rows=body?.data||body;
    if(Array.isArray(rows)&&rows.length<Number(url.searchParams.get('pageSize')||20))captureInventory(op.resource,rows);
   }
   if(response.ok&&id==='create-expected-machine'&&body?.id&&request.body?.siteId===ids.siteId&&(!body.siteId||body.siteId===ids.siteId)){
    const rows=(ids.expectedMachines||[]).filter(row=>row.id!==body.id);
    captureInventory('expected-machine',[...rows,{id:body.id,name:body.name||request.body.name,bmcMacAddress:body.bmcMacAddress||request.body.bmcMacAddress,bmcIpAddress:body.bmcIpAddress,chassisSerialNumber:body.chassisSerialNumber||request.body.chassisSerialNumber,machineId:body.machineId}]);
   }
   if(id==='delete-expected-machine'&&response.status===204){
    const deleted=request.params.find(p=>p.name==='expectedMachineId')?.value;
    captureInventory('expected-machine',(ids.expectedMachines||[]).filter(row=>row.id!==deleted));
   }
   const ownedResponse=(!body?.siteId||body.siteId===ids.siteId)&&(!request.body?.siteId||request.body.siteId===ids.siteId)&&(!url.searchParams.has('siteId')||selectedSite);
   if(response.ok&&ownedResponse&&(op.resource==='expected-switch'||op.resource==='expected-power-shelf')){
    if(op.method==='POST'&&body?.id&&request.body?.siteId===ids.siteId){
     const prior=(ids[op.resource]||[]).filter(row=>row.id!==body.id);
     captureInventory(op.resource,[...prior,{...request.body,...body}].map(row=>({
      id:row.id,siteId:row.siteId,rackId:row.rackId,bmcMacAddress:row.bmcMacAddress,
      switchSerialNumber:row.switchSerialNumber,shelfSerialNumber:row.shelfSerialNumber
     })));
    }
    if(op.method==='DELETE'&&response.status===204){
     const key=op.resource==='expected-switch'?'expectedSwitchId':'expectedPowerShelfId';
     const deleted=request.params.find(p=>p.name===key)?.value;
     captureInventory(op.resource,(ids[op.resource]||[]).filter(row=>row.id!==deleted));
    }
   }
   if(response.ok&&ownedResponse&&id==='create-expected-rack'&&body?.rackId===rackKey()&&body.id){
    captureInventory('expected-rack',[body]);
   }
   if(response.ok&&ownedResponse&&id==='create-ssh-key'&&body?.id&&typeof request.body?.publicKey==='string'){
    ids.sshPublicKey=request.body.publicKey.trim();
   }
   if(response.ok&&ownedResponse&&id!=='create-instance-type-machine-association'&&body&&typeof body==='object'&&!Array.isArray(body)&&body.id){const param={'instance/type':'instanceTypeId','expected-machine':'expectedMachineId','expected-switch':'expectedSwitchId','expected-power-shelf':'expectedPowerShelfId',allocation:'allocationId',vpc:'vpcId','vpc-prefix':'vpcPrefixId',subnet:'subnetId','operating-system':'operatingSystemId',instance:'instanceId',sshkey:'sshKeyId',sshkeygroup:'sshKeyGroupId','network-security-group':'networkSecurityGroupId'}[op.resource];if(param){if(op.method==='DELETE')delete ids[param];else ids[param]=body.id;}}
   if(response.ok&&ownedResponse&&id==='create-allocation'&&body?.id&&request.body?.siteId===ids.siteId&&request.body?.tenantId===ids.tenantId&&request.body?.allocationConstraints?.some(c=>c.resourceType==='IPBlock')){
    ids.ipAllocationId=body.id;
    delete ids.allocatedBlockId;
   }
   if(response.ok&&ownedResponse&&['create-allocation','get-allocation'].includes(id)&&ids.ipAllocationId&&body?.id===ids.ipAllocationId&&body.siteId===ids.siteId&&body.tenantId===ids.tenantId){
    ids.allocatedBlockId=unique((body.allocationConstraints||[]).filter(c=>c.resourceType==='IPBlock'))?.derivedResourceId;
   }
   if(response.ok&&op.method==='DELETE'&&response.status!==202&&op.resource==='allocation'&&request.params.some(p=>p.name==='allocationId'&&p.value===ids.ipAllocationId)){
    delete ids.ipAllocationId;delete ids.allocatedBlockId;
   }
   if(response.ok&&op.resource==='allocation'&&ids.blocks)captureInventory('ipblock',ids.blocks);
   if(response.ok&&op.method==='DELETE'&&response.status!==202){
    if(op.resource==='sshkey'&&request.params.some(p=>p.name==='sshKeyId'&&p.value===ids.sshKeyId))delete ids.sshPublicKey;
    const parameter={'vpc':'vpcId','vpc-prefix':'vpcPrefixId','subnet':'subnetId','instance/type':'instanceTypeId',allocation:'allocationId','operating-system':'operatingSystemId',instance:'instanceId',sshkey:'sshKeyId',sshkeygroup:'sshKeyGroupId','network-security-group':'networkSecurityGroupId'}[op.resource];
    if(parameter&&request.params.some(p=>p.name===parameter&&p.value===ids[parameter]))delete ids[parameter];
   }
   if(response.ok)persist();
   return {status:response.status,body,headers:Object.fromEntries(response.headers.entries())};
  }catch(error){if(op.method==='GET'&&['TimeoutError','AbortError'].includes(error.name))throw Error('The NICo read timed out.');throw Error(error.name==='AbortError'?'Request timed out. Its outcome is unknown; inspect the resource before retrying.':error.message);}finally{clearTimeout(timer);}
 }
 async function discover(){
  if(!live())return;
  const root=base()+'/v2/org/'+encodeURIComponent(ids.org)+'/nico/';
  async function load(path,scoped=false){
   const rows=[],seen=new Set();
   for(let page=1;;page++){
    const url=new URL(root+path);
    if(scoped){
     url.searchParams.set('siteId',ids.siteId);
     url.searchParams.set('pageSize','100');
     url.searchParams.set('pageNumber',String(page));
    }
    const {response,text}=await read(url.href);
    if(!response.ok)throw Error(path+': HTTP '+response.status);
    const value=JSON.parse(text),batch=value?.data||value;
    if(!scoped)return batch;
    if(!Array.isArray(batch))throw Error(path+' did not return a list');
    for(const row of batch){
     if(!row.id||seen.has(row.id))throw Error(path+' returned missing or repeated inventory IDs');
     seen.add(row.id);rows.push(row);
    }
    if(batch.length<100)return rows;
   }
  }
  try{
   const sites=await load('site'),matches=conf.siteName?sites.filter(s=>s.name===conf.siteName):sites;
   if(matches.length!==1)throw Error('Choose exactly one live workshop site; configure workshop.site_name.');
   ids.siteId=matches[0].id;
  }catch(e){errors.push(e.message);return;}
  restore();
  const reads=[['tenant/current',v=>ids.tenantId=v.id],['tenant/account',v=>{if(v.length===1)ids.accountId=v[0].id;}],['ipxe-template',v=>{const t=v.find(x=>x.name==='kernel-initrd');if(t)ids.ipxeTemplateId=t.id;}],...[...inventoryPaths].map(path=>[path,v=>captureInventory(path,v)])];
  await Promise.all(reads.map(async([path,store])=>{try{store(await load(path,inventoryPaths.has(path)));}catch(e){errors.push(e.message);}}));
  if(ids.blocks)captureInventory('ipblock',ids.blocks);
 }
 function responseNote(id,response){
  if(response.status>=400)return 'Request rejected. Review the response and its resource dependencies.';
  if(response.body==null)return 'The API returned no response body.';
  if(['validate-racks','validate-rack'].includes(id)&&['matchCount','missingCount','unexpectedCount','mismatchCount','totalDiffs'].every(key=>response.body[key]===0))return 'The API reported zero matches and zero differences. This does not establish that inventory passed validation. Check registered racks and their individual validation reports.';
  if(Array.isArray(response.body)&&response.body.length===0)return 'The API returned an empty list for these parameters. Check the selected site and filters; an empty list does not establish infrastructure readiness.';
  return 'Live API response. No simulated results were substituted.';
 }
 function revealResponse(container){
  const panel=container.querySelector('.simulation-result');
  panel?.scrollIntoView({block:'nearest',inline:'nearest'});
  panel?.focus({preventScroll:true});
 }
 const infraDetails={
  site:['sites','site','siteId'],'site-explorer/endpoint':['sites','site','siteId'],
  machine:['machines','machine','machineId'],
  'tenant/account':['tenants','tenant','accountId'],
  'instance/type':['tenants','instanceType','instanceTypeId'],
  allocation:['tenants','allocation','allocationId'],
  instance:['instances','instance','instanceId'],
  vpc:['network','vpc','vpcId'],
  subnet:['network','subnet','subnetId'],
  'vpc-prefix':['network','vpcPrefix','vpcPrefixId'],
  'operating-system':['configuration','os','operatingSystemId'],
  sshkeygroup:['configuration','ssh','sshKeyGroupId']
 };
 const infraHardware={
  'expected-rack':'expectedRacks','expected-machine':'expectedMachines',
  'expected-switch':'expectedSwitches','expected-power-shelf':'expectedPowerShelves',rack:'racks'
 };
 const infraLists={
  'infrastructure-provider/current':'tenants','tenant/current':'tenants',
  ipblock:'network','network-security-group':'network',
  'ipxe-template':'configuration',sshkey:'configuration'
 };
 function infraHref(id,request={},result,context={}){
  const ui=new URL(conf.nicoUIPath||'/nico-ui/',location.origin);
  if(ui.origin!==location.origin||!['http:','https:'].includes(ui.protocol))return '';
  const resource=C.operations[id]?.resource;
  const target=infraDetails[resource];
  const hardware=infraHardware[resource];
  const clean=value=>typeof value==='string'&&value&&!value.startsWith('REPLACE_WITH_')&&!/[\u0000-\u001f\u007f]/.test(value)?value:'';
  const param=(name,where)=>clean(request.params?.find(p=>p.name===name&&p.in===where)?.value);
  const data=result?.status>=200&&result.status<300?result.body?.data??result.body:null;
  const row=data&&!Array.isArray(data)&&typeof data==='object'?data:null;
  const selectedSite=param('siteId','query')||clean(request.body?.siteId)||clean(ids.siteId);
  const site=resource==='site'?(param('siteId','path')||clean(row?.id)||selectedSite):selectedSite;
  const rowId=(!row?.siteId||row.siteId===site)&&!id?.includes('association')&&
   !(resource==='rack'&&!['get-rack'].includes(id))?clean(row?.id):'';
  let segments=[target?.[0]||(hardware?'hardware':infraLists[resource]||'overview')];
  if(resource==='dpu'){
   const host=param('hostMachineId','path')||param('machineId','path')||param('hostMachineId','query')||
    ((!row?.siteId||row.siteId===site)?clean(row?.hostMachineId):'')||clean(binding('machineId',context));
   segments=host?['machines','machine',host]:['machines'];
  }else if(target||hardware){
   const lookup=param(target?.[2]||(resource==='expected-machine'?'expectedMachineId':'rackId'),'path')||param('id','path');
   const resourceId=C.operations[id]?.method==='DELETE'?'':lookup||rowId||(target?.[1]==='site'?site:'');
   if(hardware)segments.push(hardware);
   if(resourceId)segments.push(...(target?[target[1],resourceId]:[resourceId]));
  }
  ui.hash=segments.map(encodeURIComponent).join('/')+(site?'?'+new URLSearchParams({site}):'');
  return ui.href;
 }
 function bindInfraLink(container,id,request,result,context){
  const link=container?.querySelector('[data-infra-link]');
  if(!link)return;
  const href=infraHref(id,request,result,context);
  link.hidden=!href;
  if(href)link.href=href;else link.removeAttribute('href');
 }
 function controls(){return '<span class="tag">Live via DSX Simulation Lab</span><small>Requests use the deployed lab. Writes change live resources.</small>';}
 function bindControls(){}
 async function refreshHostInventory(){
  for(const id of ['get-all-expected-machine','get-all-machine','get-all-dpu-machines']){
   const prepared=prepare(id,{params:window.CrudWorkbench.parameters(id),context:{}});
   const response=await request(id,prepared);
   if(response.status!==200)throw Error('Unable to refresh host inventory (HTTP '+response.status+').');
  }
 }
 function expectedRackRequest(){
  const rack=fixtureRack();
  if(conf.fixtureError||!ids.siteId||!rackKey()||!rack)return null;
  const id='create-expected-rack';
  const request=prepare(id,{params:window.CrudWorkbench.parameters(id),body:null});
  // Core derives the profile from the rack's prepared group.
  request.body={siteId:ids.siteId,rackId:rackKey(),name:rack.name||rackKey()};
  return request;
 }
 async function existingExpectedRack(){
  if(!expectedRackRequest())throw Error('Select a site with exactly one prepared expected rack.');
  const matches=(await readExpectedInventory('expected-rack')).filter(row=>(row.rackId||row.name)===rackKey());
  const row=unique(matches);
  const profile=fixtureRack().rackProfileId;
  if(matches.length&&(!row||(profile&&row.rackProfileId!==profile))){
   throw Error('The selected rack ID has a conflicting declaration. Check the rack profile before continuing.');
  }
  captureInventory('expected-rack',matches);
  return row||null;
 }
 function expectedMachineBatch(){
  if(conf.fixtureError)return [];
  const id='create-expected-machine';
  return (conf.fixtureInventory?.['expected-machine']||[]).map((_,i)=>
   prepare(id,{params:window.CrudWorkbench.parameters(id),body:null,context:{host:i+1}}));
 }
 async function expectedMachineEntries(){
  const batch=expectedMachineBatch();
  const uniqueField=values=>values.every(Boolean)&&new Set(values).size===batch.length;
  const machines=batch.map(entry=>entry.body);
  const mac=row=>row.bmcMacAddress?.toLowerCase();
  if(!ids.siteId||!machines.length||!uniqueField(machines.map(row=>row.name))||
     !uniqueField(machines.map(mac))||!uniqueField(machines.map(row=>row.chassisSerialNumber))){
   throw Error('The selected site requires a prepared equipment inventory with unique host names, BMC MAC addresses and chassis serials.');
  }
  const existing=await readExpectedInventory('expected-machine');
  captureInventory('expected-machine',existing);
  return batch.map(entry=>{
   const host=entry.body;
   const matches=existing.filter(row=>row.name===host.name||mac(row)===mac(host)||row.chassisSerialNumber===host.chassisSerialNumber);
   const match=unique(matches);
   const serials=match?.fallbackDPUSerialNumbers,desired=host.fallbackDPUSerialNumbers;
   const sameDPUs=serials===undefined||(Array.isArray(serials)&&Array.isArray(desired)&&
    serials.length===desired.length&&new Set(desired).size===desired.length&&desired.every(serial=>serials.includes(serial)));
   const same=sameDPUs&&match?.id&&match.name===host.name&&mac(match)===mac(host)&&match.chassisSerialNumber===host.chassisSerialNumber&&
    match.isDpfEnabled===true&&(!host.rackId||match.rackId===host.rackId);
   return {entry,match:same?match:null,conflict:matches.length>0&&!same};
  });
 }
 async function readExpectedInventory(resource){
  const id='get-all-'+resource,existing=[],seen=new Set();
  for(let page=1;;page++){
   const list=prepare(id,{params:window.CrudWorkbench.parameters(id),body:null});
   for(const param of list.params){
    if(param.name==='pageNumber')param.value=String(page);
    if(param.name==='pageSize')param.value='100';
   }
   const result=await request(id,list);
   const rows=result.body?.data||result.body;
   if(result.status!==200||!Array.isArray(rows))throw Error('Unable to check '+resource+' inventory (HTTP '+result.status+').');
   for(const row of rows){
    if(!row.id||seen.has(row.id))throw Error('Expected inventory changed while loading. Refresh and try again.');
    seen.add(row.id);
   }
   existing.push(...rows.filter(row=>row.siteId===ids.siteId));
   if(rows.length<100)break;
  }
  return existing;
 }
 let changingExpectedMachines=false;
 async function declareExpectedMachines(username,password){
  if(changingExpectedMachines)throw Error('A rack declaration change is already running.');
  changingExpectedMachines=true;
  try{
   const entries=await expectedMachineEntries();
   if(entries.some(({match,conflict})=>!match&&!conflict)&&(!username?.trim()||!password)){
    throw Error('Enter the lab BMC username and password to submit the undeclared hosts.');
   }
   const results=[];
   for(const {entry,match,conflict} of entries){
    const {name}=entry.body;
    if(match)results.push({name,outcome:'already declared',id:match.id});
    else if(conflict)results.push({name,outcome:'conflict',message:'An existing record uses this host identity with different equipment, placement or DPF settings.'});
    else{
     const body={...entry.body,defaultBmcUsername:username,defaultBmcPassword:password};
     try{
      const {status,body:response}=await request('create-expected-machine',{...entry,body});
      results.push(status===201&&response?.id&&(!response.siteId||response.siteId===ids.siteId)
       ? {name,outcome:'created',status,id:response.id}
       : {name,outcome:'check required',status});
     }catch{
      results.push({name,outcome:'check required',message:'Request outcome could not be confirmed. Check inventory before retrying.'});
     }
    }
   }
   return results;
  }finally{changingExpectedMachines=false;}
 }
 async function expectedMachineDeletionPreview(){
  return (await expectedMachineEntries()).map(({entry,match,conflict})=>({
   name:entry.body.name,id:match?.id,conflict
  }));
 }
 async function undeclareExpectedMachines(preview){
  if(changingExpectedMachines)throw Error('A rack declaration change is already running.');
  changingExpectedMachines=true;
  try{
   const current=await expectedMachineDeletionPreview();
   const reviewed=new Map(preview.map(({name,id})=>[name,id]));
   if(current.length!==reviewed.size||current.some(({name,id,conflict})=>
    conflict||!reviewed.has(name)||(id&&id!==reviewed.get(name)))){
    throw Error('The rack declarations changed or contain a conflicting record. Review the DELETE requests again.');
   }
   const id='delete-expected-machine',results=[];
   for(const host of current){
    if(!host.id){
     results.push({name:host.name,outcome:'already undeclared'});
     continue;
    }
    const deletion=prepare(id,{params:window.CrudWorkbench.parameters(id),body:null});
    deletion.params.find(param=>param.name==='expectedMachineId').value=host.id;
    try{
     const result=await request(id,deletion);
     results.push({name:host.name,id:host.id,status:result.status,outcome:result.status===204?'deleted':'check required'});
    }catch{
     results.push({name:host.name,id:host.id,outcome:'check required'});
    }
   }
   return results;
  }finally{changingExpectedMachines=false;}
 }
 function hasExpectedHost(context){
  return (ids.expectedMachines||[]).some(row=>row.id===binding('expectedMachineId',context));
 }
 function hostBmcAddress(context){
  return (ids.expectedMachines||[]).find(row=>row.id===binding('expectedMachineId',context))?.bmcIpAddress;
 }
 window.WorkshopApi={refreshHostInventory,expectedRackRequest,existingExpectedRack,expectedMachineBatch,declareExpectedMachines,expectedMachineDeletionPreview,undeclareExpectedMachines,hasExpectedHost,hostBmcAddress,storageScope,isLive:live,prepare,request,binding,responseNote,revealResponse,bindInfraLink,controls,bindControls,errors,ready:discover(),services:conf.services||{}};
})();
