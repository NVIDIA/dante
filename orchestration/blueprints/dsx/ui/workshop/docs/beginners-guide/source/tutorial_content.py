# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Beginner tutorial content, derived from the reviewed report and API bundle."""
import json
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]
API=json.loads((ROOT/'output/api/dante-vmctl-api/api-examples.json').read_text())
CHAPTERS=[]
def P(s):return ('p',s)
def H(s):return ('h',s)
def B(*s):return ('bullets',list(s))
def C(s,label='EXAMPLE - READ BEFORE RUNNING'):return ('code',s.strip('\n'),label)
def T(head,rows,widths=None):return ('table',head,rows,widths)
def N(title,body):return ('note',title,body)
def Q(question,answer):return ('quiz',question,answer)
def D(kind):return ('diagram',kind)
def add(part,title,lead,*blocks,refs=''):
 CHAPTERS.append(dict(number=len(CHAPTERS)+1,part=part,title=title,lead=lead,blocks=list(blocks),refs=refs))

add('START HERE','What you are going to build',
 'You are building a small software version of an AI-factory rack so you can practice infrastructure operations.',
 P('The lab has one Site, one logical rack and three compute hosts. Each host has a companion DPU and two independent management controllers. In the vmctl DPF profile, a virtual Top of Rack switch connects the three DPUs. DSX Services manage the resulting infrastructure.'),
 T(['Thing you want to learn','What the lab lets you observe'],[
 ('Ingest a host','Declare its identity, discover it and follow its lifecycle.'),
 ('Boot through a DPU','Local DHCP, network boot and provisioning traffic.'),
 ('Connect infrastructure services','Routes, service addresses, VXLAN and return traffic.'),
 ('Use the APIs','Requests that declare intent and reads that observe progress.')]),
 N('The finish line','Three hosts are associated with their declared inventory, their DPUs have provisioned, and the hosts reach Ready. We also check the real boot and network path. A picture of a GPU rack does not mean the lab executes GPU workloads or reproduces NVLink.'),
 P('This guide explains the reviewed 22 October report. Written 23 October 2026, it keeps the same pinned code and API contract rather than silently assuming a newer deployment. It does not report a new live lab test.'),
 Q('Will these examples automatically create a production AI factory?','No. They explain and operate the selected emulated lab. Production hardware, scale, performance and HA require their own validation.'),refs='Report pp. 1-4; S1-S3.')

add('START HERE','Meet the people in the story',
 'Several tools participate. Giving each one a clear job removes much of the confusion.',
 T(['Name','Plain-English job'],[
 ('DSX Simulation Lab','The lab organizer. It prepares artifacts, runs workflows and connects the virtual rack to services.'),
 ('vmctl and its vm executable','The virtual-machine manager used by this reviewed DSX path. It manages VM and network lifecycle.'),
 ('QEMU','The engine underneath that presents a virtual computer and its devices.'),
 ('DSX Services / NICo','The infrastructure controller and cooperating services that ingest and manage hosts. API paths still use nico.'),
 ('DPF','DOCA Platform Framework: the DPU provisioning and service-management framework used by this profile.'),
 ('You','The operator who supplies configuration, declares inventory and checks the outcome.')]),
 P('Think of DSX as the workshop organizer, vmctl as the equipment manager and DSX Services as the team that operates the equipment. Creating a virtual machine and ingesting it into DSX are different jobs.'),
 N('Two sequences','First, DSX Simulation Lab and vmctl make the virtual hardware exist. Then DSX Services discovers, configures and operates it. DSX does not need you to manually simulate a successful discovery response.'),
 Q('Which component is responsible for creating the VM process?','The vmctl/QEMU layer, orchestrated by DSX Simulation Lab. DSX Services subsequently manages the represented machine through its controller interfaces.'),refs='Report pp. 1, 7, 13; S1-S3.')

add('HARDWARE BASICS','Count the thirteen virtual machines',
 'A three-host lab needs more than three VMs because management controllers and DPUs run independently.',
 D('rack'),
 P('For each compute host, there are four VMs: the host, its host BMC, its DPU and that DPU\'s BMC. Three groups make twelve VMs. Add one virtual ToR and the total is thirteen.'),
 P('The existing MicroK8s control plane is outside this count. DSX removes the extra control-plane VM present in the standalone reference example. “One rack” is the learning arrangement; the physical rack-management API is a separate integration.'),
 Q('If you shut down Host 1, should its host BMC disappear?','No. Independent management is the point. The BMC must remain available to inspect and restart its paired host.'),refs='Report pp. 1, 3, 6; S1, S2.')

add('HARDWARE BASICS','Host, DPU and BMC: three different jobs',
 'A DPU is a small computer with networking capabilities. A BMC is a separate management controller.',
 B('<b>Compute host:</b> the CPU, memory and storage environment that boots firmware and an operating system. A physical system may also contain GPUs and other NICs.',
   '<b>DPU:</b> a Data Processing Unit. BlueField combines its own processor, OS and networking functions; it can manage the host-facing network path independently of the host OS.',
   '<b>BMC:</b> a Baseboard Management Controller. In physical hardware, it is hardware running management firmware/software. It provides remote inventory, sensors and power/boot controls.',
   '<b>Redfish:</b> the HTTP management API a controller can call on a BMC. It is a protocol, not another card.'),
 P('In this lab, BMC behavior runs in separate VMs with software services. A management API call must eventually reach the paired VM\'s actual power/boot mechanism; returning HTTP success alone is not sufficient.'),
 N('A practical example','DSX asks the host BMC to restart the host. The host OS restarts. The DPU and both BMCs can remain alive, just as independent components would in a real chassis.'),
 Q('Is the DPU BMC the same thing as the DPU Linux OS?','No. They are separate management and operating-system environments, even when a physical card shares a management connector.'),refs='Report pp. 3, 9, 12; S1-S3.')

add('HARDWARE BASICS','Understand the card interfaces',
 'An interface name does not necessarily mean a socket you can touch.',
 T(['Label','What it means'],[
 ('Out Of Band / OOB','A management path used to reach BMCs and DPU management endpoints independently of the host\'s provisioning data path.'),
 ('Port0 and Port1','The DPU\'s external, fabric-facing data ports. In the lab both uplinks remain connected for each DPU.'),
 ('PCIe','The internal connection through which the host sees the DPU\'s NIC functions.'),
 ('PF / VF','A Physical Function is a PCIe function; a Virtual Function is a virtualized function exposed by a capable device. Neither term means an external cable port.'),
 ('Representor','A DPU-side interface associated with a host function, such as pf0hpf. Software can use it to forward or control traffic for that function.')]),
 P('When the diagram says “boot on the DPU host PF,” it means the host uses the DPU-provided NIC function as its network boot interface. It does not mean boot from the DPU\'s OOB management port.'),
 N('Simulation boundary','The main DPF profile contains modeled mlx5 devices. A plain virtio interface can demonstrate packet transport, but its existence does not establish the same device, driver and DPF behavior.'),
 Q('Which carries host boot DHCP in this design: OOB or the host PF?','The host-facing PF path to the local DPU DHCP service. OOB serves a different management purpose.'),refs='Report pp. 2, 4, 12; S1-S3.')

