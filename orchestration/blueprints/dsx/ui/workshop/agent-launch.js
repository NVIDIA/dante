// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Desktop handoff links. The browser prepares a prompt; the desktop app sends it. */
(()=>{
'use strict';
const key='dsx-agent-workspace-v1';
const escape=value=>String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const readWorkspace=()=>{try{return localStorage.getItem(key)||window.AI_LAUNCH_DEFAULTS?.workspace||'';}catch{return window.AI_LAUNCH_DEFAULTS?.workspace||'';}};
function validWorkspace(value){return typeof value==='string'&&!/[\u0000-\u001f]/.test(value)&&(/^(?:\/|[a-z]:[\\/]|\\\\[^\\])/i.test(value));}
function skillPath(workspace,name){const separator=/^[a-z]:\\|^\\\\/i.test(workspace)?'\\':'/';return workspace.replace(/[\\/]+$/,'')+separator+['assets','ai-skills',name,'SKILL.md'].join(separator);}
function prompt(lesson,workspace,context={}){
 const skill=window.AI_SKILLS[lesson.id],number=window.LESSONS.findIndex(item=>item.id===lesson.id)+1;
 const lines=[`Execute only Step ${String(number).padStart(2,'0')}: ${lesson.title} (Day ${lesson.day}) in the DSX Simulation Lab curriculum.`,
  `Use this local curriculum workspace: ${JSON.stringify(workspace)}.`,
  `Read ${JSON.stringify(skillPath(workspace,skill.name))}, then its referenced workflow and command/API files. Follow that skill's procedure and completion checks.`,
  `Objective: ${lesson.goal}`];
 if(!lesson.commands&&!lesson.liveRack&&context.gateway)lines.push(`The course gateway is ${context.gateway}. Verify the live connection and current organization, tenant, site and resource identities before using it; course snapshots are not current evidence.`);
 if(!lesson.commands&&!lesson.liveRack&&context.networkModel)lines.push(`The selected network model is ${context.networkModel}; verify site support and use its matching request bodies.`);
 lines.push('Inspect existing lab state and reuse matching resources. Collect any missing target or authentication inputs through the agent environment; do not put credentials in the course page. Execute only operations within this step and the user-authorized lab scope. Do not run automatic teardown.',
  'Record actual command/HTTP results, returned resource IDs and readiness evidence. Distinguish API reconciliation from guest connectivity and application readiness. Report any unmet prerequisite instead of claiming success.');
 return lines.join('\n\n');
}
function links(lesson,workspace,context={}){
 const value=prompt(lesson,workspace,context),encoded=encodeURIComponent(value),folder=encodeURIComponent(workspace);
 return {prompt:value,codex:`codex://new?path=${folder}&prompt=${encoded}`,claude:`claude://code/new?q=${encoded}&folder=${folder}`};
}
function mount(container,lesson,getContext=()=>({})){
 const skill=window.AI_SKILLS[lesson.id];
 container.innerHTML=`<a class="agent-link" data-agent="codex" aria-label="Open in Codex for ${escape(lesson.title)}" title="Open in Codex">Codex</a><a class="agent-link" data-agent="claude" aria-label="Open in Claude Desktop for ${escape(lesson.title)}" title="Open in Claude">Claude</a><a class="skill-download" href="${escape(skill.path)}" download title="Download AI Skill" aria-label="Download AI skill for ${escape(lesson.title)}"><span class="agent-skill-icon" aria-hidden="true"></span></a><button type="button" class="agent-settings-button" aria-label="AI agent workspace settings" title="AI agent workspace settings"><svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M2 5h16M2 10h16M2 15h16"/><circle cx="7" cy="5" r="2" fill="var(--panel)"/><circle cx="13" cy="10" r="2" fill="var(--panel)"/><circle cx="7" cy="15" r="2" fill="var(--panel)"/></svg></button><dialog class="agent-settings" aria-labelledby="agent-settings-title"><form><div class="agent-settings-heading"><h2 id="agent-settings-title">Open this step in your AI agent</h2><button type="button" class="agent-settings-close" aria-label="Close AI agent settings">Close ×</button></div><p>Opens a new session with this step’s instructions ready to send. Claude opens the Code workspace in Claude Desktop and asks you to confirm the folder.</p><label for="agent-workspace">Local curriculum folder</label><input id="agent-workspace" required spellcheck="false" autocomplete="off" placeholder="/absolute/path/to/workshop" aria-describedby="agent-workspace-help agent-settings-status"><p id="agent-workspace-help" class="muted">Choose your local DSX Simulation Lab checkout’s orchestration/blueprints/dsx/ui/workshop folder (or an extracted workshop snapshot) containing index.html and assets/ai-skills. The browser server path is not a desktop workspace. It is saved in this browser for every step.</p><div class="actions"><button type="submit" class="primary">Save workspace</button><button type="button" id="agent-copy-prompt">Copy step prompt</button></div><p id="agent-settings-status" class="muted" role="status"></p><p class="agent-docs"><a href="https://learn.chatgpt.com/docs/reference/commands#deep-links" target="_blank" rel="noopener">Codex link help ↗</a><a href="https://support.claude.com/en/articles/14729294-open-claude-desktop-with-a-link" target="_blank" rel="noopener">Claude link help ↗</a></p></form></dialog>`;
 const dialog=container.querySelector('dialog'),input=dialog.querySelector('input'),status=dialog.querySelector('[role="status"]'),launcherLinks=[...container.querySelectorAll('[data-agent]')];
 function refresh(){
  const workspace=readWorkspace(),ready=validWorkspace(workspace),urls=ready?links(lesson,workspace,getContext()):null;
  for(const link of launcherLinks){if(ready)link.href=urls[link.dataset.agent];else link.href='#agent-workspace';}
 }
 function openSettings(){input.value=readWorkspace();status.textContent='Review the prompt in the desktop app and press Send to begin. If a link cannot open the installed app, use Copy step prompt.';dialog.showModal();input.focus();}
 container.querySelector('.agent-settings-button').onclick=openSettings;
 dialog.querySelector('.agent-settings-close').onclick=()=>dialog.close();
 dialog.addEventListener('click',event=>{if(event.target===dialog){const bounds=dialog.getBoundingClientRect();if(event.clientX<bounds.left||event.clientX>bounds.right||event.clientY<bounds.top||event.clientY>bounds.bottom)dialog.close();}});
 for(const link of launcherLinks)link.addEventListener('click',event=>{if(!validWorkspace(readWorkspace())){event.preventDefault();openSettings();}else refresh();});
 function checkedWorkspace(){const value=input.value.trim();if(!validWorkspace(value)){input.setCustomValidity('Enter an absolute local folder path, such as /Users/me/dsx-workshop or C:\\work\\dsx-workshop.');input.reportValidity();return null;}input.setCustomValidity('');return value;}
 input.oninput=()=>input.setCustomValidity('');
 dialog.querySelector('form').onsubmit=event=>{event.preventDefault();const value=checkedWorkspace();if(!value)return;try{localStorage.setItem(key,value);refresh();status.textContent='Workspace saved for every step. Close this window and choose Codex or Claude.';}catch{status.textContent='This browser could not save the folder. Enable local storage to remember your workspace.';}};
 dialog.querySelector('#agent-copy-prompt').onclick=async()=>{const value=checkedWorkspace();if(!value)return;const text=prompt(lesson,value,getContext());try{await navigator.clipboard.writeText(text);status.textContent='Step prompt copied. Paste it into your desktop agent and send it.';}catch{const preview=document.createElement('textarea');preview.className='agent-prompt-preview';preview.readOnly=true;preview.setAttribute('aria-label','Step prompt to copy');preview.value=text;dialog.querySelector('.agent-prompt-preview')?.remove();status.before(preview);preview.focus();preview.select();status.textContent='Select and copy the step prompt above.';}};
 refresh();
 return {refresh};
}
window.AgentLaunch={mount,links,prompt,validWorkspace};
})();
