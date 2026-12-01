# Control Tenant Service & External Access

Explain DSX configuration against the customer-provided network and its agreed rack interconnect. No external network emulator is required. Keep prefixes, VLAN/VRF context, next hops/BGP peers, service VIPs, MTU, permitted protocols and reciprocal routes together. [linux-networking.md](linux-networking.md) is an optional manual reference.

## 1. Map three hosts to two tenant VPCs

Use the guide to map Hosts 1 and 2 into VPC A and Host 3 into VPC B under one tenant. Explain the expected forwarding and isolation before executing anything. The optional packet exercise requires three booted instances and supported forwarding; the topology walkthrough does not.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Follow the three-host east-west guide before running packet tests.
# The Day 1 single-host allocation must cover all three test instances.
# Use the instance read below to record actual tenant/VPC/host bindings.
# Inspect guest addresses and routes on each host, in its tenant context:
ip -4 address show
ip -4 route show

# Review the existing full siteConfig before any approved profile edit.
: "${DSX_CORE_RELEASE:?Set the existing DSX core Helm release name}"
helm get values "$DSX_CORE_RELEASE" -n nico-system -o yaml

# Keep tenant API ownership separate from network-operator peering.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-routing-profiles)

## 2. Trace same-VPC HTTP traffic

Follow Host 1 through its DPU and the existing fabric to Host 2 in VPC A. Match the interface source, VPC routing context and request/reply security rules. The linked guide provides an optional HTTP test; use it only with booted guests and working forwarding.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Run on Host 1 after the guide's Host 2 listener check passes.
: "${EW_CLIENT_IF:?Set the tenant interface on Host 1}"
: "${EW_CLIENT_IP:?Set the tenant IPv4 address on Host 1}"
: "${EW_HOST2_IP:?Set the tenant IPv4 address on Host 2}"
ip -4 address show dev "$EW_CLIENT_IF"
ip -4 route get "$EW_HOST2_IP" from "$EW_CLIENT_IP"
# Stop if the lookup selects a management interface or a different source.
curl -q --proxy '' --noproxy '*' --interface "$EW_CLIENT_IP" \
  --fail --silent --show-error --connect-timeout 3 --max-time 5 \
  --write-out '\nHTTP %{http_code}; source %{local_ip}; destination %{remote_ip}\n' \
  "http://$EW_HOST2_IP:8080/probe.txt"
# Expect HTTP 200 and dsx-ew-host2. Record output, not just the expectation.
# Use the guide to correlate the DPU VRF/VNI, peer route and return path.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-network-virtualization)

## 3. Map an approved external destination

Treat the customer network as a black box beyond the rack interconnect. Agree on the destination prefix, next hop or advertised route, tenant routing context, permitted service and return path. Add scoped NSG rules for the actual external destination. An EXTERNAL profile name alone does not create those routes.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Interconnect agreement for one approved external service:
# - actual tenant source CIDR and VPC/routing context
# - destination CIDR, protocol and service port
# - agreed next hop or accepted BGP advertisement
# - customer return route to the tenant source in the correct context

# Stateless HTTP also needs both NSG legs:
# EGRESS: tenant source -> approved destination, TCP destination port 8080.
# INGRESS: approved destination -> tenant source, TCP source port 8080.
# Substitute actual service ports and preserve required DSX service rules.

# An optional live test can use any reachable, approved external endpoint.
# External router/firewall commands belong to the customer network operator.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-network-virtualization)

## 4. Explain security policy and VPC isolation

Distinguish a security rule blocking a permitted route from VPC isolation keeping separate routing contexts apart. The optional three-host exercise first blocks/restores a working same-VPC HTTP flow, then tests VPC B with healthy listeners and permitting NSGs. A timeout alone proves neither policy enforcement nor isolation.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# First complete the guide's NSG block/restore test against Host 2.
# Keep all existing rules; PATCH replaces the full rules array.
# Restore the baseline before the separate-VPC test below.
: "${EW_CLIENT_IP:?Set the tenant IPv4 address on Host 1}"
: "${EW_HOST3_IP:?Set the tenant IPv4 address on Host 3}"
ip -4 route get "$EW_HOST3_IP" from "$EW_CLIENT_IP"
curl -q --proxy '' --noproxy '*' --interface "$EW_CLIENT_IP" \
  --fail --silent --show-error --connect-timeout 3 --max-time 5 \
  "http://$EW_HOST3_IP:8080/probe.txt"
# Expected: no cross-VPC HTTP response without peering or route leaking.
# Keep Host 3's local HTTP check passing and verify permitting NSGs.
# Inspect DPU VRFs/routes; a timeout alone does not prove isolation.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-routing-profiles)

A copied command is not execution evidence. Never execute newer-release reference routes against the pinned lab.

Follow the [three-host east-west exercise](networking/east-west.md) for the address map, server setup, NSG block/restore and VPC isolation checks. External access can use a customer-provided approved endpoint.
