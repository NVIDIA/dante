// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Original schematic inspired by NVIDIA's public DSX POD container cutaway.
 * https://www.nvidia.com/en-us/data-center/products/dsx/pod/
 */
(()=>{
'use strict';
 function rackSVG(id){
  const p='overview-pod-metal-'+id;
  let s=`<svg viewBox="0 0 100 290" role="img" aria-label="Illustrative gold rack with compute, fabric and power equipment"><defs><linearGradient id="${p}" x1="0" y1="0" x2=".12" y2="1"><stop stop-color="#91713f"/><stop offset=".15" stop-color="#eddeb6"/><stop offset=".4" stop-color="#b59860"/><stop offset=".66" stop-color="#e8d5a5"/><stop offset="1" stop-color="#947443"/></linearGradient><linearGradient id="${p}-frame"><stop stop-color="#7e6a48"/><stop offset=".12" stop-color="#d3bb86"/><stop offset=".22" stop-color="#282e29"/><stop offset=".82" stop-color="#282e29"/><stop offset=".93" stop-color="#b69d67"/><stop offset="1" stop-color="#63533b"/></linearGradient></defs><path d="M89 9l7 5v266l-7-3z" fill="#202922" stroke="#6b6b51"/><rect x="6" y="7" width="84" height="275" rx="3" fill="url(#${p}-frame)" stroke="#a28c60" stroke-width="1.1"/><rect x="14" y="19" width="68" height="247" fill="#151e18" stroke="#777d64" stroke-width=".6"/>`;
  for(let i=0;i<21;i++)s+=`<rect x="9" y="${22+i*11.5}" width="2.5" height="3" fill="#b0b49d"/><rect x="85" y="${22+i*11.5}" width="2.5" height="3" fill="#b0b49d"/>`;
  function tray(y,h=7,kind='compute'){
   let t=`<rect x="17" y="${y}" width="62" height="${h}" rx=".7" fill="url(#${p})" stroke="#877047" stroke-width=".6"/><rect x="19" y="${y+1}" width="2" height="${h-2}" rx=".4" fill="#32392d"/><rect x="75" y="${y+1}" width="2" height="${h-2}" rx=".4" fill="#32392d"/>`;
   if(kind==='switch')for(let j=0;j<8;j++)t+=`<rect x="${24+j*5.6}" y="${y+h/2-1.3}" width="3.5" height="2.6" fill="#202e26"/>`;
   else if(kind==='power')for(let j=0;j<6;j++)t+=`<rect x="${23+j*8}" y="${y+2}" width="6" height="${h-4}" rx=".5" fill="#5b624a"/>`;
   else t+=`<path d="M25 ${y+2.5}H62m-37 2.3H62" stroke="#7b704e" stroke-width=".55"/><circle cx="70" cy="${y+h/2}" r="1" fill="#8aa94e"/>`;
   return t;
  }
   for(let i=0;i<9;i++)s+=tray(25+i*6,4.8,'switch');
   for(let i=0;i<18;i++)s+=tray(79+i*7.5,6.2);
   for(let i=0;i<8;i++)s+=tray(219+i*5.5,4.5,'power');
  // Short gold jumper loops imply preintegrated cabling without drawing topology paths.
  for(let i=0;i<4;i++)s+=`<path d="M${23+i*14} 22q-4-13 2-12q8-1 5 12" fill="none" stroke="#b7aa4c" stroke-width="1.5"/>`;
  s+='<rect x="19" y="268" width="59" height="6" fill="#30382b"/><rect x="8" y="280" width="13" height="4" rx="1" fill="#333b31"/><rect x="75" y="280" width="13" height="4" rx="1" fill="#333b31"/>';
  for(const[x,y]of [[9,11],[87,11],[9,275],[87,275]])s+=`<circle cx="${x}" cy="${y}" r="1" fill="#d6c59b"/>`;
  return s+'</svg>';
 }
function mount(root){
 if(!root)return;
 const pod=root.querySelector('.overview-pod');
 const racks=Array.from({length:8},(_,i)=>{
  const number=String(i+1).padStart(2,'0');
  return `<div class="pod-rack">${rackSVG('rack-'+(i+1))}<span class="pod-rack-name">Rack ${number}</span></div>`;
 }).join('');
 pod.innerHTML=`<div class="pod-enclosure" role="img" aria-label="NVIDIA DSX Pod with eight matching racks">
   <div class="pod-roof"></div><div class="pod-endwall"></div>
   <div class="pod-fascia"><i class="pod-corner"></i><strong>NVIDIA DSX POD</strong><i class="pod-corner"></i></div>
   <div class="pod-interior"><div class="pod-pipes"></div><div class="pod-racks">${racks}</div><div class="pod-aisle"></div></div>
   <div class="pod-base"><i class="pod-corner"></i><i class="pod-corner"></i></div>
  </div>`;

 // Map the right edge of the chassis in the 724 × 964 illustration to the
 // first rack's front frame in its 100 × 290 SVG viewBox.
 const image=root.querySelector('.overview-rack img');
 const miniature=pod.querySelector('.pod-rack svg');
 root.insertAdjacentHTML('beforeend','<svg class="pod-expansion-lines" aria-hidden="true" focusable="false"><line/><line/></svg>');
 const overlay=root.lastElementChild;
 const [top,bottom]=overlay.children;
 function align(){
  if(!root.isConnected){observer.disconnect();return;}
  if(!overlay.getClientRects().length)return;
  const bounds=overlay.getBoundingClientRect(),rack=image.getBoundingClientRect(),mini=miniature.getBoundingClientRect();
  for(const [line,miniY,rackY] of [[top,7,242],[bottom,282,934]]){
   line.setAttribute('x1',mini.left-bounds.left+mini.width*6/100);
   line.setAttribute('y1',mini.top-bounds.top+mini.height*miniY/290);
   line.setAttribute('x2',rack.left-bounds.left+rack.width*692/724);
   line.setAttribute('y2',rack.top-bounds.top+rack.height*rackY/964);
  }
 }
 const observer=new ResizeObserver(align);
 for(const element of [root,image,miniature,pod])observer.observe(element);
 align();
}
window.OverviewPod={mount};
})();
