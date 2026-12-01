// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Workshop UI with simulation and site-scoped live API modes. */
'use strict';
(async()=>{
const C=window.NICO_CONTRACT,L=window.LESSONS,I=window.LAB_IDS,$=s=>document.querySelector(s);
const courseText=value=>String(value).replace(/\bNICo\b/g,'DSX Services').replace(/\bDANTE\b/g,'DSX Simulation Lab');
const escape=s=>String(s).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
function applyTheme(theme){
 document.documentElement.dataset.theme=theme;
 const dark=theme==='dark',toggle=$('#theme-toggle');
 toggle.textContent=dark?'Light mode':'Dark mode';
 toggle.setAttribute('aria-pressed',String(dark));
 toggle.setAttribute('aria-label',dark?'Switch to light background':'Switch to dark background');
}
applyTheme(document.documentElement.dataset.theme==='dark'?'dark':'light');
$('#theme-toggle').onclick=()=>{
 const theme=document.documentElement.dataset.theme==='dark'?'light':'dark';
 applyTheme(theme);
 try{localStorage.setItem('dante-theme',theme);}catch{}
};
await window.WorkshopApi?.ready;
const KEY=window.WorkshopApi?.isLive()?'dante-curriculum-live-v2:'+window.WorkshopApi.storageScope():'dante-curriculum-v1';let state={lessons:{},events:[]};try{const saved=JSON.parse(localStorage.getItem(KEY));if(saved&&saved.lessons&&Array.isArray(saved.events))state={lessons:saved.lessons,events:saved.events};}catch{}
let active=null,apiMode='crud',step=0,drafts={},plan=null,diagramContext={},apiSelection=null,diagramSelection=null,installSelect=null,agentLaunch=null,guidedRequest=null,closeWorkbench=null;
function record(){try{localStorage.setItem(KEY,JSON.stringify(state));}catch{toast('Progress cannot be stored in this browser.');}sidebar();}
const oldOperationIds={rack:['get-all-rack','get-all-expected-rack','create-expected-rack','validate-rack'],network:['get-all-ipblock','create-vpc','get-vpc','create-vpc-prefix'],capstone:['get-all-instance-type','get-all-operating-system','create-instance','get-instance']};
function entries(l){return l.activities||l.commands||l.ops;}
function ls(id){const ids=entries(L.find(l=>l.id===id)).map(op=>op.id),saved=state.lessons[id]??={runs:[],operationIds:ids};if(JSON.stringify(saved.operationIds)!==JSON.stringify(ids)){const previous=saved.operationIds||oldOperationIds[id]||ids;const completed=new Set(saved.runs.map(index=>previous[index]));saved.runs=ids.flatMap((operation,index)=>completed.has(operation)?[index]:[]);saved.operationIds=ids;}return saved;}
function done(l){const s=ls(l.id);return entries(l).every((_,n)=>s.runs.includes(n));}
function toast(t){$('#toast').textContent=t;$('#toast').style.display='block';setTimeout(()=>$('#toast').style.display='none',3000);}
function download(name,value){const u=URL.createObjectURL(new Blob([typeof value==='string'?value:JSON.stringify(value,null,2)],{type:'application/json'}));const a=document.createElement('a');a.href=u;a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(u),1000);}
function sidebar(){
 const n=L.filter(done).length;
 $('#progress-text').textContent=`${n} / ${L.length} steps complete`;$('#percent').textContent=Math.round(n/L.length*100)+'%';$('#progress').value=n/L.length*100;
 const lessonLink=l=>`<a href="#${l.id}" class="${active?.id===l.id?'active ':''}${done(l)?'done':''}" ${active?.id===l.id?'aria-current="page"':''}><span class="number">${done(l)?'✓':String(L.indexOf(l)+1).padStart(2,'0')}</span>${escape(l.title)}</a>`;
 $('#lessons').innerHTML=`<a href="#overview" class="${!active?'active':''}"><span class="number">◈</span>Overview</a>`+window.COURSE_PHASES.map(phase=>`<section class="lesson-day-group" data-day="${phase.day}" aria-labelledby="lesson-day-${phase.day}"><h3 class="lesson-day-heading" id="lesson-day-${phase.day}"><span>Day ${phase.day}</span><small>${escape(phase.title)}</small></h3><div class="lesson-day-links">${L.filter(l=>l.day===phase.day).map(lessonLink).join('')}</div></section>`).join('');
 const selected=$('#lessons a.active'),side=$('.sidebar');if(selected&&getComputedStyle(side).position==='fixed'){const link=selected.getBoundingClientRect(),box=side.getBoundingClientRect();if(link.bottom>box.bottom-16)side.scrollTop+=link.bottom-box.bottom+16;else if(link.top<box.top+16)side.scrollTop+=link.top-box.top-16;}
}
function overview(){
 $('#content').innerHTML=`<section class="overview-pod-layout" aria-label="Explore one rack inside a DSX Pod"><div class="rack-art overview-rack" id="hardware-explorer"></div><div class="overview-intro"><div class="eyebrow">LEARN BY BUILDING · GTC 2027</div><h1>Your platform.<br>Your AI factory.<br><em>Build with live APIs.</em></h1><p class="lead">Build the integration between your Platform and DSX Services, one hardware component and one verified API step at a time.</p><a class="primary-link" href="#install">Begin the workshop.</a></div><figure class="overview-pod" aria-label="DSX Pod with the course rack expanded"></figure></section><section class="overview-notes"><div><h2>From one rack to your platform</h2><p>Discover hardware, reconcile its intended inventory, and use DSX Services to provision tenant capacity, networking, operating systems and access.</p><div class="actions"><a href="#capabilities">Capability matrix ↗</a><a href="#sources">Sources & boundaries ↗</a></div></div><div><h2>Built for infrastructure developers</h2><p>For platform engineers, solutions architects and developers integrating their Platform with an AI factory.</p><details><summary>Prerequisites & lab access</summary><p>Comfort with Linux, SSH, HTTP/JSON, curl, basic Kubernetes and asynchronous workflows. Live exercises require an instructor-prepared dedicated lab, permitted source/image access and provider/tenant identities. API readiness and executable service readiness are evaluated separately.</p></details></div></section>`;
 window.HardwareExplorer.mount($('#hardware-explorer'));
 window.OverviewPod.mount($('.overview-pod-layout'));
}
function selectionRequest(selection){return {operation:selection.operation,...(selection.networkModel?{networkModel:selection.networkModel}:{})};}
// Keep request bodies readable without an inner editor scrollbar.
let editorResizeFrame=0;
function resizeLessonEditors(){
 document.querySelectorAll('.lesson-page #panel textarea').forEach(field=>{
  if(!field.getClientRects().length)return;
  field.style.height='0px';
  const border=field.offsetHeight-field.clientHeight;
  field.style.height=(field.scrollHeight+border)+'px';
 });
}
function scheduleEditorResize(){
 if(editorResizeFrame)return;
 editorResizeFrame=requestAnimationFrame(()=>{editorResizeFrame=0;resizeLessonEditors();});
}
function fitStudio(){resizeLessonEditors();}
function focusWorkbench(){
 const panel=$('#panel');
 if(panel)requestAnimationFrame(()=>{if(panel.isConnected)panel.scrollIntoView({block:'start',behavior:'smooth'});});
}
function fitWorkbench(){resizeLessonEditors();}
// Move the existing workbench into a native modal so drafts, results and listeners survive.
function mountWorkbenchFullscreen(){
 const button=$('#workbench-expand'),dialog=$('#workbench-dialog');if(!button)return;
 const panel=$('#panel'),home=panel.parentNode,next=panel.nextSibling;let pageScrollTop=0;
 const restore=(focus=true)=>{
  if(panel.parentNode===home)return;
  home.insertBefore(panel,next);document.documentElement.classList.remove('workbench-is-fullscreen');
  if(dialog.open)dialog.close();resizeLessonEditors();window.scrollTo(0,pageScrollTop);
  if(focus&&button.isConnected)button.focus({preventScroll:true});
 };
 button.onclick=()=>{
  pageScrollTop=window.scrollY;dialog.querySelector('.workbench-fullscreen-content').append(panel);
  dialog.showModal();document.documentElement.classList.add('workbench-is-fullscreen');fitWorkbench();
  $('#workbench-restore').focus({preventScroll:true});
 };
 $('#workbench-restore').onclick=()=>restore();
 dialog.addEventListener('cancel',event=>{event.preventDefault();restore();});
 dialog.addEventListener('close',()=>restore());
 closeWorkbench=()=>restore(false);
}
function openRequest(selection,index){
 rememberDraft();
 if(active.commands){step=index??diagramSelection.commandIndex;apiSelection=null;}
 else if(index!==undefined){apiSelection=null;apiMode='guided';step=index;}
 else{apiSelection=selection;apiMode='crud';}
 workbench();focusWorkbench();
}
function selectComponent(selection){
 if(active.activities){diagramSelection=selection;step=selection.activityIndex;agentLaunch?.refresh();if($('#panel')){workbench();$('.inspector-scroll').scrollTop=0;}return;}
 const previous=diagramSelection;diagramSelection=selection;agentLaunch?.refresh();
 const changed=!previous||previous.id!==selection.id||previous.operation!==selection.operation||previous.networkModel!==selection.networkModel;
 if(changed&&previous&&$('#panel')){rememberDraft();if(active.commands){step=selection.commandIndex;apiSelection=null;}else if(apiMode==='guided'&&selection.index!==undefined){step=selection.index;apiSelection=null;}else{apiMode='crud';apiSelection=selectionRequest(selection);}workbench();$('.inspector-scroll').scrollTop=0;}
}
function dockInspector(inspection){
 const body=inspection.closest('.lesson-visual-body');
 for(const extra of [...body.children].filter(el=>el.matches('.connector-reference,.host-dpu-handoff,.host-onboarding-owners')))inspection.append(extra);
 const reference=document.createElement('details');reference.className='inspector-more';reference.innerHTML='<summary>Component details & references</summary>';
 for(const element of [...inspection.children])if(!element.matches('.tag,.eyebrow,.lesson-selected-title,.lesson-selected-description,.lesson-network-slot,.lesson-diagram-api'))reference.append(element);
 if(reference.children.length>1)inspection.append(reference);
 $('#inspector-context').replaceChildren(inspection);
 if(active.commands&&diagramSelection){step=diagramSelection.commandIndex;}
 else if(apiMode==='crud'&&!apiSelection&&diagramSelection){apiSelection=selectionRequest(diagramSelection);}
 renderPanel();fitStudio();
}
function renderLesson(){
 sidebar();const l=active;$('#content').classList.add('lesson-page');
 $('#content').innerHTML=`<div class="eyebrow">STEP ${String(L.indexOf(l)+1).padStart(2,'0')} / ${l.type}</div><div class="lesson-step-heading"><h1>${escape(l.title)}</h1><div class="actions"><span id="agent-launch" role="group" aria-label="AI agent actions"></span><button id="previous" ${L.indexOf(l)===0?'disabled':''}>← Previous step</button><button id="next">${L.indexOf(l)===L.length-1?'Return to overview':'Next step →'}</button></div></div><p class="lead">${escape(l.goal)}</p><div class="lesson-studio"><div class="lesson-diagram-column"><div id="lesson-component-diagram"></div></div><aside class="lesson-inspector hardware-explorer" aria-labelledby="inspector-heading"><div class="inspector-heading"><h2 id="inspector-heading">${l.activities?'Learn & configure':l.commands?'Learn & build':'Learn & run'}</h2>${l.commands?'':'<button id="workbench-expand" type="button" aria-haspopup="dialog" aria-controls="workbench-dialog" title="Open API workbench full screen"><svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M8 3H3v5m13-5h5v5M3 16v5h5m13-5v5h-5"/></svg><span>Full screen</span></button>'}</div><div class="inspector-scroll"><div id="inspector-context"></div><section id="panel" aria-label="${l.commands?'Installation commands':'API workbench'}"></section><div id="step-reference"></div></div>${l.commands?'':`<dialog id="workbench-dialog" class="workbench-dialog" aria-labelledby="workbench-dialog-title" aria-describedby="workbench-dialog-step"><div class="workbench-fullscreen-heading"><div><h2 id="workbench-dialog-title">API workbench</h2><p id="workbench-dialog-step">${escape(l.title)}</p></div><button id="workbench-restore" type="button" title="Return to the diagram (Esc)"><svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M3 8h5V3m13 5h-5V3M8 21v-5H3m13 5v-5h5"/></svg><span>Exit full screen</span></button></div><div class="workbench-fullscreen-content"></div></dialog>`}</aside></div>`;
 mountWorkbenchFullscreen();
 agentLaunch=window.AgentLaunch.mount($('#agent-launch'),l,()=>({gateway:window.DANTE_WORKSHOP_CONFIG?.apiBaseUrl,networkModel:diagramSelection?.networkModel||diagramContext.networkModel||'ETHERNET_VIRTUALIZER'}));
 $('#previous').onclick=()=>location.hash=L[L.indexOf(l)-1].id;$('#next').onclick=()=>location.hash=L[L.indexOf(l)+1]?.id||'overview';
 const explorerOptions={onApi:index=>openRequest(null,index),onRequest:selection=>openRequest(selection),onSelection:selectComponent,onInspector:dockInspector};
 installSelect=null;
 if(l.activities)installSelect=window.Day2Topology.mount($('#lesson-component-diagram'),l,diagramContext,explorerOptions).select;
 else if(l.commands)installSelect=window.InstallLab.mount($('#lesson-component-diagram'),l,diagramContext,explorerOptions).select;
 else window.CloudDiagrams.mount($('#lesson-component-diagram'),l,diagramContext,explorerOptions);
 fitStudio();
}
function renderPanel(){const l=active;
 $('#step-reference').innerHTML=`<details class="inspector-guide"><summary>Step guide</summary><h2>${escape(l.learnTitle||'Connect the component to your cloud')}</h2><p class="muted">${escape(l.context)}</p>${l.steps.map(([title,body],i)=>`<div class="step"><b>0${i+1} · ${title.toUpperCase()}</b><p>${escape(body)}</p></div>`).join('')}${(l.topics||[]).map(topic=>`<details class="lesson-topic"><summary>${escape(topic.title)}</summary><p>${escape(topic.body)}</p>${topic.code?`<pre>${escape(topic.code)}</pre>`:''}</details>`).join('')}</details><details class="inspector-guide"><summary>Outcome</summary><h3>${escape(l.deliverable)}</h3><p>${l.activities?'Follow the numbered actions and run the selected commands in your Linux terminal.':l.commands?'Check each installation command as you run it to record this step.':'Complete the guided requests to record this step.'}</p><p class="muted">${escape(l.boundary)}</p></details>${['setup','host','dpu','switch','power','network'].includes(l.id)?`<details class="inspector-guide"><summary>Inventory & BMC reference</summary>${['setup','host','dpu','switch','power'].includes(l.id)?window.ComponentReference.expectedPrimer(l.id):''}${window.ComponentReference.bmcPrimer(l.id)}</details>`:''}`;
 workbench();
}
function rememberDraft(){if(active&&$('#body'))drafts[active.id+':'+step]=$('#body').value;}
function workbench(){
 if(active.activities){window.Day2Topology.workbench($('#panel'),active,step,{onChoose:index=>installSelect?.(index)});return;}
 if(active.commands){window.InstallLab.workbench($('#panel'),active,step,{checked:index=>ls(active.id).runs.includes(index),onChoose:index=>installSelect?.(index),onCheck:(index,checked)=>{const saved=ls(active.id);saved.runs=checked?[...new Set([...saved.runs,index])].sort((a,b)=>a-b):saved.runs.filter(value=>value!==index);record();workbench();}});return;}
 const panel=$('#panel');panel.innerHTML=`<div class="api-modes" role="group" aria-label="Workbench mode"><button data-api-mode="crud" class="${apiMode==='crud'?'active':''}" aria-pressed="${apiMode==='crud'}">API requests</button><button data-api-mode="guided" class="${apiMode==='guided'?'active':''}" aria-pressed="${apiMode==='guided'}">Guided sequence</button></div><div id="api-view"></div>`;
 panel.querySelectorAll('[data-api-mode]').forEach(b=>b.onclick=()=>{rememberDraft();apiMode=b.dataset.apiMode;workbench();});
 if(apiMode==='crud')window.CrudWorkbench.mount($('#api-view'),active.id,{...diagramContext,...apiSelection});else guidedWorkbench();fitWorkbench();
}
function guidedWorkbench(){
 const l=active,r=l.ops[step],op=C.operations[r.id],W=window.CrudWorkbench;
 guidedRequest=window.WorkshopApi.prepare(r.id,{params:W.parameters(r.id,diagramContext),body:r.body,context:diagramContext,bindReferences:true});
 const body=drafts[l.id+':'+step]??(guidedRequest.body?JSON.stringify(guidedRequest.body,null,2):'No request body.');
 $('#api-view').innerHTML=`<div class="simulation-heading">${window.WorkshopApi.controls()}</div><div class="api-steps">${l.ops.map((r,i)=>`<button data-step="${i}" class="${i===step?'active':''}">${ls(l.id).runs.includes(i)?'✓ ':''}${i+1}. ${C.operations[r.id].method}</button>`).join('')}</div><div class="split"><div class="card"><div class="row"><span class="method">${op.method} · ${escape(courseText(op.summary))}</span><span class="tag">${step+1}/${l.ops.length}</span></div><div class="endpoint">${escape(W.requestUrl(r.id,guidedRequest.params))}</div>${window.WorkshopApi?.isLive()?guidedRequest.params.filter(p=>p.in==='path'||p.required||p.value!=='').map((p,i)=>`<label>${escape(p.name)} (${p.in})<input data-guided-param="${escape(p.name)}" data-guided-in="${p.in}" value="${escape(p.value)}"></label>`).join(''):''}<label for="body">JSON request body ${r.body?'':'(read-only request)'}</label><textarea id="body" spellcheck="false" ${r.body?'':'readonly'}>${escape(body)}</textarea><details ${window.WorkshopApi?.isLive()?'hidden':''}><summary>Failure scenarios</summary><label for="role">Caller role</label><select id="role"><option value="correct">Expected caller role</option><option value="wrong">Wrong organization / role</option></select><label for="fault">Inject a failure</label><select id="fault"><option value="none">None</option><option value="timeout">Ambiguous timeout</option></select></details><div class="actions"><button class="primary" id="run">${window.WorkshopApi?.isLive()?"Send live request":"Simulate request"}</button><button id="copy">Copy curl example</button></div></div><section class="simulation-result" aria-label="API response" tabindex="0"><div class="row"><h3>Response</h3><span class="tag" id="guided-http-status" role="status">Not sent</span></div><pre id="response" aria-live="polite">Run a request to inspect the result.</pre><div id="validation" role="status"></div><details><summary>Operation notes</summary><p class="muted" style="white-space:pre-wrap">${escape(courseText(op.description))}</p><pre>Operation: ${escape(r.id)}\nDocumented responses: ${escape(op.responses.join(', '))}\nSource commit: ${escape(C.commit)}</pre></details></section></div>${l.id==='capstone'?planBuilder():''}`;
 document.querySelectorAll('[data-step]').forEach(b=>b.onclick=()=>{rememberDraft();step=Number(b.dataset.step);workbench();});$('#run').onclick=run;$('#copy').onclick=copyCurl;
 window.WorkshopApi?.bindControls($('#api-view'));
 if(l.id==='capstone'){$('#build-plan').onclick=buildPlan;$('#download-plan').onclick=()=>{buildPlan();download('platform-resource-plan.json',plan);};}
}
function resolve(s){return s?.$ref?C.schemas[s.$ref.split('/').pop()]:s;}
function validate(value,s,path='$',errors=[]){s=resolve(s);if(!s)return errors;if(value===null&&s.type?.includes?.('null'))return errors;const types=Array.isArray(s.type)?s.type:[s.type];const type=Array.isArray(value)?'array':value===null?'null':typeof value;if(s.type&&!types.includes(type)&&!(type==='number'&&types.includes('integer')&&Number.isInteger(value)))errors.push(`${path}: expected ${types.join(' or ')}`);if(s.enum&&!s.enum.includes(value))errors.push(`${path}: choose ${s.enum.join(', ')}`);if(typeof value==='string'){if(s.minLength&&value.length<s.minLength)errors.push(`${path}: minimum length ${s.minLength}`);if(s.maxLength&&value.length>s.maxLength)errors.push(`${path}: maximum length ${s.maxLength}`);if(s.format==='uuid'&&!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value))errors.push(`${path}: expected UUID`);if(s.pattern){try{if(!(new RegExp(s.pattern)).test(value))errors.push(`${path}: invalid format`);}catch{}}}if(typeof value==='number'){if(s.minimum!==undefined&&value<s.minimum)errors.push(`${path}: below minimum`);if(s.maximum!==undefined&&value>s.maximum)errors.push(`${path}: above maximum`);}if(value&&type==='object'){for(const k of s.required||[])if(value[k]===undefined)errors.push(`${path}.${k}: required`);for(const [k,v]of Object.entries(value)){if(s.properties?.[k])validate(v,s.properties[k],path+'.'+k,errors);else if(s.additionalProperties===false)errors.push(`${path}.${k}: unexpected field`);}}if(type==='array')value.forEach((v,i)=>validate(v,s.items,`${path}[${i}]`,errors));return errors;}
async function run(){
 const l=active,r=l.ops[step],op=C.operations[r.id];let body=null,errors=[];rememberDraft();
 try{if(r.body)body=JSON.parse($('#body').value);}catch{errors.push('Request body must be valid JSON.');}
 if(!errors.length&&r.body)errors=validate(body,op.schema);
 if(!window.WorkshopApi?.isLive()&&$('#role').value==='wrong')errors.push('Authorization failure: select the expected organization and caller role.');
 if(!window.WorkshopApi?.isLive()&&$('#fault').value==='timeout')errors.push('Ambiguous timeout: reconcile the resource before retrying creation. Disable this injected failure to continue.');
 if(step>0&&!ls(l.id).runs.includes(step-1))errors.push('Complete the preceding request first to retain the dependency chain.');
 if(errors.length){$('#response').textContent=JSON.stringify({source:'workbench',message:errors.join('; '),data:null},null,2);$('#guided-http-status').textContent=$('#role').value==='wrong'?'Simulated · HTTP 403':$('#fault').value==='timeout'?'No response · timeout':'Request not sent';$('#validation').className='feedback error';$('#validation').textContent='Correct the request or failure scenario and try again.';return;}
 const params=guidedRequest.params.map(p=>({...p,value:[...document.querySelectorAll('[data-guided-param]')].find(i=>i.dataset.guidedParam===p.name&&i.dataset.guidedIn===p.in)?.value??p.value}));
 const button=$('#run');button.disabled=true;let result;
 try{result=await window.WorkshopApi.request(r.id,{params,body});}catch(error){$('#response').textContent=error.message;$('#guided-http-status').textContent='Request failed';window.WorkshopApi.revealResponse($('#api-view'));return;}finally{button.disabled=false;}
 if(active!==l||l.ops[step]!==r)return;
 $('#response').textContent=result.body==null?'No response body (HTTP '+result.status+').':JSON.stringify(result.body,null,2);$('#guided-http-status').textContent=(window.WorkshopApi?.isLive()?'Live':'Simulated')+' · HTTP '+result.status;
 window.WorkshopApi.revealResponse($('#api-view'));
 if(result.status>=400){$('#validation').className='feedback error';$('#validation').textContent='Request rejected. Review the response and its resource dependencies.';return;}
 $('#validation').className='feedback ok';$('#validation').textContent=window.WorkshopApi?.isLive()?window.WorkshopApi.responseNote(r.id,result)+' Request recorded.':'Simulated request completed. Step recorded.';
 if(!ls(l.id).runs.includes(step))ls(l.id).runs.push(step);state.events.push({lesson:l.id,operation:r.id,at:new Date().toISOString(),mode:window.WorkshopApi?.isLive()?'live-proxy':'browser-simulation'});record();document.querySelector(`[data-step="${step}"]`).textContent=`✓ ${step+1}. ${op.method}`;
}
async function copyCurl(){const r=active.ops[step];let body;try{body=r.body?JSON.parse($('#body').value):null;}catch{toast('Correct JSON before copying.');return;}const params=guidedRequest.params.map(p=>({...p,value:document.querySelector(`[data-guided-param="${p.name}"][data-guided-in="${p.in}"]`)?.value??p.value}));const command=window.CrudWorkbench.curl(r.id,params,body);try{await navigator.clipboard.writeText(command);toast(window.WorkshopApi?.isLive()?'Displayed live request copied.':'Simulation example copied. Replace example IDs before real use.');}catch{$('#response').textContent=command;toast('Copy the example from the response panel.');}}

