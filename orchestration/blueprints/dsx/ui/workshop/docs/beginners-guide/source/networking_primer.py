# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Networking foundations, introduced before the DSX-specific networking."""
NETWORK_SOURCES=[
 ('N1','ARP: resolving a local next-hop Ethernet address','https://www.rfc-editor.org/rfc/rfc826.html'),
 ('N2','CIDR and longest-prefix address aggregation','https://datatracker.ietf.org/doc/html/rfc4632'),
 ('N3','IPv4 /31 point-to-point links','https://datatracker.ietf.org/doc/html/rfc3021'),
 ('N4','TCP transport','https://datatracker.ietf.org/doc/html/rfc9293'),
 ('N5','UDP transport','https://datatracker.ietf.org/doc/html/rfc768'),
 ('N6','DHCPv4 address configuration','https://datatracker.ietf.org/doc/html/rfc2131'),
 ('N7','DNS concepts and facilities','https://datatracker.ietf.org/doc/html/rfc1034'),
 ('N8','VXLAN encapsulation and underlay requirements','https://www.rfc-editor.org/rfc/rfc7348.html'),
 ('N9','Linux network namespaces','https://man7.org/linux/man-pages/man7/network_namespaces.7.html'),
 ('N10','Linux Ethernet bridges and VLAN filtering','https://www.kernel.org/doc/html/latest/networking/bridge.html'),
 ('N11','Linux route inspection and route selection','https://man7.org/linux/man-pages/man8/ip-route.8.html'),
 ('N12','TLS 1.3: current protocol specification','https://datatracker.ietf.org/doc/html/rfc9846'),
 ('N13','Private IPv4 address ranges','https://datatracker.ietf.org/doc/html/rfc1918'),
]

