<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# Connect two hosts and test VPC isolation

Select three allocated instances from the NVL72 rack to observe Ethernet traffic through their DPUs and the fabric. Hosts 1 and 2 share VPC A. Host 3 uses VPC B under the same tenant. First establish a working HTTP request, then test an NSG block and the separate VPC boundary.

Read the address map and paths as a topology walkthrough first. Running the optional packet exercise needs three booted instances on an executable backend. Browser API responses alone cannot run these packet tests. An inventory-only simulator can rehearse the declarations and reads; live packet evidence requires running guests and an implemented forwarding path. No external network emulator is required for the walkthrough or east-west tests. The optional external request can use a customer-approved endpoint. Ethernet results do not establish RDMA, NVLink or GPU collective performance.

## 1. Prepare the three instances

Reuse the Day 1 tenant, instance type, OS and SSH setup. Keep the original rack and DPU agents running.

| Setup | Required state |
| --- | --- |
| Compute | Three eligible machines associated with the selected instance type, available to this exercise |
| Allocation | Reserved InstanceType capacity of 3; the guided single-host example reserves 1 |
| VPCs | Two Ethernet Virtualizer VPCs owned by the same tenant; verify the deployed model and isolation support |
| Address space | A non-overlapping Subnet for each VPC, drawn from the tenant's allocated IP Block |
| Placement | Two instances in VPC A, one in VPC B; record the actual machine/DPU bindings |
| Policy | One exercise-owned HTTP NSG attached to both VPCs; verify no instance NSG replaces it |
| Routing | No peering or route leaking between VPC A and VPC B |

As provider, use the existing Instance Type association and allocation-constraint operations to cover the selected NVL72 instances. The capacity update body is `{"constraintValue":3}` for the **InstanceType** constraint. The IPBlock constraint is a prefix length; do not set that constraint to 3. Reuse or update the exercise's allocation instead of creating duplicate reservations.

As tenant, follow the Day 1 Ethernet Virtualizer path: create or reuse two `ETHERNET_VIRTUALIZER` VPCs and their Subnets, wait for Ready, then create the three instances using the returned `subnetId` values. Do not switch the working site to FNN for this exercise. FNN is a separate supported-deployment alternative described below; its VPC Prefix operations are not interchangeable with Subnets. Use `machineId` only if Targeted Instance Creation is enabled for this tenant/site; otherwise record the machines selected by the allocator and assign the Host 1/2/3 labels accordingly. Verify all three guests have booted and can be accessed before starting the traffic exercise.

The four stateless HTTP rules in the Day 1 example must cover both tenant subnets and TCP/8080 request/reply traffic. Attach that policy to both VPCs and inspect the effective policy on each instance. This lets the VPC test examine routing isolation without an NSG also blocking the same flow. Preserve required DSX service rules and check operator ACL overrides separately.

## 2. Fill in the address map

This is a worked example, **not an allocation to apply**. Actual prefixes, gateways, VNIs and interface addresses come from DSX and the guests.

| Resource | Example allocation | Purpose |
| --- | --- | --- |
| Tenant IP Block | `10.123.0.0/26` | Parent allocation for this example |
| VPC A Subnet | `10.123.0.0/28` | Hosts 1 and 2 |
| VPC B Subnet | `10.123.0.16/28` | Host 3; same tenant, separate VPC |
| Host 1 tenant interface | `10.123.0.3/28`, gateway `10.123.0.1` | HTTP client in VPC A |
| Host 2 tenant interface | `10.123.0.5/28`, gateway `10.123.0.1` | HTTP server in VPC A |
| Host 3 tenant interface | `10.123.0.19/28`, gateway `10.123.0.17` | HTTP server in VPC B |
| Optional external handoff | `198.18.254.0/30` | Illustrative rack-facing `.1` and customer-facing `.2`; use the agreed transit |
| Optional external destination | `203.0.113.10:8080` | Illustrative approved HTTP endpoint, not a requirement to deploy a probe |
| Optional remote OOB | `192.0.2.0/24`, relay `.1` | Management clients; outside the tenant exercise |

The `/26` is the parent allocation; the example uses two separate `/28` Subnets in two VPCs. Read each returned interface address and gateway; do not assign these example addresses to a guest or DPU. The deployed interface response is authoritative.

**FNN alternative, only on a supported deployment:** create two FNN VPCs and a VPC Prefix per VPC instead of Subnets, then attach instances with `vpcPrefixId`. FNN can allocate individual interface `/31` pairs: for example Host 1 `.3/31` via `.2`, Host 2 `.5/31` via `.4`, and Host 3 `.19/31` via `.18`. Those values are illustrative and must not be used for the Ethernet Virtualizer path. Inspect actual allocated VNIs, VRFs and route targets for the selected model.

Record these values before testing:

