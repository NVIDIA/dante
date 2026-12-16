// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
'use strict';

function hostHealthy(machine){
 const health=machine?.health;
 // REST 956544eb APIMachineHealth.FromDBModel leaves empty slices nil.
 // Accept its explicit null only on the native aggregate, never absent health.
 return health?.source==='aggregate-host-health'&&
  (health.alerts===null||Array.isArray(health.alerts)&&health.alerts.length===0);
}

function dpuHealthStatus(machine,now=Date.now()){
 const health=machine?.health,observed=Date.parse(health?.observedAt);
 if(health?.source!=='forge-dpu-agent'||!Array.isArray(health.alerts)||
    health.alerts.length||!Number.isFinite(observed)||observed>now+30000)return 'invalid';
 return now-observed>300000?'stale':'healthy';
}

function dpuHealthy(machine,now=Date.now()){
 return dpuHealthStatus(machine,now)==='healthy';
}

module.exports={hostHealthy,dpuHealthy,dpuHealthStatus};
