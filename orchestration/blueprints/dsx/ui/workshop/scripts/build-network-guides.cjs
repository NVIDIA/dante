// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Render the authored networking guide; no lab deployment or device configuration. */
'use strict';
const fs=require('node:fs'),path=require('node:path'),{pathToFileURL}=require('node:url');
const root=path.resolve(__dirname,'..'),source=path.join(root,'labs/networking/east-west.md');
(async()=>{
 const {marked}=await import(pathToFileURL(process.env.MARKED_MODULE||require.resolve('marked')));
 const markdown=fs.readFileSync(source,'utf8');
 const header=markdown.match(/^<!-- (SPDX-FileCopyrightText: [^\r\n]+) -->\r?\n<!-- (SPDX-License-Identifier: [^\r\n]+) -->\r?\n/);
 if(!header)throw new Error('Missing SPDX header in '+source);
 let body=marked.parse(markdown.slice(header[0].length));
 body=body.replace(/<h([1-3])>(.*?)<\/h\1>/g,(_,level,title)=>`<h${level} id="${title.replace(/<[^>]*>/g,'').toLowerCase().replace(/[^a-z0-9]+/g,'-').replace(/^-|-$/g,'')}">${title}</h${level}>`);
 const html=`<!doctype html>
<!--
${header[1]}
${header[2]}
-->
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>NVL72 east–west exercise · DSX Simulation Lab</title><style>
 :root{color-scheme:light}*{box-sizing:border-box}body{margin:0;background:#fff;color:#172018;font:17px/1.65 system-ui,sans-serif}main{max-width:1000px;margin:auto;padding:32px 28px 80px}h1{font-size:36px;line-height:1.2}h2{margin-top:42px;border-top:1px solid #d3dbd1;padding-top:22px}h3{margin-top:28px}a{color:#386500}p,li{overflow-wrap:anywhere}li{margin:8px 0}pre{background:#f2f6ef;border:1px solid #c0cbb9;border-radius:6px;padding:18px;font:14px/1.8 ui-monospace,monospace;white-space:pre-wrap;overflow-wrap:anywhere;overflow:auto}code{font:14px/1.6 ui-monospace,monospace}table{border-collapse:collapse;width:100%;font-size:15px}th,td{padding:12px;text-align:left;vertical-align:top;border-bottom:1px solid #d3dbd1;overflow-wrap:anywhere}.toolbar{display:flex;gap:20px;flex-wrap:wrap;padding:16px;background:#eff5e8;border:1px solid #c0cbb9;border-radius:6px}.intro{color:#52604f}@media(max-width:600px){main{padding:24px 16px}h1{font-size:29px}table{display:block;overflow:auto}}
 </style><main><p class="intro">DSX SIMULATION LAB · DAY 2 NETWORKING</p><nav class="toolbar"><a href="../../#tenant-reachability">Return to the course</a></nav>${body}</main></html>`;
 for(const file of ['labs/networking/east-west.html','assets/guides/east-west.html']){
  fs.mkdirSync(path.dirname(path.join(root,file)),{recursive:true});
  fs.writeFileSync(path.join(root,file),html);
 }
 console.log('Built the source and browser versions of the NVL72 networking guide.');
})().catch(error=>{console.error(error);process.exit(1)});
