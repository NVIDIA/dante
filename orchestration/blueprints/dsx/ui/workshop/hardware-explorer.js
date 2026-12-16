// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Approved DSX Simulation Lab rack illustration adapted for the local curriculum. */
(()=>{
'use strict';
let layer='all',materialSequence=0,materialId='hw-metal-0';
function link(lesson,label,shape){
 const host=label.match(/Host (\d+)/i)?.[1];
 let part=lesson==='rack'?'rack':lesson==='network'?'ethernet':lesson==='host'?'host':'dpu';
 if(/\b(?:P|Port)0\b/i.test(label))part='p0';else if(/\b(?:P|Port)1\b/i.test(label))part='p1';
 else if(/OOB|1GbE/i.test(label))part=/DPU|BlueField/i.test(label)?'dpu-oob':'host-oob';
 else if(/BMC/i.test(label))part=/DPU/i.test(label)?'dpu-bmc':'host-bmc';
 else if(/\bOS\b|SoC/i.test(label))part=/DPU/i.test(label)?'dpu-os':'host-os';
 const query=new URLSearchParams({part});if(host)query.set('host',host);
 return `<a href="#${lesson}?${query}" aria-label="${label}" class="hw-hotspot" data-hw-part="${part}"${host?` data-hw-host="${host}"`:''}>${shape}</a>`;
}
function rect(x,y,w,h,fill='var(--background)',stroke='var(--hw-edge)',radius=3,extra=''){return `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${radius}" fill="${fill}" stroke="${stroke}" ${extra}/>`;}
function text(x,y,value,cls='',anchor='start'){return `<text x="${x}" y="${y}" class="hw-label ${cls}" text-anchor="${anchor}">${value}</text>`;}
function line(x1,y1,x2,y2,color='var(--hw-edge)',width=1,extra=''){return `<line x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}" stroke="${color}" stroke-width="${width}" ${extra}/>`;}
// Fixed-size heads keep short connectors readable without filling their entire gap.
function arrow(x1,y1,x2,y2,color='var(--muted)',width=1.5){const angle=Math.atan2(y2-y1,x2-x1),backX=x2-7*Math.cos(angle),backY=y2-7*Math.sin(angle),sideX=3.5*Math.sin(angle),sideY=-3.5*Math.cos(angle);return `<g class="diagram-connector">${line(x1,y1,x2,y2,color,width)}<path d="M ${x2} ${y2} L ${backX+sideX} ${backY+sideY} L ${backX-sideX} ${backY-sideY} Z" fill="${color}"/></g>`;}
function circle(x,y,r,fill,stroke='none'){return `<circle cx="${x}" cy="${y}" r="${r}" fill="${fill}" stroke="${stroke}"/>`;}
function screw(x,y){return circle(x,y,3.5,'var(--hw-steel)','var(--hw-edge)')+line(x-2,y,x+2,y);}
function tint(kind,x,y,w,h){const color={bmc:'var(--hw-oob)',dpu:'var(--hw-data)',host:'var(--hw-pcie)'}[kind];return rect(x,y,w,h,color,'none',3,`opacity="${layer===kind?'.26':layer==='all'?'.12':'.025'}"`);}
function vents(x,y,w,h){let s='';for(let a=x;a<x+w;a+=7)for(let b=y;b<y+h;b+=7)s+=circle(a,b,1.2,'var(--hw-rail)');return s;}
function rj45(x,y,w=28,h=22,kind='bmc'){let s=rect(x,y,w,h,'var(--hw-steel)','var(--hw-edge)',1);s+=rect(x+3,y+3,w-6,h-7,'var(--hw-metal)','none',0);s+=rect(x+w*.3,y+h-6,w*.4,4,'var(--hw-metal)','none',0);for(let i=0;i<8;i++)s+=line(x+5+i*(w-10)/7,y+4,x+5+i*(w-10)/7,y+8,'var(--background)',.8);s+=tint(kind,x-2,y-2,w+4,h+4);return s;}
function qsfp(x,y,w=40,h=22){return rect(x,y,w,h,'var(--hw-steel)','var(--hw-edge)',1)+rect(x+4,y+5,w-8,h-10,'var(--hw-metal)','none',1)+line(x+6,y+h-4,x+w-6,y+h-4,'var(--background)',1)+tint('dpu',x-2,y-2,w+4,h+4);}
function chip(x,y,w,h,label,kind){const purpose=/BMC/.test(label)?(/DPU/.test(label)?'dpu-bmc':'host-bmc'):'';let s=purpose?`<g data-purpose-part="${purpose}">`:'';for(let i=5;i<w-3;i+=7)s+=line(x+i,y-4,x+i,y+h+4,'var(--hw-rail)',1);s+=rect(x,y,w,h,'var(--hw-face)');s+=tint(kind,x,y,w,h);if(w<72&&/ BMC$/.test(label)){s+=text(x+w/2,y+h/2-3,label.split(' ')[0],'','middle')+text(x+w/2,y+h/2+10,'BMC','','middle');}else s+=text(x+w/2,y+h/2+4,label,'','middle');return s+(purpose?'</g>':'');}
function svg(w,h,label){
 materialId='hw-metal-'+(++materialSequence);
 return `<svg viewBox="0 0 ${w} ${h}" role="img" aria-label="${label}" data-metal-finish="champagne-gold"><defs>
 <linearGradient id="${materialId}-gold" x1="0" y1="0" x2="0.18" y2="1"><stop offset="0" stop-color="#947544"/><stop offset=".08" stop-color="#ddc690"/><stop offset=".28" stop-color="#f0e3be"/><stop offset=".52" stop-color="#bfa16a"/><stop offset=".83" stop-color="#dfca97"/><stop offset="1" stop-color="#937342"/></linearGradient>
 <linearGradient id="${materialId}-frame" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#5a452b"/><stop offset=".04" stop-color="#c3a46c"/><stop offset=".10" stop-color="#403a2e"/><stop offset=".50" stop-color="#282b29"/><stop offset=".90" stop-color="#403a2e"/><stop offset=".96" stop-color="#c3a46c"/><stop offset="1" stop-color="#5a452b"/></linearGradient>
 <linearGradient id="${materialId}-silver" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#777b7a"/><stop offset=".3" stop-color="#e2e6df"/><stop offset=".6" stop-color="#b6bcb7"/><stop offset="1" stop-color="#737b77"/></linearGradient>
 <pattern id="${materialId}-grain" patternUnits="userSpaceOnUse" width="8" height="4"><path d="M0 .5H8 M0 2.5H5" stroke="#fff6d6" stroke-width=".45" opacity=".20"/><path d="M2 1.5H8" stroke="#503918" stroke-width=".35" opacity=".13"/></pattern>
 </defs>`;
}
function chassis(x,y,w,h,radius=3,extra=''){
 let out=rect(x,y,w,h,`url(#${materialId}-gold)`,'#705736',radius,`class="hw-chassis-face" stroke-width="1.5" ${extra}`);
 out+=rect(x+1,y+1,w-2,h-2,`url(#${materialId}-grain)`,'none',radius,'pointer-events="none"');
 out+=line(x+4,y+1.5,x+w-4,y+1.5,'#fff5cf',.8,'pointer-events="none" opacity=".85"')+line(x+4,y+h-1.5,x+w-4,y+h-1.5,'#665032',.9,'pointer-events="none"');
 if(w>160&&h>=50){out+=rect(x+4,y+12,4,22,'#403b30','#d8c292',1,'pointer-events="none"')+rect(x+w-8,y+12,4,22,'#403b30','#d8c292',1,'pointer-events="none"');}
 return out;
}
function frame(x,y,w,h,extra=''){
 return rect(x,y,w,h,`url(#${materialId}-frame)`,'#58462e',5,`class="hw-rack-frame" stroke-width="2" ${extra}`)+rect(x+2,y+2,w-4,h-4,'none','#d6bb81',4,'stroke-width=".7" pointer-events="none"');
}
function steel(x,y,w,h,radius=2){return rect(x,y,w,h,`url(#${materialId}-silver)`,'#626b66',radius);}
// Shared opened-chassis geometry. A caller can keep its existing step selections.
function componentLink(part,label,shape,hostNumber){
 const lesson=part==='services'?'setup':part==='nvlink'?'switch':part==='shelf'?'power':['dpu','dpu-os','dpu-bmc','dpu-oob'].includes(part)?'dpu':['p0','p1'].includes(part)?'network':part==='ethernet'?'network':part==='rack'?'rack':'host';
 const query=new URLSearchParams({part});if(hostNumber)query.set('host',hostNumber);
 return `<a href="#${lesson}?${query}" aria-label="${label}" class="hw-hotspot" data-hw-part="${part}"${hostNumber?` data-hw-host="${hostNumber}"`:''}>${shape}</a>`;
}
function hostPanels(x,w){
 const ix=x+9,gap=7,left=(w-18-gap)*.46,right=w-18-gap-left,dx=ix+left+gap;
 return {ix,left,right,dx};
}
function hostUnit(x,y,w,n,focus=componentLink){
 const {ix,left,right,dx}=hostPanels(x,w),h=184;
 const pick=(part,label,shape)=>focus(part,label,shape,String(n));
 let out=pick('host',`Explore Host ${n} chassis`,chassis(x,y,w,h,3,'data-host-chassis'));
 out+=screw(x+5,y+6)+screw(x+w-5,y+6)+screw(x+5,y+h-6)+screw(x+w-5,y+h-6);
 out+=pick('host',`Explore Host ${n}`,text(ix+2,y+18,`HOST ${n} ↗`,'on-gold'));
 out+=rect(ix,y+29,left,91,'var(--background)','var(--hw-edge)',2);
 out+=pick('host-bmc',`Explore Host ${n} BMC`,rect(ix+6,y+38,left-12,24,'var(--hw-face)')+text(ix+left/2,y+54,'Host BMC','hw-unit-label','middle'));
 out+=pick('host-os',`Explore Host ${n} OS`,text(ix+left/2,y+79,'ARM64 Linux','hw-unit-label','middle')+text(ix+left/2,y+93,'Host OS','hw-unit-label','middle'));
 out+=pick('host-oob',`Explore Host ${n} Out Of Band (OOB) management port`,rj45(ix+left/2-28,y+101,22,15)+text(ix+left/2+1,y+113,'OOB','hw-unit-label'));
 out+=pick('dpu',`Explore Host ${n} BlueField card`,rect(dx,y+29,right,91,'var(--hw-board)'));
 out+=pick('dpu',`Explore Host ${n} BlueField DPU`,text(dx+right/2,y+44,'BlueField (1 of 2)','hw-unit-label','middle'));
 out+=pick('dpu-os',`Explore Host ${n} DPU OS`,text(dx+right/2,y+58,'DPU OS','hw-unit-label secondary','middle'));
 out+=pick('dpu-bmc',`Explore Host ${n} DPU BMC`,rect(dx+5,y+65,right-10,21,'var(--hw-face)')+text(dx+right/2,y+79,'DPU BMC','hw-unit-label','middle'));
 const centers=[dx+right/6,dx+right/2,dx+right*5/6];
 for(let i=0;i<3;i++){const part=['dpu-oob','p0','p1'][i],label=['OOB','Port0','Port1'][i],shape=(i?qsfp:rj45)(centers[i]-9,y+92,18,13)+text(centers[i],y+116,label,'hw-unit-port','middle');out+=pick(part,`Explore Host ${n} ${i?'BlueField '+label+' data port':'DPU Out Of Band (OOB) management port'}`,shape);}
 out+=pick('host-connectx',`Explore Host ${n} ConnectX NIC`,rect(ix,y+130,left,43,'var(--hw-face)')+text(ix+left/2,y+146,'ConnectX NIC','hw-unit-label','middle')+qsfp(ix+left/2-31,y+152,19,13)+text(ix+left/2-6,y+163,'Fabric','hw-unit-port'));
 out+=pick('host-gpu',`Explore Host ${n} GPUs and rear NVLink connection`,rect(dx,y+130,right,43,'var(--hw-face)')+text(dx+right/2,y+146,'GPUs','hw-unit-label','middle')+text(dx+right/2,y+165,'NVLink · rear','hw-unit-port hw-nvlink-label','middle'));
 out+=rect(x+w-3,y+151,6,12,'var(--hw-steel)','var(--hw-edge)',1,'data-gpu-rear');
 return out;
}
// Keep the course rack front compact. The hardware dialog retains its port-level drawing.
function rack(w,{focus=componentLink,wrapHost=(n,shape)=>shape}={}){
 const x=16,width=w-2*x,gap=6,row=42,hostH=88,top=32;
 const hostsY=top+2*(row+gap),nvY=hostsY+window.NVL72.hosts.length*(hostH+gap),powerY=nvY+row+gap,height=powerY+row+15;
 let out=svg(w,height,'NVL72 workshop rack with 18 dual-DPU compute trays, six Ethernet switches, nine NVLink trays and eight power shelves.');
 const id=materialId+'-front';
 out+=`<defs><linearGradient id="${id}-tray" x1="0" y1="0" x2="1" y2=".4"><stop stop-color="var(--lr-tray-start)"/><stop offset=".44" stop-color="var(--lr-tray-center)"/><stop offset="1" stop-color="var(--lr-tray-end)"/></linearGradient><pattern id="${id}-rail" width="8" height="8" patternUnits="userSpaceOnUse"><rect width="8" height="8" fill="#262b27"/><rect width="8" height="5" fill="#42453f"/></pattern></defs><g class="course-rack-front">`;
 out+=rect(2,2,w-4,height-4,`url(#${id}-rail)`,'#554e40',5,'data-rack-frame stroke-width="3"');
 out+=focus('rack','Explore rack topology',rect(x,5,width,22,'#262c27','none',1)+text(w/2,20,'NVL72 · RACK 1','on-metal','middle'));
 function face(y,h,attr=''){
  return rect(x,y,width,h,`url(#${id}-tray)`,'#8a7958',2,attr)+circle(x+6,y+8,2,'#625d4c')+circle(x+width-6,y+8,2,'#625d4c');
 }
 function tray(part,title,y,label,attr=''){
  let ports='';
  for(let i=0;i<10;i++)ports+=rect(x+12+i*9,y+26,7,6,'#38483e','none',0);
  return focus(part,label,face(y,row,attr)+text(x+12,y+18,title,'on-gold hw-unit-label')+ports);
 }
 out+=tray('ethernet','6 Ethernet switches',top,'Explore ToR Ethernet networking');
 out+=tray('services','DSX OS Services · Ethernet NIC',top+row+gap,'DSX OS Services and management Ethernet NIC','data-management-host');
 const cells=[['host-os','Host OS','OS'],['dpu','2 BlueFields','BlueField DPUs'],['host-connectx','ConnectX NIC','ConnectX NIC'],['host-gpu','GPU · NVLink','GPUs and rear NVLink connection']];
 for(let n=1;n<=window.NVL72.hosts.length;n++){
  const y=hostsY+(n-1)*(hostH+gap),cellW=(width-28)/2;
  let host=face(y,hostH,'data-host-chassis')+focus('host',`Explore Host ${n}`,text(x+12,y+18,'Workshop host '+n,'on-gold hw-unit-label'),String(n));
  cells.forEach(([part,title,label],i)=>{
   const cx=x+12+(i%2)*(cellW+4),cy=y+25+Math.floor(i/2)*27;
   host+=focus(part,`Explore Host ${n} ${label}`,rect(cx,cy,cellW,23,'var(--lr-chip)','#a29d81',2)+text(cx+cellW/2,cy+15,title,'on-gold hw-unit-label','middle'),String(n));
  });
  out+=wrapHost(n,host,y);
 }
 out+=tray('nvlink','9 NVLink switch trays',nvY,'Explore NVLink switch tray');
 out+=tray('shelf','8 power shelves',powerY,'Explore rack power shelf');
 return out+'</g></svg>';
}
function detailedRack(w,options={}){
 const focus=options.focus||componentLink,hx=30,hw=w-78,top=options.managementHost?169:94,hostH=184,gap=11,nvY=top+hostH+gap,powerY=nvY+68,height=powerY+63,busX=w-31;
 let out=svg(w,height,('Detail of NVL72 compute tray '+options.host)+', each compute host with a host BMC, BlueField DPU, DPU BMC, separate ConnectX NIC and GPU rear NVLink connection. A separate NVLink switch tray contains its own BMC. Components depend on the selected hardware profile.').replace('data-metal-finish="champagne-gold"','data-metal-finish="champagne-gold" data-hardware-style="rack-v2"');
 out+=focus('rack','Explore rack topology',frame(5,8,w-10,height-17,'data-rack-frame')+text(w/2,25,'RACK 1 ↗','on-metal','middle'));
 out+=rect(19,32,w-38,height-59,'var(--background)','var(--hw-edge)',1)+rect(19,32,9,height-59,'var(--hw-rail)','var(--hw-edge)',1)+rect(w-28,32,9,height-59,'var(--hw-rail)','var(--hw-edge)',1);
 for(let y=40;y<height-32;y+=12)out+=rect(21,y,4,6,'var(--hw-metal)','none',0)+rect(w-25,y,4,6,'var(--hw-metal)','none',0);
 if(options.managementHost){
  const {ix,left,right,dx}=hostPanels(hx,hw),hostY=102,hostHeight=56;
  const portStep=(hw-12)/6,portWidth=Math.min(17,portStep-4);
  let tor=chassis(hx,42,hw,49,2)+text(hx+9,56,'Ethernet switches × 6','on-gold hw-unit-label');
  let management=chassis(hx,hostY,hw,hostHeight,3,'data-management-host');
  for(const x of [hx+5,hx+hw-5]){
   management+=screw(x,hostY+6)+screw(x,hostY+hostHeight-6);
  }
  management+=rect(ix,hostY+6,left,44,'var(--background)')+rect(dx,hostY+6,right,44,'var(--hw-board)');
  management+=text(ix+left/2,hostY+32,'DSX OS Services','hw-unit-label','middle');
  management+=rj45(dx+right/2-9,hostY+12,18,12)+text(dx+right/2,hostY+41,'Ethernet NIC','hw-unit-label','middle');
  window.NVL72.ethernet.forEach((_,index)=>{
   const x=hx+6+(index+.5)*portStep;
   tor+=rj45(x-portWidth/2,74,portWidth,12);
  });
  out+=focus('ethernet','Explore ToR Ethernet networking',tor);
  out+=focus('services','DSX OS Services and management Ethernet NIC',management);
 }else{
  let tor=chassis(hx,42,hw,41,2)+text(hx+9,57,'ToR · Ethernet (profile)','on-gold hw-unit-label');
  const count=Math.max(3,Math.floor((hw-22)/24));
  for(let i=0;i<count;i++)tor+=rj45(hx+10+i*24,65,17,12);
  out+=focus('ethernet','Explore ToR Ethernet networking',tor);
 }
 out+=hostUnit(hx,top,hw,options.host,focus);
 let nvShape=chassis(hx,nvY,hw,55,2)+text(hx+9,nvY+18,'NVLink switch tray','on-gold hw-unit-label');
 for(let i=0;i<Math.max(3,Math.floor((hw-96)/12));i++)nvShape+=rect(hx+10+i*12,nvY+29,7,3,'#6c694c','none',0)+rect(hx+10+i*12,nvY+35,7,3,'#6c694c','none',0);
 nvShape+=rect(hx+hw-69,nvY+12,58,32,'var(--hw-face)')+text(hx+hw-40,nvY+26,'Switch','hw-unit-port','middle')+text(hx+hw-40,nvY+39,'BMC','hw-unit-port','middle');
 out+=focus('nvlink','Explore NVLink switch tray',nvShape)+rect(hx+hw-3,nvY+28,6,12,'var(--hw-steel)','var(--hw-edge)',1,'data-nvlink-rear');
 out+='<g class="hw-nvlink-backplane" aria-label="Schematic rear NVLink backplane">';
 out+=line(busX,top+157,busX,nvY+34,'var(--hw-nvlink)',1.5);
 out+=line(hx+hw+3,top+157,busX,top+157,'var(--hw-nvlink)',1.5)+circle(busX,top+157,2.5,'var(--hw-nvlink)');
 out+=line(hx+hw+3,nvY+34,busX,nvY+34,'var(--hw-nvlink)',1.5)+circle(busX,nvY+34,2.5,'var(--hw-nvlink)')+'</g>';
 out+=focus('shelf','Explore rack power shelf',chassis(hx,powerY,hw,31,2)+text(hx+9,powerY+19,'Power shelf · DC busbar','on-gold hw-unit-label'));
 out+=rect(0,height-13,22,9,'var(--hw-metal)','var(--hw-edge)',1)+rect(w-22,height-13,22,9,'var(--hw-metal)','var(--hw-edge)',1);
 return out+'</svg>';
}
function board(w,compact=false){
 const scale=(w-20)/620,X=v=>10+v*scale,Y=v=>34+v*scale,S=v=>v*scale;
 const cardEnd=Y(392),cardHeight=cardEnd+73;
 let out=svg(w,compact?cardHeight:cardHeight+335,'Photo-inspired BlueField card: black circuit board, management RJ45 above two silver data-port cages, separate DPU SoC and BMC callouts, and a notched gold PCIe edge.');
 out+=text(w/2,17,'BlueField · component view','','middle');
 out+='<g class="bf-card" data-card-rendering="detailed">';
 const R=(x,y,width,height,fill='#20292c',stroke='#657173',radius=1,extra='')=>rect(X(x),Y(y),S(width),S(height),fill,stroke,radius,extra);
 const L=(x1,y1,x2,y2,color='#697477',width=.65,extra='')=>line(X(x1),Y(y1),X(x2),Y(y2),color,width,extra);
 const C=(x,y,r,fill,stroke='none')=>circle(X(x),Y(y),S(r),fill,stroke);
 const B=(x,y,width,height)=>steel(X(x),Y(y),S(width),S(height),1);
 const outline=[[34,12],[604,12],[604,320],[484,320],[484,349],[474,349],[474,363],[190,363],[190,347],[151,347],[151,363],[126,363],[126,347],[34,347]];
 out+=`<path d="${outline.map(([x,y],i)=>(i?'L':'M')+X(x)+' '+Y(y)).join(' ')} Z" fill="#20292c" stroke="#75817a" stroke-width="1.5" data-card-body/>`;
 // Fine solder traces and passive components provide board detail without extra callouts.
 for(let i=0;i<12;i++){
  const y=29+i*25;out+=L(50,y,586,y,'#60736c',.45,'opacity=".34"');
  for(let j=0;j<7;j++){const x=485+j*15;if(x<590){out+=R(x,y,8,4,'#b4beb2','#64706b',.3);out+=L(x+2,y-2,x+2,y+6,'#d4d6ba',.5);}}
 }
 for(let i=0;i<10;i++){const x=250+i*20;out+=L(x,100,x,336,'#526860',.45,'opacity=".30"');}
 // Memory packages and power components around the main processor.
 for(const [x,y,width,height]of [[250,25,96,73],[365,28,36,70],[411,31,32,64],[251,113,34,48],[292,111,34,48],[334,113,34,30],[374,114,34,29],[415,113,34,29],[456,114,35,48],[500,116,34,48],[250,172,32,48],[289,173,32,48],[249,230,32,48],[289,231,32,48],[458,177,33,52],[497,177,33,52],[249,291,40,42],[362,312,45,38]]){
  out+=R(x,y,width,height,'#172023','#626d70',1);out+=L(x+3,y+3,x+width-3,y+3,'#475458',.8);
  for(let pin=4;pin<width-3;pin+=7)out+=L(x+pin,y-2,x+pin,y,'#b9bea6',.55)+L(x+pin,y+height,x+pin,y+height+2,'#b9bea6',.55);
 }
 for(const [x,y]of [[76,43],[150,36],[238,72],[468,65],[252,319],[442,330],[58,338]]){
  out+=C(x,y,12,'#b8a05c','#e8d69d')+C(x,y,7,'#e1d9ae','#9d8d56')+C(x,y,3,'#6f7770');
 }
 for(let i=0;i<5;i++)out+=C(551,29+i*17,5,'#d5ded2','#a2aca4')+L(558,29+i*17,581,29+i*17,'#b4bdb3',1.1);
 out+=R(581,26,36,45,'#202a30','#647074',2)+R(593,29,18,29,'#364248','#1c2529',1);
 out+=R(577,115,27,43,'#e1e1ce','#9ba297',1);
 for(let i=0;i<6;i++)out+=L(581+i*3,119,581+i*3,153,'#8d968b',.6);
 out+=R(493,328,103,12,'#dedfcd','#9ca69a',1);
 for(let i=0;i<22;i++)out+=L(497+i*4,330,497+i*4,338,'#69756a',.5);
 // The BMC location is a teaching callout, not identification of a chip in the photo.
 let bmc=R(143,91,80,63,'#151e22','#93a099',2,'class="bf-surface"');
 for(let i=5;i<77;i+=7)bmc+=L(143+i,88,143+i,91,'#b7c2ae',.8)+L(143+i,154,143+i,157,'#b7c2ae',.8);
 bmc+=text(X(183),Y(133),'BMC','bf-on-board','middle');
 out+=link('dpu','Explore BlueField DPU BMC',bmc);
 // Large silver processor package, separated from the management controller.
 let soc=R(329,169,132,135,'#b8bdb8','#88958e',2,'data-dpu-soc class="bf-surface"');
 soc+='<g class="bf-decoration">'+B(334,174,122,125)+R(340,181,110,111,'#dce0da','#9ca7a0',1);
 soc+=text(X(395),Y(219),'NVIDIA','bf-package-label bf-maker','middle')+text(X(395),Y(250),'DPU SoC','bf-package-label','middle')+'</g>';
 out+=link('dpu','Explore BlueField DPU SoC',soc);
 // Bracket and RJ45 management jack: silver housing, dark socket, copper contacts.
 out+=B(7,53,25,292)+R(10,55,19,6,'#c6cbc5','#69716f',.6)+R(11,336,18,6,'#c6cbc5','#69716f',.6);
 let management=B(0,70,93,58).replace('<rect','<rect class="bf-surface"')+'<g class="bf-decoration">'+R(1,80,20,38,'#313b3d','#8d9691',1)+R(5,84,11,26,'#101c20','none',.5);
 for(let i=0;i<8;i++)management+=L(5+i*1.4,84,5+i*1.4,91,'#d6bb78',.8);
 management+=L(26,75,85,75,'#f0f3e9',1)+R(73,105,13,13,'#a4ada7','#78847a',.7);
 out+=link('dpu','Explore BlueField DPU Out Of Band (OOB) port',management+'</g>');
 function cage(y,label){
  let shape=B(0,y,222,74).replace('<rect','<rect class="bf-surface"')+'<g class="bf-decoration">'+R(2,y+5,25,64,'#6d797b','#bfc8c0',1)+R(5,y+10,14,53,'#182429','#81918c',1);
  shape+=R(31,y+5,183,64,'#b1b9b6','#697571',1);
  for(let fin=0;fin<14;fin++)shape+=L(35,y+8+fin*4,211,y+8+fin*4,'#e5eae5',.75)+L(35,y+10+fin*4,211,y+10+fin*4,'#7b8783',.65);
  for(const x of [66,113,164])shape+=R(x,y+3,7,68,'#c3cbc5','#6c7774',.5);
  shape+=R(86,y+24,72,26,'#dbe0d9','#7d8983',1)+text(X(122),Y(y+43),label,'bf-package-label bf-port-label','middle');
  return shape+'</g>';
 }
 out+=link('network','Explore BlueField Port0 data port',cage(183,'Port0'));
 out+=link('network','Explore BlueField Port1 data port',cage(266,'Port1'));
 // Two finger banks and their key notch make the PCIe edge recognizable.
 out+='<g data-card-pcie>';
 for(const [x,width]of [[190,40],[239,235]]){
  out+=R(x,354,width,33,'#c6a33f','#8b722e',.3);
  for(let finger=3;finger<width-2;finger+=5.5)out+=R(x+finger,359,3.2,25,'#edcf70','#a38530',.2);
 }
 out+='</g></g>';
 out+=text(w/2,cardEnd+18,'PCIe x16 edge → host motherboard','','middle');
 out+=text(w/2,cardEnd+39,'Photo-inspired outline','secondary','middle');
 out+=text(w/2,cardEnd+56,'Component positions are schematic','secondary','middle');
 if(compact)return out+'</svg>';
 const py=cardHeight+25;
 out+=text(8,py,'Physical ports — separated by purpose');
 out+=rect(8,py+18,w-16,101,'var(--hw-face)','var(--hw-edge)',2,'stroke-width="1.5"');
 out+=link('dpu','Explore BlueField 1GbE Out Of Band (OOB) management',rj45(20,py+34,40,32));out+=text(76,py+45,'RJ45 · 1GbE');out+=text(76,py+65,'Out Of Band (OOB)');out+=text(20,py+100,'Shared connector; separate BMC / OS IPs','secondary');
 const dy=py+137;out+=rect(8,dy,w-16,103,'var(--hw-face)','var(--hw-edge)',2,'stroke-width="1.5"');
 out+=link('network','Explore BlueField Port0 QSFP112 data port',qsfp(20,dy+16,45,27));out+=link('network','Explore BlueField Port1 QSFP112 data port',qsfp(20,dy+58,45,27));out+=text(80,dy+27,'Port0 / Port1 · QSFP112');out+=text(80,dy+49,'Network data plane');out+=text(80,dy+78,'B3220 reference: 2 × 200GbE','secondary');
 out+=text(8,dy+131,'Host OOB ≠ DPU OOB ≠ data ports','secondary');out+=text(8,dy+154,'Port speed follows the actual SKU','secondary');
 return out+'</svg>';
}

function mount(container){
 if(!container)return;
 container.classList.add('hardware-explorer');
 const detailScope=window.HardwareNumbers.scope('hardware',['rack','ethernet','host','host-bmc','host-os','host-oob','dpu','dpu-os','dpu-bmc','dpu-oob','p0','p1','pcie','host-connectx','host-gpu','nvlink','shelf']);
 container.innerHTML=`<div class="hw-heading"><small>EXPLORE THE HARDWARE</small><a href="#setup?part=site" class="hw-site">Site 1 ↗</a></div><div class="hw-rack"></div><p class="hw-hint">Select a host, BMC, BlueField card or port to open its step.</p><button type="button" class="hw-expand">Inspect BlueField interfaces ↗</button><p class="hw-caption">1 management host · 18 compute trays · 36 BlueField DPUs<br>OOB = Out Of Band management<br>NVL72 workshop equipment</p>${window.ComponentReference.bmcPrimer()}<dialog class="hw-dialog" aria-label="DSX Simulation Lab hardware explorer"><div class="hw-dialog-heading"><h2>DSX Simulation Lab hardware explorer</h2><button type="button" class="hw-close" aria-label="Close hardware explorer">Close ×</button></div><div class="hw-detail-grid"><section><h3>NVL72 compute tray</h3><label>Compute tray <select data-detail-tray>${window.NVL72.hosts.map((tray,index)=>`<option value="${index+1}">${tray.name}</option>`).join('')}</select></label><div class="hw-detail-rack"></div></section><section><h3>BlueField card and physical interfaces</h3><div class="hw-detail-card"></div></section></div>${window.HardwareNumbers.legend(detailScope)}<p class="hw-caption">Representative B3220 interfaces; schematic placement, not a verified DSX Simulation Lab hardware SKU.</p></dialog>`;
 const drawRack=(el)=>{
  const width=Math.round(el.getBoundingClientRect().width);if(width<=0)return;
  const detail=el.closest('dialog');
  el.innerHTML=detail?detailedRack(Math.max(320,width),{managementHost:true,host:Number(detail.querySelector('[data-detail-tray]').value)}):rack(Math.max(320,width));
  if(detail){window.HardwareNumbers.annotate(el.querySelector('svg'),'hardware',{scope:detailScope});const guide=detail.querySelector('.hardware-number-key');if(guide){guide.outerHTML=window.HardwareNumbers.legend(detailScope);window.HardwareNumbers.correlate(detail.querySelector('.hardware-number-key'),el.querySelector('svg'));}}
 };
 const hero=container.querySelector('.hw-rack');
 drawRack(hero);
 const observer=new ResizeObserver(()=>{if(!container.isConnected){observer.disconnect();return;}drawRack(hero);});observer.observe(hero);
 const dialog=container.querySelector('dialog');
 container.querySelector('.hw-expand').onclick=()=>{dialog.showModal();drawRack(container.querySelector('.hw-detail-rack'));const card=container.querySelector('.hw-detail-card');card.innerHTML=board(Math.round(card.getBoundingClientRect().width));window.HardwareNumbers.annotate(card.querySelector('svg'),'hardware',{scope:detailScope});const guide=dialog.querySelector('.hardware-number-key');guide.outerHTML=window.HardwareNumbers.legend(detailScope);const combined=document.createElement('div');for(const svg of dialog.querySelectorAll('svg'))combined.append(svg.cloneNode(true));window.HardwareNumbers.correlate(dialog.querySelector('.hardware-number-key'),combined);};
 dialog.querySelector('[data-detail-tray]').onchange=()=>drawRack(dialog.querySelector('.hw-detail-rack'));
 container.querySelector('.hw-close').onclick=()=>dialog.close();
 dialog.addEventListener('click',event=>{if(event.target.closest('a[href^="#"]'))dialog.close();});
}
window.HardwareExplorer={mount,draw:{rack,hostUnit,componentLink,board,chassis,frame,steel,rect,text,line,arrow,circle,screw,tint,vents,rj45,qsfp,chip,svg,link}};
})();
