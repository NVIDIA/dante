// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* DSX Simulation Lab installation commands and a local checklist. No terminal or API execution. */
(()=>{
'use strict';
const e=value=>String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const quote=value=>"'"+String(value).replace(/'/g,"'\\''")+"'";
const fields=[
 ['source','DSX Simulation Lab source URL','https://github.com/NVIDIA/dante.git'],
 ['ref','Workshop DSX Simulation Lab revision','REPLACE_WITH_WORKSHOP_SOURCE_REF'],
 ['target','ARM64 target hostname','REPLACE_WITH_ARM64_TARGET'],
 ['user','Target SSH username','REPLACE_WITH_TARGET_USER'],
 ['workspace','New workspace · absolute path','REPLACE_WITH_NEW_WORKSPACE_PATH'],
 ['name','Workspace name','gtc-dsx-lab'],
 ['key','Local SSH key · absolute path','REPLACE_WITH_LOCAL_SSH_PRIVATE_KEY_PATH'],
 ['nicoSource','Infrastructure source URL','https://github.com/dsx-ai-factory/infra-controller.git'],
 ['nicoCommit','Infrastructure commit',window.NICO_CONTRACT.commit],
 ['stratumCommit','Stratum commit','REPLACE_WITH_STRATUM_COMMIT'],
 ['rmsCommit','RMS commit','REPLACE_WITH_RMS_COMMIT'],
 ['dataset','Equipment dataset · absolute path','orchestration/blueprints/dsx/examples/nico-simulator-factory/workshop-equipment.yaml'],
 ['port','Visualizer port','8888'],
];
const inputs=Object.fromEntries(fields.map(([key,,value])=>[key,window.DANTE_WORKSHOP_CONFIG?.installation?.[key]||value]));
const records=window.LESSONS.find(item=>item.id==='install').commands;
window.HardwareNumbers.register(Object.fromEntries(records.map((item,index)=>[item.id,[index+1,item.label,item.description]])));
function runnerCommand(workflow,settings=inputs){
 if(!['prepare','workshop-start'].includes(workflow))throw Error('Unsupported workshop lifecycle workflow');
 const d=settings,q=quote,workspace='DSX_LAB_WORKSPACE='+q(d.workspace),key='DSX_LAB_SSH_KEY='+q(d.key),port='DSX_LAB_PORT='+q(d.port);
 return `${workspace}\n${key}\n${port}\n\n# Generated YAML: block_on_exit: always; Visualizer enabled,\n# bound to 0.0.0.0 on the same port published below.\ndocker run --rm -it \\\n  --name ${q('dante-'+d.name)} \\\n  -p "127.0.0.1:$DSX_LAB_PORT:$DSX_LAB_PORT" \\\n  --mount "type=bind,source=$DSX_LAB_WORKSPACE,target=/workspace" \\\n  --mount "type=bind,source=$DSX_LAB_SSH_KEY,target=$DSX_LAB_SSH_KEY,readonly" \\\n  dante-dsx:local \\\n  execute --workspace /workspace \\\n  --config dante.yaml \\\n  --workflow ${workflow}`;
}
function resetCommand(){
 return '# Record the IDs created by this workshop run.\n# Use the lesson APIs to remove the run’s tenant resources in reverse dependency order.\n# Reuse the existing NICo site and confirm the selected rack before replay.';
}
function command(index,settings=inputs){
 const d=settings,q=quote,workspace='DSX_LAB_WORKSPACE='+q(d.workspace),key='DSX_LAB_SSH_KEY='+q(d.key),port='DSX_LAB_PORT='+q(d.port);
 if(index===0)return `git --version\ndocker info\ndocker buildx version\npython3 --version\n\ngit clone ${q(d.source)} dante &&\ncd dante &&\ngit checkout ${q(d.ref)} &&\ngit rev-parse HEAD &&\ntest -f orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md\n\n# Complete the target host prerequisites in that guide.\n# Keep this shell in the DSX Simulation Lab checkout for the next commands.`;
 if(index===1)return 'cd orchestration &&\nbash install_just.sh &&\nexport PATH="$HOME/.local/bin:$PATH" &&\njust container-blueprint dsx linux/arm64 &&\njust load-blueprint dsx &&\ncd .. &&\ndocker run --rm dante-dsx:local --help';
 if(index===2)return `${workspace}\n${key}\n\n# Use the NICo Core paired with the StratumSIM workshop site.\n# Preserve instructor-prepared workspaces; do not overwrite their config.\ntest ! -e "$DSX_LAB_WORKSPACE/dante.yaml" &&\nmkdir -p "$DSX_LAB_WORKSPACE" &&\ncp orchestration/blueprints/dsx/examples/nico-simulator-factory/workshop.yaml "$DSX_LAB_WORKSPACE/dante.yaml" &&\ncp ${q(d.dataset)} "$DSX_LAB_WORKSPACE/equipment-source.yaml" &&\nchmod 0600 "$DSX_LAB_WORKSPACE/dante.yaml" "$DSX_LAB_WORKSPACE/equipment-source.yaml"\n\n# Follow orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md.\n# Set SSH target ${d.target}, user ${d.user}, and the external key path.\n# Set global.dsx_workshop.site_name and tasks.deploy-mirage.site.site_id to the existing site name and UUID.\n# Set existing_core_service, base_core_namespace and rest_namespace to the paired services.\n# Configure the NICo REST endpoint, authentication and Visualizer port.\n# Load the WORKSHOP_3_1_1_NVIDIA rack profile on that Core and select an available admin address range.\n# Keep global.dsx_workshop.inventory_file: factory-expected.json.\n# Run the prepare workflow first so fixture identities exist before serving the course.\nvi "$DSX_LAB_WORKSPACE/dante.yaml"\n\n${runnerCommand('prepare',settings)}`;
 if(index===3)return `${runnerCommand('workshop-start',settings)}\n\n# Open http://127.0.0.1:${d.port}/ in your browser.\n# Keep the runner open for the Day 0 Expected device declarations after the Expected Rack import succeeds.\n# Create the three hosts, switch and power shelf through the lesson APIs.`;
 return `# Use a second terminal while the DSX Simulation Lab runner remains open.\n${workspace}\n\ncurl --fail --silent --show-error --output /dev/null \\\n  --write-out 'Visualizer HTTP %{http_code}\\n' ${q('http://127.0.0.1:'+d.port+'/')}\ncurl --fail --silent --show-error --output /dev/null \\\n  --write-out 'DSX UI HTTP %{http_code}\\n' ${q('http://127.0.0.1:'+d.port+'/nico-ui/')}\ndocker logs --tail 120 ${q('dante-'+d.name)}\nls -lt "$DSX_LAB_WORKSPACE/reports"\n\n# In the Visualizer, verify workshop-start prepared the Expected Rack.\n# In the DSX UI, select the shared NICo site and confirm the StratumSIM workshop rack.\n# After the Day 0 declarations, verify three hosts with attached DPUs, one switch and one power shelf.\n# Confirm discovered inventory separately from Ready capacity.\n# No guest boot, SSH or application execution is established by StratumSIM.\n# HTTP 200 alone does not establish successful installation.`;
}
let selected=0,collapsed=false;
function mount(container,lesson,context={},options={}){
 const requested=lesson.commands.findIndex(item=>item.id===context.part);if(requested>=0)selected=requested;
 const numbering=window.HardwareNumbers.scope(lesson.id,lesson.commands.map(item=>item.id));
 container.innerHTML=`<details class="lesson-visual hardware-explorer install-explorer" ${collapsed?'':'open'}><summary><span>Lab installation</span><span class="lesson-visual-context"></span></summary><div class="lesson-visual-body"><div class="install-diagram-toolbar"><p>Select a stage to explore.</p><button type="button" class="install-overview-open">Expand diagram ↗</button></div><div class="lesson-visual-layout"><div class="lesson-visual-surface"></div><section class="lesson-visual-explanation"><span class="tag">Operator → ARM64 target</span><h3 class="lesson-selected-title"></h3><p class="lesson-selected-description" aria-live="polite"></p><p class="install-selected-check"></p><button class="lesson-diagram-api">Open build & run →</button><p class="install-source-note"></p></section></div></div></div></details><dialog class="install-overview hardware-explorer" aria-label="AI Factory installation workflow"><div class="install-overview-heading"><h2>Installation workflow</h2><button type="button" class="install-overview-close" aria-label="Close installation workflow">Close ×</button></div><div class="install-overview-surface"></div><div class="install-overview-actions"><p class="install-overview-selection" aria-live="polite"></p><a href="assets/dsx-developer-workflow.png" target="_blank" rel="noopener">View full developer workflow diagram</a><button type="button" class="primary install-overview-commands">Open selected commands →</button></div></dialog>`;
 const details=container.querySelector('details'),surface=container.querySelector('.lesson-visual-surface'),inspection=container.querySelector('.lesson-visual-explanation'),dialog=container.querySelector('dialog'),overview=dialog.querySelector('.install-overview-surface');
 function drawOverview(){
  if(!dialog.open)return;
  const wide=window.innerWidth>700,w=wide?1140:Math.max(310,Math.round(overview.getBoundingClientRect().width));
  overview.innerHTML=window.InstallWorkflow.draw(w,lesson,selected,numbering,wide);
  dialog.querySelector('.install-overview-selection').textContent=`${selected+1} · ${lesson.commands[selected].label}`;
 }
 function draw(){
  if(!details.open&&surface.firstElementChild)return;
  const w=Math.max(310,Math.round(surface.getBoundingClientRect().width)||Math.round(container.getBoundingClientRect().width)-36);
  surface.innerHTML=window.InstallWorkflow.draw(w,lesson,selected,numbering);const image=surface.querySelector('svg');image.dataset.focusedPart=lesson.commands[selected].id;
  drawOverview();
  const item=lesson.commands[selected];container.querySelector('.lesson-visual-context').textContent=item.label;
  inspection.querySelector('.lesson-selected-title').innerHTML=window.HardwareNumbers.badge(item.id,lesson.id,numbering)+`<span class="lesson-selected-name">${e(item.label)}</span>`;
  inspection.querySelector('.lesson-selected-description').textContent=item.description;
  inspection.querySelector('.install-selected-check').innerHTML='<strong>Check:</strong> '+e(item.check);
  inspection.querySelector('.install-source-note').innerHTML='Source in your DSX Simulation Lab checkout: <code>'+e(item.source)+'</code>';
  inspection.querySelector('.lesson-diagram-api').onclick=()=>options.onApi?.(selected);
  options.onSelection?.({id:item.id,commandIndex:selected});
 }
 function select(index){if(index<0||index>=lesson.commands.length)return;selected=index;draw();}
 function activate(event,root){const link=event.target.closest('[data-lesson-part]');if(link){event.preventDefault();select(lesson.commands.findIndex(item=>item.id===link.dataset.lessonPart));root.querySelector(`[data-lesson-part="${link.dataset.lessonPart}"]`)?.focus();}}
 surface.addEventListener('click',event=>activate(event,surface));
 overview.addEventListener('click',event=>activate(event,overview));
 container.querySelector('.install-overview-open').onclick=()=>{dialog.showModal();drawOverview();};
 function closeOverview(){overview.replaceChildren();dialog.close();}
 dialog.querySelector('.install-overview-close').onclick=closeOverview;
 dialog.querySelector('.install-overview-commands').onclick=()=>{closeOverview();options.onApi?.(selected);};
 dialog.addEventListener('close',()=>{if(!dialog.open)overview.innerHTML='';});
 details.addEventListener('toggle',()=>{collapsed=!details.open;draw();});
 const observer=new ResizeObserver(()=>{if(!container.isConnected){observer.disconnect();return;}draw();});observer.observe(surface);draw();options.onInspector?.(inspection);
 return {select};
}
function workbench(container,lesson,index,options){
 const item=lesson.commands[index],checked=options.checked(index);
 container.innerHTML=`<p class="muted install-workbench-intro">Run these commands in your terminal. Mark each check after observing its result.</p><div class="api-steps" role="group" aria-label="Installation commands">${lesson.commands.map((entry,i)=>`<button data-install-stage="${i}" class="${i===index?'active':''}" aria-pressed="${i===index}">${options.checked(i)?'✓ ':''}${i+1}. ${['Source','Build','Workspace','Run','Verify'][i]}</button>`).join('')}</div><details class="install-inputs"><summary>Lab inputs</summary><p class="muted">Use the source revisions, dataset and dedicated target supplied for your workshop. Only paths and configuration go here.</p><div class="crud-parameters">${fields.map(([key,label])=>`<label>${e(label)}<input data-install-input="${key}" value="${e(inputs[key])}" ${key==='port'?'type="number" min="1" max="65535"':''}></label>`).join('')}</div></details><section class="card install-command"><div class="row"><span class="method">TERMINAL</span><span class="tag">${index+1} / ${lesson.commands.length}</span></div><h3>${e(item.label)}</h3><pre id="install-command"></pre><div class="actions"><button class="primary" id="install-copy">Copy commands</button><button id="install-checked" aria-pressed="${checked}">${checked?'✓ Checked':'Mark checked'}</button></div><p id="install-copy-status" role="status" class="muted"></p><p><strong>Check:</strong> ${e(item.check)}</p>${index<lesson.commands.length-1?'<button id="install-next">Next command →</button>':'<a class="primary-link" href="#setup">Inspect your lab →</a>'}</section>`;
 const output=container.querySelector('#install-command');output.textContent=command(index);
 if(index===lesson.commands.length-1){
  const details=document.createElement('details');details.className='install-replay';details.innerHTML='<summary>Reset and replay this lab</summary><p>Record the tenant resources created during this run and clean up those IDs before replaying their lessons. Select the shared site and match each resource ID to the workshop rack or tenant exercise.</p><pre id="install-reset-command"></pre><div class="actions"><button type="button" id="install-reset-copy">Copy reset command</button><button type="button" id="install-replay-run">Open replay command</button></div><p id="install-reset-copy-status" class="muted" role="status"></p>';container.querySelector('.install-command').append(details);
  const reset=details.querySelector('#install-reset-command');reset.textContent=resetCommand();
  details.querySelector('#install-reset-copy').onclick=async()=>{const note=details.querySelector('#install-reset-copy-status');try{await navigator.clipboard.writeText(reset.textContent);note.textContent='Reset command copied. Review the selected private workspace before running it.';}catch{note.textContent='Select and copy the reset command.';}};
  details.querySelector('#install-replay-run').onclick=()=>options.onChoose(3);
 }
 container.querySelectorAll('[data-install-stage]').forEach(button=>button.onclick=()=>options.onChoose(Number(button.dataset.installStage)));
 container.querySelectorAll('[data-install-input]').forEach(input=>input.oninput=()=>{inputs[input.dataset.installInput]=input.value;output.textContent=command(index);const reset=container.querySelector('#install-reset-command');if(reset)reset.textContent=resetCommand();});
 container.querySelector('#install-checked').onclick=()=>options.onCheck(index,!checked);
 container.querySelector('#install-next')?.addEventListener('click',()=>options.onChoose(index+1));
 container.querySelector('#install-copy').onclick=async()=>{const note=container.querySelector('#install-copy-status');try{await navigator.clipboard.writeText(output.textContent);note.textContent=output.textContent.includes('REPLACE_WITH_')?'Template copied. Fill in the workshop inputs before running it.':'Commands copied.';}catch{note.textContent='Select and copy the command block.';}};
}
window.InstallLab={mount,workbench,command,resetCommand,defaultSettings:()=>Object.fromEntries(fields.map(([key,,value])=>[key,window.DANTE_WORKSHOP_CONFIG?.installation?.[key]||value]))};
})();
