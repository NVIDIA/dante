# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Beginner explanations for the local Day 2 course draft, 24 October 2026."""
import html
import json
from pathlib import Path

SOURCE = json.loads(Path(__file__).with_name('day2-course-source.json').read_text())
PUBLIC = 'https://docs.nvidia.com/infra-controller/documentation/'
SOURCES = [
 ('D2-1', 'NVIDIA: Day 0, Day 1 and Day 2 lifecycle', PUBLIC+'overview/day-0-day-1-day-2-lifecycle'),
 ('D2-2', 'NVIDIA: IP and network configuration', PUBLIC+'provisioning-day-0/ip-and-network-configuration'),
 ('D2-3', 'NVIDIA: Network prerequisites', PUBLIC+'getting-started/prerequisites/network'),
 ('D2-4', 'NVIDIA: VPC network virtualization', PUBLIC+'operations-day-2/managing-vp-cs/vpc-network-virtualization'),
 ('D2-5', 'NVIDIA: Changing a VPC routing profile', PUBLIC+'operations-day-2/managing-vp-cs/changing-a-vpc-routing-profile'),
 ('D2-6', 'Workshop: public-interface source audit at the recorded commit', 'https://github.com/ahunnargikar-nvidia/dsx-sim-lab-workshop/blob/545022c1fed048b7a7d05ca6375dc8db2337e8cf/INTERFACE_SOURCE_AUDIT.md'),
]

