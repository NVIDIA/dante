// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path');
(async()=>{
 const browser=await chromium.launch({headless:true}),page=await browser.newPage({viewport:{width:1500,height:1000}}),errors=[],external=[];
 try{
  page.on('pageerror',error=>errors.push(error.message));
  page.on('request',request=>{const url=new URL(request.url()),base=new URL(process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/');const rackRead=request.method()==='GET'&&(url.pathname==='/api/workshop/containers'||url.pathname.startsWith('/proxy/nico-rest/'));if(url.origin!==base.origin||(!url.pathname.startsWith(base.pathname)&&!rackRead))external.push(request.url());});
  // Exercise click handlers but prevent the OS handoff: never start a desktop chat or a lab run.
  await page.addInitScript(()=>{window.handoffs=[];document.addEventListener('click',event=>{const link=event.target.closest?.('[data-agent]');if(link){event.preventDefault();window.handoffs.push(link.href);}});});
  await page.goto(((process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/')+'#access-instances'));
  const lessons=await page.evaluate(()=>window.LESSONS.map(l=>({id:l.id,title:l.title})));
  const workspace=path.resolve('.'),savedProgress=await page.locator('#percent').innerText();
  for(const [index,lesson]of lessons.entries()){
   await page.goto(((process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/')+'#')+lesson.id);
   const skill=await page.evaluate(id=>window.AI_SKILLS[id],lesson.id);
   for(const provider of ['codex','claude']){
    const button=page.locator(`[data-agent="${provider}"]`);await button.waitFor({state:'visible'});
    assert.equal(await button.innerText(),provider==='codex'?'Codex':'Claude');
    const url=new URL(await button.getAttribute('href'));
    assert.equal(url.protocol,provider==='codex'?'codex:':'claude:');
    assert.equal(url.hostname,provider==='codex'?'new':'code');
    assert.equal(url.pathname,provider==='codex'?'':'/new');
    assert.equal(url.searchParams.get(provider==='codex'?'path':'folder'),workspace);
    const prompt=url.searchParams.get(provider==='codex'?'prompt':'q');
    assert.ok(prompt.includes(`Step ${String(index+1).padStart(2,'0')}: ${lesson.title}`));
    assert.ok(prompt.includes(path.join(workspace,'assets','ai-skills',skill.name,'SKILL.md')));
    assert.ok(fs.existsSync(path.join(workspace,'assets','ai-skills',skill.name,'SKILL.md')));
    assert.ok(prompt.includes('Do not run automatic teardown.'));
    assert.ok(prompt.length<14000);
    assert.equal(url.searchParams.has('send'),false);assert.equal(url.searchParams.has('autoSubmit'),false);
    await button.click();
    const handoff=new URL(await page.evaluate(()=>window.handoffs.at(-1)));assert.deepEqual([...handoff.searchParams],[...url.searchParams]);
    assert.equal(await page.locator('#percent').innerText(),savedProgress);
   }
  }
  await page.getByRole('button',{name:'AI agent workspace settings',exact:true}).click();
  const dialog=page.locator('.agent-settings'),input=dialog.locator('#agent-workspace');
  await input.fill('relative/path');await dialog.getByRole('button',{name:'Save workspace',exact:true}).click();
  assert.ok(await input.evaluate(x=>!x.validity.valid));
  const custom='/tmp/DSX Workshop & Demo "quoted"';
  await input.fill(custom);await dialog.getByRole('button',{name:'Save workspace',exact:true}).click();
  assert.match(await dialog.locator('[role="status"]').innerText(),/Workspace saved/);
  await dialog.getByRole('button',{name:'Close AI agent settings',exact:true}).click();
  await page.goto(((process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/')+'#network'));await page.reload();
  for(const provider of ['codex','claude']){
   const url=new URL(await page.locator(`[data-agent="${provider}"]`).getAttribute('href'));
   assert.equal(url.searchParams.get(provider==='codex'?'path':'folder'),custom);
  }
  const controls=page.locator('select');
  const modelSelect=await controls.evaluateAll(nodes=>nodes.filter(node=>[...node.options].some(option=>option.value==='ETHERNET_VIRTUALIZER')).map(node=>node.id));
  assert.ok(modelSelect.length>0,'Network diagram has a model selector');
  await page.locator('#'+modelSelect[0]).selectOption('ETHERNET_VIRTUALIZER');
  assert.match(new URL(await page.locator('[data-agent="claude"]').getAttribute('href')).searchParams.get('q'),/selected network model is ETHERNET_VIRTUALIZER/,'The link updates when the diagram model changes, before it is clicked');
  await page.locator('[data-agent="claude"]').click();
  const modelUrl=new URL(await page.evaluate(()=>window.handoffs.at(-1)));
  assert.match(modelUrl.searchParams.get('q'),/selected network model is ETHERNET_VIRTUALIZER/);
  await page.getByRole('button',{name:'AI agent workspace settings',exact:true}).click();
  await page.context().grantPermissions(['clipboard-read','clipboard-write']);
  await dialog.getByRole('button',{name:'Copy step prompt',exact:true}).click();
  const copied=await page.evaluate(()=>navigator.clipboard.readText());
  assert.match(copied,/Create Tenant VPCs & Networks/);assert.match(copied,/ETHERNET_VIRTUALIZER/);
  await page.keyboard.press('Escape');assert.equal(await dialog.isVisible(),false);
  assert.ok(await page.getByRole('button',{name:'AI agent workspace settings',exact:true}).evaluate(x=>x===document.activeElement));
  assert.ok(await page.evaluate(()=>window.AgentLaunch.validWorkspace('C:\\work\\dsx workshop')));
  const windows=await page.evaluate(()=>window.AgentLaunch.links(window.LESSONS[0],'C:\\work\\dsx workshop'));
  assert.equal(new URL(windows.claude).searchParams.get('folder'),'C:\\work\\dsx workshop');
  assert.ok(windows.prompt.includes('C:\\\\work\\\\dsx workshop\\\\assets'));
  for(const width of [1500,1280,1000,390,320]){
   await page.setViewportSize({width,height:1000});
   for(const id of ['access-instances','dpu','capstone']){
    await page.goto(((process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/')+'#')+id);
    await page.locator('[data-agent="claude"]').waitFor();
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),`${id} overflow at ${width}`);
    await page.getByRole('button',{name:'AI agent workspace settings',exact:true}).click();
    assert.ok(await dialog.evaluate(node=>{const box=node.getBoundingClientRect();return box.left>=0&&box.right<=innerWidth&&box.top>=0&&box.bottom<=innerHeight;}));
    await page.keyboard.press('Escape');
   }
  }
  await page.setViewportSize({width:1500,height:1000});await page.goto(((process.env.CURRICULUM_URL||'http://127.0.0.1:8765/dsx-workshop/')+'#access-instances'));
  await page.screenshot({path:'assets/preview-agent-launch.png',fullPage:true});
  await page.locator('#theme-toggle').click();
  await page.getByRole('button',{name:'AI agent workspace settings',exact:true}).click();
  assert.ok(await dialog.isVisible());await page.screenshot({path:'assets/preview-agent-settings-dark.png'});
  assert.deepEqual(errors,[]);assert.deepEqual(external,[]);
  console.log(`PASS: Codex/Claude labels and links on all ${lessons.length} steps, correct local skills and encoded prompts, persistent workspace, model context, prompt copying, keyboard/modal and responsive/dark layouts; OS handoffs intercepted, no live lab calls.`);
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exit(1)});