| Field | Host 1 | Host 2 | Host 3 |
| --- | --- | --- | --- |
| Role | Client | Same-VPC server | Separate-VPC server |
| Tenant UUID | Same tenant | Same tenant | Same tenant |
| VPC UUID / VNI | Actual VPC A / VNI A | Same VPC A / VNI A | Actual VPC B / VNI B |
| Instance / machine / DPU IDs | From DSX | From DSX | From DSX |
| Tenant interface / IP / gateway | From guest and DSX | From guest and DSX | From guest and DSX |
| Effective NSG ID | From instance/VPC | From instance/VPC | From instance/VPC |

Keep management addresses separate from tenant addresses. On each guest, inspect `ip -4 address show` and `ip -4 route show`. Confirm that the tenant IP belongs to the recorded interface. If the guest uses a network namespace or VRF, run the following commands in that context.

The intended same-VPC path is:

```text
Host 1 tenant interface
  -> DPU 1 / VPC A VRF
  -> existing Ethernet fabric
  -> DPU 2 / VPC A VRF
  -> Host 2 tenant interface

Host 3 -> DPU 3 / VPC B VRF, with a different VNI
```

Have the operator show the peer route in the applied DPU VRF and its EVPN route target. Match those values to the recorded VPC/VNI and confirm the return route. Use the diagnostic commands supported by the deployed HBN/FRR release. The customer external network is not part of this intended intra-VPC path.

## 3. Start identifiable HTTP servers

Run this on Host 2 and again on Host 3. Set `EW_SERVER_IP` to that host's actual tenant IP and `EW_HOST_LABEL` to `host2` or `host3`. Python 3 must be installed. Use a terminal you can keep open, and record the temporary directory printed below.

```sh
: "${EW_SERVER_IP:?Set the actual tenant IPv4 address on this host}"
: "${EW_HOST_LABEL:?Set host2 or host3}"
EW_DOCROOT=$(mktemp -d /tmp/dsx-east-west.XXXXXX)
printf 'dsx-ew-%s\n' "$EW_HOST_LABEL" > "$EW_DOCROOT/probe.txt"
printf 'Serving the exercise file from %s\n' "$EW_DOCROOT"
python3 -m http.server 8080 --bind "$EW_SERVER_IP" --directory "$EW_DOCROOT"
```

In a second terminal on each server, check the listener and the marker using that same tenant IP:

```sh
: "${EW_SERVER_IP:?Set the actual tenant IPv4 address on this host}"
ss -ltn 'sport = :8080'
curl -q --proxy '' --noproxy '*' --fail --silent --show-error \
  --connect-timeout 3 --max-time 5 "http://$EW_SERVER_IP:8080/probe.txt"
```

Expected: `dsx-ew-host2` on Host 2 and `dsx-ew-host3` on Host 3. Keep these local checks working throughout the exercise. They verify the listener, not cross-host reachability.

## 4. Establish the same-VPC baseline

On Host 1, set `EW_CLIENT_IF` and `EW_CLIENT_IP` from its tenant interface. Set `EW_HOST2_IP` and `EW_HOST3_IP` from the address map. Keep these values in the same terminal for the remaining tests.

```sh
: "${EW_CLIENT_IF:?Set the tenant interface on Host 1}"
: "${EW_CLIENT_IP:?Set the tenant IPv4 address on Host 1}"
: "${EW_HOST2_IP:?Set the tenant IPv4 address on Host 2}"
: "${EW_HOST3_IP:?Set the tenant IPv4 address on Host 3}"

ip -4 address show dev "$EW_CLIENT_IF"
ip -4 route get "$EW_HOST2_IP" from "$EW_CLIENT_IP"

# Stop if the lookup selects the management interface or a different source.
# Binding the source IP and disabling proxies keeps the test on the intended path.
curl -q --proxy '' --noproxy '*' --interface "$EW_CLIENT_IP" \
  --fail --silent --show-error --connect-timeout 3 --max-time 5 \
  --write-out '\nHTTP %{http_code}; source %{local_ip}; destination %{remote_ip}\n' \
  "http://$EW_HOST2_IP:8080/probe.txt"
```

Expected: HTTP 200, body `dsx-ew-host2`, and the recorded tenant source and destination IPs. Keep the route lookup, HTTP output and server request log together. Resolve any baseline failure before testing policy changes.

## 5. Block that connection with an NSG, then restore it

Use the deployed NSG GET/PATCH interface from the Day 1 API workbench. Save the exercise NSG's current rule list and attachment IDs. Confirm that the recorded effective NSG reaches Host 2 and that no operator override permits the traffic ahead of tenant rules.

Insert this one rule into the **complete current rule list**, replacing the two placeholders with the actual IPs. Priority 0 precedes the example's permit rules at priorities 100 and above. If priority 0 is already occupied, reconcile the ordering before proceeding. The name must be unused by another rule.