add('NETWORK BASICS','Addresses, names and IDs',
 'Different identifiers answer different questions. Do not substitute one for another.',
 T(['Identifier','Example','Question it answers'],[
 ('MAC address','02:00:00:01:00:04','Which network interface is this?'),
 ('IP address','192.168.50.10','Where can I send packets now?'),
 ('DNS name','A configured API hostname','Which human-readable name resolves to an address?'),
 ('Serial number','MT020000010003','Which physical or modeled component is this?'),
 ('Site UUID','11111111-... (example only)','Which DSX Site record owns the resource?'),
 ('Machine ID','Returned by DSX after discovery','Which managed machine does the API refer to?')],[100,165,238]),
 P('The organization in /v2/org/{org}/nico is an organization name. siteId is a UUID. The host chassis serial and DPU serial are identities from the modeled hardware. A VM name is useful to vmctl, but is not a DSX Machine ID.'),
 H('A quick subnet example'),
 P('192.168.50.0/24 describes a network prefix, not one device. /24 indicates 24 network bits. A /30 leaves two ordinary IPv4 host addresses; this lab uses them for the ToR-to-control-plane transit. A /32 route identifies one exact IPv4 address, such as a service VIP.'),
 Q('Can you fill machineId with nico-local-dpf-host-1?','No. Read the associated machineId returned by DSX. The VM name and controller ID are different identifiers.'),refs='Report pp. 5, 14-17; A1, S21.')

add('NETWORK BASICS','Separate the three network purposes',
 'Management, the local host-DPU link and fabric transport are three different paths.',
 D('planes'),
 B('<b>Management:</b> DSX reaches BMC and DPU management endpoints. The default OOB prefix is 192.168.50.0/24.',
   '<b>Local host-DPU path:</b> the host talks to its DPU-provided gateway/DHCP environment. Host admin addressing uses 192.168.49.0/24 in this lab.',
   '<b>Fabric:</b> DPU VTEPs communicate through the ToR. The default VTEP/fabric domain is 10.120.0.0/24.'),
 P('The service transit, 10.125.0.0/30, connects the virtual ToR to the existing control plane. It is an additional link with a specific routing job. A Linux bridge or exported vmctl network provides connectivity; it does not automatically provide all the routes and policies.'),
 Q('Does a successful SSH connection to the DPU management IP prove that the host can fetch its boot image?','No. That checks management access. The host must also have the correct local address, overlay route, service destination and return route.'),refs='Report pp. 3, 5, 18; S1, S4-S7.')

add('NETWORK BASICS','DHCP and DNS: learn the difference',
 'DHCP tells a new client how to use a network. DNS turns names into addresses.',
 P('At boot, the host firmware needs an IP address and instructions about where to obtain boot content. In this design, a DHCP service on the attached DPU answers the host locally. That host DHCP broadcast does not cross the spine fabric as a relayed broadcast or VXLAN exchange.'),
 P('The DPU service can still obtain policy or allocation information from the controller. “Local DHCP” describes where the host exchange is handled, not a claim that the DPU never communicates with DSX.'),
 T(['You observe','What to inspect'],[
 ('Host never gets an address','Host boot interface, host-facing link, DPU DHCP service and its supplied configuration.'),
 ('Host has an address but name lookup fails','Advertised DNS resolver, resolver reachability and the expected hostname records.'),
 ('BMC address is missing','The separate management DHCP/inventory path; do not debug only the host-local DHCP service.')]),
 N('Bootstrapping comes first','The original five-stage host flow assumes that the DPU OS and its services are already prepared. DPF\'s DPU installation happens before the host can depend on local DHCP and HBN.'),
 Q('If DHCP succeeds, is DNS guaranteed to work?','No. Address assignment and name resolution are separate services with separate reachability requirements.'),refs='Report pp. 2, 7, 9; S1, S4, S9.')

add('NETWORK BASICS','VRF, VLAN and VNI without the word soup',
 'These names describe different kinds of separation. They are not interchangeable.',
 T(['Term','Useful mental model','Technical meaning'],[
 ('VRF','A separate address book','A separate routing context/table and its associated interfaces.'),
 ('VLAN','A separate local Ethernet group','Layer 2 separation within a switched network.'),
 ('VNI','A forwarding-context label on a tunnel','A VXLAN Network Identifier; the receiving VTEP uses it to select the right context.'),
 ('Bridge','A local Ethernet connector','A software or hardware forwarding domain joining Ethernet interfaces.')],[68,170,265]),
 P('The host admin VRF contains routes used for infrastructure provisioning. Later, tenant traffic may use a different VRF. The same physical DPU can support multiple routing contexts while keeping their forwarding decisions separate.'),
 P('The VNI tells the tunnel receiver which context the packet belongs to. A route target determines whether a route should be imported into a context. Matching a VNI number does not automatically establish the right routing policy.'),
 N('What to do in this lab','Let DSX/HBN allocate and report the admin context. Main\'s gateway code reads the active HBN VNI and route targets rather than relying on a guessed ADMIN_VNI.'),
 Q('Is VNI 50100 always the same thing as route target :50100?','No. They are different fields with different jobs. Some configurations choose similar numbers, but that is a configuration choice.'),refs='Report pp. 5, 12, 18; S6, S7, W3.')

add('NETWORK BASICS','VXLAN and the underlay',
 'An overlay packet travels inside another packet, like a letter inside a delivery envelope.',
 D('tunnel'),
 P('The host wants to reach a DSX service. Its DPU selects the administrative routing context and a remote destination. The DPU\'s VTEP wraps the inner traffic in VXLAN, UDP and IP headers. The underlay forwards that outer IP packet. The destination VTEP removes the wrapper and forwards the original traffic.'),
 P('VTEP means VXLAN Tunnel Endpoint. In the production image, the two ends are DPUs. In the reviewed DPF lab, the service-side endpoint is the virtual ToR gateway. The green logical overlay and blue underlay in the image are two views of the same journey.'),
 H('Why MTU matters'),
 P('MTU is the maximum packet size allowed on a link. Encapsulation adds headers. Every relevant link must accommodate the chosen packet sizes, or the inner traffic must be sized appropriately. Do not assume one MTU works everywhere; check the generated profile and actual links.'),
 Q('What should the underlay know about a host\'s tenant or admin address?','It mainly needs reachability between tunnel endpoints. The overlay endpoints handle the inner network contexts.'),refs='Report pp. 2-5; S7; networking concepts linked in the report.')

