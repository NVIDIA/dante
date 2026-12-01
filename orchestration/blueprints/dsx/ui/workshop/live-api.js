// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
'use strict';
(()=>{
 const conf=window.DSX_WORKSHOP_CONFIG||{},C=window.NICO_CONTRACT,D=window.DSX_DEPLOYMENT;
 // Browser simulation is retained separately, but never selected by the course.
 // Ignore legacy configuration and stored transport preferences.
 const live=()=>true,ids={org:conf.organization||'REPLACE_WITH_ORG'},errors=[];
 const missing=name=>'REPLACE_WITH_'+name.replace(/([a-z])([A-Z])/g,'$1_$2').toUpperCase();
 function base(){const u=new URL(conf.apiBaseUrl||'/proxy/nico-rest',location.origin);if(u.origin!==location.origin)throw Error('Workshop APIs must use the same-origin DSX Simulation Lab proxy.');return u.href.replace(/\/$/,'');}
 function binding(name,context={}){
  const index=Math.max(0,(Number(context.host)||1)-1);
  const collections={machineId:'hostIds',dpuMachineId:'dpuIds',expectedMachineId:'expectedMachineIds'};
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
    const slot=D?.hostIds?.indexOf(old)??-1;
    return binding('machineId',{host:slot>=0?slot+1:(Number(context.host)||1)+i});
   })];
   if(plural[k]&&Array.isArray(v))return[k,v.map(()=>binding(plural[k]))];
   if(k==='resourceTypeId')return[k,binding(value.resourceType==='IPBlock'?'providerIpBlockId':'instanceTypeId')];
   return[k,remap(v,context)];
  }));
  const pairs=[[D?.site?.id,ids.siteId||missing('siteId')],[D?.tenantId,ids.tenantId||missing('tenantId')],[D?.accountId,ids.accountId||missing('accountId')],[D?.ipBlockId,ids.ipBlockId||missing('ipBlockId')],[D?.ipxeTemplateId,ids.ipxeTemplateId||missing('ipxeTemplateId')]];
  for(const key of ['hostIds','dpuIds','expectedMachineIds'])for(const [i,old]of (D?.[key]||[]).entries())pairs.push([old,ids[key]?.[i]||missing(key)]);
  const aliases={site:'siteId',tenant:'tenantId',machine:'machineId',rack:'rackLabel',type:'instanceTypeId',os:'operatingSystemId',instance:'instanceId',vpc:'vpcId',block:'ipBlockId',network:'vpcPrefixId',allocation:'allocationId',security:'networkSecurityGroupId',key:'sshKeyId',keyGroup:'sshKeyGroupId'};
  for(const [key,name]of Object.entries(aliases))if(window.LAB_IDS?.[key])pairs.push([window.LAB_IDS[key],binding(name)]);
  return pairs.find(([old])=>old!==undefined&&value===old)?.[1]??value;
 }
 function prepare(id,example){
  const prepared={...example,params:example.params.map(p=>({...p,value:p.in==='path'?binding(p.name==='id'&&C.operations[id].resource==='rack'?'rackId':p.name==='id'&&C.operations[id].resource==='expected-rack'?'expectedRackId':p.name,example.context):p.required?(/Id$|ID$/.test(p.name)?binding(p.name,example.context):p.value):p.name==='siteId'&&ids.siteId?ids.siteId:''})),body:remap(example.body,example.context)};
  if(id.startsWith('create-expected-')){
   const kind=id.slice('create-'.length),index=kind==='expected-machine'?Math.max(0,(Number(example.context?.host)||1)-1):0;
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
 const savedKeys=['instanceTypeId','allocationId','vpcId','vpcPrefixId','subnetId','operatingSystemId','sshKeyId','sshKeyGroupId','networkSecurityGroupId','instanceId','ipAllocationId','allocatedBlockId'];
 function persist(){try{localStorage.setItem(stateKey(),JSON.stringify(Object.fromEntries(savedKeys.filter(k=>ids[k]).map(k=>[k,ids[k]]))));}catch{}}
 function restore(){try{const saved=JSON.parse(localStorage.getItem(stateKey())||'{}');for(const k of savedKeys)if(typeof saved[k]==='string'&&saved[k])ids[k]=saved[k];}catch{}}
 const inventoryPaths=new Set(['machine','expected-machine','rack','expected-rack','ipblock']);
 function captureInventory(resource,rows){
  if(!Array.isArray(rows))return;
  const scoped=rows.filter(row=>row?.id&&(!row.siteId||row.siteId===ids.siteId));
  if(resource==='machine'||resource==='expected-machine'){
   if(resource==='machine')ids.machines=scoped;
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
   ids.dpuIds=hosts.map(row=>row?.associatedDpuMachineIds?.[0]);
   ids.expectedMachineIds=hosts.map((row,i)=>declared[i]?.id||(row&&expectedFor(row)?.id));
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
   const fullList=selectedSite&&[...url.searchParams.keys()].every(k=>['siteId','includeRelation','includeComponents','includeMetadata'].includes(k));
   if(response.ok&&id==='get-all-'+op.resource&&inventoryPaths.has(op.resource)&&fullList)captureInventory(op.resource,body?.data||body);
   if(response.ok&&id==='create-expected-machine'&&body?.id&&request.body?.siteId===ids.siteId&&(!body.siteId||body.siteId===ids.siteId)){
    const rows=(ids.expectedMachines||[]).filter(row=>row.id!==body.id);
    captureInventory('expected-machine',[...rows,{id:body.id,name:body.name||request.body.name,bmcMacAddress:body.bmcMacAddress||request.body.bmcMacAddress,chassisSerialNumber:body.chassisSerialNumber||request.body.chassisSerialNumber,machineId:body.machineId}]);
   }
   const ownedResponse=(!body?.siteId||body.siteId===ids.siteId)&&(!request.body?.siteId||request.body.siteId===ids.siteId)&&(!url.searchParams.has('siteId')||selectedSite);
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
   const {response,text}=await read(root+path+(scoped?'?siteId='+encodeURIComponent(ids.siteId):''));
   if(!response.ok)throw Error(path+': HTTP '+response.status);
   const value=JSON.parse(text);
   return Array.isArray(value?.data)?value.data:value;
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
 function controls(){return '<span class="tag">Live via DSX Simulation Lab</span><small>Requests use the deployed lab. Writes change live resources.</small>';}
 function bindControls(){}
 async function refreshHostInventory(){
  for(const id of ['get-all-expected-machine','get-all-machine']){
   const prepared=prepare(id,{params:window.CrudWorkbench.parameters(id),context:{}});
   const response=await request(id,prepared);
   if(response.status!==200)throw Error('Unable to refresh host inventory (HTTP '+response.status+').');
  }
 }
 function hasExpectedHost(context){
  return (ids.expectedMachines||[]).some(row=>row.id===binding('expectedMachineId',context));
 }
 function hostBmcAddress(context){
  return (ids.expectedMachines||[]).find(row=>row.id===binding('expectedMachineId',context))?.bmcIpAddress;
 }
 window.WorkshopApi={refreshHostInventory,hasExpectedHost,hostBmcAddress,storageScope,isLive:live,prepare,request,binding,responseNote,revealResponse,controls,bindControls,errors,ready:discover(),services:conf.services||{}};
})();
