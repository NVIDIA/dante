// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Source-backed address annotations for lesson diagrams, never the overview. */
(()=>{
'use strict';
const esc=value=>String(value).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const hostNumber=value=>window.NVL72.hosts[Number(value)-1]?Number(value):1;
const liveProfile=()=>window.DSX_WORKSHOP_CONFIG?.executionMode==='live';
function livePanel(lesson,part,value){
 if(!['host','dpu','setup','switch'].includes(lesson))return null;
 if(lesson==='switch'&&part!=='ethernet')return '';
 const number=hostNumber(value),dataPort=['p0','p1'].includes(part),pcie=part==='pcie';
 const title=dataPort?'Read the modeled fabric state':pcie?'PCIe has no IP address':'Read the workshop rack’s interfaces';
 const body=dataPort?'Port0 and Port1 carry fabric traffic. Read the DPU network configuration and health for the selected site. A successful modeled configuration does not establish guest traffic or physical forwarding.':pcie?'PCIe connects the host and DPU. Read the host PF address from the selected host’s machine interfaces; the DPU OS and DPU BMC have separate identities.':`Use the NICo API responses for Host ${number} and both attached DPUs. Host BMC, DPU BMC, DPU OS and host PF are separate endpoints. The selected equipment profile and site configuration determine their networks; read discovered interfaces and BMC details for their current addresses. Tenant interface addresses are allocated separately during instance provisioning.`;
 return `<section class="lesson-ip-assignment" aria-label="IP address assignment" data-network-profile="selected-site"><h4>${esc(title)}</h4><p>${esc(body)}</p></section>`;
}
function assignment(lesson,part){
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
 const explanation=assignment(lesson,part);
 if(explanation)return `<section class="lesson-ip-assignment"><h4>${esc(explanation.title)}</h4><p>${esc(explanation.body)}</p></section>`;
 if(!['host','dpu','setup','switch'].includes(lesson))return '';
 const tray=window.NVL72.hosts[hostNumber(value)-1];
 const endpoints=tray.dpus.map(dpu=>`<li>${esc(dpu.name)} · BMC ${esc(dpu.bmc.ip)} · OS ${esc(dpu.host.ip)} · host PF ${esc(dpu['host-pf'].ip)}</li>`).join('');
 return `<section class="lesson-network-addresses" data-network-profile="nvl72"><h4>${esc(tray.name)} · authored equipment</h4><p>Host BMC ${esc(tray.bmc.ip)}</p><ul>${endpoints}</ul></section>`;
}
function key(lesson,value,numbering){
 if(lesson!=='dpu')return '';
 const live=liveProfile(),tray=window.NVL72.hosts[hostNumber(value)-1];
 const addresses=key=>tray.dpus.map(dpu=>dpu[key].ip).join(' / ');
 const entries=[['dpu-oob','DPU OS · Out Of Band',live?'Read DPU interfaces':addresses('host')],['dpu-bmc','DPU BMC',live?'Read discovered BMC':addresses('bmc')],['p0','Port0','Read DPU network config'],['p1','Port1','Read DPU network config'],['pcie','Host PF via PCIe',live?'Read host interfaces':addresses('host-pf')]];

 return `<div class="lesson-network-key" aria-label="Port network ranges"><p>Port addressing <span>${live?'Selected site':'Authored NVL72 equipment'}</span></p>${entries.map(([part,label,address])=>`<button type="button" data-network-select="${part}" aria-label="Inspect ${esc(label)} network range">${window.HardwareNumbers.badge(part,lesson,numbering)}<span>${esc(label)}</span><code>${esc(address)}</code></button>`).join('')}</div>`;
}
window.LabNetworking={panel,key};
})();
