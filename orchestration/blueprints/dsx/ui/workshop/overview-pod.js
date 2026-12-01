// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Original schematic inspired by NVIDIA's public DSX POD container cutaway.
 * https://www.nvidia.com/en-us/data-center/products/dsx/pod/
 * Rack 01 is the reduced workshop model, not a DSX POD bill of materials. */
(()=>{
'use strict';
 function rackSVG(id,large=false){
  const workshop=id==='rack-1',p='overview-pod-metal-'+id+(large?'-detail':'');
  let s=`<svg viewBox="0 0 100 290" role="img" aria-label="${workshop?'Workshop rack: three host and BlueField pairs, management switch, NVLink switch tray and power shelf':'Illustrative gold rack with compute, fabric and power equipment'}"><defs><linearGradient id="${p}" x1="0" y1="0" x2=".12" y2="1"><stop stop-color="#91713f"/><stop offset=".15" stop-color="#eddeb6"/><stop offset=".4" stop-color="#b59860"/><stop offset=".66" stop-color="#e8d5a5"/><stop offset="1" stop-color="#947443"/></linearGradient><linearGradient id="${p}-frame"><stop stop-color="#7e6a48"/><stop offset=".12" stop-color="#d3bb86"/><stop offset=".22" stop-color="#282e29"/><stop offset=".82" stop-color="#282e29"/><stop offset=".93" stop-color="#b69d67"/><stop offset="1" stop-color="#63533b"/></linearGradient></defs><rect class="pod-selection" x="2" y="2" width="96" height="285" rx="4"/><path d="M89 9l7 5v266l-7-3z" fill="#202922" stroke="#6b6b51"/><rect x="6" y="7" width="84" height="275" rx="3" fill="url(#${p}-frame)" stroke="#a28c60" stroke-width="1.1"/><rect x="14" y="19" width="68" height="247" fill="#151e18" stroke="#777d64" stroke-width=".6"/>`;
  for(let i=0;i<21;i++)s+=`<rect x="9" y="${22+i*11.5}" width="2.5" height="3" fill="#b0b49d"/><rect x="85" y="${22+i*11.5}" width="2.5" height="3" fill="#b0b49d"/>`;
  function tray(y,h=7,kind='compute'){
   let t=`<rect x="17" y="${y}" width="62" height="${h}" rx=".7" fill="url(#${p})" stroke="#877047" stroke-width=".6"/><rect x="19" y="${y+1}" width="2" height="${h-2}" rx=".4" fill="#32392d"/><rect x="75" y="${y+1}" width="2" height="${h-2}" rx=".4" fill="#32392d"/>`;
   if(kind==='switch')for(let j=0;j<8;j++)t+=`<rect x="${24+j*5.6}" y="${y+h/2-1.3}" width="3.5" height="2.6" fill="#202e26"/>`;
   else if(kind==='power')for(let j=0;j<6;j++)t+=`<rect x="${23+j*8}" y="${y+2}" width="6" height="${h-4}" rx=".5" fill="#5b624a"/>`;
   else t+=`<path d="M25 ${y+2.5}H62m-37 2.3H62" stroke="#7b704e" stroke-width=".55"/><circle cx="70" cy="${y+h/2}" r="1" fill="#8aa94e"/>`;
   return t;
  }
  if(workshop){
   s+=tray(25,9,'switch')+tray(43,9,'switch');
   for(let i=0;i<3;i++){
    const y=88+i*48;s+=tray(y,23);
    s+=`<path d="M25 ${y+8}h28m-28 4h28m-28 4h28" stroke="#82734d" stroke-width=".7"/><rect x="58" y="${y+8}" width="12" height="9" rx="1" fill="#264934" stroke="#b3b78a" stroke-width=".5"/><path d="M60 ${y+11}h8m-8 3h8" stroke="#8d9a63" stroke-width=".6"/>`;
   }
   s+=tray(238,14,'power');
   s+='<rect x="22" y="62" width="52" height="8" fill="#395622"/><path d="M25 66h46" stroke="#a4d965" stroke-width="1"/>';
  }else{
   for(let i=0;i<8;i++)s+=tray(25+i*6,4.8,'switch');
   for(let i=0;i<18;i++)s+=tray(79+i*7.5,6.2);
   for(let i=0;i<7;i++)s+=tray(219+i*5.5,4.5,'power');
  }
  // Short gold jumper loops imply preintegrated cabling without drawing topology paths.
  for(let i=0;i<4;i++)s+=`<path d="M${23+i*14} 22q-4-13 2-12q8-1 5 12" fill="none" stroke="#b7aa4c" stroke-width="1.5"/>`;
  s+='<rect x="19" y="268" width="59" height="6" fill="#30382b"/><rect x="8" y="280" width="13" height="4" rx="1" fill="#333b31"/><rect x="75" y="280" width="13" height="4" rx="1" fill="#333b31"/>';
  for(const[x,y]of [[9,11],[87,11],[9,275],[87,275]])s+=`<circle cx="${x}" cy="${y}" r="1" fill="#d6c59b"/>`;
  return s+'</svg>';
 }
function mount(root){
 if(!root)return;
 const pod=root.querySelector('.overview-pod');
 pod.innerHTML=`<div class="pod-eyebrow">ONE POD. MANY RACKS. START WITH ONE.</div><div class="pod-enclosure" role="group" aria-label="DSX POD-inspired compute container. Rack 01 is expanded in the course hardware explorer. Other racks are illustrative context."><div class="pod-roof" aria-hidden="true"></div><div class="pod-endwall" aria-hidden="true"></div><div class="pod-fascia"><i class="pod-corner" aria-hidden="true"></i><strong>NVIDIA DSX POD</strong><span>CONTAINER CUTAWAY</span><i class="pod-corner" aria-hidden="true"></i></div><div class="pod-interior"><div class="pod-pipes" aria-hidden="true"></div><div class="pod-racks">${Array.from({length:8},(_,i)=>{const id='rack-'+(i+1),number=String(i+1).padStart(2,'0');return i===0?`<a class="pod-rack pod-rack-course" href="#rack?part=rack" aria-label="Explore Rack 01, the expanded three-host course rack" data-pod-course-rack>${rackSVG(id)}<span class="pod-rack-name">Rack ${number}</span></a>`:`<div class="pod-rack" aria-hidden="true">${rackSVG(id)}<span class="pod-rack-name">Rack ${number}</span></div>`;}).join('')}</div><div class="pod-aisle">SERVICE ACCESS · SIDE WALL CUT AWAY</div></div><div class="pod-base"><i class="pod-corner" aria-hidden="true"></i><i class="pod-corner" aria-hidden="true"></i></div></div><figcaption><strong>Rack 01, expanded</strong>3 hosts · 3 DPUs · 6 BMCs</figcaption><p class="pod-boundary"><a href="https://www.nvidia.com/en-us/data-center/products/dsx/pod/" target="_blank" rel="noopener noreferrer">DSX POD reference ↗</a> · schematic</p>`;
 const overlay=document.createElementNS('http://www.w3.org/2000/svg','svg');
 overlay.classList.add('pod-expansion-lines');overlay.setAttribute('aria-hidden','true');overlay.setAttribute('focusable','false');root.append(overlay);
 function connect(){
  if(!root.isConnected){observer.disconnect();return;}
  // Read the rendered SVG frame, not the card: the lines describe a magnification.
  const frame=root.querySelector('.hw-rack [data-rack-frame]'),mini=root.querySelector('[data-pod-course-rack] svg');
  if(!frame||!mini||getComputedStyle(overlay).display==='none'){overlay.replaceChildren();return;}
  const box=root.getBoundingClientRect(),a=frame.getBoundingClientRect(),b=mini.getBoundingClientRect();
  overlay.setAttribute('viewBox',`0 0 ${box.width} ${box.height}`);
  const x1=a.right-box.left,y1=a.top-box.top,y2=a.bottom-box.top,x2=b.left-box.left;
  overlay.innerHTML=`<line x1="${x1}" y1="${y1}" x2="${x2}" y2="${b.top-box.top}"/><line x1="${x1}" y1="${y2}" x2="${x2}" y2="${b.bottom-box.top}"/><circle cx="${x2}" cy="${b.top-box.top}" r="3"/><circle cx="${x2}" cy="${b.bottom-box.top}" r="3"/>`;
 }
 const observer=new ResizeObserver(connect);observer.observe(root);observer.observe(root.querySelector('.hw-rack'));observer.observe(pod);
 connect();
}
window.OverviewPod={mount};
})();