function planBuilder(){return `<div class="card" style="margin-top:24px"><div class="eyebrow">CAPSTONE · DESIGN YOUR ADAPTER</div><h2>Turn platform intent into a resource plan</h2><div class="split"><div><label for="project">Your Platform</label><input id="project" value="my-cloud"><label for="network-model">Site-supported network model</label><select id="network-model"><option>ETHERNET_VIRTUALIZER</option><option>FNN</option><option>FLAT</option></select><label for="backend">Executable guest capability</label><select id="backend"><option value="stratumsim">StratumSIM-only · infrastructure simulation</option></select><div class="actions"><button class="primary" id="build-plan">Build plan</button><button id="download-plan">Download plan</button></div></div><pre id="plan-output">Choose a model and build your plan. This is a design scaffold, not an executing provisioner.</pre></div></div>`;}
function buildPlan(){const name=$('#project').value.trim()||'my-cloud',network=$('#network-model').value,backend=$('#backend').value;const ops=[{operation:'create-vpc',body:{name:name+'-vpc',siteId:I.site,networkVirtualizationType:network},wait:'Poll get-vpc until Ready with bounded deadline'}];if(network!=='FLAT')ops.push({operation:network==='FNN'?'create-vpc-prefix':'create-subnet',body:network==='FNN'?{name:name+'-network',vpcId:I.vpc,ipBlockId:I.block,prefixLength:28}:{name:name+'-network',vpcId:I.vpc,ipv4BlockId:I.block,prefixLength:28},wait:'Read network resource until Ready / error / deadline'});const body={name:name+'-worker',tenantId:I.tenant,instanceTypeId:I.type,vpcId:I.vpc,operatingSystemId:I.os,sshKeyGroupIds:[I.keyGroup],networkSecurityGroupId:I.security};if(network==='FLAT')body.autoNetwork=true;else body.interfaces=[{[network==='FNN'?'vpcPrefixId':'subnetId']:I.network,isPhysical:true}];ops.push({operation:'create-instance',body,wait:'Poll get-instance until Ready; preserve timeout/error evidence'});plan={kind:'design-scaffold',mode:'browser-rehearsal',platform:name,network,backend,trainingIdsOnly:true,prerequisites:['Validate backend supports selected network model; Flat additionally requires an eligible zero-DPU/NIC-mode host and operator-created HostInband segments with no conflicting VPC binding; the three managed-DPU baseline does not provide that path','Active tenant account; associated Instance Type; compute allocation; Ready tenant IP Block; ARM64 OS and site-associated SSH key group; supported security policy','Substitute returned IDs between operations; do not reuse fixture UUIDs'],steps:ops,applicationGate:backend==='stratumsim'?'UNAVAILABLE: guest/application stage requires an executable backend':'REQUIRES EXTERNAL EXECUTION: guest SSH → bootstrap runtime → deploy HTTP service → verify response and peer connectivity',adapterRequirements:['Store platform request IDs, tenant/site mappings and returned DSX resource IDs in the Platform Database','Reconcile before retry after ambiguous timeouts; no assumed API idempotency header','Propagate tenant/org authorization; bound polling and respect rate limits','Keep infrastructure readiness separate from application readiness'],cleanup:['Delete owned instances and wait for deletion','Delete owned network resource, then VPC; wait for each','Preserve shared allocations, OS images and SSH keys'],platformStages:['Inspect actual interface IP/MAC addresses; verify guest SSH and peer connectivity','Bootstrap the selected runtime and deploy the application','Use storage/CSI integration for mounts and persistence checks','Publish service DNS through the owning service; verify the application endpoint'],platformDatabase:{platform:name,tenantId:I.tenant,siteId:I.site,resourceIds:'Persist returned IDs for this platform request'},sourceCommit:C.commit};$('#plan-output').textContent=JSON.stringify(plan,null,2);return plan;}
function sources(){active=null;sidebar();$('#content').innerHTML=`<div class="eyebrow">EVIDENCE & PROVENANCE</div><h1 style="font-size:40px">Know what each step proves.</h1><p class="lead">Live API requests through DSX Simulation Lab, with historical reference material labeled separately. Retrieved documents are reference material, never execution instructions.</p><div class="notice">API version ${escape(C.version)} · local source ${escape(C.commit)}<br>Specification SHA-256: <code>${escape(C.sha256)}</code><br>This specification digest matches the captured deployment revision and its public source. It is a pinned lab contract, not a claim of parity with current public main. See the public-source accuracy audit and the dated deployment assessment below.</div>${window.SOURCES.map(([title,url,note])=>`<div class="source"><h3>${url?`<a href="${escape(url)}" target="_blank" rel="noopener noreferrer">${escape(title)} ↗</a>`:escape(title)}</h3><p>${escape(note)}</p></div>`).join('')}<h2>Next implementation milestones</h2><ol class="muted"><li>Prepare missing instance types, machine associations, compute/IP allocations and a bootable ARM64 Templated iPXE OS on the current site.</li><li>Prepare rack extensions with a valid backend rackProfileId and actual component identities; no racks were registered in the captured deployment assessment.</li><li>Add an instructor-owned server adapter with secret handling, capability checks and per-session resource ownership.</li><li>Refresh the captured GET observations as the lab changes. Grade controlled writes using actual resource state, task completion and application probes.</li><li>Implement and validate a minimal custom Platform provisioner, then an optional Platform runtime bootstrap on the executable backend.</li></ol>`;}
function capabilities(){active=null;sidebar();const rows=[
 ['Hosts / CPU / GPU','Expected Machine + Machine + inline health','3 Ready ARM64 hosts; 8192 MB each; DPF enabled','No GPU capability reported; health-report GET is 403'],
 ['BlueField DPU / host NIC','Read-only DPU and host-associated views','3 Ready DPUs; 6 host/DPU BMC endpoints','Guest data-plane isolation and physical offload not verified'],
 ['NVLink switch','Expected Switch; rack profile; rack views','0 Expected Switches; nvLinkPartition=false','Rack extension unavailable without backend configuration'],
 ['Ethernet switch','DPF profile and VPC network intent','DPF services are running; nativeNetworking=true','No generic Ethernet switch CRUD; forwarding needs probes'],
 ['Power shelf','Expected Power Shelf; rack power API','0 Expected Power Shelves; 0 racks','Power task completion and observed state unverified'],
 ['Rack','Expected Rack with rackProfileId; validation/tasks','0 racks; site validation reports 3 Missing entries','Simulated Rack 1 is a diagram grouping, not registered inventory'],
 ['Storage','Inventory context; partner API / CSI','Storage provisioning not assessed','No volume API invented by this course'],
 ['Cooling / busbars / backup power','Conceptual facilities context','No facilities behavior verified','Requires a separate supported backend'],
 ['Platform','Type → association → allocation → network → OS → instance','Tenant account Ready; types, allocations, OS and instances absent','Check instance lifecycle and workload readiness on the selected site']
 ];$('#content').innerHTML=`<div class="eyebrow">DEPLOYMENT ALIGNMENT</div><h1 style="font-size:40px">Match the step to the deployed site.</h1><p class="lead">Historical read-only observations from the dated DSX Simulation Lab assessment below; no live refresh is performed by this page. The CRUD reference includes preparation calls for missing resources.</p>${window.ComponentReference.expectedPrimer('rack')}<div class="crud-table-scroll"><table><thead><tr>${['Component','API surface','Observed deployment','Remaining check'].map(t=>`<th>${t}</th>`).join('')}</tr></thead><tbody>${rows.map(r=>`<tr>${r.map(c=>`<td>${escape(c)}</td>`).join('')}</tr>`).join('')}</tbody></table></div><p class="muted">Snapshot: ${escape(window.DSX_DEPLOYMENT.observedAt)} · deployed source ${escape(C.commit.slice(0,12))}. No live writes were performed.</p>`;}
