// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Lesson-specific simulated diagrams. No infrastructure requests or live status. */
(()=>{
'use strict';
const D=window.HardwareExplorer.draw;
let foregroundCalloutId=0;
const esc=value=>String(value).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const a=(id,label,description,api=0)=>({id,label,description:description+(['p0','p1'].includes(id)?' '+window.ComponentReference.portBandwidth:''),api});
const specs={
 foundation:{title:'From a service request to rack infrastructure',kind:'architecture',caption:'Use the available rack through DSX Services; the site and DSX Services are already running',actions:[a('platform','Your platform','Capture the service your user needs, including compute, OS and networking requirements. Your platform presents the service and decides when the application is usable.'),a('adapter','Provisioning adapter','Translate the service request into tenant-scoped DSX Services requests. Keep the platform request ID and returned infrastructure IDs together so the resource lifecycle can be tracked.',1),a('nico','DSX Services control plane','Use the running DSX Services API to inspect inventory, manage infrastructure requests and observe resource state. Check the returned status before advancing the service workflow.',2),a('backend','Rack infrastructure','The available rack contains hosts, attached BlueField DPUs and management controllers. Inspect machine and rack inventory to find the resources that match your service requirements.',3)]},
 setup:{title:'Site and lab components',kind:'site',caption:'Three-host reference rack; ConnectX, GPUs and NVLink depend on the selected profile',actions:[a('site','Site 1','The site scopes discovery, machine inventory, tenant allocations and backend configuration.'),a('services','DSX Services','DSX Services are the lab software services supporting this site, including infrastructure orchestration and the selected simulation backend. Check authenticated API access, workflow services, Kubernetes health and backend connectivity separately.'),a('rack','Rack 1','The diagram groups three host/DPU pairs in simulated Rack 1. Real-world capacity depends on rack height, server size, networking, power and cooling. For example, a 42U rack has theoretical space for up to 42 one-unit (1U) hosts or 21 two-unit (2U) hosts before reserving space for switches and other equipment; larger AI servers reduce that count. Rack inventory is different from a successful deployment.'),a('ethernet','ToR · DPF profile','The top-of-rack Ethernet switch connects rack equipment in the DPF profile. It is separate from the host/DPU pairs and is not an NVLink switch.'),...['1','2','3'].map(n=>a('pair-'+n,'Host '+n+' + BlueField + 2 BMCs','This box groups Host '+n+', its attached BlueField DPU and their two separate hardware management controllers. The host BMC manages the server; the DPU BMC manages BlueField. Both controllers run their own firmware, separately from the host OS and DPU OS. Across the three demo pairs, that gives three hosts, three DPUs and six BMCs.',1))]},

 dpu:{title:'BlueField interfaces and management',kind:'dpu',caption:'Photo-inspired BlueField outline; internal callout positions are schematic. Port speed follows the actual SKU',actions:[a('dpu','BlueField card','Trace the DPU back to its host and verify the association in DSX Services inventory.',1),a('dpu-os','DPU SoC / OS','SoC means System-on-Chip: a physical chip combining several computing functions, such as CPU cores, memory controllers and networking hardware. In BlueField, the DPU SoC is the main processing chip, including Arm CPU cores and networking accelerators. The DPU OS is the software running on those Arm cores. The DPU BMC is a separate controller that monitors and manages the DPU. Think of the SoC as the DPU’s main computer, and the BMC as its remote caretaker.',1),a('dpu-bmc','DPU BMC','The DPU BMC is a physical controller on the BlueField card running its own firmware. It manages the DPU and is separate from both the DPU OS and the host BMC.',1),a('dpu-oob','RJ45 Out Of Band (OOB)','The reference card exposes a 1GbE RJ45 port for management. Connect it to the OOB management network: the BMC IP reaches the hardware controller; the DPU OS OOB IP reaches the DPU operating system. These endpoints share the cable but have distinct MAC/IP addresses.',1),a('p0','Port0 data port','QSFP112 port Port0 carries network traffic. Use the host-associated DPU view to inspect network configuration.',1),a('p1','Port1 data port','QSFP112 port Port1 is a second data interface. Supported protocol and speed depend on card/profile.',1),a('pcie','PCIe to host','PCIe attaches the DPU to the host. Its OS and BMC remain separate modeled environments.',1)]},
 switch:{title:'Ethernet and NVLink are different fabrics',kind:'switch',caption:'Schematic layout and connector counts. The NVLink backplane is separate from Ethernet; this extension requires a supported dataset',actions:[a('ethernet','Top-of-Rack (ToR) Ethernet switch','ToR stands for Top-of-Rack: the Ethernet switch that connects equipment in a rack to the wider network. The DPF-profile ToR carries Ethernet traffic and is separate from the NVLink GPU fabric.',0),a('nvlink','NVLink switch tray','A supported NVLink switch tray connects the GPU fabric and contains its own BMC inside the tray chassis. Its external management connection is separate from the NVLink fabric ports.',1),a('bmc','Switch BMC','The switch BMC is a physical hardware controller inside the NVLink switch tray, running its own firmware for attestation and recovery. The external management connection reaches this internal controller over the Out Of Band network. The BMC and the switch CPU running NvOS are separate components; their management identities support discovery and lifecycle.',0)]},
 power:{title:'Rack power and management paths',kind:'power',caption:'Conceptual extension; this shelf is not an extra device in the three-host baseline',actions:[a('shelf','Power shelf','Expected Power Shelf means your declaration of which shelf should exist and where. Compare its identity and rack placement with discovery.',0),a('bmc','Shelf BMC / PMC','The shelf management controller is hardware inside the power-shelf assembly, running its own firmware. Depending on the shelf, it is called a BMC or a Power Management Controller (PMC). Its external Out Of Band connection carries control and monitoring traffic; electrical power leaves separately through the DC output and busbar.',1),a('bus','DC busbar / rack loads','The DC busbar is the rack power-distribution path outside the power-shelf assembly. It carries DC output to rack loads such as compute hosts and switch trays. It is separate from the shelf BMC and its Ethernet management connection. For a NICo rack power request, inspect any returned task results and the subsequent observed state. RMS power RPCs themselves are synchronous; RMS firmware/image jobs use separate polling.',2)]},
 network:{title:'Separate management and tenant data',kind:'network',caption:'Physical interfaces and logical tenant resources are different layers',actions:[a('ethernet','Ethernet ToR','The DPF-profile ToR is an Ethernet device, separate from an NVLink switch.',0),a('host-oob','Host Out Of Band (OOB)','Host BMC management is separate from tenant traffic on the DPU data ports.',0),a('dpu-oob','DPU Out Of Band (OOB)','The DPU management RJ45 reaches its management plane; it is not the tenant data path.',0),a('p0','Port0 data port','Data traffic uses the supported BlueField interface. An FNN instance references a VPC Prefix.',3),a('p1','Port1 data port','The second data port also needs a supported network/profile mapping; a ready API resource does not prove traffic delivery.',3),a('vpc','Tenant VPC','FNN uses VPC Prefixes; Ethernet Virtualizer uses Subnets; Flat uses neither.',1)]},
 capstone:{title:'Your service depends on each readiness gate',kind:'capstone',caption:'Provisioning flow; infrastructure Ready and application Ready are separate',actions:[a('intent','Platform request','Resolve tenant, organization, sizing and supported site capabilities.',0),a('network','VPC + network','Create the selected network model and substitute actual returned IDs into dependent requests.',0),a('instance','DSX Services instance','Persist the instance ID and use bounded readiness polling.',2),a('service','Runtime + application','Bootstrap and verify the application only on a supported executable backend; StratumSIM-only does not establish guest/application readiness.',3)]}
};
specs.rack={title:'Validate Infrastructure Inventory',kind:'validation',caption:'Read-only validation APIs; rack-specific reads use a discovered rack ID',actions:[
 a('validation-inventory','Find registered racks','Read actual rack inventory at the selected site. Keep the returned rack IDs for detail, validation and task reads; use each id exactly as returned.',0),
 a('validation-site','Validate the site','Read site-wide expected-versus-discovered differences. Inspect missing, unexpected, mismatch and match counts plus detailed diffs; an HTTP 200 is not a clean validation result.',1),
 a('validation-detail','Inspect a registered rack','Read the selected rack and its components using its discovered UUID and owning siteId. Skip this live read if no registered rack exists.',2),
 a('validation-diffs','Read rack validation differences','Inspect the selected rack’s component differences and identify missing, unexpected or mismatched identity and placement fields. Reuse earlier component health evidence.',3),
 a('validation-tasks','Review infrastructure tasks','Read tasks targeting the selected rack. Inspect their actual states and results; observe Pending or Running tasks with a deadline. An empty list does not prove successful bringup.',4)
]};
// Workflow milestones describe operator actions, separately from the hardware below.
const milestone=(id,label,description,operation,related=[])=>({id,label,description,operation,related});
const workflows={
 dpu:{heading:'DPU INSPECTION',hardware:'BLUEFIELD HARDWARE',stages:[
  milestone('dpu-pairing','Confirm host association','Read the DPUs attached to the selected host. Compare hostMachineId, DPU identity and its BMC with the host inventory and declared serial references. There is no separate Expected DPU creation endpoint in this REST contract.','get-dpu-machines',['dpu','pcie']),
  milestone('dpu-discovery','Inspect discovered DPU','List discovered DPUs for the site and identify the selected host’s card. Record its DPU ID, BMC identity and serial information. Site-wide results omit detailed network configuration; use the host-associated view for that.','get-all-dpu-machines',['dpu','dpu-bmc','dpu-oob']),
  milestone('dpu-provisioning','Track provisioning','Inspect the associated DPU’s reported state, agent version and software components. The configured backend and DPF workflow perform provisioning; this GET observes their results and does not start DPF deployment. Retain errors or missing state as unresolved.','get-dpu-machines',['dpu-os','dpu-bmc']),
  milestone('dpu-interfaces','Inspect interfaces','Read interfaces and dpuNetworkConfig from the host-associated DPU view. Keep the Out Of Band management interface distinct from Port0 and Port1 data ports. Reported configuration does not demonstrate packet forwarding or tenant isolation.','get-dpu-machines',['dpu-oob','p0','p1']),
  milestone('dpu-state','Check health and state','Inspect the DPU health and state returned for this host. Confirm its identity and host association still agree before using it. Missing health, an unready state or unsupported backend behavior remains unresolved; guest and application readiness are separate.','get-dpu-machines',['dpu','dpu-os'])
 ]},
 switch:{heading:'NVLINK SWITCH ONBOARDING',hardware:'SWITCH HARDWARE',stages:[
  milestone('switch-declare','Declare switch identity','Inspect existing declarations before registering an Expected Switch. Use the actual NVLink tray serial, BMC MAC, supported NvOS management identities and rack placement. An accepted declaration records intent; it does not establish discovery or readiness. This sequence does not configure the Ethernet Top-of-Rack switch.','create-expected-switch',['nvlink','bmc']),
  milestone('switch-discover','Discover management interfaces','Inspect Site Explorer endpoints for the switch BMC and supported management interfaces. Check the observed identity, exploration status and errors against the prepared management connectivity and credentials. A reachable endpoint alone does not establish a usable fabric.','get-all-site-explorer-endpoint',['bmc']),
  milestone('switch-match','Match identity and placement','Read Expected Switch records and compare their serial, BMC MAC, NvOS MACs and rackId with discovery observations. This response is intended inventory; carry forward the observed values separately instead of treating the declaration as discovery evidence.','get-all-expected-switch',['nvlink','bmc']),
  milestone('switch-initialize','Track initialization','Read the discovered rack and locate this switch by serial and component identity. Inspect firmwareVersion, operationStatus and management details when reported; use backend lifecycle evidence for initialization stages the rack response does not expose. Use the id returned by rack discovery.','get-rack',['nvlink','bmc']),
  milestone('switch-validate','Inspect validation and state','Read the rack validation differences for this switch and compare its identity and placement. A successful GET returns the report; it does not run switch validation or prove initialization, fabric health or performance. Combine the differences with the reported component state and backend evidence.','validate-rack',['nvlink'])
 ]},
 power:{heading:'POWER SHELF ONBOARDING',hardware:'POWER HARDWARE',stages:[
  milestone('power-declare','Declare shelf identity','Inspect existing records before declaring an Expected Power Shelf. Supply its real shelf serial, BMC MAC, manufacturer and rack placement. This records the intended inventory and does not discover the shelf or change its electrical power state.','create-expected-power-shelf',['shelf','bmc']),
  milestone('power-discover','Discover shelf BMC','Inspect Site Explorer for the shelf’s management endpoint and reported identity. Match its BMC MAC and serial to the declaration, and inspect exploration errors. Management traffic reaches the shelf BMC; electrical power flows through the separate DC bus.','get-all-site-explorer-endpoint',['bmc']),
  milestone('power-match','Match shelf and placement','Read the Expected Power Shelf records and compare serial, BMC identity and rackId with observations from discovery. These records describe what should exist; they are not a live power reading. Resolve identity or placement differences before operational actions.','get-all-expected-power-shelf',['shelf','bmc']),
  milestone('power-initialize','Track initialization','Read the discovered rack, locate its power-shelf component and inspect operationStatus, firmwareVersion and management details when available. Use actual backend lifecycle evidence for stages absent from this response; a declaration alone does not establish initialization.','get-rack',['shelf','bmc']),
  milestone('power-state','Inspect reported power state','Read this shelf’s powerState and operationStatus in the discovered rack. An accepted power command or completed task is separate from this observed state. Missing fields remain unverified; simulated state does not demonstrate electrical delivery or thermal behavior. Select the DC bus below to inspect the separate rack power action.','get-rack',['shelf','bus'])
 ]},
 rack:{heading:'INFRASTRUCTURE VALIDATION',hardware:'REFERENCE RACK LAYOUT',stages:specs.rack.actions}
};
for(const [lesson,workflow]of Object.entries(workflows))window.HardwareNumbers.register(Object.fromEntries(workflow.stages.map((item,index)=>[item.id,[index+1,item.label,item.description]])));

const collapsed=new Map(),choices=new Map();
function mount(container,lesson,context={},options={}){
 if(lesson.id==='host'){window.HostOnboarding.mount(container,lesson,context,options);return;}
 const spec=specs[lesson.id];if(!container||!spec)return;
 const workflow=workflows[lesson.id],actions=workflow?[...workflow.stages,...(spec.kind==='validation'?[]:spec.actions)]:spec.actions,requested=actions.find(x=>x.id===context.part),choiceKey=lesson.id+':'+(context.host||'')+':'+(context.part||'');
 const numbering=window.HardwareNumbers.scope(lesson.id,actions.map(item=>item.id));
 let chosen=choices.get(choiceKey)||requested?.id||actions[0].id;
 if(!actions.some(x=>x.id===chosen))chosen=actions[0].id;
 const host=['1','2','3'].includes(context.host)?context.host:'1';
 const contextLabel=context.host?`Host ${host} / ${requested?.label||spec.title}`:spec.title;
 container.innerHTML=`<details class="lesson-visual hardware-explorer" ${collapsed.get(lesson.id)?'':'open'}><summary><span>${spec.kind==='validation'?'Validation workflow':'Component explorer'}</span><span class="lesson-visual-context">${esc(contextLabel)}</span></summary><div class="lesson-visual-body">${workflow?'<p class="component-workflow-hint">Select a timeline stage or a hardware component to inspect its purpose and matching API request.</p>':`<div class="lesson-focus-controls" role="group" aria-label="Diagram components">${actions.map(x=>`<button type="button" data-lesson-part="${x.id}" aria-pressed="false">${window.HardwareNumbers.badge(x.id,lesson.id,numbering)}${esc(x.label)}</button>`).join('')}</div>`}<div class="lesson-visual-layout"><div class="lesson-visual-surface"></div><div class="lesson-visual-explanation"><div class="eyebrow">${esc(lesson.component)}${context.host?` · HOST ${host}`:''}</div><h3 class="lesson-selected-title"></h3><p class="lesson-selected-description" aria-live="polite"></p><div class="lesson-network-slot"></div><div class="lesson-port-usage"></div><div class="lesson-selected-definitions"></div><p class="lesson-diagram-caption">${esc(spec.caption)}</p><button type="button" class="lesson-diagram-api">Open matching API request →</button><p class="lesson-diagram-operation"></p></div></div>${spec.kind==='validation'?'':window.ComponentReference.reference(lesson.id)}</div></details>`;
 const details=container.querySelector('details'),surface=container.querySelector('.lesson-visual-surface');
 const inspection=container.querySelector('.lesson-visual-explanation');
 details.addEventListener('toggle',()=>{collapsed.set(lesson.id,!details.open);if(details.open)draw();});
 function focused(id,x,y,w,h,label,kind='host',labelY,subtitles=[]){
  const active=id===chosen,metal=['ethernet','nvlink','shelf','members','pair-1','pair-2','pair-3'].includes(id);
  const face=metal?D.chassis(x,y,w,h):D.rect(x,y,w,h,kind==='dpu'?'var(--hw-board)':'var(--hw-face)',active?'var(--green)':'var(--hw-edge)',3,`stroke-width="${active?2.5:1.5}"`);
  return `<a href="#${lesson.id}" data-focus-part="${id}" class="hw-hotspot" aria-label="Highlight ${esc(label)}" data-selected="${active}">${face}${id==='host-os'?D.text(x+w/2,y+h/2-3,'ARM64 Linux','','middle')+D.text(x+w/2,y+h/2+13,'Host OS','','middle'):D.text(x+w/2,labelY??(y+h/2+4-subtitles.length*8),esc(label),metal?'on-gold':'','middle')}${subtitles.map((line,i)=>D.text(x+w/2,y+h/2+4-subtitles.length*8+(i+1)*15,esc(line),metal?'on-gold':'secondary','middle')).join('')}</a>`;
 }
 function appliance(id,label,x,y,w,ports='qsfp',subtitle=''){
  let out=focused(id,x,y,w,subtitle?82:68,label,'host',subtitle?y+23:undefined);out+=D.vents(x+w-48,y+7,32,8);
  if(subtitle)out+=D.text(x+w/2,y+42,subtitle,'on-gold','middle');
  const portY=y+(subtitle?57:43),count=Math.max(2,Math.floor((w-28)/25));for(let i=0;i<count;i++)out+=ports==='rj45'?D.rj45(x+12+i*25,portY,18,14):D.qsfp(x+12+i*25,portY,18,14);
  return out;
 }
 function flow(w,items,label){const stride=102;let out=D.svg(w,items.length*stride-28,label);for(let i=0;i<items.length;i++){const [id,title]=items[i];out+=focused(id,12,8+i*stride,w-24,58,title);if(i<items.length-1){const y=66+i*stride;out+=D.arrow(w/2,y+8,w/2,y+36,'var(--hw-pcie)');}}return out+'</svg>';}
 function rackDiagram(w,isSite=false){
  const focus=(part,label,shape,n)=>{
   const id=part==='host'?'pair-'+n:part;
   if(['rack','ethernet','host'].includes(part))return `<a href="#${lesson.id}" data-focus-part="${id}" class="hw-hotspot" aria-label="Highlight ${part==='host'?'Host '+n+' + BlueField + 2 BMCs':part==='rack'?'Rack 1':'ToR · DPF profile'}">${shape}</a>`;
   if(['nvlink','shelf'].includes(part))return D.componentLink(part,label,shape,n);
   return `<g class="hw-reference-component">${shape}</g>`;
  };
  const rack=D.rack(w,{focus}),offset=isSite?86:0,height=Number(rack.match(/viewBox="0 0 [^ ]+ ([^"]+)"/)[1]);
  let out=D.svg(w,height+offset,'Site inventory and the three-host rack, with separate ConnectX, BlueField and rear NVLink connections. Component presence depends on the hardware profile.');
  if(isSite)out+=focused('site',10,5,w-20,34,'Site 1')+focused('services',10,46,w-20,30,'DSX Services');
  out+=`<g transform="translate(0 ${offset})">`+rack.slice(rack.indexOf('>')+1,-6)+'</g></svg>';
  return out;
 }
 function networkDiagram(w){
  let out=D.svg(w,462,'Separate management and tenant interfaces, with ConnectX and GPU connections distinct from the host-associated BlueField card.');
  out+=appliance('ethernet','ToR · Ethernet (profile)',10,8,w-20,'rj45');
  out+=focused('vpc',10,111,w-20,44,'Tenant VPC / network resource');
  const focus=(part,label,shape,n)=>['host-oob','dpu-oob','p0','p1'].includes(part)?`<a href="#network" data-focus-part="${part}" class="hw-hotspot" aria-label="${esc(label)}">${shape}</a>`:`<g class="hw-reference-component">${shape}</g>`;
  out+=D.hostUnit(10,208,w-20,host,focus);
  out+=D.line(w/2,163,w/2,196,'var(--hw-data)',1.5)+D.circle(w/2,196,3,'var(--hw-data)');
  out+=D.text(w/2,425,'Management ≠ tenant data ≠ GPU fabric','secondary','middle');
  return out+'</svg>';
 }
 function switchDiagram(w){
  const x=24,unitW=w-76,busX=w-29,trayY=330;
  let out=D.svg(w,526,'Top of Rack management Ethernet is separate from GPU NVLink. Three compute-tray rear connections meet the rack backplane and the separate NVLink switch tray, whose BMC is inside the tray.').replace('data-metal-finish="champagne-gold"','data-metal-finish="champagne-gold" data-hardware-style="rack-v2"');
  out+=appliance('ethernet','Top-of-Rack Ethernet',x,10,unitW,'rj45');
  out+=D.text(x+unitW/2,100,'VTEP 10.120.0.1/32','secondary','middle')+D.text(x+unitW/2,118,'cp-uplink 10.125.0.1/30','secondary','middle');
  out+=D.text(x,147,'COMPUTE TRAYS · REAR VIEW','component-workflow-heading');
  for(let i=0;i<3;i++){
   const y=160+i*49;
   out+=D.chassis(x,y,unitW,37,2)+D.text(x+13,y+23,`Host ${i+1} · GPUs`,'on-gold hw-unit-label')+D.text(x+unitW-14,y+23,'NVLink · rear','on-gold hw-unit-label','end');
   out+=D.rect(x+unitW-3,y+13,6,12,'var(--hw-steel)','var(--hw-edge)',1);
   out+=D.line(x+unitW+3,y+19,busX,y+19,'var(--hw-nvlink)',1.5)+D.circle(busX,y+19,2.5,'var(--hw-nvlink)');
  }
  out+='<g data-nvlink-tray>';
  out+=focused('nvlink',x,trayY,unitW,112,'NVLink switch tray','host',trayY+22);
  for(let i=0;i<Math.max(3,Math.floor((unitW-100)/14));i++)out+=D.rect(x+13+i*14,trayY+42,9,4,'#6c694c','none',0)+D.rect(x+13+i*14,trayY+49,9,4,'#6c694c','none',0);
  out+=focused('bmc',x+unitW-108,trayY+37,92,35,'Switch BMC');
  out+=D.text(x+13,trayY+84,'Rear backplane','on-gold hw-unit-label');
  out+=D.rect(x+unitW-3,trayY+78,6,12,'var(--hw-steel)','var(--hw-edge)',1);
  out+=`<a href="#switch?part=bmc" data-focus-part="bmc" class="hw-hotspot" aria-label="Inspect switch BMC management port">${D.rj45(x+unitW-73,trayY+83,23,18)}</a>`;
  out+='</g>';
  out+=D.line(busX,179,busX,trayY+84,'var(--hw-nvlink)',1.5)+D.line(x+unitW+3,trayY+84,busX,trayY+84,'var(--hw-nvlink)',1.5)+D.circle(busX,trayY+84,2.5,'var(--hw-nvlink)');
  out+=D.line(x+unitW-61,trayY+101,x+unitW-61,478,'var(--hw-oob)',1.5)+D.circle(x+unitW-61,478,3,'var(--hw-oob)');
  out+=D.text(w/2,500,'Out Of Band management network','secondary','middle');
  return out+'</svg>';
 }
 function powerDiagram(w){
  let out=D.svg(w,458,'Power shelf with its BMC or PMC inside. An independent Out Of Band management connection leaves the shelf; DC output feeds an external busbar and the rack loads.');
  out+=D.text(w/2,16,'AC input','secondary','middle')+D.line(w/2,20,w/2,34,'var(--hw-pcie)',2.5);
  out+='<g data-power-shelf>';
  out+=focused('shelf',10,34,w-20,224,'Power shelf','host',61);
  out+=D.screw(16,41)+D.screw(w-16,41)+D.screw(16,251)+D.screw(w-16,251);
  const unit=(w-60)/6;for(let i=0;i<6;i++){const x=24+i*(unit+2);out+=D.steel(x,86,unit-4,35);out+=D.vents(x+6,94,unit-16,18);}
  out+=focused('bmc',24,154,170,45,'Shelf BMC / PMC');
  out+=D.line(109,199,109,216,'var(--hw-oob)',1.7);
  out+=`<a href="#power?part=bmc" data-focus-part="bmc" class="hw-hotspot" aria-label="Inspect shelf BMC management port">${D.rj45(95,216,28,22)}</a>`;
  out+=D.text(109,250,'Management','on-gold','middle');
  out+=D.text(w-37,197,'DC output','on-gold','end');
  out+=D.circle(w-42,219,5,'#bfa146','#70532a')+D.circle(w-30,219,5,'#d4b96b','#70532a');
  out+='</g>';
  out+=D.line(109,238,109,291,'var(--hw-oob)',1.7)+D.circle(109,291,3,'var(--hw-oob)');
  out+=D.text(109,313,'Out Of Band','secondary','middle')+D.text(109,330,'management network','secondary','middle');
  out+=D.line(w-36,224,w-36,282,'var(--hw-pcie)',3.5);
  out+=`<a href="#power?part=bus" data-focus-part="bus" class="hw-hotspot" aria-label="Inspect DC busbar and rack loads">${D.rect(w-45,282,18,63,'#ceb263','#73542a',1)}</a>`;
  out+=D.text(w-61,317,'DC busbar','secondary','end');
  out+=D.line(w-36,345,w-36,382,'var(--hw-pcie)',3.5);
  out+=`<a href="#power?part=bus" data-focus-part="bus" class="hw-hotspot" aria-label="Inspect rack loads supplied by the DC busbar">${D.rect(10,382,w-20,46,'var(--hw-face)','var(--hw-edge)',3)}${D.text(w/2,410,'Rack loads · hosts / switches','','middle')}</a>`;
  out+=D.text(w/2,450,'Nominal 50–51V DC · reference shelf','secondary','middle');
  return out+'</svg>';
 }
 function validationRack(w){
  const focus=(part,label,shape)=>part==='rack'?`<a href="#rack" data-focus-part="validation-detail" class="hw-hotspot" aria-label="Inspect registered rack inventory">${shape}</a>`:`<g class="hw-reference-component">${shape}</g>`;
  return D.rack(w,{focus});
 }
 function withTimeline(w,hardware){
  const top=workflow.stages.length*52+64,height=Number(hardware.match(/viewBox="0 0 [^ ]+ ([^"]+)"/)[1]);
  let out=D.svg(w,top+height,workflow.heading.toLowerCase()+' timeline above the component illustration.');
  out+=D.text(14,16,workflow.heading,'component-workflow-heading');
  workflow.stages.forEach((item,index)=>{
   const y=48+index*52;
   out+=`<a href="#${lesson.id}?${lesson.id==='dpu'?`host=${host}&amp;`:''}part=${item.id}" data-lesson-part="${item.id}" data-focus-part="${item.id}" data-stage-y="${y}" class="hw-hotspot component-workflow-stage" aria-label="Inspect ${esc(item.label)}" aria-pressed="${item.id===chosen}"><path d="M14 ${y-22}H${w-14}V${y+22}H14Z" fill="transparent" stroke="none"/>${D.text(60,y+4,esc(item.label))}</a>`;
   if(index<workflow.stages.length-1)out+=D.line(32,y+14,32,y+38,'var(--hw-edge)',1.5,'class="component-workflow-rail"');
  });
  out+=D.text(14,top-22,workflow.hardware,'component-workflow-heading');
  return out+`<g class="component-workflow-hardware" transform="translate(0 ${top})">`+hardware.slice(hardware.indexOf('>')+1,-6)+'</g></svg>';
 }
 function render(w){switch(spec.kind){case'validation':return validationRack(w);case'architecture':return flow(w,[['platform','Your Platform'],['adapter','Provisioning adapter'],['nico','DSX Services REST / workflows'],['backend','Rack infrastructure']],'Platform integration responsibilities');case'site':return rackDiagram(w,true);case'dpu':return D.board(w,true);case'switch':return switchDiagram(w);case'power':return powerDiagram(w);case'rack':return rackDiagram(w);case'network':return networkDiagram(w);case'capstone':return flow(w,[['intent','Tenant / platform request'],['network','VPC + matching network'],['instance','DSX Services instance → Ready'],['service','Runtime + app → healthy']],'Platform to Platform readiness gates');}}
 function draw(){if(!details.open&&surface.firstElementChild)return;const w=Math.round(surface.getBoundingClientRect().width)||Math.max(310,Math.round(container.getBoundingClientRect().width)-32);if(w<=0)return;const hardware=render(w);surface.innerHTML=workflow?withTimeline(w,hardware):hardware;const image=surface.querySelector('svg');image.dataset.focusedPart=chosen;
  if(spec.kind==='dpu'){for(const link of surface.querySelectorAll('a[data-hw-part]')){link.dataset.focusPart=link.dataset.hwPart;if(link.dataset.hwPart===chosen)link.classList.add('lesson-part-selected');}}
  // Card title and PCIe edge become selectable along with the already-linked ports.
  if(spec.kind==='dpu')for(const [selector,id,label]of [['.component-workflow-hardware > text.hw-label','dpu','BlueField card'],['[data-card-pcie]','pcie','PCIe to host']]){
   const element=image.querySelector(selector),link=document.createElementNS('http://www.w3.org/2000/svg','a');
   link.setAttribute('href',`#dpu?host=${host}&part=${id}`);link.dataset.focusPart=id;link.setAttribute('class','hw-hotspot');link.setAttribute('aria-label','Inspect '+label);element.replaceWith(link);link.append(element);
  }
  surface.querySelectorAll('[data-focus-part]').forEach(el=>{
   el.classList.toggle('lesson-part-selected',el.dataset.focusPart===chosen);
   el.classList.toggle('component-workflow-related',actions.find(item=>item.id===chosen).related?.includes(el.dataset.focusPart)===true);
   el.setAttribute('aria-pressed',String(el.dataset.focusPart===chosen));
  });
  if(workflow)for(const item of actions){const link=surface.querySelector(`[data-focus-part="${item.id}"]`);if(link)link.dataset.lessonPart=item.id;}
  window.HardwareNumbers.annotate(image,lesson.id,{scope:numbering});
  if(spec.kind==='site'){
   // Hardware details paint after their chassis links. Reuse each callout above
   // those details while preserving its owning link, numbering and transforms.
   for(const marker of image.querySelectorAll('a > .component-number-svg')){
    marker.id=`site-callout-${++foregroundCalloutId}`;
    marker.querySelector('circle').style.cssText='fill:var(--text);stroke:var(--bg);stroke-width:1.5px';
    marker.querySelector('text').style.cssText='fill:var(--bg);font:700 10px system-ui;text-anchor:middle;dominant-baseline:central;text-decoration:none';
    const foreground=document.createElementNS('http://www.w3.org/2000/svg','use');
    foreground.setAttribute('href','#'+marker.id);
    foreground.setAttribute('class','component-number-foreground');
    foreground.setAttribute('aria-hidden','true');
    foreground.style.pointerEvents='none';
    marker.parentElement.parentElement.append(foreground);
   }
  }
  surface.insertAdjacentHTML('beforeend',window.LabNetworking.key(lesson.id,host,numbering));
  surface.querySelectorAll('[data-network-select]').forEach(button=>{button.setAttribute('aria-pressed',String(button.dataset.networkSelect===chosen));button.onclick=()=>{const part=button.dataset.networkSelect;select(part);surface.querySelector(`[data-network-select="${part}"]`)?.focus({preventScroll:true});};});
  for(const stage of surface.querySelectorAll('.component-workflow-stage')){
   const marker=stage.querySelector('.component-number-svg'),y=stage.dataset.stageY;
   marker.querySelector('circle').setAttribute('cx','32');marker.querySelector('circle').setAttribute('cy',y);marker.querySelector('circle').setAttribute('r','12');
   marker.querySelector('text').setAttribute('x','32');marker.querySelector('text').setAttribute('y',y);
  }
  if(workflow){const index=workflow.stages.findIndex(item=>item.id===chosen);inspection.querySelector('.eyebrow').textContent=index>=0?`${spec.kind==='validation'?'Validation':'Workflow'} stage ${index+1} / ${workflow.stages.length}`:lesson.component+(context.host?` · HOST ${host}`:'');}

  const item=actions.find(x=>x.id===chosen);container.querySelector('.lesson-visual-context').textContent=(context.host?`Host ${host} / `:'')+item.label;inspection.querySelector('.lesson-selected-title').innerHTML=window.HardwareNumbers.badge(item.id,lesson.id,numbering)+window.HardwareIcons.inline(item.id,lesson.id)+'<span class="lesson-selected-name">'+esc(item.label)+'</span>';inspection.querySelector('.lesson-selected-description').textContent=item.description;
  inspection.querySelector('.lesson-network-slot').innerHTML=window.LabNetworking.panel(lesson.id,chosen,host);
  inspection.querySelector('.lesson-port-usage').innerHTML=spec.kind==='validation'?'':window.ComponentReference.usage(lesson.id,chosen);
  inspection.querySelector('.lesson-selected-definitions').innerHTML=spec.kind==='validation'?'':window.ComponentReference.selected(lesson.id,chosen);
  window.HardwareNumbers.correlate(container,surface.querySelector('svg'));
  window.HardwareNumbers.correlate(inspection,surface.querySelector('svg'));
  container.querySelectorAll('[data-lesson-part]').forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.lessonPart===chosen)));
  const operationId=item.operation||lesson.ops[Math.min(item.api,lesson.ops.length-1)].id,index=lesson.ops.findIndex(op=>op.id===operationId),operation=window.NICO_CONTRACT.operations[operationId];inspection.querySelector('.lesson-diagram-operation').textContent=`${operation.method} · ${String(operation.summary).replace(/\bNICo\b/g,'DSX Services')}`;
  const contractRequest=workflow&&spec.kind!=='validation';
  inspection.querySelector('.lesson-diagram-api').onclick=()=>contractRequest||index<0?options.onRequest?.({operation:operationId}):options.onApi?.(index);
  options.onSelection?.({id:item.id,operation:operationId,...(!contractRequest&&index>=0?{index}:{})});
 }
 function select(id){if(!actions.some(x=>x.id===id))return;chosen=id;choices.set(choiceKey,id);draw();}
 container.querySelectorAll('.lesson-focus-controls [data-lesson-part]').forEach(button=>button.onclick=()=>select(button.dataset.lessonPart));
 surface.addEventListener('click',event=>{const link=event.target.closest('[data-focus-part]');if(link&&actions.some(x=>x.id===link.dataset.focusPart)){event.preventDefault();select(link.dataset.focusPart);surface.querySelector(`[data-focus-part="${link.dataset.focusPart}"]`)?.focus();}});
 const observer=new ResizeObserver(()=>{if(!container.isConnected){observer.disconnect();return;}draw();});observer.observe(surface);draw();
 options.onInspector?.(inspection);
}
window.LessonDiagrams={mount};
})();
