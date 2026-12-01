// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Build self-contained step skills from the same curriculum, commands and API examples as the UI. */
'use strict';
const fs=require('node:fs'),path=require('node:path'),vm=require('node:vm'),{execFileSync}=require('node:child_process');
const root=path.resolve(__dirname,'..'),out=path.join(root,'assets/ai-skills');
const context={window:{HardwareNumbers:{register(){}}},URL,URLSearchParams};
for(const file of ['assets/contract.js','curriculum.js','day2-linux.js','day2-curriculum.js','day2-networking.js'])vm.runInNewContext(fs.readFileSync(path.join(root,file),'utf8'),context);
// Do not load deployment.js: downloads contain templates, not captured identities or responses.
context.window.DSX_DEPLOYMENT={org:'REPLACE_WITH_ORG',site:{id:'REPLACE_WITH_SITE_UUID'},tenantId:'REPLACE_WITH_TENANT_UUID',hostIds:['REPLACE_WITH_HOST_ID'],dpuIds:['REPLACE_WITH_DPU_ID'],expectedMachineIds:['REPLACE_WITH_EXPECTED_MACHINE_UUID'],accountId:'REPLACE_WITH_ACCOUNT_UUID',ipBlockId:'REPLACE_WITH_PROVIDER_IP_BLOCK_UUID',ipxeTemplateId:'REPLACE_WITH_IPXE_TEMPLATE_UUID',observations:{}};
for(const file of ['crud-workbench.js','install-lab.js'])vm.runInNewContext(fs.readFileSync(path.join(root,file),'utf8'),context);
const {NICO_CONTRACT:C,LESSONS:L,CrudWorkbench:W,InstallLab:Install}=context.window;
const prose=value=>String(value??'').replace(/\bNICo\b/g,'DSX Services').replace(/\bDANTE\b/g,'DSX Simulation Lab');
const names={install:'dsx-install-simulation-lab',setup:'dsx-inspect-lab-infrastructure',host:'dsx-onboard-compute-hosts',dpu:'dsx-inspect-bluefield-dpus',switch:'dsx-register-switches',power:'dsx-manage-power-shelves',rack:'dsx-validate-infrastructure',foundation:'dsx-map-platform-services',capacity:'dsx-allocate-tenant-capacity',network:'dsx-declare-tenant-network',boot:'dsx-prepare-os-access',capstone:'dsx-build-iaas-paas-flow','routed-management':'dsx-connect-routed-management','service-routes':'dsx-publish-service-routes','admin-fabric':'dsx-extend-admin-overlay','tenant-reachability':'dsx-control-tenant-reachability','topology-change':'dsx-change-routing-policy'};
const extraResources={setup:['machine','dpu','expected-machine'],dpu:['site-explorer/endpoint'],power:['site-explorer/endpoint'],network:['instance'],capstone:['ipblock','subnet','sshkeygroup','machine']};
const details={
 install:'Use a dedicated ARM64 target and a new workspace. Read the approved source-stack guide before running commands. Fill every source revision, target, dataset and SSH path. Run workshop-start and keep its runner open while completing the Day 0 device declarations. A built image, running cursor or HTTP 200 does not establish terminal deployment success.',
 setup:'Start with read-only provider, tenant and site discovery. List every page of hosts, DPUs, Expected Machines and BMC endpoints. The StratumSIM workshop has three host/DPU pairs, one NVLink switch and one power shelf: eight BMC endpoints. Record actual counts and relationships. Do not create inventory to make a mismatched lab resemble the drawing.',
 host:'Inspect existing Expected Machines first. After a course reset, declare all three hosts from the selected prepared fixture and complete the switch and power-shelf declarations before waiting for ingestion. Return for host and health reads after the connector has enrolled the complete fixture. For an already declared lab host, reuse its identity and perform discovery/validation reads. Create an Expected Machine only for a new, authorized backend host using its actual chassis serial and BMC MAC; example MACs/serials are not lab equipment. There is no POST /machine. BMC means Baseboard Management Controller: a physical service processor running management firmware, reachable independently of the host OS. A health-report 403 leaves evidence missing; resolve access or withhold admission.',
 dpu:'Keep this step read-only: inspect site DPU inventory and the host-associated detail endpoint. Record host pairing, reported state, health, agent/software versions and interface configuration. Distinguish the BlueField BMC and DPU OS management addresses sharing the Out Of Band RJ45 connection from Port0/Port1. Record actual card and link capabilities. The DPU resource has no create/update API in this contract. Provisioning and NIC changes use a separate approved backend/DPF workflow; tenant network declaration and instance attachment belong to later steps.',
 switch:'First inspect whether the dataset has the intended switch, rack profile and BMC endpoints. Treat Ethernet Top of Rack switches and NVLink Switch Trays as separate equipment and fabrics. Read the switch serial from BMC discovery, not from an unrelated NVOS serial. The pinned schema requires nvosInterfaces with at least one entry; nvosMacAddresses is deprecated and ignored. Obtain the deployment-matched schema before writes. Declare an Expected Switch only when its backend identity and rack placement exist; otherwise record the missing extension. Expected inventory does not prove port configuration, firmware readiness or fabric performance.',
 power:'First confirm that the backend has the shelf and a registered rack with an appropriate profile. If absent, report the unsupported extension and stop before shelf/power writes. For supported equipment, use its real BMC MAC and shelf serial. A rack power action affects the whole rack: run it only when that action and affected workloads are within the user-authorized task. Record task completion and the subsequent observed state separately.',
 rack:'Execute the five read-only guided calls: get-all-rack, validate-racks, get-rack, validate-rack and get-rack-tasks. Earlier guided component steps do not call these APIs. Inspect site validation counts and detailed Missing, Unexpected and Mismatch results. Use a discovered rack ID for rack detail, validation and tasks; pass the id exactly as returned. If discovery returns no racks, record site-wide findings and leave rack-specific checks unverified. Inspect task states and results with a deadline. Empty diffs or an empty task list do not establish full readiness. Reuse earlier component health evidence in the final ready/withhold decision. This step performs no registrations or power actions.',
 foundation:'Translate one platform request into its customer/tenant mappings stored in the Platform Database. Discover provider and tenant identities, site capabilities and eligible compute. Record which resources DSX Services reconcile and which platform integrations own runtime, DNS and storage. Do not call the service ready until its applicable connectivity, runtime and application checks pass.',
 capacity:'Reuse the tenant account when it already exists. Read actual host capabilities, existing type associations and allocations; choose an authorized, available host. Derive the type body from inventory rather than assuming the sample CPU/memory. As provider, create the type, associate machines, then create separate Reserved compute and IP allocations, each with exactly one constraint. Use the default create-allocation body for compute, then --body references/allocation-ip.json for address space. Read each allocation until Registered and retain both IDs. As tenant, read the Ready derived tenant IP Block; the provider block ID is not the tenant-derived block ID.',
 network:'Ethernet Virtualizer is the workshop default. Read site capabilities and tenant-owned IP space before selecting a model. Create a Network Security Group using the actual tenant CIDRs and service ports, and bind its returned ID through supported fields. The stateless HTTP example permits request and reply legs within one VPC; add scoped rules for required DSX services and approved external destinations. Create the VPC and poll it to Ready. FNN uses create-vpc-prefix and vpcPrefixId; ETHERNET_VIRTUALIZER uses create-subnet and subnetId; FLAT skips both, requires autoNetwork: true and omitted interfaces/secondaryVpcIds, and needs an eligible zero-DPU/NIC-mode host with operator-created HostInband segments with no conflicting VPC binding. Shared segments may be unbound; any binding must match the requested Flat VPC. The three managed-DPU host baseline cannot run that alternative; the operator must enforce underlay routing and firewall isolation. The guided calls use Subnets; substitute VPC Prefix operations only for a supported FNN deployment. Verify policy enforcement with real allowed/denied traffic after instance attachment.',
 boot:'Inspect the iPXE template and its required parameters/artifacts first. Supply reachable, bootable ARM64 kernel/initrd artifacts and validated kernel parameters. Verify the OS is Ready and its OS list response has a Synced association with the selected site before creating an instance. Register public SSH keys only; keep private keys outside APIs and reports. Associate the key group with the correct site. For key-group PATCH, use the current version from GET. Verify retrieval from the booting machine network; an OS record alone does not prove boot or SSH.',
 capstone:'Validate all prerequisite ownership and Ready states using live reads. Before POST, persist the Platform request identity, desired spec and resource ownership in the Platform Database. Create the instance using the selected network model, then persist the returned ID and poll with a deadline. After a lost response, reconcile the existing instance before another POST. Read interfaces and inspect assigned IP/MAC addresses. Only an executable guest backend can establish SSH, runtime and application readiness. Check DNS and storage through their owning integrations; there are no invented DSX volume/DNS endpoints.',
};
for(const lesson of L.filter(item=>item.day===2))details[lesson.id]=lesson.context+' '+lesson.boundary;
function example(id,model,lesson){
 const body=W.requestExample(id,{networkModel:model});
 if(!body)return body;
 const identities={
  'create-expected-machine':{bmcMacAddress:'REPLACE_WITH_NEW_HOST_BMC_MAC',chassisSerialNumber:'REPLACE_WITH_NEW_HOST_SERIAL'},
  'create-expected-switch':{bmcMacAddress:'REPLACE_WITH_NEW_SWITCH_BMC_MAC',switchSerialNumber:'REPLACE_WITH_NEW_SWITCH_SERIAL'},
  'create-expected-power-shelf':{bmcMacAddress:'REPLACE_WITH_NEW_SHELF_BMC_MAC',shelfSerialNumber:'REPLACE_WITH_NEW_SHELF_SERIAL'},
 };
 Object.assign(body,identities[id]||{});
 if(lesson.ops.find(item=>item.id===id)?.body?.networkSecurityGroupId)body.networkSecurityGroupId='REPLACE_WITH_CREATED_SECURITY_GROUP_UUID';
 if(id==='create-network-security-group')for(const rule of body.rules){
  rule.sourcePrefix=rule.destinationPrefix='REPLACE_WITH_TENANT_CIDR';
  for(const port of ['sourcePortRange','destinationPortRange'])if(rule[port])rule[port]='REPLACE_WITH_APPLICATION_PORT';
 }
 return body;
}
function collectSchemas(value,schemas={}){
 if(!value||typeof value!=='object')return schemas;
 if(value.$ref){const name=value.$ref.split('/').pop();if(!schemas[name]&&C.schemas[name]){schemas[name]=C.schemas[name];collectSchemas(schemas[name],schemas);}}
 for(const item of Object.values(value))collectSchemas(item,schemas);
 return schemas;
}
function configFor(operations){
 const tokens=[...new Set(JSON.stringify(operations).match(/REPLACE_WITH_[A-Z0-9_]+/g)||[])].sort();
 return {baseUrl:'REPLACE_WITH_API_BASE_URL',networkModel:'ETHERNET_VIRTUALIZER',values:Object.fromEntries(tokens.map(token=>[token,token]))};
}
function apiUsage(first){return `## Use the request helper

Run commands from this extracted skill directory. Requires Python 3.9+. The helper lists, previews or executes one request; it never retries or polls automatically.

\`\`\`sh
cp references/config.example.json config.json
# Set baseUrl to the gateway origin, or http://127.0.0.1:8888/proxy/nico-rest
# for the Visualizer (use its configured port). Fill the required identity values.
# Set DSX_API_TOKEN privately in the agent's environment when the gateway needs bearer authentication.
python3 scripts/request.py
python3 scripts/request.py ${first} --config config.json
# Inspect the rendered URL, method and JSON, then send the selected request:
python3 scripts/request.py ${first} --config config.json --execute --output result.json
\`\`\`

The local lab proxy may supply its development identity; a direct gateway requires valid authentication and the documented provider/tenant role. The helper's preview omits bearer credentials. Its execution reads \`DSX_API_TOKEN\` without printing it. Do not add tokens or private keys to config.json, prompts, scripts or evidence. Use a separate config for each provider/tenant organization when needed; an organization name in the URL is not a tenant UUID.

\`--param name=value\` overrides a documented path/query parameter; repeated query values can be supplied as an array through a config binding. \`--body body.json\` supplies a complete JSON body. Set \`networkModel\` to \`FNN\`, \`ETHERNET_VIRTUALIZER\` or \`FLAT\`; VPC creation and instance creation examples follow the selected model. The virtualization-update call accepts only FNN in the pinned contract. The helper rejects unresolved placeholders and mismatched prefix/subnet operations. It checks template bindings, not schema validity or backend support: review required fields and roles in requests.json before execution. Paginate list responses until all relevant records are examined.

Use the actual returned ID to replace the next request's corresponding placeholder. Reference CRUD calls are alternatives for inspection, maintenance or authorized cleanup; do not execute the workbench as a batch. Inspect existing state and skip creation when a matching owned resource already exists.
`;}
fs.mkdirSync(out,{recursive:true});
// Retire only files owned by the previous generated manifest. Preserve unexpected files.
const manifestPath=path.join(out,'manifest.js');
if(fs.existsSync(manifestPath)){
 const previous=JSON.parse(fs.readFileSync(manifestPath,'utf8').match(/window\.AI_SKILLS=(\{[\s\S]*?\n\});/)[1]);
 const activeNames=new Set(L.map(lesson=>names[lesson.id]));
 const activeZips=new Set(L.map((lesson,index)=>`${String(index+1).padStart(2,'0')}-${names[lesson.id]}.zip`));
 for(const item of Object.values(previous)){
  const archive=path.resolve(root,item.path);
  if(path.dirname(archive)===out&&!activeZips.has(path.basename(archive)))fs.rmSync(archive,{force:true});
  if(!activeNames.has(item.name)&&/^dsx-[a-z0-9-]+$/.test(item.name)){
   const folder=path.join(out,item.name);
   for(const file of ['SKILL.md','references/workflow.md','references/api-workbench.md','references/requests.json','references/config.example.json','references/install-settings.example.json','references/install-commands.md','scripts/request.py'])fs.rmSync(path.join(folder,file),{force:true});
   for(const relative of ['references','scripts','']){const directory=path.join(folder,relative);if(fs.existsSync(directory)&&fs.readdirSync(directory).length===0)fs.rmdirSync(directory);}
  }
 }
}
const manifest={};
for(const [index,lesson] of L.entries()){
 const name=names[lesson.id],dir=path.join(out,name),refs=path.join(dir,'references');
 fs.mkdirSync(refs,{recursive:true});
 const write=(file,value)=>fs.writeFileSync(path.join(dir,file),typeof value==='string'?value:JSON.stringify(value,null,2)+'\n');
 const prerequisites=index===0?'Instructor-approved source access and revisions, supported equipment dataset, operator tools, and a dedicated ARM64 target with SSH/sudo.':`A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: ${L[index-1].title}. Inspect existing lab state rather than repeating installation.`;
 const resourceSet=new Set([...(W.lessonResources[lesson.id]||[]),...(extraResources[lesson.id]||[]),...(!lesson.commands?['infrastructure-provider/current','tenant/current','site']:[])]);
 const operations={};
 for(const [id,op] of Object.entries(C.operations))if(!lesson.commands&&(lesson.day===2?lesson.ops.some(item=>item.id===id):(resourceSet.has(op.resource)||lesson.ops.some(item=>item.id===id)||(lesson.id==='network'&&id==='get-all-machine')))){
  operations[id]={...op,parameters:W.parameters(id).map(p=>({...p,value:p.in==='query'&&p.name==='siteId'?'REPLACE_WITH_SITE_UUID':p.value})),bodies:Object.fromEntries(['FNN','ETHERNET_VIRTUALIZER','FLAT'].map(model=>[model,example(id,model,lesson)]))};
 }
 const workflow=`# ${lesson.title}\n\nDay ${lesson.day} · Step ${index+1} of ${L.length}\n\n${prose(lesson.goal)}\n\n## Prerequisites\n\n${prerequisites}\n\n## Execute this workflow\n\n${lesson.steps.map(([title,body],i)=>`${i+1}. **${prose(title)}.** ${prose(body)}`).join('\n\n')}\n\n## Operational guidance\n\n${details[lesson.id]}\n\n## Completion evidence\n\n${prose(lesson.deliverable)}\n\n${prose(lesson.boundary)}\n`;
 write('references/workflow.md',workflow);
 if(lesson.activities){
  const topologyIntro='Explain DSX configuration against the customer-provided network and its agreed rack interconnect. No external network emulator is required. Keep prefixes, VLAN/VRF context, next hops/BGP peers, service VIPs, MTU, permitted protocols and reciprocal routes together.';
  write('references/topology-runbook.md',`# ${lesson.title}\n\n${topologyIntro} [linux-networking.md](linux-networking.md) is an optional manual reference.\n\n${lesson.activities.map((item,i)=>`## ${i+1}. ${item.label}\n\n${item.description}\n\nOwner: ${item.owner}. Execution: ${item.backend}.${item.gate?' Version gate: '+item.gate+'.':''}\n\n\`\`\`${item.language||'sh'}\n${item.code}\n\`\`\`\n\n[Public reference](${item.reference})\n`).join('\n')}\nA copied command is not execution evidence. Never execute newer-release reference routes against the pinned lab.\n`);
  if(lesson.id==='tenant-reachability')fs.appendFileSync(path.join(refs,'topology-runbook.md'),'\nFollow the [three-host east-west exercise](networking/east-west.md) for the address map, server setup, NSG block/restore and VPC isolation checks. External access can use a customer-provided approved endpoint.\n');
  for(const relative of ['east-west.md','east-west.html']){const target=path.join(refs,'networking',relative);fs.mkdirSync(path.dirname(target),{recursive:true});fs.copyFileSync(path.join(root,'labs/networking',relative),target);}
  const linux=context.window.DAY2_LINUX;
  write('references/linux-networking.md',`# ${linux.title}\n\n${linux.intro}\n\n${linux.scope}\n\n${linux.sections.map(s=>`## ${s.title}\n\n${s.description}\n\n\`\`\`${s.language}\n${s.code}\n\`\`\`\n`).join('\n')}\n## References\n\n${linux.references.map(s=>`- [${s.title}](${s.url})`).join('\n')}\n`);
  write('references/linux-setup.sh',linux.sections[0].code.replace(/^(#![^\n]*\n)/,'$1# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.\n# SPDX-License-Identifier: Apache-2.0\n')+'\n');
 }
 let execution;
 if(lesson.commands){
  const settings=Install.defaultSettings();
  write('references/install-settings.example.json',settings);
  write('references/install-commands.md',lesson.commands.map((item,i)=>`## ${i+1}. ${item.label}\n\n${item.description}\n\n\`\`\`sh\n${Install.command(i,settings)}\n\`\`\`\n\nCheck: ${item.check}\n\nSource: ${item.source}\n`).join('\n') + `\n## Requested reset and replay\n\nUse the resource IDs recorded for this site and workshop rack.\n\n\`\`\`sh\n${Install.resetCommand(settings)}\n\`\`\`\n`);
  execution='Read [install-commands.md](references/install-commands.md) for the five command stages and their checks. Review [install-settings.example.json](references/install-settings.example.json) to collect inputs. Replace every placeholder in the command blocks, then run the stages in order in the approved source checkout. Use the actual source guide for host preparation. Edit the protected .env through the agent file tools instead of launching the interactive vi command. Start the foreground Docker runner in a persistent PTY session, keep it open and use a second terminal for verification. Commands are the same defaults as the course Build & run panel; downloaded bundles do not include browser-entered settings.';
 }else{
  const schemas=collectSchemas(operations);
  write('references/requests.json',{provenance:{commit:C.commit,sha256:C.sha256,version:C.version,source:`https://github.com/dsx-ai-factory/infra-controller/blob/${C.commit}/rest-api/openapi/spec.yaml`},guidedSequence:lesson.ops.map(item=>({operation:item.id,note:prose(item.note)})),operations,schemas});
  const allocationIp=operations['create-allocation']?W.requestExample('create-allocation',{allocationResourceType:'IPBlock'}):null;
  if(allocationIp)write('references/allocation-ip.json',allocationIp);
  write('references/config.example.json',configFor({...operations,...(allocationIp?{allocationIpExample:allocationIp}:{})}));
  fs.mkdirSync(path.join(dir,'scripts'),{recursive:true});
  fs.copyFileSync(path.join(root,'scripts/skill-request.py'),path.join(dir,'scripts/request.py'));
  const first=lesson.ops.find(item=>C.operations[item.id].method==='GET')?.id||'get-all-site';
  write('references/api-workbench.md',`# ${lesson.title} · API workbench\n\n${apiUsage(first)}\n## Guided operation order\n\n${lesson.ops.map((item,i)=>`${i+1}. \`${item.id}\` — ${C.operations[item.id].method} \`${C.operations[item.id].path}\`${item.note?'\n   '+prose(item.note):''}`).join('\n\n')}\n\nThe guided order is a live workflow with capability gates. Run identity and prerequisite reads first; skip create operations when a matching resource exists. Apply the capability gates in workflow.md. Ethernet Virtualizer is the default. Network steps substitute VPC Prefix operations for FNN and skip prefix/subnet operations for Flat.\n\n## Available calls\n\n| Operation | Method | Resource |\n|---|---|---|\n${Object.entries(operations).map(([id,op])=>`| \`${id}\` | ${op.method} | ${op.resource} |`).join('\n')}\n\n## Contract\n\nPinned API ${C.version}, source commit \`${C.commit}\`, SHA-256 \`${C.sha256}\`. requests.json includes exact paths, parameters, caller-role descriptions, request schemas, response codes and referenced schemas. The course contract matches the pinned infrastructure source. Compare your deployment revision before using writes; if it differs, obtain its matching contract. No captured responses or browser rehearsal outcomes are included. Human-facing terms say DSX Services; technical API paths, schema names and source identifiers remain exact.\n`);
  execution='Read [api-workbench.md](references/api-workbench.md), then inspect the relevant operations in [requests.json](references/requests.json). Copy [config.example.json](references/config.example.json) to config.json, bind current lab identities and select the supported network model. Use `python3 scripts/request.py` to list calls, preview the selected call, and add `--execute` to send that one request. Save real responses with `--output` and follow the workflow dependency order. Never execute every CRUD example as a batch.';
 }
 if(lesson.id==='tenant-reachability')execution+=' Follow [the three-host east-west exercise](references/networking/east-west.md) for the address map, instance prerequisites and packet tests. The Day 2 request helper contains GET operations only. Use the Day 1 workbench and the deployed contract for the exercise-owned allocation/instance/NSG changes. External access can use an approved customer endpoint; no network emulator is required. Record live packet evidence separately from browser previews.';
 else if(lesson.activities)execution+=' Read [topology-runbook.md](references/topology-runbook.md). Explain the topology, map the customer interconnect agreement to DSX settings, and use the bundled GET operations only for requested live inspection. No gateway deployment is required. The manual Linux reference is optional; execute it only when separately requested. Newer profile mutations remain release-gated and absent from requests.json.';
 const description=`Execute the DSX Simulation Lab course step ${index+1}: ${lesson.title.replace('→','to')}. Use when a user asks an AI agent to run this training step, perform its infrastructure workflow, or verify its live lab results. Includes ${lesson.activities?'read-only DSX Services templates and a version-gated routing runbook':lesson.commands?'installation commands and readiness checks':'pinned DSX Services API templates and a request helper'}.`;
 write('SKILL.md',`---\nname: ${name}\ndescription: ${JSON.stringify(description)}\n---\n\n# ${lesson.title}\n\n${prose(lesson.goal)}\n\n## Scope and inputs\n\n${prerequisites}\n\nExecute only this requested step on the user-selected lab. Downloading the skill does not select a target or grant access. Follow the executing agent's permission rules. Reuse the authorization and scope already provided by the user. If required lab inputs are missing, collect them before dependent operations while continuing independent inspection.\n\n## Procedure\n\n1. Read [workflow.md](references/workflow.md), including prerequisites and completion evidence.\n2. ${execution}\n3. ${details[lesson.id]}\n4. Record current observations, returned resource IDs and checks in the platform ownership/evidence record. Advance only when prerequisites and actual outcomes agree.\n\n## Reconciliation and completion\n\nInspect existing resources before creating new ones. Keep platform request identity, organization, tenant/site, returned IDs, resource ownership and last observed state together. The workshop uses WISB (What It Should Be) for intended inventory and WIRI (What It Really Is) for observed inventory; these mnemonics are not additional API resource types. Expected records and SKU validation remain distinct concepts. Neither an accepted request nor an Expected record proves readiness.\n\nFor asynchronous operations, poll the documented GET/task endpoint with backoff and a finite deadline (for example 5, 10, then 15 seconds, at most 10 minutes). On a timeout or lost POST response, read and reconcile by recorded identity before retrying. Do not blindly replay creates. Treat authorization failures as missing evidence. Never copy a browser rehearsal result into live evidence.\n\nReport what was executed, actual HTTP/terminal results, resource IDs, readiness checks and any unmet capability or access requirement. ${prose(lesson.deliverable)} Distinguish API reconciliation, guest connectivity, runtime health and application readiness. ${lesson.day===2?'Topology explanations and API reads do not establish packet forwarding. Optional packet tests need running guests and actual DPU/fabric evidence.':'StratumSIM-only work cannot establish executable guest/application success.'}\n\nDo not run automatic teardown. If cleanup is requested, remove only resources recorded as owned in the Platform Database in reverse dependency order and verify completion; preserve shared infrastructure, other tenants, existing sites and backend-managed declarations.\n`);
 const zipName=`${String(index+1).padStart(2,'0')}-${name}.zip`;
 // Standard-library ZIP support keeps the site and generator free of package dependencies.
 execFileSync('python3',['-c',`import pathlib,sys,zipfile\nfolder=pathlib.Path(sys.argv[1]); target=pathlib.Path(sys.argv[2])\nwith zipfile.ZipFile(target,'w',zipfile.ZIP_DEFLATED) as archive:\n for item in sorted(folder.rglob('*')):\n  if item.is_file() and '__pycache__' not in item.parts:\n   info=zipfile.ZipInfo(str(item.relative_to(folder.parent)),date_time=(2026,10,20,0,0,0))\n   info.compress_type=zipfile.ZIP_DEFLATED; info.external_attr=0o100644<<16\n   archive.writestr(info,item.read_bytes())`,dir,path.join(out,zipName)]);
 manifest[lesson.id]={name,title:lesson.title,path:'assets/ai-skills/'+zipName,bytes:fs.statSync(path.join(out,zipName)).size};
}
fs.writeFileSync(path.join(out,'manifest.js'),'// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.\n// SPDX-License-Identifier: Apache-2.0\n/* Generated by scripts/build-ai-skills.cjs. */\nwindow.AI_SKILLS='+JSON.stringify(manifest,null,2)+';\nwindow.AI_LAUNCH_DEFAULTS={workspace:window.DANTE_WORKSHOP_CONFIG?.agentWorkspace||""};\n');
console.log(`Built ${L.length} step skill ZIPs in assets/ai-skills.`);
