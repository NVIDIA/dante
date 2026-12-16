// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {test}=require('node:test'),assert=require('node:assert/strict');
const fs=require('node:fs'),path=require('node:path'),vm=require('node:vm');
const root=path.resolve(__dirname,'..'),files=JSON.parse(fs.readFileSync(path.join(root,'bundle-manifest.json')));
test('browser bundle excludes authoring files and media',()=>{
 for(const name of files){
  assert.ok(fs.statSync(path.join(root,name)).isFile());
  assert.doesNotMatch(name,/^(docs|labs|scripts|tests|recordings)\//);
  assert.doesNotMatch(name,/preview-|\.(pdf|mp4|mov|webm)$/);
 }
 for(const file of ['index.html','config.js','LICENSE','NOTICE','PROVENANCE.json'])assert.ok(files.includes(file));
});
test('desktop default is portable and the course excludes captured site data',()=>{
 const ctx={window:{DSX_WORKSHOP_CONFIG:{agentWorkspace:'/work/dante/src/dsx/workshop'}}};
 vm.runInNewContext(fs.readFileSync(path.join(root,'assets/ai-skills/manifest.js'),'utf8'),ctx);
 assert.equal(ctx.window.AI_LAUNCH_DEFAULTS.workspace,'/work/dante/src/dsx/workshop');
 assert.ok(!files.includes('assets/deployment.js'));
});
test('HTML static dependencies exist in the curated bundle',()=>{
 const html=fs.readFileSync(path.join(root,'index.html'),'utf8');
 for(const match of html.matchAll(/(?:src|href)="([^"#]+)"/g)){
  const name=match[1].split('?')[0];if(name.startsWith('/')||/^[a-z]+:/.test(name))continue;
  assert.ok(files.includes(name),`missing ${name}`);
 }
});

test('networking bundle excludes removed external appliance tooling',()=>{
 for(const name of files){
  assert.doesNotMatch(name,/gns3/i,'no retired appliance asset is served');
  if(/\.(?:js|css|html|json|txt|md)$/.test(name)){
   assert.doesNotMatch(fs.readFileSync(path.join(root,name),'utf8'),/gns3/i,`stale appliance reference in ${name}`);
  }
 }
 const html=fs.readFileSync(path.join(root,'index.html'),'utf8');
 assert.doesNotMatch(html,/day2-/);
 assert.ok(files.every(name=>!name.startsWith('day2-')&&name!=='assets/guides/east-west.html'));
});
