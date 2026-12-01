// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {test}=require('node:test'),assert=require('node:assert/strict'),vm=require('node:vm'),fs=require('node:fs'),path=require('node:path');
const root=path.resolve(__dirname,'..');
function setup(mode='live',storage=new Map()){
 const calls=[],fixtures={site:[{id:'current-site'}],machine:[{id:'host-b',associatedDpuMachineIds:['dpu-b']},{id:'host-a',associatedDpuMachineIds:['dpu-a']}],dpu:[{id:'dpu-b',hostMachineId:'host-b'},{id:'dpu-a',hostMachineId:'host-a'}],'expected-machine':[{id:'expected-a',machineId:'host-a'},{id:'expected-b',machineId:'host-b'}],'tenant/current':{id:'current-tenant'},'tenant/account':[{id:'current-account'}],'ipxe-template':[]};
 const context={window:{DSX_WORKSHOP_CONFIG:{executionMode:mode,organization:'current-org',apiBaseUrl:'http://dante/proxy/custom-nico',services:{nico:{enabled:true}}}},localStorage:{getItem:k=>storage.get(k)||null,setItem:(k,v)=>storage.set(k,v)},location:{origin:'http://dante'},URL,URLSearchParams,AbortController,AbortSignal,setTimeout,clearTimeout,sessionStorage:{getItem(){return 'simulation';}},fetch:async(url,options={})=>{
  calls.push({url,options});const resource=url.split('/nico/')[1].split('?')[0];const body=fixtures[resource]??{id:'created-vpc'};
  return {ok:true,status:200,json:async()=>body,text:async()=>JSON.stringify(body),headers:new Map([['content-type','application/json']])};
 }};
 vm.createContext(context);
 for(const file of ['assets/contract.js','assets/deployment.js','curriculum.js','simulation-api.js','live-api.js','crud-workbench.js'])vm.runInContext(fs.readFileSync(path.join(root,file),'utf8'),context);
 return {...context.window,calls,context,fixtures,storage};
}
test('live identity discovery uses only same-origin GETs and matches DPU/Expected Machine by host',async()=>{
 const {WorkshopApi:A,calls}=setup();await A.ready;
 assert.ok(calls.every(c=>c.url.startsWith('http://dante/proxy/custom-nico/')&&!c.options.method));
 assert.equal(A.binding('org'),'current-org');assert.equal(A.binding('siteId'),'current-site');
 assert.equal(A.binding('machineId'),'host-a');assert.equal(A.binding('dpuMachineId'),'dpu-a');assert.equal(A.binding('expectedMachineId'),'expected-a');
 assert.match(A.binding('instanceTypeId'),/^REPLACE_WITH_/);
});
test('live transport sends explicit writes, returns real errors, and binds newly created IDs',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,calls,context}=setup();await A.ready;
 const input=A.prepare('create-vpc',{params:W.parameters('create-vpc'),body:{siteId:'current-site',name:'my-vpc',networkVirtualizationType:'FNN'}});
 const result=await A.request('create-vpc',input);
 assert.equal(result.status,200);assert.equal(calls.at(-1).options.method,'POST');assert.equal(calls.at(-1).options.credentials,'same-origin');assert.equal(calls.at(-1).options.redirect,'error');assert.equal(A.binding('vpcId'),'created-vpc');
 context.fetch=async()=>({ok:false,status:403,text:async()=>'{"message":"denied"}',headers:new Map()});
 const denied=await A.request('get-all-site',A.prepare('get-all-site',{params:W.parameters('get-all-site'),body:null}));
 assert.equal(denied.status,403);assert.equal(denied.body.message,'denied');
});
test('cross-origin targets and unfilled placeholders fail before any request',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,calls}=setup();await A.ready;const before=calls.length;
 const input=A.prepare('get-site',{params:W.parameters('get-site'),body:null});
 await assert.rejects(A.request('get-site',{...input,base:'http://other/proxy/custom-nico'}),/same-origin/);
 input.params.find(p=>p.name==='siteId').value='REPLACE_WITH_SITE';await assert.rejects(A.request('get-site',input),/current resource IDs/);
 assert.equal(calls.length,before);
});
test('legacy simulation preferences cannot enable the dormant simulator',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,calls,context}=setup('simulation');await A.ready;
 context.window.SimulatedApi.request=()=>{throw Error('Simulator must remain dormant');};
 const response=await A.request('get-all-site',A.prepare('get-all-site',{params:W.parameters('get-all-site'),body:null}));
 assert.equal(A.isLive(),true);assert.equal(response.status,200);assert.ok(calls.length>0);
 assert.doesNotMatch(A.controls(),/<select|>Simulation<|workshop-transport/);
});
test('live fetch failure is surfaced without a simulated response',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,context}=setup();await A.ready;
 context.fetch=async()=>{throw Error('NICo unavailable');};
 context.window.SimulatedApi.request=()=>{throw Error('Simulator must remain dormant');};
 await assert.rejects(A.request('get-all-site',A.prepare('get-all-site',{params:W.parameters('get-all-site'),body:null})),/NICo unavailable/);
});
test('live Expected examples use the chosen simulator fixture and require explicit BMC credentials',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,context}=setup();
 context.window.DSX_WORKSHOP_CONFIG.fixtureInventory={'expected-machine':[{name:'workshop-host-1',bmcMacAddress:'02:00:00:00:00:01',chassisSerialNumber:'WORKSHOP-HOST-1',isDpfEnabled:false},{name:'workshop-host-2',bmcMacAddress:'02:00:00:00:00:02',chassisSerialNumber:'WORKSHOP-HOST-2',isDpfEnabled:false}]};
 await A.ready;
 const prepared=A.prepare('create-expected-machine',{params:W.parameters('create-expected-machine'),body:W.bodyExample('create-expected-machine'),context:{host:2}});
 assert.equal(prepared.body.name,'workshop-host-2');assert.equal(prepared.body.siteId,'current-site');assert.equal(prepared.body.isDpfEnabled,true);
 assert.match(prepared.body.defaultBmcPassword,/^REPLACE_WITH_/);
 await assert.rejects(A.request('create-expected-machine',prepared),/current resource IDs/);
});

