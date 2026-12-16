// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {test}=require('node:test'),assert=require('node:assert/strict');
const fs=require('node:fs'),path=require('node:path'),vm=require('node:vm');
const root=path.resolve(__dirname,'..');
test('site and provider checks are part of their consuming lessons and downloads match the curriculum',()=>{
 const ctx={window:{}};
 for(const file of ['assets/nvl72-inventory.js','curriculum.js','assets/ai-skills/manifest.js'])
  vm.runInNewContext(fs.readFileSync(path.join(root,file),'utf8'),ctx);
 const {LESSONS,AI_SKILLS}=ctx.window;
 assert.deepEqual([0,1,2].map(day=>LESSONS.filter(l=>l.day===day).length),[6,4,0]);
 assert.deepEqual(Object.keys(AI_SKILLS),Array.from(LESSONS,l=>l.id));
 assert.equal(LESSONS.at(-1).id,'capstone');
 const firstReads=id=>Array.from(LESSONS.find(l=>l.id===id).ops.slice(0,2),op=>op.id);
 assert.deepEqual(firstReads('host'),['get-all-expected-rack','create-expected-rack']);
 assert.deepEqual(firstReads('capacity'),['get-current-infrastructure-provider','get-current-tenant']);
 const bundle=JSON.parse(fs.readFileSync(path.join(root,'bundle-manifest.json')));
 const downloads=bundle.filter(name=>name.endsWith('.zip')).map(name=>path.basename(name)).sort();
 assert.deepEqual(downloads,Object.values(AI_SKILLS).map(skill=>path.basename(skill.path)).sort());
 const rack=ctx.window.NVL72;
 for(const [lesson,kind,device,serialKey] of [
  ['host','expected-machine',rack.hosts[0],'chassisSerialNumber'],
  ['switch','expected-switch',rack.nvlink[0],'switchSerialNumber'],
  ['power','expected-power-shelf',rack.shelves[0],'shelfSerialNumber']
 ]){
  const example=LESSONS.find(step=>step.id===lesson).ops.find(op=>op.id==='create-'+kind).body;
  assert.equal(example[serialKey],device.serial);
  assert.equal(example.bmcMacAddress,device.bmc.mac);
  assert.equal(example.rackId,rack.rack);
  if(lesson==='host')assert.deepEqual(example.fallbackDPUSerialNumbers,device.dpus.map(card=>card.serial));
 }
 for(const {path:file,bytes} of Object.values(AI_SKILLS)){
  assert.ok(bundle.includes(file));assert.equal(fs.statSync(path.join(root,file)).size,bytes);
 }
});
