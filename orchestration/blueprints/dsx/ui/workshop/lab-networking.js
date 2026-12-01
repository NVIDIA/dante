// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Source-backed address annotations for lesson diagrams, never the overview. */
(()=>{
'use strict';
const esc=value=>String(value).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const commit='4e48d322018c7d59f8a0aebbdb6b225b7bac5dd5';
const source=path=>'https://github.com/NVIDIA/dante/blob/'+commit+'/src/dante/pkg/dsx/'+path;
const defaults=Object.freeze({commit,oob:'192.168.50.0/24',admin:'192.168.49.0/24',torLoopback:'10.120.0.1/32',transit:'10.125.0.0/30',torTransit:'10.125.0.1/30',controlTransit:'10.125.0.2/30',loopbackStart:'10.120.0.240',loopbackEnd:'10.120.0.249'});
const refs={
 management:['Management prefixes','nico_vm/assets/adapter/core_values.py#L59'],
 leases:['Host DHCP reservations','nico_vm/assets/reference/examples/nico-local-dpf/render-stack.py#L36'],
 bmc:['BMC DHCP configuration','nico_vm/assets/nico-local/bmc/first-boot.sh#L54'],
 fabric:['ToR loopback and fabric links','nico_vm/assets/reference/examples/nico-local-dpf/fabric/first-boot.sh#L8'],
 transit:['ToR / control-plane transit','nico_vm/assets/reference/examples/nico-local-dpf/configure-service-uplink.py#L16'],
 loopbacks:['DPU loopback allocator','nico_vm/assets/adapter/core_values.py#L105'],
 ports:['Data-port L3 ownership','nico_dpf/assets/dpu/00-vm-nico-pf.network#L1']
};
const hostNumber=value=>['1','2','3'].includes(String(value))?Number(value):1;
const hostAdmin=value=>'192.168.49.'+(hostNumber(value)+4)+'/24';
const row=(label,value,note,refs)=>({label,value,note,refs});
const liveProfile=()=>window.DANTE_WORKSHOP_CONFIG?.executionMode==='live';
function livePanel(lesson,part,value){
 if(!['host','dpu','setup','switch'].includes(lesson))return null;
 if(lesson==='switch'&&part!=='ethernet')return '';
 const number=hostNumber(value),dataPort=['p0','p1'].includes(part),pcie=part==='pcie';
 const title=dataPort?'Read the modeled fabric state':pcie?'PCIe has no IP address':'Read the workshop rack’s interfaces';
 const body=dataPort?'Port0 and Port1 carry fabric traffic. Read the DPU network configuration and health for the selected site. A successful modeled configuration does not establish guest traffic or physical forwarding.':pcie?'PCIe connects the host and DPU. Read the host PF address from the selected host’s machine interfaces; the DPU OS and DPU BMC have separate identities.':`Use the NICo API responses for Host ${number} and its attached DPU. Host BMC, DPU BMC, DPU OS and host PF are separate endpoints. The prepared StratumSIM dataset and site configuration determine their networks; read discovered interfaces and BMC details for their current addresses. Tenant interface addresses are allocated separately during instance provisioning.`;
 return `<section class="lesson-ip-assignment" aria-label="IP address assignment" data-network-profile="stratumsim"><h4>${esc(title)}</h4><p>${esc(body)}</p></section>`;
}
const bmc=label=>row(label,defaults.oob,'DHCP-assigned. Read this controller’s current lease from Site Explorer; there is no fixed per-host BMC address in this profile.',['management','bmc']);
const host=value=>row('Host '+hostNumber(value)+' · host PF',hostAdmin(value),'Boot/admin DHCP reservation within '+defaults.admin+'. The DPU-local DHCP path serves the host PF. Tenant addresses are assigned separately.',['leases']);
const dpuOob=()=>row('DPU OS · Out Of Band',defaults.oob,'Management DHCP lease, distinct from the DPU BMC lease. Check the discovered DPU interface for the current IP.',['management']);
const loopback=()=>row('DPU fabric loopback pool',defaults.loopbackStart+'–'+defaults.loopbackEnd,'Allocated by DSX Services. This pool identifies fabric loopbacks; it is not a fixed IPv4 subnet assigned to each Port0/Port1 connector.',['loopbacks']);
const port=label=>row(label,'HBN-managed · no fixed IPv4','The DPU OS leaves these data PFs unnumbered. HBN service networking owns L3; fabric peering uses IPv6 link-local addresses. Tenant prefixes are separate from the underlay.',['ports','fabric']);
const tor=()=>[
 row('ToR · loopback / VTEP',defaults.torLoopback,'A single loopback address, not the address of every switch port.',['fabric']),
 row('ToR · cp-uplink',defaults.torTransit,'Service-transit link '+defaults.transit+'; the existing control-plane host uses '+defaults.controlTransit+'. The transit is configurable.',['transit'])
];
function rows(lesson,part,value){
 if(lesson==='host'){
  if(['host-bmc','host-oob','host-discover','host-expected'].includes(part))return [bmc('Host BMC · Out Of Band')];
  return [host(value),bmc('Host BMC · Out Of Band')];
 }
 if(lesson==='dpu'){
  if(part==='dpu-bmc')return [bmc('DPU BMC · Out Of Band')];
  if(['dpu-oob','dpu-discovery'].includes(part))return [dpuOob(),bmc('DPU BMC · Out Of Band')];
  if(['p0','p1'].includes(part))return [port(part==='p0'?'Port0 · data PF':'Port1 · data PF'),loopback()];
  if(part==='pcie')return [host(value),row('PCIe connector','No IP subnet','PCIe connects the host and DPU. The host PF exposed through that device has the boot/admin address shown above.',['ports','leases'])];
  return part==='dpu-interfaces'?[dpuOob(),bmc('DPU BMC · Out Of Band'),port('Port0 / Port1'),host(value),loopback()]:[dpuOob(),loopback()];
 }
 if(lesson==='setup'){
  if(part==='ethernet')return tor();
  if(part.startsWith('pair-'))return [host(part.slice(-1)),bmc('Host BMC + DPU BMC'),dpuOob()];
  return [row('Out Of Band · BMCs + DPU OS',defaults.oob,'Each endpoint receives a distinct management DHCP lease.',['management','bmc']),row('Host boot / admin',defaults.admin,'Host 1: 192.168.49.5; Host 2: 192.168.49.6; Host 3: 192.168.49.7.',['leases']),...tor()];
 }
 if(lesson==='switch'&&part==='ethernet')return tor();
 return [];
}
function assignment(lesson,part,value){
 const number=hostNumber(value),address=hostAdmin(value);
 const hostAssignment={title:'DHCP reservation for the host',body:`DSX Simulation Lab reserves ${address} for Host ${number}’s MAC address. The host still requests it through DHCP on its PF (Physical Function) interface; the DPU-local DHCP service supplies the lease. /24 is the subnet mask. A later tenant instance receives addresses from its tenant network, separately from this boot/admin reservation.`};
 const management={title:'Lab profile: DHCP assigns the management IP',body:'In this vmctl/DPF profile, the controller requests a DHCP lease on 192.168.50.0/24; this is a lab default, not a required NVIDIA subnet. This label names the management subnet; it is not the controller’s individual address. DHCP assigns a distinct address to each MAC, and DSX Services discover that address through Site Explorer. Check the discovered endpoint for the current IP.'};
 if(lesson==='host')return ['host-bmc','host-oob','host-discover','host-expected'].includes(part)?management:hostAssignment;
 if(lesson==='dpu'){
  if(part==='dpu-bmc')return management;
  if(['dpu-oob','dpu-discovery'].includes(part))return {title:'One management connection, separate IPs',body:'The reference BlueField management connector serves two endpoints: the DPU OS and the DPU BMC. Each has its own MAC and DHCP lease on 192.168.50.0/24. /24 describes the shared management subnet; it does not mean both endpoints use the same IP. Read their discovered interfaces to find the individual addresses.'};
  if(['p0','p1'].includes(part))return {title:'HBN owns the fabric addressing',body:'Port0 and Port1 carry fabric traffic; DSX Simulation Lab does not set one fixed DPU-OS IPv4 address on each connector. Host-Based Networking (HBN) owns L3 in its service context, with IPv6 link-local peering on the fabric. DSX Services allocate DPU loopbacks from 10.120.0.240–10.120.0.249. Tenant interface IPs come from the tenant network, not that loopback pool.'};
  if(part==='pcie')return {title:'The host interface has the IP; PCIe does not',body:`PCIe is the internal hardware bus, so the connector has no IP address. The networking device exposes a host PF interface, which receives the reserved boot/admin DHCP address ${address}. The DPU OS and DPU BMC have their own management leases. A tenant interface is assigned separately when an instance is provisioned.`};
  return {title:'Management, fabric and tenant addresses',body:'The DPU OS receives a management DHCP lease on 192.168.50.0/24. DSX Services separately allocate a fabric loopback from 10.120.0.240–10.120.0.249. That loopback identifies the DPU in the routed fabric; it is not a fixed Port0/Port1 address. Host boot/admin and tenant interface addresses serve different purposes.'};
 }
 if((lesson==='switch'||lesson==='setup')&&part==='ethernet')return {title:'DSX Simulation Lab configures the ToR addresses',body:'The ToR boot script sets 10.120.0.1/32 as its loopback/VTEP: /32 means one address, used to identify the switch and VXLAN tunnel endpoint. DSX Simulation Lab configures cp-uplink as 10.125.0.1/30 and the control-plane host as 10.125.0.2/30. /30 provides the two usable peer addresses on this transit link. These are configured addresses, not DHCP leases.'};
 if(lesson==='setup')return part.startsWith('pair-')?assignment('host','host',part.slice(-1)):{title:'Each network has its own assignment method',body:'BMCs and DPU operating systems use DHCP on the Out Of Band subnet 192.168.50.0/24. The host boot/admin subnet is 192.168.49.0/24, with reserved host addresses .5, .6 and .7. /24 describes a whole subnet. The ToR uses configured loopback and transit addresses; tenant IPs are allocated later from tenant networks.'};
 if(lesson==='cloud'){
  if(part==='ipblock')return {title:'Address space is allocated before individual IPs',body:'The provider owns a source IP Block. A tenant allocation grants a smaller block from that space; its prefix and prefixLength describe the resulting CIDR range. A block is a pool of addresses, not one machine’s IP. Use the tenant-owned block returned by DSX Services when creating the network.'};
  if(['vpc','prefix','routing'].includes(part))return {title:'The tenant network supplies the address range',body:'A VPC defines the tenant’s network scope. FNN uses a VPC Prefix drawn from a tenant IP Block; Ethernet Virtualizer uses a Subnet, while Flat requires autoNetwork: true on eligible zero-DPU/NIC-mode hosts with operator-prepared HostInband segments. Read the returned prefix and gateway fields for the selected model. These are separate from the lab’s management and boot/admin subnets.'};
  if(['interface','addresses'].includes(part))return {title:'DSX Services report the assigned interface IP',body:'During instance provisioning, DSX Services assign interface addresses from the selected tenant network. A supported explicit attachment can request a particular address, but it must fit that network and be available. Read the interface’s ipAddresses and macAddress from the API response. The BMC lease and DPU fabric loopback identify different endpoints.'};
  if(part==='dns')return {title:'DHCP assigns settings; DNS resolves names',body:'DHCP supplies an interface’s address, prefix and other configured network settings. DNS maps a name to an address; creating a DNS record does not assign that address to the interface. Use the instance interface’s reported IP for tenant access, and keep BMC and DPU management leases separate.'};
 }
 return null;
}
function panel(lesson,part,value){
 if(liveProfile()){const live=livePanel(lesson,part,value);if(live!==null)return live;}
 const entries=rows(lesson,part,value),explanation=assignment(lesson,part,value);
 const intro=explanation?`<section class="lesson-ip-assignment" aria-label="IP address assignment"><h4>${esc(explanation.title)}</h4><p>${esc(explanation.body)}</p></section>`:'';
 if(!entries.length)return intro;
 const sources=[...new Set(entries.flatMap(item=>item.refs))];
 return intro+`<details class="lesson-network-addresses" aria-label="Lab network addressing" data-network-profile="vmctl-dpf"><summary>Lab addressing · <code>${esc(entries[0].value)}</code><span>vmctl + DPF defaults</span></summary><dl>${entries.map(item=>`<div><dt>${esc(item.label)}</dt><dd><code>${esc(item.value)}</code><p>${esc(item.note)}</p></dd></div>`).join('')}</dl><details class="lab-network-source"><summary>Address source &amp; lab overrides</summary><p>DSX Simulation Lab main <code>${commit.slice(0,12)}</code>. These are configuration defaults, not a live lease lookup or the browser workbench’s simulated response. Use the generated workspace and discovered inventory for a particular deployment. StratumSIM datasets can use different addresses.</p>${sources.map(key=>`<a href="${source(refs[key][1])}" target="_blank" rel="noopener noreferrer">${esc(refs[key][0])} ↗</a>`).join('')}</details></details>`;
}
function key(lesson,value,numbering){
 if(lesson!=='dpu')return '';
 const live=liveProfile(),entries=live?[['dpu-oob','DPU OS · Out Of Band','Read DPU interfaces'],['dpu-bmc','DPU BMC','Read discovered BMC'],['p0','Port0','Read DPU network config'],['p1','Port1','Read DPU network config'],['pcie','Host PF via PCIe','Read host interfaces']]:[['dpu-oob','DPU OS · Out Of Band',defaults.oob+' · DHCP'],['dpu-bmc','DPU BMC',defaults.oob+' · DHCP'],['p0','Port0','HBN · no fixed IPv4'],['p1','Port1','HBN · no fixed IPv4'],['pcie','Host PF via PCIe',hostAdmin(value)+' · boot/admin']];
 return `<div class="lesson-network-key" aria-label="Port network ranges"><p>Port addressing <span>${live?'StratumSIM · selected site':'vmctl + DPF defaults'}</span></p>${entries.map(([part,label,address])=>`<button type="button" data-network-select="${part}" aria-label="Inspect ${esc(label)} network range">${window.HardwareNumbers.badge(part,lesson,numbering)}<span>${esc(label)}</span><code>${esc(address)}</code></button>`).join('')}</div>`;
}
window.LabNetworking={defaults,hostAdmin,panel,key};
})();