def add_fundamentals(add,P,H,B,C,T,N,Q,D):
 add('NETWORKING FUNDAMENTALS','Start with a packet, not a protocol list',
  'A network moves messages between programs. Several layers cooperate to deliver one message.',
  D('packet'),
  T(['Layer','Job','Example'],[
  ('Application','Express what the program wants.','An HTTP request for a boot artifact.'),
  ('Transport / L4','Identify communicating application endpoints.','TCP connection or UDP datagram and port numbers.'),
  ('Network / L3','Address and route between IP networks.','IPv4 source/destination addresses.'),
  ('Link / L2','Deliver a frame on the next Ethernet link.','Source/destination MAC addresses.'),
  ('Physical / L1','Carry the bits.','A cable, transceiver or modeled link.')],[100,203,200]),
  P('For this lab, remember L2=Ethernet, L3=IP and L4=transport. VXLAN will later wrap an inner frame.'),
  N('Use the layers to ask a better question','“The network is broken” is too broad. Ask whether the link is up, the next hop resolves, an IP route exists, the service port is reachable, and the application accepts the request.'),
  Q('Does receiving an Ethernet frame prove that an HTTP request succeeded?','No. Link delivery is one layer; the transport, security and application layers still have work to do.'),refs='Foundation references N1, N4, N5, N8, N10.')

 add('NETWORKING FUNDAMENTALS','Ethernet switching, MAC addresses and ARP',
  'A switch forwards Ethernet frames. ARP helps an IPv4 sender find the MAC address of a local next hop.',
  B('<b>Unicast:</b> a frame addressed to one destination. A switch learns which source MACs arrive on which ports, within the relevant VLAN.',
    '<b>Broadcast:</b> delivery throughout a local broadcast domain. An ARP request commonly asks which device owns a particular local IPv4 address.',
    '<b>ARP neighbor entry:</b> the learned mapping between an IPv4 next-hop address and an Ethernet MAC. It is different from the switch\'s MAC forwarding table.'),
  P('If the destination is directly reachable on the local link, the sender resolves that destination\'s MAC. If the IP destination is remote, it normally resolves the gateway\'s MAC instead. The Ethernet destination is then the next hop, while the IP destination remains the remote service.'),
  D('next-hop'),
  N('Where broadcasts stop','A normal router does not forward a local Ethernet broadcast into every other subnet. DHCP relay, proxy behavior and overlay replication are specific mechanisms, not automatic consequences of connecting a router.'),
  Q('To reach a service in another subnet, do you ARP for that remote service across the whole fabric?','Normally no. You ARP for the directly attached next-hop gateway selected by the IP route.'),refs='N1, N10. IPv6 uses Neighbor Discovery rather than IPv4 ARP.')

 add('NETWORKING FUNDAMENTALS','IPv4 addresses and subnet math',
  'An IPv4 address is 32 bits. CIDR notation says how many bits identify the network prefix.',
  T(['Prefix','Mask / addresses','Example'],[
  ('/24','255.255.255.0; 256 total addresses','192.168.50.0/24: ordinary host addresses .1 through .254.'),
  ('/30','255.255.255.252; 4 total addresses','10.125.0.0/30: host addresses .1 and .2; .0 network and .3 broadcast.'),
  ('/31','255.255.255.254; 2 total addresses','Both addresses can be endpoints on a supported point-to-point link.'),
  ('/32','One exact address','A route to one service VIP or loopback.')],[48,200,255]),
  P('Total IPv4 addresses in a prefix equal 2 raised to (32 minus prefix length). Do not blindly subtract two for every prefix: /31 point-to-point links and /32 routes have different semantics from an ordinary multi-access /24.'),
  P('In the same /24, 192.168.50.10 and 192.168.50.20 share a prefix. 192.168.49.10 is outside 192.168.50.0/24. The host\'s actual mask and routes determine forwarding; similar-looking addresses alone do not.'),
  N('Address families and scope','10.0.0.0/8, 172.16.0.0/12 and 192.168.0.0/16 are private IPv4 ranges, not automatically trusted networks. IPv6 uses 128-bit addresses and different neighbor/broadcast behavior; this lab walkthrough uses IPv4 examples.'),
  Q('In 10.125.0.0/30, which two ordinary host addresses can the ToR and the ARM64 host use?','10.125.0.1 and 10.125.0.2. The production diagram\'s /31 is a distinct point-to-point choice.'),refs='N2, N3, N13; report p. 5 for actual lab defaults.')

 add('NETWORKING FUNDAMENTALS','Routing and the default gateway',
  'A route says where a packet should go next. A gateway is a next-hop router, not the final destination.',
  T(['Illustrative route','Meaning'],[
  ('192.168.50.0/24 on mgmt0','Destinations on this directly connected network leave through mgmt0.'),
  ('10.125.0.0/30 on fabric0','The transit peers are on this directly connected link.'),
  ('A service VIP /32 via 10.125.0.1','Send traffic for that exact service toward the ToR.'),
  ('default via a gateway','Use this route when no more-specific applicable route exists.')],[240,263]),
  P('Within the selected routing table, the longest matching prefix wins. A matching /32 is more specific than a /24; a default route is /0. Linux policy rules and VRFs can select different tables, so always inspect the relevant context.'),
  P('The routing control plane learns or computes routes; the forwarding data plane uses them to move packets. DSX\'s application control plane manages infrastructure, so identify the context when someone says “control plane.”'),
  P('At a normal routed Ethernet hop, the router replaces the link-layer frame for the next link and decreases the IPv4 TTL. The original IP destination remains the service address unless an explicit mechanism such as NAT changes it.'),
  N('The reply needs its own route','A successful outbound route does not manufacture the return path. The DSX lab therefore checks both service reachability and routes back to host admin addresses. Illustrative interface names above are not a live host routing table.'),
  Q('If both a /24 and /32 route match a destination in the chosen table, which prefix is more specific?','The /32. A working default route does not override a more-specific conflicting route.'),refs='N2, N11; report pp. 5 and 10 for lab return routes.')

 add('NETWORKING FUNDAMENTALS','TCP, UDP, ICMP and service ports',
  'An IP address identifies a network endpoint. A transport port helps identify the application using it.',
  B('<b>TCP:</b> a reliable, ordered byte stream using connection state, acknowledgments and retransmission. A connection handshake does not prove the application will accept a request.',
    '<b>UDP:</b> datagrams without transport-provided ordered reliable delivery. An application or protocol can add the behavior it needs.',
    '<b>ICMP:</b> IP control/error messages; ping commonly uses echo messages. It is not an application listening on a TCP/UDP port.'),
  T(['Common service','Transport / conventional port'],[
  ('SSH','TCP 22'),('HTTPS / many Redfish endpoints','TCP 443'),
  ('DNS','UDP and TCP 53'),('DHCPv4 server/client','UDP 67 / 68'),
  ('BGP','TCP 179'),('VXLAN','UDP 4789')],[250,253]),
  P('These are conventional values, not a complete lab firewall policy. The selected deployment may expose APIs or PXE on other ports. A client also uses a source port; replies return to that connection/datagram endpoint.'),
  N('Physical port versus transport port','Port0 on a DPU is a physical data-interface label. TCP port 443 is an application endpoint number. Neither implies the other.'),
  Q('Does ping succeeding prove the DSX REST endpoint on its configured TCP port works?','No. It checks a different protocol and may follow different filtering and service behavior.'),refs='N4, N5; report pp. 5, 12 and 17 for deployment-specific endpoints.')

 add('NETWORKING FUNDAMENTALS','How a new host learns its settings',
  'DHCP supplies configuration; DNS answers naming questions. Learn their basic exchanges before following PXE boot.',
  T(['DHCPv4 step','Simplified first-lease exchange'],[
  ('Discover','A client looks for an available DHCP service.'),
  ('Offer','A server offers an address and configuration.'),
  ('Request','The client requests the chosen offer.'),
  ('Acknowledge','The server confirms the lease and supplied options.')],[115,388]),
  P('A lease can include a mask, router, DNS resolver and boot-related options. Renewal is not always the same four-message exchange. A DHCP relay explicitly carries requests between a client network and a server on another network.'),
  P('DNS lookup is separate: the client asks its configured resolver about a name. A and AAAA records describe IPv4 and IPv6 addresses; a CNAME is an alias. Answers can be cached, so a changed record may not appear immediately at every client.'),
  N('Connect this to DSX','In the pictured host-PF flow, DHCP is handled locally by the DPU. BMC and DPU OOB leases belong to the separate management path. An IP lease can succeed while DNS or the boot server route still fails.'),
  Q('A host has an address but cannot resolve the API hostname. Should you assume DHCP failed completely?','No. Inspect the advertised resolver, its reachability and the name records, while keeping those separate from address assignment.'),refs='N6, N7; report pp. 2, 5 and 9 for the lab behavior.')

 add('NETWORKING FUNDAMENTALS','VLANs and Layer 2 separation',
  'A VLAN separates Ethernet broadcast domains on shared switching infrastructure.',
  B('<b>Access-style attachment:</b> a device usually sends untagged frames and the switch assigns the configured VLAN.',
    '<b>Tagged/trunk attachment:</b> a link carries frames with VLAN tags for selected VLANs. Both ends must agree on the intended tagging and allowed membership.',
    '<b>Inter-VLAN communication:</b> traffic needs a router or other explicit Layer 3 forwarding between the separate IP networks.'),
  P('Creating a VLAN does not automatically supply DHCP, an IP gateway, firewall rules or a route to the internet. A Linux bridge can perform Ethernet forwarding and can apply VLAN membership/filtering when configured to do so.'),
  T(['Keep these distinct','What it separates'],[
  ('VLAN','An Ethernet forwarding/broadcast domain.'),
  ('VRF','A routing-table context.'),
  ('VXLAN VNI','A forwarding context identified in the encapsulated data path.')],[135,368]),
  N('Why tags matter in troubleshooting','A link may be up at both ends while packets are dropped because one end expects a tag the other does not send. Inspect actual bridge/VLAN configuration rather than assuming every virtual link carries every network.'),
  Q('Are two devices on different VLANs automatically able to communicate because they share one physical switch?','No. They need the appropriate Layer 3 forwarding and policy.'),refs='N10; report pp. 5 and 12 for VRF/VNI context.')

 add('NETWORKING FUNDAMENTALS','Firewalls, NAT and return traffic',
  'A route chooses a path. A firewall applies policy. NAT changes packet addressing. These are different jobs.',
  T(['Function','Plain-English role'],[
  ('Routing','Choose the outgoing path and next hop.'),
  ('Firewall / ACL','Allow or deny traffic according to configured matches and state.'),
  ('Source NAT / masquerade','Replace a source address, often to provide an egress path.'),
  ('Destination NAT / port forwarding','Change the destination address or port to reach another endpoint.')],[170,333]),
  P('A stateful firewall can recognize reply traffic for a tracked flow, but it does not create the necessary routes. With NAT, both directions must traverse compatible translation state. Asymmetric paths can therefore cause failures even when an outbound packet is visible.'),
  N('Do not hide a missing route with arbitrary NAT','The provisioning service may need the host\'s original source identity to select boot content. The reviewed lab deliberately handles service reachability and return routes; do not add a blanket masquerade rule just because one connection times out.'),
  P('Private addressing alone is not access control. Reachability, firewall policy, TLS trust and application authorization each need to be understood independently.'),
  Q('If a firewall allows the request, is the response guaranteed to find the host?','No. Reply routing, applicable policy and any NAT state must also work.'),refs='Report pp. 9, 10 and 18; S8 and S11 for identity-sensitive provisioning and lab forwarding.')

 add('NETWORKING FUNDAMENTALS','Virtual networking on Linux',
  'Virtual machines and containers use real operating-system networking objects, even without a physical cable.',
  T(['Object','Useful picture'],[
  ('Network namespace','A separate network stack view: interfaces, addresses, routes, sockets and firewall rules.'),
  ('veth pair','A paired virtual Ethernet connection, often joining namespaces.'),
  ('TAP','An Ethernet interface through which a user-space VM/network process can exchange frames.'),
  ('Linux bridge / OVS','Software switching and, with the appropriate configuration, forwarding/policy integration.'),
  ('Pod attachment / Multus','Attach a Kubernetes workload to its selected networks; multiple attachments are explicit.')],[155,348]),
  P('127.0.0.1 means “this network namespace\'s loopback,” not automatically the ARM64 host or another VM. A service bound only to that address cannot normally be reached through a remote data interface. A listener on 0.0.0.0 accepts the relevant local IPv4 interfaces, subject to policy.'),
  N('The meaning of host networking','A container sharing a VM\'s host network uses that VM\'s network namespace. It does not automatically share the execution host\'s network. Identify which OS and namespace each command is inspecting.'),
  Q('Can you diagnose a host-PF failure using only the host’s default namespace routing table?','Not completely. The decisive route or interface may live in the host VM, DPU guest, HBN context or another namespace.'),refs='N9, N10; report pp. 3, 7 and 10.')

 add('NETWORKING FUNDAMENTALS','Bandwidth, latency, loss and MTU',
  '“Fast network” can refer to several independent properties.',
  T(['Measure','Meaning','Simple example'],[
  ('Bandwidth','Maximum data-carrying rate.','A nominal 1 Gb/s is 125 MB/s before protocol overhead.'),
  ('Throughput','Rate the application actually achieves.','Affected by CPU, queues, transport, storage and overhead.'),
  ('Latency','Time for a packet/response journey.','Round-trip time differs from one-way delay.'),
  ('Packet loss','Packets fail to arrive.','TCP may retransmit; applications can stall or time out.'),
  ('MTU','Maximum packet size allowed on a link.','A tunnel needs room for its extra headers.')],[83,210,210]),
  P('There are eight bits in a byte. Gb/s and GB/s are not the same unit. Rated physical NIC speeds are not measured simulator throughput: virtual device models, guest CPU and the execution host can be the limiting factors.'),
  P('A packet can be small enough for the inner network yet too large after encapsulation. Path MTU behavior, fragmentation policy and TCP MSS affect what happens next. Check the actual profile and path rather than changing every link to one guessed MTU.'),
  Q('A small ping succeeds but large transfers stall. Which additional issue would you investigate?','Packet size/MTU and the path\'s handling of oversized packets, alongside loss, filtering and the application itself.'),refs='N8; report pp. 4, 10 and 11 for simulation/performance limits.')

 add('NETWORKING FUNDAMENTALS','TLS, HTTPS and identity',
  'Delivering packets to the right IP is only the beginning of reaching a trusted service.',
  P('HTTPS uses TLS to protect application traffic. A client checks the server certificate and the intended service identity using its trust configuration. A certificate authority, or CA, is part of the chain of trust; merely reaching TCP port 443 does not validate that identity.'),
  T(['Failure','Different question to ask'],[
  ('Cannot establish transport','Can packets reach the configured service endpoint and return?'),
  ('TLS trust/name error','Is the correct hostname being used, and is the expected CA/certificate valid and trusted?'),
  ('HTTP authentication error','Is the token or client identity acceptable to the application?'),
  ('HTTP permission error','Does this identity have the required organization/provider authorization?')],[160,343]),
  P('In mutual TLS, both ends authenticate with certificates. The internal DPU/controller path and the operator REST path can use different identities. A REST bearer token is not a substitute for an agent\'s certificate.'),
  N('Keep the diagnostic result meaningful','Disabling certificate verification can conceal a wrong endpoint or missing trust configuration. Use the deployment\'s correct CA and covered hostname instead of making insecure TLS the default example.'),
  Q('If TLS succeeds, does that prove the caller is allowed to register a host?','No. The application still enforces authentication and authorization for the requested operation.'),refs='N12; report pp. 9, 13, 17 and 18 for DSX trust and authentication.')

 add('NETWORKING FUNDAMENTALS','A first network inspection exercise',
  'Look at the current state before changing it. Run these commands in the Linux environment you intend to inspect.',
  C('''# Inspection only: no interface, route or firewall changes.
ip -brief link
ip -brief -4 address
ip -4 route show
ip neigh show
ss -lnut

# Replace with the actual service IPv4 address from your lab.
SERVICE_IP='REPLACE_WITH_ACTUAL_SERVICE_IP'
ip -4 route get "$SERVICE_IP"''','READ ONLY - LINUX EXECUTION HOST OR SELECTED LINUX GUEST'),
  B('Find the relevant interface and its link state. A link marked UP does not prove service reachability.',
    'Read its address and prefix. Decide whether the destination is local or needs a next hop.',
    'Inspect the selected route and source address. Use the correct VRF/table when one applies.',
    'Inspect neighbor state and listening transport endpoints. Empty neighbor state alone is not proof of failure before traffic occurs.'),
  N('Then follow the same questions through the lab','Repeat the reasoning at the host, DPU, ToR and service edge. The earlier hop\'s route does not prove the next hop\'s route or the reply path. These Linux commands are not the native macOS command set.'),
  Q('Does ip route get send a successful application request to the destination?','No. It shows a route lookup decision in the selected context. It is useful evidence, not a connectivity or application acceptance test.'),refs='N9, N11; report p. 10 for the full lab acceptance evidence.')
