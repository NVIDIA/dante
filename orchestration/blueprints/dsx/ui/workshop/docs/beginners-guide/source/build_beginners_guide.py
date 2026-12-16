# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
from pathlib import Path
import sys,html,json,math,re,hashlib
from reportlab.pdfgen import canvas
from reportlab.pdfbase import pdfmetrics
from reportlab.pdfbase.ttfonts import TTFont
from reportlab.lib import colors
from reportlab.lib.pagesizes import A4
from reportlab.lib.styles import ParagraphStyle
from reportlab.platypus import (BaseDocTemplate,PageTemplate,Frame,Paragraph,Spacer,PageBreak,Table,TableStyle,Preformatted,KeepTogether,Flowable)
from reportlab.platypus.tableofcontents import TableOfContents
from tutorial_content import ROOT,CHAPTERS
from networking_primer import NETWORK_SOURCES
from day2_beginner_content import SOURCES as DAY2_SOURCES
from day2_beginner_diagrams import Day2Diagram

OUT=ROOT/'output/pdf/dsx-simulation-lab-beginners-guide-20261024.pdf'
WEB=ROOT/'output/tutorial';WEB.mkdir(parents=True,exist_ok=True)
W,H=A4;M=46;CW=W-2*M
NAVY='#10213c';INK='#24394d';MUTED='#536b7f';GREEN='#568700';LIME='#76b900';BLUE='#176aae';RED='#b53644';EDGE='#476076'
for n,f in [('A','Arial.ttf'),('AB','Arial Bold.ttf'),('AI','Arial Italic.ttf')]:pdfmetrics.registerFont(TTFont(n,'/System/Library/Fonts/Supplemental/'+f))
pdfmetrics.registerFontFamily('A',normal='A',bold='AB',italic='AI',boldItalic='AB')
styles={
 'body':ParagraphStyle('Body',fontName='A',fontSize=12,leading=16.3,textColor=colors.HexColor(INK),spaceAfter=8),
 'lead':ParagraphStyle('Lead',fontName='A',fontSize=13,leading=18,textColor=colors.HexColor(MUTED),spaceAfter=15),
 'chapter':ParagraphStyle('ChapterTitle',fontName='AB',fontSize=25,leading=30,textColor=colors.HexColor(NAVY),spaceAfter=12,keepWithNext=True),
 'h':ParagraphStyle('H',fontName='AB',fontSize=14.2,leading=18,textColor=colors.HexColor(NAVY),spaceBefore=7,spaceAfter=7,keepWithNext=True),
 'tag':ParagraphStyle('Tag',fontName='AB',fontSize=9.4,leading=12,textColor=colors.HexColor(GREEN),spaceAfter=9,keepWithNext=True),
 'small':ParagraphStyle('Small',fontName='A',fontSize=9.5,leading=12.6,textColor=colors.HexColor(MUTED),spaceAfter=7),
 'source':ParagraphStyle('Source',fontName='A',fontSize=9,leading=11.5,textColor=colors.HexColor(MUTED),spaceAfter=4),
 'cell':ParagraphStyle('Cell',fontName='A',fontSize=10.7,leading=14,textColor=colors.HexColor(INK)),
 'th':ParagraphStyle('TH',fontName='AB',fontSize=10.5,leading=13.5,textColor=colors.white),
 'note':ParagraphStyle('Note',fontName='A',fontSize=11.2,leading=15,textColor=colors.HexColor(INK)),
 'code':ParagraphStyle('Code',fontName='Courier',fontSize=8.7,leading=11.6,textColor=colors.HexColor(INK)),
 'bullet':ParagraphStyle('Bullet',fontName='A',fontSize=11.8,leading=15.8,textColor=colors.HexColor(INK),leftIndent=13,firstLineIndent=-12,spaceAfter=7),
}
def para(s,kind='body'):return Paragraph(s,styles[kind])
def table(head,rows,widths=None):
 ws=[CW/len(head)]*len(head) if widths is None else [CW*x/sum(widths) for x in widths]
 data=[[para(x,'th') for x in head]]+[[para(str(x),'cell') for x in row] for row in rows]
 t=Table(data,colWidths=ws,repeatRows=1,hAlign='LEFT')
 t.setStyle(TableStyle([('BACKGROUND',(0,0),(-1,0),colors.HexColor(NAVY)),('ROWBACKGROUNDS',(0,1),(-1,-1),[colors.white,colors.HexColor('#f0f5f9')]),('VALIGN',(0,0),(-1,-1),'TOP'),('TOPPADDING',(0,0),(-1,-1),7),('BOTTOMPADDING',(0,0),(-1,-1),7),('LEFTPADDING',(0,0),(-1,-1),8),('RIGHTPADDING',(0,0),(-1,-1),8),('LINEBELOW',(0,1),(-1,-1),.35,colors.HexColor('#d3dfe7'))]))
 t.spaceAfter=12;return t
