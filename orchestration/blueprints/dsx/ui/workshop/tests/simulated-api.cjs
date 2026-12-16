// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const context={window:{},URL,URLSearchParams};vm.createContext(context);
for(const file of ['assets/contract.js','assets/nvl72-inventory.js','assets/workshop-example.js','curriculum.js','simulation-api.js','crud-workbench.js'])vm.runInContext(fs.readFileSync(file,'utf8'),context);
const {NICO_CONTRACT:C,WORKSHOP_EXAMPLE:D,SimulatedApi:S,CrudWorkbench:W,LESSONS}=context.window,cases=[];
function input(s,id,options={}){
 const value=s.prepare(id,{params:W.parameters(id),body:options.body===undefined?W.requestExample(id,options):options.body,context:options,bindReferences:options.bindReferences});
 for(const [name,v]of Object.entries(options.params||{}))value.params.find(p=>p.name===name).value=v;
 return value;
}
function call(s,id,options={}){
 const request=input(s,id,options),response=s.request(id,request);
 assert.ok(C.operations[id].responses.includes(String(response.status)),id+' has a documented HTTP code');
 cases.push({id,input:request,response,requestSchema:C.operations[id].schema,schema:C.operations[id].responseDetails[response.status]?.content?.['application/json']?.schema});
 if(!options.error)assert.ok(response.status<300,id+': '+JSON.stringify(response.body));
 return response;
}
// Every operation has a usable default request and a contract-shaped success response.
for(const id of Object.keys(C.operations)){
 const s=S.createSession(),request=input(s,id),before=JSON.stringify(s.snapshot()),preview=s.preview(id,request);
 assert.equal(JSON.stringify(s.snapshot()),before,id+' preview must not mutate the lab');
 assert.ok(preview.status<300,id+' preview: '+JSON.stringify(preview.body));
 const response=call(s,id);
 if(C.operations[id].method==='GET'&&Array.isArray(response.body))assert.ok(response.body.length,id+' has a representative seeded result');
}
// Match the native allocation API: one constraint per request, two owned resources.
const dpfSession=S.createSession();
for(const id of ['create-expected-machine','update-expected-machine']){
 const before=JSON.stringify(dpfSession.snapshot());
 const body={...W.bodyExample(id),isDpfEnabled:false};
 const rejected=call(dpfSession,id,{body,error:true});
 assert.equal(rejected.status,400);
 assert.match(rejected.body.message,/requires isDpfEnabled: true/);
 assert.equal(JSON.stringify(dpfSession.snapshot()),before);
}
const capacitySession=S.createSession();
const computeAllocation=call(capacitySession,'create-allocation').body;
const ipAllocation=call(capacitySession,'create-allocation',{allocationResourceType:'IPBlock'}).body;
assert.notEqual(computeAllocation.id,ipAllocation.id);
assert.equal(computeAllocation.allocationConstraints.length,1);
assert.equal(computeAllocation.allocationConstraints[0].resourceType,'InstanceType');
assert.equal(ipAllocation.allocationConstraints.length,1);
assert.equal(ipAllocation.allocationConstraints[0].resourceType,'IPBlock');
assert.ok(capacitySession.rows('ipblock').some(b=>b.id===ipAllocation.allocationConstraints[0].derivedResourceId&&b.tenantId===D.tenantId));
const combined=W.bodyExample('create-allocation');combined.allocationConstraints.push(W.requestExample('create-allocation',{allocationResourceType:'IPBlock'}).allocationConstraints[0]);
assert.equal(call(capacitySession,'create-allocation',{body:combined,error:true}).status,400);
const s=S.createSession();
const rack=context.window.NVL72;
assert.equal(s.rows('machine').length,18);
assert.equal(s.rows('dpu').length,36);
assert.equal(s.rows('expected-switch').length,9);
assert.equal(s.rows('expected-power-shelf').length,8);
assert.equal(rack.ethernet.length,6);
assert.equal(s.rows('site-explorer/endpoint').length,71);
for(const host of rack.hosts){
 const machine=s.rows('machine').find(row=>row.id===host.id);
 const declared=s.rows('expected-machine').find(row=>row.machineId===host.id);
 assert.equal(declared.chassisSerialNumber,host.serial);
 assert.equal(machine.associatedDpuMachineIds.length,2);
 for(const dpu of host.dpus){
  const row=s.rows('dpu').find(row=>row.id===dpu.id);
  assert.equal(row.hostMachineId,host.id);
  assert.ok(machine.associatedDpuMachineIds.includes(row.id));
  assert.equal(row.bmcInfo.ip,dpu.bmc.ip);
  assert.equal(row.dpuNetworkConfig.adminInterface.ip,dpu['host-pf'].ip);
  assert.ok(declared.fallbackDPUSerialNumbers.includes(dpu.serial));
 }
}
assert.equal(call(s,'validate-racks').body.totalDiffs,0);
call(s,'create-expected-machine');assert.equal(s.rows('machine').length,18,'Expected declaration must not fabricate a fourth discovered host');
assert.equal(call(s,'validate-racks').body.missingCount,1);
const vpc=call(s,'create-vpc').body;assert.equal(vpc.status,'Pending');assert.equal(vpc.networkVirtualizationType,'ETHERNET_VIRTUALIZER');
const prefixBefore=call(s,'create-subnet',{error:true});assert.ok(prefixBefore.status>=400,'Cannot create a network before VPC readiness');
assert.equal(call(s,'get-vpc',{params:{vpcId:vpc.id}}).body.status,'Ready');
const prefix=call(s,'create-subnet').body;assert.equal(prefix.vpcId,vpc.id);assert.equal(prefix.prefixLength,28);
const updated=call(s,'update-vpc',{body:{name:'my-updated-cloud'},params:{vpcId:vpc.id}}).body;
assert.equal(call(s,'get-vpc',{params:{vpcId:vpc.id}}).body.name,updated.name);
const created=call(s,'create-instance').body;assert.equal(created.status,'Pending');assert.equal(created.machineId,rack.hosts[1].id);
assert.equal(call(s,'get-instance',{params:{instanceId:created.id}}).body.status,'Ready');
assert.equal(s.rows('machine')[1].instanceId,created.id);
const interfaces=call(s,'get-all-interface',{params:{instanceId:created.id}}).body;assert.equal(interfaces[0].subnetId,prefix.id);assert.equal(interfaces[0].instanceId,created.id);
const ip=interfaces[0].ipAddresses[0],prefixBase=prefix.ipv4Prefix.split('/')[0];assert.equal(ip.split('.').slice(0,3).join('.'),prefixBase.split('.').slice(0,3).join('.'));assert.ok(Number(ip.split('.')[3])>Number(prefixBase.split('.')[3]));
for(const dpu of s.rows('dpu').filter(row=>row.hostMachineId===created.machineId))assert.equal(dpu.dpuNetworkConfig.instanceId,created.id);
const forbidden=call(s,'get-all-machine',{params:{org:'another-org'},error:true});assert.equal(forbidden.status,403);
assert.ok(call(s,'create-instance',{body:{},error:true}).status>=400);
call(s,'delete-instance',{params:{instanceId:created.id}});assert.ok(call(s,'get-instance',{params:{instanceId:created.id},error:true}).status>=400);assert.equal(s.rows('machine')[1].instanceId,null);
const task=call(s,'power-control-rack',{body:{siteId:D.site.id,state:'off'}}).body;
assert.equal(call(s,'get-rack-tasks').body.find(t=>t.id===task.taskIds[0]).status,'Succeeded');assert.equal(call(s,'get-rack').body.components[0].powerState,'off');
for(const model of ['FNN','FLAT']){
 const session=S.createSession();
 if(model==='FLAT'){
  const prepared=input(session,'create-instance',{networkModel:model});assert.equal(prepared.body.autoNetwork,true);assert.equal(prepared.body.interfaces,undefined);
  const rejected=call(session,'create-instance',{networkModel:model,error:true});assert.ok(rejected.status>=400);assert.match(rejected.body.message,/zero-DPU/);assert.equal(session.rows('machine').length,18);
  const missingFlag=call(session,'create-instance',{networkModel:model,body:{...prepared.body,autoNetwork:false},error:true});assert.ok(missingFlag.status>=400);assert.match(missingFlag.body.message,/autoNetwork/);
  const explicit=call(session,'create-instance',{networkModel:model,body:{...prepared.body,interfaces:[{vpcPrefixId:session.rows('vpc-prefix')[0].id,isPhysical:true}]},error:true});assert.ok(explicit.status>=400);
  continue;
 }
 const result=call(session,'create-instance',{networkModel:model}).body;
 assert.equal(session.rows('vpc').find(r=>r.id===result.vpcId).networkVirtualizationType,model);
 const face=result.interfaces[0];if(model==='FLAT'){assert.equal(face.vpcId,result.vpcId);assert.equal(face.subnetId,undefined);assert.equal(face.vpcPrefixId,undefined);}else assert.ok(face.vpcPrefixId);
}
// The complete course uses returned IDs, so a learner can finish it in sequence.
const guided=S.createSession();for(const lesson of LESSONS)for(const op of lesson.ops)call(guided,op.id,{body:op.body??undefined,bindReferences:true});
assert.equal(guided.rows('machine').length,18);
fs.writeFileSync('/tmp/dsx-sim-contract-cases.json',JSON.stringify({schemas:C.schemas,cases}));
console.log(`PASS: all ${Object.keys(C.operations).length} APIs, isolated previews, NVL72 identity graph, CRUD readback, readiness/deletion, network models, rack tasks, error handling and complete guided sequence. ${cases.length} request/response cases exported.`);