add('NETWORK BASICS','BGP, EVPN and route targets',
 'BGP exchanges reachability information. EVPN carries virtual-network reachability using BGP.',
 P('FRR is the routing software used by the virtual ToR. BGP neighbors exchange routes. An ASN identifies a routing domain in that exchange; it is neither a VNI nor a host IP.'),
 T(['Route policy in this design','Meaning'],[
 ('Admin side exports ...:50400','Advertise the administrative host reachability with this route-target tag.'),
 ('Service side imports that target','Accept the relevant admin routes so replies can return to hosts.'),
 ('Service side exports ...:50100','Advertise the permitted provisioning service routes.'),
 ('Admin side imports that target','Make the DSX services reachable from the host admin context.')]),
 P('The full route target includes an ASN-like global administrator and a local value, such as ASN:50400. The shorthand :50400 alone is not a complete production configuration. EVPN Type-5 routes carry IP-prefix reachability in this lab\'s gateway logic.'),
 N('A useful test','A BGP session can be Established while the required route is still absent or unusable. Check the session, the advertised/imported route and the installed forwarding route.'),
 Q('Does a BGP Established status prove the host can boot?','No. You still need the service routes, return path, DNS, DHCP and actual boot execution.'),refs='Report pp. 5, 10, 18; S5-S7, S15, S16, W3.')

add('NETWORK BASICS','MetalLB, VIPs and the return path',
 'A service address must be reachable in both directions.',
 P('A Kubernetes Service gives clients a stable way to reach a workload. MetalLB advertises allocated LoadBalancer addresses, called VIPs here. The VIP is the address of a service, not necessarily the address of one pod or the ARM64 host.'),
 T(['Reviewed DPF lab parameter','Value'],[
 ('MetalLB BGP ASN','64512'),('Virtual ToR BGP ASN','65000'),
 ('Transit prefix','10.125.0.0/30'),('ToR transit IP','10.125.0.1'),
 ('Control-plane host transit IP','10.125.0.2'),('Service advertisement','Allocated VIP /32 routes')],[250,253]),
 P('A request travels from host to DPU, through the overlay/ToR and toward the service VIP. The response must find the host\'s admin address. Main installs the necessary return routes on the ToR and the ARM64 host and checks service routes on HBN.'),
 N('An important production/lab difference','The production image peers MetalLB with a control-plane BF3 over /31. This DPF lab peers MetalLB with the virtual ToR over /30. Both serve the same reachability purpose, but they are not the same topology.'),
 Q('Should you copy a service VIP from a screenshot?','No. Read the allocated service addresses from the actual deployment and selected MetalLB pools.'),refs='Report pp. 4, 5, 10; S4-S7, S15, S16.')

add('FOLLOW ONE BOOT','Read the original five stages',
 'Now put the pieces together by following Host 1.',
 T(['Stage','What happens','What you could observe'],[
 ('1. Boot control','DSX reaches the managing BMC over OOB, selects network boot and restarts the host.','Redfish operation and changed host boot identity.'),
 ('2. Local address','Host firmware uses the DPU-provided PF; the DPU-local DHCP service responds.','DHCP exchange on the host-facing connection.'),
 ('3. Encapsulation','The DPU handles provisioning traffic in the admin context and encapsulates remote traffic.','Admin routes and VXLAN packets.'),
 ('4. Transit','The underlay carries the encapsulated packet to the remote endpoint.','VTEP reachability and packets on data uplinks.'),
 ('5. Boot and ingest','The host fetches iPXE/boot artifacts, boots Scout and reports inventory.','Boot log, artifact fetch and controller lifecycle progress.')],[68,245,190]),
 P('Stages 3 and 4 describe different layers of the same packet flow. They are not two separate operator API requests. Likewise, a normal ingestion can involve several boot and discovery transitions; the picture is a simplified explanation, not the complete state machine.'),
 Q('Which part of this five-stage story is missing before stage 1?','Preparing and provisioning the DPU itself, including the OS, required services, trust and network configuration.'),refs='Report pp. 2, 9; S1, S9.')

add('FOLLOW ONE BOOT','Firmware, iPXE, Scout and the installed OS',
 'Booting is a sequence of programs. The word “image” can refer to different things along the way.',
 B('<b>Firmware / UEFI:</b> the initial environment that starts when a host powers on. It can select a disk or a network interface as its boot source.',
   '<b>iPXE:</b> network-boot software that can obtain instructions and boot content from a server.',
   '<b>nico-pxe:</b> the provisioning service that supplies scripts and artifacts appropriate to the machine\'s controller state.',
   '<b>Scout:</b> software running in a booted discovery environment that reports hardware and performs lifecycle work.',
   '<b>Tenant OS:</b> the operating system later provisioned for an allocated instance. Infrastructure Ready does not mean a tenant application is ready.'),
 P('The DPU agent is different from Scout. It runs on the DPU and reconciles networking and health with DSX. HBN supplies networking behavior; NVUE is its configuration interface. These jobs cooperate but are not one process.'),
 N('Do not fake the evidence','The source-derived lab is intended to run the relevant software and boot flow. A fabricated Scout record, or a fixed success response from a mock server, cannot prove a successful boot.'),
 Q('Does registering an Operating System object immediately install it on all hosts?','No. It declares boot/install content. Actual tenant provisioning is a separate instance allocation workflow.'),refs='Report pp. 7, 9, 12, 19; S1, S3, S9.')

add('CHOOSE THE LAB','Production, DPF and non-DPF',
 'The report compares a production design with two lab profiles. Choose one deliberately.',
 T(['Design','What is there'],[
 ('Production image','Multiple control-plane nodes with BF3s, redundant ToRs/spines and managed hosts.'),
 ('Reviewed vmctl DPF profile','Existing control plane, modeled mlx5/board-power devices, stock HBN, three host groups and one virtual ToR: 13 VMs.'),
 ('vmctl non-DPF profile','At three hosts: 12 component VMs and five exported networks. A service-router pod replaces the DPF profile\'s ToR path.')]),
 P('The DPF profile is the closer match for this tutorial. It uses stock HBN 3.4.0 and the reviewed DOCA flavor on modeled hardware. That is still emulation: no GPU arithmetic, physical link bandwidth or production fabric failover is established by this guide.'),
 N('Why the sample YAML can mislead','The report\'s example dante-nico-vms.yaml disables DPF, force-injects one group, stops at registration and includes cleanup. Running it unchanged would not produce the complete persistent DPF walkthrough.'),
 P('force_inject skips part of the normal non-DPF discovery path for selected groups. register_only stops before the full readiness path. For this tutorial\'s complete learning flow, use the compatible DPF workspace with full enrollment.'),
 Q('Is the independent direct-QEMU development branch the same implementation as this vmctl profile?','No. This guide explains the pinned main vmctl path and does not transfer device-readiness claims between implementations.'),refs='Report pp. 1, 4, 6; S1-S3, S10-S12.')