test('workshop rejects non-DPF host writes before sending to either transport',async()=>{
 for(const mode of ['live','simulation']){
  const {WorkshopApi:A,calls}=setup(mode);await A.ready;const count=calls.length;
  for(const isDpfEnabled of [false,null,undefined]){
   await assert.rejects(A.request('create-expected-machine',{params:[],body:{isDpfEnabled}}),/requires isDpfEnabled: true/);
   await assert.rejects(A.request('update-expected-machine',{params:[],body:{isDpfEnabled}}),/requires isDpfEnabled: true/);
  }
  assert.equal(calls.length,count);
 }
});

test('prepared switch fixtures preserve NVOS MACs in the current API interface form',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,context}=setup();
 const fixture={bmcMacAddress:'02:00:00:00:20:01',switchSerialNumber:'WORKSHOP-SWITCH-1',nvosMacAddresses:['02:00:00:00:21:01','02:00:00:00:21:02']};
 context.window.DSX_WORKSHOP_CONFIG.fixtureInventory={'expected-switch':[fixture]};
 await A.ready;
 const prepared=A.prepare('create-expected-switch',{params:W.parameters('create-expected-switch'),body:W.bodyExample('create-expected-switch'),context:{}});
 assert.deepEqual(JSON.parse(JSON.stringify(prepared.body.nvosInterfaces)),[{macAddress:fixture.nvosMacAddresses[0],isPrimary:true},{macAddress:fixture.nvosMacAddresses[1],isPrimary:false}]);
 assert.equal(prepared.body.nvosMacAddresses,undefined);
 assert.equal(fixture.nvosMacAddresses.length,2);
 assert.equal(fixture.nvosInterfaces,undefined);
});

