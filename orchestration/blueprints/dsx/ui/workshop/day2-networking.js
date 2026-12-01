// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* DSX-facing topology walkthrough. Customer network devices are externally provided. */
(()=>{
'use strict';
const data={
  "oob-inventory": [
    "Identify the rack management interconnect",
    "Locate the existing host BMC, DPU BMC and DPU OS management endpoints. Identify their Out Of Band segment and the DSX DHCP/Redfish service path. The customer supplies the management network; the course records its interconnect into the rack, without recreating its routers or firewall.",
    "# Read the existing DSX service addresses and ports.\nkubectl -n nico-system get services -o wide\n\n# Use the matching DSX API read below for discovered management endpoints.\n# Record the management CIDR, gateway, routing context and DHCP relay owner.\n# Keep the host BMC, DPU BMC and DPU OS identities distinct.",
    "sh"
  ],
  "oob-segment": [
    "Match DSX management segments to the network handoff",
    "Reuse the stored management segment when it matches the relay scope. A siteConfig network block seeds a missing segment at startup; editing an existing block does not update the stored segment. Check its prefix, gateway, MTU and allocation policy before using the release-supported change procedure. The customer network operator owns the VLAN/SVI and relay configuration; DSX must match that agreed scope.",
    "# Fragment for review/merge into the existing siteConfig TOML.\n# Use the real management segment selected by the relay, not these markers.\n[networks.workshop-oob]\ntype = \"underlay\"\nprefix = \"REPLACE_WITH_ALLOCATED_OOB_CIDR\"\ngateway = \"REPLACE_WITH_OOB_GATEWAY\"\nmtu = 1500\nreserve_first = 5\n\n# Reuse the existing segment if it already covers the client scope.\n# At the pinned release, [networks.*] seeds missing segments at startup.\n# Editing an existing block does not update its stored prefix/gateway/MTU.\n# Read the stored segment and use the release-supported change procedure.\n# A relay link/giaddr must select the intended segment and DHCP pool.",
    "toml"
  ],
  "oob-return": [
    "Map management requests and return routes",
    "Trace DSX-to-BMC Redfish requests and their replies through the customer network. Agree on the exact management and service prefixes, next hops, routing context and permitted protocols. If a remote DHCP relay is used, include its address and client prefix in management return routing; keep them outside tenant VRFs.",
    "# Read the actual DSX service addresses and current advertisements.\nkubectl -n nico-system get services -o wide\nkubectl -n metallb-system get ipaddresspools,bgppeers,bgpadvertisements -o yaml\n\n# Compare with the customer-provided management and service route agreement.\n# Check both directions: DSX -> BMC and BMC/relay -> DSX services.\n# The external network operator supplies its route and firewall configuration.",
    "sh"
  ],
  "oob-bind": [
    "Match the DHCP relay to the DSX segment",
    "Where the design uses a relay, its giaddr identifies the client segment and its helper targets the actual DSX DHCP VIP. Reuse the existing relay and allocation pool when they match. A direct segment needs no extra relay. Setting dhcp_servers alone does not configure a relay.",
    "# Read the DSX DHCP service VIP and port; this does not configure a relay.\nkubectl -n nico-system get service nico-dhcp -o wide\n\n# Match the customer's relay giaddr and client scope to the stored DSX segment.\n# Confirm the helper target, permitted DHCP traffic and reciprocal routes.\n# Observe actual leases and Redfish pairing separately if exercising the path.",
    "sh"
  ],
  "services-vips": [
    "Identify the DSX service addresses",
    "Read the deployed DHCP, DNS, API and PXE service VIPs and ports. These are the destinations that the rack and customer network must reach. Keep the existing working service advertisement; the workshop does not require an extra gateway.",
    "# Read deployed service VIPs, ports and address pools.\nkubectl -n nico-system get services -o wide\nkubectl -n metallb-system get ipaddresspools -o yaml\n\n# Record which services each management, admin or tenant source needs.\n# Match these destinations to the customer-provided routing and access policy.",
    "sh"
  ],
  "services-peer": [
    "Define the routing handoff",
    "Determine whether the agreed interconnect uses static routes or BGP. For BGP, match peer addresses, ASNs and exact advertised/accepted prefixes; for static routing, agree on both next hops and return routes. The network operator configures its devices. Retain the existing DSX service peer when it already satisfies this design.",
    "# Inspect existing DSX BGP peers and advertised service prefixes.\nkubectl -n metallb-system get bgppeers,bgpadvertisements -o yaml\n\n# Compare peer IPs, ASNs and prefix filters with the customer agreement.\n# A static-route design instead needs the matching forward and return next hops.\n# Do not add a competing peer or change router settings for this walkthrough.",
    "sh"
  ],
  "services-policy": [
    "Match DSX route targets and service return policy",
    "Match the selected DSX routing model to the fabric interconnect. Where the deployment uses EVPN routing profiles, service imports and reciprocal return route targets must agree. Prefix filters, firewall rules and route targets serve different purposes. A profile name or an established BGP session alone does not establish reachability.",
    "# Compare the existing DSX profile with the network team's agreement.\n# These are conventional RT suffixes, not VNI assignments:\n# Service export :50100; admin return :50400;\n# internal tenant return :50200; external tenant return :50500.\n# The actual datacenter ASN and suffixes must agree at both ends.\n\n# Inspect the deployed full siteConfig through the existing Helm release.\n: \"${DSX_CORE_RELEASE:?Set the existing DSX core Helm release name}\"\nhelm get values \"$DSX_CORE_RELEASE\" -n nico-system -o yaml\n\n# Keep DPU VTEP/HBN/EVPN and existing ToR service-return handling in place.\n# Do not infer a default route, NAT or isolation from a profile name.",
    "sh"
  ],
  "services-observe": [
    "Trace a service request and its reply",
    "Follow one required service from its actual source interface to the service VIP and back. Explain which DSX setting, external route and access rule each hop needs. Running a real protocol test is optional and requires a working path; reading the diagram or an API response is not packet evidence.",
    "# Read the actual listeners/endpoints behind service VIPs.\nkubectl -n nico-system get endpointslices -o wide\n\n# Match source CIDR -> service VIP/protocol/port -> return prefix.\n# If running an optional test, use the actual source interface and service auth.\n# Record observed results separately from this topology walkthrough.",
    "sh"
  ],
  "admin-identity": [
    "Read existing DPU and admin-network identities",
    "Read the actual host-associated DPU record. Distinguish DPU OS/BMC management addresses, host PF/admin address and VTEP identity. Host-PF DHCP stays local to the DPU; management reachability follows a different path. Keep the existing agent and fabric configuration.",
    "# Read the existing DSX service addresses for the provisioning path.\nkubectl -n nico-system get services -o wide\n\n# Use the matching host-associated DPU API read below.\n# Record DPU OS/BMC management IPs, host PF/admin IP and VTEP separately.\n# Keep host-PF DHCP local to the existing DPU.",
    "sh"
  ],
  "admin-underlay": [
    "Check DSX ASN, loopback and VNI allocations",
    "Identify the DSX ASN, DPU loopback/VTEP allocation, MTU and the fabric agreement. The existing underlay carries encapsulated traffic between the required endpoints. Explain which addresses must be reachable; the customer supplies the network between them.",
    "# Set the name of the existing DSX Core Helm release.\n: \"${DSX_CORE_RELEASE:?Set the existing DSX Core Helm release name}\"\n\n# Save the full current values privately for comparison; this is a read.\numask 077\nhelm get values \"$DSX_CORE_RELEASE\" -n nico-system -o yaml > dsx-values.before.yaml\n\n# Match the DSX settings to the customer-provided interconnect agreement.\n# Do not replace a working site with a small example configuration.",
    "sh"
  ],
  "admin-overlay": [
    "Match admin and service routing policy",
    "Trace host-PF DHCP, then the existing admin overlay toward the required PXE/iPXE, Scout and API services. Match the admin routing context and reciprocal service return policy. The customer network carries the underlay; the workshop does not build a second VXLAN tunnel.",
    "# Compare the existing DSX profile with the network team's agreement.\n# These are conventional RT suffixes, not VNI assignments:\n# Service export :50100; admin return :50400;\n# internal tenant return :50200; external tenant return :50500.\n# The actual datacenter ASN and suffixes must agree at both ends.\n\n# Inspect the deployed full siteConfig through the existing Helm release.\n: \"${DSX_CORE_RELEASE:?Set the existing DSX core Helm release name}\"\nhelm get values \"$DSX_CORE_RELEASE\" -n nico-system -o yaml\n\n# Keep DPU VTEP/HBN/EVPN and existing ToR service-return handling in place.\n# Do not infer a default route, NAT or isolation from a profile name.",
    "sh"
  ],
  "admin-variant": [
    "Trace the host provisioning sequence",
    "Follow Redfish boot order, DPU-local host-PF DHCP, PXE/iPXE artifact fetch and Scout registration across the existing path. Use desired DPU configuration, agent status and applied state as distinct views. The controller-side BlueField comparison is an optional architecture variant, not a required addition.",
    "# Inspect the actual PXE/API service endpoints and ports.\nkubectl -n nico-system get services,endpointslices -o wide\n\n# For a live boot demonstration, retain the workflow's actual observations:\n# boot action → host-PF lease → artifact fetch → Scout → host state.\n# The DPU API read below shows pairing and desired dpuNetworkConfig.\n# Read agent-reported status using the configured site CLI credentials:\nnico-admin-cli dpu network status --extended\n# Compare reported versions with desired state, then inspect applied\n# HBN/NVUE/FRR configuration and routes on the affected DPUs.\n# No re-imaging or power cycle is started by the browser.",
    "sh"
  ],
  "tenant-scope": [
    "Map three hosts to two tenant VPCs",
    "Use the guide to map Hosts 1 and 2 into VPC A and Host 3 into VPC B under one tenant. Explain the expected forwarding and isolation before executing anything. The optional packet exercise requires three booted instances and supported forwarding; the topology walkthrough does not.",
    "# Follow the three-host east-west guide before running packet tests.\n# The Day 1 single-host allocation must cover all three test instances.\n# Use the instance read below to record actual tenant/VPC/host bindings.\n# Inspect guest addresses and routes on each host, in its tenant context:\nip -4 address show\nip -4 route show\n\n# Review the existing full siteConfig before any approved profile edit.\n: \"${DSX_CORE_RELEASE:?Set the existing DSX core Helm release name}\"\nhelm get values \"$DSX_CORE_RELEASE\" -n nico-system -o yaml\n\n# Keep tenant API ownership separate from network-operator peering.",
    "sh"
  ],
  "tenant-services": [
    "Trace same-VPC HTTP traffic",
    "Follow Host 1 through its DPU and the existing fabric to Host 2 in VPC A. Match the interface source, VPC routing context and request/reply security rules. The linked guide provides an optional HTTP test; use it only with booted guests and working forwarding.",
    "# Run on Host 1 after the guide's Host 2 listener check passes.\n: \"${EW_CLIENT_IF:?Set the tenant interface on Host 1}\"\n: \"${EW_CLIENT_IP:?Set the tenant IPv4 address on Host 1}\"\n: \"${EW_HOST2_IP:?Set the tenant IPv4 address on Host 2}\"\nip -4 address show dev \"$EW_CLIENT_IF\"\nip -4 route get \"$EW_HOST2_IP\" from \"$EW_CLIENT_IP\"\n# Stop if the lookup selects a management interface or a different source.\ncurl -q --proxy '' --noproxy '*' --interface \"$EW_CLIENT_IP\" \\\n  --fail --silent --show-error --connect-timeout 3 --max-time 5 \\\n  --write-out '\\nHTTP %{http_code}; source %{local_ip}; destination %{remote_ip}\\n' \\\n  \"http://$EW_HOST2_IP:8080/probe.txt\"\n# Expect HTTP 200 and dsx-ew-host2. Record output, not just the expectation.\n# Use the guide to correlate the DPU VRF/VNI, peer route and return path.",
    "sh"
  ],
  "tenant-edge": [
    "Map an approved external destination",
    "Treat the customer network as a black box beyond the rack interconnect. Agree on the destination prefix, next hop or advertised route, tenant routing context, permitted service and return path. Add scoped NSG rules for the actual external destination. An EXTERNAL profile name alone does not create those routes.",
    "# Interconnect agreement for one approved external service:\n# - actual tenant source CIDR and VPC/routing context\n# - destination CIDR, protocol and service port\n# - agreed next hop or accepted BGP advertisement\n# - customer return route to the tenant source in the correct context\n\n# Stateless HTTP also needs both NSG legs:\n# EGRESS: tenant source -> approved destination, TCP destination port 8080.\n# INGRESS: approved destination -> tenant source, TCP source port 8080.\n# Substitute actual service ports and preserve required DSX service rules.\n\n# An optional live test can use any reachable, approved external endpoint.\n# External router/firewall commands belong to the customer network operator.",
    "sh"
  ],
  "tenant-evidence": [
    "Explain security policy and VPC isolation",
    "Distinguish a security rule blocking a permitted route from VPC isolation keeping separate routing contexts apart. The optional three-host exercise first blocks/restores a working same-VPC HTTP flow, then tests VPC B with healthy listeners and permitting NSGs. A timeout alone proves neither policy enforcement nor isolation.",
    "# First complete the guide's NSG block/restore test against Host 2.\n# Keep all existing rules; PATCH replaces the full rules array.\n# Restore the baseline before the separate-VPC test below.\n: \"${EW_CLIENT_IP:?Set the tenant IPv4 address on Host 1}\"\n: \"${EW_HOST3_IP:?Set the tenant IPv4 address on Host 3}\"\nip -4 route get \"$EW_HOST3_IP\" from \"$EW_CLIENT_IP\"\ncurl -q --proxy '' --noproxy '*' --interface \"$EW_CLIENT_IP\" \\\n  --fail --silent --show-error --connect-timeout 3 --max-time 5 \\\n  \"http://$EW_HOST3_IP:8080/probe.txt\"\n# Expected: no cross-VPC HTTP response without peering or route leaking.\n# Keep Host 3's local HTTP check passing and verify permitting NSGs.\n# Inspect DPU VRFs/routes; a timeout alone does not prove isolation.",
    "sh"
  ],
  "change-baseline": [
    "Save the current DSX and network agreement",
    "Save the full current values and ownership records. For a supported profile migration, read the authoritative routing-profile endpoint for the active VNI, retained allocation and Core version; ordinary VPC inventory can lag. Record the proposed change, reversal procedure and affected consumers. A Helm snapshot does not restore stored network segments.",
    "# Set the name of the existing DSX Core Helm release.\n: \"${DSX_CORE_RELEASE:?Set the existing DSX Core Helm release name}\"\n\n# Save the full current values privately for comparison; this is a read.\numask 077\nhelm get values \"$DSX_CORE_RELEASE\" -n nico-system -o yaml > dsx-values.before.yaml\n\n# Match the DSX settings to the customer-provided interconnect agreement.\n# Do not replace a working site with a small example configuration.",
    "sh"
  ],
  "change-release": [
    "Separate Linux changes from release-gated DSX APIs",
    "The Linux commands can be practiced without changing a DSX routing profile. Newer routing-profile read/change and inactive-VNI release APIs are absent from the pinned course contract. Keep them as reference only until a compatible deployed release is selected; a Linux route or VRF does not apply that DSX configuration.",
    "# Newer-release references only; unavailable in the pinned workbench.\n# Before PATCH, check the deployed release and the linked preparation guide:\n# FNN, named profiles with opposite internal settings, no site_global_vpc_vni,\n# permitted tenant access_tier, supported attachments/overrides and enough\n# capacity in disjoint VNI pools. Verify Core and every affected DPU build.\n# Hold changes to attachments, peerings and profiles through verification.\n\n# Authoritative Core state: save active/retained VNIs and the exact version.\n# Ordinary VPC inventory can lag; its read is not a convergence check.\nGET /v2/org/{org}/nico/vpc/{vpcId}/routing-profile\n\n# INTERNAL is an example configured destination. REST reads the Core\n# version internally; do not add ifVersionMatch to this PATCH.\nPATCH /v2/org/{org}/nico/vpc/{vpcId}/routing-profile\n{\"routingProfile\":\"INTERNAL\"}\n\n# Before release, verify applied configuration and old-VNI withdrawal on\n# attached and directly peered DPUs and the fabric, then run traffic probes.\n# Keep the old allocation if any affected consumer remains unverified.\n# Read authoritative state again and use that exact version/inactive VNI.\nPOST /v2/org/{org}/nico/vpc/{vpcId}/routing-profile/release-inactive-vni\n{\"ifVersionMatch\":\"READ_CURRENT_VERSION\",\"expectedInactiveVni\":12345}\n\n# 12345 is illustrative. Use the observed inactive VNI, never a default.\n# Inspect state after a lost response; do not retry with a fresh guard.\n# Reversal rechecks current policy. A retained VNI does not guarantee rollback.",
    "http"
  ],
  "change-stage": [
    "Plan one DSX routing-policy change",
    "Identify the DSX setting that must change and the corresponding customer interconnect agreement. Stage one supported change with its current guards and recorded prior state. Explain affected routes and consumers first. This walkthrough does not require a network emulator or a router change.",
    "# Inspect the current DSX service advertisements without changing them.\nkubectl -n metallb-system get bgppeers,bgpadvertisements -o yaml\n\n# Record the proposed DSX change, expected route effect and inverse operation.\n# Match any customer-side prerequisite with the network operator.\n# Apply only via the deployment-matched interface if execution is requested.\n# A browser selection does not apply a routing change.",
    "sh"
  ],
  "change-rollback": [
    "Plan reversal and retained-VNI checks",
    "Document the inverse change and the state that must converge before releasing any retained VNI. Reversal rechecks current policy and attachments. On a supported release, check authoritative routing state, agent/applied configuration and affected route withdrawals; keep newer APIs release-gated.",
    "# Reapply only the recorded inverse change through its owning interface.\n# Do not restore a broad values snapshot over unrelated changes.\n\n# The workbench reads ordinary VPC inventory, which can lag Core.\n# Use the release-gated routing-profile GET for authoritative routing state.\n# Read agent-reported status with configured site CLI credentials:\nnico-admin-cli dpu network status --extended\n# Verify applied HBN/NVUE/FRR state on attached and directly peered DPUs,\n# plus the fabric's VNI/route-target withdrawals, before releasing a VNI.\n# Repeat the intended service and external packet tests.",
    "sh"
  ]
};
const meta={
  "routed-management": [
    "Map the Out Of Band interconnect",
    "Explain how management endpoints reach DSX through a customer-provided network, and which DSX segment and relay settings must match.",
    "Identify BMC/DPU management endpoints, the Out Of Band scope, DHCP relay agreement and reciprocal management/service routes. Keep the existing three-host rack.",
    "A management interconnect map with matching DSX scope, relay selection and request/return paths."
  ],
  "service-routes": [
    "Map shared service reachability",
    "Explain how DSX service VIPs are advertised and reached through the rack interconnect.",
    "Start with actual DSX service VIPs. Match static routing or existing BGP peers to the customer agreement, then distinguish prefix policy, routing context and service permissions.",
    "A service VIP/port map with the agreed routing handoff, allowed sources and return paths."
  ],
  "admin-fabric": [
    "Trace provisioning across the admin network",
    "Explain the host provisioning path across DPU-local DHCP, the underlay and the admin overlay.",
    "Trace management boot control separately from host-PF DHCP and PXE/iPXE/Scout traffic. Keep the existing DPU and fabric configuration; identify the underlay reachability and DSX routing settings the design needs.",
    "A provisioning path showing management control, DPU-local DHCP and admin/service traffic as distinct stages."
  ],
  "tenant-reachability": [
    "Trace tenant traffic and isolation",
    "Explain same-VPC forwarding, security rules, VPC isolation and the optional external interconnect.",
    "Use the same three hosts: two in VPC A and one in VPC B under one tenant. Map addresses and forwarding first. The linked HTTP/security exercise is optional; customer network emulation is not a prerequisite.",
    "An address map and expected same-VPC, security-policy and separate-VPC outcomes; optional packet observations are recorded separately."
  ],
  "topology-change": [
    "Plan a controlled routing-policy change",
    "Explain the requirements, impact and reversal of a supported DSX routing-policy change.",
    "Record existing DSX ownership and routing state, match the customer agreement, and plan one change and its inverse. Keep newer profile mutations and inactive-VNI release gated by the deployed contract.",
    "A change plan with the DSX setting, customer interconnect dependency, release eligibility and reversal/convergence checks."
  ]
};
for(const lesson of window.LESSONS.filter(l=>l.day===2)){
 [lesson.learnTitle,lesson.goal,lesson.context,lesson.deliverable]=meta[lesson.id];
 lesson.boundary='The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.';
 for(const action of lesson.activities){
  action.manualLinux={label:action.label,description:action.description,code:action.code,language:action.language};
  if(data[action.id])[action.label,action.description,action.code,action.language]=data[action.id];
  action.owner='DSX operator + customer network agreement';
  action.backend='Topology walkthrough; optional read-only inspection';
 }
 lesson.steps=lesson.activities.map(a=>[a.label,a.description]);
 lesson.topics=[
  {title:'The rack interconnect',body:'The customer provides the network beyond the rack. Agree on IP prefixes, VLAN/VRF context, next hops or BGP peers, service addresses, MTU, permitted protocols and reciprocal routes.'},
  {title:'Three paths to understand',body:'Management discovery uses Out Of Band DHCP/Redfish; provisioning uses DPU-local host-PF DHCP and the admin/service path; tenant traffic uses its VPC, security policy and any approved external route. These paths need not traverse the same firewall.'},
  {title:'Optional execution',body:'API reads inspect the deployed lab. Packet exercises need running guests and an implemented forwarding path. External network emulation is an advanced option, not a course prerequisite.'}
 ];
}
window.DAY2_NETWORK={title:'Rack interconnect and customer network',eastWestGuide:'assets/guides/east-west.html'};
})();