add('PREPARE THE LAB','Understand images and build tools',
 'Building a reusable image is different from starting a VM from that image.',
 T(['Term','Role in the reviewed workflow'],[
 ('VM disk / QCOW2','A virtual disk containing an OS or installation target. Overlays can preserve a reusable base while allowing guest writes.'),
 ('Container image','A package of an application and dependencies. It is not the same thing as a bootable VM disk.'),
 ('Packer / native image builder','Image-preparation backends. The vmctl path can reuse verified artifacts and has source-specific build choices.'),
 ('KVM / TCG','KVM uses Linux virtualization support for compatible guests. QEMU TCG emulates a CPU when native acceleration is unavailable or unsuitable.'),
 ('BFB / firmware artifacts','BlueField-oriented installation content and firmware/device inputs. The modeled DPF profile needs compatible artifacts.'),
 ('Hash / digest / receipt','A fingerprint and record used to verify that an artifact matches its expected inputs.')]),
 P('On an ARM64 host, compatible ARM64 guests are the path to native acceleration. An architecture mismatch can change both compatibility and startup cost. Simply running a container in a Linux VM does not automatically provide the modeled device interfaces DPF expects.'),
 Q('Why does DSX reject a stale prepared runtime?','A mismatched disk, helper, firmware or device model can make later provisioning fail in confusing ways. Matching artifacts are a prerequisite, not optional paperwork.'),refs='Report pp. 6-8; S1, S3, S14.')

add('PREPARE THE LAB','Collect your inputs before running anything',
 'The report gives the architecture. A real run also needs the actual deployment values.',
 T(['Input to record','Where to get it'],[
 ('Execution host and workspace','The selected ARM64 host and the prepared DSX workspace owned by this lab.'),
 ('Compatible versions and artifacts','The chosen runner/source profile, registry digests, DPF charts, HBN/DOCA inputs, boot content and trust material.'),
 ('REST origin, organization, token issuer','The deployed DSX service links and authentication configuration.'),
 ('Site name and UUID','Read the registered Site from DSX, rather than inventing a UUID.'),
 ('VM/device identities and credentials','The generated stack and inventoried BMCs; account for credentials already rotated.'),
 ('Capacity and network ownership','Available CPU/RAM/storage and routes/bridges that the selected workspace owns.')]),
 N('The memory trap','The reviewed defaults allocate 3 x (32 GiB host + 12 GiB DPU) = 132 GiB before BMCs, ToR, the control plane or builds. That does not fit within a 128 GB-class host\'s memory budget. Main has a host-memory override, but a lower setting must pass boot/workload checks.'),
 P('Use a compatible prepared workspace instead of treating the report\'s YAML fragment as a complete installer. Record which resources already exist so a lab deployment does not accidentally become a control-plane replacement.'),
 Q('Can a successful artifact download tell you whether the full lab fits in RAM?','No. Resource sizing and runtime observation are separate prerequisites.'),refs='Report pp. 7, 8, 11, 13; S1-S3, S14.')

add('PREPARE THE LAB','Run the workflow in dependency order',
 'DSX coordinates the work. The task names tell you which stage owns a failure.',
 B('<b>1. Install VM prerequisites:</b> prepare the workspace-local vm executable, daemon, KVM/host policy and vm doctor checks.',
   '<b>2. Build/reuse VM disks:</b> build-nico-vm-images prepares matching reusable images and device inputs.',
   '<b>3. Build/reuse runtime artifacts:</b> build-nico-vm-runtime prepares helpers and boot/install media.',
   '<b>4. Bind the DPF deployment:</b> prepare-nico-dpf connects the prepared artifacts to the selected cluster configuration.',
   '<b>5. Deploy services and activate VMs:</b> the selected workflow establishes DPF/DSX services, the virtual rack and network attachment.',
   '<b>6. Ingest and observe:</b> exercise-nico-machine-flow declares identities and waits for the selected DPF/host outcome.'),
 C('''# Run on the DSX runner, using an already reviewed workspace.
# Replace both variables with the workspace's real values.
dante execute --workspace "$LAB_WORKSPACE" \\
  --config dante.yaml --workflow "$LAB_WORKFLOW"''','CHANGES THE LAB - NOT A COMPLETE WORKSPACE DEFINITION'),
 N('Know where commands run','DSX commands run on the runner. vm and host network inspection commands run on the selected Linux execution host. REST calls run anywhere with authorized network access, such as your operator Mac. Docker host networking inside a VM refers to that VM, not automatically to the ARM64 host.'),
 Q('Does deploy-dpf create the thirteen VMs?','No. It installs prepared Helm releases/manifests. VM creation and modeled device setup belong to the VM layer.'),refs='Report pp. 7, 8, 10; S1-S3, S13.')

add('PREPARE THE LAB','Read YAML, TOML and JSON',
 'These formats describe different parts of the same system.',
 T(['Format','Used here for','What to watch'],[
 ('YAML','DSX workflows and Kubernetes/Helm resources','Indentation defines nesting.'),
 ('TOML','Core site configuration embedded in generated values','Table headers group settings.'),
 ('JSON','REST request bodies and many responses','Field spelling, data type, commas and quoting matter.')]),
 C('''# Selected DSX settings; not a runnable full workspace.
tasks:
  deploy-nico:
    vm_lifecycle: true
    dpf_lifecycle: {enabled: true}
    deploy-nico-vms:
      machines: 3
      force_inject: 0
      dpf: {enabled: true}
    exercise-nico-machine-flow:
      register_only: false
      dpf: {enabled: true}''','CONFIGURATION EXCERPT - DSX OWNS THESE SETTINGS'),
 P('The top-level DPF lifecycle flag schedules DPF preparation. Stage-specific dpf.enabled settings select each stage\'s behavior. A true setting in one place does not guarantee every related stage is enabled. The complete reviewed workspace also needs artifact references, cluster/SSH paths and prerequisite tasks.'),
 Q('Why is "true" sometimes different from true?','In JSON, true is a boolean and "true" is a string. Some RPC fields deliberately use strings; use the type the contract specifies.'),refs='Report pp. 7, 8, 18; S1, S19, S20.')

add('API BASICS','What an API request actually contains',
 'An API call is a message to a service, not a command line secretly running inside a host.',
 T(['Piece','Example','Meaning'],[
 ('Method','GET / POST / PUT / PATCH','Read, create, write/update or change a resource according to that endpoint\'s contract.'),
 ('URL path','/v2/org/{org}/nico/expected-machine','Which service operation or resource you are addressing.'),
 ('Query','?siteId=...&pageSize=100','Filters and options for this request.'),
 ('Header','Authorization: Bearer ...','Authentication and request metadata.'),
 ('Body','A JSON object','The fields you are declaring or changing.'),
 ('Response','Status code and optional JSON','Whether the service accepted the message and what it returned.')],[65,220,218]),
 P('REST uses HTTP request/response conventions. gRPC uses typed RPC methods such as forge.Forge/GetManagedHostNetworkConfig. The operators\' REST collection and the internal agent/controller RPCs have different clients and trust requirements.'),
 P('OpenAPI documents the REST paths, methods and schemas. It can explain a field, but it does not prove that a request was executed or that hardware changed. The deployed contract must match the fields you intend to send.'),
 Q('Does HTTP 202 mean the operation has finished?','No. It means accepted for asynchronous processing. Observe the later state and relevant runtime evidence.'),refs='Report pp. 13, 14, 17, 18; S17, A1, A2.')

