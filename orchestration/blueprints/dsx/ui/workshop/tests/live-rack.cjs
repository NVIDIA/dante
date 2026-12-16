// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
// Browser test with a delayed, fixture-only Incus collector and an unavailable NICo site.
const assert = require('node:assert/strict');
const path = require('node:path');
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const root = path.resolve(__dirname,'..'), base = 'http://127.0.0.1:8765/dsx-workshop/';
const topology = {host:'lab-test',deployment:'rack-uuid',equipment:[
  {id:'rack-1',label:'Workshop rack'},
  {id:'nvl72-r01-host-01',label:'Compute tray',rack:'rack-1'},
  {id:'nvl72-r01-host-01-bf-a',label:'Attached BlueField',rack:'rack-1',chassis:'nvl72-r01-host-01'},
],components:[
  {id:'compute',chassis:'nvl72-r01-host-01',role:'host-os',interfaces:[{name:'tenant0',peer:'hostpf0'}]},
  {id:'bf',chassis:'nvl72-r01-host-01',role:'dpu-os',interfaces:[{name:'p0',peer:'swp1a'}]},
  {id:'relay',chassis:'shelf',role:'power-shelf',modeledBmc:'192.0.2.7',interfaces:[{name:'eth0'}]},
  {id:'ctl',chassis:'controller',role:'management',interfaces:[{name:'connectx0'}]},
]};
const live = {...topology,execEnabled:true,status:'live',observedAt:'2026-12-04T11:11:11Z',components:topology.components.map((p,i) => ({
  ...p,project:i===3?'default':'workshop',instance:'instance-'+i,state:['running','running','stopped','absent'][i],
  interfaces:p.interfaces.map(n=>({...n,addresses:i===0?[{family:'IPv4',address:'198.51.100.2',prefix:24},{family:'IPv6',address:'2001:db8::2',prefix:64}]:[]}))
}))};
(async()=>{
  const browser = await chromium.launch();
  try{
    const page = await browser.newPage({viewport:{width:1440,height:1000}}), errors=[];
    page.on('pageerror',e=>errors.push(e.message));
    let requests=0, respond;
    const snapshot = async(data,status=200)=>{
      await page.waitForFunction(()=>true);
      assert.ok(respond,'missing pending collection');
      const route=respond; respond=null;
      await route.fulfill({json:data,status});
    };
    await page.context().route('http://127.0.0.1:8765/**',async route=>{
      const pathname = new URL(route.request().url()).pathname;
      if(pathname==='/api/workshop/containers'){requests++; respond=route; return;}
      if(pathname==='/proxy/nico-rest/v2/org/test-org/nico/site')return; // hold NICo discovery
      if(pathname==='/api/workshop/exec/terminal')return route.fulfill({body:'Test terminal'});
      if(!pathname.startsWith('/dsx-workshop/'))return route.fulfill({status:404,body:''});
      const file = pathname.slice('/dsx-workshop/'.length)||'index.html';
      if(file==='config.js')return route.fulfill({contentType:'application/javascript',body:'window.DSX_WORKSHOP_CONFIG='+JSON.stringify({executionMode:'live',organization:'test-org',apiBaseUrl:'/proxy/nico-rest',rackTopology:topology})});
      return route.fulfill({path:path.join(root,file)});
    });
    await page.clock.install();
    await page.goto(base+'#access-instances');
    const panel = page.locator('#live-rack');
    await panel.waitFor();
    assert.deepEqual(await page.locator('#lessons .lesson-day-links a').evaluateAll(xs=>xs.slice(0,3).map(x=>x.hash)),['#access-instances','#host','#dpu']);
    assert.equal(await page.locator('.lr-state').first().textContent(),'Loading…');
    assert.equal(await page.locator('.lr-component[href]').count(),0);
    assert.equal(requests,1);
    await snapshot(live);
    await page.locator('#live-rack[data-status="live"]').waitFor();
    const host = page.locator('[data-component="compute"]');
    assert.match(await host.innerText(),/IPv4 198\.51\.100\.2\/24/);
    assert.match(await host.innerText(),/IPv6 2001:db8::2\/64/);
    assert.equal(await page.locator('.lr-component[href]').count(),2);
    assert.equal(await page.locator('.lr-tray').count(),3);
    assert.match(await page.locator('.lr-group[data-chassis="nvl72-r01-host-01"]').innerText(),/Attached BlueField/);
    const bf = page.locator('[data-component="bf"]');
    assert.match(await bf.innerText(),/Awaiting address/);
    assert.match(await bf.innerText(),/p0 → swp1a/);
    assert.match(await page.locator('[data-component="relay"]').innerText(),/Stopped/);
    assert.match(await page.locator('[data-component="relay"]').innerText(),/Modeled BMC/);
    assert.match(await page.locator('[data-component="ctl"]').innerText(),/Not present/);
    await page.locator('.lr-tray[data-chassis="shelf"]').click();
    assert.equal(await page.locator('.lr-selected').getAttribute('data-chassis'),'shelf');
    const popup = page.waitForEvent('popup');
    await bf.click();
    const terminal = await popup;
    await terminal.waitForURL('**/api/workshop/exec/terminal?**');
    assert.equal(new URL(terminal.url()).pathname,'/api/workshop/exec/terminal');
    assert.equal(new URL(terminal.url()).searchParams.get('component'),'bf');
    await terminal.close();
    await page.bringToFront();
    await host.focus();
    await page.clock.runFor(5100);
    await snapshot({},503);
    await page.locator('#live-rack[data-status="stale"]').waitFor();
    assert.match(await host.innerText(),/198\.51\.100\.2/);
    assert.match(await host.innerText(),/Stale/);
    assert.equal(await page.locator('.lr-component[href]').count(),0);
    await page.clock.runFor(5100);
    live.components[0].interfaces[0].addresses[0].address='198.51.100.3';
    await snapshot(live);
    await page.locator('#live-rack[data-status="live"]').waitFor();
    assert.match(await host.innerText(),/198\.51\.100\.3/);
    for(const width of [390,320]){
      await page.setViewportSize({width,height:800});
      assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'overflow at '+width);
    }
    await page.clock.runFor(5100);
    await snapshot({...live,execEnabled:false,components:[...live.components,{id:'new-tray',chassis:'tray',role:'nvlink-switch-tray',state:'running'}]});
    await page.locator('[data-component="new-tray"]').waitFor();
    assert.match(await page.locator('.lr-observation').innerText(),/shells disabled/);
    assert.equal(await page.locator('.lr-component[href]').count(),0);
    await page.locator('#next').click();
    await page.locator('#live-rack').waitFor({state:'detached'});
    const end=requests;
    await page.clock.runFor(6000);
    assert.equal(requests,end,'leaving the rack stops inventory polling even while site discovery is pending');
    assert.deepEqual(errors,[]);
    console.log('PASS: rack renders before discovery, live component links, multi-address and L2 ports, stale recovery and responsive layout');
  }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
