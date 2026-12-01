# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Print-safe vector diagrams with the workshop's gold hardware treatment."""
import html
from reportlab.platypus import Flowable
from reportlab.lib.colors import HexColor

NAVY='#10213c'; INK='#24394d'; GOLD='#dfcca1'; EDGE='#635033'

class Day2Diagram(Flowable):
 def __init__(self,kind,width):
  Flowable.__init__(self);self.kind=kind;self.width=width;self.height=300 if kind=='day2-rack' else 264;self.ops=[];self.build()
 def rect(self,x,y,w,h,fill,stroke=EDGE,r=4):self.ops.append(('rect',(x,y,w,h,fill,stroke,r)))
 def text(self,x,y,text,size=11,bold=False,col=INK,anchor='start'):self.ops.append(('text',(x,y,text,size,bold,col,anchor)))
 def line(self,x1,y1,x2,y2,col='#176aae'):self.ops.append(('line',(x1,y1,x2,y2,col)))
 def box(self,x,y,w,h,title,sub='',fill='#f0f5f9',stroke='#476076'):
  self.rect(x,y,w,h,fill,stroke);self.text(x+w/2,y+18,title,12,True,NAVY,'middle')
  if sub:self.text(x+w/2,y+35,sub,10,False,INK,'middle')
 def rack(self,x,y,w,h):
  self.rect(x,y,w,h,'#292d2a',EDGE,6);self.rect(x+10,y+11,w-20,h-22,'#faf9f4',EDGE,0)
  for rx in [x+5,x+w-5]:
   for ry in range(int(y+18),int(y+h-9),13):self.rect(rx-1,ry,2,2,'#e5d3ab','#e5d3ab',0)
  self.box(x+17,y+19,w-34,35,'Ethernet ToR','',GOLD,EDGE)
  for i in range(3):
   hy=y+68+i*52;self.rect(x+17,hy,w-34,44,GOLD,EDGE,2)
   for gy in [hy+3,hy+6,hy+38]:self.line(x+20,gy,x+w-20,gy,'#f1e6c9')
   self.text(x+24,hy+17,f'Host {i+1}',10,True,NAVY)
   self.rect(x+w-75,hy+7,49,28,'#253c2d','#17291e',1)
   self.rect(x+w-69,hy+12,9,16,'#c0c7bb','#a3ad9f',0)
   self.text(x+w-39,hy+24,'DPU',8,True,'#ffffff','middle')
   self.text(x+24,hy+33,'2 BMCs',8,False,NAVY)
  self.text(x+w/2,y+h-12,'3 existing host/DPU pairs',9,True,NAVY,'middle')
 def build(self):
  w=self.width
  if self.kind=='day2-rack':
   self.text(0,15,'KEEP THE RACK; EXTEND ITS REACHABILITY',10,True,'#568700')
   self.rack(0,30,205,254)
   for y,title,sub in [(39,'DSX Services','Existing control plane + service VIPs'),(128,'Out Of Band gateway','External relay + management routes'),(217,'External fabric / border','Approved service and tenant routes')]:
    self.box(w-239,y,239,53,title,sub,'#f3f5f6')
    self.line(205,y+27,w-239,y+27)
   return
  if self.kind=='day2-tenant':
   self.text(0,14,'INTENDED POLICY; CONFIRM WITH REAL TRAFFIC',10,True,'#568700')
   self.box(w/2-110,30,220,48,'Tenant A / existing hosts','Same owner, selected VPC',GOLD,EDGE)
   x1,x2=5,w-235
   self.line(w/2-35,78,x1+115,118);self.line(w/2+35,78,x2+115,118)
   self.box(x1,118,230,50,'Required DSX services','Allow selected prefixes + protocols')
   self.box(x2,118,230,50,'Approved external destination','Optional; return route required')
   self.box(w/2-120,207,240,47,'Tenant B / Host 3','Keep isolated unless authorized','#fff1ee','#a94f3d')
   self.text(w/2,190,'No automatic cross-tenant route import',10,True,'#a94f3d','middle')
   return
  specs={
   'day2-management':('MANAGEMENT DISCOVERY PATH',[
    ('BMC / DPU management client','DHCP discover on its own segment'),
    ('Real Out Of Band gateway','SVI / giaddr + DHCP helper'),
    ('Actual DSX DHCP service VIP','Select the correct client address pool'),
    ('Reply through the same relay','Then use routed HTTPS for discovery')]),
   'day2-services':('SERVICE REACHABILITY AND THE RETURN PATH',[
    ('DSX Services / MetalLB','Identify actual service VIPs and ports'),
    ('Existing ToR / FRR gateway','Reuse the configured service BGP peer'),
    ('Real fabric / border policy','Import only approved service routes'),
    ('Remote requester / tenant','Response needs a route back to this source')]),
   'day2-admin':('PROVISIONING PATH AFTER DPU-LOCAL DHCP',[
    ('Host PF / boot firmware','DHCP is local between host and DPU'),
    ('Managed BlueField DPU','Admin VRF; encapsulate at the VTEP'),
    ('IP fabric / underlay','Route by outer VTEP IP; allow tunnel MTU'),
    ('ToR service gateway / DSX VIP','Decapsulate and reach the boot/API service')]),
   'day2-change':('ONE CONTROLLED CHANGE; ONE REVERSIBLE PLAN',[
    ('Save baseline and rollback target','IDs, versions, policy and working access'),
    ('Check release and backend support','Pinned API lacks newer profile routes'),
    ('Stage DSX and external policy','Observe DPU apply and real forwarding'),
    ('Keep or reverse from the evidence','Guard old-VNI release; reconcile first')])}
  title,rows=specs[self.kind];self.text(0,14,title,10,True,'#568700')
  x=28;bw=w-56
  for i,(a,b) in enumerate(rows):
   y=29+i*59;fill=GOLD if (self.kind=='day2-admin' and i<2) else '#f0f5f9'
   self.box(x,y,bw,44,a,b,fill)
   if i<3:self.line(w/2,y+44,w/2,y+59)
 def draw(self):
  c=self.canv
  for kind,a in self.ops:
   if kind=='rect':
    x,y,w,h,fill,edge,r=a;c.setFillColor(HexColor(fill));c.setStrokeColor(HexColor(edge));c.setLineWidth(.8);c.roundRect(x,self.height-y-h,w,h,r,fill=1,stroke=1)
   elif kind=='text':
    x,y,t,sz,bold,col,anchor=a;c.setFont('AB' if bold else 'A',sz);c.setFillColor(HexColor(col));(c.drawCentredString if anchor=='middle' else c.drawString)(x,self.height-y,t)
   else:
    x1,y1,x2,y2,col=a;c.setStrokeColor(HexColor(col));c.setFillColor(HexColor('#ffffff'));c.setLineWidth(1.3);c.line(x1,self.height-y1,x2,self.height-y2);c.circle(x2,self.height-y2,2,fill=1,stroke=1)
 def svg(self):
  s=[f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {self.width} {self.height}" role="img"><title>{html.escape(self.kind)}</title>']
  for kind,a in self.ops:
   if kind=='rect':
    x,y,w,h,fill,edge,r=a;s.append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" fill="{fill}" stroke="{edge}" rx="{r}"/>')
   elif kind=='text':
    x,y,t,sz,bold,col,anchor=a;s.append(f'<text x="{x}" y="{y}" font-family="Arial" font-size="{sz}" font-weight="{700 if bold else 400}" fill="{col}" text-anchor="{anchor}">{html.escape(t)}</text>')
   else:
    x1,y1,x2,y2,col=a;s.append(f'<line x1="{x1}" y1="{y1}" x2="{x2}" y2="{y2}" stroke="{col}" stroke-width="1.3"/><circle cx="{x2}" cy="{y2}" r="2" fill="white" stroke="{col}"/>')
  return '\n'.join(s+['</svg>'])
