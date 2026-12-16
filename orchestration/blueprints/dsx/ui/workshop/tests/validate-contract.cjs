// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const fs=require('node:fs'),vm=require('node:vm');const ctx={window:{}};vm.createContext(ctx);for(const file of ['assets/contract.js','assets/nvl72-inventory.js','assets/workshop-example.js','curriculum.js','day2-curriculum.js'])vm.runInContext(fs.readFileSync(file,'utf8'),ctx);
const {NICO_CONTRACT:contract,LESSONS:lessons}=ctx.window;const samples=[];for(const lesson of lessons)for(const step of lesson.ops){if(!contract.operations[step.id])throw Error('Unknown operation '+step.id);if(step.body)samples.push({lesson:lesson.id,operation:step.id,body:step.body,schema:contract.operations[step.id].schema});}
fs.writeFileSync('/tmp/dsx-contract-samples.json',JSON.stringify({samples,schemas:contract.schemas}));console.log(`${lessons.length} lessons, ${samples.length} request bodies, all operation IDs found.`);
