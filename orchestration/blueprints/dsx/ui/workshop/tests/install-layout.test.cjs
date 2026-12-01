// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {test}=require('node:test'),assert=require('node:assert/strict');
const fs=require('node:fs'),path=require('node:path'),vm=require('node:vm'),{spawnSync}=require('node:child_process');
const root=path.resolve(__dirname,'..');
test('installation commands use the orchestration layout and selected blueprint image',()=>{
 const context={window:{HardwareNumbers:{register(){}}}};
 for(const file of ['assets/contract.js','curriculum.js','install-lab.js'])vm.runInNewContext(fs.readFileSync(path.join(root,file),'utf8'),context);
 const install=context.window.InstallLab;
 for(let i=0;i<5;i++){
  const command=install.command(i);
  assert.equal(spawnSync('bash',['-n'],{input:command,encoding:'utf8'}).status,0,'command '+i+' parses');
  assert.doesNotMatch(command,/(?:^|\n)(?:cp|test -f) docs\/examples\//);
  assert.doesNotMatch(command,/Dockerfile\.dante|dante-local-run/);
 }
 assert.match(install.command(1),/just container-blueprint dsx linux\/arm64/);
 assert.match(install.command(1),/just load-blueprint dsx/);
 assert.match(install.command(2),/nico-simulator-factory\/workshop\.yaml/);
 assert.match(install.command(3),/dante-dsx:local/);
 assert.match(install.command(2),/global.dsx_workshop.inventory_file: factory-expected.json/);
});