def callout(title,body,quiz=False):
 color=BLUE if quiz else GREEN
 t=Table([[para(title,'h')],[para(body,'note')]],colWidths=[CW])
 t.setStyle(TableStyle([('BACKGROUND',(0,0),(-1,-1),colors.HexColor('#edf4fb' if quiz else '#f3f7ec')),('BOX',(0,0),(-1,-1),.65,colors.HexColor(color)),('NOSPLIT',(0,0),(-1,-1)),('TOPPADDING',(0,0),(-1,0),4),('TOPPADDING',(0,1),(-1,1),0),('BOTTOMPADDING',(0,1),(-1,1),10),('LEFTPADDING',(0,0),(-1,-1),12),('RIGHTPADDING',(0,0),(-1,-1),12)]))
 t.spaceBefore=5;t.spaceAfter=11;return t

class Diagram(Flowable):
 def __init__(self,kind):
  super().__init__();self.kind=kind;self.width=CW;self.ops=[]
  self.height={'rack':260,'planes':226,'tunnel':245,'inventory':105,'packet':155,'next-hop':120}[kind]
  self.make()
 def box(self,x,y,w,h,title,sub,fill='#ffffff',edge=EDGE):self.ops.append(('box',(x,y,w,h,title,sub,fill,edge)))
 def line(self,x1,y1,x2,y2,col):self.ops.append(('line',(x1,y1,x2,y2,col)))
 def text(self,x,y,t,sz=12,col=MUTED):self.ops.append(('text',(x,y,t,sz,col)))
 def make(self):
  if self.kind=='rack':
   self.box(0,0,CW,252,'','',fill='#f5f7f9',edge=NAVY)
   self.box(15,14,CW-30,43,'Virtual ToR','1 VM; existing control plane is separate',fill='#eef4fb')
   titles=['HOST','HOST BMC','DPU','DPU BMC'];fills=['#eef4fb','#fff0f1','#f0f7e7','#fff0f1']
   for row in range(3):
    y=78+row*55
    for col in range(4):
     x=15+col*(CW-25)/4;ww=(CW-25)/4-10
     self.box(x,y,ww,43,titles[col],f'Group {row+1} / 1 VM',fills[col])
   self.text(15,240,'3 groups x 4 component VMs + 1 ToR = 13 VMs',11,NAVY)
  elif self.kind=='planes':
   for i,(l,r,name,col) in enumerate([('DSX management','BMC endpoints','OOB',RED),('Host firmware','DPU-local DHCP','LOCAL',GREEN),('Managed DPU','ToR gateway','VXLAN',BLUE)]):
    y=7+i*72;self.box(0,y,176,51,l,'',edge=col);self.box(CW-176,y,176,51,r,'',edge=col)
    self.line(176,y+32,CW-176,y+32,col);self.text(185,y+9,name,10.4,col)
   self.text(0,222,'Different paths answer different operational questions.',11,MUTED)
  elif self.kind=='tunnel':
   items=[('Host packet','Destination: DSX provisioning service'),('DPU VTEP','Adds outer VXLAN / UDP / IP headers'),('Underlay transit','Forwards by the outer destination IP'),('ToR service gateway','Removes tunnel wrapper; routes to service')]
   for i,(title,sub) in enumerate(items):
    y=i*62
    self.box(25,y,CW-50,45,title,sub,'#edf4fb',BLUE)
    if i<3:self.line(CW/2,y+45,CW/2,y+62,BLUE)
  elif self.kind=='packet':
   for x,y,w,h,label,fill in [(0,0,CW,147,'Ethernet frame: next-hop MAC addresses','#f2f5f8'),(17,28,CW-34,106,'IP packet: source and destination IPs','#edf4fb'),(34,56,CW-68,65,'TCP / UDP: application port numbers','#f0f7e7'),(51,84,CW-102,27,'Application data: e.g. a boot request','#ffffff')]:
    self.box(x,y,w,h,label,'',fill)
  elif self.kind=='next-hop':
   width=135;gap=(CW-3*width)/2
   for i,(title,sub) in enumerate([('Host','Chooses a route'),('Gateway','Routes to next hop'),('Remote service','Original IP target')]):
    x=i*(width+gap);self.box(x,5,width,55,title,sub,'#edf4fb')
    if i<2:self.line(x+width,36,x+width+gap,36,BLUE)
   self.text(0,88,'First Ethernet destination: the local gateway MAC.',11,MUTED)
   self.text(0,109,'IP destination: the remote service, unless translated.',11,MUTED)
  else:
   ws=(CW-56)/3
   for i,(a,b) in enumerate([('EXPECTED','You declare identity'),('DISCOVERED','DSX observes identity'),('READY','Lifecycle completes')]):
    x=i*(ws+28);self.box(x,8,ws,68,a,b,'#f3f7ec')
    if i<2:self.line(x+ws,42,x+ws+28,42,GREEN)
 def draw(self):
  c=self.canv
  for kind,args in self.ops:
   if kind=='box':
    x,y,w,h,title,sub,fill,edge=args;c.setFillColor(colors.HexColor(fill));c.setStrokeColor(colors.HexColor(edge));c.setLineWidth(.9);c.roundRect(x,self.height-y-h,w,h,5,fill=1,stroke=1)
    if title:
     size=11.5 if w<150 else 13
     c.setFont('AB',size);c.setFillColor(colors.HexColor(NAVY));c.drawString(x+9,self.height-y-17,title)
    if sub:c.setFont('A',9.5 if w<150 else 10.5);c.setFillColor(colors.HexColor(MUTED));c.drawString(x+9,self.height-y-33,sub)
   elif kind=='line':
    x1,y1,x2,y2,col=args;c.setStrokeColor(colors.HexColor(col));c.setLineWidth(1.5);c.line(x1,self.height-y1,x2,self.height-y2);c.setFillColor(colors.white);c.circle(x2,self.height-y2,2.4,fill=1,stroke=1)
   else:
    x,y,t,sz,col=args;c.setFont('A',sz);c.setFillColor(colors.HexColor(col));c.drawString(x,self.height-y,t)
 def svg(self):
  a=[f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {self.width} {self.height}" role="img"><title>{self.kind} explained</title><rect width="100%" height="100%" fill="white"/>']
  for kind,args in self.ops:
   if kind=='box':
    x,y,w,h,title,sub,fill,edge=args;a.append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="5" fill="{fill}" stroke="{edge}"/>')
    if title:a.append(f'<text x="{x+9}" y="{y+17}" font-family="Arial" font-weight="700" font-size="{11.5 if w<150 else 13}" fill="{NAVY}">{html.escape(title)}</text>')
    if sub:a.append(f'<text x="{x+9}" y="{y+33}" font-family="Arial" font-size="{9.5 if w<150 else 10.5}" fill="{MUTED}">{html.escape(sub)}</text>')
   elif kind=='line':
    x1,y1,x2,y2,col=args;a.append(f'<line x1="{x1}" y1="{y1}" x2="{x2}" y2="{y2}" stroke="{col}" stroke-width="1.5"/><circle cx="{x2}" cy="{y2}" r="2.4" fill="white" stroke="{col}"/>')
   else:
    x,y,t,sz,col=args;a.append(f'<text x="{x}" y="{y}" font-family="Arial" font-size="{sz}" fill="{col}">{html.escape(t)}</text>')
  a.append('</svg>');return '\n'.join(a)

class Doc(BaseDocTemplate):
 def __init__(self,path):
  super().__init__(str(path),pagesize=A4,leftMargin=M,rightMargin=M,topMargin=54,bottomMargin=45,title='DSX Simulation Lab - A beginner\'s hands-on guide',author='DSX Developer Workshop',allowSplitting=1)
  self.addPageTemplates(PageTemplate(id='main',frames=[Frame(M,45,CW,H-99,id='body',leftPadding=0,rightPadding=0,topPadding=0,bottomPadding=0)],onPage=self.decorate))
  self.chapter_pages={}
 def decorate(self,c,doc):
  c.saveState();c.setFillColor(colors.HexColor(LIME));c.rect(0,H-6,W,6,fill=1,stroke=0)
  c.setFillColor(colors.HexColor(GREEN));c.setFont('AB',8.5);c.drawString(M,H-29,'DSX SIMULATION LAB  /  BEGINNER\'S GUIDE')
  c.setFillColor(colors.HexColor(MUTED));c.setFont('A',8);c.drawRightString(W-M,H-29,'Day 2 topology update')
  c.setStrokeColor(colors.HexColor('#d6e0e8'));c.line(M,33,W-M,33)
  c.setFont('A',8);c.drawString(M,21,'Updated 24 Oct 2026 | Original baseline: 22 Oct | Day 2 draft: 24 Oct');c.drawRightString(W-M,21,str(doc.page))
  c.restoreState()
 def afterFlowable(self,f):
  if isinstance(f,Paragraph) and f.style.name=='ChapterTitle':
   title=f.getPlainText();key=f.bookmark
   self.canv.bookmarkPage(key);self.canv.addOutlineEntry(title,key,0,False)
   self.notify('TOCEntry',(0,title,self.page,key));self.chapter_pages[key]=self.page

story=[]
story+=[Spacer(1,35),para('A "DUMMIES"-STYLE COMPANION','tag'),Paragraph('DSX Simulation Lab',ParagraphStyle('Cover',fontName='AB',fontSize=34,leading=41,textColor=colors.HexColor(NAVY),spaceAfter=20)),Paragraph('A beginner\'s<br/>hands-on guide',ParagraphStyle('Cover2',fontName='AB',fontSize=32,leading=39,textColor=colors.HexColor(GREEN),spaceAfter=24)),para('Understand the rack. Follow one boot. Extend the network. Read the evidence.','lead'),Spacer(1,12),callout('What this guide gives you','Plain-English networking foundations, guided commands, questions with answers, and five new Day 2 topology walkthroughs with diagrams and operator handoffs.'),para('Start with the concepts if the terminology is new. If the lab is already prepared, use the contents to jump to the API walkthrough. Code blocks say where they run and whether they change anything.'),Spacer(1,15),para('This revision retains the reviewed vmctl DPF lab and adds the 24 October Day 2 course draft. Equipment-only and VM-backed capabilities, network examples and release-gated APIs are distinguished. Examples need actual deployment endpoints, IDs, artifacts and credentials. It does not install a lab or send requests just by being opened.','small'),PageBreak()]
story+=[para('READING MAP','tag'),Paragraph('Contents',ParagraphStyle('Index',parent=styles['chapter'],fontSize=28)),para('Start with networking fundamentals, then apply them to the lab. The explanatory chapters include questions and answers. The Day 2 section builds on the same three-host rack. A progress card and glossary finish the guide.','lead')]
toc=TableOfContents();toc.levelStyles=[ParagraphStyle('TOC',fontName='A',fontSize=10,leading=12.3,leftIndent=0,firstLineIndent=0,spaceBefore=0,spaceAfter=0,textColor=colors.HexColor(INK))];toc.tableStyle=TableStyle([('TOPPADDING',(0,0),(-1,-1),2),('BOTTOMPADDING',(0,0),(-1,-1),2),('VALIGN',(0,0),(-1,-1),'TOP')]);toc.dotsMinLevel=0;story.append(toc);story.append(PageBreak())

html_chapters=[]
for chapter in CHAPTERS:
 n=chapter['number'];key=f'chapter-{n}'
 story.append(para(f'{chapter["part"]}  /  {n:02}','tag'))
 heading=para(f'{n:02}  {chapter["title"]}','chapter');heading.bookmark=key
 story.extend([heading,para(chapter['lead'],'lead')])
 hs=[f'<section class="chapter" id="{key}" data-title="{html.escape(chapter["title"],quote=True)}"><p class="eyebrow">{html.escape(chapter["part"])} / {n:02}</p><h2>{n:02} {html.escape(chapter["title"])}</h2><p class="lead">{chapter["lead"]}</p>']
 for block in chapter['blocks']:
  kind=block[0]
  if kind=='p':story.append(para(block[1]));hs.append('<p>'+block[1]+'</p>')
  elif kind=='h':story.append(para(block[1],'h'));hs.append('<h3>'+block[1]+'</h3>')
  elif kind=='bullets':
   for b in block[1]:story.append(Paragraph('• '+b,styles['bullet']))
   hs.append('<ul>'+''.join('<li>'+b+'</li>' for b in block[1])+'</ul>')
  elif kind=='table':
   story.append(table(block[1],block[2],block[3]));hs.append('<div class="table-wrap"><table><thead><tr>'+''.join('<th>'+v+'</th>' for v in block[1])+'</tr></thead><tbody>'+''.join('<tr>'+''.join('<td>'+str(v)+'</td>' for v in row)+'</tr>' for row in block[2])+'</tbody></table></div>')
  elif kind=='code':
   for ln in block[1].splitlines():
    assert pdfmetrics.stringWidth(ln,'Courier',8.7)<CW-22,('long code line',n,ln)
   lab=para(block[2],'tag');pf=Preformatted(block[1],styles['code']);t=Table([[pf]],colWidths=[CW]);t.setStyle(TableStyle([('BACKGROUND',(0,0),(-1,-1),colors.HexColor('#f0f4f8')),('BOX',(0,0),(-1,-1),.6,colors.HexColor('#aabcca')),('LEFTPADDING',(0,0),(-1,-1),10),('RIGHTPADDING',(0,0),(-1,-1),10),('TOPPADDING',(0,0),(-1,-1),9),('BOTTOMPADDING',(0,0),(-1,-1),9)]));t.spaceAfter=12
   prefix=[story.pop()] if story and isinstance(story[-1],Paragraph) and story[-1].style.name=='H' else []
   story.append(KeepTogether(prefix+[lab,t]));hs.append('<div class="code"><p class="code-label">'+html.escape(block[2])+'</p><button class="copy" type="button">Copy code</button><pre><code>'+html.escape(block[1])+'</code></pre></div>')
  elif kind=='note':story.append(callout(block[1],block[2]));hs.append('<aside><h3>'+block[1]+'</h3><p>'+block[2]+'</p></aside>')
  elif kind=='quiz':story.append(callout('Check your understanding',block[1]+'<br/><br/><b>Answer:</b> '+block[2],True));hs.append('<details class="quiz"><summary>'+block[1]+'</summary><p><b>Answer:</b> '+block[2]+'</p></details>')
  else:
   d=Day2Diagram(block[1],CW) if block[1].startswith('day2-') else Diagram(block[1]);story.append(d);story.append(Spacer(1,12));hs.append('<figure>'+d.svg()+'</figure>');(WEB/f'beginner-{block[1]}.svg').write_text(d.svg())
 story[-1].keepWithNext=True
 story.append(para('Technical reference: '+chapter['refs'],'small'));story.append(PageBreak())
 hs.append('<p class="reference">Technical reference: '+chapter['refs']+'</p></section>');html_chapters.append('\n'.join(hs))

# Map to the exact report and its immutable evidence rather than changing versions.
story.extend([para('REFERENCE','tag')]);heading=para('Sources and next steps','chapter');heading.bookmark='sources';story.append(heading)
story+=[para('The original tutorial translates the 23-page analysis and its request examples. The 24 October update adds the local five-step Day 2 course draft. These are separate source baselines; this revision is not a new live deployment assessment.'),table(['Reviewed input','Identity'],[
 ('DSX main','4e48d322018c7d59f8a0aebbdb6b225b7bac5dd5'),
 ('Integrated DSX REST contract','29832de0e23bd7d153d38666498b081dcdaa2359'),
 ('Original report','dante-vmctl-network-analysis-20261022.pdf'),
 ('Companion requests','dsx-vmctl-topology.http and JSON examples'),
 ('Day 2 course draft','Local uncommitted draft; 24 October 2026; steps 13-17'),
 ('Day 2 API pin','956544eb66ab86b60df9452d9ec649a711f82304'),
 ('Public NICo source snapshot','d84883cf94b632159ab74059ade50b23e4a1e1cf')],[150,353]),para('Match the deployed API before writes. The request examples were checked statically against the pinned contract; no calls or hardware operations were executed while writing this guide. Use the original report for its full analysis, limitations and production-author clarifications.','body')]
index=json.loads((ROOT/'output/pdf/dante-vmctl-analysis-source-index.json').read_text())
source_html=[]
for src in index['sources']:
 text=f'<b>{src["id"]}</b>  <link href="{html.escape(src["url"],quote=True)}" color="{BLUE}">{html.escape(src["title"])}</link>'
 story.append(para(text,'source'));source_html.append('<li><b>'+src['id']+'</b> <a href="'+html.escape(src['url'],quote=True)+'">'+html.escape(src['title'])+'</a></li>')
story.append(para('Public explanations of network concepts are linked from the report\'s reference pages. Exact artifact, chart and credential selections remain deployment inputs.','small'))
story.append(PageBreak())
story.append(para('NETWORKING REFERENCE','tag'))
heading=para('Networking fundamentals: primary references','chapter');heading.bookmark='networking-sources';story.append(heading)
story.append(para('The primer introduces the concepts before their DSX-specific use. These protocol and operating-system references support the added foundation chapters; they do not change the report\'s pinned lab baseline.','lead'))
network_html=[]
for sid,title,url in NETWORK_SOURCES:
 story.append(para(f'<b>{sid}</b>  <link href="{url}" color="{BLUE}">{html.escape(title)}</link>','small'))
 network_html.append('<li><b>'+sid+'</b> <a href="'+url+'">'+html.escape(title)+'</a></li>')
story.append(para('References checked 23 October 2026. Read the primer first; use the full specifications for definitions and implementation details.','small'))
story.append(PageBreak())
story.append(para('DAY 2 REFERENCE / 24 OCTOBER','tag'))
heading=para('Day 2 sources and release notes','chapter');heading.bookmark='day2-sources';story.append(heading)
story.append(para('The Day 2 guide follows the new local course draft. Public references explain production concepts; the pinned API and selected simulator backend determine what this lab can execute.','lead'))
story.append(para('The course source audit predates the uncommitted Day 2 addition. It establishes the older API pin and release differences; it does not certify a live Day 2 topology. The browser is a local request preview. No firmware, guest boot, route, firewall or API mutation was run while producing this update.'))
day2_html=[]
for sid,title,url in DAY2_SOURCES:
 story.append(para(f'<b>{sid}</b>  <link href="{html.escape(url,quote=True)}" color="{BLUE}">{html.escape(title)}</link>','source'))
 day2_html.append('<li><b>'+sid+'</b> <a href="'+html.escape(url,quote=True)+'">'+html.escape(title)+'</a></li>')
story.append(para('Local course inputs: day2-curriculum.js, day2-topology.js, assets/contract.js and INTERFACE_SOURCE_AUDIT.md in the dsx-sim-lab-workshop working tree. The five Day 2 chapters and six read routes were compared to those inputs. Public pages checked 24 October 2026.','small'))
doc=Doc(OUT);doc.multiBuild(story)

nav=''.join(f'<a href="#chapter-{a["number"]}">{a["number"]:02} {html.escape(a["title"])}</a>' for a in CHAPTERS)
web='''<!doctype html>
<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>DSX Simulation Lab - A beginner's guide</title><style>
:root{color-scheme:light;--bg:#fff;--ink:#24394d;--title:#10213c;--muted:#536b7f;--panel:#f3f7ec;--code:#f0f4f8;--edge:#c6d4df;--link:#176aae}html.dark{color-scheme:dark;--bg:#10151d;--ink:#e3ebf4;--title:#f2f7ff;--muted:#afc1d2;--panel:#1b2a1b;--code:#1c2735;--edge:#50667c;--link:#91c9ff}*{box-sizing:border-box}html{scroll-behavior:smooth}body{margin:0;background:var(--bg);color:var(--ink);font:18px/1.65 Arial,sans-serif}header{border-top:7px solid #76b900;padding:30px 36px 20px;border-bottom:1px solid var(--edge)}header h1{font-size:38px;line-height:1.2;max-width:900px;color:var(--title)}header p{max-width:1000px}.layout{display:grid;grid-template-columns:310px minmax(0,880px);gap:42px;max-width:1280px;margin:auto;padding:28px}nav{position:sticky;top:15px;max-height:94vh;overflow:auto;align-self:start;padding-right:14px}nav a{display:block;text-decoration:none;color:var(--ink);font-size:16px;line-height:1.35;padding:8px 4px;border-bottom:1px solid var(--edge)}nav a:hover{color:var(--link);background:var(--code)}main{min-width:0}.chapter,.sources{overflow-wrap:anywhere}.chapter{border-bottom:1px solid var(--edge);padding:15px 0 42px;margin-bottom:25px;scroll-margin-top:18px}h2{font-size:30px;line-height:1.25;color:var(--title)}h3{font-size:21px;line-height:1.35;color:var(--title)}.eyebrow,.code-label{font-size:13px;font-weight:bold;letter-spacing:.035em;color:#568700}.lead{font-size:20px;color:var(--muted)}.reference{font-size:14px;color:var(--muted)}aside{background:var(--panel);border:1px solid var(--edge);border-left:4px solid #76b900;padding:5px 20px;margin:20px 0}details{border:1px solid var(--edge);padding:14px 18px;margin:20px 0;border-radius:7px}summary{cursor:pointer;font-weight:700;color:var(--title)}li{margin:9px 0}a{color:var(--link)}.table-wrap{overflow:auto}table{border-collapse:collapse;width:100%;font-size:16px;margin:20px 0}th,td{text-align:left;vertical-align:top;padding:12px;border-bottom:1px solid var(--edge)}th{background:#10213c;color:#fff}.code{position:relative;background:var(--code);border:1px solid var(--edge);border-radius:7px;padding:10px 16px;margin:24px 0}.code-label{padding-right:90px;margin:4px 0 14px}pre{overflow:auto;font:14px/1.6 ui-monospace,Menlo,monospace}button{border:1px solid var(--edge);border-radius:5px;padding:9px 12px;background:var(--bg);color:var(--ink);cursor:pointer}.copy{position:absolute;top:10px;right:10px;font-size:13px}#search{width:100%;font:16px Arial;padding:11px;margin-bottom:15px;border:1px solid var(--edge);background:var(--bg);color:var(--ink);border-radius:5px}figure{margin:25px 0}svg{width:100%;height:auto;background:white;border-radius:5px}#empty{display:none;color:var(--muted)}.toolbar{display:flex;gap:12px;align-items:center;flex-wrap:wrap;font-size:16px}.sources{font-size:15px}.sources li{margin:8px 0}[hidden]{display:none!important}@media(max-width:850px){.layout{display:block;padding:18px}nav{position:static;max-height:300px;margin-bottom:25px}header{padding:25px 18px}header h1{font-size:31px}h2{font-size:27px}}@media print{nav,.toolbar,.copy,#search{display:none}.layout{display:block}body{font-size:12pt}details p{display:block}.chapter{break-before:page}}
</style></head><body><header><p class="eyebrow">DSX SIMULATION LAB / BEGINNER'S GUIDE</p><h1>DSX Simulation Lab: a beginner's hands-on guide</h1><p>A "Dummies"-style companion to the reviewed technical report. Start with one idea at a time, then follow the API walkthrough. Code labels identify where commands run and whether they change anything.</p><div class="toolbar"><button id="theme" type="button" aria-pressed="false">Dark background</button><a href="../pdf/dsx-simulation-lab-beginners-guide-20261024.pdf">Open PDF</a><a href="../pdf/dante-vmctl-network-analysis-20261022.pdf">Technical report</a><a href="../api/dante-vmctl-api/dsx-vmctl-topology.http" download>Download request collection</a></div><p class="reference">Updated 24 October 2026. Original report baseline: 22 October; Day 2 course draft: 24 October. No live lab operations were performed.</p></header><div class="layout"><nav aria-label="Tutorial chapters"><input id="search" type="search" aria-label="Search chapters" placeholder="Search: DHCP, BMC, API..."><p id="count" class="reference"></p>'''+nav+'''<a href="#sources">Sources and next steps</a></nav><main><p id="empty" role="status">No chapters match. Clear the search to restore the tutorial.</p>'''+''.join(html_chapters)+'''<section class="sources" id="sources"><h2>Sources and next steps</h2><p>DSX main: <code>4e48d322018c7d59f8a0aebbdb6b225b7bac5dd5</code><br>DSX REST contract: <code>29832de0e23bd7d153d38666498b081dcdaa2359</code></p><p>These are the report's reviewed versions. Verify the deployed contract and actual inputs before writes. The guide is educational; it is not a record of a successful live run.</p><ul>'''+''.join(source_html)+'''</ul></section></main></div><script>
const chapters=[...document.querySelectorAll('.chapter')];const links=[...document.querySelectorAll('nav a[href^="#chapter-"]')];const input=document.getElementById('search');
function filter(){const q=input.value.trim().toLowerCase();let count=0;chapters.forEach((el,i)=>{const match=!q||el.textContent.toLowerCase().includes(q);el.hidden=!match;links[i].hidden=!match;if(match)count++});document.getElementById('count').textContent=count+' of '+chapters.length+' chapters';document.getElementById('empty').style.display=count?'none':'block'}input.addEventListener('input',filter);filter();
const theme=document.getElementById('theme');theme.addEventListener('click',()=>{const dark=document.documentElement.classList.toggle('dark');theme.setAttribute('aria-pressed',String(dark));theme.textContent=dark?'White background':'Dark background'});
document.querySelectorAll('.copy').forEach(btn=>btn.addEventListener('click',async()=>{const code=btn.parentElement.querySelector('code').textContent;try{await navigator.clipboard.writeText(code);btn.textContent='Copied';setTimeout(()=>btn.textContent='Copy code',1400)}catch(e){const sel=getSelection(),r=document.createRange();r.selectNodeContents(btn.parentElement.querySelector('code'));sel.removeAllRanges();sel.addRange(r);btn.textContent='Code selected'}}));
</script></body></html>'''
web=web.replace('<section class="sources" id="sources">','<section class="sources" id="networking-sources"><h2>Networking fundamentals: primary references</h2><ul>'+''.join(network_html)+'</ul></section><section class="sources" id="sources">')
web=web.replace('<section class="sources" id="sources">','<section class="sources" id="day2-sources"><h2>Day 2 sources and release notes</h2><p>Local course draft: 24 October 2026. The original report and new Day 2 API pins are distinct. New routing-profile mutations are version-gated.</p><ul>'+''.join(day2_html)+'</ul></section><section class="sources" id="sources">')
web=web.replace('Search: DHCP, BMC, API...','Search: subnets, ARP, BMC, API...')
(WEB/'dsx-simulation-lab-beginners-guide.html').write_text(web)
(ROOT/'output/pdf/tutorial-page-map.json').write_text(json.dumps({'chapter_pages':doc.chapter_pages,'chapters':len(CHAPTERS),'pdf':str(OUT)},indent=2))
print(json.dumps({'pdf':str(OUT),'html':str(WEB/'dsx-simulation-lab-beginners-guide.html'),'chapters':len(CHAPTERS),'chapter_pages':doc.chapter_pages}))