test('live rack paths, allocation IP blocks and machine capabilities come from the selected site',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,fixtures}=setup();
 fixtures.rack=[{id:'rack-uuid',rackId:'workshop-rack-1'}];fixtures['expected-rack']=[{id:'expected-rack-uuid',rackId:'workshop-rack-1'}];
 fixtures.ipblock=[{id:'provider-block',siteId:'current-site',tenantId:null},{id:'tenant-block',siteId:'current-site',tenantId:'current-tenant'}];
 fixtures.machine[1].machineCapabilities=[{type:'CPU',name:'Synthetic CPU',count:8},{type:'Memory',name:'RAM',capacity:'8192 MB',count:1}];
 await A.ready;
 const rack=A.prepare('get-rack',{params:W.parameters('get-rack'),body:null});
 assert.equal(rack.params.find(p=>p.name==='id').value,'rack-uuid');
 const allocation=A.prepare('create-allocation',{params:W.parameters('create-allocation'),body:{siteId:'old-site',allocationConstraints:[{resourceType:'IPBlock',resourceTypeId:'historical-block'}]}});
 assert.equal(allocation.body.siteId,'current-site');assert.equal(allocation.body.allocationConstraints[0].resourceTypeId,'provider-block');
 const prefix=A.prepare('create-vpc-prefix',{params:W.parameters('create-vpc-prefix'),body:{ipBlockId:'historical-block'}});
 assert.equal(prefix.body.ipBlockId,'tenant-block');
 const type=A.prepare('create-instance-type',{params:W.parameters('create-instance-type'),body:{name:'old-8gb-profile',machineCapabilities:[]}});
 assert.equal(type.body.machineCapabilities[0].name,'Synthetic CPU');
});
test('created IDs survive refresh only within their site and clear after confirmed deletion',async()=>{
 const first=setup();await first.WorkshopApi.ready;
 await first.WorkshopApi.request('create-vpc',first.WorkshopApi.prepare('create-vpc',{params:first.CrudWorkbench.parameters('create-vpc'),body:{siteId:'current-site',name:'owned-vpc'}}));
 const second=setup('live',first.storage);await second.WorkshopApi.ready;
 assert.equal(second.WorkshopApi.binding('vpcId'),'created-vpc');
 second.context.fetch=async()=>({ok:true,status:204,text:async()=>'',headers:new Map()});
 await second.WorkshopApi.request('delete-vpc',second.WorkshopApi.prepare('delete-vpc',{params:second.CrudWorkbench.parameters('delete-vpc'),body:null}));
 assert.match(second.WorkshopApi.binding('vpcId'),/^REPLACE_WITH_/);
 const third=setup('live',first.storage);third.fixtures.site[0].id='another-site';await third.WorkshopApi.ready;
 assert.match(third.WorkshopApi.binding('vpcId'),/^REPLACE_WITH_/);
 assert.notEqual(third.WorkshopApi.storageScope(),first.WorkshopApi.storageScope());
});

test('instance examples bind the prefix or subnet created in the current live lesson',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,context,calls}=setup();await A.ready;
 for(const [resource,key]of [['vpc-prefix','vpcPrefixId'],['subnet','subnetId']]){
  context.fetch=async()=>({ok:true,status:201,text:async()=>JSON.stringify({id:'new-'+resource}),headers:new Map()});
  await A.request('create-'+resource,{params:W.parameters('create-'+resource),body:{name:'course-network'}});
  const body=A.prepare('create-instance',{params:W.parameters('create-instance'),body:{interfaces:[{[key]:'REPLACE_WITH_CREATED_NETWORK_UUID',isPhysical:true}]}}).body;
  assert.equal(body.interfaces[0][key],'new-'+resource);
  assert.equal(body.interfaces[0].isPhysical,true);
 }
});

