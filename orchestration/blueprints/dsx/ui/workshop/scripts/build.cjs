// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
'use strict';
const fs = require('node:fs'), path = require('node:path');
const root = path.resolve(__dirname, '..');
const files = JSON.parse(fs.readFileSync(path.join(root, 'bundle-manifest.json'), 'utf8'));
if (new Set(files).size !== files.length) throw new Error('Duplicate bundle entry');
for (const file of files) {
  if (path.isAbsolute(file) || file.split('/').includes('..') || !/^(?:[^/]+\.(?:html|js|css|json)|LICENSE[^/]*|NOTICE|assets\/)/.test(file) || /(?:^|\/)(?:docs|scripts|tests|preview-[^/]*)(?:\/|$)/.test(file)) throw new Error(`Invalid browser asset: ${file}`);
  if (!fs.lstatSync(path.join(root,file)).isFile()) throw new Error(`Not a regular asset: ${file}`);
}
const outputs = [path.join(root,'dist')];
if (process.argv.includes('--embed')) outputs.push(path.resolve(root,'../../dante/pkg/dsx/workshop/dist'));
for (const output of outputs) {
  fs.rmSync(output,{recursive:true,force:true});
  for (const file of files) {
    const target = path.join(output,file); fs.mkdirSync(path.dirname(target),{recursive:true});
    fs.copyFileSync(path.join(root,file),target);
  }
}
console.log(`Built ${files.length} allowlisted workshop assets`);