def add_day2(add,P,H,B,C,T,N,Q,D):
 add('COURSE UPDATE / 24 OCTOBER', 'Find your place in the updated course',
  'Keep the working three-host rack. The new work extends its network reachability and operating procedures.',
  P('The interactive course now has 17 steps. Its five new Day 2 steps assume you already have the Site, rack, three managed hosts and their three BlueField DPUs. Do not repeat host ingestion or create a second set of hosts to perform these exercises.'),
  T(['Course group','What you do'],[
   ('Day 0 / steps 1-7','Install the lab; inspect the site; ingest hosts, inspect DPUs, cover NVLink and power-shelf extensions; validate inventory.'),
   ('Day 1 / steps 8-12','Map Your Platform to DSX Services; allocate capacity; create VPCs and networks; register OS/access; provision instances.'),
   ('Day 2 / steps 13-17','Extend routed management and service access; explain the admin overlay; control tenant/external access; plan a routing change and rollback.')],[100,403]),
  N('Why networking appears in Day 2','Initial underlay, DHCP and BGP setup is a Day 0 prerequisite in a real deployment. Here, Day 2 means extending or changing an existing site while preserving access. These five exercises are a focused course extension, not the complete NVIDIA Day 2 operations catalog.'),
  D('day2-rack'),
  P('The gold rack is the existing lab. The gray boundary boxes stand for equipment or network responsibilities in a real data center. We document their routing configuration; we do not add simulated vendor firewalls or an entire spine/leaf mesh.'),
  H('Read the two editions correctly'),
  P('The earlier chapters retain the 22 October technical report and its pinned vmctl examples. This update adds the 24 October course draft and its own API pin. A common API version label such as 2.0.0 does not prove identical fields or behaviors. Match your deployed OpenAPI document before using a request.'),
  Q('Do the new drawings add more tenant compute capacity?','No. They retain three managed hosts and show how their existing management, provisioning and tenant networks connect to services.'),
  refs='Interactive course steps 1-17; original report baseline unchanged; D2-1, D2-6.')

 add('DAY 2 / CHOOSE THE BACKEND', 'Choose what you need to prove',
  'Use equipment simulation to check supported management behavior. Use executable VMs for guest and forwarding behavior.',
  T(['Goal','Equipment simulation','vmctl / prepared DPF profile'],[
   ('Discover and ingest the existing three hosts','Supported modeled hardware/control interfaces.','Executable component VMs expose the required interfaces.'),
   ('Exercise remote management DHCP','An explicitly configured external relay variant can exchange DHCP. Authored IPs alone are insufficient.','Use the prepared management network and a reachable relay/server path.'),
   ('Observe BGP, VRF and VXLAN forwarding','The inspected native DPU integration does not run this packet path.','Use a compatible FRR/DPF/HBN setup; observe actual routes and packets.'),
   ('PXE boot, run Scout or install a guest OS','Supported metadata/artifact checks do not execute the guest boot chain.','Use compatible firmware, boot artifacts and executable VMs.'),
   ('Prove tenant isolation or external access','API state is insufficient; the inspected integration rejects FNN/routing-profile effects.','Test allowed and denied traffic on a compatible executable profile.'),
   ('Reproduce a production firewall or switch ASIC','Outside this lab exercise.','A small test endpoint can test reachability; it does not certify production devices.')],[135,184,184]),
  H('Three different kinds of success'),
  B('<b>Request accepted:</b> the API stored or accepted your intent.',
    '<b>Configuration applied:</b> the relevant DPU/controller reports the intended version and state.',
    '<b>Traffic works:</b> an allowed request and its response follow the intended path; denied traffic is rejected.'),
  N('A browser review is a fourth, smaller result','The course workbench previews local simulated responses. Day 2 worksheets record intended configuration. Mark reviewed records learning progress; it does not configure a switch, upgrade DSX or prove a traffic test.'),
  Q('An API returns Ready. Have we proved that a host can fetch its boot image through the external fabric?','No. Check the actual source/VRF, destination service, request path and return traffic using the executable backend.'),
  refs='Day 2 course backend gates and worksheets; D2-2 through D2-6. Backend statements describe the inspected integration, not every future release.')

 for lesson in SOURCE['lessons']:
  idx = SOURCE['lessons'].index(lesson)
  glossaries = [
   [('SVI','A switch virtual interface: the routed gateway for a VLAN.'),('DHCP relay','Forwards a client DHCP exchange to a server on another subnet.'),('giaddr','The relay address identifying the client segment and the relay reply destination.'),('Return route','The route the reply uses to reach the original client or relay.')],
   [('VIP','A virtual IP representing a service, such as an API or DHCP endpoint.'),('BGP peer','A neighbor that exchanges routes; Established means the session is up.'),('Route target / RT','An import/export tag used to select VPN routes. It is not an IP address.'),('VNI','The identifier of a VXLAN network context; it has a different job from a route target.')],
   [('PF','Physical Function: a host-visible PCIe network function of the DPU.'),('VTEP','VXLAN Tunnel Endpoint: adds or removes the tunnel wrapper.'),('Underlay','The IP network carrying packets between VTEP addresses.'),('Admin overlay','The isolated routing context used before tenant assignment, including provisioning access.')],
   [('Tenant','The customer ownership boundary for allocated infrastructure.'),('VRF','A separate routing table/context, allowing distinct tenant paths.'),('Routing profile','Selects FNN route-import/export and related leak behavior.'),('Security policy','Controls allowed traffic; it does not itself install a route.')],
   [('Convergence','Controllers and forwarding components have reached the intended consistent state.'),('Inactive VNI','A previously used VNI retained during a profile transition, subject to guarded release.'),('Version guard','Rejects a change if the state changed after you read it.'),('Rollback','A deliberate restoration of the previous configuration and its external routing dependencies.')],
  ]
  diagrams=['day2-management','day2-services','day2-admin','day2-tenant','day2-change']
  summaries=[
   'A BMC on another subnet needs a relay for DHCP and ordinary IP reachability for management. Those are related but different paths.',
   'A service IP must be advertised and reachable in both directions. A Kubernetes ClusterIP or browser proxy URL is not automatically the address used by rack hardware.',
   'DHCP between the host PF and its DPU stays local. Later provisioning traffic can cross the fabric inside an admin tunnel.',
   'Allow the services a tenant needs while keeping other tenant networks isolated. External access is a separate, explicitly approved path.',
   'Save the old state, check release support, stage one change, and decide from observed results whether to keep or reverse it.',
  ]
  add('DAY 2 / COURSE STEP '+str(13+idx), lesson['title'].replace('&','and'), summaries[idx],
   P(lesson['context']),
   T(['New term','Plain-English meaning'],glossaries[idx],[125,378]),
   D(diagrams[idx]),
   N('What is new beyond the three-host baseline',[
    'One additional routed management segment, its relay/helper and address-pool mapping, plus routes and management permissions in both directions. Keep the existing endpoint identities.',
    'An agreed set of service VIP prefixes, any additional peers or route policies needed at the real fabric boundary, and return routes to the requester. Reuse the existing service BGP helper.',
    'Underlay reachability between the existing DPU VTEPs and the selected service gateway, plus admin/service route exchange and an end-to-end MTU budget.',
    'An explicit reachability policy for the existing tenants, service-route imports and returns, and an optional border route to an approved external destination.',
    'A release-qualified change record, current-version checks, coordinated external routing changes, observed convergence and a reversible plan.'
   ][idx]),
   H('Work through these four actions'),
   *sum(([H(f'{n}. {a["label"]}'),P(a['description']),P('<b>Owner:</b> '+a['owner']+'. <b>Backend:</b> '+a['backend']+'.')] for n,a in enumerate(lesson['activities'],1)),[]),
   N('What to hand over',lesson['deliverable']),
   N('Execution boundary',lesson['boundary']),
   refs=f'Interactive course step {13+idx}; Day 2 source draft, 24 October 2026; D2-2, D2-3, D2-4'+(', D2-5' if idx==4 else '')+'.')
  chapter=SOURCE['lessons'][idx]
  # Put the short, line-length-safe operator worksheet before the closing reference.
  blocks=[]
  if idx==0:
   blocks=[H('Address assignment: a worked example'),
    T(['Address or pool','How to interpret it'],[
     ('192.168.50.0/24','vmctl/DPF management reference subnet. Discover each actual host BMC, DPU BMC and DPU OS lease; do not invent a fixed per-device address.'),
     ('192.168.49.5-7/24','Reference host boot/admin reservations for three hosts; separate from management leases.'),
     ('10.120.0.240-249','Reference DPU loopback pool. A VTEP address is not the DPU RJ45 management address.'),
     ('192.0.2.0/24; gateway .1','Documentation-only example for the new remote segment. Replace it with an allocated lab subnet before deployment.'),
     ('198.18.* in equipment-only datasets','Authored equipment identities with host networking disabled in that profile; they are not proof of a reachable network.')],[145,358]),
    C('remote_oob_cidr: 192.0.2.0/24   # documentation only\nrelay_giaddr: 192.0.2.1        # example SVI\ndhcp_helper: ACTUAL_DHCP_SERVICE_VIP\nserver_mapping: MATCH_GIADDR_TO_CLIENT_POOL\nreturn_route: SERVER_TO_RELAY_AND_CLIENT_SEGMENT', 'DESIGN WORKSHEET - NOT DEPLOYABLE CONFIGURATION'),
    Q('The gateway relays DHCP. Does that give it permission to contact every BMC?','No. DHCP forwarding, ordinary IP routes, firewall permissions, credentials and TLS trust are separate prerequisites.')]
  elif idx==1:
   blocks=[H('Inspect the existing service BGP connection'),
    C('kubectl -n nico-system get services -o wide\nkubectl -n metallb-system get bgppeers -o yaml\nkubectl -n metallb-system get bgpadvertisements -o yaml\n# Inside the prepared ToR VM:\nvtysh -c "show bgp ipv4 unicast summary"', 'READ ONLY - CONTROL-PLANE TERMINAL / TOR VM AS LABELED'),
    P('Use the actual namespaces for your deployment. The VM reference transit is 10.125.0.0/30: ToR 10.125.0.1, ASN 65000; control plane 10.125.0.2, MetalLB ASN 64512. Treat these as profile examples, not mandatory data-center values. Advertise the selected service VIP /32s from the configured pools.'),
    P('For route-target tags, :50100 and :50400 in the original drawings are suffixes. Record a complete value such as ACTUAL_ASN:ACTUAL_SERVICE_RT from the site design. Keep route-target imports, route exports and firewall permissions distinct.'),
    Q('BGP is Established but the API times out. What should you inspect next?','Check the destination VIP and service port, the route installed for the source VRF, the reply route, firewall policy and whether the service is actually listening.')]
  elif idx==2:
   blocks=[H('Choose the gateway placement'),
    T(['Default course variant','Optional controller-DPU variant'],[
     ('One existing control-plane node and the existing ToR service/overlay gateway.','The same control-plane node gets an additional controller-side BlueField.'),
     ('Three managed hosts keep their three DPUs.','Those three managed-host DPUs are retained; the controller DPU is extra equipment.'),
     ('Reuse the prepared ToR/FRR integration.','Prepare a controller host/PF /31, HBN/VRF settings, fabric uplinks and a separate bootstrap path.')],[251,252]),
    P('A controller-side DPU is not required to teach the basic routing path. Adding it does not require three controller servers or create high availability. Port0 and Port1 are fabric data uplinks; the RJ45 Out Of Band port serves management.'),
    Q('Should the host DHCP broadcast be relayed across the management firewall to the controller?','Not in this depicted DPU-local host-PF boot path. Keep that DHCP exchange local, then inspect the routed/tunneled provisioning requests separately.')]
  elif idx==3:
   blocks=[H('Write the test matrix before changing policy'),
    T(['Source and destination','Intended outcome'],[
     ('Host 1 to Host 2, both in Tenant A','Allow only the intended same-tenant traffic.'),
     ('Tenant A to Tenant B / Host 3','Deny unless explicitly authorized.'),
     ('Each tenant to required DSX services','Allow the required destinations and service protocols.'),
     ('Tenant A to an approved private repository','Deny in service-only mode; allow the selected route/protocol in the external-access variant.'),
     ('Unapproved external or unsolicited inbound traffic','Keep denied under the exercise policy.')],[255,248]),
    P('These host-to-tenant assignments are the planned test layout; read the actual instance ownership first. An external destination can be a private repository rather than the Internet. The firewall on the management path is not automatically the tenant egress firewall. NAT is conditional on the selected addressing and boundary design.'),
    Q('Can an access rule compensate for a missing return route?','No. Permission and reachability both have to be correct. Prove isolation with actual allowed and denied requests on the executable backend.')]
  else:
   blocks=[H('Newer-release API reference: do not send to the course pin'),
    P('The workbench contract is pinned to NICo commit 956544eb66ab86b60df9452d9ec649a711f82304. It lacks the following routing-profile mutation/read routes. Select a matching deployed release and OpenAPI contract before using this reference. A newer API alone does not add FNN execution to an equipment-only profile.'),
    C('GET /v2/org/{org}/nico/vpc/{vpcId}/routing-profile\n\nPATCH /v2/org/{org}/nico/vpc/{vpcId}/routing-profile\n{"routingProfile":"INTERNAL"}\n\nPOST /v2/org/{org}/nico/vpc/{vpcId}/routing-profile/release-inactive-vni\n{"ifVersionMatch":"READ_CURRENT_VERSION",\n "expectedInactiveVni":12345}', 'REFERENCE ONLY - NEWER COMPATIBLE RELEASE REQUIRED'),
    P('The profile must exist and pass the tenant access-tier rules. The example VNI 12345 is illustrative: use the actual retained inactive VNI and the current version, never this literal value by default.'),
    P('On a compatible release, use GET /routing-profile for authoritative routing state before and after the change. Ordinary VPC inventory can lag. Provider ownership and an authorized provider-admin role are required. REST PATCH reads Core version internally; do not add ifVersionMatch to that PATCH body. The release POST does require the observed version and inactive VNI.'),
    Q('A profile PATCH returned 2xx. Can you immediately release the old VNI?','No. Read the resulting state, confirm DPU/fabric convergence and the intended traffic, then use the current-version and expected-inactive-VNI guards. If the result is uncertain, reconcile before retrying or reversing.')]
  # The caller's add function appends into CHAPTERS; extend that just-added chapter.
  add.__globals__['CHAPTERS'][-1]['blocks'].extend(blocks)

 add('DAY 2 / KEEP BESIDE YOU', 'Use one network handoff and API reading sheet',
  'Give each setting an owner, an actual value and a way to check it. Keep design examples separate from observed results.',
  T(['Record','What belongs in it'],[
   ('Existing inventory','Site/rack IDs; three Machine IDs; associated DPU IDs; BMC/DPU management MACs and observed IP leases.'),
   ('Remote management','Allocated subnet and VLAN/SVI; relay giaddr; actual DHCP VIP; pool mapping; management permissions and return routes.'),
   ('Service routing','Actual VIP/prefix and service port; source VRF; peers/ASNs; import/export policy; request and reply next hops.'),
   ('Overlay and tenants','Actual VTEP loopbacks; admin/tenant VRF and VNI; tenant ownership; permitted and denied paths; MTU budget.'),
   ('Change ownership','Deployed API digest; current version; old/new profile and VNI; network/device owners; reversal procedure.'),
   ('Evidence','Before and after reads; DPU-applied state; real route observations; allowed/denied request results and timestamps.')],[115,388]),
  H('Existing read APIs used by Day 2'),
  P('Use your already authenticated terminal and the org/site/tenant scoping required by the deployed specification. An organization URL name is not a tenant UUID. These reads inspect DSX resources; they do not configure a firewall, DHCP relay or BGP neighbor.'),
  *[C('GET '+op['path'],op['id'].upper()+' - READ ONLY') for op in SOURCE['contract']['reads']],
  P('Use the deployed OpenAPI reference for query fields, pagination and response details. The per-host DPU path needs the Machine ID returned by DSX, not an Expected Machine ID or chassis serial. The VPC path needs the returned VPC UUID.'),
  N('A useful first extension','Start with one remote management segment and one known service destination. Preserve the working baseline and management path. Add tenant external access only after the smaller request/return path has supporting evidence.'),
  Q('What do you hand to a network operator?','A scoped handoff with real source and destination prefixes, service protocols, relay/pool mapping, import/export and return policy, change ownership and the intended test matrix. A dense rack drawing alone is not enough.'),
  refs='Six GET operation definitions extracted from the course pin; Day 2 worksheets; D2-2 through D2-6.')