test('later site-scoped rack discovery recovers a string ID, with a bounded GET retry',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,context}=setup();await A.ready;
 let count=0;
 context.fetch=async()=>{const status=++count===1?504:200;return {status,ok:status===200,headers:new Map(),text:async()=>JSON.stringify([{id:'workshop-rack-1'}])}};
 const request=A.prepare('get-all-rack',{params:W.parameters('get-all-rack'),body:null});
 await A.request('get-all-rack',request);
 assert.equal(count,2);assert.equal(A.binding('rackId'),'workshop-rack-1');
 context.fetch=async()=>({status:200,ok:true,headers:new Map(),text:async()=>'[{"id":"foreign"}]'});
 for(const site of ['other','']){
  request.params.find(p=>p.name==='siteId').value=site;
  await A.request('get-all-rack',request);
  assert.equal(A.binding('rackId'),'workshop-rack-1');
 }
});
test('an uncertain write is submitted once and returns its upstream error',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,context}=setup();await A.ready;
 let count=0;context.fetch=async()=>{count++;return {status:504,ok:false,headers:new Map(),text:async()=>'{"message":"timeout"}'}};
 const response=await A.request('create-vpc',A.prepare('create-vpc',{params:W.parameters('create-vpc'),body:{siteId:'current-site',name:'owned'}}));
 assert.equal(count,1);assert.equal(response.status,504);assert.match(A.binding('vpcId'),/^REPLACE_WITH_/);
});
test('guided declarations bind to their fixture slot before the host is discovered',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,context,fixtures}=setup();
 context.window.DSX_WORKSHOP_CONFIG.fixtureInventory={'expected-machine':[{name:'first'},{name:'second'}]};
 fixtures.machine=[];fixtures['expected-machine']=[];await A.ready;
 context.fetch=async()=>({status:201,ok:true,headers:new Map(),text:async()=>'{"id":"expected-2"}'});
 await A.request('create-expected-machine',{params:W.parameters('create-expected-machine').map(p=>({...p,value:A.binding(p.name)})),body:{siteId:'current-site',isDpfEnabled:true,name:'second'}});
 assert.equal(A.binding('expectedMachineId',{host:2}),'expected-2');
 assert.match(A.binding('expectedMachineId',{host:1}),/^REPLACE_WITH_/);
 context.fetch=async()=>({status:200,ok:true,headers:new Map(),text:async()=>'[{"id":"host-2","name":"second","associatedDpuMachineIds":["dpu-2"]}]'});
 await A.request('get-all-machine',A.prepare('get-all-machine',{params:W.parameters('get-all-machine'),body:null}));
 assert.equal(A.binding('machineId',{host:2}),'host-2');assert.equal(A.binding('dpuMachineId',{host:2}),'dpu-2');
 assert.match(A.binding('machineId',{host:1}),/^REPLACE_WITH_/);
});
test('machine associations retain the selected host slot and the instance type identity',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,context}=setup();await A.ready;
 const id='create-instance-type-machine-association';
 assert.deepEqual(Array.from(A.prepare(id,{params:[],context:{host:2},body:{machineIds:['REPLACE_WITH_HOST']}}).body.machineIds),['host-b']);
 assert.deepEqual(Array.from(A.prepare(id,{params:[],body:{machineIds:['first','second']}}).body.machineIds),['host-a','host-b']);
 context.fetch=async()=>({status:201,ok:true,headers:new Map(),text:async()=>'{"id":"type-1"}'});
 await A.request('create-instance-type',A.prepare('create-instance-type',{params:W.parameters('create-instance-type'),body:{siteId:'current-site'}}));
 context.fetch=async()=>({status:201,ok:true,headers:new Map(),text:async()=>'{"id":"association-1"}'});
 await A.request(id,A.prepare(id,{params:W.parameters(id),body:{machineIds:['host']}}));
 assert.equal(A.binding('instanceTypeId'),'type-1');
});

