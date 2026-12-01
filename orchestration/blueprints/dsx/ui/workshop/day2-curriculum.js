// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* Day 2: manual Linux networking. The browser displays commands; it never runs them. */
(()=>{
window.COURSE_PHASES.push({day:2,title:"Operate & Extend Network Topologies"});
window.LESSONS.push(...[
  {
    "id": "routed-management",
    "day": 2,
    "title": "Connect a Routed Out Of Band Network",
    "type": "NETWORK OPERATIONS",
    "component": "Custom network topology",
    "learnTitle": "Configure the network manually with Linux",
    "goal": "Extend management reachability beyond the rack without rebuilding or re-ingesting the three hosts.",
    "context": "Retain the Site, rack, three managed hosts, three DPUs and six BMCs. Configure the external network with ordinary Linux commands. Begin with an isolated namespace exercise, then map the actual management interfaces, address pool and service VIPs without recreating hardware.",
    "activities": [
      {
        "id": "oob-inventory",
        "label": "Inspect the existing interfaces and endpoint identities",
        "description": "Keep the current three host/DPU pairs and six BMC identities. Inspect Linux links and routes and read Site Explorer. Record actual management leases and service VIPs before changing the network. The namespace setup uses separate documentation ranges; it does not renumber the existing rack.",
        "owner": "Linux network operator + DSX Services reads",
        "backend": "Manual Linux networking",
        "code": "# Inspect the Linux host; keep the returned DSX resource IDs separately.\n# List interfaces and link state briefly without changing them.\nip -brief link\n\n# List interface addresses briefly; -n selects a namespace and -4 limits\n# output to IPv4 where supplied.\nip -brief -4 address\n\n# Show existing IPv4 routes in this network context; this is a read, not a\n# route change.\nip -4 route show\n\n# List DSX Kubernetes services with addresses and ports; distinguish\n# LoadBalancer VIPs from ClusterIPs.\nkubectl -n nico-system get services -o wide\n\n# Use the actual namespace if it differs. Do not treat a ClusterIP as a\n# routed VIP.",
        "operation": "get-all-site-explorer-endpoint",
        "reference": "https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/bmc-and-out-of-band-setup",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "oob-segment",
        "label": "Create the Linux management segment and gateway",
        "description": "Open the shared Linux setup below and run section 1 once. It creates four isolated namespaces, three veth links and the management, service and edge segments. Enabling forwarding inside the router namespace does not change host-wide forwarding. Real BMC clients require their actual interface attachment and an allocated management pool.",
        "owner": "Linux network operator",
        "backend": "Manual Linux networking",
        "code": "# After shared setup section 1: List interface addresses briefly; -n\n# selects a namespace and -4 limits output to IPv4 where supplied.\nsudo ip -n dsx-net-rtr -brief address\n\n# Read the router namespace forwarding setting; 1 means IPv4 forwarding is\n# enabled.\nsudo ip netns exec dsx-net-rtr sysctl net.ipv4.ip_forward\n\n# Ask the kernel which route, interface and source address it would use\n# for 198.51.100.10; this sends no packet.\nsudo ip -n dsx-net-oob route get 198.51.100.10\n\n# Send three pings from the management client to check service-probe IP\n# reachability.\nsudo ip netns exec dsx-net-oob ping -c 3 198.51.100.10",
        "operation": null,
        "reference": "https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ip-and-network-configuration",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "oob-return",
        "label": "Add and inspect the request and return routes",
        "description": "The client route points to the Linux gateway and the service endpoint routes back through its own gateway. Inspect both before testing a protocol. The example routes are for the isolated exercise; on an actual service network, install the corresponding return route on its owning gateway.",
        "owner": "Linux network operator",
        "backend": "Manual Linux networking",
        "code": "# These two routes already exist after shared setup; inspect rather than\n# replay. Show existing IPv4 routes in this network context; this is a\n# read, not a route change.\nsudo ip -n dsx-net-oob route show 198.51.100.0/24\n\n# Show existing IPv4 routes in this network context; this is a read, not a\n# route change.\nsudo ip -n dsx-net-svc route show 192.0.2.0/24\n\n# Request the service probe page from the client namespace; fail on HTTP\n# errors and stop after five seconds.\nsudo ip netns exec dsx-net-oob curl --fail --max-time 5 http://198.51.100.10:8080/\n\n# Requires the service probe from shared setup section 2. Observe packets\n# in another terminal; stop with Ctrl-C. Capture HTTP-probe and ping\n# traffic on all router interfaces without resolving names; stop with\n# Ctrl-C.\nsudo ip netns exec dsx-net-rtr tcpdump -ni any 'tcp port 8080 or icmp'",
        "operation": null,
        "reference": "https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/bmc-and-out-of-band-setup",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "oob-bind",
        "label": "Configure a management DHCP relay when required",
        "description": "Actual DHCP clients on a remote Layer 2 segment can use a Linux relay. Select one relay owner and its reachable giaddr; do not run a second relay on the same address/UDP port. First connect the router to the actual DHCP server network and configure the client pool mapping in DSX. Static namespace probes do not acquire DHCP leases.",
        "owner": "Linux network operator + DSX Services reads",
        "backend": "Manual Linux networking",
        "code": "# Optional actual-DHCP variant: install the distribution's dhcrelay\n# package first. Replace the value with the discovered DHCP service\n# address, not a ClusterIP. Require DHCP_SERVER to be set and nonempty;\n# print the supplied error if it is missing.\n: \"${DHCP_SERVER:?Set the actual reachable DHCP service IP}\"\n\n# Ask the kernel which route, interface and source address it would use\n# for \"$DHCP_SERVER\"; this sends no packet.\nsudo ip -n dsx-net-rtr route get \"$DHCP_SERVER\"\n\n# Foreground process; interfaces must reach the clients and server\n# respectively. Run an IPv4 DHCP relay in the router namespace, using the\n# client/server interfaces and actual server IP; -d keeps it in the\n# foreground.\nsudo ip netns exec dsx-net-rtr dhcrelay -4 -d \\\n  -i dsx-r-oob -i dsx-r-svc \"$DHCP_SERVER\"\n\n# In a separate terminal, observe giaddr, replies and the client's actual\n# lease. Do not start a competing DHCP server on this segment.",
        "operation": "get-all-site-explorer-endpoint",
        "reference": "https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/bmc-and-out-of-band-setup",
        "gate": null,
        "language": "sh"
      }
    ],
    "steps": [
      [
        "Inspect the existing interfaces and endpoint identities",
        "Keep the current three host/DPU pairs and six BMC identities. Inspect Linux links and routes and read Site Explorer. Record actual management leases and service VIPs before changing the network. The namespace setup uses separate documentation ranges; it does not renumber the existing rack."
      ],
      [
        "Create the Linux management segment and gateway",
        "Open the shared Linux setup below and run section 1 once. It creates four isolated namespaces, three veth links and the management, service and edge segments. Enabling forwarding inside the router namespace does not change host-wide forwarding. Real BMC clients require their actual interface attachment and an allocated management pool."
      ],
      [
        "Add and inspect the request and return routes",
        "The client route points to the Linux gateway and the service endpoint routes back through its own gateway. Inspect both before testing a protocol. The example routes are for the isolated exercise; on an actual service network, install the corresponding return route on its owning gateway."
      ],
      [
        "Configure a management DHCP relay when required",
        "Actual DHCP clients on a remote Layer 2 segment can use a Linux relay. Select one relay owner and its reachable giaddr; do not run a second relay on the same address/UDP port. First connect the router to the actual DHCP server network and configure the client pool mapping in DSX. Static namespace probes do not acquire DHCP leases."
      ]
    ],
    "ops": [
      {
        "id": "get-all-site-explorer-endpoint",
        "body": null,
        "note": "Read existing state only. This is not a routing-device configuration API."
      }
    ],
    "deliverable": "An observed Linux management request/return path and a separate real-equipment DHCP/attachment handoff.",
    "boundary": "Run selected Linux commands manually on the intended lab host. Browser review, synthetic packet probes and DSX API observations are separate evidence. The page does not execute commands or configure physical routers, shared CNI settings or DSX-managed DPUs.",
    "topics": [
      {
        "title": "Shared Linux networking setup",
        "body": "Linux bridges, namespaces, routes and FRR are the network layer. Real equipment attachment and DSX-controlled DPU behavior are separate. Initial configuration of a real site belongs to its bring-up prerequisites; these activities extend an existing site."
      },
      {
        "title": "What the packet probe establishes",
        "body": "The namespace probes demonstrate the configured Linux routes and software tunnel. They are not extra compute hosts, do not run the host boot chain and do not establish that DSX-managed DPUs have applied a configuration."
      },
      {
        "title": "Network ranges and real equipment",
        "body": "The isolated examples use documentation prefixes: 192.0.2.0/24 for management, 198.51.100.0/24 for a service probe and 203.0.113.0/24 for an external probe. Discover actual equipment leases, prefixes, VTEP addresses and service VIPs before configuring a real attachment."
      }
    ]
  },
  {
    "id": "service-routes",
    "day": 2,
    "title": "Publish DSX Service Routes",
    "type": "NETWORK OPERATIONS",
    "component": "Custom network topology",
    "learnTitle": "Configure the network manually with Linux",
    "goal": "Make the required DSX service VIPs reachable through the existing ToR gateway and the external fabric.",
    "context": "Reuse the existing DSX control plane and its actual service VIPs. Use static Linux routes for the first reachability exercise. Add an explicitly scoped FRR BGP peer only when dynamic service-route advertisement is required; do not start a competing speaker or modify an unrelated router.",
    "activities": [
      {
        "id": "services-vips",
        "label": "Discover the DSX service VIPs and ports",
        "description": "Read the cluster service inventory and the deployed MetalLB objects. Separate externally reachable LoadBalancer VIPs from ClusterIPs, browser proxy addresses and synthetic HTTP probes. Retain the existing service ownership and configured peers.",
        "owner": "Linux network operator + DSX Services reads",
        "backend": "Manual Linux networking",
        "code": "# List DSX Kubernetes services with addresses and ports; distinguish\n# LoadBalancer VIPs from ClusterIPs.\nkubectl -n nico-system get services -o wide\n\n# Read the MetalLB address-pool definitions as YAML; this does not change\n# the pools.\nkubectl -n metallb-system get ipaddresspools -o yaml\n\n# Read the existing MetalLB BGP peers and advertisement rules as YAML.\nkubectl -n metallb-system get bgppeers,bgpadvertisements -o yaml\n\n# Record each actual VIP, port, source network and return path.",
        "operation": "get-all-site",
        "reference": "https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ip-and-network-configuration",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "services-peer",
        "label": "Configure Linux routing or an explicit FRR peer",
        "description": "Start with the isolated static routes. For dynamic service advertisements, use shared setup section 4 to prepare a separate FRR pathspace, attach the actual service transit, and then set the peer values below. The MetalLB side needs the matching BGPPeer/BGPAdvertisement. Inspect an existing peer instead of creating a duplicate.",
        "owner": "Linux network operator",
        "backend": "Manual Linux networking",
        "code": "# Optional live BGP variant; not needed for the static namespace exercise.\n# Require FABRIC_ASN to be set and nonempty; print the supplied error if\n# it is missing.\n: \"${FABRIC_ASN:?Set the dedicated Linux router ASN}\"\n\n# Require METALLB_ASN to be set and nonempty; print the supplied error if\n# it is missing.\n: \"${METALLB_ASN:?Set the existing MetalLB ASN}\"\n\n# Require METALLB_PEER to be set and nonempty; print the supplied error if\n# it is missing.\n: \"${METALLB_PEER:?Set the directly reachable MetalLB speaker address}\"\n\n# Requires the dedicated FRR pathspace from shared setup section 4. In the\n# dedicated FRR instance, select the local BGP ASN and set the peer\n# address and remote ASN; then exit configuration mode.\nsudo vtysh -N dsx-net-rtr \\\n  -c 'configure terminal' -c \"router bgp $FABRIC_ASN\" \\\n  -c \"neighbor $METALLB_PEER remote-as $METALLB_ASN\" -c 'end'\n\n# Show BGP session status for IPv4 peers in the dedicated FRR instance.\nsudo vtysh -N dsx-net-rtr -c 'show bgp ipv4 unicast summary'\n\n# Add exact prefix filters in the next action before expecting route\n# exchange.",
        "operation": null,
        "reference": "https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/network",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "services-policy",
        "label": "Limit imported and exported service routes",
        "description": "For the optional eBGP peer, permit only the actual service VIP /32 on import and the allocated management prefix on export. These IPv4 prefix filters are not EVPN route targets. For EVPN, configure the matching VRF/VNI route-target policy in FRR and DSX separately; static routes do not replace EVPN.",
        "owner": "Linux network operator",
        "backend": "Manual Linux networking",
        "code": "# Optional dedicated FRR pathspace; set these to the real approved values.\n# Require SERVICE_VIP to be set and nonempty; print the supplied error if\n# it is missing.\n: \"${SERVICE_VIP:?Set one actual service VIP}\"\n\n# Require OOB_CIDR to be set and nonempty; print the supplied error if it\n# is missing.\n: \"${OOB_CIDR:?Set the allocated management prefix}\"\n\n# Require METALLB_PEER to be set and nonempty; print the supplied error if\n# it is missing.\n: \"${METALLB_PEER:?Set the existing peer address}\"\n\n# Require FABRIC_ASN to be set and nonempty; print the supplied error if\n# it is missing.\n: \"${FABRIC_ASN:?Set the dedicated router ASN}\"\n\n# In the dedicated FRR instance, permit the service /32 on import and\n# management prefix on export. Apply both IPv4 peer filters, originate the\n# management prefix and exit configuration mode; other prefixes are\n# implicitly denied.\nsudo vtysh -N dsx-net-rtr -c 'configure terminal' \\\n  -c \"ip prefix-list DSX-SERVICE-IN seq 10 permit $SERVICE_VIP/32\" \\\n  -c \"ip prefix-list DSX-MGMT-OUT seq 10 permit $OOB_CIDR\" \\\n  -c \"router bgp $FABRIC_ASN\" -c 'address-family ipv4 unicast' \\\n  -c \"neighbor $METALLB_PEER prefix-list DSX-SERVICE-IN in\" \\\n  -c \"neighbor $METALLB_PEER prefix-list DSX-MGMT-OUT out\" \\\n  -c \"network $OOB_CIDR\" -c 'end'\n\n# The management prefix must exist in this router's RIB. Prefix filters\n# have implicit deny; retain and review all needed service VIPs.",
        "operation": null,
        "reference": "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-network-virtualization",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "services-observe",
        "label": "Test the routed service and its reply path",
        "description": "First test the synthetic HTTP endpoint, then repeat from an actual equipment source using the real service address and required protocol. Correlate the source route, return route, service listener and response. An established BGP session alone is insufficient.",
        "owner": "Linux network operator + DSX Services reads",
        "backend": "Manual Linux networking",
        "code": "# Ask the kernel which route, interface and source address it would use\n# for 198.51.100.10; this sends no packet.\nsudo ip -n dsx-net-oob route get 198.51.100.10\n\n# Ask the kernel which route, interface and source address it would use\n# for 192.0.2.10; this sends no packet.\nsudo ip -n dsx-net-svc route get 192.0.2.10\n\n# Request the service probe page from the client namespace; fail on HTTP\n# errors and stop after five seconds.\nsudo ip netns exec dsx-net-oob curl --fail --max-time 5 http://198.51.100.10:8080/\n\n# Optional BGP observation after the dedicated FRR exercise: Show IPv4\n# routes learned or originated by BGP in the dedicated FRR instance.\n# sudo vtysh -N dsx-net-rtr -c 'show bgp ipv4 unicast'\n\n# Show the routing table known to the dedicated FRR instance.\n# sudo vtysh -N dsx-net-rtr -c 'show ip route'\n\n# For actual DSX HTTPS, supply the deployment CA and authentication.",
        "operation": "get-dpu-machines",
        "reference": "https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/network",
        "gate": null,
        "language": "sh"
      }
    ],
    "steps": [
      [
        "Discover the DSX service VIPs and ports",
        "Read the cluster service inventory and the deployed MetalLB objects. Separate externally reachable LoadBalancer VIPs from ClusterIPs, browser proxy addresses and synthetic HTTP probes. Retain the existing service ownership and configured peers."
      ],
      [
        "Configure Linux routing or an explicit FRR peer",
        "Start with the isolated static routes. For dynamic service advertisements, use shared setup section 4 to prepare a separate FRR pathspace, attach the actual service transit, and then set the peer values below. The MetalLB side needs the matching BGPPeer/BGPAdvertisement. Inspect an existing peer instead of creating a duplicate."
      ],
      [
        "Limit imported and exported service routes",
        "For the optional eBGP peer, permit only the actual service VIP /32 on import and the allocated management prefix on export. These IPv4 prefix filters are not EVPN route targets. For EVPN, configure the matching VRF/VNI route-target policy in FRR and DSX separately; static routes do not replace EVPN."
      ],
      [
        "Test the routed service and its reply path",
        "First test the synthetic HTTP endpoint, then repeat from an actual equipment source using the real service address and required protocol. Correlate the source route, return route, service listener and response. An established BGP session alone is insufficient."
      ]
    ],
    "ops": [
      {
        "id": "get-all-site",
        "body": null,
        "note": "Read existing state only. This is not a routing-device configuration API."
      },
      {
        "id": "get-dpu-machines",
        "body": null,
        "note": "Read existing state only. This is not a routing-device configuration API."
      }
    ],
    "deliverable": "Scoped static routes or a reviewed FRR peer/filter policy with observed service requests and return routes.",
    "boundary": "Run selected Linux commands manually on the intended lab host. Browser review, synthetic packet probes and DSX API observations are separate evidence. The page does not execute commands or configure physical routers, shared CNI settings or DSX-managed DPUs.",
    "topics": [
      {
        "title": "Shared Linux networking setup",
        "body": "Linux bridges, namespaces, routes and FRR are the network layer. Real equipment attachment and DSX-controlled DPU behavior are separate. Initial configuration of a real site belongs to its bring-up prerequisites; these activities extend an existing site."
      },
      {
        "title": "What the packet probe establishes",
        "body": "The namespace probes demonstrate the configured Linux routes and software tunnel. They are not extra compute hosts, do not run the host boot chain and do not establish that DSX-managed DPUs have applied a configuration."
      },
      {
        "title": "Network ranges and real equipment",
        "body": "The isolated examples use documentation prefixes: 192.0.2.0/24 for management, 198.51.100.0/24 for a service probe and 203.0.113.0/24 for an external probe. Discover actual equipment leases, prefixes, VTEP addresses and service VIPs before configuring a real attachment."
      }
    ]
  },
  {
    "id": "admin-fabric",
    "day": 2,
    "title": "Extend the Admin Overlay Across the Fabric",
    "type": "NETWORK OPERATIONS",
    "component": "Custom network topology",
    "learnTitle": "Configure the network manually with Linux",
    "goal": "Follow host provisioning across the existing DPU admin network and a custom Ethernet underlay.",
    "context": "Build and inspect a software underlay, VRF and fixed-peer VXLAN tunnel using iproute2. The software probe is separate from the three-host rack. Keep DPU-local host DHCP, management reachability and the admin provisioning path distinct. A real DSX overlay still needs its supported DPU configuration and matching fabric policy.",
    "activities": [
      {
        "id": "admin-identity",
        "label": "Separate management, host PF and tunnel identities",
        "description": "Read the host-associated DPU record for the actual management, PF and VTEP addresses. Then inspect the Linux exercise separately. Its 192.0.2.0/24, 198.51.100.0/24 and 203.0.113.0/24 ranges are isolated documentation examples, not leases or assigned tenant addresses in the existing rack.",
        "owner": "Linux network operator + DSX Services reads",
        "backend": "Manual Linux networking",
        "code": "# List interface addresses briefly; -n selects a namespace and -4 limits\n# output to IPv4 where supplied.\nsudo ip -n dsx-net-rtr -brief address\n\n# Show existing IPv4 routes in this network context; this is a read, not a\n# route change.\nsudo ip -n dsx-net-rtr route show\n\n# In the real host-associated DPU API response, record separately: DPU OS\n# management lease; DPU BMC lease; host PF/admin IP; VTEP loopback. Port0\n# and Port1 are fabric data links, distinct from management RJ45.",
        "operation": "get-dpu-machines",
        "reference": "https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ip-and-network-configuration",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "admin-underlay",
        "label": "Create a Linux underlay and check its MTU",
        "description": "Run the separate VRF/VXLAN exercise in shared setup section 5. The veth underlay connects two software tunnel endpoints with MTU 1600; the inner VXLAN interfaces use MTU 1500. Reachability and MTU must be correct before testing the overlay. This is independent of the existing rack.",
        "owner": "Linux network operator",
        "backend": "Manual Linux networking",
        "code": "# After shared setup section 5: Show the underlay interface details,\n# including its configured MTU.\nsudo ip -n dsx-vtep-a -details link show ul0\n\n# Ask the kernel which route, interface and source address it would use\n# for 192.0.2.2; this sends no packet.\nsudo ip -n dsx-vtep-a route get 192.0.2.2\n\n# Send three 1600-byte IPv4 packets with fragmentation forbidden to check\n# the underlay MTU.\nsudo ip netns exec dsx-vtep-a ping -c 3 -M do -s 1572 192.0.2.2\n\n# 1572 bytes payload + 28 bytes IPv4/ICMP headers = 1600. Use an actual\n# end-to-end MTU budget on a physical fabric.",
        "operation": null,
        "reference": "https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/network",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "admin-overlay",
        "label": "Create and test the Linux VRF and VXLAN path",
        "description": "The shared Linux setup explicitly creates a VRF, fixed-peer VXLAN interfaces and inner IPs. Inspect and probe that software tunnel. Keep host-PF DHCP local in the DSX architecture; do not send its broadcast through the management relay. This fixed-peer example does not apply a DSX routing profile or implement EVPN signaling.",
        "owner": "Linux network operator",
        "backend": "Manual Linux networking",
        "code": "# The creation commands are in shared setup section 5. Show detailed VXLAN\n# settings, including tunnel peers, VNI and MTU.\nsudo ip -n dsx-vtep-a -details link show vxlan49\n\n# Show the admin VRF routing table, including its inner tunnel and\n# fallback routes.\nsudo ip -n dsx-vtep-a route show table 1049\n\n# Send three pings using the admin VRF and its VXLAN route to test the\n# inner tunnel path.\nsudo ip netns exec dsx-vtep-a ip vrf exec vrf-admin ping -c 3 10.49.0.2\n\n# Observe the outer packets from a second terminal; stop with Ctrl-C.\n# Capture VXLAN UDP 4789 packets on the underlay without resolving names;\n# stop with Ctrl-C.\nsudo ip netns exec dsx-vtep-a tcpdump -ni ul0 'udp port 4789'",
        "operation": null,
        "reference": "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-network-virtualization",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "admin-variant",
        "label": "Place the Linux gateway and document the real handoff",
        "description": "Use the standalone Linux router for the course network. The rack diagram can compare a separate controller-side BlueField, but that is equipment planning, not a prerequisite for the Linux commands. Identify the actual interfaces and preserve DSX ownership of DPU configuration.",
        "owner": "Linux network operator + DSX Services reads",
        "backend": "Manual Linux networking",
        "code": "# List interfaces and link state briefly without changing them.\nsudo ip -n dsx-net-rtr -brief link\n\n# Show existing IPv4 routes in this network context; this is a read, not a\n# route change.\nsudo ip -n dsx-net-rtr route show\n\n# List Linux bridge ports and their bridge membership to identify possible\n# lab attachments.\nbridge link show\n\n# Default course gateway: the dsx-net-rtr Linux namespace. For a real\n# attachment, record the owned bridge/interface and gateway. Do not\n# overwrite DSX-managed DPU interfaces or attach a node management NIC.",
        "operation": "get-all-dpu-machines",
        "reference": "https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/network",
        "gate": null,
        "language": "sh"
      }
    ],
    "steps": [
      [
        "Separate management, host PF and tunnel identities",
        "Read the host-associated DPU record for the actual management, PF and VTEP addresses. Then inspect the Linux exercise separately. Its 192.0.2.0/24, 198.51.100.0/24 and 203.0.113.0/24 ranges are isolated documentation examples, not leases or assigned tenant addresses in the existing rack."
      ],
      [
        "Create a Linux underlay and check its MTU",
        "Run the separate VRF/VXLAN exercise in shared setup section 5. The veth underlay connects two software tunnel endpoints with MTU 1600; the inner VXLAN interfaces use MTU 1500. Reachability and MTU must be correct before testing the overlay. This is independent of the existing rack."
      ],
      [
        "Create and test the Linux VRF and VXLAN path",
        "The shared Linux setup explicitly creates a VRF, fixed-peer VXLAN interfaces and inner IPs. Inspect and probe that software tunnel. Keep host-PF DHCP local in the DSX architecture; do not send its broadcast through the management relay. This fixed-peer example does not apply a DSX routing profile or implement EVPN signaling."
      ],
      [
        "Place the Linux gateway and document the real handoff",
        "Use the standalone Linux router for the course network. The rack diagram can compare a separate controller-side BlueField, but that is equipment planning, not a prerequisite for the Linux commands. Identify the actual interfaces and preserve DSX ownership of DPU configuration."
      ]
    ],
    "ops": [
      {
        "id": "get-dpu-machines",
        "body": null,
        "note": "Read existing state only. This is not a routing-device configuration API."
      },
      {
        "id": "get-all-dpu-machines",
        "body": null,
        "note": "Read existing state only. This is not a routing-device configuration API."
      }
    ],
    "deliverable": "A software underlay/VRF/VXLAN packet observation and a separate real-rack overlay handoff.",
    "boundary": "Run selected Linux commands manually on the intended lab host. Browser review, synthetic packet probes and DSX API observations are separate evidence. The page does not execute commands or configure physical routers, shared CNI settings or DSX-managed DPUs.",
    "topics": [
      {
        "title": "Shared Linux networking setup",
        "body": "Linux bridges, namespaces, routes and FRR are the network layer. Real equipment attachment and DSX-controlled DPU behavior are separate. Initial configuration of a real site belongs to its bring-up prerequisites; these activities extend an existing site."
      },
      {
        "title": "What the packet probe establishes",
        "body": "The namespace probes demonstrate the configured Linux routes and software tunnel. They are not extra compute hosts, do not run the host boot chain and do not establish that DSX-managed DPUs have applied a configuration."
      },
      {
        "title": "Network ranges and real equipment",
        "body": "The isolated examples use documentation prefixes: 192.0.2.0/24 for management, 198.51.100.0/24 for a service probe and 203.0.113.0/24 for an external probe. Discover actual equipment leases, prefixes, VTEP addresses and service VIPs before configuring a real attachment."
      }
    ]
  },
  {
    "id": "tenant-reachability",
    "day": 2,
    "title": "Control Tenant Service & External Access",
    "type": "NETWORK OPERATIONS",
    "component": "Custom network topology",
    "learnTitle": "Configure the network manually with Linux",
    "goal": "Choose which shared services and external destinations a tenant can reach while preserving tenant isolation.",
    "context": "Read the existing tenant/VPC/instance ownership and define a reachability matrix. Use separate Linux VRF tables and an isolated service/edge probe to practice scoped routes. Prove actual tenant isolation at the real interfaces and enforcement points rather than treating a software probe as DSX-applied configuration.",
    "activities": [
      {
        "id": "tenant-scope",
        "label": "Read tenant ownership and prepare separate Linux routing contexts",
        "description": "Read existing instance and VPC IDs first. In the isolated Linux router, create two separate VRF tables to demonstrate routing context separation. They are software examples, not additional DSX VPCs or a change in host ownership. No tenant interfaces are attached until the operator supplies the intended test attachment.",
        "owner": "Linux network operator + DSX Services reads",
        "backend": "Manual Linux networking",
        "code": "# Create a Virtual Routing and Forwarding (VRF) interface using separate\n# routing table 1101.\nsudo ip -n dsx-net-rtr link add vrf-tenant-a type vrf table 1101\n\n# Create a Virtual Routing and Forwarding (VRF) interface using separate\n# routing table 1102.\nsudo ip -n dsx-net-rtr link add vrf-tenant-b type vrf table 1102\n\n# Enable the named interface inside its namespace so it can carry traffic.\nsudo ip -n dsx-net-rtr link set vrf-tenant-a up\n\n# Enable the named interface inside its namespace so it can carry traffic.\nsudo ip -n dsx-net-rtr link set vrf-tenant-b up\n\n# Add a fallback unreachable route in this VRF table so unmatched traffic\n# cannot fall through to another table.\nsudo ip -n dsx-net-rtr route add table 1101 unreachable default metric 4278198272\n\n# Add a fallback unreachable route in this VRF table so unmatched traffic\n# cannot fall through to another table.\nsudo ip -n dsx-net-rtr route add table 1102 unreachable default metric 4278198272\n\n# List the VRF interfaces and their associated routing-table numbers.\nsudo ip -n dsx-net-rtr -details link show type vrf\n\n# Keep these tables separate from the shared probe's main routing table.",
        "operation": "get-all-instance",
        "reference": "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-routing-profiles",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "tenant-services",
        "label": "Route only the required service destinations",
        "description": "Retain the service-only route in the common probe exercise and leave external destinations unconfigured. For actual tenant interfaces, add the selected service prefix in that tenant VRF with its real reachable next hop and a corresponding service-side return route. Do not import other tenant routes as a shortcut.",
        "owner": "Linux network operator",
        "backend": "Manual Linux networking",
        "code": "# Concrete service-only route from the common Linux packet probe: Show\n# existing IPv4 routes in this network context; this is a read, not a\n# route change.\nsudo ip -n dsx-net-oob route show 198.51.100.0/24\n\n# Ask the kernel which route, interface and source address it would use\n# for 198.51.100.10; this sends no packet.\nsudo ip -n dsx-net-oob route get 198.51.100.10\n\n# Ask the kernel which route, interface and source address it would use\n# for 192.0.2.10; this sends no packet.\nsudo ip -n dsx-net-svc route get 192.0.2.10\n\n# A real tenant table additionally needs its actual interface and gateway:\n# Template only: route the approved service prefix inside the chosen\n# tenant table through its reachable interface and next hop.\n# ip -n ROUTER_NS route add table TENANT_TABLE SERVICE_PREFIX \\\n#   via TENANT_REACHABLE_NEXT_HOP dev TENANT_INTERFACE\n\n# Routing and firewall/ACL permission remain separate requirements.",
        "operation": null,
        "reference": "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-network-virtualization",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "tenant-edge",
        "label": "Add an explicit external route and return path",
        "description": "The synthetic client initially lacks an external route. Add only the documentation prefix used by the edge probe, then check both directions. For a real tenant, use its VRF/table, approved destination, border next hop and enforcement policy. The management firewall is not automatically the tenant egress gateway.",
        "owner": "Linux network operator",
        "backend": "Manual Linux networking",
        "code": "# Run once after shared setup; the edge probe server must be running. Add\n# only the external-probe prefix via the management gateway; metric 42000\n# identifies this static exercise route.\nsudo ip -n dsx-net-oob route add 203.0.113.0/24 \\\n  via 192.0.2.1 dev eth0 proto static metric 42000\n\n# Ask the kernel which route, interface and source address it would use\n# for 192.0.2.10; this sends no packet.\nsudo ip -n dsx-net-edge route get 192.0.2.10\n\n# Request the external probe page from the client namespace; fail on HTTP\n# errors and stop after five seconds.\nsudo ip netns exec dsx-net-oob curl --fail --max-time 5 http://203.0.113.10:8080/\n\n# These are synthetic probe addresses, not actual tenant IPs. Use a\n# selected prefix rather than changing a host/node default route.",
        "operation": null,
        "reference": "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-network-virtualization",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "tenant-evidence",
        "label": "Measure allowed and denied traffic on Linux",
        "description": "Record allowed service and edge requests with responses, then remove only the route created in the previous action and confirm the client has no external path. This is a Linux routing-policy demonstration. A real tenant-isolation conclusion needs the actual tenant interfaces and enforcement points; a missing route alone does not certify a firewall.",
        "owner": "Linux network operator + DSX Services reads",
        "backend": "Manual Linux networking",
        "code": "# Request the service probe page from the client namespace; fail on HTTP\n# errors and stop after five seconds.\nsudo ip netns exec dsx-net-oob curl --fail --max-time 5 http://198.51.100.10:8080/\n\n# Request the external probe page from the client namespace; fail on HTTP\n# errors and stop after five seconds.\nsudo ip netns exec dsx-net-oob curl --fail --max-time 5 http://203.0.113.10:8080/\n\n# Remove only the exact exercise route added in the previous action.\n# Delete only the matching external-probe route, including its next hop,\n# interface, protocol and metric.\nsudo ip -n dsx-net-oob route delete 203.0.113.0/24 \\\n  via 192.0.2.1 dev eth0 proto static metric 42000\n\n# Expected: network unreachable; stop and investigate if a different route\n# exists. Look up the external destination; report an unexpected route if\n# lookup succeeds, otherwise inspect the expected failure.\nif sudo ip -n dsx-net-oob route get 203.0.113.10; then\n\n  # Print a warning to standard error when an external route still exists.\n  printf 'Unexpected external route; inspect before proceeding.\\n' >&2\nelse\n\n  # Explain the expected unreachable result; inspect the actual lookup\n  # error before accepting it.\n  printf 'Inspect the lookup error above; Network is unreachable is expected.\\n'\nfi\n\n# Record actual same-tenant/cross-tenant probes separately on their real\n# interfaces.",
        "operation": "get-vpc",
        "reference": "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-routing-profiles",
        "gate": null,
        "language": "sh"
      }
    ],
    "steps": [
      [
        "Read tenant ownership and prepare separate Linux routing contexts",
        "Read existing instance and VPC IDs first. In the isolated Linux router, create two separate VRF tables to demonstrate routing context separation. They are software examples, not additional DSX VPCs or a change in host ownership. No tenant interfaces are attached until the operator supplies the intended test attachment."
      ],
      [
        "Route only the required service destinations",
        "Retain the service-only route in the common probe exercise and leave external destinations unconfigured. For actual tenant interfaces, add the selected service prefix in that tenant VRF with its real reachable next hop and a corresponding service-side return route. Do not import other tenant routes as a shortcut."
      ],
      [
        "Add an explicit external route and return path",
        "The synthetic client initially lacks an external route. Add only the documentation prefix used by the edge probe, then check both directions. For a real tenant, use its VRF/table, approved destination, border next hop and enforcement policy. The management firewall is not automatically the tenant egress gateway."
      ],
      [
        "Measure allowed and denied traffic on Linux",
        "Record allowed service and edge requests with responses, then remove only the route created in the previous action and confirm the client has no external path. This is a Linux routing-policy demonstration. A real tenant-isolation conclusion needs the actual tenant interfaces and enforcement points; a missing route alone does not certify a firewall."
      ]
    ],
    "ops": [
      {
        "id": "get-all-instance",
        "body": null,
        "note": "Read existing state only. This is not a routing-device configuration API."
      },
      {
        "id": "get-vpc",
        "body": null,
        "note": "Read existing state only. This is not a routing-device configuration API."
      }
    ],
    "deliverable": "A tenant reachability matrix, scoped Linux route changes and actual interface-level evidence where available.",
    "boundary": "Run selected Linux commands manually on the intended lab host. Browser review, synthetic packet probes and DSX API observations are separate evidence. The page does not execute commands or configure physical routers, shared CNI settings or DSX-managed DPUs.",
    "topics": [
      {
        "title": "Shared Linux networking setup",
        "body": "Linux bridges, namespaces, routes and FRR are the network layer. Real equipment attachment and DSX-controlled DPU behavior are separate. Initial configuration of a real site belongs to its bring-up prerequisites; these activities extend an existing site."
      },
      {
        "title": "What the packet probe establishes",
        "body": "The namespace probes demonstrate the configured Linux routes and software tunnel. They are not extra compute hosts, do not run the host boot chain and do not establish that DSX-managed DPUs have applied a configuration."
      },
      {
        "title": "Network ranges and real equipment",
        "body": "The isolated examples use documentation prefixes: 192.0.2.0/24 for management, 198.51.100.0/24 for a service probe and 203.0.113.0/24 for an external probe. Discover actual equipment leases, prefixes, VTEP addresses and service VIPs before configuring a real attachment."
      }
    ]
  },
  {
    "id": "topology-change",
    "day": 2,
    "title": "Change Routing Policy & Plan Rollback",
    "type": "NETWORK OPERATIONS",
    "component": "Custom network topology",
    "learnTitle": "Configure the network manually with Linux",
    "goal": "Prepare a controlled routing change without losing management access or inventing APIs missing from the lab release.",
    "context": "Save the Linux routes and the existing DSX state, apply one precisely scoped route change, inspect its effect and reverse it explicitly. Keep newer DSX profile-change and inactive-VNI APIs release-gated; Linux route commands neither upgrade the service nor apply a DPU routing profile.",
    "activities": [
      {
        "id": "change-baseline",
        "label": "Save the Linux and DSX starting state",
        "description": "Create a local evidence directory and save interfaces, route tables and rules from the owned namespace. Read the relevant VPC and ownership state separately. Record the exact change and reversal command, access path and responsible operator. A route snapshot is evidence, not an automatic full-state rollback.",
        "owner": "Linux network operator + DSX Services reads",
        "backend": "Manual Linux networking",
        "code": "# Create a new temporary directory and save its path for the before-change\n# observations.\nEVIDENCE=$(mktemp -d /tmp/dsx-routing-change.XXXXXX)\n\n# Save interface addresses as JSON in the evidence directory.\nsudo ip -n dsx-net-rtr -j address show > \"$EVIDENCE/router-addresses.json\"\n\n# Save all routing tables from this namespace as JSON in the evidence\n# directory.\nsudo ip -n dsx-net-rtr -j route show table all > \"$EVIDENCE/router-routes.json\"\n\n# Save the namespace policy-routing rules as JSON; these rules select\n# which route table is consulted.\nsudo ip -n dsx-net-rtr -j rule show > \"$EVIDENCE/router-rules.json\"\n\n# Save all routing tables from this namespace as JSON in the evidence\n# directory.\nsudo ip -n dsx-net-oob -j route show table all > \"$EVIDENCE/client-routes.json\"\n\n# Print the directory containing the saved JSON observations.\nprintf 'Saved observations in %s\\n' \"$EVIDENCE\"\n\n# Record current DSX VPC/profile/VNI state and the proposed route\n# separately.",
        "operation": "get-vpc",
        "reference": "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/changing-a-vpc-routing-profile",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "change-release",
        "label": "Separate Linux changes from release-gated DSX APIs",
        "description": "The Linux commands can be practiced without changing a DSX routing profile. Newer routing-profile read/change and inactive-VNI release APIs are absent from the pinned course contract. Keep them as reference only until a compatible deployed release is selected; a Linux route or VRF does not apply that DSX configuration.",
        "owner": "Linux network operator",
        "backend": "Manual Linux networking",
        "code": "# Newer-release references only; unavailable in the pinned workbench.\n# Before PATCH, check the deployed release and the linked preparation guide:\n# FNN, named profiles with opposite internal settings, no site_global_vpc_vni,\n# permitted tenant access_tier, supported attachments/overrides and enough\n# capacity in disjoint VNI pools. Verify Core and every affected DPU build.\n# Hold changes to attachments, peerings and profiles through verification.\n\n# Authoritative Core state: save active/retained VNIs and the exact version.\n# Ordinary VPC inventory can lag; its read is not a convergence check.\nGET /v2/org/{org}/nico/vpc/{vpcId}/routing-profile\n\n# INTERNAL is an example configured destination. REST reads the Core\n# version internally; do not add ifVersionMatch to this PATCH.\nPATCH /v2/org/{org}/nico/vpc/{vpcId}/routing-profile\n{\"routingProfile\":\"INTERNAL\"}\n\n# Before release, verify applied configuration and old-VNI withdrawal on\n# attached and directly peered DPUs and the fabric, then run traffic probes.\n# Keep the old allocation if any affected consumer remains unverified.\n# Read authoritative state again and use that exact version/inactive VNI.\nPOST /v2/org/{org}/nico/vpc/{vpcId}/routing-profile/release-inactive-vni\n{\"ifVersionMatch\":\"READ_CURRENT_VERSION\",\"expectedInactiveVni\":12345}\n\n# 12345 is illustrative. Use the observed inactive VNI, never a default.\n# Inspect state after a lost response; do not retry with a fresh guard.\n# Reversal rechecks current policy. A retained VNI does not guarantee rollback.",
        "operation": null,
        "reference": "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/changing-a-vpc-routing-profile",
        "gate": "Newer API required · unavailable in the pinned workbench",
        "language": "http"
      },
      {
        "id": "change-stage",
        "label": "Apply one named Linux route change",
        "description": "Use the isolated client and the route metric reserved for this exercise. Confirm the prefix is currently absent, add it once, test a request and its reply, and save the observation. The command changes Linux routing only; DSX profile changes and real fabric policy remain separate owner-controlled operations.",
        "owner": "Linux network operator",
        "backend": "Manual Linux networking",
        "code": "# Inspect first. If this prefix already has a route, reconcile it instead\n# of replaying. Show existing IPv4 routes in this network context; this is\n# a read, not a route change.\nsudo ip -n dsx-net-oob route show 203.0.113.0/24\n\n# Add only the external-probe prefix via the management gateway; metric\n# 42000 identifies this static exercise route.\nsudo ip -n dsx-net-oob route add 203.0.113.0/24 \\\n  via 192.0.2.1 dev eth0 proto static metric 42000\n\n# Ask the kernel which route, interface and source address it would use\n# for 203.0.113.10; this sends no packet.\nsudo ip -n dsx-net-oob route get 203.0.113.10\n\n# Ask the kernel which route, interface and source address it would use\n# for 192.0.2.10; this sends no packet.\nsudo ip -n dsx-net-edge route get 192.0.2.10\n\n# Request the external probe page from the client namespace; fail on HTTP\n# errors and stop after five seconds.\nsudo ip netns exec dsx-net-oob curl --fail --max-time 5 http://203.0.113.10:8080/\n\n# Keep the baseline and the exact inverse command beside this evidence.",
        "operation": null,
        "reference": "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/changing-a-vpc-routing-profile",
        "gate": null,
        "language": "sh"
      },
      {
        "id": "change-rollback",
        "label": "Reverse the Linux change and inspect any retained DSX allocation",
        "description": "Delete only the exact route created by the exercise and recheck service access and the intended external restriction. Do not flush a routing table or restore a broad snapshot over unrelated changes. For a separate DSX profile migration, release an inactive VNI only through a compatible API after observing DPU/fabric convergence with the required version guards.",
        "owner": "Linux network operator + DSX Services reads",
        "backend": "Manual Linux networking",
        "code": "# Delete only the matching external-probe route, including its next hop,\n# interface, protocol and metric.\nsudo ip -n dsx-net-oob route delete 203.0.113.0/24 \\\n  via 192.0.2.1 dev eth0 proto static metric 42000\n\n# Show existing IPv4 routes in this network context; this is a read, not a\n# route change.\nsudo ip -n dsx-net-oob route show\n\n# Request the service probe page from the client namespace; fail on HTTP\n# errors and stop after five seconds.\nsudo ip netns exec dsx-net-oob curl --fail --max-time 5 http://198.51.100.10:8080/\n\n# Expected restriction: no route to this external destination. Look up the\n# external destination; report an unexpected route if lookup succeeds,\n# otherwise inspect the expected failure.\nif sudo ip -n dsx-net-oob route get 203.0.113.10; then\n\n  # Print a warning to standard error when an external route still exists.\n  printf 'Unexpected external route; inspect before proceeding.\\n' >&2\nelse\n\n  # Explain the expected unreachable result; inspect the actual lookup\n  # error before accepting it.\n  printf 'Inspect the lookup error above; Network is unreachable is expected.\\n'\nfi\n\n# Expected failures are observations; do not blindly replay a previous\n# mutation. Guarded release-inactive-vni is a separate DSX operation, not\n# a Linux command.",
        "operation": "get-vpc",
        "reference": "https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/changing-a-vpc-routing-profile",
        "gate": null,
        "language": "sh"
      }
    ],
    "steps": [
      [
        "Save the Linux and DSX starting state",
        "Create a local evidence directory and save interfaces, route tables and rules from the owned namespace. Read the relevant VPC and ownership state separately. Record the exact change and reversal command, access path and responsible operator. A route snapshot is evidence, not an automatic full-state rollback."
      ],
      [
        "Separate Linux changes from release-gated DSX APIs",
        "The Linux commands can be practiced without changing a DSX routing profile. Newer routing-profile read/change and inactive-VNI release APIs are absent from the pinned course contract. Keep them as reference only until a compatible deployed release is selected; a Linux route or VRF does not apply that DSX configuration."
      ],
      [
        "Apply one named Linux route change",
        "Use the isolated client and the route metric reserved for this exercise. Confirm the prefix is currently absent, add it once, test a request and its reply, and save the observation. The command changes Linux routing only; DSX profile changes and real fabric policy remain separate owner-controlled operations."
      ],
      [
        "Reverse the Linux change and inspect any retained DSX allocation",
        "Delete only the exact route created by the exercise and recheck service access and the intended external restriction. Do not flush a routing table or restore a broad snapshot over unrelated changes. For a separate DSX profile migration, release an inactive VNI only through a compatible API after observing DPU/fabric convergence with the required version guards."
      ]
    ],
    "ops": [
      {
        "id": "get-vpc",
        "body": null,
        "note": "Read existing state only. This is not a routing-device configuration API."
      }
    ],
    "deliverable": "Before/after Linux route observations, an exact inverse change and a separately release-qualified DSX migration plan.",
    "boundary": "Run selected Linux commands manually on the intended lab host. Browser review, synthetic packet probes and DSX API observations are separate evidence. The page does not execute commands or configure physical routers, shared CNI settings or DSX-managed DPUs.",
    "topics": [
      {
        "title": "Shared Linux networking setup",
        "body": "Linux bridges, namespaces, routes and FRR are the network layer. Real equipment attachment and DSX-controlled DPU behavior are separate. Initial configuration of a real site belongs to its bring-up prerequisites; these activities extend an existing site."
      },
      {
        "title": "What the packet probe establishes",
        "body": "The namespace probes demonstrate the configured Linux routes and software tunnel. They are not extra compute hosts, do not run the host boot chain and do not establish that DSX-managed DPUs have applied a configuration."
      },
      {
        "title": "Network ranges and real equipment",
        "body": "The isolated examples use documentation prefixes: 192.0.2.0/24 for management, 198.51.100.0/24 for a service probe and 203.0.113.0/24 for an external probe. Discover actual equipment leases, prefixes, VTEP addresses and service VIPs before configuring a real attachment."
      },
      {
        "title": "Release-qualified DSX routing operations",
        "body": "Newer routing-profile mutations are absent from the pinned course contract. Retain authoritative starting state and version guards on a compatible release; do not substitute Linux route success for DPU/fabric convergence."
      }
    ]
  }
]);
})();
