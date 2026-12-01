# Create Tenant VPCs & Networks

Day 1 · Step 10 of 17

Declare a tenant VPC, its network and security policy, then plan how instances attach.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Define Instance Types & Allocate Tenant Capacity. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Discover.** Read tenant-owned IP Blocks and site networking capabilities. Select the tenant-derived block from the allocation step, then use Ethernet Virtualizer for this workshop. FNN and Flat are alternatives requiring backend support.

2. **Configure.** Plan CIDR size, routing/gateway behavior and permitted application traffic. A Network Security Group declares traffic rules by direction, protocol, address prefix and port.

3. **Register.** Create the security group and VPC. Read the VPC until Ready, then create its VPC Prefix for FNN or Subnet for Ethernet Virtualizer. Keep the returned IDs.

4. **Verify.** Read the network resource and prepare the instance interface attachment. After instance creation, inspect assigned IP/MAC addresses and test allowed and denied traffic.

## Operational guidance

Ethernet Virtualizer is the workshop default. Read site capabilities and tenant-owned IP space before selecting a model. Create a Network Security Group using the actual tenant CIDRs and service ports, and bind its returned ID through supported fields. The stateless HTTP example permits request and reply legs within one VPC; add scoped rules for required DSX services and approved external destinations. Create the VPC and poll it to Ready. FNN uses create-vpc-prefix and vpcPrefixId; ETHERNET_VIRTUALIZER uses create-subnet and subnetId; FLAT skips both, requires autoNetwork: true and omitted interfaces/secondaryVpcIds, and needs an eligible zero-DPU/NIC-mode host with operator-created HostInband segments with no conflicting VPC binding. Shared segments may be unbound; any binding must match the requested Flat VPC. The three managed-DPU host baseline cannot run that alternative; the operator must enforce underlay routing and firewall isolation. The guided calls use Subnets; substitute VPC Prefix operations only for a supported FNN deployment. Verify policy enforcement with real allowed/denied traffic after instance attachment.

## Completion evidence

A VPC → prefix/subnet → interface plan, tenant CIDR and a permitted/denied traffic matrix.

Network declarations describe intended configuration. Verify actual routing, policy enforcement and application traffic after an instance is attached.
