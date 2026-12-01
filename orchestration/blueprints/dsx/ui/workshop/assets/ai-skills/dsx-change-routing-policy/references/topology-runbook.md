# Change Routing Policy & Plan Rollback

Explain DSX configuration against the customer-provided network and its agreed rack interconnect. No external network emulator is required. Keep prefixes, VLAN/VRF context, next hops/BGP peers, service VIPs, MTU, permitted protocols and reciprocal routes together. [linux-networking.md](linux-networking.md) is an optional manual reference.

## 1. Save the current DSX and network agreement

Save the full current values and ownership records. For a supported profile migration, read the authoritative routing-profile endpoint for the active VNI, retained allocation and Core version; ordinary VPC inventory can lag. Record the proposed change, reversal procedure and affected consumers. A Helm snapshot does not restore stored network segments.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Set the name of the existing DSX Core Helm release.
: "${DSX_CORE_RELEASE:?Set the existing DSX Core Helm release name}"

# Save the full current values privately for comparison; this is a read.
umask 077
helm get values "$DSX_CORE_RELEASE" -n nico-system -o yaml > dsx-values.before.yaml

# Match the DSX settings to the customer-provided interconnect agreement.
# Do not replace a working site with a small example configuration.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/changing-a-vpc-routing-profile)

## 2. Separate Linux changes from release-gated DSX APIs

The Linux commands can be practiced without changing a DSX routing profile. Newer routing-profile read/change and inactive-VNI release APIs are absent from the pinned course contract. Keep them as reference only until a compatible deployed release is selected; a Linux route or VRF does not apply that DSX configuration.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection. Version gate: Newer API required · unavailable in the pinned workbench.

```http
# Newer-release references only; unavailable in the pinned workbench.
# Before PATCH, check the deployed release and the linked preparation guide:
# FNN, named profiles with opposite internal settings, no site_global_vpc_vni,
# permitted tenant access_tier, supported attachments/overrides and enough
# capacity in disjoint VNI pools. Verify Core and every affected DPU build.
# Hold changes to attachments, peerings and profiles through verification.

# Authoritative Core state: save active/retained VNIs and the exact version.
# Ordinary VPC inventory can lag; its read is not a convergence check.
GET /v2/org/{org}/nico/vpc/{vpcId}/routing-profile

# INTERNAL is an example configured destination. REST reads the Core
# version internally; do not add ifVersionMatch to this PATCH.
PATCH /v2/org/{org}/nico/vpc/{vpcId}/routing-profile
{"routingProfile":"INTERNAL"}

# Before release, verify applied configuration and old-VNI withdrawal on
# attached and directly peered DPUs and the fabric, then run traffic probes.
# Keep the old allocation if any affected consumer remains unverified.
# Read authoritative state again and use that exact version/inactive VNI.
POST /v2/org/{org}/nico/vpc/{vpcId}/routing-profile/release-inactive-vni
{"ifVersionMatch":"READ_CURRENT_VERSION","expectedInactiveVni":12345}

# 12345 is illustrative. Use the observed inactive VNI, never a default.
# Inspect state after a lost response; do not retry with a fresh guard.
# Reversal rechecks current policy. A retained VNI does not guarantee rollback.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/changing-a-vpc-routing-profile)

## 3. Plan one DSX routing-policy change

Identify the DSX setting that must change and the corresponding customer interconnect agreement. Stage one supported change with its current guards and recorded prior state. Explain affected routes and consumers first. This walkthrough does not require a network emulator or a router change.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Inspect the current DSX service advertisements without changing them.
kubectl -n metallb-system get bgppeers,bgpadvertisements -o yaml

# Record the proposed DSX change, expected route effect and inverse operation.
# Match any customer-side prerequisite with the network operator.
# Apply only via the deployment-matched interface if execution is requested.
# A browser selection does not apply a routing change.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/changing-a-vpc-routing-profile)

## 4. Plan reversal and retained-VNI checks

Document the inverse change and the state that must converge before releasing any retained VNI. Reversal rechecks current policy and attachments. On a supported release, check authoritative routing state, agent/applied configuration and affected route withdrawals; keep newer APIs release-gated.

Owner: DSX operator + customer network agreement. Execution: Topology walkthrough; optional read-only inspection.

```sh
# Reapply only the recorded inverse change through its owning interface.
# Do not restore a broad values snapshot over unrelated changes.

# The workbench reads ordinary VPC inventory, which can lag Core.
# Use the release-gated routing-profile GET for authoritative routing state.
# Read agent-reported status with configured site CLI credentials:
nico-admin-cli dpu network status --extended
# Verify applied HBN/NVUE/FRR state on attached and directly peered DPUs,
# plus the fabric's VNI/route-target withdrawals, before releasing a VNI.
# Repeat the intended service and external packet tests.
```

[Public reference](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/changing-a-vpc-routing-profile)

A copied command is not execution evidence. Never execute newer-release reference routes against the pinned lab.
