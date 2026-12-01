// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Host ingestion walkthrough. Selecting stages never runs infrastructure requests. */
(()=>{
'use strict';
const D=window.HardwareExplorer.draw,C=window.NICO_CONTRACT;
const e=value=>String(value).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const docs='https://docs.nvidia.com/infra-controller/documentation/';
const stages=[
 {id:'host-expected',number:61,label:'Declare expected host',operation:'create-expected-machine',related:['host','host-bmc'],
  description:'Declare the host you intend to ingest. An Expected Machine records the selected site, host BMC MAC and chassis serial, plus supported placement and lifecycle settings. Inspect existing declarations before adding a new identity. Working first-contact credentials and the configured trust policy are prerequisites for ingestion; a declaration alone is insufficient.',
  fields:[['Supply','Site ID, host BMC MAC, chassis serial and the credentials required by the real ingestion workflow. Credentials are prepared securely outside this course.'],['Compare','Workshop mnemonic WISB (What It Should Be): declared identity and placement. Expected inventory and SKU validation are related but distinct API concepts.'],['Continue when','The intended identity is registered once, in the correct site. An accepted declaration alone does not establish discovery or readiness.']],
  additional:['get-all-expected-machine'],source:'provisioning-day-0/ingesting-hosts-rest-api'},
 {id:'host-discover',number:62,label:'Discover BMC',operation:'get-all-site-explorer-endpoint',related:['host-bmc','host-oob'],
  description:'The host BMC is a hardware management controller running its own firmware. DSX Services reach it over the Out Of Band management network. DHCP/relay connectivity, working credentials and Redfish access allow Site Explorer to identify the chassis.',
  fields:[['Inspect','The endpoint address, BMC MAC, exploration status and reported chassis serial.'],['Compare','Match the discovered BMC to the Expected Machine. A reachable IP alone is insufficient.'],['If blocked','Check management connectivity, credential availability and endpoint exploration errors before requesting a targeted re-exploration.']],
  additional:['create-site-explorer-endpoint-action'],source:'provisioning-day-0/ingesting-hosts'},
 {id:'host-inventory',number:63,label:'Inspect hardware',operation:'get-machine',related:['host','host-resources'],
  description:'Read the discovered Machine and inspect its actual compute, memory, NIC and storage capabilities. GPUs are present only when reported by the hardware inventory. Using the workshop mnemonic, these observations are WIRI (What It Really Is), and should agree with the intended identity and supported SKU.',
  fields:[['Inspect','The returned machine ID, chassis identity, architecture, hardware inventory and host/rack associations.'],['Compare','Expected identity and supported SKU against discovered equipment; do not infer GPUs from a label or diagram.'],['Record','Keep the returned machine ID for later status, health and capacity operations.']],
  additional:['get-all-machine'],source:'provisioning-day-0/ingesting-hosts-rest-api'},
 {id:'host-ingest',number:64,label:'Track ingestion',operation:'get-machine-status-history',related:['host-firmware','host-discovery-os'],
  description:'Follow the host lifecycle through its reported states and failures. Host initialization includes firmware/boot settings and hardware discovery through Scout. In this DPF-enabled lab, host/DPU pairing and DPU initialization also participate; device internals and ports are covered in the next step.',
  fields:[['Inspect','Current machine status, status history, timestamps and error details.'],['Dependency','A DPU pairing or provisioning problem can hold up host ingestion. Follow the attached-DPU link for the next step.'],['If blocked','Investigate the reported stage and service logs. A status-history GET observes progress; it does not start or approve ingestion.']],
  additional:['get-machine'],source:'provisioning-day-0/ingesting-hosts'},
 {id:'host-validate',number:65,label:'Validate hardware',operation:'get-all-machine-health-report',related:['host-resources','host-discovery-os'],
  description:'Review the host’s reported inventory/SKU validation, lifecycle state and health evidence before admitting it to the available pool. Missing reports, failed checks and authorization denials remain unresolved evidence; reading a report does not execute hardware validation.',
  fields:[['Inspect','Validation results and hardware health from the machine, relevant reports and backend evidence.'],['Captured lab result','The captured Host 1 health-report GET returned HTTP 403. That denial is not a passed check; other hosts require their own reports rather than reusing the Host 1 snapshot.'],['Continue when','Required checks pass and their results are current. Keep the host unavailable if evidence is missing or a required check fails.']],
  additional:['get-machine'],source:'reference/glossary#managed-host-state-machine'},
 {id:'host-ready',number:66,label:'Confirm Ready',operation:'get-machine',related:['host'],
  description:'Confirm that the ingested host has the expected identity and capabilities, has reached the required Ready state, and has satisfactory health evidence. Ready makes the host eligible for later assignment; tenant allocation, tenant OS boot and application readiness are separate steps.',
  fields:[['Confirm','Identity reconciles, reported lifecycle state is Ready, required validation has passed, and health evidence is satisfactory.'],['Record','Machine ID and the observations supporting your admit/withhold decision.'],['Next','Define Instance Types & Allocate Tenant Capacity declares offerings and tenant allocations. Register OS Definitions & SSH Key Groups supplies the boot/access definition; instance provisioning happens later.']],
  additional:['get-machine-status-history','get-all-machine-health-report'],source:'reference/glossary#managed-host-state-machine'}
];
const components=[
 {id:'host',label:'Host chassis',operation:'get-machine',description:'The physical server enclosure contains the compute, networking and storage being onboarded. Reconcile its chassis serial, BMC identity and rack placement with the Expected Machine before using its capacity.',related:['host-expected','host-inventory'],source:'provisioning-day-0/ingesting-hosts-rest-api'},
 {id:'host-bmc',label:'Host BMC',operation:'get-all-site-explorer-endpoint',description:'The host BMC is a physical management controller with its own processor and firmware. It supports server power, sensors, console and boot management independently of the workload OS. DSX Services use its identity and management connectivity during discovery.',related:['host-discover'],source:'getting-started/prerequisites/bmc-and-out-of-band-setup'},
 {id:'host-oob',label:'Host Out Of Band (OOB) port',operation:'get-all-site-explorer-endpoint',description:'This RJ45 management connector reaches the host BMC over the dedicated management network. DHCP relay, reachability and valid BMC credentials must be in place for the discovery workflow.',related:['host-discover'],source:'getting-started/prerequisites/bmc-and-out-of-band-setup'},
 {id:'host-resources',number:67,label:'Compute, NICs & storage',operation:'get-machine',description:'Inspect the host’s discovered CPU architecture, memory, network interfaces and storage. GPUs belong in the offering only if the inventory reports them and the required validation passes. Detailed DPU interfaces are covered in the next step.',related:['host-inventory','host-validate'],source:'provisioning-day-0/ingesting-hosts-rest-api'},
 {id:'host-firmware',number:68,label:'Host firmware / UEFI',operation:'get-machine-status-history',description:'UEFI is host motherboard firmware that initializes hardware and selects the boot path. Ingestion may configure boot order, required firmware and security settings according to the selected profile. Observe the real lifecycle results rather than inferring success from a submitted request.',related:['host-ingest'],source:'provisioning-day-0/ingesting-hosts'},
 {id:'host-discovery-os',number:69,label:'Discovery OS (Scout)',operation:'get-machine-status-history',description:'Scout is the discovery environment used during host ingestion to report hardware and support configured validation. It is separate from the ARM64 Linux OS selected for a later tenant instance. Host readiness does not establish a running tenant workload.',related:['host-ingest','host-validate'],source:'provisioning-day-0/ingesting-hosts'}
];
components.push(
 {id:'host-connectx',number:70,label:'ConnectX NIC & fabric port',operation:'get-machine',description:'A ConnectX NIC is a separate network adapter inside the host or compute tray. Its data connector reaches the scale-out Ethernet or InfiniBand fabric, independently of BlueField Port0 and Port1. Inspect the actual inventory: model, protocol, port count and reported state depend on the hardware profile. A modeled port does not establish working RDMA traffic.',related:['host-inventory','host-resources'],source:'provisioning-day-0/ingesting-hosts-rest-api'},
 {id:'host-gpu',number:71,label:'GPUs & rear NVLink connections',operation:'get-machine',description:'GPUs, when fitted and reported by inventory, connect to the rack GPU fabric through compute-tray rear NVLink connectors and a separate NVLink switch tray. These are not Ethernet or BlueField connectors. The diagram groups the GPU hardware; it does not imply a specific GPU count or an active GPU fabric in the three-host lab.',related:['host-inventory','host-resources'],source:'provisioning-day-0/ingesting-hosts-rest-api'}
);
const items=[...stages,...components],byId=new Map(items.map(item=>[item.id,item]));
window.HardwareNumbers.register(Object.fromEntries(items.filter(item=>item.number).map(item=>[item.id,[item.number,item.label,item.description]])));
const choices=new Map(),collapsed=new Map();
function mount(container,lesson,context={},options={}){
 const numbering=window.HardwareNumbers.scope('host',[...stages.map(item=>item.id),'host','host-bmc','host-resources','host-firmware','host-discovery-os','host-oob','host-connectx','host-gpu']);
 const host=['1','2','3'].includes(context.host)?context.host:'1',choiceKey=host+':'+(context.part||''),requested=context.part==='host-os'?'host-discovery-os':context.part;
 let selected=choices.get(choiceKey)||(byId.has(requested)?requested:stages[0].id);
 const dpuPart=['dpu','dpu-os','dpu-bmc','dpu-oob','p0','p1','pcie'].includes(context.part)?context.part:'dpu';
 const dpuLink=`#dpu?host=${host}&part=${dpuPart}`;
 const live=window.WorkshopApi?.isLive()===true;
 container.innerHTML=`<details class="lesson-visual hardware-explorer host-onboarding" ${collapsed.get(choiceKey)?'':'open'}><summary><span>Host onboarding explorer</span><span class="lesson-visual-context"></span></summary><div class="lesson-visual-body"><p class="host-onboarding-hint">Select an ingestion stage or a host component to inspect its purpose, checks and API requests.</p><div class="lesson-visual-layout"><div class="lesson-visual-surface"></div><section class="lesson-visual-explanation"><span class="tag host-onboarding-category"></span><h3 class="lesson-selected-title"></h3><p class="lesson-selected-description" aria-live="polite"></p><div class="lesson-network-slot"></div><dl class="host-onboarding-checks"></dl><div class="host-onboarding-related"></div><div class="lesson-port-usage"></div><div class="lesson-selected-definitions"></div><button type="button" class="lesson-diagram-api">Open matching API request →</button><p class="lesson-diagram-operation"></p><div class="host-onboarding-requests"></div><p class="host-onboarding-doc"></p></section></div><p class="host-dpu-handoff"><a href="${e(dpuLink)}">Attached DPU — covered next →</a><span>Pairing and DPU initialization can affect this host’s ingestion. Open the next step for the DPU BMC, DPU OS, ${live?'native agents':'DPF'} and network ports.</span></p><details class="host-onboarding-owners"><summary>Which DSX Services do this?</summary><dl><dt>Infrastructure control plane</dt><dd>Owns Expected Machines, discovered inventory, credentials, Site Explorer and the managed-host lifecycle.</dd><dt>Hardware operations · RMS</dt><dd>Executes supported device and rack operations behind the control plane where configured. RMS does not own the host inventory or replace ingestion.</dd><dt>${live?'DPU models · StratumSIM':'DPU provisioning · DPF'}</dt><dd>${live?'Models each DPU BMC and native DPU agent. NICo performs discovery and managed device initialization for this workshop.':'Provisions DPUs in the lab’s DPF-enabled configuration. The next step explains this dependency.'}</dd></dl><a href="${docs}architecture/backends/rms" target="_blank" rel="noopener noreferrer">NVIDIA: service responsibilities ↗</a></details>${window.ComponentReference.reference('host')}</div></details>`;
 const details=container.querySelector('.lesson-visual'),surface=container.querySelector('.lesson-visual-surface');
 const inspection=container.querySelector('.lesson-visual-explanation');
 function node(id,x,y,w,h,lines,css='',options={}){
  const item=byId.get(id),active=selected===id,related=byId.get(selected).related?.includes(id);
  return `<a href="#host?host=${host}&amp;part=${id}" data-lesson-part="${id}" data-focus-part="${id}" class="hw-hotspot host-onboarding-node ${active?'lesson-part-selected':''} ${related?'host-onboarding-related-node':''} ${css}" aria-label="Inspect ${e(item.label)}" aria-pressed="${active}">${D.rect(x,y,w,h,'var(--hw-face)',active?'var(--green)':'var(--hw-edge)',4,`stroke-width="${active?2.5:1.5}"`)}${lines.map((label,i)=>D.text(x+(w+(options.textInset||0))/2,y+h/2+(i-(lines.length-1)/2)*15+4,e(label),'','middle')).join('')}${options.content||''}</a>`;
 }
 function draw(){
  if(!details.open&&surface.firstElementChild)return;
  const width=Math.round(surface.getBoundingClientRect().width)||Math.max(310,Math.round(container.getBoundingClientRect().width)-32);
  const w=Math.max(310,width),pad=24,gap=14,cw=(w-pad*2-gap)/2,rx=pad+cw+gap;
  let svg=D.svg(w,842,`Host ${host} ingestion timeline above an opened chassis with separate BMC, ConnectX NIC, GPU connections, firmware and discovery OS. Hardware presence follows the selected profile.`);
  svg+=D.text(14,16,'INGESTION WORKFLOW','host-onboarding-svg-heading');
  stages.forEach((item,index)=>{
   const y=48+index*52,active=selected===item.id,related=byId.get(selected).related?.includes(item.id);
   svg+=`<a href="#host?host=${host}&amp;part=${item.id}" data-lesson-part="${item.id}" data-focus-part="${item.id}" data-stage-y="${y}" class="hw-hotspot host-onboarding-stage ${active?'lesson-part-selected':''} ${related?'host-onboarding-related-node':''}" aria-label="Inspect ${e(item.label)}" aria-pressed="${active}"><path d="M14 ${y-22}H${w-14}V${y+22}H14Z" fill="transparent" stroke="none"/>${D.text(60,y+4,e(item.label))}</a>`;
   if(index<stages.length-1)svg+=D.line(32,y+14,32,y+38,'var(--hw-edge)',1.5,'class="host-onboarding-stage-rail"');
  });
  svg+=D.text(14,354,'HOST HARDWARE','host-onboarding-svg-heading');
  svg+=`<a href="#host?host=${host}&amp;part=host" data-lesson-part="host" data-focus-part="host" class="hw-hotspot ${selected==='host'?'lesson-part-selected':''}" aria-label="Inspect Host chassis" aria-pressed="${selected==='host'}">${D.chassis(10,378,w-20,415,4,'data-host-chassis')}${D.text(w/2,400,`HOST ${host} · OPENED CHASSIS`,'on-gold','middle')}</a>`;
  svg+=D.screw(16,385)+D.screw(w-16,385)+D.screw(16,786)+D.screw(w-16,786);
  svg+=node('host-bmc',pad,424,cw,61,['Host BMC','192.168.50.0/24']);
  svg+=node('host-discovery-os',rx,424,cw,61,['Discovery OS / Scout',window.LabNetworking.hostAdmin(host)]);
  svg+=node('host-connectx',pad,505,cw,68,cw<155?['ConnectX NIC','Profile','dependent']:['ConnectX NIC','Profile dependent'],'',{textInset:36,content:D.qsfp(pad+8,530,22,14)+D.text(pad+19,560,'Fabric','hw-unit-port','middle')});
  svg+=node('host-gpu',rx,505,cw,68,['GPUs · if reported','NVLink · rear']);
  svg+=D.rect(rx+cw-3,546,6,12,'var(--hw-steel)','var(--hw-edge)',1)+D.line(rx+cw+3,552,w-14,552,'var(--hw-nvlink)',1.5)+D.circle(w-14,552,2.5,'var(--hw-nvlink)');
  svg+=node('host-resources',pad,593,w-pad*2,45,['CPU / memory · NICs / storage']);
  svg+=node('host-firmware',pad,658,w-pad*2,36,['Host firmware / UEFI']);
  svg+=`<a href="#host?host=${host}&amp;part=host-oob" data-lesson-part="host-oob" data-focus-part="host-oob" class="hw-hotspot ${selected==='host-oob'?'lesson-part-selected':''}" aria-label="Inspect Host Out Of Band (OOB) port" aria-pressed="${selected==='host-oob'}">${D.rj45(pad,714,31,24)}${D.text(pad+43,726,'Out Of Band (OOB)','on-gold')}${D.text(pad+43,744,'192.168.50.0/24 · DHCP','on-gold')}</a>`;
  svg+=`<a href="${e(dpuLink)}" data-dpu-handoff aria-label="Inspect attached DPU in the next step">${D.rect(pad,760,w-pad*2,24,'var(--control)','var(--hw-edge)',3,'stroke-dasharray="4 3"')}${D.text(w/2,777,'Attached DPU — covered next →','secondary','middle')}</a>`;
  svg+=D.text(w/2,819,'NIC / GPU availability follows discovered inventory','secondary','middle')+'</svg>';
  surface.innerHTML=svg;const image=surface.querySelector('svg');image.dataset.focusedPart=selected;
  window.HardwareNumbers.annotate(image,'host',{scope:numbering});
  // Place the shared callout numbers on the timeline rail rather than a hardware box.
  for(const stage of image.querySelectorAll('.host-onboarding-stage')){
   const marker=stage.querySelector('.component-number-svg'),y=stage.dataset.stageY;
   marker.querySelector('circle').setAttribute('cx','32');marker.querySelector('circle').setAttribute('cy',y);marker.querySelector('circle').setAttribute('r','12');
   marker.querySelector('text').setAttribute('x','32');marker.querySelector('text').setAttribute('y',y);
  }
  const item=byId.get(selected),index=stages.findIndex(stage=>stage.id===selected);
  container.querySelector('.lesson-visual-context').textContent=`Host ${host} / ${item.label}`;
  inspection.querySelector('.host-onboarding-category').textContent=index>=0?`Ingestion stage ${index+1} / ${stages.length}`:'Host component';
  inspection.querySelector('.lesson-selected-title').innerHTML=window.HardwareNumbers.badge(selected,'host',numbering)+window.HardwareIcons.inline(selected,'host')+`<span class="lesson-selected-name">${e(item.label)}</span>`;
  inspection.querySelector('.lesson-selected-description').textContent=live&&item.id==='host-ingest'?'Follow the host lifecycle through its reported states and failures. NICo initializes firmware and boot settings, discovers hardware through the native Scout agent, and initializes the paired DPU modeled by StratumSIM. Device internals and ports are covered in the next step.':item.description;
  inspection.querySelector('.lesson-network-slot').innerHTML=window.LabNetworking.panel('host',selected,host);
  inspection.querySelector('.host-onboarding-checks').innerHTML=(item.fields||[]).map(([label,body])=>live&&item.id==='host-validate'&&label==='Captured lab result'?['Live workshop check','Read the selected host’s current health report. Confirm the request is authorized, the observation is current, and required checks have no active alerts. Inspect each host and its paired DPU.']:[label,body]).map(([label,body])=>`<dt>${e(label)}</dt><dd>${e(body)}</dd>`).join('');
  inspection.querySelector('.host-onboarding-related').innerHTML=item.related?.length?`<h4>${index>=0?'Related host components':'Related ingestion stages'}</h4>${item.related.map(id=>`<button type="button" data-ingestion-related="${id}">${window.HardwareNumbers.badge(id,'host',numbering)}${e(byId.get(id).label)}</button>`).join('')}`:'';
  inspection.querySelector('.lesson-port-usage').innerHTML=window.ComponentReference.usage('host',selected);
  inspection.querySelector('.lesson-selected-definitions').innerHTML=window.ComponentReference.selected('host',selected);
  const op=C.operations[item.operation];
  inspection.querySelector('.lesson-diagram-operation').textContent=op.method+' · '+op.summary.replace(/\bNICo\b/g,'DSX Services');
  inspection.querySelector('.lesson-diagram-api').onclick=()=>options.onRequest?.({operation:item.operation});
  inspection.querySelector('.host-onboarding-requests').innerHTML=item.additional?.length?'<span>Also inspect</span>'+item.additional.map(operation=>`<button type="button" data-ingestion-operation="${operation}">${e(C.operations[operation].summary.replace(/\bNICo\b/g,'DSX Services'))} →</button>`).join(''):'';
  inspection.querySelector('.host-onboarding-doc').innerHTML=`<a href="${docs+e(item.source)}" target="_blank" rel="noopener noreferrer">NVIDIA: ${index>=0?'ingestion and verification':'host component reference'} ↗</a>`;
  inspection.querySelectorAll('[data-ingestion-related]').forEach(button=>button.onclick=()=>select(button.dataset.ingestionRelated,true));
  inspection.querySelectorAll('[data-ingestion-operation]').forEach(button=>button.onclick=()=>options.onRequest?.({operation:button.dataset.ingestionOperation}));
  window.HardwareNumbers.correlate(container,image);
  window.HardwareNumbers.correlate(inspection,image);
  options.onSelection?.({id:selected,operation:item.operation});
 }
 function select(id,focus=false){if(!byId.has(id))return;selected=id;choices.set(choiceKey,id);draw();if(focus)surface.querySelector(`[data-focus-part="${id}"]`)?.focus();}
 surface.addEventListener('click',event=>{const target=event.target.closest('[data-focus-part]');if(target){event.preventDefault();select(target.dataset.focusPart,true);}});
 details.addEventListener('toggle',()=>{collapsed.set(choiceKey,!details.open);draw();});
 const observer=new ResizeObserver(()=>{if(!container.isConnected){observer.disconnect();return;}draw();});observer.observe(surface);draw();
 options.onInspector?.(inspection);
}
window.HostOnboarding={mount};
})();