test('a shared site resolves only the prepared rack and its NICo-associated host',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,context,fixtures}=setup();
 const machine={name:'rack-host',bmcMacAddress:'02:00:00:01:00:01',chassisSerialNumber:'workshop-serial'};
 context.window.DSX_WORKSHOP_CONFIG.fixtureInventory={'expected-rack':[{rackId:'workshop'}],'expected-machine':[machine]};
 fixtures.rack=[{id:'vmctl-rack'}];
 fixtures['expected-rack']=[{id:'vmctl-expected',rackId:'vmctl-rack'},{id:'workshop-expected',rackId:'workshop'}];
 fixtures.machine=[{id:'vmctl-machine',name:'rack-host'},{id:'sim-machine',serialNumber:'workshop-serial',associatedDpuMachineIds:['sim-dpu']}];
 fixtures['expected-machine']=[{...machine,id:'foreign',machineId:'vmctl-machine',chassisSerialNumber:'other'}];
 await A.ready;
 assert.match(A.binding('machineId'),/^REPLACE_WITH_/);
 assert.match(A.binding('rackId'),/^REPLACE_WITH_/);
 assert.equal(A.binding('expectedRackId'),'workshop-expected');
 assert.match(A.storageScope(),/:rack:workshop$/);
 fixtures.rack.push({id:'workshop'});
 fixtures['expected-machine'].push({...machine,id:'sim-expected',machineId:'sim-machine'});
 for(const kind of ['rack','expected-machine']){
  const id='get-all-'+kind;
  await A.request(id,A.prepare(id,{params:W.parameters(id),body:null}));
 }
 assert.equal(A.binding('rackId'),'workshop');
 assert.equal(A.binding('machineId'),'sim-machine');
 assert.equal(A.binding('dpuMachineId'),'sim-dpu');
});

test('the subnet lesson uses the IPv4 block derived from this rack’s IP allocation',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,fixtures,context}=setup();
 fixtures.ipblock=[
  {id:'provider',siteId:'current-site',protocolVersion:'IPv4'},
  {id:'vmctl-block',siteId:'current-site',tenantId:'current-tenant',protocolVersion:'IPv4'},
  {id:'workshop-block',siteId:'current-site',tenantId:'current-tenant',protocolVersion:'IPv4'}
 ];
 await A.ready;
 const subnet=()=>A.prepare('create-subnet',{params:W.parameters('create-subnet'),body:W.requestExample('create-subnet')}).body;
 assert.match(subnet().ipv4BlockId,/^REPLACE_WITH_/);
 let result={id:'workshop-allocation',siteId:'current-site',tenantId:'current-tenant',allocationConstraints:[{resourceType:'IPBlock',derivedResourceId:null}]};
 context.fetch=async()=>({ok:true,status:200,text:async()=>JSON.stringify(result),headers:new Map()});
 const input=A.prepare('create-allocation',{params:W.parameters('create-allocation'),body:W.requestExample('create-allocation',{allocationResourceType:'IPBlock'})});
 await A.request('create-allocation',input);
 assert.match(subnet().ipv4BlockId,/^REPLACE_WITH_/);
 result.allocationConstraints[0].derivedResourceId='workshop-block';
 await A.request('get-allocation',A.prepare('get-allocation',{params:W.parameters('get-allocation'),body:null}));
 assert.equal(subnet().ipv4BlockId,'workshop-block');
 result={...result,id:'other-allocation',allocationConstraints:[{resourceType:'IPBlock',derivedResourceId:'vmctl-block'}]};
 await A.request('get-allocation',A.prepare('get-allocation',{params:W.parameters('get-allocation'),body:null}));
 assert.equal(subnet().ipv4BlockId,'workshop-block');
});

test('security rules follow the selected tenant IPv4 allocation and preserve explicit prefixes',async()=>{
 const {WorkshopApi:A,CrudWorkbench:W,fixtures}=setup();
 const block={id:'tenant-block',siteId:'current-site',tenantId:'current-tenant',protocolVersion:'IPv4',prefix:'198.51.100.64',prefixLength:27,status:'Ready'};
 fixtures.ipblock=[block,{...block,id:'provider',tenantId:null},{...block,id:'other',tenantId:'other'}];
 await A.ready;
 const example=W.bodyExample('create-network-security-group');
 example.rules[0].destinationPrefix='203.0.113.5/32';
 const prepared=()=>A.prepare('create-network-security-group',{params:[],body:example}).body.rules;
 assert.ok(prepared().every(rule=>rule.sourcePrefix==='198.51.100.64/27'));
 assert.equal(prepared()[0].destinationPrefix,'203.0.113.5/32');
 fixtures.ipblock.push({...block,id:'another-tenant-allocation'});
 await A.request('get-all-ipblock',A.prepare('get-all-ipblock',{params:W.parameters('get-all-ipblock')}));
 assert.equal(prepared()[0].sourcePrefix,'REPLACE_WITH_TENANT_CIDR');
});
