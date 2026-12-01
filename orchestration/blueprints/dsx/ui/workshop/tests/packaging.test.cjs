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
test('desktop default is portable; snapshots remain separately pinned',()=>{
 const ctx={window:{DANTE_WORKSHOP_CONFIG:{agentWorkspace:'/work/dante/src/dsx/workshop'}}};
 vm.runInNewContext(fs.readFileSync(path.join(root,'assets/ai-skills/manifest.js'),'utf8'),ctx);
 assert.equal(ctx.window.AI_LAUNCH_DEFAULTS.workspace,'/work/dante/src/dsx/workshop');
 vm.runInNewContext(fs.readFileSync(path.join(root,'assets/deployment.js'),'utf8'),ctx);
 assert.match(ctx.window.DSX_DEPLOYMENT.observedAt,/^2026-10-17/);
 assert.ok(ctx.window.DSX_DEPLOYMENT.observations);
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
 assert.ok(files.includes('day2-networking.js'));
 assert.ok(files.includes('assets/guides/east-west.html'));
 const guide=fs.readFileSync(path.join(root,'assets/guides/east-west.html'),'utf8');
 assert.match(guide,/workshop-ew-block/);
 for(const match of guide.matchAll(/href="([^"#]+)"/g)){
  const target=match[1];if(/^[a-z]+:/.test(target))continue;
  const resolved=new URL(target,'https://example.invalid/dsx-workshop/assets/guides/east-west.html');
  if(resolved.pathname==='/dsx-workshop/')continue;
  assert.ok(files.includes(resolved.pathname.replace('/dsx-workshop/','')),`unserved guide link ${target}`);
 }
});