add('API WALKTHROUGH','Set up your operator terminal',
 'Start with read-only calls. Replace example values before sending any request.',
 P('These shell blocks assume Bash. If your Mac terminal uses zsh, you can enter bash first. You need curl, a usable TLS trust setup and, for the JSON preparation examples, Python 3. Use the real DSX REST origin, not an unrelated UI URL.'),
 C('''# On your operator terminal. Replace origin and organization.
export DSX_ORIGIN='https://REPLACE_WITH_REST_ORIGIN'
export ORG='REPLACE_WITH_ORGANIZATION_NAME'
export DSX_ROOT="${DSX_ORIGIN}/v2/org/${ORG}/nico"

# Enter a current, authorized OIDC token without echoing it.
read -r -s -p 'Access token: ' ACCESS_TOKEN
printf '\\n'
export ACCESS_TOKEN

curl --fail-with-body --silent --show-error \\
  -H "Authorization: Bearer ${ACCESS_TOKEN}" \\
  "${DSX_ROOT}/service-account/current"''','READ ONLY - OPERATOR TERMINAL'),
 P('Use your deployment\'s login or configured client-credentials process to obtain the token. The issuer, client ID and client secret are deployment inputs. This tutorial does not invent an authentication service. Provider-admin authorization is needed for the writes below.'),
 N('If the first call fails','Resolve the origin, TLS, authentication and permissions before trying a create. For a private CA, configure trust or add the correct --cacert file; do not normalize disabling certificate checks as the solution.'),
 Q('Can a tenant token always register provider hardware?','No. The selected account must have authorization for the provider operation and the correct organization context.'),refs='Report pp. 13, 14, 17; S17, A1.')

add('API WALKTHROUGH','Find the existing Site',
 'A Site is the scope under which DSX manages this deployment\'s infrastructure.',
 C('''curl --fail-with-body --silent --show-error \\
  -H "Authorization: Bearer ${ACCESS_TOKEN}" \\
  "${DSX_ROOT}/infrastructure-provider/current"

curl --fail-with-body --silent --show-error \\
  -H "Authorization: Bearer ${ACCESS_TOKEN}" \\
  "${DSX_ROOT}/site?pageSize=100"''','READ ONLY - OPERATOR TERMINAL'),
 B('Find exactly one Site with the intended name and provider ownership. If there are more pages, keep reading them; pageSize=100 does not mean the complete collection always fits in one page.',
   'Save its returned id as SITE_ID. This is a UUID; it is not the organization name.',
   'Read /site/{siteId} and wait for the selected Site to be Registered. Confirm the existing site-agent connection rather than creating a duplicate Site.'),
 C('''export SITE_ID='REPLACE_WITH_RETURNED_SITE_UUID'
curl --fail-with-body --silent --show-error \\
  -H "Authorization: Bearer ${ACCESS_TOKEN}" \\
  "${DSX_ROOT}/site/${SITE_ID}"''','READ ONLY - OPERATOR TERMINAL'),
 N('The checkpoint','You can identify the existing Site, its UUID and its registration status. If you cannot, stop here: inventing IDs makes every later payload harder to debug.'),
 Q('Do we POST a new Site every time we restart the VMs?','No. Reuse the intended registered Site and reconcile the resources owned by the selected lab.'),refs='Report pp. 13, 14, 17; S17, A1.')

add('API WALKTHROUGH','Credentials are not inventory',
 'DSX needs both the identity of a BMC and permission to talk to it.',
 P('There are six BMC endpoints: three host BMCs and three DPU BMCs. Each can need its own current root credential. The host BMC password can differ from the DPU BMC password. Site-wide root and UEFI defaults are different credential purposes.'),
 C(json.dumps(API['bmc_credentials'][0],indent=2),'BODY FOR CONDITIONAL PUT /credential/bmc - REPLACE VALUES'),
 P('kind=BMCRoot selects a per-BMC credential. macAddress identifies that BMC; password is the value actually accepted by it. A successful PUT returns metadata with HTTP 200, not the password.'),
 P('Do this only when the required credential is missing or an explicit repair is intended. PUT is an upsert. DSX has a preservation path that checks stored credential status, verifies a candidate against the inventoried BMC and checks again before writing.'),
 N('Two UEFI defaults','POST /credential/uefi uses siteId, kind="Host" or "DPU", and password. It creates a missing default; success is 201 and an existing default produces 409. SiteWideRoot is not a factory BMC password; the checked API can reject a local-source SiteWideRoot write with 412.'),
 Q('Should you reinstall factory passwords over credentials DSX already rotated?','No. Preserve the credential state already owned by the deployment.'),refs='Report pp. 14, 15; S18, A1.')

add('API WALKTHROUGH','Expected, discovered and Ready',
 'These are three milestones, not three names for the same thing.',
 D('inventory'),
 B('<b>Expected:</b> your declaration of what should exist. It is the controller\'s intended inventory.',
   '<b>Discovered:</b> observed identity and hardware information that DSX learns from BMCs and running software.',
   '<b>Ready:</b> a controller lifecycle outcome after the required provisioning and checks have completed.'),
 P('Expected inventory is close to the “what should be” idea, while discovered inventory is “what really is.” Comparing them is useful, but Ready includes operational progress beyond simply matching serial numbers.'),
 P('You create three Expected Machine records, one for each managed compute host. The record and discovery process correlate its host BMC, companion DPU and DPU BMC. You do not create twelve separate Expected Machines merely because vmctl runs twelve component VMs.'),
 Q('What does an Expected Machine POST returning 201 prove?','The declaration was accepted and a record was created. It does not prove the guest booted, the DPU is operational or the host is Ready.'),refs='Report pp. 9, 12, 14, 16; S9, S17, A1.')

add('API WALKTHROUGH','Match the three host identities',
 'Use the generated identities exactly. A wrong serial can break host-to-DPU correlation.',
 T(['Host','Host BMC MAC','DPU BMC MAC'],[(str(i),f'02:00:00:{i:02x}:00:04',f'02:00:00:{i:02x}:00:01') for i in range(1,4)],[45,229,229]),
 T(['Host','Chassis serial','DPU serial'],[(str(i),f'020000{i:02d}0004',f'MT020000{i:02d}0003') for i in range(1,4)],[45,229,229]),
 P('The corresponding DPF VM names are nico-local-dpf-host-1 through -3 and their DPU companions. Verify these defaults against the rendered VM stack and actual BMC reports before posting. A retained or customized deployment can differ.'),
 C('''curl --fail-with-body --silent --show-error \\
  -H "Authorization: Bearer ${ACCESS_TOKEN}" \\
  "${DSX_ROOT}/expected-machine?siteId=${SITE_ID}&pageSize=100"''','READ ONLY - CHECK FOR EXISTING DECLARATIONS'),
 N('Reuse versus create','Match the Site and stable hardware identities. Reuse an exact existing record. Patch a deliberate field change using the supported update contract. Do not post duplicates because the page was refreshed or a previous request timed out.'),
 Q('Is fallbackDPUSerialNumbers a list of DPU BMC MACs?','No. It contains DPU serial numbers used for correlation.'),refs='Report pp. 14, 16; S17, S21, A1.')