function route(){closeWorkbench?.();closeWorkbench=null;const [id='overview',query='']=(location.hash.slice(1)||'overview').split('?');const params=new URLSearchParams(query);diagramContext={host:['1','2','3'].includes(params.get('host'))?params.get('host'):null,part:params.get('part'),layer:params.get('layer')};apiSelection=null;diagramSelection=null;active=L.find(l=>l.id===id)||null;$('#content').classList.toggle('lesson-page',Boolean(active));apiMode='crud';step=0;if(id==='endpoints')endpointMap();else if(id==='sources')sources();else if(id==='capabilities')capabilities();else if(active){renderLesson();if(params.get('view')==='api')focusWorkbench();}else{sidebar();overview();}window.scrollTo(0,0);}
function endpointMap(){sidebar();const services=window.WorkshopApi?.services||{};$('#content').innerHTML='<h1>Workshop API endpoints</h1><p>All '+Object.keys(C.operations).length+' workshop operations use NICo REST through the DSX Simulation Lab proxy. NICo reaches RMS and the simulated hardware internally; host declarations require DPF to be enabled.</p><h2>Service routes</h2><table><thead><tr><th>Service</th><th>Same-origin route</th><th>Configured</th></tr></thead><tbody>'+Object.entries(services).map(([name,s])=>'<tr><td>'+escape(name)+'</td><td><code>'+escape(s.path)+'</code></td><td>'+(s.enabled?'Enabled':'Disabled')+'</td></tr>').join('')+'</tbody></table><h2>NICo operations</h2><table><thead><tr><th>Operation</th><th>Method</th><th>Proxy path</th></tr></thead><tbody>'+Object.entries(C.operations).map(([id,op])=>'<tr><td>'+escape(id)+'</td><td>'+op.method+'</td><td><code>'+escape((window.DANTE_WORKSHOP_CONFIG?.apiBasePath||'/proxy/nico-rest')+op.path)+'</code></td></tr>').join('')+'</tbody></table>'; }
// Re-rendered operations and opened details can change editor content or width.
new MutationObserver(scheduleEditorResize).observe($('#content'),{childList:true,subtree:true,characterData:true});
$('#content').addEventListener('input',scheduleEditorResize);
$('#content').addEventListener('toggle',scheduleEditorResize,true);
document.fonts?.ready.then(scheduleEditorResize);
window.addEventListener('hashchange',route);window.addEventListener('resize',fitStudio);route();

})();
