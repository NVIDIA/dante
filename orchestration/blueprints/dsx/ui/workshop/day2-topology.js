// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Day 2 manual routing guide and fixed topology geometry. No infrastructure execution. */
(()=>{
'use strict';
const e=s=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const choices=new Map();
const components={
 rack:{number:5,label:'Existing three-host rack',description:'Keep the existing rack, three managed compute hosts, three attached DPUs and six BMCs. This topology extension changes network reachability; it does not add compute capacity or repeat ingestion.',index:0},
 tor:{number:6,label:'Existing Ethernet ToR gateway',description:'The Ethernet Top of Rack switch connects the rack to the agreed fabric. Identify its interconnect, routing context and service return path. The network operator owns device configuration. This switch is separate from an NVLink switch tray.',index:1},
 host1:{number:7,label:'Host 1 and attached BlueField',description:'The same compute host and DPU remain in the rack. The host BMC and DPU management identities are separate; host-PF DHCP is local to the DPU. The optional exercise places Host 1 in VPC A with Host 2 after actual assignment.',index:0},
 host2:{number:8,label:'Host 2 and attached BlueField',description:'Reuse the second managed host and its DPU. A same-VPC test with Host 1 requires matching VPC attachments and an allowed NSG policy. Separate VPCs remain isolated even when the tenant is the same. No extra host is introduced by this drawing.',index:0},
 host3:{number:9,label:'Host 3 and attached BlueField',description:'Reuse the third managed host and its DPU. The east-west exercise places it in VPC B under the same tenant as Hosts 1 and 2, to test the VPC boundary. A cross-tenant test requires a separate assignment. The drawing does not prove assignment or traffic results.',index:0},
 services:{number:10,label:'DSX Services control plane',description:'Keep the existing single control-plane node. Read its real DHCP, DNS, API and PXE service VIPs and service ports. The lab gateway or browser proxy URL is not automatically the destination used by remote equipment.',index:0},
 gateway:{number:11,label:'External Out Of Band gateway',description:'The real BMC-facing gateway relays DHCP and routes management traffic. The network operator owns its VLAN/SVI, giaddr, helper, ACL and return-route configuration. The browser does not deploy this switch or a firewall.',index:2},
 edge:{number:12,label:'External fabric / border',description:'This boundary stands for the real spine/leaf fabric and the selected border attachment. It is not another simulated rack. Tenant egress need not pass through the same firewall as management traffic; identify that path explicitly.',index:2},
 controller:{number:13,label:'Optional controller-side BlueField',description:'This extra BlueField belongs to the control-plane server, not to any of the three managed hosts. A separate variant needs a host/PF /31 link, HBN/VRF setup, fabric uplinks and an operator bootstrap path. It does not require three control-plane servers.',index:3}
};
function label(x,y,text,size=13,anchor='start',cls=''){return `<text x="${x}" y="${y}" text-anchor="${anchor}" font-size="${size}" class="${cls}">${e(text)}</text>`;}
function badge(x,y,n){return `<g class="day2-number" data-component-number="${n}"><circle cx="${x}" cy="${y}" r="10"/><text x="${x}" y="${y+4}" text-anchor="middle">${n}</text></g>`;}
function group(id,shape,selected){return `<g role="button" tabindex="0" data-topology-node="${id}" aria-label="${e(components[id].label)}" aria-pressed="${selected===id}" class="day2-node ${selected===id?'selected':''}">${shape}</g>`;}
function diagram(lesson,state){
 const p='day2-'+lesson.id,focused=state.node||'',variant=state.controller;
 let s=`<svg viewBox="0 0 620 455" role="img" aria-label="Existing gold three-host rack and external routing boundaries" data-layout="day2-fixed-topology" data-metal-finish="champagne-gold"><defs><linearGradient id="${p}-gold" x2=".15" y2="1"><stop stop-color="#e4d1a4"/><stop offset=".45" stop-color="#b99b63"/><stop offset="1" stop-color="#efdfb5"/></linearGradient><pattern id="${p}-grain" width="6" height="4" patternUnits="userSpaceOnUse"><path d="M0 1H6 M1 3H5" stroke="#fff7df" stroke-width=".5" opacity=".45"/></pattern></defs>`;
 const rack=`<rect x="22" y="36" width="296" height="386" rx="7" fill="#292d2a" stroke="#80663d" stroke-width="3"/><rect x="33" y="50" width="274" height="354" fill="var(--panel)" stroke="#c3a46c"/>${label(170,25,'EXISTING RACK · 3 HOSTS',12,'middle')}${badge(30,43,5)}`;
 s+=group('rack',rack,focused);
 for(const x of [28,312])for(let y=74;y<405;y+=18)s+=`<circle cx="${x}" cy="${y}" r="1.8" fill="#bda472"/>`;
 s+=group('tor',`<rect x="51" y="72" width="238" height="47" rx="3" fill="url(#${p}-gold)" stroke="#705736" stroke-width="1.6"/><rect x="52" y="73" width="236" height="45" fill="url(#${p}-grain)"/>${label(170,90,'Ethernet Top of Rack switch',12,'middle','day2-on-gold')}${Array.from({length:12},(_,i)=>`<rect x="${72+i*16}" y="99" width="10" height="7" fill="#313832"/>`).join('')}${badge(57,76,6)}`,focused);
 for(let i=0;i<3;i++){
  const y=149+i*79;
  const host=`<rect x="51" y="${y}" width="238" height="65" rx="3" fill="url(#${p}-gold)" stroke="#705736" stroke-width="1.6"/><rect x="52" y="${y+1}" width="236" height="63" fill="url(#${p}-grain)"/>${badge(57,y+3,i+7)}${label(82,y+20,'HOST '+(i+1),12,'start','day2-on-gold')}<rect x="70" y="${y+31}" width="58" height="23" rx="2" fill="#e7e9e1" stroke="#555d54"/>${label(99,y+46,'Host BMC',9,'middle','day2-on-gold')}<rect x="157" y="${y+12}" width="112" height="42" fill="#253a2e" stroke="#101e15"/><rect x="164" y="${y+20}" width="14" height="24" fill="#b7c0b5"/><rect x="190" y="${y+21}" width="22" height="22" fill="#c5cbbf"/>${label(238,y+29,'BlueField',9,'middle','day2-on-card')}${label(238,y+43,'BMC + OS',8,'middle','day2-on-card')}<rect x="187" y="${y+54}" width="61" height="5" fill="#aa8e41"/>`;
  s+=group('host'+(i+1),host,focused);
 }
 const box=(id,x,y,w,h,lines,kind='')=>group(id,`<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="5" class="day2-box ${kind}"/>${badge(x+8,y+8,components[id].number)}${lines.map((t,i)=>label(x+w/2,y+27+i*19,t,i?11:13,'middle')).join('')}`,focused);
 s+=box('services',397,58,199,variant?104:77,['DSX Services','Single control-plane node',...(variant?['Host ↔ DPU /31 link']:[])]);
 if(variant)s+=box('controller',397,177,199,56,['Controller BlueField','Advanced variant'],'day2-advanced');
 s+=box('gateway',397,variant?258:201,199,70,['Customer management network','Relay / policy / return routes'],'day2-external');
 s+=box('edge',397,350,199,70,['Customer Network','Fabric / approved destination'],'day2-external');
 const serviceY=variant?203:96,managementY=variant?290:237;
 const activeFlow=focused==='gateway'?'management':focused==='edge'?'tenant':focused==='services'||focused==='tor'||focused==='controller'?'admin':lesson.id==='routed-management'?'management':['tenant-reachability','topology-change'].includes(lesson.id)?'tenant':'admin';
 s+=`<g class="day2-links" data-active-flow="${activeFlow}" aria-label="Schematic reachability paths; not physical cable ports"><line class="day2-admin" x1="320" y1="96" x2="389" y2="${serviceY}"/><circle class="day2-admin" cx="389" cy="${serviceY}" r="3"/><line class="day2-management" x1="320" y1="237" x2="389" y2="${managementY}"/><circle class="day2-management" cx="389" cy="${managementY}" r="3"/><line class="day2-tenant" x1="320" y1="384" x2="389" y2="384"/><circle class="day2-tenant" cx="389" cy="384" r="3"/></g>`;
 if(variant)s+=`<line class="day2-admin" x1="496" y1="164" x2="496" y2="173"/>`;
 s+=label(170,395,'Host PF DHCP stays local to its DPU',11,'middle');
 return s+'</svg>';
}
function defaults(lesson){return {index:0,node:null,controller:false,policy:'services'};}
function stateFor(lesson){if(!choices.has(lesson.id))choices.set(lesson.id,defaults(lesson));return choices.get(lesson.id);}
function matrix(policy){return [['Tenant A → required DSX services','Allow'],['Tenant B → required DSX services','Allow'],['Host 1 ↔ Host 2, same VPC','Allow only with matching VPC attachments and NSG rules'],['Same tenant, different VPCs','Deny unless explicitly peered or routed with an allowed NSG policy'],['Tenant A ↔ Tenant B','Deny unless explicitly peered or routed with an allowed NSG policy'],['Tenant A → approved external destination',policy==='external'?'Allow only the approved route and service':'Deny in this variant']];}
function mount(container,lesson,context,options){
 const state=stateFor(lesson),requested=lesson.activities.findIndex(a=>a.id===context.part);if(requested>=0){state.index=requested;state.node=null;}
 container.innerHTML=`<div class="hardware-explorer day2-explorer lesson-visual-body"><details class="lesson-visual-map" open><summary>Topology explorer</summary><div class="day2-map-body"><p class="hw-caption">Choose a workflow point to trace the path and the DSX settings it needs.</p><div class="day2-stages" role="group" aria-label="Day 2 workflow"></div><div class="day2-command-map"></div><details class="day2-rack-context"><summary>Rack hardware context</summary><div class="day2-variant"><span class="tag">3 existing managed hosts</span><button type="button" id="day2-controller" aria-pressed="false">Compare controller-side DPU</button></div><div class="lesson-visual-surface day2-surface"></div><div class="day2-legend"><span>● Management</span><span>● Admin / services</span><span>● Tenant / external</span></div><p class="hw-caption">Schematic reachability, not a wiring plan. No external firewall is simulated.</p></details></div></details><section class="lesson-visual-inspection lesson-visual-explanation"><p class="eyebrow">DAY 2 · ROUTING EXTENSION</p><h3 class="lesson-selected-title"></h3><p class="lesson-selected-description"></p></section></div>`;
 const inspection=container.querySelector('.lesson-visual-inspection'),surface=container.querySelector('.day2-surface'),stages=container.querySelector('.day2-stages');
 function draw(){
  const activity=lesson.activities[state.index],item=state.node?components[state.node]:null;
  stages.innerHTML=lesson.activities.map((a,i)=>`<button class="day2-stage ${i===state.index&&!state.node?'active':''}" data-day2-stage="${i}" aria-pressed="${i===state.index&&!state.node}"><span class="component-number">${i+1}</span><span>${e(a.label)}</span></button>`).join('');
  surface.innerHTML=diagram(lesson,state);
  container.querySelector('.day2-command-map').innerHTML=window.Day2Routing.render(lesson,activity);
  inspection.querySelector('.lesson-selected-title').innerHTML=`<span class="component-number">${item?item.number:state.index+1}</span> <span class="lesson-selected-name">${e(item?item.label:activity.label)}</span>`;
  inspection.querySelector('.lesson-selected-description').textContent=item?item.description:activity.description;
  const compare=container.querySelector('#day2-controller');compare.setAttribute('aria-pressed',state.controller);compare.textContent=state.controller?'Use existing ToR gateway':'Compare controller-side DPU';
  options.onSelection?.({id:item?state.node:activity.id,activityIndex:state.index});
 }
 function select(index,node=null){if(index<0||index>=lesson.activities.length)return;state.index=index;state.node=node;draw();}
 stages.addEventListener('click',event=>{const b=event.target.closest('[data-day2-stage]');if(b)select(Number(b.dataset.day2Stage));});
 const activate=event=>{const n=event.target.closest('[data-topology-node]');if(n){if(event.type==='keydown'&&!['Enter',' '].includes(event.key))return;event.preventDefault();const id=n.dataset.topologyNode;select(components[id].index,id);surface.querySelector(`[data-topology-node="${id}"]`)?.focus({preventScroll:true});}};
 surface.addEventListener('click',activate);surface.addEventListener('keydown',activate);
 container.querySelector('#day2-controller').onclick=()=>{state.controller=!state.controller;if(!state.controller&&state.node==='controller')state.node=null;draw();};
 draw();options.onInspector?.(inspection);return {select};
}
function setupPanel(){
 const setup=window.DAY2_LINUX;
 return `<details class="day2-linux-setup"><summary>Manual Linux setup reference (optional)</summary><p>${e(setup.intro)}</p><button type="button" id="day2-linux-download">Download Linux runbook</button>${setup.sections.map(s=>`<section><h4>${e(s.title)}</h4><p>${e(s.description)}</p><pre>${e(s.code)}</pre></section>`).join('')}<p>${setup.references.map(r=>`<a href="${e(r.url)}" target="_blank" rel="noopener">${e(r.title)} ↗</a>`).join(' · ')}</p></details>`;
}
function downloadLinuxSetup(){
 const s=window.DAY2_LINUX,text=s.title+'\n\n'+s.intro+'\n\n'+s.sections.map(p=>p.title+'\n'+p.description+'\n\n'+p.code+'\n').join('\n')+'\nReferences\n'+s.references.map(r=>r.title+': '+r.url).join('\n');
 const url=URL.createObjectURL(new Blob([text],{type:'text/plain'})),link=document.createElement('a');link.href=url;link.download='dsx-day2-linux-networking.txt';link.click();setTimeout(()=>URL.revokeObjectURL(url),1000);
}
function advancedReferences(a){
 return `<details class="day2-advanced"><summary>Optional Linux implementation reference</summary><p>The main walkthrough ends at the rack interconnect. These references are for separately requested network execution.</p>${manualReference(a)}${setupPanel()}</details>`;
}
function eastWestSetup(){
 return `<section class="day2-east-west"><h3>Three-host east-west exercise</h3><p>Hosts 1 and 2 share VPC A. Host 3 uses VPC B under the same tenant. Map the addresses and expected paths. With booted guests, optionally establish HTTP access and test the NSG and VPC boundaries.</p><p><a href="${e(window.DAY2_NETWORK.eastWestGuide)}" target="_blank" rel="noopener">Open the address map and traffic exercise ↗</a></p><p>This step’s AI download includes the guide. Explain the paths first; packet tests require running guests and supported forwarding.</p></section>`;
}
function manualReference(a){
 const m=a.manualLinux;
 return m?`<details class="day2-manual-reference"><summary>Manual Linux equivalent (optional)</summary><p>${e(m.description)}</p><pre>${e(m.code)}</pre></details>`:'';
}
async function copyCommands(text,button){
 try{await navigator.clipboard.writeText(text);button.textContent='Copied';}
 catch{const field=document.createElement('textarea');field.value=text;document.body.append(field);field.select();const copied=document.execCommand('copy');field.remove();button.textContent=copied?'Copied':'Select and copy the command text';}
}
function workbench(container,lesson,index,options){
 const s=stateFor(lesson),a=lesson.activities[index];
 const capability=a.gate||'Topology walkthrough: match DSX settings to a customer-provided network. No external network emulator is required. API reads inspect live state; packet tests are optional and need a working forwarding path.';
 container.innerHTML=`<div class="day2-workbench"><div class="row"><span class="tag">Topology guide · action ${index+1} / ${lesson.activities.length}</span><span class="tag">${e(a.owner)}</span></div><span class="tag">${lesson.id==='tenant-reachability'?'Three-host east-west exercise':'DSX configuration · customer network interconnect'}</span><p class="day2-capability ${a.gate?'version-gated':''}" role="status">${e(capability)}</p>${lesson.id==='tenant-reachability'?`${eastWestSetup()}<label for="day2-policy">Intended tenant reachability</label><select id="day2-policy"><option value="services" ${s.policy==='services'?'selected':''}>Service access only</option><option value="external" ${s.policy==='external'?'selected':''}>Services + approved external destination</option></select><div class="crud-table-scroll"><table class="day2-matrix"><caption>Intended outcomes · no traffic tests executed</caption><thead><tr><th>Path</th><th>Intended policy</th></tr></thead><tbody>${matrix(s.policy).map(row=>`<tr><td>${e(row[0])}</td><td>${e(row[1])}</td></tr>`).join('')}</tbody></table></div>`:''}<h3>${a.language==='http'?'Release-gated API reference':'DSX settings & topology notes'}</h3><button type="button" id="day2-copy">Copy ${a.language==='http'?'reference':'commands'}</button><pre class="day2-config">${e(a.code)}</pre>${advancedReferences(a)}<a href="${e(a.reference)}" target="_blank" rel="noopener">Public interface / networking reference ↗</a>${a.operation?'<details class="day2-api"><summary>Inspect the matching DSX API read</summary><div class="day2-api-content"></div></details>':''}${index<lesson.activities.length-1?'<div class="actions"><button id="day2-next">Next action →</button></div>':''}</div>`;
 container.querySelector('#day2-next')?.addEventListener('click',()=>options.onChoose(index+1));
 container.querySelector('#day2-copy').onclick=()=>copyCommands(a.code,container.querySelector('#day2-copy'));
 container.querySelector('#day2-linux-download').onclick=downloadLinuxSetup;
 container.querySelector('#day2-policy')?.addEventListener('change',event=>{s.policy=event.target.value;workbench(container,lesson,index,options);});
 if(a.operation){
  const target=container.querySelector('.day2-api-content'),W=window.CrudWorkbench,A=window.WorkshopApi,op=window.NICO_CONTRACT.operations[a.operation];
  if(!op||op.method!=='GET')throw Error('Day 2 inspection must use a pinned GET operation: '+a.operation);
  const request=A.prepare(a.operation,{params:W.parameters(a.operation),body:null,context:{}});
  target.innerHTML=`<p><span class="method">GET</span> <code>${e(a.operation)}</code></p><div class="day2-read-params"></div><pre class="day2-read-curl"></pre><button id="day2-read">Send live request</button><span class="tag day2-read-status" role="status">Not sent</span><pre class="day2-read-response">Send the request to read the live API response.</pre>`;
  const inputs=request.params.filter(p=>p.in==='path'||p.required||p.value!=='');
  target.querySelector('.day2-read-params').innerHTML=inputs.map((p,i)=>`<label>${e(p.name)} (${e(p.in)})<input data-day2-param="${i}" value="${e(p.value)}"></label>`).join('');
  const current=()=>({...request,params:request.params.map(p=>({...p,value:inputs.includes(p)?target.querySelector(`[data-day2-param="${inputs.indexOf(p)}"]`).value:p.value}))});
  const updateCurl=()=>target.querySelector('.day2-read-curl').textContent=W.curl(a.operation,current().params,null);
  target.querySelectorAll('[data-day2-param]').forEach(input=>input.addEventListener('input',updateCurl));updateCurl();
  target.querySelector('#day2-read').onclick=async()=>{
   const button=target.querySelector('#day2-read'),status=target.querySelector('.day2-read-status'),response=target.querySelector('.day2-read-response');
   button.disabled=true;status.textContent='Sending live request…';response.textContent='Waiting for the deployed API.';
   try{const result=await A.request(a.operation,current());status.textContent='Live · HTTP '+result.status;response.textContent=result.status===204?'No response body (HTTP 204).':JSON.stringify(result.body,null,2);}
   catch(error){status.textContent='Request failed';response.textContent=error.message;}
   finally{button.disabled=false;}
  };
 }
}
window.Day2Topology={mount,workbench,diagram,components};
})();
