// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Contract workbench with simulation and same-origin live transports. */
'use strict';
(()=>{
const C=window.NICO_CONTRACT,D=window.DSX_DEPLOYMENT;
const e=value=>String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const text=value=>String(value??'').replace(/\bNICo\b/g,'DSX Services').replace(/\bDANTE\b/g,'DSX');
const placeholder=name=>'REPLACE_WITH_'+name;
const missing={instanceTypeId:placeholder('CREATED_INSTANCE_TYPE_UUID'),allocationId:placeholder('CREATED_ALLOCATION_UUID'),allocationConstraintId:placeholder('RETURNED_CONSTRAINT_UUID'),vpcId:placeholder('CREATED_VPC_UUID'),vpcPrefixId:placeholder('CREATED_VPC_PREFIX_UUID'),subnetId:placeholder('CREATED_SUBNET_UUID'),operatingSystemId:placeholder('CREATED_OS_UUID'),instanceId:placeholder('CREATED_INSTANCE_UUID'),expectedMachineId:placeholder('CREATED_EXPECTED_MACHINE_UUID'),expectedSwitchId:placeholder('CREATED_EXPECTED_SWITCH_UUID'),expectedPowerShelfId:placeholder('CREATED_EXPECTED_SHELF_UUID'),networkSecurityGroupId:placeholder('CREATED_SECURITY_GROUP_UUID'),sshKeyId:placeholder('CREATED_SSH_KEY_UUID'),sshKeyGroupId:placeholder('CREATED_SSH_KEY_GROUP_UUID'),machineAssociationId:placeholder('RETURNED_ASSOCIATION_UUID')};
const resources={
 'infrastructure-provider/current':['Provider identity','The provider organization is test-org. This is an identity read, not a provider creation API.'],
 'tenant/current':['Tenant identity','The tenant organization is also test-org in this lab. The tenant UUID differs from the organization name.'],
 site:['Sites','One Registered, online site. Preserve its pairing and registration; site creation is an instructor preparation operation.'],
 'site-explorer/endpoint':['BMC discovery','The StratumSIM rack has eight BMC endpoints: three host/DPU pairs, one NVLink switch and one power shelf. ReExplore targets BMC IP addresses, not endpoint UUIDs. Discovery actions can change lifecycle state.'],
 'expected-machine':['Expected Machines','The StratumSIM workshop has three expected hosts with DPF enabled, a workshop rack association and one attached DPU per host. Use the selected fixture identities; reset ingestion before replaying their creation.'],
 machine:['Discovered hosts','Three Ready ARM64 hosts each report one CPU, 8192 MB RAM and one BlueField DPU. No GPU capability is reported. Hosts are discovered; there is no POST /machine.'],
 dpu:['BlueField DPUs','Three Ready DPUs are associated with the hosts. This resource is read-only. The host-associated DPU view includes network configuration omitted from the list.'],
 'expected-switch':['Expected Switches','Declare switch identity, BMC address and rack placement, then compare the record with discovered equipment.'],
 'expected-power-shelf':['Expected Power Shelves','Declare a power shelf by its serial number, BMC identity and rack placement. Shelf declaration and physical power control are separate operations.'],
 'expected-rack':['Expected Racks','Create an Expected Rack using siteId, an operator-supplied rackId and a valid rackProfileId. Obtain a valid backend rack profile; no profile CRUD or Expected Rack Group endpoint exists in this contract. Bulk PUT replaces the site collection.'],
 rack:['Discovered racks','Inspect rack inventory, component relationships, validation and tasks. Rack 1 in the drawings groups the three simulated hosts.'],
 'tenant/account':['Tenant Accounts','The existing test-org tenant account is Ready. The provider must allocate compute and IP space before tenant provisioning.'],
 'instance/type':['Instance types','Create an ARM64 type matching the discovered capabilities, associate eligible machines, then allocate capacity to the tenant.'],
 allocation:['Allocations','Create two allocations, each with exactly one Reserved constraint: InstanceType for compute, then IPBlock for address space. The provider-owned source block supplies the tenant-derived IP prefix.'],
 ipblock:['IP Blocks','Read the provider pool and the block allocated to the current tenant at this site. Use the allocated block ID when creating a network.'],
 vpc:['VPCs','Ethernet Virtualizer is the workshop default. Create the VPC, wait for Ready, then create a Subnet.'],
 'vpc-prefix':['VPC Prefixes','FNN network resource. Requires a VPC and a Ready tenant IP Block. Use a site or VPC filter with the appropriate tenant access.'],
 subnet:['Subnets','Default address resource for ETHERNET_VIRTUALIZER. Requires a supported site/VPC model and tenant IP space. Use a site or VPC filter with the appropriate tenant access.'],
 'ipxe-template':['iPXE templates','Ten public templates are available. The example uses kernel-initrd; supply validated, reachable ARM64 kernel/initrd artifacts and suitable boot parameters. Listing a template does not establish successful OS installation.'],
 'operating-system':['Operating Systems','Define an ARM64 operating system using a supported Templated iPXE definition. Validate ARM64 artifacts and the entire boot path before class.'],
 instance:['Instances','Create an instance using allocated capacity, a Ready VPC/network and a bootable ARM64 OS. Instance Ready still needs guest and application checks.'],
 'network-security-group':['Network Security Groups','Declare application traffic rules by direction, protocol, CIDR and transport port. Substitute the tenant CIDRs and actual service port in the example. Associate the policy through a supported VPC or instance field, then verify permitted and denied traffic.'],
 sshkey:['SSH public keys','Register your own public key; private keys do not belong in API requests or this browser.'],
 sshkeygroup:['SSH key groups','Associate public keys and this site, then reference the returned group ID during instance creation. PATCH requires the current version from GET.'],
};
const simulationNotes={
 site:'One Registered site contains the three-host training rack. Site CRUD affects only this browser scenario.',
 'site-explorer/endpoint':'Six Out Of Band BMC endpoints: a host BMC and DPU BMC for each of the three hosts. ReExplore targets their IP addresses.',
 'expected-machine':'Declare intended host identity and rack placement, then compare it with the three discovered hosts. A new Expected record does not add physical hardware.',
 machine:'Three ARM64 hosts each expose one CPU, 8192 MB RAM and a BlueField DPU. A seeded instance occupies Host 1; subsequent instances use available eligible hosts. Hosts are discovered; there is no POST /machine.',
 dpu:'Three BlueField DPUs have distinct host associations, BMC addresses and DPU OS management interfaces. The host-associated view includes dpuNetworkConfig. This API is read-only.',
 rack:'One rack groups the three hosts plus reference NVLink-switch and power-shelf components. Inspect validation differences, power operations and task results.',
 'tenant/account':'A Ready account connects the workshop tenant and provider. Capacity examples reference its tenant ID.',
 ipblock:'A provider-owned 10.123.0.0/24 supplies tenant-derived address space. Read the returned tenant IP Block IDs after allocation and use them when creating networks.',
 vpc:'FNN, Ethernet Virtualizer and Flat examples use separate VPCs. A new VPC begins Pending and becomes Ready on its next GET.',
 'ipxe-template':'The kernel-initrd example requires ARM64 kernel/initrd artifacts and kernel parameters. The browser models the definition only.',
 'operating-system':'An ARM64 iPXE OS definition is associated with the training site. Artifact URLs are illustrative; the browser does not boot a guest.',
 instance:'Instances use existing VPC/network, instance-type, OS and SSH records. Creation reserves a host and returns Pending; the next GET returns Ready. Deletion releases the host.',
};
const lessonResources={foundation:['infrastructure-provider/current','tenant/current','tenant/account','site','machine','rack'],setup:['site','site-explorer/endpoint','tenant/account'],host:['machine','expected-machine','instance/type'],dpu:['dpu','machine','expected-machine','instance'],switch:['expected-switch','rack','site-explorer/endpoint','vpc'],power:['expected-power-shelf','rack'],rack:['rack','expected-rack'],capacity:['tenant/account','instance/type','allocation','ipblock','machine'],network:['vpc','vpc-prefix','subnet','network-security-group','ipblock'],boot:['ipxe-template','operating-system','sshkey','sshkeygroup'],capstone:['instance','vpc','subnet','vpc-prefix','operating-system','sshkeygroup','allocation']};
const resolve=s=>s?.$ref?{...C.schemas[s.$ref.split('/').pop()],...Object.fromEntries(Object.entries(s).filter(([k])=>k!=='$ref'))}:s||{};
function bodyExample(id){
 const op=C.operations[id],siteId=D.site.id,name='course-'+op.resource.replace(/\W+/g,'-');
 const examples={
  'create-site':{name:'course-dedicated-site',description:'Instructor-prepared training site'},
  'create-tenant-account':{tenantOrg:placeholder('NEW_TENANT_ORG')},
  'update-tenant-account':{siteCapabilities:[{siteIds:[],targetedInstanceCreation:true}]},
  'create-site-explorer-endpoint-action':{siteId,action:'ReExplore',target:'EndpointIds',endpointIds:[placeholder('NEW_BMC_IP_ADDRESS')]},
  'create-expected-machine':{siteId,name:'course-extra-host',bmcMacAddress:'02:00:00:00:10:01',chassisSerialNumber:'COURSE-NEW-HOST-01',isDpfEnabled:true,fallbackDPUSerialNumbers:[placeholder('NEW_DPU_SERIAL')],rackId:placeholder('OPERATOR_RACK_ID')},
  'create-expected-switch':{siteId,name,bmcMacAddress:'02:00:00:00:20:01',switchSerialNumber:'COURSE-NEW-SWITCH-01',nvosInterfaces:[{macAddress:placeholder('NEW_SWITCH_NVOS_MAC'),isPrimary:true}],rackId:placeholder('OPERATOR_RACK_ID')},
  'create-expected-power-shelf':{siteId,name,bmcMacAddress:'02:00:00:00:30:01',shelfSerialNumber:'COURSE-NEW-SHELF-01',rackId:placeholder('OPERATOR_RACK_ID')},
  'create-expected-rack':{siteId,rackId:placeholder('OPERATOR_RACK_ID'),rackProfileId:placeholder('VALID_BACKEND_RACK_PROFILE_ID'),name},
  'replace-all-expected-rack-legacy':{siteId,expectedRacks:[{siteId,rackId:placeholder('OPERATOR_RACK_ID'),rackProfileId:placeholder('VALID_BACKEND_RACK_PROFILE_ID'),name}]},
  'create-instance-type':{name:'course-arm64-8gb',siteId,controllerMachineType:'aarch64',machineCapabilities:[{type:'CPU',name:'Cortex-X925',count:1},{type:'Memory',name:'RAM',capacity:'8192 MB',count:1}]},
  'create-instance-type-machine-association':{machineIds:[placeholder('AUTHORIZED_UNALLOCATED_HOST_ID')]},
  'create-allocation':{name:'course-compute-capacity',siteId,tenantId:D.tenantId,allocationConstraints:[{resourceType:'InstanceType',resourceTypeId:missing.instanceTypeId,constraintType:'Reserved',constraintValue:1}]},
  'update-allocation-constraint':{constraintValue:1},
  'create-ipblock':{name,siteId,routingType:'DatacenterOnly',prefix:placeholder('VALIDATED_FREE_IPV4_PREFIX'),prefixLength:24,protocolVersion:'IPv4'},
  'create-vpc':{name:'course-vpc',siteId,networkVirtualizationType:'ETHERNET_VIRTUALIZER'},
  'update-vpc-virtualization':{networkVirtualizationType:'FNN'},
  'create-vpc-prefix':{name:'course-prefix',vpcId:missing.vpcId,ipBlockId:placeholder('RETURNED_TENANT_IP_BLOCK_UUID'),prefixLength:28},
  'create-subnet':{name:'course-subnet',vpcId:missing.vpcId,ipv4BlockId:placeholder('RETURNED_TENANT_IP_BLOCK_UUID'),prefixLength:28},
  'create-operating-system':{name:'course-arm64-linux',siteIds:[siteId],ipxeTemplateId:D.ipxeTemplateId,ipxeTemplateParameters:[{name:'kernel_params',value:placeholder('VALIDATED_ARM64_KERNEL_PARAMETERS')}],ipxeTemplateArtifacts:[{name:'kernel',cacheStrategy:'RemoteOnly',url:'https://REPLACE_WITH_LAB_ARTIFACT_HOST/arm64/vmlinuz'},{name:'initrd',cacheStrategy:'RemoteOnly',url:'https://REPLACE_WITH_LAB_ARTIFACT_HOST/arm64/initrd'}],userData:'#cloud-config\nwrite_files:\n  - path: /etc/workshop-platform\n    permissions: "0644"\n    content: |\n      project: workshop\n',allowOverride:true},
  'create-instance':{name:'course-worker',tenantId:D.tenantId,instanceTypeId:missing.instanceTypeId,vpcId:missing.vpcId,operatingSystemId:missing.operatingSystemId,interfaces:[{subnetId:missing.subnetId,isPhysical:true}],sshKeyGroupIds:[missing.sshKeyGroupId],userData:'#cloud-config\nwrite_files:\n  - path: /etc/workshop-platform\n    permissions: "0644"\n    content: |\n      project: workshop\n'},
  'update-machine':{instanceTypeId:missing.instanceTypeId},
  'create-or-update-machine-health-report':{source:'course-owned-probe',mode:'Merge',alerts:[{id:'CourseMaintenance',message:'Course maintenance example',classifications:['PreventAllocations']}]},
  'machine-power-control-machine':{action:'GracefulRestart',acknowledgeAttachedInstance:false},
  'power-control-rack':{siteId,state:'on'},
  'create-network-security-group':{name,siteId,statefulEgress:false,rules:[{"name":"allow-http-ingress-request","direction":"INGRESS","protocol":"TCP","action":"PERMIT","priority":100,"sourcePrefix":"REPLACE_WITH_TENANT_CIDR","destinationPrefix":"REPLACE_WITH_TENANT_CIDR","destinationPortRange":"8080"},{"name":"allow-http-egress-request","direction":"EGRESS","protocol":"TCP","action":"PERMIT","priority":110,"sourcePrefix":"REPLACE_WITH_TENANT_CIDR","destinationPrefix":"REPLACE_WITH_TENANT_CIDR","destinationPortRange":"8080"},{"name":"allow-http-egress-reply","direction":"EGRESS","protocol":"TCP","action":"PERMIT","priority":120,"sourcePrefix":"REPLACE_WITH_TENANT_CIDR","destinationPrefix":"REPLACE_WITH_TENANT_CIDR","sourcePortRange":"8080"},{"name":"allow-http-ingress-reply","direction":"INGRESS","protocol":"TCP","action":"PERMIT","priority":130,"sourcePrefix":"REPLACE_WITH_TENANT_CIDR","destinationPrefix":"REPLACE_WITH_TENANT_CIDR","sourcePortRange":"8080"}]},
  'create-ssh-key':{name:'course-key',publicKey:placeholder('YOUR_SSH_PUBLIC_KEY')},
  'create-ssh-key-group':{name:'course-access',siteIds:[siteId],sshKeyIds:[missing.sshKeyId]},
  'update-ssh-key-group':{name:'course-access-updated',version:placeholder('CURRENT_VERSION_FROM_GET')},
 };
 if(examples[id])return examples[id];
 if(!op.schema||op.method==='DELETE')return null;
 const schema=resolve(op.schema);
 // Remaining PATCH examples change metadata only and name every required field.
 const properties=schema.properties||{},body={};
 for(const key of schema.required||[])body[key]=sampleValue(key,properties[key]);
 if(properties.name)body.name=name+'-updated';
 else if(properties.description)body.description='Updated course-owned resource';
 return body;
}
function sampleValue(key,s){s=resolve(s);if(s.enum)return s.enum[0];if(s.type==='array')return [sampleValue(key,s.items)];if(s.type==='integer'||s.type==='number')return Math.max(1,s.minimum||0);if(s.type==='boolean')return false;return missing[key]||placeholder(key.replace(/([a-z])([A-Z])/g,'$1_$2').toUpperCase());}
function binding(name,op,context={}){
 if(window.WorkshopApi?.isLive())return window.WorkshopApi.binding(name,context);
 if(name==='org')return D.org;
 if(name==='siteId'||name==='siteID')return op.method!=='GET'&&op.resource==='site'?placeholder('CREATED_SITE_UUID'):D.site.id;
 if(name==='id')return op.resource==='expected-rack'?placeholder('EXPECTED_RACK_RECORD_UUID'):placeholder('DISCOVERED_RACK_ID');
 if(op.method==='GET'){
  const index=Math.max(0,Math.min(2,(Number(context.host)||1)-1));
  const read={machineId:D.hostIds[index],dpuMachineId:D.dpuIds[index],expectedMachineId:D.expectedMachineIds[index],accountId:D.accountId,ipBlockId:D.ipBlockId,ipxeTemplateId:D.ipxeTemplateId};
  if(read[name])return read[name];
 }
 return missing[name]||placeholder(name.replace(/([a-z])([A-Z])/g,'$1_$2').toUpperCase());
}
function parameters(id,context={}){const op=C.operations[id],captured=D.observations[id],q=captured?new URL('http://lab'+captured.path).searchParams:null;return (op.parameters||[]).map(p=>({...p,value:p.in==='path'?binding(p.name,op,context):q?.has(p.name)?q.get(p.name):p.required?binding(p.name,op,context):''}));}
function requestUrl(id,params=parameters(id),base=window.DSX_WORKSHOP_CONFIG?.apiBaseUrl||D.baseUrl){let path=C.operations[id].path;for(const p of params.filter(p=>p.in==='path'))path=path.replace('{'+p.name+'}',encodeURIComponent(p.value));const query=new URLSearchParams;for(const p of params.filter(p=>p.in==='query'&&p.value!==''))query.append(p.name,p.value);return base.replace(/\/$/,'')+path+(query.size?'?'+query:'');}
const quote=s=>"'"+s.replace(/'/g,"'\\''")+"'";
function curl(id,params,body,base){
 const op=C.operations[id],url=requestUrl(id,params,base);
 const lines=[`curl --fail-with-body --request ${op.method} ${quote(url)}`,"--header 'Accept: application/json'"];
 if(body!==null)lines.push("--header 'Content-Type: application/json'",'--data-raw '+quote(JSON.stringify(body,null,2)));
 return `# ${op.method==='GET'?'Read-only request':'Template: replace REPLACE_WITH values; writes were not executed'}\n# Local DSX Simulation Lab proxy supplies the lab identity. Direct REST access needs your own authentication.\n`+lines.join(' '+String.fromCharCode(92,10)+'  ');
}
function table(headers,rows){return `<div class="crud-table-scroll"><table><thead><tr>${headers.map(h=>`<th>${e(h)}</th>`).join('')}</tr></thead><tbody>${rows.map(row=>`<tr>${row.map(v=>`<td>${v}</td>`).join('')}</tr>`).join('')}</tbody></table></div>`;}
function fields(schema){schema=resolve(schema);return table(['Body field','Required','Type / format','Meaning'],Object.entries(schema.properties||{}).map(([name,s])=>{s=resolve(s);return [`<code>${e(name)}</code>`,(schema.required||[]).includes(name)?'Yes':'Optional',e([Array.isArray(s.type)?s.type.join(' / '):s.type,s.format,s.enum?'values: '+s.enum.join(', '):''].filter(Boolean).join(' · ')),e(text(s.description))];}));}
function operationLabel(id){const o=C.operations[id];return o.method+' · '+text(o.summary||id);}
function actions(resource){const all=Object.keys(C.operations).filter(id=>C.operations[id].resource===resource),root='/v2/org/{org}/nico/'+resource;return {all,core:[['Create','POST',false],['List','GET',false],['Read','GET',true],['Update','PATCH',true],['Delete','DELETE',true]].map(([label,method,detail])=>({label,id:all.find(id=>{const o=C.operations[id],tail=o.path.slice(root.length);return o.method===method&&(detail?/^\/\{[^}]+\}$/.test(tail):tail==='');})}))};}
const selections={};
function requestExample(id,context={}){
 const body=bodyExample(id),model=context.networkModel;
 if(id==='create-allocation'&&context.allocationResourceType==='IPBlock'){
  body.name='course-ip-capacity';
  body.allocationConstraints=[{resourceType:'IPBlock',resourceTypeId:D.ipBlockId,constraintType:'Reserved',constraintValue:26}];
 }
 if(!body||!model)return body;
 if(id==='create-vpc')body.networkVirtualizationType=model;
 if(id==='create-instance'){
  if(model==='FLAT'){body.autoNetwork=true;delete body.interfaces;delete body.secondaryVpcIds;delete body.dpuExtensionServiceDeployments;}
  else {delete body.autoNetwork;body.interfaces=[{[model==='FNN'?'vpcPrefixId':'subnetId']:model==='FNN'?missing.vpcPrefixId:missing.subnetId,isPhysical:true}];}
 }
 return body;
}
function mount(container,lesson,context={}){
 const preferred=lessonResources[lesson]||['site'];
 const target=C.operations[context.operation];
 let selected=target?{resource:target.resource,id:context.operation}:selections[lesson]||{resource:preferred[0]};
 function render(){
  const a=actions(selected.resource);selected.id=a.all.includes(selected.id)?selected.id:a.core.find(x=>x.label==='List'&&x.id)?.id||a.all[0];selections[lesson]=selected;
  const op=C.operations[selected.id],sim=window.SimulatedApi,example={params:parameters(selected.id,context),body:requestExample(selected.id,context),context},prepared=window.WorkshopApi.prepare(selected.id,example),params=prepared.params,body=prepared.body,observation=D.observations[selected.id];
  let currentRequest=null;
  container.innerHTML=`<div class="crud-workspace"><div class="crud-request-content"><div class="simulation-heading">${window.WorkshopApi?.controls()||'<span class="tag">Simulation · 3-host rack</span><small>Requests run in this browser.</small>'}</div><details class="crud-status"><summary>Lab connection details</summary><p>Configured deployment organization: <code>${e(window.DSX_WORKSHOP_CONFIG?.organization||"Not configured")}</code>. ${window.WorkshopApi?.isLive()?"Live identities are discovered from this deployment. Missing IDs must be supplied; no example identities are sent.":"The request workbench uses simulated identities."}</p><button id="simulation-reset" type="button" ${window.WorkshopApi?.isLive()?'hidden':''}>Reset simulated lab</button><p>Historical GET snapshot: ${e(new Date(D.observedAt).toLocaleString())}. <a href="${e(window.DSX_WORKSHOP_CONFIG?.nicoUIPath||D.uiUrl)}" target="_blank" rel="noopener">Open current infrastructure UI ↗ (snapshot IDs may differ)</a></p><p>Organization: <code>${e(D.org)}</code><br>Site: <code>${e(D.site.id)}</code><br>Tenant: <code>${e(D.tenantId)}</code></p></details>
   <div class="crud-selectors"><div><label for="crud-resource">Resource</label><select id="crud-resource"><optgroup label="For this step">${preferred.map(r=>`<option value="${e(r)}" ${selected.resource===r?'selected':''}>${e(resources[r][0])}</option>`).join('')}</optgroup><optgroup label="All course resources">${Object.keys(resources).filter(r=>!preferred.includes(r)).map(r=>`<option value="${e(r)}" ${selected.resource===r?'selected':''}>${e(resources[r][0])}</option>`).join('')}</optgroup></select></div><div><label for="crud-operation">Operation · ${a.all.length} available</label><select id="crud-operation">${a.all.map(id=>`<option value="${e(id)}" ${selected.id===id?'selected':''}>${e(operationLabel(id))}</option>`).join('')}</select></div></div>
   <div class="api-steps crud-actions">${a.core.map(x=>`<button data-crud-action="${e(x.id||'')}" ${x.id?'':'disabled'} ${x.id===selected.id?'class="active"':''}>${x.label}${x.id?'':' · unavailable'}</button>`).join('')}</div>
   <details class="crud-resource-notes"><summary>About ${e(resources[selected.resource][0])}</summary><p class="muted">${e(window.WorkshopApi?.isLive()?resources[selected.resource][1]:simulationNotes[selected.resource]||resources[selected.resource][1])}</p></details>
   <div class="crud-layout"><section class="card"><div class="row"><span class="method">${op.method}</span><code>${e(selected.id)}</code></div><h3>${e(text(op.summary))}</h3><div id="crud-url" class="endpoint"></div><details class="crud-bindings"><summary>Request URL & parameters</summary><label for="crud-base">API base URL</label><input id="crud-base" value="${e(window.DSX_WORKSHOP_CONFIG?.apiBaseUrl||D.baseUrl)}">
   <div class="crud-parameters">${params.filter(p=>p.in==='path'||p.required||['siteId','vpcId','pageSize'].includes(p.name)).map((p)=>`<label>${e(p.name)} <small>${e(p.in)} · ${p.required?'required':'optional'}</small><input data-crud-param="${e(p.name)}" data-crud-in="${e(p.in)}" value="${e(p.value)}" ${p.required?'required':''}></label>`).join('')}</div>
   ${params.some(p=>p.in==='query'&&!p.required&&!['siteId','vpcId','pageSize'].includes(p.name))?`<details><summary>Additional query filters</summary>${params.filter(p=>p.in==='query'&&!p.required&&!['siteId','vpcId','pageSize'].includes(p.name)).map(p=>`<label>${e(p.name)}<input data-crud-param="${e(p.name)}" data-crud-in="query" value="${e(p.value)}" placeholder="Omit filter"></label>`).join('')}</details>`:''}
   </details>${op.schema?`<label for="crud-body">${op.method==='DELETE'?'Optional':'Example'} JSON body</label><textarea id="crud-body" spellcheck="false" rows="14">${e(body===null?'':JSON.stringify(body,null,2))}</textarea>`:'<p class="muted">No request body.</p>'}
   <div class="actions"><button class="primary" id="crud-run">${window.WorkshopApi?.isLive()?"Send live request":"Simulate request"}</button><button id="crud-copy">Copy curl</button><button id="crud-reset">Reset example</button></div><p id="crud-copy-status" role="status" class="muted">${window.WorkshopApi?.isLive()?"Review the request, then Send to call the deployed NICo API.":"Edit the request, then simulate it to update the example lab."}</p></section></div></div><section class="card simulation-result" aria-label="API response" tabindex="0"><div class="row"><h3>Response</h3><span id="crud-http-status" class="tag" role="status"></span></div><p id="crud-simulation-note" class="muted"></p><pre id="crud-response" aria-live="polite"></pre><details><summary>Response headers</summary><pre id="crud-response-headers"></pre></details></section></div>
   <details class="crud-output"><summary>Curl & historical GET snapshot</summary><h3>Curl request</h3><pre id="crud-curl"></pre><h3>Historical GET result</h3><p id="crud-observed-note" class="muted"></p><pre id="crud-observed"></pre>
   <details><summary>Caller roles and operation behavior</summary><p class="crud-description">${e(text(op.description))}</p><p class="muted">Local DSX Simulation Lab development identity is supplied by its proxy. A different gateway needs valid organization-scoped authentication. A documented role does not establish that this caller can perform the operation.</p></details></details>
   <details class="crud-contract"><summary>Complete request parameters and body fields</summary>${table(['Parameter','Location','Required','Meaning'],params.map(p=>[e(p.name),e(p.in),p.required?'Yes':'Optional',e(text(p.description))]))}${op.schema?fields(op.schema):'<p>No JSON body schema.</p>'}${op.schema?`<details><summary>Request schema with nested definitions</summary><pre>${e(JSON.stringify(expand(op.schema),null,2))}</pre></details>`:''}</details>
   <details class="crud-contract" id="crud-response-contract"><summary>Documented response codes and schemas</summary>${table(['HTTP','Meaning'],Object.entries(op.responseDetails).map(([code,r])=>[e(code),e(text(r.description))]))}<pre id="crud-response-schema"></pre><p>Nested schemas are expanded from the pinned contract. Documented codes are separate from the GET observations above.</p></details>
   <details class="crud-contract"><summary>Dependency order, polling and cleanup</summary><ol><li>Read provider, tenant, site and discovered hardware; preserve identities managed by DSX Simulation Lab.</li><li>Create an instance type, associate eligible machines, then allocate compute and provider IP space to the tenant.</li><li>Read the returned tenant IP Block. Create an Ethernet Virtualizer VPC, wait for Ready, then create its Subnet.</li><li>Prepare ARM64 Templated iPXE artifacts and SSH access. Create an instance using returned IDs.</li><li>Poll GET with a deadline and backoff; reconcile timeouts before retrying POST. Verify guest connectivity and the application separately.</li><li>Delete only course-owned instances; wait for disappearance. Then delete their prefixes/subnets, VPCs and unused course OS/key/security resources. Release course allocations before removing machine/type associations and types. Preserve shared IP Blocks, sites and Expected Machines managed by DSX Simulation Lab.</li></ol><p>Rack, switch and power extensions need an independently configured backend profile and discovered rack. Bulk Expected Rack PUT replaces the entire site list and can remove declarations; it is not a routine update.</p></details>
   <p class="crud-provenance">Contract ${e(C.commit.slice(0,12))} · API ${e(C.version)} · ${Object.keys(C.operations).length} course operations. <a href="https://github.com/dsx-ai-factory/infra-controller/blob/${e(C.commit)}/rest-api/openapi/spec.yaml" target="_blank" rel="noopener">Source specification ↗</a></p>`;
  container.querySelector('#crud-resource').onchange=event=>{selected={resource:event.target.value};render();};
  container.querySelector('#crud-operation').onchange=event=>{selected.id=event.target.value;render();};
  container.querySelector('#crud-response-contract').addEventListener('toggle',event=>{
   if(!event.target.open)return;
   const responses=Object.fromEntries(Object.entries(op.responseDetails).map(([code,r])=>[code,{...r,content:r.content?Object.fromEntries(Object.entries(r.content).map(([type,value])=>[type,{...value,schema:expand(value.schema)}])):undefined}]));
   container.querySelector('#crud-response-schema').textContent=JSON.stringify(responses,null,2);
  });
  container.querySelectorAll('[data-crud-action]').forEach(b=>b.onclick=()=>{selected.id=b.dataset.crudAction;render();});
  function showResponse(response,preview=false,elapsed){
   const status=container.querySelector('#crud-http-status');status.textContent=`${preview?'Preview':window.WorkshopApi?.isLive()?'Live':'Simulated'} · HTTP ${response.status}${elapsed===undefined?'':' · '+elapsed+' ms'}`;status.dataset.success=String(response.status<400);
   container.querySelector('#crud-simulation-note').textContent=preview?'Example result. Click Simulate request to apply it to this browser’s lab.':window.WorkshopApi?.isLive()?window.WorkshopApi.responseNote(selected.id,response):'Simulated request completed. Subsequent calls use the updated lab state.';
   container.querySelector('#crud-response').textContent=response.body==null?'No response body (HTTP '+response.status+').':JSON.stringify(response.body,null,2);
   container.querySelector('#crud-response-headers').textContent=Object.entries(response.headers).map(([key,value])=>key+': '+value).join('\n')||'(none)';
  }
  function update(){
   try{
    const p=params.map(p=>{const input=[...container.querySelectorAll('[data-crud-param]')].find(x=>x.dataset.crudParam===p.name&&x.dataset.crudIn===p.in);return {...p,value:input?input.value:p.value};});
    const base=container.querySelector('#crud-base').value.trim(),value=container.querySelector('#crud-body')?.value.trim(),parsed=value?JSON.parse(value):null;
    currentRequest={params:p,body:parsed,base};
    const url=requestUrl(selected.id,p,base);container.querySelector('#crud-url').textContent=url;
    container.querySelector('#crud-curl').textContent=curl(selected.id,p,parsed,base);
    if(sim&&!window.WorkshopApi?.isLive())showResponse(sim.preview(selected.id,currentRequest),true);
    if(window.WorkshopApi?.isLive()){container.querySelector('#crud-http-status').textContent='Not sent';container.querySelector('#crud-response').textContent='Send the request to read the live API response.';container.querySelector('#crud-simulation-note').textContent=window.WorkshopApi.errors.join('; ');}
    const same=observation&&url===D.baseUrl+observation.path;
    container.querySelector('#crud-observed-note').textContent=same?`Captured HTTP ${observation.status} · ${new Date(observation.observedAt).toLocaleString()}${observation.status===403?' · Current caller is denied; use inventory health for the baseline.':''}`:op.method==='GET'?'No captured response for these parameters. Use the curl request to collect a current result.':'No live write was executed. Response schemas are documented below.';
    container.querySelector('#crud-observed').hidden=!same;
    container.querySelector('#crud-observed').textContent=same?JSON.stringify(observation.body,null,2):'';
   }catch(error){currentRequest=null;container.querySelector('#crud-curl').textContent='Correct the JSON body: '+error.message;container.querySelector('#crud-response').textContent='Correct the JSON body: '+error.message;container.querySelector('#crud-http-status').textContent='Invalid JSON';}
  }
  container.querySelectorAll('input,textarea').forEach(el=>el.addEventListener('input',update));
  if(selected.id==='create-allocation'){
   const selector=document.createElement('div');
   selector.innerHTML='<label for="crud-allocation-resource">Allocation resource</label><select id="crud-allocation-resource"><option value="InstanceType">Compute capacity</option><option value="IPBlock">IP address space</option></select><p class="muted">Send one request for each resource. Each allocation accepts exactly one constraint. Save both allocation IDs and verify each is Registered.</p>';
   container.querySelector('#crud-body').before(selector);
   const choice=selector.querySelector('select');choice.value=context.allocationResourceType||'InstanceType';
   choice.onchange=()=>{context={...context,allocationResourceType:choice.value};render();};
  }
  container.querySelector('#crud-reset').onclick=render;
  container.querySelector('#simulation-reset').onclick=()=>{sim?.reset();render();};
  container.querySelector('#crud-run').onclick=async()=>{
   update();const button=container.querySelector('#crud-run'),note=container.querySelector('#crud-copy-status');
   if(!currentRequest){note.textContent='Correct the JSON body before simulating the request.';return;}
   const request=JSON.parse(JSON.stringify(currentRequest)),id=selected.id,start=performance.now();button.disabled=true;button.textContent='Running…';
   await new Promise(resolve=>setTimeout(resolve,120));
   try{const response=await window.WorkshopApi.request(id,request);if(!container.contains(button))return;showResponse(response,false,Math.round(performance.now()-start));note.textContent=response.status<400?(window.WorkshopApi?.isLive()?'Live request completed.':'Request completed in the simulated lab.'):'Request rejected. Review the response and edit the request.';}
   catch(error){if(container.contains(button)){note.textContent=error.message;container.querySelector('#crud-http-status').textContent='Request failed';container.querySelector('#crud-response').textContent=error.message;}}
   finally{button.disabled=false;button.textContent=window.WorkshopApi?.isLive()?'Send live request':'Simulate request';if(container.contains(button))window.WorkshopApi.revealResponse(container);}
  };
  container.querySelector('#crud-copy').onclick=async()=>{const output=container.querySelector('#crud-curl').textContent,note=container.querySelector('#crud-copy-status');if(output.startsWith('Correct')){note.textContent=output;return;}try{await navigator.clipboard.writeText(output);note.textContent=window.WorkshopApi?.isLive()?'Displayed live request copied.':'Simulation example copied. Use real resource IDs before running it against a lab.';}catch{note.textContent='Select and copy the curl request above.';}};
  window.WorkshopApi?.bindControls(container);
  update();
 }
 render();
}
function expand(schema,seen=new Set(),depth=0){if(depth>9)return schema;const reference=schema?.$ref;if(reference&&seen.has(reference))return schema;const next=new Set(seen);if(reference)next.add(reference);const value=resolve(schema),out={...value};if(value.properties)out.properties=Object.fromEntries(Object.entries(value.properties).map(([k,v])=>[k,expand(v,next,depth+1)]));if(value.items)out.items=expand(value.items,next,depth+1);for(const kind of ['oneOf','anyOf','allOf'])if(value[kind])out[kind]=value[kind].map(v=>expand(v,next,depth+1));return out;}
window.CrudWorkbench={mount,bodyExample,requestExample,parameters,requestUrl,curl,resources,lessonResources};
})();