add('API WALKTHROUGH','Understand the creation payload',
 'Here is the Host 1 declaration. Every field has a specific job.',
 C(json.dumps({k:v for k,v in API['expected_machines'][0].items() if k!='description'},indent=2),'POST /expected-machine - EXAMPLE VALUES, NOT A LIVE REQUEST'),
 B('<b>siteId:</b> the real Site UUID. The repeated-1 UUID is only an example.',
   '<b>bmcMacAddress:</b> Host 1\'s BMC identity. The default credentials here refer to that host BMC.',
   '<b>chassisSerialNumber and fallbackDPUSerialNumbers:</b> the host/DPU identity pair.',
   '<b>isDpfEnabled: true:</b> explicitly selects DPF eligibility for this host.',
   '<b>disableLockdown: true:</b> matches the reviewed vmctl lab policy; it is not general production advice.'),
 P('The checked schema limits the host BMC username to 16 characters, this creation password field to 20, and the chassis serial to 32. Keep interfaces, rackId, allocated addresses and controller IDs omitted unless the selected workflow actually needs and supports them.'),
 Q('Does this request create a DPU or assign an arbitrary VNI?','No. DSX Simulation Lab created the modeled components; DSX Services discovers and configures them. These fields identify the intended host.'),refs='Report p. 16; S9, S17, S21, A1.')

add('API WALKTHROUGH','Prepare and send one reviewed payload',
 'Create only a missing identity, and keep actual secrets out of printed examples.',
 P('Unzip the API bundle. The following Python block reads the Host 1 example, substitutes the selected Site UUID and prompts for the current host BMC password. It creates a private rendered file. Run it from the bundle\'s api/dante-vmctl-api directory. Repeat by selecting the correct host file.'),
 C('''python3 - <<'PY'
import json, os, getpass
from pathlib import Path
p = json.loads(Path("host-1.json").read_text())
p["siteId"] = os.environ["SITE_ID"]
p["defaultBmcPassword"] = getpass.getpass("Host BMC password: ")
assert 1 <= len(p["defaultBmcPassword"]) <= 20
out = Path("host-1.rendered.json")
fd = os.open(out, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
with os.fdopen(fd, "w") as f:
    json.dump(p, f, indent=2)
PY

curl --fail-with-body --silent --show-error -X POST \\
  -H "Authorization: Bearer ${ACCESS_TOKEN}" \\
  -H 'Content-Type: application/json' \\
  --data-binary @host-1.rendered.json \\
  "${DSX_ROOT}/expected-machine"''','CHANGES DSX INVENTORY - AFTER READ-BEFORE-CREATE MATCHING'),
 P('Record the returned id as EXPECTED_MACHINE_ID. Do not infer machineId from it. If the request times out, read the inventory before retrying. Remove the private rendered credential file when it is no longer needed.'),
 N('Choose one owner','DSX\'s exercise stage can perform this same reconciliation. Use its automation or this manual path with clear coordination; do not race both. The batch endpoint is an alternative to individual creates, not an extra required call.'),
 Q('Why does the file creation refuse to overwrite an existing file?','It makes you review an earlier rendered payload instead of silently replacing credential-bearing input.'),refs='Report pp. 14, 16, 17; S17, A1; companion API files.')

add('API WALKTHROUGH','Let the controllers do their work',
 'After declaration, provisioning is asynchronous. You observe it rather than manufacture its results.',
 P('DSX enables Site Explorer machine creation at the intended registration boundary. It both persists the setting and calls the Core administrative RPC below through an authorized mTLS connection.'),
 C(json.dumps(API['core_dynamic_config'],indent=2),'DSX-OWNED CORE RPC: forge.Forge/SetDynamicConfig'),
 P('value is a string because that RPC field expects a string. Running this RPC alone does not reproduce DSX\'s persistent configuration and cleanup ownership. A re-exploration REST request is not a replacement for this gate.'),
 B('DSX/DPF provisions the modeled DPU and brings up the required guest service environment.',
   'The DPU agent requests desired networking with GetManagedHostNetworkConfig, using its discovered DPU Machine ID.',
   'The agent reconciles HBN and local DHCP, then reports observed networking with RecordDpuNetworkStatus.',
   'The host follows its boot path; Scout reports information the BMC alone cannot supply.'),
 N('What the operator should not do','Do not call internal agent status RPCs with invented “healthy” results. Internal agent certificates and controller authorization differ from your REST bearer token.'),
 Q('Why can a DPF Helm release be installed while the DPU is not ready?','Installing controllers and provisioning a managed DPU are separate milestones.'),refs='Report pp. 7, 9, 18; S9, S19, S20, A2.')

add('API WALKTHROUGH','Read association and readiness',
 'A declaration gains a machine association after discovery. The associated host then has its own lifecycle.',
 C('''export EXPECTED_MACHINE_ID='REPLACE_WITH_RETURNED_EXPECTED_UUID'
curl --fail-with-body --silent --show-error \\
  -H "Authorization: Bearer ${ACCESS_TOKEN}" \\
  "${DSX_ROOT}/expected-machine/${EXPECTED_MACHINE_ID}"

# After reading its non-empty machineId:
export MACHINE_ID='REPLACE_WITH_ASSOCIATED_MACHINE_ID'
curl --fail-with-body --silent --show-error \\
  -H "Authorization: Bearer ${ACCESS_TOKEN}" \\
  "${DSX_ROOT}/machine/${MACHINE_ID}?includeMetadata=true"

curl --fail-with-body --silent --show-error \\
  -H "Authorization: Bearer ${ACCESS_TOKEN}" \\
  "${DSX_ROOT}/machine/${MACHINE_ID}/dpu"''','READ ONLY - REPEAT OBSERVATIONS WITH A DEADLINE'),
 B('In the Expected Machine response, find the associated machineId.',
   'In the Machine response, read the actual status and available metadata/health. Wait for the intended final Ready state.',
   'The DPU endpoint returns an array. Inspect state, interfaces, dpuNetworkConfig and health rather than assuming the first successful HTTP response means provisioning finished.'),
 P('Poll reads with a bounded deadline appropriate to the deployment. Record the last useful state and error. Do not repeatedly submit create or power requests while waiting for a lifecycle transition.'),
 Q('Does Ready guarantee a tenant application is serving traffic?','No. Infrastructure readiness, tenant OS readiness and application readiness are separate checks.'),refs='Report pp. 9, 14, 17; S9, S17, A1.')

