// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {expect,test}=require('./fixtures/nico-api');
const {openMockNICo,navigateTo}=require('./support/ui');
async function open(page,nicoApi,step,role='provider'){
 await openMockNICo(page,nicoApi,role);await navigateTo(page,'onboarding');await page.locator(`[data-onboarding-cli="${step}"]`).click();return page.getByRole('dialog');
}
test('every step has a terminal action and viewing it never mutates the API',async({page,nicoApi})=>{
 await openMockNICo(page,nicoApi);await navigateTo(page,'onboarding');
 await expect(page.locator('[data-onboarding-cli]')).toHaveCount(17);
 const writes=[];page.on('request',r=>{if(['POST','PATCH','DELETE'].includes(r.method()))writes.push(r.url());});
 for(const step of ['site','ip-block','expected-machine','machine-discovery','tenant-account','instance-type','machine-association','compute-allocation','network-allocation','infiniband','nvlink','vpc','address-space','operating-system','instance','ssh']){
  await page.locator(`[data-onboarding-cli="${step}"]`).click();const d=page.getByRole('dialog');await expect(d).toBeVisible();await expect(d.locator('[data-cli-command]')).not.toBeEmpty();await d.getByLabel('Close CLI dialog').click();
 }
 expect(writes).toEqual([]);
});
test('completed steps default to verification; create inputs update the copied command',async({page,nicoApi})=>{
 const d=await open(page,nicoApi,'instance-type');await expect(d.locator('[data-cli-mode]')).toHaveValue('verify');await expect(d.locator('pre')).toContainText("'get'");
 await d.locator('[data-cli-mode]').selectOption('create');await expect(d.locator('[name=siteId]')).toHaveValue('site-a');await d.locator('[name=name]').fill("Kyle's $(touch /tmp/do-not-run)");
 await expect(d.locator('pre')).toContainText('touch /tmp/do-not-run');await expect(d.locator('pre')).toContainText('--data-file');
 const download=page.waitForEvent('download');await d.getByRole('button',{name:'Download script',exact:true}).click();expect((await download).suggestedFilename()).toBe('instance-type.sh');
 await d.getByRole('button',{name:'Copy command',exact:true}).click();await expect(d.locator('.cli-status')).toContainText(/Copied|Clipboard/);
});
test('association selects different Instance Types without changing machine selection',async({page,nicoApi})=>{
 nicoApi.state.instanceTypes.push({...nicoApi.state.instanceTypes[0],id:'second-type',name:'Another pool',siteId:'site-a'});
 const d=await open(page,nicoApi,'machine-association');await d.locator('[data-cli-mode]').selectOption('create');await d.locator('[data-cli-resource]').selectOption('second-type');
 await expect(d.locator('pre')).toContainText("'machine-association' 'create'");await expect(d.locator('pre')).toContainText("'second-type'");
});
test('OS inputs load from the prepared draft and are cleared when the dialog closes',async({page,nicoApi})=>{
 nicoApi.preparedOSURL='/prepared-os.json';await page.route('**/prepared-os.json',r=>r.fulfill({json:{name:'prepared-rocky',type:'iPXE',ipxeScript:'#!ipxe\nchain ${base-url}/rocky.efi',userData:'#cloud-config\nusers: []'}}));
 const d=await open(page,nicoApi,'operating-system','tenant');await d.locator('[data-cli-mode]').selectOption('create');await expect(d.locator('[name=ipxeScript]')).toHaveValue(/base-url/);await expect(d.locator('pre')).toContainText('rocky.efi');await d.getByLabel('Close CLI dialog').click();await expect(page.locator('[name=ipxeScript]')).toHaveCount(0);
});
test('setup offers all four builds, config download, checksum and correct platform command',async({page,nicoApi})=>{
 nicoApi.developmentAuthEnabled=true;
 await page.route('**/nico-ui/cli/downloads',r=>r.fulfill({json:['darwin-arm64','darwin-amd64','linux-arm64','linux-amd64'].map(platform=>({platform,sha256:'a'.repeat(64),url:'/nico-ui/cli/downloads/'+platform}))}));
 const d=await open(page,nicoApi,'setup');await expect(d.locator('[data-cli-platform] option')).toHaveCount(4);await expect(d.locator('pre')).toContainText('shasum -a 256');
 await d.locator('[data-cli-platform]').selectOption('linux-arm64');await expect(d.locator('pre')).toContainText('sha256sum -c -');await expect(d.locator('pre')).toContainText('"name": "nico"');await expect(d.locator('pre')).not.toContainText('client_secret');
 const download=page.waitForEvent('download');await d.getByRole('button',{name:'Download config',exact:true}).click();expect((await download).suggestedFilename()).toBe('config.dante.yaml');
});
test('CLI dialog fits a narrow screen and supports keyboard dismissal',async({page,nicoApi})=>{
 await page.setViewportSize({width:390,height:844});const d=await open(page,nicoApi,'instance-type');await d.locator('[data-cli-mode]').selectOption('create');await expect(d).toBeVisible();
 expect(await d.evaluate(el=>el.scrollWidth<=el.clientWidth+1)).toBeTruthy();await page.keyboard.press('Escape');await expect(d).toHaveCount(0);
});

