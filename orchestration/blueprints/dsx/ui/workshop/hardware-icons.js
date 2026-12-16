// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Course role mappings for official NVIDIA GUI icons; geometry remains upstream. */
(()=>{
'use strict';
const mapping={'host-resources':['cpu','Discovered compute and hardware inventory'],'host-firmware':['cog','Host motherboard firmware'],'host-discovery-os':['window-terminal','Discovery OS and hardware reporting'],'pair-1':['workstation-system','Host 1 and attached BlueField'],'pair-2':['workstation-system','Host 2 and attached BlueField'],'pair-3':['workstation-system','Host 3 and attached BlueField'],rack:['datacenter','Rack enclosure'],ethernet:['network','Ethernet switching'],host:['workstation-system','Bare-metal host'],'host-bmc':['cog','Host hardware management'],'host-os':['window-terminal','ARM64 Linux Host OS'],dpu:['ethernet','BlueField network processor'],'dpu-os':['cpu','DPU processor and operating system'],'dpu-bmc':['cog','DPU hardware management'],pcie:['cpu','Internal host bus'],nvlink:['network','GPU switching'],shelf:['power-supply-unit','Power supply shelf'],'shelf-bmc':['cog','Shelf hardware management'],bus:['power','Electrical power'],'switch-bmc':['cog','Switch management'],site:['datacenter','Site'],services:['cube-stack','DSX OS Services'],discovery:['cog','Hardware management discovery'],members:['workstation-system','Host and DPU membership'],group:['datacenter','Backend rack profile'],vpc:['network','Logical tenant network'],platform:['cube-stack','Cloud platform'],adapter:['cog','Provisioning adapter'],nico:['cog','Infrastructure control plane'],backend:['workstation-system','Rack infrastructure'],intent:['window-terminal','Platform request'],network:['network','Network resources'],instance:['workstation-system','Compute instance'],service:['cube-stack','Application runtime']};
function role(part,lesson){return mapping[part==='bmc'?(lesson==='power'?'shelf-bmc':'switch-bmc'):part];}
function inline(part,lesson){const item=role(part,lesson);return item?`<svg class="hardware-purpose-icon" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false">${window.NvidiaIconAssets[item[0]]}</svg> `:'';}
function decorate(node,part,box){const item=role(part);if(!item||node.querySelector?.('.hardware-purpose-corner'))return;
 const isText=node.tagName.toLowerCase()==='a'&&!node.querySelector('rect')&&!!node.querySelector('text');
 // Ports retain their actual connector silhouettes; corner glyphs belong to roomy boxes.
 if(!isText&&(box.width<55||box.height<25))return;
 const size=14;let x=box.x+box.width-size-4,y=box.y+4;
 if(isText){if(!['host-os','dpu-os'].includes(part))return;x=box.x+box.width+4;y=box.y+(box.height-size)/2;}
 const ns='http://www.w3.org/2000/svg',g=document.createElementNS(ns,'g');g.setAttribute('class','hardware-purpose-corner');g.setAttribute('data-icon-part',part);
 const title=document.createElementNS(ns,'title');title.textContent=item[1];g.append(title);
 const bg=document.createElementNS(ns,'rect');bg.setAttribute('x',x-1);bg.setAttribute('y',y-1);bg.setAttribute('width',size+2);bg.setAttribute('height',size+2);bg.setAttribute('rx','2');bg.setAttribute('class','hardware-purpose-backplate');g.append(bg);
 const icon=document.createElementNS(ns,'g');icon.setAttribute('transform',`translate(${x} ${y}) scale(${size/16})`);icon.setAttribute('aria-hidden','true');icon.innerHTML=window.NvidiaIconAssets[item[0]];g.append(icon);
 if(node.tagName.toLowerCase()==='a'){const labels=node.querySelectorAll('text.hw-label');if(box.width<135&&box.height<48&&!isText)for(const label of labels){if(label.getAttribute('text-anchor')==='middle'){label.setAttribute('x',Number(label.getAttribute('x'))-7);label.style.fontSize='11px';}}node.append(g);}else node.ownerSVGElement.append(g);
}
window.HardwareIcons={inline,decorate};
})();
