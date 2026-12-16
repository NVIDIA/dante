// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Evaluate example packets against the pinned NSG's ordered, default-deny rules.
   This checks the examples, not live DPU enforcement or connection tracking. */
'use strict';
const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const ctx={window:{},URL,URLSearchParams};vm.createContext(ctx);
for(const file of ['assets/contract.js','assets/nvl72-inventory.js','assets/workshop-example.js','curriculum.js','simulation-api.js','crud-workbench.js'])vm.runInContext(fs.readFileSync(file,'utf8'),ctx);
const {LESSONS,CrudWorkbench:W,SimulatedApi:S}=ctx.window;
const ipv4=address=>address.split('.').reduce((n,part)=>n*256+Number(part),0);
function inPrefix(address,cidr){
 const [network,bits]=cidr.split('/'),size=2**(32-Number(bits));
 return Math.floor(ipv4(address)/size)===Math.floor(ipv4(network)/size);
}
function inPorts(port,range){
 if(!range)return true;
 const [low,high=low]=range.split('-').map(Number);return port>=low&&port<=high;
}
function permits(rules,packet){
 const match=[...rules].sort((a,b)=>a.priority-b.priority).find(rule=>
  rule.direction===packet.direction&&(rule.protocol==='ANY'||rule.protocol===packet.protocol)&&
  inPrefix(packet.source,rule.sourcePrefix)&&inPrefix(packet.destination,rule.destinationPrefix)&&
  inPorts(packet.sourcePort,rule.sourcePortRange)&&inPorts(packet.destinationPort,rule.destinationPortRange));
 return match?.action==='PERMIT';
}
const policies=[
 ['guided lesson',S.prepare('create-network-security-group',{body:LESSONS.find(l=>l.id==='network').ops.find(o=>o.id==='create-network-security-group').body}).body],
 ['CRUD example',S.prepare('create-network-security-group',{body:W.bodyExample('create-network-security-group')}).body],
 ['simulated seed',S.createSession().rows('network-security-group')[0]]
];
const exercise=fs.readFileSync('labs/networking/east-west.md','utf8');
const deny=JSON.parse(exercise.match(/```json\n([\s\S]*?)\n```/)[1]
 .replaceAll('REPLACE_WITH_HOST1_TENANT_IP','10.123.0.3')
 .replaceAll('REPLACE_WITH_HOST2_TENANT_IP','10.123.0.5'));
// Downloads substitute the same application port into request and reply rules.
for(const dir of fs.readdirSync('assets/ai-skills',{withFileTypes:true}).filter(d=>d.isDirectory())){
 const file=`assets/ai-skills/${dir.name}/references/requests.json`;
 if(!fs.existsSync(file))continue;
 const requests=JSON.parse(fs.readFileSync(file,'utf8'));
 const operation=requests.operations?.['create-network-security-group'];
 if(!operation)continue;
 for(const [model,body] of Object.entries(operation.bodies)){
  const bound=JSON.parse(JSON.stringify(body).replaceAll('REPLACE_WITH_TENANT_CIDR','10.123.0.0/26').replaceAll('REPLACE_WITH_APPLICATION_PORT','8080'));
  policies.push([`${dir.name}/${model}`,bound]);
 }
}
assert.ok(policies.length>3,'test the generated downloadable policies too');
for(const [name,policy] of policies){
 assert.equal(policy.statefulEgress,false,name+' is explicitly stateless');
 const request={protocol:'TCP',source:'10.123.0.5',destination:'10.123.0.6',sourcePort:49152,destinationPort:8080};
 const reply={protocol:'TCP',source:request.destination,destination:request.source,sourcePort:8080,destinationPort:49152};
 for(const direction of ['INGRESS','EGRESS']){
  assert.ok(permits(policy.rules,{...request,direction}),name+' permits HTTP request '+direction);
  assert.ok(permits(policy.rules,{...reply,direction}),name+' permits HTTP reply '+direction);
  assert.ok(!permits(policy.rules,{...request,direction,destinationPort:22}),name+' denies unrelated service');
  assert.ok(!permits(policy.rules,{...request,direction,protocol:'UDP'}),name+' denies unrelated protocol');
  for(const address of ['10.123.0.64','203.0.113.10']){
   assert.ok(!permits(policy.rules,{...request,direction,destination:address}),name+' denies unapproved destination');
   assert.ok(!permits(policy.rules,{...reply,direction,source:address}),name+' denies unapproved source');
  }
 }
 // The same-tenant/different-VPC negative test must not also be blocked by
 // this NSG. Routing isolation is verified on the real DPUs in the exercise.
 const toHost2={protocol:'TCP',source:'10.123.0.3',destination:'10.123.0.5',sourcePort:49152,destinationPort:8080};
 const toHost3={...toHost2,destination:'10.123.0.19'};
 const blocked=[deny,...policy.rules];
 for(const direction of ['INGRESS','EGRESS']){
  assert.ok(permits(policy.rules,{...toHost2,direction}),name+' exercise baseline is permitted');
  assert.ok(permits(blocked,{...toHost3,direction}),name+' scoped deny preserves Host 3 policy');
  const fromHost3={protocol:'TCP',source:toHost3.destination,destination:toHost3.source,sourcePort:8080,destinationPort:49152,direction};
  assert.ok(permits(policy.rules,fromHost3),name+' permits Host 3 replies');
 }
 assert.ok(!permits(blocked,{...toHost2,direction:'INGRESS'}),name+' exercise deny blocks Host 2 ingress');
 const restored=blocked.filter(rule=>rule.name!==deny.name);
 assert.deepEqual(JSON.parse(JSON.stringify(restored)),JSON.parse(JSON.stringify(policy.rules)),name+' removing the exercise rule preserves all other rules');
 assert.ok(permits(restored,{...toHost2,direction:'INGRESS'}),name+' exercise restore recovers baseline');
}
console.log(`PASS: ${policies.length} NSG examples, scoped east-west block/restore, and permitting NSGs for the separate-VPC test. Live routing remains unverified.`);