add('VERIFY THE PATH','Check the virtual rack and routing',
 'Controller state is one layer of evidence. The VM, service and network layers provide the rest.',
 C('''# On the ARM64 host, not on the operator Mac.
VM_BIN=/absolute/vm-workspace/bin/vm
VM_STATE_DIR=/absolute/vm-workspace/state

"$VM_BIN" --state-dir "$VM_STATE_DIR" list
"$VM_BIN" --state-dir "$VM_STATE_DIR" \\
  shell nico-local-dpf-tor -- \\
  sudo -n vtysh -c 'show bgp ipv4 unicast summary'
"$VM_BIN" --state-dir "$VM_STATE_DIR" \\
  shell nico-local-dpf-tor -- \\
  sudo -n vtysh -c 'show bgp l2vpn evpn route' ''','READ ONLY - LINUX EXECUTION HOST; SUBSTITUTE OWNED PATHS'),
 B('Confirm the expected thirteen VMs and correct paired identities.',
   'Check the MetalLB-to-ToR BGP session and installed service VIP routes.',
   'Check that each HBN admin context has service routes, the ToR learns host admin /32s, and the ARM64 host routes replies through the ToR.',
   'Use DSX\'s staged/adapted observers. Raw reference scripts may assume an extra control-plane VM that this deployment does not have.'),
 N('What packet captures add','A host-facing capture can show the DHCP exchange. A data-uplink capture can show VXLAN UDP/4789. Choose actual interfaces from the generated topology. Together with the host boot log and Scout evidence, these check the path that management ping alone cannot prove.'),
 Q('Is a successful PXE HTTP fetch from the ToR identical to a successful host boot?','No. It is a useful service/routing check, but the host path and actual boot still need observation.'),refs='Report pp. 9, 10; S4-S7, S15, S16.')

add('WHEN SOMETHING FAILS','Find the first broken boundary',
 'Debug from the earliest missing prerequisite, rather than changing every layer at once.',
 T(['Symptom','First useful checks'],[
 ('No VM or wrong VM count','Selected profile, prepared artifacts, vmctl daemon, host capacity and the current workflow stage.'),
 ('BMC unreachable','OOB address/lease, exported bridge, BMC service and current credential.'),
 ('Expected record never associates','Exact Site, MAC and serials, BMC exploration and Site Explorer machine-creation gate.'),
 ('DPU not operational','DPF provisioning state, compatible BFB/device/runtime inputs, guest services, trust and agent observations.'),
 ('Host gets no DHCP lease','Actual boot NIC, local host-DPU path, DPU DHCP configuration and service.'),
 ('Host gets a lease but cannot boot','Boot options/URL, DNS, HBN routes, service VIP reachability, MTU and return routes.'),
 ('HTTP 400 / 403 / 409 / 412','400: payload/validation. 403: permissions. 409: conflict/existing resource. 412: endpoint-specific precondition; read the error.'),
 ('Request timed out after a write','Read the resource/state first; the backend may already have accepted it.')],[165,338]),
 P('A TLS trust failure is different from an API validation error. An HTTP success is different from a successful power cycle. Record the exact failing boundary, timestamp, identifier and observed response/log so the next action follows evidence.'),
 Q('Why not retry the whole workflow after any error?','Some writes are non-idempotent or their outcome is unknown after a timeout. Inspect the current state and use the workflow\'s supported recovery path.'),refs='Report pp. 7, 9-11, 14-19; S1, S9, S17, S18.')

add('OPTIONAL OPERATIONS','Re-explore or restart only with a purpose',
 'These operations are recovery or demonstration tools, not mandatory extra ingestion steps.',
 H('Targeted re-exploration'),
 P('First read /site-explorer/endpoint?siteId={siteId}. Then POST /site-explorer/endpoint/action with the actual selected endpoint identity. The reviewed endpointIds field contains BMC IP-address identities; the example IP below is not a discovered address.'),
 C(json.dumps(API['reexplore'],indent=2).replace('[\n    "192.168.50.10"\n  ]','["192.168.50.10"]'),'OPTIONAL WRITE - REPLACE SITE UUID AND ENDPOINT ADDRESS'),
 H('A deliberate host restart'),
 P('PATCH /machine/{machineId}/power can restart a Ready, unallocated training host. The accepted response is 202; you must still observe the host reboot and return. A power action does not itself select a network boot interface.'),
 C(json.dumps(API['power'],indent=2),'OPTIONAL DISRUPTIVE WRITE - ONLY FOR THE SELECTED HOST'),
 N('Leave controller ownership intact','Avoid repeated resets during an unexplained failure. The controller may already own boot selection, DPU provisioning and host power transitions.'),
 Q('Should you set acknowledgeAttachedInstance=true just to make a request work?','No. That flag acknowledges disruption to an attached instance. It should reflect the actual intended operation, not be a default workaround.'),refs='Report pp. 10, 19; A1.')

add('WHAT COMES LATER','Rack management and tenant resources',
 'The physical-looking rack picture does not require every DSX resource family before a host can be ingested.',
 P('The vmctl Ethernet ToR is an FRR routing environment. It is not an NVLink switch tray. Registering an Expected NVLink Switch with its identity would misrepresent the component.'),
 P('In the checked contract, Expected Rack creation requires a compatible Expected Rack Group, topology/protocol and member information. Rack bring-up then operates on an existing managed rack and its controller integration. The three-host vmctl profile alone does not supply those rack-management inputs.'),
 T(['Later goal','Additional concepts'],[
 ('Model a full managed rack','Compatible rack group/profile, member inventory, management integrations and actual topology inputs.'),
 ('Offer a tenant compute instance','Tenant ownership, capacity, VPC/subnet/network definitions, access configuration, OS declaration and instance allocation.'),
 ('Run an application','Guest connectivity, platform scheduling, service dependencies and application-level readiness.')]),
 N('Admin network versus tenant network','The host needs an infrastructure provisioning path before a tenant workload is allocated. Creating a tenant VPC is not a replacement for DSX\'s admin/OOB/fabric configuration.'),
 Q('Does POST /rack/bringup create the lab\'s Ethernet ToR VM?','No. vmctl creates that VM. Rack bring-up belongs to a different, inventory-backed management workflow.'),refs='Report pp. 11, 19; A1.')

add('YOUR FIRST SUCCESSFUL RUN','Use this as your progress card',
 'Tick off concrete evidence, not just successful button presses.',
 B('I can explain the roles of DSX, vmctl, QEMU, DSX Services and DPF.',
   'The selected profile and artifact versions match the reviewed workspace. Capacity is sufficient for the actual configuration.',
   'The thirteen expected VMs exist with independent paired BMCs, and the existing control plane is reachable.',
   'OOB management works. The required local DPU services and HBN configuration are present.',
   'I have the correct organization, Site UUID, authenticated account and deployed API contract.',
   'The three host BMC MACs, chassis serials and DPU serials match the generated and observed identities.',
   'Missing credentials were handled without replacing existing rotated state.',
   'Exactly three intended Expected Machine declarations exist and become associated with actual Machine IDs.',
   'DPU provisioning completes, host DHCP/boot traffic follows the intended path, and Scout reports from the booted environment.',
   'All three hosts reach the intended Ready state. Routing and return traffic have supporting evidence.',
   'I know which resources this workspace owns and which cleanup/reuse procedure applies.'),
 P('Start by following one host end to end, then repeat the identity-specific operations for hosts 2 and 3. Do not bypass a failed first-host prerequisite by declaring more hardware.'),
 N('What you have learned','You can now connect an API declaration to controller reconciliation, actual VM/device behavior, packet transport and observed state. That connection is the purpose of the exercise.'),refs='Report pp. 7-11, 13-19.')

