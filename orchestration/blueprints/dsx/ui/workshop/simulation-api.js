// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Stateful, browser-only DSX API examples. This adapter never uses a network client. */
(()=>{
'use strict';
const C=window.NICO_CONTRACT,D=window.DSX_DEPLOYMENT;
const clone=value=>value===undefined?undefined:JSON.parse(JSON.stringify(value));
const timestamp='2026-10-22T16:00:00Z',storageKey='dsx-workshop-simulated-api-v1';
const publicKey='ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICip4hl6WjuVHs60PeikVUs0sWE/kPhk2D0rRHWsIuyL workshop-example';
const schemaNames={
 'infrastructure-provider/current':'InfrastructureProvider','tenant/current':'Tenant',site:'Site',
 'tenant/account':'TenantAccount',machine:'Machine',dpu:'DpuMachine','site-explorer/endpoint':'ExploredEndpoint',
 'expected-machine':'ExpectedMachine','expected-switch':'ExpectedSwitch','expected-power-shelf':'ExpectedPowerShelf',
 'expected-rack':'ExpectedRack',rack:'Rack','instance/type':'InstanceType',allocation:'Allocation',ipblock:'IpBlock',
 vpc:'VPC','vpc-prefix':'VpcPrefix',subnet:'Subnet','ipxe-template':'IpxeTemplate','operating-system':'OperatingSystem',
 instance:'Instance','network-security-group':'NetworkSecurityGroup',sshkey:'SshKey',sshkeygroup:'SshKeyGroup',
};
function resolve(schema){
 if(!schema)return {};
 let result=schema.$ref?{...C.schemas[schema.$ref.split('/').pop()],...schema}:{...schema};
 if(result.allOf){for(const part of result.allOf){const next=resolve(part);result={...result,...next,properties:{...result.properties,...next.properties},required:[...new Set([...(result.required||[]),...(next.required||[])])]};}delete result.allOf;}
 return result;
}
function uuid(number){return '77777777-7777-4777-8777-'+Number(number).toString(16).padStart(12,'0');}
// Shape example values with the pinned response schema; do not add mock metadata to API bodies.
function shape(schema,value,key='',depth=0){
 schema=resolve(schema);
 if(depth>12)return null;
 const variants=schema.oneOf||schema.anyOf;if(variants)return shape(variants.find(s=>resolve(s).type!=='null')||variants[0],value,key,depth+1);
 const types=Array.isArray(schema.type)?schema.type:[schema.type];
 if(value===null&&types.includes('null'))return null;
 if(value===null)value=undefined;
 if(value===undefined){
  if(schema.default!==undefined)value=clone(schema.default);
  else if(schema.enum)value=schema.enum.find(x=>x!==null)??null;
  else if(types.includes('array'))value=[];
  else if(types.includes('object')||schema.properties)value={};
  else if(types.includes('boolean'))value=false;
  else if(types.includes('integer')||types.includes('number'))value=Math.max(0,schema.minimum||0);
  else if(types.includes('null'))return null;
  else value=schema.format==='uuid'?uuid(999):schema.format==='date-time'?timestamp:schema.format==='ipv4'?'10.123.0.1':schema.format==='uri'?'https://boot.simulation.invalid/arm64/artifact':key||'simulation';
 }
 if(schema.enum&&!schema.enum.includes(value))value=schema.enum.find(x=>x!==null)??null;
 if(Array.isArray(value))return value.map(item=>shape(schema.items,item,key,depth+1));
 if(value&&typeof value==='object'){
  const properties=schema.properties;
  if(!properties)return clone(value);
  return Object.fromEntries([...new Set([...Object.keys(value).filter(k=>properties[k]&&(value[k]!==null||(Array.isArray(resolve(properties[k]).type)?resolve(properties[k]).type:[resolve(properties[k]).type]).includes('null'))),...(schema.required||[])])].map(k=>[k,shape(properties[k],value[k],k,depth+1)]));
 }
 return value;
}
function problems(value,schema,path='$',errors=[]){
 schema=resolve(schema);if(value===null&&(Array.isArray(schema.type)?schema.type:[schema.type]).includes('null'))return errors;
 const types=Array.isArray(schema.type)?schema.type:[schema.type],type=Array.isArray(value)?'array':value===null?'null':typeof value;
 if(schema.type&&!types.includes(type)&&!(type==='number'&&types.includes('integer')&&Number.isInteger(value)))errors.push(path+': expected '+types.join(' or '));
 if(schema.enum&&!schema.enum.includes(value))errors.push(path+': invalid value');
 if(typeof value==='string'){
  if(schema.format==='uuid'&&!/^[a-f\d]{8}-[a-f\d]{4}-[a-f\d]{4}-[a-f\d]{4}-[a-f\d]{12}$/i.test(value))errors.push(path+': expected UUID');
  if(schema.minLength&&value.length<schema.minLength)errors.push(path+': too short');
  if(schema.maxLength&&value.length>schema.maxLength)errors.push(path+': too long');
  if(schema.pattern&&!new RegExp(schema.pattern).test(value))errors.push(path+': invalid format');
 }
 if(typeof value==='number'&&((schema.minimum!==undefined&&value<schema.minimum)||(schema.maximum!==undefined&&value>schema.maximum)))errors.push(path+': outside allowed range');
 if(value&&type==='object'){
  for(const key of schema.required||[])if(value[key]===undefined)errors.push(path+'.'+key+': required');
  for(const [key,item]of Object.entries(value))if(schema.properties?.[key])problems(item,schema.properties[key],path+'.'+key,errors);
 }
 if(type==='array')for(const [index,item]of value.entries())problems(item,schema.items,path+'['+index+']',errors);
 return errors;
}
function createSession(initial){
 let state;
 if(initial)state=clone(initial);else seed();
 function nextId(){return uuid(++state.sequence);}
 function rows(resource){return state.rows[resource]||[];}
 function newest(resource,predicate=()=>true){return rows(resource).filter(predicate).at(-1);}
 function put(resource,values){const row=shape(C.schemas[schemaNames[resource]],values);(state.rows[resource]??=[]).push(row);return row;}
 function history(status,message){return {status,message,created:timestamp,updated:timestamp};}
 function make(resource,values={}){return put(resource,{id:nextId(),name:'workshop-'+resource.replace(/\W/g,'-'),siteId:D.site.id,tenantId:D.tenantId,infrastructureProviderId:D.providerId,status:'Ready',statusHistory:[history('Ready','Resource is ready')],created:timestamp,updated:timestamp,...values});}
 function seed(){
  // Construct through a temporary session state so all objects use the same identity space.
  const s={version:2,sequence:1000,rows:{},associations:[],interfaces:[],health:{},tasks:[],pending:[],derived:{},rackPower:'on'};
  state=s;
  const provider=make('infrastructure-provider/current',{id:D.providerId,org:D.org,name:'Workshop provider'});
  make('tenant/current',{id:D.tenantId,org:D.org,name:'Workshop tenant'});
  make('site',{...clone(D.site),id:D.site.id,name:'StratumSIM · Three-host training site',description:'Simulated workshop site',isOnline:true,status:'Registered',machineStats:{total:3},gpuStats:[]});
  make('tenant/account',{id:D.accountId,infrastructureProviderOrg:D.org,tenantOrg:D.org,siteCapabilities:[{siteId:D.site.id,targetedInstanceCreation:true}],allocationCount:1});
  const rack=make('rack',{name:'Rack 1',manufacturer:'NVIDIA',model:'Three-host training rack',serialNumber:'SIM-RACK-001',nvLinkDomainIds:[],taskStats:{pendingTaskCount:0,activeTaskCount:0},components:[]});
  make('expected-rack',{rackId:'rack-01',rackProfileId:'stratumsim-three-host',name:'Rack 1'});
  const machineSeed=D.observations['get-all-machine']?.body||[],dpuSeed=D.observations['get-dpu-machines']?.body?.[0]||{};
  for(let i=0;i<3;i++){
   const mac='02:00:00:10:00:0'+(i+1),dpuMac='02:00:00:20:00:0'+(i+1);
   make('machine',{...clone(machineSeed[i]),id:D.hostIds[i],name:'Host '+(i+1),serialNumber:'SIM-HOST-00'+(i+1),status:'Ready',statusHistory:[history('Ready','Host inventory ingested')],created:timestamp,updated:timestamp,instanceTypeId:null,instanceId:null,tenantId:null,isUsableByTenant:true,placementInRack:{slotNumber:i+1,trayIndex:0},associatedDpuMachineIds:[D.dpuIds[i]],machineInterfaces:[{id:nextId(),machineId:D.hostIds[i],attachedDpuMachineID:D.dpuIds[i],isPrimary:true,macAddress:'02:00:00:50:00:0'+(i+1),ipAddresses:['192.168.49.'+(5+i)],created:timestamp,updated:timestamp}],health:{source:'simulated-inventory',observedAt:timestamp,successes:[{id:'BmcReachable'}],alerts:[]}});
   make('dpu',{...clone(dpuSeed),id:D.dpuIds[i],hostMachineId:D.hostIds[i],state:'Ready',dpuAgentVersion:'workshop-reference',bmcInfo:{ip:'192.168.50.'+(21+i),mac:dpuMac,firmwareRevision:'BF-reference'},dmiData:{productName:'BlueField-3 DPU',productSerial:'SIM-DPU-00'+(i+1)},interfaces:[{id:nextId(),machineId:D.dpuIds[i],hostname:'dpu-'+(i+1)+'-oob',macAddress:'02:00:00:21:00:0'+(i+1),address:['192.168.50.'+(31+i)],isBmc:false,primaryInterface:true,created:timestamp}],health:{source:'dpu-agent',observedAt:timestamp,successes:[{id:'NetworkingReady'}],alerts:[]},placementInRack:{slotNumber:i+1,trayIndex:0},dpuNetworkConfig:{asn:4268060418+i,dhcpServers:['192.168.49.200'],managedHostConfig:{loopbackIp:'10.120.0.'+(240+i)},useAdminNetwork:true,adminInterface:{ip:'192.168.49.'+(5+i),gateway:'192.168.49.1/24',prefix:'192.168.49.0/24',mtu:1500},tenantInterfaces:[],instanceId:null,networkVirtualizationType:'ETHERNET_VIRTUALIZER',enableDhcp:true,isPrimaryDpu:true},lastRebooted:timestamp});
   make('expected-machine',{id:D.expectedMachineIds[i],machineId:D.hostIds[i],name:'Host '+(i+1),bmcMacAddress:mac,bmcIpAddress:'192.168.50.'+(11+i),chassisSerialNumber:'SIM-HOST-00'+(i+1),fallbackDPUSerialNumbers:['SIM-DPU-00'+(i+1)],rackId:'rack-01',isDpfEnabled:true});
   for(const [address,kind,serial,bmcMac]of [['192.168.50.'+(11+i),'Host','SIM-HOST-00'+(i+1),mac],['192.168.50.'+(21+i),'DPU','SIM-DPU-00'+(i+1),dpuMac]])put('site-explorer/endpoint',{address,report:{endpointType:kind,vendor:'NVIDIA',lastExplorationError:null,lastExplorationLatency:'12ms',managers:[{id:'BMC',ethernetInterfaces:[{id:'OutOfBand',interfaceEnabled:true,macAddress:bmcMac,linkStatus:'Up'}]}],systems:[{id:'System',manufacturer:'NVIDIA',model:kind==='Host'?'ARM64 simulated host':'BlueField-3 DPU',serialNumber:serial,powerState:'On'}],machineSetupStatus:{isDone:true,diffs:[]}},reportVersion:'1',explorationRequested:false,preingestionState:'Completed',lastRedfishBmcReset:timestamp,lastIpmitoolBmcReset:'',lastRedfishReboot:timestamp,lastRedfishPowercycle:'',pauseRemediation:false});
   state.health[D.hostIds[i]]=[{source:'workshop-health-probe',mode:'Merge',observedAt:timestamp,successes:[{id:'BmcReachable'},{id:'InventoryMatched'}],alerts:[]}];
  }
  // Reference switch and shelf let every rack lesson exercise its real API shape.
  make('expected-switch',{name:'NVLink switch 1',rackId:'rack-01',switchSerialNumber:'SIM-SWITCH-001',bmcMacAddress:'02:00:00:30:00:01'});
  make('expected-power-shelf',{name:'Power shelf 1',manufacturer:'LiteOn',rackId:'rack-01',shelfSerialNumber:'SIM-SHELF-001',bmcMacAddress:'02:00:00:40:00:01'});
  state.referenceComponents=[...rows('expected-switch').map(row=>({...row,type:'NVSwitch',serialNumber:row.switchSerialNumber})),...rows('expected-power-shelf').map(row=>({...row,type:'PowerShelf',serialNumber:row.shelfSerialNumber}))];
  const type=make('instance/type',{name:'stratumsim-arm64-8gb',controllerMachineType:'aarch64',machineCapabilities:clone(machineSeed[0]?.machineCapabilities||[{type:'CPU',name:'ARM64',count:1},{type:'Memory',name:'RAM',capacity:'8192 MB',count:1}])});
  for(let i=0;i<2;i++){state.associations.push({id:nextId(),machineId:D.hostIds[i],instanceTypeId:type.id,created:timestamp,updated:timestamp});rows('machine')[i].instanceTypeId=type.id;}
  const sourceBlock=make('ipblock',{id:D.ipBlockId,name:'Provider address pool',tenantId:null,prefix:'10.123.0.0',prefixLength:24,routingType:'DatacenterOnly',protocolVersion:'IPv4'});
  const tenantBlock=make('ipblock',{name:'Tenant address pool',prefix:'10.123.0.0',prefixLength:26,routingType:'DatacenterOnly',protocolVersion:'IPv4'});
  state.derived[sourceBlock.id]=[tenantBlock.id];
  const ipAllocation=make('allocation',{name:'Workshop IP allocation',allocationConstraints:[]});
  ipAllocation.allocationConstraints=[{id:nextId(),allocationId:ipAllocation.id,resourceType:'IPBlock',resourceTypeId:sourceBlock.id,derivedResourceId:tenantBlock.id,constraintType:'Reserved',constraintValue:26,created:timestamp,updated:timestamp}];
  const allocation=make('allocation',{name:'Workshop compute allocation',allocationConstraints:[]});
  allocation.allocationConstraints=[{id:nextId(),allocationId:allocation.id,resourceType:'InstanceType',resourceTypeId:type.id,constraintType:'Reserved',constraintValue:2,created:timestamp,updated:timestamp}];
  const security=make('network-security-group',{name:'Workshop application policy',version:'1',statefulEgress:false,rules:[{"name":"allow-http-ingress-request","direction":"INGRESS","protocol":"TCP","action":"PERMIT","priority":100,"sourcePrefix":"10.123.0.0/26","destinationPrefix":"10.123.0.0/26","destinationPortRange":"8080"},{"name":"allow-http-egress-request","direction":"EGRESS","protocol":"TCP","action":"PERMIT","priority":110,"sourcePrefix":"10.123.0.0/26","destinationPrefix":"10.123.0.0/26","destinationPortRange":"8080"},{"name":"allow-http-egress-reply","direction":"EGRESS","protocol":"TCP","action":"PERMIT","priority":120,"sourcePrefix":"10.123.0.0/26","destinationPrefix":"10.123.0.0/26","sourcePortRange":"8080"},{"name":"allow-http-ingress-reply","direction":"INGRESS","protocol":"TCP","action":"PERMIT","priority":130,"sourcePrefix":"10.123.0.0/26","destinationPrefix":"10.123.0.0/26","sourcePortRange":"8080"}]});
  const fnn=make('vpc',{name:'workshop-fnn',networkVirtualizationType:'FNN',networkSecurityGroupId:security.id});
  const ev=make('vpc',{name:'workshop-ethernet-virtualizer',networkVirtualizationType:'ETHERNET_VIRTUALIZER',networkSecurityGroupId:security.id});
  make('vpc',{name:'workshop-flat',networkVirtualizationType:'FLAT'});
  const prefix=make('vpc-prefix',{name:'workshop-prefix',vpcId:fnn.id,ipBlockId:tenantBlock.id,prefix:'10.123.0.0/28',prefixLength:28});
  const subnet=make('subnet',{name:'workshop-subnet',vpcId:ev.id,ipv4BlockId:tenantBlock.id,ipv4Prefix:'10.123.0.16',ipv4Gateway:'10.123.0.17',prefixLength:28});
  const template=make('ipxe-template',{id:D.ipxeTemplateId,name:'kernel-initrd',requiredParams:['kernel_params'],requiredArtifacts:['kernel','initrd']});
  const os=make('operating-system',{name:'workshop-arm64-linux',type:'iPXE',siteAssociations:[{site:{id:D.site.id,name:'Three-host training site'},status:'Ready'}],ipxeTemplateId:template.id,ipxeTemplateParameters:[{name:'kernel_params',value:'console=ttyAMA0'}],ipxeTemplateArtifacts:[{name:'kernel',url:'https://boot.simulation.invalid/arm64/vmlinuz'},{name:'initrd',url:'https://boot.simulation.invalid/arm64/initrd'}],allowOverride:true,userData:'#cloud-config\npackage_update: false\n'});
  const key=make('sshkey',{name:'workshop-operator-key',org:D.org,fingerprint:'SHA256:EXAMPLE_WORKSHOP_PUBLIC_KEY',publicKey:'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICip4hl6WjuVHs60PeikVUs0sWE/kPhk2D0rRHWsIuyL workshop-example'});
  const group=make('sshkeygroup',{name:'workshop-access',org:D.org,version:'1',sshKeys:[key],siteAssociations:[{site:{id:D.site.id,name:'Three-host training site'},status:'Synced',version:'1',created:timestamp,updated:timestamp}]});
  const instance=make('instance',{name:'workshop-worker-01',machineId:D.hostIds[0],instanceTypeId:type.id,vpcId:ev.id,operatingSystemId:os.id,sshKeyGroupIds:[group.id],interfaces:[],status:'Ready'});
  attach(instance,[{subnetId:subnet.id,isPhysical:true}],false);
  Object.assign(rows('machine')[0],{instanceId:instance.id,tenantId:D.tenantId,status:'InUse',isUsableByTenant:false});
  state.tasks.push({id:nextId(),status:'Succeeded',description:'Initial rack discovery',message:'Three hosts and their DPUs ingested',created:timestamp,updated:timestamp,started:timestamp,finished:timestamp});
  refreshRack();
  return s;
 }
 function bindings(context={},operation){
  const host=Math.max(0,Math.min(2,(Number(context.host)||1)-1)),model=operation?.resource==='subnet'?'ETHERNET_VIRTUALIZER':operation?.resource==='vpc-prefix'?'FNN':context.networkModel||'ETHERNET_VIRTUALIZER';
  const allocation=newest('allocation'),group=newest('sshkeygroup');
  return {org:D.org,siteId:D.site.id,siteID:D.site.id,tenantId:D.tenantId,infrastructureProviderId:D.providerId,machineId:D.hostIds[host],dpuMachineId:D.dpuIds[host],expectedMachineId:newest('expected-machine',r=>r.machineId===D.hostIds[host])?.id,expectedSwitchId:newest('expected-switch')?.id,expectedPowerShelfId:newest('expected-power-shelf')?.id,accountId:newest('tenant/account')?.id,instanceTypeId:newest('instance/type')?.id,allocationId:allocation?.id,allocationConstraintId:allocation?.allocationConstraints?.[0]?.id,ipBlockId:newest('ipblock',r=>!r.tenantId)?.id,tenantIpBlockId:newest('ipblock',r=>!!r.tenantId)?.id,vpcId:newest('vpc',r=>r.networkVirtualizationType===model)?.id,vpcPrefixId:newest('vpc-prefix')?.id,subnetId:newest('subnet')?.id,operatingSystemId:newest('operating-system')?.id,instanceId:newest('instance')?.id,ipxeTemplateId:D.ipxeTemplateId,networkSecurityGroupId:newest('network-security-group')?.id,sshKeyId:newest('sshkey')?.id,sshKeyGroupId:group?.id,version:group?.version||'1',machineAssociationId:state.associations.at(-1)?.id,source:'workshop-health-probe',rackId:'rack-01',rackProfileId:'stratumsim-three-host',id:operation?.resource==='expected-rack'?newest('expected-rack')?.id:newest('rack')?.id};
 }
 function prepare(operationId,input={}){
  const op=C.operations[operationId],bound=bindings(input.context,op),original=input.body,params=clone(input.params||[]);
  for(const p of params)if(p.in==='path'||p.required)p.value=bound[p.name]??p.value;
  function replace(value,schema,key=''){
   schema=resolve(schema);
   if(Array.isArray(value))return value.map(v=>replace(v,schema.items,key));
   if(value&&typeof value==='object')return Object.fromEntries(Object.entries(value).map(([k,v])=>[k,replace(v,schema.properties?.[k],k)]));
   if(typeof value!=='string'||!value.includes('REPLACE_WITH_')&&!(input.bindReferences&&(bound[key]!==undefined||key.endsWith('Ids')||['ipv4BlockId','resourceTypeId'].includes(key))))return value;
   if(value==='REPLACE_WITH_TENANT_CIDR'){
    const block=rows('ipblock').find(row=>row.id===bound.tenantIpBlockId);
    return block?block.prefix+'/'+block.prefixLength:value;
   }
   if(key==='ipBlockId'&&op.resource==='vpc-prefix')return bound.tenantIpBlockId;
   if(key==='ipv4BlockId')return bound.tenantIpBlockId;
   if(key==='resourceTypeId')return bound.instanceTypeId;
   if(key==='machineIds')return rows('machine').find(r=>!r.instanceTypeId)?.id||D.hostIds[2];
   if(bound[key]!==undefined)return bound[key];
   if(key.endsWith('Ids')&&bound[key.slice(0,-1)]!==undefined)return bound[key.slice(0,-1)];
   if(key==='publicKey')return publicKey;
   if(key==='macAddress')return '02:00:00:00:21:01';
   if(key==='url')return value.endsWith('initrd')?'https://boot.simulation.invalid/arm64/initrd':'https://boot.simulation.invalid/arm64/vmlinuz';
   if(key==='prefix')return '10.124.0.0';
   if(key==='endpointIds')return rows('site-explorer/endpoint')[0].address;
   if(key==='value')return 'console=ttyAMA0';
   if(schema.format==='uuid')return uuid(900);
   return 'workshop-example';
  }
  const body=operationId==='delete-instance'&&original===null?{}:replace(clone(original),op.schema);
  if(body?.allocationConstraints)for(const constraint of body.allocationConstraints)constraint.resourceTypeId=constraint.resourceType==='IPBlock'?bound.ipBlockId:bound.instanceTypeId;
  return {params,body};
 }
 function settle(){
  for(const pending of state.pending){
   const row=rows(pending.resource).find(r=>r.id===pending.id);
   if(!row)continue;
   if(pending.remove){state.rows[pending.resource]=rows(pending.resource).filter(r=>r.id!==pending.id);continue;}
   row.status='Ready';row.statusHistory??=[];row.statusHistory.push(history('Ready','Simulated reconciliation completed'));
   if(pending.resource==='instance')for(const face of state.interfaces.filter(r=>r.instanceId===row.id))face.status='Ready';
  }
  state.pending=[];
  for(const task of state.tasks)if(task.status==='Pending'){task.status='Succeeded';task.message='Simulated rack operation completed';task.finished=timestamp;}
  refreshRack();
 }
 function attach(instance,definitions,pending=true){
  const network=rows('vpc').find(r=>r.id===instance.vpcId),defs=definitions?.length?definitions:[{vpcId:instance.vpcId,isPhysical:true}];
  instance.interfaces=[];
  for(const [i,input]of defs.entries()){
   const prefix=rows('vpc-prefix').find(r=>r.id===input.vpcPrefixId),subnet=rows('subnet').find(r=>r.id===input.subnetId),base=ipv4((prefix?.prefix||subnet?.ipv4Prefix||'10.123.0.128').split('/')[0]);
   const used=state.interfaces.filter(r=>prefix?r.vpcPrefixId===prefix.id:subnet?r.subnetId===subnet.id:r.vpcId===instance.vpcId).length;
   const face=shape(C.schemas.Interface,{id:nextId(),instanceId:instance.id,...input,isPhysical:input.isPhysical!==false,macAddress:'02:00:00:50:'+state.interfaces.length.toString(16).padStart(2,'0')+':01',ipAddresses:[input.requestedIpAddress||address(base+(prefix?3+2*used:2+used))],status:pending?'Pending':'Ready',device:'BlueField-3',created:timestamp,updated:timestamp});
   if(network?.networkVirtualizationType==='FLAT')face.vpcId=instance.vpcId;
   state.interfaces.push(face);instance.interfaces.push(face);
  }
  const dpu=rows('dpu').find(r=>r.hostMachineId===instance.machineId);if(dpu?.dpuNetworkConfig){dpu.dpuNetworkConfig.instanceId=instance.id;dpu.dpuNetworkConfig.networkVirtualizationType=network.networkVirtualizationType;dpu.dpuNetworkConfig.instanceNetworkConfigVersion='sim-'+state.sequence;}
 }
 function ipv4(value){return value.split('.').reduce((n,part)=>n*256+Number(part),0);}
 function address(value){return [24,16,8,0].map(shift=>Math.floor(value/2**shift)%256).join('.');}
 function freePrefix(block,length,occupied){
  if(length<block.prefixLength||length>31)return null;
  const first=ipv4(block.prefix),limit=first+2**(32-block.prefixLength),size=2**(32-length);
  for(let candidate=first;candidate+size<=limit;candidate+=size)if(!occupied.some(r=>{const start=ipv4((r.prefix||r.ipv4Prefix).split('/')[0]);return candidate<start+2**(32-r.prefixLength)&&candidate+size>start;}))return address(candidate);
  return null;
 }
 function refreshRack(){
  const rack=rows('rack')[0];if(!rack)return;
  const components=rows('machine').map((m,i)=>({id:uuid(200+i),componentId:m.id,rackId:rack.id,type:'Compute',name:'Host '+(i+1),serialNumber:m.serialNumber,manufacturer:'NVIDIA',model:'ARM64 Linux host',slotId:i+1,hostId:0,trayIdx:0,powerState:state.rackPower,operationStatus:m.status,bmcs:[{type:'BmcTypeHost',macAddress:'02:00:00:10:00:0'+(i+1),ipAddress:'192.168.50.'+(11+i)},{type:'BmcTypeDpu',macAddress:'02:00:00:20:00:0'+(i+1),ipAddress:'192.168.50.'+(21+i)}]}));
  for(const row of state.referenceComponents||[])components.push({id:row.id,componentId:row.id,rackId:rack.id,type:row.type,name:row.name,serialNumber:row.serialNumber,manufacturer:row.manufacturer||'NVIDIA',powerState:state.rackPower,operationStatus:'Ready',bmcs:[{macAddress:row.bmcMacAddress,type:'BmcTypeHost'}]});
  rack.components=components.map(c=>shape(C.schemas.RackComponent,c));rack.taskStats={pendingTaskCount:state.tasks.filter(t=>t.status==='Pending').length,activeTaskCount:state.tasks.filter(t=>t.status==='Running').length};
 }
 function request(operationId,input={}){
  const op=C.operations[operationId];if(!op)throw new Error('Unknown operation: '+operationId);
  const p=Object.fromEntries((Array.isArray(input.params)?input.params:Object.entries(input.params||{}).map(([name,value])=>({name,value}))).map(item=>[item.name,item.value]));
  const body=clone(input.body),code=Number(op.responses.find(c=>c.startsWith('2'))),responseSchema=op.responseDetails[code]?.content?.['application/json']?.schema;
  const result=(status,value,headers={})=>({simulated:true,operation:operationId,status,headers:{...(status===204?{}:{'Content-Type':'application/json'}),...headers},body:status===204?null:shape(op.responseDetails[status]?.content?.['application/json']?.schema||responseSchema,value)});
  function fail(message,preferred=400){const status=op.responses.includes(String(preferred))?preferred:[400,404,403,500].find(c=>op.responses.includes(String(c)))||403;return result(status,{source:'nico',message,data:null});}
  if(operationId==='create-expected-machine'&&body?.isDpfEnabled!==true||operationId==='update-expected-machine'&&Object.hasOwn(body||{},'isDpfEnabled')&&body.isDpfEnabled!==true)return fail('The workshop requires isDpfEnabled: true. Non-DPF host provisioning is disabled.');
  if(p.org&&p.org!==D.org)return fail('The selected organization is not authorized for this simulated site',403);
  for(const parameter of op.parameters||[])if(parameter.required&&(p[parameter.name]===undefined||p[parameter.name]===''))return fail('Missing required parameter: '+parameter.name);
  for(const parameter of op.parameters||[]){const raw=p[parameter.name];if(raw===undefined||raw==='')continue;const schema=resolve(parameter.schema),value=schema.type==='array'?String(raw).split(','):['integer','number'].includes(schema.type)?Number(raw):schema.type==='boolean'&&['true','false'].includes(String(raw))?String(raw)==='true':raw;const errors=problems(value,schema,parameter.name);if(errors.length)return fail(errors.join('; '));}
  if(op.schema&&!(body===null&&op.method==='DELETE')){const errors=problems(body,op.schema);if(errors.length)return fail(errors.join('; '));}
  if(op.method==='GET')settle();
  const resource=op.resource,collection=rows(resource),pathId=(op.parameters||[]).find(param=>param.in==='path'&&param.name!=='org'),key=pathId?p[pathId.name]:null;
  const resourceId=(op.parameters||[]).filter(param=>param.in==='path'&&param.name!=='org').at(-1),recordId=resourceId?p[resourceId.name]:null;
  let target=collection.find(row=>row.id===recordId);
  if(resource==='machine')target=collection.find(row=>row.id===p.machineId);
  if(resource==='instance/type')target=collection.find(row=>row.id===p.instanceTypeId);
  if(resource==='allocation')target=collection.find(row=>row.id===p.allocationId);
  if(operationId==='get-current-infrastructure-provider'||operationId==='get-current-tenant')return result(code,collection[0]);
  if(operationId==='get-dpu-machines')return result(code,rows('dpu').filter(d=>d.hostMachineId===p.machineId));
  if(operationId==='get-all-dpu-machines'||operationId==='get-dpu-machine'){
   const data=operationId==='get-dpu-machine'?target:collection;
   if(!data)return fail('DPU not found',404);
   const view=clone(data);if(p.includeNetworkConfig!=='true'){for(const row of Array.isArray(view)?view:[view])delete row.dpuNetworkConfig;}
   return result(code,view);
  }
  if(operationId==='create-site-explorer-endpoint-action'){
   for(const endpoint of rows('site-explorer/endpoint'))if(body.target==='All'||body.endpointIds.includes(endpoint.address)){endpoint.reportVersion=String(Number(endpoint.reportVersion)+1);endpoint.explorationRequested=false;}
   return result(code,body);
  }
  if(operationId.includes('machine-association')){
   if(!target)return fail('Instance type not found',404);
   if(op.method==='GET')return result(code,state.associations.filter(row=>row.instanceTypeId===target.id));
   if(op.method==='DELETE'){const assoc=state.associations.find(row=>(row.id===p.machineAssociationId||row.machineId===p.machineAssociationId)&&row.instanceTypeId===target.id);if(!assoc)return fail('Machine association not found',404);state.associations=state.associations.filter(row=>row!==assoc);const machine=rows('machine').find(r=>r.id===assoc.machineId);if(machine)machine.instanceTypeId=null;return result(code,{message:'Machine association deletion accepted'});}
   const machineIds=body.machineIds||[];
   if(machineIds.some(id=>!rows('machine').some(m=>m.id===id)))return fail('Select an existing host from the three-host rack');
   const added=machineIds.map(machineId=>{state.associations=state.associations.filter(r=>r.machineId!==machineId);const row={id:nextId(),machineId,instanceTypeId:target.id,created:timestamp,updated:timestamp};state.associations.push(row);rows('machine').find(m=>m.id===machineId).instanceTypeId=target.id;return row;});
   return result(code,added);
  }
  if(operationId.includes('health-report')){
   if(!target)return fail('Machine not found',404);
   const reports=state.health[target.id]??=[];
   if(op.method==='GET')return result(code,reports);
   if(op.method==='DELETE'){state.health[target.id]=reports.filter(r=>r.source!==p.source);return result(code,null);}
   const report={...body,observedAt:timestamp};state.health[target.id]=[...reports.filter(r=>r.source!==body.source),report];return result(code,report);
  }
  if(operationId.endsWith('status-history')){if(!target)return fail('Resource not found',404);return result(code,target.statusHistory||[]);}
  if(operationId==='get-all-interface')return result(code,state.interfaces.filter(row=>row.instanceId===p.instanceId));
  if(operationId==='get-all-derived-ipblock')return result(code,collection.filter(row=>(state.derived[p.ipBlockId]||[]).includes(row.id)));
  if(operationId==='validate-rack'||operationId==='validate-racks'){
   if(operationId==='validate-rack'&&!target)return fail('Rack not found',404);
   const expected=[...rows('expected-machine').map(r=>({...r,type:'Compute',serialNumber:r.chassisSerialNumber})),...rows('expected-switch').map(r=>({...r,type:'NVSwitch',serialNumber:r.switchSerialNumber})),...rows('expected-power-shelf').map(r=>({...r,type:'PowerShelf',serialNumber:r.shelfSerialNumber}))],actual=rows('rack')[0]?.components||[],missing=expected.filter(e=>!actual.some(a=>a.serialNumber===e.serialNumber)),unexpected=actual.filter(a=>!expected.some(e=>e.serialNumber===a.serialNumber));
   return result(code,{diffs:[...missing.map(e=>({type:'Missing',id:e.id,componentId:e.id,expected:{type:e.type,name:e.name,serialNumber:e.serialNumber},actual:null})),...unexpected.map(a=>({type:'Unexpected',id:a.id,componentId:a.componentId,actual:a,expected:null}))],totalDiffs:missing.length+unexpected.length,missingCount:missing.length,unexpectedCount:unexpected.length,mismatchCount:0,matchCount:actual.length-unexpected.length});
  }
  if(operationId==='get-rack-tasks')return result(code,state.tasks);
  if(operationId==='power-control-rack'){
   if(!target)return fail('Rack not found',404);
   state.rackPower=body.state==='off'?'off':'on';const task={id:nextId(),status:'Pending',description:'Rack power '+body.state,message:'Power operation accepted',created:timestamp,updated:timestamp,started:timestamp};state.tasks.push(task);refreshRack();return result(code,{taskIds:[task.id]});
  }
  if(operationId==='machine-power-control-machine'){if(!target)return fail('Machine not found',404);target.statusHistory??=[];target.statusHistory.push(history(target.status,'Power action '+body.action+' accepted'));return result(code,{message:'Power action '+body.action+' accepted for '+target.id});}
  if(operationId==='update-allocation-constraint'){
   const constraint=target?.allocationConstraints?.find(r=>r.id===p.allocationConstraintId);if(!constraint)return fail('Allocation constraint not found',404);Object.assign(constraint,body,{updated:timestamp});return result(code,constraint);
  }
  if(operationId==='replace-all-expected-rack-legacy'){
   state.rows['expected-rack']=[];const records=body.expectedRacks.map(row=>make('expected-rack',row));return result(code,records);
  }
  if(op.method==='GET'){
   if(pathId){if(!target)return fail('Resource not found',404);if(resource==='instance')target.interfaces=state.interfaces.filter(row=>row.instanceId===target.id);if(resource==='instance/type')target.machineInstanceTypes=state.associations.filter(row=>row.instanceTypeId===target.id);return result(code,target);}
   let selected=collection;
   for(const name of ['siteId','tenantId','vpcId','instanceTypeId','name'])if(p[name])selected=selected.filter(row=>row[name]===p[name]||name==='siteId'&&(row.siteIds?.includes(p[name])||row.siteAssociations?.some(a=>a.site?.id===p[name])||['rack','site-explorer/endpoint'].includes(resource)&&p[name]===D.site.id));
   const total=selected.length,page=Math.max(1,Number(p.pageNumber)||1),size=Math.max(1,Number(p.pageSize)||20);selected=selected.slice((page-1)*size,page*size);
   return result(code,selected,{'X-Pagination':JSON.stringify({pageNumber:page,pageSize:size,total,orderBy:p.orderBy||'CREATED_DESC'})});
  }
  if(op.method==='DELETE'){
   if(!target)return fail('Resource not found',404);
   if(resource==='instance'){state.interfaces=state.interfaces.filter(row=>row.instanceId!==target.id);const machine=rows('machine').find(row=>row.id===target.machineId);if(machine)Object.assign(machine,{instanceId:null,tenantId:null,status:'Ready',isUsableByTenant:true});const dpu=rows('dpu').find(row=>row.hostMachineId===target.machineId);if(dpu?.dpuNetworkConfig)dpu.dpuNetworkConfig.instanceId=null;}
   if(code===202){target.status='Deleting';state.pending.push({resource,id:target.id,remove:true});}
   else state.rows[resource]=collection.filter(row=>row!==target);
   refreshRack();return result(code,code===204?null:{message:'Deletion accepted'});
  }
  if(op.method==='PATCH'){
   if(!target)return fail('Resource not found',404);
   if(resource==='sshkeygroup'&&body.version!==target.version)return fail('Read the current SSH key group version before updating');
   Object.assign(target,shape(C.schemas[schemaNames[resource]],{...target,...body,updated:timestamp}));
   if(resource==='sshkeygroup'){target.version=String(Number(target.version)+1);if(body.sshKeyIds)target.sshKeys=rows('sshkey').filter(r=>body.sshKeyIds.includes(r.id));if(body.siteIds)target.siteAssociations=body.siteIds.map(siteId=>({site:{id:siteId,name:'Three-host training site'},status:'Synced',version:target.version}));}
   return result(code,target);
  }
  if(op.method==='POST'){
   if(resource==='instance'){
    const vpc=rows('vpc').find(r=>r.id===body.vpcId),type=rows('instance/type').find(r=>r.id===body.instanceTypeId),os=rows('operating-system').find(r=>r.id===body.operatingSystemId);
    if(!vpc||!type||!os)return fail('Instance requires an existing VPC, instance type and operating system');
    if(vpc.status!=='Ready')return fail('Read the VPC until Ready before creating an instance',412);
    if(vpc.networkVirtualizationType==='FLAT'){
     if(body.autoNetwork!==true)return fail('Flat instances require autoNetwork: true');
     if(body.interfaces?.length||body.secondaryVpcIds?.length||body.dpuExtensionServiceDeployments?.length)return fail('Flat autoNetwork requires omitted interfaces, secondary VPCs and DPU extension services');
     return fail('Flat requires eligible zero-DPU/NIC-mode hosts and prepared HostInband segments. This browser baseline has three managed-DPU hosts; use FNN or Ethernet Virtualizer here.',412);
    }
    if(body.autoNetwork===true)return fail('autoNetwork is only valid for Flat VPCs on eligible zero-DPU hosts');
    if(vpc.networkVirtualizationType!=='FLAT'&&(!body.interfaces?.length||body.interfaces.some(r=>!r[vpc.networkVirtualizationType==='FNN'?'vpcPrefixId':'subnetId'])))return fail('Interface attachment does not match the VPC network model');
    for(const face of body.interfaces||[]){const net=rows(face.vpcPrefixId?'vpc-prefix':'subnet').find(r=>r.id===(face.vpcPrefixId||face.subnetId));if(!net||net.vpcId!==vpc.id)return fail('Interface must reference a network belonging to the selected VPC');}
    if(body.sshKeyGroupIds?.some(id=>!rows('sshkeygroup').some(r=>r.id===id)))return fail('SSH key group not found');
    const machine=rows('machine').find(r=>r.instanceTypeId===type.id&&!r.instanceId);
    if(!machine)return fail('No available host for this instance type in the three-host rack',409);
    const row=make(resource,{...body,machineId:machine.id,status:'Pending',statusHistory:[history('Pending','Instance request accepted')]});attach(row,body.interfaces);Object.assign(machine,{instanceId:row.id,tenantId:body.tenantId,status:'InUse',isUsableByTenant:false});state.pending.push({resource,id:row.id});return result(code,row);
   }
   if(resource==='vpc-prefix'||resource==='subnet'){
    const vpc=rows('vpc').find(r=>r.id===body.vpcId),block=rows('ipblock').find(r=>r.id===(body.ipBlockId||body.ipv4BlockId));
    if(!vpc||!block)return fail('Select an existing VPC and tenant IP Block');
    if(vpc.status!=='Ready')return fail('Read the VPC until Ready before creating the network');
    if(vpc.networkVirtualizationType!==(resource==='vpc-prefix'?'FNN':'ETHERNET_VIRTUALIZER'))return fail('Network resource does not match the VPC virtualization model');
    if(!block.tenantId)return fail('Use the tenant-derived IP Block');
   }
   let networkPrefix;
   if(resource==='vpc-prefix'||resource==='subnet'){const block=rows('ipblock').find(r=>r.id===(body.ipBlockId||body.ipv4BlockId));networkPrefix=freePrefix(block,body.prefixLength,[...rows('vpc-prefix').filter(r=>r.ipBlockId===block.id),...rows('subnet').filter(r=>r.ipv4BlockId===block.id)]);if(!networkPrefix)return fail('No free prefix of the requested size in this tenant IP Block');}
   const allocationPrefixes=new Map();
   if(resource==='allocation'&&body.allocationConstraints?.length!==1)return fail('Exactly one allocation constraint must be specified');
   if(resource==='allocation')for(const constraint of body.allocationConstraints){if(constraint.resourceType==='IPBlock'){const source=rows('ipblock').find(r=>r.id===constraint.resourceTypeId&&!r.tenantId);if(!source)return fail('Provider IP Block not found');const prefix=freePrefix(source,constraint.constraintValue,rows('ipblock').filter(r=>(state.derived[source.id]||[]).includes(r.id)));if(!prefix)return fail('Provider IP Block has insufficient free address space');allocationPrefixes.set(constraint,prefix);}else if(!rows('instance/type').some(r=>r.id===constraint.resourceTypeId))return fail('Instance type not found');}
   const row=make(resource,{...body,...(resource==='ipblock'?{tenantId:null}:{})});
   if(resource==='sshkey')Object.assign(row,{org:D.org,fingerprint:'SHA256:EXAMPLE_WORKSHOP_PUBLIC_KEY'});
   if(resource==='operating-system')row.siteAssociations=(body.siteIds||[D.site.id]).map(siteId=>({site:{id:siteId,name:'Three-host training site'},status:'Ready'}));
   if(resource==='sshkeygroup'){row.version='1';row.sshKeys=rows('sshkey').filter(r=>body.sshKeyIds.includes(r.id));row.siteAssociations=body.siteIds.map(siteId=>({site:{id:siteId,name:'Three-host training site'},status:'Synced',version:'1',created:timestamp,updated:timestamp}));}
   if(resource==='vpc'){row.status='Pending';row.statusHistory=[history('Pending','VPC declaration accepted')];state.pending.push({resource,id:row.id});}
   if(resource==='vpc-prefix')row.prefix=networkPrefix+'/'+body.prefixLength;
   if(resource==='subnet'){row.ipv4Prefix=networkPrefix;row.ipv4Gateway=address(ipv4(networkPrefix)+1);}
   if(resource==='allocation'){
    row.allocationConstraints=body.allocationConstraints.map(constraint=>{
     const record={...constraint,id:nextId(),allocationId:row.id,created:timestamp,updated:timestamp};
     if(constraint.resourceType==='IPBlock'){const block=make('ipblock',{name:'Tenant allocation block',prefix:allocationPrefixes.get(constraint),prefixLength:constraint.constraintValue,protocolVersion:'IPv4',routingType:'DatacenterOnly'});record.derivedResourceId=block.id;(state.derived[constraint.resourceTypeId]??=[]).push(block.id);}
     return record;
    });
   }
   refreshRack();return result(code,row);
  }
  return fail('Operation cannot be simulated',500);
 }
 function preview(operationId,input){const copy=createSession(state);return copy.request(operationId,input);}
 function snapshot(){return clone(state);}
 return {prepare,request,preview,snapshot,bindings,rows:resource=>clone(rows(resource))};
}
let saved;try{const value=JSON.parse(window.sessionStorage?.getItem(storageKey)||'null');if(value?.version===2&&Array.isArray(value.rows?.machine)&&value.rows.machine.length<=3)saved=value;}catch{}
let session=createSession(saved);
window.SimulatedApi={
 createSession,resolve,shape,problems,
 prepare:(...args)=>session.prepare(...args),preview:(...args)=>session.preview(...args),
 request(...args){const response=session.request(...args);try{window.sessionStorage?.setItem(storageKey,JSON.stringify(session.snapshot()));}catch{}return response;},
 snapshot:()=>session.snapshot(),
 reset(){session=createSession();try{window.sessionStorage?.removeItem(storageKey);}catch{}},
};
})();
