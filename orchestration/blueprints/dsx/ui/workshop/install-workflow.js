// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Clickable installation stages with hardware illustrations from the DSX developer workflow. */
(()=>{
'use strict';
const e=value=>String(value).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const image='assets/dsx-developer-workflow.png';
// Pixel coordinates in the 1584 × 993 README diagram.
const spark=[1276,90,102,50],station=[1381,48,85,97],rack=[1004,638,528,199];
let photoId=0;
function text(x,y,label,kind='',anchor='start'){
 return `<text x="${x}" y="${y}" class="hw-label install-${kind||'copy'}" text-anchor="${anchor}">${e(label)}</text>`;
}
function photo(x,y,w,h,region){
 // Clip only the product photo region. Every caption remains native, editable SVG text.
 const [rx,ry,rw,rh]=region,scale=Math.min(w/rw,h/rh),dx=(w-rw*scale)/2,dy=(h-rh*scale)/2,ix=dx-rx*scale,iy=dy-ry*scale,id='install-photo-'+(++photoId);
 return `<defs><clipPath id="${id}-clip"><rect x="${dx}" y="${dy}" width="${rw*scale}" height="${rh*scale}"/></clipPath><pattern id="${id}" patternUnits="userSpaceOnUse" x="${x}" y="${y}" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}"><g clip-path="url(#${id}-clip)"><image href="${image}" x="${ix}" y="${iy}" width="${1584*scale}" height="${993*scale}"/></g></pattern></defs><rect x="${x}" y="${y}" width="${w}" height="${h}" fill="url(#${id})" stroke="none" aria-hidden="true" class="install-photo"/>`;
}
function icon(name,x,y,size=18){return `<g transform="translate(${x} ${y}) scale(${size/16})" aria-hidden="true" class="install-glyph">${window.NvidiaIconAssets[name]}</g>`;}
function folder(x,y,size,code=false,prefix='install'){
 const branch='<path d="M30 26v22m0-9c0-10 18-3 18-13"/><circle cx="30" cy="24" r="4"/><circle cx="30" cy="51" r="4"/><circle cx="48" cy="23" r="4"/>';
 return `<g transform="translate(${x} ${y}) scale(${size/74})" aria-hidden="true"><path d="M3 18V9a6 6 0 0 1 6-6h15l10 10h28a7 7 0 0 1 7 7v6H3Z" fill="#566771"/><path d="M3 21h66v42a6 6 0 0 1-6 6H9a6 6 0 0 1-6-6Z" fill="url(#${prefix}-folder)" stroke="#71818a" stroke-width="1.3"/><path d="M6 24h60" stroke="#c0cbd0" stroke-width="1.5"/><g fill="none" stroke="#f3f6f8" stroke-width="3.5" stroke-linecap="round" stroke-linejoin="round">${code?'<path d="m25 37-10 9 10 9m23-18 10 9-10 9m-7-20-7 23"/>':branch}</g></g>`;
}
function arrow(path,prefix){return `<path d="${path}" fill="none" stroke="var(--install-accent)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" marker-end="url(#${prefix}-arrow)" class="install-connector"/>`;}
function pill(x,y,w,label,kind='plain'){
 return `<rect x="${x}" y="${y}" width="${w}" height="24" rx="7" class="install-pill install-pill-${kind}"/>${text(x+w/2,y+16,label,kind==='code'?'code':'pill-label','middle')}`;
}
function heading(x,y,w,index,lines,lesson,scope){
 const id=lesson.commands[index].id,value=window.HardwareNumbers.number(id,lesson.id,scope);
 return `<g class="component-number-svg install-stage-number" data-component-number="${value}" data-component-part="${id}" aria-label="Component ${value}: ${e(lesson.commands[index].label)}"><circle cx="${x+20}" cy="${y+22}" r="10"/><text x="${x+20}" y="${y+22}">${value}</text></g>${lines.map((line,i)=>text(x+38,y+26+i*15,line,'card-title')).join('')}`;
}
function card(box,index,body,lesson,selected,scope,lines){
 const {x,y,w,h}=box,item=lesson.commands[index];
 return `<a href="#install?part=${item.id}" data-lesson-part="${item.id}" data-focus-part="${item.id}" data-install-card="${index+1}" class="hw-hotspot install-stage ${selected===index?'lesson-part-selected':''}" aria-label="Inspect ${e(item.label)}" aria-pressed="${selected===index}"><rect x="${x}" y="${y}" width="${w}" height="${h}" rx="13" class="install-card-face ${index===2?'install-card-blue':''}"/>${heading(x,y,w,index,lines,lesson,scope)}<g class="install-card-content">${body}</g></a>`;
}
function source(box,expanded,prefix){
 const {x,y,w}=box,top=y+(expanded?64:46),size=expanded?76:42;
 let out=folder(x+(w-size)/2,top,size,false,prefix);
 if(expanded){out+=pill(x+20,y+152,w-40,'DSX Simulation Lab source','code');out+=text(x+20,y+200,'Pin the workshop revision.','secondary');out+=text(x+20,y+219,'Check operator + target tools.','secondary');}
 else out+=text(x+w/2,y+109,w<150?'Source revision':'Pinned source revision','secondary','middle');
 return out;
}
function build(box,expanded,prefix){
 const {x,y,w}=box,top=y+(expanded?63:46),size=expanded?76:42;
 let out=folder(x+(w-size)/2,top,size,true,prefix);
 if(expanded){out+=pill(x+20,y+151,w-40,'Dockerfile.dante','code');out+=text(x+20,y+199,'Build the controller image.','secondary');out+=text(x+20,y+218,'Check the command-line tools.','secondary');}
 else out+=text(x+w/2,y+109,w<180?'Build + check CLI':'Container + command-line tools','secondary','middle');
 return out;
}
function workspace(box,expanded){
 const {x,y,w}=box;
 if(expanded){
  return `<rect x="${x+18}" y="${y+48}" width="${w-36}" height="182" rx="10" class="install-photo-blue"/>`
   +photo(x+25,y+103,(w-55)*.53,93,spark)
   +photo(x+w*.56,y+54,(w-55)*.36,143,station)
   +text(x+w*.29,y+217,'DGX Spark','photo-label','middle')+text(x+w*.75,y+217,'DGX Station','photo-label','middle')
   +text(x+w/2,y+252,'Workshop-supported ARM64 target + SSH','secondary','middle')
   +`<rect x="${x+18}" y="${y+272}" width="${w-36}" height="120" rx="10" class="install-inset"/>`
   +icon('workstation-system',x+32,y+285)+text(x+59,y+300,'Target host + SSH settings')
   +icon('cube-stack',x+32,y+319)+text(x+59,y+334,'Workspace YAML + equipment dataset')
   +icon('cpu',x+32,y+353)+text(x+59,y+368,'Pinned DSX Services + backend revisions')
   +text(x+22,y+421,'Workshop simulation','secondary')
   +pill(x+18,y+438,(w-46)/2,'StratumSIM')+pill(x+28+(w-46)/2,y+438,(w-46)/2,'Native agents')
   +text(x+w/2,y+490,'Review inputs before starting deployment.','secondary','middle');
 }
 const split=x+w*.51,left=w*.47;
 return `<rect x="${x+12}" y="${y+40}" width="${left}" height="88" rx="8" class="install-photo-blue"/>`
  +photo(x+16,y+68,left*.57,47,spark)+photo(x+left*.65,y+44,left*.32,73,station)
  +text(x+left/2+12,y+122,'ARM64 target + SSH','photo-label','middle')
  +text(split+9,y+59,'Workspace YAML')+text(split+9,y+79,'Source pins + dataset','secondary')+text(split+9,y+99,'Target + SSH settings','secondary')
  +pill(x+12,y+138,(w-34)/2,'StratumSIM')+pill(x+22+(w-34)/2,y+138,(w-34)/2,'Native agents');
}
function run(box,expanded){
 const {x,y,w}=box,rows=expanded?['Validate host and prerequisites','Build images + populate registry','Set up MicroK8s + lab networking','Deploy DSX Services + RMS + backends','Expose endpoints + collect reports']:['Validate host + prerequisites','Deploy DSX Services + backends','Expose endpoints + collect reports'];
 let out=expanded?text(x+20,y+55,'Run the deployment workflow in your terminal.','secondary'):'';
 rows.forEach((label,index)=>{const cy=y+(expanded?86:48)+index*(expanded?28:22);out+=`<circle cx="${x+24}" cy="${cy-4}" r="5" class="install-task-dot"/>`+text(x+38,cy,label);});
 if(expanded)out+=pill(x+20,y+231,w-40,'Terminal report + direct health checks');
 return out;
}
function verify(box,expanded){
 const {x,y,w}=box,photoY=y+(expanded?47:38),photoH=expanded?82:62;
 let out=`<rect x="${x+12}" y="${photoY}" width="${w-24}" height="${photoH}" rx="7" class="install-photo-green"/>`;
 out+=photo(x+16,photoY+3,w-32,photoH-6,rack);
 out+=text(x+w/2,photoY+photoH+14,'Racks · Hosts · DPUs · Switches · Power','hardware-caption','middle');
 const py=y+(expanded?161:120);
 out+=pill(x+12,py,w-24,'DSX Services APIs / OpenAPI','api');
 if(expanded)out+=text(x+w/2,y+208,'Verify inventory. Start building your platform.','secondary','middle');
 return out;
}
function draw(w,lesson,selected,scope,expanded=false){
 const prefix=expanded?'install-overview':'install-inline',D=window.HardwareExplorer.draw;
 const h=expanded?684:772;
 let svg=D.svg(w,h,'From code to your AI Factory lab: get the source, build the image, configure an ARM64 target, run the installation, and verify DSX Services.');
 svg+=`<defs><linearGradient id="${prefix}-folder" x1="0" y1="0" x2="1" y2="1"><stop stop-color="#42545f"/><stop offset="1" stop-color="#25343e"/></linearGradient><marker id="${prefix}-arrow" markerUnits="userSpaceOnUse" markerWidth="8" markerHeight="8" refX="8" refY="4" orient="auto"><path d="M0 0 8 4 0 8Z" fill="var(--install-accent)"/></marker></defs>`;
 svg+=text(10,14,'AI FACTORY · DEVELOPER WORKFLOW','eyebrow');
 svg+=text(10,40,expanded?'From code to your AI Factory lab.':'From code to your lab.','headline');
 svg+=text(10,59,'Prepare sources. Build the lab. Integrate your platform.','intro');
 let boxes,lines;
 if(expanded){
  boxes=[{x:10,y:88,w:250,h:240},{x:10,y:372,w:250,h:250},{x:304,y:88,w:400,h:534},{x:748,y:88,w:w-758,h:270},{x:748,y:402,w:w-758,h:220}];
  lines=[['Get the source'],['Build the lab image'],['Configure your AI Factory lab'],['Run the installation'],['Explore your AI Factory']];
  svg+=arrow('M135 336 V364',prefix)+arrow('M268 497 H296',prefix)+arrow('M712 223 H740',prefix)+arrow(`M${748+(w-758)/2} 366 V394`,prefix);
 }else{
  const half=(w-56)/2;
  boxes=[{x:8,y:78,w:half,h:122},{x:48+half,y:78,w:half,h:122},{x:8,y:244,w:w-16,h:170},{x:8,y:458,w:w-16,h:112},{x:8,y:614,w:w-16,h:148}];
  lines=[half<150?['Get the','source']:['Get the source'],half<180?['Build the','lab image']:['Build the lab image'],['Configure your lab'],['Run the installation'],['Explore your AI Factory']];
  svg+=arrow(`M${16+half} 139 H${40+half}`,prefix)+arrow(`M${48+half+half/2} 208 V222 H${w/2} V236`,prefix)+arrow(`M${w/2} 422 V450`,prefix)+arrow(`M${w/2} 578 V606`,prefix);
 }
 const bodies=[source(boxes[0],expanded,prefix),build(boxes[1],expanded,prefix),workspace(boxes[2],expanded),run(boxes[3],expanded),verify(boxes[4],expanded)];
 boxes.forEach((box,index)=>{svg+=card(box,index,bodies[index],lesson,selected,scope,lines[index]);});
 if(expanded)svg+=text(10,666,'Representative hardware imagery · Validate the target and component support for your workshop.','secondary');
 return svg+'</svg>';
}
window.InstallWorkflow={draw};
})();
