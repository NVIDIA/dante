// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Explain the authored Linux commands. No network state is inspected or changed. */
(()=>{
'use strict';
const e=value=>String(value).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const box=(title,name,body,kind='')=>`<div class="linux-route-box ${kind}"><strong>${e(title)}</strong><code>${e(name)}</code>${body}</div>`;
const address=(value,port='')=>`<span class="linux-route-address">${e(value)}</span>${port?`<small>${e(port)}</small>`:''}`;
const key=items=>`<details class="linux-route-command-key"><summary>Commands → diagram</summary><dl class="linux-route-key">${items.map(([command,meaning])=>`<div><dt><code>${e(command)}</code></dt><dd>${e(meaning)}</dd></div>`).join('')}</dl></details>`;
const wire=(label='')=>`<div class="linux-route-wire" aria-hidden="true"></div>${label?`<p class="linux-route-link-label">${e(label)}</p>`:''}`;
function shared(activity){
 const adding=['tenant-edge','change-stage'].includes(activity.id),removing=['tenant-evidence','change-rollback'].includes(activity.id);
 const edgeNote=adding?'This action adds the client route':removing?'This action removes the client route':'No client route in the starting setup';
 return `<div class="linux-route-shared" data-route-scene="shared">
  <div class="linux-route-client">${box('Management client','dsx-net-oob',address('192.0.2.10/24','eth0'))}</div>
  ${wire('192.0.2.0/24 · virtual Ethernet cable')}
  ${box('Linux gateway','dsx-net-rtr',`<small>dsx-r-oob · 192.0.2.1/24</small><p>IPv4 forwarding enabled</p><div class="linux-route-ports"><span><code>dsx-r-svc</code>${address('198.51.100.1/24')}</span><span><code>dsx-r-edge</code>${address('203.0.113.1/24')}</span></div>`,'linux-route-gateway')}
  <div class="linux-route-branches">
   <div>${wire('198.51.100.0/24')}${box('Service probe','dsx-net-svc',address('198.51.100.10/24','eth0 · HTTP :8080'))}</div>
   <div class="${adding?'':'linux-route-conditional'}">${wire('203.0.113.0/24')}${box('External probe','dsx-net-edge',address('203.0.113.10/24','eth0 · HTTP :8080'))}</div>
  </div>
  <p class="linux-route-state"><strong>External access:</strong> ${e(edgeNote)}. The edge cable exists in both cases.</p>${activity.id==='tenant-scope'?'<p class="linux-route-note">This action also creates vrf-tenant-a (table 1101) and vrf-tenant-b (table 1102) in the gateway. Both start without tenant interfaces.</p>':''}
  <details class="linux-route-return"><summary>Which routes let replies get back?</summary><p>Client → service subnet: via <code>192.0.2.1</code>.<br>Service → client subnet: via <code>198.51.100.1</code>.<br>External probe → client subnet: via <code>203.0.113.1</code>.</p><p>The later external-access command adds the client route to <code>203.0.113.0/24</code> via <code>192.0.2.1</code>. The gateway already has all three directly connected subnets.</p></details>
 </div>${key([
  ['ip netns / ip link','Create the boxes and virtual Ethernet cables.'],
  ['ip address','Assign the IP addresses shown above.'],
  ['sysctl / ip route','Enable forwarding and select the gateway for each destination.'],
  ['ping / curl / tcpdump','Test or observe packets; these commands do not create routes.']
 ])}`;
}
function overlay(){
 const endpoint=(side,outer,inner)=>box('Tunnel endpoint '+side,'dsx-vtep-'+side.toLowerCase(),address(outer,'ul0 · underlay MTU 1600')+`<div class="linux-route-vrf"><strong>Admin VRF</strong><small>vrf-admin · table 1049</small><code>vxlan49 · VNI 1049</code>${address(inner,'inner MTU 1500')}</div>`);
 return `<div data-route-scene="overlay"><p class="linux-route-note">Separate two-namespace exercise; these IPs are independent of the management network.</p><div class="linux-route-tunnel">
  ${endpoint('A','192.0.2.1/30','10.49.0.1/30')}
  <div class="linux-route-tunnel-wire" aria-hidden="true"></div>
  ${endpoint('B','192.0.2.2/30','10.49.0.2/30')}
 </div><p class="linux-route-link-label">One virtual Ethernet cable between ul0 interfaces.<br>VXLAN carries the inner packets over UDP 4789.</p><p class="linux-route-state"><strong>Packet path:</strong> 10.49.0.1 → VXLAN → 10.49.0.2. Ping runs inside the admin VRF.</p></div>${key([
 ['ip link … type vrf','Create the separate admin routing table.'],
 ['ip link … type vxlan','Create both fixed-peer tunnel interfaces.'],
 ['ip link … master','Attach each tunnel interface to its admin VRF.'],
 ['ip vrf exec … ping','Test the inner path; tcpdump on ul0 shows the outer packets.']
 ])}`;
}
function bgp(){
 return `<div data-route-scene="bgp">
 ${box('Existing DSX service network','MetalLB speakers',`<small>Peer: METALLB_PEER · ASN: METALLB_ASN</small><small>Service address: SERVICE_VIP</small>`)}
 ${wire('Actual reachable transit · IPv4 BGP')}
 ${box('Linux gateway + optional FRR','dsx-net-rtr',`<small>Dedicated FRR pathspace: dsx-net-rtr</small><small>Local ASN: FABRIC_ASN</small>`,'linux-route-gateway')}
 <div class="linux-route-policy"><p><strong>Import:</strong> approved <code>SERVICE_VIP/32</code></p><p><strong>Export:</strong> allocated <code>OOB_CIDR</code></p></div>
 <p class="linux-route-state">Supply actual peer addresses, ASNs and prefixes. The isolated service probe does not provide a MetalLB peer.</p>
 </div>${key([
 ['kubectl get','Read existing service VIPs, pools and BGP settings.'],
 ['vtysh -N …','Configure only the dedicated FRR instance.'],
 ['neighbor / prefix-list','Set the peer and restrict imported/exported prefixes.'],
 ['show bgp / show ip route','Inspect session and routing state; traffic tests are separate.']
 ])}`;
}
function relay(){
 return `<div data-route-scene="relay">
 ${box('Existing management clients','Host BMC / DPU BMC / DPU OS',`<small>Actual Out Of Band segment and DHCP pool</small>`)}
 ${wire('Client DHCP broadcast')}
 ${box('Linux DHCP relay','dsx-net-rtr',`<small>dsx-r-oob ↔ dsx-r-svc</small><small>dhcrelay · actual client/server attachment</small>`,'linux-route-gateway')}
 ${wire('Relayed DHCP request / server reply')}
 ${box('Actual DSX DHCP service','DHCP_SERVER',`<small>Reachable service address and return route</small>`)}
 <p class="linux-route-state">The relay sets giaddr to identify the client segment. Configure its pool mapping in DSX. The static probe endpoints above do not request DHCP leases.</p>
 </div>${key([
 ['route get "$DHCP_SERVER"','Check how the relay would reach the real DHCP service.'],
 ['dhcrelay -4 -d -i …','Forward DHCP between the attached client segment and server; keep it in the foreground.']
 ])}`;
}
function eastWestDiagram(){
 return `<section class="linux-routing-map" aria-label="Three-host east-west traffic path" data-route-scene="east-west" data-network-flow="tenant"><h3>East-west traffic in the existing rack</h3><p class="linux-route-note">Intended VPC path. Use the supported network model and confirm actual assignments, addresses and routes.</p>${box('Host 1 · VPC A','HTTP client on its tenant interface','<small>Use the DSX-assigned source IP and gateway</small>')}${wire()}${box('DPU 1 · VPC A VRF','Applied VNI and peer route','<small>Request and reply policy must permit TCP/8080</small>')}${wire()}${box('Existing ToR / Ethernet fabric','Existing EVPN path','<small>Keep the deployed DPU and fabric configuration</small>','linux-route-gateway')}${wire()}${box('DPU 2 → Host 2 · VPC A','HTTP server bound to its tenant IP','<small>Expected marker: dsx-ew-host2</small>')}<p class="linux-route-state">Host 3 uses VPC B under the same tenant. Its HTTP server stays healthy while the separate-VPC test checks isolation. The external network is outside this intra-VPC path. Packet tests are optional.</p></section>`;
}
function customerDiagram(lesson){
 const flow=['routed-management','service-routes'].includes(lesson.id)?'discovery':lesson.id==='admin-fabric'?'provisioning':'tenant';
 const paths={
  discovery:['Management / service interconnect','BMC and DPU Out Of Band scope; DHCP relay where needed','DHCP / Redfish / service requests and replies'],
  provisioning:['Admin / service interconnect','DPU-local host DHCP; existing admin overlay over the underlay','PXE / iPXE / Scout / API request and return paths'],
  tenant:['Tenant / external interconnect','VPC context, approved destination and scoped security rules','Permitted tenant traffic and its reciprocal route']
 };
 const [title,agreement,traffic]=paths[flow];
 return `<section class="linux-routing-map" aria-label="Rack interconnect and customer-provided network" data-route-scene="customer-network" data-network-flow="${flow}"><h3>${e(title)}</h3><p class="linux-route-note">Topology walkthrough · the customer supplies the network beyond the rack.</p>${box('Existing three-host DSX rack','Hosts · DPUs · existing ToR / fabric','<small>Keep the deployed hardware and agents</small>')}${wire('Agreed interconnect')}${box('Interconnect agreement',agreement,'<small>Prefixes · next hops / BGP · VLAN / VRF · MTU · permitted protocols · return routes</small>','linux-route-gateway')}${wire(traffic)}${box('Customer Network','Routers, switches and firewalls provided externally','<small>Routes to DSX service VIPs and approved external destinations</small>','linux-route-customer')}<p class="linux-route-state">Match DSX configuration to this agreement. Device implementation is owned by the customer network operator. The diagram does not configure routers or establish live packet results.</p></section>`;
}
function render(lesson,activity){
 if(window.DAY2_NETWORK){
  if(lesson.id==='tenant-reachability'&&activity.id!=='tenant-edge')return eastWestDiagram();
  return customerDiagram(lesson);
 }
 const tunnel=['admin-underlay','admin-overlay'].includes(activity.id),dynamic=['services-vips','services-peer','services-policy'].includes(activity.id),dhcp=activity.id==='oob-bind';
 const title=tunnel?'The VRF / VXLAN command map':dynamic?'The service-route command map':dhcp?'The DHCP relay command map':'The Linux routing command map';
 return `<section class="linux-routing-map" aria-label="Linux command routing diagram"><h3>${e(title)}</h3><p class="linux-route-note">${tunnel?'Optional software tunnel':dynamic?'Optional dynamic routing':dhcp?'Optional actual-equipment attachment':'Isolated Linux practice network'} · illustrated configuration</p>${tunnel?overlay():dynamic?bgp():dhcp?relay():shared(activity)}${activity.language==='http'?'<p class="linux-route-note">The selected DSX API reference does not change this Linux network.</p>':''}</section>`;
}
window.Day2Routing={render};
})();