add('KEEP BESIDE YOU','A short glossary and source map',
 'Return to the technical report for the pinned code links and exact contract references.',
 T(['Term','Expansion or reminder'],[
 ('API / REST / gRPC','Programmatic interface / HTTP-style resource interface / typed remote procedure calls.'),
 ('BMC / OOB / UEFI','Baseboard Management Controller / Out Of Band / Unified Extensible Firmware Interface.'),
 ('DPU / SoC / PF / VF','Data Processing Unit / System on Chip / Physical Function / Virtual Function.'),
 ('ToR / ASN / FRR','Top of Rack / Autonomous System Number / routing software used by the virtual ToR.'),
 ('VRF / VNI / VTEP','Routing context / VXLAN Network Identifier / VXLAN Tunnel Endpoint.'),
 ('VXLAN / EVPN / BGP','Tunnel encapsulation / Ethernet VPN signaling / route-exchange protocol.'),
 ('DHCP / DNS / VIP / MTU','Address/boot configuration / name resolution / service virtual IP / maximum packet size.'),
 ('HBN / NVUE / DPF / DOCA','Host-Based Networking / its configuration interface / DOCA Platform Framework / NVIDIA\'s DPU software ecosystem.'),
 ('Pod / Kubernetes / MicroK8s','A container workload unit / its orchestration system / the Kubernetes distribution used here.'),
 ('Helm / CNI / Multus / OVS','Kubernetes package tooling / container network interface / multiple pod networks / Open vSwitch software forwarding.'),
 ('CA / mTLS / OIDC','Certificate authority / mutual TLS authentication / identity and token protocol used for API access.')],[143,360]),
 P('A diagram is a design explanation; a source review shows implemented intent; an API contract shows accepted message shapes; a live acceptance run supplies runtime evidence. Keep those four kinds of evidence distinct.'),refs='Report pp. 12, 21-23; pinned sources listed at the end of this guide.')

add('START HERE','Kubernetes, containers and DPF',
 'Containers package services; Kubernetes runs and reconciles those services; DPF applies that machinery to DPUs.',
 P('A container is a packaged process environment. Several services can run on one Linux OS without becoming separate full virtual machines. A VM, by contrast, boots its own OS through virtual hardware. Both appear in this lab, at different layers.'),
 T(['Term','Why you see it in this lab'],[
 ('MicroK8s','The Kubernetes distribution already running on the ARM64 host for the control-plane services.'),
 ('Pod','A Kubernetes workload unit containing one or more containers. A running pod is not proof that a managed host is Ready.'),
 ('Helm release','An installed package of Kubernetes resources and configuration.'),
 ('DPF operator/controllers','Software that reconciles DPU provisioning and service declarations. Installing it is different from finishing DPU provisioning.'),
 ('HBN, DPU agent and DHCP','Cooperating software on the DPU: networking, controller reconciliation and local address/boot configuration.'),
 ('CNI / Multus / OVS','Networking integration: attach workloads to networks, support multiple network attachments and provide software forwarding.')]),
 P('DPF workloads need their compatible Kubernetes/container runtime environment. Do not assume that replacing that environment with arbitrary Docker host-network containers preserves the native DPF contract. “Run in host network mode” refers to the OS hosting the container, which may be a VM.'),
 Q('Can every pod be Running while a compute host still cannot boot?','Yes. Host identity, BMC control, DPU networking, artifact reachability and actual boot still need to work.'),refs='Report pp. 3, 7, 9, 12, 18; S1, S3, S13, S20.')
CHAPTERS.insert(2,CHAPTERS.pop())

add('PREPARE THE LAB','Where the Core network settings come from',
 'The REST Site object is a management record. Its creation payload does not define every network in the site controller.',
 P('DSX generates Core site configuration and cluster resources for the selected profile. The following excerpt shows selected values, not a complete TOML file to paste over an existing deployment.'),
 C('''# Selected generated Core TOML values
allow_insecure_discovery = false
dhcp_servers = ["192.168.49.200"]
[networks.admin]
prefix = "192.168.49.0/24"
[networks.oob]
prefix = "192.168.50.0/24"
[fnn]
use_vpc_vrf_loopback = true
[dpf]
enabled = true''','CONFIGURATION EXCERPT - DSX GENERATES AND RECONCILES IT'),
 B('The admin and OOB prefixes must match the prepared lab before Core initializes the relevant state.',
   'allow_insecure_discovery=false keeps the selected secure discovery path. The active site CA and issued agent certificates matter.',
   'The DPF adapter also selects the modeled BFB digest, HBN 3.4.0 inputs, service chart versions and HBN credential secret.',
   'fnn.use_vpc_vrf_loopback selects a network behavior used by the profile. Let the selected source adapter configure it rather than guessing from the name.'),
 N('A retained lab needs deliberate changes','Changing subnets or artifacts can invalidate routes, allocations or receipts. Use the workspace\'s supported migration/recreation path; a host declaration is not that migration.'),
 Q('Should you add admin_cidr to POST /site to configure the lab network?','No. That is not a field of the reviewed Site creation contract. DSX/Core configuration supplies these network settings.'),refs='Report pp. 5, 8, 13, 18; S1, S20, A1.')
new=CHAPTERS.pop();idx=next(i for i,a in enumerate(CHAPTERS) if a['title']=='What an API request actually contains');CHAPTERS.insert(idx,new)

# Introduce Ethernet/IP/routing/transport before using those terms in the lab.
from networking_primer import add_fundamentals
first=len(CHAPTERS)
add_fundamentals(add,P,H,B,C,T,N,Q,D)
primer=CHAPTERS[first:];del CHAPTERS[first:]
where=next(i for i,a in enumerate(CHAPTERS) if a['part']=='NETWORK BASICS')
for a in CHAPTERS:
 if a['part']=='NETWORK BASICS':a['part']='LAB NETWORKING'
CHAPTERS[where:where]=primer
for i,a in enumerate(CHAPTERS,1):a['number']=i


# Extend the existing guide without replacing its report-pinned walkthrough.
from day2_beginner_content import add_day2
_day2_start=len(CHAPTERS)
add_day2(add,P,H,B,C,T,N,Q,D)
_day2=CHAPTERS[_day2_start:]
del CHAPTERS[_day2_start:]
_day2_where=next(i for i,c in enumerate(CHAPTERS) if c['part']=='YOUR FIRST SUCCESSFUL RUN')
CHAPTERS[_day2_where:_day2_where]=_day2
for i,c in enumerate(CHAPTERS,1):c['number']=i
