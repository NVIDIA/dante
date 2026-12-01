// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
'use strict';
const {test}=require('node:test'),assert=require('node:assert/strict');
const {verifyDpfEvidence}=require('./dpf-readiness.cjs');
const now=Date.now(),hosts=[1,2,3].map(i=>({id:'host-'+i})),dpus=[1,2,3].map(i=>({id:'dpu-'+i}));
function fixture(){return {source:'nico-native-and-dpf-kubernetes',siteId:'site',observedAt:new Date(now).toISOString(),coreNamespaceUID:'owned-core',hosts:hosts.map(h=>({...h,dpf:{enabled:true,used_for_ingestion:true}})),dpus:dpus.map(d=>({machineId:d.id,uid:d.id,namespace:'workshop-dpf',name:d.id,generation:2,observedGeneration:2,phase:'Ready',conditions:['Ready','OSInstalled','DPUClusterReady'].map(type=>({type,status:'True',observedGeneration:2}))}))};}
test('DPF acceptance requires native ingestion and current DPF readiness for the same three hosts',()=>{
 assert.equal(verifyDpfEvidence(fixture(),'site',hosts,dpus,now).dpus,3);
 for(const mutate of [
  e=>e.siteId='other',e=>e.observedAt=new Date(now-300001).toISOString(),
  e=>e.hosts[0].dpf.used_for_ingestion=false,e=>e.hosts[0].dpf.enabled=false,
  e=>e.hosts[0].id='foreign-host',e=>e.dpus[0].machineId='foreign-dpu',
  e=>e.dpus[0].phase='Installing',e=>e.dpus[0].generation=3,
  e=>e.dpus[0].conditions[0].status='False',e=>e.dpus[0].conditions[0].observedGeneration=1,
  e=>e.dpus.pop(),e=>delete e.coreNamespaceUID,
 ]){const e=fixture();mutate(e);assert.throws(()=>verifyDpfEvidence(e,'site',hosts,dpus,now));}
});
test('stock DPF preserves completed installation generations when the service chain becomes operational',()=>{
 const e=fixture(),d=e.dpus[0];
 d.conditions[1].observedGeneration=1;
 assert.throws(()=>verifyDpfEvidence(e,'site',hosts,dpus,now));
 d.operationalReady='True';
 assert.equal(verifyDpfEvidence(e,'site',hosts,dpus,now).dpus,3);
 d.operationalReady='False';
 assert.throws(()=>verifyDpfEvidence(e,'site',hosts,dpus,now));
 d.operationalReady='True';
 d.conditions[1].observedGeneration=3;
 assert.throws(()=>verifyDpfEvidence(e,'site',hosts,dpus,now));
});
