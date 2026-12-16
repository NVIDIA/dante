// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const fs=require('node:fs'),vm=require('node:vm'),assert=require('node:assert/strict');
const ctx={window:{},URL,URLSearchParams};vm.createContext(ctx);
for(const file of ['assets/contract.js','assets/nvl72-inventory.js','assets/workshop-example.js','crud-workbench.js'])vm.runInContext(fs.readFileSync(file,'utf8'),ctx);
const {NICO_CONTRACT:C,WORKSHOP_EXAMPLE:D,CrudWorkbench:W}=ctx.window;
assert.equal(C.commit,'d7f1b5b675cbad7c7630389ea555d3e214b1ee1e');
assert.equal(C.sha256,'37f9f31905670e312f1fb5d6bf806bad19a9ba3c561bba7ae5ec3624d9742211');
assert.ok(!C.operations['create-expected-rack-group']);
const resolve=s=>s?.$ref?C.schemas[s.$ref.split('/').pop()]:s||{};
const bodySchema=id=>resolve(C.operations[id].schema);
assert.ok(bodySchema('create-expected-rack').properties.rackProfileId);
assert.ok(bodySchema('create-expected-switch').required.includes('nvosInterfaces'));
assert.equal(bodySchema('create-expected-switch').properties.nvosInterfaces.minItems,1);
assert.ok(bodySchema('power-control-rack').properties.state.enum.includes('on'));
assert.ok(bodySchema('machine-power-control-machine').properties.action.enum.includes('On'));
assert.ok(!bodySchema('power-control-rack').properties.state.enum.includes(true),'YAML power enums must remain strings');
const samples=[];
function bind(value,schema,key=''){
 schema=resolve(schema);
 if(Array.isArray(value))return value.map(v=>bind(v,schema.items,key));
 if(value&&typeof value==='object')return Object.fromEntries(Object.entries(value).map(([k,v])=>[k,bind(v,schema.properties?.[k],k)]));
 if(typeof value==='string'&&value.includes('REPLACE_WITH_')){
  if(schema.format==='uuid')return '11111111-1111-4111-8111-111111111111';
  if(key==='prefix')return '192.0.2.0';
  if(key==='macAddress')return '02:00:00:00:21:01';
  if(key==='url')return 'https://example.invalid/arm64/artifact';
  if(key==='publicKey')return 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFakeCourseKeyForSchemaOnly';
  return 'course-example';
 }
 return value;
}
for(const[id,op]of Object.entries(C.operations)){
 assert.ok(W.resources[op.resource],id+' has a selectable resource');
 const params=W.parameters(id),url=W.requestUrl(id,params),body=W.bodyExample(id);
 assert.ok(!url.includes('{'),id+' binds every path parameter');
 assert.ok(url.startsWith(D.baseUrl+'/v2/org/'+D.org+'/nico/'));
 for(const param of op.parameters.filter(p=>p.required&&p.in==='query'))assert.ok(new URL(url, "https://workshop.invalid").searchParams.has(param.name),id+' requires '+param.name);
 if(body!==null){assert.ok(op.schema,id+' body has a schema');samples.push({lesson:'CRUD reference',operation:id,schema:op.schema,body:bind(body,op.schema)});}
 if(op.method!=='GET'&&op.path.includes('{machineId}'))assert.ok(!url.includes(ctx.window.NVL72.hosts[0].id),'Mutations must not target the existing host by default');
 if(op.method!=='GET'&&op.resource==='site'&&op.path.includes('{siteId}'))assert.ok(!url.includes(D.site.id),'Site mutations must not target the paired site');
 const command=W.curl(id,params,body,D.baseUrl);assert.ok(command.includes('--request '+op.method));assert.ok(!command.includes('Bearer'),'No fabricated or persisted token');
}
assert.equal(W.bodyExample('create-expected-machine').isDpfEnabled,true);
for(const artifact of W.bodyExample('create-operating-system').ipxeTemplateArtifacts){
 assert.equal(artifact.cacheStrategy,'RemoteOnly','ARM64 artifacts must declare the cache strategy required by the live API');
}
assert.ok(W.bodyExample('create-vpc-prefix').ipBlockId.includes('TENANT_IP_BLOCK'));
assert.ok(W.bodyExample('create-instance').instanceTypeId.includes('REPLACE_WITH'));
for(const [index,host] of ctx.window.NVL72.hosts.entries()){
 for(const [slot,card] of host.dpus.entries()){
  const param=W.parameters('get-dpu-machine',{host:index+1,dpu:slot+1}).find(p=>p.name==='dpuMachineId');
  assert.equal(param.value,card.id);
 }
}
fs.writeFileSync('/tmp/dsx-crud-samples.json',JSON.stringify({samples,schemas:C.schemas}));
console.log(`PASS: ${Object.keys(C.operations).length} operations across ${Object.keys(W.resources).length} resources; ${samples.length} body templates; live read bindings, source pin, power enums and write-target separation.`);
