// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');

function verifyDpfEvidence(evidence,siteId,hosts,dpus,now=Date.now()){
 assert.equal(evidence?.siteId,siteId,'DPF evidence belongs to another site');
 assert.equal(evidence?.source,'nico-native-and-dpf-kubernetes','DPF evidence requires native NICo and DPF observations');
 const observed=Date.parse(evidence.observedAt);
 assert.ok(Number.isFinite(observed)&&observed<=now+30000&&now-observed<=300000,'DPF evidence is missing or stale');
 assert.ok(evidence.coreNamespaceUID,'DPF evidence requires the owned Core namespace identity');
 const expectedHosts=hosts.map(h=>h.id).sort(),expectedDPUs=dpus.map(d=>d.id).sort();
 assert.ok(expectedHosts.length&&expectedDPUs.length,'DPF verification requires discovered hosts and DPUs');
 assert.deepEqual((evidence.hosts||[]).map(h=>h.id).sort(),expectedHosts,'Native DPF hosts differ from course hosts');
 assert.ok(evidence.hosts.every(h=>h.dpf?.enabled===true&&h.dpf?.used_for_ingestion===true),'Every host must have actually completed DPF ingestion');
 assert.deepEqual((evidence.dpus||[]).map(d=>d.machineId).sort(),expectedDPUs,'DPF resources differ from course DPUs');
 for(const dpu of evidence.dpus){
  assert.ok(dpu.uid&&dpu.namespace&&dpu.name,'DPF resource identity is missing');
  assert.ok(Number.isInteger(dpu.generation)&&dpu.generation>0&&dpu.observedGeneration===dpu.generation,'DPF resource generation has not reconciled');
  assert.equal(dpu.phase,'Ready','DPF provisioning has not completed');
  const ready=dpu.conditions?.find(c=>c.type==='Ready');
  assert.ok(ready?.status==='True'&&ready.observedGeneration===dpu.generation,'DPF Ready condition must match the current generation');
  if(Object.hasOwn(dpu,'operationalReady'))assert.equal(dpu.operationalReady,'True','DPF services have not reached OperationalReady');
  // Stock DPF retains the generation at which installation and cluster join finished.
  for(const type of ['OSInstalled','DPUClusterReady']){
   const step=dpu.conditions.find(c=>c.type===type);
   assert.ok(step?.status==='True'&&Number.isInteger(step.observedGeneration)&&step.observedGeneration>0&&
    (step.observedGeneration===dpu.generation||step.observedGeneration<dpu.generation&&dpu.operationalReady==='True'),
    `${dpu.namespace}/${dpu.name}: ${type}=${step?.status ?? 'missing'} (${step?.reason || 'no reason recorded'}, condition generation ${step?.observedGeneration ?? 'unknown'}, DPU generation ${dpu.generation})`);
  }
 }
 return {hosts:expectedHosts.length,dpus:expectedDPUs.length,observedAt:evidence.observedAt};
}
module.exports={verifyDpfEvidence};