test('dialog columns share alignment and actions remain visible while long inputs scroll',async({page,nicoApi})=>{
 nicoApi.preparedOSURL='/prepared-os.json';await page.route('**/prepared-os.json',r=>r.fulfill({json:{name:'prepared-rocky',type:'iPXE',ipxeScript:'#!ipxe\nchain ${base-url}/rocky.efi',userData:'#cloud-config\nusers: []'}}));
 await openMockNICo(page,nicoApi,'tenant');await navigateTo(page,'onboarding');
 for(const width of [1440,1280,768,390]){
  await page.setViewportSize({width,height:900});await page.locator('[data-onboarding-cli=operating-system]').click();const d=page.getByRole('dialog');await d.locator('[data-cli-mode]').selectOption('create');
  const bounds=await d.evaluate(el=>{const b=s=>{const r=el.querySelector(s).getBoundingClientRect();return {x:r.x,y:r.y,w:r.width,bottom:r.bottom}};return {control:b('.cli-controls > .cli-field'),form:b('.cli-inputs'),preview:b('.cli-preview'),footer:b('.cli-footer'),header:b('.modal-head h2'),body:b('.cli-intro'),overflow:el.scrollWidth>el.clientWidth+1};});
  expect(bounds.overflow).toBeFalsy();expect(Math.abs(bounds.header.x-bounds.body.x)).toBeLessThan(1);
  if(width>760){expect(Math.abs(bounds.control.x-bounds.form.x)).toBeLessThan(1);expect(Math.abs(bounds.control.w-bounds.form.w)).toBeLessThan(1);expect(Math.abs(bounds.form.w-bounds.preview.w)).toBeLessThan(1);}
  expect(bounds.footer.bottom).toBeLessThanOrEqual(901);await expect(d.getByRole('button',{name:'Copy command',exact:true})).toBeInViewport();
  await d.locator('.cli-content').evaluate(el=>el.scrollTop=el.scrollHeight);await expect(d.getByRole('button',{name:'Copy command',exact:true})).toBeInViewport();await d.getByLabel('Close CLI dialog').click();
 }
});

test('every desktop onboarding action uses the same button column',async({page,nicoApi})=>{
 await page.setViewportSize({width:1280,height:900});await openMockNICo(page,nicoApi);await navigateTo(page,'onboarding');
 const positions=await page.locator('.onboarding-step-action').evaluateAll(es=>es.map(el=>{const b=el.getBoundingClientRect();return {x:b.x,w:b.width,buttons:[...el.querySelectorAll('button')].map(e=>e.getBoundingClientRect().width)}}));
 for(const p of positions){expect(Math.abs(p.x-positions[0].x)).toBeLessThan(1);expect(p.w).toBe(176);for(const width of p.buttons)expect(width).toBe(176);}
});


test('SSH is the final onboarding step and prepares the selected guest connection without API writes',async({page,nicoApi})=>{
 nicoApi.instanceSSHJumpHost='spark-sp15';nicoApi.instanceSSHHelper='/lab/ssh-instance';
 nicoApi.state.instances[0].status='Ready';nicoApi.state.instances[0].interfaces=[{ipAddresses:['7.243.100.1'],status:'Ready'}];
 const d=await open(page,nicoApi,'ssh','tenant');
 await expect(page.locator('[data-onboarding-step]').last()).toHaveAttribute('data-onboarding-step','ssh');
 await expect(d.locator('pre')).toHaveText("ssh 'rocky@7.243.100.1'");await expect(d.locator('pre')).not.toContainText('spark-sp15');
 await d.locator('[data-ssh-user]').fill('ubuntu');await expect(d.locator('pre')).toContainText('ubuntu@7.243.100.1');
 await expect(d.getByRole('button',{name:'Copy SSH command',exact:true})).toBeEnabled();
 const download=page.waitForEvent('download');await d.getByRole('button',{name:'Download SSH script',exact:true}).click();expect((await download).suggestedFilename()).toBe('ssh-instance.sh');
});
