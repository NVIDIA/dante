// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const {hostHealthy,dpuHealthy,dpuHealthStatus}=require('./native-health.cjs');
const host={health:{source:'aggregate-host-health',observedAt:null,alerts:null}};
assert.equal(hostHealthy(host),true);
assert.equal(hostHealthy({health:{...host.health,alerts:[]}}),true);
for(const health of [undefined,null,{}, {...host.health,source:''},
 {...host.health,alerts:undefined},{...host.health,alerts:{}},
 {...host.health,alerts:[{id:'managed-network-effect',message:'modeled DPU device state is unavailable'}]}]){
 assert.equal(hostHealthy({health}),false);
}
const now=Date.parse('2026-10-28T18:00:00Z');
const dpu={health:{source:'forge-dpu-agent',observedAt:'2026-10-28T17:59:50Z',alerts:[]}};
assert.equal(dpuHealthy(dpu,now),true);
assert.equal(dpuHealthStatus(dpu,now+290000),'healthy');
assert.equal(dpuHealthStatus(dpu,now+290001),'stale');
assert.equal(dpuHealthStatus({health:{...dpu.health,alerts:[{id:'fault'}]}},now+290001),'invalid');
for(const health of [undefined,null,{}, {...dpu.health,source:''},
 {...dpu.health,alerts:null},{...dpu.health,alerts:[{id:'managed-network-effect'}]},
 {...dpu.health,observedAt:null},{...dpu.health,observedAt:'invalid'},
 {...dpu.health,observedAt:'2026-10-28T17:54:59Z'},
 {...dpu.health,observedAt:'2026-10-28T18:00:31Z'}]){
 assert.equal(dpuHealthy({health},now),false);
}
console.log('Native health acceptance regression checks passed.');