```json
{
  "name": "workshop-ew-block",
  "direction": "INGRESS",
  "protocol": "TCP",
  "action": "DENY",
  "priority": 0,
  "sourcePrefix": "REPLACE_WITH_HOST1_TENANT_IP/32",
  "destinationPrefix": "REPLACE_WITH_HOST2_TENANT_IP/32",
  "destinationPortRange": "8080"
}
```

The pinned PATCH replaces the entire `rules` array. Send the new full list and preserve every existing rule. Use the deployed contract's supported guards; the pinned REST update body has no version field. Keep this NSG under one operator's control for the exercise and reread before each update.

Wait for the policy to be applied to the affected DPUs, then repeat the exact Host 1 curl. Keep Host 2's local listener check passing. Record the new applied ACL and a matching counter or packet observation supported by the backend. Expected: the remote HTTP request fails while the local service remains healthy. A timeout by itself does not prove NSG enforcement.

Reread the current rules, remove only `workshop-ew-block`, and PATCH the remaining full list. Preserve any other changes. After propagation, repeat the same curl and recover the original HTTP 200 and marker. If recovery fails, diagnose it before continuing.

## 6. Test the separate VPC

Leave the NSG restored. Confirm that its rules permit the Host 1/Host 3 TCP/8080 request and reply tuples, that Host 3's local HTTP check succeeds, and that VPC A and VPC B have no peering or route leak.

Run on Host 1:

```sh
: "${EW_CLIENT_IP:?Set the tenant IPv4 address on Host 1}"
: "${EW_HOST3_IP:?Set the tenant IPv4 address on Host 3}"
ip -4 route get "$EW_HOST3_IP" from "$EW_CLIENT_IP"
curl -q --proxy '' --noproxy '*' --interface "$EW_CLIENT_IP" \
  --fail --silent --show-error --connect-timeout 3 --max-time 5 \
  --write-out '\nHTTP %{http_code}; source %{local_ip}; destination %{remote_ip}\n' \
  "http://$EW_HOST3_IP:8080/probe.txt"
```

Expected: no successful HTTP response across the VPC boundary. The host may still have a default route to its DPU. Inspect the applied VPC VRFs, route-target imports and forwarding decision on the DPUs; a host route lookup alone cannot establish VPC isolation. Confirm that an unrelated NSG, site ACL or failed listener did not cause the result. Record ambiguous failures as inconclusive.

Keep the tenant the same for this test so it demonstrates the VPC boundary. A later cross-tenant exercise is a separate placement and allocation scenario.

## 7. Compare with external access and record the results

For the optional external test, use a reachable, customer-approved HTTP endpoint. Agree on its destination prefix, tenant routing context, next hop or advertised route, permitted traffic and reciprocal route before running curl. The stateless NSG needs an EGRESS request rule to its port and an INGRESS reply rule from that port; preserve required DSX service rules. Bind curl to Host 1's tenant IP as above and record the response separately from east-west results.

| Test | Expected result | Evidence to keep |
| --- | --- | --- |
| Host 2 and Host 3 local checks | Their own HTTP marker | Listening tenant IP, port and response |
| Host 1 to Host 2, baseline | HTTP 200, `dsx-ew-host2` | Tenant source/destination, request log, DPU route |
| Same request with NSG deny applied | Remote failure, Host 2 local check still passes | Applied rule and matching counter/capture |
| Same request after removing that deny | Original HTTP 200 returns | Restored applied policy and response |
| Host 1 to Host 3, different VPC | No cross-VPC HTTP response | Healthy Host 3, permitting NSGs, VRF/route evidence |
| Host 1 to external probe, optional | Response only with approved routing and policy | Tenant source, handoff/return route and response |

Record actual output, timestamps and any inconclusive result beside this table. Do not record expected outcomes as observations. A software backend's timings and throughput describe that backend, not physical rack performance.

## 8. Finish the exercise

Verify that `workshop-ew-block` has been removed and the same-VPC request works again. Stop only the two foreground HTTP servers with Ctrl-C. Remove their recorded temporary directories when no longer needed. Keep the address map and observations. Releasing instances, allocations or VPCs is a separate cleanup step through their owning APIs; preserve resources needed by later lessons.

## References

- [NICo network prerequisites and interface addressing](https://docs.nvidia.com/infra-controller/documentation/getting-started/prerequisites/network)
- [VPC network virtualization](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/vpc-network-virtualization)
- [NSG attachment, propagation and enforcement](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/network-security-groups)
- [Pinned REST API contract](https://github.com/dsx-ai-factory/infra-controller/blob/956544eb66ab86b60df9452d9ec649a711f82304/rest-api/openapi/spec.yaml)
