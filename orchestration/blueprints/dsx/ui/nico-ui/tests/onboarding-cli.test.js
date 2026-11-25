// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const test = require('node:test');
const assert = require('node:assert/strict');
const {execFileSync} = require('node:child_process');
const cli = require('../onboarding-cli');
const ctx = {site:{id:'site-a',name:'Lab',capabilities:{nativeNetworking:true}},tenantId:'tenant-a',tenantOrg:'test-org',organization:'test-org',origin:'http://localhost:8890',runtime:{nicoApiBasePath:'/proxy/nico-rest/',developmentAuthEnabled:true},data:{
 instanceTypes:[{id:'type-a',siteId:'site-a',status:'Ready'}],
 machines:[{id:'machine-a',siteId:'site-a',status:'Ready'},{id:'other-machine',siteId:'site-b',status:'Ready'}],
 vpcs:[{id:'vpc-a',siteId:'site-a',tenantId:'tenant-a',status:'Ready',networkVirtualizationType:'FNN'}],
 ipBlocks:[{id:'root',siteId:'site-a',isRoot:true,prefixLength:24,status:'Ready'},{id:'block-a',siteId:'site-a',tenantId:'tenant-a',prefixLength:26,status:'Ready'}],
 vpcPrefixes:[{id:'prefix-a',siteId:'site-a',vpcId:'vpc-a',status:'Ready'}],
 operatingSystems:[{id:'os-a',tenantId:'tenant-a',status:'Ready'}]
}};
test('every onboarding step has a command definition',()=>assert.equal(Object.keys(cli.definitions).length,16));
test('uses selected site and tenant; controller steps are read only',()=>{
 assert.deepEqual(cli.buildPlan(ctx,'ip-block','verify','',{}).args,['ip-block','list','--site-id','site-a','--all']);
 assert.throws(()=>cli.buildPlan(ctx,'site','create','',{}),/controller/);
 assert.deepEqual(cli.defaults(ctx,'machine-association').machineIds,['machine-a']);
 assert.equal(cli.defaults(ctx,'network-allocation').allocationConstraints[0].resourceTypeId,'root');
});
test('association uses its real CLI subcommand with flags before positional ID',()=>{
 assert.deepEqual(cli.buildPlan(ctx,'machine-association','create','type-a',{machineIds:['machine-a']}).args,['instance-type','machine-association','create','--data-file','-','type-a']);
 assert.throws(()=>cli.buildPlan(ctx,'machine-association','create','type-a',{machineIds:['other-machine']}),/unassociated/);
});
test('FNN and Ethernet use different address-space bodies and commands',()=>{
 const body=cli.defaults(ctx,'address-space');assert.equal(body.ipBlockId,'block-a');assert.equal(cli.buildPlan(ctx,'address-space','create','',body).args[0],'vpc-prefix');
 const ethernet=structuredClone(ctx);ethernet.data.vpcs[0].networkVirtualizationType='ETHERNET_VIRTUALIZER';
 const classic=cli.defaults(ethernet,'address-space');assert.equal(classic.ipv4BlockId,'block-a');assert.equal(cli.buildPlan(ethernet,'address-space','create','',classic).args[0],'subnet');
});
test('launch requires capacity and interfaces from the selected VPC',()=>{
 const body=cli.defaults(ctx,'instance');assert.equal(body.interfaces[0].vpcPrefixId,'prefix-a');assert.equal(cli.buildPlan(ctx,'instance','create','',body).args[0],'instance');
 assert.throws(()=>cli.buildPlan(ctx,'instance','create','',{...body,machineId:'machine-a'}),/exactly one/);
 assert.throws(()=>cli.buildPlan(ctx,'instance','create','',{...body,interfaces:[{vpcPrefixId:'wrong'}]}),/selected VPC/);
});
test('shell quoting preserves substitutions, apostrophes and multiline JSON literally',()=>{
 const value="O'Reilly $(exit 91) `exit 92`\n${base-url}\nEOF";
 assert.equal(execFileSync('/bin/sh',['-c',`printf '%s' ${cli.quote(value)}`],{encoding:'utf8'}),value);
 const command=cli.command({args:['site','get',value],body:null});assert.match(command,/--config "\$HOME\/\.nico\/config.dante.yaml"/);
});
test('prepared credentials are create-only and duplicate machines are blocked',()=>{
 const prepared={...ctx,preparedMachine:{chassisSerialNumber:'serial-a',bmcMacAddress:'00:01:02:03:04:05',defaultBmcPassword:"quoted'password"}};
 const body=cli.defaults(prepared,'expected-machine');assert.equal(body.defaultBmcPassword,"quoted'password");
 assert.equal(cli.buildPlan(prepared,'expected-machine','verify','existing',body).body,null);
 assert.throws(()=>cli.buildPlan({...prepared,data:{...ctx.data,expectedMachines:[{chassisSerialNumber:'serial-a'}]}},'expected-machine','create','',body),/already declared/);
});
test('setup has a non-secret proxy marker, correct API name, checksum and overwrite guard',()=>{
 const config=JSON.parse(cli.config(ctx));assert.equal(config.api.name,'nico');assert.equal(config.auth.token,'dante-development-proxy');
 const script=cli.setupCommand(ctx,{platform:'darwin-arm64',url:'/nico-ui/cli/downloads/darwin-arm64',sha256:'a'.repeat(64)});
 assert.match(script,/shasum -a 256 -c -/);assert.match(script,/if \[ -e/);assert.match(script,/umask 077/);
 assert.doesNotThrow(()=>execFileSync('/bin/sh',['-n'],{input:script}));
 assert.deepEqual(JSON.parse(cli.config({...ctx,runtime:{developmentAuthEnabled:false}})).auth,{});
});


test('final SSH command follows the selected Instance address and keeps the lab key on its host',()=>{
 const instance={id:'instance-a',status:'Ready',interfaces:[{ipAddresses:['7.243.100.1','7.243.100.2']}]};
 const routed={...ctx,runtime:{instanceSSHJumpHost:'spark-sp15',instanceSSHHelper:'/lab/ssh-instance'}};
 assert.equal(cli.sshCommand(routed,instance,'7.243.100.2','rocky'),"ssh 'rocky@7.243.100.2'");
 assert.equal(cli.sshCommand(ctx,instance,'7.243.100.1','rocky'),"ssh 'rocky@7.243.100.1'");
 assert.throws(()=>cli.sshCommand(routed,instance,'7.243.100.99','rocky'),/Select an address/);
 assert.throws(()=>cli.sshCommand(routed,instance,'7.243.100.1','root;bad'),/username/);
 assert.throws(()=>cli.sshCommand(routed,{...instance,status:'Pending'},'7.243.100.1','rocky'),/Ready/);
});
