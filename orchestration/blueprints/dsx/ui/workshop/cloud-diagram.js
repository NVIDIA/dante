// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
/* One logical resource model, explored progressively alongside the rack. No HTTP calls. */
(()=>{
'use strict';
const e=value=>String(value).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const DSX='DSX Services',PLATFORM='Your platform',EXTERNAL='External service';
const n=(number,label,owner,description,operation,fields=[])=>({number,label,owner,description,operation,fields});
const nodes={
 project:n(57,'Your Platform',PLATFORM,'Your Platform receives customer requests for compute, networking and operating systems. Resolve the customer’s tenant UUID and record the request and returned resource IDs in the Platform Database. The linked GET inspects tenant context in DSX Services.','get-current-tenant',['platformRequestId → tenantId']),
 provider:n(36,'Provider / org',DSX,'The infrastructure provider supplies sites, hardware and capacity. The organization name selects the REST URL scope; the provider ID is a separate identifier. Provider administration creates offerings and allocations.','get-current-infrastructure-provider',['org','infrastructureProviderId']),
 tenant:n(37,'Tenant',DSX,'The tenant is the consumer of allocated compute and address space. Record its UUID when mapping a request from Your Platform. A tenant UUID and an organization name are different identifiers.','get-current-tenant',['tenantId','org']),
 account:n(38,'Tenant Account',DSX,'A Tenant Account records the provider/tenant relationship and permitted capabilities. Reuse the prepared account when appropriate. Allocations grant capacity through that relationship; the account is not an instance.','get-all-tenant-account',['tenantOrg','siteCapabilities']),
 site:n(19,'Site',DSX,'The site scopes hardware inventory and resource placement. Use the same intended site for the type, allocation, VPC, boot definition and key-group association. A rack describes equipment placement within that physical context.','get-all-site',['siteId']),
 offering:n(39,'Instance Type',DSX,'An Instance Type is a named compute offering. Its required capabilities must be satisfied by the machines associated with it. It describes what your platform offers, before a tenant requests an instance.','create-instance-type',['name','siteId','machineCapabilities']),
 association:n(51,'Machine association',DSX,'Associate an eligible Machine with an Instance Type. The host’s discovered capabilities must satisfy the type. This is the link between the physical inventory and the logical compute offering.','create-instance-type-machine-association',['instanceTypeId','machineIds']),
 host:n(3,'Underlying host',DSX,'A Machine is discovered hardware. An Instance is the tenant resource provisioned on that machine. Follow the machineId link to inspect physical capabilities, health and the attached DPU.','get-all-machine',['machineId','instanceTypeId','machineCapabilities']),
 allocation:n(40,'Allocation',DSX,'An Allocation reserves resources for a tenant at a site. InstanceType constraints count machines; IPBlock constraints specify prefix length. Keep the returned allocation ID in the Platform Database.','create-allocation',['tenantId','siteId','allocationConstraints']),
 ipblock:n(41,'Tenant IP Block',DSX,'The provider owns a source address pool. An IP allocation yields tenant-owned derived address space. Select the returned tenant block when creating the network. CIDR expresses the range: for example, /26 contains 64 IPv4 addresses before any platform reservations.','get-all-ipblock',['ipBlockId','tenantId','prefix','prefixLength']),
 vpc:n(24,'VPC',DSX,'A Virtual Private Cloud is a site-scoped tenant network resource. Declare it before creating its network and attaching an instance. Its model and security/routing settings determine how the logical network is realized.','create-vpc',['siteId','networkVirtualizationType','networkSecurityGroupId']),
 model:n(56,'Network model',DSX,'The virtualization model determines the network object and interface request. FNN uses a VPC Prefix; Ethernet Virtualizer uses a Subnet; Flat uses autoNetwork: true on eligible zero-DPU/NIC-mode hosts with operator-prepared HostInband segments; it is outside this three managed-DPU host baseline. Use the selector to follow those alternatives.','create-vpc',['networkVirtualizationType']),
 prefix:n(42,'VPC Prefix',DSX,'For FNN, a VPC Prefix groups network addresses drawn from a tenant IP Block. Create it after the VPC is Ready. Reference the returned vpcPrefixId when explicitly attaching an instance interface.','create-vpc-prefix',['vpcId','ipBlockId','prefixLength']),
 security:n(47,'Security group',DSX,'A Network Security Group declares traffic rules by direction, protocol, source/destination CIDR and transport port. A TCP port such as 8080 identifies an application endpoint; Port0/Port1 identify physical connectors. Associate the policy through a supported VPC or instance field, then test permitted and denied traffic.','create-network-security-group',['rules','networkSecurityGroupId']),
 interface:n(43,'Instance interface',DSX,'An interface connects the instance to its selected network through a supported physical or virtual function. Declare its attachment in the instance request; inspect the resulting interface records after provisioning. A logical interface is not the same object as the Port0/Port1 socket.','get-all-interface',['interfaces','isPhysical','virtualFunctionId']),
 addresses:n(44,'IP / MAC addresses',DSX,'IP and MAC addresses belong to the provisioned interface. Read macAddress and ipAddresses from its actual GET result. An optional requested address is an input for a compatible explicit VPC Prefix attachment, not a standalone IP-address CRUD resource.','get-all-interface',['macAddress','ipAddresses','requestedIpAddress']),
 routing:n(48,'Routing / gateways',DSX,'Routing profiles describe reachability, including route imports/exports and underlay connectivity. A Subnet can report its gateway addresses. Follow the selected model’s fields and verify real traffic after attachment.','get-vpc',['routingProfile','routingProfileOverrides']),
 dns:n(49,'DNS / DHCP',EXTERNAL,'DHCP supplies supported address and boot configuration; DNS resolves service names. Identify the service your lab or platform owns and test naming and reachability. The linked request inspects instance context; it is not a DNS/DHCP CRUD endpoint.','get-instance',['DHCP address/boot configuration','DNS name → service address']),
 template:n(58,'iPXE template',DSX,'An iPXE template defines a boot recipe and lists the parameters and artifacts it requires. Choose a template compatible with the intended boot path and architecture. The template alone is not a running OS.','get-all-ipxe-template',['ipxeTemplateId','requiredParams','requiredArtifacts']),
 artifacts:n(52,'Boot artifacts',EXTERNAL,'Publish compatible ARM64 kernel/initrd or other required boot artifacts at URLs reachable by the booting machine. A template declares what it needs; the artifact service supplies the bytes. The OS request records those URLs and optional checksums.','create-operating-system',['ipxeTemplateArtifacts','url','sha']),
 'os-definition':n(45,'OS definition',DSX,'The OS resource declares how the instance boots. In the course path, use a Templated iPXE definition, a single target site and compatible ARM64 artifacts. Reference its returned ID during instance creation.','create-operating-system',['siteIds','ipxeTemplateId','operatingSystemId']),
 bootstrap:n(53,'Bootstrap data',PLATFORM,'Your platform supplies bootstrap configuration through supported userData/OS fields. It may initialize an agent or runtime, including cloud-init where supported. Observe guest bootstrap logs; a stored request does not establish application readiness.','create-instance',['userData','operatingSystemId']),
 'public-key':n(59,'SSH public key',DSX,'Register the public key used to authorize operator access. The matching private key stays with the operator. A public key record is grouped and associated with the target site through an SSH key group.','create-ssh-key',['publicKey','sshKeyId']),
 keys:n(46,'SSH key group',DSX,'An SSH key group combines registered public keys and site associations. Pass the returned group ID to the instance request. SSH access is verified against the actual guest address after boot.','create-ssh-key-group',['siteIds','sshKeyIds','sshKeyGroupIds']),
 instance:n(31,'Instance',DSX,'An Instance is the tenant’s provisioned compute resource linked to an underlying Machine. Compose the allocated type, VPC/network, OS and SSH access IDs. Track its actual state and assigned interfaces before proceeding to runtime checks.','create-instance',['tenantId','instanceTypeId','vpcId','operatingSystemId','interfaces']),
 ledger:n(54,'Platform Database',PLATFORM,'Your Platform Database stores customer requests, tenant mappings, returned DSX resource IDs, lifecycle state and service endpoints. The adapter reads and updates these records during provisioning, retries and cleanup. The linked GET inspects a recorded instance; the database is managed by your platform.','get-instance',['platformRequestId','resource IDs','application endpoint']),
 runtime:n(60,'Runtime / service',PLATFORM,'Your Platform installs the chosen runtime, deploys a workload and checks its service endpoint. Infrastructure readiness and application readiness are separate states. The linked GET supplies instance context; runtime deployment belongs to your platform.','get-instance',['runtime health','application endpoint','application readiness']),
 storage:n(50,'Storage / mounts',EXTERNAL,'Provision storage through the selected provider or CSI integration, attach/mount it through the supported platform path, and verify persistence and permissions. The instance GET provides compute context; it is not a DSX volume API.','get-instance',['volume / attachment','mount path','persistence check']),
 adapter:n(66,'Provisioning adapter',PLATFORM,'Translate requests from Your Platform into DSX Services requests. Read the Platform Database before creating resources, submit the required declarations, record returned resource IDs and poll with a deadline. Reconcile ambiguous timeouts before retrying. Bootstrap and verify the application separately; delete only resources recorded as owned in the Platform Database in reverse dependency order. The linked request is the instance-create example.','create-instance',['platform request ID','tenant mapping','owned resource IDs','retry/polling deadline']),
 'dsx-services':{...n(67,'DSX Services',DSX,'The adapter uses DSX Services APIs to declare, inspect, update and delete supported infrastructure resources. DSX Services reconcile those declarations and return IDs, state and errors for the adapter to record. Their infrastructure state is an input to your platform’s application-readiness checks. The linked GET is a representative instance inspection.','get-instance',['CRUD declarations','resource IDs and state','reconciliation and errors']),group:true},
 'managed-resources':{...n(68,'Managed infrastructure',DSX,'This group collects the infrastructure covered in earlier steps: site and hardware inventory, tenant capacity, networking, OS/access definitions and instances with their interfaces. Your adapter manages these through DSX Services and stores their identities in the Platform Database. Inspect an instance here; use the earlier steps for each resource’s declaration.','get-instance',['inventory and tenant capacity','networks and security','OS/access and instances']),group:true},
 integrations:n(69,'External integrations',EXTERNAL,'Use the owning storage provider or CSI integration for storage, and the owning DNS/service-discovery system for naming. Your platform verifies mounts, persistence and name resolution before reporting service readiness. This is not a DSX volume API or DNS CRUD API. The linked GET supplies instance context only.','get-instance',['storage/mounts/persistence','DNS/service naming','integration health']),
 pfvf:n(55,'Physical / virtual function',DSX,'A physical function (PF) is a PCIe networking function. A virtual function (VF) is a function exposed through virtualization. For a supported VF attachment, set isPhysical=false and provide virtualFunctionId. Use the backend’s actual mapping to the DPU.','create-instance',['isPhysical','virtualFunctionId']),
 dpu:n(7,'Attached DPU',DSX,'BlueField supplies the host networking and infrastructure processing path. Its OS and BMC remain distinct management environments. The interface/VF mapping connects logical attachments to this hardware; it does not fix a VPC to one physical port.','get-dpu-machines',['machineId','dpuNetworkConfig']),
 p0:n(11,'Port0',DSX,window.ComponentReference.portBandwidth+' The site profile maps supported data traffic to the physical port.','get-dpu-machines',['DPU data interface / link mapping']),
 p1:n(12,'Port1',DSX,window.ComponentReference.portBandwidth+' Its role follows the site profile; redundancy requires explicit configuration.','get-dpu-machines',['DPU data interface / link mapping']),
};
window.HardwareNumbers.register(Object.fromEntries(Object.entries(nodes).filter(([key])=>!['site','host','vpc','instance','dpu','p0','p1'].includes(key)).map(([key,node])=>[key,[node.number,node.label,node.description]])));
const networkOrder=['tenant','vpc','prefix','interface','addresses','security','routing','allocation','ipblock','dns'];
const platformOrder=['project','provider','ledger','account','tenant','site'];
const capacityOrder=['account','offering','site','association','allocation','host','ipblock','tenant'];
const bootOrder=['site','template','artifacts','os-definition','public-key','bootstrap','keys','tenant','instance','interface'];
const capstoneOrder=['project','ledger','adapter','runtime','dsx-services','integrations','managed-resources'];
const attachmentOrder=['vpc','prefix','interface','addresses','instance','pfvf','dpu','host','p0','p1'];
const capstoneAliases=Object.fromEntries([
 ...['allocation','vpc','prefix','security','os-definition','keys','interface','instance','host'].map(id=>[id,'managed-resources']),
 ['storage','integrations'],['dns','integrations'],
]);
const capstoneDetails={
 project:{description:'A customer asks Your Platform for a workspace, compute or application service. Map that request to the tenant and intended site, record its identity in the Platform Database, and let your provisioning adapter coordinate DSX infrastructure and application readiness.',fields:['platform request ID','tenant and site mapping','desired service'],caption:['Request intent · tenant mapping']},
 ledger:{description:'The Platform Database keeps each request’s tenant, DSX resource IDs, service endpoint and lifecycle state. The adapter reads and updates it while reconciling requests, recovering from ambiguous results and cleaning up only owned resources. Keep infrastructure and application state separate. The linked GET inspects an instance recorded in the Platform Database.',fields:['request → tenant → resource IDs','infrastructure/application state','owned/shared resources'],caption:['Request ↔ resource IDs']},
 adapter:{caption:['Reconcile · retry','Poll · clean up']},
 'dsx-services':{caption:['CRUD requests','IDs · state · errors']},
 'managed-resources':{caption:['Inventory · tenant capacity','Networks · OS & access','Instances · interfaces']},
 runtime:{label:'Runtime / application',description:'After infrastructure is ready, your platform bootstraps the runtime, deploys the workload and verifies its service endpoint. The adapter uses returned compute/network details and coordinates storage/DNS integrations as needed. Your Platform decides application readiness; the related DSX GET only checks infrastructure context.',fields:['bootstrap/runtime health','application endpoint','independent readiness checks'],caption:['Bootstrap · app health','Service endpoint']},
 integrations:{caption:['Storage / mounts','DNS / service naming']},
};
// Relations are shared by every view; the selected stage reveals its relevant objects.
const relations=[
 ['project','tenant','maps to'],['provider','account','provides account'],['account','tenant','authorizes tenant'],['account','site','permits site access'],['site','host','contains inventory'],
 ['offering','association','selects eligible machines'],['association','host','associates host'],['offering','allocation','supplies compute'],['allocation','tenant','grants capacity'],['allocation','ipblock','grants address space'],
 ['allocation','instance','supplies capacity'],['ipblock','prefix','supplies address range'],['tenant','vpc','owns VPC'],['vpc','prefix','contains network'],['vpc','security','applies policy'],['vpc','routing','configures reachability'],
 ['prefix','interface','attaches network'],['interface','instance','belongs to instance'],['interface','addresses','reports addresses'],['interface','dns','uses configured naming/address services'],['interface','pfvf','selects attachment'],['pfvf','dpu','maps to networking function'],['dpu','p0','exposes data port'],['dpu','p1','exposes data port'],['dpu','host','attaches through PCIe'],
 ['template','os-definition','defines boot recipe'],['artifacts','os-definition','supplies boot media'],['bootstrap','instance','initializes guest'],['public-key','keys','belongs to key group'],['os-definition','instance','defines OS boot'],['keys','instance','authorizes SSH access'],['instance','host','provisions on'],
 ['ledger','instance','tracks resource ID'],['instance','runtime','hosts workload'],['runtime','storage','mounts storage'],['runtime','dns','publishes service name'],['project','ledger','tracks requests'],['site','os-definition','targets boot definition'],
];
const stageFor={foundation:'scope',setup:'scope',host:'capacity',dpu:'attachment',switch:'network',capacity:'capacity',network:'network',boot:'boot',capstone:'service'};
const initialFor={foundation:'project',setup:'site',host:'offering',dpu:'interface',switch:'routing',capacity:'allocation',network:'vpc',boot:'os-definition',capstone:'project'};
const stages=[['foundation','Scope'],['capacity','Capacity'],['network','Network'],['boot','OS & access'],['capstone','Service']];
const primary=new Set(['foundation','capacity','network','boot','capstone']);
// Day 1 follows the existing guided request order. Timeline stages are actions;
// the tree below continues to show resource relationships, not execution order.
const step=(id,label,operation,description,related,fields)=>({id,label,owner:DSX,operation,description,related,fields});
const workflows={
 foundation:{heading:'PLATFORM MAPPING WORKFLOW',stages:[
  step('platform-provider','Read provider scope','get-current-infrastructure-provider','Read the current infrastructure provider. Record its ID and the organization used in request URLs; they are separate identifiers. Use this scope for the hardware and capacity your platform will offer.',['provider','account'],['infrastructureProviderId','org']),
  step('platform-tenant','Resolve tenant identity','get-current-tenant','Read the current tenant and record its UUID alongside your customer and platform request ID in the Platform Database. Use the organization for URL scope and the tenant UUID for fields that require tenantId. This GET does not create a tenant or update your database.',['project','ledger','tenant'],['tenantId','org','platformRequestId']),
  step('platform-machines','Inspect compute inventory','get-all-machine','Read Machines at the intended site. Compare discovered capabilities, health and availability with the compute service your platform plans to offer. Save the site and eligible machine IDs for the capacity step.',['site'],['siteId','machineId','machineCapabilities']),
  step('platform-racks','Inspect rack inventory','get-all-rack','Read registered racks at the same site to understand equipment placement. Record the relevant site/rack context with your tenant mapping in the Platform Database. A rack record describes inventory; it does not allocate tenant capacity.',['site','ledger'],['siteId','rackId','tenantId']),
 ]},
 capacity:{heading:'TENANT CAPACITY WORKFLOW',stages:[
  step('capacity-account','Read tenant account','get-all-tenant-account','Read the prepared Tenant Account and confirm the provider/tenant relationship and permitted site. Reuse the intended account and record its tenant UUID before requesting capacity.',['account','tenant','site'],['tenantOrg','siteCapabilities','tenantId']),
  step('capacity-hosts','Find eligible hosts','get-all-machine','Read Machines at the selected site. Choose an authorized, available host whose discovered CPU, memory and other capabilities satisfy your proposed offering. Keep its machineId for the association request.',['site','host'],['siteId','machineId','machineCapabilities']),
  step('capacity-type','Create instance type','create-instance-type','Declare the named ARM64 compute offering and its required machine capabilities at the target site. Save the returned instanceTypeId; the offering must be associated with eligible hardware before it can supply capacity.',['offering','site'],['name','siteId','machineCapabilities','instanceTypeId']),
  step('capacity-associate','Associate compute hosts','create-instance-type-machine-association','Use the returned instanceTypeId and explicitly selected machineIds to associate eligible hosts with the offering. This links physical inventory to the logical type; it does not create a tenant instance.',['offering','association','host'],['instanceTypeId','machineIds']),
  step('capacity-allocate','Allocate tenant capacity','create-allocation','Send two Allocation requests for the tenant and site, each with exactly one constraint. Choose Compute capacity for the returned Instance Type, then IP address space for the provider-owned source block. InstanceType counts machines; IPBlock specifies prefix length. Save both allocation IDs.',['offering','allocation','tenant','ipblock'],['tenantId','siteId','allocationConstraints','allocationId']),
  step('capacity-read','Read allocation','get-allocation','Read each returned allocationId until Registered. Check its tenant, site and single constraint against the capacity you requested. An accepted declaration is the start of reconciliation; use the actual response before moving on.',['allocation','tenant','site'],['allocationId','tenantId','siteId','allocationConstraints']),
  step('capacity-addresses','Read tenant IP block','get-all-ipblock','List IP Blocks and find the tenant-owned address space derived from your allocation. Record its ID and prefix for the next step. Use this tenant block when declaring a network rather than reusing the provider source pool.',['allocation','ipblock','tenant'],['ipBlockId','tenantId','prefix','prefixLength']),
 ]},
 network:{heading:'TENANT NETWORK WORKFLOW',stages:[
  step('network-addresses','Read tenant IP blocks','get-all-ipblock','Select the tenant-owned IP Block returned by capacity allocation and confirm its site and available prefix space. Choose the network model supported by the site: FNN, Ethernet Virtualizer or Flat.',['allocation','ipblock','tenant'],['ipBlockId','tenantId','prefixLength']),
  step('network-policy','Declare traffic rules','create-network-security-group','Declare the Network Security Group using the application’s actual ingress/egress requirements. Set direction, protocol, address prefixes and transport ports, then save the returned policy ID for the VPC request.',['security','vpc'],['rules','networkSecurityGroupId']),
  step('network-vpc','Create tenant VPC','create-vpc','Create the tenant VPC at the selected site with the chosen virtualization model and security-group ID. Save the returned vpcId. This declares the network; it does not attach a running instance.',['tenant','vpc','security','routing'],['siteId','networkVirtualizationType','networkSecurityGroupId','vpcId']),
  step('network-vpc-state','Read VPC readiness','get-vpc','Read the returned vpcId and wait for its reported state to be Ready before creating a VPC Prefix or Subnet. Use a bounded wait in your platform adapter and preserve returned errors rather than blindly repeating the create request.',['vpc','routing'],['vpcId','status']),
  step('network-create-prefix','Create VPC prefix','create-vpc-prefix','Once the FNN VPC is Ready, create a VPC Prefix using its ID, the tenant IP Block and an available prefix length. Save vpcPrefixId for the instance interface request in the Platform integration step.',['vpc','ipblock','prefix'],['vpcId','ipBlockId','prefixLength','vpcPrefixId']),
  step('network-read-prefix','Read VPC prefix','get-vpc-prefix','Read the returned VPC Prefix and confirm its VPC and address range. Carry its vpcPrefixId into the later instance interface attachment. Assigned interface IP and MAC addresses are inspected after instance provisioning.',['prefix','interface','addresses'],['vpcPrefixId','vpcId']),
 ]},
 boot:{heading:'OS & ACCESS WORKFLOW',stages:[
  step('boot-templates','Read boot templates','get-all-ipxe-template','Read the available iPXE templates and their required artifacts and parameters. Select a boot recipe compatible with the target architecture and prepare ARM64 artifacts at URLs reachable by the booting machine.',['site','template','artifacts'],['ipxeTemplateId','requiredParams','requiredArtifacts']),
  step('boot-create-os','Create OS definition','create-operating-system','Declare the OS at the target site using the selected iPXE template, compatible artifact URLs and parameters, and supported bootstrap user data. Save operatingSystemId for instance creation; this request stores a boot definition rather than installing an OS on a host.',['site','template','artifacts','os-definition','bootstrap'],['siteIds','ipxeTemplateId','ipxeTemplateArtifacts','userData','operatingSystemId']),
  step('boot-read-os','Read OS definition','get-operating-system','Read the returned operatingSystemId and compare its site, template and artifacts with your intended boot recipe. Guest boot and artifact retrieval require later runtime evidence; an OS record alone does not establish either.',['os-definition','artifacts'],['operatingSystemId','siteIds','ipxeTemplateId']),
  step('boot-public-key','Register SSH public key','create-ssh-key','Register the operator’s public key and save the returned sshKeyId. The matching private key stays with the operator. A public-key record will authorize guest access through its key group after an instance boots.',['public-key'],['publicKey','sshKeyId']),
  step('boot-key-group','Create SSH key group','create-ssh-key-group','Create a key group containing the registered public-key IDs and associate it with the intended site. Save sshKeyGroupId alongside operatingSystemId for the instance request.',['public-key','keys','site'],['siteIds','sshKeyIds','sshKeyGroupId']),
  step('boot-read-group','Read SSH key group','get-ssh-key-group','Read the returned SSH key group and check its keys and site association. Carry the OS and key-group IDs into instance creation in the next step. Verify SSH against the actual guest address after boot.',['keys','site','instance'],['sshKeyGroupId','sshKeyIds','siteIds']),
 ]},
};
for(const workflow of Object.values(workflows))window.HardwareNumbers.register(Object.fromEntries(workflow.stages.map((item,index)=>[item.id,[index+1,item.label,item.description]])));
function workflowStages(lesson){
 const items=lesson.day===1?workflows[lesson.id]?.stages||[]:[];
 if(lesson.id!=='network')return items;
 return items.filter(item=>networkModel!=='FLAT'||!item.id.endsWith('-prefix')).map(item=>{
  if(networkModel==='FLAT'&&item.id==='network-addresses')return {...item,label:'Inspect Flat prerequisites',operation:'get-all-machine',description:'Inspect host inventory and confirm an eligible zero-DPU/NIC-mode host and operator-prepared HostInband segments with no conflicting VPC binding. A tenant IP Block alone does not establish that underlay; the baseline’s three managed-DPU hosts are not eligible.',related:['tenant','routing','vpc'],fields:['machineId','HostInband bindings','autoNetwork: true']};
  if(networkModel==='FLAT'&&item.id==='network-policy')return {...item,description:'A Flat VPC may store this policy association, but it has no managed DPU to enforce ACLs. Provide and test routing and firewall isolation in the operator-managed underlay before offering the service.',related:['security','routing','vpc']};
  if(networkModel==='FLAT'&&item.id==='network-vpc')return {...item,description:'Create the Flat VPC only for an eligible zero-DPU/NIC-mode deployment. The operator prepares the host’s HostInband segments. They may be unbound for sharing; any existing binding must match this Flat VPC. Later instance requests use autoNetwork: true and omit interfaces and secondaryVpcIds; the current managed-DPU baseline is not eligible.',fields:['siteId','networkVirtualizationType: FLAT','autoNetwork: true']};
  if(item.id==='network-vpc-state'&&networkModel==='FLAT')return {...item,description:'Read the returned Flat VPC and wait for its reported state to be Ready. Flat requires autoNetwork: true and omitted interfaces/secondaryVpcIds. Select an eligible zero-DPU/NIC-mode host with operator-created HostInband segments with no conflicting VPC binding; the managed-DPU baseline cannot execute that alternative. Underlay routing and isolation remain operator responsibilities.',related:['vpc','interface','addresses'],fields:['vpcId','status']};
  if(networkModel!=='ETHERNET_VIRTUALIZER')return item;
  if(item.id==='network-create-prefix')return {...item,label:'Create subnet',operation:'create-subnet',description:'Once the Ethernet Virtualizer VPC is Ready, create a Subnet using its ID, the tenant IPv4 block and an available prefix length. Save subnetId for the later instance interface request.',fields:['vpcId','ipv4BlockId','prefixLength','subnetId']};
  if(item.id==='network-read-prefix')return {...item,label:'Read subnet',operation:'get-subnet',description:'Read the returned Subnet and confirm its VPC, address prefix and gateway information. Carry subnetId into the later instance interface attachment. Assigned interface IP and MAC addresses are inspected after instance provisioning.',fields:['subnetId','vpcId']};
  return item;
 });
}
const hardwareParts=new Set(['host','host-bmc','host-os','host-oob','dpu','dpu-os','dpu-bmc','dpu-oob','p0','p1','pcie','ethernet','nvlink','bmc','shelf','bus','rack','members','group','site','services','pair-1','pair-2','pair-3']);
const views=new Map(),choices=new Map(),collapsed=new Map();let networkModel='ETHERNET_VIRTUALIZER';
function getNode(key){const node={...nodes[key]};if(key==='prefix'&&networkModel==='ETHERNET_VIRTUALIZER')Object.assign(node,{label:'Subnet',operation:'create-subnet',description:'For Ethernet Virtualizer, a Subnet groups addresses inside the VPC. Create it using the tenant IPv4 block and refer to its returned subnetId in the instance interface. Read gateway and prefix information from the Subnet result.',fields:['vpcId','ipv4BlockId','prefixLength','subnetId']});if(networkModel==='FLAT'){
 if(key==='ipblock'){node.description='Tenant IP Blocks supply prefixes/subnets for the FNN and Ethernet Virtualizer examples. A Flat instance instead resolves its operator-prepared HostInband segments; this tenant pool does not create those segments or replace their underlay bindings.';}
 if(key==='vpc')node.description='A Flat VPC stores tenant scope but does not program a DPU overlay. It requires eligible zero-DPU/NIC-mode hosts and operator-created HostInband segments with no conflicting VPC binding. Routing and isolation are provided by the operator-managed underlay, outside this managed-DPU baseline.';
 if(key==='interface'){node.description='Use autoNetwork: true with no interfaces or secondaryVpcIds. The controller resolves host NIC attachments from the eligible zero-DPU host’s prepared HostInband segments. This is not an automatic conversion of a managed-DPU host.';node.fields=['autoNetwork: true','HostInband bindings'];}
 if(key==='security'){node.description='A Flat VPC may store a security-group association, but NICo does not program DPU ACLs for a zero-DPU host. The operator must provide and test equivalent underlay firewalling and tenant isolation.';}
 if(key==='routing'){node.owner=EXTERNAL;node.label='Operator underlay';node.description='The operator owns routing, reachability and isolation for Flat networking. FNN routingProfile settings are rejected for a Flat VPC.';node.fields=['HostInband segments','underlay routes / firewall'];}
 if(key==='pfvf'){node.label='Host data NIC';node.description='The eligible zero-DPU/NIC-mode host connects through its own data NIC and operator-prepared HostInband network. There is no managed DPU overlay in this path.';node.fields=['host NIC MAC','HostInband segment'];}
 }
 if(key==='routing'&&networkModel==='ETHERNET_VIRTUALIZER'){node.description='Use the site-supported Ethernet Virtualizer connectivity and Subnet gateway. Named FNN routingProfile settings are FNN-only, not a universal field for every VPC model.';}
 if(key==='interface')node.fields=networkModel==='FLAT'?['autoNetwork: true','HostInband bindings']:networkModel==='FNN'?['vpcPrefixId','isPhysical','virtualFunctionId']:['subnetId','isPhysical','virtualFunctionId'];return node;}
function wrap(label,max){const words=label.split(' '),lines=[''];for(const word of words){const i=lines.length-1;if(lines[i]&&(lines[i]+' '+word).length>max)lines.push(word);else lines[i]+=(lines[i]?' ':'')+word;}return lines;}
// A platform-owned branch maps into the provider's account/tenant tree.
// The dashed mapping preserves the project boundary without inventing ownership.
function platformTreeLayout(w,links){
 const pad=10,gap=64,nodeW=(w-pad*2-gap*2)/3,nodeH=74,stride=138,positions={};
 const put=(id,column,row)=>{positions[id]={x:pad+column*(nodeW+gap),y:24+row*stride,w:nodeW,h:nodeH};};
 put('project',0,0);put('provider',1,0);
 put('ledger',0,1);put('account',1,1);
 put('tenant',1,2);put('site',2,2);
 const center=id=>positions[id].x+nodeW/2,middle=id=>positions[id].y+nodeH/2;
 const vertical=(from,to)=>`M ${center(from)} ${positions[from].y+nodeH+8} V ${positions[to].y-8}`;
 const mappingLane=positions.project.x+nodeW+gap/2;
 const paths={
  'provider>account':vertical('provider','account'),
  'account>tenant':vertical('account','tenant'),
  'account>site':`M ${positions.account.x+nodeW+8} ${middle('account')} H ${center('site')} V ${positions.site.y-8}`,
  'project>ledger':vertical('project','ledger'),
  'project>tenant':`M ${positions.project.x+nodeW+8} ${middle('project')} H ${mappingLane} V ${middle('tenant')} H ${positions.tenant.x-8}`,
 };
 return {positions,height:positions.tenant.y+nodeH+14,links:links.map(([from,to,label])=>({from,to,label,path:paths[from+'>'+to],dependency:from==='project'&&to==='tenant'}))};
}
// Compute eligibility and capacity grants form the main tree. Account/site
// context follows separate dashed routes without changing relationship direction.
function capacityTreeLayout(w,links){
 const pad=28,gap=64,nodeW=(w-pad*2-gap*2)/3,nodeH=74,stride=138,positions={};
 const put=(id,column,row)=>{positions[id]={x:pad+column*(nodeW+gap),y:24+row*stride,w:nodeW,h:nodeH};};
 put('account',0,0);put('offering',1,0);
 put('site',0,1);put('association',1,1);put('allocation',2,1);
 put('host',1,2);put('ipblock',2,2);put('tenant',1,3);
 const center=id=>positions[id].x+nodeW/2,middle=id=>positions[id].y+nodeH/2;
 const vertical=(from,to)=>`M ${center(from)} ${positions[from].y+nodeH+8} V ${positions[to].y-8}`;
 const grantLane=positions.association.x+nodeW+gap/2;
 const paths={
  'account>tenant':`M ${positions.account.x-8} ${middle('account')} H 8 V ${middle('tenant')} H ${positions.tenant.x-8}`,
  'account>site':vertical('account','site'),
  'site>host':`M ${center('site')} ${positions.site.y+nodeH+8} V ${middle('host')} H ${positions.host.x-8}`,
  'offering>association':vertical('offering','association'),
  'association>host':vertical('association','host'),
  'offering>allocation':`M ${positions.offering.x+nodeW+8} ${middle('offering')} H ${center('allocation')} V ${positions.allocation.y-8}`,
  'allocation>tenant':`M ${positions.allocation.x-8} ${middle('allocation')+14} H ${grantLane} V ${middle('tenant')} H ${positions.tenant.x+nodeW+8}`,
  'allocation>ipblock':vertical('allocation','ipblock'),
 };
 const context=new Set(['account>tenant','account>site','site>host']);
 return {positions,height:positions.tenant.y+nodeH+14,links:links.map(([from,to,label])=>({from,to,label,path:paths[from+'>'+to],dependency:context.has(from+'>'+to)}))};
}
// Boot and SSH inputs converge on the instance through separate faces. Tenant
// scope and the interface enter below those branches, without crossing them.
function bootTreeLayout(w,links){
 const pad=10,gap=64,nodeW=(w-pad*2-gap*2)/3,nodeH=74,stride=138,positions={};
 const put=(id,column,row)=>{positions[id]={x:pad+column*(nodeW+gap),y:24+row*stride,w:nodeW,h:nodeH};};
 put('site',0,0);put('template',1,0);put('artifacts',2,0);
 put('os-definition',1,1);put('public-key',2,1);
 put('bootstrap',0,2);put('keys',2,2);
 put('tenant',0,3);put('instance',1,3);put('interface',2,3);
 const center=id=>positions[id].x+nodeW/2,middle=id=>positions[id].y+nodeH/2;
 const vertical=(from,to)=>`M ${center(from)} ${positions[from].y+nodeH+8} V ${positions[to].y-8}`;
 const leftLane=positions.bootstrap.x+nodeW+gap/2,rightLane=positions['os-definition'].x+nodeW+gap/2;
 const paths={
  'template>os-definition':vertical('template','os-definition'),
  'site>os-definition':`M ${center('site')} ${positions.site.y+nodeH+8} V ${middle('os-definition')} H ${positions['os-definition'].x-8}`,
  'artifacts>os-definition':`M ${center('artifacts')} ${positions.artifacts.y+nodeH+8} V ${positions.artifacts.y+nodeH+32} H ${rightLane} V ${middle('os-definition')} H ${positions['os-definition'].x+nodeW+8}`,
  'public-key>keys':vertical('public-key','keys'),
  'os-definition>instance':vertical('os-definition','instance'),
  'bootstrap>instance':`M ${positions.bootstrap.x+nodeW+8} ${middle('bootstrap')} H ${leftLane} V ${middle('instance')-14} H ${positions.instance.x-8}`,
  'keys>instance':`M ${positions.keys.x-8} ${middle('keys')} H ${rightLane} V ${middle('instance')-14} H ${positions.instance.x+nodeW+8}`,
  'tenant>instance':`M ${positions.tenant.x+nodeW+8} ${middle('tenant')+14} H ${positions.instance.x-8}`,
  'interface>instance':`M ${positions.interface.x-8} ${middle('interface')+14} H ${positions.instance.x+nodeW+8}`,
 };
 const context=new Set(['site>os-definition','tenant>instance','interface>instance']);
 return {positions,height:positions.instance.y+nodeH+14,links:links.map(([from,to,label])=>({from,to,label,path:paths[from+'>'+to],dependency:context.has(from+'>'+to)}))};
}
// The capstone groups infrastructure instead of redrawing every API object.
// Its database and API interactions use one two-way connector each, avoiding loops.
function capstoneTreeLayout(w,links){
 const pad=28,gap=64,nodeW=(w-pad*2-gap)/2,nodeH=102,positions={};
 const put=(id,column,y,h=nodeH)=>{positions[id]={x:pad+column*(nodeW+gap),y,w:nodeW,h};};
 positions.project={x:pad,y:24,w:w-pad*2,h:74};
 put('ledger',0,158);put('adapter',1,158);
 put('runtime',0,320);put('dsx-services',1,320);
 put('integrations',0,482);put('managed-resources',1,482,120);
 const center=id=>positions[id].x+positions[id].w/2;
 const vertical=(from,to)=>`M ${center(from)} ${positions[from].y+positions[from].h+8} V ${positions[to].y-8}`;
 const paths={
  'project>ledger':`M ${center('ledger')} ${positions.project.y+positions.project.h+8} V ${positions.ledger.y-8}`,
  'project>adapter':`M ${center('adapter')} ${positions.project.y+positions.project.h+8} V ${positions.adapter.y-8}`,
  'ledger>adapter':`M ${positions.ledger.x+nodeW+8} ${positions.ledger.y+nodeH/2} H ${positions.adapter.x-8}`,
  'adapter>dsx-services':vertical('adapter','dsx-services'),
  'adapter>runtime':`M ${center('adapter')-24} ${positions.adapter.y+nodeH+8} V ${positions.adapter.y+nodeH+32} H ${center('runtime')} V ${positions.runtime.y-8}`,
  'dsx-services>managed-resources':vertical('dsx-services','managed-resources'),
  'runtime>integrations':vertical('runtime','integrations'),
 };
 return {positions,height:positions['managed-resources'].y+positions['managed-resources'].h+14,links:links.map(([from,to,label])=>({from,to,label,path:paths[from+'>'+to],dependency:from==='ledger',bidirectional:from==='ledger'||from==='adapter'&&to==='dsx-services'}))};
}
// Keep the network's attachment path vertical, with policy branches to its right
// and address capacity to its left. Supporting links use separate dashed routes.
function networkTreeLayout(w,ids,links){
 const pad=10,gap=64,nodeW=(w-pad*2-gap*2)/3,nodeH=74,stride=138,positions={};
 const put=(id,column,row)=>{if(ids.includes(id))positions[id]={x:pad+column*(nodeW+gap),y:24+row*stride,w:nodeW,h:nodeH};};
 put('tenant',1,0);put('vpc',1,1);put('prefix',1,2);
 put('interface',1,networkModel==='FLAT'?2:3);put('addresses',1,networkModel==='FLAT'?3:4);
 put('allocation',0,0);put('ipblock',0,1);put('security',2,2);put('routing',2,3);put('dns',2,4);
 const center=id=>positions[id].x+nodeW/2,bottom=id=>positions[id].y+nodeH,middle=id=>positions[id].y+nodeH/2;
 const vertical=(from,to)=>`M ${center(from)} ${bottom(from)+8} V ${positions[to].y-8}`;
 const policyLane=positions.vpc.x+nodeW+gap*.66,dependencyLane=positions.vpc.x+nodeW+gap*.34;
 const paths={
  'allocation>tenant':`M ${positions.allocation.x+nodeW+8} ${middle('allocation')} H ${positions.tenant.x-8}`,
  'allocation>ipblock':vertical('allocation','ipblock'),
  'tenant>vpc':vertical('tenant','vpc'),
  'vpc>security':`M ${positions.vpc.x+nodeW+8} ${middle('vpc')-14} H ${center('security')} V ${positions.security.y-8}`,
  'vpc>routing':`M ${positions.vpc.x+nodeW+8} ${middle('vpc')+14} H ${policyLane} V ${middle('routing')} H ${positions.routing.x-8}`,
  'interface>addresses':vertical('interface','addresses'),
  'interface>dns':`M ${positions.interface.x+nodeW+8} ${middle('interface')+14} H ${dependencyLane} V ${middle('dns')} H ${positions.dns.x-8}`,
 };
 if(positions.prefix){
  paths['vpc>prefix']=vertical('vpc','prefix');
  paths['prefix>interface']=vertical('prefix','interface');
  paths['ipblock>prefix']=`M ${center('ipblock')} ${bottom('ipblock')+8} V ${middle('prefix')} H ${positions.prefix.x-8}`;
 }else paths['vpc>interface']=vertical('vpc','interface');
 const dependencies=new Set(['allocation>tenant','ipblock>prefix','interface>dns']);
 return {positions,height:positions.dns.y+nodeH+14,links:links.map(([from,to,label])=>({from,to,label,path:paths[from+'>'+to],dependency:dependencies.has(from+'>'+to)}))};
}
// Follow the network into the interface and PCIe function, then the DPU and
// its ports. Instance hosting stays on a separate right-hand context branch.
function attachmentTreeLayout(w,ids,links){
 if(networkModel==='FLAT'){
  const gap=64,nodeW=(w-20-gap*2)/3,nodeH=74,stride=138,positions={};
  for(const [id,column,row]of [['vpc',1,0],['addresses',0,1],['interface',1,1],['instance',2,1],['pfvf',1,2],['host',2,2]])positions[id]={x:10+column*(nodeW+gap),y:24+row*stride,w:nodeW,h:nodeH};
  const center=id=>positions[id].x+nodeW/2,middle=id=>positions[id].y+nodeH/2;
  const vertical=(from,to)=>`M ${center(from)} ${positions[from].y+nodeH+8} V ${positions[to].y-8}`,right=(from,to)=>`M ${positions[from].x+nodeW+8} ${middle(from)} H ${positions[to].x-8}`;
  const paths={'vpc>interface':vertical('vpc','interface'),'interface>addresses':`M ${positions.interface.x-8} ${middle('interface')} H ${positions.addresses.x+nodeW+8}`,'interface>instance':right('interface','instance'),'interface>pfvf':vertical('interface','pfvf'),'pfvf>host':right('pfvf','host'),'instance>host':vertical('instance','host')};
  return {positions,height:positions.host.y+nodeH+14,links:links.map(([from,to,label])=>({from,to,label,path:paths[from+'>'+to],dependency:to==='host'}))};
 }
 const pad=10,gap=64,nodeW=(w-pad*2-gap*2)/3,nodeH=74,stride=138,positions={};
 const put=(id,column,row)=>{if(ids.includes(id))positions[id]={x:pad+column*(nodeW+gap),y:24+row*stride,w:nodeW,h:nodeH};};
 put('vpc',networkModel==='FLAT'?1:0,0);put('prefix',1,0);
 put('addresses',0,1);put('interface',1,1);put('instance',2,1);
 put('pfvf',1,2);put('dpu',1,3);put('host',2,3);
 put('p0',0,4);put('p1',1,4);
 const center=id=>positions[id].x+nodeW/2,middle=id=>positions[id].y+nodeH/2,bottom=id=>positions[id].y+nodeH;
 const vertical=(from,to)=>`M ${center(from)} ${bottom(from)+8} V ${positions[to].y-8}`;
 const right=(from,to)=>`M ${positions[from].x+nodeW+8} ${middle(from)} H ${positions[to].x-8}`;
 const paths={
  'interface>addresses':`M ${positions.interface.x-8} ${middle('interface')} H ${positions.addresses.x+nodeW+8}`,
  'interface>instance':right('interface','instance'),
  'interface>pfvf':vertical('interface','pfvf'),
  'pfvf>dpu':vertical('pfvf','dpu'),
  'dpu>host':right('dpu','host'),
  'instance>host':vertical('instance','host'),
  'dpu>p0':`M ${center('dpu')-24} ${bottom('dpu')+8} V ${bottom('dpu')+32} H ${center('p0')} V ${positions.p0.y-8}`,
  'dpu>p1':vertical('dpu','p1'),
 };
 if(positions.prefix){paths['vpc>prefix']=right('vpc','prefix');paths['prefix>interface']=vertical('prefix','interface');}
 else paths['vpc>interface']=vertical('vpc','interface');
 const context=new Set(['instance>host','dpu>host']);
 return {positions,height:bottom('p1')+14,links:links.map(([from,to,label])=>({from,to,label,path:paths[from+'>'+to],dependency:context.has(from+'>'+to)}))};
}
function mountLogical(container,lesson,context,options){
 const stage=stageFor[lesson.id],choiceKey=lesson.id+':'+(context.host||'')+':'+(context.part||''),isNetworkTree=stage==='network',isPlatformTree=stage==='scope',isCapacityTree=stage==='capacity',isBootTree=stage==='boot',isCapstoneTree=stage==='service';
 const order={scope:platformOrder,capacity:capacityOrder,network:networkOrder,boot:bootOrder,service:capstoneOrder,attachment:attachmentOrder}[stage];
 const treeName={scope:'platform',capacity:'capacity',network:'network',boot:'boot',service:'capstone',attachment:'attachment'}[stage];
 const nodeFor=id=>({...getNode(id),...(isCapstoneTree?capstoneDetails[id]:{})});
 const timeline=()=>workflowStages(lesson),parts=()=>[...timeline().map(item=>item.id),...visible()];
 const partFor=id=>timeline().find(item=>item.id===id)||nodeFor(id);
 const requestedPart=isCapstoneTree?(capstoneAliases[context.part]||context.part):context.part;
 let selected=choices.get(choiceKey)||(nodes[requestedPart]||timeline().some(item=>item.id===requestedPart)?requestedPart:initialFor[lesson.id]);
 const visible=()=>order.filter(id=>networkModel!=='FLAT'||(id!=='prefix'&&(stage!=='attachment'||!['dpu','p0','p1'].includes(id))));
 const visibleRelations=ids=>{
  if(isCapstoneTree)return [['project','ledger','records request ownership'],['project','adapter','delegates provisioning'],['ledger','adapter','reads/writes request and resource IDs'],['adapter','dsx-services','exchanges API requests, resource IDs and state'],['adapter','runtime','bootstraps and checks the application'],['dsx-services','managed-resources','reconciles infrastructure resources'],['runtime','integrations','coordinates storage and service naming']];
  const links=relations.filter(([from,to])=>ids.includes(from)&&ids.includes(to));
  if((isNetworkTree||stage==='attachment')&&networkModel==='FLAT')links.push(['vpc','interface','autoNetwork resolves HostInband attachments']);
  if(stage==='attachment'&&networkModel==='FLAT')links.push(['pfvf','host','uses host data NIC']);
  // Instance.tenantId identifies ownership; creation infers the tenant from org.
  if(isBootTree)links.push(['tenant','instance','provides tenant scope']);
  return links;
 };
 if(!parts().includes(selected))selected=initialFor[lesson.id];
 container.innerHTML=`<details class="lesson-visual hardware-explorer cloud-explorer" ${collapsed.get(lesson.id)?'':'open'}><summary><span>${isCapstoneTree?'Platform integration':'Cloud resource explorer'}</span><span class="lesson-visual-context"></span></summary><div class="lesson-visual-body"><nav class="cloud-stages" aria-label="Logical resource stages">${stages.map(([id,title])=>`<a href="#${id}?layer=cloud" ${stageFor[id]===stage?'aria-current="step"':''}>${e(title)}</a>`).join('')}</nav>${['network','service','attachment'].includes(stage)?`<div class="cloud-tools"><label>Network model<select id="cloud-network-model"><option value="FNN">FNN</option><option value="ETHERNET_VIRTUALIZER">Ethernet Virtualizer</option><option value="FLAT">Flat</option></select></label></div>`:''}<div class="cloud-owner-key"><span>DSX Services</span><span>Your platform</span><span>External service</span></div><div class="lesson-visual-layout"><div class="lesson-visual-surface"></div><section class="lesson-visual-explanation"><span class="tag cloud-selected-owner"></span><h3 class="lesson-selected-title"></h3><p class="lesson-selected-description" aria-live="polite"></p><div class="lesson-network-slot"></div><dl class="cloud-fields"></dl><div class="cloud-relations"></div><p class="lesson-diagram-caption">Arrows show fixed resource relationships. Select a box to inspect its role and related request.</p><button class="lesson-diagram-api"></button><p class="lesson-diagram-operation"></p><a class="cloud-hardware-link" href="#host">Inspect the underlying host →</a></section></div></div></details>`;
 const details=container.querySelector('details'),surface=container.querySelector('.lesson-visual-surface');
 const inspection=container.querySelector('.lesson-visual-explanation');
 if(timeline().length){
  details.classList.add('cloud-workflow');
  const hint=document.createElement('p');hint.className='component-workflow-hint';hint.textContent='Follow the numbered actions, then explore the resource tree. Select an action to read its purpose and open the matching API request.';
  container.querySelector('.lesson-visual-layout').before(hint);
 }
 if(isCapstoneTree)container.querySelector('.cloud-stages').remove();
 {
  details.classList.add('cloud-tree','cloud-'+treeName+'-tree');
  const key=document.createElement('div');key.className='cloud-tree-key';key.setAttribute('aria-label','Arrow styles');key.innerHTML=isPlatformTree?'<span>Resource relationships</span><span>Platform request → tenant mapping</span>':isCapacityTree?'<span>Compute / capacity relationships</span><span>Account / site context</span>':isBootTree?'<span>Boot / SSH inputs</span><span>Scope / network context</span>':isCapstoneTree?'<span>Provision / verify flow</span><span>Database read / write</span>':stage==='attachment'?(networkModel==='FLAT'?'<span>Network / host NIC attachment</span><span>Physical host context</span>':'<span>Network / DPU attachment</span><span>Physical host context</span>'):'<span>Hierarchy / attachment</span><span>Supporting dependency</span>';
  container.querySelector('.cloud-owner-key').after(key);
 }
 function draw(){
  const ids=visible(),actions=timeline();if(!parts().includes(selected))selected=initialFor[lesson.id];choices.set(choiceKey,selected);
  const numbering=window.HardwareNumbers.scope(lesson.id,parts());
  if(!details.open&&surface.firstElementChild)return;const measuredWidth=Math.round(surface.getBoundingClientRect().width)||Math.max(340,Math.round(container.getBoundingClientRect().width)-32);
  const w=Math.max(isCapacityTree?420:400,measuredWidth);
  let positions,height,links;
  if(isNetworkTree){({positions,height,links}=networkTreeLayout(w,ids,visibleRelations(ids)));}
  else if(isPlatformTree){({positions,height,links}=platformTreeLayout(w,visibleRelations(ids)));}
  else if(isCapacityTree){({positions,height,links}=capacityTreeLayout(w,visibleRelations(ids)));}
  else if(isBootTree){({positions,height,links}=bootTreeLayout(w,visibleRelations(ids)));}
  else if(isCapstoneTree){({positions,height,links}=capstoneTreeLayout(w,visibleRelations(ids)));}
  else{({positions,height,links}=attachmentTreeLayout(w,ids,visibleRelations(ids)));}
  const treeTop=actions.length?actions.length*52+64:0,item=partFor(selected),stageIndex=actions.findIndex(action=>action.id===selected),relatedParts=new Set(item.related||[]);
  let svg=`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} ${height+treeTop}" role="img" aria-label="${e((actions.length?'Numbered action timeline and ':'')+(isNetworkTree?'Tenant network tree with policy branches, address capacity and supporting dependencies':isPlatformTree?'Platform mapping tree: Your Platform and Platform Database, provider and tenant account, tenant and site':isCapacityTree?'Tenant capacity tree: instance type, eligible hosts and allocation grants with tenant account and site context':isBootTree?'OS and access tree: boot template and artifacts, OS definition, bootstrap and SSH inputs leading to an instance with tenant and network context':isCapstoneTree?'Platform integration tree: Your Platform and Platform Database, provisioning adapter and DSX Services, grouped infrastructure and application readiness':'DPU attachment tree: VPC and network, instance interface and addresses, physical or virtual function, DPU, host and physical data ports'))}" data-layout="${treeName+'-tree'}" data-tree-height="${height}" data-focused-part="${e(selected)}"><defs><marker id="cloud-arrow" markerUnits="userSpaceOnUse" markerWidth="8" markerHeight="8" refX="8" refY="4" orient="auto-start-reverse"><path d="M0,0 L8,4 L0,8 Z" fill="var(--muted)"/></marker></defs>`;
  if(actions.length){
   svg+=`<text x="14" y="16" class="component-workflow-heading">${e(workflows[lesson.id].heading)}</text>`;
   actions.forEach((action,index)=>{
    const y=48+index*52;
    svg+=`<a href="#${lesson.id}?layer=cloud&amp;part=${action.id}" data-lesson-part="${action.id}" data-focus-part="${action.id}" data-stage-y="${y}" class="hw-hotspot component-workflow-stage ${selected===action.id?'lesson-part-selected':''}" aria-label="Inspect ${e(action.label)}" aria-pressed="${selected===action.id}"><path d="M14 ${y-22}H${w-14}V${y+22}H14Z" fill="transparent" stroke="none"/><text x="60" y="${y+4}" class="hw-label">${e(action.label)}</text></a>`;
    if(index<actions.length-1)svg+=`<path d="M32 ${y+14}V${y+38}" stroke="var(--hw-edge)" stroke-width="1.5" class="component-workflow-rail"/>`;
   });
   svg+=`<text x="14" y="${treeTop-12}" class="component-workflow-heading">RESOURCE RELATIONSHIPS</text>`;
  }
  svg+=`<g class="cloud-resource-tree" transform="translate(0 ${treeTop})">`;
  // All visible relationships remain drawn when selection changes.
  for(const {from,to,label,path,dependency,bidirectional}of links){svg+=`<path d="${path}" data-from="${from}" data-to="${to}" data-relationship="${dependency?'dependency':'hierarchy'}" class="cloud-edge${dependency?' cloud-dependency':' cloud-hierarchy'}" ${bidirectional?'marker-start="url(#cloud-arrow)" data-bidirectional="true" ':''}marker-end="url(#cloud-arrow)"><title>${e(nodeFor(from).label+' → '+label+' → '+nodeFor(to).label)}</title></path>`;}
  for(const id of ids){const p=positions[id],node=nodeFor(id),owner=node.owner===DSX?'dsx':node.owner===PLATFORM?'platform':'external',lines=wrap(node.label,Math.max(9,Math.floor((p.w-14)/6.7)));
   const ownerText=p.w<120&&node.owner===EXTERNAL?`EXTERNAL<tspan x="${p.x+p.w/2}" dy="10">SERVICE</tspan>`:e(node.owner.toUpperCase());
   const titleY=node.caption?35:43-(lines.length>2?7:0);
   const captions=(node.caption||[]).map((line,i)=>`<text x="${p.x+p.w/2}" y="${p.y+p.h-16-(node.caption.length-1-i)*15}" text-anchor="middle" class="hw-label cloud-summary">${e(line)}</text>`).join('');
   svg+=`<a href="#${lesson.id}?layer=cloud&amp;part=${id}" data-lesson-part="${id}" data-focus-part="${id}" class="hw-hotspot cloud-node ${selected===id?'lesson-part-selected':''} ${relatedParts.has(id)?'component-workflow-related':''}" aria-label="Inspect ${e(node.label)}" aria-pressed="${selected===id}"><rect x="${p.x}" y="${p.y}" width="${p.w}" height="${p.h}" rx="5" class="cloud-node-face cloud-owner-${owner}"/><text x="${p.x+p.w/2}" y="${p.y+17}" text-anchor="middle" class="cloud-owner-text">${ownerText}</text>${lines.map((line,i)=>`<text x="${p.x+p.w/2}" y="${p.y+titleY+i*15}" text-anchor="middle" class="hw-label">${e(line)}</text>`).join('')}${captions}</a>`;
  }
  if(stage==='attachment')container.querySelector('.cloud-tree-key').innerHTML=networkModel==='FLAT'?'<span>Network / host NIC attachment</span><span>Physical host context</span>':'<span>Network / DPU attachment</span><span>Physical host context</span>';
  surface.innerHTML=svg+'</g></svg>';window.HardwareNumbers.annotate(surface.querySelector('svg'),lesson.id,{icons:false,scope:numbering});
  for(const action of surface.querySelectorAll('.component-workflow-stage')){
   const marker=action.querySelector('.component-number-svg'),y=action.dataset.stageY;
   marker.setAttribute('aria-label',`Stage ${marker.dataset.componentNumber}: ${partFor(action.dataset.lessonPart).label}`);
   marker.querySelector('circle').setAttribute('cx','32');marker.querySelector('circle').setAttribute('cy',y);marker.querySelector('circle').setAttribute('r','12');
   marker.querySelector('text').setAttribute('x','32');marker.querySelector('text').setAttribute('y',y);
  }
  container.querySelector('.lesson-visual-context').textContent=item.label;
  inspection.querySelector('.cloud-selected-owner').textContent=stageIndex>=0?`Workflow stage ${stageIndex+1} / ${actions.length}`:'Owner · '+item.owner;
  inspection.querySelector('.lesson-selected-title').innerHTML=window.HardwareNumbers.badge(selected,lesson.id,numbering)+`<span class="lesson-selected-name">${e(item.label)}</span>`;
  inspection.querySelector('.lesson-selected-description').textContent=item.description;
  inspection.querySelector('.lesson-network-slot').innerHTML=networkModel==='FLAT'&&['vpc','interface','addresses','pfvf','host','ipblock'].includes(selected)?'<section class="lesson-ip-assignment" aria-label="IP address assignment"><h4>Flat addresses come from HostInband segments</h4><p>The operator prepares the host data-NIC identities and HostInband segments, then binds those segments to the Flat VPC. autoNetwork: true resolves those attachments. Read the returned interface addresses; the managed-DPU lab’s boot/admin and fabric-loopback defaults do not define this alternate underlay.</p></section>':window.LabNetworking.panel(['p0','p1','dpu','pfvf'].includes(selected)?'dpu':selected==='host'?'host':'cloud',selected==='pfvf'?'pcie':selected,context.host);
  inspection.querySelector('.cloud-fields').innerHTML=`<dt>${item.owner===DSX?'Fields and relationships':'Integration record'}</dt><dd>${item.fields.map(f=>`<code>${e(f)}</code>`).join(' · ')}</dd>`;
  const related=visibleRelations(ids).filter(([from,to])=>from===selected||to===selected);
  inspection.querySelector('.cloud-relations').innerHTML=stageIndex>=0?'<h4>Resources in this action</h4>'+item.related.filter(id=>ids.includes(id)).map(id=>`<button data-cloud-related="${id}">${e(nodeFor(id).label)}</button>`).join(''):related.length?`<h4>${isCapstoneTree?'Interactions':'Connected resources'}</h4>`+related.map(([from,to,label])=>`<button data-cloud-related="${selected===from?to:from}">${e(nodeFor(from).label)} → ${e(label)} → ${e(nodeFor(to).label)}</button>`).join(''):'';
  if(isNetworkTree)inspection.querySelector('.lesson-diagram-caption').textContent='Solid arrows show network structure and attachment. Dashed arrows show supporting dependencies. Selecting a box keeps the tree fixed.'+(networkModel==='FLAT'?' Flat requires an eligible zero-DPU host, autoNetwork: true and operator-prepared HostInband segments; this baseline uses managed DPUs.':'');
  if(isPlatformTree)inspection.querySelector('.lesson-diagram-caption').textContent='Solid arrows show resource relationships. The dashed arrow maps Your Platform to its DSX tenant UUID.';
  if(isCapacityTree)inspection.querySelector('.lesson-diagram-caption').textContent='Instance Types link eligible hosts to compute allocations. Allocations grant compute or address capacity to a tenant. Dashed arrows show account and site context.';
  if(isBootTree)inspection.querySelector('.lesson-diagram-caption').textContent='Boot definitions, bootstrap data and SSH access feed the instance. Dashed arrows show site and tenant scope and the instance interface. The organization supplies tenant context when creating an instance.';
  if(isCapstoneTree)inspection.querySelector('.lesson-diagram-caption').textContent='Double arrows show database read/write and API requests with returned IDs/state. DSX Services manage grouped infrastructure; your platform owns application readiness and coordinates external integrations.';
  if(stage==='attachment')inspection.querySelector('.lesson-diagram-caption').textContent=networkModel==='FLAT'?'Follow the Flat VPC through its resolved interface and eligible host data NIC. The operator binds HostInband segments and provides underlay routing/isolation; this path has no managed DPU overlay.':'Follow the network into the instance interface, physical or virtual function, DPU and its data ports. Dashed arrows show the underlying host and PCIe attachment; a logical network is not fixed to one physical port.';
  if(stageIndex>=0)inspection.querySelector('.lesson-diagram-caption').textContent='The numbered timeline shows action order. The tree below shows fixed resource relationships; highlighted boxes belong to this action. Selecting an action does not submit its API request.';
  const op=window.NICO_CONTRACT.operations[item.operation];inspection.querySelector('.lesson-diagram-api').textContent=item.owner===DSX&&!item.group?'Open matching API request →':'Open related API request →';
  inspection.querySelector('.lesson-diagram-operation').textContent=op.method+' · '+op.summary.replace(/\bNICo\b/g,DSX);
  inspection.querySelector('.lesson-diagram-api').onclick=()=>options.onRequest?.({operation:item.operation,networkModel});
  const host=context.host||'1';inspection.querySelector('.cloud-hardware-link').href=`#host?host=${host}`;
  inspection.querySelectorAll('[data-cloud-related]').forEach(b=>b.onclick=()=>select(b.dataset.cloudRelated));
  window.HardwareNumbers.correlate(container,surface.querySelector('svg'));
  window.HardwareNumbers.correlate(inspection,surface.querySelector('svg'));
  options.onSelection?.({id:selected,operation:item.operation,networkModel});
 }
 function select(id,focus=false){if(parts().includes(id)){selected=id;draw();if(focus)surface.querySelector(`[data-lesson-part="${id}"]`)?.focus();}}
 const modelSelector=container.querySelector('#cloud-network-model');if(modelSelector){modelSelector.value=networkModel;modelSelector.onchange=event=>{networkModel=event.target.value;draw();};}
 surface.addEventListener('click',event=>{const target=event.target.closest('[data-lesson-part]');if(target){event.preventDefault();select(target.dataset.lessonPart,true);}});
 details.addEventListener('toggle',()=>{collapsed.set(lesson.id,!details.open);draw();});
 const observer=new ResizeObserver(()=>{if(!container.isConnected){observer.disconnect();return;}draw();});observer.observe(surface);draw();
 options.onInspector?.(inspection);
}
function mount(container,lesson,context={},options={}){
 if(!stageFor[lesson.id]){window.LessonDiagrams.mount(container,lesson,context,options);return;}
 const hasHardware=['setup','host','dpu','switch','network'].includes(lesson.id);
 const requested=context.layer==='cloud'?'cloud':context.layer==='hardware'&&hasHardware?'hardware':context.part&&hardwareParts.has(context.part)&&!(context.part==='vpc')&&hasHardware?'hardware':null;
 const viewKey=lesson.id+':'+(context.host||'')+':'+(context.part||'')+':'+(context.layer||'');
 let view=views.get(viewKey)||requested||(primary.has(lesson.id)?'cloud':'hardware');
 function render(){views.set(viewKey,view);container.innerHTML=`${hasHardware?`<div class="diagram-view-controls" role="group" aria-label="Diagram layer"><button data-diagram-view="hardware" aria-pressed="${view==='hardware'}">Hardware</button><button data-diagram-view="cloud" aria-pressed="${view==='cloud'}">Cloud resources</button></div>`:''}<div class="course-diagram-current"></div>`;
  const target=container.querySelector('.course-diagram-current');if(view==='cloud')mountLogical(target,lesson,context,options);else window.LessonDiagrams.mount(target,lesson,context,options);
  container.querySelectorAll('[data-diagram-view]').forEach(b=>b.onclick=()=>{view=b.dataset.diagramView;render();});
 }
 render();
}
window.CloudDiagrams={mount,nodes,stageFor,getNetworkModel:()=>networkModel};
})();
